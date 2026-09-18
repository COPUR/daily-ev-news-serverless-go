package outbound

import (
	"context"
	"sort"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// --- mapping -------------------------------------------------------------------

func toProductRecord(p domain.CatalogProduct) productRecord {
	return productRecord{
		ProductId: p.Id().String(), Sku: p.Sku().String(), Name: p.Name().String(),
		Vendor: p.Vendor().String(), Category: p.Category().String(), Warehouse: p.Warehouse().String(),
		UnitCount: p.UnitCount(), ImportId: p.ImportId().String(), Chunk: p.Chunk(),
	}
}

func fromProductRecord(r productRecord) (domain.CatalogProduct, error) {
	sku, err := domain.ParseSku(r.Sku)
	if err != nil {
		return domain.CatalogProduct{}, err
	}
	name, err := domain.ParseName(r.Name)
	if err != nil {
		return domain.CatalogProduct{}, err
	}
	vendor, err := domain.ParseReference(r.Vendor)
	if err != nil {
		return domain.CatalogProduct{}, err
	}
	var category, warehouse domain.Reference
	if r.Category != "" {
		if category, err = domain.ParseReference(r.Category); err != nil {
			return domain.CatalogProduct{}, err
		}
	}
	if r.Warehouse != "" {
		if warehouse, err = domain.ParseReference(r.Warehouse); err != nil {
			return domain.CatalogProduct{}, err
		}
	}
	importId, err := domain.ParseImportId(r.ImportId)
	if err != nil {
		return domain.CatalogProduct{}, err
	}
	return domain.NewProduct(sku, name, vendor, category, warehouse, r.UnitCount, importId, r.Chunk)
}

func toImportRecord(scope sk.DataScope, imp *domain.CatalogImport) (importRecord, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return importRecord{}, err
	}
	chunks := make([]chunkRecord, 0, len(imp.Chunks()))
	for _, c := range imp.Chunks() {
		products := make([]productRecord, 0, c.ProductCount())
		for _, p := range c.Products() {
			products = append(products, toProductRecord(p))
		}
		chunks = append(chunks, chunkRecord{
			Number: c.Number(), Digest: c.Digest().String(), Products: products,
			Validated: c.Validated(), Problem: c.Problem(),
		})
	}
	return importRecord{
		SchemaVersion: schemaVersion, TenantId: tenant, ImportId: imp.Id().String(),
		SourceHash: imp.SourceHash().String(), Vendor: imp.Vendor().String(), State: imp.State().String(),
		ChunkCount: imp.ChunkCount(), Chunks: chunks, Reason: imp.Reason(),
		Supersedes: imp.Supersedes().String(), RequestedBy: imp.RequestedBy(), Version: imp.Version(),
		RequestedAt: imp.RequestedAt(), UpdatedAt: imp.UpdatedAt(),
	}, nil
}

func fromImportRecord(scope sk.DataScope, r importRecord) (*domain.CatalogImport, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return nil, err
	}
	if r.TenantId != tenant {
		return nil, &KeyError{detail: "a stored import names a different tenant than the scope it was read under"}
	}
	id, err := domain.ParseImportId(r.ImportId)
	if err != nil {
		return nil, err
	}
	hash, err := sk.ParseContentHash(r.SourceHash)
	if err != nil {
		return nil, err
	}
	vendor, err := domain.ParseReference(r.Vendor)
	if err != nil {
		return nil, err
	}
	state, err := domain.ParseImportState(r.State)
	if err != nil {
		return nil, err
	}
	var supersedes domain.ImportId
	if r.Supersedes != "" {
		if supersedes, err = domain.ParseImportId(r.Supersedes); err != nil {
			return nil, err
		}
	}
	chunks := make([]domain.Chunk, 0, len(r.Chunks))
	for _, c := range r.Chunks {
		products := make([]domain.CatalogProduct, 0, len(c.Products))
		for _, p := range c.Products {
			product, err := fromProductRecord(p)
			if err != nil {
				return nil, err
			}
			products = append(products, product)
		}
		var digest sk.ContentHash
		if c.Digest != "" {
			if digest, err = sk.ParseContentHash(c.Digest); err != nil {
				return nil, err
			}
		}
		chunks = append(chunks, domain.RehydrateChunk(c.Number, products, digest, c.Validated, c.Problem))
	}
	return domain.RehydrateImport(scope, id, hash, vendor, state, r.ChunkCount, chunks,
		r.Reason, supersedes, r.RequestedBy, r.Version, r.RequestedAt, r.UpdatedAt)
}

func toCatalogRecord(scope sk.DataScope, c *domain.Catalog) (catalogRecord, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return catalogRecord{}, err
	}
	history := make([]activationRecord, 0, len(c.History()))
	for _, a := range c.History() {
		history = append(history, activationRecord{
			ImportId: a.ImportId().String(), ActivatedBy: a.ActivatedBy(), At: a.At(), Rollback: a.WasRollback(),
		})
	}
	return catalogRecord{
		SchemaVersion: schemaVersion, TenantId: tenant, Active: c.Active().String(),
		History: history, Version: c.Version(), CreatedAt: c.CreatedAt(), UpdatedAt: c.UpdatedAt(),
	}, nil
}

func fromCatalogRecord(scope sk.DataScope, r catalogRecord) (*domain.Catalog, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return nil, err
	}
	if r.TenantId != tenant {
		return nil, &KeyError{detail: "a stored catalogue names a different tenant than the scope it was read under"}
	}
	var active domain.ImportId
	if r.Active != "" {
		if active, err = domain.ParseImportId(r.Active); err != nil {
			return nil, err
		}
	}
	history := make([]domain.Activation, 0, len(r.History))
	for _, a := range r.History {
		id, err := domain.ParseImportId(a.ImportId)
		if err != nil {
			return nil, err
		}
		history = append(history, domain.RehydrateActivation(id, a.ActivatedBy, a.At, a.Rollback))
	}
	return domain.RehydrateCatalog(scope, active, history, r.Version, r.CreatedAt, r.UpdatedAt)
}

// --- imports -------------------------------------------------------------------

func importKeys(scope sk.DataScope, id domain.ImportId) (string, string, error) {
	pk, err := PartitionKey(scope)
	if err != nil {
		return "", "", err
	}
	sortKey, err := ImportSortKey(id)
	if err != nil {
		return "", "", err
	}
	return pk, sortKey, nil
}

func (i Imports) Load(ctx context.Context, scope sk.DataScope, id domain.ImportId) (*domain.CatalogImport, error) {
	pk, sortKey, err := importKeys(scope, id)
	if err != nil {
		return nil, err
	}
	i.store.mu.Lock()
	defer i.store.mu.Unlock()
	found, ok := i.store.rows[rowKey(pk, sortKey)]
	if !ok || found.imp == nil {
		return nil, notFound("import with that id")
	}
	return fromImportRecord(scope, *found.imp)
}

// LoadBySource answers the idempotency question from the source-hash row rather
// than by scanning imports: a scan would be a different answer under
// concurrency.
func (i Imports) LoadBySource(ctx context.Context, scope sk.DataScope, hash sk.ContentHash) (*domain.CatalogImport, error) {
	sourcePk, err := SourcePartitionKey(scope)
	if err != nil {
		return nil, err
	}
	sourceSk, err := SourceSortKey(hash)
	if err != nil {
		return nil, err
	}
	i.store.mu.Lock()
	found, ok := i.store.rows[rowKey(sourcePk, sourceSk)]
	i.store.mu.Unlock()
	if !ok || found.sourceFor == nil {
		return nil, notFound("import for that source file")
	}
	id, err := domain.ParseImportId(*found.sourceFor)
	if err != nil {
		return nil, err
	}
	return i.Load(ctx, scope, id)
}

// Create writes the import, its source-hash row and its facts in one commit.
// The source row is what a second offer of the same file collides on.
func (i Imports) Create(ctx context.Context, scope sk.DataScope, imp *domain.CatalogImport, events []domain.Event) error {
	pk, sortKey, err := importKeys(scope, imp.Id())
	if err != nil {
		return err
	}
	sourcePk, err := SourcePartitionKey(scope)
	if err != nil {
		return err
	}
	sourceSk, err := SourceSortKey(imp.SourceHash())
	if err != nil {
		return err
	}
	record, err := toImportRecord(scope, imp)
	if err != nil {
		return err
	}

	i.store.mu.Lock()
	defer i.store.mu.Unlock()
	if _, exists := i.store.rows[rowKey(pk, sortKey)]; exists {
		return &application.Error{Code: application.CodeAlreadyExists, Detail: "an import with that id already exists in this scope"}
	}
	if _, exists := i.store.rows[rowKey(sourcePk, sourceSk)]; exists {
		return &application.Error{Code: application.CodeAlreadyExists, Detail: "that source file has already been offered in this scope"}
	}
	if err := i.store.appendOutbox(scope, events); err != nil {
		return err
	}
	if err := i.store.writeProducts(scope, imp); err != nil {
		return err
	}
	owner := imp.Id().String()
	i.store.rows[rowKey(pk, sortKey)] = row{pk: pk, sk: sortKey, imp: &record}
	i.store.rows[rowKey(sourcePk, sourceSk)] = row{pk: sourcePk, sk: sourceSk, sourceFor: &owner}
	return nil
}

func (i Imports) Save(ctx context.Context, scope sk.DataScope, imp *domain.CatalogImport, expected uint64, events []domain.Event) error {
	pk, sortKey, err := importKeys(scope, imp.Id())
	if err != nil {
		return err
	}
	record, err := toImportRecord(scope, imp)
	if err != nil {
		return err
	}
	i.store.mu.Lock()
	defer i.store.mu.Unlock()
	existing, ok := i.store.rows[rowKey(pk, sortKey)]
	if !ok || existing.imp == nil {
		return notFound("import with that id")
	}
	if existing.imp.Version != expected {
		return conflict("import")
	}
	if err := i.store.appendOutbox(scope, events); err != nil {
		return err
	}
	if err := i.store.writeProducts(scope, imp); err != nil {
		return err
	}
	i.store.rows[rowKey(pk, sortKey)] = row{pk: pk, sk: sortKey, imp: &record}
	return nil
}

func (i Imports) List(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.ImportPage, error) {
	pk, err := PartitionKey(scope)
	if err != nil {
		return application.ImportPage{}, err
	}
	i.store.mu.Lock()
	defer i.store.mu.Unlock()

	active := ""
	if c, ok := i.store.rows[rowKey(pk, activeKey)]; ok && c.catalog != nil {
		active = c.catalog.Active
	}
	keys := make([]string, 0, len(i.store.rows))
	for key, r := range i.store.rows {
		if r.pk == pk && r.imp != nil && r.sk > page.Cursor {
			keys = append(keys, key)
		}
	}
	sort.Slice(keys, func(a, b int) bool { return i.store.rows[keys[a]].sk < i.store.rows[keys[b]].sk })

	out := application.ImportPage{}
	for _, key := range keys {
		if len(out.Items) == page.Limit {
			out.NextCursor = i.store.rows[keys[len(out.Items)-1]].sk
			break
		}
		record := i.store.rows[key].imp
		products := 0
		for _, c := range record.Chunks {
			products += len(c.Products)
		}
		out.Items = append(out.Items, application.ImportSummary{
			ImportId: record.ImportId, Vendor: record.Vendor, State: record.State,
			ChunkCount: record.ChunkCount, ChunksRead: len(record.Chunks), ProductCount: products,
			Reason: record.Reason, Version: record.Version, Live: record.ImportId == active && active != "",
		})
	}
	return out, nil
}

// --- catalogue -----------------------------------------------------------------

func (c Catalogs) Load(ctx context.Context, scope sk.DataScope) (*domain.Catalog, error) {
	pk, err := PartitionKey(scope)
	if err != nil {
		return nil, err
	}
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	found, ok := c.store.rows[rowKey(pk, activeKey)]
	if !ok || found.catalog == nil {
		return nil, notFound("catalogue")
	}
	return fromCatalogRecord(scope, *found.catalog)
}

// SaveWithImport commits the catalogue and the import it activated together.
//
// Both expected versions are checked before either row moves, so a concurrent
// change to either side is a conflict rather than a half-applied activation.
func (c Catalogs) SaveWithImport(ctx context.Context, scope sk.DataScope, catalog *domain.Catalog, expectedCatalog uint64,
	imp *domain.CatalogImport, expectedImport uint64, events []domain.Event) error {
	pk, err := PartitionKey(scope)
	if err != nil {
		return err
	}
	importSk, err := ImportSortKey(imp.Id())
	if err != nil {
		return err
	}
	catalogRec, err := toCatalogRecord(scope, catalog)
	if err != nil {
		return err
	}
	importRec, err := toImportRecord(scope, imp)
	if err != nil {
		return err
	}

	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	if err := c.store.checkCatalogVersion(pk, expectedCatalog); err != nil {
		return err
	}
	existingImport, ok := c.store.rows[rowKey(pk, importSk)]
	if !ok || existingImport.imp == nil {
		return notFound("import with that id")
	}
	if existingImport.imp.Version != expectedImport {
		return conflict("import")
	}
	if err := c.store.appendOutbox(scope, events); err != nil {
		return err
	}
	c.store.rows[rowKey(pk, activeKey)] = row{pk: pk, sk: activeKey, catalog: &catalogRec}
	c.store.rows[rowKey(pk, importSk)] = row{pk: pk, sk: importSk, imp: &importRec}
	return nil
}

func (c Catalogs) Save(ctx context.Context, scope sk.DataScope, catalog *domain.Catalog, expected uint64, events []domain.Event) error {
	pk, err := PartitionKey(scope)
	if err != nil {
		return err
	}
	record, err := toCatalogRecord(scope, catalog)
	if err != nil {
		return err
	}
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	if err := c.store.checkCatalogVersion(pk, expected); err != nil {
		return err
	}
	if err := c.store.appendOutbox(scope, events); err != nil {
		return err
	}
	c.store.rows[rowKey(pk, activeKey)] = row{pk: pk, sk: activeKey, catalog: &record}
	return nil
}

// checkCatalogVersion treats an absent catalogue as version one, because a
// tenant has exactly one catalogue and the first write creates it. The caller
// holds the lock.
func (s *Store) checkCatalogVersion(pk string, expected uint64) error {
	existing, ok := s.rows[rowKey(pk, activeKey)]
	if !ok || existing.catalog == nil {
		if expected != 1 {
			return conflict("catalogue")
		}
		return nil
	}
	if existing.catalog.Version != expected {
		return conflict("catalogue")
	}
	return nil
}

// --- products ------------------------------------------------------------------

// writeProducts stores one import's products under import-leading keys. The
// caller holds the lock.
//
// Rows are written, never replaced across imports: a newer version's products
// live under different keys, which is what leaves an older version readable
// exactly as it was.
func (s *Store) writeProducts(scope sk.DataScope, imp *domain.CatalogImport) error {
	pk, err := ProductPartitionKey(scope)
	if err != nil {
		return err
	}
	for _, p := range imp.Products() {
		sortKey, err := ProductSortKey(imp.Id(), p.Id())
		if err != nil {
			return err
		}
		record := toProductRecord(p)
		s.rows[rowKey(pk, sortKey)] = row{pk: pk, sk: sortKey, product: &record}
	}
	return nil
}

func (p Products) Product(ctx context.Context, scope sk.DataScope, active domain.ImportId, id domain.ProductId) (domain.CatalogProduct, error) {
	pk, err := ProductPartitionKey(scope)
	if err != nil {
		return domain.CatalogProduct{}, err
	}
	sortKey, err := ProductSortKey(active, id)
	if err != nil {
		return domain.CatalogProduct{}, err
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	found, ok := p.store.rows[rowKey(pk, sortKey)]
	if !ok || found.product == nil {
		return domain.CatalogProduct{}, notFound("product with that id in the live catalogue")
	}
	return fromProductRecord(*found.product)
}

func (p Products) Products(ctx context.Context, scope sk.DataScope, active domain.ImportId, page application.PageRequest) (application.ProductPage, error) {
	pk, err := ProductPartitionKey(scope)
	if err != nil {
		return application.ProductPage{}, err
	}
	prefix, err := ProductSortKey(active, domain.ProductIdFor(placeholderSku))
	if err != nil {
		return application.ProductPage{}, err
	}
	// Only the import-leading portion is used as the prefix; the product part of
	// the key above exists only to satisfy the builder's own validation.
	prefix = prefix[:len("IMPORT#"+active.String()+"#PRODUCT#")]

	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	keys := make([]string, 0, len(p.store.rows))
	for key, r := range p.store.rows {
		if r.pk == pk && r.product != nil && len(r.sk) >= len(prefix) && r.sk[:len(prefix)] == prefix && r.sk > page.Cursor {
			keys = append(keys, key)
		}
	}
	sort.Slice(keys, func(a, b int) bool { return p.store.rows[keys[a]].sk < p.store.rows[keys[b]].sk })

	out := application.ProductPage{}
	for _, key := range keys {
		if len(out.Items) == page.Limit {
			out.NextCursor = p.store.rows[keys[len(out.Items)-1]].sk
			break
		}
		record := p.store.rows[key].product
		out.Items = append(out.Items, application.ProductSummary{
			ProductId: record.ProductId, Sku: record.Sku, Name: record.Name,
			Vendor: record.Vendor, Category: record.Category, Warehouse: record.Warehouse,
			UnitCount: record.UnitCount, StatedBy: record.ImportId,
		})
	}
	return out, nil
}

// placeholderSku exists only so the product key builder can be reused to derive
// the import-leading prefix a listing scans. It never reaches a stored row.
var placeholderSku = func() domain.Sku {
	s, _ := domain.ParseSku("prefix")
	return s
}()

// --- outbox --------------------------------------------------------------------

// appendOutbox writes the facts in the same critical section as the aggregate.
// The caller holds the lock.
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
			Event: e, SchemaVersion: schemaVersion, TenantId: tenant, Sequence: s.sequence,
			EventName: e.EventName(), AggregateId: e.AggregateId(),
			Version: e.AggregateVersion(), OccurredAt: e.OccurredAt(),
		}
		s.rows[rowKey(pk, sortKey)] = row{pk: pk, sk: sortKey, outbox: &record}
	}
	return nil
}

// PendingFacts returns one scope's outbox in sequence order.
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
