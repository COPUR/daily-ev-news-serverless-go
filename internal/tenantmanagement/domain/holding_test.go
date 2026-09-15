package domain

import (
	"errors"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	tt "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func mustParticipant(t *testing.T, raw string) ParticipantRef {
	t.Helper()
	ref, err := ParseParticipantRef(raw)
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

func mustLocation(t *testing.T, raw string) LocationRef {
	t.Helper()
	ref, err := ParseLocationRef(raw)
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

func mustRetention(t *testing.T, raw string) RetentionRef {
	t.Helper()
	ref, err := ParseRetentionRef(raw)
	if err != nil {
		t.Fatal(err)
	}
	return ref
}

func holdingOf(t *testing.T, purpose HoldingPurpose) TenantDataHolding {
	t.Helper()
	holding, err := RegisterHolding(
		scopeOf(t, tt.TenantA()),
		mustParticipant(t, "acquisition-api"),
		mustLocation(t, "dynamodb-acquisition"),
		purpose,
		AuthorityCurrent,
		2, 1,
		mustRetention(t, "retain-7y"),
	)
	if err != nil {
		t.Fatal(err)
	}
	return holding
}

func TestHoldingReferenceParsing(t *testing.T) {
	t.Parallel()
	if mustParticipant(t, "  Acquisition-API ").String() != "acquisition-api" {
		t.Fatal("a participant is canonical lowercase")
	}
	if mustLocation(t, " S3-Raw ").String() != "s3-raw" {
		t.Fatal("a location is canonical lowercase")
	}
	if mustRetention(t, " Retain-7Y ").String() != "retain-7y" {
		t.Fatal("a retention reference is canonical lowercase")
	}
	for _, raw := range []string{"", "  ", "-x", "x-", "a_b", "a b"} {
		if _, err := ParseParticipantRef(raw); !errors.Is(err, ErrInvalidHolding) {
			t.Fatalf("participant %q: want ErrInvalidHolding, got %v", raw, err)
		}
		if _, err := ParseLocationRef(raw); !errors.Is(err, ErrInvalidHolding) {
			t.Fatalf("location %q: want ErrInvalidHolding, got %v", raw, err)
		}
		if _, err := ParseRetentionRef(raw); !errors.Is(err, ErrInvalidHolding) {
			t.Fatalf("retention %q: want ErrInvalidHolding, got %v", raw, err)
		}
	}
	if !(ParticipantRef{}).IsZero() || !(LocationRef{}).IsZero() || !(RetentionRef{}).IsZero() {
		t.Fatal("the zero references are zero")
	}
}

// A holding is registered before any copy exists. It records who holds the
// copy, where, why, under which authority phase and epochs, and for how long
// — and the copy is legitimate only while the holding is open.
func TestRegisterHoldingRecordsTheWholeEntry(t *testing.T) {
	t.Parallel()
	holding := holdingOf(t, HoldingAuthoritative)

	if !holding.Scope().Equal(scopeOf(t, tt.TenantA())) {
		t.Fatal("a holding carries its tenant's scope")
	}
	if !holding.Scope().Equal(holding.TenantScope()) {
		t.Fatal("both scope accessors must agree")
	}
	if holding.Participant() != mustParticipant(t, "acquisition-api") {
		t.Fatalf("participant: got %q", holding.Participant())
	}
	if holding.Location() != mustLocation(t, "dynamodb-acquisition") {
		t.Fatalf("location: got %q", holding.Location())
	}
	if holding.Purpose() != HoldingAuthoritative {
		t.Fatalf("purpose: got %v", holding.Purpose())
	}
	if holding.AuthorityPhase() != AuthorityCurrent {
		t.Fatalf("phase: got %v", holding.AuthorityPhase())
	}
	if holding.TenantEpoch() != 2 || holding.AuthorityEpoch() != 1 {
		t.Fatalf("epochs: %d and %d", holding.TenantEpoch(), holding.AuthorityEpoch())
	}
	if holding.Retention() != mustRetention(t, "retain-7y") {
		t.Fatalf("retention: got %q", holding.Retention())
	}
	if holding.Disposition() != HoldingOpen {
		t.Fatalf("disposition: got %v", holding.Disposition())
	}
	if !holding.MayHoldCopy() {
		t.Fatal("an open holding may hold its copy")
	}
	if holding.Key().String() != "acquisition-api/dynamodb-acquisition/authoritative" {
		t.Fatalf("key: got %q", holding.Key())
	}
	if (TenantDataHolding{}).MayHoldCopy() {
		t.Fatal("an unregistered holding may hold nothing")
	}
}

// Every purpose the Pool document lists is representable, and nothing else is.
func TestHoldingPurposeString(t *testing.T) {
	t.Parallel()
	cases := map[HoldingPurpose]string{
		HoldingAuthoritative:   "authoritative",
		HoldingShadow:          "shadow",
		HoldingQuarantine:      "quarantine",
		HoldingStaging:         "staging",
		HoldingRollbackExport:  "rollback-export",
		HoldingLegacyRetention: "legacy-retention",
		HoldingPurpose(0):      "invalid",
		HoldingPurpose(200):    "invalid",
	}
	for purpose, want := range cases {
		if got := purpose.String(); got != want {
			t.Errorf("purpose %d: want %q, got %q", purpose, want, got)
		}
	}
	for purpose := range cases {
		if purpose.String() == "invalid" {
			continue
		}
		if h := holdingOf(t, purpose); h.Purpose() != purpose {
			t.Errorf("purpose %v must be registrable", purpose)
		}
	}
}

// Closing is terminal and records which of the two dispositions applied. A
// closed holding may no longer hold its copy, which is what an offboarding
// run checks before it reports the tenant erased.
func TestHoldingClosesOnce(t *testing.T) {
	t.Parallel()
	for name, disposition := range map[string]HoldingDisposition{
		"erased":                 HoldingErased,
		"retained on legal hold": HoldingRetainedOnLegalHold,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			holding := holdingOf(t, HoldingShadow)
			closed, err := holding.Close(disposition)
			if err != nil {
				t.Fatal(err)
			}
			if closed.Disposition() != disposition {
				t.Fatalf("disposition: got %v", closed.Disposition())
			}
			if closed.MayHoldCopy() {
				t.Fatal("a closed holding may hold nothing")
			}
			if holding.Disposition() != HoldingOpen {
				t.Fatal("Close must not mutate the receiver")
			}
			// Closing again with the same disposition is a no-op; with a
			// different one it is a conflict, because a holding cannot have
			// been both erased and retained.
			if _, err := closed.Close(disposition); err != nil {
				t.Fatalf("a redelivered close must be a no-op, got %v", err)
			}
			other := HoldingErased
			if disposition == HoldingErased {
				other = HoldingRetainedOnLegalHold
			}
			if _, err := closed.Close(other); !errors.Is(err, ErrHoldingConflict) {
				t.Fatalf("want ErrHoldingConflict, got %v", err)
			}
		})
	}

	if _, err := holdingOf(t, HoldingStaging).Close(HoldingOpen); !errors.Is(err, ErrInvalidHolding) {
		t.Fatalf("closing to open: want ErrInvalidHolding, got %v", err)
	}
	if _, err := (TenantDataHolding{}).Close(HoldingErased); !errors.Is(err, ErrInvalidHolding) {
		t.Fatalf("the zero holding: want ErrInvalidHolding, got %v", err)
	}
}

func TestRegisterHoldingRejectsIncompleteInput(t *testing.T) {
	t.Parallel()
	scope := scopeOf(t, tt.TenantA())
	participant := mustParticipant(t, "acquisition-api")
	location := mustLocation(t, "dynamodb-acquisition")
	retention := mustRetention(t, "retain-7y")

	cases := map[string]struct {
		scope       sk.DataScope
		participant ParticipantRef
		location    LocationRef
		purpose     HoldingPurpose
		phase       AuthorityPhase
		retention   RetentionRef
		want        error
	}{
		"no scope":       {sk.DataScope{}, participant, location, HoldingShadow, AuthorityCurrent, retention, sk.ErrScopeMissing},
		"no participant": {scope, ParticipantRef{}, location, HoldingShadow, AuthorityCurrent, retention, ErrInvalidHolding},
		"no location":    {scope, participant, LocationRef{}, HoldingShadow, AuthorityCurrent, retention, ErrInvalidHolding},
		"no purpose":     {scope, participant, location, HoldingPurpose(0), AuthorityCurrent, retention, ErrInvalidHolding},
		"no phase":       {scope, participant, location, HoldingShadow, AuthorityUnknown, retention, ErrInvalidHolding},
		"no retention":   {scope, participant, location, HoldingShadow, AuthorityCurrent, RetentionRef{}, ErrInvalidHolding},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := RegisterHolding(tc.scope, tc.participant, tc.location, tc.purpose, tc.phase, 1, 1, tc.retention)
			if !errors.Is(err, tc.want) {
				t.Fatalf("want %v, got %v", tc.want, err)
			}
		})
	}
	if _, err := RegisterHolding(scope, participant, location, HoldingShadow, AuthorityCurrent, 0, 1, retention); !errors.Is(err, ErrInvalidHolding) {
		t.Fatalf("zero tenant epoch: want ErrInvalidHolding, got %v", err)
	}
	if _, err := RegisterHolding(scope, participant, location, HoldingShadow, AuthorityCurrent, 1, 0, retention); !errors.Is(err, ErrInvalidHolding) {
		t.Fatalf("zero authority epoch: want ErrInvalidHolding, got %v", err)
	}
}

func TestHoldingDispositionString(t *testing.T) {
	t.Parallel()
	cases := map[HoldingDisposition]string{
		HoldingOpen:                "open",
		HoldingErased:              "erased",
		HoldingRetainedOnLegalHold: "retained-on-legal-hold",
		HoldingDisposition(200):    "unknown",
	}
	for disposition, want := range cases {
		if got := disposition.String(); got != want {
			t.Errorf("disposition %d: want %q, got %q", disposition, want, got)
		}
	}
}
