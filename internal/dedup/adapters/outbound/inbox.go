package outbound

import (
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The consumer inbox (ADR-0004 clause 6, Pool section 6; data key design slice
// DKP-14, the Duplicate resolution half of the inbox work of DKB-08).
//
//	claim   PK = TENANT#<t>#INBOX#DEDUP_PROJECTOR#FACT#<messageId>  SK = META
//	        INVPK/INVSK as every other tenant-owned base item
//
// Duplicate resolution consumes one message, EVT-CNT-001, through the article
// projector (adapters/inbound), and its effect is CandidatePool.Offer. One
// claim is one partition, written with attribute_not_exists in the same
// one-scope transaction as that effect: the pointer, the candidate and the
// delete of the candidate it replaces (ADR-0003 clause 7 lists "its scoped
// idempotency or inbox claim" among what that transaction may carry). A second
// delivery of the message loses the claim's condition and writes nothing, so
// its effect is applied once however often it arrives.
//
// An offer the pool is already at or beyond is a decided no-op rather than a
// refusal: nothing in the pool moves, and the claim is committed with a
// condition check that the pointer still holds that revision or a later one,
// so the claim records the outcome it was decided under (Outcome). A refused
// offer (a pointer that moved concurrently, a key the grammar refuses) leaves
// no claim, because a claim that recorded an effect which did not happen
// would suppress the one that should.
//
// The claim carries no TTL attribute yet. ADR-0003 clause 8 permits TTL on an
// inbox claim only beyond the maximum replay and DLQ window, and that window is
// not recorded, so no number is chosen here (P-04).
const (
	// inboxSchemaVersion is the stored shape of an inbox claim.
	inboxSchemaVersion = 1

	// projectorConsumer is the inbox token of the article projector.
	projectorConsumer keygrammar.Consumer = "DEDUP_PROJECTOR"

	// ClaimOffered is the outcome of a delivery whose candidate was written.
	ClaimOffered = "offered"
	// ClaimSuperseded is the outcome of a delivery that found the pool already
	// at its revision or beyond, and so moved nothing.
	ClaimSuperseded = "superseded"
)

// consumerToken maps one of the application's consumers to its inbox token.
// The set is closed: a consumer this adapter does not know has no inbox.
func consumerToken(consumer application.Consumer) (keygrammar.Consumer, error) {
	switch consumer {
	case application.ConsumerArticleProjector:
		return projectorConsumer, nil
	default:
		return "", refuseKey("an inbox claim names a consumer this adapter has no inbox for")
	}
}

// InboxPartitionKey is the claim partition of one message for one consumer in
// one scope. The same message id in two tenants renders two partitions; the
// platform scope and an unset scope render none.
func InboxPartitionKey(scope sk.DataScope, claim application.InboxClaim) (keygrammar.PartitionKey, error) {
	if claim.IsZero() {
		return keygrammar.PartitionKey{}, refuseKey("an inbox key needs the claim it records")
	}
	consumer, err := consumerToken(claim.Consumer())
	if err != nil {
		return keygrammar.PartitionKey{}, err
	}
	messageId, err := keygrammar.ParseId(claim.MessageId())
	if err != nil {
		return keygrammar.PartitionKey{}, keyError("inbox claim", err)
	}
	pk, err := keygrammar.TenantInboxPartition(scope, consumer, keygrammar.InboxFact, messageId)
	return pk, keyError("inbox claim", err)
}

// InboxClaimRecord is one claim: which consumer applied which message in this
// scope, the article revision it was about, and what the delivery decided.
type InboxClaimRecord struct {
	SchemaVersion int
	TenantId      string
	Consumer      string
	Kind          string
	MessageId     string
	ArticleId     string
	Revision      uint64
	Outcome       string
}

// claimItem builds the claim item of one delivery, under the scope of the
// transaction that writes it with its effect.
func claimItem(scope sk.DataScope, claim application.InboxClaim, articleId string, revision uint64, outcome string) (item, error) {
	pk, err := InboxPartitionKey(scope, claim)
	if err != nil {
		return item{}, err
	}
	tenant, err := tenantOf(scope)
	if err != nil {
		return item{}, err
	}
	it, err := newItem(scope, pk, keygrammar.Meta())
	if err != nil {
		return item{}, err
	}
	consumer, _ := consumerToken(claim.Consumer())
	it.claim = &InboxClaimRecord{
		SchemaVersion: inboxSchemaVersion, TenantId: tenant,
		Consumer: string(consumer), Kind: keygrammar.InboxFact.String(), MessageId: claim.MessageId(),
		ArticleId: articleId, Revision: revision, Outcome: outcome,
	}
	return it, nil
}

// unclaimed is the claim's condition, attribute_not_exists(PK): a claim
// already present means the delivery is a redelivery.
func unclaimed(_ item, found bool) error {
	if found {
		return &application.Error{Code: application.CodeAlreadyConsumed, Detail: "this consumer already applied the message in this scope"}
	}
	return nil
}
