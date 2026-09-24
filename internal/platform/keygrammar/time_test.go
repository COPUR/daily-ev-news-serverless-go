package keygrammar_test

import (
	"errors"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
)

func TestKeyTimeIsFixedWidthUTC(t *testing.T) {
	istanbul := time.FixedZone("TRT", 3*60*60)
	for name, tc := range map[string]struct {
		in   time.Time
		want string
	}{
		"whole second":  {time.Date(2026, 9, 24, 12, 0, 0, 0, time.UTC), "2026-09-24T12:00:00.000000000Z"},
		"half second":   {time.Date(2026, 9, 24, 12, 0, 0, 500_000_000, time.UTC), "2026-09-24T12:00:00.500000000Z"},
		"nanosecond":    {time.Date(2026, 9, 24, 12, 0, 0, 1, time.UTC), "2026-09-24T12:00:00.000000001Z"},
		"offset to UTC": {time.Date(2026, 9, 24, 15, 0, 0, 0, istanbul), "2026-09-24T12:00:00.000000000Z"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := keygrammar.KeyTime(tc.in)
			if err != nil || got != tc.want {
				t.Fatalf("KeyTime = %q, %v; want %q", got, err, tc.want)
			}
			if len(got) != len(keygrammar.KeyTimeLayout) {
				t.Fatalf("KeyTime %q is %d bytes, not the fixed %d", got, len(got), len(keygrammar.KeyTimeLayout))
			}
		})
	}
}

// TestKeyTimeSortsAtTheBoundaryRFC3339NanoGetsWrong is the defect DKB-06 found:
// RFC3339Nano renders a whole second as "...:00Z", which sorts after
// "...:00.5Z" because 'Z' is 0x5A and '.' is 0x2E.
func TestKeyTimeSortsAtTheBoundaryRFC3339NanoGetsWrong(t *testing.T) {
	whole := time.Date(2026, 9, 24, 12, 0, 0, 0, time.UTC)
	half := whole.Add(500 * time.Millisecond)
	if !(whole.Format(time.RFC3339Nano) > half.Format(time.RFC3339Nano)) {
		t.Fatal("the RFC3339Nano defect this test guards against no longer reproduces; revisit the test")
	}
	a, _ := keygrammar.KeyTime(whole)
	b, _ := keygrammar.KeyTime(half)
	if !(a < b) {
		t.Fatalf("KeyTime(%v) = %q does not sort before KeyTime(%v) = %q", whole, a, half, b)
	}
}

func TestKeyTimeAndDayBucketRefuseUnsortableTimes(t *testing.T) {
	for name, in := range map[string]time.Time{
		"zero":         {},
		"year 10000":   time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC),
		"before 0001":  time.Date(0, 12, 31, 0, 0, 0, 0, time.UTC),
		"far negative": time.Date(-5, 1, 1, 0, 0, 0, 0, time.UTC),
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := keygrammar.KeyTime(in); !errors.Is(err, keygrammar.ErrTimeInvalid) || got != "" {
				t.Errorf("KeyTime = %q, %v; want %v", got, err, keygrammar.ErrTimeInvalid)
			}
			if got, err := keygrammar.DayBucket(in); !errors.Is(err, keygrammar.ErrTimeInvalid) || got != "" {
				t.Errorf("DayBucket = %q, %v; want %v", got, err, keygrammar.ErrTimeInvalid)
			}
		})
	}
}

func TestDayBucketIsTheUTCDay(t *testing.T) {
	lateEvening := time.Date(2026, 9, 24, 23, 30, 0, 0, time.FixedZone("UTC-2", -2*60*60))
	got, err := keygrammar.DayBucket(lateEvening)
	if err != nil || got != "2026-09-25" {
		t.Fatalf("DayBucket = %q, %v; want the UTC day 2026-09-25", got, err)
	}
}

func TestFixedBucket(t *testing.T) {
	t.Run("the first count puts everything in bucket 00", func(t *testing.T) {
		for _, d := range []string{"art_1", "art_2", "sub-a-1042"} {
			got, err := keygrammar.FixedBucket(keygrammar.FirstBucketCount, d)
			if err != nil || got != "00" {
				t.Fatalf("FixedBucket(%d, %q) = %q, %v; want 00", keygrammar.FirstBucketCount, d, got, err)
			}
		}
	})
	t.Run("assignment is deterministic and within range", func(t *testing.T) {
		first, _ := keygrammar.FixedBucket(16, "art_2m9q4x7k3b8vn5htgpr61z")
		for i := 0; i < 5; i++ {
			again, err := keygrammar.FixedBucket(16, "art_2m9q4x7k3b8vn5htgpr61z")
			if err != nil || again != first {
				t.Fatalf("bucket moved from %q to %q (%v)", first, again, err)
			}
		}
		if first < "00" || first > "15" {
			t.Fatalf("bucket %q is outside 00..15", first)
		}
	})
	for name, tc := range map[string]struct {
		count int
		disc  string
		want  error
	}{
		"zero count":          {0, "a", keygrammar.ErrBucketInvalid},
		"count above maximum": {101, "a", keygrammar.ErrBucketInvalid},
		"empty discriminator": {1, "", keygrammar.ErrValueInvalid},
		"separator":           {1, "a#b", keygrammar.ErrValueInvalid},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := keygrammar.FixedBucket(tc.count, tc.disc)
			if !errors.Is(err, tc.want) || got != "" {
				t.Fatalf("FixedBucket = %q, %v; want %v", got, err, tc.want)
			}
		})
	}
}
