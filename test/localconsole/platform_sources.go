package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The platform source catalogue the console seeds is a source enablement
// record (ev-source-policy-acquisition): data, versioned, default off, with
// canonical keys and aliases. In the target it is DATA-13, written only by
// `platform-source-api` (FN-API-12A) under `platform.sources.change`, which
// has no use case yet; here the composition root plays platform
// administration and files each definition through the store's own seam.
// Nothing is collected because a definition exists: a definition starts
// disabled, and only the keys the record enables are switched on.

//go:embed testdata/platform-sources.json
var platformSourcesRecord []byte

// platformSourceCatalogue is the enablement record's shape.
type platformSourceCatalogue struct {
	Version        int                `json:"version"`
	UpdatedAt      time.Time          `json:"updatedAt"`
	DefaultEnabled bool               `json:"defaultEnabled"`
	EnabledKeys    []string           `json:"enabledKeys"`
	KeyAliases     map[string]string  `json:"keyAliases"`
	UserAgent      string             `json:"userAgent"`
	Definitions    []platformSourceIn `json:"definitions"`
}

type platformSourceIn struct {
	DefinitionId         string `json:"definitionId"`
	Key                  string `json:"key"`
	DisplayName          string `json:"displayName"`
	Method               string `json:"method"`
	Endpoint             string `json:"endpoint"`
	SourceType           string `json:"sourceType"`
	Language             string `json:"language"`
	FetchIntervalSeconds uint32 `json:"fetchIntervalSeconds"`
	RequestsPerHour      uint32 `json:"requestsPerHour"`
	RobotsAllowed        bool   `json:"robotsAllowed"`
	Note                 string `json:"note"`
}

// loadPlatformSourceCatalogue reads the embedded record. It refuses a record
// that enables by default: the pattern's first rule is that nothing is
// fetched until a key is enabled by a reviewed change.
func loadPlatformSourceCatalogue() (platformSourceCatalogue, error) {
	var record platformSourceCatalogue
	if err := json.Unmarshal(platformSourcesRecord, &record); err != nil {
		return platformSourceCatalogue{}, fmt.Errorf("localconsole: platform source record: %w", err)
	}
	if record.DefaultEnabled {
		return platformSourceCatalogue{}, errors.New("localconsole: the platform source record enables by default; enablement is a reviewed change per key")
	}
	return record, nil
}

// enabled reports whether the record switches a key on, after alias
// resolution: every other spelling is an alias, never a second key.
func (c platformSourceCatalogue) enabled(key string) bool {
	for _, k := range c.EnabledKeys {
		if canonical, ok := c.KeyAliases[k]; ok {
			k = canonical
		}
		if k == key {
			return true
		}
	}
	return false
}

// seedPlatformSources files every definition of the record under the
// platform scope, enabling the ones the record enables. The robots decision
// is dated at seed time so an enablement's freshness check can pass in the
// harness; the record says the decision is a fixture and not a read.
func seedPlatformSources(store *outbound.ReferenceStore, record platformSourceCatalogue, clock sk.Clock) error {
	now := clock.Now()
	agent, err := domain.ParseUserAgent(record.UserAgent)
	if err != nil {
		return fmt.Errorf("localconsole: platform source record user agent: %w", err)
	}
	for _, in := range record.Definitions {
		id, err := domain.ParsePlatformSourceDefinitionId(in.DefinitionId)
		if err != nil {
			return fmt.Errorf("localconsole: platform source %q: %w", in.Key, err)
		}
		key, err := domain.ParseSourceKey(in.Key)
		if err != nil {
			return fmt.Errorf("localconsole: platform source %q: %w", in.Key, err)
		}
		method, err := domain.ParseMethod(in.Method)
		if err != nil {
			return fmt.Errorf("localconsole: platform source %q: %w", in.Key, err)
		}
		endpoint, err := domain.ParseEndpoint(in.Endpoint)
		if err != nil {
			return fmt.Errorf("localconsole: platform source %q: %w", in.Key, err)
		}
		sourceType, err := domain.ParseSourceType(in.SourceType)
		if err != nil {
			return fmt.Errorf("localconsole: platform source %q: %w", in.Key, err)
		}
		rate, err := domain.NewRateLimit(time.Duration(in.FetchIntervalSeconds)*time.Second, in.RequestsPerHour)
		if err != nil {
			return fmt.Errorf("localconsole: platform source %q: %w", in.Key, err)
		}
		var robots domain.RobotsDecision
		if method.RespectsRobots() {
			if robots, err = domain.NewRobotsDecision(in.RobotsAllowed, now); err != nil {
				return fmt.Errorf("localconsole: platform source %q: %w", in.Key, err)
			}
		}
		compliance, err := domain.NewCompliance(rate, agent, robots, method, false, false, now)
		if err != nil {
			return fmt.Errorf("localconsole: platform source %q: %w", in.Key, err)
		}
		var language domain.SourceLanguage
		if in.Language != "" {
			if language, err = domain.ParseSourceLanguage(in.Language); err != nil {
				return fmt.Errorf("localconsole: platform source %q: %w", in.Key, err)
			}
		}
		def, _, err := domain.DefinePlatformSource(sk.PlatformScope(), id, key, method, endpoint, sourceType, compliance, now, domain.WithLanguage(language))
		if err != nil {
			return fmt.Errorf("localconsole: platform source %q: %w", in.Key, err)
		}
		if record.enabled(in.Key) {
			if _, err := def.Enable(def.Version(), now); err != nil {
				return fmt.Errorf("localconsole: enabling platform source %q: %w", in.Key, err)
			}
		}
		if err := store.PutDefinition(sk.PlatformScope(), def); err != nil {
			return fmt.Errorf("localconsole: filing platform source %q: %w", in.Key, err)
		}
	}
	return nil
}

// acquirePlatformContexts is the stage's implementation of the adapter's
// PlatformContextSource for `platform-source-api`: one system context built
// in process for the scheduler, the allowlisted service that reads platform
// source definitions to plan fetches (FN-WRK-02), under the platform scope.
// No human principal can obtain this on the platform; the operator's own
// credential is still verified by the adapter before the seam is asked, and
// the seam refuses an unverified principal again rather than trust that order.
type acquirePlatformContexts struct {
	ctx sk.TenantContext
}

var _ inbound.PlatformContextSource = (*acquirePlatformContexts)(nil)

func newAcquirePlatformContexts() (*acquirePlatformContexts, error) {
	ctx, err := sk.NewSystemTenantContext(sk.ServiceScheduler, sk.PlatformScope())
	if err != nil {
		return nil, fmt.Errorf("localconsole: building the harness platform context: %w", err)
	}
	return &acquirePlatformContexts{ctx: ctx}, nil
}

func (p *acquirePlatformContexts) PlatformContext(_ *http.Request, principal sk.Principal) (sk.TenantContext, error) {
	if !principal.Verified || principal.Subject == "" {
		return sk.TenantContext{}, errors.New("localconsole: the platform family needs a verified operator")
	}
	return p.ctx, nil
}
