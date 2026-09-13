package sharedkernel

import (
	"strconv"
	"sync"
	"time"
)

// Clock is the only source of time in domain and application code, so tests are
// deterministic and every timestamp is UTC.
type Clock interface {
	Now() time.Time
}

// IdGenerator is the only source of new identifiers, for the same reason.
type IdGenerator interface {
	NewId() string
}

// SystemClock reads the wall clock and normalises to UTC.
type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now().UTC() }

// FixedClock returns the same instant until Advance is called. Safe for
// concurrent use so race tests can share one.
type FixedClock struct {
	mu  sync.Mutex
	now time.Time
}

// NewFixedClock starts a clock at the given instant, normalised to UTC.
func NewFixedClock(at time.Time) *FixedClock { return &FixedClock{now: at.UTC()} }

func (c *FixedClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

// Advance moves the clock forward.
func (c *FixedClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// CountingIdGenerator returns the seed first, then the seed with an increasing
// suffix, so a test can name the identifier it expects.
type CountingIdGenerator struct {
	mu   sync.Mutex
	seed string
	n    int
}

// NewCountingIdGenerator seeds a deterministic generator.
func NewCountingIdGenerator(seed string) *CountingIdGenerator {
	return &CountingIdGenerator{seed: seed}
}

func (g *CountingIdGenerator) NewId() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	n := g.n
	g.n++
	if n == 0 {
		return g.seed
	}
	suffix := strconv.Itoa(n)
	if len(suffix) >= len(g.seed) {
		return suffix
	}
	return g.seed[:len(g.seed)-len(suffix)] + suffix
}
