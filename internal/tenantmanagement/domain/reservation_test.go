package domain

import (
	"errors"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	tt "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

func mustReservationId(t *testing.T, raw string) ReservationId {
	t.Helper()
	id, err := ParseReservationId(raw)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func reservationOf(t *testing.T, amount uint64) TenantUsageReservation {
	t.Helper()
	reservation, err := Reserve(
		profileOf(t),
		mustReservationId(t, "rsv_0000000000000001"),
		mustFeature(t, "model-tasks"),
		amount,
	)
	if err != nil {
		t.Fatal(err)
	}
	return reservation
}

func TestParseReservationId(t *testing.T) {
	t.Parallel()
	if mustReservationId(t, "  rsv_0000000000000001  ").String() != "rsv_0000000000000001" {
		t.Fatal("an id is trimmed")
	}
	for _, raw := range []string{"", "  ", "0000000000000001", "rsv_", "rsv_000000000000000", "rsv_000000000000000A", "RSV_0000000000000001"} {
		if _, err := ParseReservationId(raw); !errors.Is(err, ErrInvalidReservation) {
			t.Fatalf("%q: want ErrInvalidReservation, got %v", raw, err)
		}
	}
	if !(ReservationId{}).IsZero() {
		t.Fatal("the zero id is zero")
	}
	if !mustReservationId(t, "rsv_0000000000000001").Equal(mustReservationId(t, "rsv_0000000000000001")) {
		t.Fatal("equal ids compare equal")
	}
}

// A reservation takes its scope from the profile that entitled it, the same
// way a run takes its scope from its source: there is no constructor that
// accepts a scope, so a reservation in a tenant that did not entitle it is
// unrepresentable.
func TestReserveInheritsTheEntitlingProfilesScope(t *testing.T) {
	t.Parallel()
	reservation := reservationOf(t, 3)

	if !reservation.Scope().Equal(scopeOf(t, tt.TenantA())) {
		t.Fatal("a reservation carries the entitling profile's scope")
	}
	if !reservation.Scope().Equal(reservation.TenantScope()) {
		t.Fatal("both scope accessors must agree")
	}
	if reservation.Reserved() != 3 {
		t.Fatalf("reserved: got %d", reservation.Reserved())
	}
	if reservation.State() != ReservationOpen {
		t.Fatalf("state: got %v", reservation.State())
	}
	if !reservation.Feature().Equal(mustFeature(t, "model-tasks")) {
		t.Fatalf("feature: got %q", reservation.Feature())
	}
	if reservation.Id().String() != "rsv_0000000000000001" {
		t.Fatalf("id: got %q", reservation.Id())
	}
	if settled, ok := reservation.Settled(); ok || settled != 0 {
		t.Fatal("an open reservation has settled nothing")
	}
	if reservation.PolicyVersion() != profileOf(t).PolicyVersion() {
		t.Fatalf("a reservation records the policy version it was taken under, got %d", reservation.PolicyVersion())
	}
}

func TestReserveRefusesWhatTheProfileDoesNot(t *testing.T) {
	t.Parallel()
	profile := profileOf(t)
	id := mustReservationId(t, "rsv_0000000000000001")

	cases := map[string]struct {
		profile EntitlementProfile
		feature FeatureKey
		amount  uint64
		want    error
	}{
		"an unentitled feature": {profile, mustFeature(t, "publishing"), 1, ErrFeatureNotEntitled},
		"over the quota":        {profile, mustFeature(t, "model-tasks"), 6, ErrQuotaExceeded},
		"nothing at all":        {profile, mustFeature(t, "model-tasks"), 0, ErrInvalidReservation},
		"the zero profile":      {EntitlementProfile{}, mustFeature(t, "model-tasks"), 1, sk.ErrScopeMissing},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, err := Reserve(tc.profile, id, tc.feature, tc.amount); !errors.Is(err, tc.want) {
				t.Fatalf("want %v, got %v", tc.want, err)
			}
		})
	}
	if _, err := Reserve(profile, ReservationId{}, mustFeature(t, "model-tasks"), 1); !errors.Is(err, ErrInvalidReservation) {
		t.Fatalf("no id: want ErrInvalidReservation, got %v", err)
	}
}

// Settling is idempotent: the work is accepted at least once, so the settle
// arrives more than once. The same amount settles to the same reservation; a
// different amount is a conflict rather than an overwrite, because two
// answers about what one piece of work cost cannot both be evidence.
func TestSettleIsIdempotentAndConflictsOnADifferentAmount(t *testing.T) {
	t.Parallel()
	reservation := reservationOf(t, 5)

	settled, err := reservation.Settle(3)
	if err != nil {
		t.Fatal(err)
	}
	if settled.State() != ReservationSettled {
		t.Fatalf("state: got %v", settled.State())
	}
	actual, ok := settled.Settled()
	if !ok || actual != 3 {
		t.Fatalf("settled: got %d %v", actual, ok)
	}
	if reservation.State() != ReservationOpen {
		t.Fatal("Settle must not mutate the receiver")
	}

	again, err := settled.Settle(3)
	if err != nil {
		t.Fatalf("a redelivered settle must be a no-op, got %v", err)
	}
	if actual, _ := again.Settled(); actual != 3 {
		t.Fatalf("the amount must not change, got %d", actual)
	}
	if _, err := settled.Settle(4); !errors.Is(err, ErrReservationConflict) {
		t.Fatalf("want ErrReservationConflict, got %v", err)
	}
}

func TestSettleRefusesMoreThanWasReserved(t *testing.T) {
	t.Parallel()
	reservation := reservationOf(t, 3)
	if _, err := reservation.Settle(4); !errors.Is(err, ErrQuotaExceeded) {
		t.Fatalf("want ErrQuotaExceeded, got %v", err)
	}
	if _, err := reservation.Settle(0); !errors.Is(err, ErrInvalidReservation) {
		t.Fatalf("want ErrInvalidReservation, got %v", err)
	}
	// Settling exactly what was reserved is the ordinary case.
	if _, err := reservation.Settle(3); err != nil {
		t.Fatalf("got %v", err)
	}
}

// Releasing is the other terminal outcome: the work was never done, so the
// reservation frees its amount and records that nothing was used.
func TestReleaseIsIdempotentAndTerminal(t *testing.T) {
	t.Parallel()
	reservation := reservationOf(t, 3)

	released, err := reservation.Release()
	if err != nil {
		t.Fatal(err)
	}
	if released.State() != ReservationReleased {
		t.Fatalf("state: got %v", released.State())
	}
	if actual, ok := released.Settled(); ok || actual != 0 {
		t.Fatal("a released reservation used nothing")
	}
	if again, err := released.Release(); err != nil || again.State() != ReservationReleased {
		t.Fatalf("a redelivered release must be a no-op, got %v", err)
	}
	if _, err := released.Settle(1); !errors.Is(err, ErrReservationNotOpen) {
		t.Fatalf("want ErrReservationNotOpen, got %v", err)
	}

	settled, err := reservationOf(t, 3).Settle(2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := settled.Release(); !errors.Is(err, ErrReservationNotOpen) {
		t.Fatalf("a settled reservation cannot be released: got %v", err)
	}
	if _, err := (TenantUsageReservation{}).Release(); !errors.Is(err, ErrReservationNotOpen) {
		t.Fatalf("the zero reservation: want ErrReservationNotOpen, got %v", err)
	}
	if _, err := (TenantUsageReservation{}).Settle(1); !errors.Is(err, ErrReservationNotOpen) {
		t.Fatalf("the zero reservation: want ErrReservationNotOpen, got %v", err)
	}
}

func TestReservationStateString(t *testing.T) {
	t.Parallel()
	cases := map[ReservationState]string{
		ReservationOpen:      "open",
		ReservationSettled:   "settled",
		ReservationReleased:  "released",
		ReservationState(0):  "unknown",
		ReservationState(99): "unknown",
	}
	for state, want := range cases {
		if got := state.String(); got != want {
			t.Errorf("state %d: want %q, got %q", state, want, got)
		}
	}
}
