package domain

import (
	"errors"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	tt "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func holdingKeys(t *testing.T) []HoldingKey {
	t.Helper()
	return []HoldingKey{
		holdingOf(t, HoldingAuthoritative).Key(),
		holdingOf(t, HoldingShadow).Key(),
	}
}

func mustExportRunId(t *testing.T, raw string) ExportRunId {
	t.Helper()
	id, err := ParseExportRunId(raw)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func mustOffboardingRunId(t *testing.T, raw string) OffboardingRunId {
	t.Helper()
	id, err := ParseOffboardingRunId(raw)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func mustManifest(t *testing.T, raw string) ManifestRef {
	t.Helper()
	ref, err := ParseManifestRef(raw)
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

func exportRunOf(t *testing.T) TenantExportRun {
	t.Helper()
	run, err := StartExportRun(scopeOf(t, tt.TenantA()), mustExportRunId(t, "exp_0000000000000001"), holdingKeys(t))
	if err != nil {
		t.Fatal(err)
	}
	return run
}

func bootstrapReceipt(t *testing.T, tenant sk.TenantId) SecurityReceipt {
	t.Helper()
	journal, err := OpenRecoveryJournal(scopeOf(t, tenant))
	if err != nil {
		t.Fatal(err)
	}
	_, _, receipt, err := journal.IssueReceipt(TransitionLifecycle, "acc_0000000000000001", ReceiptTenantBootstrap)
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func terminalReceipt(t *testing.T, tenant sk.TenantId, sequence uint64) SecurityReceipt {
	t.Helper()
	receipt, err := NewSecurityReceipt(scopeOf(t, tenant), ReceiptErasureTerminalIntent, sequence, "rcp_terminal")
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func TestIdentifierParsing(t *testing.T) {
	t.Parallel()
	if mustExportRunId(t, "  exp_0000000000000001 ").String() != "exp_0000000000000001" {
		t.Fatal("an export run id is trimmed")
	}
	if mustOffboardingRunId(t, " off_0000000000000001 ").String() != "off_0000000000000001" {
		t.Fatal("an offboarding run id is trimmed")
	}
	if mustManifest(t, " Manifest-2026-09 ").String() != "manifest-2026-09" {
		t.Fatal("a manifest reference is canonical lowercase")
	}
	for _, raw := range []string{"", "  ", "0000000000000001", "exp_", "off_0000000000000001"} {
		if _, err := ParseExportRunId(raw); !errors.Is(err, ErrInvalidExportRun) {
			t.Fatalf("export id %q: want ErrInvalidExportRun, got %v", raw, err)
		}
	}
	for _, raw := range []string{"", "  ", "exp_0000000000000001", "off_"} {
		if _, err := ParseOffboardingRunId(raw); !errors.Is(err, ErrInvalidOffboardingRun) {
			t.Fatalf("offboarding id %q: want ErrInvalidOffboardingRun, got %v", raw, err)
		}
	}
	if _, err := ParseManifestRef("  "); !errors.Is(err, ErrInvalidOffboardingRun) {
		t.Fatal("an empty manifest reference is refused")
	}
	if !(ExportRunId{}).IsZero() || !(OffboardingRunId{}).IsZero() || !(ManifestRef{}).IsZero() {
		t.Fatal("the zero identifiers are zero")
	}
}

// An export run freezes its set at construction. Acknowledgements are
// idempotent and may only name a holding in that set, so a run cannot quietly
// grow to cover something nobody agreed to export.
func TestExportRunFreezesItsSet(t *testing.T) {
	t.Parallel()
	run := exportRunOf(t)
	keys := holdingKeys(t)

	if run.State() != ExportFrozen {
		t.Fatalf("state: got %v", run.State())
	}
	if len(run.FrozenSet()) != 2 || len(run.Outstanding()) != 2 {
		t.Fatalf("frozen %d outstanding %d", len(run.FrozenSet()), len(run.Outstanding()))
	}
	if !run.Scope().Equal(scopeOf(t, tt.TenantA())) {
		t.Fatal("an export run carries its tenant's scope")
	}

	// The frozen set is a copy: a caller cannot widen it afterwards.
	run.FrozenSet()[0] = HoldingKey{}
	if !run.FrozenSet()[0].Equal(keys[0]) {
		t.Fatal("FrozenSet must return a copy")
	}

	acknowledged, err := run.Acknowledge(keys[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(acknowledged.Outstanding()) != 1 {
		t.Fatalf("outstanding: got %d", len(acknowledged.Outstanding()))
	}
	if len(run.Outstanding()) != 2 {
		t.Fatal("Acknowledge must not mutate the receiver")
	}

	// Idempotent: the acknowledgement arrives at least once.
	again, err := acknowledged.Acknowledge(keys[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Outstanding()) != 1 {
		t.Fatalf("a duplicate acknowledgement changes nothing, got %d", len(again.Outstanding()))
	}

	// And it cannot name something outside the frozen set.
	outside := holdingOf(t, HoldingQuarantine).Key()
	if _, err := run.Acknowledge(outside); !errors.Is(err, ErrNotInFrozenSet) {
		t.Fatalf("want ErrNotInFrozenSet, got %v", err)
	}
}

// An export run completes only when every frozen holding has acknowledged,
// and completing an export completes nothing else: there is no transition
// from this aggregate to erasure, cleanup, a tombstone or offboarding
// completion, which is what stops an export standing in for an erasure.
func TestExportRunCompletesOnlyWhenEverythingAcknowledged(t *testing.T) {
	t.Parallel()
	run := exportRunOf(t)
	keys := holdingKeys(t)

	if _, err := run.Complete(); !errors.Is(err, ErrAcknowledgementsOutstanding) {
		t.Fatalf("want ErrAcknowledgementsOutstanding, got %v", err)
	}
	for _, key := range keys {
		next, err := run.Acknowledge(key)
		if err != nil {
			t.Fatal(err)
		}
		run = next
	}
	completed, err := run.Complete()
	if err != nil {
		t.Fatal(err)
	}
	if completed.State() != ExportCompleted {
		t.Fatalf("state: got %v", completed.State())
	}
	if len(completed.Outstanding()) != 0 {
		t.Fatal("a completed export has nothing outstanding")
	}
	// Terminal: no further acknowledgement, completion or failure.
	if _, err := completed.Acknowledge(keys[0]); !errors.Is(err, ErrExportRunNotOpen) {
		t.Fatalf("want ErrExportRunNotOpen, got %v", err)
	}
	if _, err := completed.Complete(); !errors.Is(err, ErrExportRunNotOpen) {
		t.Fatalf("want ErrExportRunNotOpen, got %v", err)
	}
	if _, err := completed.Fail(); !errors.Is(err, ErrExportRunNotOpen) {
		t.Fatalf("want ErrExportRunNotOpen, got %v", err)
	}

	failed, err := exportRunOf(t).Fail()
	if err != nil {
		t.Fatal(err)
	}
	if failed.State() != ExportFailed {
		t.Fatalf("state: got %v", failed.State())
	}
}

func TestStartExportRunRejectsIncompleteInput(t *testing.T) {
	t.Parallel()
	scope := scopeOf(t, tt.TenantA())
	id := mustExportRunId(t, "exp_0000000000000001")
	if _, err := StartExportRun(sk.DataScope{}, id, holdingKeys(t)); !errors.Is(err, sk.ErrScopeMissing) {
		t.Fatalf("scope: want ErrInvalidScope, got %v", err)
	}
	if _, err := StartExportRun(scope, ExportRunId{}, holdingKeys(t)); !errors.Is(err, ErrInvalidExportRun) {
		t.Fatalf("id: want ErrInvalidExportRun, got %v", err)
	}
	if _, err := StartExportRun(scope, id, nil); !errors.Is(err, ErrInvalidExportRun) {
		t.Fatalf("empty set: want ErrInvalidExportRun, got %v", err)
	}
	if _, err := StartExportRun(scope, id, []HoldingKey{{}}); !errors.Is(err, ErrInvalidExportRun) {
		t.Fatalf("zero key: want ErrInvalidExportRun, got %v", err)
	}
}

// An erasure record is reserved only after the tenant's own bootstrap
// receipt: there is nothing to erase before the tenant exists.
func TestErasureRecordIsReservedOnlyAfterBootstrap(t *testing.T) {
	t.Parallel()
	scope := scopeOf(t, tt.TenantA())

	record, err := ReserveErasureRecord(scope, bootstrapReceipt(t, tt.TenantA()))
	if err != nil {
		t.Fatal(err)
	}
	if record.LastSequence() != 0 || record.IsTombstoned() {
		t.Fatalf("a reserved record is empty: %d %v", record.LastSequence(), record.IsTombstoned())
	}
	if !record.Scope().Equal(scope) {
		t.Fatal("an erasure record carries its tenant's scope")
	}

	journal, err := OpenRecoveryJournal(scope)
	if err != nil {
		t.Fatal(err)
	}
	_, _, wrongKind, err := journal.IssueReceipt(TransitionLifecycle, "acc_1", ReceiptLifecycleStartFence)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ReserveErasureRecord(scope, wrongKind); !errors.Is(err, ErrReceiptKindMismatch) {
		t.Fatalf("want ErrReceiptKindMismatch, got %v", err)
	}
	if _, err := ReserveErasureRecord(scope, bootstrapReceipt(t, tt.TenantB())); !errors.Is(err, ErrReceiptScopeMismatch) {
		t.Fatalf("another tenant's bootstrap: want ErrReceiptScopeMismatch, got %v", err)
	}
	if _, err := ReserveErasureRecord(scope, SecurityReceipt{}); !errors.Is(err, ErrInvalidReceipt) {
		t.Fatalf("want ErrInvalidReceipt, got %v", err)
	}
}

// The record is append-only and its tombstone is unique and terminal. Nothing
// rewrites history: after the tombstone, no further entry of any kind.
func TestErasureRecordAppendsAndTombstonesOnce(t *testing.T) {
	t.Parallel()
	record, err := ReserveErasureRecord(scopeOf(t, tt.TenantA()), bootstrapReceipt(t, tt.TenantA()))
	if err != nil {
		t.Fatal(err)
	}

	for _, kind := range []ErasureEntryKind{ErasureLegalHold, ErasureDeletion, ErasureRecovery} {
		next, entry, err := record.Append(kind, "hld_0000000000000001")
		if err != nil {
			t.Fatal(err)
		}
		if entry.Kind() != kind {
			t.Fatalf("kind: got %v", entry.Kind())
		}
		if entry.Sequence() != record.LastSequence()+1 {
			t.Fatalf("sequence: got %d", entry.Sequence())
		}
		record = next
	}
	if record.LastSequence() != 3 {
		t.Fatalf("sequence: got %d", record.LastSequence())
	}

	tombstoned, entry, err := record.Tombstone(terminalReceipt(t, tt.TenantA(), 10))
	if err != nil {
		t.Fatal(err)
	}
	if !tombstoned.IsTombstoned() {
		t.Fatal("the record is tombstoned")
	}
	if entry.Kind() != ErasureTombstone {
		t.Fatalf("kind: got %v", entry.Kind())
	}
	if entry.Sequence() != 4 {
		t.Fatalf("the tombstone is appended, not written over: got sequence %d", entry.Sequence())
	}

	if _, _, err := tombstoned.Append(ErasureDeletion, "hld_1"); !errors.Is(err, ErrErasureRecordTombstoned) {
		t.Fatalf("want ErrErasureRecordTombstoned, got %v", err)
	}
	if _, _, err := tombstoned.Tombstone(terminalReceipt(t, tt.TenantA(), 11)); !errors.Is(err, ErrErasureRecordTombstoned) {
		t.Fatalf("the tombstone is unique: want ErrErasureRecordTombstoned, got %v", err)
	}
	if _, _, err := record.Tombstone(bootstrapReceipt(t, tt.TenantA())); !errors.Is(err, ErrReceiptKindMismatch) {
		t.Fatalf("want ErrReceiptKindMismatch, got %v", err)
	}
	if _, _, err := record.Tombstone(terminalReceipt(t, tt.TenantB(), 10)); !errors.Is(err, ErrReceiptScopeMismatch) {
		t.Fatalf("want ErrReceiptScopeMismatch, got %v", err)
	}
	if _, _, err := record.Append(ErasureEntryKind(200), "hld_1"); !errors.Is(err, ErrInvalidErasureEntry) {
		t.Fatalf("want ErrInvalidErasureEntry, got %v", err)
	}
	if _, _, err := record.Append(ErasureDeletion, "  "); !errors.Is(err, ErrInvalidErasureEntry) {
		t.Fatalf("want ErrInvalidErasureEntry, got %v", err)
	}
	if _, _, err := (TenantErasureRecord{}).Append(ErasureDeletion, "hld_1"); !errors.Is(err, sk.ErrScopeMissing) {
		t.Fatalf("want ErrInvalidScope, got %v", err)
	}
}

func TestErasureEntryKindString(t *testing.T) {
	t.Parallel()
	cases := map[ErasureEntryKind]string{
		ErasureLegalHold:      "legal-hold",
		ErasureDeletion:       "deletion",
		ErasureRecovery:       "recovery",
		ErasureTombstone:      "tombstone",
		ErasureEntryKind(0):   "invalid",
		ErasureEntryKind(200): "invalid",
	}
	for kind, want := range cases {
		if got := kind.String(); got != want {
			t.Errorf("kind %d: want %q, got %q", kind, want, got)
		}
	}
}

// An offboarding run coordinates: it holds a frozen set of holding keys, the
// acknowledgements against them, one legal-hold decision and immutable
// manifest references. It holds no business data and has no way to reach any.
func TestOffboardingRunCoordinatesOverAFrozenSet(t *testing.T) {
	t.Parallel()
	keys := holdingKeys(t)
	run, err := StartOffboardingRun(scopeOf(t, tt.TenantA()), mustOffboardingRunId(t, "off_0000000000000001"), keys)
	if err != nil {
		t.Fatal(err)
	}
	if run.State() != OffboardingFrozen {
		t.Fatalf("state: got %v", run.State())
	}
	if run.LegalHold() != LegalHoldUndecided {
		t.Fatalf("legal hold: got %v", run.LegalHold())
	}

	// Completion needs a decision, every export and every erasure.
	if _, err := run.Complete(); !errors.Is(err, ErrLegalHoldUndecided) {
		t.Fatalf("want ErrLegalHoldUndecided, got %v", err)
	}
	decided, err := run.DecideLegalHold(LegalHoldNone)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decided.Complete(); !errors.Is(err, ErrAcknowledgementsOutstanding) {
		t.Fatalf("want ErrAcknowledgementsOutstanding, got %v", err)
	}

	for _, key := range keys {
		next, err := decided.AcknowledgeExport(key)
		if err != nil {
			t.Fatal(err)
		}
		decided = next
	}
	if _, err := decided.Complete(); !errors.Is(err, ErrAcknowledgementsOutstanding) {
		t.Fatalf("exports alone are not an erasure: want ErrAcknowledgementsOutstanding, got %v", err)
	}
	for _, key := range keys {
		next, err := decided.AcknowledgeErasure(key)
		if err != nil {
			t.Fatal(err)
		}
		decided = next
	}

	withManifest, err := decided.AddManifest(mustManifest(t, "manifest-2026-09"))
	if err != nil {
		t.Fatal(err)
	}
	if len(withManifest.Manifests()) != 1 {
		t.Fatalf("manifests: got %d", len(withManifest.Manifests()))
	}
	// Manifest references are immutable and de-duplicated.
	same, err := withManifest.AddManifest(mustManifest(t, "manifest-2026-09"))
	if err != nil {
		t.Fatal(err)
	}
	if len(same.Manifests()) != 1 {
		t.Fatalf("a repeated manifest reference is not a second one, got %d", len(same.Manifests()))
	}

	completed, err := same.Complete()
	if err != nil {
		t.Fatal(err)
	}
	if completed.State() != OffboardingCompleted {
		t.Fatalf("state: got %v", completed.State())
	}
	if _, err := completed.AcknowledgeExport(keys[0]); !errors.Is(err, ErrOffboardingRunNotOpen) {
		t.Fatalf("want ErrOffboardingRunNotOpen, got %v", err)
	}
}

// A legal hold is decided once and blocks erasure. Nothing may be erased
// while a hold applies, and the run completes on the exports alone.
func TestOffboardingLegalHoldBlocksErasure(t *testing.T) {
	t.Parallel()
	keys := holdingKeys(t)
	run, err := StartOffboardingRun(scopeOf(t, tt.TenantA()), mustOffboardingRunId(t, "off_0000000000000001"), keys)
	if err != nil {
		t.Fatal(err)
	}
	held, err := run.DecideLegalHold(LegalHoldApplies)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := held.AcknowledgeErasure(keys[0]); !errors.Is(err, ErrLegalHoldApplies) {
		t.Fatalf("want ErrLegalHoldApplies, got %v", err)
	}

	for _, key := range keys {
		next, err := held.AcknowledgeExport(key)
		if err != nil {
			t.Fatal(err)
		}
		held = next
	}
	completed, err := held.Complete()
	if err != nil {
		t.Fatalf("a held run completes on its exports, got %v", err)
	}
	if completed.State() != OffboardingCompleted {
		t.Fatalf("state: got %v", completed.State())
	}

	// Deciding again to the same value is a no-op; to a different value it
	// is a conflict, because one run cannot be both held and not held.
	again, err := held.DecideLegalHold(LegalHoldApplies)
	if err != nil {
		t.Fatalf("a repeated decision must be a no-op, got %v", err)
	}
	if again.LegalHold() != LegalHoldApplies {
		t.Fatal("the decision must not change")
	}
	if _, err := held.DecideLegalHold(LegalHoldNone); !errors.Is(err, ErrLegalHoldAlreadyDecided) {
		t.Fatalf("want ErrLegalHoldAlreadyDecided, got %v", err)
	}
	if _, err := held.DecideLegalHold(LegalHoldUndecided); !errors.Is(err, ErrLegalHoldUndecided) {
		t.Fatalf("want ErrLegalHoldUndecided, got %v", err)
	}
}

func TestOffboardingRunRejectsIncompleteInput(t *testing.T) {
	t.Parallel()
	scope := scopeOf(t, tt.TenantA())
	id := mustOffboardingRunId(t, "off_0000000000000001")
	if _, err := StartOffboardingRun(sk.DataScope{}, id, holdingKeys(t)); !errors.Is(err, sk.ErrScopeMissing) {
		t.Fatalf("scope: want ErrInvalidScope, got %v", err)
	}
	if _, err := StartOffboardingRun(scope, OffboardingRunId{}, holdingKeys(t)); !errors.Is(err, ErrInvalidOffboardingRun) {
		t.Fatalf("id: want ErrInvalidOffboardingRun, got %v", err)
	}
	if _, err := StartOffboardingRun(scope, id, nil); !errors.Is(err, ErrInvalidOffboardingRun) {
		t.Fatalf("empty set: want ErrInvalidOffboardingRun, got %v", err)
	}

	run, err := StartOffboardingRun(scope, id, holdingKeys(t))
	if err != nil {
		t.Fatal(err)
	}
	outside := holdingOf(t, HoldingQuarantine).Key()
	if _, err := run.AcknowledgeExport(outside); !errors.Is(err, ErrNotInFrozenSet) {
		t.Fatalf("export: want ErrNotInFrozenSet, got %v", err)
	}
	decided, err := run.DecideLegalHold(LegalHoldNone)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := decided.AcknowledgeErasure(outside); !errors.Is(err, ErrNotInFrozenSet) {
		t.Fatalf("erasure: want ErrNotInFrozenSet, got %v", err)
	}
	if _, err := run.AddManifest(ManifestRef{}); !errors.Is(err, ErrInvalidOffboardingRun) {
		t.Fatalf("manifest: want ErrInvalidOffboardingRun, got %v", err)
	}
	failed, err := run.Fail()
	if err != nil {
		t.Fatal(err)
	}
	if failed.State() != OffboardingFailed {
		t.Fatalf("state: got %v", failed.State())
	}
	if _, err := failed.Fail(); !errors.Is(err, ErrOffboardingRunNotOpen) {
		t.Fatalf("want ErrOffboardingRunNotOpen, got %v", err)
	}
}

func TestOffboardingAndExportStateStrings(t *testing.T) {
	t.Parallel()
	exports := map[ExportRunState]string{
		ExportFrozen:       "frozen",
		ExportCompleted:    "completed",
		ExportFailed:       "failed",
		ExportRunState(0):  "unknown",
		ExportRunState(99): "unknown",
	}
	for state, want := range exports {
		if got := state.String(); got != want {
			t.Errorf("export state %d: want %q, got %q", state, want, got)
		}
	}
	runs := map[OffboardingState]string{
		OffboardingFrozen:    "frozen",
		OffboardingCompleted: "completed",
		OffboardingFailed:    "failed",
		OffboardingState(0):  "unknown",
		OffboardingState(99): "unknown",
	}
	for state, want := range runs {
		if got := state.String(); got != want {
			t.Errorf("offboarding state %d: want %q, got %q", state, want, got)
		}
	}
	holds := map[LegalHoldDecision]string{
		LegalHoldUndecided:    "undecided",
		LegalHoldNone:         "none",
		LegalHoldApplies:      "applies",
		LegalHoldDecision(99): "unknown",
	}
	for decision, want := range holds {
		if got := decision.String(); got != want {
			t.Errorf("legal hold %d: want %q, got %q", decision, want, got)
		}
	}
}

// Every method on a finished offboarding run refuses. A terminal run is
// terminal for every operation, not only the ones a caller happens to try.
func TestFinishedOffboardingRunRefusesEverything(t *testing.T) {
	t.Parallel()
	keys := holdingKeys(t)
	open, err := StartOffboardingRun(scopeOf(t, tt.TenantA()), mustOffboardingRunId(t, "off_0000000000000001"), keys)
	if err != nil {
		t.Fatal(err)
	}
	failed, err := open.Fail()
	if err != nil {
		t.Fatal(err)
	}

	finished := map[string]TenantOffboardingRun{"failed": failed, "zero": {}}
	calls := map[string]func(TenantOffboardingRun) error{
		"decide legal hold": func(r TenantOffboardingRun) error {
			_, err := r.DecideLegalHold(LegalHoldNone)
			return err
		},
		"acknowledge export": func(r TenantOffboardingRun) error {
			_, err := r.AcknowledgeExport(keys[0])
			return err
		},
		"acknowledge erasure": func(r TenantOffboardingRun) error {
			_, err := r.AcknowledgeErasure(keys[0])
			return err
		},
		"add manifest": func(r TenantOffboardingRun) error {
			_, err := r.AddManifest(mustManifest(t, "manifest-2026-09"))
			return err
		},
		"complete": func(r TenantOffboardingRun) error {
			_, err := r.Complete()
			return err
		},
		"fail": func(r TenantOffboardingRun) error {
			_, err := r.Fail()
			return err
		},
	}
	for stateName, run := range finished {
		for callName, call := range calls {
			t.Run(stateName+"/"+callName, func(t *testing.T) {
				t.Parallel()
				if err := call(run); !errors.Is(err, ErrOffboardingRunNotOpen) {
					t.Fatalf("want ErrOffboardingRunNotOpen, got %v", err)
				}
			})
		}
	}
}
