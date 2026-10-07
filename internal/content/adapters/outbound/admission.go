package outbound

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// HTTPAdmission is the client for Tenant Management's admission decision,
// implementing the contract in contracts/tenant-admission.v1.json.
//
// Tenant Management is a separate context, so this is an anti-corruption layer:
// its wire vocabulary stops here, and what leaves this file is the shared
// kernel's own AdmissionDecision.
type HTTPAdmission struct {
	endpoint *url.URL
	client   *http.Client
	maxBytes int64
}

// NewHTTPAdmission builds the client. Outbound trust is allowlisted and bounded:
// exactly one endpoint, a bounded response, a bounded deadline, and no redirects
// — a redirect would let the far side move where this credential is sent.
func NewHTTPAdmission(endpoint string, timeout time.Duration) (*HTTPAdmission, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return nil, fmt.Errorf("admission endpoint is not a URL: %w", err)
	}
	if u.Scheme != "https" && u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" {
		return nil, errors.New("admission endpoint must be https outside local development")
	}
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	return &HTTPAdmission{
		endpoint: u,
		maxBytes: 64 << 10,
		client: &http.Client{
			Timeout: timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return errRedirectRefused
			},
		},
	}, nil
}

// errRedirectRefused is what CheckRedirect answers, so that Admit can tell a
// refused redirect from a transport that did not answer.
var errRedirectRefused = errors.New("admission client does not follow redirects")

// admissionBody is the wire shape. It is a separate type from
// sk.AdmissionDecision, and unknown fields are an error: the contract is closed,
// so a field this build does not understand means the far side is ahead of it.
type admissionBody struct {
	Admitted           bool   `json:"admitted"`
	TenantId           string `json:"tenantId"`
	Subject            string `json:"subject"`
	MembershipVersion  uint64 `json:"membershipVersion"`
	EntitlementVersion uint64 `json:"entitlementVersion"`
	Lifecycle          string `json:"lifecycle"`
	Epochs             struct {
		Lifecycle uint64 `json:"lifecycle"`
		Authority uint64 `json:"authority"`
		Placement uint64 `json:"placement"`
		Recovery  uint64 `json:"recovery"`
	} `json:"epochs"`
	Placement string   `json:"placement"`
	DecidedAt string   `json:"decidedAt"`
	Grants    []string `json:"grants"`
}

// Admit asks Tenant Management. requestedTenant says which question to ask; the
// decision is the answer, and the caller still re-asserts the requested value
// against the context it builds.
//
// Every failure is an httpauth.AdmissionFailure, so the log line names which
// one it was by a fixed reason. The transport's own error is kept as the cause
// and never rendered: its text carries the request URL, and with it the
// subject and the requested tenant.
func (a *HTTPAdmission) Admit(r *http.Request, principal sk.Principal, requestedTenant string) (sk.AdmissionDecision, error) {
	if !principal.Verified || principal.Subject == "" {
		return sk.AdmissionDecision{}, httpauth.NewAdmissionFailure(httpauth.AdmissionPrincipalUnverified, nil)
	}

	target := *a.endpoint
	query := target.Query()
	query.Set("subject", principal.Subject)
	query.Set("tenant", requestedTenant)
	target.RawQuery = query.Encode()

	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, target.String(), nil)
	if err != nil {
		return sk.AdmissionDecision{}, httpauth.NewAdmissionFailure(httpauth.AdmissionRequestInvalid, err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := a.client.Do(req)
	if err != nil {
		return sk.AdmissionDecision{}, httpauth.NewAdmissionFailure(transportReason(err), err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// Deny by default: anything but a clear yes is a no.
		failure := httpauth.NewAdmissionFailure(httpauth.AdmissionAnsweredNonOK, nil)
		failure.Status = resp.StatusCode
		return sk.AdmissionDecision{}, failure
	}

	dec := json.NewDecoder(io.LimitReader(resp.Body, a.maxBytes))
	dec.DisallowUnknownFields()
	var body admissionBody
	if err := dec.Decode(&body); err != nil {
		return sk.AdmissionDecision{}, offContract(httpauth.AdmissionFieldBody, err)
	}
	return toAdmissionDecision(body)
}

// transportReason names why a request got no answer. A refused redirect and
// a deadline are told apart from every other transport failure because they
// call for different fixes: the first is the far side's configuration, the
// second its latency, and the rest its availability.
func transportReason(err error) httpauth.AdmissionFailureReason {
	var urlErr *url.Error
	switch {
	case errors.Is(err, errRedirectRefused):
		return httpauth.AdmissionRedirectRefused
	case errors.Is(err, context.Canceled):
		return httpauth.AdmissionCanceled
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &urlErr) && urlErr.Timeout():
		return httpauth.AdmissionTimedOut
	}
	return httpauth.AdmissionUnreachable
}

func offContract(field httpauth.AdmissionField, cause error) error {
	failure := httpauth.NewAdmissionFailure(httpauth.AdmissionOffContract, cause)
	failure.Field = field
	return failure
}

func toAdmissionDecision(body admissionBody) (sk.AdmissionDecision, error) {
	tenant, err := sk.ParseTenantId(body.TenantId)
	if err != nil {
		return sk.AdmissionDecision{}, offContract(httpauth.AdmissionFieldTenantId, err)
	}
	decidedAt, err := time.Parse(time.RFC3339Nano, body.DecidedAt)
	if err != nil {
		// time.ParseError quotes the value it refused; the cause keeps it for
		// errors.As and the renderer logs only its type.
		return sk.AdmissionDecision{}, offContract(httpauth.AdmissionFieldDecidedAt, err)
	}
	grantNames := make([]sk.Grant, 0, len(body.Grants))
	for _, name := range body.Grants {
		grantNames = append(grantNames, sk.Grant(name))
	}
	grants, err := sk.NewGrantSet(grantNames...)
	if err != nil {
		// A malformed grant name is a malformed decision. Dropping it would
		// silently widen or narrow authority depending on which name it was.
		return sk.AdmissionDecision{}, offContract(httpauth.AdmissionFieldGrants, err)
	}

	return sk.AdmissionDecision{
		Admitted:           body.Admitted,
		Tenant:             tenant,
		Subject:            body.Subject,
		MembershipVersion:  body.MembershipVersion,
		EntitlementVersion: body.EntitlementVersion,
		Lifecycle:          sk.Lifecycle(body.Lifecycle),
		Epochs: sk.Epochs{
			Lifecycle: body.Epochs.Lifecycle,
			Authority: body.Epochs.Authority,
			Placement: body.Epochs.Placement,
			Recovery:  body.Epochs.Recovery,
		},
		Placement:    body.Placement,
		DecidedAt:    decidedAt.UTC(),
		TenantGrants: grants,
	}, nil
}
