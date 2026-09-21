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
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// Identifiers the tests name. The policy and run ids are the same opaque body
// the paired fixtures share, so the two tenants collide on purpose.
const (
	policyIdRaw     = "src_2m9q4x7k3b8vn5htgpr61z"
	runIdRaw        = "run_2m9q4x7k3b8vn5htgpr61z"
	itemIdRaw       = "raw_2m9q4x7k3b8vn5htgpr61z"
	definitionIdRaw = "psd_2m9q4x7k3b8vn5htgpr61z"
	userAgent       = "daily-ev-news/1.0 (+https://example.com/bot)"
)

type rig struct {
	t          *testing.T
	server     *httptest.Server
	principals *stubPrincipals
	admission  *stubAdmission
	clock      *sk.FixedClock
	pair       tenanttest.Pair
	store      *fakeStore
	svc        *application.Service
	logs       *syncBuffer
}

func newRig(t *testing.T) *rig {
	t.Helper()
	p := tenanttest.Paired(t)
	store := newFakeStore()
	clock := sk.NewFixedClock(p.Now)
	svc, err := application.NewService(store.policyPort(), store.definitionPort(), store.runPort(), clock, sk.NewCountingIdGenerator("2m9q4x7k3b8vn5htgpr61z"))
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	principals := &stubPrincipals{principal: p.A.Principal}
	admission := &stubAdmission{bySubject: map[string]sk.AdmissionDecision{
		p.A.Principal.Subject: p.A.Admission,
		p.B.Principal.Subject: p.B.Admission,
	}}
	logs := &syncBuffer{}

	handler, err := inbound.NewHandler(svc, principals, admission, clock, inbound.Options{
		MaxStaleness: tenanttest.AdmissionStaleness,
		MaxBodyBytes: 4 << 10,
		Logger:       slog.New(slog.NewJSONHandler(logs, nil)),
	})
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}
	server := httptest.NewServer(handler.Routes())
	t.Cleanup(server.Close)
	return &rig{t: t, server: server, principals: principals, admission: admission, clock: clock, pair: p, store: store, svc: svc, logs: logs}
}

func (r *rig) do(method, path string, body any, headers ...[2]string) (*http.Response, []byte) {
	r.t.Helper()
	var reader io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		reader = strings.NewReader(b)
	default:
		raw, err := json.Marshal(body)
		if err != nil {
			r.t.Fatalf("marshal: %v", err)
		}
		reader = bytes.NewReader(raw)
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

func (r *rig) sourcesPath(tenant string) string { return "/v1/tenants/" + tenant + "/sources" }
func (r *rig) runsPath(tenant string) string    { return "/v1/tenants/" + tenant + "/acquisition-runs" }

// compliance is a set of promises the domain accepts for a feed and, because
// the robots decision is an hour old, for a scrape too.
func (r *rig) compliance() map[string]any {
	return map[string]any{
		"fetchIntervalSeconds": 60,
		"requestsPerHour":      30,
		"userAgent":            userAgent,
		"robotsAllowed":        true,
		"robotsCheckedAt":      r.clock.Now().Add(-time.Hour).Format(time.RFC3339),
		"requiresCredential":   false,
		"hasIssuedCredential":  false,
	}
}

func (r *rig) registerBody(id, key, method string) map[string]any {
	return map[string]any{
		"sourcePolicyId": id, "key": key, "method": method,
		"endpoint": "https://example.com/" + key, "sourceType": "official",
		"compliance": r.compliance(),
	}
}

func (r *rig) register(tenant, id, key, method string) map[string]any {
	r.t.Helper()
	resp, raw := r.do(http.MethodPost, r.sourcesPath(tenant), r.registerBody(id, key, method))
	if resp.StatusCode != http.StatusCreated {
		r.t.Fatalf("register: status %d body %s", resp.StatusCode, raw)
	}
	var out map[string]any
	mustJSON(r.t, raw, &out)
	return out
}

func (r *rig) enable(tenant, id string, version any) map[string]any {
	r.t.Helper()
	resp, raw := r.do(http.MethodPost, r.sourcesPath(tenant)+"/"+id+"/enablement", map[string]any{"expectedVersion": version})
	if resp.StatusCode != http.StatusOK {
		r.t.Fatalf("enable: status %d body %s", resp.StatusCode, raw)
	}
	var out map[string]any
	mustJSON(r.t, raw, &out)
	return out
}

// registerAndEnable is the shortest path to a policy a run may be started on.
func (r *rig) registerAndEnable(tenant, id string) map[string]any {
	r.t.Helper()
	created := r.register(tenant, id, "zes", "feed")
	return r.enable(tenant, created["sourcePolicyId"].(string), created["version"])
}

func (r *rig) startRun(tenant, policyId, runId string, batchLimit int) map[string]any {
	r.t.Helper()
	resp, raw := r.do(http.MethodPost, r.runsPath(tenant), map[string]any{
		"sourcePolicyId": policyId, "runId": runId, "batchLimit": batchLimit})
	if resp.StatusCode != http.StatusAccepted {
		r.t.Fatalf("start run: status %d body %s", resp.StatusCode, raw)
	}
	var out map[string]any
	mustJSON(r.t, raw, &out)
	return out
}

func (r *rig) itemBody(version any, rawItemId, sourceItemId string) map[string]any {
	return map[string]any{
		"expectedVersion": version, "rawItemId": rawItemId, "sourceItemId": sourceItemId,
		"contentHash": sk.ContentHashOf([]byte("the bytes that were read")).String(),
		"objectClass": "raw", "fetchedAt": r.clock.Now().Format(time.RFC3339),
	}
}

// putDefinition seeds a platform definition the way platform administration
// would, since this context has no route for it.
func (r *rig) putDefinition(enabled bool) *domain.PlatformSourceDefinition {
	r.t.Helper()
	now := r.clock.Now()
	id, err := domain.ParsePlatformSourceDefinitionId(definitionIdRaw)
	if err != nil {
		r.t.Fatal(err)
	}
	key, _ := domain.ParseSourceKey("epdk")
	endpoint, _ := domain.ParseEndpoint("https://example.com/register")
	rate, _ := domain.NewRateLimit(time.Minute, 30)
	agent, _ := domain.ParseUserAgent(userAgent)
	robots, _ := domain.NewRobotsDecision(true, now.Add(-time.Hour))
	c, err := domain.NewCompliance(rate, agent, robots, domain.MethodAPI, false, false, now)
	if err != nil {
		r.t.Fatal(err)
	}
	def, _, err := domain.DefinePlatformSource(sk.PlatformScope(), id, key, domain.MethodAPI, endpoint, domain.SourceOfficial, c, now)
	if err != nil {
		r.t.Fatal(err)
	}
	if enabled {
		if _, err := def.Enable(def.Version(), now); err != nil {
			r.t.Fatal(err)
		}
	}
	if err := r.store.putDefinition(def); err != nil {
		r.t.Fatal(err)
	}
	return def
}

func (r *rig) subscribe(tenant, id string) map[string]any {
	r.t.Helper()
	resp, raw := r.do(http.MethodPost, r.sourcesPath(tenant)+"/subscriptions", map[string]any{
		"sourcePolicyId": id, "definitionId": definitionIdRaw})
	if resp.StatusCode != http.StatusCreated {
		r.t.Fatalf("subscribe: status %d body %s", resp.StatusCode, raw)
	}
	var out map[string]any
	mustJSON(r.t, raw, &out)
	return out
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
		Code string `json:"code"`
	}
	mustJSON(t, raw, &p)
	return p.Code
}

func wantHeaders(t *testing.T, resp *http.Response) {
	t.Helper()
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	if got := resp.Header.Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Errorf("Content-Type = %q", got)
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q", got)
	}
}

// --- wiring --------------------------------------------------------------------

func TestNewHandlerRefusesAnIncompleteWiring(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newFakeStore()
	svc, err := application.NewService(store.policyPort(), store.definitionPort(), store.runPort(), p.Clock, p.Ids)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	principals, admission, clock := &stubPrincipals{}, &stubAdmission{}, sk.NewFixedClock(p.Now)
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

	// The defaults are filled in, so a minimal Options is a usable one.
	if _, err := inbound.NewHandler(svc, principals, admission, clock, good); err != nil {
		t.Errorf("a complete wiring was refused: %v", err)
	}
}

// --- the source policy routes ----------------------------------------------------

func TestRegisterReturns201AndAPolicyThatIsNotYetCollecting(t *testing.T) {
	r := newRig(t)
	resp, raw := r.do(http.MethodPost, r.sourcesPath(tenanttest.TenantARaw), r.registerBody("", "zes", "feed"))
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	wantHeaders(t, resp)
	var out struct {
		SourcePolicyId string `json:"sourcePolicyId"`
		Key            string `json:"key"`
		Enabled        bool   `json:"enabled"`
		Version        uint64 `json:"version"`
	}
	mustJSON(t, raw, &out)
	if !strings.HasPrefix(out.SourcePolicyId, "src_") || out.Key != "zes" || out.Enabled || out.Version != 1 {
		t.Errorf("result = %+v; a new policy is version 1, disabled, with a generated src_ id", out)
	}
	// The response is the result, not the configuration: what was registered
	// is not read back through a create.
	for _, absent := range []string{"endpoint", "userAgent", "compliance", "example.com"} {
		if strings.Contains(string(raw), absent) {
			t.Errorf("the create response carries %q", absent)
		}
	}
	// The path tenant reached admission as the question that was asked.
	if asked := r.admission.questions(); len(asked) != 1 || asked[0] != tenanttest.TenantARaw {
		t.Errorf("admission was asked about %v", asked)
	}
}

func TestSubscribeReturns201WithTheDefinitionsKey(t *testing.T) {
	r := newRig(t)
	r.putDefinition(true)
	out := r.subscribe(tenanttest.TenantARaw, "")
	if out["key"] != "epdk" || out["enabled"] != false || out["version"].(float64) != 1 {
		t.Errorf("subscription = %v; it inherits the definition's key and starts disabled at version 1", out)
	}
	if !strings.HasPrefix(out["sourcePolicyId"].(string), "src_") {
		t.Errorf("sourcePolicyId = %v", out["sourcePolicyId"])
	}
}

func TestEnablementIsAResourceCreatedToEnableAndDeletedToDisable(t *testing.T) {
	r := newRig(t)
	created := r.register(tenanttest.TenantARaw, "", "zes", "feed")
	base := r.sourcesPath(tenanttest.TenantARaw) + "/" + created["sourcePolicyId"].(string) + "/enablement"

	resp, raw := r.do(http.MethodPost, base, map[string]any{"expectedVersion": created["version"]})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("enable: %d %s", resp.StatusCode, raw)
	}
	wantHeaders(t, resp)
	var enabled map[string]any
	mustJSON(t, raw, &enabled)
	if enabled["enabled"] != true || enabled["version"].(float64) != 2 || enabled["key"] != "zes" {
		t.Fatalf("after enable = %v", enabled)
	}

	resp, raw = r.do(http.MethodDelete, base, map[string]any{"expectedVersion": enabled["version"]})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disable: %d %s", resp.StatusCode, raw)
	}
	var disabled map[string]any
	mustJSON(t, raw, &disabled)
	if disabled["enabled"] != false || disabled["version"].(float64) != 3 {
		t.Fatalf("after disable = %v", disabled)
	}
}

func TestEnablementRechecksThePromisesAtThatInstant(t *testing.T) {
	r := newRig(t)
	created := r.register(tenanttest.TenantARaw, "", "zes", "scrape")
	// The robots decision was an hour old at registration. A day later it is
	// stale, and enabling is refused rather than run on an old answer. The
	// admission is re-dated with the clock: it is the robots decision under
	// test, not the two-minute staleness bound on the admission.
	r.clock.Advance(24 * time.Hour)
	fresh := r.pair.A.Admission
	fresh.DecidedAt = r.clock.Now()
	r.admission.set(r.pair.A.Principal.Subject, fresh)
	resp, raw := r.do(http.MethodPost, r.sourcesPath(tenanttest.TenantARaw)+"/"+created["sourcePolicyId"].(string)+"/enablement",
		map[string]any{"expectedVersion": created["version"]})
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status %d, want 422 (%s)", resp.StatusCode, raw)
	}
	if code := problemCode(t, raw); code != "robots_stale" {
		t.Errorf("code = %q, want robots_stale", code)
	}
}

func TestAComplianceRevisionStatesNewPromisesAndKeepsTheEnablement(t *testing.T) {
	r := newRig(t)
	enabled := r.registerAndEnable(tenanttest.TenantARaw, "")
	revised := r.compliance()
	revised["fetchIntervalSeconds"] = 120
	revised["requestsPerHour"] = 20

	resp, raw := r.do(http.MethodPost, r.sourcesPath(tenanttest.TenantARaw)+"/"+enabled["sourcePolicyId"].(string)+"/compliance-revisions",
		map[string]any{"expectedVersion": enabled["version"], "compliance": revised})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	var out map[string]any
	mustJSON(t, raw, &out)
	if out["enabled"] != true || out["version"].(float64) != enabled["version"].(float64)+1 {
		t.Errorf("after revision = %v; the enablement is unchanged and the version advanced", out)
	}
}

// --- the run routes ------------------------------------------------------------

func TestStartRunAnswers202WithARunThatIsAlreadyFetching(t *testing.T) {
	r := newRig(t)
	policy := r.registerAndEnable(tenanttest.TenantARaw, "")
	resp, raw := r.do(http.MethodPost, r.runsPath(tenanttest.TenantARaw), map[string]any{
		"sourcePolicyId": policy["sourcePolicyId"], "batchLimit": 5})
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	wantHeaders(t, resp)
	var out struct {
		RunId          string  `json:"runId"`
		SourcePolicyId string  `json:"sourcePolicyId"`
		State          string  `json:"state"`
		ItemCount      uint32  `json:"itemCount"`
		Version        uint64  `json:"version"`
		TerminalReason *string `json:"terminalReason"`
	}
	mustJSON(t, raw, &out)
	if !strings.HasPrefix(out.RunId, "run_") || out.SourcePolicyId != policy["sourcePolicyId"] {
		t.Errorf("identity = %+v", out)
	}
	// The operator never observes ACCEPTED: acceptance and start are one commit.
	if out.State != "FETCHING" || out.ItemCount != 0 || out.Version != 2 {
		t.Errorf("run = %+v; want FETCHING, no items, version 2", out)
	}
	if out.TerminalReason == nil || *out.TerminalReason != "" {
		t.Errorf("terminalReason = %v; it is present and empty on a run that has not ended", out.TerminalReason)
	}
}

func TestTheRunCollectsAndCompletesOverHttp(t *testing.T) {
	r := newRig(t)
	policy := r.registerAndEnable(tenanttest.TenantARaw, "")
	run := r.startRun(tenanttest.TenantARaw, policy["sourcePolicyId"].(string), "", 5)
	base := r.runsPath(tenanttest.TenantARaw) + "/" + run["runId"].(string)

	resp, raw := r.do(http.MethodPost, base+"/items", r.itemBody(run["version"], itemIdRaw, "item-1"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("record item: %d %s", resp.StatusCode, raw)
	}
	var afterItem map[string]any
	mustJSON(t, raw, &afterItem)
	if afterItem["itemCount"].(float64) != 1 || afterItem["state"] != "FETCHING" || afterItem["version"].(float64) != 3 {
		t.Fatalf("after item = %v", afterItem)
	}
	// The receipt is a hash; the bytes never appear in what came back.
	if strings.Contains(string(raw), "the bytes that were read") {
		t.Error("the response carries the item body")
	}

	resp, raw = r.do(http.MethodPost, base+"/completion", map[string]any{"expectedVersion": afterItem["version"]})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("complete: %d %s", resp.StatusCode, raw)
	}
	var done map[string]any
	mustJSON(t, raw, &done)
	if done["state"] != "COMPLETED" || done["itemCount"].(float64) != 1 || done["terminalReason"] != "" {
		t.Errorf("completed = %v", done)
	}
}

func TestFailingARunRecordsWhyAndKeepsWhatWasCollected(t *testing.T) {
	r := newRig(t)
	policy := r.registerAndEnable(tenanttest.TenantARaw, "")
	run := r.startRun(tenanttest.TenantARaw, policy["sourcePolicyId"].(string), "", 5)
	base := r.runsPath(tenanttest.TenantARaw) + "/" + run["runId"].(string)

	resp, raw := r.do(http.MethodPost, base+"/items", r.itemBody(run["version"], itemIdRaw, "item-1"))
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("record item: %d %s", resp.StatusCode, raw)
	}
	var afterItem map[string]any
	mustJSON(t, raw, &afterItem)

	resp, raw = r.do(http.MethodPost, base+"/failure", map[string]any{
		"expectedVersion": afterItem["version"], "reason": "the source returned 503 twice"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("fail: %d %s", resp.StatusCode, raw)
	}
	var failed map[string]any
	mustJSON(t, raw, &failed)
	if failed["state"] != "FAILED" || failed["itemCount"].(float64) != 1 || failed["terminalReason"] != "the source returned 503 twice" {
		t.Errorf("failed = %v", failed)
	}
}

// --- the listing ---------------------------------------------------------------

func TestListIsAnInventoryPagedByAnOpaqueCursor(t *testing.T) {
	r := newRig(t)
	r.register(tenanttest.TenantARaw, "src_1111111111111111111111", "zes", "feed")
	r.register(tenanttest.TenantARaw, "src_2222222222222222222222", "esarj", "scrape")
	path := r.sourcesPath(tenanttest.TenantARaw)

	resp, raw := r.do(http.MethodGet, path+"?limit=1", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	wantHeaders(t, resp)
	var first struct {
		Items []struct {
			SourcePolicyId string `json:"sourcePolicyId"`
			Key            string `json:"key"`
			Method         string `json:"method"`
			SourceType     string `json:"sourceType"`
			Enabled        bool   `json:"enabled"`
			IsSubscription bool   `json:"isSubscription"`
			Version        uint64 `json:"version"`
		} `json:"items"`
		NextCursor string `json:"nextCursor"`
	}
	mustJSON(t, raw, &first)
	if len(first.Items) != 1 || first.NextCursor == "" {
		t.Fatalf("first page = %+v; want one item and a cursor", first)
	}
	if item := first.Items[0]; item.SourcePolicyId != "src_1111111111111111111111" || item.Key != "zes" ||
		item.Method != "feed" || item.SourceType != "official" || item.Enabled || item.IsSubscription || item.Version != 1 {
		t.Errorf("item = %+v", item)
	}
	// The listing is an inventory, not a way to read every source's configuration.
	for _, absent := range []string{"endpoint", "userAgent", "example.com", userAgent} {
		if strings.Contains(string(raw), absent) {
			t.Errorf("the listing carries %q", absent)
		}
	}

	// The cursor goes back verbatim, and the next page continues from it.
	resp, raw = r.do(http.MethodGet, path+"?limit=1&cursor="+url.QueryEscape(first.NextCursor), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("second page: %d %s", resp.StatusCode, raw)
	}
	var second struct {
		Items []struct {
			SourcePolicyId string `json:"sourcePolicyId"`
		} `json:"items"`
		NextCursor string `json:"nextCursor"`
	}
	mustJSON(t, raw, &second)
	if len(second.Items) != 1 || second.Items[0].SourcePolicyId != "src_2222222222222222222222" || second.NextCursor != "" {
		t.Errorf("second page = %+v", second)
	}

	// A limit that is not a number, or is out of range, is clamped, never refused.
	for _, query := range []string{"?limit=abc", "?limit=-1", "?limit=100000", ""} {
		resp, raw := r.do(http.MethodGet, path+query, nil)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%q: status %d (%s)", query, resp.StatusCode, raw)
		}
		var page struct {
			Items []json.RawMessage `json:"items"`
		}
		mustJSON(t, raw, &page)
		if len(page.Items) != 2 {
			t.Errorf("%q: %d items, want both", query, len(page.Items))
		}
	}
}

func TestAnEmptyListingIsAnEmptyArray(t *testing.T) {
	r := newRig(t)
	resp, raw := r.do(http.MethodGet, r.sourcesPath(tenanttest.TenantARaw), nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	if body := strings.TrimSpace(string(raw)); body != `{"items":[]}` {
		t.Errorf("body = %s; want an empty items array and no cursor", body)
	}
}

// --- contracts -------------------------------------------------------------------

func TestContractsAreClosedAndBodiesAreBounded(t *testing.T) {
	r := newRig(t)
	path := r.sourcesPath(tenanttest.TenantARaw)
	created := r.register(tenanttest.TenantARaw, "", "zes", "feed")
	policy := r.registerAndEnable(tenanttest.TenantARaw, "src_3333333333333333333333")
	run := r.startRun(tenanttest.TenantARaw, policy["sourcePolicyId"].(string), "", 5)
	completion := r.runsPath(tenanttest.TenantARaw) + "/" + run["runId"].(string) + "/completion"

	withTenant := r.registerBody("", "zes", "feed")
	withTenant["tenantId"] = tenanttest.TenantBRaw

	cases := []struct {
		name       string
		method     string
		path       string
		body       any
		wantStatus int
	}{
		{"unknown field", http.MethodPost, path, withTenant, http.StatusBadRequest},
		{"malformed json", http.MethodPost, path, `{"key": `, http.StatusBadRequest},
		{"second document", http.MethodPost, path, `{"key":"zes"} {"key":"zes"}`, http.StatusBadRequest},
		{"wrong type", http.MethodPost, path + "/" + created["sourcePolicyId"].(string) + "/enablement", `{"expectedVersion":"one"}`, http.StatusBadRequest},
		{"empty body", http.MethodPost, path, "", http.StatusBadRequest},
		// A completion carries no reason: with a closed contract the field is
		// unknown before the application can say "fail it instead".
		{"a reason on completion", http.MethodPost, completion, map[string]any{"expectedVersion": run["version"], "reason": "no"}, http.StatusBadRequest},
		{"oversized body", http.MethodPost, path, map[string]any{"key": strings.Repeat("a", 8<<10)}, http.StatusRequestEntityTooLarge},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, raw := r.do(tc.method, tc.path, tc.body)
			if resp.StatusCode != tc.wantStatus {
				t.Fatalf("status %d, want %d (%s)", resp.StatusCode, tc.wantStatus, raw)
			}
			if code := problemCode(t, raw); code != "invalid_request_body" {
				t.Errorf("code = %q, want invalid_request_body", code)
			}
			wantHeaders(t, resp)
		})
	}
	// None of those changed anything.
	if version, _ := r.store.policyVersion(r.pair.A.Scope, created["sourcePolicyId"].(string)); version != 1 {
		t.Errorf("a refused body changed the policy: version %d", version)
	}
}

// --- the closed refusal set -------------------------------------------------------

// Every code the adapter can answer with, and one request that earns it. A
// code in the contract that no request can reach is a promise nobody tested.
func TestEveryRefusalCodeIsReachable(t *testing.T) {
	type request struct {
		method string
		path   string
		body   any
	}
	cases := []struct {
		code       string
		wantStatus int
		arrange    func(r *rig) request
	}{
		{"unauthenticated", http.StatusUnauthorized, func(r *rig) request {
			r.principals.setErr(errors.New("token verification failed"))
			return request{http.MethodGet, r.sourcesPath(tenanttest.TenantARaw), nil}
		}},
		{"not_admitted", http.StatusForbidden, func(r *rig) request {
			return request{http.MethodGet, r.sourcesPath(tenanttest.TenantBRaw), nil}
		}},
		{"invalid_request_body", http.StatusBadRequest, func(r *rig) request {
			return request{http.MethodPost, r.sourcesPath(tenanttest.TenantARaw), `{"unknown": true}`}
		}},
		{"invalid_request", http.StatusBadRequest, func(r *rig) request {
			policy := r.registerAndEnable(tenanttest.TenantARaw, "")
			run := r.startRun(tenanttest.TenantARaw, policy["sourcePolicyId"].(string), "", 5)
			body := r.itemBody(run["version"], itemIdRaw, "item-1")
			body["contentHash"] = "not-a-hash"
			return request{http.MethodPost, r.runsPath(tenanttest.TenantARaw) + "/" + run["runId"].(string) + "/items", body}
		}},
		{"invalid_id", http.StatusBadRequest, func(r *rig) request {
			return request{http.MethodPost, r.sourcesPath(tenanttest.TenantARaw), r.registerBody("bogus", "zes", "feed")}
		}},
		{"invalid_source_key", http.StatusBadRequest, func(r *rig) request {
			return request{http.MethodPost, r.sourcesPath(tenanttest.TenantARaw), r.registerBody("", "Bad Key", "feed")}
		}},
		{"invalid_method", http.StatusBadRequest, func(r *rig) request {
			return request{http.MethodPost, r.sourcesPath(tenanttest.TenantARaw), r.registerBody("", "zes", "ftp")}
		}},
		{"invalid_endpoint", http.StatusBadRequest, func(r *rig) request {
			body := r.registerBody("", "zes", "feed")
			body["endpoint"] = "http://example.com/feed"
			return request{http.MethodPost, r.sourcesPath(tenanttest.TenantARaw), body}
		}},
		{"invalid_source_type", http.StatusBadRequest, func(r *rig) request {
			body := r.registerBody("", "zes", "feed")
			body["sourceType"] = "blog"
			return request{http.MethodPost, r.sourcesPath(tenanttest.TenantARaw), body}
		}},
		{"invalid_rate_limit", http.StatusUnprocessableEntity, func(r *rig) request {
			body := r.registerBody("", "zes", "feed")
			body["compliance"].(map[string]any)["fetchIntervalSeconds"] = 5
			return request{http.MethodPost, r.sourcesPath(tenanttest.TenantARaw), body}
		}},
		{"invalid_user_agent", http.StatusUnprocessableEntity, func(r *rig) request {
			body := r.registerBody("", "zes", "feed")
			body["compliance"].(map[string]any)["userAgent"] = "Mozilla/5.0 (compatible)"
			return request{http.MethodPost, r.sourcesPath(tenanttest.TenantARaw), body}
		}},
		{"robots_stale", http.StatusUnprocessableEntity, func(r *rig) request {
			body := r.registerBody("", "zes", "scrape")
			delete(body["compliance"].(map[string]any), "robotsCheckedAt")
			return request{http.MethodPost, r.sourcesPath(tenanttest.TenantARaw), body}
		}},
		{"robots_disallowed", http.StatusUnprocessableEntity, func(r *rig) request {
			body := r.registerBody("", "zes", "scrape")
			body["compliance"].(map[string]any)["robotsAllowed"] = false
			return request{http.MethodPost, r.sourcesPath(tenanttest.TenantARaw), body}
		}},
		{"access_wall_bypass", http.StatusUnprocessableEntity, func(r *rig) request {
			body := r.registerBody("", "zes", "api")
			body["compliance"].(map[string]any)["requiresCredential"] = true
			return request{http.MethodPost, r.sourcesPath(tenanttest.TenantARaw), body}
		}},
		{"source_policy_already_exists", http.StatusConflict, func(r *rig) request {
			r.register(tenanttest.TenantARaw, policyIdRaw, "zes", "feed")
			return request{http.MethodPost, r.sourcesPath(tenanttest.TenantARaw), r.registerBody(policyIdRaw, "zes", "feed")}
		}},
		{"source_policy_not_found", http.StatusNotFound, func(r *rig) request {
			return request{http.MethodPost, r.sourcesPath(tenanttest.TenantARaw) + "/" + policyIdRaw + "/enablement", map[string]any{"expectedVersion": 1}}
		}},
		{"platform_source_not_found", http.StatusNotFound, func(r *rig) request {
			return request{http.MethodPost, r.sourcesPath(tenanttest.TenantARaw) + "/subscriptions", map[string]any{"definitionId": definitionIdRaw}}
		}},
		{"run_not_found", http.StatusNotFound, func(r *rig) request {
			return request{http.MethodPost, r.runsPath(tenanttest.TenantARaw) + "/" + runIdRaw + "/completion", map[string]any{"expectedVersion": 1}}
		}},
		{"run_already_exists", http.StatusConflict, func(r *rig) request {
			policy := r.registerAndEnable(tenanttest.TenantARaw, "")
			r.startRun(tenanttest.TenantARaw, policy["sourcePolicyId"].(string), runIdRaw, 5)
			return request{http.MethodPost, r.runsPath(tenanttest.TenantARaw), map[string]any{
				"sourcePolicyId": policy["sourcePolicyId"], "runId": runIdRaw, "batchLimit": 5}}
		}},
		{"version_conflict", http.StatusConflict, func(r *rig) request {
			created := r.register(tenanttest.TenantARaw, "", "zes", "feed")
			return request{http.MethodPost, r.sourcesPath(tenanttest.TenantARaw) + "/" + created["sourcePolicyId"].(string) + "/enablement", map[string]any{"expectedVersion": 99}}
		}},
		{"illegal_transition", http.StatusConflict, func(r *rig) request {
			enabled := r.registerAndEnable(tenanttest.TenantARaw, "")
			return request{http.MethodPost, r.sourcesPath(tenanttest.TenantARaw) + "/" + enabled["sourcePolicyId"].(string) + "/enablement", map[string]any{"expectedVersion": enabled["version"]}}
		}},
		{"policy_disabled", http.StatusConflict, func(r *rig) request {
			created := r.register(tenanttest.TenantARaw, "", "zes", "feed")
			return request{http.MethodPost, r.runsPath(tenanttest.TenantARaw), map[string]any{"sourcePolicyId": created["sourcePolicyId"], "batchLimit": 5}}
		}},
		{"subscription_stale", http.StatusConflict, func(r *rig) request {
			r.putDefinition(true)
			sub := r.subscribe(tenanttest.TenantARaw, "")
			return request{http.MethodPost, r.sourcesPath(tenanttest.TenantARaw) + "/" + sub["sourcePolicyId"].(string) + "/compliance-revisions",
				map[string]any{"expectedVersion": sub["version"], "compliance": r.compliance()}}
		}},
		{"duplicate_item", http.StatusConflict, func(r *rig) request {
			policy := r.registerAndEnable(tenanttest.TenantARaw, "")
			run := r.startRun(tenanttest.TenantARaw, policy["sourcePolicyId"].(string), "", 5)
			items := r.runsPath(tenanttest.TenantARaw) + "/" + run["runId"].(string) + "/items"
			resp, raw := r.do(http.MethodPost, items, r.itemBody(run["version"], itemIdRaw, "item-1"))
			if resp.StatusCode != http.StatusOK {
				r.t.Fatalf("first item: %d %s", resp.StatusCode, raw)
			}
			var after map[string]any
			mustJSON(r.t, raw, &after)
			return request{http.MethodPost, items, r.itemBody(after["version"], "raw_9r4t6v8x2z5b7d1f3h5j7k", "item-1")}
		}},
		{"batch_limit_exceeded", http.StatusConflict, func(r *rig) request {
			policy := r.registerAndEnable(tenanttest.TenantARaw, "")
			run := r.startRun(tenanttest.TenantARaw, policy["sourcePolicyId"].(string), "", 1)
			items := r.runsPath(tenanttest.TenantARaw) + "/" + run["runId"].(string) + "/items"
			resp, raw := r.do(http.MethodPost, items, r.itemBody(run["version"], itemIdRaw, "item-1"))
			if resp.StatusCode != http.StatusOK {
				r.t.Fatalf("first item: %d %s", resp.StatusCode, raw)
			}
			var after map[string]any
			mustJSON(r.t, raw, &after)
			return request{http.MethodPost, items, r.itemBody(after["version"], "raw_9r4t6v8x2z5b7d1f3h5j7k", "item-2")}
		}},
		{"invalid_batch_limit", http.StatusUnprocessableEntity, func(r *rig) request {
			policy := r.registerAndEnable(tenanttest.TenantARaw, "")
			return request{http.MethodPost, r.runsPath(tenanttest.TenantARaw), map[string]any{"sourcePolicyId": policy["sourcePolicyId"], "batchLimit": 501}}
		}},
		{"invalid_receipt", http.StatusUnprocessableEntity, func(r *rig) request {
			policy := r.registerAndEnable(tenanttest.TenantARaw, "")
			run := r.startRun(tenanttest.TenantARaw, policy["sourcePolicyId"].(string), "", 5)
			return request{http.MethodPost, r.runsPath(tenanttest.TenantARaw) + "/" + run["runId"].(string) + "/items", r.itemBody(run["version"], itemIdRaw, "")}
		}},
		{"invalid_reason", http.StatusUnprocessableEntity, func(r *rig) request {
			policy := r.registerAndEnable(tenanttest.TenantARaw, "")
			run := r.startRun(tenanttest.TenantARaw, policy["sourcePolicyId"].(string), "", 5)
			return request{http.MethodPost, r.runsPath(tenanttest.TenantARaw) + "/" + run["runId"].(string) + "/failure", map[string]any{"expectedVersion": run["version"], "reason": ""}}
		}},
		{"internal_error", http.StatusInternalServerError, func(r *rig) request {
			r.store.setFailure(errors.New("the table is unreachable"))
			return request{http.MethodGet, r.sourcesPath(tenanttest.TenantARaw), nil}
		}},
	}
	seen := map[string]bool{}
	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			r := newRig(t)
			req := tc.arrange(r)
			resp, raw := r.do(req.method, req.path, req.body)
			if resp.StatusCode != tc.wantStatus {
				t.Fatalf("status %d, want %d (%s)", resp.StatusCode, tc.wantStatus, raw)
			}
			if code := problemCode(t, raw); code != tc.code {
				t.Errorf("code = %q, want %q", code, tc.code)
			}
			wantHeaders(t, resp)
			seen[tc.code] = true
		})
	}
	if len(seen) != len(cases) {
		t.Errorf("%d codes reached, want %d", len(seen), len(cases))
	}
}

func TestASubscriberOfADisabledOrMovedDefinitionCannotRun(t *testing.T) {
	t.Run("disabled definition", func(t *testing.T) {
		r := newRig(t)
		r.putDefinition(false)
		sub := r.subscribe(tenanttest.TenantARaw, "")
		enabled := r.enable(tenanttest.TenantARaw, sub["sourcePolicyId"].(string), sub["version"])
		resp, raw := r.do(http.MethodPost, r.runsPath(tenanttest.TenantARaw), map[string]any{"sourcePolicyId": enabled["sourcePolicyId"], "batchLimit": 5})
		if resp.StatusCode != http.StatusConflict || problemCode(t, raw) != "policy_disabled" {
			t.Errorf("status %d body %s; want 409 policy_disabled", resp.StatusCode, raw)
		}
	})
	t.Run("definition moved on", func(t *testing.T) {
		r := newRig(t)
		def := r.putDefinition(true)
		sub := r.subscribe(tenanttest.TenantARaw, "")
		enabled := r.enable(tenanttest.TenantARaw, sub["sourcePolicyId"].(string), sub["version"])
		if _, err := def.Disable(def.Version(), r.clock.Now()); err != nil {
			t.Fatal(err)
		}
		if _, err := def.Enable(def.Version(), r.clock.Now()); err != nil {
			t.Fatal(err)
		}
		if err := r.store.putDefinition(def); err != nil {
			t.Fatal(err)
		}
		resp, raw := r.do(http.MethodPost, r.runsPath(tenanttest.TenantARaw), map[string]any{"sourcePolicyId": enabled["sourcePolicyId"], "batchLimit": 5})
		if resp.StatusCode != http.StatusConflict || problemCode(t, raw) != "subscription_stale" {
			t.Errorf("status %d body %s; want 409 subscription_stale", resp.StatusCode, raw)
		}
	})
}

func TestATerminalRunRefusesEveryFurtherCommand(t *testing.T) {
	r := newRig(t)
	policy := r.registerAndEnable(tenanttest.TenantARaw, "")
	run := r.startRun(tenanttest.TenantARaw, policy["sourcePolicyId"].(string), "", 5)
	base := r.runsPath(tenanttest.TenantARaw) + "/" + run["runId"].(string)

	resp, raw := r.do(http.MethodPost, base+"/completion", map[string]any{"expectedVersion": run["version"]})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("complete: %d %s", resp.StatusCode, raw)
	}
	var done map[string]any
	mustJSON(t, raw, &done)

	for name, req := range map[string]struct {
		path string
		body any
	}{
		"complete again":          {base + "/completion", map[string]any{"expectedVersion": done["version"]}},
		"fail after completion":   {base + "/failure", map[string]any{"expectedVersion": done["version"], "reason": "too late"}},
		"record after completion": {base + "/items", r.itemBody(done["version"], itemIdRaw, "item-9")},
	} {
		t.Run(name, func(t *testing.T) {
			resp, raw := r.do(http.MethodPost, req.path, req.body)
			if resp.StatusCode != http.StatusConflict || problemCode(t, raw) != "illegal_transition" {
				t.Errorf("status %d body %s; want 409 illegal_transition", resp.StatusCode, raw)
			}
		})
	}
}

// A refusal says what happened, never why, and never repeats the input — not in
// the body and not in the log.
func TestRefusalsCarryNoCallerText(t *testing.T) {
	r := newRig(t)
	policy := r.registerAndEnable(tenanttest.TenantARaw, "")
	run := r.startRun(tenanttest.TenantARaw, policy["sourcePolicyId"].(string), "", 5)

	body := r.itemBody(run["version"], itemIdRaw, "item-1")
	body["contentHash"] = "sha256:deadbeefcafe"
	resp, raw := r.do(http.MethodPost, r.runsPath(tenanttest.TenantARaw)+"/"+run["runId"].(string)+"/items", body)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status %d (%s)", resp.StatusCode, raw)
	}

	withField := r.registerBody("", "zes", "feed")
	withField["zzzsecretfield"] = "zzzsecretvalue"
	if resp, _ := r.do(http.MethodPost, r.sourcesPath(tenanttest.TenantARaw), withField); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status %d", resp.StatusCode)
	}

	logged := r.logs.String()
	if !strings.Contains(logged, "invalid_request") || !strings.Contains(logged, "invalid_request_body") {
		t.Fatalf("the refusals were not logged: %s", logged)
	}
	for _, leak := range []string{"deadbeefcafe", "zzzsecretfield", "zzzsecretvalue"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("the response repeats the input %q", leak)
		}
		if strings.Contains(logged, leak) {
			t.Errorf("the log repeats the input %q: %s", leak, logged)
		}
	}
	for _, internal := range []string{"TENANT#", "POLICY#", "|", "acquisition_"} {
		if strings.Contains(string(raw), internal) {
			t.Errorf("the response leaks %q: %s", internal, raw)
		}
	}
}

func TestUnknownRoutesAndMethodsAreNotServed(t *testing.T) {
	r := newRig(t)
	sources := r.sourcesPath(tenanttest.TenantARaw)
	runs := r.runsPath(tenanttest.TenantARaw)

	if resp, _ := r.do(http.MethodPatch, sources, nil); resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("PATCH on the collection: %d, want 405", resp.StatusCode)
	}
	// There is no run listing (gap G-02) and no single-policy read.
	if resp, _ := r.do(http.MethodGet, runs, nil); resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("GET on the run collection: %d, want 405", resp.StatusCode)
	}
	if resp, _ := r.do(http.MethodGet, sources+"/"+policyIdRaw, nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("GET on one policy: %d, want 404", resp.StatusCode)
	}
	if resp, _ := r.do(http.MethodGet, "/sources", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("an untenanted path: %d, want 404", resp.StatusCode)
	}
	if resp, _ := r.do(http.MethodDelete, sources+"/"+policyIdRaw, nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("a hard delete: %d, want 404 (there is no retire)", resp.StatusCode)
	}
	if resp, _ := r.do(http.MethodPost, sources+"/test-scrape", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("the legacy dry-run path: %d, want 404", resp.StatusCode)
	}
}
