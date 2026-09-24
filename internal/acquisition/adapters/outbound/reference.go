package outbound

import (
	"context"
	"sort"
	"sync"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// ReferenceStore is the in-memory model of Acquisition's acquisition-reference
// table (BOM DATA-13, ADR-0003 clause 1): platform source definitions, which
// FN-API-12A platform-source-api alone writes. It is a separate store from the
// tenant table on purpose (DKB-11). A role that can reach every tenant
// partition of the tenant table still cannot reach a definition, because the
// definition is not in that table, and nothing here can reach a tenant item,
// because every method refuses a tenant scope at the key.
//
// It holds no outbox yet. The platform outbox keeps its legacy key
// (outbox.go) and moves with DKP-13.
type ReferenceStore struct {
	mu        sync.Mutex
	items     map[string]map[string]definitionRecord // PK, then SK
	catalogue map[string]map[string]baseKey          // GSI1PK, then GSI1SK
}

// NewReferenceStore returns an empty reference store.
func NewReferenceStore() *ReferenceStore {
	return &ReferenceStore{
		items:     map[string]map[string]definitionRecord{},
		catalogue: map[string]map[string]baseKey{},
	}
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

// PutDefinition stores a platform definition. It is separate from the port
// because defining one is platform administration, which this context does
// not yet expose as a route.
func (s *ReferenceStore) PutDefinition(scope sk.DataScope, d *domain.PlatformSourceDefinition) error {
	record, err := toDefinitionRecord(scope, d)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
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
			SourceType: d.SourceType().String(), Enabled: d.Enabled(), Version: d.Version(),
		})
	}
	return out, nil
}

// Rows exposes the stored keys so a test can assert the layout directly.
func (s *ReferenceStore) Rows() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for pk, items := range s.items {
		for sortKey := range items {
			out = append(out, pk+" | "+sortKey)
		}
	}
	sort.Strings(out)
	return out
}
