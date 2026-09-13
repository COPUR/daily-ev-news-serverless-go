package sharedkernel

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"
)

const (
	validA = "tnt_01J8ZQ5X6M2N4P8R9S0T1V2W3X"
	validB = "tnt_01J8ZQ5X6M2N4P8R9S0T1V2W3Y"
)

func TestParseTenantId(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		value string
		ok    bool
	}{
		{"canonical A", validA, true},
		{"canonical B", validB, true},
		{"all zero ULID", "tnt_00000000000000000000000000", true},
		{"maximum ULID", "tnt_7ZZZZZZZZZZZZZZZZZZZZZZZZZ", true},
		{"empty", "", false},
		{"sentinel global", "global", false},
		{"sentinel public", "public", false},
		{"sentinel platform", "platform", false},
		{"sentinel padded to length", "tnt_global0000000000000000000000", false},
		{"lowercase body", strings.ToLower(validA), false},
		{"lowercase prefix", "TNT_01J8ZQ5X6M2N4P8R9S0T1V2W3X", false},
		{"missing prefix", "01J8ZQ5X6M2N4P8R9S0T1V2W3X", false},
		{"wrong prefix", "ten_01J8ZQ5X6M2N4P8R9S0T1V2W3X", false},
		{"too short", validA[:29], false},
		{"too long", validA + "0", false},
		{"leading 8 overflows", "tnt_81J8ZQ5X6M2N4P8R9S0T1V2W3X", false},
		{"leading Z overflows", "tnt_Z1J8ZQ5X6M2N4P8R9S0T1V2W3X", false},
		{"excluded letter I", "tnt_01I8ZQ5X6M2N4P8R9S0T1V2W3X", false},
		{"excluded letter L", "tnt_01L8ZQ5X6M2N4P8R9S0T1V2W3X", false},
		{"excluded letter O", "tnt_01O8ZQ5X6M2N4P8R9S0T1V2W3X", false},
		{"excluded letter U", "tnt_01U8ZQ5X6M2N4P8R9S0T1V2W3X", false},
		{"trailing whitespace", validA[:29] + " ", false},
		{"leading whitespace", " " + validA[4:], false},
		{"unicode digit", "tnt_０1J8ZQ5X6M2N4P8R9S0T1V2W3X", false},
		{"embedded NUL", "tnt_01J8ZQ5X6M2N4P8R9S0T1V2W3\x00", false},
		{"aws account id", "tnt_123456789012000000000000000", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			id, err := ParseTenantId(tc.value)
			if tc.ok {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if id.IsZero() || id.String() != tc.value {
					t.Fatalf("round trip: got %q", id.String())
				}
				return
			}
			if !errors.Is(err, ErrTenantIdInvalid) {
				t.Fatalf("expected ErrTenantIdInvalid, got %v", err)
			}
			if !id.IsZero() {
				t.Fatalf("rejected value must yield the zero id")
			}
		})
	}
}

func TestTenantIdEqualityAndZero(t *testing.T) {
	t.Parallel()
	a := MustParseTenantId(validA)
	b := MustParseTenantId(validB)
	if !a.Equal(MustParseTenantId(validA)) {
		t.Fatal("same value must be equal")
	}
	if a.Equal(b) {
		t.Fatal("distinct values must not be equal")
	}
	var zero TenantId
	if zero.Equal(zero) {
		t.Fatal("zero values never identify a tenant and are never equal")
	}
	if zero.String() != "" || !zero.IsZero() {
		t.Fatal("zero value must stringify to empty")
	}
}

func TestGenerateTenantId(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 9, 7, 12, 0, 0, 0, time.UTC)
	entropy := bytes.NewReader([]byte{0xAB, 0xCD, 1, 2, 3, 4, 5, 6, 7, 8})
	id, err := GenerateTenantId(NewFixedClock(at), entropy)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if id.UnixMilli() != at.UnixMilli() {
		t.Fatalf("timestamp: got %d want %d", id.UnixMilli(), at.UnixMilli())
	}
	parsed, err := ParseTenantId(id.String())
	if err != nil || !parsed.Equal(id) {
		t.Fatalf("generated id must parse canonically: %v", err)
	}
	if _, err := GenerateTenantId(NewFixedClock(at), bytes.NewReader([]byte{1})); err == nil {
		t.Fatal("short entropy must fail")
	}
	if _, err := GenerateTenantId(nil, entropy); err == nil {
		t.Fatal("nil clock must fail")
	}
	if _, err := GenerateTenantId(NewFixedClock(time.Unix(0, 0).Add(-time.Second)), entropy); err == nil {
		t.Fatal("negative timestamp must fail")
	}
}

func FuzzParseTenantId(f *testing.F) {
	for _, seed := range []string{validA, validB, "", "global", strings.ToLower(validA), "tnt_8" + validA[5:]} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		id, err := ParseTenantId(value)
		if err != nil {
			if !id.IsZero() {
				t.Fatal("error must yield zero id")
			}
			return
		}
		if len(value) != TenantIdLength || id.String() != value {
			t.Fatalf("accepted value must be canonical: %q -> %q", value, id.String())
		}
	})
}

func FuzzTenantIdRoundTrip(f *testing.F) {
	f.Add(uint64(0), uint64(0))
	f.Add(^uint64(0), ^uint64(0))
	f.Fuzz(func(t *testing.T, hi, lo uint64) {
		id := TenantId{hi: hi, lo: lo, set: true}
		parsed, err := ParseTenantId(id.String())
		if err != nil || !parsed.Equal(id) {
			t.Fatalf("round trip failed for %q: %v", id.String(), err)
		}
	})
}
