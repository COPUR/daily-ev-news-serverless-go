package domain

import (
	"errors"
	"reflect"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	tt "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// Every state an aggregate's own transitions reach survives a trip through
// its accessors and back, and a stored value no transition could produce is
// refused. The accessors are what an outbound record is mapped from, so a
// round trip here is the domain half of every stored record's round trip.

func TestTheStoredStateNamesParseBack(t *testing.T) {
	t.Parallel()
	for s := LifecycleProvisioning; s <= LifecycleTombstoned; s++ {
		if got, err := ParseLifecycleState(s.String()); err != nil || got != s {
			t.Errorf("lifecycle %v: got %v, %v", s, got, err)
		}
	}
	for s := PlacementSettled; s <= PlacementMigrating; s++ {
		if got, err := ParsePlacementState(s.String()); err != nil || got != s {
			t.Errorf("placement %v: got %v, %v", s, got, err)
		}
	}
	for p := AuthorityCurrent; p <= AuthorityTransferring; p++ {
		if got, err := ParseAuthorityPhase(p.String()); err != nil || got != p {
			t.Errorf("phase %v: got %v, %v", p, got, err)
		}
	}
	for k := ErasureLegalHold; k <= ErasureTombstone; k++ {
		if got, err := ParseErasureEntryKind(k.String()); err != nil || got != k {
			t.Errorf("erasure kind %v: got %v, %v", k, got, err)
		}
	}
	for _, raw := range []string{"", "unknown", "invalid", "Active", " active"} {
		if _, err := ParseLifecycleState(raw); !errors.Is(err, ErrInvalidStoredRecord) {
			t.Errorf("lifecycle %q parsed: %v", raw, err)
		}
		if _, err := ParsePlacementState(raw); !errors.Is(err, ErrInvalidStoredRecord) {
			t.Errorf("placement %q parsed: %v", raw, err)
		}
		if _, err := ParseAuthorityPhase(raw); !errors.Is(err, ErrInvalidStoredRecord) {
			t.Errorf("phase %q parsed: %v", raw, err)
		}
		if _, err := ParseErasureEntryKind(raw); !errors.Is(err, ErrInvalidStoredRecord) {
			t.Errorf("erasure kind %q parsed: %v", raw, err)
		}
	}
}

func TestEveryAccountStateRehydrates(t *testing.T) {
	t.Parallel()
	account := provisioning(t)
	accounts := []TenantAccount{account}
	for _, s := range chain(t) {
		next, err := s.apply(account)
		if err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		account = next
		accounts = append(accounts, account)
	}
	if !account.IsTombstoned() {
		t.Fatal("the chain did not reach the tombstone, so the terminal state was not rehydrated")
	}
	for _, a := range accounts {
		got, err := RehydrateTenantAccount(a.Scope(), a.State(), a.Residency(), a.TenantEpoch(), a.RecoveryAuthEpoch(), a.LastReceiptSequence())
		if err != nil || !reflect.DeepEqual(got, a) {
			t.Errorf("%v: rehydrated %+v, %v; want %+v", a.State(), got, err, a)
		}
	}
}

func TestAStoredAccountNoTransitionCouldProduceIsRefused(t *testing.T) {
	t.Parallel()
	a := provisioning(t)
	for name, err := range map[string]error{
		"unset scope":       second(RehydrateTenantAccount(sk.DataScope{}, a.State(), a.Residency(), 1, 1, 0)),
		"unknown state":     second(RehydrateTenantAccount(a.Scope(), LifecycleUnknown, a.Residency(), 1, 1, 0)),
		"state out of set":  second(RehydrateTenantAccount(a.Scope(), LifecycleTombstoned+1, a.Residency(), 1, 1, 0)),
		"no residency":      second(RehydrateTenantAccount(a.Scope(), a.State(), ResidencyEligibility{}, 1, 1, 0)),
		"zero tenant epoch": second(RehydrateTenantAccount(a.Scope(), a.State(), a.Residency(), 0, 1, 0)),
		"zero recovery":     second(RehydrateTenantAccount(a.Scope(), a.State(), a.Residency(), 1, 0, 0)),
	} {
		if err == nil {
			t.Errorf("%s was rehydrated", name)
		}
	}
}

func TestEveryMembershipStateRehydrates(t *testing.T) {
	t.Parallel()
	granted := membershipOf(t, tt.TenantA(), tt.SubjectA)
	changed, err := granted.ChangeGrants(grantsOf(t, "news:read", "editorial:review"))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []TenantMembership{granted, changed, changed.Revoke()} {
		got, err := RehydrateMembership(m.Scope(), m.Subject(), m.Grants(), m.Version(), m.IsActive())
		if err != nil || !reflect.DeepEqual(got, m) {
			t.Errorf("rehydrated %+v, %v; want %+v", got, err, m)
		}
	}
	scope := granted.Scope()
	for name, err := range map[string]error{
		"unset scope":   second(RehydrateMembership(sk.DataScope{}, "sub", granted.Grants(), 1, true)),
		"blank subject": second(RehydrateMembership(scope, "  ", granted.Grants(), 1, true)),
		"no grants":     second(RehydrateMembership(scope, "sub", sk.GrantSet{}, 1, true)),
		"zero version":  second(RehydrateMembership(scope, "sub", granted.Grants(), 0, true)),
	} {
		if err == nil {
			t.Errorf("a membership with %s was rehydrated", name)
		}
	}
}

func TestEveryPlacementStateRehydrates(t *testing.T) {
	t.Parallel()
	settled := placementOf(t)
	fencing, err := settled.BeginPlacementChange("cell-02", mustRegion(t, "eu-west-1"))
	if err != nil {
		t.Fatal(err)
	}
	migrating, err := fencing.ApplyPlacementStartFence(mustReceipt(t, ReceiptPlacementStartFence, 1))
	if err != nil {
		t.Fatal(err)
	}
	moved, err := migrating.CompleteMigration()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []TenantPlacement{settled, fencing, migrating, moved} {
		targetCell, _ := p.TargetCell()
		targetRegion, _ := p.TargetRegion()
		got, err := RehydratePlacement(p.Scope(), p.Cell(), p.Region(), p.State(), p.PlacementEpoch(), targetCell, targetRegion)
		if err != nil || !reflect.DeepEqual(got, p) {
			t.Errorf("%v: rehydrated %+v, %v; want %+v", p.State(), got, err, p)
		}
	}

	scope, cell, region := settled.Scope(), settled.Cell(), settled.Region()
	other := mustRegion(t, "eu-west-1")
	for name, err := range map[string]error{
		"unset scope":                second(RehydratePlacement(sk.DataScope{}, cell, region, PlacementSettled, 1, "", Region{})),
		"unknown state":              second(RehydratePlacement(scope, cell, region, PlacementUnknown, 1, "", Region{})),
		"no cell":                    second(RehydratePlacement(scope, "", region, PlacementSettled, 1, "", Region{})),
		"no region":                  second(RehydratePlacement(scope, cell, Region{}, PlacementSettled, 1, "", Region{})),
		"zero epoch":                 second(RehydratePlacement(scope, cell, region, PlacementSettled, 0, "", Region{})),
		"settled with a target":      second(RehydratePlacement(scope, cell, region, PlacementSettled, 1, "cell-02", other)),
		"settled with a target cell": second(RehydratePlacement(scope, cell, region, PlacementSettled, 1, "cell-02", Region{})),
		"moving without a target":    second(RehydratePlacement(scope, cell, region, PlacementMigrating, 1, "", Region{})),
		"moving without a region":    second(RehydratePlacement(scope, cell, region, PlacementFencing, 1, "cell-02", Region{})),
	} {
		if err == nil {
			t.Errorf("a placement %s was rehydrated", name)
		}
	}
}

func TestEveryAuthorityPhaseRehydrates(t *testing.T) {
	t.Parallel()
	current := bindingOf(t)
	transferring, err := current.BeginTransfer(mustWriter(t, "acquisition-worker"))
	if err != nil {
		t.Fatal(err)
	}
	moved, err := transferring.CompleteTransfer()
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range []TenantAuthorityBinding{current, transferring, moved} {
		incoming, _ := b.Incoming()
		got, err := RehydrateAuthorityBinding(b.Scope(), b.Context(), b.Writer(), incoming, b.Phase(), b.AuthorityEpoch())
		if err != nil || !reflect.DeepEqual(got, b) {
			t.Errorf("%v: rehydrated %+v, %v; want %+v", b.Phase(), got, err, b)
		}
	}
	if _, ok := current.Incoming(); ok {
		t.Error("a current binding reports a successor")
	}

	scope, ctx, writer := current.Scope(), current.Context(), current.Writer()
	successor := mustWriter(t, "acquisition-worker")
	for name, err := range map[string]error{
		"unset scope":                second(RehydrateAuthorityBinding(sk.DataScope{}, ctx, writer, WriterId{}, AuthorityCurrent, 1)),
		"unknown phase":              second(RehydrateAuthorityBinding(scope, ctx, writer, WriterId{}, AuthorityUnknown, 1)),
		"no context":                 second(RehydrateAuthorityBinding(scope, BoundedContext{}, writer, WriterId{}, AuthorityCurrent, 1)),
		"no writer":                  second(RehydrateAuthorityBinding(scope, ctx, WriterId{}, WriterId{}, AuthorityCurrent, 1)),
		"zero epoch":                 second(RehydrateAuthorityBinding(scope, ctx, writer, WriterId{}, AuthorityCurrent, 0)),
		"current with a successor":   second(RehydrateAuthorityBinding(scope, ctx, writer, successor, AuthorityCurrent, 1)),
		"transfer without successor": second(RehydrateAuthorityBinding(scope, ctx, writer, WriterId{}, AuthorityTransferring, 1)),
		"transfer to itself":         second(RehydrateAuthorityBinding(scope, ctx, writer, writer, AuthorityTransferring, 1)),
	} {
		if err == nil {
			t.Errorf("a binding with %s was rehydrated", name)
		}
	}
}

func TestErasureRecordsAndLinesRehydrate(t *testing.T) {
	t.Parallel()
	scope := scopeOf(t, tt.TenantA())
	reserved, err := ReserveErasureRecord(scope, bootstrapReceipt(t, tt.TenantA()))
	if err != nil {
		t.Fatal(err)
	}
	held, hold, err := reserved.Append(ErasureLegalHold, "hold_0000000000000001")
	if err != nil {
		t.Fatal(err)
	}
	tombstoned, tombstone, err := held.Tombstone(terminalReceipt(t, tt.TenantA(), 2))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []TenantErasureRecord{reserved, held, tombstoned} {
		got, err := RehydrateErasureRecord(r.Scope(), r.LastSequence(), r.IsTombstoned())
		if err != nil || !reflect.DeepEqual(got, r) {
			t.Errorf("rehydrated %+v, %v; want %+v", got, err, r)
		}
	}
	for _, e := range []ErasureEntry{hold, tombstone} {
		got, err := RehydrateErasureEntry(e.Scope(), e.Sequence(), e.Kind(), e.Subject())
		if err != nil || !reflect.DeepEqual(got, e) {
			t.Errorf("rehydrated %+v, %v; want %+v", got, err, e)
		}
	}

	long := make([]byte, MaxJournalSubjectLength+1)
	for i := range long {
		long[i] = 'a'
	}
	for name, err := range map[string]error{
		"record, unset scope":         second(RehydrateErasureRecord(sk.DataScope{}, 0, false)),
		"record, tombstone, no lines": second(RehydrateErasureRecord(scope, 0, true)),
		"line, unset scope":           second(RehydrateErasureEntry(sk.DataScope{}, 1, ErasureDeletion, "del_1")),
		"line, zero sequence":         second(RehydrateErasureEntry(scope, 0, ErasureDeletion, "del_1")),
		"line, unknown kind":          second(RehydrateErasureEntry(scope, 1, 0, "del_1")),
		"line, blank subject":         second(RehydrateErasureEntry(scope, 1, ErasureDeletion, " ")),
		"line, untrimmed subject":     second(RehydrateErasureEntry(scope, 1, ErasureDeletion, " del_1")),
		"line, subject too long":      second(RehydrateErasureEntry(scope, 1, ErasureDeletion, string(long))),
	} {
		if err == nil {
			t.Errorf("an erasure %s was rehydrated", name)
		}
	}
}

// second keeps the error of a two-result call.
func second[T any](_ T, err error) error { return err }
