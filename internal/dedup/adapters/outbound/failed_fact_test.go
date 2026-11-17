package outbound_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/contracts/events"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// A failed pass is announced on EVT-DED-001, the one fact this context
// publishes, so a consumer waiting for the pass stops waiting and can say why.
// These tests pin that fact, its redelivery and the scope it may cross under.

// sharedRunId is the run id both tenants use, so only scope separates them.
const sharedRunId = "drn_4k7m2q9x3b8vn5htgpr61z"

const failureReason = domain.FailureCompareFailed

func failedOrigin() outbound.Origin {
	return outbound.Origin{Placement: tenanttest.CellPrimary, AuthorityEpoch: 1, TenantEpoch: 1}
}

// failedRun admits a pass under threshold bits, optionally starts it over n
// candidates, and fails it. It returns the run and its RunFailed fact.
func failedRun(t *testing.T, scope sk.DataScope, bits int, start bool, n uint32) (*domain.DedupRun, domain.RunFailed) {
	return failedRunWithReason(t, scope, bits, start, n, failureReason)
}

func failedRunWithReason(t *testing.T, scope sk.DataScope, bits int, start bool, n uint32, reason domain.FailureReason) (*domain.DedupRun, domain.RunFailed) {
	t.Helper()
	id, err := domain.ParseRunId(sharedRunId)
	if err != nil {
		t.Fatal(err)
	}
	threshold, err := domain.NewThreshold(bits)
	if err != nil {
		t.Fatal(err)
	}
	run, _, err := domain.AcceptRun(scope, id, threshold, at)
	if err != nil {
		t.Fatalf("AcceptRun: %v", err)
	}
	if start {
		if _, err := run.Start(n, at.Add(time.Minute)); err != nil {
			t.Fatalf("Start: %v", err)
		}
	}
	facts, err := run.Fail(reason, at.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("Fail: %v", err)
	}
	failed, ok := facts[0].(domain.RunFailed)
	if len(facts) != 1 || !ok {
		t.Fatalf("failing a run produced %+v", facts)
	}
	return run, failed
}

// AC-2.1 and AC-2.2: one publication, outcome FAILED, the reason, zero cluster
// and duplicate counts, and the threshold and candidate count the run held.
func TestAFailedPassIsAnnouncedOnEVTDED001(t *testing.T) {
	p := tenanttest.Paired(t)
	for _, tc := range []struct {
		name       string
		start      bool
		candidates uint32
	}{
		{name: "failed while comparing", start: true, candidates: 3},
		{name: "failed before loading candidates", start: false, candidates: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run, failed := failedRun(t, p.A.Scope, 5, tc.start, tc.candidates)

			publication, ok, err := outbound.ToIntegrationEvent(p.A.Scope, failedOrigin(), "evt_1", failed)
			if err != nil || !ok {
				t.Fatalf("a failed pass was not published: ok=%v err=%v", ok, err)
			}
			envelope := publication.Envelope
			if envelope.EventType != "dedup.run.completed.v1" ||
				envelope.AggregateType != domain.AggregateRun || envelope.AggregateId != sharedRunId ||
				envelope.AggregateVersion != run.Version() || envelope.IdempotencyKey != sharedRunId ||
				envelope.DataClassification != "internal" || envelope.Producer != "dedup" ||
				envelope.EventId != "evt_1" || !envelope.OccurredAt.Equal(run.UpdatedAt()) {
				t.Errorf("the envelope is %+v", envelope)
			}
			if envelope.Scope.Kind != "tenant" || envelope.Scope.TenantId != p.A.Tenant.String() ||
				envelope.Routing.ProducerCellId != tenanttest.CellPrimary {
				t.Errorf("the envelope's scope and routing are %+v %+v", envelope.Scope, envelope.Routing)
			}
			want := events.DedupRunCompletedV1{
				RunId: sharedRunId, ThresholdBits: 5, CandidateCount: tc.candidates,
				ClusterCount: 0, DuplicateCount: 0,
				Outcome: "FAILED", TerminalReason: failureReason.String(),
			}
			if got, ok := publication.Payload.(events.DedupRunCompletedV1); !ok || got != want {
				t.Errorf("the payload is %+v, want %+v", publication.Payload, want)
			}
		})
	}
}

// AC-2.3: a redelivered failure is the same fact. The idempotency key is the
// run id, so a re-rendered row under a new event id still names one fact.
func TestARedeliveredFailedPassIsTheSameFact(t *testing.T) {
	p := tenanttest.Paired(t)
	_, failed := failedRun(t, p.A.Scope, domain.DefaultThresholdBits, true, 2)

	first, ok, err := outbound.ToIntegrationEvent(p.A.Scope, failedOrigin(), "evt_1", failed)
	if err != nil || !ok {
		t.Fatalf("first delivery: ok=%v err=%v", ok, err)
	}
	again, ok, err := outbound.ToIntegrationEvent(p.A.Scope, failedOrigin(), "evt_1", failed)
	if err != nil || !ok {
		t.Fatalf("redelivery: ok=%v err=%v", ok, err)
	}
	if !reflect.DeepEqual(first, again) {
		t.Errorf("a redelivery built a different fact:\n%+v\n%+v", first, again)
	}
	rerendered, ok, err := outbound.ToIntegrationEvent(p.A.Scope, failedOrigin(), "evt_2", failed)
	if err != nil || !ok {
		t.Fatalf("re-render: ok=%v err=%v", ok, err)
	}
	if rerendered.Envelope.IdempotencyKey != first.Envelope.IdempotencyKey ||
		!reflect.DeepEqual(rerendered.Payload, first.Payload) {
		t.Errorf("a re-rendered failure is a second fact: %+v vs %+v", rerendered, first)
	}
}

// AC-2.1 through the slice: the service's abandon path leaves a RunFailed in
// the outbox, and exactly one of the pass's facts crosses the boundary.
func TestAPassThatCannotReadItsCandidatesIsAnnouncedAsFailed(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	svc := service(t, store, candidates{err: errors.New("the projection is unavailable")})

	result, err := svc.RunDedup(context.Background(), p.A.Context, application.RunDedupCommand{})
	if !errors.Is(err, application.ErrRefused) || result.RunId == "" {
		t.Fatalf("a broken pass answered %+v, %v", result, err)
	}
	pending, err := store.PendingFacts(p.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	var crossed []outbound.Publication
	for _, record := range pending {
		publication, ok, err := outbound.ToIntegrationEvent(p.A.Scope, failedOrigin(), "evt_1", record.Event)
		if err != nil {
			t.Fatalf("ToIntegrationEvent(%s): %v", record.EventName, err)
		}
		if ok {
			crossed = append(crossed, publication)
		}
	}
	if len(crossed) != 1 {
		t.Fatalf("%d facts crossed the boundary, want 1", len(crossed))
	}
	want := events.DedupRunCompletedV1{
		RunId: result.RunId, ThresholdBits: domain.DefaultThresholdBits, CandidateCount: 0,
		Outcome: "FAILED", TerminalReason: "CANDIDATES_UNREADABLE",
	}
	if got, ok := crossed[0].Payload.(events.DedupRunCompletedV1); !ok || got != want {
		t.Errorf("the payload is %+v, want %+v", crossed[0].Payload, want)
	}
	if crossed[0].Envelope.IdempotencyKey != result.RunId || crossed[0].Envelope.Scope.TenantId != p.A.Tenant.String() {
		t.Errorf("the envelope is %+v", crossed[0].Envelope)
	}
}

// AC-2.5: a completed pass is announced exactly as before: outcome COMPLETED
// and no terminal reason.
func TestACompletedPassIsStillAnnouncedAsCompleted(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	svc := service(t, store, candidates{items: map[string][]domain.Candidate{
		p.A.Scope.String(): {
			candidate(t, 1, "https://news.example/corridor", "Corridor opens", "The corridor opens in March.", at),
			candidate(t, 2, "https://news.example/corridor?ref=x", "Corridor opens", "Other words.", at.Add(time.Hour)),
		},
	}})
	result, err := svc.RunDedup(context.Background(), p.A.Context, application.RunDedupCommand{})
	if err != nil {
		t.Fatalf("RunDedup: %v", err)
	}
	pending, err := store.PendingFacts(p.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	var crossed []outbound.Publication
	for _, record := range pending {
		publication, ok, err := outbound.ToIntegrationEvent(p.A.Scope, failedOrigin(), "evt_1", record.Event)
		if err != nil {
			t.Fatalf("ToIntegrationEvent(%s): %v", record.EventName, err)
		}
		if ok {
			crossed = append(crossed, publication)
		}
	}
	want := events.DedupRunCompletedV1{
		RunId: result.RunId, ThresholdBits: domain.DefaultThresholdBits, CandidateCount: 2,
		ClusterCount: 1, DuplicateCount: 1, Outcome: "COMPLETED",
	}
	if len(crossed) != 1 {
		t.Fatalf("%d facts crossed the boundary, want 1", len(crossed))
	}
	if got, ok := crossed[0].Payload.(events.DedupRunCompletedV1); !ok || got != want {
		t.Errorf("the payload is %+v, want %+v", crossed[0].Payload, want)
	}
}

// TestTenantIsolationAFailedPassIsAnnouncedOnlyUnderItsOwnTenant (AC-2.4):
// identical run ids fail in tenants A and B. Each is published only under the
// scope it was stored in and names only its own tenant; under another tenant's
// scope or the platform scope it is a KeyError and nothing is published. A
// platform-scoped run cannot exist at all (AcceptRun refuses it; see
// domain.TestAPassRefusesARecordItCouldNotJustify).
func TestTenantIsolationAFailedPassIsAnnouncedOnlyUnderItsOwnTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	_, failedA := failedRun(t, p.A.Scope, domain.DefaultThresholdBits, true, 2)
	_, failedB := failedRun(t, p.B.Scope, domain.DefaultThresholdBits, true, 2)

	for _, tc := range []struct {
		name  string
		scope sk.DataScope
		fact  domain.RunFailed
	}{
		{name: "tenant B's failure under tenant A's scope", scope: p.A.Scope, fact: failedB},
		{name: "tenant A's failure under tenant B's scope", scope: p.B.Scope, fact: failedA},
		{name: "tenant A's failure under the platform scope", scope: p.Platform.Scope, fact: failedA},
	} {
		publication, ok, err := outbound.ToIntegrationEvent(tc.scope, failedOrigin(), "evt_1", tc.fact)
		var keyErr *outbound.KeyError
		if !errors.As(err, &keyErr) {
			t.Errorf("%s: error %v, want a KeyError", tc.name, err)
		} else if keyErr == outbound.ErrUnscoped {
			t.Errorf("%s: got ErrUnscoped (%v), want scope-mismatch KeyError", tc.name, err)
		}
		if ok || !reflect.DeepEqual(publication, outbound.Publication{}) {
			t.Errorf("%s: something was published: %+v", tc.name, publication)
		}
	}

	for _, tc := range []struct {
		fixture tenanttest.Fixture
		other   tenanttest.Fixture
		fact    domain.RunFailed
	}{
		{fixture: p.A, other: p.B, fact: failedA},
		{fixture: p.B, other: p.A, fact: failedB},
	} {
		publication, ok, err := outbound.ToIntegrationEvent(tc.fixture.Scope, failedOrigin(), "evt_1", tc.fact)
		if err != nil || !ok {
			t.Fatalf("%s: its own failure was not published: ok=%v err=%v", tc.fixture.Name, ok, err)
		}
		if publication.Envelope.Scope.TenantId != tc.fixture.Tenant.String() ||
			publication.Envelope.Scope.TenantId == tc.other.Tenant.String() {
			t.Errorf("%s: the fact names tenant %q", tc.fixture.Name, publication.Envelope.Scope.TenantId)
		}
		if publication.Envelope.IdempotencyKey != sharedRunId || publication.Envelope.AggregateId != sharedRunId {
			t.Errorf("%s: the fact names %+v", tc.fixture.Name, publication.Envelope)
		}
		if got, ok := publication.Payload.(events.DedupRunCompletedV1); !ok || got.Outcome != "FAILED" {
			t.Errorf("%s: the payload is %+v", tc.fixture.Name, publication.Payload)
		}
	}
}

// AC-7.2: every closed FailureReason translates to its documented canonical
// string on EVT-DED-001, and a synthetic fact outside the closed vocabulary is
// refused at the boundary.
func TestEveryFailureReasonTranslatesToItsDocumentedCanonicalString(t *testing.T) {
	p := tenanttest.Paired(t)
	documented := map[domain.FailureReason]string{
		domain.FailureCandidatesUnreadable: "CANDIDATES_UNREADABLE",
		domain.FailureCompareFailed:        "COMPARE_FAILED",
		domain.FailureStoreFailed:          "STORE_FAILED",
	}
	all := domain.AllFailureReasons()
	if len(all) != len(documented) {
		t.Fatalf("AllFailureReasons has %d values, documented map has %d", len(all), len(documented))
	}
	for _, reason := range all {
		wantReason, ok := documented[reason]
		if !ok {
			t.Fatalf("undocumented FailureReason %q", reason)
		}
		_, failed := failedRunWithReason(t, p.A.Scope, domain.DefaultThresholdBits, true, 2, reason)
		pub, published, err := outbound.ToIntegrationEvent(p.A.Scope, failedOrigin(), "evt_1", failed)
		if err != nil || !published {
			t.Fatalf("%s: ToIntegrationEvent = published=%v err=%v", reason, published, err)
		}
		payload, ok := pub.Payload.(events.DedupRunCompletedV1)
		if !ok {
			t.Fatalf("%s: payload type = %T", reason, pub.Payload)
		}
		if payload.Outcome != "FAILED" || payload.TerminalReason != wantReason ||
			payload.ClusterCount != 0 || payload.DuplicateCount != 0 {
			t.Errorf("%s: payload = %+v, want TerminalReason %q", reason, payload, wantReason)
		}
	}

	// Even if a caller builds a synthetic RunFailed bypassing DedupRun.Fail,
	// the outbound translator refuses an unclosed reason.
	_, legitimate := failedRun(t, p.A.Scope, domain.DefaultThresholdBits, true, 2)
	legitimate.Reason = domain.FailureReason("free text from caller")
	pub, published, err := outbound.ToIntegrationEvent(p.A.Scope, failedOrigin(), "evt_1", legitimate)
	var keyErr *outbound.KeyError
	if !errors.As(err, &keyErr) || published || !reflect.DeepEqual(pub, outbound.Publication{}) {
		t.Errorf("unclosed RunFailed.Reason crossed boundary: pub=%+v published=%v err=%v", pub, published, err)
	}
}

// A stored failed run round-trips its closed FailureReason through runRecord
// without changing the stored record shape or key.
func TestAStoredFailedRunRoundTripsItsFailureReason(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	svc := service(t, store, candidates{err: errors.New("projection unavailable")})

	result, err := svc.RunDedup(context.Background(), p.A.Context, application.RunDedupCommand{})
	if !errors.Is(err, application.ErrRefused) {
		t.Fatalf("RunDedup = %v, want ErrRefused", err)
	}
	id, err := domain.ParseRunId(result.RunId)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := store.Runs().Load(context.Background(), p.A.Scope, id)
	if err != nil {
		t.Fatalf("Runs.Load: %v", err)
	}
	if stored.State() != domain.StateFailed || stored.TerminalReason() != domain.FailureCandidatesUnreadable {
		t.Errorf("loaded run = state %s reason %q, want FAILED / CANDIDATES_UNREADABLE", stored.State(), stored.TerminalReason())
	}
}

// AC-8.1: a COMPLETED and a FAILED EVT-DED-001 publication built by the real
// translator from fixed inputs byte-match the pinned contract goldens.
func TestGoldenTranslatorEVTDED001MatchesContractGoldens(t *testing.T) {
	p := tenanttest.Paired(t)
	startAt := time.Date(2026, 9, 7, 12, 0, 0, 0, time.UTC)
	runId, err := domain.ParseRunId(sharedRunId)
	if err != nil {
		t.Fatal(err)
	}
	defaultTh, err := domain.NewThreshold(domain.DefaultThresholdBits)
	if err != nil {
		t.Fatal(err)
	}
	fiveTh, err := domain.NewThreshold(5)
	if err != nil {
		t.Fatal(err)
	}
	cid, err := domain.ParseClusterId("dcl_2m9q4x7k3b8vn5htgpr61z")
	if err != nil {
		t.Fatal(err)
	}
	c1 := candidate(t, 1, "https://news.example/a", "Corridor opens", "One.", startAt)
	c2 := candidate(t, 2, "https://news.example/a?ref=x", "Corridor opens", "Two.", startAt.Add(time.Minute))
	cluster, err := domain.NewCluster(p.A.Scope, cid, []domain.Candidate{c1, c2}, startAt)
	if err != nil {
		t.Fatal(err)
	}

	completedRun, _, err := domain.AcceptRun(p.A.Scope, runId, defaultTh, startAt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := completedRun.Start(2, startAt.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	completedFacts, err := completedRun.Complete([]domain.DuplicateCluster{cluster}, startAt.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	completedEvent := completedFacts[len(completedFacts)-1]

	failedRunObj, _, err := domain.AcceptRun(p.A.Scope, runId, fiveTh, startAt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := failedRunObj.Start(3, startAt.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	failedFacts, err := failedRunObj.Fail(domain.FailureCompareFailed, startAt.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	failedEvent := failedFacts[0]

	for _, tc := range []struct {
		name  string
		event domain.Event
		file  string
	}{
		{name: "completed", event: completedEvent, file: "dedup.run.completed.v1.completed.golden.json"},
		{name: "failed", event: failedEvent, file: "dedup.run.completed.v1.failed.golden.json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pub, ok, err := outbound.ToIntegrationEvent(p.A.Scope, failedOrigin(), "evt_0000000000000001", tc.event)
			if err != nil || !ok {
				t.Fatalf("ToIntegrationEvent: ok=%v err=%v", ok, err)
			}
			encoded, err := events.Encode(pub.Envelope, pub.Payload)
			if err != nil {
				t.Fatalf("events.Encode: %v", err)
			}
			indented, err := json.MarshalIndent(json.RawMessage(encoded), "", "  ")
			if err != nil {
				t.Fatalf("json.MarshalIndent: %v", err)
			}
			got := append(indented, '\n')
			want, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "contracts", "events", "testdata", tc.file))
			if err != nil {
				t.Fatalf("read golden: %v", err)
			}
			if string(got) != string(want) {
				t.Fatalf("translator output does not match %s:\n--- want ---\n%s--- got ---\n%s", tc.file, want, got)
			}
		})
	}
}
