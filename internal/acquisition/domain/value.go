package domain

import (
	"net"
	"net/url"
	"strings"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Bounds. They exist so a policy cannot be written that no reviewer would
// approve and no operator could defend to the source.
const (
	// MinFetchInterval is the politeness floor. A source may ask for slower,
	// never for faster.
	MinFetchInterval = 30 * time.Second
	// MaxBatchLimit bounds one run, so a policy change cannot turn a source
	// into a crawl.
	MaxBatchLimit = 500
	// RobotsFreshness is how long a robots.txt check stays good for. A stale
	// check is treated as no check at all.
	RobotsFreshness = 24 * time.Hour
	// UserAgentToken must appear in every user agent, so the operator of a
	// source can identify and contact this platform from their logs.
	UserAgentToken = "daily-ev-news"
)

// --- identifiers ---------------------------------------------------------------

// SourcePolicyId identifies a tenant's policy for one source.
type SourcePolicyId struct{ value string }

// PlatformSourceDefinitionId identifies a platform-owned source definition.
type PlatformSourceDefinitionId struct{ value string }

// RunId identifies one acquisition run.
type RunId struct{ value string }

// RawItemId identifies one accepted raw item.
type RawItemId struct{ value string }

func parseId(prefix, raw string, what string) (string, error) {
	if err := sk.ValidateOpaqueId(prefix, raw); err != nil {
		return "", newError(CodeInvalidId, "%s is not a %s_ identifier in the opaque grammar", what, prefix)
	}
	return raw, nil
}

// ParseSourcePolicyId validates a policy identifier.
func ParseSourcePolicyId(raw string) (SourcePolicyId, error) {
	v, err := parseId("src", raw, "a source policy id")
	return SourcePolicyId{value: v}, err
}

// ParsePlatformSourceDefinitionId validates a platform definition identifier.
func ParsePlatformSourceDefinitionId(raw string) (PlatformSourceDefinitionId, error) {
	v, err := parseId("psd", raw, "a platform source definition id")
	return PlatformSourceDefinitionId{value: v}, err
}

// ParseRunId validates a run identifier.
func ParseRunId(raw string) (RunId, error) {
	v, err := parseId("run", raw, "a run id")
	return RunId{value: v}, err
}

// ParseRawItemId validates a raw item identifier.
func ParseRawItemId(raw string) (RawItemId, error) {
	v, err := parseId("raw", raw, "a raw item id")
	return RawItemId{value: v}, err
}

func (i SourcePolicyId) String() string             { return i.value }
func (i SourcePolicyId) IsZero() bool               { return i.value == "" }
func (i PlatformSourceDefinitionId) String() string { return i.value }
func (i PlatformSourceDefinitionId) IsZero() bool   { return i.value == "" }
func (i RunId) String() string                      { return i.value }
func (i RunId) IsZero() bool                        { return i.value == "" }
func (i RawItemId) String() string                  { return i.value }
func (i RawItemId) IsZero() bool                    { return i.value == "" }

// --- source key ----------------------------------------------------------------

// SourceKey is the canonical name of a source: lower-case, no diacritics, no
// spaces. Every human spelling is an alias resolved at the boundary, so a
// source is never enabled twice under two spellings of the same name.
type SourceKey struct{ value string }

// ParseSourceKey validates the canonical form. It deliberately refuses the
// variants an operator is likely to type, so those go through the alias table
// instead of becoming a second source.
func ParseSourceKey(raw string) (SourceKey, error) {
	if raw == "" {
		return SourceKey{}, newError(CodeInvalidSourceKey, "a source key is empty")
	}
	if len(raw) < 2 || len(raw) > 64 {
		return SourceKey{}, newError(CodeInvalidSourceKey, "a source key is 2 to 64 characters")
	}
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case c == '-' && i != 0 && i != len(raw)-1:
		default:
			return SourceKey{}, newError(CodeInvalidSourceKey,
				"a source key is lower-case letters, digits and interior hyphens; alias every other spelling")
		}
	}
	return SourceKey{value: raw}, nil
}

func (k SourceKey) String() string { return k.value }
func (k SourceKey) IsZero() bool   { return k.value == "" }

// --- method --------------------------------------------------------------------

// Method is how this platform reaches a source. The list is closed: a method
// nobody has reviewed is not a method.
type Method string

const (
	// MethodFeed is a syndication feed the source publishes for this purpose.
	MethodFeed Method = "feed"
	// MethodAPI is an API the source offers, used with credentials it issued.
	MethodAPI Method = "api"
	// MethodScrape reads pages a source publishes publicly. It carries the
	// heaviest obligations, because the source did not publish them for this.
	MethodScrape Method = "scrape"
)

// ParseMethod validates the method.
func ParseMethod(raw string) (Method, error) {
	switch Method(raw) {
	case MethodFeed, MethodAPI, MethodScrape:
		return Method(raw), nil
	default:
		return "", newError(CodeInvalidMethod, "a source method is one of feed, api or scrape")
	}
}

// RespectsRobots reports whether this method must honour robots.txt. Reading
// pages a source published for people means honouring the file that says which
// of them a machine may read.
func (m Method) RespectsRobots() bool { return m == MethodScrape }

func (m Method) String() string { return string(m) }

// --- source type ---------------------------------------------------------------

// SourceType records provenance. An official source is preferred because it is
// the party entitled to publish the fact.
type SourceType string

const (
	SourceOfficial   SourceType = "official"
	SourceAggregator SourceType = "aggregator"
	SourceCommunity  SourceType = "community"
)

// ParseSourceType validates the provenance class.
func ParseSourceType(raw string) (SourceType, error) {
	switch SourceType(raw) {
	case SourceOfficial, SourceAggregator, SourceCommunity:
		return SourceType(raw), nil
	default:
		return "", newError(CodeInvalidSourceType, "a source type is one of official, aggregator or community")
	}
}

func (t SourceType) String() string { return string(t) }

// --- endpoint ------------------------------------------------------------------

// Endpoint is where a source is read from. It is HTTPS, it names a host rather
// than an address, and it carries no credentials: a secret in a URL is a secret
// in every log that URL reaches.
type Endpoint struct {
	value string
	host  string
}

// ParseEndpoint validates the endpoint.
func ParseEndpoint(raw string) (Endpoint, error) {
	if raw == "" {
		return Endpoint{}, newError(CodeInvalidEndpoint, "an endpoint is empty")
	}
	if len(raw) > 2048 {
		return Endpoint{}, newError(CodeInvalidEndpoint, "an endpoint is longer than 2048 characters")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return Endpoint{}, newError(CodeInvalidEndpoint, "an endpoint is not a URL")
	}
	if u.Scheme != "https" {
		return Endpoint{}, newError(CodeInvalidEndpoint, "an endpoint is HTTPS; plaintext exposes the request and the response")
	}
	if u.User != nil {
		return Endpoint{}, newError(CodeInvalidEndpoint,
			"an endpoint carries no credentials; a secret in a URL is a secret in every log that URL reaches")
	}
	host := u.Hostname()
	if host == "" {
		return Endpoint{}, newError(CodeInvalidEndpoint, "an endpoint names no host")
	}
	if ip := net.ParseIP(host); ip != nil {
		return Endpoint{}, newError(CodeInvalidEndpoint,
			"an endpoint names a host, not an address; an address cannot be checked against an allowlist that survives a move")
	}
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".local") {
		return Endpoint{}, newError(CodeInvalidEndpoint, "an endpoint is a public host")
	}
	return Endpoint{value: raw, host: strings.ToLower(host)}, nil
}

func (e Endpoint) String() string { return e.value }
func (e Endpoint) Host() string   { return e.host }
func (e Endpoint) IsZero() bool   { return e.value == "" }

// --- rate limit ----------------------------------------------------------------

// RateLimit is the pace this platform promises a source. It is part of the
// policy because it is a promise, not a tuning knob.
type RateLimit struct {
	interval time.Duration
	perHour  uint32
}

// NewRateLimit validates the pace. The floor is politeness; a source that asks
// for slower gets slower, and none gets faster.
func NewRateLimit(interval time.Duration, perHour uint32) (RateLimit, error) {
	if interval < MinFetchInterval {
		return RateLimit{}, newError(CodeInvalidRateLimit,
			"a fetch interval is at least %s; a faster one is not a pace this platform will promise", MinFetchInterval)
	}
	if perHour == 0 || perHour > 120 {
		return RateLimit{}, newError(CodeInvalidRateLimit, "an hourly cap is between 1 and 120 requests")
	}
	if implied := uint32(time.Hour / interval); perHour > implied {
		return RateLimit{}, newError(CodeInvalidRateLimit,
			"an hourly cap of %d contradicts an interval of %s, which allows %d", perHour, interval, implied)
	}
	return RateLimit{interval: interval, perHour: perHour}, nil
}

func (r RateLimit) Interval() time.Duration { return r.interval }
func (r RateLimit) PerHour() uint32         { return r.perHour }
func (r RateLimit) IsZero() bool            { return r.interval == 0 }

// --- user agent ----------------------------------------------------------------

// UserAgent is how this platform identifies itself. It is honest: it names this
// platform and offers a way to reach its operator, so a source can ask it to
// stop without having to block an address.
type UserAgent struct{ value string }

// ParseUserAgent validates the identification. Imitating a browser or another
// client is refused here rather than in review, because it is the one change
// that makes every other promise in the policy unverifiable by the source.
func ParseUserAgent(raw string) (UserAgent, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return UserAgent{}, newError(CodeInvalidUserAgent, "a user agent is empty")
	}
	if len(trimmed) > 256 {
		return UserAgent{}, newError(CodeInvalidUserAgent, "a user agent is longer than 256 characters")
	}
	lowered := strings.ToLower(trimmed)
	if !strings.Contains(lowered, UserAgentToken) {
		return UserAgent{}, newError(CodeInvalidUserAgent,
			"a user agent names this platform, so a source can identify it in their logs")
	}
	// The shapes that exist to look like something else.
	for _, impersonation := range []string{"mozilla/", "chrome/", "safari/", "edge/", "gecko", "webkit", "googlebot", "bingbot"} {
		if strings.Contains(lowered, impersonation) {
			return UserAgent{}, newError(CodeInvalidUserAgent,
				"a user agent does not imitate a browser or another crawler; honest identification is the premise of every other promise here")
		}
	}
	if !strings.Contains(lowered, "http://") && !strings.Contains(lowered, "https://") && !strings.Contains(lowered, "@") {
		return UserAgent{}, newError(CodeInvalidUserAgent,
			"a user agent carries a contact URL or address, so a source can ask this platform to stop")
	}
	return UserAgent{value: trimmed}, nil
}

func (u UserAgent) String() string { return u.value }
func (u UserAgent) IsZero() bool   { return u.value == "" }

// --- robots --------------------------------------------------------------------

// RobotsDecision is what the source's robots.txt said about the path this
// policy reads, and when it was asked.
type RobotsDecision struct {
	allowed   bool
	checkedAt time.Time
}

// NewRobotsDecision records a robots.txt check.
func NewRobotsDecision(allowed bool, checkedAt time.Time) (RobotsDecision, error) {
	if checkedAt.IsZero() {
		return RobotsDecision{}, newError(CodeRobotsStale, "a robots decision records when it was made")
	}
	return RobotsDecision{allowed: allowed, checkedAt: checkedAt.UTC()}, nil
}

// Allowed reports the answer.
func (r RobotsDecision) Allowed() bool { return r.allowed }

// CheckedAt reports when the file was read.
func (r RobotsDecision) CheckedAt() time.Time { return r.checkedAt }

// IsZero reports that no check was ever made, which is not the same as a
// check that said yes.
func (r RobotsDecision) IsZero() bool { return r.checkedAt.IsZero() }

// FreshAt reports whether the decision is still good at this instant. A stale
// check is treated as no check: the file may have changed, and the whole point
// of reading it is that its author may change their mind.
func (r RobotsDecision) FreshAt(now time.Time) bool {
	if r.IsZero() {
		return false
	}
	age := now.UTC().Sub(r.checkedAt)
	return age >= 0 && age <= RobotsFreshness
}

// --- compliance ----------------------------------------------------------------

// Compliance is the set of promises a policy makes to a source. Every field is
// required, because the reason to record them is that someone may have to
// answer for them.
type Compliance struct {
	rateLimit          RateLimit
	userAgent          UserAgent
	robots             RobotsDecision
	requiresCredential bool
}

// NewCompliance assembles the promises and refuses the combinations that make
// this platform an impolite client.
//
// The two refusals that matter: a scrape whose robots.txt says no is refused
// outright, and a source behind a paywall or a login is refused unless the
// operator has recorded that the source issued a credential for this use. An
// unavailable source is an unconfigured connector, never a target for a
// workaround.
func NewCompliance(rate RateLimit, agent UserAgent, robots RobotsDecision, method Method, requiresCredential, hasIssuedCredential bool, now time.Time) (Compliance, error) {
	if rate.IsZero() {
		return Compliance{}, newError(CodeInvalidRateLimit, "a policy states the pace it promises")
	}
	if agent.IsZero() {
		return Compliance{}, newError(CodeInvalidUserAgent, "a policy states how this platform identifies itself")
	}
	if method.RespectsRobots() {
		if robots.IsZero() {
			return Compliance{}, newError(CodeRobotsStale,
				"a scrape policy records a robots.txt decision before it may be enabled")
		}
		if !robots.Allowed() {
			return Compliance{}, newError(CodeRobotsDisallowed,
				"robots.txt refuses this path; a source that says no is not a source this platform reads")
		}
		if !robots.FreshAt(now) {
			return Compliance{}, newError(CodeRobotsStale,
				"the robots.txt decision is older than %s; its author may have changed their mind", RobotsFreshness)
		}
	}
	if requiresCredential && !hasIssuedCredential {
		return Compliance{}, newError(CodeAccessWallBypass,
			"this source is behind a paywall or a login and has issued no credential for this use; that is an unconfigured connector, not something to work around")
	}
	return Compliance{rateLimit: rate, userAgent: agent, robots: robots, requiresCredential: requiresCredential}, nil
}

// RehydrateCompliance rebuilds stored promises without re-running the
// freshness rule.
//
// A stored policy may well be stale; that is what AuthoriseRun is for, and it
// is checked at the moment a run is admitted. Refusing to load a stale policy
// would make it unreadable, and so unfixable.
func RehydrateCompliance(rate RateLimit, agent UserAgent, robots RobotsDecision, requiresCredential bool) Compliance {
	return Compliance{rateLimit: rate, userAgent: agent, robots: robots, requiresCredential: requiresCredential}
}

func (c Compliance) RateLimit() RateLimit     { return c.rateLimit }
func (c Compliance) UserAgent() UserAgent     { return c.userAgent }
func (c Compliance) Robots() RobotsDecision   { return c.robots }
func (c Compliance) RequiresCredential() bool { return c.requiresCredential }
func (c Compliance) IsZero() bool             { return c.rateLimit.IsZero() }
