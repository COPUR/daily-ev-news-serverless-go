package sharedkernel

import (
	"errors"
	"math"
	"strings"
	"testing"
)

const testCurrencyTRY Currency = "TRY"

func mustMoney(t testing.TB, micro int64, currency Currency) Money {
	t.Helper()
	m, err := NewMoneyMicro(micro, currency)
	if err != nil {
		t.Fatalf("NewMoneyMicro(%d, %q): %v", micro, currency, err)
	}
	return m
}

func TestParseCurrency(t *testing.T) {
	cases := []struct {
		name  string
		value string
		ok    bool
	}{
		{"upper three letters", "TRY", true},
		{"euro", "EUR", true},
		{"lowercase rejected", "try", false},
		{"mixed case rejected", "Try", false},
		{"too short", "TR", false},
		{"too long", "TRYY", false},
		{"digits rejected", "TR1", false},
		{"empty", "", false},
		{"unicode rejected", "TRÝ", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := ParseCurrency(tc.value)
			if tc.ok && (err != nil || string(c) != tc.value || !c.IsValid()) {
				t.Fatalf("ParseCurrency(%q) = %q, %v; want valid", tc.value, c, err)
			}
			if !tc.ok && (err == nil || !errors.Is(err, ErrInvalidCurrency) || c != "") {
				t.Fatalf("ParseCurrency(%q) = %q, %v; want ErrInvalidCurrency", tc.value, c, err)
			}
		})
	}
	if Currency("xx").IsValid() {
		t.Fatal("Currency(\"xx\").IsValid() = true, want false")
	}
}

func TestNewMoneyMicro(t *testing.T) {
	m := mustMoney(t, 8_456_700, testCurrencyTRY)
	if m.Micro() != 8_456_700 || m.Currency() != testCurrencyTRY || m.IsZero() || m.IsNegative() {
		t.Fatalf("unexpected money %+v", m)
	}
	if _, err := NewMoneyMicro(1, "eur"); !errors.Is(err, ErrInvalidCurrency) {
		t.Fatalf("NewMoneyMicro with invalid currency: %v, want ErrInvalidCurrency", err)
	}
	var zero Money
	if !zero.IsZero() || zero.Currency() != "" || zero.String() != "" || zero.DecimalString() != "" || zero.IsNegative() {
		t.Fatalf("zero value misbehaves: %+v", zero)
	}
	if zero.Equal(zero) {
		t.Fatal("two zero values must never be equal")
	}
}

func TestParseMoneyDecimal(t *testing.T) {
	cases := []struct {
		name      string
		value     string
		wantMicro int64
		wantErr   bool
	}{
		{"tariff with four decimals", "8.4567", 8_456_700, false},
		{"integer", "12", 12_000_000, false},
		{"zero", "0", 0, false},
		{"six decimals", "0.000001", 1, false},
		{"leading dot", ".5", 500_000, false},
		{"trailing dot", "5.", 5_000_000, false},
		{"negative", "-0.5", -500_000, false},
		{"negative integer", "-3", -3_000_000, false},
		{"large", "999999999999.999999", 999_999_999_999_999_999, false},
		{"seven decimals rejected", "1.2345678", 0, true},
		{"exponent rejected", "1e3", 0, true},
		{"plus sign rejected", "+1", 0, true},
		{"whitespace rejected", " 1", 0, true},
		{"comma rejected", "1,5", 0, true},
		{"empty rejected", "", 0, true},
		{"bare sign rejected", "-", 0, true},
		{"bare dot rejected", ".", 0, true},
		{"two dots rejected", "1.2.3", 0, true},
		{"letters rejected", "abc", 0, true},
		{"integer part too long", "9999999999999999999", 0, true},
		{"overflow", "9223372036854.775808", 0, true},
		{"max int64 micro", "9223372036854.775807", math.MaxInt64, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, err := ParseMoneyDecimal(tc.value, testCurrencyTRY)
			if tc.wantErr {
				if err == nil || !errors.Is(err, ErrInvalidMoney) || !m.IsZero() {
					t.Fatalf("ParseMoneyDecimal(%q) = %v, %v; want ErrInvalidMoney", tc.value, m, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseMoneyDecimal(%q): %v", tc.value, err)
			}
			if m.Micro() != tc.wantMicro {
				t.Fatalf("ParseMoneyDecimal(%q) = %d micro, want %d", tc.value, m.Micro(), tc.wantMicro)
			}
		})
	}
	if _, err := ParseMoneyDecimal("1", "t"); !errors.Is(err, ErrInvalidCurrency) {
		t.Fatalf("invalid currency: %v, want ErrInvalidCurrency", err)
	}
}

func TestParseDecimalScaledRounding(t *testing.T) {
	cases := []struct {
		value  string
		digits int
		want   int64
	}{
		{"41.00821234", 6, 41_008_212},
		{"41.00821250", 6, 41_008_213},
		{"-41.00821250", 6, -41_008_213},
		{"41.0082125", 6, 41_008_213},
		{"0.9999995", 6, 1_000_000},
		{"22.0004", 3, 22_000},
		{"22.0005", 3, 22_001},
	}
	for _, tc := range cases {
		got, err := parseDecimalScaled(tc.value, tc.digits, true)
		if err != nil || got != tc.want {
			t.Fatalf("parseDecimalScaled(%q, %d, round) = %d, %v; want %d", tc.value, tc.digits, got, err, tc.want)
		}
	}
	if _, err := parseDecimalScaled("9223372036854.775807", 6, true); err != nil {
		t.Fatalf("max value must parse: %v", err)
	}
	if _, err := parseDecimalScaled("9223372036854.7758075", 6, true); err == nil {
		t.Fatal("rounding past MaxInt64 must fail")
	}
}

func TestMoneyArithmetic(t *testing.T) {
	a := mustMoney(t, 8_456_700, testCurrencyTRY)
	b := mustMoney(t, 1_543_300, testCurrencyTRY)
	eur := mustMoney(t, 1, "EUR")
	var zero Money

	sum, err := a.Add(b)
	if err != nil || sum.Micro() != 10_000_000 || sum.Currency() != testCurrencyTRY {
		t.Fatalf("Add = %v, %v", sum, err)
	}
	diff, err := a.Sub(b)
	if err != nil || diff.Micro() != 6_913_400 {
		t.Fatalf("Sub = %v, %v", diff, err)
	}
	neg, err := b.Sub(a)
	if err != nil || neg.Micro() != -6_913_400 || !neg.IsNegative() {
		t.Fatalf("Sub negative = %v, %v", neg, err)
	}
	if _, err := a.Add(eur); !errors.Is(err, ErrCurrencyMismatch) {
		t.Fatalf("Add across currencies: %v, want ErrCurrencyMismatch", err)
	}
	if _, err := a.Sub(eur); !errors.Is(err, ErrCurrencyMismatch) {
		t.Fatalf("Sub across currencies: %v, want ErrCurrencyMismatch", err)
	}
	if _, err := a.Add(zero); !errors.Is(err, ErrInvalidMoney) {
		t.Fatalf("Add zero value: %v, want ErrInvalidMoney", err)
	}
	if _, err := zero.Add(a); !errors.Is(err, ErrInvalidMoney) {
		t.Fatalf("zero.Add: %v, want ErrInvalidMoney", err)
	}
	if _, err := a.Sub(zero); !errors.Is(err, ErrInvalidMoney) {
		t.Fatalf("Sub zero value: %v, want ErrInvalidMoney", err)
	}
	maxMoney := mustMoney(t, math.MaxInt64, testCurrencyTRY)
	one := mustMoney(t, 1, testCurrencyTRY)
	if _, err := maxMoney.Add(one); !errors.Is(err, ErrMoneyOverflow) {
		t.Fatalf("overflow: %v, want ErrMoneyOverflow", err)
	}
	minMoney := mustMoney(t, math.MinInt64, testCurrencyTRY)
	if _, err := minMoney.Sub(one); !errors.Is(err, ErrMoneyOverflow) {
		t.Fatalf("underflow: %v, want ErrMoneyOverflow", err)
	}
	if _, err := one.Sub(minMoney); !errors.Is(err, ErrMoneyOverflow) {
		t.Fatalf("negating MinInt64: %v, want ErrMoneyOverflow", err)
	}
	if !a.SameCurrency(b) || a.SameCurrency(eur) || a.SameCurrency(zero) {
		t.Fatal("SameCurrency misreports")
	}
	if !a.Equal(mustMoney(t, 8_456_700, testCurrencyTRY)) || a.Equal(b) || a.Equal(eur) {
		t.Fatal("Equal misreports")
	}
}

func TestMoneyCompare(t *testing.T) {
	low := mustMoney(t, 1, testCurrencyTRY)
	high := mustMoney(t, 2, testCurrencyTRY)
	eur := mustMoney(t, 1, "EUR")
	var zero Money
	cases := []struct {
		name string
		a, b Money
		want int
		err  error
	}{
		{"less", low, high, -1, nil},
		{"greater", high, low, 1, nil},
		{"equal", low, low, 0, nil},
		{"currency mismatch", low, eur, 0, ErrCurrencyMismatch},
		{"zero left", zero, low, 0, ErrInvalidMoney},
		{"zero right", low, zero, 0, ErrInvalidMoney},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := tc.a.Compare(tc.b)
			if tc.err != nil {
				if !errors.Is(err, tc.err) {
					t.Fatalf("Compare = %d, %v; want %v", got, err, tc.err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("Compare = %d, %v; want %d", got, err, tc.want)
			}
		})
	}
}

func TestRatioBasisPoints(t *testing.T) {
	money := func(micro int64) Money { return mustMoney(t, micro, testCurrencyTRY) }
	cases := []struct {
		name        string
		part, whole Money
		want        int64
		err         error
	}{
		{"same value is 100 percent", money(8_456_700), money(8_456_700), 10_000, nil},
		{"half", money(1), money(2), 5_000, nil},
		{"increase of 12.5 percent delta", money(1_000_000), money(8_000_000), 1_250, nil},
		{"rounds half away from zero up", money(1), money(80_000), 0, nil},
		{"one basis point", money(1), money(10_000), 1, nil},
		{"round half up", money(3), money(20_000), 2, nil},
		{"round half away negative", money(-3), money(20_000), -2, nil},
		{"negative part", money(-1_000_000), money(8_000_000), -1_250, nil},
		{"negative whole", money(1_000_000), money(-8_000_000), -1_250, nil},
		{"truncates below half", money(2), money(15_000), 1, nil},
		{"zero part", money(0), money(5), 0, nil},
		{"zero whole", money(5), money(0), 0, ErrInvalidMoney},
		{"currency mismatch", money(5), mustMoney(t, 5, "EUR"), 0, ErrCurrencyMismatch},
		{"zero value", Money{}, money(5), 0, ErrInvalidMoney},
		{"overflow", money(math.MaxInt64), money(1), 0, ErrMoneyOverflow},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := RatioBasisPoints(tc.part, tc.whole)
			if tc.err != nil {
				if !errors.Is(err, tc.err) {
					t.Fatalf("RatioBasisPoints = %d, %v; want %v", got, err, tc.err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("RatioBasisPoints = %d, %v; want %d", got, err, tc.want)
			}
		})
	}
}

func TestMoneyStrings(t *testing.T) {
	cases := []struct {
		micro   int64
		decimal string
		full    string
	}{
		{8_456_700, "8.4567", "8.4567 TRY"},
		{9_000_000, "9.00", "9.00 TRY"},
		{-500_000, "-0.50", "-0.50 TRY"},
		{1, "0.000001", "0.000001 TRY"},
		{0, "0.00", "0.00 TRY"},
		{math.MinInt64, "-9223372036854.775808", "-9223372036854.775808 TRY"},
		{math.MaxInt64, "9223372036854.775807", "9223372036854.775807 TRY"},
	}
	for _, tc := range cases {
		m := mustMoney(t, tc.micro, testCurrencyTRY)
		if m.DecimalString() != tc.decimal || m.String() != tc.full {
			t.Fatalf("%d micro: DecimalString %q String %q; want %q %q", tc.micro, m.DecimalString(), m.String(), tc.decimal, tc.full)
		}
		if tc.micro == math.MinInt64 {
			// The parser accepts magnitudes up to MaxInt64 only; MinInt64
			// renders but does not round-trip, which the parser reports.
			if _, err := ParseMoneyDecimal(m.DecimalString(), testCurrencyTRY); !errors.Is(err, ErrInvalidMoney) {
				t.Fatalf("MinInt64 must be rejected by the parser: %v", err)
			}
			continue
		}
		back, err := ParseMoneyDecimal(m.DecimalString(), testCurrencyTRY)
		if err != nil || !back.Equal(m) {
			t.Fatalf("round trip of %q failed: %v %v", m.DecimalString(), back, err)
		}
	}
}

// FuzzParseMoneyDecimal keeps the parser total: it never panics, an accepted
// value round-trips through DecimalString, and a rejected value is reported
// as ErrInvalidMoney.
func FuzzParseMoneyDecimal(f *testing.F) {
	for _, seed := range []string{"8.4567", "0", "-0.5", ".5", "5.", "1e3", "+1", "", "-", ".", "1.2.3", "9223372036854.775807", "9223372036854.775808", strings.Repeat("9", 19)} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		m, err := ParseMoneyDecimal(value, testCurrencyTRY)
		if err != nil {
			if !errors.Is(err, ErrInvalidMoney) || !m.IsZero() {
				t.Fatalf("ParseMoneyDecimal(%q) = %v, %v", value, m, err)
			}
			return
		}
		back, err := ParseMoneyDecimal(m.DecimalString(), testCurrencyTRY)
		if err != nil || !back.Equal(m) {
			t.Fatalf("round trip of %q via %q: %v %v", value, m.DecimalString(), back, err)
		}
	})
}
