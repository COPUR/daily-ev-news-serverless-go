package domain

import (
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// MaxJournalSubjectLength bounds the aggregate identity an entry names.
const MaxJournalSubjectLength = 128

// entryPrefix namespaces a journal entry identity.
const entryPrefix = "jrn_"

// ErrInvalidJournalEntry rejects an entry without a known transition kind or
// without the identity of the aggregate that changed.
var ErrInvalidJournalEntry = errors.New("tenantmanagement: invalid journal entry")

// TransitionKind names what changed. The set is the one the Pool document
// lists as requiring a journal entry: every lifecycle, membership or grant,
// entitlement, placement or authority, recovery-auth epoch and holding
// registration or closure transition.
type TransitionKind uint8

const (
	// TransitionLifecycle is a TenantAccount lifecycle move.
	TransitionLifecycle TransitionKind = iota + 1
	// TransitionMembership is a membership or grant change.
	TransitionMembership
	// TransitionEntitlement is an entitlement or quota change.
	TransitionEntitlement
	// TransitionPlacement is a placement change.
	TransitionPlacement
	// TransitionAuthority is a writer-authority change.
	TransitionAuthority
	// TransitionRecoveryAuth is an identity-recovery epoch advance.
	TransitionRecoveryAuth
	// TransitionHolding is a data-holding registration or closure.
	TransitionHolding
)

func (k TransitionKind) String() string {
	switch k {
	case TransitionLifecycle:
		return "lifecycle"
	case TransitionMembership:
		return "membership"
	case TransitionEntitlement:
		return "entitlement"
	case TransitionPlacement:
		return "placement"
	case TransitionAuthority:
		return "authority"
	case TransitionRecoveryAuth:
		return "recovery-auth"
	case TransitionHolding:
		return "holding"
	default:
		return "invalid"
	}
}

// RecoveryEntry is one immutable line of the journal: which kind of
// transition happened, to which aggregate, at which position in the tenant's
// sequence.
//
// It has no payload field and never will. The journal is retained
// independently of the data it fences, and has to stay safe to keep after
// that data is erased, so it records that something changed and not what it
// changed to. There are no mutators: an entry is appended, never edited.
type RecoveryEntry struct {
	scope    sk.DataScope
	sequence uint64
	kind     TransitionKind
	subject  string
}

// Scope returns the entry's DataScope.
func (e RecoveryEntry) Scope() sk.DataScope { return e.scope }

// Sequence returns the entry's position in the tenant's journal.
func (e RecoveryEntry) Sequence() uint64 { return e.sequence }

// Kind returns what kind of transition was recorded.
func (e RecoveryEntry) Kind() TransitionKind { return e.kind }

// Subject returns the identity of the aggregate that changed.
func (e RecoveryEntry) Subject() string { return e.subject }

// Identity returns the entry's own identity, derived from its sequence so
// that it is stable without a generator and unique within the tenant.
func (e RecoveryEntry) Identity() string {
	if e.IsZero() {
		return ""
	}
	return entryPrefix + strconv.FormatUint(e.sequence, 10)
}

// IsZero reports whether the entry was never appended.
func (e RecoveryEntry) IsZero() bool { return e.sequence == 0 || e.subject == "" }

// RecoveryJournal is one tenant's append-only sequenced journal. The
// aggregate holds the head — the last sequence written — rather than the
// entries themselves, because the log is storage and the invariant is the
// sequence.
//
// It is the authority for that sequence, which is what makes the account's
// monotonic-receipt rule real. A receipt issued here takes the sequence of
// the entry that recorded the transition, so two receipts can never share one
// and an old receipt can never be replayed against a later gate.
type RecoveryJournal struct {
	scope        sk.DataScope
	lastSequence uint64
}

// OpenRecoveryJournal opens a tenant's journal before anything is written.
func OpenRecoveryJournal(scope sk.DataScope) (RecoveryJournal, error) {
	if err := scope.Validate(); err != nil {
		return RecoveryJournal{}, err
	}
	return RecoveryJournal{scope: scope}, nil
}

// Scope returns the journal's DataScope.
func (j RecoveryJournal) Scope() sk.DataScope { return j.scope }

// TenantScope returns the owning scope in its concrete type.
func (j RecoveryJournal) TenantScope() sk.DataScope { return j.scope }

// LastSequence returns the highest sequence written.
func (j RecoveryJournal) LastSequence() uint64 { return j.lastSequence }

// Append records one transition and returns the new journal head and the
// entry. The sequence advances by exactly one: by more would leave a gap
// nobody can account for, by less would rewrite history.
func (j RecoveryJournal) Append(kind TransitionKind, subject string) (RecoveryJournal, RecoveryEntry, error) {
	if err := j.scope.Validate(); err != nil {
		return RecoveryJournal{}, RecoveryEntry{}, err
	}
	if kind.String() == "invalid" {
		return RecoveryJournal{}, RecoveryEntry{}, ErrInvalidJournalEntry
	}
	trimmed := strings.TrimSpace(subject)
	if trimmed == "" || utf8.RuneCountInString(trimmed) > MaxJournalSubjectLength {
		return RecoveryJournal{}, RecoveryEntry{}, ErrInvalidJournalEntry
	}
	for _, r := range trimmed {
		if r < 0x20 || r == 0x7f {
			return RecoveryJournal{}, RecoveryEntry{}, ErrInvalidJournalEntry
		}
	}
	j.lastSequence++
	return j, RecoveryEntry{
		scope:    j.scope,
		sequence: j.lastSequence,
		kind:     kind,
		subject:  trimmed,
	}, nil
}

// IssueReceipt appends an entry and issues the receipt that fences the
// transition it records. The receipt carries the entry's sequence and
// identity, so a gate can be opened only by a receipt the journal actually
// wrote, and only once.
func (j RecoveryJournal) IssueReceipt(kind TransitionKind, subject string, receiptKind ReceiptKind) (RecoveryJournal, RecoveryEntry, SecurityReceipt, error) {
	if receiptKind.String() == "invalid" {
		return RecoveryJournal{}, RecoveryEntry{}, SecurityReceipt{}, ErrInvalidReceipt
	}
	next, entry, err := j.Append(kind, subject)
	if err != nil {
		return RecoveryJournal{}, RecoveryEntry{}, SecurityReceipt{}, err
	}
	receipt, err := NewSecurityReceipt(j.scope, receiptKind, entry.Sequence(), entry.Identity())
	if err != nil {
		return RecoveryJournal{}, RecoveryEntry{}, SecurityReceipt{}, err
	}
	return next, entry, receipt, nil
}
