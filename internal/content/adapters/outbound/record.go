package outbound

import (
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Persistence records are separate types from the domain's aggregates. They
// carry the serialization tags, the keys and the schema version; the domain
// carries none of those. Mapping between them is explicit, in this file, with
// golden tests — so a change to storage cannot silently change the model, and a
// change to the model cannot silently change what is on disk.

// ArticleRecord is one stored article.
type ArticleRecord struct {
	PK            string             `json:"pk" dynamodbav:"pk"`
	SK            string             `json:"sk" dynamodbav:"sk"`
	GSI1PK        string             `json:"gsi1pk" dynamodbav:"gsi1pk"`
	GSI1SK        string             `json:"gsi1sk" dynamodbav:"gsi1sk"`
	SchemaVersion int                `json:"schemaVersion" dynamodbav:"schemaVersion"`
	TenantId      string             `json:"tenantId" dynamodbav:"tenantId"`
	ArticleId     string             `json:"articleId" dynamodbav:"articleId"`
	State         string             `json:"state" dynamodbav:"state"`
	Version       uint64             `json:"version" dynamodbav:"version"`
	Revisions     []RevisionRecord   `json:"revisions" dynamodbav:"revisions"`
	Approval      *ApprovalRecord    `json:"approval,omitempty" dynamodbav:"approval,omitempty"`
	Publication   *PublicationRecord `json:"publication,omitempty" dynamodbav:"publication,omitempty"`
	Origin        *OriginRecord      `json:"origin,omitempty" dynamodbav:"origin,omitempty"`
	CreatedAt     string             `json:"createdAt" dynamodbav:"createdAt"`
	UpdatedAt     string             `json:"updatedAt" dynamodbav:"updatedAt"`
}

// OriginRecord is where a stored article was normalized from. It is absent for
// an article a person typed, which is a legitimate state rather than a gap.
type OriginRecord struct {
	RawItemId      string `json:"rawItemId" dynamodbav:"rawItemId"`
	SourcePolicyId string `json:"sourcePolicyId" dynamodbav:"sourcePolicyId"`
	SourceHash     string `json:"sourceHash" dynamodbav:"sourceHash"`
}

// RevisionRecord is one stored revision.
type RevisionRecord struct {
	Number      uint64 `json:"number" dynamodbav:"number"`
	Headline    string `json:"headline" dynamodbav:"headline"`
	Body        string `json:"body" dynamodbav:"body"`
	Locale      string `json:"locale" dynamodbav:"locale"`
	ContentHash string `json:"contentHash" dynamodbav:"contentHash"`
	// Provenance is flattened: an actor for a human or service revision, a
	// provider, model and mode for a model one. Exactly one side is populated.
	ProvenanceKind string `json:"provenanceKind" dynamodbav:"provenanceKind"`
	Actor          string `json:"actor,omitempty" dynamodbav:"actor,omitempty"`
	ModelProvider  string `json:"modelProvider,omitempty" dynamodbav:"modelProvider,omitempty"`
	ModelName      string `json:"modelName,omitempty" dynamodbav:"modelName,omitempty"`
	ModelMode      string `json:"modelMode,omitempty" dynamodbav:"modelMode,omitempty"`
	CreatedAt      string `json:"createdAt" dynamodbav:"createdAt"`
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

func formatTime(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseTime(raw string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, &KeyError{detail: "a stored timestamp is not RFC 3339"}
	}
	return t.UTC(), nil
}

// ToArticleRecord maps an aggregate to its stored form, building every key from
// the scope it is being written under.
func ToArticleRecord(scope sk.DataScope, a *domain.Article) (ArticleRecord, error) {
	if a == nil {
		return ArticleRecord{}, &KeyError{detail: "no article to map"}
	}
	// The scope the caller is writing under must be the scope the aggregate
	// belongs to. A mismatch here is an application defect, and it stops at the
	// storage edge rather than producing a correctly-shaped row in the wrong
	// partition.
	if !a.Scope().Equal(scope) {
		return ArticleRecord{}, &KeyError{detail: "the article does not belong to the scope it is being written under"}
	}
	pk, err := ArticlePartitionKey(scope)
	if err != nil {
		return ArticleRecord{}, err
	}
	sortKey, err := ArticleSortKey(a.Id())
	if err != nil {
		return ArticleRecord{}, err
	}
	gsi1pk, err := StateIndexPartitionKey(scope, a.State())
	if err != nil {
		return ArticleRecord{}, err
	}
	updatedAt := formatTime(a.UpdatedAt())
	gsi1sk, err := StateIndexSortKey(updatedAt, a.Id())
	if err != nil {
		return ArticleRecord{}, err
	}
	tenant, _ := scope.TenantId()

	rec := ArticleRecord{
		PK: pk, SK: sortKey, GSI1PK: gsi1pk, GSI1SK: gsi1sk,
		SchemaVersion: schemaVersion,
		TenantId:      tenant.String(),
		ArticleId:     a.Id().String(),
		State:         a.State().String(),
		Version:       a.Version().Uint(),
		CreatedAt:     formatTime(a.CreatedAt()),
		UpdatedAt:     updatedAt,
	}
	for _, r := range a.Revisions() {
		rec.Revisions = append(rec.Revisions, toRevisionRecord(r))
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

func toRevisionRecord(r domain.Revision) RevisionRecord {
	out := RevisionRecord{
		Number: r.Number().Uint(), Headline: r.Headline().String(), Body: r.Body().String(),
		Locale: r.Locale().String(), ContentHash: r.ContentHash().String(), CreatedAt: formatTime(r.CreatedAt()),
	}
	p := r.Provenance()
	if p.IsModel() {
		out.ProvenanceKind = "model"
		out.ModelProvider, out.ModelName, out.ModelMode = p.Provider(), p.Model(), p.Mode()
		return out
	}
	out.ProvenanceKind = "human"
	if p.IsService() {
		out.ProvenanceKind = "service"
	}
	out.Actor = p.Actor().String()
	return out
}

// FromArticleRecord rebuilds an aggregate from a stored record, validating
// through the domain's own constructors. Bytes from storage are untrusted until
// validated: a row that has been corrupted or hand-edited fails here rather
// than becoming an impossible article.
func FromArticleRecord(scope sk.DataScope, rec ArticleRecord) (*domain.Article, error) {
	if err := scope.Validate(); err != nil {
		return nil, ErrUnscoped
	}
	tenant, ok := scope.TenantId()
	if !ok || rec.TenantId != tenant.String() {
		return nil, &KeyError{detail: "the stored row does not belong to the scope it was read under"}
	}
	if rec.SchemaVersion != schemaVersion {
		return nil, &KeyError{detail: "the stored row has an unsupported schema version"}
	}

	id, err := domain.ParseArticleId(rec.ArticleId)
	if err != nil {
		return nil, err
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

	revisions := make([]domain.Revision, 0, len(rec.Revisions))
	for _, rr := range rec.Revisions {
		rev, err := fromRevisionRecord(rr)
		if err != nil {
			return nil, err
		}
		revisions = append(revisions, rev)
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

func fromRevisionRecord(rr RevisionRecord) (domain.Revision, error) {
	number, err := domain.ParseRevisionNumber(rr.Number)
	if err != nil {
		return domain.Revision{}, err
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
		PK:    pk, SK: sortKey, SchemaVersion: schemaVersion,
		TenantId: tenant.String(), EventName: e.EventName(),
		AggregateId: e.AggregateId().String(), AggregateVersion: e.AggregateVersion().Uint(),
		OccurredAt: formatTime(e.OccurredAt()), Sequence: sequence,
	}, nil
}
