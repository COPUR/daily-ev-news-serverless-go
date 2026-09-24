package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

var completionAt = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

const completionRun = "drn_4k7m2q9x3b8vn5htgpr61z"

// ledgerRuns is a run repository that keeps what was committed, so a test can
// see exactly what one completion wrote. Its SaveCompleted is all-or-nothing
// like the outbound adapter's: an injected refusal stores nothing.
type ledgerRuns struct {
	runs map[string]domain.DedupRun

	completeErr error // refuse the completion commit, storing nothing
	landThenErr bool  // store the completion, then report the answer as lost
	loadErr     error // refuse every Load

	commits  int
	clusters []domain.DuplicateCluster
	events   []domain.Event
	// fences is every set of fences a write was handed, in order.
	fences []sk.Epochs
}

func newLedgerRuns() *ledgerRuns { return &ledgerRuns{runs: map[string]domain.DedupRun{}} }

func (l *ledgerRuns) key(scope sk.DataScope, id domain.RunId) string {
	return scope.String() + "|" + id.String()
}

func (l *ledgerRuns) Load(_ context.Context, scope sk.DataScope, id domain.RunId) (*domain.DedupRun, error) {
	if l.loadErr != nil {
		return nil, l.loadErr
	}
	run, ok := l.runs[l.key(scope, id)]
	if !ok {
		return nil, application.ErrNotFound
	}
	return &run, nil
}

func (l *ledgerRuns) Create(_ context.Context, scope sk.DataScope, fences sk.Epochs, run *domain.DedupRun, _ []domain.Event) error {
	l.fences = append(l.fences, fences)
	l.runs[l.key(scope, run.Id())] = *run
	return nil
}

func (l *ledgerRuns) Save(_ context.Context, scope sk.DataScope, fences sk.Epochs, run *domain.DedupRun, expected uint64, _ []domain.Event) error {
	l.fences = append(l.fences, fences)
	stored, ok := l.runs[l.key(scope, run.Id())]
	if !ok {
		return application.ErrNotFound
	}
	if stored.Version() != expected {
		return application.ErrVersionConflict
	}
	l.runs[l.key(scope, run.Id())] = *run
	return nil
}

func (l *ledgerRuns) SaveCompleted(_ context.Context, scope sk.DataScope, fences sk.Epochs, run *domain.DedupRun, expected uint64,
	clusters []domain.DuplicateCluster, events []domain.Event) error {
	l.fences = append(l.fences, fences)
	if l.completeErr != nil {
		return l.completeErr
	}
	stored, ok := l.runs[l.key(scope, run.Id())]
	if !ok {
		return application.ErrNotFound
	}
	if stored.Version() != expected {
		return application.ErrVersionConflict
	}
	l.commits++
	l.runs[l.key(scope, run.Id())] = *run
	l.clusters = append(l.clusters, clusters...)
	l.events = append(l.events, events...)
	if l.landThenErr {
		return errors.New("the connection dropped before the answer arrived")
	}
	return nil
}

type fixedCandidates []domain.Candidate

func (f fixedCandidates) Candidates(context.Context, sk.DataScope, int) ([]domain.Candidate, error) {
	return f, nil
}

func dupCandidate(t *testing.T, articleId, url, body string, published time.Time) domain.Candidate {
	t.Helper()
	ref, err := domain.NewArticleRef(articleId, 1)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := domain.Canonicalize(url)
	if err != nil {
		t.Fatal(err)
	}
	c, err := domain.NewCandidate(ref, canonical, domain.ComputeFingerprint("Story "+canonical.String(), body), published)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// twoStories is two stories, each told twice at the same canonical address:
// two clusters from one pass.
func twoStories(t *testing.T) fixedCandidates {
	t.Helper()
	return fixedCandidates{
		dupCandidate(t, "art_0000000000000000000001", "https://news.example/corridor", "One.", completionAt),
		dupCandidate(t, "art_0000000000000000000002", "https://news.example/corridor?utm_source=x", "Two.", completionAt.Add(time.Hour)),
		dupCandidate(t, "art_0000000000000000000003", "https://news.example/battery", "Three.", completionAt),
		dupCandidate(t, "art_0000000000000000000004", "https://news.example/battery?utm_source=y", "Four.", completionAt.Add(time.Hour)),
	}
}

func completionService(t *testing.T, runs *ledgerRuns) *application.Service {
	t.Helper()
	svc, err := application.NewService(runs, stubClusters{}, stubProposals{}, twoStories(t),
		sk.NewFixedClock(completionAt), sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

// A pass's clusters and the facts announcing them reach storage in the same
// call as the run's completion, so no crash can fall between them. Every
// cluster has its ClusterFormed, every ClusterFormed names a committed
// cluster, and the RunCompleted closes the same commit.
func TestAPassCommitsItsClustersAndTheirFactsInOneWrite(t *testing.T) {
	p := tenanttest.Paired(t)
	runs := newLedgerRuns()
	svc := completionService(t, runs)

	result, err := svc.RunDedup(context.Background(), p.A.Context, application.RunDedupCommand{RunId: completionRun})
	if err != nil {
		t.Fatalf("RunDedup: %v", err)
	}
	if result.State != domain.StateCompleted.String() || result.ClusterCount != 2 {
		t.Fatalf("the pass reported %+v", result)
	}
	if runs.commits != 1 || len(runs.clusters) != 2 {
		t.Fatalf("%d completion commits carried %d clusters, want 1 carrying 2", runs.commits, len(runs.clusters))
	}

	formed := map[string]domain.ClusterFormed{}
	for _, e := range runs.events {
		if f, ok := e.(domain.ClusterFormed); ok {
			formed[f.AggregateId()] = f
		}
	}
	if len(formed) != len(runs.clusters) {
		t.Fatalf("%d clusters were committed with %d ClusterFormed facts", len(runs.clusters), len(formed))
	}
	for _, c := range runs.clusters {
		f, ok := formed[c.Id().String()]
		if !ok {
			t.Fatalf("cluster %s was committed with no fact announcing it", c.Id())
		}
		if f.RunId != completionRun || !f.Primary.Equal(c.Primary()) || !f.Scope().Equal(p.A.Scope) {
			t.Errorf("the fact for %s announces %+v", c.Id(), f)
		}
	}
	last := runs.events[len(runs.events)-1]
	if last.EventName() != domain.EventRunCompleted || last.AggregateId() != completionRun {
		t.Errorf("the commit closes with %s for %s, want the run's completion", last.EventName(), last.AggregateId())
	}
	// Every write of the pass carries the fences the command was admitted
	// under, so the facts it renders at commit name them (ADR-0026 decision 8).
	if len(runs.fences) != 3 {
		t.Fatalf("the pass made %d writes, want create, start and completion", len(runs.fences))
	}
	for i, fences := range runs.fences {
		if fences != p.A.Context.Epochs() {
			t.Errorf("write %d carried fences %+v, want the admitted %+v", i, fences, p.A.Context.Epochs())
		}
	}

	// The cluster ids derive from the run, not from the id generator, so this
	// pass can only ever name these clusters.
	runId, err := domain.ParseRunId(completionRun)
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range runs.clusters {
		want, err := domain.ClusterIdFor(runId, i+1)
		if err != nil {
			t.Fatal(err)
		}
		if c.Id() != want {
			t.Errorf("cluster %d is %s, want the id derived from the run: %s", i+1, c.Id(), want)
		}
	}
}

// When the one write is refused, nothing it carried is stored: no cluster, no
// fact, and the pass is closed as failed rather than left looking completed or
// stuck in CLUSTERING.
func TestACompletionThatCannotBeStoredLeavesNoDecisionAndClosesThePassFailed(t *testing.T) {
	p := tenanttest.Paired(t)
	runs := newLedgerRuns()
	runs.completeErr = errors.New("the table is on fire")
	svc := completionService(t, runs)

	result, err := svc.RunDedup(context.Background(), p.A.Context, application.RunDedupCommand{RunId: completionRun})
	if !errors.Is(err, application.ErrRefused) {
		t.Fatalf("a refused completion was not refused: %v", err)
	}
	if result.State != domain.StateFailed.String() || result.ClusterCount != 0 || result.DuplicateCount != 0 {
		t.Errorf("the pass reported %+v", result)
	}
	if runs.commits != 0 || len(runs.clusters) != 0 || len(runs.events) != 0 {
		t.Errorf("a refused completion stored %d clusters and %d facts", len(runs.clusters), len(runs.events))
	}
	id, err := domain.ParseRunId(completionRun)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := runs.Load(context.Background(), p.A.Scope, id)
	if err != nil {
		t.Fatal(err)
	}
	if stored.State() != domain.StateFailed || len(stored.Clusters()) != 0 || stored.TerminalReason() == "" {
		t.Errorf("the stored pass is %s with %d clusters and reason %q, want FAILED with none and a reason",
			stored.State(), len(stored.Clusters()), stored.TerminalReason())
	}
}

// A completion whose answer was lost may still have landed. The pass is then
// complete, and reporting it as failed, or failing it on top, would be the lie.
func TestACompletionThatLandedIsReportedCompletedEvenWhenItsAnswerWasLost(t *testing.T) {
	p := tenanttest.Paired(t)
	runs := newLedgerRuns()
	runs.landThenErr = true
	svc := completionService(t, runs)

	result, err := svc.RunDedup(context.Background(), p.A.Context, application.RunDedupCommand{RunId: completionRun})
	if err != nil {
		t.Fatalf("a completion that landed was refused: %v", err)
	}
	if result.State != domain.StateCompleted.String() || result.ClusterCount != 2 || runs.commits != 1 {
		t.Errorf("the pass reported %+v after %d commits", result, runs.commits)
	}
}

// When the outcome cannot even be read back, the refusal keeps its cause for an
// operator and claims nothing about the pass.
func TestACompletionWhoseOutcomeCannotBeReadIsRefusedWithItsCause(t *testing.T) {
	p := tenanttest.Paired(t)
	boom := errors.New("the table is on fire")
	runs := newLedgerRuns()
	runs.completeErr = boom
	runs.loadErr = errors.New("and the replica too")
	svc := completionService(t, runs)

	result, err := svc.RunDedup(context.Background(), p.A.Context, application.RunDedupCommand{RunId: completionRun})
	if !errors.Is(err, application.ErrRefused) || !errors.Is(err, boom) {
		t.Fatalf("an unreadable outcome was not refused with its cause: %v", err)
	}
	if result.State != "" || len(runs.clusters) != 0 {
		t.Errorf("the pass reported %+v and stored %d clusters", result, len(runs.clusters))
	}
}
