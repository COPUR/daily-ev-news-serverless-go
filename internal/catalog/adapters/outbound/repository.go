package outbound

import (
	"context"
	"reflect"
	"sort"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Every write below is one in-memory transaction under the store's lock:
// every condition is checked and every item and fact is rendered before
// anything is stored, so a refused write leaves nothing behind. On DynamoDB
// the same writes are one TransactWriteItems within one tenant (ADR-0003
// clause 7) with two exceptions a durable adapter owns and this model does
// not settle (WP-2.1): a chunk of up to 1000 products exceeds the 50-action
// transaction budget, so its product items are written idempotently before
// the META transition that makes them part of the import, which is safe
// because nothing reads an import's products until it is activated; and the
// child items already stored are not rewritten, only conditioned on.

// checkChildren refuses a write that would change a child item already stored.
// A chunk is accounted for once, a product belongs to the import that stated
// it, and an activation is history (ADR-0028 decisions 3, 5 and 7): none is
// ever rewritten. The caller holds the lock.
func (s *Store) checkChildren(items []Item) error {
	for _, it := range items {
		if old, ok := s.table.get(it.PK, it.SK); ok && !reflect.DeepEqual(old, it) {
			return errStoredShape
		}
	}
	return nil
}

// --- imports -------------------------------------------------------------------

func (i Imports) Load(ctx context.Context, scope sk.DataScope, id domain.ImportId) (*domain.CatalogImport, error) {
	pk, err := ImportPartitionKey(scope, id)
	if err != nil {
		return nil, err
	}
	i.store.mu.Lock()
	defer i.store.mu.Unlock()
	items := i.store.table.query(pk.String())
	if len(items) == 0 {
		return nil, notFound("import with that id")
	}
	return fromImportItems(scope, items)
}

// LoadBySource answers the idempotency question from the uniqueness claim
// rather than by scanning imports: a scan would be a different answer under
// concurrency.
func (i Imports) LoadBySource(ctx context.Context, scope sk.DataScope, hash sk.ContentHash) (*domain.CatalogImport, error) {
	pk, err := SourcePartitionKey(scope, hash)
	if err != nil {
		return nil, err
	}
	i.store.mu.Lock()
	found, ok := i.store.table.get(pk.String(), keygrammar.Meta().String())
	i.store.mu.Unlock()
	if !ok || found.Source == nil {
		return nil, notFound("import for that source file")
	}
	id, err := domain.ParseImportId(found.Source.ImportId)
	if err != nil {
		return nil, err
	}
	return i.Load(ctx, scope, id)
}

// Create writes the import, its uniqueness claim and its facts in one write.
// The claim is what a second offer of the same file collides on.
func (i Imports) Create(ctx context.Context, scope sk.DataScope, imp *domain.CatalogImport, events []domain.Event) error {
	items, err := ToImportItems(scope, imp)
	if err != nil {
		return err
	}
	source, err := ToSourceItem(scope, imp)
	if err != nil {
		return err
	}

	i.store.mu.Lock()
	defer i.store.mu.Unlock()
	if _, exists := i.store.table.get(items[0].PK, items[0].SK); exists {
		return &application.Error{Code: application.CodeAlreadyExists, Detail: "an import with that id already exists in this scope"}
	}
	if _, exists := i.store.table.get(source.PK, source.SK); exists {
		return &application.Error{Code: application.CodeAlreadyExists, Detail: "that source file has already been offered in this scope"}
	}
	if err := i.store.checkChildren(items[1:]); err != nil {
		return err
	}
	rows, err := i.store.stageOutbox(scope, events)
	if err != nil {
		return err
	}
	for _, it := range items {
		i.store.table.put(it)
	}
	i.store.table.put(source)
	i.store.applyOutbox(rows)
	return nil
}

func (i Imports) Save(ctx context.Context, scope sk.DataScope, imp *domain.CatalogImport, expected uint64, events []domain.Event) error {
	items, err := ToImportItems(scope, imp)
	if err != nil {
		return err
	}
	i.store.mu.Lock()
	defer i.store.mu.Unlock()
	existing, ok := i.store.table.get(items[0].PK, items[0].SK)
	if !ok || existing.Import == nil {
		return notFound("import with that id")
	}
	if existing.Import.Version != expected {
		return conflict("import")
	}
	if err := i.store.checkChildren(items[1:]); err != nil {
		return err
	}
	rows, err := i.store.stageOutbox(scope, events)
	if err != nil {
		return err
	}
	for _, it := range items {
		i.store.table.put(it)
	}
	i.store.applyOutbox(rows)
	return nil
}

// List reads the tenant's import listing index, every bucket of it, merged in
// index order. It reads META items only, which is all the summary needs.
func (i Imports) List(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.ImportPage, error) {
	catalogPK, err := CatalogPartitionKey(scope)
	if err != nil {
		return application.ImportPage{}, err
	}
	buckets, err := bucketScheme.Buckets()
	if err != nil {
		return application.ImportPage{}, err
	}
	partitions := make([]string, 0, len(buckets))
	for _, bucket := range buckets {
		listPK, err := ImportListPartition(scope, bucket)
		if err != nil {
			return application.ImportPage{}, err
		}
		partitions = append(partitions, listPK.String())
	}

	i.store.mu.Lock()
	defer i.store.mu.Unlock()
	active := ""
	if c, ok := i.store.table.get(catalogPK.String(), keygrammar.Meta().String()); ok && c.Catalog != nil {
		active = c.Catalog.Active
	}
	type entry struct {
		key    string
		record *ImportRecord
	}
	var entries []entry
	for _, listPK := range partitions {
		keys, items := i.store.table.indexed(i.store.table.list, listPK)
		for n, it := range items {
			if it.Import != nil && keys[n] > page.Cursor {
				entries = append(entries, entry{key: keys[n], record: it.Import})
			}
		}
	}
	sort.Slice(entries, func(a, b int) bool { return entries[a].key < entries[b].key })

	out := application.ImportPage{}
	for n, e := range entries {
		if len(out.Items) == page.Limit {
			out.NextCursor = entries[n-1].key
			break
		}
		record := e.record
		out.Items = append(out.Items, application.ImportSummary{
			ImportId: record.ImportId, Vendor: record.Vendor, State: record.State,
			ChunkCount: record.ChunkCount, ChunksRead: record.ChunksRead, ProductCount: record.ProductCount,
			Reason: record.Reason, Version: record.Version, Live: record.ImportId == active && active != "",
		})
	}
	return out, nil
}

// --- catalogue -----------------------------------------------------------------

func (c Catalogs) Load(ctx context.Context, scope sk.DataScope) (*domain.Catalog, error) {
	pk, err := CatalogPartitionKey(scope)
	if err != nil {
		return nil, err
	}
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	items := c.store.table.query(pk.String())
	if len(items) == 0 {
		return nil, notFound("catalogue")
	}
	return fromCatalogItems(scope, items)
}

// SaveWithImport writes the catalogue and the import it activated together.
//
// Both expected versions are checked before either item moves, so a concurrent
// change to either side is a conflict rather than a half-applied activation.
// Activation changes only the import's META, so only META is written for it.
func (c Catalogs) SaveWithImport(ctx context.Context, scope sk.DataScope, catalog *domain.Catalog, expectedCatalog uint64,
	imp *domain.CatalogImport, expectedImport uint64, events []domain.Event) error {
	catalogItems, err := ToCatalogItems(scope, catalog)
	if err != nil {
		return err
	}
	importMeta, err := toImportMeta(scope, imp)
	if err != nil {
		return err
	}

	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	if err := c.store.checkCatalogVersion(catalogItems[0], expectedCatalog); err != nil {
		return err
	}
	existingImport, ok := c.store.table.get(importMeta.PK, importMeta.SK)
	if !ok || existingImport.Import == nil {
		return notFound("import with that id")
	}
	if existingImport.Import.Version != expectedImport {
		return conflict("import")
	}
	if err := c.store.checkChildren(catalogItems[1:]); err != nil {
		return err
	}
	rows, err := c.store.stageOutbox(scope, events)
	if err != nil {
		return err
	}
	for _, it := range catalogItems {
		c.store.table.put(it)
	}
	c.store.table.put(importMeta)
	c.store.applyOutbox(rows)
	return nil
}

func (c Catalogs) Save(ctx context.Context, scope sk.DataScope, catalog *domain.Catalog, expected uint64, events []domain.Event) error {
	items, err := ToCatalogItems(scope, catalog)
	if err != nil {
		return err
	}
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	if err := c.store.checkCatalogVersion(items[0], expected); err != nil {
		return err
	}
	if err := c.store.checkChildren(items[1:]); err != nil {
		return err
	}
	rows, err := c.store.stageOutbox(scope, events)
	if err != nil {
		return err
	}
	for _, it := range items {
		c.store.table.put(it)
	}
	c.store.applyOutbox(rows)
	return nil
}

// checkCatalogVersion treats an absent catalogue as version one, because a
// tenant has exactly one catalogue and the first write creates it. The caller
// holds the lock.
func (s *Store) checkCatalogVersion(meta Item, expected uint64) error {
	existing, ok := s.table.get(meta.PK, meta.SK)
	if !ok || existing.Catalog == nil {
		if expected != 1 {
			return conflict("catalogue")
		}
		return nil
	}
	if existing.Catalog.Version != expected {
		return conflict("catalogue")
	}
	return nil
}

// --- products ------------------------------------------------------------------

// Product is one GetItem in the active import's partition.
func (p Products) Product(ctx context.Context, scope sk.DataScope, active domain.ImportId, id domain.ProductId) (domain.CatalogProduct, error) {
	pk, err := ImportPartitionKey(scope, active)
	if err != nil {
		return domain.CatalogProduct{}, err
	}
	productSK, err := ProductSortKey(id)
	if err != nil {
		return domain.CatalogProduct{}, err
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	found, ok := p.store.table.get(pk.String(), productSK.String())
	if !ok || found.Product == nil {
		return domain.CatalogProduct{}, notFound("product with that id in the live catalogue")
	}
	return fromProductRecord(*found.Product)
}

// Products is one query of the active import's partition, reading its
// product items in product order. A newer version lives in another partition,
// so this never sees it.
func (p Products) Products(ctx context.Context, scope sk.DataScope, active domain.ImportId, page application.PageRequest) (application.ProductPage, error) {
	pk, err := ImportPartitionKey(scope, active)
	if err != nil {
		return application.ProductPage{}, err
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	var rows []Item
	for _, it := range p.store.table.query(pk.String()) {
		if it.Product != nil && it.SK > page.Cursor {
			rows = append(rows, it)
		}
	}

	out := application.ProductPage{}
	for n, it := range rows {
		if len(out.Items) == page.Limit {
			out.NextCursor = rows[n-1].SK
			break
		}
		record := it.Product
		out.Items = append(out.Items, application.ProductSummary{
			ProductId: record.ProductId, Sku: record.Sku, Name: record.Name,
			Vendor: record.Vendor, Category: record.Category, Warehouse: record.Warehouse,
			UnitCount: record.UnitCount, StatedBy: record.ImportId,
		})
	}
	return out, nil
}
