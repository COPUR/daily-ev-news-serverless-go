package sharedkernel

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
)

// MicroUnitsPerUnit is the fixed scale of Money: one currency unit is
// 1,000,000 micro units. A per-kWh tariff such as 8.4567 TRY is therefore
// exact (8,456,700 micro units); floating point never enters the domain
// (development plan section 7.3, P-12).
const MicroUnitsPerUnit int64 = 1_000_000

// MoneyFractionDigits is the number of decimal digits a Money value carries.
const MoneyFractionDigits = 6

var (
	// ErrInvalidCurrency is returned for a currency code that is not three
	// uppercase ASCII letters (ISO 4217 alphabetic form).
	ErrInvalidCurrency = errors.New("sharedkernel: invalid currency")
	// ErrInvalidMoney is returned for a malformed or unset amount.
	ErrInvalidMoney = errors.New("sharedkernel: invalid money")
	// ErrCurrencyMismatch is returned when two amounts in different
	// currencies are combined or compared.
	ErrCurrencyMismatch = errors.New("sharedkernel: currency mismatch")
	// ErrMoneyOverflow is returned when a result leaves the int64 micro-unit
	// range.
	ErrMoneyOverflow = errors.New("sharedkernel: money overflow")
)

// Currency is an ISO 4217 alphabetic currency code such as "TRY" or "EUR".
type Currency string

// ParseCurrency validates a currency code: exactly three uppercase ASCII
// letters. No case folding is performed so that "try" never silently becomes
// "TRY" at a boundary.
func ParseCurrency(value string) (Currency, error) {
	if len(value) != 3 {
		return "", fmt.Errorf("%w: %q", ErrInvalidCurrency, value)
	}
	for i := 0; i < 3; i++ {
		if value[i] < 'A' || value[i] > 'Z' {
			return "", fmt.Errorf("%w: %q", ErrInvalidCurrency, value)
		}
	}
	return Currency(value), nil
}

// IsValid reports whether the code parses.
func (c Currency) IsValid() bool {
	_, err := ParseCurrency(string(c))
	return err == nil
}

// Money is an exact amount in integer micro units of one currency. The zero
// value IsZero and takes part in no arithmetic; every constructor validates
// the currency.
type Money struct {
	micro    int64
	currency Currency
	set      bool
}

// NewMoneyMicro builds an amount from micro units.
func NewMoneyMicro(micro int64, currency Currency) (Money, error) {
	if !currency.IsValid() {
		return Money{}, fmt.Errorf("%w: %q", ErrInvalidCurrency, string(currency))
	}
	return Money{micro: micro, currency: currency, set: true}, nil
}

// ParseMoneyDecimal parses an exact decimal amount such as "8.4567", "-0.5"
// or "12" with at most six fractional digits. Exponents, thousands
// separators, whitespace, a leading "+" and a bare "." are rejected.
func ParseMoneyDecimal(value string, currency Currency) (Money, error) {
	if !currency.IsValid() {
		return Money{}, fmt.Errorf("%w: %q", ErrInvalidCurrency, string(currency))
	}
	micro, err := parseDecimalScaled(value, MoneyFractionDigits, false)
	if err != nil {
		return Money{}, fmt.Errorf("%w: %v", ErrInvalidMoney, err)
	}
	return Money{micro: micro, currency: currency, set: true}, nil
}

// parseDecimalScaled converts a plain decimal string into an integer scaled by
// 10^digits. When round is false, more than `digits` fractional digits is an
// error; when round is true the value is rounded half away from zero.
func parseDecimalScaled(value string, digits int, round bool) (int64, error) {
	if value == "" {
		return 0, errors.New("empty")
	}
	negative := false
	body := value
	if body[0] == '-' {
		negative = true
		body = body[1:]
	}
	if body == "" {
		return 0, errors.New("sign without digits")
	}
	intPart, fracPart := body, ""
	if i := strings.IndexByte(body, '.'); i >= 0 {
		intPart, fracPart = body[:i], body[i+1:]
		if intPart == "" && fracPart == "" {
			return 0, errors.New("bare decimal point")
		}
		if strings.IndexByte(fracPart, '.') >= 0 {
			return 0, errors.New("multiple decimal points")
		}
	}
	if intPart == "" {
		intPart = "0"
	}
	for _, part := range [2]string{intPart, fracPart} {
		for i := 0; i < len(part); i++ {
			if part[i] < '0' || part[i] > '9' {
				return 0, fmt.Errorf("non-digit %q", part[i])
			}
		}
	}
	if len(intPart) > 18 {
		return 0, errors.New("integer part too long")
	}
	roundUp := false
	if len(fracPart) > digits {
		if !round {
			return 0, fmt.Errorf("more than %d fractional digits", digits)
		}
		roundUp = fracPart[digits] >= '5'
		fracPart = fracPart[:digits]
	}
	fracPart += strings.Repeat("0", digits-len(fracPart))
	whole, err := strconv.ParseInt(intPart, 10, 64)
	if err != nil {
		return 0, err
	}
	frac, err := strconv.ParseInt(fracPart, 10, 64)
	if err != nil {
		return 0, err
	}
	scale := int64(math.Pow10(digits))
	if whole > (math.MaxInt64-frac)/scale {
		return 0, errors.New("out of range")
	}
	scaled := whole*scale + frac
	if roundUp {
		if scaled == math.MaxInt64 {
			return 0, errors.New("out of range")
		}
		scaled++
	}
	if negative {
		scaled = -scaled
	}
	return scaled, nil
}

// Micro returns the amount in micro units.
func (m Money) Micro() int64 { return m.micro }

// Currency returns the currency; "" for the zero value.
func (m Money) Currency() Currency { return m.currency }

// IsZero reports whether the value was not constructed. An amount of 0 in a
// valid currency is not zero in this sense.
func (m Money) IsZero() bool { return !m.set }

// IsNegative reports whether the amount is below zero.
func (m Money) IsNegative() bool { return m.set && m.micro < 0 }

// Equal reports whether two amounts have the same currency and value. Two
// zero values are never equal.
func (m Money) Equal(other Money) bool {
	return m.set && other.set && m.currency == other.currency && m.micro == other.micro
}

// SameCurrency reports whether both amounts are set in one currency.
func (m Money) SameCurrency(other Money) bool {
	return m.set && other.set && m.currency == other.currency
}

// Compare returns -1, 0 or 1; it fails on a zero value or a currency mismatch.
func (m Money) Compare(other Money) (int, error) {
	if m.IsZero() || other.IsZero() {
		return 0, ErrInvalidMoney
	}
	if m.currency != other.currency {
		return 0, fmt.Errorf("%w: %s vs %s", ErrCurrencyMismatch, m.currency, other.currency)
	}
	switch {
	case m.micro < other.micro:
		return -1, nil
	case m.micro > other.micro:
		return 1, nil
	default:
		return 0, nil
	}
}

// Add returns m + other with overflow and currency checks.
func (m Money) Add(other Money) (Money, error) {
	if m.IsZero() || other.IsZero() {
		return Money{}, ErrInvalidMoney
	}
	if m.currency != other.currency {
		return Money{}, fmt.Errorf("%w: %s vs %s", ErrCurrencyMismatch, m.currency, other.currency)
	}
	sum := m.micro + other.micro
	if (other.micro > 0 && sum < m.micro) || (other.micro < 0 && sum > m.micro) {
		return Money{}, ErrMoneyOverflow
	}
	return Money{micro: sum, currency: m.currency, set: true}, nil
}

// Sub returns m - other with overflow and currency checks.
func (m Money) Sub(other Money) (Money, error) {
	if other.IsZero() {
		return Money{}, ErrInvalidMoney
	}
	if other.micro == math.MinInt64 {
		return Money{}, ErrMoneyOverflow
	}
	return m.Add(Money{micro: -other.micro, currency: other.currency, set: true})
}

// RatioBasisPoints returns part/whole expressed in basis points (1/100 of a
// percent), rounded half away from zero, using exact integer arithmetic. It
// fails on a zero whole so that a caller must decide how to present "no
// previous price" instead of dividing by zero.
func RatioBasisPoints(part, whole Money) (int64, error) {
	if part.IsZero() || whole.IsZero() {
		return 0, ErrInvalidMoney
	}
	if part.currency != whole.currency {
		return 0, fmt.Errorf("%w: %s vs %s", ErrCurrencyMismatch, part.currency, whole.currency)
	}
	if whole.micro == 0 {
		return 0, fmt.Errorf("%w: zero denominator", ErrInvalidMoney)
	}
	numerator := new(big.Int).Mul(big.NewInt(part.micro), big.NewInt(10_000))
	denominator := big.NewInt(whole.micro)
	quotient, remainder := new(big.Int).QuoRem(numerator, denominator, new(big.Int))
	twiceRemainder := new(big.Int).Lsh(new(big.Int).Abs(remainder), 1)
	if twiceRemainder.Cmp(new(big.Int).Abs(denominator)) >= 0 {
		quotient.Add(quotient, big.NewInt(int64(numerator.Sign()*denominator.Sign())))
	}
	if !quotient.IsInt64() {
		return 0, ErrMoneyOverflow
	}
	return quotient.Int64(), nil
}

// DecimalString renders the exact amount with trailing fractional zeros
// trimmed to at least two digits: "8.4567", "9.00", "-0.50".
func (m Money) DecimalString() string {
	if !m.set {
		return ""
	}
	negative := m.micro < 0
	magnitude := uint64(m.micro)
	if negative {
		magnitude = uint64(-(m.micro + 1)) + 1
	}
	whole := magnitude / uint64(MicroUnitsPerUnit)
	frac := magnitude % uint64(MicroUnitsPerUnit)
	digits := fmt.Sprintf("%06d", frac)
	digits = strings.TrimRight(digits, "0")
	for len(digits) < 2 {
		digits += "0"
	}
	var b strings.Builder
	if negative {
		b.WriteByte('-')
	}
	b.WriteString(strconv.FormatUint(whole, 10))
	b.WriteByte('.')
	b.WriteString(digits)
	return b.String()
}

// String renders "<decimal> <currency>", or "" for the zero value.
func (m Money) String() string {
	if !m.set {
		return ""
	}
	return m.DecimalString() + " " + string(m.currency)
}
