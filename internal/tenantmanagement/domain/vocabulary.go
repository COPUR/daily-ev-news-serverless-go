// Package domain holds the Tenant Management context's aggregates and value
// objects. This context owns tenant identity itself: the account whose
// lifecycle decides whether anyone may be admitted, the membership that binds
// a subject to a tenant, and the placement that says which cell serves it.
//
// It owns no business fact. It cannot mutate an article, a source, a
// publication or a workflow run, and it is not a tenant or a super-domain: a
// PlatformScope fact stays owned by the business context that produced it
// (Pool section 4).
//
// What leaves this context is a small decision, never a persistence model. A
// business context receives sk.AdmissionDecision and derives its
// TenantContext from it; nothing downstream reconstructs tenant identity from
// a path, header, body, object key or broker payload (P-07).
//
// The package imports the standard library and the shared kernel only.
package domain

import (
	"errors"
	"sort"
	"strings"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// MaxRegionLength bounds a region identifier.
const MaxRegionLength = 32

// Errors for the tenant vocabulary.
var (
	// ErrInvalidRegion rejects a region that is not a canonical lowercase
	// identifier.
	ErrInvalidRegion = errors.New("tenantmanagement: invalid region")
	// ErrInvalidResidency rejects an empty or incomplete eligibility set.
	// An empty set is not "anywhere"; it is a rejection.
	ErrInvalidResidency = errors.New("tenantmanagement: invalid residency eligibility")
	// ErrInvalidReceipt rejects a receipt that was never issued or that
	// carries no kind, sequence or identity.
	ErrInvalidReceipt = errors.New("tenantmanagement: invalid security receipt")
)

// Region is a residency region: lowercase ASCII letters, digits and interior
// hyphens. Residency is a compliance fact, so the value is canonical and a
// variant spelling is a rejection rather than a second region.
type Region struct {
	value string
}

// ParseRegion canonicalises and validates a region against the shared
// lowercase identifier grammar.
func ParseRegion(raw string) (Region, error) {
	value, ok := parseSlug(raw, MaxRegionLength)
	if !ok {
		return Region{}, ErrInvalidRegion
	}
	return Region{value: value}, nil
}

// String returns the canonical region, or the empty string for the zero value.
func (r Region) String() string { return r.value }

// IsZero reports whether the region was never parsed.
func (r Region) IsZero() bool { return r.value == "" }

// Equal compares two regions by canonical value.
func (r Region) Equal(other Region) bool { return r.value == other.value }

// ResidencyEligibility is the closed set of regions a tenant may be placed
// in. Placement outside it is a compliance breach, so the set is carried on
// the account rather than looked up when a placement is attempted.
type ResidencyEligibility struct {
	regions []Region
}

// NewResidencyEligibility builds the set. Duplicates fold and the result is
// sorted, so two equal sets compare and serialize identically.
func NewResidencyEligibility(regions ...Region) (ResidencyEligibility, error) {
	if len(regions) == 0 {
		return ResidencyEligibility{}, ErrInvalidResidency
	}
	seen := make(map[string]struct{}, len(regions))
	out := make([]Region, 0, len(regions))
	for _, region := range regions {
		if region.IsZero() {
			return ResidencyEligibility{}, ErrInvalidResidency
		}
		if _, duplicate := seen[region.value]; duplicate {
			continue
		}
		seen[region.value] = struct{}{}
		out = append(out, region)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].value < out[j].value })
	return ResidencyEligibility{regions: out}, nil
}

// Permits reports whether the region is eligible. The zero value permits
// nothing, so an uninitialised account cannot be placed anywhere.
func (e ResidencyEligibility) Permits(region Region) bool {
	if region.IsZero() {
		return false
	}
	for _, eligible := range e.regions {
		if eligible.Equal(region) {
			return true
		}
	}
	return false
}

// Regions returns a copy of the eligible regions in sorted order.
func (e ResidencyEligibility) Regions() []Region {
	out := make([]Region, len(e.regions))
	copy(out, e.regions)
	return out
}

// IsZero reports whether the set was never built.
func (e ResidencyEligibility) IsZero() bool { return len(e.regions) == 0 }

// ReceiptKind names one security receipt family. The set is closed and spells
// each kind exactly as the Pool document does, so a record and the document
// read the same.
type ReceiptKind uint8

const (
	// ReceiptTenantBootstrap gates the creation of a tenant from a reserved
	// provisioning request.
	ReceiptTenantBootstrap ReceiptKind = iota + 1
	// ReceiptLifecycleStartFence gates the start of a suspension.
	ReceiptLifecycleStartFence
	// ReceiptSecurityNegative is the separate final receipt that alone
	// makes suspended reachable.
	ReceiptSecurityNegative
	// ReceiptPlacementStartFence gates the start of a placement change.
	ReceiptPlacementStartFence
	// ReceiptErasureStartFence gates destructive offboarding progress.
	ReceiptErasureStartFence
	// ReceiptErasureTerminalIntent gates the terminal tombstone.
	ReceiptErasureTerminalIntent
)

func (k ReceiptKind) String() string {
	switch k {
	case ReceiptTenantBootstrap:
		return "TENANT_BOOTSTRAP"
	case ReceiptLifecycleStartFence:
		return "LIFECYCLE_START_FENCE"
	case ReceiptSecurityNegative:
		return "SECURITY_NEGATIVE"
	case ReceiptPlacementStartFence:
		return "PLACEMENT_START_FENCE"
	case ReceiptErasureStartFence:
		return "ERASURE_START_FENCE"
	case ReceiptErasureTerminalIntent:
		return "ERASURE_TERMINAL_INTENT"
	default:
		return "invalid"
	}
}

// SecurityReceipt is one issued receipt: the scope it was issued in, its
// kind, its position in that tenant's monotonic sequence, and the identity of
// the entry in the independently retained journal.
//
// The scope is on the receipt because sequences are per tenant. Two journals
// count independently, so a receipt from one tenant at a high enough sequence
// would otherwise satisfy another tenant's gate: the sequence check alone
// cannot tell them apart.
//
// It carries no business payload by design. A receipt says that a checkpoint
// was written, not what was in it, which is what lets the journal be retained
// separately from the data it fences.
type SecurityReceipt struct {
	scope    sk.DataScope
	kind     ReceiptKind
	sequence uint64
	identity string
}

// NewSecurityReceipt validates an issued receipt.
func NewSecurityReceipt(scope sk.DataScope, kind ReceiptKind, sequence uint64, identity string) (SecurityReceipt, error) {
	if err := scope.Validate(); err != nil {
		return SecurityReceipt{}, err
	}
	trimmed := strings.TrimSpace(identity)
	if kind.String() == "invalid" || sequence == 0 || trimmed == "" {
		return SecurityReceipt{}, ErrInvalidReceipt
	}
	return SecurityReceipt{scope: scope, kind: kind, sequence: sequence, identity: trimmed}, nil
}

// Scope returns the scope the receipt was issued in. The zero receipt returns
// the unset scope, which fails DataScope.Validate and so matches no scope a
// caller could present.
func (r SecurityReceipt) Scope() sk.DataScope {
	if r.identity == "" {
		return sk.DataScope{}
	}
	return r.scope
}

// Kind returns the receipt family.
func (r SecurityReceipt) Kind() ReceiptKind { return r.kind }

// Sequence returns the receipt's position in the tenant's sequence.
func (r SecurityReceipt) Sequence() uint64 { return r.sequence }

// Identity returns the journal entry identity.
func (r SecurityReceipt) Identity() string { return r.identity }

// IsZero reports whether the receipt was never issued.
func (r SecurityReceipt) IsZero() bool { return r.identity == "" || r.sequence == 0 }

// MaxRequestedTenantLength bounds the raw tenant assertion accepted at the
// edge before it is parsed.
const MaxRequestedTenantLength = 64

// ErrInvalidRequestedTenant rejects a tenant assertion that is absent or not
// a well-formed tenant identifier.
var ErrInvalidRequestedTenant = errors.New("tenantmanagement: invalid requested tenant")

// RequestedTenant is the tenant a caller claims to be acting for: a path
// segment, a header or a token claim, parsed but not yet believed.
//
// It is deliberately a distinct type from TenantScope. A scope says which
// data may be touched and is only ever derived from an admission decision; a
// RequestedTenant says which tenant the caller named. Admission is the step
// that turns the second into the first, and until it has run the assertion
// confers nothing (P-07).
type RequestedTenant struct {
	id sk.TenantId
}

// ParseRequestedTenant parses an asserted tenant identifier. A malformed
// assertion is refused here rather than carried forward as a string.
func ParseRequestedTenant(raw string) (RequestedTenant, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > MaxRequestedTenantLength {
		return RequestedTenant{}, ErrInvalidRequestedTenant
	}
	id, err := sk.ParseTenantId(trimmed)
	if err != nil {
		return RequestedTenant{}, ErrInvalidRequestedTenant
	}
	return RequestedTenant{id: id}, nil
}

// TenantId returns the asserted identifier.
func (r RequestedTenant) TenantId() sk.TenantId { return r.id }

// String returns the asserted identifier as text.
func (r RequestedTenant) String() string { return r.id.String() }

// IsZero reports whether nothing was asserted.
func (r RequestedTenant) IsZero() bool { return r.id.IsZero() }

// LookupScope returns the scope to read this tenant's records under.
//
// It is a lookup key and not authority: admission uses it to load the
// account, membership and placement that decide whether the caller may be
// admitted at all. Nothing but Tenant Management may build a scope this way.
func (r RequestedTenant) LookupScope() (sk.DataScope, error) {
	if r.id.IsZero() {
		return sk.DataScope{}, ErrInvalidRequestedTenant
	}
	return sk.TenantScope(r.id), nil
}

// CellId names one serving cell in a region.
//
// The shared kernel carries placement as a bare string on its admission
// decision, because a consuming context only ever compares it. The typed
// identity lives here, in the context that decides placement, so that the
// aggregates which choose and fence a cell cannot confuse it with any other
// string they hold.
type CellId string

// IsZero reports whether the cell is unset.
func (c CellId) IsZero() bool { return strings.TrimSpace(string(c)) == "" }

// String renders the cell for logs and for the kernel's flattened placement.
func (c CellId) String() string { return string(c) }
