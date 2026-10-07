package outbound

import (
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The consumer inbox (ADR-0004 clause 6, Pool section 6; data key design slice
// DKP-10, the inbox half of DKB-08).
//
//	claim   PK = TENANT#<t>#INBOX#<CONSUMER>#FACT#<messageId>  SK = META
//	        INVPK/INVSK as every other tenant-owned base item
//
// One claim is one partition, written with attribute_not_exists in the same
// one-scope transaction as the effect it records: the article's META, its
// first REV child and its outbox rows (ADR-0003 clause 7 lists "its scoped
// idempotency or inbox claim" among what that transaction may carry). A second
// delivery of the message loses the claim's condition and writes nothing, so
// its effect is applied once however often it arrives. A claim is written only
// with an effect: a delivery whose effect is refused leaves no claim, because
// a claim that recorded an effect which did not happen would suppress the one
// that should.
//
// The claim carries no TTL attribute yet. ADR-0003 clause 8 permits TTL on an
// inbox claim only beyond the maximum replay and DLQ window, and that window is
// not recorded, so no number is chosen here (P-04).
const (
	// inboxSchemaVersion is the stored shape of an inbox claim.
	inboxSchemaVersion = 1

	// normalizerConsumer is the inbox token of the raw item normalizer.
	normalizerConsumer keygrammar.Consumer = "CONTENT_NORMALIZER"
)

// consumerToken maps one of the application's consumers to its inbox token.
// The set is closed: a consumer this adapter does not know has no inbox.
func consumerToken(consumer application.Consumer) (keygrammar.Consumer, error) {
	switch consumer {
	case application.ConsumerRawItemNormalizer:
		return normalizerConsumer, nil
	default:
		return "", &KeyError{detail: "an inbox claim names a consumer this adapter has no inbox for"}
	}
}

// InboxPartitionKey is the claim partition of one message for one consumer in
// one scope. The same message id in two tenants renders two partitions.
func InboxPartitionKey(scope sk.DataScope, claim application.InboxClaim) (keygrammar.PartitionKey, error) {
	if err := requireTenant(scope); err != nil {
		return keygrammar.PartitionKey{}, err
	}
	consumer, err := consumerToken(claim.Consumer())
	if err != nil {
		return keygrammar.PartitionKey{}, err
	}
	messageId, err := keygrammar.ParseId(claim.MessageId())
	if err != nil {
		return keygrammar.PartitionKey{}, keyFailure("an inbox claim needs a message id the key grammar accepts", err)
	}
	pk, err := keygrammar.TenantInboxPartition(scope, consumer, keygrammar.InboxFact, messageId)
	if err != nil {
		return keygrammar.PartitionKey{}, keyFailure("an inbox claim partition could not be rendered", err)
	}
	return pk, nil
}

// InboxClaimRecord is one claim: which consumer applied which message in this
// scope, and the effect it recorded.
type InboxClaimRecord struct {
	PK               string `json:"pk" dynamodbav:"pk"`
	SK               string `json:"sk" dynamodbav:"sk"`
	InvPK            string `json:"invpk" dynamodbav:"invpk"`
	InvSK            string `json:"invsk" dynamodbav:"invsk"`
	SchemaVersion    int    `json:"schemaVersion" dynamodbav:"schemaVersion"`
	TenantId         string `json:"tenantId" dynamodbav:"tenantId"`
	Consumer         string `json:"consumer" dynamodbav:"consumer"`
	Kind             string `json:"kind" dynamodbav:"kind"`
	MessageId        string `json:"messageId" dynamodbav:"messageId"`
	ArticleId        string `json:"articleId" dynamodbav:"articleId"`
	AggregateVersion uint64 `json:"aggregateVersion" dynamodbav:"aggregateVersion"`
	ClaimedAt        string `json:"claimedAt" dynamodbav:"claimedAt"`
}

// ToInboxClaimRecord maps a claim and the article it created to the claim
// item, under the scope of the transaction that writes both. The claim time is
// the article's own creation time, the decision the transaction commits.
func ToInboxClaimRecord(scope sk.DataScope, claim application.InboxClaim, article *domain.Article) (InboxClaimRecord, error) {
	if article == nil {
		return InboxClaimRecord{}, &KeyError{detail: "an inbox claim records the effect it was applied with"}
	}
	if !article.Scope().Equal(scope) {
		return InboxClaimRecord{}, &KeyError{detail: "the article does not belong to the scope the claim is written under"}
	}
	pk, err := InboxPartitionKey(scope, claim)
	if err != nil {
		return InboxClaimRecord{}, err
	}
	invPK, invSK, err := inventoryKeys(scope, pk, keygrammar.Meta())
	if err != nil {
		return InboxClaimRecord{}, err
	}
	consumer, _ := consumerToken(claim.Consumer())
	tenant, _ := scope.TenantId()
	return InboxClaimRecord{
		PK: pk.String(), SK: keygrammar.Meta().String(), InvPK: invPK, InvSK: invSK,
		SchemaVersion: inboxSchemaVersion, TenantId: tenant.String(),
		Consumer: string(consumer), Kind: keygrammar.InboxFact.String(), MessageId: claim.MessageId(),
		ArticleId: article.Id().String(), AggregateVersion: article.Version().Uint(),
		ClaimedAt: formatTime(article.CreatedAt()),
	}, nil
}
