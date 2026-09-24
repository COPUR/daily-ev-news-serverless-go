package outbound

import (
	"context"
	"sort"
	"sync"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The in-memory store exists so the use cases and their isolation can be proven
// on a developer machine with no cloud credential. It stores records under the
// real keys rather than aggregates in a map, so the key layout is exercised by
// every test that touches it: a store that kept aggregates would prove nothing
// about the thing that actually separates tenants.
//
// It models the item semantics a durable adapter will rely on. A document's
// META item and each of its versions are separate items; a write is one
// transaction whose conditions are all checked before any item is written; the
// listing index is a separate, sparse structure that only META items enter;
// the clause 9 inventory index is another, which every item carrying the
// inventory attribute enters (META, versions and bodies, never the legacy
// outbox rows).
// It also counts the items each kind of read touches, so a test can prove that
// a listing reads no version and that a command reads only what it needs.

// The kinds of item the store holds.
const (
	kindDocument = "document"
	kindVersion  = "version"
	kindBody     = "body"
	kindOutbox   = "outbox"
)

type row struct {
	pk, sk   string
	kind     string
	document *documentRecord
	version  *versionRecord
	body     *bodyRecord
	outbox   *OutboxRecord
}

// inventoryKeys returns the inventory pair a row carries, or two empty
// strings for a row that carries none (the legacy outbox).
func (r row) inventoryKeys() (string, string) {
	switch {
	case r.document != nil:
		return r.document.InvPK, r.document.InvSK
	case r.version != nil:
		return r.version.InvPK, r.version.InvSK
	case r.body != nil:
		return r.body.InvPK, r.body.InvSK
	default:
		return "", ""
	}
}

// rowKey joins a partition and a sort key with a byte neither can contain.
func rowKey(pk, sk string) string { return pk + string(rune(0)) + sk }

// Store is an in-memory implementation of both Newsletter ports.
type Store struct {
	mu   sync.Mutex
	rows map[string]row
	// index is the listing GSI: GSI1PK, then GSI1SK, to the base item key.
	index map[string]map[string]string
	// inventory is the clause 9 inventory index: INVPK, then INVSK, to the
	// base item key. It is sparse, as the listing index is.
	inventory map[string]map[string]string
	reads     map[string]int
	sequence  uint64
}

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{
		rows: map[string]row{}, index: map[string]map[string]string{},
		inventory: map[string]map[string]string{}, reads: map[string]int{},
	}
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

func conflict(detail string) error {
	return &application.Error{Code: application.CodeVersionConflict, Detail: detail}
}

// get is a strongly consistent single-item read. The caller holds the lock.
func (s *Store) get(pk, sortKey string) (row, bool) {
	found, ok := s.rows[rowKey(pk, sortKey)]
	if ok {
		s.reads[found.kind]++
	}
	return found, ok
}

// write is one item of a transaction and the condition it is written under:
// absent is attribute_not_exists(SK); a non-zero expected is the stored
// document's version, which must also exist.
type write struct {
	key      string
	row      row
	absent   bool
	expected uint64
}

// transact checks every condition before writing any item, so a refused
// transaction leaves nothing behind. The caller holds the lock.
func (s *Store) transact(writes []write) error {
	for _, w := range writes {
		existing, exists := s.rows[w.key]
		switch {
		case w.absent && exists && existing.document != nil:
			return &application.Error{Code: application.CodeAlreadyExists, Detail: "a newsletter with that id already exists in this scope"}
		case w.absent && exists:
			return conflict("an item the change creates was already written; the newsletter moved on since it was read")
		case w.expected != 0 && (!exists || existing.document == nil):
			return notFound("newsletter")
		case w.expected != 0 && existing.document.Version != w.expected:
			return conflict("the stored newsletter moved on since it was read")
		}
	}
	for _, w := range writes {
		s.put(w.key, w.row)
		if doc := w.row.document; doc != nil {
			if s.index[doc.GSI1PK] == nil {
				s.index[doc.GSI1PK] = map[string]string{}
			}
			s.index[doc.GSI1PK][doc.GSI1SK] = w.key
		}
	}
	return nil
}

// put writes one item and keeps the inventory index in step with it: the
// entry of the item it replaces is removed, and the new item enters the index
// only if it carries the attribute. The caller holds the lock.
func (s *Store) put(key string, r row) {
	if old, ok := s.rows[key]; ok {
		if invPK, invSK := old.inventoryKeys(); invPK != "" {
			delete(s.inventory[invPK], invSK)
			if len(s.inventory[invPK]) == 0 {
				delete(s.inventory, invPK)
			}
		}
	}
	s.rows[key] = r
	if invPK, invSK := r.inventoryKeys(); invPK != "" {
		if s.inventory[invPK] == nil {
			s.inventory[invPK] = map[string]string{}
		}
		s.inventory[invPK][invSK] = key
	}
}

// InventoryEntry is one entry of the clause 9 inventory index: the inventory
// key pair a base item carries, and the base-table key it points at.
type InventoryEntry struct {
	InventoryPK string
	InventorySK string
	PK          string
	SK          string
}

// Inventory enumerates every base item one tenant owns in this context,
// through every fixed bucket of the inventory scheme, in inventory order. It
// reads the inventory index only and needs no knowledge of the layout in
// keys.go. It is not an application port: it is what restore, export and
// offboarding workers read (ADR-0003 clauses 9 and 11.7), and it refuses the
// platform scope and an unset scope.
//
// The legacy outbox rows are not in it: they predate the grammar, and DKP-15
// moves them into the document partition, where they gain the attribute.
func (s *Store) Inventory(_ context.Context, scope sk.DataScope) ([]InventoryEntry, error) {
	partitions, err := InventoryPartitionKeys(scope)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]InventoryEntry, 0)
	for _, pk := range partitions {
		entries := s.inventory[pk.String()]
		keys := make([]string, 0, len(entries))
		for key := range entries {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			base := s.rows[entries[key]]
			out = append(out, InventoryEntry{InventoryPK: pk.String(), InventorySK: key, PK: base.pk, SK: base.sk})
		}
	}
	return out, nil
}

func (d Documents) Load(ctx context.Context, scope sk.DataScope, id domain.NewsletterId) (*domain.NewsletterDocument, error) {
	pk, err := DocumentPartitionKey(scope, id)
	if err != nil {
		return nil, err
	}
	d.store.mu.Lock()
	defer d.store.mu.Unlock()
	found, ok := d.store.get(pk.String(), DocumentSortKey().String())
	if !ok || found.document == nil {
		return nil, notFound("newsletter")
	}
	return fromDocumentRecord(scope, *found.document)
}

func (d Documents) LoadVersion(ctx context.Context, scope sk.DataScope, id domain.NewsletterId, number uint64) (domain.Version, error) {
	pk, err := DocumentPartitionKey(scope, id)
	if err != nil {
		return domain.Version{}, err
	}
	sortKey, err := VersionSortKey(number)
	if err != nil {
		return domain.Version{}, err
	}
	d.store.mu.Lock()
	defer d.store.mu.Unlock()
	found, ok := d.store.get(pk.String(), sortKey.String())
	if !ok || found.version == nil {
		return domain.Version{}, notFound("newsletter version")
	}
	return fromVersionRecord(scope, id, *found.version)
}

// staged is one change rendered to records before the lock is taken.
type staged struct {
	metaKey  string
	meta     documentRecord
	versions []versionRecord
}

func stage(scope sk.DataScope, doc *domain.NewsletterDocument) (staged, error) {
	meta, err := toDocumentRecord(scope, doc)
	if err != nil {
		return staged{}, err
	}
	created := doc.NewVersions()
	versions := make([]versionRecord, 0, len(created))
	for _, v := range created {
		record, err := toVersionRecord(scope, doc.Id(), v)
		if err != nil {
			return staged{}, err
		}
		versions = append(versions, record)
	}
	return staged{metaKey: rowKey(meta.PK, meta.SK), meta: meta, versions: versions}, nil
}

func (c staged) metaRow() row {
	meta := c.meta
	return row{pk: meta.PK, sk: meta.SK, kind: kindDocument, document: &meta}
}

// writes renders the transaction: the META item under its condition, then
// every new version under attribute_not_exists. It first checks that the new
// versions continue the stored history without a gap and end at the head META
// records, so a document whose head and children disagree is never written.
func (c staged) writes(storedLatest uint64, meta write) ([]write, error) {
	out := []write{meta}
	for i, v := range c.versions {
		if v.Number != storedLatest+uint64(i)+1 {
			return nil, conflict("the new versions do not continue the stored history")
		}
		record := v
		out = append(out, write{
			key: rowKey(v.PK, v.SK), row: row{pk: v.PK, sk: v.SK, kind: kindVersion, version: &record}, absent: true,
		})
	}
	if c.meta.LatestVersion != storedLatest+uint64(len(c.versions)) {
		return nil, conflict("the document's head does not match the versions written with it")
	}
	return out, nil
}

func (d Documents) Create(ctx context.Context, scope sk.DataScope, doc *domain.NewsletterDocument, events []domain.Event) error {
	change, err := stage(scope, doc)
	if err != nil {
		return err
	}
	d.store.mu.Lock()
	defer d.store.mu.Unlock()
	return d.store.commit(scope, change, 0, write{key: change.metaKey, row: change.metaRow(), absent: true}, events)
}

func (d Documents) Save(ctx context.Context, scope sk.DataScope, doc *domain.NewsletterDocument, expected uint64, events []domain.Event) error {
	change, err := stage(scope, doc)
	if err != nil {
		return err
	}
	d.store.mu.Lock()
	defer d.store.mu.Unlock()
	existing, ok := d.store.rows[change.metaKey]
	if !ok || existing.document == nil {
		return notFound("newsletter")
	}
	if expected == 0 || existing.document.Version != expected {
		return conflict("the stored newsletter moved on since it was read")
	}
	meta := write{key: change.metaKey, row: change.metaRow(), expected: expected}
	return d.store.commit(scope, change, existing.document.LatestVersion, meta, events)
}

// commit writes one document change as one single-scope transaction: META,
// every new version and every fact, or nothing. The caller holds the lock.
func (s *Store) commit(scope sk.DataScope, change staged, storedLatest uint64, meta write, events []domain.Event) error {
	writes, err := change.writes(storedLatest, meta)
	if err != nil {
		return err
	}
	facts, sequence, err := s.stageOutbox(scope, events)
	if err != nil {
		return err
	}
	if err := s.transact(append(writes, facts...)); err != nil {
		return err
	}
	s.sequence = sequence
	return nil
}

// List pages a tenant's documents through the listing index. It reads META
// items only: the index holds no version, so no version can be read here.
//
// The cursor is the last document id of the previous page, never a key, so a
// caller learns nothing about the layout from it.
func (d Documents) List(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.DocumentPage, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return application.DocumentPage{}, err
	}
	partitions, err := listPartitions(scope)
	if err != nil {
		return application.DocumentPage{}, err
	}
	var after keygrammar.SortKey
	if page.Cursor != "" {
		id, err := domain.ParseNewsletterId(page.Cursor)
		if err != nil {
			return application.DocumentPage{}, &application.Error{
				Code: application.CodeInvalidCommand, Detail: "the cursor is not one this listing issued",
			}
		}
		if after, err = ListSortKey(id); err != nil {
			return application.DocumentPage{}, err
		}
	}

	d.store.mu.Lock()
	defer d.store.mu.Unlock()
	type entry struct{ sortKey, key string }
	entries := make([]entry, 0)
	for _, pk := range partitions {
		for sortKey, key := range d.store.index[pk] {
			if sortKey > after.String() {
				entries = append(entries, entry{sortKey: sortKey, key: key})
			}
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].sortKey < entries[j].sortKey })

	out := application.DocumentPage{}
	for _, e := range entries {
		if len(out.Items) == page.Limit {
			out.NextCursor = out.Items[len(out.Items)-1].Id
			break
		}
		found := d.store.rows[e.key]
		d.store.reads[found.kind]++
		record := found.document
		if record == nil || record.TenantId != tenant {
			return application.DocumentPage{}, &KeyError{detail: "the listing index names an item that is not this tenant's document"}
		}
		out.Items = append(out.Items, application.DocumentSummary{
			Id: record.NewsletterId, Title: record.Title, State: record.State,
			LatestVersion: record.LatestVersion, VersionCount: int(record.LatestVersion),
			ApprovedBy: approvedBy(record), Version: record.Version,
		})
	}
	return out, nil
}

// listPartitions renders every bucket of a tenant's listing. With one bucket
// it is one query; the loop is what keeps a later count a constant change.
func listPartitions(scope sk.DataScope) ([]string, error) {
	buckets, err := listBuckets.Buckets()
	if err != nil {
		return nil, err
	}
	partitions := make([]string, 0, len(buckets))
	for _, bucket := range buckets {
		pk, err := ListPartitionKey(scope, bucket)
		if err != nil {
			return nil, err
		}
		partitions = append(partitions, pk.String())
	}
	return partitions, nil
}

func approvedBy(record *documentRecord) string {
	if record.Approval == nil {
		return ""
	}
	return record.Approval.ApprovedBy
}

// Put stores one body under the hash of its own bytes.
//
// It re-hashes rather than trusting the hash it was handed. A store that
// accepted a mismatched pair would let an approval bind bytes nobody ever saw.
func (b Bodies) Put(ctx context.Context, scope sk.DataScope, hash sk.ContentHash, body []byte) error {
	record, err := toBodyRecord(scope, hash, body)
	if err != nil {
		return err
	}
	if !sk.ContentHashOf(body).Equal(hash) {
		return &KeyError{detail: "a body does not hash to the address it was offered under"}
	}
	b.store.mu.Lock()
	defer b.store.mu.Unlock()
	// Writing is idempotent: the address is the content, so a second write of
	// the same bytes is the same item.
	b.store.put(rowKey(record.PK, record.SK), row{pk: record.PK, sk: record.SK, kind: kindBody, body: &record})
	return nil
}

func (b Bodies) Get(ctx context.Context, scope sk.DataScope, hash sk.ContentHash) ([]byte, error) {
	pk, err := BodyPartitionKey(scope, hash)
	if err != nil {
		return nil, err
	}
	b.store.mu.Lock()
	defer b.store.mu.Unlock()
	found, ok := b.store.get(pk.String(), BodySortKey().String())
	if !ok || found.body == nil {
		return nil, notFound("newsletter body")
	}
	if err := checkOwner(scope, found.body.TenantId); err != nil {
		return nil, err
	}
	return append([]byte{}, found.body.Body...), nil
}
