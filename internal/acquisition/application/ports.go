package application

import (
	"context"
	"errors"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

func asError(err error, target **Error) bool { return errors.As(err, target) }

func asDomainError(err error, target **domain.Error) bool { return errors.As(err, target) }

// SourcePolicyRepository is the authority for a tenant's source policies.
//
// Create and Save take the aggregate together with the events it produced and
// commit them in one atomic write: the intent and the fact that announces it
// cannot diverge, because there is no second write to fail. Delivery is at
// least once and consumers are idempotent; this port never promises otherwise.
type SourcePolicyRepository interface {
	Load(ctx context.Context, scope sk.DataScope, id domain.SourcePolicyId) (*domain.SourcePolicy, error)
	Create(ctx context.Context, scope sk.DataScope, policy *domain.SourcePolicy, events []domain.Event) error
	Save(ctx context.Context, scope sk.DataScope, policy *domain.SourcePolicy, expected uint64, events []domain.Event) error
	List(ctx context.Context, scope sk.DataScope, page PageRequest) (PolicyPage, error)
}

// PlatformSourceRepository reads platform-owned source definitions.
//
// It is read-only from a tenant's point of view: a tenant subscribes to a
// definition, and a tenant transaction never writes platform scope. The scope
// is still explicit, because a port that assumed it would be a port that could
// be called with the wrong one.
type PlatformSourceRepository interface {
	Load(ctx context.Context, scope sk.DataScope, id domain.PlatformSourceDefinitionId) (*domain.PlatformSourceDefinition, error)
}

// AcquisitionRunRepository is the authority for runs and their receipts.
type AcquisitionRunRepository interface {
	Load(ctx context.Context, scope sk.DataScope, id domain.RunId) (*domain.AcquisitionRun, error)
	Create(ctx context.Context, scope sk.DataScope, run *domain.AcquisitionRun, events []domain.Event) error
	Save(ctx context.Context, scope sk.DataScope, run *domain.AcquisitionRun, expected uint64, events []domain.Event) error
}

// PageRequest bounds a listing. The limit is clamped by the service, so a
// caller cannot ask for an unbounded scan.
type PageRequest struct {
	Limit  int
	Cursor string
}

// PolicyPage is one page of policy summaries.
type PolicyPage struct {
	Items      []PolicySummary
	NextCursor string
}

// PolicySummary is the read projection this context exposes.
//
// It deliberately omits the endpoint and the user agent: a listing is an
// inventory, not a way to read every source's configuration.
type PolicySummary struct {
	Id             string
	Key            string
	Method         string
	SourceType     string
	Enabled        bool
	IsSubscription bool
	Version        uint64
}
