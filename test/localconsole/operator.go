package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/inbound"
)

// The operator is established through ADR-0029's local development credential
// class: a signed token naming a subject and a session and nothing else. It
// confers no authority. Which tenant that subject may act in, and with which
// grants, is Tenant Management's answer on every request.
//
// The console keeps the token in an HttpOnly cookie and copies it to the
// Authorization header the verifier reads, so the routes see exactly what they
// would see from any client. The console never reads the token's contents.

const (
	cookieName      = "localconsole_operator"
	tenantCookie    = "localconsole_tenant"
	sessionLifetime = inbound.LocalTokenMaxLifetime
)

// operators mints and carries the operator's credential.
type operators struct {
	key      []byte
	subjects []string
	tenants  []string
	clock    func() time.Time
}

func newOperators(key []byte, subjects, tenants []string, clock func() time.Time) *operators {
	return &operators{key: key, subjects: subjects, tenants: tenants, clock: clock}
}

// credential returns the Authorization header value for this request, or "".
func (o *operators) credential(r *http.Request) string {
	c, err := r.Cookie(cookieName)
	if err != nil || c.Value == "" {
		return ""
	}
	return inbound.LocalTokenScheme + " " + c.Value
}

// subject returns the subject the operator picked, as the banner shows it, or
// "". The journal remembers a command under it; a replay mints a credential
// for it.
func (o *operators) subject(r *http.Request) string {
	if o.credential(r) == "" {
		return ""
	}
	c, err := r.Cookie(cookieName + "_subject")
	if err != nil {
		return ""
	}
	return c.Value
}

// sign mints a local development credential for a subject the console was
// started with: a signed token naming the subject and a fresh session.
func (o *operators) sign(subject string) (string, error) {
	if !contains(o.subjects, subject) {
		return "", errors.New("localconsole: not a subject this console was started with")
	}
	return inbound.SignLocalDevelopmentToken(o.key, subject, newSessionId(), o.clock(), sessionLifetime)
}

// mint is sign as the Authorization header value a route reads, for a
// replay, which has no cookie to carry one.
func (o *operators) mint(subject string) (string, error) {
	token, err := o.sign(subject)
	if err != nil {
		return "", err
	}
	return inbound.LocalTokenScheme + " " + token, nil
}

// tenant returns the tenant the operator chose to act in. It is a navigation
// choice only: every route re-derives the tenant from admission.
func (o *operators) tenant(r *http.Request) string {
	c, err := r.Cookie(tenantCookie)
	if err != nil {
		return ""
	}
	return c.Value
}

// asHeaderMiddleware copies the cookie to the header the verifier reads. It
// does not verify anything; the verifier behind it does.
func (o *operators) asHeaderMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			if credential := o.credential(r); credential != "" {
				r.Header.Set("Authorization", credential)
			}
		}
		next.ServeHTTP(w, r)
	})
}

type operatorView struct {
	Selected bool
	Subject  string
	Tenant   string
	Subjects []string
	Tenants  []string
}

// view says who is acting, for the banner. The subject shown is the one the
// operator picked, kept in a second cookie; the credential itself is opaque
// to the console.
func (o *operators) view(r *http.Request, _ time.Time) operatorView {
	v := operatorView{Subjects: o.subjects, Tenants: o.tenants, Tenant: o.tenant(r)}
	if c, err := r.Cookie(cookieName + "_subject"); err == nil && c.Value != "" && o.credential(r) != "" {
		v.Selected, v.Subject = true, c.Value
	}
	return v
}

func (c *Console) operatorPage(w http.ResponseWriter, r *http.Request) {
	c.render(w, r, http.StatusOK, "operator", page{Title: "Operator"})
}

// selectOperator mints a credential for the chosen subject. The subject must
// be one the console was started with: the console is not an identity provider
// and does not accept a subject typed into a form.
func (c *Console) selectOperator(w http.ResponseWriter, r *http.Request) {
	values, err := form(r)
	if err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	subject, tenant := values.Get("subject"), values.Get("tenant")
	if !contains(c.operators.subjects, subject) || !contains(c.operators.tenants, tenant) {
		c.render(w, r, http.StatusBadRequest, "operator", page{Title: "Operator", Data: "Pick a subject and a tenant the console was started with."})
		return
	}
	token, err := c.operators.sign(subject)
	if err != nil {
		http.Error(w, "the credential could not be minted", http.StatusInternalServerError)
		return
	}
	secure := r.TLS != nil
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode, MaxAge: int(sessionLifetime.Seconds())})
	http.SetCookie(w, &http.Cookie{Name: cookieName + "_subject", Value: subject, Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode, MaxAge: int(sessionLifetime.Seconds())})
	http.SetCookie(w, &http.Cookie{Name: tenantCookie, Value: tenant, Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteStrictMode, MaxAge: int(sessionLifetime.Seconds())})
	// The switcher shows Tenant Management's answer for the choice just made.
	http.Redirect(w, r, "/session", http.StatusSeeOther)
}

func (c *Console) clearOperator(w http.ResponseWriter, r *http.Request) {
	for _, name := range []string{cookieName, cookieName + "_subject", tenantCookie} {
		http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: "/", HttpOnly: true, MaxAge: -1})
	}
	http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func newSessionId() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "ses-" + hex.EncodeToString(b[:])
}

// splitList reads a comma-separated configuration value.
func splitList(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}
