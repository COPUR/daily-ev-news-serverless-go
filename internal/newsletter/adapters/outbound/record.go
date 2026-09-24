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
	ArticleId string `json:"articleId"`
	Revision  uint64 `json:"revision"`
}

type versionRecord struct {
	Number      uint64       `json:"number"`
	ContentHash string       `json:"contentHash"`
	Items       []itemRecord `json:"items"`
	Actor       string       `json:"actor,omitempty"`
	Model       string       `json:"model,omitempty"`
	ByModel     bool         `json:"byModel"`
	DerivedFrom uint64       `json:"derivedFrom"`
	CreatedAt   time.Time    `json:"createdAt"`
}

// documentRecord is a document's root item (SK=META): state, expected version,
// approval and the summary a listing shows. It carries no version history, so
// it stays small however many versions the document accumulates (ADR-0003
// clause 11.1, DKB-04).
type documentRecord struct {
	SchemaVersion   int       `json:"schemaVersion"`
	TenantId        string    `json:"tenantId"`
	NewsletterId    string    `json:"newsletterId"`
	Title           string    `json:"title"`
	State           string    `json:"state"`
	VersionCount    uint64    `json:"versionCount"`
	LatestHash      string    `json:"latestHash"`
	ApprovedVersion uint64    `json:"approvedVersion"`
	ApprovedHash    string    `json:"approvedHash,omitempty"`
	ApprovedBy      string    `json:"approvedBy,omitempty"`
	ApprovedAt      time.Time `json:"approvedAt"`
	SentAt          time.Time `json:"sentAt"`
	Version         uint64    `json:"version"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

// versionItem is one version's child item (SK=VER#<020d>). Versions are
// append-only: an item is written once, under attribute_not_exists.
type versionItem struct {
	SchemaVersion int    `json:"schemaVersion"`
	TenantId      string `json:"tenantId"`
	NewsletterId  string `json:"newsletterId"`
	versionRecord
}

// documentItems is one document as stored: its root item and every version's
// child item, oldest first.
type documentItems struct {
	Meta     documentRecord
	Versions []versionItem
}

// listAttributes is the listing index's INCLUDE projection: the summary only,
// never a version's item list (ADR-0003 clause 11.3).
var listAttributes = []string{"schemaVersion", "tenantId", "newsletterId", "title", "state", "versionCount", "approvedBy", "version"}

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
	// Event is the domain event the row announces, held in memory only: the
	// stored row cannot reproduce it, and the relay needs it (see Content's
	// OutboxRecord for the same stand-in).
	Event domain.Event `json:"-"`
}

func tenantOf(scope sk.DataScope) (string, error) {
	id, ok := scope.TenantId()
	if !ok {
		return "", ErrUnscoped
	}
	return id.String(), nil
}

func toDocumentItems(scope sk.DataScope, doc *domain.NewsletterDocument) (documentItems, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return documentItems{}, err
	}
	versions := make([]versionItem, 0, doc.VersionCount())
	for _, v := range doc.Versions() {
		items := make([]itemRecord, 0, v.ItemCount())
		for _, item := range v.Items() {
			items = append(items, itemRecord{ArticleId: item.ArticleId(), Revision: item.Revision()})
		}
		versions = append(versions, versionItem{
			SchemaVersion: schemaVersion, TenantId: tenant, NewsletterId: doc.Id().String(),
			versionRecord: versionRecord{
				Number: v.Number(), ContentHash: v.ContentHash().String(), Items: items,
				Actor: v.Authorship().Actor(), Model: v.Authorship().Model(), ByModel: v.Authorship().ByModel(),
				DerivedFrom: v.DerivedFrom(), CreatedAt: v.CreatedAt(),
			},
		})
	}
	var latestHash string
	if n := len(versions); n > 0 {
		latestHash = versions[n-1].ContentHash
	}
	approval := doc.Approval()
	meta := documentRecord{
		SchemaVersion: schemaVersion, TenantId: tenant, NewsletterId: doc.Id().String(),
		Title: doc.Title().String(), State: doc.State().String(),
		VersionCount: uint64(len(versions)), LatestHash: latestHash,
		ApprovedVersion: approval.VersionNumber(), ApprovedHash: approval.ContentHash().String(),
		ApprovedBy: approval.ApprovedBy(), ApprovedAt: approval.ApprovedAt(),
		SentAt: doc.SentAt(), Version: doc.Version(),
		CreatedAt: doc.CreatedAt(), UpdatedAt: doc.UpdatedAt(),
	}
	return documentItems{Meta: meta, Versions: versions}, nil
}

func fromDocumentItems(scope sk.DataScope, stored documentItems) (*domain.NewsletterDocument, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return nil, err
	}
	r := stored.Meta
	if r.TenantId != tenant {
		return nil, &KeyError{detail: "a stored newsletter names a different tenant than the scope it was read under"}
	}
	if r.SchemaVersion != schemaVersion {
		return nil, &KeyError{detail: "a stored newsletter has an unsupported schema version"}
	}
	if uint64(len(stored.Versions)) != r.VersionCount {
		return nil, &KeyError{detail: "a stored newsletter's version items do not match its root item"}
	}
	for _, v := range stored.Versions {
		if v.TenantId != r.TenantId || v.NewsletterId != r.NewsletterId || v.SchemaVersion != schemaVersion {
			return nil, &KeyError{detail: "a stored version item does not belong to the newsletter it was read with"}
		}
	}
	if n := len(stored.Versions); n > 0 && stored.Versions[n-1].ContentHash != r.LatestHash {
		return nil, &KeyError{detail: "a stored newsletter's summary does not match its newest version"}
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
	versions := make([]domain.Version, 0, len(stored.Versions))
	for _, v := range stored.Versions {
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
