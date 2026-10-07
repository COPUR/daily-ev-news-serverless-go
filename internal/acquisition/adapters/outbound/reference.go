package outbound

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// ReferenceStore is the in-memory model of Acquisition's acquisition-reference
// table (BOM DATA-13, ADR-0003 clause 1): platform source definitions, which
// FN-API-12A platform-source-api alone writes, and their platform outbox. It
// is a separate store from the tenant table on purpose (DKB-11). A role that
// can reach every tenant partition of the tenant table still cannot reach a
// definition, because the definition is not in that table, and nothing here
// can reach a tenant item, because every method refuses a tenant scope at the
// key.
//
// The platform outbox is co-located (DKP-13): a definition's transition and one
// SK=OUTBOX#V#<020d>#<03d> row per event it produced commit in one
// platform-scope transaction, each row under attribute_not_exists. A row
// carries no inventory attribute, and a row with a message pends in the
// platform index PLATFORM#OUTBOX#<day>#<shard>, never in a cell index. No
// platform event is in the integration catalogue today (integration.go), so
// ToIntegrationEvent renders no platform message and no row pends yet.
//
// PutDefinition remains the seeding path the harnesses use to file a
// definition as it stands; it announces nothing, and it is not how a
// definition changes. CreateDefinition and SaveDefinition are.
type ReferenceStore struct {
	cell keygrammar.CellId
	// translate is ToIntegrationEvent. It is a field only so this package's
	// own tests can stand in a catalogued platform fact, which does not exist
	// yet, and prove the platform pending index end to end.
	translate translator

	mu        sync.Mutex
	items     map[string]map[string]definitionRecord          // PK, then SK
	outbox    map[string]map[string]PlatformOutboxRecord      // PK, then SK
	catalogue map[string]map[string]baseKey                   // GSI1PK, then GSI1SK
	pending   map[string]map[string]PlatformPendingIndexEntry // OPSPK, then OPSSK
}

// NewReferenceStore returns an empty reference store for one cell, which
// every platform message it renders names as its producer. It refuses the
// zero cell.
func NewReferenceStore(cell keygrammar.CellId) (*ReferenceStore, error) {
	if cell.IsZero() {
		return nil, &KeyError{detail: "the reference store names the cell it commits in; the composition root supplies it"}
	}
	return &ReferenceStore{
		cell:      cell,
		translate: ToIntegrationEvent,
		items:     map[string]map[string]definitionRecord{},
		outbox:    map[string]map[string]PlatformOutboxRecord{},
		catalogue: map[string]map[string]baseKey{},
		pending:   map[string]map[string]PlatformPendingIndexEntry{},
	}, nil
}

// Definitions satisfies PlatformSourceRepository over a ReferenceStore.
type Definitions struct{ store *ReferenceStore }

var _ application.PlatformSourceRepository = Definitions{}

// Definitions returns the platform-definition port backed by this store.
func (s *ReferenceStore) Definitions() Definitions { return Definitions{store: s} }

func (d Definitions) Load(ctx context.Context, scope sk.DataScope, id domain.PlatformSourceDefinitionId) (*domain.PlatformSourceDefinition, error) {
	return d.store.LoadDefinition(ctx, scope, id)
}

func (d Definitions) List(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.DefinitionPage, error) {
	return d.store.ListDefinitions(ctx, scope, page)
}

// putDefinitionRecord writes one META item and keeps the catalogue index in
// step. The caller holds the lock.
func (s *ReferenceStore) putDefinitionRecord(record definitionRecord) {
	if previous, ok := s.items[record.PK][record.SK]; ok {
		delete(s.catalogue[previous.GSI1PK], previous.GSI1SK)
	}
	if s.items[record.PK] == nil {
		s.items[record.PK] = map[string]definitionRecord{}
	}
	s.items[record.PK][record.SK] = record
	if s.catalogue[record.GSI1PK] == nil {
		s.catalogue[record.GSI1PK] = map[string]baseKey{}
	}
	s.catalogue[record.GSI1PK][record.GSI1SK] = baseKey{pk: record.PK, sk: record.SK}
}

// putOutbox writes one platform outbox row and keeps the platform pending
// index in step with its sparse attributes. The caller holds the lock.
func (s *ReferenceStore) putOutbox(row PlatformOutboxRecord) {
	if previous, ok := s.outbox[row.PK][row.SK]; ok && previous.Pending() {
		delete(s.pending[previous.OPSPK], previous.OPSSK)
		if len(s.pending[previous.OPSPK]) == 0 {
			delete(s.pending, previous.OPSPK)
		}
	}
	if s.outbox[row.PK] == nil {
		s.outbox[row.PK] = map[string]PlatformOutboxRecord{}
	}
	s.outbox[row.PK][row.SK] = row
	if entry, ok := ProjectPlatformPendingIndex(row); ok {
		if s.pending[entry.OPSPK] == nil {
			s.pending[entry.OPSPK] = map[string]PlatformPendingIndexEntry{}
		}
		s.pending[entry.OPSPK][entry.OPSSK] = entry
	}
}

// PutDefinition files a platform definition as it stands, announcing nothing.
// It is the harnesses' seeding path, separate from the port because defining a
// source is platform administration, which this context does not yet expose
// as a route.
func (s *ReferenceStore) PutDefinition(scope sk.DataScope, d *domain.PlatformSourceDefinition) error {
	record, err := toDefinitionRecord(scope, d)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.putDefinitionRecord(record)
	return nil
}

func definitionRef(scope sk.DataScope, d *domain.PlatformSourceDefinition) (aggregateRef, error) {
	pk, err := DefinitionPartitionKey(scope, d.Id())
	if err != nil {
		return aggregateRef{}, err
	}
	return aggregateRef{kind: outboxDefinition, id: d.Id().String(), pk: pk, version: d.Version()}, nil
}

// CreateDefinition stores a new definition and one platform outbox row per
// event in one platform-scope commit, only if none of its items exists yet.
// A tenant scope is refused at the key and writes nothing.
func (s *ReferenceStore) CreateDefinition(_ context.Context, scope sk.DataScope, fences sk.Epochs, d *domain.PlatformSourceDefinition, events []domain.Event) error {
	record, err := toDefinitionRecord(scope, d)
	if err != nil {
		return err
	}
	ref, err := definitionRef(scope, d)
	if err != nil {
		return err
	}
	rows, err := toPlatformOutboxRecords(scope, s.cell, fences, ref, 0, events, s.translate)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.items[record.PK][record.SK]; exists {
		return alreadyExists("a platform source definition with that id already exists")
	}
	if err := s.stageOutbox(rows, alreadyExists); err != nil {
		return err
	}
	s.putDefinitionRecord(record)
	for _, row := range rows {
		s.putOutbox(row)
	}
	return nil
}

// SaveDefinition stores a changed definition and its platform outbox rows in
// one platform-scope commit, only if the stored version still matches.
func (s *ReferenceStore) SaveDefinition(_ context.Context, scope sk.DataScope, fences sk.Epochs, d *domain.PlatformSourceDefinition, expected uint64, events []domain.Event) error {
	record, err := toDefinitionRecord(scope, d)
	if err != nil {
		return err
	}
	ref, err := definitionRef(scope, d)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	existing, ok := s.items[record.PK][record.SK]
	if !ok {
		return notFound("platform source definition")
	}
	if existing.Version != expected {
		return versionConflict("the stored platform source definition has moved on")
	}
	rows, err := toPlatformOutboxRecords(scope, s.cell, fences, ref, expected, events, s.translate)
	if err != nil {
		return err
	}
	if err := s.stageOutbox(rows, versionConflict); err != nil {
		return err
	}
	s.putDefinitionRecord(record)
	for _, row := range rows {
		s.putOutbox(row)
	}
	return nil
}

// stageOutbox checks every row of a platform commit is absent and the whole
// commit fits clause 7's action budget, before anything is written.
func (s *ReferenceStore) stageOutbox(rows []PlatformOutboxRecord, taken func(string) error) error {
	if n := 1 + len(rows); n > maxTransactionItems {
		return &StorageError{Code: ErrOverBudget.Code, Detail: fmt.Sprintf("a write of %d items exceeds the %d-item transaction budget", n, maxTransactionItems)}
	}
	for _, row := range rows {
		if _, exists := s.outbox[row.PK][row.SK]; exists {
			return taken("an outbox row of that definition version is already stored")
		}
	}
	return nil
}

// LoadDefinition satisfies PlatformSourceRepository. A tenant scope is refused
// at the key and reads nothing.
func (s *ReferenceStore) LoadDefinition(ctx context.Context, scope sk.DataScope, id domain.PlatformSourceDefinitionId) (*domain.PlatformSourceDefinition, error) {
	pk, err := DefinitionPartitionKey(scope, id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.items[pk.String()][keygrammar.Meta().String()]
	if !ok {
		return nil, notFound("platform source definition")
	}
	return fromDefinitionRecord(scope, record)
}

// ListDefinitions satisfies PlatformSourceRepository. The platform catalogue
// is a named listing answered by its own platform-leading index,
// PLATFORM#SOURCE_CATALOGUE#<bucket>, read for every fixed bucket of the
// scheme and ordered by definition id. A tenant scope is refused at the index
// key and reads nothing. The cursor is the id of the last definition
// returned, never a key.
func (s *ReferenceStore) ListDefinitions(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.DefinitionPage, error) {
	buckets, err := bucketScheme.Buckets()
	if err != nil {
		return application.DefinitionPage{}, err
	}
	partitions := make([]string, 0, len(buckets))
	for _, bucket := range buckets {
		gsiPK, err := CataloguePartitionKey(scope, bucket)
		if err != nil {
			return application.DefinitionPage{}, err
		}
		partitions = append(partitions, gsiPK.String())
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	var found []definitionRecord
	for _, gsiPK := range partitions {
		for _, ref := range s.catalogue[gsiPK] {
			record, ok := s.items[ref.pk][ref.sk]
			if ok && record.DefinitionId > page.Cursor {
				found = append(found, record)
			}
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].DefinitionId < found[j].DefinitionId })

	out := application.DefinitionPage{}
	for _, record := range found {
		if len(out.Items) == page.Limit {
			out.NextCursor = out.Items[len(out.Items)-1].Id
			break
		}
		d, err := fromDefinitionRecord(scope, record)
		if err != nil {
			return application.DefinitionPage{}, err
		}
		out.Items = append(out.Items, application.DefinitionSummary{
			Id: d.Id().String(), Key: d.Key().String(), Method: d.Method().String(), Endpoint: d.Endpoint().String(),
			SourceType: d.SourceType().String(), Language: d.Language().String(), Enabled: d.Enabled(), Version: d.Version(),
		})
	}
	return out, nil
}

// --- the platform relay contract ---------------------------------------------

// PendingPlatformOutbox reads one page of the platform pending outbox index,
// PLATFORM#OUTBOX#<day>#<shard>, in due order. It is the platform
// counterpart of Store.PendingOutbox and takes the platform scope explicitly:
// a tenant scope is refused at the index key and reads nothing. The page is
// routing; the relay reloads each row with LoadPending before it sends.
func (s *ReferenceStore) PendingPlatformOutbox(_ context.Context, scope sk.DataScope, req PendingPageRequest) (PlatformPendingPage, error) {
	pk, err := PlatformPendingOutboxPartitionKey(scope, req.Bucket, req.Shard)
	if err != nil {
		return PlatformPendingPage{}, err
	}
	if req.After != "" {
		if _, err := keygrammar.ParsePlatformOutboxSortKey(req.After); err != nil {
			return PlatformPendingPage{}, fmt.Errorf("%w: the page cursor is not one this index issued", application.ErrInvalidCommand)
		}
	}
	limit := pendingLimit(req.Limit)

	s.mu.Lock()
	entries := make([]PlatformPendingIndexEntry, 0, 8)
	for key, entry := range s.pending[pk.String()] {
		if key > req.After {
			entries = append(entries, entry)
		}
	}
	s.mu.Unlock()
	sort.Slice(entries, func(i, j int) bool { return entries[i].OPSSK < entries[j].OPSSK })

	page := PlatformPendingPage{}
	for i, entry := range entries {
		if i == limit {
			page.NextCursor = entries[i-1].OPSSK
			break
		}
		fact, err := toPlatformPendingFact(entry)
		if err != nil {
			return PlatformPendingPage{}, err
		}
		page.Facts = append(page.Facts, fact)
	}
	return page, nil
}

// platformOutboxAddress renders one platform row's keys. A tenant key is
// refused: the reference table holds no tenant row.
func platformOutboxAddress(scope sk.DataScope, key OutboxKey) (string, string, error) {
	if err := scope.Validate(); err != nil {
		return "", "", ErrUnscoped
	}
	if !key.IsZero() && !key.IsPlatform() {
		return "", "", &KeyError{detail: "the reference table holds no tenant outbox row"}
	}
	return key.address(scope)
}

// LoadPending strongly reads one platform outbox row under the platform scope
// and returns its message exactly as the commit rendered it, or
// ErrNotPending for a row that no longer waits.
func (s *ReferenceStore) LoadPending(_ context.Context, scope sk.DataScope, key OutboxKey) (OutboxMessage, error) {
	pk, sortKey, err := platformOutboxAddress(scope, key)
	if err != nil {
		return OutboxMessage{}, err
	}
	s.mu.Lock()
	row, ok := s.outbox[pk][sortKey]
	s.mu.Unlock()
	if !ok {
		return OutboxMessage{}, notFound("outbox row")
	}
	return checkPlatformPendingRow(key, row)
}

// MarkDispatched removes one platform row's pending attributes, conditional
// on the row still being pending; a row that is not is ErrNotPending, a
// conflict and never a reason to send again.
func (s *ReferenceStore) MarkDispatched(_ context.Context, scope sk.DataScope, key OutboxKey) error {
	pk, sortKey, err := platformOutboxAddress(scope, key)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.outbox[pk][sortKey]
	if !ok {
		return notFound("outbox row")
	}
	if !row.Pending() {
		return ErrNotPending
	}
	row.OPSPK, row.OPSSK, row.NextAttemptAt = "", "", ""
	s.putOutbox(row)
	return nil
}

// DefinitionOutbox reads the outbox rows of one definition, in version and
// ordinal order. It is not a port; a tenant scope is refused at the key.
func (s *ReferenceStore) DefinitionOutbox(_ context.Context, scope sk.DataScope, id domain.PlatformSourceDefinitionId) ([]PlatformOutboxRecord, error) {
	pk, err := DefinitionPartitionKey(scope, id)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rows := make([]PlatformOutboxRecord, 0, len(s.outbox[pk.String()]))
	for _, row := range s.outbox[pk.String()] {
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].SK < rows[j].SK })
	return rows, nil
}

// PendingIndexRows returns every platform pending index entry key,
// "OPSPK | OPSSK".
func (s *ReferenceStore) PendingIndexRows() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, entries := range s.pending {
		for _, entry := range entries {
			out = append(out, entry.OPSPK+" | "+entry.OPSSK)
		}
	}
	sort.Strings(out)
	return out
}

// Rows exposes the stored keys, definitions and outbox rows alike, so a test
// can assert the layout directly.
func (s *ReferenceStore) Rows() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for pk, items := range s.items {
		for sortKey := range items {
			out = append(out, pk+" | "+sortKey)
		}
	}
	for pk, rows := range s.outbox {
		for sortKey := range rows {
			out = append(out, pk+" | "+sortKey)
		}
	}
	sort.Strings(out)
	return out
}
