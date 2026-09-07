package domain

import (
	"sort"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// LicenseStatus is what the authority's catalogue states about an
// operator's charging-service licence.
type LicenseStatus uint8

const (
	// LicenseStatusUnknown means the source stated no status.
	LicenseStatusUnknown LicenseStatus = iota + 1
	// LicenseStatusActive means the catalogue lists the licence as active.
	LicenseStatusActive
)

var licenseCodes = map[LicenseStatus]string{LicenseStatusUnknown: "unknown", LicenseStatusActive: "active"}

// String returns the stable code, or "invalid".
func (s LicenseStatus) String() string {
	if code, ok := licenseCodes[s]; ok {
		return code
	}
	return "invalid"
}

// IsValid reports whether the status is one of the closed set.
func (s LicenseStatus) IsValid() bool { _, ok := licenseCodes[s]; return ok }

// LicenseRef is the licence identity and status as observed.
type LicenseRef struct {
	Number string
	Status LicenseStatus
}

// OperatorProfileInput is the constructor input for an OperatorProfile.
type OperatorProfileInput struct {
	Id         CpoOperatorId
	LegalName  string
	Brands     []string
	License    LicenseRef
	Provenance Provenance
}

// OperatorProfile is the platform-scope profile of a charge point operator:
// licence and source identity plus provenance remain explicit (domain
// document, OperatorProfile row).
type OperatorProfile struct {
	id         CpoOperatorId
	legalName  string
	brands     []string
	license    LicenseRef
	provenance Provenance
}

// NewOperatorProfile validates an operator profile. Brands are
// de-duplicated and kept sorted.
func NewOperatorProfile(in OperatorProfileInput) (OperatorProfile, error) {
	if !in.Id.IsValid() {
		return OperatorProfile{}, invalid(CodeInvalidOperator, "id", "invalid operator id")
	}
	if in.LegalName == "" || !validText(in.LegalName, MaxOperatorNameLength) {
		return OperatorProfile{}, invalid(CodeInvalidOperator, "legalName", "required, at most 300 printable characters")
	}
	if len(in.Brands) > MaxOperatorBrands {
		return OperatorProfile{}, invalid(CodeInvalidOperator, "brands", "more than 50 brands")
	}
	seen := map[string]struct{}{}
	brands := make([]string, 0, len(in.Brands))
	for _, brand := range in.Brands {
		if brand == "" || !validText(brand, MaxBrandLength) {
			return OperatorProfile{}, invalid(CodeInvalidOperator, "brands", "brand must be 1-300 printable characters")
		}
		if _, dup := seen[brand]; dup {
			continue
		}
		seen[brand] = struct{}{}
		brands = append(brands, brand)
	}
	sort.Strings(brands)
	if !validText(in.License.Number, MaxLicenseNumberLength) {
		return OperatorProfile{}, invalid(CodeInvalidOperator, "license", "licence number is not printable or too long")
	}
	if !in.License.Status.IsValid() {
		return OperatorProfile{}, invalid(CodeInvalidOperator, "license", "invalid licence status")
	}
	if in.License.Status == LicenseStatusActive && in.License.Number == "" {
		return OperatorProfile{}, invalid(CodeInvalidOperator, "license", "an active licence needs a number")
	}
	if in.Provenance.IsZero() {
		return OperatorProfile{}, invalid(CodeInvalidOperator, "provenance", "required")
	}
	if in.Id.Source() != in.Provenance.Source() {
		return OperatorProfile{}, invalid(CodeInvalidOperator, "provenance", "operator id and provenance name different sources")
	}
	return OperatorProfile{id: in.Id, legalName: in.LegalName, brands: brands, license: in.License, provenance: in.Provenance}, nil
}

// Scope is always the platform scope.
func (o OperatorProfile) Scope() sharedkernel.PlatformScope { return sharedkernel.NewPlatformScope() }

// IsZero reports whether the profile was not constructed.
func (o OperatorProfile) IsZero() bool { return o.id == "" }

// Id returns the operator identity.
func (o OperatorProfile) Id() CpoOperatorId { return o.id }

// LegalName returns the legal name as observed.
func (o OperatorProfile) LegalName() string { return o.legalName }

// Brands returns a copy of the sorted, de-duplicated brand labels.
func (o OperatorProfile) Brands() []string { return append([]string(nil), o.brands...) }

// License returns the licence reference.
func (o OperatorProfile) License() LicenseRef { return o.license }

// Provenance returns the observation provenance.
func (o OperatorProfile) Provenance() Provenance { return o.provenance }

// Source returns the source that supplied the profile.
func (o OperatorProfile) Source() SourceId { return o.id.Source() }

// Source returns the source part of the operator identity.
func (o CpoOperatorId) Source() SourceId {
	source, _, _ := parseQualified(string(o), "operatorId")
	return source
}

// Key returns the source-local key of the operator identity.
func (o CpoOperatorId) Key() string {
	_, key, _ := parseQualified(string(o), "operatorId")
	return key
}
