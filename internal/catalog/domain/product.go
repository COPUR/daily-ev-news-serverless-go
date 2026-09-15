package domain

import (
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// CatalogProduct is one product as one import stated it.
//
// It is a value, not an entity with a life of its own. Its identity is stable
// across imports because it is derived from the vendor's key, but what it says
// belongs to the import that said it: two imports describing the same product
// differently are two products here, one per import, and the active import
// decides which one anybody sees.
//
// That is the whole reason a rolled-back version still means something. A
// product that could be edited in place would make every earlier version a
// description of the present rather than a record of the past.
type CatalogProduct struct {
	id        ProductId
	sku       Sku
	name      Name
	vendor    Reference
	category  Reference
	warehouse Reference
	unitCount uint32
	// provenance is the import that stated this, and the chunk within it. It is
	// what makes "where did this product's data come from" answerable without
	// a separate audit trail.
	importId ImportId
	chunk    uint32
}

// NewProduct states one product as read from one chunk of one import.
func NewProduct(sku Sku, name Name, vendor, category, warehouse Reference, unitCount uint32, importId ImportId, chunk uint32) (CatalogProduct, error) {
	if sku.IsZero() {
		return CatalogProduct{}, newError(CodeInvalidProduct, "a product has a vendor key")
	}
	if name.IsZero() {
		return CatalogProduct{}, newError(CodeInvalidProduct, "a product has a name")
	}
	if vendor.IsZero() {
		return CatalogProduct{}, newError(CodeInvalidProduct,
			"a product names the vendor that supplied it, because provenance is what makes it reviewable")
	}
	if importId.IsZero() {
		return CatalogProduct{}, newError(CodeInvalidProduct, "a product names the import that stated it")
	}
	if chunk == 0 {
		return CatalogProduct{}, newError(CodeInvalidProduct, "a product names the chunk it was read from, numbered from one")
	}
	return CatalogProduct{
		id: ProductIdFor(sku), sku: sku, name: name,
		vendor: vendor, category: category, warehouse: warehouse,
		unitCount: unitCount, importId: importId, chunk: chunk,
	}, nil
}

// ProductIdFor derives a product's identity from the vendor's key.
//
// Deriving rather than minting is what makes "the same product" answerable
// across imports. The derivation is a hash so that a vendor key, which may name
// a real thing and may be guessable, never becomes a storage key anybody can
// address directly.
func ProductIdFor(sku Sku) ProductId {
	if sku.IsZero() {
		return ProductId{}
	}
	// The opaque grammar is 22 lower-case Crockford characters, which is what
	// the shared kernel validates, so the hash is rendered into that alphabet.
	digest := sk.ContentHashOf([]byte("catalog-product:" + sku.String()))
	const alphabet = "0123456789abcdefghjkmnpqrstvwxyz"
	raw := digest.String()[len("sha256:"):]
	out := make([]byte, 0, sk.OpaqueIdBodyLength)
	for i := 0; i < sk.OpaqueIdBodyLength; i++ {
		out = append(out, alphabet[int(raw[i])%len(alphabet)])
	}
	return ProductId{value: "prd_" + string(out)}
}

func (p CatalogProduct) Id() ProductId        { return p.id }
func (p CatalogProduct) Sku() Sku             { return p.sku }
func (p CatalogProduct) Name() Name           { return p.name }
func (p CatalogProduct) Vendor() Reference    { return p.vendor }
func (p CatalogProduct) Category() Reference  { return p.category }
func (p CatalogProduct) Warehouse() Reference { return p.warehouse }
func (p CatalogProduct) UnitCount() uint32    { return p.unitCount }
func (p CatalogProduct) ImportId() ImportId   { return p.importId }
func (p CatalogProduct) Chunk() uint32        { return p.chunk }
func (p CatalogProduct) IsZero() bool         { return p.id.IsZero() }

// WithCategory returns a copy of this product in a different category, stated
// by a different import.
//
// It returns a copy rather than changing this one, and it requires the new
// import's identity, so a reclassification is a new statement by a new import
// rather than an edit to an old one. That is what keeps an earlier version a
// usable rollback target.
func (p CatalogProduct) WithCategory(category Reference, statedBy ImportId, chunk uint32) (CatalogProduct, error) {
	if category.IsZero() {
		return CatalogProduct{}, newError(CodeInvalidProduct, "a reclassification names the category to move to")
	}
	if statedBy.IsZero() {
		return CatalogProduct{}, newError(CodeInvalidProduct, "a reclassification names the import that states it")
	}
	if statedBy.Equal(p.importId) {
		return CatalogProduct{}, newError(CodeImmutableVersion,
			"a product cannot be reclassified by the import that stated it; that would edit a version rather than supersede it")
	}
	if chunk == 0 {
		return CatalogProduct{}, newError(CodeInvalidProduct, "a restated product names the chunk it belongs to")
	}
	out := p
	out.category = category
	out.importId = statedBy
	out.chunk = chunk
	return out, nil
}

// SameFactsAs reports whether two products say the same thing, ignoring which
// import said it. It is what a reclassification checks so that a migration that
// changed nothing is visible as such.
func (p CatalogProduct) SameFactsAs(other CatalogProduct) bool {
	return p.id == other.id && p.sku == other.sku && p.name == other.name &&
		p.vendor == other.vendor && p.category == other.category &&
		p.warehouse == other.warehouse && p.unitCount == other.unitCount
}
