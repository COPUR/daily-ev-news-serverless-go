package domain

import (
	"errors"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

func operatorInput(t testing.TB) OperatorProfileInput {
	t.Helper()
	return OperatorProfileInput{
		Id:         "epdk:op-example",
		LegalName:  "Example Şarj Hizmetleri A.Ş.",
		Brands:     []string{"Example Charge", "Example Charge", "ExCharge"},
		License:    LicenseRef{Number: "ŞH/12345-1/00001", Status: LicenseStatusActive},
		Provenance: provenance(t, SourceEpdk, "brands-2026-09-07", observedAt, `[{"brandId":"1"}]`),
	}
}

func TestNewOperatorProfile(t *testing.T) {
	in := operatorInput(t)
	profile, err := NewOperatorProfile(in)
	if err != nil {
		t.Fatalf("NewOperatorProfile: %v", err)
	}
	if profile.IsZero() || profile.Id() != in.Id || profile.LegalName() != in.LegalName || profile.License() != in.License || profile.Provenance() != in.Provenance || profile.Source() != SourceEpdk {
		t.Fatalf("getters disagree: %+v", profile)
	}
	if brands := profile.Brands(); len(brands) != 2 || brands[0] != "ExCharge" || brands[1] != "Example Charge" {
		t.Fatalf("brands must be de-duplicated and sorted: %v", brands)
	}
	if profile.Scope().Kind() != sharedkernel.ScopeKindPlatform {
		t.Fatal("an operator profile is a platform fact")
	}
	if LicenseStatusActive.String() != "active" || LicenseStatusUnknown.String() != "unknown" || LicenseStatus(9).String() != "invalid" || LicenseStatus(9).IsValid() {
		t.Fatal("licence status codes are wrong")
	}
	unknown := operatorInput(t)
	unknown.License = LicenseRef{Status: LicenseStatusUnknown}
	unknown.Brands = nil
	if _, err := NewOperatorProfile(unknown); err != nil {
		t.Fatalf("unknown licence without number must be valid: %v", err)
	}
	tooManyBrands := make([]string, MaxOperatorBrands+1)
	for i := range tooManyBrands {
		tooManyBrands[i] = "brand" + strings.Repeat("x", i)
	}
	cases := []struct {
		name   string
		mutate func(*OperatorProfileInput)
	}{
		{"bad id", func(in *OperatorProfileInput) { in.Id = "bad" }},
		{"empty legal name", func(in *OperatorProfileInput) { in.LegalName = "" }},
		{"long legal name", func(in *OperatorProfileInput) { in.LegalName = strings.Repeat("n", 301) }},
		{"too many brands", func(in *OperatorProfileInput) { in.Brands = tooManyBrands }},
		{"empty brand", func(in *OperatorProfileInput) { in.Brands = []string{""} }},
		{"long licence number", func(in *OperatorProfileInput) { in.License.Number = strings.Repeat("1", 65) }},
		{"bad licence status", func(in *OperatorProfileInput) { in.License.Status = 0 }},
		{"active licence without number", func(in *OperatorProfileInput) { in.License.Number = "" }},
		{"missing provenance", func(in *OperatorProfileInput) { in.Provenance = Provenance{} }},
		{"provenance from another source", func(in *OperatorProfileInput) {
			in.Provenance = provenance(t, "other", "r", observedAt, "x")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := operatorInput(t)
			tc.mutate(&in)
			if _, err := NewOperatorProfile(in); !errors.Is(err, ErrInvalidOperator) {
				t.Fatalf("NewOperatorProfile = %v, want ErrInvalidOperator", err)
			}
		})
	}
	var zero OperatorProfile
	if !zero.IsZero() {
		t.Fatal("zero profile must report IsZero")
	}
}

func TestWatchRef(t *testing.T) {
	s := station(t)
	stationWatch, err := NewWatchRef(WatchRefInput{Id: "w-1", Version: 3, Kind: WatchTargetStation, Station: s.Id(), Active: true})
	if err != nil {
		t.Fatalf("station watch: %v", err)
	}
	if stationWatch.IsZero() || stationWatch.Id() != "w-1" || stationWatch.Version() != 3 || stationWatch.Kind() != WatchTargetStation || stationWatch.Station() != s.Id() || !stationWatch.Operator().IsZero() || !stationWatch.Active() {
		t.Fatalf("getters disagree: %+v", stationWatch)
	}
	if !stationWatch.Matches(s) {
		t.Fatal("station watch must match its station")
	}
	operatorWatch, err := NewWatchRef(WatchRefInput{Id: "w-2", Version: 1, Kind: WatchTargetOperator, Operator: s.Operator(), Active: true})
	if err != nil {
		t.Fatalf("operator watch: %v", err)
	}
	if !operatorWatch.Matches(s) {
		t.Fatal("operator watch must match a station of its operator")
	}
	disabled, _ := NewWatchRef(WatchRefInput{Id: "w-3", Version: 1, Kind: WatchTargetStation, Station: s.Id(), Active: false})
	if disabled.Matches(s) {
		t.Fatal("a disabled watch receives nothing")
	}
	otherStation, _ := NewWatchRef(WatchRefInput{Id: "w-4", Version: 1, Kind: WatchTargetStation, Station: "epdk:9999", Active: true})
	if otherStation.Matches(s) {
		t.Fatal("a watch on another station must not match")
	}
	otherOperator, _ := NewWatchRef(WatchRefInput{Id: "w-5", Version: 1, Kind: WatchTargetOperator, Operator: "epdk:op-other", Active: true})
	if otherOperator.Matches(s) {
		t.Fatal("a watch on another operator must not match")
	}
	unresolvedIn := stationInput(t)
	unresolvedIn.Operator = ""
	unresolved, err := NewStationSnapshot(unresolvedIn)
	if err != nil {
		t.Fatal(err)
	}
	if operatorWatch.Matches(unresolved) {
		t.Fatal("an operator watch cannot match a station whose operator is unresolved")
	}
	var zeroWatch WatchRef
	var zeroStation StationSnapshot
	if zeroWatch.Matches(s) || stationWatch.Matches(zeroStation) || !zeroWatch.IsZero() {
		t.Fatal("zero values must not match")
	}
	if WatchTargetStation.String() != "station" || WatchTargetOperator.String() != "operator" || WatchTargetKind(9).String() != "invalid" || WatchTargetKind(9).IsValid() {
		t.Fatal("watch target codes are wrong")
	}
	cases := []struct {
		name string
		in   WatchRefInput
		want error
	}{
		{"bad id", WatchRefInput{Id: "a b", Version: 1, Kind: WatchTargetStation, Station: s.Id()}, ErrInvalidId},
		{"zero version", WatchRefInput{Id: "w", Version: 0, Kind: WatchTargetStation, Station: s.Id()}, ErrInvalidWatch},
		{"station watch without station", WatchRefInput{Id: "w", Version: 1, Kind: WatchTargetStation}, ErrInvalidWatch},
		{"station watch with operator", WatchRefInput{Id: "w", Version: 1, Kind: WatchTargetStation, Station: s.Id(), Operator: s.Operator()}, ErrInvalidWatch},
		{"operator watch without operator", WatchRefInput{Id: "w", Version: 1, Kind: WatchTargetOperator}, ErrInvalidWatch},
		{"operator watch with station", WatchRefInput{Id: "w", Version: 1, Kind: WatchTargetOperator, Operator: s.Operator(), Station: s.Id()}, ErrInvalidWatch},
		{"bad kind", WatchRefInput{Id: "w", Version: 1, Kind: 0}, ErrInvalidWatch},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewWatchRef(tc.in); !errors.Is(err, tc.want) {
				t.Fatalf("NewWatchRef = %v, want %v", err, tc.want)
			}
		})
	}
}
