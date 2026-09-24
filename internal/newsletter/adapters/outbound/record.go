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
//
// The JSON names are the stored attribute names the golden files pin. The size
// fixture measures an item as its marshalled record, keys included, against
// ADR-0003 clause 7's 256 KiB budget (NFR-CAP-001).

// documentRecord is a document's SK=META item: state, aggregate version,
// approval and the head of the history. It never holds a version's items.
type documentRecord struct {
	PK            string          `json:"pk"`
	SK            string          `json:"sk"`
	GSI1PK        string          `json:"gsi1pk"`
	GSI1SK        string          `json:"gsi1sk"`
	InvPK         string          `json:"invpk"`
	InvSK         string          `json:"invsk"`
	SchemaVersion int             `json:"schemaVersion"`
	TenantId      string          `json:"tenantId"`
	NewsletterId  string          `json:"newsletterId"`
	Title         string          `json:"title"`
	State         string          `json:"state"`
	Version       uint64          `json:"version"`
	LatestVersion uint64          `json:"latestVersion"`
	LatestHash    string          `json:"latestHash"`
	Approval      *approvalRecord `json:"approval,omitempty"`
	SentAt        *time.Time      `json:"sentAt,omitempty"`
	CreatedAt     time.Time       `json:"createdAt"`
	UpdatedAt     time.Time       `json:"updatedAt"`
}

type approvalRecord struct {
	Version     uint64    `json:"version"`
	ContentHash string    `json:"contentHash"`
	ApprovedBy  string    `json:"approvedBy"`
	ApprovedAt  time.Time `json:"approvedAt"`
}

// versionRecord is one immutable SK=VER#<020d> child item. Its item list is
// bounded by count (domain.MaxItemsPerVersion) and by rendered bytes
// (domain.MaxItemsBytes), as ADR-0003 clause 11.1 requires of every list.
type versionRecord struct {
	PK            string       `json:"pk"`
	SK            string       `json:"sk"`
	InvPK         string       `json:"invpk"`
	InvSK         string       `json:"invsk"`
	SchemaVersion int          `json:"schemaVersion"`
	TenantId      string       `json:"tenantId"`
	NewsletterId  string       `json:"newsletterId"`
	Number        uint64       `json:"number"`
	ContentHash   string       `json:"contentHash"`
	Items         []itemRecord `json:"items"`
	Actor         string       `json:"actor"`
	Model         string       `json:"model,omitempty"`
	ByModel       bool         `json:"byModel"`
	DerivedFrom   uint64       `json:"derivedFrom,omitempty"`
	CreatedAt     time.Time    `json:"createdAt"`
}

type itemRecord struct {
	ArticleId string `json:"articleId"`
	Revision  uint64 `json:"revision"`
}

// bodyRecord is one rendered body, addressed by the hash of its own bytes.
//
// It stands in for an object-store object rather than a table item: a body may
// be application.MaxBodyBytes long, which is the whole of the 256 KiB item
// budget before any key is added, so a durable ContentStore keeps bodies in
// object storage under ADR-0005 and this record is not held to the item
// budget. While it is modelled as an item it is a tenant-owned base item, so
// it carries the inventory attribute like every other.
type bodyRecord struct {
	PK            string `json:"pk"`
	SK            string `json:"sk"`
	InvPK         string `json:"invpk"`
	InvSK         string `json:"invsk"`
	SchemaVersion int    `json:"schemaVersion"`
	TenantId      string `json:"tenantId"`
	ContentHash   string `json:"contentHash"`
	Body          []byte `json:"body"`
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
	pk, err := DocumentPartitionKey(scope, doc.Id())
	if err != nil {
		return documentRecord{}, err
	}
	listPK, listSK, err := listKeys(scope, doc.Id())
	if err != nil {
		return documentRecord{}, err
	}
	invPK, invSK, err := inventoryKeys(scope, pk, DocumentSortKey())
	if err != nil {
		return documentRecord{}, err
	}
	record := documentRecord{
		PK: pk.String(), SK: DocumentSortKey().String(), GSI1PK: listPK.String(), GSI1SK: listSK.String(),
		InvPK: invPK, InvSK: invSK,
		SchemaVersion: schemaVersion, TenantId: tenant, NewsletterId: doc.Id().String(),
		Title: doc.Title().String(), State: doc.State().String(), Version: doc.Version(),
		LatestVersion: doc.Latest().Number(), LatestHash: doc.Latest().ContentHash().String(),
		CreatedAt: doc.CreatedAt(), UpdatedAt: doc.UpdatedAt(),
	}
	if approval := doc.Approval(); !approval.IsZero() {
		record.Approval = &approvalRecord{
			Version: approval.VersionNumber(), ContentHash: approval.ContentHash().String(),
			ApprovedBy: approval.ApprovedBy(), ApprovedAt: approval.ApprovedAt(),
		}
	}
	if sentAt := doc.SentAt(); !sentAt.IsZero() {
		record.SentAt = &sentAt
	}
	return record, nil
}

func toVersionRecord(scope sk.DataScope, id domain.NewsletterId, v domain.Version) (versionRecord, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return versionRecord{}, err
	}
	pk, err := DocumentPartitionKey(scope, id)
	if err != nil {
		return versionRecord{}, err
	}
	sortKey, err := VersionSortKey(v.Number())
	if err != nil {
		return versionRecord{}, err
	}
	invPK, invSK, err := inventoryKeys(scope, pk, sortKey)
	if err != nil {
		return versionRecord{}, err
	}
	items := make([]itemRecord, 0, v.ItemCount())
	for _, item := range v.Items() {
		items = append(items, itemRecord{ArticleId: item.ArticleId(), Revision: item.Revision()})
	}
	return versionRecord{
		PK: pk.String(), SK: sortKey.String(), InvPK: invPK, InvSK: invSK, SchemaVersion: schemaVersion,
		TenantId: tenant, NewsletterId: id.String(),
		Number: v.Number(), ContentHash: v.ContentHash().String(), Items: items,
		Actor: v.Authorship().Actor(), Model: v.Authorship().Model(), ByModel: v.Authorship().ByModel(),
		DerivedFrom: v.DerivedFrom(), CreatedAt: v.CreatedAt(),
	}, nil
}

func toBodyRecord(scope sk.DataScope, hash sk.ContentHash, body []byte) (bodyRecord, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return bodyRecord{}, err
	}
	pk, err := BodyPartitionKey(scope, hash)
	if err != nil {
		return bodyRecord{}, err
	}
	invPK, invSK, err := inventoryKeys(scope, pk, BodySortKey())
	if err != nil {
		return bodyRecord{}, err
	}
	return bodyRecord{
		PK: pk.String(), SK: BodySortKey().String(), InvPK: invPK, InvSK: invSK, SchemaVersion: schemaVersion,
		TenantId: tenant, ContentHash: hash.String(), Body: append([]byte{}, body...),
	}, nil
}

// checkOwner refuses a record that names another tenant than the scope it was
// read under.
func checkOwner(scope sk.DataScope, tenantId string) error {
	tenant, err := tenantOf(scope)
	if err != nil {
		return err
	}
	if tenantId != tenant {
		return &KeyError{detail: "a stored newsletter record names a different tenant than the scope it was read under"}
	}
	return nil
}

func fromDocumentRecord(scope sk.DataScope, r documentRecord) (*domain.NewsletterDocument, error) {
	if err := checkOwner(scope, r.TenantId); err != nil {
		return nil, err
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
	latestHash, err := sk.ParseContentHash(r.LatestHash)
	if err != nil {
		return nil, err
	}
	latest, err := domain.NewVersionHead(r.LatestVersion, latestHash)
	if err != nil {
		return nil, err
	}
	var approval domain.Approval
	if r.Approval != nil {
		// A half-written approval is refused by RehydrateApproval: one missing
		// its name or its hash would bind nothing while reading as an approval.
		hash, err := sk.ParseContentHash(r.Approval.ContentHash)
		if err != nil {
			return nil, err
		}
		if approval, err = domain.RehydrateApproval(r.Approval.Version, hash, r.Approval.ApprovedBy, r.Approval.ApprovedAt); err != nil {
			return nil, err
		}
	}
	var sentAt time.Time
	if r.SentAt != nil {
		sentAt = *r.SentAt
	}
	return domain.Rehydrate(scope, id, title, state, latest, approval, sentAt, r.Version, r.CreatedAt, r.UpdatedAt)
}

func fromVersionRecord(scope sk.DataScope, id domain.NewsletterId, r versionRecord) (domain.Version, error) {
	if err := checkOwner(scope, r.TenantId); err != nil {
		return domain.Version{}, err
	}
	if r.NewsletterId != id.String() {
		return domain.Version{}, &KeyError{detail: "a stored version names a different newsletter than the partition it was read from"}
	}
	hash, err := sk.ParseContentHash(r.ContentHash)
	if err != nil {
		return domain.Version{}, err
	}
	items := make([]domain.ItemRef, 0, len(r.Items))
	for _, item := range r.Items {
		ref, err := domain.NewItemRef(item.ArticleId, item.Revision)
		if err != nil {
			return domain.Version{}, err
		}
		items = append(items, ref)
	}
	by, err := domain.RehydrateAuthorship(r.Actor, r.Model, r.ByModel)
	if err != nil {
		return domain.Version{}, err
	}
	return domain.NewVersion(r.Number, hash, items, by, r.DerivedFrom, r.CreatedAt)
}
