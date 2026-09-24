package outbound

import (
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Persistence records are separate types from the domain's aggregates. They
// carry the serialization tags, the keys and the schema version; the domain
// carries none of those. Mapping between them is explicit, in this file, with
// golden tests, so a change to storage cannot silently change the model, and a
// change to the model cannot silently change what is on disk.

// ArticleMetaRecord is the SK=META item of an article partition: the
// aggregate's state, its expected version, approval, publication and origin,
// and a summary of the current revision. It is the only item that carries the
// state index keys, and it holds no body and no history, so it stays the same
// size however many revisions the article has (ADR-0003 clause 11.1).
type ArticleMetaRecord struct {
	PK            string `json:"pk" dynamodbav:"pk"`
	SK            string `json:"sk" dynamodbav:"sk"`
	GSI1PK        string `json:"gsi1pk" dynamodbav:"gsi1pk"`
	GSI1SK        string `json:"gsi1sk" dynamodbav:"gsi1sk"`
	InvPK         string `json:"invpk" dynamodbav:"invpk"`
	InvSK         string `json:"invsk" dynamodbav:"invsk"`
	SchemaVersion int    `json:"schemaVersion" dynamodbav:"schemaVersion"`
	BucketScheme  int    `json:"bucketScheme" dynamodbav:"bucketScheme"`
	TenantId      string `json:"tenantId" dynamodbav:"tenantId"`
	ArticleId     string `json:"articleId" dynamodbav:"articleId"`
	State         string `json:"state" dynamodbav:"state"`
	Version       uint64 `json:"version" dynamodbav:"version"`
	// The current revision summary. It is enough for a listing and for the
	// check that the revision children read back are the ones META expects.
	CurrentRevision uint64             `json:"currentRevision" dynamodbav:"currentRevision"`
	Headline        string             `json:"headline" dynamodbav:"headline"`
	Locale          string             `json:"locale" dynamodbav:"locale"`
	ContentHash     string             `json:"contentHash" dynamodbav:"contentHash"`
	RevisedAt       string             `json:"revisedAt" dynamodbav:"revisedAt"`
	Approval        *ApprovalRecord    `json:"approval,omitempty" dynamodbav:"approval,omitempty"`
	Publication     *PublicationRecord `json:"publication,omitempty" dynamodbav:"publication,omitempty"`
	Origin          *OriginRecord      `json:"origin,omitempty" dynamodbav:"origin,omitempty"`
	CreatedAt       string             `json:"createdAt" dynamodbav:"createdAt"`
	UpdatedAt       string             `json:"updatedAt" dynamodbav:"updatedAt"`
}

// OriginRecord is where a stored article was normalized from. It is absent for
// an article a person typed, which is a legitimate state rather than a gap.
type OriginRecord struct {
	RawItemId      string `json:"rawItemId" dynamodbav:"rawItemId"`
	SourcePolicyId string `json:"sourcePolicyId" dynamodbav:"sourcePolicyId"`
	SourceHash     string `json:"sourceHash" dynamodbav:"sourceHash"`
}

// RevisionRecord is one SK=REV#<020d> item: one immutable revision, body
// inline (ADR-0003 clause 11.2). Every attribute is bounded in bytes by the
// domain, so a revision at the maximum body stays within the item budget.
type RevisionRecord struct {
	PK            string `json:"pk" dynamodbav:"pk"`
	SK            string `json:"sk" dynamodbav:"sk"`
	InvPK         string `json:"invpk" dynamodbav:"invpk"`
	InvSK         string `json:"invsk" dynamodbav:"invsk"`
	SchemaVersion int    `json:"schemaVersion" dynamodbav:"schemaVersion"`
	TenantId      string `json:"tenantId" dynamodbav:"tenantId"`
	ArticleId     string `json:"articleId" dynamodbav:"articleId"`
	Number        uint64 `json:"number" dynamodbav:"number"`
	Headline      string `json:"headline" dynamodbav:"headline"`
	Body          string `json:"body" dynamodbav:"body"`
	Locale        string `json:"locale" dynamodbav:"locale"`
	ContentHash   string `json:"contentHash" dynamodbav:"contentHash"`
	// Provenance is flattened: an actor for a human or service revision, a
	// provider, model and mode for a model one. Exactly one side is populated.
	ProvenanceKind string `json:"provenanceKind" dynamodbav:"provenanceKind"`
	Actor          string `json:"actor,omitempty" dynamodbav:"actor,omitempty"`
	ModelProvider  string `json:"modelProvider,omitempty" dynamodbav:"modelProvider,omitempty"`
	ModelName      string `json:"modelName,omitempty" dynamodbav:"modelName,omitempty"`
	ModelMode      string `json:"modelMode,omitempty" dynamodbav:"modelMode,omitempty"`
	CreatedAt      string `json:"createdAt" dynamodbav:"createdAt"`
}

// StateIndexEntry is what the state index holds for one article: its keys and
// the summary attributes a listing returns, and nothing else. It models the
// index's INCLUDE projection (ADR-0003 clause 11.3): no body, no history, no
// approval, publication or origin is copied into the index.
type StateIndexEntry struct {
	PK              string `json:"pk" dynamodbav:"pk"`
	SK              string `json:"sk" dynamodbav:"sk"`
	GSI1PK          string `json:"gsi1pk" dynamodbav:"gsi1pk"`
	GSI1SK          string `json:"gsi1sk" dynamodbav:"gsi1sk"`
	TenantId        string `json:"tenantId" dynamodbav:"tenantId"`
	ArticleId       string `json:"articleId" dynamodbav:"articleId"`
	State           string `json:"state" dynamodbav:"state"`
	Version         uint64 `json:"version" dynamodbav:"version"`
	CurrentRevision uint64 `json:"currentRevision" dynamodbav:"currentRevision"`
	Headline        string `json:"headline" dynamodbav:"headline"`
	Locale          string `json:"locale" dynamodbav:"locale"`
	ContentHash     string `json:"contentHash" dynamodbav:"contentHash"`
	UpdatedAt       string `json:"updatedAt" dynamodbav:"updatedAt"`
}

// ArticleItems is every item one article occupies in its partition: META and
// its revision children in revision order. It is a mapping unit, not a stored
// item.
type ArticleItems struct {
	Meta      ArticleMetaRecord `json:"meta"`
	Revisions []RevisionRecord  `json:"revisions"`
}

// ApprovalRecord is the stored editorial approval.
type ApprovalRecord struct {
	Revision    uint64 `json:"revision" dynamodbav:"revision"`
	ContentHash string `json:"contentHash" dynamodbav:"contentHash"`
	CoverAsset  string `json:"coverAsset" dynamodbav:"coverAsset"`
	Actor       string `json:"actor" dynamodbav:"actor"`
	DecidedAt   string `json:"decidedAt" dynamodbav:"decidedAt"`
}

// PublicationRecord is the stored publication.
type PublicationRecord struct {
	Revision    uint64 `json:"revision" dynamodbav:"revision"`
	ContentHash string `json:"contentHash" dynamodbav:"contentHash"`
	CoverAsset  string `json:"coverAsset" dynamodbav:"coverAsset"`
	Actor       string `json:"actor" dynamodbav:"actor"`
	PublishedAt string `json:"publishedAt" dynamodbav:"publishedAt"`
}

// OutboxRecord is one pending integration fact, written in the same atomic
// commit as the aggregate that produced it.
//
// Event is the domain event the row announces, carried in memory only. A relay
// needs it to build the message: a row that records that a fact happened but
// cannot reproduce the fact is a log line, not an outbox.
//
// Holding it in memory is a stand-in, and a known one. A durable outbox stores
// the rendered envelope and payload at commit time, so that what is sent is
// decided by the transaction rather than by whichever version of the mapper the
// relay happens to be running. That change belongs with the storage adapter
// (ADR-0003/0004), which is cloud-tier work.
type OutboxRecord struct {
	Event            domain.Event `json:"-" dynamodbav:"-"`
	PK               string       `json:"pk" dynamodbav:"pk"`
	SK               string       `json:"sk" dynamodbav:"sk"`
	SchemaVersion    int          `json:"schemaVersion" dynamodbav:"schemaVersion"`
	TenantId         string       `json:"tenantId" dynamodbav:"tenantId"`
	EventName        string       `json:"eventName" dynamodbav:"eventName"`
	AggregateId      string       `json:"aggregateId" dynamodbav:"aggregateId"`
	AggregateVersion uint64       `json:"aggregateVersion" dynamodbav:"aggregateVersion"`
	OccurredAt       string       `json:"occurredAt" dynamodbav:"occurredAt"`
	Sequence         uint64       `json:"sequence" dynamodbav:"sequence"`
	Delivered        bool         `json:"delivered" dynamodbav:"delivered"`
}

// formatTime renders a timestamp attribute. It is not a key format: keys use
// keygrammar.KeyTime, which is fixed width (ADR-0003 clause 11.4).
func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseTime(raw string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, &KeyError{detail: "a stored timestamp is not RFC 3339"}
	}
	return t.UTC(), nil
}

// ToArticleItems maps an aggregate to every item it occupies, building every
// key from the scope it is being written under.
func ToArticleItems(scope sk.DataScope, a *domain.Article) (ArticleItems, error) {
	meta, err := toMetaRecord(scope, a)
	if err != nil {
		return ArticleItems{}, err
	}
	items := ArticleItems{Meta: meta}
	for _, r := range a.Revisions() {
		rec, err := toRevisionRecord(scope, a.Id(), meta, r)
		if err != nil {
			return ArticleItems{}, err
		}
		items.Revisions = append(items.Revisions, rec)
	}
	return items, nil
}

// toMetaRecord maps the aggregate to its META item.
func toMetaRecord(scope sk.DataScope, a *domain.Article) (ArticleMetaRecord, error) {
	if a == nil {
		return ArticleMetaRecord{}, &KeyError{detail: "no article to map"}
	}
	// The scope the caller is writing under must be the scope the aggregate
	// belongs to. A mismatch here is an application defect, and it stops at the
	// storage edge rather than producing a correctly-shaped row in the wrong
	// partition.
	if err := requireTenant(scope); err != nil {
		return ArticleMetaRecord{}, err
	}
	if !a.Scope().Equal(scope) {
		return ArticleMetaRecord{}, &KeyError{detail: "the article does not belong to the scope it is being written under"}
	}
	pk, err := ArticlePartitionKey(scope, a.Id())
	if err != nil {
		return ArticleMetaRecord{}, err
	}
	bucket, err := stateIndexBucketFor(a.Id())
	if err != nil {
		return ArticleMetaRecord{}, err
	}
	gsi1pk, err := StateIndexPartitionKey(scope, a.State(), a.UpdatedAt(), bucket)
	if err != nil {
		return ArticleMetaRecord{}, err
	}
	gsi1sk, err := StateIndexSortKey(a.UpdatedAt(), a.Id())
	if err != nil {
		return ArticleMetaRecord{}, err
	}
	invPK, invSK, err := inventoryKeys(scope, pk, MetaSortKey())
	if err != nil {
		return ArticleMetaRecord{}, err
	}
	tenant, _ := scope.TenantId()
	current := a.CurrentRevision()

	rec := ArticleMetaRecord{
		PK: pk.String(), SK: MetaSortKey().String(), GSI1PK: gsi1pk.String(), GSI1SK: gsi1sk.String(),
		InvPK: invPK, InvSK: invSK,
		SchemaVersion:   articleSchemaVersion,
		BucketScheme:    int(stateIndexBuckets),
		TenantId:        tenant.String(),
		ArticleId:       a.Id().String(),
		State:           a.State().String(),
		Version:         a.Version().Uint(),
		CurrentRevision: current.Number().Uint(),
		Headline:        current.Headline().String(),
		Locale:          current.Locale().String(),
		ContentHash:     current.ContentHash().String(),
		RevisedAt:       formatTime(current.CreatedAt()),
		CreatedAt:       formatTime(a.CreatedAt()),
		UpdatedAt:       formatTime(a.UpdatedAt()),
	}
	if approval, ok := a.Approval(); ok {
		rec.Approval = &ApprovalRecord{
			Revision: approval.Revision().Uint(), ContentHash: approval.ContentHash().String(),
			CoverAsset: approval.CoverAsset().String(), Actor: approval.Actor().String(),
			DecidedAt: formatTime(approval.DecidedAt()),
		}
	}
	if pub, ok := a.Publication(); ok {
		rec.Publication = &PublicationRecord{
			Revision: pub.Revision().Uint(), ContentHash: pub.ContentHash().String(),
			CoverAsset: pub.CoverAsset().String(), Actor: pub.Actor().String(),
			PublishedAt: formatTime(pub.PublishedAt()),
		}
	}
	if origin := a.Origin(); !origin.IsZero() {
		rec.Origin = &OriginRecord{
			RawItemId: origin.RawItemId(), SourcePolicyId: origin.SourcePolicyId(),
			SourceHash: origin.SourceHash().String(),
		}
	}
	return rec, nil
}

// toRevisionRecord maps one revision to its child item under the partition of
// its META item. The partition is rendered again from the scope and the
// article id rather than copied from META, because the inventory pair is
// rendered from the typed key, never from a string.
func toRevisionRecord(scope sk.DataScope, id domain.ArticleId, meta ArticleMetaRecord, r domain.Revision) (RevisionRecord, error) {
	pk, err := ArticlePartitionKey(scope, id)
	if err != nil {
		return RevisionRecord{}, err
	}
	if pk.String() != meta.PK {
		return RevisionRecord{}, &KeyError{detail: "a revision is not under the partition of its article summary"}
	}
	sortKey, err := RevisionSortKey(r.Number())
	if err != nil {
		return RevisionRecord{}, err
	}
	invPK, invSK, err := inventoryKeys(scope, pk, sortKey)
	if err != nil {
		return RevisionRecord{}, err
	}
	out := RevisionRecord{
		PK: meta.PK, SK: sortKey.String(), InvPK: invPK, InvSK: invSK, SchemaVersion: articleSchemaVersion,
		TenantId: meta.TenantId, ArticleId: meta.ArticleId,
		Number: r.Number().Uint(), Headline: r.Headline().String(), Body: r.Body().String(),
		Locale: r.Locale().String(), ContentHash: r.ContentHash().String(), CreatedAt: formatTime(r.CreatedAt()),
	}
	p := r.Provenance()
	if p.IsModel() {
		out.ProvenanceKind = "model"
		out.ModelProvider, out.ModelName, out.ModelMode = p.Provider(), p.Model(), p.Mode()
		return out, nil
	}
	out.ProvenanceKind = "human"
	if p.IsService() {
		out.ProvenanceKind = "service"
	}
	out.Actor = p.Actor().String()
	return out, nil
}

// ProjectStateIndex is the state index entry META projects: its keys and the
// listing summary only.
func ProjectStateIndex(meta ArticleMetaRecord) StateIndexEntry {
	return StateIndexEntry{
		PK: meta.PK, SK: meta.SK, GSI1PK: meta.GSI1PK, GSI1SK: meta.GSI1SK,
		TenantId: meta.TenantId, ArticleId: meta.ArticleId, State: meta.State, Version: meta.Version,
		CurrentRevision: meta.CurrentRevision, Headline: meta.Headline, Locale: meta.Locale,
		ContentHash: meta.ContentHash, UpdatedAt: meta.UpdatedAt,
	}
}

// checkOwnership refuses a stored item that does not belong to the scope it
// was read under, or that sits under a key its identity does not render.
func checkOwnership(scope sk.DataScope, tenantId, pk string, id domain.ArticleId) error {
	if err := scope.Validate(); err != nil {
		return ErrUnscoped
	}
	tenant, ok := scope.TenantId()
	if !ok || tenantId != tenant.String() {
		return &KeyError{detail: "the stored row does not belong to the scope it was read under"}
	}
	want, err := ArticlePartitionKey(scope, id)
	if err != nil {
		return err
	}
	if pk != want.String() {
		return &KeyError{detail: "the stored row is not under the partition its identity renders"}
	}
	return nil
}

// FromArticleItems rebuilds an aggregate from its META item and its revision
// children, validating through the constructors of the domain. Bytes from
// storage are untrusted until validated: a row that has been corrupted or
// hand-edited fails here rather than becoming an impossible article, and a
// revision set that does not end at the revision META summarises is refused
// rather than silently served.
func FromArticleItems(scope sk.DataScope, items ArticleItems) (*domain.Article, error) {
	rec := items.Meta
	if err := scope.Validate(); err != nil {
		return nil, ErrUnscoped
	}
	if rec.SchemaVersion != articleSchemaVersion || rec.BucketScheme != int(stateIndexBuckets) {
		return nil, &KeyError{detail: "the stored row has an unsupported schema version"}
	}
	id, err := domain.ParseArticleId(rec.ArticleId)
	if err != nil {
		return nil, err
	}
	if err := checkOwnership(scope, rec.TenantId, rec.PK, id); err != nil {
		return nil, err
	}
	if rec.SK != MetaSortKey().String() {
		return nil, &KeyError{detail: "the stored article summary is not the META item"}
	}
	state, err := domain.ParseEditorialState(rec.State)
	if err != nil {
		return nil, err
	}
	createdAt, err := parseTime(rec.CreatedAt)
	if err != nil {
		return nil, err
	}
	updatedAt, err := parseTime(rec.UpdatedAt)
	if err != nil {
		return nil, err
	}

	if uint64(len(items.Revisions)) != rec.CurrentRevision {
		return nil, &KeyError{detail: "the stored revisions do not end at the revision the article summary names"}
	}
	revisions := make([]domain.Revision, 0, len(items.Revisions))
	for _, rr := range items.Revisions {
		if rr.SchemaVersion != articleSchemaVersion {
			return nil, &KeyError{detail: "a stored revision has an unsupported schema version"}
		}
		if rr.ArticleId != rec.ArticleId {
			return nil, &KeyError{detail: "a stored revision belongs to another article"}
		}
		if err := checkOwnership(scope, rr.TenantId, rr.PK, id); err != nil {
			return nil, err
		}
		rev, err := fromRevisionRecord(rr)
		if err != nil {
			return nil, err
		}
		revisions = append(revisions, rev)
	}
	if len(revisions) > 0 {
		last := revisions[len(revisions)-1]
		if last.Number().Uint() != rec.CurrentRevision || last.ContentHash().String() != rec.ContentHash ||
			last.Headline().String() != rec.Headline || last.Locale().String() != rec.Locale ||
			formatTime(last.CreatedAt()) != rec.RevisedAt {
			return nil, &KeyError{detail: "the article summary does not describe its current revision"}
		}
	}

	var approval *domain.EditorialApproval
	if rec.Approval != nil {
		a, err := fromApprovalRecord(*rec.Approval)
		if err != nil {
			return nil, err
		}
		approval = &a
	}
	var publication *domain.Publication
	if rec.Publication != nil {
		p, err := fromPublicationRecord(*rec.Publication)
		if err != nil {
			return nil, err
		}
		publication = &p
	}

	var origin domain.Origin
	if rec.Origin != nil {
		hash, err := sk.ParseContentHash(rec.Origin.SourceHash)
		if err != nil {
			return nil, err
		}
		origin, err = domain.NewOrigin(rec.Origin.RawItemId, rec.Origin.SourcePolicyId, hash)
		if err != nil {
			return nil, err
		}
	}
	return domain.RehydrateArticleFrom(scope, id, state, domain.Version(rec.Version), revisions, approval, publication, origin, createdAt, updatedAt)
}

// fromRevisionRecord rebuilds one revision. Its sort key must be the one its
// number renders, so a child filed under the wrong ordinal is refused.
func fromRevisionRecord(rr RevisionRecord) (domain.Revision, error) {
	number, err := domain.ParseRevisionNumber(rr.Number)
	if err != nil {
		return domain.Revision{}, err
	}
	sortKey, err := RevisionSortKey(number)
	if err != nil {
		return domain.Revision{}, err
	}
	if rr.SK != sortKey.String() {
		return domain.Revision{}, &KeyError{detail: "a stored revision is not under the sort key its number renders"}
	}
	headline, err := domain.ParseHeadline(rr.Headline)
	if err != nil {
		return domain.Revision{}, err
	}
	body, err := domain.ParseBody(rr.Body)
	if err != nil {
		return domain.Revision{}, err
	}
	locale, err := domain.ParseLocale(rr.Locale)
	if err != nil {
		return domain.Revision{}, err
	}
	hash, err := domain.ParseContentHash(rr.ContentHash)
	if err != nil {
		return domain.Revision{}, err
	}
	createdAt, err := parseTime(rr.CreatedAt)
	if err != nil {
		return domain.Revision{}, err
	}

	var provenance domain.Provenance
	switch rr.ProvenanceKind {
	case "human":
		actor, err := domain.ParseActorId(rr.Actor)
		if err != nil {
			return domain.Revision{}, err
		}
		if provenance, err = domain.HumanProvenance(actor); err != nil {
			return domain.Revision{}, err
		}
	case "service":
		actor, err := domain.ParseActorId(rr.Actor)
		if err != nil {
			return domain.Revision{}, err
		}
		if provenance, err = domain.ServiceProvenance(actor); err != nil {
			return domain.Revision{}, err
		}
	case "model":
		if provenance, err = domain.ModelProvenance(rr.ModelProvider, rr.ModelName, rr.ModelMode); err != nil {
			return domain.Revision{}, err
		}
	default:
		return domain.Revision{}, &KeyError{detail: "a stored revision has an unknown provenance kind"}
	}

	return domain.RehydrateRevision(number, headline, body, locale, hash, provenance, createdAt)
}

func fromApprovalRecord(ar ApprovalRecord) (domain.EditorialApproval, error) {
	revision, err := domain.ParseRevisionNumber(ar.Revision)
	if err != nil {
		return domain.EditorialApproval{}, err
	}
	hash, err := domain.ParseContentHash(ar.ContentHash)
	if err != nil {
		return domain.EditorialApproval{}, err
	}
	cover, err := domain.ParseMediaCorrelationId(ar.CoverAsset)
	if err != nil {
		return domain.EditorialApproval{}, err
	}
	actor, err := domain.ParseActorId(ar.Actor)
	if err != nil {
		return domain.EditorialApproval{}, err
	}
	decidedAt, err := parseTime(ar.DecidedAt)
	if err != nil {
		return domain.EditorialApproval{}, err
	}
	return domain.RehydrateApproval(revision, hash, cover, actor, decidedAt)
}

func fromPublicationRecord(pr PublicationRecord) (domain.Publication, error) {
	revision, err := domain.ParseRevisionNumber(pr.Revision)
	if err != nil {
		return domain.Publication{}, err
	}
	hash, err := domain.ParseContentHash(pr.ContentHash)
	if err != nil {
		return domain.Publication{}, err
	}
	cover, err := domain.ParseMediaCorrelationId(pr.CoverAsset)
	if err != nil {
		return domain.Publication{}, err
	}
	actor, err := domain.ParseActorId(pr.Actor)
	if err != nil {
		return domain.Publication{}, err
	}
	publishedAt, err := parseTime(pr.PublishedAt)
	if err != nil {
		return domain.Publication{}, err
	}
	return domain.RehydratePublication(revision, hash, cover, actor, publishedAt)
}

// ToOutboxRecord maps a domain event to its stored form.
func ToOutboxRecord(scope sk.DataScope, sequence uint64, e domain.Event) (OutboxRecord, error) {
	if e == nil {
		return OutboxRecord{}, &KeyError{detail: "no event to map"}
	}
	if !e.Scope().Equal(scope) {
		return OutboxRecord{}, &KeyError{detail: "the event does not belong to the scope it is being written under"}
	}
	pk, err := OutboxPartitionKey(scope)
	if err != nil {
		return OutboxRecord{}, err
	}
	sortKey, err := OutboxSortKey(sequence, e.EventName())
	if err != nil {
		return OutboxRecord{}, err
	}
	tenant, _ := scope.TenantId()
	return OutboxRecord{
		Event: e,
		PK:    pk, SK: sortKey, SchemaVersion: outboxSchemaVersion,
		TenantId: tenant.String(), EventName: e.EventName(),
		AggregateId: e.AggregateId().String(), AggregateVersion: e.AggregateVersion().Uint(),
		OccurredAt: formatTime(e.OccurredAt()), Sequence: sequence,
	}, nil
}
