package editorial_test

import (
	"errors"
	"net/http"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The transport half of the release gate. The question these answer is the one
// the study got wrong and this platform does not: can anything a caller writes
// choose which tenant it acts as?

// The path segment is an assertion. When it disagrees with the admitted tenant,
// the request is refused — it is not helpfully rerouted to the admitted one.
func TestTenantIsolationPathTenantCannotSelectAnotherTenant(t *testing.T) {
	r := newRig(t)
	created := r.draft(tenanttest.TenantARaw)
	id := created["articleId"].(string)

	// The principal stays tenant A's. The caller writes tenant B in the path.
	resp, raw := r.do(http.MethodGet, "/v1/tenants/"+tenanttest.TenantBRaw+"/articles/"+id, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status %d, want 403 (%s)", resp.StatusCode, raw)
	}
	if code := problemCode(t, raw); code != "not_admitted" {
		t.Errorf("code = %q, want not_admitted", code)
	}

	// A malformed or sentinel tenant in the path is refused the same way.
	for _, bogus := range []string{"global", "public", "platform", "tnt_notarealtenantidentifier"} {
		resp, raw := r.do(http.MethodGet, "/v1/tenants/"+bogus+"/articles/"+id, nil)
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("path tenant %q: status %d, want 403 (%s)", bogus, resp.StatusCode, raw)
		}
	}
}

// A tenant header is not read at all. Sending one changes nothing.
func TestTenantIsolationTenantHeadersAreIgnored(t *testing.T) {
	r := newRig(t)

	resp, raw := r.do(http.MethodPost, r.articlesPath(tenanttest.TenantARaw), map[string]any{
		"articleId": "", "headline": "Charging corridor opens",
		"body": "The corridor spans four provinces.", "locale": "en", "actorId": "editor-17",
	},
		[2]string{"X-Tenant-Id", tenanttest.TenantBRaw},
		[2]string{"X-Tenant", tenanttest.TenantBRaw},
		[2]string{"X-Forwarded-Tenant", tenanttest.TenantBRaw},
	)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}

	// The row landed in tenant A's partition, and nothing landed in B's.
	aPending, err := r.repo.PendingOutbox(r.pair.A.Scope)
	if err != nil {
		t.Fatalf("PendingOutbox A: %v", err)
	}
	bPending, err := r.repo.PendingOutbox(r.pair.B.Scope)
	if err != nil {
		t.Fatalf("PendingOutbox B: %v", err)
	}
	if len(aPending) != 1 || len(bPending) != 0 {
		t.Fatalf("headers moved the write: A has %d facts, B has %d", len(aPending), len(bPending))
	}
}

// Two tenants, the same article id, over the wire.
func TestTenantIsolationTwoTenantsHoldTheSameArticleIdOverHttp(t *testing.T) {
	r := newRig(t)

	created := map[string]string{}
	for _, who := range []tenanttest.Fixture{r.pair.A, r.pair.B} {
		r.principals.principal = who.Principal
		resp, raw := r.do(http.MethodPost, r.articlesPath(who.Tenant.String()), map[string]any{
			"articleId": "art_2m9q4x7k3b8vn5htgpr61z",
			"headline":  "Headline for " + who.Name,
			"body":      "Body for " + who.Name,
			"locale":    "en",
			"actorId":   "editor-" + who.Name,
		})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("%s draft: %d %s", who.Name, resp.StatusCode, raw)
		}
		var out map[string]any
		mustJSON(t, raw, &out)
		created[who.Name] = out["articleId"].(string)
	}
	if created[r.pair.A.Name] != created[r.pair.B.Name] {
		t.Fatal("the two tenants did not end up with the same article id; the test is vacuous")
	}

	for _, who := range []tenanttest.Fixture{r.pair.A, r.pair.B} {
		r.principals.principal = who.Principal
		resp, raw := r.do(http.MethodGet, r.articlesPath(who.Tenant.String())+"/"+created[who.Name], nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s read: %d %s", who.Name, resp.StatusCode, raw)
		}
		var view struct {
			Headline string `json:"headline"`
		}
		mustJSON(t, raw, &view)
		if want := "Headline for " + who.Name; view.Headline != want {
			t.Errorf("%s read %q, want %q — content crossed the tenant boundary", who.Name, view.Headline, want)
		}
	}
}

// Every admission failure looks the same from outside: the client learns that it
// was refused, never which of the checks refused it.
func TestTenantIsolationEveryAdmissionNegativeIsRefusedIdentically(t *testing.T) {
	var (
		wantStatus int
		wantBody   string
	)
	for i, n := range tenanttest.Paired(t).Negatives() {
		t.Run(n.Name, func(t *testing.T) {
			r := newRig(t)
			r.principals.principal = n.Principal
			r.admission.bySubject = map[string]sk.AdmissionDecision{n.Principal.Subject: n.Admission}
			// Advance the clock the handler is actually holding; replacing the
			// field would leave the handler on the original instant and quietly
			// turn the "stale" case into a fresh one.
			r.clock.Advance(n.At.Sub(r.clock.Now()))

			resp, raw := r.do(http.MethodGet, r.articlesPath(tenanttest.TenantARaw)+"/art_2m9q4x7k3b8vn5htgpr61z", nil)
			if resp.StatusCode != http.StatusForbidden {
				t.Fatalf("status %d, want 403 (%s)", resp.StatusCode, raw)
			}
			if code := problemCode(t, raw); code != "not_admitted" {
				t.Errorf("code = %q, want not_admitted", code)
			}
			if i == 0 {
				wantStatus, wantBody = resp.StatusCode, string(raw)
				return
			}
			if resp.StatusCode != wantStatus || string(raw) != wantBody {
				t.Errorf("refusal for %q differs from the others; it tells the caller which check failed", n.Name)
			}
		})
	}
}

func TestTenantIsolationAnUnverifiedPrincipalNeverReachesAdmission(t *testing.T) {
	r := newRig(t)
	r.principals.err = errors.New("token verification failed")

	resp, raw := r.do(http.MethodGet, r.articlesPath(tenanttest.TenantARaw)+"/art_2m9q4x7k3b8vn5htgpr61z", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status %d, want 401 (%s)", resp.StatusCode, raw)
	}
	if len(r.admission.asked) != 0 {
		t.Error("an unverified principal reached tenant management")
	}
}

func TestTenantIsolationADeniedAdmissionNeverReachesTheUseCase(t *testing.T) {
	r := newRig(t)
	r.admission.err = errors.New("not a member")

	resp, raw := r.do(http.MethodPost, r.articlesPath(tenanttest.TenantARaw), map[string]any{
		"headline": "h", "body": "b", "locale": "en", "actorId": "e"})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status %d, want 403 (%s)", resp.StatusCode, raw)
	}
	if len(r.repo.Rows()) != 0 {
		t.Errorf("a denied admission produced %d stored rows", len(r.repo.Rows()))
	}
}
