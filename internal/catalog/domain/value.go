package domain

import (
	"strings"
	"unicode"
	"unicode/utf8"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Bounds. Each is what keeps one import a thing a person can reason about.
const (
	// MaxChunksPerImport bounds one import file's parts.
	MaxChunksPerImport = 500
	// MaxProductsPerChunk bounds one part.
	MaxProductsPerChunk = 1000
	// MaxNameLength bounds a product's display name.
	MaxNameLength = 300
	// MaxReferenceLength bounds a vendor, category or warehouse name.
	MaxReferenceLength = 120
)

// ImportId identifies one attempt to load a product file.
type ImportId struct{ value string }

// ParseImportId validates an import identifier.
func ParseImportId(raw string) (ImportId, error) {
	if err := sk.ValidateOpaqueId("imp", raw); err != nil {
		return ImportId{}, newError(CodeInvalidId, "an import id is an imp_ identifier in the opaque grammar")
	}
	return ImportId{value: raw}, nil
}

func (i ImportId) String() string { return i.value }
func (i ImportId) IsZero() bool   { return i.value == "" }

// Equal compares two import identities. Two unset ones are never equal.
func (i ImportId) Equal(other ImportId) bool { return i.value != "" && i.value == other.value }

// ProductId identifies one product across imports.
//
// It is derived from the vendor's own stable key rather than minted, because a
// product that got a new identity on every import would make "the same product"
// unanswerable and every import a complete replacement.
type ProductId struct{ value string }

// ParseProductId validates a product identifier.
func ParseProductId(raw string) (ProductId, error) {
	if err := sk.ValidateOpaqueId("prd", raw); err != nil {
		return ProductId{}, newError(CodeInvalidId, "a product id is a prd_ identifier in the opaque grammar")
	}
	return ProductId{value: raw}, nil
}

func (p ProductId) String() string { return p.value }
func (p ProductId) IsZero() bool   { return p.value == "" }

// Sku is the vendor's own key for a product.
//
// It is normalised to one canonical spelling, because a vendor sending
// "EV-1234" and "ev-1234" in the same file means one product, and treating them
// as two would put the same thing in the catalogue twice.
type Sku struct{ value string }

// ParseSku validates and canonicalises a vendor key.
func ParseSku(raw string) (Sku, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Sku{}, newError(CodeInvalidProduct, "a product has a vendor key")
	}
	if len(trimmed) > 64 {
		return Sku{}, newError(CodeInvalidProduct, "a vendor key is at most 64 characters")
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	for _, r := range trimmed {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteRune(unicode.ToLower(r))
		default:
			return Sku{}, newError(CodeInvalidProduct,
				"a vendor key is letters, digits, hyphen, underscore and dot, so one spelling cannot become two products")
		}
	}
	return Sku{value: b.String()}, nil
}

func (s Sku) String() string { return s.value }
func (s Sku) IsZero() bool   { return s.value == "" }

// Reference is a vendor, category or warehouse name.
//
// These are values rather than aggregates on purpose. A category is not
// something this platform owns: it is something a vendor said, recorded as
// said. Making it an entity would invite an editor to correct a vendor's file.
type Reference struct{ value string }

// ParseReference validates a reference value.
func ParseReference(raw string) (Reference, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Reference{}, newError(CodeInvalidProduct, "a reference value is not empty")
	}
	if utf8.RuneCountInString(trimmed) > MaxReferenceLength {
		return Reference{}, newError(CodeInvalidProduct, "a reference value is at most %d characters", MaxReferenceLength)
	}
	if strings.ContainsAny(trimmed, "\n\r\x00") {
		return Reference{}, newError(CodeInvalidProduct, "a reference value is a single line")
	}
	return Reference{value: trimmed}, nil
}

func (r Reference) String() string { return r.value }
func (r Reference) IsZero() bool   { return r.value == "" }

// Equal compares two references. Two unset ones are never equal.
func (r Reference) Equal(other Reference) bool { return r.value != "" && r.value == other.value }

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
func (n Name) IsZero() bool   { return n.value == "" }

// ConfirmationPhrase is what an operator types to confirm a governed command.
//
// It is bound to a digest of what the command will do, so confirming is an act
// about one specific change rather than a habit. A phrase that matched anything
// would be a checkbox.
type ConfirmationPhrase struct{ value string }

// ConfirmationFor derives the phrase a given change requires.
//
// It is derived rather than chosen so that a caller cannot learn one phrase and
// reuse it, and so that a confirmation captured from one request cannot be
// replayed against a different one.
func ConfirmationFor(what string, digest sk.ContentHash) (ConfirmationPhrase, error) {
	if what == "" || digest.IsZero() {
		return ConfirmationPhrase{}, newError(CodeConfirmationMissing,
			"a confirmation phrase is derived from what the command will do; without that it confirms nothing")
	}
	// The last twelve characters of the digest are enough to be specific and
	// short enough to be typed. The action name is included so a phrase for one
	// command cannot be used for another.
	raw := digest.String()
	return ConfirmationPhrase{value: what + "-" + raw[len(raw)-12:]}, nil
}

func (c ConfirmationPhrase) String() string { return c.value }
func (c ConfirmationPhrase) IsZero() bool   { return c.value == "" }

// Matches compares a typed phrase against the required one in constant-ish
// terms: it is not a secret, so this is about correctness, not timing.
func (c ConfirmationPhrase) Matches(typed string) bool {
	return c.value != "" && c.value == strings.TrimSpace(typed)
}
