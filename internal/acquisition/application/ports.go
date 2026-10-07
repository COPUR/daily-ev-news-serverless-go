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
//
// Every write also takes the fences the command was admitted under. A stored
// fact names the authority and tenant epochs of the transaction that made it
// true, and the outbox renders it at commit, so what is sent is decided by the
// transaction rather than by whichever process relays it later (ADR-0026
// decision 8, DKP-13). A relay's own fences are not the commit's.
type SourcePolicyRepository interface {
	Load(ctx context.Context, scope sk.DataScope, id domain.SourcePolicyId) (*domain.SourcePolicy, error)
	Create(ctx context.Context, scope sk.DataScope, fences sk.Epochs, policy *domain.SourcePolicy, events []domain.Event) error
	Save(ctx context.Context, scope sk.DataScope, fences sk.Epochs, policy *domain.SourcePolicy, expected uint64, events []domain.Event) error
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
	// List is the platform catalogue, one bounded page at a time. The scope
	// is the platform scope, passed explicitly: a caller that has a tenant
	// scope in hand still says which scope it is reading.
	List(ctx context.Context, scope sk.DataScope, page PageRequest) (DefinitionPage, error)
}

// AcquisitionRunRepository is the authority for runs and their receipts. Its
// writes take the admitted fences for the same reason SourcePolicyRepository's
// do: EVT-ACQ-001, the fact Content normalizes, is rendered at commit.
type AcquisitionRunRepository interface {
	Load(ctx context.Context, scope sk.DataScope, id domain.RunId) (*domain.AcquisitionRun, error)
	Create(ctx context.Context, scope sk.DataScope, fences sk.Epochs, run *domain.AcquisitionRun, events []domain.Event) error
	Save(ctx context.Context, scope sk.DataScope, fences sk.Epochs, run *domain.AcquisitionRun, expected uint64, events []domain.Event) error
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

// DefinitionPage is one page of the platform catalogue.
type DefinitionPage struct {
	Items      []DefinitionSummary
	NextCursor string
}

// DefinitionSummary is the catalogue projection of one platform definition.
//
// Unlike a policy summary it carries the endpoint: a definition is the
// platform's published offer, and a tenant deciding whether to subscribe is
// entitled to know which host it would be reading. It still omits the user
// agent and the robots decision, which are the platform's promises to the
// source and not the tenant's to see.
type DefinitionSummary struct {
	Id         string
	Key        string
	Method     string
	Endpoint   string
	SourceType string
	Language   string
	Enabled    bool
	Version    uint64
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
	Language       string
	Enabled        bool
	IsSubscription bool
	Version        uint64
}
