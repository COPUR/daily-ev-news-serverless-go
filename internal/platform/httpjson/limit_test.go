package httpjson

import (
	"strconv"
	"testing"
)

func TestPageLimitReadsDigitsOnly(t *testing.T) {
	cases := []struct {
		raw  string
		want int
	}{
		{"", 0},
		{"0", 0},
		{"1", 1},
		{"25", 25},
		{"007", 7},
		{"100000", 100000},
		{"1000000", limitCeiling},
		{"1000001", limitCeiling},
		{"99999999999999999999999999", limitCeiling},
		{"-1", 0},
		{"+5", 0},
		{" 5", 0},
		{"5 ", 0},
		{"1.5", 0},
		{"1e3", 0},
		{"abc", 0},
		{"١٢", 0}, // Arabic-Indic digits are not ASCII digits
	}
	for _, tc := range cases {
		if got := PageLimit(tc.raw); got != tc.want {
			t.Errorf("PageLimit(%q) = %d, want %d", tc.raw, got, tc.want)
		}
	}
}

func FuzzPageLimit(f *testing.F) {
	for _, seed := range []string{"", "0", "25", "-1", "+5", " 5", "1000000", "1000001", "99999999999999999999", "abc", "١٢"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		got := PageLimit(raw)
		if got < 0 || got > limitCeiling {
			t.Fatalf("PageLimit(%q) = %d is outside [0, %d]", raw, got, limitCeiling)
		}
		n, err := strconv.ParseUint(raw, 10, 64)
		digitsOnly := raw != "" && raw[0] != '+'
		switch {
		case err == nil && digitsOnly && n <= limitCeiling && got != int(n):
			t.Fatalf("PageLimit(%q) = %d, want %d", raw, got, n)
		case err == nil && digitsOnly && n > limitCeiling && got != limitCeiling:
			t.Fatalf("PageLimit(%q) = %d, want the ceiling", raw, got)
		case err != nil && got != 0 && !isRangeError(err):
			t.Fatalf("PageLimit(%q) = %d for a value that is not a decimal", raw, got)
		}
	})
}

func isRangeError(err error) bool {
	numErr, ok := err.(*strconv.NumError)
	return ok && numErr.Err == strconv.ErrRange
}
