// Package outbound implements the Product catalog ports: key construction,
// records, the source-hash index and the transactional outbox.
package outbound

import (
	"fmt"
	"sync"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The single-table layout. Every partition is tenant-leading: the tenant is
// part of the identity of the row, so a query that forgets the scope cannot be
// written.
//
//	imports   PK = TENANT#<tenantId>#CATALOG          SK = IMPORT#<importId>
//	sources   PK = TENANT#<tenantId>#CATALOG#SOURCE   SK = HASH#<sha256:...>
//	catalogue PK = TENANT#<tenantId>#CATALOG          SK = ACTIVE
//	products  PK = TENANT#<tenantId>#CATALOG#PRODUCT  SK = IMPORT#<importId>#PRODUCT#<productId>
//	outbox    PK = TENANT#<tenantId>#CATALOG#OUTBOX   SK = SEQ#<020d>#<eventName>
//
// The source row is what makes an import idempotent: the same vendor file
// offered twice collides on a row that already exists. The product rows are
// keyed by import first, so reading the catalogue is a query within one version
// and an older version's rows are untouched by a newer one. That is the
// immutability rule expressed as a key layout rather than as a promise.
const (
	contextPrefix = "#CATALOG"
	sourcePrefix  = "#SOURCE"
	productPrefix = "#PRODUCT"
	outboxPrefix  = "#OUTBOX"
	activeKey     = "ACTIVE"
	schemaVersion = 1
)

// ErrUnscoped is returned by every key builder handed a scope nobody set.
var ErrUnscoped = &KeyError{detail: "no usable data scope was supplied to a key builder"}

// KeyError is a typed key-construction failure.
type KeyError struct{ detail string }

func (e *KeyError) Error() string { return "catalog_key_unscoped: " + e.detail }
func (e *KeyError) Is(target error) bool {
	_, ok := target.(*KeyError)
	return ok
}

func scopeToken(scope sk.DataScope) (string, error) {
	if err := scope.Validate(); err != nil {
		return "", ErrUnscoped
	}
	if !scope.IsTenant() {
		return "", &KeyError{detail: "a product catalogue is tenant-owned; the platform scope has no catalogue partition"}
	}
	return scope.String() + contextPrefix, nil
}

// PartitionKey is the partition a tenant's imports and catalogue share.
func PartitionKey(scope sk.DataScope) (string, error) { return scopeToken(scope) }

// ImportSortKey is the sort key for one import.
func ImportSortKey(id domain.ImportId) (string, error) {
	if id.IsZero() {
		return "", &KeyError{detail: "an import sort key needs an import id"}
	}
	return "IMPORT#" + id.String(), nil
}

// SourcePartitionKey is the partition a tenant's source-hash index shares.
func SourcePartitionKey(scope sk.DataScope) (string, error) {
	token, err := scopeToken(scope)
	if err != nil {
		return "", err
	}
	return token + sourcePrefix, nil
}

// SourceSortKey addresses one vendor file by the hash of its own bytes.
func SourceSortKey(hash sk.ContentHash) (string, error) {
	if hash.IsZero() {
		return "", &KeyError{detail: "a source row is addressed by the hash of the file's own bytes"}
	}
	return "HASH#" + hash.String(), nil
}

// ProductPartitionKey is the partition a tenant's product rows share.
func ProductPartitionKey(scope sk.DataScope) (string, error) {
	token, err := scopeToken(scope)
	if err != nil {
		return "", err
	}
	return token + productPrefix, nil
}

// ProductSortKey is import-leading, so one version's products are one query and
// a newer version never overwrites an older one's rows.
func ProductSortKey(importId domain.ImportId, productId domain.ProductId) (string, error) {
	if importId.IsZero() {
		return "", &KeyError{detail: "a product row names the import that stated it"}
	}
	if productId.IsZero() {
		return "", &KeyError{detail: "a product row needs a product id"}
	}
	return "IMPORT#" + importId.String() + "#PRODUCT#" + productId.String(), nil
}

// OutboxPartitionKey is the outbox partition for a scope.
func OutboxPartitionKey(scope sk.DataScope) (string, error) {
	token, err := scopeToken(scope)
	if err != nil {
		return "", err
	}
	return token + outboxPrefix, nil
}

// OutboxSortKey orders a scope's pending facts, zero-padded so lexical order is
// chronological order.
func OutboxSortKey(sequence uint64, eventName string) (string, error) {
	if eventName == "" {
		return "", &KeyError{detail: "an outbox sort key needs an event name"}
	}
	return fmt.Sprintf("SEQ#%020d#%s", sequence, eventName), nil
}

// --- records -------------------------------------------------------------------

type productRecord struct {
	ProductId string
	Sku       string
	Name      string
	Vendor    string
	Category  string
	Warehouse string
	UnitCount uint32
	ImportId  string
	Chunk     uint32
}

type chunkRecord struct {
	Number uint32
	// Digest is the digest of the bytes this chunk was read from. It is stored
	// because the declared source digest is re-checked against the chunks on
	// the way back out: storage is not trusted to have kept the claim true.
	Digest    string
	Products  []productRecord
	Validated bool
	Problem   string
}

type importRecord struct {
	SchemaVersion int
	TenantId      string
	ImportId      string
	SourceHash    string
	Vendor        string
	State         string
	ChunkCount    uint32
	Chunks        []chunkRecord
	Reason        string
	Supersedes    string
	RequestedBy   string
	Version       uint64
	RequestedAt   time.Time
	UpdatedAt     time.Time
}

type activationRecord struct {
	ImportId    string
	ActivatedBy string
	At          time.Time
	Rollback    bool
}

type catalogRecord struct {
	SchemaVersion int
	TenantId      string
	Active        string
	History       []activationRecord
	Version       uint64
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// OutboxRecord is one fact awaiting relay, committed with the change that made
// it true.
//
// Event is carried in memory only. A durable outbox stores the rendered
// envelope at commit time instead; that belongs with the storage adapter
// (ADR-0003/0004, ADR-0026).
type OutboxRecord struct {
	Event         domain.Event
	SchemaVersion int
	TenantId      string
	Sequence      uint64
	EventName     string
	AggregateId   string
	Version       uint64
	OccurredAt    time.Time
}

type row struct {
	pk, sk    string
	imp       *importRecord
	catalog   *catalogRecord
	sourceFor *string
	product   *productRecord
	outbox    *OutboxRecord
}

func rowKey(pk, sk string) string { return pk + "\x00" + sk }

// Store is an in-memory implementation of every Product catalog port.
type Store struct {
	mu       sync.Mutex
	rows     map[string]row
	sequence uint64
}

// NewStore returns an empty store.
func NewStore() *Store { return &Store{rows: map[string]row{}} }

// One store holds the rows; three thin adapters satisfy the three ports. They
// are separate types because each port declares its own Load, and a single type
// cannot answer all three.
type (
	// Imports satisfies ImportRepository.
	Imports struct{ store *Store }
	// Catalogs satisfies CatalogRepository.
	Catalogs struct{ store *Store }
	// Products satisfies ProductReader.
	Products struct{ store *Store }
)

var (
	_ application.ImportRepository  = Imports{}
	_ application.CatalogRepository = Catalogs{}
	_ application.ProductReader     = Products{}
)

// Imports returns the import port backed by this store.
func (s *Store) Imports() Imports { return Imports{store: s} }

// Catalogs returns the catalogue port backed by this store.
func (s *Store) Catalogs() Catalogs { return Catalogs{store: s} }

// Products returns the product read port backed by this store.
func (s *Store) Products() Products { return Products{store: s} }

func notFound(what string) error {
	return &application.Error{Code: application.CodeNotFound, Detail: "no " + what + " in this scope"}
}

func conflict(what string) error {
	return &application.Error{Code: application.CodeVersionConflict, Detail: "the stored " + what + " moved on since it was read"}
}

func tenantOf(scope sk.DataScope) (string, error) {
	id, ok := scope.TenantId()
	if !ok {
		return "", ErrUnscoped
	}
	return id.String(), nil
}
