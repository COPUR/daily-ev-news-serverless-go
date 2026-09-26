package keygrammar

import (
	"strconv"
	"time"
)

// KeyTimeLayout is the one layout a time takes inside any key or GSI key
// (ADR-0003 clause 11.4). Every field is fixed width and the value is always
// UTC, so byte order is time order. time.RFC3339Nano is not a key format: it
// drops trailing zeros, and "...:00Z" then sorts after "...:00.5Z".
const KeyTimeLayout = "2006-01-02T15:04:05.000000000Z"

// KeyTimeBytes is the fixed width of a rendered key time.
const KeyTimeBytes = len(KeyTimeLayout)

// DayBucketLayout is the UTC day bucket in a listing key.
const DayBucketLayout = "2006-01-02"

// KeyTime renders t in UTC at nanosecond precision, always KeyTimeBytes long.
// It refuses the zero time, which is what a forgotten timestamp is, and years
// outside 0000..9999, which would change the width.
func KeyTime(t time.Time) (string, error) {
	u, err := keyInstant(t)
	if err != nil {
		return "", err
	}
	return u.Format(KeyTimeLayout), nil
}

// ParseKeyTime reads a key time back. Only the canonical rendering is
// accepted, so a value that parses is a value KeyTime would have written.
func ParseKeyTime(value string) (time.Time, error) {
	if len(value) != KeyTimeBytes {
		return time.Time{}, newError(CodeTimeInvalid, "a key time is exactly "+strconv.Itoa(KeyTimeBytes)+" bytes")
	}
	t, err := time.Parse(KeyTimeLayout, value)
	if err != nil {
		return time.Time{}, newError(CodeTimeInvalid, "a key time does not parse")
	}
	if rendered, err := KeyTime(t); err != nil || rendered != value {
		return time.Time{}, newError(CodeTimeInvalid, "a key time is not canonical")
	}
	return t.UTC(), nil
}

// DayBucket renders the UTC calendar day of t as YYYY-MM-DD. A time given in
// another zone is converted first, so 23:30 at UTC-05:00 falls in the next
// UTC day.
func DayBucket(t time.Time) (string, error) {
	u, err := keyInstant(t)
	if err != nil {
		return "", err
	}
	return u.Format(DayBucketLayout), nil
}

func keyInstant(t time.Time) (time.Time, error) {
	if t.IsZero() {
		return time.Time{}, newError(CodeTimeInvalid, "a key time needs a time; the zero time is a forgotten one")
	}
	u := t.UTC()
	if y := u.Year(); y < 0 || y > 9999 {
		return time.Time{}, newError(CodeTimeInvalid, "a key time must fall in years 0000..9999 to keep its width")
	}
	return u, nil
}
