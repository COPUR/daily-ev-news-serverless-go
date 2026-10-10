package application

import (
	"errors"
	"strings"
	"testing"
)

// Detail is what a log line carries, so each reason has a fixed sentence and
// an undeclared reason has a fixed fallback rather than its own text.
func TestRawItemStoreErrorDetailIsFixedText(t *testing.T) {
	cases := map[RawItemStoreReason]string{
		RawItemUnsafeIdentifier:            "an identifier would not stay inside its tenant's partition",
		RawItemWriteFailed:                 "the body could not be written to the raw item store",
		RawItemReadFailed:                  "the body could not be read from the raw item store",
		RawItemUnreadable:                  "the stored object is not a stored raw item",
		RawItemHashMismatch:                "the stored body does not match the hash its receipt carries",
		RawItemStoreReason("made_up_text"): "the raw item store failed",
	}
	for reason, want := range cases {
		t.Run(string(reason), func(t *testing.T) {
			if got := NewRawItemStoreError(reason, nil).Detail(); got != want {
				t.Errorf("Detail() = %q, want %q", got, want)
			}
		})
	}
}

// The sentinel and a failure built around a cause match by reason, so a
// caller testing errors.Is(err, ErrRawItemHashMismatch) is unaffected by the
// type change; a different reason does not match. The cause stays reachable.
func TestRawItemStoreErrorMatchesByReasonAndKeepsItsCause(t *testing.T) {
	cause := errors.New("open /var/raw/tnt_01JBQZ3F7K29QD8M4XZ6B1VN5H/raw_0000000000000000000001.json: no such file")
	withCause := NewRawItemStoreError(RawItemHashMismatch, cause)

	if !errors.Is(withCause, ErrRawItemHashMismatch) {
		t.Error("a hash mismatch with a cause does not match the sentinel")
	}
	if errors.Is(NewRawItemStoreError(RawItemReadFailed, cause), ErrRawItemHashMismatch) {
		t.Error("a read failure matches the hash-mismatch sentinel")
	}
	if !errors.Is(withCause, cause) {
		t.Error("errors.Is cannot reach the cause")
	}
	if strings.Contains(withCause.Detail(), "tnt_") || !strings.Contains(withCause.Error(), "no such file") {
		t.Errorf("Detail() = %q, Error() = %q", withCause.Detail(), withCause.Error())
	}
	if got := ErrRawItemHashMismatch.Error(); got != "acquisition: raw_item_hash_mismatch: the stored body does not match the hash its receipt carries" {
		t.Errorf("sentinel Error() = %q", got)
	}
}
