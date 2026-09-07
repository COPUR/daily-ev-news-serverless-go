package sharedkernel

import "time"

// Clock supplies the current time in UTC. Production code injects
// SystemClock; tests inject FixedClock so that no test reads a real clock.
type Clock interface {
	Now() time.Time
}

// SystemClock reads the operating-system clock in UTC.
type SystemClock struct{}

// Now returns the current UTC time.
func (SystemClock) Now() time.Time { return time.Now().UTC() }

// FixedClock always returns the same instant.
type FixedClock struct {
	at time.Time
}

// NewFixedClock returns a clock frozen at the given instant (converted to UTC).
func NewFixedClock(at time.Time) FixedClock { return FixedClock{at: at.UTC()} }

// Now returns the frozen instant.
func (c FixedClock) Now() time.Time { return c.at }
