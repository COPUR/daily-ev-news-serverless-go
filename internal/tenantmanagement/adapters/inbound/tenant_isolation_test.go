package inbound_test

import (
	"net/http"
	"sort"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The transport half of the release gate for the context that answers
// admission itself. The question these answer is the one every other context
// depends on: can anything a caller writes obtain a tenant it holds no
// membership of, and does every refusal look the same from outside?

// A membership binds one subject to one tenant. Tenant A's member selecting
// tenant B is refused on both routes, and B's member reaches B but not A.
func TestTenantIsolationAMembershipInTenantAAdmitsNothingInTenantB(t *testing.T) {
	r := newRig(t)
	seed(t, r.reg, r.pair.B.Tenant, r.pair.B.Principal.Subject)

	if resp, raw := r.selectTenant(tenanttest.TenantARaw, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("A selecting A: %d %s", resp.StatusCode, raw)
	}
	resp, raw := r.selectTenant(tenanttest.TenantBRaw, nil)
	assertRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")

	if resp, raw := r.decide(r.pair.A.Principal.Subject, tenanttest.TenantARaw); resp.StatusCode != http.StatusOK {
		t.Fatalf("decision A/A: %d %s", resp.StatusCode, raw)
	}
	resp, raw = r.decide(r.pair.A.Principal.Subject, tenanttest.TenantBRaw)
	assertRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")

	r.principals.set(r.pair.B.Principal, nil)
	if resp, raw := r.selectTenant(tenanttest.TenantBRaw, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("B selecting B: %d %s", resp.StatusCode, raw)
	}
	resp, raw = r.selectTenant(tenanttest.TenantARaw, nil)
	assertRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")
}

// The same subject holding a membership in both tenants is two memberships:
// each selection answers with the grants and version of the tenant selected,
// and never with the other's.
func TestTenantIsolationTheSameSubjectInTwoTenantsIsTwoMemberships(t *testing.T) {
	r := newRig(t)
	subject := r.pair.A.Principal.Subject
	scopeB := seed(t, r.reg, r.pair.B.Tenant, subject)

	narrowed, err := membershipWith(t, scopeB, subject).ChangeGrants(mustGrants(t, "news:read"))
	if err != nil {
		t.Fatal(err)
	}
	r.reg.mutate(func(reg *registry) { reg.memberships[membershipKey(scopeB, subject)] = narrowed })

	resp, raw := r.selectTenant(tenanttest.TenantARaw, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("select A: %d %s", resp.StatusCode, raw)
	}
	var inA selectionResult
	mustStrictJSON(t, raw, &inA)

	resp, raw = r.selectTenant(tenanttest.TenantBRaw, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("select B: %d %s", resp.StatusCode, raw)
	}
	var inB selectionResult
	mustStrictJSON(t, raw, &inB)

	if inA.TenantId != tenanttest.TenantARaw || inB.TenantId != tenanttest.TenantBRaw {
		t.Fatalf("tenants: A answered %q, B answered %q", inA.TenantId, inB.TenantId)
	}
	if inA.MembershipVersion != 1 || inB.MembershipVersion != 2 {
		t.Errorf("versions: A %d B %d — one tenant's membership answered for the other", inA.MembershipVersion, inB.MembershipVersion)
	}
	if len(inA.Grants) != len(tenanttest.FullGrants) || len(inB.Grants) != 1 || inB.Grants[0] != "news:read" {
		t.Errorf("grants crossed the tenant boundary: A %v, B %v", inA.Grants, inB.Grants)
	}

	resp, raw = r.decide(subject, tenanttest.TenantBRaw)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("decision B: %d %s", resp.StatusCode, raw)
	}
	var body decisionBody
	mustStrictJSON(t, raw, &body)
	if body.TenantId != tenanttest.TenantBRaw || body.MembershipVersion != 2 || len(body.Grants) != 1 {
		t.Errorf("the decision for B carries A's membership: %+v", body)
	}
}

// Every negative the paired fixtures define, realised as this context's own
// records, is refused. Each verified-principal negative is the same 403 with a
// byte-identical body; the one negative whose principal was never verified is
// the 401 the design maps it to. Neither says which check refused.
func TestTenantIsolationEverySelectionNegativeIsRefusedIdentically(t *testing.T) {
	type negative struct {
		name       string
		build      func(t *testing.T) *rig
		tenant     string
		wantStatus int
		wantCode   string
	}
	cases := []negative{
		{"missing", func(t *testing.T) *rig {
			r := newRig(t)
			key := membershipKey(r.scopeA, r.pair.A.Principal.Subject)
			r.reg.mutate(func(reg *registry) { delete(reg.memberships, key) })
			return r
		}, tenanttest.TenantARaw, http.StatusForbidden, "not_admitted"},
		{"forged", func(t *testing.T) *rig {
			r := newRig(t)
			forged := r.pair.A.Principal
			forged.Verified = false
			r.principals.set(forged, nil)
			return r
		}, tenanttest.TenantARaw, http.StatusUnauthorized, "unauthenticated"},
		{"stale", func(t *testing.T) *rig {
			// The service decided at the fixtures' instant; the transport
			// checks after the staleness bound has passed.
			return newRigWithClocks(t, 0, tenanttest.AdmissionStaleness+time.Second)
		}, tenanttest.TenantARaw, http.StatusForbidden, "not_admitted"},
		{"suspended", func(t *testing.T) *rig {
			r := newRig(t)
			r.reg.mutate(func(reg *registry) {
				reg.accounts[r.scopeA.String()] = suspendedAccount(t, r.scopeA, reg.accounts[r.scopeA.String()])
			})
			return r
		}, tenanttest.TenantARaw, http.StatusForbidden, "not_admitted"},
		{"wrong-placement", func(t *testing.T) *rig {
			r := newRig(t)
			elsewhere := r.pair.A.Principal
			elsewhere.Placement = tenanttest.CellSecondary
			r.principals.set(elsewhere, nil)
			return r
		}, tenanttest.TenantARaw, http.StatusForbidden, "not_admitted"},
		{"mixed-scope", func(t *testing.T) *rig {
			r := newRig(t)
			seed(t, r.reg, r.pair.B.Tenant, r.pair.B.Principal.Subject)
			return r
		}, tenanttest.TenantBRaw, http.StatusForbidden, "not_admitted"},
	}

	var forbiddenBody string
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := tc.build(t)
			resp, raw := r.selectTenant(tc.tenant, nil)
			assertRefusal(t, resp, raw, tc.wantStatus, tc.wantCode)
			if resp.StatusCode != http.StatusForbidden {
				return
			}
			if forbiddenBody == "" {
				forbiddenBody = string(raw)
				return
			}
			if string(raw) != forbiddenBody {
				t.Errorf("refusal for %q differs from the others; it tells the caller which check failed", tc.name)
			}
		})
	}
}

// The decision route relays only what the kernel would accept. A decision
// that is missing, unadmitted, stale, for a tenant in any state but active,
// for another subject or for another tenant is one refusal, and the same one.
func TestTenantIsolationTheDecisionRouteNeverRelaysWhatTheKernelRefuses(t *testing.T) {
	r := newRig(t)
	good := r.pair.A.Admission

	variant := func(mutate func(*sk.AdmissionDecision)) sk.AdmissionDecision {
		d := good
		mutate(&d)
		return d
	}
	variants := map[string]sk.AdmissionDecision{
		"missing":    {},
		"unadmitted": variant(func(d *sk.AdmissionDecision) { d.Admitted = false }),
		"stale": variant(func(d *sk.AdmissionDecision) {
			d.DecidedAt = r.pair.Now.Add(-(tenanttest.AdmissionStaleness + time.Second))
		}),
		"dated in the future":          variant(func(d *sk.AdmissionDecision) { d.DecidedAt = r.pair.Now.Add(time.Minute) }),
		"suspended":                    variant(func(d *sk.AdmissionDecision) { d.Lifecycle = sk.LifecycleSuspended }),
		"offboarding":                  variant(func(d *sk.AdmissionDecision) { d.Lifecycle = sk.LifecycleOffboarding }),
		"provisioning":                 variant(func(d *sk.AdmissionDecision) { d.Lifecycle = sk.LifecycleProvisioning }),
		"mixed-scope: another subject": variant(func(d *sk.AdmissionDecision) { d.Subject = r.pair.B.Principal.Subject }),
		"another tenant's decision":    variant(func(d *sk.AdmissionDecision) { d.Tenant = r.pair.B.Tenant }),
		"no tenant":                    variant(func(d *sk.AdmissionDecision) { d.Tenant = sk.TenantId{} }),
		"no membership version":        variant(func(d *sk.AdmissionDecision) { d.MembershipVersion = 0 }),
	}
	names := make([]string, 0, len(variants))
	for name := range variants {
		names = append(names, name)
	}
	sort.Strings(names)

	var wantBody string
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			r.admission.use(&stubAdmission{decision: variants[name]})
			resp, raw := r.decide(r.pair.A.Principal.Subject, tenanttest.TenantARaw)
			assertRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")
			if wantBody == "" {
				wantBody = string(raw)
				return
			}
			if string(raw) != wantBody {
				t.Errorf("refusal for %q differs from the others", name)
			}
		})
	}

	// The refusals above are the guard and not a broken route: the decision
	// the fixtures call good is relayed.
	r.admission.use(&stubAdmission{decision: good})
	if resp, raw := r.decide(r.pair.A.Principal.Subject, tenanttest.TenantARaw); resp.StatusCode != http.StatusOK {
		t.Fatalf("a usable decision was refused: %d %s", resp.StatusCode, raw)
	}
}

func TestTenantIsolationAMissingPrincipalIs401AndNeverReachesAdmission(t *testing.T) {
	r := newRig(t)
	r.principals.set(sk.Principal{}, httpauth.ErrNoVerifiedPrincipal)

	resp, raw := r.selectTenant(tenanttest.TenantARaw, nil)
	assertRefusal(t, resp, raw, http.StatusUnauthorized, "unauthenticated")
	if n := r.reg.loadCount(); n != 0 {
		t.Errorf("an unverified request reached Tenant Management's ports %d time(s)", n)
	}
}

// A platform or system context has no membership and cannot select a tenant.
// The platform fixture carries no principal at all, so it is unauthenticated;
// an allowlisted service acting as a subject is verified but is nobody's
// member, and the allowlist that admits it as a service admits it to nothing
// here.
func TestTenantIsolationAPlatformOrSystemPrincipalCannotSelectATenant(t *testing.T) {
	r := newRig(t)

	r.principals.set(r.pair.Platform.Principal, nil)
	resp, raw := r.selectTenant(tenanttest.TenantARaw, nil)
	assertRefusal(t, resp, raw, http.StatusUnauthorized, "unauthenticated")
	if n := r.reg.loadCount(); n != 0 {
		t.Errorf("the platform fixture reached the ports %d time(s)", n)
	}

	for _, service := range []sk.SystemService{sk.ServiceScheduler, sk.ServiceReconciler, sk.ServiceOutboxRelay} {
		r.principals.set(sk.Principal{Subject: string(service), SessionId: "ses-system", Verified: true, Placement: tenanttest.CellPrimary}, nil)
		resp, raw := r.selectTenant(tenanttest.TenantARaw, nil)
		assertRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")

		resp, raw = r.decide(string(service), tenanttest.TenantARaw)
		assertRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")
	}
}

// A tenant header is not read at all. The body's tenantId is the question
// asked, and the only value that reaches admission.
func TestTenantIsolationTenantHeadersAreIgnored(t *testing.T) {
	r := newRig(t)
	seed(t, r.reg, r.pair.B.Tenant, r.pair.B.Principal.Subject)
	naming := [][2]string{
		{"X-Tenant-Id", tenanttest.TenantBRaw},
		{"X-Tenant", tenanttest.TenantBRaw},
		{"X-Forwarded-Tenant", tenanttest.TenantBRaw},
	}

	resp, raw := r.selectTenant(tenanttest.TenantARaw, nil, naming...)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	var out selectionResult
	mustStrictJSON(t, raw, &out)
	if out.TenantId != tenanttest.TenantARaw {
		t.Errorf("a header moved the selection to %q", out.TenantId)
	}

	naming[0][1], naming[1][1], naming[2][1] = tenanttest.TenantARaw, tenanttest.TenantARaw, tenanttest.TenantARaw
	resp, raw = r.selectTenant(tenanttest.TenantBRaw, nil, naming...)
	assertRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")
}

func mustGrants(t *testing.T, grants ...sk.Grant) sk.GrantSet {
	t.Helper()
	set, err := sk.NewGrantSet(grants...)
	if err != nil {
		t.Fatal(err)
	}
	return set
}

// An active account under an identifier the DATA-16 ledger tombstoned is the
// same flat 403 on both routes as any other refusal, so a caller learns
// nothing about the ledger; Tenant B, whose identifier is only reserved, is
// admitted beside it.
func TestTenantIsolationATombstonedIdIsRefusedLikeAnyOtherRefusal(t *testing.T) {
	r := newRig(t)
	seed(t, r.reg, r.pair.B.Tenant, r.pair.B.Principal.Subject)
	r.reg.mutate(func(reg *registry) { reg.tombstoned[r.scopeA.String()] = true })

	resp, raw := r.selectTenant(tenanttest.TenantARaw, nil)
	assertRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")
	resp, raw = r.decide(r.pair.A.Principal.Subject, tenanttest.TenantARaw)
	assertRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")

	if resp, raw := r.decide(r.pair.B.Principal.Subject, tenanttest.TenantBRaw); resp.StatusCode != http.StatusOK {
		t.Fatalf("tenant B beside a tombstoned tenant A: %d %s", resp.StatusCode, raw)
	}
}
