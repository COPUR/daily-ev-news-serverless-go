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

// A half-wired service refuses to exist rather than failing on the first
// request that happens to reach the missing port.
func TestAHalfWiredServiceRefusesToExist(t *testing.T) {
	runs, clusters, proposals := stubRuns{}, stubClusters{}, stubProposals{}
	source, clock, ids := stubCandidates{}, sk.NewFixedClock(time.Now()), sk.NewSequentialIdGenerator()

	for name, build := range map[string]func() (*application.Service, error){
		"no runs": func() (*application.Service, error) {
			return application.NewService(nil, clusters, proposals, source, clock, ids)
		},
		"no clusters": func() (*application.Service, error) {
			return application.NewService(runs, nil, proposals, source, clock, ids)
		},
		"no proposals": func() (*application.Service, error) {
			return application.NewService(runs, clusters, nil, source, clock, ids)
		},
		"no candidates": func() (*application.Service, error) {
			return application.NewService(runs, clusters, proposals, nil, clock, ids)
		},
		"no clock": func() (*application.Service, error) {
			return application.NewService(runs, clusters, proposals, source, nil, ids)
		},
		"no ids": func() (*application.Service, error) {
			return application.NewService(runs, clusters, proposals, source, clock, nil)
		},
	} {
		svc, err := build()
		if !errors.Is(err, application.ErrMisconfigured) || svc != nil {
			t.Errorf("a service with %s was built: %v", name, err)
		}
	}
	if _, err := application.NewService(runs, clusters, proposals, source, clock, ids); err != nil {
		t.Errorf("a fully wired service was refused: %v", err)
	}
}

// A malformed command is refused before anything is written, and the refusal
// says which part of the command was wrong without echoing it.
func TestAMalformedCommandIsRefusedBeforeAnythingIsWritten(t *testing.T) {
	p := tenanttest.Paired(t)
	svc, err := application.NewService(stubRuns{}, stubClusters{}, stubProposals{}, stubCandidates{},
		sk.NewFixedClock(time.Now()), sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	if _, err := svc.RunDedup(ctx, p.A.Context, application.RunDedupCommand{RunId: "not-an-id"}); !errors.Is(err, application.ErrInvalidCommand) {
		t.Errorf("a malformed run id was accepted: %v", err)
	}
	if _, err := svc.RunDedup(ctx, p.A.Context, application.RunDedupCommand{ThresholdBits: 99, HasThreshold: true}); !errors.Is(err, application.ErrInvalidCommand) {
		t.Errorf("an unbounded threshold was accepted: %v", err)
	}
	if _, err := svc.GetRun(ctx, p.A.Context, "", "not-an-id"); !errors.Is(err, application.ErrInvalidCommand) {
		t.Errorf("a malformed run id was read: %v", err)
	}
	for name, cmd := range map[string]application.ProposeMergeCommand{
		"a bad proposal id": {ProposalId: "nope", Model: "m"},
		"no first article":  {LeftId: "", Model: "m"},
		"no second article": {LeftId: "art_2m9q4x7k3b8vn5htgpr61z", LeftRevision: 1, RightId: "", Model: "m"},
	} {
		if _, err := svc.ProposeMerge(ctx, p.A.Context, cmd); !errors.Is(err, application.ErrInvalidCommand) {
			t.Errorf("a proposal with %s was accepted: %v", name, err)
		}
	}
	if _, err := svc.AnswerProposal(ctx, p.A.Context, application.AnswerProposalCommand{ProposalId: "nope"}); !errors.Is(err, application.ErrInvalidCommand) {
		t.Errorf("an answer to a malformed id was accepted: %v", err)
	}

	// A model with no name is refused by the domain, not by the command shape.
	_, err = svc.ProposeMerge(ctx, p.A.Context, application.ProposeMergeCommand{
		ProposalId: "dcl_2m9q4x7k3b8vn5htgpr61z",
		LeftId:     "art_2m9q4x7k3b8vn5htgpr61z", LeftRevision: 1,
		RightId: "art_7h3k9m2q4x8vn5btgpr61z", RightRevision: 1,
	})
	if !errors.Is(err, application.ErrModelMayNotDecide) {
		t.Errorf("an anonymous suggestion was accepted: %v", err)
	}
}

// A storage failure becomes a refusal, never a leaked storage detail and never
// a success.
func TestAStorageFailureBecomesARefusal(t *testing.T) {
	p := tenanttest.Paired(t)
	boom := errors.New("the table is on fire")
	svc, err := application.NewService(stubRuns{createErr: boom}, stubClusters{}, stubProposals{}, stubCandidates{},
		sk.NewFixedClock(time.Now()), sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.RunDedup(context.Background(), p.A.Context, application.RunDedupCommand{})
	if !errors.Is(err, application.ErrRefused) {
		t.Fatalf("a storage failure did not refuse: %v", err)
	}
	if !errors.Is(err, boom) {
		t.Error("the cause is not reachable through errors.Is, so an operator cannot diagnose it")
	}
	if !application.IsNotFound(application.ErrNotFound) || application.IsNotFound(boom) {
		t.Error("IsNotFound does not answer correctly")
	}
	if application.ErrNotFound.Error() == "" || application.ErrRefused.Unwrap() != nil {
		t.Error("the error type does not report itself")
	}
}

// Listings are bounded by the service, not by the caller.
func TestAListingIsBoundedByTheServiceNotTheCaller(t *testing.T) {
	p := tenanttest.Paired(t)
	clusters := &recordingClusters{}
	proposals := &recordingProposals{}
	svc, err := application.NewService(stubRuns{}, clusters, proposals, stubCandidates{},
		sk.NewFixedClock(time.Now()), sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	for _, asked := range []int{0, -5, 10, 1000} {
		if _, err := svc.ListClusters(ctx, p.A.Context, "", application.PageRequest{Limit: asked}); err != nil {
			t.Fatal(err)
		}
		if clusters.seen.Limit <= 0 || clusters.seen.Limit > application.MaxPageLimit {
			t.Errorf("asking for %d reached the port as %d", asked, clusters.seen.Limit)
		}
		if _, err := svc.ListProposals(ctx, p.A.Context, "", application.PageRequest{Limit: asked}); err != nil {
			t.Fatal(err)
		}
		if proposals.seen.Limit <= 0 || proposals.seen.Limit > application.MaxPageLimit {
			t.Errorf("asking for %d reached the proposal port as %d", asked, proposals.seen.Limit)
		}
	}
}

// --- stubs ---------------------------------------------------------------------

type stubRuns struct{ createErr error }

func (s stubRuns) Load(context.Context, sk.DataScope, domain.RunId) (*domain.DedupRun, error) {
	return nil, application.ErrNotFound
}
func (s stubRuns) Create(context.Context, sk.DataScope, sk.Epochs, *domain.DedupRun, []domain.Event) error {
	return s.createErr
}
func (s stubRuns) Save(context.Context, sk.DataScope, sk.Epochs, *domain.DedupRun, uint64, []domain.Event) error {
	return nil
}
func (s stubRuns) SaveCompleted(context.Context, sk.DataScope, sk.Epochs, *domain.DedupRun, uint64, []domain.DuplicateCluster, []domain.Event) error {
	return nil
}

type stubClusters struct{}

func (stubClusters) Load(context.Context, sk.DataScope, domain.ClusterId) (domain.DuplicateCluster, error) {
	return domain.DuplicateCluster{}, application.ErrNotFound
}
func (stubClusters) List(context.Context, sk.DataScope, application.PageRequest) (application.ClusterPage, error) {
	return application.ClusterPage{}, nil
}

type recordingClusters struct {
	stubClusters
	seen application.PageRequest
}

func (r *recordingClusters) List(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.ClusterPage, error) {
	r.seen = page
	return application.ClusterPage{}, nil
}

type stubProposals struct{}

func (stubProposals) Load(context.Context, sk.DataScope, domain.ClusterId) (*domain.MergeProposal, error) {
	return nil, application.ErrNotFound
}
func (stubProposals) Create(context.Context, sk.DataScope, sk.Epochs, *domain.MergeProposal, []domain.Event) error {
	return nil
}
func (stubProposals) Save(context.Context, sk.DataScope, sk.Epochs, *domain.MergeProposal, []domain.Event) error {
	return nil
}
func (stubProposals) List(context.Context, sk.DataScope, application.PageRequest) (application.ProposalPage, error) {
	return application.ProposalPage{}, nil
}

type recordingProposals struct {
	stubProposals
	seen application.PageRequest
}

func (r *recordingProposals) List(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.ProposalPage, error) {
	r.seen = page
	return application.ProposalPage{}, nil
}

type stubCandidates struct{}

func (stubCandidates) Candidates(context.Context, sk.DataScope, int) ([]domain.Candidate, error) {
	return nil, nil
}
