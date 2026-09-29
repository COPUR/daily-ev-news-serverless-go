package inbound_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// The administration ports over the same registry the admission fakes use, so
// that one seed serves both families and a test cannot accidentally prove
// something about a second copy of the records.

type adminAccounts struct{ *registry }
type adminMemberships struct{ *registry }

func (a adminAccounts) Load(ctx context.Context, scope sk.DataScope) (domain.TenantAccount, error) {
	return accounts{a.registry}.Load(ctx, scope)
}

func (a adminAccounts) List(_ context.Context, scope sk.DataScope, page application.PageRequest) (application.AccountPage, error) {
	if scope.Validate() != nil || !scope.IsPlatform() {
		return application.AccountPage{}, application.ErrScopeMismatch
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	keys := make([]string, 0, len(a.accounts))
	for key := range a.accounts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	items := make([]application.AccountSummary, 0, len(keys))
	for _, key := range keys {
		if page.Cursor != "" && key <= page.Cursor {
			continue
		}
		items = append(items, application.AccountSummaryOf(a.accounts[key]))
	}
	return application.AccountPage{Items: items}, nil
}

func (a adminAccounts) Save(_ context.Context, scope sk.DataScope, account domain.TenantAccount, expectedTenantEpoch uint64) error {
	if !account.Scope().Equal(scope) {
		return application.ErrScopeMismatch
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	stored, ok := a.accounts[scope.String()]
	if !ok {
		return application.ErrTenantNotFound
	}
	if stored.TenantEpoch() != expectedTenantEpoch {
		return application.ErrVersionConflict
	}
	a.accounts[scope.String()] = account
	return nil
}

func (m adminMemberships) Load(ctx context.Context, scope sk.DataScope, subject string) (domain.TenantMembership, error) {
	return memberships{m.registry}.Load(ctx, scope, subject)
}

func (m adminMemberships) List(_ context.Context, scope sk.DataScope, _ application.PageRequest) (application.MembershipPage, error) {
	prefix := scope.String() + "|"
	m.mu.Lock()
	defer m.mu.Unlock()
	keys := make([]string, 0, len(m.memberships))
	for key := range m.memberships {
		if strings.HasPrefix(key, prefix) {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	items := make([]application.MembershipSummary, 0, len(keys))
	for _, key := range keys {
		items = append(items, application.MembershipSummaryOf(m.memberships[key]))
	}
	return application.MembershipPage{Items: items}, nil
}

func (m adminMemberships) Create(_ context.Context, scope sk.DataScope, membership domain.TenantMembership) error {
	if !membership.Scope().Equal(scope) {
		return application.ErrScopeMismatch
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := membershipKey(scope, membership.Subject())
	if _, exists := m.memberships[key]; exists {
		return application.ErrMembershipExists
	}
	m.memberships[key] = membership
	return nil
}

func (m adminMemberships) Save(_ context.Context, scope sk.DataScope, membership domain.TenantMembership, expectedVersion uint64) error {
	if !membership.Scope().Equal(scope) {
		return application.ErrScopeMismatch
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := membershipKey(scope, membership.Subject())
	stored, ok := m.memberships[key]
	if !ok {
		return application.ErrMembershipNotFound
	}
	if stored.Version() != expectedVersion {
		return application.ErrVersionConflict
	}
	m.memberships[key] = membership
	return nil
}

// stubPlatformContexts is the seam a composition root wires. A nil source is
// the default in every deployable and is tested separately.
type stubPlatformContexts struct {
	ctx sk.TenantContext
	err error
}

func (s *stubPlatformContexts) PlatformContext(_ *http.Request, principal sk.Principal) (sk.TenantContext, error) {
	if s.err != nil {
		return sk.TenantContext{}, s.err
	}
	if !principal.Verified || principal.Subject == "" {
		return sk.TenantContext{}, application.ErrUnverifiedPrincipal
	}
	return s.ctx, nil
}

type adminRig struct {
	t          *testing.T
	server     *httptest.Server
	reg        *registry
	principals *stubPrincipals
	contexts   *stubPlatformContexts
	pair       tenanttest.Pair
	scopeA     sk.DataScope
	scopeB     sk.DataScope
}

func newAdminRig(t *testing.T) *adminRig { return newAdminRigWith(t, platformSeam(t)) }

func platformSeam(t *testing.T) *stubPlatformContexts {
	t.Helper()
	ctx, err := sk.NewSystemTenantContext(sk.ServiceReconciler, sk.PlatformScope())
	if err != nil {
		t.Fatal(err)
	}
	return &stubPlatformContexts{ctx: ctx}
}

func newAdminRigWith(t *testing.T, contexts *stubPlatformContexts) *adminRig {
	t.Helper()
	return newAdminRigLogging(t, contexts, io.Discard)
}

// newAdminRigLogging is newAdminRigWith with the handler's JSON log written to
// logs.
func newAdminRigLogging(t *testing.T, contexts *stubPlatformContexts, logs io.Writer) *adminRig {
	t.Helper()
	p := tenanttest.Paired(t)
	reg := newRegistry()
	scopeA := seed(t, reg, p.A.Tenant, p.A.Principal.Subject)
	scopeB := seed(t, reg, p.B.Tenant, p.B.Principal.Subject)

	svc, err := application.NewAdministrationService(adminAccounts{reg}, adminMemberships{reg}, placements{reg}, entitlements{reg})
	if err != nil {
		t.Fatal(err)
	}
	principals := &stubPrincipals{principal: p.A.Principal}
	opts := inbound.AdministrationOptions{Logger: slog.New(slog.NewJSONHandler(logs, nil))}
	if contexts != nil {
		opts.Contexts = contexts
	}
	handler, err := inbound.NewAdministrationHandler(svc, principals, opts)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle(inbound.PlatformTenantsPath, handler.PlatformRoutes())
	mux.Handle(inbound.PlatformTenantsPath+"/", handler.PlatformRoutes())
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	return &adminRig{t: t, server: server, reg: reg, principals: principals, contexts: contexts, pair: p, scopeA: scopeA, scopeB: scopeB}
}

func (r *adminRig) do(method, path string, body any) (*http.Response, []byte) {
	r.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			r.t.Fatal(err)
		}
		reader = strings.NewReader(string(raw))
	}
	req, err := http.NewRequest(method, r.server.URL+path, reader)
	if err != nil {
		r.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := r.server.Client().Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		r.t.Fatal(err)
	}
	return resp, raw
}

func (r *adminRig) tenantPath(tenant string) string {
	return inbound.PlatformTenantsPath + "/" + tenant
}

type adminAccountBody struct {
	TenantId            string   `json:"tenantId"`
	State               string   `json:"state"`
	KernelLifecycle     string   `json:"kernelLifecycle"`
	MayAdmit            bool     `json:"mayAdmit"`
	TenantEpoch         uint64   `json:"tenantEpoch"`
	RecoveryAuthEpoch   uint64   `json:"recoveryAuthEpoch"`
	LastReceiptSequence uint64   `json:"lastReceiptSequence"`
	Regions             []string `json:"regions"`
}

type adminTenantBody struct {
	Account   adminAccountBody `json:"account"`
	Placement *struct {
		Cell   string `json:"cell"`
		Region string `json:"region"`
		State  string `json:"state"`
		Epoch  uint64 `json:"epoch"`
	} `json:"placement"`
	Entitlements *struct {
		PolicyVersion uint64 `json:"policyVersion"`
		BudgetPolicy  string `json:"budgetPolicy"`
		Quotas        []struct {
			Feature string `json:"feature"`
			Quota   uint64 `json:"quota"`
		} `json:"quotas"`
	} `json:"entitlements"`
	Steps []struct {
		Step    string `json:"step"`
		Reaches string `json:"reaches"`
	} `json:"steps"`
}

type adminMembershipBody struct {
	TenantId string   `json:"tenantId"`
	Subject  string   `json:"subject"`
	Grants   []string `json:"grants"`
	Version  uint64   `json:"version"`
	Active   bool     `json:"active"`
}

// --- the seam ------------------------------------------------------------------

// With no context source wired — which is every deployable's default — the
// family answers nothing. This is the test that keeps an unfinished route
// from becoming a hole in the platform when it is mounted by accident.
func TestAdministrationRefusesEveryRouteWithNoContextSourceWired(t *testing.T) {
	r := newAdminRigWith(t, nil)
	cases := []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, inbound.PlatformTenantsPath, nil},
		{http.MethodGet, inbound.PlatformTenantsPath + "/" + tenanttest.TenantARaw, nil},
		{http.MethodGet, inbound.PlatformTenantsPath + "/" + tenanttest.TenantARaw + "/memberships", nil},
		{http.MethodPost, inbound.PlatformTenantsPath + "/" + tenanttest.TenantARaw + "/lifecycle", map[string]any{"step": "request_suspension", "expectedTenantEpoch": 2, "reason": "why"}},
		{http.MethodPost, inbound.PlatformTenantsPath + "/" + tenanttest.TenantARaw + "/memberships", map[string]any{"change": "grant", "subject": "op-new", "grants": []string{"news:read"}}},
	}
	for _, c := range cases {
		resp, raw := r.do(c.method, c.path, c.body)
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s %s: status %d, want 403", c.method, c.path, resp.StatusCode)
		}
		if code := problemCode(t, raw); code != "not_admitted" {
			t.Errorf("%s %s: code %q, want not_admitted", c.method, c.path, code)
		}
	}
}

func TestAdministrationRefusesAnUnverifiedPrincipalBeforeTheSeamIsAsked(t *testing.T) {
	r := newAdminRig(t)
	r.principals.set(sk.Principal{Subject: "op", Verified: false}, nil)
	resp, raw := r.do(http.MethodGet, inbound.PlatformTenantsPath, nil)
	if resp.StatusCode != http.StatusUnauthorized || problemCode(t, raw) != "unauthenticated" {
		t.Fatalf("status %d code %q, want 401 unauthenticated", resp.StatusCode, problemCode(t, raw))
	}
}

// A seam that yields something other than a system context under the platform
// scope is refused by the handler, not trusted. The handler checks even
// though the use case checks again: neither relies on the other.
func TestAdministrationRefusesASeamThatYieldsTheWrongContext(t *testing.T) {
	seam := platformSeam(t)
	p := tenanttest.Paired(t)
	seam.ctx = p.A.Context
	r := newAdminRigWith(t, seam)

	resp, raw := r.do(http.MethodGet, inbound.PlatformTenantsPath, nil)
	if resp.StatusCode != http.StatusForbidden || problemCode(t, raw) != "not_admitted" {
		t.Fatalf("status %d code %q, want 403 not_admitted", resp.StatusCode, problemCode(t, raw))
	}
}

// --- reads ---------------------------------------------------------------------

func TestPlatformTenantsListAnswersEverySeededAccount(t *testing.T) {
	r := newAdminRig(t)
	resp, raw := r.do(http.MethodGet, inbound.PlatformTenantsPath+"?limit=10", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	var body struct {
		Items []adminAccountBody `json:"items"`
	}
	mustStrictJSON(t, raw, &body)
	if len(body.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(body.Items))
	}
	for _, item := range body.Items {
		if item.State != "active" || item.KernelLifecycle != string(sk.LifecycleActive) || !item.MayAdmit {
			t.Errorf("%s: %+v", item.TenantId, item)
		}
	}
}

// A limit that is not a number is the default page, not a refusal: a client
// sending nonsense is told nothing useful by a 400 it cannot act on.
func TestPlatformTenantsListTreatsANonsenseLimitAsTheDefault(t *testing.T) {
	r := newAdminRig(t)
	resp, _ := r.do(http.MethodGet, inbound.PlatformTenantsPath+"?limit=lots", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d, want 200", resp.StatusCode)
	}
}

func TestPlatformTenantGetCarriesTheDetailAndTheSteps(t *testing.T) {
	r := newAdminRig(t)
	resp, raw := r.do(http.MethodGet, r.tenantPath(tenanttest.TenantARaw), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	var body adminTenantBody
	mustStrictJSON(t, raw, &body)
	if body.Account.TenantId != tenanttest.TenantARaw {
		t.Errorf("tenant = %q", body.Account.TenantId)
	}
	if body.Placement == nil || body.Placement.State != "settled" {
		t.Errorf("placement = %+v, want a settled placement", body.Placement)
	}
	if body.Entitlements == nil || len(body.Entitlements.Quotas) == 0 {
		t.Errorf("entitlements = %+v, want the seeded profile", body.Entitlements)
	}
	if len(body.Steps) != 1 || body.Steps[0].Step != "request_suspension" || body.Steps[0].Reaches != "lifecycle_start_receipt_pending" {
		t.Errorf("steps = %+v, want one request_suspension reaching the waiting state", body.Steps)
	}
}

func TestPlatformTenantGetAnswersNoSuchTenant(t *testing.T) {
	r := newAdminRig(t)
	resp, raw := r.do(http.MethodGet, r.tenantPath("tnt_01JBQZ0000000000000000000A"), nil)
	if resp.StatusCode != http.StatusNotFound || problemCode(t, raw) != "tenant_not_found" {
		t.Fatalf("status %d code %q, want 404 tenant_not_found", resp.StatusCode, problemCode(t, raw))
	}
}

func TestPlatformTenantGetRefusesAMalformedTenantId(t *testing.T) {
	r := newAdminRig(t)
	resp, raw := r.do(http.MethodGet, r.tenantPath("not-a-tenant"), nil)
	if resp.StatusCode != http.StatusBadRequest || problemCode(t, raw) != "invalid_request" {
		t.Fatalf("status %d code %q, want 400 invalid_request", resp.StatusCode, problemCode(t, raw))
	}
}

func TestPlatformMembershipsListStaysInsideOneTenant(t *testing.T) {
	r := newAdminRig(t)
	for tenant, subject := range map[string]string{
		tenanttest.TenantARaw: r.pair.A.Principal.Subject,
		tenanttest.TenantBRaw: r.pair.B.Principal.Subject,
	} {
		resp, raw := r.do(http.MethodGet, r.tenantPath(tenant)+"/memberships", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d: %s", tenant, resp.StatusCode, raw)
		}
		var body struct {
			Items []adminMembershipBody `json:"items"`
		}
		mustStrictJSON(t, raw, &body)
		if len(body.Items) != 1 || body.Items[0].Subject != subject {
			t.Errorf("%s: items = %+v, want only %s", tenant, body.Items, subject)
		}
		if body.Items[0].TenantId != tenant {
			t.Errorf("%s: the membership names tenant %q", tenant, body.Items[0].TenantId)
		}
	}
}

// --- commands ------------------------------------------------------------------

// The 202 is the honest answer: the step is accepted and the transition it
// opens is finished by a receipt the broker consumes. The body says which
// state the aggregate actually reached, which is never "suspended".
func TestLifecycleChangeAnswers202WithTheStateTheAggregateReached(t *testing.T) {
	r := newAdminRig(t)
	epoch := r.reg.accounts[r.scopeA.String()].TenantEpoch()

	resp, raw := r.do(http.MethodPost, r.tenantPath(tenanttest.TenantARaw)+"/lifecycle", map[string]any{
		"step": "request_suspension", "expectedTenantEpoch": epoch, "reason": "security review",
	})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	var body adminAccountBody
	mustStrictJSON(t, raw, &body)
	if body.State != "lifecycle_start_receipt_pending" {
		t.Errorf("state = %q, want lifecycle_start_receipt_pending", body.State)
	}
	if body.MayAdmit {
		t.Errorf("the answer says a tenant waiting for its start fence admits nobody; it says %v", body.MayAdmit)
	}
	if body.TenantEpoch != epoch+1 {
		t.Errorf("tenant epoch = %d, want %d", body.TenantEpoch, epoch+1)
	}
}

func TestLifecycleChangeRefusesAStaleEpochAsAVersionConflict(t *testing.T) {
	r := newAdminRig(t)
	epoch := r.reg.accounts[r.scopeA.String()].TenantEpoch()
	resp, raw := r.do(http.MethodPost, r.tenantPath(tenanttest.TenantARaw)+"/lifecycle", map[string]any{
		"step": "request_suspension", "expectedTenantEpoch": epoch - 1, "reason": "security review",
	})
	if resp.StatusCode != http.StatusConflict || problemCode(t, raw) != "version_conflict" {
		t.Fatalf("status %d code %q, want 409 version_conflict", resp.StatusCode, problemCode(t, raw))
	}
}

func TestLifecycleChangeRefusesAStepThatIsNotLegalHere(t *testing.T) {
	r := newAdminRig(t)
	epoch := r.reg.accounts[r.scopeA.String()].TenantEpoch()
	resp, raw := r.do(http.MethodPost, r.tenantPath(tenanttest.TenantARaw)+"/lifecycle", map[string]any{
		"step": "request_offboarding", "expectedTenantEpoch": epoch, "reason": "wind down",
	})
	if resp.StatusCode != http.StatusConflict || problemCode(t, raw) != "illegal_transition" {
		t.Fatalf("status %d code %q, want 409 illegal_transition", resp.StatusCode, problemCode(t, raw))
	}
}

// A reason is required because the catalogue requires one. It is not stored:
// no field holds it and no journal entry is written here, and the surface
// document says so rather than this test pretending otherwise.
func TestLifecycleChangeRefusesAMissingOrOverLongReasonAndAnUnknownStep(t *testing.T) {
	r := newAdminRig(t)
	epoch := r.reg.accounts[r.scopeA.String()].TenantEpoch()
	base := map[string]any{"step": "request_suspension", "expectedTenantEpoch": epoch}

	for name, reason := range map[string]string{"blank": "  ", "over long": strings.Repeat("x", 501)} {
		body := map[string]any{"step": base["step"], "expectedTenantEpoch": epoch, "reason": reason}
		resp, raw := r.do(http.MethodPost, r.tenantPath(tenanttest.TenantARaw)+"/lifecycle", body)
		if resp.StatusCode != http.StatusBadRequest || problemCode(t, raw) != "invalid_request" {
			t.Errorf("%s reason: status %d code %q, want 400 invalid_request", name, resp.StatusCode, problemCode(t, raw))
		}
	}
	resp, raw := r.do(http.MethodPost, r.tenantPath(tenanttest.TenantARaw)+"/lifecycle", map[string]any{
		"step": "tombstone", "expectedTenantEpoch": epoch, "reason": "no",
	})
	if resp.StatusCode != http.StatusBadRequest || problemCode(t, raw) != "invalid_request" {
		t.Errorf("an unknown step: status %d code %q, want 400 invalid_request", resp.StatusCode, problemCode(t, raw))
	}
}

func TestLifecycleChangeRefusesAnUnknownFieldAndASecondDocument(t *testing.T) {
	r := newAdminRig(t)
	path := r.tenantPath(tenanttest.TenantARaw) + "/lifecycle"

	resp, raw := r.do(http.MethodPost, path, map[string]any{
		"step": "request_suspension", "expectedTenantEpoch": 2, "reason": "why", "escalate": true,
	})
	if resp.StatusCode != http.StatusBadRequest || problemCode(t, raw) != "invalid_request_body" {
		t.Errorf("unknown field: status %d code %q", resp.StatusCode, problemCode(t, raw))
	}

	req, err := http.NewRequest(http.MethodPost, r.server.URL+path, strings.NewReader(`{"step":"request_suspension"}{"step":"request_suspension"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	second, err := r.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Body.Close()
	body, _ := io.ReadAll(second.Body)
	if second.StatusCode != http.StatusBadRequest || problemCode(t, body) != "invalid_request_body" {
		t.Errorf("second document: status %d code %q", second.StatusCode, problemCode(t, body))
	}
}

// All three membership changes answer 200. The catalogue's 202-for-a-reduction
// is about a receipt this slice has no lane for; answering 202 would promise
// a fence that is never applied.
func TestMembershipChangesAnswer200ForAllThree(t *testing.T) {
	r := newAdminRig(t)
	path := r.tenantPath(tenanttest.TenantARaw) + "/memberships"

	resp, raw := r.do(http.MethodPost, path, map[string]any{
		"change": "grant", "subject": "op-new", "grants": []string{"news:read"},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("grant: status %d: %s", resp.StatusCode, raw)
	}
	var granted adminMembershipBody
	mustStrictJSON(t, raw, &granted)
	if granted.Version != 1 || !granted.Active {
		t.Fatalf("granted = %+v, want an active membership at version 1", granted)
	}

	resp, raw = r.do(http.MethodPost, path, map[string]any{
		"change": "change_grants", "subject": "op-new", "grants": []string{"news:read", "news:write"}, "expectedVersion": granted.Version,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("change: status %d: %s", resp.StatusCode, raw)
	}
	var changed adminMembershipBody
	mustStrictJSON(t, raw, &changed)
	if changed.Version != granted.Version+1 || strings.Join(changed.Grants, ",") != "news:read,news:write" {
		t.Fatalf("changed = %+v", changed)
	}

	resp, raw = r.do(http.MethodPost, path, map[string]any{
		"change": "revoke", "subject": "op-new", "expectedVersion": changed.Version,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("revoke: status %d: %s", resp.StatusCode, raw)
	}
	var revoked adminMembershipBody
	mustStrictJSON(t, raw, &revoked)
	if revoked.Active || revoked.Version != changed.Version+1 {
		t.Fatalf("revoked = %+v", revoked)
	}
}

func TestMembershipChangeRefusalsCarryTheirOwnCodes(t *testing.T) {
	r := newAdminRig(t)
	path := r.tenantPath(tenanttest.TenantARaw) + "/memberships"
	subject := r.pair.A.Principal.Subject
	version := r.reg.memberships[membershipKey(r.scopeA, subject)].Version()

	cases := []struct {
		name   string
		body   map[string]any
		status int
		code   string
	}{
		{"a second membership", map[string]any{"change": "grant", "subject": subject, "grants": []string{"news:read"}}, http.StatusConflict, "membership_exists"},
		{"no such membership", map[string]any{"change": "change_grants", "subject": "nobody", "grants": []string{"news:read"}, "expectedVersion": 1}, http.StatusNotFound, "membership_not_found"},
		{"a stale version", map[string]any{"change": "revoke", "subject": subject, "expectedVersion": version + 9}, http.StatusConflict, "version_conflict"},
		{"every grant removed", map[string]any{"change": "change_grants", "subject": subject, "grants": []string{}, "expectedVersion": version}, http.StatusBadRequest, "invalid_request"},
		{"an unknown change", map[string]any{"change": "delete", "subject": subject}, http.StatusBadRequest, "invalid_request"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp, raw := r.do(http.MethodPost, path, c.body)
			if resp.StatusCode != c.status || problemCode(t, raw) != c.code {
				t.Fatalf("status %d code %q, want %d %s", resp.StatusCode, problemCode(t, raw), c.status, c.code)
			}
		})
	}
}

// The guard the surface document recorded as owed, seen through the route.
func TestMembershipChangeRefusesARevokedMembershipAsAnIllegalTransition(t *testing.T) {
	r := newAdminRig(t)
	path := r.tenantPath(tenanttest.TenantARaw) + "/memberships"
	subject := r.pair.A.Principal.Subject
	version := r.reg.memberships[membershipKey(r.scopeA, subject)].Version()

	resp, raw := r.do(http.MethodPost, path, map[string]any{"change": "revoke", "subject": subject, "expectedVersion": version})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("revoke: status %d: %s", resp.StatusCode, raw)
	}
	var revoked adminMembershipBody
	mustStrictJSON(t, raw, &revoked)

	for _, body := range []map[string]any{
		{"change": "revoke", "subject": subject, "expectedVersion": revoked.Version},
		{"change": "change_grants", "subject": subject, "grants": []string{"news:read"}, "expectedVersion": revoked.Version},
	} {
		resp, raw := r.do(http.MethodPost, path, body)
		if resp.StatusCode != http.StatusConflict || problemCode(t, raw) != "illegal_transition" {
			t.Errorf("%v: status %d code %q, want 409 illegal_transition", body["change"], resp.StatusCode, problemCode(t, raw))
		}
	}
}

// Tenant A, Tenant B and the platform scope through the routes. A command
// aimed at one tenant never reaches the other, and a suspension of one leaves
// the other admitting.
func TestTenantIsolationAdministrationRoutesNeverCrossATenant(t *testing.T) {
	r := newAdminRig(t)
	subjectA := r.pair.A.Principal.Subject

	// Negative: Tenant A's subject has no membership in Tenant B.
	resp, raw := r.do(http.MethodPost, r.tenantPath(tenanttest.TenantBRaw)+"/memberships", map[string]any{
		"change": "change_grants", "subject": subjectA, "grants": []string{"news:read"}, "expectedVersion": 1,
	})
	if resp.StatusCode != http.StatusNotFound || problemCode(t, raw) != "membership_not_found" {
		t.Errorf("A's subject in B: status %d code %q, want 404 membership_not_found", resp.StatusCode, problemCode(t, raw))
	}

	// Positive and negative: suspending A leaves B untouched.
	epochB := r.reg.accounts[r.scopeB.String()].TenantEpoch()
	resp, raw = r.do(http.MethodPost, r.tenantPath(tenanttest.TenantARaw)+"/lifecycle", map[string]any{
		"step": "request_suspension", "expectedTenantEpoch": r.reg.accounts[r.scopeA.String()].TenantEpoch(), "reason": "review",
	})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("suspend A: status %d: %s", resp.StatusCode, raw)
	}
	resp, raw = r.do(http.MethodGet, r.tenantPath(tenanttest.TenantBRaw), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("read B: status %d", resp.StatusCode)
	}
	var b adminTenantBody
	mustStrictJSON(t, raw, &b)
	if !b.Account.MayAdmit || b.Account.TenantEpoch != epochB {
		t.Errorf("Tenant B moved: %+v", b.Account)
	}
}

// The platform family's problem bodies carry the code and the fixed message
// and nothing about the tenant that was asked for.
func TestAdministrationRefusalsLeakNothing(t *testing.T) {
	r := newAdminRig(t)
	_, raw := r.do(http.MethodGet, r.tenantPath("tnt_01JBQZ0000000000000000000A"), nil)
	body := string(raw)
	for _, leak := range []string{"tnt_", "TENANT#", r.pair.A.Principal.Subject} {
		if strings.Contains(body, leak) {
			t.Errorf("the refusal body contains %q: %s", leak, body)
		}
	}
}

// A handler cannot be built without the two things it needs.
func TestNewAdministrationHandlerRefusesAMissingDependency(t *testing.T) {
	reg := newRegistry()
	svc, err := application.NewAdministrationService(adminAccounts{reg}, adminMemberships{reg}, placements{reg}, entitlements{reg})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := inbound.NewAdministrationHandler(nil, &stubPrincipals{}, inbound.AdministrationOptions{}); err == nil {
		t.Errorf("a handler was built with no service")
	}
	if _, err := inbound.NewAdministrationHandler(svc, nil, inbound.AdministrationOptions{}); err == nil {
		t.Errorf("a handler was built with no principal source")
	}
	var _ httpauth.PrincipalSource = &stubPrincipals{}
}
