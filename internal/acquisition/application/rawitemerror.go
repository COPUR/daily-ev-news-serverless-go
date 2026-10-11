package application

// RawItemStoreError is a RawItemStore's failure, in this context's own words.
//
// It follows FetchError: an adapter reports what went wrong on its side with a
// reason from a closed set, and the use case decides what that means for the
// run. The reason and its fixed detail are what a log line carries. The cause
// is kept for errors.Is and errors.As and never rendered, because a storage
// error's text names the object it failed on, and the object's name carries
// the tenant and the raw item id (P-25, NFR-OBS-001; N-67).
type RawItemStoreError struct {
	Reason RawItemStoreReason
	cause  error
}

// RawItemStoreReason is the closed set of ways a raw item store fails.
type RawItemStoreReason string

const (
	// RawItemUnsafeIdentifier is an identifier that would not stay inside its
	// tenant's partition. The identifier grammars already forbid that, so
	// reaching it is a defect on the calling side.
	RawItemUnsafeIdentifier RawItemStoreReason = "raw_item_unsafe_identifier"
	// RawItemWriteFailed is a body the store could not write or commit.
	RawItemWriteFailed RawItemStoreReason = "raw_item_write_failed"
	// RawItemReadFailed is a body the store could not read back.
	RawItemReadFailed RawItemStoreReason = "raw_item_read_failed"
	// RawItemUnreadable is a stored object that is not a stored item: it does
	// not decode, or it carries no usable hash.
	RawItemUnreadable RawItemStoreReason = "raw_item_unreadable"
	// RawItemHashMismatch is a body that does not hash to the value its
	// receipt carries, at the write or at the read.
	RawItemHashMismatch RawItemStoreReason = "raw_item_hash_mismatch"
)

var rawItemStoreDetails = map[RawItemStoreReason]string{
	RawItemUnsafeIdentifier: "an identifier would not stay inside its tenant's partition",
	RawItemWriteFailed:      "the body could not be written to the raw item store",
	RawItemReadFailed:       "the body could not be read from the raw item store",
	RawItemUnreadable:       "the stored object is not a stored raw item",
	RawItemHashMismatch:     "the stored body does not match the hash its receipt carries",
}

// NewRawItemStoreError builds a store failure around its cause.
func NewRawItemStoreError(reason RawItemStoreReason, cause error) *RawItemStoreError {
	return &RawItemStoreError{Reason: reason, cause: cause}
}

// Detail is the reason's fixed sentence, which is why a log may carry it.
func (e *RawItemStoreError) Detail() string {
	if detail, ok := rawItemStoreDetails[e.Reason]; ok {
		return detail
	}
	return "the raw item store failed"
}

// Error is for errors.Is and a debugger, never for a log line: it appends
// the cause's text.
func (e *RawItemStoreError) Error() string {
	if e.cause == nil {
		return "acquisition: " + string(e.Reason) + ": " + e.Detail()
	}
	return "acquisition: " + string(e.Reason) + ": " + e.Detail() + ": " + e.cause.Error()
}

// Is matches on the reason, so a sentinel such as ErrRawItemHashMismatch
// still answers errors.Is for a failure built around a cause.
func (e *RawItemStoreError) Is(target error) bool {
	other, ok := target.(*RawItemStoreError)
	return ok && other.Reason == e.Reason
}

// Unwrap exposes the cause to errors.Is and errors.As, not to a log.
func (e *RawItemStoreError) Unwrap() error { return e.cause }
