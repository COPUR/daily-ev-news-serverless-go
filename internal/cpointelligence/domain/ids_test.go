package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestParseSourceId(t *testing.T) {
	cases := []struct {
		value string
		ok    bool
	}{
		{"epdk", true}, {"zes-official", true}, {"a1", true},
		{"", false}, {"Epdk", false}, {"1epdk", false}, {"ep dk", false}, {"epdk_x", false},
		{strings.Repeat("a", 33), false}, {"épdk", false},
	}
	for _, tc := range cases {
		got, err := ParseSourceId(tc.value)
		if tc.ok != (err == nil) || (tc.ok && string(got) != tc.value) || (!tc.ok && !errors.Is(err, ErrInvalidId)) {
			t.Errorf("ParseSourceId(%q) = %q, %v; want ok=%v", tc.value, got, err, tc.ok)
		}
	}
	if !SourceEpdk.IsValid() || SourceId("X").IsValid() {
		t.Fatal("IsValid misreports")
	}
}

func TestQualifiedIds(t *testing.T) {
	cases := []struct {
		value string
		ok    bool
	}{
		{"epdk:4242", true}, {"epdk:op-Example_1.2", true}, {"src:" + strings.Repeat("k", 64), true},
		{"", false}, {"epdk", false}, {":4242", false}, {"epdk:", false}, {"EPDK:1", false},
		{"epdk:a b", false}, {"epdk:a/b", false}, {"epdk:a:b", false}, {"epdk:" + strings.Repeat("k", 65), false},
		{"epdk:ü", false},
	}
	for _, tc := range cases {
		station, err := ParseStationId(tc.value)
		if tc.ok != (err == nil) || (tc.ok && string(station) != tc.value) || (!tc.ok && !errors.Is(err, ErrInvalidId)) {
			t.Errorf("ParseStationId(%q) = %q, %v; want ok=%v", tc.value, station, err, tc.ok)
		}
		operator, err := ParseCpoOperatorId(tc.value)
		if tc.ok != (err == nil) || (tc.ok && string(operator) != tc.value) {
			t.Errorf("ParseCpoOperatorId(%q) = %q, %v; want ok=%v", tc.value, operator, err, tc.ok)
		}
	}
	station, err := NewStationId(SourceEpdk, "4242")
	if err != nil || station != "epdk:4242" || station.Source() != SourceEpdk || station.Key() != "4242" || !station.IsValid() {
		t.Fatalf("NewStationId: %q %v", station, err)
	}
	if _, err := NewStationId("bad source", "1"); !errors.Is(err, ErrInvalidId) {
		t.Fatalf("NewStationId with bad source: %v", err)
	}
	operator, err := NewCpoOperatorId(SourceEpdk, "op-1")
	if err != nil || operator != "epdk:op-1" || operator.Source() != SourceEpdk || operator.Key() != "op-1" || operator.IsZero() || !operator.IsValid() {
		t.Fatalf("NewCpoOperatorId: %q %v", operator, err)
	}
	if !CpoOperatorId("").IsZero() || StationId("nope").IsValid() || StationId("nope").Source() != "" || StationId("nope").Key() != "" {
		t.Fatal("zero and invalid identities misreport")
	}
}

func TestSocketAndWatchIds(t *testing.T) {
	for _, value := range []string{"1", "socket_1.a-b", strings.Repeat("s", 64)} {
		if _, err := ParseSocketId(value); err != nil {
			t.Errorf("ParseSocketId(%q): %v", value, err)
		}
		if _, err := ParseWatchId(value); err != nil {
			t.Errorf("ParseWatchId(%q): %v", value, err)
		}
	}
	for _, value := range []string{"", "a b", "a/b", strings.Repeat("s", 65)} {
		if _, err := ParseSocketId(value); !errors.Is(err, ErrInvalidId) {
			t.Errorf("ParseSocketId(%q) = %v, want ErrInvalidId", value, err)
		}
		if _, err := ParseWatchId(value); !errors.Is(err, ErrInvalidId) {
			t.Errorf("ParseWatchId(%q) = %v, want ErrInvalidId", value, err)
		}
	}
}

func TestSnapshotRevision(t *testing.T) {
	if SnapshotRevision(0).IsValid() || !FirstRevision.IsValid() || FirstRevision.Next() != 2 {
		t.Fatal("revision arithmetic is wrong")
	}
}

func TestProvenance(t *testing.T) {
	hash := HashBytes([]byte("body"))
	if !hash.IsValid() || len(hash) != 64 {
		t.Fatalf("HashBytes produced %q", hash)
	}
	if _, err := ParseContentHash(string(hash)); err != nil {
		t.Fatalf("ParseContentHash: %v", err)
	}
	for _, bad := range []string{"", strings.Repeat("A", 64), strings.Repeat("0", 63), strings.Repeat("g", 64)} {
		if _, err := ParseContentHash(bad); !errors.Is(err, ErrInvalidProvenance) {
			t.Errorf("ParseContentHash(%q) = %v, want ErrInvalidProvenance", bad, err)
		}
	}
	local := time.Date(2026, 9, 7, 12, 30, 0, 0, time.FixedZone("TRT", 3*3600))
	p, err := NewProvenance(SourceEpdk, "2026-09-07 12:30:00", local, hash)
	if err != nil {
		t.Fatalf("NewProvenance: %v", err)
	}
	if p.Source() != SourceEpdk || p.SourceRevision() != "2026-09-07 12:30:00" || p.Hash() != hash || p.IsZero() {
		t.Fatalf("unexpected provenance %+v", p)
	}
	if p.ObservedAt().Location() != time.UTC || !p.ObservedAt().Equal(local) {
		t.Fatalf("ObservedAt must be UTC and equal: %v", p.ObservedAt())
	}
	cases := []struct {
		name     string
		source   SourceId
		revision string
		at       time.Time
		hash     ContentHash
	}{
		{"bad source", "Bad", "r", observedAt, hash},
		{"empty revision", SourceEpdk, "", observedAt, hash},
		{"control char revision", SourceEpdk, "r\n", observedAt, hash},
		{"long revision", SourceEpdk, strings.Repeat("r", 129), observedAt, hash},
		{"zero time", SourceEpdk, "r", time.Time{}, hash},
		{"bad hash", SourceEpdk, "r", observedAt, "abc"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := NewProvenance(tc.source, tc.revision, tc.at, tc.hash); !errors.Is(err, ErrInvalidProvenance) {
				t.Fatalf("NewProvenance = %v, want ErrInvalidProvenance", err)
			}
		})
	}
	var zero Provenance
	if !zero.IsZero() {
		t.Fatal("zero provenance must report IsZero")
	}
}

func TestErrorFormatting(t *testing.T) {
	_, err := ParseStationId("")
	if err == nil || err.Error() != "cpointelligence: cpo.id.invalid: stationId: must be <source>:<key>" {
		t.Fatalf("unexpected error string %q", err)
	}
	var typed *Error
	if !errors.As(err, &typed) || typed.Code != CodeInvalidId || typed.Field != "stationId" {
		t.Fatalf("typed error not exposed: %#v", err)
	}
	if errors.Is(err, ErrInvalidStation) {
		t.Fatal("codes must not cross-match")
	}
	bare := &Error{Code: CodeInvalidTariff, Detail: "x"}
	if bare.Error() != "cpointelligence: cpo.tariff.invalid: x" {
		t.Fatalf("unexpected %q", bare.Error())
	}
	if bare.Is(errors.New("other")) {
		t.Fatal("Is must reject foreign errors")
	}
}
