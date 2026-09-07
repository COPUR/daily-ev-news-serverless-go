package domain

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

func TestConnectorClass(t *testing.T) {
	for _, class := range []ConnectorClass{ConnectorAC, ConnectorDC, ConnectorOther} {
		parsed, err := ParseConnectorClass(class.String())
		if err != nil || parsed != class || !class.IsValid() {
			t.Errorf("connector %v round trip failed: %v", class, err)
		}
	}
	if _, err := ParseConnectorClass("AC"); !errors.Is(err, ErrInvalidTariff) {
		t.Fatalf("ParseConnectorClass(AC) = %v", err)
	}
	if ConnectorClass(9).String() != "invalid" || ChangeKind(9).String() != "invalid" {
		t.Fatal("invalid codes misreport")
	}
}

func TestNewTariffSnapshot(t *testing.T) {
	in := tariffInput(t, 1)
	snapshot, err := NewTariffSnapshot(in)
	if err != nil {
		t.Fatalf("NewTariffSnapshot: %v", err)
	}
	if snapshot.IsZero() || snapshot.Operator() != in.Operator || snapshot.Revision() != 1 || snapshot.Currency() != "TRY" || !snapshot.EffectiveFrom().Equal(windowFrom) || snapshot.Provenance() != in.Provenance {
		t.Fatalf("getters disagree: %+v", snapshot)
	}
	if snapshot.Scope().Kind() != sharedkernel.ScopeKindPlatform {
		t.Fatal("a tariff snapshot is a platform fact")
	}
	lines := snapshot.Lines()
	if len(lines) != 2 || lines[0].Code != "ac-22" || lines[1].Code != "dc-180" {
		t.Fatalf("lines must be sorted by code: %+v", lines)
	}
	if line, ok := snapshot.Line("dc-180"); !ok || line.PricePerKwh.DecimalString() != "8.4567" {
		t.Fatalf("Line lookup failed: %+v %v", line, ok)
	}
	if _, ok := snapshot.Line("missing"); ok {
		t.Fatal("missing line must not be found")
	}
	event := snapshot.Accepted()
	if event.EventName() != "cpo.tariff.snapshot.accepted.v1" || event.Operator != in.Operator || event.Revision != 1 || event.Hash != in.Provenance.Hash() {
		t.Fatalf("unexpected event %+v", event)
	}
	noEffective := tariffInput(t, 1)
	noEffective.EffectiveFrom = time.Time{}
	if s, err := NewTariffSnapshot(noEffective); err != nil || !s.EffectiveFrom().IsZero() {
		t.Fatalf("effective-from may be unstated: %v", err)
	}
	local := tariffInput(t, 1)
	local.EffectiveFrom = windowFrom.In(time.FixedZone("TRT", 3*3600))
	if s, err := NewTariffSnapshot(local); err != nil || s.EffectiveFrom().Location() != time.UTC {
		t.Fatalf("effective-from must be UTC: %v", err)
	}
	var zero TariffSnapshot
	if !zero.IsZero() {
		t.Fatal("zero snapshot must report IsZero")
	}
}

func TestNewTariffSnapshotRejects(t *testing.T) {
	line := func(code string, price string) TariffLine {
		return TariffLine{Code: code, Category: "DC", Label: code, Connector: ConnectorDC, PricePerKwh: try(t, "TRY", price)}
	}
	tooMany := make([]TariffLine, MaxTariffLines+1)
	for i := range tooMany {
		tooMany[i] = line("c"+strings.Repeat("x", i%5)+string(rune('a'+i%26))+string(rune('a'+(i/26)%26)), "1")
	}
	negative, _ := sharedkernel.NewMoneyMicro(-1, "TRY")
	cases := []struct {
		name   string
		mutate func(*TariffSnapshotInput)
		want   error
	}{
		{"bad operator", func(in *TariffSnapshotInput) { in.Operator = "bad" }, ErrInvalidTariff},
		{"zero revision", func(in *TariffSnapshotInput) { in.Revision = 0 }, ErrInvalidTariff},
		{"missing provenance", func(in *TariffSnapshotInput) { in.Provenance = Provenance{} }, ErrInvalidTariff},
		{"no lines", func(in *TariffSnapshotInput) { in.Lines = nil }, ErrInvalidTariff},
		{"too many lines", func(in *TariffSnapshotInput) { in.Lines = tooMany }, ErrInvalidTariff},
		{"bad code", func(in *TariffSnapshotInput) { in.Lines = []TariffLine{line("a b", "1")} }, ErrInvalidTariff},
		{"duplicate code", func(in *TariffSnapshotInput) { in.Lines = []TariffLine{line("a", "1"), line("a", "2")} }, ErrInvalidTariff},
		{"long category", func(in *TariffSnapshotInput) {
			l := line("a", "1")
			l.Category = strings.Repeat("c", 121)
			in.Lines = []TariffLine{l}
		}, ErrInvalidTariff},
		{"bad connector", func(in *TariffSnapshotInput) {
			l := line("a", "1")
			l.Connector = 0
			in.Lines = []TariffLine{l}
		}, ErrInvalidTariff},
		{"zero price", func(in *TariffSnapshotInput) {
			l := line("a", "1")
			l.PricePerKwh = sharedkernel.Money{}
			in.Lines = []TariffLine{l}
		}, ErrInvalidTariff},
		{"negative price", func(in *TariffSnapshotInput) {
			l := line("a", "1")
			l.PricePerKwh = negative
			in.Lines = []TariffLine{l}
		}, ErrInvalidTariff},
		{"mixed currency", func(in *TariffSnapshotInput) {
			l := line("b", "1")
			l.PricePerKwh = try(t, "EUR", "1")
			in.Lines = []TariffLine{line("a", "1"), l}
		}, ErrCurrencyMismatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := tariffInput(t, 1)
			tc.mutate(&in)
			if _, err := NewTariffSnapshot(in); !errors.Is(err, tc.want) {
				t.Fatalf("NewTariffSnapshot = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestTariffCorrectAndCompare(t *testing.T) {
	first, err := NewTariffSnapshot(tariffInput(t, 1))
	if err != nil {
		t.Fatal(err)
	}
	next := tariffInput(t, 2,
		TariffLine{Code: "dc-180", Category: "DC", Label: "DC 180 kW", Connector: ConnectorDC, PricePerKwh: try(t, "TRY", "9.5")},
		TariffLine{Code: "ac-22", Category: "AC", Label: "AC 22 kW", Connector: ConnectorAC, PricePerKwh: try(t, "TRY", "6.00")},
		TariffLine{Code: "dc-360", Category: "DC", Label: "DC 360 kW", Connector: ConnectorDC, PricePerKwh: try(t, "TRY", "11.00")},
	)
	second, err := first.Correct(next)
	if err != nil || second.Revision() != 2 {
		t.Fatalf("Correct: %v", err)
	}
	third := tariffInput(t, 3,
		TariffLine{Code: "dc-180", Category: "DC", Label: "DC 180 kW", Connector: ConnectorDC, PricePerKwh: try(t, "TRY", "9.5")},
		TariffLine{Code: "dc-360", Category: "DC", Label: "DC 360 kW", Connector: ConnectorDC, PricePerKwh: try(t, "TRY", "11.00")},
		TariffLine{Code: "free-promo", Category: "Promo", Label: "Free", Connector: ConnectorOther, PricePerKwh: try(t, "TRY", "0")},
	)
	thirdSnapshot, err := second.Correct(third)
	if err != nil {
		t.Fatalf("second correction: %v", err)
	}

	delta, err := second.Compare(first)
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	if delta.Operator != first.Operator() || delta.PreviousRevision != 1 || delta.CurrentRevision != 2 || !delta.HasPriceChange() {
		t.Fatalf("delta header %+v", delta)
	}
	if delta.Increased != 1 || delta.Decreased != 1 || delta.Added != 1 || delta.Removed != 0 || delta.Unchanged != 0 {
		t.Fatalf("delta counts %+v", delta)
	}
	if len(delta.Changes) != 3 || delta.Changes[0].Code != "ac-22" || delta.Changes[1].Code != "dc-180" || delta.Changes[2].Code != "dc-360" {
		t.Fatalf("changes must be ordered by code: %+v", delta.Changes)
	}
	ac := delta.Changes[0]
	if ac.Kind != ChangeDecrease || ac.Delta.DecimalString() != "-0.25" || !ac.HasBasisPoints || ac.DeltaBasisPoints != -400 {
		t.Fatalf("ac change %+v", ac)
	}
	dc := delta.Changes[1]
	if dc.Kind != ChangeIncrease || dc.Delta.DecimalString() != "1.0433" || !dc.HasBasisPoints || dc.DeltaBasisPoints != 1234 {
		t.Fatalf("dc change %+v", dc)
	}
	added := delta.Changes[2]
	if added.Kind != ChangeAdded || !added.Previous.IsZero() || added.Current.DecimalString() != "11.00" || added.HasBasisPoints || !added.Delta.IsZero() {
		t.Fatalf("added change %+v", added)
	}
	if delta.NetDelta.DecimalString() != "0.7933" || delta.MaxAbsoluteDelta.DecimalString() != "1.0433" {
		t.Fatalf("aggregates %s %s", delta.NetDelta, delta.MaxAbsoluteDelta)
	}

	delta2, err := thirdSnapshot.Compare(second)
	if err != nil {
		t.Fatalf("Compare 3 vs 2: %v", err)
	}
	if delta2.Removed != 1 || delta2.Added != 1 || delta2.Unchanged != 2 || delta2.Increased != 0 || delta2.Decreased != 0 {
		t.Fatalf("delta2 counts %+v", delta2)
	}
	removed := delta2.Changes[0]
	if removed.Code != "ac-22" || removed.Kind != ChangeRemoved || removed.Previous.DecimalString() != "6.00" || !removed.Current.IsZero() {
		t.Fatalf("removed change %+v", removed)
	}
	if delta2.NetDelta.DecimalString() != "0.00" || delta2.MaxAbsoluteDelta.DecimalString() != "0.00" {
		t.Fatalf("delta2 aggregates %s %s", delta2.NetDelta, delta2.MaxAbsoluteDelta)
	}
	// A zero previous price yields no basis points.
	fourth := tariffInput(t, 4,
		TariffLine{Code: "free-promo", Category: "Promo", Label: "Free", Connector: ConnectorOther, PricePerKwh: try(t, "TRY", "1")},
	)
	fourthSnapshot, err := thirdSnapshot.Correct(fourth)
	if err != nil {
		t.Fatalf("fourth correction: %v", err)
	}
	delta3, err := fourthSnapshot.Compare(thirdSnapshot)
	if err != nil {
		t.Fatal(err)
	}
	var promo TariffLineChange
	for _, change := range delta3.Changes {
		if change.Code == "free-promo" {
			promo = change
		}
	}
	if promo.Kind != ChangeIncrease || promo.HasBasisPoints {
		t.Fatalf("zero previous price must not yield basis points: %+v", promo)
	}
	if delta3.Removed != 2 {
		t.Fatalf("delta3 %+v", delta3)
	}

	// Compare refusals.
	otherOperator := tariffInput(t, 5)
	otherOperator.Operator = "epdk:op-other"
	otherSnapshot, err := NewTariffSnapshot(otherOperator)
	if err != nil {
		t.Fatal(err)
	}
	eurInput := tariffInput(t, 6, TariffLine{Code: "x", Category: "c", Label: "l", Connector: ConnectorAC, PricePerKwh: try(t, "EUR", "1")})
	eurSnapshot, err := NewTariffSnapshot(eurInput)
	if err != nil {
		t.Fatal(err)
	}
	var zero TariffSnapshot
	cases := []struct {
		name             string
		current, earlier TariffSnapshot
		want             error
	}{
		{"zero current", zero, first, ErrInvalidTariff},
		{"zero previous", second, zero, ErrInvalidTariff},
		{"different operator", otherSnapshot, first, ErrInvalidTariff},
		{"reversed revisions", first, second, ErrRevisionConflict},
		{"same revision", first, first, ErrRevisionConflict},
		{"different currency", eurSnapshot, first, ErrCurrencyMismatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.current.Compare(tc.earlier); !errors.Is(err, tc.want) {
				t.Fatalf("Compare = %v, want %v", err, tc.want)
			}
		})
	}

	// Correct refusals.
	correctCases := []struct {
		name   string
		mutate func(*TariffSnapshotInput)
		want   error
	}{
		{"other operator", func(in *TariffSnapshotInput) { in.Operator = "epdk:op-other" }, ErrRevisionConflict},
		{"skipped revision", func(in *TariffSnapshotInput) { in.Revision = 4 }, ErrRevisionConflict},
		{"missing provenance", func(in *TariffSnapshotInput) { in.Provenance = Provenance{} }, ErrInvalidTariff},
		{"identical observation", func(in *TariffSnapshotInput) { in.Provenance = first.Provenance() }, ErrRevisionConflict},
		{"older observation", func(in *TariffSnapshotInput) {
			in.Provenance = provenance(t, SourceEpdk, "old", observedAt.Add(-time.Hour), "older")
		}, ErrRevisionConflict},
		{"invalid content", func(in *TariffSnapshotInput) { in.Lines = nil }, ErrInvalidTariff},
	}
	for _, tc := range correctCases {
		t.Run("correct "+tc.name, func(t *testing.T) {
			in := tariffInput(t, 2)
			tc.mutate(&in)
			if _, err := first.Correct(in); !errors.Is(err, tc.want) {
				t.Fatalf("Correct = %v, want %v", err, tc.want)
			}
		})
	}
	if _, err := zero.Correct(tariffInput(t, 1)); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("zero.Correct = %v", err)
	}
}
