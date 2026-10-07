package application

// StoreError is a Tenant Management store's failure, in this context's own
// words: the repositories declared in admission.go, and the provisioning,
// termination and administration stores, fail in one closed vocabulary.
//
// Every reason here is a defect on this side, never an answer about a tenant:
// a missing record is ErrTenantNotFound or ErrMembershipNotFound, and a scope
// that does not match is ErrScopeMismatch. A StoreError is therefore an
// internal error to a caller, and its reason and fixed detail are what the log
// carries (P-25, NFR-OBS-001; N-67). A cause, when there is one, is kept for
// errors.Is and errors.As and never rendered.
type StoreError struct {
	Reason StoreReason
	cause  error
}

// StoreReason is the closed set of ways a Tenant Management store fails.
type StoreReason string

const (
	// StoreUnscoped is an operation on a scope nobody set: a forgotten scope
	// parameter, never an absent record the caller may create.
	StoreUnscoped StoreReason = "tenantmanagement_store_unscoped"
	// StorePlatformScope is the platform scope where a tenant scope is
	// required. The platform has no AUTH partition.
	StorePlatformScope StoreReason = "tenantmanagement_store_platform_scope"
	// StoreUnkeyable is an identity that cannot be a key segment.
	StoreUnkeyable StoreReason = "tenantmanagement_store_unkeyable"
	// StoreKeyNotBuilt is a zero key, which must not address the empty
	// partition.
	StoreKeyNotBuilt StoreReason = "tenantmanagement_store_key_not_built"
	// StoreRecordInvalid is a stored item that does not decode into the
	// record its key promises.
	StoreRecordInvalid StoreReason = "tenantmanagement_store_record_invalid"
	// StoreRecordScope is a stored record that names another tenant than the
	// partition that held it.
	StoreRecordScope StoreReason = "tenantmanagement_store_record_scope"
	// StoreNoReservation is a terminal transaction for a tenant id that holds
	// no never-reuse reservation.
	StoreNoReservation StoreReason = "tenantmanagement_store_no_reservation"
	// StoreInventoryEntryInvalid is an inventory entry that does not describe
	// the item it points at.
	StoreInventoryEntryInvalid StoreReason = "tenantmanagement_store_inventory_entry_invalid"
	// StoreAllowlistEntryBlank is an allowlist entry that names no service or
	// no command family, which would bind nothing, or everything.
	StoreAllowlistEntryBlank StoreReason = "tenantmanagement_store_allowlist_entry_blank"
)

var storeDetails = map[StoreReason]string{
	StoreUnscoped:              "no data scope was supplied",
	StorePlatformScope:         "the platform scope has no tenant partition",
	StoreUnkeyable:             "the identity cannot be rendered as a key segment",
	StoreKeyNotBuilt:           "a key was never built",
	StoreRecordInvalid:         "a stored item does not hold the record its key promises",
	StoreRecordScope:           "a stored record names another tenant than its partition",
	StoreNoReservation:         "the tenant id holds no never-reuse reservation",
	StoreInventoryEntryInvalid: "an inventory entry does not describe its base item",
	StoreAllowlistEntryBlank:   "an allowlist entry names a service and a command family",
}

// NewStoreError builds a store failure around its cause, which may be nil.
func NewStoreError(reason StoreReason, cause error) *StoreError {
	return &StoreError{Reason: reason, cause: cause}
}

// Detail is the reason's fixed sentence, which is why a log may carry it.
func (e *StoreError) Detail() string {
	if detail, ok := storeDetails[e.Reason]; ok {
		return detail
	}
	return "the tenant management store failed"
}

// Error is for errors.Is and a debugger, never for a log line: it appends
// the cause's text.
func (e *StoreError) Error() string {
	if e.cause == nil {
		return "tenantmanagement: " + string(e.Reason) + ": " + e.Detail()
	}
	return "tenantmanagement: " + string(e.Reason) + ": " + e.Detail() + ": " + e.cause.Error()
}

// Is matches on the reason, so a sentinel built from it still answers
// errors.Is for a failure built around a cause.
func (e *StoreError) Is(target error) bool {
	other, ok := target.(*StoreError)
	return ok && other.Reason == e.Reason
}

// Unwrap exposes the cause to errors.Is and errors.As, not to a log.
func (e *StoreError) Unwrap() error { return e.cause }
