package inbound_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/cpointelligence/application"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The transport half of the CPO read pilot's isolation gate. The question these
// answer is the one this platform refuses to get wrong: can anything a caller
// writes choose which tenant it reads as?
//
// The pilot has no tenant-owned aggregate with a read route of its own and no
// command route: the station is a platform fact every tenant may read, and the
// tenant-owned watch is an overlay on it. So the proof is not "A's aggregate is
// 404 for B" but "A's overlay never appears on B's view", with identical
// identifiers under both tenants.

// The path segment is an assertion. When it disagrees with the admitted tenant,
// the request is refused — it is not helpfully rerouted to the admitted one.
func TestTenantIsolationPathTenantCannotSelectAnotherTenant(t *testing.T) {
	r := newRig(t)
	// The principal stays tenant A's. The caller writes tenant B in the path.
	for _, path := range []string{
		tenantStations(tenanttest.TenantBRaw) + "/" + sharedStationId,
		tenantStations(tenanttest.TenantBRaw) + "?limit=10",
	} {
		resp, raw := r.get(path)
		expectProblem(t, resp, raw, http.StatusForbidden, "not_admitted")
	}
	// A malformed or sentinel tenant in the path is refused the same way.
	for _, bogus := range []string{"global", "public", "platform", "tnt_notarealtenantidentifier", "PLATFORM"} {
		resp, raw := r.get(tenantStations(bogus) + "/" + sharedStationId)
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("path tenant %q: status %d, want 403 (%s)", bogus, resp.StatusCode, raw)
		}
	}
	// Nothing was read for any of them.
	if reads := r.platform.reads(); len(reads) != 0 {
		t.Errorf("a refused path reached the platform reader %d time(s)", len(reads))
	}
	if reads := r.watches.reads(); len(reads) != 0 {
		t.Errorf("a refused path reached the overlay reader %d time(s)", len(reads))
	}
}

// A tenant header is not read at all. Sending one changes nothing.
func TestTenantIsolationTenantHeadersAreIgnored(t *testing.T) {
	r := newRig(t)
	resp, raw := r.get(tenantStations(tenanttest.TenantARaw)+"/"+sharedStationId,
		[2]string{"X-Tenant-Id", tenanttest.TenantBRaw},
		[2]string{"X-Tenant", tenanttest.TenantBRaw},
		[2]string{"X-Forwarded-Tenant", tenanttest.TenantBRaw},
	)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	var view wireView
	mustJSON(t, raw, &view)
	if view.Overlay == nil || !view.Overlay.Watched {
		t.Fatalf("the headers moved the read off tenant A: %+v", view.Overlay)
	}
	reads := r.watches.reads()
	if len(reads) != 1 || !reads[0].Scope().Equal(r.pair.A.Scope) {
		t.Fatalf("the overlay was read for %+v, want tenant A only", reads)
	}
}

// Two tenants, identical watch identifiers on the identical platform station,
// over the wire: each sees exactly its own overlay on the same fact.
func TestTenantIsolationOverlayFollowsTheAdmittedTenantOnly(t *testing.T) {
	r := newRig(t)
	views := map[string]wireView{}
	bodies := map[string][]byte{}
	for _, who := range []tenanttest.Fixture{r.pair.A, r.pair.B} {
		r.principals.set(who.Principal, nil)
		resp, raw := r.get(tenantStations(who.Tenant.String()) + "/" + sharedStationId)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d: %s", who.Name, resp.StatusCode, raw)
		}
		var view wireView
		mustJSON(t, raw, &view)
		views[who.Name] = view
		bodies[who.Name] = raw
	}
	a, b := views[r.pair.A.Name], views[r.pair.B.Name]
	// Positive: A holds the active watch and sees it.
	if a.Overlay == nil || !a.Overlay.Watched || len(a.Overlay.Watches) != 2 {
		t.Fatalf("tenant A overlay = %+v", a.Overlay)
	}
	// Negative: B's identical watch id, disabled in B's own partition, never
	// lights up because A's is active; B's operator watch targets another
	// operator.
	if b.Overlay == nil || b.Overlay.Watched || len(b.Overlay.Watches) != 0 {
		t.Fatalf("tenant B overlay = %+v", b.Overlay)
	}
	// The platform fact is byte-identical under both tenants.
	sa, _ := json.Marshal(a.Station)
	sb, _ := json.Marshal(b.Station)
	if !bytes.Equal(sa, sb) {
		t.Fatal("the platform fact differs between tenants")
	}
	// Each overlay read carried exactly the requesting tenant.
	reads := r.watches.reads()
	if len(reads) != 2 || !reads[0].Scope().Equal(r.pair.A.Scope) || !reads[1].Scope().Equal(r.pair.B.Scope) {
		t.Fatalf("overlay reads = %+v", reads)
	}
	// No body repeats a tenant identity; the scope label is the kind only.
	for name, raw := range bodies {
		if strings.Contains(string(raw), "tnt_") || strings.Contains(string(raw), "TENANT#") {
			t.Errorf("%s: a tenant identity leaked into the view: %s", name, raw)
		}
	}

	// And the list: B's operator watch lights the other station, not A's.
	r.principals.set(r.pair.B.Principal, nil)
	resp, raw := r.get(tenantStations(tenanttest.TenantBRaw) + "?limit=10")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list B: status %d: %s", resp.StatusCode, raw)
	}
	var list wireList
	mustJSON(t, raw, &list)
	if list.Items[0].Overlay.Watched || !list.Items[1].Overlay.Watched || list.Items[1].Overlay.Watches[0].Target != "operator" {
		t.Fatalf("tenant B list overlays = %+v / %+v", list.Items[0].Overlay, list.Items[1].Overlay)
	}
}

// Every admission failure looks the same from outside: the client learns that it
// was refused, never which of the checks refused it.
func TestTenantIsolationEveryAdmissionNegativeIsRefusedIdentically(t *testing.T) {
	for _, path := range []string{
		tenantStations(tenanttest.TenantARaw) + "/" + sharedStationId,
		tenantStations(tenanttest.TenantARaw) + "?limit=10",
	} {
		var wantBody string
		for i, n := range tenanttest.Paired(t).Negatives() {
			t.Run(n.Name, func(t *testing.T) {
				r := newRig(t)
				r.principals.set(n.Principal, nil)
				r.admission.set(map[string]sk.AdmissionDecision{n.Principal.Subject: n.Admission}, nil)
				// Advance the clock the handler is actually holding.
				r.clock.Advance(n.At.Sub(r.clock.Now()))

				resp, raw := r.get(path)
				expectProblem(t, resp, raw, http.StatusForbidden, "not_admitted")
				if i == 0 {
					wantBody = string(raw)
					return
				}
				if string(raw) != wantBody {
					t.Errorf("refusal for %q differs from the others; it tells the caller which check failed", n.Name)
				}
				if reads := r.platform.reads(); len(reads) != 0 {
					t.Errorf("a refused admission reached the platform reader")
				}
			})
		}
	}
}

// A capability the membership does not carry is refused the same way a foreign
// tenant is: a caller must not be able to tell "you are not in this tenant"
// from "you are, but you lack cpo:read".
func TestTenantIsolationAMissingGrantIsRefusedLikeAForeignTenant(t *testing.T) {
	r := newRig(t)
	path := tenantStations(tenanttest.TenantARaw) + "/" + sharedStationId

	// Tenant B's principal, admitted to B, asserting A in the path.
	r.principals.set(r.pair.B.Principal, nil)
	resp, raw := r.get(path)
	foreign := expectProblem(t, resp, raw, http.StatusForbidden, "not_admitted")
	foreignBody := string(raw)

	// Tenant A's principal, admitted to A, with every grant but cpo:read.
	grants, err := sk.NewGrantSet("news:read", "editorial:review")
	if err != nil {
		t.Fatal(err)
	}
	withoutGrant := r.pair.A.Admission
	withoutGrant.TenantGrants = grants
	r.principals.set(r.pair.A.Principal, nil)
	r.admission.set(map[string]sk.AdmissionDecision{r.pair.A.Principal.Subject: withoutGrant}, nil)
	resp, raw = r.get(path)
	missing := expectProblem(t, resp, raw, http.StatusForbidden, "not_admitted")

	if foreign != missing || foreignBody != string(raw) {
		t.Errorf("a missing grant and a foreign tenant are distinguishable: %q vs %q", foreignBody, raw)
	}
	if reads := r.platform.reads(); len(reads) != 0 {
		t.Errorf("a refused request reached the platform reader %d time(s)", len(reads))
	}
	if reads := r.watches.reads(); len(reads) != 0 {
		t.Errorf("a refused request reached the overlay reader %d time(s)", len(reads))
	}
}

func TestTenantIsolationAnUnverifiedPrincipalNeverReachesAdmission(t *testing.T) {
	r := newHarnessRig(t)
	r.principals.set(sk.Principal{}, errors.New("token verification failed"))
	for _, path := range []string{
		tenantStations(tenanttest.TenantARaw) + "/" + sharedStationId,
		tenantStations(tenanttest.TenantARaw) + "?limit=10",
		platformStations + "/" + sharedStationId,
		platformStations + "?limit=10",
	} {
		resp, raw := r.get(path)
		p := expectProblem(t, resp, raw, http.StatusUnauthorized, "unauthenticated")
		if p.Message != "the request carries no verified principal" {
			t.Errorf("%s: message = %q", path, p.Message)
		}
	}
	if asked := r.admission.askedTenants(); len(asked) != 0 {
		t.Errorf("an unverified principal reached tenant management: %v", asked)
	}
	if r.platformContexts.consulted() != 0 {
		t.Error("an unverified principal reached the harness seam")
	}
	if reads := r.platform.reads(); len(reads) != 0 {
		t.Errorf("an unverified principal reached the platform reader %d time(s)", len(reads))
	}
}

func TestTenantIsolationADeniedAdmissionNeverReachesAPort(t *testing.T) {
	r := newRig(t)
	r.admission.set(nil, errors.New("not a member"))
	for _, path := range []string{
		tenantStations(tenanttest.TenantARaw) + "/" + sharedStationId,
		tenantStations(tenanttest.TenantARaw) + "?limit=10",
	} {
		resp, raw := r.get(path)
		expectProblem(t, resp, raw, http.StatusForbidden, "not_admitted")
	}
	if reads := r.platform.reads(); len(reads) != 0 {
		t.Errorf("a denied admission reached the platform reader %d time(s)", len(reads))
	}
	if reads := r.watches.reads(); len(reads) != 0 {
		t.Errorf("a denied admission reached the overlay reader %d time(s)", len(reads))
	}
}

// A system context confers nothing on a tenant route, and a tenant context
// confers nothing on a platform route. The tenant routes never consult the
// harness seam, so a system context cannot arrive there at all; the use case
// refuses one it is handed in-process, because a system context holds no
// membership and so no grant.
func TestTenantIsolationSystemAndTenantContextsDoNotCrossRouteFamilies(t *testing.T) {
	r := newHarnessRig(t)

	// The tenant routes, with the seam wired and eager: never consulted.
	for _, path := range []string{
		tenantStations(tenanttest.TenantARaw) + "/" + sharedStationId,
		tenantStations(tenanttest.TenantARaw) + "?limit=10",
	} {
		if resp, raw := r.get(path); resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d: %s", path, resp.StatusCode, raw)
		}
	}
	if r.platformContexts.consulted() != 0 {
		t.Error("a tenant route consulted the platform context seam")
	}
	for _, read := range r.watches.reads() {
		if read.IsSystem() || !read.Scope().IsTenant() {
			t.Errorf("an overlay read carried a non-tenant context: %+v", read)
		}
	}

	// The system context, handed to the tenant use case in-process, is refused.
	if _, err := r.queries.StationForTenant(context.Background(), r.pair.Platform.Context, sharedStationId); !errors.Is(err, application.ErrForbidden) {
		t.Errorf("a system context on the tenant use case: %v, want %v", err, application.ErrForbidden)
	}

	// The platform routes, when the seam yields a tenant context: refused
	// before any port is touched.
	before := len(r.platform.reads())
	tenantSeam := &stubPlatformContexts{ctx: r.pair.A.Context}
	seamed := build(t, tenantSeam, tenantSeam)
	for _, path := range []string{platformStations + "/" + sharedStationId, platformStations + "?limit=10"} {
		resp, raw := seamed.get(path)
		expectProblem(t, resp, raw, http.StatusForbidden, "not_admitted")
	}
	if len(seamed.platform.reads()) != 0 || len(r.platform.reads()) != before {
		t.Error("a tenant context on a platform route reached the platform reader")
	}
	// A seam that fails is the same refusal.
	failing := &stubPlatformContexts{err: errors.New("no system actor for this request")}
	seamed = build(t, failing, failing)
	resp, raw := seamed.get(platformStations + "?limit=10")
	expectProblem(t, resp, raw, http.StatusForbidden, "not_admitted")
}
