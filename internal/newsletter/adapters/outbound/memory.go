package outbound

import (
	"context"
	"sort"
	"sync"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The in-memory store exists so the use cases and their isolation can be proven
// on a developer machine with no cloud credential. It stores records under the
// real keys rather than aggregates in a map, so the key layout is exercised by
// every test that touches it: a store that kept aggregates would prove nothing
// about the thing that actually separates tenants.

type row struct {
	pk, sk   string
	document *documentRecord
	body     []byte
	outbox   *OutboxRecord
}

func rowKey(pk, sk string) string { return pk + "\x00" + sk }

// Store is an in-memory implementation of both Newsletter ports.
type Store struct {
	mu       sync.Mutex
	rows     map[string]row
	sequence uint64
}

// NewStore returns an empty store.
func NewStore() *Store { return &Store{rows: map[string]row{}} }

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

func documentKeys(scope sk.DataScope, id domain.NewsletterId) (string, string, error) {
	pk, err := DocumentPartitionKey(scope)
	if err != nil {
		return "", "", err
	}
	sortKey, err := DocumentSortKey(id)
	if err != nil {
		return "", "", err
	}
	return pk, sortKey, nil
}

func (d Documents) Load(ctx context.Context, scope sk.DataScope, id domain.NewsletterId) (*domain.NewsletterDocument, error) {
	pk, sortKey, err := documentKeys(scope, id)
	if err != nil {
		return nil, err
	}
	d.store.mu.Lock()
	defer d.store.mu.Unlock()
	found, ok := d.store.rows[rowKey(pk, sortKey)]
	if !ok || found.document == nil {
		return nil, notFound("newsletter")
	}
	return fromDocumentRecord(scope, *found.document)
}

func (d Documents) Create(ctx context.Context, scope sk.DataScope, doc *domain.NewsletterDocument, events []domain.Event) error {
	pk, sortKey, err := documentKeys(scope, doc.Id())
	if err != nil {
		return err
	}
	record, err := toDocumentRecord(scope, doc)
	if err != nil {
		return err
	}
	d.store.mu.Lock()
	defer d.store.mu.Unlock()
	if _, exists := d.store.rows[rowKey(pk, sortKey)]; exists {
		return &application.Error{Code: application.CodeAlreadyExists, Detail: "a newsletter with that id already exists in this scope"}
	}
	if err := d.store.appendOutbox(scope, events); err != nil {
		return err
	}
	d.store.rows[rowKey(pk, sortKey)] = row{pk: pk, sk: sortKey, document: &record}
	return nil
}

func (d Documents) Save(ctx context.Context, scope sk.DataScope, doc *domain.NewsletterDocument, expected uint64, events []domain.Event) error {
	pk, sortKey, err := documentKeys(scope, doc.Id())
	if err != nil {
		return err
	}
	record, err := toDocumentRecord(scope, doc)
	if err != nil {
		return err
	}
	d.store.mu.Lock()
	defer d.store.mu.Unlock()
	existing, ok := d.store.rows[rowKey(pk, sortKey)]
	if !ok || existing.document == nil {
		return notFound("newsletter")
	}
	if existing.document.Version != expected {
		return &application.Error{
			Code:   application.CodeVersionConflict,
			Detail: "the stored newsletter moved on since it was read",
		}
	}
	if err := d.store.appendOutbox(scope, events); err != nil {
		return err
	}
	d.store.rows[rowKey(pk, sortKey)] = row{pk: pk, sk: sortKey, document: &record}
	return nil
}

func (d Documents) List(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.DocumentPage, error) {
	pk, err := DocumentPartitionKey(scope)
	if err != nil {
		return application.DocumentPage{}, err
	}
	d.store.mu.Lock()
	defer d.store.mu.Unlock()

	keys := make([]string, 0, len(d.store.rows))
	for key, r := range d.store.rows {
		if r.pk == pk && r.document != nil && r.sk > page.Cursor {
			keys = append(keys, key)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return d.store.rows[keys[i]].sk < d.store.rows[keys[j]].sk })

	out := application.DocumentPage{}
	for _, key := range keys {
		if len(out.Items) == page.Limit {
			out.NextCursor = d.store.rows[keys[len(out.Items)-1]].sk
			break
		}
		record := d.store.rows[key].document
		latest := uint64(len(record.Versions))
		out.Items = append(out.Items, application.DocumentSummary{
			Id: record.NewsletterId, Title: record.Title, State: record.State,
			LatestVersion: latest, VersionCount: len(record.Versions),
			ApprovedBy: record.ApprovedBy, Version: record.Version,
		})
	}
	return out, nil
}

// Put stores one body under the hash of its own bytes.
//
// It re-hashes rather than trusting the hash it was handed. A store that
// accepted a mismatched pair would let an approval bind bytes nobody ever saw.
func (b Bodies) Put(ctx context.Context, scope sk.DataScope, hash sk.ContentHash, body []byte) error {
	pk, err := BodyPartitionKey(scope)
	if err != nil {
		return err
	}
	sortKey, err := BodySortKey(hash)
	if err != nil {
		return err
	}
	if !sk.ContentHashOf(body).Equal(hash) {
		return &KeyError{detail: "a body does not hash to the address it was offered under"}
	}
	b.store.mu.Lock()
	defer b.store.mu.Unlock()
	// Writing is idempotent: the address is the content, so a second write of
	// the same bytes is the same row.
	b.store.rows[rowKey(pk, sortKey)] = row{pk: pk, sk: sortKey, body: append([]byte{}, body...)}
	return nil
}

func (b Bodies) Get(ctx context.Context, scope sk.DataScope, hash sk.ContentHash) ([]byte, error) {
	pk, err := BodyPartitionKey(scope)
	if err != nil {
		return nil, err
	}
	sortKey, err := BodySortKey(hash)
	if err != nil {
		return nil, err
	}
	b.store.mu.Lock()
	defer b.store.mu.Unlock()
	found, ok := b.store.rows[rowKey(pk, sortKey)]
	if !ok || found.body == nil {
		return nil, notFound("newsletter body")
	}
	return append([]byte{}, found.body...), nil
}

// appendOutbox writes the facts in the same critical section as the aggregate,
// which is what "committed with the change" means here. The caller holds the
// lock.
func (s *Store) appendOutbox(scope sk.DataScope, events []domain.Event) error {
	pk, err := OutboxPartitionKey(scope)
	if err != nil {
		return err
	}
	tenant, err := tenantOf(scope)
	if err != nil {
		return err
	}
	for _, e := range events {
		if !e.Scope().Equal(scope) {
			return &KeyError{detail: "a fact belonging to another scope cannot be written to this outbox"}
		}
		s.sequence++
		sortKey, err := OutboxSortKey(s.sequence, e.EventName())
		if err != nil {
			return err
		}
		record := OutboxRecord{
			SchemaVersion: schemaVersion, TenantId: tenant, Sequence: s.sequence,
			EventName: e.EventName(), AggregateType: e.AggregateType(), AggregateId: e.AggregateId(),
			Version: e.AggregateVersion(), OccurredAt: e.OccurredAt(), Event: e,
		}
		s.rows[rowKey(pk, sortKey)] = row{pk: pk, sk: sortKey, outbox: &record}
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
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]OutboxRecord, 0)
	for _, r := range s.rows {
		if r.pk == pk && r.outbox != nil {
			out = append(out, *r.outbox)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Sequence < out[j].Sequence })
	return out, nil
}
