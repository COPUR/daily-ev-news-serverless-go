package outbound

import (
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Records are the storage shape. They hold primitives only: an aggregate is
// never stored, because a stored aggregate is one whose invariants were checked
// once, at write time, by whatever version of the code wrote it.
//
// Every record carries its tenant as a field as well as in its key. The field
// is not how a row is found; it is what a read asserts against, so a row that
// somehow arrived under the wrong key is refused rather than returned.

type itemRecord struct {
	ArticleId string
	Revision  uint64
}

type versionRecord struct {
	Number      uint64
	ContentHash string
	Items       []itemRecord
	Actor       string
	Model       string
	ByModel     bool
	DerivedFrom uint64
	CreatedAt   time.Time
}

type documentRecord struct {
	SchemaVersion   int
	TenantId        string
	NewsletterId    string
	Title           string
	State           string
	Versions        []versionRecord
	ApprovedVersion uint64
	ApprovedHash    string
	ApprovedBy      string
	ApprovedAt      time.Time
	SentAt          time.Time
	Version         uint64
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// OutboxRecord is one fact awaiting relay, committed with the change that made
// it true.
type OutboxRecord struct {
	SchemaVersion int
	TenantId      string
	Sequence      uint64
	EventName     string
	AggregateType string
	AggregateId   string
	Version       uint64
	OccurredAt    time.Time
	Event         domain.Event
}

func tenantOf(scope sk.DataScope) (string, error) {
	id, ok := scope.TenantId()
	if !ok {
		return "", ErrUnscoped
	}
	return id.String(), nil
}

func toDocumentRecord(scope sk.DataScope, doc *domain.NewsletterDocument) (documentRecord, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return documentRecord{}, err
	}
	versions := make([]versionRecord, 0, doc.VersionCount())
	for _, v := range doc.Versions() {
		items := make([]itemRecord, 0, v.ItemCount())
		for _, item := range v.Items() {
			items = append(items, itemRecord{ArticleId: item.ArticleId(), Revision: item.Revision()})
		}
		versions = append(versions, versionRecord{
			Number: v.Number(), ContentHash: v.ContentHash().String(), Items: items,
			Actor: v.Authorship().Actor(), Model: v.Authorship().Model(), ByModel: v.Authorship().ByModel(),
			DerivedFrom: v.DerivedFrom(), CreatedAt: v.CreatedAt(),
		})
	}
	approval := doc.Approval()
	return documentRecord{
		SchemaVersion: schemaVersion, TenantId: tenant, NewsletterId: doc.Id().String(),
		Title: doc.Title().String(), State: doc.State().String(), Versions: versions,
		ApprovedVersion: approval.VersionNumber(), ApprovedHash: approval.ContentHash().String(),
		ApprovedBy: approval.ApprovedBy(), ApprovedAt: approval.ApprovedAt(),
		SentAt: doc.SentAt(), Version: doc.Version(),
		CreatedAt: doc.CreatedAt(), UpdatedAt: doc.UpdatedAt(),
	}, nil
}

func fromDocumentRecord(scope sk.DataScope, r documentRecord) (*domain.NewsletterDocument, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return nil, err
	}
	if r.TenantId != tenant {
		return nil, &KeyError{detail: "a stored newsletter names a different tenant than the scope it was read under"}
	}
	id, err := domain.ParseNewsletterId(r.NewsletterId)
	if err != nil {
		return nil, err
	}
	title, err := domain.ParseTitle(r.Title)
	if err != nil {
		return nil, err
	}
	state, err := domain.ParseDocumentState(r.State)
	if err != nil {
		return nil, err
	}
	versions := make([]domain.Version, 0, len(r.Versions))
	for _, v := range r.Versions {
		hash, err := sk.ParseContentHash(v.ContentHash)
		if err != nil {
			return nil, err
		}
		items := make([]domain.ItemRef, 0, len(v.Items))
		for _, item := range v.Items {
			ref, err := domain.NewItemRef(item.ArticleId, item.Revision)
			if err != nil {
				return nil, err
			}
			items = append(items, ref)
		}
		by, err := domain.RehydrateAuthorship(v.Actor, v.Model, v.ByModel)
		if err != nil {
			return nil, err
		}
		version, err := domain.NewVersion(v.Number, hash, items, by, v.DerivedFrom, v.CreatedAt)
		if err != nil {
			return nil, err
		}
		versions = append(versions, version)
	}
	approval, err := approvalOf(r)
	if err != nil {
		return nil, err
	}
	return domain.Rehydrate(scope, id, title, state, versions, approval, r.SentAt, r.Version, r.CreatedAt, r.UpdatedAt)
}

// approvalOf rebuilds the approval, refusing a half-written one. An approval
// missing its name or its hash would bind nothing while still reading as an
// approval.
func approvalOf(r documentRecord) (domain.Approval, error) {
	if r.ApprovedVersion == 0 && r.ApprovedBy == "" && r.ApprovedHash == "" {
		return domain.Approval{}, nil
	}
	if r.ApprovedVersion == 0 || r.ApprovedBy == "" || r.ApprovedHash == "" || r.ApprovedAt.IsZero() {
		return domain.Approval{}, &KeyError{detail: "a stored approval is incomplete, so it binds nothing while reading as an approval"}
	}
	hash, err := sk.ParseContentHash(r.ApprovedHash)
	if err != nil {
		return domain.Approval{}, err
	}
	return domain.RehydrateApproval(r.ApprovedVersion, hash, r.ApprovedBy, r.ApprovedAt)
}
