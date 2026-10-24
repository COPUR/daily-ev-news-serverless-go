package application

import (
	"errors"
	"strings"
	"testing"
)

// Detail is what a log line carries, so every reason has a fixed sentence and
// an undeclared reason a fixed fallback rather than its own text.
func TestStoreErrorDetailIsFixedText(t *testing.T) {
	for reason, want := range storeDetails {
		if got := NewStoreError(reason, nil).Detail(); got != want || got == "" {
			t.Errorf("%s: Detail() = %q, want %q", reason, got, want)
		}
	}
	if got := NewStoreError(StoreReason("made_up_text"), nil).Detail(); got != "the tenant management store failed" {
		t.Errorf("an undeclared reason renders %q", got)
	}
	if len(storeDetails) != 9 {
		t.Errorf("%d reasons have a detail, want the 9 declared", len(storeDetails))
	}
}

// A failure built around a cause matches a sentinel of the same reason and
// no other, keeps the cause reachable, and never puts the cause in Detail.
func TestStoreErrorMatchesByReasonAndKeepsItsCause(t *testing.T) {
	cause := errors.New("TENANT#tnt_01JBQZ3F7K29QD8M4XZ6B1VN5H does not decode")
	failure := NewStoreError(StoreRecordInvalid, cause)
	if !errors.Is(failure, NewStoreError(StoreRecordInvalid, nil)) || errors.Is(failure, NewStoreError(StoreRecordScope, nil)) {
		t.Error("Is does not match on the reason alone")
	}
	if !errors.Is(failure, cause) {
		t.Error("errors.Is cannot reach the cause")
	}
	if strings.Contains(failure.Detail(), "tnt_") || !strings.Contains(failure.Error(), "does not decode") {
		t.Errorf("Detail() = %q, Error() = %q", failure.Detail(), failure.Error())
	}
	var asApp *Error
	if errors.As(error(failure), &asApp) {
		t.Error("a StoreError reads as an application.Error, which statusFor would map to a caller's status")
	}
}
