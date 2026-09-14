package domain

import (
	"errors"
	"strings"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Errors for the terminal path.
var (
	// ErrInvalidExportRun rejects an export run without an identity or a
	// frozen set.
	ErrInvalidExportRun = errors.New("tenantmanagement: invalid export run")
	// ErrExportRunNotOpen rejects a transition on a finished export run.
	ErrExportRunNotOpen = errors.New("tenantmanagement: export run is not open")
	// ErrNotInFrozenSet rejects an acknowledgement for a holding the run did
	// not freeze.
	ErrNotInFrozenSet = errors.New("tenantmanagement: holding is not in the frozen set")
	// ErrAcknowledgementsOutstanding rejects completion while any frozen
	// holding has not acknowledged.
	ErrAcknowledgementsOutstanding = errors.New("tenantmanagement: acknowledgements are outstanding")
	// ErrInvalidErasureEntry rejects an entry without a known kind or a
	// subject.
	ErrInvalidErasureEntry = errors.New("tenantmanagement: invalid erasure entry")
	// ErrErasureRecordTombstoned rejects any append after the tombstone.
	ErrErasureRecordTombstoned = errors.New("tenantmanagement: erasure record is tombstoned")
	// ErrInvalidOffboardingRun rejects a run without an identity, a frozen
	// set or a manifest reference.
	ErrInvalidOffboardingRun = errors.New("tenantmanagement: invalid offboarding run")
	// ErrOffboardingRunNotOpen rejects a transition on a finished run.
	ErrOffboardingRunNotOpen = errors.New("tenantmanagement: offboarding run is not open")
	// ErrLegalHoldUndecided rejects completion before the legal-hold
	// decision, and a decision of "undecided".
	ErrLegalHoldUndecided = errors.New("tenantmanagement: legal hold is undecided")
	// ErrLegalHoldAlreadyDecided rejects changing the decision.
	ErrLegalHoldAlreadyDecided = errors.New("tenantmanagement: legal hold is already decided")
	// ErrLegalHoldApplies rejects erasing anything while a hold applies.
	ErrLegalHoldApplies = errors.New("tenantmanagement: legal hold applies")
)

// parsePrefixedId validates the repository's opaque identity grammar for a
// given prefix: the prefix, an underscore and sixteen lowercase alphanumerics.
func parsePrefixedId(raw, prefix string) (string, bool) {
	value := strings.TrimSpace(raw)
	body, found := strings.CutPrefix(value, prefix+"_")
	if !found || len(body) != reservationIdBodyLength {
		return "", false
	}
	for _, r := range body {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9':
		default:
			return "", false
		}
	}
	return value, true
}

// ExportRunId is the identity of one export run.
type ExportRunId struct{ value string }

// ParseExportRunId validates an export run identity.
func ParseExportRunId(raw string) (ExportRunId, error) {
	value, ok := parsePrefixedId(raw, "exp")
	if !ok {
		return ExportRunId{}, ErrInvalidExportRun
	}
	return ExportRunId{value: value}, nil
}

// String returns the identity.
func (i ExportRunId) String() string { return i.value }

// IsZero reports whether the identity was never parsed.
func (i ExportRunId) IsZero() bool { return i.value == "" }

// OffboardingRunId is the identity of one offboarding run.
type OffboardingRunId struct{ value string }

// ParseOffboardingRunId validates an offboarding run identity.
func ParseOffboardingRunId(raw string) (OffboardingRunId, error) {
	value, ok := parsePrefixedId(raw, "off")
	if !ok {
		return OffboardingRunId{}, ErrInvalidOffboardingRun
	}
	return OffboardingRunId{value: value}, nil
}

// String returns the identity.
func (i OffboardingRunId) String() string { return i.value }

// IsZero reports whether the identity was never parsed.
func (i OffboardingRunId) IsZero() bool { return i.value == "" }

// ManifestRef names an immutable export or erasure manifest. It is a
// reference: the manifest itself is an object elsewhere, and this aggregate
// records that it exists rather than what is in it.
type ManifestRef struct{ value string }

// ParseManifestRef canonicalises and validates a manifest reference.
func ParseManifestRef(raw string) (ManifestRef, error) {
	value, ok := parseSlug(raw, maxNameLength)
	if !ok {
		return ManifestRef{}, ErrInvalidOffboardingRun
	}
	return ManifestRef{value: value}, nil
}

// String returns the canonical reference.
func (m ManifestRef) String() string { return m.value }

// IsZero reports whether the reference was never parsed.
func (m ManifestRef) IsZero() bool { return m.value == "" }

// ExportRunState is where an export run stands.
type ExportRunState uint8

const (
	// ExportUnknown is the zero value.
	ExportUnknown ExportRunState = iota
	// ExportFrozen is collecting acknowledgements against its frozen set.
	ExportFrozen
	// ExportCompleted has every acknowledgement and is terminal.
	ExportCompleted
	// ExportFailed is terminal and exported nothing further.
	ExportFailed
)

func (s ExportRunState) String() string {
	switch s {
	case ExportFrozen:
		return "frozen"
	case ExportCompleted:
		return "completed"
	case ExportFailed:
		return "failed"
	default:
		return "unknown"
	}
}

// TenantExportRun is one export over a frozen set of registered holdings.
//
// It is export-only. There is no transition on this aggregate to erasure,
// cleanup, a tombstone or offboarding completion, and that absence is the
// enforcement: an export that completed cannot be mistaken for, or turned
// into, an erasure that did not happen.
type TenantExportRun struct {
	scope        sk.DataScope
	id           ExportRunId
	frozen       []HoldingKey
	acknowledged []HoldingKey
	state        ExportRunState
}

// StartExportRun freezes the set at construction. The set never grows.
func StartExportRun(scope sk.DataScope, id ExportRunId, frozen []HoldingKey) (TenantExportRun, error) {
	if err := scope.Validate(); err != nil {
		return TenantExportRun{}, err
	}
	if id.IsZero() || len(frozen) == 0 {
		return TenantExportRun{}, ErrInvalidExportRun
	}
	copied, err := copyKeys(frozen, ErrInvalidExportRun)
	if err != nil {
		return TenantExportRun{}, err
	}
	return TenantExportRun{scope: scope, id: id, frozen: copied, state: ExportFrozen}, nil
}

// Scope returns the run's DataScope.
func (r TenantExportRun) Scope() sk.DataScope { return r.scope }

// TenantScope returns the owning scope in its concrete type.
func (r TenantExportRun) TenantScope() sk.DataScope { return r.scope }

// Id returns the run identity.
func (r TenantExportRun) Id() ExportRunId { return r.id }

// State returns where the run stands.
func (r TenantExportRun) State() ExportRunState { return r.state }

// FrozenSet returns a copy of the holdings the run covers.
func (r TenantExportRun) FrozenSet() []HoldingKey { return append([]HoldingKey(nil), r.frozen...) }

// Outstanding returns the frozen holdings that have not acknowledged.
func (r TenantExportRun) Outstanding() []HoldingKey { return outstanding(r.frozen, r.acknowledged) }

// Acknowledge records one holding's export acknowledgement. It is idempotent,
// because the acknowledgement arrives at least once, and it may only name a
// holding the run froze.
func (r TenantExportRun) Acknowledge(key HoldingKey) (TenantExportRun, error) {
	if r.state != ExportFrozen {
		return TenantExportRun{}, ErrExportRunNotOpen
	}
	next, err := acknowledge(r.frozen, r.acknowledged, key)
	if err != nil {
		return TenantExportRun{}, err
	}
	r.acknowledged = next
	return r, nil
}

// Complete ends the run once every frozen holding has acknowledged.
func (r TenantExportRun) Complete() (TenantExportRun, error) {
	if r.state != ExportFrozen {
		return TenantExportRun{}, ErrExportRunNotOpen
	}
	if len(r.Outstanding()) > 0 {
		return TenantExportRun{}, ErrAcknowledgementsOutstanding
	}
	r.state = ExportCompleted
	return r, nil
}

// Fail ends the run without completing the export.
func (r TenantExportRun) Fail() (TenantExportRun, error) {
	if r.state != ExportFrozen {
		return TenantExportRun{}, ErrExportRunNotOpen
	}
	r.state = ExportFailed
	return r, nil
}

// ErasureEntryKind names what one erasure-record line records.
type ErasureEntryKind uint8

const (
	// ErasureLegalHold records a legal-hold decision.
	ErasureLegalHold ErasureEntryKind = iota + 1
	// ErasureDeletion records a deletion.
	ErasureDeletion
	// ErasureRecovery records an independently retained recovery entry.
	ErasureRecovery
	// ErasureTombstone is the unique terminal line.
	ErasureTombstone
)

func (k ErasureEntryKind) String() string {
	switch k {
	case ErasureLegalHold:
		return "legal-hold"
	case ErasureDeletion:
		return "deletion"
	case ErasureRecovery:
		return "recovery"
	case ErasureTombstone:
		return "tombstone"
	default:
		return "invalid"
	}
}

// ErasureEntry is one immutable line of a tenant's erasure record.
type ErasureEntry struct {
	scope    sk.DataScope
	sequence uint64
	kind     ErasureEntryKind
	subject  string
}

// Scope returns the entry's DataScope.
func (e ErasureEntry) Scope() sk.DataScope { return e.scope }

// Sequence returns the entry's position in the record.
func (e ErasureEntry) Sequence() uint64 { return e.sequence }

// Kind returns what the entry records.
func (e ErasureEntry) Kind() ErasureEntryKind { return e.kind }

// Subject returns the identity the entry is about.
func (e ErasureEntry) Subject() string { return e.subject }

// TenantErasureRecord is a tenant's append-only erasure record: its
// reservation, its sequenced legal-hold, deletion and recovery entries, and
// its unique terminal tombstone.
//
// The reservation exists only after the tenant's own bootstrap receipt, since
// there is nothing to erase before the tenant exists. The tombstone is
// appended rather than written over anything, and nothing follows it: history
// is added to and never rewritten.
type TenantErasureRecord struct {
	scope        sk.DataScope
	lastSequence uint64
	tombstoned   bool
}

// ReserveErasureRecord opens a tenant's erasure record against its bootstrap
// receipt.
func ReserveErasureRecord(scope sk.DataScope, bootstrap SecurityReceipt) (TenantErasureRecord, error) {
	if err := scope.Validate(); err != nil {
		return TenantErasureRecord{}, err
	}
	if bootstrap.IsZero() {
		return TenantErasureRecord{}, ErrInvalidReceipt
	}
	if bootstrap.Kind() != ReceiptTenantBootstrap {
		return TenantErasureRecord{}, ErrReceiptKindMismatch
	}
	if !bootstrap.Scope().Equal(scope) {
		return TenantErasureRecord{}, ErrReceiptScopeMismatch
	}
	return TenantErasureRecord{scope: scope}, nil
}

// Scope returns the record's DataScope.
func (r TenantErasureRecord) Scope() sk.DataScope { return r.scope }

// TenantScope returns the owning scope in its concrete type.
func (r TenantErasureRecord) TenantScope() sk.DataScope { return r.scope }

// LastSequence returns the highest sequence appended.
func (r TenantErasureRecord) LastSequence() uint64 { return r.lastSequence }

// IsTombstoned reports whether the terminal line has been appended.
func (r TenantErasureRecord) IsTombstoned() bool { return r.tombstoned }

// Append adds one line. Nothing may be appended after the tombstone.
func (r TenantErasureRecord) Append(kind ErasureEntryKind, subject string) (TenantErasureRecord, ErasureEntry, error) {
	if kind == ErasureTombstone {
		return TenantErasureRecord{}, ErasureEntry{}, ErrInvalidErasureEntry
	}
	return r.append(kind, subject)
}

// Tombstone appends the unique terminal line against the terminal-intent
// receipt. It is appended, not written over, and it may happen once.
func (r TenantErasureRecord) Tombstone(receipt SecurityReceipt) (TenantErasureRecord, ErasureEntry, error) {
	if r.tombstoned {
		return TenantErasureRecord{}, ErasureEntry{}, ErrErasureRecordTombstoned
	}
	if receipt.IsZero() {
		return TenantErasureRecord{}, ErasureEntry{}, ErrInvalidReceipt
	}
	if receipt.Kind() != ReceiptErasureTerminalIntent {
		return TenantErasureRecord{}, ErasureEntry{}, ErrReceiptKindMismatch
	}
	if !receipt.Scope().Equal(r.scope) {
		return TenantErasureRecord{}, ErasureEntry{}, ErrReceiptScopeMismatch
	}
	next, entry, err := r.append(ErasureTombstone, receipt.Identity())
	if err != nil {
		return TenantErasureRecord{}, ErasureEntry{}, err
	}
	next.tombstoned = true
	return next, entry, nil
}

func (r TenantErasureRecord) append(kind ErasureEntryKind, subject string) (TenantErasureRecord, ErasureEntry, error) {
	if err := r.scope.Validate(); err != nil {
		return TenantErasureRecord{}, ErasureEntry{}, err
	}
	if r.tombstoned {
		return TenantErasureRecord{}, ErasureEntry{}, ErrErasureRecordTombstoned
	}
	if kind.String() == "invalid" {
		return TenantErasureRecord{}, ErasureEntry{}, ErrInvalidErasureEntry
	}
	trimmed := strings.TrimSpace(subject)
	if trimmed == "" || len(trimmed) > MaxJournalSubjectLength {
		return TenantErasureRecord{}, ErasureEntry{}, ErrInvalidErasureEntry
	}
	r.lastSequence++
	return r, ErasureEntry{scope: r.scope, sequence: r.lastSequence, kind: kind, subject: trimmed}, nil
}

// LegalHoldDecision is whether anything in an offboarding run must be kept.
type LegalHoldDecision uint8

const (
	// LegalHoldUndecided is the zero value: not yet decided.
	LegalHoldUndecided LegalHoldDecision = iota
	// LegalHoldNone means nothing is held and erasure may proceed.
	LegalHoldNone
	// LegalHoldApplies means nothing may be erased.
	LegalHoldApplies
)

func (d LegalHoldDecision) String() string {
	switch d {
	case LegalHoldUndecided:
		return "undecided"
	case LegalHoldNone:
		return "none"
	case LegalHoldApplies:
		return "applies"
	default:
		return "unknown"
	}
}

// OffboardingState is where an offboarding run stands.
type OffboardingState uint8

const (
	// OffboardingUnknown is the zero value.
	OffboardingUnknown OffboardingState = iota
	// OffboardingFrozen is collecting decisions and acknowledgements.
	OffboardingFrozen
	// OffboardingCompleted is terminal.
	OffboardingCompleted
	// OffboardingFailed is terminal.
	OffboardingFailed
)

func (s OffboardingState) String() string {
	switch s {
	case OffboardingFrozen:
		return "frozen"
	case OffboardingCompleted:
		return "completed"
	case OffboardingFailed:
		return "failed"
	default:
		return "unknown"
	}
}

// TenantOffboardingRun coordinates a tenant's offboarding over a frozen set
// of registered holdings: the export and erasure acknowledgements against
// them, one legal-hold decision, and the immutable manifest references the
// work produced.
//
// It coordinates and does not touch. It holds holding keys and manifest
// references and nothing else, so there is no path from this aggregate to a
// tenant's business data — which is what lets it be run by a process that has
// no business permissions at all.
type TenantOffboardingRun struct {
	scope     sk.DataScope
	id        OffboardingRunId
	frozen    []HoldingKey
	exported  []HoldingKey
	erased    []HoldingKey
	manifests []ManifestRef
	legalHold LegalHoldDecision
	state     OffboardingState
}

// StartOffboardingRun freezes the set at construction.
func StartOffboardingRun(scope sk.DataScope, id OffboardingRunId, frozen []HoldingKey) (TenantOffboardingRun, error) {
	if err := scope.Validate(); err != nil {
		return TenantOffboardingRun{}, err
	}
	if id.IsZero() || len(frozen) == 0 {
		return TenantOffboardingRun{}, ErrInvalidOffboardingRun
	}
	copied, err := copyKeys(frozen, ErrInvalidOffboardingRun)
	if err != nil {
		return TenantOffboardingRun{}, err
	}
	return TenantOffboardingRun{scope: scope, id: id, frozen: copied, state: OffboardingFrozen}, nil
}

// Scope returns the run's DataScope.
func (r TenantOffboardingRun) Scope() sk.DataScope { return r.scope }

// TenantScope returns the owning scope in its concrete type.
func (r TenantOffboardingRun) TenantScope() sk.DataScope { return r.scope }

// Id returns the run identity.
func (r TenantOffboardingRun) Id() OffboardingRunId { return r.id }

// State returns where the run stands.
func (r TenantOffboardingRun) State() OffboardingState { return r.state }

// LegalHold returns the decision, or undecided.
func (r TenantOffboardingRun) LegalHold() LegalHoldDecision { return r.legalHold }

// FrozenSet returns a copy of the holdings the run covers.
func (r TenantOffboardingRun) FrozenSet() []HoldingKey { return append([]HoldingKey(nil), r.frozen...) }

// Manifests returns a copy of the manifest references recorded.
func (r TenantOffboardingRun) Manifests() []ManifestRef {
	return append([]ManifestRef(nil), r.manifests...)
}

// DecideLegalHold records the decision once. Repeating the same decision is a
// no-op; a different one is a conflict, because one run cannot be both held
// and not held.
func (r TenantOffboardingRun) DecideLegalHold(decision LegalHoldDecision) (TenantOffboardingRun, error) {
	if r.state != OffboardingFrozen {
		return TenantOffboardingRun{}, ErrOffboardingRunNotOpen
	}
	if decision != LegalHoldNone && decision != LegalHoldApplies {
		return TenantOffboardingRun{}, ErrLegalHoldUndecided
	}
	if r.legalHold != LegalHoldUndecided {
		if r.legalHold != decision {
			return TenantOffboardingRun{}, ErrLegalHoldAlreadyDecided
		}
		return r, nil
	}
	r.legalHold = decision
	return r, nil
}

// AcknowledgeExport records that one frozen holding has been exported.
func (r TenantOffboardingRun) AcknowledgeExport(key HoldingKey) (TenantOffboardingRun, error) {
	if r.state != OffboardingFrozen {
		return TenantOffboardingRun{}, ErrOffboardingRunNotOpen
	}
	next, err := acknowledge(r.frozen, r.exported, key)
	if err != nil {
		return TenantOffboardingRun{}, err
	}
	r.exported = next
	return r, nil
}

// AcknowledgeErasure records that one frozen holding has been erased. Nothing
// may be erased while a legal hold applies.
func (r TenantOffboardingRun) AcknowledgeErasure(key HoldingKey) (TenantOffboardingRun, error) {
	if r.state != OffboardingFrozen {
		return TenantOffboardingRun{}, ErrOffboardingRunNotOpen
	}
	if r.legalHold == LegalHoldApplies {
		return TenantOffboardingRun{}, ErrLegalHoldApplies
	}
	next, err := acknowledge(r.frozen, r.erased, key)
	if err != nil {
		return TenantOffboardingRun{}, err
	}
	r.erased = next
	return r, nil
}

// AddManifest records an immutable manifest reference. Repeating one is not a
// second manifest.
func (r TenantOffboardingRun) AddManifest(ref ManifestRef) (TenantOffboardingRun, error) {
	if r.state != OffboardingFrozen {
		return TenantOffboardingRun{}, ErrOffboardingRunNotOpen
	}
	if ref.IsZero() {
		return TenantOffboardingRun{}, ErrInvalidOffboardingRun
	}
	for _, existing := range r.manifests {
		if existing == ref {
			return r, nil
		}
	}
	r.manifests = append(append([]ManifestRef(nil), r.manifests...), ref)
	return r, nil
}

// Complete ends the run. It needs the legal-hold decision, every frozen
// holding exported, and — unless a hold applies — every one erased.
func (r TenantOffboardingRun) Complete() (TenantOffboardingRun, error) {
	if r.state != OffboardingFrozen {
		return TenantOffboardingRun{}, ErrOffboardingRunNotOpen
	}
	if r.legalHold == LegalHoldUndecided {
		return TenantOffboardingRun{}, ErrLegalHoldUndecided
	}
	if len(outstanding(r.frozen, r.exported)) > 0 {
		return TenantOffboardingRun{}, ErrAcknowledgementsOutstanding
	}
	if r.legalHold == LegalHoldNone && len(outstanding(r.frozen, r.erased)) > 0 {
		return TenantOffboardingRun{}, ErrAcknowledgementsOutstanding
	}
	r.state = OffboardingCompleted
	return r, nil
}

// Fail ends the run without completing it.
func (r TenantOffboardingRun) Fail() (TenantOffboardingRun, error) {
	if r.state != OffboardingFrozen {
		return TenantOffboardingRun{}, ErrOffboardingRunNotOpen
	}
	r.state = OffboardingFailed
	return r, nil
}

// copyKeys validates and copies a frozen set, so a caller cannot widen it
// after construction.
func copyKeys(keys []HoldingKey, invalid error) ([]HoldingKey, error) {
	out := make([]HoldingKey, 0, len(keys))
	for _, key := range keys {
		if key.participant.IsZero() || key.location.IsZero() || key.purpose.String() == "invalid" {
			return nil, invalid
		}
		out = append(out, key)
	}
	return out, nil
}

// acknowledge records one key against a frozen set, idempotently.
func acknowledge(frozen, already []HoldingKey, key HoldingKey) ([]HoldingKey, error) {
	found := false
	for _, candidate := range frozen {
		if candidate.Equal(key) {
			found = true
			break
		}
	}
	if !found {
		return nil, ErrNotInFrozenSet
	}
	for _, candidate := range already {
		if candidate.Equal(key) {
			return already, nil
		}
	}
	return append(append([]HoldingKey(nil), already...), key), nil
}

// outstanding returns the frozen keys not yet acknowledged.
func outstanding(frozen, acknowledged []HoldingKey) []HoldingKey {
	out := make([]HoldingKey, 0, len(frozen))
	for _, key := range frozen {
		seen := false
		for _, candidate := range acknowledged {
			if candidate.Equal(key) {
				seen = true
				break
			}
		}
		if !seen {
			out = append(out, key)
		}
	}
	return out
}
