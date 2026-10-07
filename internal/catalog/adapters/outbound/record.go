package outbound

import (
	"errors"
	"sort"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Keys are the key attributes of one stored item: its base-table key, the
// listing index attributes when it is in that index, the inventory pair
// every tenant-owned item carries from its first write (ADR-0003 clause 11.7),
// and the sparse pending outbox index pair an outbox row with a message
// carries from commit until dispatch (outbox.go). Attribute names are
// provisional until WP-2.1 fixes them.
type Keys struct {
	PK     string `json:"pk"`
	SK     string `json:"sk"`
	GSI1PK string `json:"gsi1pk,omitempty"`
	GSI1SK string `json:"gsi1sk,omitempty"`
	InvPK  string `json:"invpk"`
	InvSK  string `json:"invsk"`
	OpsPK  string `json:"opspk,omitempty"`
	OpsSK  string `json:"opssk,omitempty"`
}

// Item is one stored item: its keys and exactly one body.
type Item struct {
	Keys
	Import     *ImportRecord     `json:"import,omitempty"`
	Chunk      *ChunkRecord      `json:"chunk,omitempty"`
	Product    *ProductRecord    `json:"product,omitempty"`
	Source     *SourceRecord     `json:"source,omitempty"`
	Catalog    *CatalogRecord    `json:"catalog,omitempty"`
	Activation *ActivationRecord `json:"activation,omitempty"`
	Outbox     *OutboxRecord     `json:"outbox,omitempty"`
}

// ImportRecord is an import's META: its state, expected version, and the
// summary a listing reads, so a listing never reads a chunk or a product.
// It holds no list attribute.
type ImportRecord struct {
	SchemaVersion int       `json:"schemaVersion"`
	TenantId      string    `json:"tenantId"`
	ImportId      string    `json:"importId"`
	SourceHash    string    `json:"sourceHash"`
	Vendor        string    `json:"vendor"`
	State         string    `json:"state"`
	ChunkCount    uint32    `json:"chunkCount"`
	ChunksRead    int       `json:"chunksRead"`
	ProductCount  int       `json:"productCount"`
	Reason        string    `json:"reason,omitempty"`
	Supersedes    string    `json:"supersedes,omitempty"`
	RequestedBy   string    `json:"requestedBy"`
	Version       uint64    `json:"version"`
	RequestedAt   time.Time `json:"requestedAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// ChunkRecord is one chunk of an import. Digest is stored because the declared
// source digest is re-checked against the chunks on the way back out: storage
// is not trusted to have kept the claim true. ProductCount is stored so a
// chunk that lost a product item on the way back is refused, not shortened.
type ChunkRecord struct {
	SchemaVersion int    `json:"schemaVersion"`
	ImportId      string `json:"importId"`
	Number        uint32 `json:"number"`
	Digest        string `json:"digest,omitempty"`
	ProductCount  int    `json:"productCount"`
	Validated     bool   `json:"validated"`
	Problem       string `json:"problem,omitempty"`
}

// ProductRecord is one product as one import stated it.
type ProductRecord struct {
	SchemaVersion int    `json:"schemaVersion"`
	ProductId     string `json:"productId"`
	Sku           string `json:"sku"`
	Name          string `json:"name"`
	Vendor        string `json:"vendor"`
	Category      string `json:"category,omitempty"`
	Warehouse     string `json:"warehouse,omitempty"`
	UnitCount     uint32 `json:"unitCount"`
	ImportId      string `json:"importId"`
	Chunk         uint32 `json:"chunk"`
}

// SourceRecord is the uniqueness claim on one declared source digest: the
// import that holds it.
type SourceRecord struct {
	SchemaVersion int    `json:"schemaVersion"`
	SourceHash    string `json:"sourceHash"`
	ImportId      string `json:"importId"`
}

// CatalogRecord is the catalogue's META: the active pointer, the expected
// version and how many activations its history holds.
type CatalogRecord struct {
	SchemaVersion int       `json:"schemaVersion"`
	TenantId      string    `json:"tenantId"`
	Active        string    `json:"active,omitempty"`
	Activations   int       `json:"activations"`
	Version       uint64    `json:"version"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// ActivationRecord is one entry of the catalogue's history.
type ActivationRecord struct {
	SchemaVersion int       `json:"schemaVersion"`
	Ordinal       uint64    `json:"ordinal"`
	ImportId      string    `json:"importId"`
	ActivatedBy   string    `json:"activatedBy"`
	At            time.Time `json:"at"`
	Rollback      bool      `json:"rollback,omitempty"`
}

// errStoredShape is a stored aggregate whose items do not agree with each
// other. It is a storage defect, never a caller's mistake.
var errStoredShape = errors.New("catalog_stored_shape: the stored items of one aggregate do not agree")

// keysFor renders an item's base key and its inventory pair together, so no
// item can be built without the attribute.
func keysFor(scope sk.DataScope, pk keygrammar.PartitionKey, sortKey keygrammar.SortKey) (Keys, error) {
	invPK, invSK, err := keygrammar.InventoryEntry(scope, bucketScheme, pk, sortKey)
	if err != nil {
		return Keys{}, err
	}
	return Keys{PK: pk.String(), SK: sortKey.String(), InvPK: invPK.String(), InvSK: invSK.String()}, nil
}

// --- imports -------------------------------------------------------------------

// ToImportItems renders an import as the items it is stored as: META first,
// then one item per chunk in chunk order, then one per product in product
// order. Only META is in the listing index.
func ToImportItems(scope sk.DataScope, imp *domain.CatalogImport) ([]Item, error) {
	meta, err := toImportMeta(scope, imp)
	if err != nil {
		return nil, err
	}
	pk, err := ImportPartitionKey(scope, imp.Id())
	if err != nil {
		return nil, err
	}
	items := []Item{meta}
	var products []Item
	for _, c := range imp.Chunks() {
		chunkSK, err := ChunkSortKey(c.Number())
		if err != nil {
			return nil, err
		}
		keys, err := keysFor(scope, pk, chunkSK)
		if err != nil {
			return nil, err
		}
		items = append(items, Item{Keys: keys, Chunk: &ChunkRecord{
			SchemaVersion: schemaVersion, ImportId: imp.Id().String(), Number: c.Number(),
			Digest: c.Digest().String(), ProductCount: c.ProductCount(),
			Validated: c.Validated(), Problem: c.Problem(),
		}})
		for _, p := range c.Products() {
			productSK, err := ProductSortKey(p.Id())
			if err != nil {
				return nil, err
			}
			keys, err := keysFor(scope, pk, productSK)
			if err != nil {
				return nil, err
			}
			record := toProductRecord(p)
			products = append(products, Item{Keys: keys, Product: &record})
		}
	}
	sortItems(products)
	return append(items, products...), nil
}

func toImportMeta(scope sk.DataScope, imp *domain.CatalogImport) (Item, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return Item{}, err
	}
	pk, err := ImportPartitionKey(scope, imp.Id())
	if err != nil {
		return Item{}, err
	}
	keys, err := keysFor(scope, pk, keygrammar.Meta())
	if err != nil {
		return Item{}, err
	}
	listPK, listSK, err := importListKeys(scope, pk, imp.RequestedAt(), imp.Id())
	if err != nil {
		return Item{}, err
	}
	keys.GSI1PK, keys.GSI1SK = listPK.String(), listSK.String()
	return Item{Keys: keys, Import: &ImportRecord{
		SchemaVersion: schemaVersion, TenantId: tenant, ImportId: imp.Id().String(),
		SourceHash: imp.SourceHash().String(), Vendor: imp.Vendor().String(), State: imp.State().String(),
		ChunkCount: imp.ChunkCount(), ChunksRead: len(imp.Chunks()), ProductCount: imp.ProductCount(),
		Reason: imp.Reason(), Supersedes: imp.Supersedes().String(), RequestedBy: imp.RequestedBy(),
		Version: imp.Version(), RequestedAt: imp.RequestedAt(), UpdatedAt: imp.UpdatedAt(),
	}}, nil
}

// ToSourceItem renders the uniqueness claim an import holds on its declared
// source digest.
func ToSourceItem(scope sk.DataScope, imp *domain.CatalogImport) (Item, error) {
	pk, err := SourcePartitionKey(scope, imp.SourceHash())
	if err != nil {
		return Item{}, err
	}
	keys, err := keysFor(scope, pk, keygrammar.Meta())
	if err != nil {
		return Item{}, err
	}
	return Item{Keys: keys, Source: &SourceRecord{
		SchemaVersion: schemaVersion, SourceHash: imp.SourceHash().String(), ImportId: imp.Id().String(),
	}}, nil
}

func toProductRecord(p domain.CatalogProduct) ProductRecord {
	return ProductRecord{
		SchemaVersion: schemaVersion,
		ProductId:     p.Id().String(), Sku: p.Sku().String(), Name: p.Name().String(),
		Vendor: p.Vendor().String(), Category: p.Category().String(), Warehouse: p.Warehouse().String(),
		UnitCount: p.UnitCount(), ImportId: p.ImportId().String(), Chunk: p.Chunk(),
	}
}

func fromProductRecord(r ProductRecord) (domain.CatalogProduct, error) {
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
	product, err := domain.NewProduct(sku, name, vendor, category, warehouse, r.UnitCount, importId, r.Chunk)
	if err != nil {
		return domain.CatalogProduct{}, err
	}
	// The id is derived from the vendor key, so a stored id that disagrees
	// with its own key is a record somebody edited.
	if product.Id().String() != r.ProductId {
		return domain.CatalogProduct{}, errStoredShape
	}
	return product, nil
}

// fromImportItems rebuilds an import from its partition, in sort-key order.
// Every item must agree with META: chunks read, products per chunk and the
// import that stated each product.
func fromImportItems(scope sk.DataScope, items []Item) (*domain.CatalogImport, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return nil, err
	}
	var meta *ImportRecord
	var chunks []ChunkRecord
	byChunk := map[uint32][]domain.CatalogProduct{}
	products := 0
	for _, it := range items {
		switch {
		case it.Import != nil:
			meta = it.Import
		case it.Chunk != nil:
			chunks = append(chunks, *it.Chunk)
		case it.Product != nil:
			product, err := fromProductRecord(*it.Product)
			if err != nil {
				return nil, err
			}
			byChunk[product.Chunk()] = append(byChunk[product.Chunk()], product)
			products++
		}
	}
	if meta == nil {
		return nil, notFound("import with that id")
	}
	if meta.TenantId != tenant {
		return nil, newKeyError("a stored import names a different tenant than the scope it was read under")
	}
	id, err := domain.ParseImportId(meta.ImportId)
	if err != nil {
		return nil, err
	}
	if meta.ChunksRead != len(chunks) || meta.ProductCount != products {
		return nil, errStoredShape
	}
	hash, err := sk.ParseContentHash(meta.SourceHash)
	if err != nil {
		return nil, err
	}
	vendor, err := domain.ParseReference(meta.Vendor)
	if err != nil {
		return nil, err
	}
	state, err := domain.ParseImportState(meta.State)
	if err != nil {
		return nil, err
	}
	var supersedes domain.ImportId
	if meta.Supersedes != "" {
		if supersedes, err = domain.ParseImportId(meta.Supersedes); err != nil {
			return nil, err
		}
	}
	rebuilt := make([]domain.Chunk, 0, len(chunks))
	for _, c := range chunks {
		stated := byChunk[c.Number]
		if c.ImportId != meta.ImportId || len(stated) != c.ProductCount {
			return nil, errStoredShape
		}
		for _, p := range stated {
			if !p.ImportId().Equal(id) {
				return nil, errStoredShape
			}
		}
		delete(byChunk, c.Number)
		var digest sk.ContentHash
		if c.Digest != "" {
			if digest, err = sk.ParseContentHash(c.Digest); err != nil {
				return nil, err
			}
		}
		rebuilt = append(rebuilt, domain.RehydrateChunk(c.Number, stated, digest, c.Validated, c.Problem))
	}
	// A product naming a chunk the import never read is not part of it.
	if len(byChunk) != 0 {
		return nil, errStoredShape
	}
	return domain.RehydrateImport(scope, id, hash, vendor, state, meta.ChunkCount, rebuilt,
		meta.Reason, supersedes, meta.RequestedBy, meta.Version, meta.RequestedAt, meta.UpdatedAt)
}

// --- catalogue -----------------------------------------------------------------

// ToCatalogItems renders the catalogue as META followed by one item per
// activation, oldest first.
func ToCatalogItems(scope sk.DataScope, c *domain.Catalog) ([]Item, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return nil, err
	}
	pk, err := CatalogPartitionKey(scope)
	if err != nil {
		return nil, err
	}
	keys, err := keysFor(scope, pk, keygrammar.Meta())
	if err != nil {
		return nil, err
	}
	history := c.History()
	items := []Item{{Keys: keys, Catalog: &CatalogRecord{
		SchemaVersion: schemaVersion, TenantId: tenant, Active: c.Active().String(),
		Activations: len(history), Version: c.Version(), CreatedAt: c.CreatedAt(), UpdatedAt: c.UpdatedAt(),
	}}}
	for i, a := range history {
		ordinal := uint64(i) + 1
		activationSK, err := ActivationSortKey(ordinal)
		if err != nil {
			return nil, err
		}
		keys, err := keysFor(scope, pk, activationSK)
		if err != nil {
			return nil, err
		}
		items = append(items, Item{Keys: keys, Activation: &ActivationRecord{
			SchemaVersion: schemaVersion, Ordinal: ordinal, ImportId: a.ImportId().String(),
			ActivatedBy: a.ActivatedBy(), At: a.At(), Rollback: a.WasRollback(),
		}})
	}
	return items, nil
}

// fromCatalogItems rebuilds the catalogue from its partition. The history is
// read in ordinal order and must be exactly as long as META says.
func fromCatalogItems(scope sk.DataScope, items []Item) (*domain.Catalog, error) {
	tenant, err := tenantOf(scope)
	if err != nil {
		return nil, err
	}
	var meta *CatalogRecord
	var history []domain.Activation
	for _, it := range items {
		switch {
		case it.Catalog != nil:
			meta = it.Catalog
		case it.Activation != nil:
			a := it.Activation
			if a.Ordinal != uint64(len(history))+1 {
				return nil, errStoredShape
			}
			id, err := domain.ParseImportId(a.ImportId)
			if err != nil {
				return nil, err
			}
			history = append(history, domain.RehydrateActivation(id, a.ActivatedBy, a.At, a.Rollback))
		}
	}
	if meta == nil {
		return nil, notFound("catalogue")
	}
	if meta.TenantId != tenant {
		return nil, newKeyError("a stored catalogue names a different tenant than the scope it was read under")
	}
	if meta.Activations != len(history) {
		return nil, errStoredShape
	}
	var active domain.ImportId
	if meta.Active != "" {
		if active, err = domain.ParseImportId(meta.Active); err != nil {
			return nil, err
		}
	}
	return domain.RehydrateCatalog(scope, active, history, meta.Version, meta.CreatedAt, meta.UpdatedAt)
}

func sortItems(items []Item) {
	sort.Slice(items, func(i, j int) bool { return items[i].SK < items[j].SK })
}
