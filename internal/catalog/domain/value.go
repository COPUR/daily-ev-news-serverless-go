package domain

import (
	"regexp"
	"strings"
	"unicode/utf8"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Bounds. Each one is a data-quality rule rather than a storage limit: a value
// past these bounds is far more likely to be a broken import than a real
// catalogue, and accepting it would put the bad row beyond the reach of every
// later check.
const (
	// MaxSkuLength bounds a vendor's own identifier.
	MaxSkuLength = 128
	// MaxReferenceLength bounds a vendor, category or warehouse reference.
	MaxReferenceLength = 64
	// MaxNameLength bounds a product's display name.
	MaxNameLength = 300
	// MaxOnHand bounds a stock quantity. A larger number is a unit error.
	MaxOnHand = 100_000_000
	// MaxInventoryLevels bounds how many warehouses one product is stocked in.
	MaxInventoryLevels = 200
	// MaxReasonLength bounds the reason recorded against a governed command.
	MaxReasonLength = 500
)

// referenceRe is the grammar for a vendor, category or warehouse reference:
// lowercase, digits and single separators. It is deliberately narrow, because
// these strings are carried into keys and a reference that could contain a
// separator this context also uses would let one reference impersonate another.
var referenceRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// ProductId identifies a product within one tenant's catalogue.
type ProductId struct{ value string }

// ParseProductId validates a product identifier.
//
// The identity is ours and opaque, never the vendor's SKU. Two tenants may
// legitimately stock the same SKU, and an identifier a caller could guess is an
// identifier a caller can enumerate.
func ParseProductId(raw string) (ProductId, error) {
	if err := sk.ValidateOpaqueId("prd", raw); err != nil {
		return ProductId{}, newError(CodeInvalidId, "a product id is a prd_ identifier in the opaque grammar")
	}
	return ProductId{value: raw}, nil
}

func (p ProductId) String() string { return p.value }

// IsZero reports whether the id was never set.
func (p ProductId) IsZero() bool { return p.value == "" }

// Equal compares two product identities.
func (p ProductId) Equal(other ProductId) bool { return p.value == other.value }

// ImportId identifies one catalogue import run.
type ImportId struct{ value string }

// ParseImportId validates an import identifier.
func ParseImportId(raw string) (ImportId, error) {
	if err := sk.ValidateOpaqueId("imp", raw); err != nil {
		return ImportId{}, newError(CodeInvalidId, "an import id is an imp_ identifier in the opaque grammar")
	}
	return ImportId{value: raw}, nil
}

func (i ImportId) String() string { return i.value }

// IsZero reports whether the id was never set.
func (i ImportId) IsZero() bool { return i.value == "" }

// MigrationRunId identifies one reclassification run.
type MigrationRunId struct{ value string }

// ParseMigrationRunId validates a migration run identifier.
func ParseMigrationRunId(raw string) (MigrationRunId, error) {
	if err := sk.ValidateOpaqueId("mig", raw); err != nil {
		return MigrationRunId{}, newError(CodeInvalidId, "a migration run id is a mig_ identifier in the opaque grammar")
	}
	return MigrationRunId{value: raw}, nil
}

func (m MigrationRunId) String() string { return m.value }

// IsZero reports whether the id was never set.
func (m MigrationRunId) IsZero() bool { return m.value == "" }

// Equal compares two run identities.
func (m MigrationRunId) Equal(other MigrationRunId) bool { return m.value == other.value }

// Sku is the vendor's own identifier for a product.
//
// It is carried so that a person can reconcile against a supplier, and it is
// deliberately not the product's identity.
type Sku struct{ value string }

// ParseSku validates a vendor SKU.
func ParseSku(raw string) (Sku, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Sku{}, newError(CodeInvalidSku, "a product carries the vendor's SKU")
	}
	if utf8.RuneCountInString(trimmed) > MaxSkuLength {
		return Sku{}, newError(CodeInvalidSku, "a SKU is at most %d characters", MaxSkuLength)
	}
	if strings.ContainsAny(trimmed, "\n\r\x00") {
		return Sku{}, newError(CodeInvalidSku, "a SKU is a single line")
	}
	return Sku{value: trimmed}, nil
}

func (s Sku) String() string { return s.value }

// IsZero reports whether the SKU was never set.
func (s Sku) IsZero() bool { return s.value == "" }

// Name is a product's display name.
type Name struct{ value string }

// ParseName validates a display name.
func ParseName(raw string) (Name, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Name{}, newError(CodeInvalidProduct, "a product has a name")
	}
	if utf8.RuneCountInString(trimmed) > MaxNameLength {
		return Name{}, newError(CodeInvalidProduct, "a product name is at most %d characters", MaxNameLength)
	}
	if strings.ContainsAny(trimmed, "\n\r\x00") {
		return Name{}, newError(CodeInvalidProduct, "a product name is a single line")
	}
	return Name{value: trimmed}, nil
}

func (n Name) String() string { return n.value }

// IsZero reports whether the name was never set.
func (n Name) IsZero() bool { return n.value == "" }

// ReferenceRef names a vendor, a category or a warehouse.
//
// All three share one type because this context treats them identically: it
// holds the reference, validates its shape, and never creates or resolves the
// thing referred to. Giving them three near-identical types would suggest this
// context knows something about them that it does not.
type ReferenceRef struct{ value string }

func parseReference(raw, kind string) (ReferenceRef, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ReferenceRef{}, newError(CodeInvalidReference, "a %s reference is required", kind)
	}
	if len(trimmed) > MaxReferenceLength {
		return ReferenceRef{}, newError(CodeInvalidReference, "a %s reference is at most %d characters", kind, MaxReferenceLength)
	}
	if !referenceRe.MatchString(trimmed) {
		return ReferenceRef{}, newError(CodeInvalidReference, "a %s reference is lowercase words joined by single hyphens", kind)
	}
	return ReferenceRef{value: trimmed}, nil
}

// ParseVendorRef validates a vendor reference.
func ParseVendorRef(raw string) (ReferenceRef, error) { return parseReference(raw, "vendor") }

// ParseCategoryRef validates a category reference.
func ParseCategoryRef(raw string) (ReferenceRef, error) { return parseReference(raw, "category") }

// ParseWarehouseRef validates a warehouse reference.
func ParseWarehouseRef(raw string) (ReferenceRef, error) { return parseReference(raw, "warehouse") }

func (r ReferenceRef) String() string { return r.value }

// IsZero reports whether the reference was never set.
func (r ReferenceRef) IsZero() bool { return r.value == "" }

// Equal compares two references.
func (r ReferenceRef) Equal(other ReferenceRef) bool { return r.value == other.value }

// InventoryLevel is the quantity of one product held at one warehouse.
//
// Inventory lives inside the Product aggregate rather than beside it, because a
// stock level is only meaningful against the product it counts and the two have
// to change together. Warehouses themselves stay references: this context
// counts stock, it does not run warehouses.
type InventoryLevel struct {
	warehouse ReferenceRef
	onHand    int64
}

// NewInventoryLevel records a quantity at a warehouse.
//
// Negative stock is refused rather than clamped. A negative count is not a
// smaller number, it is a different fact — usually a double-decrement — and
// recording it as zero would hide the defect that produced it.
func NewInventoryLevel(warehouse ReferenceRef, onHand int64) (InventoryLevel, error) {
	if warehouse.IsZero() {
		return InventoryLevel{}, newError(CodeInvalidInventory, "a stock level names its warehouse")
	}
	if onHand < 0 {
		return InventoryLevel{}, newError(CodeInvalidInventory, "stock on hand cannot be negative")
	}
	if onHand > MaxOnHand {
		return InventoryLevel{}, newError(CodeInvalidInventory, "stock on hand above %d is a unit error, not a quantity", MaxOnHand)
	}
	return InventoryLevel{warehouse: warehouse, onHand: onHand}, nil
}

// Warehouse returns the warehouse this level counts.
func (l InventoryLevel) Warehouse() ReferenceRef { return l.warehouse }

// OnHand returns the quantity.
func (l InventoryLevel) OnHand() int64 { return l.onHand }

// IsZero reports whether the level was never constructed.
func (l InventoryLevel) IsZero() bool { return l.warehouse.IsZero() }

// ObjectRef names an uploaded object by the reference the upload flow issued
// and the hash it was accepted under.
//
// A caller never names a storage key: the reference comes from
// uploads.complete.catalog, and the hash is what lets a later reader prove the
// bytes it fetched are the bytes the import was accepted for.
type ObjectRef struct {
	value string
	hash  sk.ContentHash
}

// NewObjectRef binds an object reference to its content hash.
func NewObjectRef(raw string, hash sk.ContentHash) (ObjectRef, error) {
	if err := sk.ValidateOpaqueId("obj", raw); err != nil {
		return ObjectRef{}, newError(CodeInvalidObjectRef, "an object reference is an obj_ identifier, never a storage key")
	}
	if hash.IsZero() {
		return ObjectRef{}, newError(CodeInvalidObjectRef, "an object reference carries the hash it was accepted under")
	}
	return ObjectRef{value: raw, hash: hash}, nil
}

func (o ObjectRef) String() string { return o.value }

// Hash returns the content hash the object was accepted under.
func (o ObjectRef) Hash() sk.ContentHash { return o.hash }

// IsZero reports whether the reference was never set.
func (o ObjectRef) IsZero() bool { return o.value == "" }

// Reason is the recorded justification for a governed command.
//
// Reclassification and rollback both require one. It is not decoration: these
// commands rewrite a tenant's catalogue in bulk, and the reason is what a
// reviewer reads when asking why.
type Reason struct{ value string }

// ParseReason validates a recorded reason.
func ParseReason(raw string) (Reason, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Reason{}, newError(CodeInvalidReason, "a governed command records why it was issued")
	}
	if utf8.RuneCountInString(trimmed) > MaxReasonLength {
		return Reason{}, newError(CodeInvalidReason, "a reason is at most %d characters", MaxReasonLength)
	}
	if strings.ContainsAny(trimmed, "\x00") {
		return Reason{}, newError(CodeInvalidReason, "a reason is text")
	}
	return Reason{value: trimmed}, nil
}

func (r Reason) String() string { return r.value }

// IsZero reports whether the reason was never set.
func (r Reason) IsZero() bool { return r.value == "" }
