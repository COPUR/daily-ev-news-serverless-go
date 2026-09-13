package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
)

var t0 = time.Date(2026, 9, 13, 9, 0, 0, 0, time.UTC)

func rate(t *testing.T) domain.RateLimit {
	t.Helper()
	r, err := domain.NewRateLimit(time.Minute, 30)
	if err != nil {
		t.Fatalf("rate: %v", err)
	}
	return r
}

func agent(t *testing.T) domain.UserAgent {
	t.Helper()
	a, err := domain.ParseUserAgent("daily-ev-news/1.0 (+https://example.com/bot)")
	if err != nil {
		t.Fatalf("agent: %v", err)
	}
	return a
}

func robotsAllow(t *testing.T, at time.Time) domain.RobotsDecision {
	t.Helper()
	d, err := domain.NewRobotsDecision(true, at)
	if err != nil {
		t.Fatalf("robots: %v", err)
	}
	return d
}

// A source that says no is not a source this platform reads. The refusal is in
// the aggregate, so no entry point can collect from it by another route.
func TestRobotsDisallowIsRefusedForAScrape(t *testing.T) {
	disallowed, err := domain.NewRobotsDecision(false, t0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = domain.NewCompliance(rate(t), agent(t), disallowed, domain.MethodScrape, false, false, t0)
	if !errors.Is(err, domain.ErrRobotsDisallowed) {
		t.Fatalf("a disallowed scrape was accepted: %v", err)
	}
}

// A robots check that was never made, and one made too long ago, are the same
// thing: the file's author may have changed their mind since.
func TestAScrapeNeedsAFreshRobotsDecision(t *testing.T) {
	if _, err := domain.NewCompliance(rate(t), agent(t), domain.RobotsDecision{}, domain.MethodScrape, false, false, t0); !errors.Is(err, domain.ErrRobotsStale) {
		t.Errorf("a scrape with no robots decision was accepted: %v", err)
	}
	stale := robotsAllow(t, t0.Add(-domain.RobotsFreshness-time.Minute))
	if _, err := domain.NewCompliance(rate(t), agent(t), stale, domain.MethodScrape, false, false, t0); !errors.Is(err, domain.ErrRobotsStale) {
		t.Errorf("a stale robots decision was accepted: %v", err)
	}
	fresh := robotsAllow(t, t0.Add(-time.Hour))
	if _, err := domain.NewCompliance(rate(t), agent(t), fresh, domain.MethodScrape, false, false, t0); err != nil {
		t.Errorf("a fresh robots decision was refused: %v", err)
	}
	// A feed is published for this purpose, so it carries no robots obligation.
	if _, err := domain.NewCompliance(rate(t), agent(t), domain.RobotsDecision{}, domain.MethodFeed, false, false, t0); err != nil {
		t.Errorf("a feed was made to answer for robots.txt: %v", err)
	}
}

// A source behind a paywall or a login that has issued no credential is an
// unconfigured connector, not a target for a workaround.
func TestAnAccessWallIsNeverBypassed(t *testing.T) {
	_, err := domain.NewCompliance(rate(t), agent(t), robotsAllow(t, t0), domain.MethodAPI, true, false, t0)
	if !errors.Is(err, domain.ErrAccessWallBypass) {
		t.Fatalf("a source behind an access wall with no issued credential was accepted: %v", err)
	}
	if _, err := domain.NewCompliance(rate(t), agent(t), robotsAllow(t, t0), domain.MethodAPI, true, true, t0); err != nil {
		t.Fatalf("a source that issued a credential was refused: %v", err)
	}
}

// Honest identification is the premise of every other promise: a source that
// cannot tell who is calling cannot hold this platform to any of them.
func TestTheUserAgentIsHonestAndContactable(t *testing.T) {
	cases := map[string]string{
		"empty":                    "",
		"does not name us":         "SomeBot/1.0 (+https://example.com)",
		"imitates a browser":       "Mozilla/5.0 daily-ev-news (+https://example.com)",
		"imitates another crawler": "daily-ev-news Googlebot/2.1 (+https://example.com)",
		"no way to reach us":       "daily-ev-news/1.0",
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := domain.ParseUserAgent(raw); !errors.Is(err, domain.ErrInvalidUserAgent) {
				t.Errorf("accepted %q: %v", name, err)
			}
		})
	}
	for _, good := range []string{
		"daily-ev-news/1.0 (+https://example.com/bot)",
		"daily-ev-news crawler (contact: ops@example.com)",
	} {
		if _, err := domain.ParseUserAgent(good); err != nil {
			t.Errorf("refused an honest agent %q: %v", good, err)
		}
	}
}

// The pace is a promise, so it has a floor and cannot contradict itself.
func TestTheRateLimitIsAPromiseNotATuningKnob(t *testing.T) {
	if _, err := domain.NewRateLimit(time.Second, 10); !errors.Is(err, domain.ErrInvalidRateLimit) {
		t.Error("a pace below the politeness floor was accepted")
	}
	if _, err := domain.NewRateLimit(time.Minute, 0); !errors.Is(err, domain.ErrInvalidRateLimit) {
		t.Error("an hourly cap of zero was accepted")
	}
	// One per minute allows 60 an hour; claiming 90 is a contradiction.
	if _, err := domain.NewRateLimit(time.Minute, 90); !errors.Is(err, domain.ErrInvalidRateLimit) {
		t.Error("an hourly cap contradicting the interval was accepted")
	}
	if _, err := domain.NewRateLimit(time.Minute, 60); err != nil {
		t.Errorf("a consistent pace was refused: %v", err)
	}
}

// An endpoint is HTTPS, names a public host, and carries no credentials.
func TestTheEndpointIsPublicHttpsAndCarriesNoSecret(t *testing.T) {
	cases := map[string]string{
		"empty":              "",
		"plaintext":          "http://example.com/feed",
		"credentials in url": "https://user:pass@example.com/feed",
		"an address":         "https://203.0.113.10/feed",
		"loopback name":      "https://localhost/feed",
		"mdns name":          "https://printer.local/feed",
		"not a url":          "://%%",
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := domain.ParseEndpoint(raw); !errors.Is(err, domain.ErrInvalidEndpoint) {
				t.Errorf("accepted %q: %v", name, err)
			}
		})
	}
	e, err := domain.ParseEndpoint("https://Example.COM/feed/latest")
	if err != nil {
		t.Fatalf("refused a good endpoint: %v", err)
	}
	if e.Host() != "example.com" {
		t.Errorf("host = %q, want the lower-cased host so an allowlist match is not case-dependent", e.Host())
	}
}

// Every human spelling of a source is an alias, so a source is never enabled
// twice under two spellings of the same name.
func TestASourceKeyIsCanonical(t *testing.T) {
	for name, raw := range map[string]string{
		"empty":            "",
		"upper case":       "ZES",
		"a space":          "solar sarj",
		"a diacritic":      "eşarj",
		"a leading hyphen": "-zes",
		"a dot":            "sharz.net",
		"one character":    "z",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := domain.ParseSourceKey(raw); !errors.Is(err, domain.ErrInvalidSourceKey) {
				t.Errorf("accepted %q: %v", name, err)
			}
		})
	}
	for _, good := range []string{"zes", "solar-sarj", "e-power", "trugo"} {
		if _, err := domain.ParseSourceKey(good); err != nil {
			t.Errorf("refused a canonical key %q: %v", good, err)
		}
	}
}
