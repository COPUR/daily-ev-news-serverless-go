package inbound_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// stubPrincipals stands in for the token verifier. It returns whatever the
// test configured, including an unverified principal, so the handler's own
// checks are what is under test.
type stubPrincipals struct {
	mu        sync.Mutex
	principal sk.Principal
	err       error
}

func (s *stubPrincipals) Principal(*http.Request) (sk.Principal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.principal, s.err
}

func (s *stubPrincipals) set(p sk.Principal, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.principal, s.err = p, err
}

// stubAdmission answers the decision route with a decision the test chose, so
// the route's own guard — never relay what the kernel would refuse — is what
// is under test rather than the use case behind the in-process source.
type stubAdmission struct {
	mu       sync.Mutex
	decision sk.AdmissionDecision
	err      error
	asked    []string
}

func (s *stubAdmission) Admit(_ *http.Request, _ sk.Principal, requestedTenant string) (sk.AdmissionDecision, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, requestedTenant)
	return s.decision, s.err
}

// admissionSwitch is the source the handler holds; a test points it at the
// in-process source or at a stub without rebuilding the handler.
type admissionSwitch struct {
	mu     sync.Mutex
	target httpauth.AdmissionSource
}

func (s *admissionSwitch) Admit(r *http.Request, p sk.Principal, requestedTenant string) (sk.AdmissionDecision, error) {
	s.mu.Lock()
	target := s.target
	s.mu.Unlock()
	return target.Admit(r, p, requestedTenant)
}

func (s *admissionSwitch) use(target httpauth.AdmissionSource) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.target = target
}

type rig struct {
	t            *testing.T
	server       *httptest.Server
	reg          *registry
	svc          *application.AdmissionService
	principals   *stubPrincipals
	admission    *admissionSwitch
	inProcess    *inbound.InProcessAdmission
	serviceClock *sk.FixedClock
	handlerClock *sk.FixedClock
	pair         tenanttest.Pair
	scopeA       sk.DataScope
}

const rigMaxBody = 4 << 10

func newRig(t *testing.T) *rig {
	t.Helper()
	return newRigWithClocks(t, 0, 0)
}

// newRigWithClocks builds the rig with the service and the handler on clocks
// offset from the fixtures' instant. Two clocks because staleness is the
// difference between when admission decided and when the transport checks.
func newRigWithClocks(t *testing.T, serviceOffset, handlerOffset time.Duration) *rig {
	t.Helper()
	return newRigLogging(t, serviceOffset, handlerOffset, io.Discard)
}

// newRigLogging is newRigWithClocks with the handler's JSON log written to logs.
func newRigLogging(t *testing.T, serviceOffset, handlerOffset time.Duration, logs io.Writer) *rig {
	t.Helper()
	p := tenanttest.Paired(t)
	reg := newRegistry()
	scopeA := seed(t, reg, p.A.Tenant, p.A.Principal.Subject)

	serviceClock := sk.NewFixedClock(p.Now.Add(serviceOffset))
	handlerClock := sk.NewFixedClock(p.Now.Add(handlerOffset))
	svc := newService(t, reg, serviceClock)

	inProcess, err := inbound.NewInProcessAdmission(svc, fixtureContext, sk.NewCountingIdGenerator(fixtureNonce))
	if err != nil {
		t.Fatalf("NewInProcessAdmission: %v", err)
	}
	principals := &stubPrincipals{principal: p.A.Principal}
	admission := &admissionSwitch{target: inProcess}

	handler, err := inbound.NewHandler(svc, principals, admission, handlerClock, inbound.Options{
		MaxStaleness: tenanttest.AdmissionStaleness,
		MaxBodyBytes: rigMaxBody,
		Logger:       slog.New(slog.NewJSONHandler(logs, nil)),
	})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}

	// The two families are mounted the way a composition root would mount
	// them: the bootstrap routes where the edge can reach them, the internal
	// decision route on its own mux that a root binds to loopback only.
	mux := http.NewServeMux()
	mux.Handle("/v1/session/", handler.Routes())
	mux.Handle("/v1/internal/", handler.InternalRoutes())
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return &rig{
		t: t, server: server, reg: reg, svc: svc, principals: principals, admission: admission,
		inProcess: inProcess, serviceClock: serviceClock, handlerClock: handlerClock, pair: p, scopeA: scopeA,
	}
}

func (r *rig) do(method, path string, body any, headers ...[2]string) (*http.Response, []byte) {
	r.t.Helper()
	var raw []byte
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			r.t.Fatalf("marshal: %v", err)
		}
		raw = encoded
	}
	return r.doRaw(method, path, raw, headers...)
}

func (r *rig) doRaw(method, path string, body []byte, headers ...[2]string) (*http.Response, []byte) {
	r.t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, r.server.URL+path, reader)
	if err != nil {
		r.t.Fatalf("NewRequest: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	for _, h := range headers {
		req.Header.Set(h[0], h[1])
	}
	resp, err := r.server.Client().Do(req)
	if err != nil {
		r.t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		r.t.Fatalf("read body: %v", err)
	}
	return resp, raw
}

func selection(tenant string) map[string]any {
	return map[string]any{"tenantId": tenant, "nonce": fixtureNonce, "context": fixtureContext}
}

// selectTenant posts a tenant selection for the tenant named, after the
// optional mutation of the body.
func (r *rig) selectTenant(tenant string, mutate func(map[string]any), headers ...[2]string) (*http.Response, []byte) {
	r.t.Helper()
	body := selection(tenant)
	if mutate != nil {
		mutate(body)
	}
	return r.do(http.MethodPost, inbound.SessionTenantSelectionsPath, body, headers...)
}

// decide asks the internal decision route about one subject and tenant, the
// way Content's outbound client does: GET with two query parameters.
func (r *rig) decide(subject, tenant string) (*http.Response, []byte) {
	r.t.Helper()
	query := url.Values{}
	query.Set("subject", subject)
	query.Set("tenant", tenant)
	return r.do(http.MethodGet, inbound.InternalTenantAdmissionsPath+"?"+query.Encode(), nil, [2]string{"Accept", "application/json"})
}

// selectionResult is the wire shape a browser receives from a selection. It is
// decoded strictly, so a field the design withholds — epochs, placement — fails
// the test if it ever appears.
type selectionResult struct {
	TenantId           string    `json:"tenantId"`
	Subject            string    `json:"subject"`
	Lifecycle          string    `json:"lifecycle"`
	MembershipVersion  uint64    `json:"membershipVersion"`
	EntitlementVersion uint64    `json:"entitlementVersion"`
	DecidedAt          time.Time `json:"decidedAt"`
	Grants             []string  `json:"grants"`
}

// decisionBody is exactly the consumer's decoding of
// contracts/tenant-admission.v1.json (internal/content/adapters/outbound/admission.go).
type decisionBody struct {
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

func mustStrictJSON(t *testing.T, raw []byte, into any) {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		t.Fatalf("strict decode of %s: %v", raw, err)
	}
}

func mustJSON(t *testing.T, raw []byte, into any) {
	t.Helper()
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatalf("unmarshal %s: %v", raw, err)
	}
}

func problemCode(t *testing.T, raw []byte) string {
	t.Helper()
	var p struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	mustStrictJSON(t, raw, &p)
	if p.Message == "" {
		t.Fatalf("a refusal carries a fixed message: %s", raw)
	}
	return p.Code
}

func sortedGrants(grants []sk.Grant) []string {
	out := make([]string, 0, len(grants))
	for _, g := range grants {
		out = append(out, string(g))
	}
	sort.Strings(out)
	return out
}

func assertRefusal(t *testing.T, resp *http.Response, raw []byte, wantStatus int, wantCode string) {
	t.Helper()
	if resp.StatusCode != wantStatus {
		t.Fatalf("status %d, want %d (%s)", resp.StatusCode, wantStatus, raw)
	}
	if code := problemCode(t, raw); code != wantCode {
		t.Errorf("code = %q, want %q", code, wantCode)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q on a refusal, want no-store", cc)
	}
}

// --- session.tenant.select -------------------------------------------------------

func TestSelectTenantReturns200AndTheSelectionResult(t *testing.T) {
	r := newRig(t)
	resp, raw := r.selectTenant(tenanttest.TenantARaw, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	for header, want := range map[string]string{
		"Content-Type":           "application/json; charset=utf-8",
		"Cache-Control":          "no-store",
		"X-Content-Type-Options": "nosniff",
	} {
		if got := resp.Header.Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}

	var out selectionResult
	mustStrictJSON(t, raw, &out)
	if out.TenantId != tenanttest.TenantARaw {
		t.Errorf("tenantId = %q, want the selected tenant", out.TenantId)
	}
	if out.Subject != r.pair.A.Principal.Subject {
		t.Errorf("subject = %q, want the verified principal's", out.Subject)
	}
	if out.Lifecycle != string(sk.LifecycleActive) {
		t.Errorf("lifecycle = %q, want active: nothing else admits", out.Lifecycle)
	}
	if out.MembershipVersion != 1 || out.EntitlementVersion != fixturePolicyVersion {
		t.Errorf("versions = membership %d entitlement %d", out.MembershipVersion, out.EntitlementVersion)
	}
	if !out.DecidedAt.Equal(r.pair.Now) {
		t.Errorf("decidedAt = %v, want the service clock's %v", out.DecidedAt, r.pair.Now)
	}
	if want := sortedGrants(tenanttest.FullGrants); strings.Join(out.Grants, ",") != strings.Join(want, ",") {
		t.Errorf("grants = %v, want the membership's %v", out.Grants, want)
	}
	// Epochs and placement are withheld from the browser (design: Proposed).
	for _, withheld := range []string{"epochs", "placement", "admitted", "nonce"} {
		if strings.Contains(string(raw), `"`+withheld+`"`) {
			t.Errorf("the selection result carries %q, which the design withholds", withheld)
		}
	}
}

func TestSelectionContractsAreClosedAndBodiesAreBounded(t *testing.T) {
	r := newRig(t)
	path := inbound.SessionTenantSelectionsPath

	t.Run("an unknown field is refused", func(t *testing.T) {
		resp, raw := r.selectTenant(tenanttest.TenantARaw, func(b map[string]any) { b["grants"] = []string{"editorial:review"} })
		assertRefusal(t, resp, raw, http.StatusBadRequest, "invalid_request_body")
	})
	t.Run("an oversized body is 413 with the same code", func(t *testing.T) {
		resp, raw := r.selectTenant(tenanttest.TenantARaw, func(b map[string]any) { b["nonce"] = strings.Repeat("n", 2*rigMaxBody) })
		assertRefusal(t, resp, raw, http.StatusRequestEntityTooLarge, "invalid_request_body")
	})
	t.Run("a second document is refused", func(t *testing.T) {
		first, err := json.Marshal(selection(tenanttest.TenantARaw))
		if err != nil {
			t.Fatal(err)
		}
		resp, raw := r.doRaw(http.MethodPost, path, append(first, []byte(`{}`)...))
		assertRefusal(t, resp, raw, http.StatusBadRequest, "invalid_request_body")
	})
	t.Run("not JSON at all", func(t *testing.T) {
		resp, raw := r.doRaw(http.MethodPost, path, []byte("tenantId="+tenanttest.TenantARaw))
		assertRefusal(t, resp, raw, http.StatusBadRequest, "invalid_request_body")
	})
	t.Run("an empty body", func(t *testing.T) {
		resp, raw := r.doRaw(http.MethodPost, path, nil)
		assertRefusal(t, resp, raw, http.StatusBadRequest, "invalid_request_body")
	})
	t.Run("a wrong type in a known field", func(t *testing.T) {
		resp, raw := r.selectTenant(tenanttest.TenantARaw, func(b map[string]any) { b["nonce"] = 12 })
		assertRefusal(t, resp, raw, http.StatusBadRequest, "invalid_request_body")
	})
}

func TestSelectionRefusalsMapToStableCodes(t *testing.T) {
	cases := []struct {
		name       string
		arrange    func(r *rig)
		tenant     string
		mutate     func(map[string]any)
		wantStatus int
		wantCode   string
	}{
		{"malformed tenant id", nil, "tenant-a", nil, http.StatusBadRequest, "invalid_request"},
		{"blank tenant id", nil, "   ", nil, http.StatusBadRequest, "invalid_request"},
		{"lowercase tenant id", nil, strings.ToLower(tenanttest.TenantARaw), nil, http.StatusBadRequest, "invalid_request"},
		{"blank nonce", nil, tenanttest.TenantARaw, func(b map[string]any) { b["nonce"] = "  " }, http.StatusBadRequest, "invalid_request"},
		{"nonce over the bound", nil, tenanttest.TenantARaw, func(b map[string]any) { b["nonce"] = strings.Repeat("n", application.MaxNonceLength+1) }, http.StatusBadRequest, "invalid_request"},
		{"blank context", nil, tenanttest.TenantARaw, func(b map[string]any) { b["context"] = "" }, http.StatusBadRequest, "invalid_request"},
		{"context outside the slug grammar", nil, tenanttest.TenantARaw, func(b map[string]any) { b["context"] = "Content Editorial" }, http.StatusBadRequest, "invalid_request"},
		{"context with no authority binding", nil, tenanttest.TenantARaw, func(b map[string]any) { b["context"] = "newsletter" }, http.StatusForbidden, "not_admitted"},
		{"a tenant with no account", nil, tenanttest.TenantBRaw, nil, http.StatusForbidden, "not_admitted"},
		{"no membership for the subject", func(r *rig) {
			r.principals.set(r.pair.B.Principal, nil)
		}, tenanttest.TenantARaw, nil, http.StatusForbidden, "not_admitted"},
		{"a revoked membership", func(r *rig) {
			key := membershipKey(r.scopeA, r.pair.A.Principal.Subject)
			r.reg.mutate(func(reg *registry) { reg.memberships[key] = reg.memberships[key].Revoke() })
		}, tenanttest.TenantARaw, nil, http.StatusForbidden, "not_admitted"},
		{"a suspended tenant", func(r *rig) {
			r.reg.mutate(func(reg *registry) {
				reg.accounts[r.scopeA.String()] = suspendedAccount(t, r.scopeA, reg.accounts[r.scopeA.String()])
			})
		}, tenanttest.TenantARaw, nil, http.StatusForbidden, "not_admitted"},
		{"a tenant placed outside its residency", func(r *rig) {
			moved, err := domain.PlaceTenant(r.scopeA, domain.CellId(tenanttest.CellPrimary), mustRegion(t, "us-east-1"))
			if err != nil {
				t.Fatal(err)
			}
			r.reg.mutate(func(reg *registry) { reg.placements[r.scopeA.String()] = moved })
		}, tenanttest.TenantARaw, nil, http.StatusForbidden, "not_admitted"},
		{"no verified principal", func(r *rig) {
			r.principals.set(sk.Principal{}, httpauth.ErrNoVerifiedPrincipal)
		}, tenanttest.TenantARaw, nil, http.StatusUnauthorized, "unauthenticated"},
		{"a principal the edge did not verify", func(r *rig) {
			p := r.pair.A.Principal
			p.Verified = false
			r.principals.set(p, nil)
		}, tenanttest.TenantARaw, nil, http.StatusUnauthorized, "unauthenticated"},
		{"a port that cannot answer", func(r *rig) {
			r.reg.mutate(func(reg *registry) { reg.err = errors.New("registry unavailable") })
		}, tenanttest.TenantARaw, nil, http.StatusInternalServerError, "internal_error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			if tc.arrange != nil {
				tc.arrange(r)
			}
			resp, raw := r.selectTenant(tc.tenant, tc.mutate)
			assertRefusal(t, resp, raw, tc.wantStatus, tc.wantCode)
		})
	}
}

// --- the FN-API-11 decision route ---------------------------------------------------

func TestDecisionRouteAnswersTheV1Contract(t *testing.T) {
	r := newRig(t)
	resp, raw := r.decide(r.pair.A.Principal.Subject, tenanttest.TenantARaw)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}

	// Decoded exactly as the consumer decodes it: strictly, into the v1 shape.
	var body decisionBody
	mustStrictJSON(t, raw, &body)
	if !body.Admitted {
		t.Error("admitted = false on a 200")
	}
	if body.TenantId != tenanttest.TenantARaw || body.Subject != r.pair.A.Principal.Subject {
		t.Errorf("tenant %q subject %q", body.TenantId, body.Subject)
	}
	if body.MembershipVersion != 1 || body.EntitlementVersion != fixturePolicyVersion {
		t.Errorf("versions: membership %d entitlement %d", body.MembershipVersion, body.EntitlementVersion)
	}
	if body.Lifecycle != string(sk.LifecycleActive) {
		t.Errorf("lifecycle = %q", body.Lifecycle)
	}
	if body.Epochs.Lifecycle != 2 || body.Epochs.Authority != 1 || body.Epochs.Placement != 1 || body.Epochs.Recovery != 1 {
		t.Errorf("epochs = %+v", body.Epochs)
	}
	if body.Placement != tenanttest.CellPrimary {
		t.Errorf("placement = %q", body.Placement)
	}
	decidedAt, err := time.Parse(time.RFC3339Nano, body.DecidedAt)
	if err != nil || !decidedAt.Equal(r.pair.Now) {
		t.Errorf("decidedAt = %q (%v), want %v in RFC 3339", body.DecidedAt, err, r.pair.Now)
	}
	if want := sortedGrants(tenanttest.FullGrants); strings.Join(body.Grants, ",") != strings.Join(want, ",") {
		t.Errorf("grants = %v, want %v", body.Grants, want)
	}

	// The proof that the consumer can use it: the kernel builds a context.
	tenant, err := sk.ParseTenantId(body.TenantId)
	if err != nil {
		t.Fatal(err)
	}
	grants := make([]sk.Grant, 0, len(body.Grants))
	for _, g := range body.Grants {
		grants = append(grants, sk.Grant(g))
	}
	set, err := sk.NewGrantSet(grants...)
	if err != nil {
		t.Fatal(err)
	}
	decision := sk.AdmissionDecision{
		Admitted: body.Admitted, Tenant: tenant, Subject: body.Subject,
		MembershipVersion: body.MembershipVersion, EntitlementVersion: body.EntitlementVersion,
		Lifecycle: sk.Lifecycle(body.Lifecycle),
		Epochs:    sk.Epochs{Lifecycle: body.Epochs.Lifecycle, Authority: body.Epochs.Authority, Placement: body.Epochs.Placement, Recovery: body.Epochs.Recovery},
		Placement: body.Placement, DecidedAt: decidedAt, TenantGrants: set,
	}
	if _, err := sk.NewTenantContext(r.pair.A.Principal, decision, r.pair.Now, tenanttest.AdmissionStaleness); err != nil {
		t.Fatalf("the kernel must accept the relayed decision: %v", err)
	}
}

func TestDecisionRouteRefusalsMapToStableCodes(t *testing.T) {
	cases := []struct {
		name       string
		arrange    func(r *rig)
		subject    string
		tenant     string
		wantStatus int
		wantCode   string
	}{
		{"blank subject", nil, "   ", tenanttest.TenantARaw, http.StatusUnauthorized, "unauthenticated"},
		{"no subject at all", nil, "", tenanttest.TenantARaw, http.StatusUnauthorized, "unauthenticated"},
		{"subject over the contract's bound", nil, strings.Repeat("s", 201), tenanttest.TenantARaw, http.StatusBadRequest, "invalid_request"},
		{"malformed tenant", nil, tenanttest.SubjectA, "tenant-a", http.StatusBadRequest, "invalid_request"},
		{"blank tenant", nil, tenanttest.SubjectA, "", http.StatusBadRequest, "invalid_request"},
		{"not a member", nil, tenanttest.SubjectB, tenanttest.TenantARaw, http.StatusForbidden, "not_admitted"},
		{"no such tenant", nil, tenanttest.SubjectA, tenanttest.TenantBRaw, http.StatusForbidden, "not_admitted"},
		{"the admission port fails", func(r *rig) {
			r.admission.use(&stubAdmission{err: errors.New("registry unavailable")})
		}, tenanttest.SubjectA, tenanttest.TenantARaw, http.StatusInternalServerError, "internal_error"},
		{"the admission port refuses", func(r *rig) {
			r.admission.use(&stubAdmission{err: application.ErrNotAMember})
		}, tenanttest.SubjectA, tenanttest.TenantARaw, http.StatusForbidden, "not_admitted"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			if tc.arrange != nil {
				tc.arrange(r)
			}
			resp, raw := r.decide(tc.subject, tc.tenant)
			assertRefusal(t, resp, raw, tc.wantStatus, tc.wantCode)
		})
	}
}

// A malformed assertion never reaches admission: the route parses before it
// asks, so a port is not consulted about a tenant that cannot exist.
func TestDecisionRouteParsesBeforeItAsks(t *testing.T) {
	r := newRig(t)
	stub := &stubAdmission{decision: r.pair.A.Admission}
	r.admission.use(stub)

	for _, tenant := range []string{"", "tenant-a", "tnt_notarealtenantidentifier", strings.ToLower(tenanttest.TenantARaw)} {
		resp, raw := r.decide(tenanttest.SubjectA, tenant)
		assertRefusal(t, resp, raw, http.StatusBadRequest, "invalid_request")
	}
	if resp, raw := r.decide("", tenanttest.TenantARaw); resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("blank subject: %d %s", resp.StatusCode, raw)
	}
	stub.mu.Lock()
	defer stub.mu.Unlock()
	if len(stub.asked) != 0 {
		t.Errorf("admission was asked about %v before the request was valid", stub.asked)
	}
}

// --- transport hygiene -----------------------------------------------------------

func TestRefusalsCarryNoInternalDetail(t *testing.T) {
	r := newRig(t)
	secretNonce := "req_deadbeefcafe0000001"
	resp, raw := r.selectTenant(tenanttest.TenantBRaw, func(b map[string]any) { b["nonce"] = secretNonce })
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status %d", resp.StatusCode)
	}
	body := string(raw)
	for _, leak := range []string{
		secretNonce, "deadbeef", tenanttest.TenantBRaw, tenanttest.TenantARaw, r.pair.A.Principal.Subject,
		"TENANT#", "tenantmanagement_", "not_found", "registry", "membership",
	} {
		if strings.Contains(body, leak) {
			t.Errorf("refusal leaks %q: %s", leak, body)
		}
	}
}

func TestUnknownRoutesAndMethodsAreNotServed(t *testing.T) {
	r := newRig(t)
	cases := []struct {
		name   string
		method string
		path   string
		want   int
	}{
		{"GET on the selection collection", http.MethodGet, inbound.SessionTenantSelectionsPath, http.StatusMethodNotAllowed},
		{"PATCH on the selection collection", http.MethodPatch, inbound.SessionTenantSelectionsPath, http.StatusMethodNotAllowed},
		{"POST on the decision route", http.MethodPost, inbound.InternalTenantAdmissionsPath, http.StatusMethodNotAllowed},
		{"the memberships list, which has no use case yet", http.MethodGet, "/v1/session/memberships", http.StatusNotFound},
		{"a tenant-member path this context does not serve", http.MethodPost, "/v1/tenant/memberships", http.StatusNotFound},
		{"a sub-resource of a selection", http.MethodPost, inbound.SessionTenantSelectionsPath + "/1/renewals", http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, _ := r.do(tc.method, tc.path, nil)
			if resp.StatusCode != tc.want {
				t.Errorf("status %d, want %d", resp.StatusCode, tc.want)
			}
		})
	}
}

func TestNewHandlerRefusesAnIncompleteWiring(t *testing.T) {
	p := tenanttest.Paired(t)
	reg := newRegistry()
	clock := sk.NewFixedClock(p.Now)
	svc := newService(t, reg, clock)
	principals, admission := &stubPrincipals{}, &stubAdmission{}
	good := inbound.Options{MaxStaleness: time.Minute}

	cases := map[string]func() (*inbound.Handler, error){
		"no service":    func() (*inbound.Handler, error) { return inbound.NewHandler(nil, principals, admission, clock, good) },
		"no principals": func() (*inbound.Handler, error) { return inbound.NewHandler(svc, nil, admission, clock, good) },
		"no admission":  func() (*inbound.Handler, error) { return inbound.NewHandler(svc, principals, nil, clock, good) },
		"no clock":      func() (*inbound.Handler, error) { return inbound.NewHandler(svc, principals, admission, nil, good) },
		"unbounded staleness": func() (*inbound.Handler, error) {
			return inbound.NewHandler(svc, principals, admission, clock, inbound.Options{})
		},
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := build(); err == nil {
				t.Error("an incomplete wiring was accepted")
			}
		})
	}

	// Defaults are filled only for what is safe to default: the body bound and
	// the logger, never the staleness bound.
	handler, err := inbound.NewHandler(svc, principals, admission, clock, good)
	if err != nil || handler == nil {
		t.Fatalf("a complete wiring was refused: %v", err)
	}
}
