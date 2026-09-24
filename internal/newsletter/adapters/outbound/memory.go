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
// inventory attribute enters (META, versions, outbox rows and bodies). The
// pending outbox index is a third: worker-only, keyed by cell, entered by an
// outbox row only while it carries a message a relay has not dispatched.
// It also counts the items each kind of read touches, so a test can prove that
// a listing reads no version and that a command reads only what it needs, and
// it records every item a read returned (Reads), so a test can prove which
// partitions a relay touched.
//
// The store is composed with the cell it commits in, which every rendered
// message names as its producer and which keys the pending index. It comes
// from the composition root, never from a request.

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
// strings for a row that carries none.
func (r row) inventoryKeys() (string, string) {
	switch {
	case r.document != nil:
		return r.document.InvPK, r.document.InvSK
	case r.version != nil:
		return r.version.InvPK, r.version.InvSK
	case r.body != nil:
		return r.body.InvPK, r.body.InvSK
	case r.outbox != nil:
		return r.outbox.InvPK, r.outbox.InvSK
	default:
		return "", ""
	}
}

// rowKey joins a partition and a sort key with a byte neither can contain.
func rowKey(pk, sk string) string { return pk + string(rune(0)) + sk }

// Store is an in-memory implementation of both Newsletter ports.
type Store struct {
	cell keygrammar.CellId

	mu   sync.Mutex
	rows map[string]row
	// index is the listing GSI: GSI1PK, then GSI1SK, to the base item key.
	index map[string]map[string]string
	// inventory is the clause 9 inventory index: INVPK, then INVSK, to the
	// base item key. It is sparse, as the listing index is.
	inventory map[string]map[string]string
	// pending is the pending outbox index: OPSPK, then OPSSK, to the entry
	// the row projects. It is sparse too.
	pending map[string]map[string]PendingIndexEntry
	reads   map[string]int
	log     []ItemRead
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
		s.record(false, found.kind, pk, sortKey)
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

// put writes one item and keeps the sparse indexes in step with it: the
// entries of the item it replaces are removed, and the new item enters the
// inventory index only if it carries the attribute, and the pending outbox
// index only if it is an outbox row that still pends. The caller holds the
// lock.
func (s *Store) put(key string, r row) {
	if old, ok := s.rows[key]; ok {
		if invPK, invSK := old.inventoryKeys(); invPK != "" {
			delete(s.inventory[invPK], invSK)
			if len(s.inventory[invPK]) == 0 {
				delete(s.inventory, invPK)
			}
		}
		if old.outbox != nil && old.outbox.Pending() {
			delete(s.pending[old.outbox.OpsPK], old.outbox.OpsSK)
			if len(s.pending[old.outbox.OpsPK]) == 0 {
				delete(s.pending, old.outbox.OpsPK)
			}
		}
	}
	s.rows[key] = r
	s.indexPending(r)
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
// Outbox rows are in it: they are tenant-owned base items of the document
// partition like META and the versions (DKP-15).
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

func (d Documents) Create(ctx context.Context, scope sk.DataScope, fences sk.Epochs, doc *domain.NewsletterDocument, events []domain.Event) error {
	change, err := stage(scope, doc)
	if err != nil {
		return err
	}
	d.store.mu.Lock()
	defer d.store.mu.Unlock()
	return d.store.commit(scope, fences, doc, change, 0, 0, write{key: change.metaKey, row: change.metaRow(), absent: true}, events)
}

func (d Documents) Save(ctx context.Context, scope sk.DataScope, fences sk.Epochs, doc *domain.NewsletterDocument, expected uint64, events []domain.Event) error {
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
	return d.store.commit(scope, fences, doc, change, existing.document.LatestVersion, expected, meta, events)
}

// commit writes one document change as one single-scope transaction: META,
// every new version and one outbox row per fact, or nothing. Every row is
// rendered, and held to its budgets, before any condition is checked, and
// every condition is checked before any item is written, so a refused commit
// leaves no partial outbox. Each outbox row is written under
// attribute_not_exists: a second commit of one aggregate version loses the
// condition of its own rows, whatever META says. The caller holds the lock.
//
// The rows are rendered once a Save has seen that the stored version is the
// expected one, so a stale caller hears a version conflict rather than a
// complaint about its events.
func (s *Store) commit(scope sk.DataScope, fences sk.Epochs, doc *domain.NewsletterDocument, change staged, storedLatest, expected uint64, meta write, events []domain.Event) error {
	writes, err := change.writes(storedLatest, meta)
	if err != nil {
		return err
	}
	rows, err := ToOutboxRecords(scope, s.cell, fences, doc, expected, events)
	if err != nil {
		return err
	}
	for i := range rows {
		rec := rows[i]
		writes = append(writes, write{
			key: rowKey(rec.PK, rec.SK), row: row{pk: rec.PK, sk: rec.SK, kind: kindOutbox, outbox: &rec}, absent: true,
		})
	}
	return s.transact(writes)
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
	type entry struct{ pk, sortKey, key string }
	entries := make([]entry, 0)
	for _, pk := range partitions {
		for sortKey, key := range d.store.index[pk] {
			if sortKey > after.String() {
				entries = append(entries, entry{pk: pk, sortKey: sortKey, key: key})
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
		d.store.record(true, found.kind, e.pk, e.sortKey)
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

// NewStore returns an empty store for one cell. It refuses the zero cell: a
// fact the store renders names the cell that committed it, and this store
// cannot infer one.
func NewStore(cell keygrammar.CellId) (*Store, error) {
	if cell.IsZero() {
		return nil, &KeyError{detail: "the newsletter store names the cell it commits in, and the composition root supplies it"}
	}
	return &Store{
		cell: cell,
		rows: map[string]row{}, index: map[string]map[string]string{},
		inventory: map[string]map[string]string{}, pending: map[string]map[string]PendingIndexEntry{},
		reads: map[string]int{},
	}, nil
}

// Cell is the cell the store commits in.
func (s *Store) Cell() keygrammar.CellId { return s.cell }

// ItemRead is one item a read returned: from the base table, or from an index
// when Index is set (the listing index, whose keys lead with TENANT#, or the
// pending outbox index, whose keys lead with CELL#).
type ItemRead struct {
	Index bool
	PK    string
	SK    string
}

func (r ItemRead) String() string {
	where := "table"
	if r.Index {
		where = "index"
	}
	return where + " " + r.PK + " | " + r.SK
}

// Reads returns every item returned by a read since the store was made or
// ResetReads was called, in order.
func (s *Store) Reads() []ItemRead {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]ItemRead(nil), s.log...)
}

// ResetReads forgets the recorded reads and the per-kind counts.
func (s *Store) ResetReads() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.log = nil
	s.reads = map[string]int{}
}

// record notes one item a read returned. The caller holds the lock.
func (s *Store) record(index bool, kind, pk, sortKey string) {
	s.reads[kind]++
	s.log = append(s.log, ItemRead{Index: index, PK: pk, SK: sortKey})
}

// indexPending files a pending outbox row in the sparse pending outbox index.
// Any other row is not in it. The caller holds the lock.
func (s *Store) indexPending(r row) {
	if r.outbox == nil {
		return
	}
	entry, ok := ProjectPendingIndex(*r.outbox)
	if !ok {
		return
	}
	if s.pending[entry.OpsPK] == nil {
		s.pending[entry.OpsPK] = map[string]PendingIndexEntry{}
	}
	s.pending[entry.OpsPK][entry.OpsSK] = entry
}

// PendingOutbox reads one page of the worker-only pending outbox index: the
// cell of this store, one time bucket, one fixed shard, in due order. It is
// what the relay reads (FN-EVT-01/FN-EVT-02 when they exist), never a
// tenant-facing adapter, and it is not an application port.
//
// Every entry carries its tenant, and entries of every tenant placed in the
// cell share the partition: the index is routing. The page returns routing
// only, never a message: the relay reloads each row under the tenant the entry
// names (LoadPending) and sends nothing a reload does not confirm. The cursor
// is the sort key of the last entry returned, and the next page starts
// strictly after it.
func (s *Store) PendingOutbox(_ context.Context, req PendingPageRequest) (PendingPage, error) {
	pk, err := PendingOutboxPartitionKey(s.cell, req.Bucket, req.Shard)
	if err != nil {
		return PendingPage{}, err
	}
	if req.After != "" {
		if _, err := keygrammar.ParseCellOutboxSortKey(req.After); err != nil {
			return PendingPage{}, &application.Error{Code: application.CodeInvalidCommand, Detail: "the page cursor is not one this index issued"}
		}
	}
	limit := pendingLimit(req.Limit)

	s.mu.Lock()
	defer s.mu.Unlock()
	entries := make([]PendingIndexEntry, 0, 8)
	for key, entry := range s.pending[pk.String()] {
		if key > req.After {
			entries = append(entries, entry)
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].OpsSK < entries[j].OpsSK })

	page := PendingPage{}
	for i, entry := range entries {
		if i == limit {
			page.NextCursor = entries[i-1].OpsSK
			break
		}
		s.record(true, kindOutbox, entry.OpsPK, entry.OpsSK)
		fact, err := toPendingFact(entry)
		if err != nil {
			return PendingPage{}, err
		}
		page.Facts = append(page.Facts, fact)
	}
	return page, nil
}

// LoadPending strongly reads one outbox row under the scope a pending entry
// named and returns its message, exactly as the commit rendered it. It is the
// scope revalidation of the relay: a row another tenant owns is not found
// here, a row whose stored identity or message disagrees with its key is
// refused, and a row that is no longer pending is ErrNotPending, so a relay
// that lost a race sends nothing.
func (s *Store) LoadPending(_ context.Context, scope sk.DataScope, key OutboxKey) (OutboxMessage, error) {
	pk, sortKey, err := outboxAddress(scope, key)
	if err != nil {
		return OutboxMessage{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	found, ok := s.get(pk, sortKey)
	if !ok || found.outbox == nil {
		return OutboxMessage{}, notFound("outbox row")
	}
	return checkPendingRow(scope, key, *found.outbox)
}

// MarkDispatched removes the pending attributes of one row, conditional on
// the row still being pending: the model of an UpdateItem that REMOVEs opspk,
// opssk and nextAttemptAt under attribute_exists(opspk). A row that is not
// pending is ErrNotPending: another relay dispatched it, or it never carried a
// message. That is a conflict to record, never a reason to send again.
//
// Delivery stays at least once. A relay that sent a message and then failed
// here will find the row again and send it again, and the inbox claim of the
// consumer is what makes that harmless.
func (s *Store) MarkDispatched(_ context.Context, scope sk.DataScope, key OutboxKey) error {
	pk, sortKey, err := outboxAddress(scope, key)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	stored, ok := s.rows[rowKey(pk, sortKey)]
	if !ok || stored.outbox == nil {
		return notFound("outbox row")
	}
	if err := checkOwner(scope, stored.outbox.TenantId); err != nil {
		return err
	}
	if !stored.outbox.Pending() {
		return ErrNotPending
	}
	dispatched := *stored.outbox
	dispatched.OpsPK, dispatched.OpsSK, dispatched.NextAttemptAt = "", "", nil
	s.put(rowKey(pk, sortKey), row{pk: pk, sk: sortKey, kind: kindOutbox, outbox: &dispatched})
	return nil
}

// OutboxOf reads the outbox rows of one document in one scope, in version and
// ordinal order: a Query of the document partition for SK beginning OUTBOX#.
// It is not a port. It lets a test or an operator read what a commit recorded,
// and another tenant's document with the same id is not in it.
func (s *Store) OutboxOf(_ context.Context, scope sk.DataScope, id domain.NewsletterId) ([]OutboxRecord, error) {
	pk, err := DocumentPartitionKey(scope, id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	found := make([]row, 0, 8)
	for _, r := range s.rows {
		if r.outbox != nil && r.pk == pk.String() {
			found = append(found, r)
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].sk < found[j].sk })
	out := make([]OutboxRecord, 0, len(found))
	for _, r := range found {
		s.record(false, r.kind, r.pk, r.sk)
		out = append(out, *r.outbox)
	}
	return out, nil
}

// PendingIndexRows returns every pending outbox index entry key,
// OPSPK | OPSSK, in order.
func (s *Store) PendingIndexRows() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.pending))
	for _, entries := range s.pending {
		for _, entry := range entries {
			out = append(out, entry.OpsPK+" | "+entry.OpsSK)
		}
	}
	sort.Strings(out)
	return out
}
