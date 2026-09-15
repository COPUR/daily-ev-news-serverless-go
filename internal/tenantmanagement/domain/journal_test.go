package domain

import (
	"errors"
	"strings"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	tt "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func journalOf(t *testing.T) RecoveryJournal {
	t.Helper()
	journal, err := OpenRecoveryJournal(scopeOf(t, tt.TenantA()))
	if err != nil {
		t.Fatal(err)
	}
	return journal
}

func TestOpenRecoveryJournal(t *testing.T) {
	t.Parallel()
	journal := journalOf(t)
	if journal.LastSequence() != 0 {
		t.Fatalf("a new journal has appended nothing, got %d", journal.LastSequence())
	}
	if !journal.Scope().Equal(journal.TenantScope()) {
		t.Fatal("both scope accessors must agree")
	}
	if !journal.Scope().Equal(scopeOf(t, tt.TenantA())) {
		t.Fatal("a journal carries its tenant's scope")
	}
	if _, err := OpenRecoveryJournal(sk.DataScope{}); !errors.Is(err, sk.ErrScopeMissing) {
		t.Fatalf("want ErrInvalidScope, got %v", err)
	}
}

// The sequence advances by exactly one. Not by more, which would leave a gap
// nobody can account for, and not by less, which would rewrite history.
func TestJournalAppendsWithoutGaps(t *testing.T) {
	t.Parallel()
	journal := journalOf(t)

	for expected := uint64(1); expected <= 5; expected++ {
		next, entry, err := journal.Append(TransitionLifecycle, "acc_0000000000000001")
		if err != nil {
			t.Fatal(err)
		}
		if entry.Sequence() != expected {
			t.Fatalf("entry sequence: want %d, got %d", expected, entry.Sequence())
		}
		if next.LastSequence() != expected {
			t.Fatalf("journal sequence: want %d, got %d", expected, next.LastSequence())
		}
		if journal.LastSequence() != expected-1 {
			t.Fatal("Append must not mutate the receiver")
		}
		journal = next
	}
}

// An entry says which kind of transition happened and to which aggregate. It
// says nothing else: there is no payload field, because the journal is
// retained independently of the data it fences and must stay safe to keep
// after that data is erased.
func TestJournalEntryCarriesNoBusinessPayload(t *testing.T) {
	t.Parallel()
	_, entry, err := journalOf(t).Append(TransitionMembership, "  mem_0000000000000001  ")
	if err != nil {
		t.Fatal(err)
	}
	if entry.Kind() != TransitionMembership {
		t.Fatalf("kind: got %v", entry.Kind())
	}
	if entry.Subject() != "mem_0000000000000001" {
		t.Fatalf("subject must be trimmed, got %q", entry.Subject())
	}
	if !entry.Scope().Equal(scopeOf(t, tt.TenantA())) {
		t.Fatal("an entry carries its journal's scope")
	}
	if entry.IsZero() {
		t.Fatal("an appended entry is not zero")
	}
	if !(RecoveryEntry{}).IsZero() {
		t.Fatal("the zero entry is zero")
	}
}

func TestJournalAppendRejectsIncompleteInput(t *testing.T) {
	t.Parallel()
	journal := journalOf(t)

	cases := map[string]struct {
		kind    TransitionKind
		subject string
		want    error
	}{
		"zero kind":        {TransitionKind(0), "acc_1", ErrInvalidJournalEntry},
		"unknown kind":     {TransitionKind(200), "acc_1", ErrInvalidJournalEntry},
		"empty subject":    {TransitionLifecycle, "", ErrInvalidJournalEntry},
		"blank subject":    {TransitionLifecycle, "   ", ErrInvalidJournalEntry},
		"control char":     {TransitionLifecycle, "acc\n1", ErrInvalidJournalEntry},
		"over the maximum": {TransitionLifecycle, strings.Repeat("a", MaxJournalSubjectLength+1), ErrInvalidJournalEntry},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, _, err := journal.Append(tc.kind, tc.subject); !errors.Is(err, tc.want) {
				t.Fatalf("want %v, got %v", tc.want, err)
			}
		})
	}
	if _, _, err := (RecoveryJournal{}).Append(TransitionLifecycle, "acc_1"); !errors.Is(err, sk.ErrScopeMissing) {
		t.Fatalf("zero journal: want ErrInvalidScope, got %v", err)
	}
}

// The journal is what issues a receipt, which is what makes the account's
// monotonic-sequence rule authoritative rather than a convention: a receipt's
// sequence is the sequence of the entry that recorded the transition.
func TestJournalIssuesReceiptsAtItsOwnSequence(t *testing.T) {
	t.Parallel()
	journal := journalOf(t)

	next, entry, receipt, err := journal.IssueReceipt(TransitionLifecycle, "acc_0000000000000001", ReceiptLifecycleStartFence)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Sequence() != entry.Sequence() {
		t.Fatalf("a receipt takes the entry's sequence: %d and %d", receipt.Sequence(), entry.Sequence())
	}
	if receipt.Kind() != ReceiptLifecycleStartFence {
		t.Fatalf("kind: got %v", receipt.Kind())
	}
	if receipt.Identity() != entry.Identity() {
		t.Fatalf("a receipt names its journal entry: %q and %q", receipt.Identity(), entry.Identity())
	}
	if next.LastSequence() != 1 {
		t.Fatalf("issuing appends, got %d", next.LastSequence())
	}
	if journal.LastSequence() != 0 {
		t.Fatal("IssueReceipt must not mutate the receiver")
	}

	// Two receipts never share a sequence, so one can never replay another.
	_, _, second, err := next.IssueReceipt(TransitionLifecycle, "acc_0000000000000001", ReceiptSecurityNegative)
	if err != nil {
		t.Fatal(err)
	}
	if second.Sequence() == receipt.Sequence() {
		t.Fatal("two receipts must not share a sequence")
	}
}

func TestJournalIssueReceiptRejectsAnInvalidReceiptKind(t *testing.T) {
	t.Parallel()
	journal := journalOf(t)
	if _, _, _, err := journal.IssueReceipt(TransitionLifecycle, "acc_1", ReceiptKind(200)); !errors.Is(err, ErrInvalidReceipt) {
		t.Fatalf("want ErrInvalidReceipt, got %v", err)
	}
	if _, _, _, err := journal.IssueReceipt(TransitionKind(0), "acc_1", ReceiptLifecycleStartFence); !errors.Is(err, ErrInvalidJournalEntry) {
		t.Fatalf("want ErrInvalidJournalEntry, got %v", err)
	}
}

// The loop closes: a receipt the journal issued opens the gate it names, and
// a receipt issued for a different gate does not.
func TestJournalIssuedReceiptsOpenTheGateTheyName(t *testing.T) {
	t.Parallel()
	account := provisioning(t)
	active, err := account.Activate()
	if err != nil {
		t.Fatal(err)
	}
	pending, err := active.RequestSuspension()
	if err != nil {
		t.Fatal(err)
	}

	journal := journalOf(t)
	journal, _, wrong, err := journal.IssueReceipt(TransitionLifecycle, "acc_0000000000000001", ReceiptErasureStartFence)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pending.ApplyLifecycleStartFence(wrong); !errors.Is(err, ErrReceiptKindMismatch) {
		t.Fatalf("want ErrReceiptKindMismatch, got %v", err)
	}

	_, _, right, err := journal.IssueReceipt(TransitionLifecycle, "acc_0000000000000001", ReceiptLifecycleStartFence)
	if err != nil {
		t.Fatal(err)
	}
	suspending, err := pending.ApplyLifecycleStartFence(right)
	if err != nil {
		t.Fatalf("the journal's own receipt must open its gate, got %v", err)
	}
	if suspending.LastReceiptSequence() != right.Sequence() {
		t.Fatalf("the account records the journal's sequence, got %d", suspending.LastReceiptSequence())
	}
	// And the earlier receipt is now stale against that account for good.
	pendingAgain, err := suspending.BeginFinalSecurityCheck()
	if err != nil {
		t.Fatal(err)
	}
	stale, err := NewSecurityReceipt(scopeOf(t, tt.TenantA()), ReceiptSecurityNegative, wrong.Sequence(), "rcp_stale")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pendingAgain.ApplySecurityNegative(stale); !errors.Is(err, ErrReceiptOutOfSequence) {
		t.Fatalf("want ErrReceiptOutOfSequence, got %v", err)
	}
}

func TestTransitionKindString(t *testing.T) {
	t.Parallel()
	cases := map[TransitionKind]string{
		TransitionLifecycle:    "lifecycle",
		TransitionMembership:   "membership",
		TransitionEntitlement:  "entitlement",
		TransitionPlacement:    "placement",
		TransitionAuthority:    "authority",
		TransitionRecoveryAuth: "recovery-auth",
		TransitionHolding:      "holding",
		TransitionKind(0):      "invalid",
		TransitionKind(200):    "invalid",
	}
	for kind, want := range cases {
		if got := kind.String(); got != want {
			t.Errorf("kind %d: want %q, got %q", kind, want, got)
		}
	}
}
