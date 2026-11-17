package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func runId(t *testing.T) domain.RunId {
	t.Helper()
	id, err := domain.ParseRunId("drn_4k7m2q9x3b8vn5htgpr61z")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func defaultThreshold(t *testing.T) domain.Threshold {
	t.Helper()
	th, err := domain.NewThreshold(domain.DefaultThresholdBits)
	if err != nil {
		t.Fatal(err)
	}
	return th
}

func acceptedRun(t *testing.T, scope sk.DataScope) *domain.DedupRun {
	t.Helper()
	r, events, err := domain.AcceptRun(scope, runId(t), defaultThreshold(t), t0)
	if err != nil {
		t.Fatalf("AcceptRun: %v", err)
	}
	if len(events) != 1 || events[0].EventName() != domain.EventRunAccepted {
		t.Fatalf("accepting a run produced %v", events)
	}
	return r
}

// A pass runs from admission to a recorded set of clusters, and every step is
// a fact somebody can read afterwards.
func TestAPassRecordsWhatItDecidedAndUnderWhichPolicy(t *testing.T) {
	p := tenanttest.Paired(t)
	run := acceptedRun(t, p.A.Scope)
	if run.State() != domain.StateAccepted || run.Threshold().Bits() != domain.DefaultThresholdBits {
		t.Fatalf("a new run is %+v", run)
	}

	if _, err := run.Start(3, t0.Add(time.Minute)); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if run.State() != domain.StateClustering || run.CandidateCount() != 3 {
		t.Errorf("a started run is %+v", run)
	}

	first := candidate(t, 1, "https://news.example/a", "Corridor opens", "One.", t0)
	second := candidate(t, 2, "https://news.example/a?utm_source=x", "Corridor opens", "Two.", t0.Add(time.Hour))
	cluster, err := domain.NewCluster(p.A.Scope, clusterId(t), []domain.Candidate{first, second}, t0)
	if err != nil {
		t.Fatal(err)
	}

	events, err := run.Complete([]domain.DuplicateCluster{cluster}, t0.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if run.State() != domain.StateCompleted || run.ClusterCount() != 1 || run.DuplicateCount() != 1 {
		t.Errorf("a completed run is %+v", run)
	}
	if len(run.Clusters()) != 1 || run.Clusters()[0].String() != cluster.Id().String() {
		t.Errorf("a completed run does not name its clusters: %v", run.Clusters())
	}

	// The facts: one cluster formed, then the pass completed. The completion is
	// EVT-DED-001, and it carries the threshold so the decision is reproducible.
	if len(events) != 2 || events[0].EventName() != domain.EventClusterFormed || events[1].EventName() != domain.EventRunCompleted {
		t.Fatalf("the facts are %v", names(events))
	}
	completed, ok := events[1].(domain.RunCompleted)
	if !ok {
		t.Fatalf("the completion fact is %T", events[1])
	}
	if completed.ThresholdBits != domain.DefaultThresholdBits || completed.CandidateCount != 3 ||
		completed.ClusterCount != 1 || completed.DuplicateCount != 1 {
		t.Errorf("the completion fact is %+v", completed)
	}
	for _, e := range events {
		if !e.Scope().Equal(p.A.Scope) || e.AggregateId() == "" || e.OccurredAt().IsZero() {
			t.Errorf("a fact does not carry its scope and subject: %+v", e)
		}
	}
	formed := events[0].(domain.ClusterFormed)
	if formed.RunId != run.Id().String() || formed.Primary.Id() != first.Ref().Id() || len(formed.Members) != 2 {
		t.Errorf("the cluster fact is %+v", formed)
	}
}

// A pass that stopped decided nothing, and says why.
func TestAFailedPassDecidesNothing(t *testing.T) {
	p := tenanttest.Paired(t)
	run := acceptedRun(t, p.A.Scope)
	if _, err := run.Start(2, t0); err != nil {
		t.Fatal(err)
	}
	wantVersion := run.Version()
	if _, err := run.Fail("", t0); !errors.Is(err, domain.ErrInvalidFailureReason) {
		t.Errorf("a run failed for no recorded reason: %v", err)
	}
	if _, err := run.Fail(domain.FailureReason("arbitrary"), t0); !errors.Is(err, domain.ErrInvalidFailureReason) {
		t.Errorf("a run failed for an unclosed reason: %v", err)
	}
	if run.State() != domain.StateClustering || run.Version() != wantVersion || run.TerminalReason() != "" {
		t.Errorf("a refused failure mutated state/version/reason: %+v", run)
	}
	events, err := run.Fail(domain.FailureCandidatesUnreadable, t0.Add(time.Minute))
	if err != nil {
		t.Fatalf("Fail: %v", err)
	}
	if run.State() != domain.StateFailed || run.ClusterCount() != 0 || run.DuplicateCount() != 0 ||
		run.TerminalReason() != domain.FailureCandidatesUnreadable || len(events) != 1 || events[0].EventName() != domain.EventRunFailed {
		t.Errorf("a failed run is %+v with facts %v", run, names(events))
	}

	// Both ends are terminal: a finished pass is evidence, and another attempt
	// is another pass with its own identity.
	if _, err := run.Complete(nil, t0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Error("a failed run was completed afterwards")
	}
	if _, err := run.Start(2, t0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Error("a failed run was restarted")
	}
}

// A failed pass records the threshold it was admitted under and the candidates
// it had loaded, so the fact announcing it is as reproducible as a completion
// (ADR-0024 decision 7). A pass that failed before loading anything says 0.
func TestAFailedPassRecordsTheThresholdAndCandidateCountItRanUnder(t *testing.T) {
	p := tenanttest.Paired(t)
	five, err := domain.NewThreshold(5)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		start      bool
		candidates uint32
	}{
		{name: "failed while comparing", start: true, candidates: 3},
		{name: "failed before loading candidates", start: false, candidates: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run, _, err := domain.AcceptRun(p.A.Scope, runId(t), five, t0)
			if err != nil {
				t.Fatalf("AcceptRun: %v", err)
			}
			if tc.start {
				if _, err := run.Start(tc.candidates, t0); err != nil {
					t.Fatalf("Start: %v", err)
				}
			}
			events, err := run.Fail(domain.FailureCompareFailed, t0.Add(time.Minute))
			if err != nil {
				t.Fatalf("Fail: %v", err)
			}
			if len(events) != 1 {
				t.Fatalf("failing a run produced %v", names(events))
			}
			failed, ok := events[0].(domain.RunFailed)
			if !ok {
				t.Fatalf("the failure fact is %T", events[0])
			}
			if failed.ThresholdBits != 5 || failed.CandidateCount != tc.candidates ||
				failed.Reason != domain.FailureCompareFailed {
				t.Errorf("the failure fact is %+v, want threshold 5 and %d candidates", failed, tc.candidates)
			}
			if failed.AggregateId() != run.Id().String() || failed.AggregateVersion() != run.Version() ||
				!failed.Scope().Equal(p.A.Scope) {
				t.Errorf("the failure fact does not name its run: %+v", failed)
			}
		})
	}
}

// The state table is the specification, self-transitions included.
func TestTheRunStateTableIsTheSpecification(t *testing.T) {
	legal := map[string]bool{
		"ACCEPTED>CLUSTERING": true, "ACCEPTED>FAILED": true,
		"CLUSTERING>COMPLETED": true, "CLUSTERING>FAILED": true,
	}
	states := domain.AllRunStates()
	if len(states) != 4 {
		t.Fatalf("there are %d states", len(states))
	}
	for _, from := range states {
		for _, to := range states {
			key := from.String() + ">" + to.String()
			err := domain.CheckRunTransition(from, to)
			if legal[key] && err != nil {
				t.Errorf("%s is refused: %v", key, err)
			}
			if !legal[key] && err == nil {
				t.Errorf("%s is allowed", key)
			}
		}
	}
	if !domain.StateCompleted.IsTerminal() || !domain.StateFailed.IsTerminal() ||
		domain.StateAccepted.IsTerminal() || domain.StateClustering.IsTerminal() {
		t.Error("the terminal states are wrong")
	}
	for _, bad := range []string{"", "accepted", "DONE", "CLUSTERED"} {
		if _, err := domain.ParseRunState(bad); !errors.Is(err, domain.ErrUnknownState) {
			t.Errorf("ParseRunState(%q) was accepted", bad)
		}
	}
}

// A pass refuses the things that would make its record untrue: another
// tenant's cluster, an article in two clusters, more candidates than one pass
// may compare, and a run with no recorded policy.
func TestAPassRefusesARecordItCouldNotJustify(t *testing.T) {
	p := tenanttest.Paired(t)

	if _, _, err := domain.AcceptRun(sk.PlatformScope(), runId(t), defaultThreshold(t), t0); !errors.Is(err, domain.ErrInvalidScope) {
		t.Error("a run was admitted under the platform scope")
	}
	if _, _, err := domain.AcceptRun(p.A.Scope, domain.RunId{}, defaultThreshold(t), t0); !errors.Is(err, domain.ErrInvalidId) {
		t.Error("a run with no id was admitted")
	}
	if _, _, err := domain.AcceptRun(p.A.Scope, runId(t), domain.Threshold{}, t0); !errors.Is(err, domain.ErrInvalidThreshold) {
		t.Error("a run was admitted with no recorded threshold")
	}
	for _, bad := range []string{"", "drn", "drn_short", "dcl_4k7m2q9x3b8vn5htgpr61z"} {
		if _, err := domain.ParseRunId(bad); !errors.Is(err, domain.ErrInvalidId) {
			t.Errorf("ParseRunId(%q) was accepted", bad)
		}
	}

	run := acceptedRun(t, p.A.Scope)
	if _, err := run.Start(domain.MaxCandidatesPerRun+1, t0); !errors.Is(err, domain.ErrInvalidMember) {
		t.Error("a pass was started over an unbounded candidate set")
	}
	if _, err := run.Start(4, t0); err != nil {
		t.Fatal(err)
	}

	first := candidate(t, 1, "https://news.example/a", "Corridor opens", "One.", t0)
	second := candidate(t, 2, "https://news.example/a?utm_source=x", "Corridor opens", "Two.", t0.Add(time.Hour))
	third := candidate(t, 3, "https://news.example/a?ref=x", "Corridor opens", "Three.", t0.Add(2*time.Hour))

	mine, err := domain.NewCluster(p.A.Scope, clusterId(t), []domain.Candidate{first, second}, t0)
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := domain.NewCluster(p.B.Scope, clusterId(t), []domain.Candidate{first, second}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := run.Complete([]domain.DuplicateCluster{theirs}, t0); !errors.Is(err, domain.ErrInvalidScope) {
		t.Error("a run recorded another tenant's cluster")
	}

	otherId, err := domain.ParseClusterId("dcl_7h3k9m2q4x8vn5btgpr61z")
	if err != nil {
		t.Fatal(err)
	}
	overlapping, err := domain.NewCluster(p.A.Scope, otherId, []domain.Candidate{second, third}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := run.Complete([]domain.DuplicateCluster{mine, overlapping}, t0); !errors.Is(err, domain.ErrDuplicateMember) {
		t.Error("a run placed one article in two clusters")
	}
	if run.State() != domain.StateClustering {
		t.Error("a refused completion still moved the run")
	}
}

// A stored pass is re-checked when it is read back.
func TestAStoredPassIsRecheckedWhenItIsReadBack(t *testing.T) {
	p := tenanttest.Paired(t)
	ids := []domain.ClusterId{clusterId(t)}

	stored, err := domain.RehydrateRun(p.A.Scope, runId(t), domain.StateCompleted, defaultThreshold(t), 4, ids, 1, "", 3, t0, t0)
	if err != nil {
		t.Fatalf("RehydrateRun: %v", err)
	}
	if stored.ClusterCount() != 1 || stored.CandidateCount() != 4 || stored.Version() != 3 ||
		stored.AcceptedAt().IsZero() || stored.UpdatedAt().IsZero() {
		t.Errorf("a stored run did not rebuild: %+v", stored)
	}

	storedFailed, err := domain.RehydrateRun(p.A.Scope, runId(t), domain.StateFailed, defaultThreshold(t), 4, nil, 0, domain.FailureStoreFailed, 3, t0, t0)
	if err != nil {
		t.Fatalf("RehydrateRun failed run: %v", err)
	}
	if storedFailed.State() != domain.StateFailed || storedFailed.TerminalReason() != domain.FailureStoreFailed {
		t.Errorf("a stored failed run did not rebuild: %+v", storedFailed)
	}

	for name, call := range map[string]func() error{
		"platform scope": func() error {
			_, err := domain.RehydrateRun(sk.PlatformScope(), runId(t), domain.StateCompleted, defaultThreshold(t), 4, ids, 1, "", 3, t0, t0)
			return err
		},
		"no id": func() error {
			_, err := domain.RehydrateRun(p.A.Scope, domain.RunId{}, domain.StateCompleted, defaultThreshold(t), 4, ids, 1, "", 3, t0, t0)
			return err
		},
		"unknown state": func() error {
			_, err := domain.RehydrateRun(p.A.Scope, runId(t), domain.RunState("DONE"), defaultThreshold(t), 4, ids, 1, "", 3, t0, t0)
			return err
		},
		"no threshold": func() error {
			_, err := domain.RehydrateRun(p.A.Scope, runId(t), domain.StateCompleted, domain.Threshold{}, 4, ids, 1, "", 3, t0, t0)
			return err
		},
		"no version": func() error {
			_, err := domain.RehydrateRun(p.A.Scope, runId(t), domain.StateCompleted, defaultThreshold(t), 4, ids, 1, "", 0, t0, t0)
			return err
		},
		"unbounded candidates": func() error {
			_, err := domain.RehydrateRun(p.A.Scope, runId(t), domain.StateCompleted, defaultThreshold(t), domain.MaxCandidatesPerRun+1, ids, 1, "", 3, t0, t0)
			return err
		},
		"failed with no reason": func() error {
			_, err := domain.RehydrateRun(p.A.Scope, runId(t), domain.StateFailed, defaultThreshold(t), 4, nil, 0, "", 3, t0, t0)
			return err
		},
		"failed with unknown reason": func() error {
			_, err := domain.RehydrateRun(p.A.Scope, runId(t), domain.StateFailed, defaultThreshold(t), 4, nil, 0, domain.FailureReason("arbitrary"), 3, t0, t0)
			return err
		},
		"completed with reason": func() error {
			_, err := domain.RehydrateRun(p.A.Scope, runId(t), domain.StateCompleted, defaultThreshold(t), 4, ids, 1, domain.FailureCandidatesUnreadable, 3, t0, t0)
			return err
		},
		"more clusters than candidates": func() error {
			_, err := domain.RehydrateRun(p.A.Scope, runId(t), domain.StateCompleted, defaultThreshold(t), 0, ids, 1, "", 3, t0, t0)
			return err
		},
	} {
		if err := call(); err == nil {
			t.Errorf("a stored run with %s was accepted", name)
		}
	}
}

// TestFailureReasonVocabularyIsClosed pins the closed enum of failure reasons
// and refuses any value outside it without advancing the run.
func TestFailureReasonVocabularyIsClosed(t *testing.T) {
	p := tenanttest.Paired(t)
	want := map[domain.FailureReason]string{
		domain.FailureCandidatesUnreadable: "CANDIDATES_UNREADABLE",
		domain.FailureCompareFailed:        "COMPARE_FAILED",
		domain.FailureStoreFailed:          "STORE_FAILED",
	}
	reasons := domain.AllFailureReasons()
	if len(reasons) != len(want) {
		t.Fatalf("AllFailureReasons returned %d reasons, want %d", len(reasons), len(want))
	}
	for _, reason := range reasons {
		canonical, ok := want[reason]
		if !ok {
			t.Fatalf("unexpected failure reason %q", reason)
		}
		if reason.String() != canonical || !reason.IsValid() {
			t.Errorf("reason %q has String=%q IsValid=%v", reason, reason.String(), reason.IsValid())
		}
		parsed, err := domain.ParseFailureReason(canonical)
		if err != nil || parsed != reason {
			t.Errorf("ParseFailureReason(%q) = %q, %v", canonical, parsed, err)
		}
		run := acceptedRun(t, p.A.Scope)
		events, err := run.Fail(reason, t0.Add(time.Minute))
		if err != nil || len(events) != 1 {
			t.Fatalf("Fail(%q) = %v, %v", reason, events, err)
		}
		failed := events[0].(domain.RunFailed)
		if failed.Reason != reason || run.TerminalReason() != reason {
			t.Errorf("recorded reason %q / %q, want %q", run.TerminalReason(), failed.Reason, reason)
		}
	}

	for _, bad := range []string{"", "candidates_unreadable", "the candidate source was unreadable", "OTHER"} {
		if _, err := domain.ParseFailureReason(bad); !errors.Is(err, domain.ErrInvalidFailureReason) {
			t.Errorf("ParseFailureReason(%q) = %v, want ErrInvalidFailureReason", bad, err)
		}
		if domain.FailureReason(bad).IsValid() {
			t.Errorf("FailureReason(%q).IsValid() = true, want false", bad)
		}
		run := acceptedRun(t, p.A.Scope)
		versionBefore := run.Version()
		if _, err := run.Fail(domain.FailureReason(bad), t0.Add(time.Minute)); !errors.Is(err, domain.ErrInvalidFailureReason) {
			t.Errorf("Fail(%q) = %v, want ErrInvalidFailureReason", bad, err)
		}
		if run.State() != domain.StateAccepted || run.Version() != versionBefore || run.TerminalReason() != "" {
			t.Errorf("Fail(%q) mutated run: state=%s version=%d reason=%q", bad, run.State(), run.Version(), run.TerminalReason())
		}
	}
}

// TestTenantIsolationARunNeverRecordsAnotherTenantsDecision keeps the scope on
// the aggregate rather than on the caller's word.
func TestTenantIsolationARunNeverRecordsAnotherTenantsDecision(t *testing.T) {
	p := tenanttest.Paired(t)
	mine := acceptedRun(t, p.A.Scope)
	if _, err := mine.Start(2, t0); err != nil {
		t.Fatal(err)
	}
	first := candidate(t, 1, "https://news.example/a", "Corridor opens", "One.", t0)
	second := candidate(t, 2, "https://news.example/a?utm_source=x", "Corridor opens", "Two.", t0.Add(time.Hour))
	theirs, err := domain.NewCluster(p.B.Scope, clusterId(t), []domain.Candidate{first, second}, t0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mine.Complete([]domain.DuplicateCluster{theirs}, t0); !errors.Is(err, domain.ErrInvalidScope) {
		t.Fatalf("tenant A's run recorded tenant B's cluster: %v", err)
	}
	events, err := mine.Complete(nil, t0)
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	for _, e := range events {
		if !e.Scope().Equal(p.A.Scope) || e.Scope().Equal(p.B.Scope) {
			t.Errorf("a fact escaped its scope: %+v", e)
		}
	}
}

func names(events []domain.Event) []string {
	out := make([]string, 0, len(events))
	for _, e := range events {
		out = append(out, e.EventName())
	}
	return out
}
