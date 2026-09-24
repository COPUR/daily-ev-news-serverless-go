package outbound

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sort"
	"sync"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/memtable"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The in-memory store exists so the use cases and their isolation can be proven
// on a developer machine with no cloud credential. Documents, versions and
// outbox rows live in internal/platform/memtable under their real keys, so the
// key layout, the 256 KiB item budget, the conditions and the one-scope
// transaction are exercised by every test that touches the store.

// listIndex is the listing index's name in the table definition.
const listIndex = "gsi1"

// Store is an in-memory implementation of both Newsletter ports.
type Store struct {
	table *memtable.Table

	// mu serializes the outbox sequence, which DKP-15 replaces with the
	// aggregate version, and the side map of outbox events.
	mu       sync.Mutex
	sequence uint64
	events   map[string]domain.Event

	// bodies is the content store: objects addressed by scope and the hash of
	// their own bytes, as an S3-shaped store would hold them (ADR-0005). They
	// are not table items; see keys.go.
	bodiesMu sync.RWMutex
	bodies   map[bodyAddress][]byte
}

type bodyAddress struct {
	scope sk.DataScope
	hash  string
}

// NewStore returns an empty store.
func NewStore() *Store {
	table, err := memtable.New(memtable.IndexSpec{Name: listIndex, Projection: listAttributes})
	if err != nil {
		// The definition is a constant; failing to build it is a programming error.
		panic(err)
	}
	return &Store{table: table, events: map[string]domain.Event{}, bodies: map[bodyAddress][]byte{}}
}

// One store holds the rows; two thin adapters satisfy the two ports. They are
// separate types because the ports are separate concerns: the documents are
// rows that are listed, and the bodies are blobs addressed by their own hash.
type (
	// Documents satisfies NewsletterRepository.
	Documents struct{ store *Store }
	// Bodies satisfies ContentStore.
	Bodies struct{ store *Store }
)

var (
	_ application.NewsletterRepository = Documents{}
	_ application.ContentStore         = Bodies{}
)

// Documents returns the document port backed by this store.
func (s *Store) Documents() Documents { return Documents{store: s} }

// Bodies returns the content port backed by this store.
func (s *Store) Bodies() Bodies { return Bodies{store: s} }

// notFound is what every port returns for something that does not exist in this
// scope. One that exists for another tenant is not found here, and the
// difference is never observable.
func notFound(what string) error {
	return &application.Error{
		Code:   application.CodeNotFound,
		Detail: "no " + what + " with that id in this scope",
	}
}

func versionConflict() error {
	return &application.Error{
		Code:   application.CodeVersionConflict,
		Detail: "the stored newsletter moved on since it was read",
	}
}

// storeErr maps the table's scope refusals onto this package's contract. A
// condition failure is passed through for the caller to interpret.
func storeErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, sk.ErrScopeMissing):
		return ErrUnscoped
	case errors.Is(err, sk.ErrScopeMismatch):
		return &KeyError{detail: "a key does not belong to the scope it was used under"}
	}
	return err
}

func (d Documents) Load(ctx context.Context, scope sk.DataScope, id domain.NewsletterId) (*domain.NewsletterDocument, error) {
	pk, err := DocumentPartitionKey(scope, id)
	if err != nil {
		return nil, err
	}
	var stored documentItems
	found, err := d.store.table.GetInto(scope, pk, MetaSortKey(), &stored.Meta)
	if err != nil {
		return nil, storeErr(err)
	}
	if !found {
		return nil, notFound("newsletter")
	}
	q := memtable.Query{PK: pk, SKPrefix: versionPrefix(), Limit: memtable.MaxPageSize}
	for {
		page, err := d.store.table.Query(scope, q)
		if err != nil {
			return nil, storeErr(err)
		}
		for _, item := range page.Items {
			var v versionItem
			if err := json.Unmarshal(item.Record, &v); err != nil {
				return nil, &KeyError{detail: "a stored version item does not decode"}
			}
			stored.Versions = append(stored.Versions, v)
		}
		if page.Next == "" {
			break
		}
		q.After = page.Next
	}
	return fromDocumentItems(scope, stored)
}

// puts renders a document's root item and the version items newer than
// fromVersion, which are append-only.
func (d Documents) puts(scope sk.DataScope, doc *domain.NewsletterDocument, meta memtable.Condition, fromVersion uint64) ([]memtable.Put, error) {
	items, err := toDocumentItems(scope, doc)
	if err != nil {
		return nil, err
	}
	pk, err := DocumentPartitionKey(scope, doc.Id())
	if err != nil {
		return nil, err
	}
	listPK, err := ListPartitionKey(scope)
	if err != nil {
		return nil, err
	}
	listSK, err := ListSortKey(doc.Id())
	if err != nil {
		return nil, err
	}
	out := []memtable.Put{{Item: memtable.Item{
		PK: pk, SK: MetaSortKey(), Record: items.Meta,
		Indexes: map[string]memtable.IndexKey{listIndex: {PK: listPK, SK: listSK}},
	}, Condition: meta}}
	for _, v := range items.Versions {
		if v.Number <= fromVersion {
			continue
		}
		sortKey, err := VersionSortKey(v.Number)
		if err != nil {
			return nil, err
		}
		out = append(out, memtable.Put{Item: memtable.Item{PK: pk, SK: sortKey, Record: v}, Condition: memtable.Condition{IfAbsent: true}})
	}
	return out, nil
}

func (d Documents) Create(ctx context.Context, scope sk.DataScope, doc *domain.NewsletterDocument, events []domain.Event) error {
	puts, err := d.puts(scope, doc, memtable.Condition{IfAbsent: true}, 0)
	if err != nil {
		return err
	}
	err = d.store.commit(scope, puts, events)
	if errors.Is(err, memtable.ErrConditionFailed) {
		return &application.Error{Code: application.CodeAlreadyExists, Detail: "a newsletter with that id already exists in this scope"}
	}
	return err
}

func (d Documents) Save(ctx context.Context, scope sk.DataScope, doc *domain.NewsletterDocument, expected uint64, events []domain.Event) error {
	pk, err := DocumentPartitionKey(scope, doc.Id())
	if err != nil {
		return err
	}
	var stored documentRecord
	found, err := d.store.table.GetInto(scope, pk, MetaSortKey(), &stored)
	if err != nil {
		return storeErr(err)
	}
	if !found {
		return notFound("newsletter")
	}
	if stored.Version != expected {
		return versionConflict()
	}
	puts, err := d.puts(scope, doc, memtable.Condition{VersionAttr: "version", Version: expected}, stored.VersionCount)
	if err != nil {
		return err
	}
	err = d.store.commit(scope, puts, events)
	if errors.Is(err, memtable.ErrConditionFailed) {
		// The document moved between the read and the write.
		return versionConflict()
	}
	return err
}

func (d Documents) List(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.DocumentPage, error) {
	pk, err := ListPartitionKey(scope)
	if err != nil {
		return application.DocumentPage{}, err
	}
	after, err := base64.RawURLEncoding.DecodeString(page.Cursor)
	if err != nil {
		return application.DocumentPage{}, &application.Error{Code: application.CodeInvalidCommand, Detail: "the cursor was not issued by this listing"}
	}
	limit := page.Limit
	if limit <= 0 || limit > memtable.MaxPageSize {
		limit = memtable.MaxPageSize
	}
	got, err := d.store.table.Query(scope, memtable.Query{Index: listIndex, PK: pk, After: string(after), Limit: limit})
	if err != nil {
		return application.DocumentPage{}, storeErr(err)
	}
	tenant, _ := scope.TenantId()
	// The table's continuation carries raw keys; it leaves the adapter encoded.
	out := application.DocumentPage{NextCursor: base64.RawURLEncoding.EncodeToString([]byte(got.Next))}
	for _, item := range got.Items {
		var r documentRecord
		if err := json.Unmarshal(item.Record, &r); err != nil {
			return application.DocumentPage{}, &KeyError{detail: "a listing entry does not decode"}
		}
		if r.TenantId != tenant.String() || r.SchemaVersion != schemaVersion {
			return application.DocumentPage{}, &KeyError{detail: "a listing entry does not belong to the scope it was read under"}
		}
		out.Items = append(out.Items, application.DocumentSummary{
			Id: r.NewsletterId, Title: r.Title, State: r.State,
			LatestVersion: r.VersionCount, VersionCount: int(r.VersionCount),
			ApprovedBy: r.ApprovedBy, Version: r.Version,
		})
	}
	return out, nil
}

// Put stores one body under the hash of its own bytes.
//
// It re-hashes rather than trusting the hash it was handed. A store that
// accepted a mismatched pair would let an approval bind bytes nobody ever saw.
func (b Bodies) Put(ctx context.Context, scope sk.DataScope, hash sk.ContentHash, body []byte) error {
	address, err := addressOf(scope, hash)
	if err != nil {
		return err
	}
	if !sk.ContentHashOf(body).Equal(hash) {
		return &KeyError{detail: "a body does not hash to the address it was offered under"}
	}
	b.store.bodiesMu.Lock()
	defer b.store.bodiesMu.Unlock()
	// Writing is idempotent: the address is the content, so a second write of
	// the same bytes is the same object.
	b.store.bodies[address] = append([]byte{}, body...)
	return nil
}

func (b Bodies) Get(ctx context.Context, scope sk.DataScope, hash sk.ContentHash) ([]byte, error) {
	address, err := addressOf(scope, hash)
	if err != nil {
		return nil, err
	}
	b.store.bodiesMu.RLock()
	defer b.store.bodiesMu.RUnlock()
	found, ok := b.store.bodies[address]
	if !ok {
		return nil, notFound("newsletter body")
	}
	return append([]byte{}, found...), nil
}

// addressOf is a body's address: its tenant scope and its own hash. Another
// tenant's identical body is a different object.
func addressOf(scope sk.DataScope, hash sk.ContentHash) (bodyAddress, error) {
	if err := scope.Validate(); err != nil {
		return bodyAddress{}, ErrUnscoped
	}
	if !scope.IsTenant() {
		return bodyAddress{}, &KeyError{detail: platformRefusal}
	}
	if hash.IsZero() {
		return bodyAddress{}, &KeyError{detail: "a body is addressed by the hash of its own bytes"}
	}
	return bodyAddress{scope: scope, hash: hash.String()}, nil
}

// commit stages the facts as outbox rows and writes them with the document's
// items in one scoped transaction, which is what "committed with the change"
// means here. The sequence only advances when the transaction lands.
func (s *Store) commit(scope sk.DataScope, puts []memtable.Put, events []domain.Event) error {
	pk, err := OutboxPartitionKey(scope)
	if err != nil {
		return err
	}
	tenant, err := tenantOf(scope)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.sequence
	staged := make(map[string]domain.Event, len(events))
	for _, e := range events {
		if !e.Scope().Equal(scope) {
			return &KeyError{detail: "a fact belonging to another scope cannot be written to this outbox"}
		}
		next++
		sortKey, err := OutboxSortKey(next, e.EventName())
		if err != nil {
			return err
		}
		record := OutboxRecord{
			SchemaVersion: outboxSchemaVersion, TenantId: tenant, Sequence: next,
			EventName: e.EventName(), AggregateType: e.AggregateType(), AggregateId: e.AggregateId(),
			Version: e.AggregateVersion(), OccurredAt: e.OccurredAt(),
		}
		puts = append(puts, memtable.Put{Item: memtable.Item{PK: pk, SK: sortKey, Record: record}, Condition: memtable.Condition{IfAbsent: true}})
		staged[sortKey] = e
	}
	if err := s.table.Transact(scope, puts, nil); err != nil {
		return storeErr(err)
	}
	s.sequence = next
	for sortKey, e := range staged {
		s.events[pk+"\x00"+sortKey] = e
	}
	return nil
}

// PendingFacts returns one scope's outbox in sequence order. A relay reads one
// tenant at a time; it cannot ask for everyone's.
func (s *Store) PendingFacts(scope sk.DataScope) ([]OutboxRecord, error) {
	pk, err := OutboxPartitionKey(scope)
	if err != nil {
		return nil, err
	}
	out := make([]OutboxRecord, 0)
	q := memtable.Query{PK: pk, Limit: memtable.MaxPageSize}
	for {
		page, err := s.table.Query(scope, q)
		if err != nil {
			return nil, storeErr(err)
		}
		for _, item := range page.Items {
			var r OutboxRecord
			if err := json.Unmarshal(item.Record, &r); err != nil {
				return nil, &KeyError{detail: "a stored outbox row does not decode"}
			}
			s.mu.Lock()
			r.Event = s.events[item.PK+"\x00"+item.SK]
			s.mu.Unlock()
			out = append(out, r)
		}
		if page.Next == "" {
			break
		}
		q.After = page.Next
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Sequence < out[j].Sequence })
	return out, nil
}
