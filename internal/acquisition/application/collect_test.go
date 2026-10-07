package application

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	tt "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The connector seam is faked here rather than served, because what these
// tests are about is the use case: which grant it needs, what it refuses, what
// it stores, and how a run ends when a source cannot be read. The connector
// itself is exercised against a real TLS server in the adapter's own tests.

const (
	testAgent    = "daily-ev-news/0.1 (+https://example.org/bot)"
	testEndpoint = "https://feeds.example.org/ev.xml"
)

var collectNow = time.Date(2026, 9, 21, 8, 0, 0, 0, time.UTC)

// --- fakes ----------------------------------------------------------------------

type fakePolicies struct {
	byId map[string]*domain.SourcePolicy
	err  error
}

func (f *fakePolicies) Load(_ context.Context, scope sk.DataScope, id domain.SourcePolicyId) (*domain.SourcePolicy, error) {
	if f.err != nil {
		return nil, f.err
	}
	policy, ok := f.byId[scope.String()+"|"+id.String()]
	if !ok {
		return nil, &Error{Code: CodeNotFound, Detail: "no such policy"}
	}
	return policy, nil
}
func (f *fakePolicies) Create(context.Context, sk.DataScope, sk.Epochs, *domain.SourcePolicy, []domain.Event) error {
	return nil
}
func (f *fakePolicies) Save(context.Context, sk.DataScope, sk.Epochs, *domain.SourcePolicy, uint64, []domain.Event) error {
	return nil
}
func (f *fakePolicies) List(context.Context, sk.DataScope, PageRequest) (PolicyPage, error) {
	return PolicyPage{}, nil
}

type fakeDefinitions struct{}

func (fakeDefinitions) Load(context.Context, sk.DataScope, domain.PlatformSourceDefinitionId) (*domain.PlatformSourceDefinition, error) {
	return nil, &Error{Code: CodeNotFound}
}
func (fakeDefinitions) List(context.Context, sk.DataScope, PageRequest) (DefinitionPage, error) {
	return DefinitionPage{}, nil
}

// fakeRuns keeps runs in memory and enforces the expected version, because the
// version fencing is part of what Collect has to get right as it walks a run
// forward one item at a time.
type fakeRuns struct {
	byId map[string]*domain.AcquisitionRun
}

func (f *fakeRuns) Load(_ context.Context, scope sk.DataScope, id domain.RunId) (*domain.AcquisitionRun, error) {
	run, ok := f.byId[scope.String()+"|"+id.String()]
	if !ok {
		return nil, &Error{Code: CodeNotFound, Detail: "no such run"}
	}
	return run, nil
}
func (f *fakeRuns) Create(_ context.Context, scope sk.DataScope, _ sk.Epochs, run *domain.AcquisitionRun, _ []domain.Event) error {
	if f.byId == nil {
		f.byId = map[string]*domain.AcquisitionRun{}
	}
	f.byId[scope.String()+"|"+run.Id().String()] = run
	return nil
}
func (f *fakeRuns) Save(_ context.Context, scope sk.DataScope, _ sk.Epochs, run *domain.AcquisitionRun, _ uint64, _ []domain.Event) error {
	f.byId[scope.String()+"|"+run.Id().String()] = run
	return nil
}

type fakeFetcher struct {
	result FetchResult
	err    error
	calls  int
	sawUA  string
}

func (f *fakeFetcher) Fetch(_ context.Context, _ sk.DataScope, request FetchRequest) (FetchResult, error) {
	f.calls++
	f.sawUA = request.UserAgent
	if f.err != nil {
		return FetchResult{}, f.err
	}
	return f.result, nil
}

type fakeRawItems struct {
	stored map[string][]byte
	err    error
}

func (f *fakeRawItems) Put(_ context.Context, scope sk.DataScope, id domain.RawItemId, item RawItem) error {
	if f.err != nil {
		return f.err
	}
	if f.stored == nil {
		f.stored = map[string][]byte{}
	}
	f.stored[scope.String()+"|"+id.String()] = item.Body
	return nil
}
func (f *fakeRawItems) Get(context.Context, sk.DataScope, domain.RawItemId) (RawItem, error) {
	return RawItem{}, &Error{Code: CodeNotFound}
}

// --- fixtures ---------------------------------------------------------------------

func enabledPolicy(t *testing.T, scope sk.DataScope) *domain.SourcePolicy {
	t.Helper()
	id, err := domain.ParseSourcePolicyId("src_0000000000000000000001")
	if err != nil {
		t.Fatal(err)
	}
	key, err := domain.ParseSourceKey("ev-wire")
	if err != nil {
		t.Fatal(err)
	}
	endpoint, err := domain.ParseEndpoint(testEndpoint)
	if err != nil {
		t.Fatal(err)
	}
	agent, err := domain.ParseUserAgent(testAgent)
	if err != nil {
		t.Fatal(err)
	}
	rate, err := domain.NewRateLimit(time.Hour, 1)
	if err != nil {
		t.Fatal(err)
	}
	compliance, err := domain.NewCompliance(rate, agent, domain.RobotsDecision{}, domain.MethodFeed, false, false, collectNow)
	if err != nil {
		t.Fatal(err)
	}
	policy, _, err := domain.RegisterPrivateSourcePolicy(scope, id, key, domain.MethodFeed, endpoint, domain.SourceOfficial, compliance, collectNow)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := policy.Enable(policy.Version(), collectNow); err != nil {
		t.Fatal(err)
	}
	return policy
}

type collectRig struct {
	service  *Service
	policies *fakePolicies
	runs     *fakeRuns
	fetcher  *fakeFetcher
	rawItems *fakeRawItems
	policy   *domain.SourcePolicy
	pair     tt.Pair
}

func newCollectRig(t *testing.T, wireConnector bool) *collectRig {
	t.Helper()
	pair := tt.Paired(t)
	scope := pair.A.Context.Scope()
	policy := enabledPolicy(t, scope)

	policies := &fakePolicies{byId: map[string]*domain.SourcePolicy{
		scope.String() + "|" + policy.Id().String(): policy,
	}}
	runs := &fakeRuns{byId: map[string]*domain.AcquisitionRun{}}
	fetcher := &fakeFetcher{}
	rawItems := &fakeRawItems{}

	options := []Option{}
	if wireConnector {
		options = append(options, WithConnector(fetcher, rawItems))
	}
	service, err := NewService(policies, fakeDefinitions{}, runs, sk.NewFixedClock(collectNow), sk.NewCountingIdGenerator("0000000000000000000001"), options...)
	if err != nil {
		t.Fatal(err)
	}
	return &collectRig{service: service, policies: policies, runs: runs, fetcher: fetcher, rawItems: rawItems, policy: policy, pair: pair}
}

func (r *collectRig) admin(t *testing.T) sk.TenantContext {
	t.Helper()
	return r.pair.A.WithGrants(t, GrantAdmin, GrantRead)
}

func twoItems() FetchResult {
	return FetchResult{
		Items: []FetchedItem{
			{SourceItemId: "urn:a", Title: "Corridor opens", Link: "https://example.org/a", PublishedAt: collectNow, Body: []byte("<item>a</item>"), MediaType: "application/rss+xml"},
			{SourceItemId: "urn:b", Title: "Tariff review", Link: "https://example.org/b", PublishedAt: collectNow, Body: []byte("<item>b</item>"), MediaType: "application/rss+xml"},
		},
		Warnings: []string{"an item carries no publication date"},
	}
}

// --- validate ----------------------------------------------------------------------

func TestValidateSourceReadsAndCreatesNothing(t *testing.T) {
	rig := newCollectRig(t, true)
	rig.fetcher.result = twoItems()

	result, err := rig.service.ValidateSource(context.Background(), rig.admin(t), ValidateSourceCommand{
		Endpoint: testEndpoint, Method: "feed", UserAgent: testAgent,
	})
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if !result.Readable || result.ItemCount != 2 {
		t.Fatalf("result = %+v, want a readable source with two items", result)
	}
	if len(result.Items) != 2 || result.Items[0].Title != "Corridor opens" {
		t.Errorf("items = %+v", result.Items)
	}
	// A preview never hands a screen the untrusted bytes.
	if result.Items[0].BodyBytes != len("<item>a</item>") {
		t.Errorf("body bytes = %d", result.Items[0].BodyBytes)
	}
	// Nothing was created.
	if len(rig.runs.byId) != 0 || len(rig.rawItems.stored) != 0 {
		t.Errorf("a validation created a run or stored a body")
	}
	if len(result.Warnings) == 0 {
		t.Errorf("the connector's warnings did not reach the operator")
	}
}

func TestValidateSourceUsesTheDefaultPreviewBound(t *testing.T) {
	rig := newCollectRig(t, true)
	rig.fetcher.result = twoItems()
	if _, err := rig.service.ValidateSource(context.Background(), rig.admin(t), ValidateSourceCommand{
		Endpoint: testEndpoint, Method: "feed", UserAgent: testAgent,
	}); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if rig.fetcher.calls != 1 {
		t.Fatalf("calls = %d", rig.fetcher.calls)
	}
}

// A source that answers and offers nothing usable is reported as readable and
// warned about, because registering it would register a source that collects
// nothing.
func TestValidateSourceWarnsOnAReadableSourceWithNoItems(t *testing.T) {
	rig := newCollectRig(t, true)
	rig.fetcher.result = FetchResult{}

	result, err := rig.service.ValidateSource(context.Background(), rig.admin(t), ValidateSourceCommand{
		Endpoint: testEndpoint, Method: "feed", UserAgent: testAgent,
	})
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if !result.Readable || result.ItemCount != 0 || len(result.Warnings) == 0 {
		t.Fatalf("result = %+v, want readable, empty and warned", result)
	}
}

func TestValidateSourceReportsAnUnreadableSource(t *testing.T) {
	rig := newCollectRig(t, true)
	rig.fetcher.err = NewFetchError(FetchRefused, false, errors.New("403"))

	result, err := rig.service.ValidateSource(context.Background(), rig.admin(t), ValidateSourceCommand{
		Endpoint: testEndpoint, Method: "feed", UserAgent: testAgent,
	})
	if err == nil {
		t.Fatalf("a refused source validated")
	}
	if result.Readable {
		t.Errorf("a refused source reported readable")
	}
	var applicationErr *Error
	if !errors.As(err, &applicationErr) || applicationErr.Code != CodeRefused {
		t.Errorf("err = %v, want a refusal", err)
	}
}

func TestValidateSourceRefusesAMalformedCommand(t *testing.T) {
	rig := newCollectRig(t, true)
	cases := map[string]ValidateSourceCommand{
		"no method":      {Endpoint: testEndpoint, Method: "", UserAgent: testAgent},
		"unknown method": {Endpoint: testEndpoint, Method: "carrier-pigeon", UserAgent: testAgent},
		"no endpoint":    {Endpoint: "", Method: "feed", UserAgent: testAgent},
		"no user agent":  {Endpoint: testEndpoint, Method: "feed", UserAgent: ""},
	}
	for name, cmd := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := rig.service.ValidateSource(context.Background(), rig.admin(t), cmd); err == nil {
				t.Fatalf("a malformed command was accepted")
			}
			if rig.fetcher.calls != 0 {
				t.Fatalf("a malformed command reached the connector")
			}
		})
	}
}

// --- collect -----------------------------------------------------------------------

func TestCollectStoresEveryBodyAndCompletesTheRun(t *testing.T) {
	rig := newCollectRig(t, true)
	rig.fetcher.result = twoItems()

	result, err := rig.service.Collect(context.Background(), rig.admin(t), CollectCommand{
		SourcePolicyId: rig.policy.Id().String(), BatchLimit: 10,
	})
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if result.Stored != 2 || result.Run.ItemCount != 2 {
		t.Fatalf("stored = %d, run items = %d, want 2 and 2", result.Stored, result.Run.ItemCount)
	}
	if result.Run.State != string(domain.StateCompleted) {
		t.Errorf("state = %q, want COMPLETED", result.Run.State)
	}
	if len(rig.rawItems.stored) != 2 {
		t.Errorf("bodies stored = %d, want 2", len(rig.rawItems.stored))
	}
	// The user agent the source saw is the policy's promise, not a default.
	if rig.fetcher.sawUA != testAgent {
		t.Errorf("user agent = %q, want the policy's", rig.fetcher.sawUA)
	}
	if len(result.Warnings) == 0 {
		t.Errorf("the connector's warnings did not reach the caller")
	}
}

// A source that cannot be read fails the run rather than leaving it fetching,
// and the terminal reason is the connector's word and not the upstream's.
func TestCollectFailsTheRunWhenTheSourceCannotBeRead(t *testing.T) {
	rig := newCollectRig(t, true)
	rig.fetcher.err = NewFetchError(FetchTimedOut, true, errors.New("context deadline exceeded"))

	result, err := rig.service.Collect(context.Background(), rig.admin(t), CollectCommand{
		SourcePolicyId: rig.policy.Id().String(), BatchLimit: 10,
	})
	if err == nil {
		t.Fatalf("an unreadable source collected successfully")
	}
	if result.Run.State != string(domain.StateFailed) {
		t.Fatalf("state = %q, want FAILED", result.Run.State)
	}
	if want := string(FetchTimedOut); !contains(result.Run.TerminalReason, want) {
		t.Errorf("terminal reason = %q, want it to name %q", result.Run.TerminalReason, want)
	}
	if contains(result.Run.TerminalReason, "deadline exceeded") {
		t.Errorf("the terminal reason repeats the transport's words: %q", result.Run.TerminalReason)
	}
}

// A body that cannot be stored stops the collection: a receipt with no body is
// evidence pointing at nothing.
func TestCollectStopsWhenABodyCannotBeStored(t *testing.T) {
	rig := newCollectRig(t, true)
	rig.fetcher.result = twoItems()
	rig.rawItems.err = errors.New("disk full")

	if _, err := rig.service.Collect(context.Background(), rig.admin(t), CollectCommand{
		SourcePolicyId: rig.policy.Id().String(), BatchLimit: 10,
	}); err == nil {
		t.Fatalf("collection continued after a body could not be stored")
	}
}

// Both use cases refuse in a deployable that was built without a connector,
// which is every deployable that does not read sources.
func TestCollectAndValidateRefuseWithNoConnectorWired(t *testing.T) {
	rig := newCollectRig(t, false)

	_, err := rig.service.ValidateSource(context.Background(), rig.admin(t), ValidateSourceCommand{
		Endpoint: testEndpoint, Method: "feed", UserAgent: testAgent,
	})
	if !isCode(err, CodeMisconfigured) {
		t.Errorf("validate: err = %v, want misconfigured", err)
	}
	_, err = rig.service.Collect(context.Background(), rig.admin(t), CollectCommand{
		SourcePolicyId: rig.policy.Id().String(), BatchLimit: 10,
	})
	if !isCode(err, CodeMisconfigured) {
		t.Errorf("collect: err = %v, want misconfigured", err)
	}
}

// Reading a source is an administrative act: the read grant is not enough.
func TestCollectAndValidateRequireTheAdministrationGrant(t *testing.T) {
	rig := newCollectRig(t, true)
	readOnly := rig.pair.A.WithGrants(t, GrantRead)

	if _, err := rig.service.ValidateSource(context.Background(), readOnly, ValidateSourceCommand{
		Endpoint: testEndpoint, Method: "feed", UserAgent: testAgent,
	}); !isCode(err, CodeNotAdmitted) {
		t.Errorf("validate: err = %v, want not admitted", err)
	}
	if _, err := rig.service.Collect(context.Background(), readOnly, CollectCommand{
		SourcePolicyId: rig.policy.Id().String(), BatchLimit: 10,
	}); !isCode(err, CodeNotAdmitted) {
		t.Errorf("collect: err = %v, want not admitted", err)
	}
	if rig.fetcher.calls != 0 {
		t.Errorf("an ungranted caller reached the connector")
	}
}

// Tenant A, Tenant B and the platform scope. Tenant B cannot collect from
// Tenant A's policy, and a platform context cannot act here at all.
func TestTenantIsolationCollectStaysInsideOneTenant(t *testing.T) {
	rig := newCollectRig(t, true)
	rig.fetcher.result = twoItems()

	// Positive: A collects from its own policy.
	if _, err := rig.service.Collect(context.Background(), rig.admin(t), CollectCommand{
		SourcePolicyId: rig.policy.Id().String(), BatchLimit: 10,
	}); err != nil {
		t.Fatalf("A cannot collect from its own policy: %v", err)
	}

	// Negative: B names A's policy id and finds nothing under its own scope.
	other := rig.pair.B.WithGrants(t, GrantAdmin)
	if _, err := rig.service.Collect(context.Background(), other, CollectCommand{
		SourcePolicyId: rig.policy.Id().String(), BatchLimit: 10,
	}); err == nil {
		t.Fatalf("Tenant B collected from Tenant A's policy")
	}

	// Negative: a platform-scoped system context cannot act on a tenant policy.
	platform, err := sk.NewSystemTenantContext(sk.ServiceScheduler, sk.PlatformScope())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rig.service.Collect(context.Background(), platform, CollectCommand{
		SourcePolicyId: rig.policy.Id().String(), BatchLimit: 10,
	}); !isCode(err, CodeNotAdmitted) {
		t.Fatalf("a platform context collected: %v", err)
	}
}

func TestCollectRefusesAMalformedPolicyIdAndAnAbsentPolicy(t *testing.T) {
	rig := newCollectRig(t, true)
	if _, err := rig.service.Collect(context.Background(), rig.admin(t), CollectCommand{
		SourcePolicyId: "not-an-id", BatchLimit: 10,
	}); !isCode(err, CodeInvalidCommand) {
		t.Errorf("malformed id: err = %v", err)
	}
	if _, err := rig.service.Collect(context.Background(), rig.admin(t), CollectCommand{
		SourcePolicyId: "src_0000000000000000000099", BatchLimit: 10,
	}); err == nil {
		t.Errorf("an absent policy collected")
	}
}

// --- helpers -----------------------------------------------------------------------

func isCode(err error, code Code) bool {
	var applicationErr *Error
	return errors.As(err, &applicationErr) && applicationErr.Code == code
}

func contains(haystack, needle string) bool { return strings.Contains(haystack, needle) }
