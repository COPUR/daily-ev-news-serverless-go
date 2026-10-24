package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	cntin "github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The Acquire stage is the Acquisition context: the ACQUIRE step of the
// pipeline, where a tenant decides which sources this platform may collect
// from and what it promises them. Its pages are derived from two places:
//
//   - internal/acquisition/domain/sourcepolicy.go for a source policy, which
//     has no transition table. Its state is the enabled flag, and the verbs a
//     page offers are the guards on Enable ("already enabled"), Disable
//     ("already disabled"), ReviseCompliance (refused for a subscription) and
//     AuthoriseRun (refused while disabled). policyVerbsFor says so.
//   - internal/acquisition/domain/state.go for an acquisition run, whose
//     runTransitions table is read through CheckRunTransition at request
//     time. acquisitionRunVerbsFor offers exactly the pairs the table allows that a route
//     can reach.
//
// The wire contract is internal/acquisition/adapters/inbound. The routes under
// /sources are FN-API-02 `source-api`; the routes under /acquisition-runs are
// harness-only (no BOM row: in the target FN-WRK-03 starts, feeds and ends a
// run as a system principal) and every page that offers them says so.
//
// The saved surface design (scratchpad design-acquisition.json) is followed
// with three divergences, each because the code wins: its subscribe screen is
// not built, because no route lists platform definitions and this constructor
// seeds none; its separate runs list is folded into a harness-only panel on
// the list page; and its detail screen's "last PolicyResult received" is not
// kept, because the list row carries the same four fields and is re-read on
// every render.

type acquireStage struct {
	handler *inbound.Handler
	// platform is FN-API-12A's family, mounted under /v1/platform/sources and
	// answered through the in-process system context; record is the
	// enablement record it was seeded from, shown on the harness page.
	platform *inbound.PlatformHandler
	record   platformSourceCatalogue
	log      *slog.Logger
	clock    sk.Clock
	// ids mints raw item identifiers the way FN-WRK-03 would: a raw item id
	// is never typed by an operator (recordItemRequest's comment).
	ids sk.IdGenerator

	// runs is the console's memory of what the run routes answered, keyed by
	// the tenant the route admitted the command for and then by run id. It
	// is not a read: the context offers no run read (AcquisitionRunRepository
	// has no List and there is no GET route; gap G-02), so a run can only be
	// acted on, and the last reply is all a page can show. It is written only
	// from a 2xx the route returned for a path naming that tenant, which is
	// the route's own proof that the asserted tenant was the admitted one,
	// and it is shown only after the source list route admitted the operator
	// to that tenant on this request. It is gone when the process ends.
	mu   sync.Mutex
	runs map[string]map[string]acquisitionRunWire

	// store and rawItems are the context's in-memory store and the raw item
	// store behind the handler. The relay stage reads the outbox the commits
	// here wrote, and Content's normalizer reads the bodies back; the item
	// form writes a body there once the route has accepted its receipt. No
	// page reads either.
	store    *outbound.Store
	rawItems *outbound.FileRawItemStore
}

// newAcquireStage builds Acquisition's real adapter over its in-memory store,
// the way a composition root would, minus the process. It needs nothing beyond
// the admission source, the clock and the logger.
// newAcquireStage builds the stage. The connector options are the http
// client's own and exist so a test can let an httptest server stand in for a
// real host; the console passes none, so it reads the real internet or
// nothing.
//
// The console's placement is the cell both acquisition stores commit in, as it
// is the article store's: every fact they render at commit names it (DKP-13).
func newAcquireStage(admission httpauth.AdmissionSource, clock sk.Clock, log *slog.Logger, placement string, opts ...stageOption) (*acquireStage, error) {
	cfg := newStageConfig(opts)
	cell, err := keygrammar.ParseCellId(placement)
	if err != nil {
		return nil, err
	}
	store, err := outbound.NewStore(cell)
	if err != nil {
		return nil, err
	}
	refs, err := outbound.NewReferenceStore(cell)
	if err != nil {
		return nil, err
	}
	// The platform catalogue is seeded from the enablement record the way
	// platform administration would file it (platform_sources.go): DATA-13
	// in the target, written only by platform-source-api.
	record, err := loadPlatformSourceCatalogue()
	if err != nil {
		return nil, err
	}
	if err := seedPlatformSources(refs, record, clock); err != nil {
		return nil, err
	}
	// The connector seam. This is the one stage that reads the outside world
	// on a tenant's behalf, so it is the one place the harness wires a real
	// fetcher and a place to keep what it reads. The bodies go under
	// CONSOLE_DATA_DIR when the process names one and a temporary directory
	// otherwise, so a developer who wants the collected bytes to survive a
	// restart says where they should live.
	rawItems, err := outbound.NewFileRawItemStore(consoleRawItemRoot())
	if err != nil {
		return nil, err
	}
	var fetcher application.SourceFetcher = outbound.NewFeedFetcher()
	if cfg.fetcher != nil {
		fetcher = cfg.fetcher(fetcher)
	}
	svc, err := application.NewService(
		store.Policies(), refs.Definitions(), store.Runs(), clock, cfg.ids,
		application.WithConnector(fetcher, rawItems),
	)
	if err != nil {
		return nil, err
	}
	handler, err := inbound.NewHandler(svc, httpauth.RequestContextPrincipals{}, admission, clock, inbound.Options{
		MaxStaleness: admissionStaleness, Logger: log,
	})
	if err != nil {
		return nil, err
	}
	// The platform family (FN-API-12A platform-source-api) answers only
	// under the system context the harness builds in process.
	contexts, err := newAcquirePlatformContexts()
	if err != nil {
		return nil, err
	}
	platform, err := inbound.NewPlatformHandler(svc, httpauth.RequestContextPrincipals{}, clock, inbound.PlatformOptions{
		Contexts: contexts, Logger: log,
	})
	if err != nil {
		return nil, err
	}
	return &acquireStage{
		handler: handler, platform: platform, record: record, log: log, clock: clock,
		ids: sk.RandomIdGenerator{}, runs: map[string]map[string]acquisitionRunWire{},
		store: store, rawItems: rawItems,
	}, nil
}

func (s *acquireStage) Slug() string      { return "acquire" }
func (s *acquireStage) Name() string      { return "Acquire" }
func (s *acquireStage) Templates() string { return acquireTemplates + acquireValidateTemplates }
func (s *acquireStage) Summary() string {
	return "Acquisition: the policy under which this platform may collect from a source. A tenant registers a private source or subscribes to a platform definition, states the promises it makes to it, and enables or disables it (FN-API-02 source-api). Runs are started, fed and ended by hand here through harness-only routes with no BOM row; in the target FN-WRK-03 does that as a system principal."
}

// Mount attaches Acquisition's real routes: the source collection and
// everything under it, and the harness-only run collection and everything
// under it.
func (s *acquireStage) Mount(mux *http.ServeMux) {
	routes := s.handler.Routes()
	mux.Handle("/v1/tenants/{tenantId}/sources", routes)
	mux.Handle("/v1/tenants/{tenantId}/sources/", routes)
	mux.Handle("/v1/tenants/{tenantId}/acquisition-runs", routes)
	mux.Handle("/v1/tenants/{tenantId}/acquisition-runs/", routes)
	mux.Handle(inbound.PlatformSourcesPath, s.platform.Routes())
}

func (s *acquireStage) Pages(mux *http.ServeMux, c *Console) {
	mux.HandleFunc("GET /acquire", func(w http.ResponseWriter, r *http.Request) { s.list(w, r, c) })
	mux.HandleFunc("GET /acquire/validate", func(w http.ResponseWriter, r *http.Request) { s.validatePage(w, r, c) })
	mux.HandleFunc("POST /acquire/validate", func(w http.ResponseWriter, r *http.Request) { s.validate(w, r, c) })
	mux.HandleFunc("POST /acquire/register", func(w http.ResponseWriter, r *http.Request) { s.register(w, r, c) })
	mux.HandleFunc("POST /acquire/subscribe", func(w http.ResponseWriter, r *http.Request) { s.subscribe(w, r, c) })
	mux.HandleFunc("GET /acquire/platform", func(w http.ResponseWriter, r *http.Request) { s.platformCatalogue(w, r, c) })
	mux.HandleFunc("GET /acquire/{sourcePolicyId}", func(w http.ResponseWriter, r *http.Request) { s.detail(w, r, c) })
	mux.HandleFunc("POST /acquire/{sourcePolicyId}/{action}", func(w http.ResponseWriter, r *http.Request) { s.act(w, r, c) })
	mux.HandleFunc("GET /acquire/runs/{runId}", func(w http.ResponseWriter, r *http.Request) { s.run(w, r, c) })
	mux.HandleFunc("POST /acquire/runs/{runId}/{action}", func(w http.ResponseWriter, r *http.Request) { s.actOnRun(w, r, c) })
}

// RefusalCopy is the operator's words for the codes Acquisition's problem.go
// adds to the shared set. Keyed on the code; every line says what the route
// said and no more.
func (s *acquireStage) RefusalCopy() map[string]string { return acquireRefusalCopy }

var acquireRefusalCopy = map[string]string{
	// Connector outcomes. Each says what happened and what the operator can
	// do about it; none says "nothing was decided" for a read that was made.
	"source_refused":               "The source answered and refused this platform. That is the source's decision, and it is recorded rather than worked around: check whether the endpoint expects a credential, or whether this platform's user agent has been blocked.",
	"source_unreachable":           "The source could not be reached — it did not resolve, did not answer, or its certificate could not be trusted. Nothing was collected and nothing was changed. Check the endpoint, then try again.",
	"source_rate_limited":          "The source asked this platform to read it less often. Wait before reading it again; reading harder is exactly what the policy's rate limit exists to prevent.",
	"source_unreadable":            "The source answered with something this method cannot read. A feed endpoint must serve a feed: check that the URL is the feed itself and not the page that links to it.",
	"source_too_large":             "The source answered with more than this connector reads in one pass. That is a bulk export rather than a syndication feed.",
	"source_timed_out":             "The source did not answer within the time this connector waits. Nothing was collected; the run records the timeout and can be started again.",
	"source_policy_not_found":      "No source policy with that identifier exists in this tenant. One that exists for another tenant looks exactly the same from here.",
	"source_policy_already_exists": "A source policy with that identifier already exists here. If this is a retry, the earlier request succeeded; open it from the list.",
	"platform_source_not_found":    "No platform source definition with that identifier exists. The platform catalogue is not this tenant's to write.",
	"run_not_found":                "No acquisition run with that identifier exists in this tenant.",
	"run_already_exists":           "A run with that identifier already exists. If this is a retry, the earlier start succeeded.",
	"invalid_id":                   "An identifier was not in the opaque grammar. Identifiers are generated by the platform; leave the field empty.",
	"invalid_source_key":           "A source key is 2 to 64 lower-case letters, digits and interior hyphens. Any other spelling is an alias, not a second source.",
	"invalid_method":               "The method is feed, api or scrape. A method nobody has reviewed is not a method.",
	"invalid_endpoint":             "An endpoint is an HTTPS URL naming a public host: no credentials in it, no IP address, no localhost.",
	"invalid_source_type":          "The source type is official, aggregator or community.",
	"invalid_rate_limit":           "The pace is one this platform will not promise: the interval is at least 30 seconds, the hourly cap is 1 to 120, and the cap cannot exceed what the interval allows.",
	"invalid_user_agent":           "The user agent must name daily-ev-news, carry a contact URL or address, and not imitate a browser or another crawler.",
	"robots_stale":                 "A scrape policy needs a robots.txt decision made within the last 24 hours. Record when it was checked, or record a fresh check under Revise compliance.",
	"robots_disallowed":            "robots.txt refuses this path. A source that says no is not a source this platform reads; there is nothing to correct here.",
	"access_wall_bypass":           "This source is behind a paywall or login and has issued no credential for this use. That is an unconfigured connector, not something to work around.",
	"policy_disabled":              "This policy, or the platform definition it follows, is disabled, so it collects nothing. Enable it first.",
	"subscription_stale":           "This policy follows a platform definition and has no promises of its own, or the definition has moved on since the subscription. Subscribe again to take the current definition; nothing here can be edited.",
	"invalid_batch_limit":          "A batch limit is between 1 and 500 items. An unbounded read is a crawl.",
	"invalid_receipt":              "A receipt needs an item id, a source item id, an object class, the hash of the bytes read and the time they were read.",
	"duplicate_item":               "This run already holds that source item. Nothing was recorded twice.",
	"batch_limit_exceeded":         "The run has reached the batch limit fixed when it started. Complete it; another attempt is another run.",
	"invalid_reason":               "A failed run records why. Give the reason, or complete the run instead.",
}

// --- the wire contract, as this client reads it -------------------------------

// policySummaryWire is one row of the inventory. It carries no endpoint, user
// agent or robots decision: the route's summary omits them on purpose, and
// there is no single-policy read, so this row is all a page knows of a policy.
type policySummaryWire struct {
	SourcePolicyId string `json:"sourcePolicyId"`
	Key            string `json:"key"`
	Method         string `json:"method"`
	SourceType     string `json:"sourceType"`
	Enabled        bool   `json:"enabled"`
	IsSubscription bool   `json:"isSubscription"`
	Language       string `json:"language"`
	Version        uint64 `json:"version"`
}

// definitionWire is a platform definition as the catalogue route answers it.
// It carries the endpoint: a subscriber is entitled to know which host it
// would be reading.
type definitionWire struct {
	DefinitionId string `json:"definitionId"`
	Key          string `json:"key"`
	Method       string `json:"method"`
	Endpoint     string `json:"endpoint"`
	SourceType   string `json:"sourceType"`
	Language     string `json:"language"`
	Enabled      bool   `json:"enabled"`
	Version      uint64 `json:"version"`
}

type definitionListWire struct {
	Items      []definitionWire `json:"items"`
	NextCursor string           `json:"nextCursor,omitempty"`
}

type policyListWire struct {
	Items      []policySummaryWire `json:"items"`
	NextCursor string              `json:"nextCursor,omitempty"`
}

// policyWire is what a policy command answers: enough to act on, never the
// configuration.
type policyWire struct {
	SourcePolicyId string `json:"sourcePolicyId"`
	Key            string `json:"key"`
	Enabled        bool   `json:"enabled"`
	Version        uint64 `json:"version"`
}

// acquisitionRunWire is the state of one run as the last command answered it.
type acquisitionRunWire struct {
	RunId          string `json:"runId"`
	SourcePolicyId string `json:"sourcePolicyId"`
	State          string `json:"state"`
	ItemCount      uint32 `json:"itemCount"`
	Language       string `json:"language"`
	Version        uint64 `json:"version"`
	TerminalReason string `json:"terminalReason"`
}

// --- verbs from the aggregates ------------------------------------------------

// policyVerb is one command a source policy would accept from its state, with
// the page action that sends it.
type policyVerb struct {
	Action  string
	Label   string
	Note    string
	Harness bool
}

// policyVerbsFor derives the verbs from SourcePolicy's guards, because the
// aggregate has no transition table: its state is the enabled flag and a
// facet, whether it follows a platform definition. Each verb names the guard
// that would refuse it in the other state, so the derivation can be checked
// against internal/acquisition/domain/sourcepolicy.go line by line:
//
//   - Enable is refused when already enabled (illegal_transition), so it is
//     offered only while disabled.
//   - Disable is refused when already disabled, so only while enabled.
//   - ReviseCompliance is refused for a subscription (subscription_stale),
//     so only for a private policy, in either state.
//   - AuthoriseRun refuses a disabled policy (policy_disabled), so a run is
//     offered only while enabled. The route is harness-only.
func policyVerbsFor(enabled, subscription bool) []policyVerb {
	var out []policyVerb
	if !enabled {
		out = append(out, policyVerb{Action: "enable", Label: "Enable", Note: "The promises are re-checked at this moment; a scrape whose robots.txt decision has gone stale is refused."})
	} else {
		out = append(out, policyVerb{Action: "disable", Label: "Disable", Note: "Stopping is always allowed. A disabled policy collects nothing and receives no fan-out."})
	}
	if !subscription {
		out = append(out, policyVerb{Action: "revise", Label: "Revise compliance", Note: "States new promises. No read returns the current ones, so the form is empty by construction."})
	}
	if enabled {
		out = append(out, policyVerb{Action: "run", Label: "Start run", Harness: true, Note: "Harness only: no BOM row serves an operator-started run. The route answers 202, a receipt of committed intent, not a claim that anything was read."})
	}
	return out
}

// policyVerbRoutes is the transport mapping from a page action to the route.
// This is not the verb set, which policyVerbsFor derives; it is where each
// verb is sent.
var policyVerbRoutes = map[string]struct{ method, suffix string }{
	"enable":  {http.MethodPost, "/enablement"},
	"disable": {http.MethodDelete, "/enablement"},
	"revise":  {http.MethodPost, "/compliance-revisions"},
}

// acquisitionRunVerb is one transition legal from a run's state, with the state it leads
// to and the page action that sends it.
type acquisitionRunVerb struct {
	Action string
	To     string
	Label  string
}

// acquisitionRunVerbRoutes maps a target state to the route that reaches it. A target
// state absent here is one no route reaches: FETCHING is entered only by the
// start route, which commits ACCEPTED → FETCHING in one write, so a page never
// sees ACCEPTED and never offers that pair.
var acquisitionRunVerbRoutes = map[domain.RunState]struct{ action, label, suffix string }{
	domain.StateCompleted: {"complete", "Complete run", "/completion"},
	domain.StateFailed:    {"fail", "Fail run", "/failure"},
}

// acquisitionRunVerbsFor reads the run transition table through CheckRunTransition. It
// is the only place the console decides what a run page offers, and it
// decides nothing itself: a pair the table refuses is absent from the page.
func acquisitionRunVerbsFor(state string) []acquisitionRunVerb {
	from, err := domain.ParseRunState(state)
	if err != nil {
		return nil
	}
	var out []acquisitionRunVerb
	for _, to := range domain.AllRunStates() {
		if domain.CheckRunTransition(from, to) != nil {
			continue
		}
		route, reachable := acquisitionRunVerbRoutes[to]
		if !reachable {
			continue
		}
		out = append(out, acquisitionRunVerb{Action: route.action, To: string(to), Label: route.label})
	}
	return out
}

// runRecordable reports whether the items route would accept a receipt.
// Recording is not a transition: AcceptItem's own guard is that the run is
// FETCHING (internal/acquisition/domain/run.go), and that guard is the whole
// rule.
func runRecordable(state string) bool { return state == string(domain.StateFetching) }

// --- pages ----------------------------------------------------------------------

// complianceForm is what the compliance fieldset shows before the operator
// types. Interval and cap are the domain's floor and a pace under it; the
// text fields are empty, because every promise is the operator's to state.
type complianceForm struct {
	Interval        uint32
	PerHour         uint32
	Now             string
	UserAgentToken  string
	MinInterval     string
	RobotsFreshness string
}

func (s *acquireStage) complianceForm() complianceForm {
	return complianceForm{
		Interval: uint32(domain.MinFetchInterval.Seconds()) * 2, PerHour: 30,
		Now: s.clock.Now().UTC().Format(time.RFC3339), UserAgentToken: domain.UserAgentToken,
		MinInterval: domain.MinFetchInterval.String(), RobotsFreshness: domain.RobotsFreshness.String(),
	}
}

type acquireListData struct {
	Items       []policySummaryWire
	More        bool
	Catalogue   []definitionWire
	MoreDefs    bool
	Methods     []string
	SourceTypes []string
	Compliance  complianceForm
	Runs        []acquisitionRunWire
	Notice      string
}

type acquireDetailData struct {
	Found      bool
	Id         string
	Policy     policySummaryWire
	Verbs      []policyVerb
	Compliance complianceForm
	MaxBatch   int
	Runs       []acquisitionRunWire
	Notice     string
}

type acquireRunData struct {
	Found      bool
	Id         string
	Run        acquisitionRunWire
	Policy     *policySummaryWire
	Verbs      []acquisitionRunVerb
	Recordable bool
	Notice     string
}

func (s *acquireStage) view() *stageView {
	return &stageView{Slug: s.Slug(), Name: s.Name(), Summary: s.Summary(), Current: true}
}

// paths returns the two collections for the tenant the operator chose to act
// in. The choice is a navigation cookie and an assertion only: every route
// re-checks it against admission.
func (s *acquireStage) paths(c *Console, r *http.Request) (tenant, sources, runs string, ok bool) {
	tenant = c.operators.tenant(r)
	if tenant == "" {
		return "", "", "", false
	}
	base := "/v1/tenants/" + url.PathEscape(tenant)
	return tenant, base + "/sources", base + "/acquisition-runs", true
}

// methods and sourceTypes are the domain's closed lists, read from its
// constants because it exports no list function for either.
var (
	methods     = []string{string(domain.MethodFeed), string(domain.MethodAPI), string(domain.MethodScrape)}
	sourceTypes = []string{string(domain.SourceOfficial), string(domain.SourceAggregator), string(domain.SourceCommunity)}
)

// listPageLimit is the route's maximum; the page asks for it so that a
// harness inventory fits on one screen before "more" appears.
const listPageLimit = "100"

// findPolicy re-lists the inventory until the row appears or the pages run
// out, because the context has no single-policy read. The cursor goes back
// verbatim and is never rendered. The bound keeps a harness from walking
// forever; past it the row is reported as not in the current list.
func (s *acquireStage) findPolicy(c *Console, r *http.Request, sources, id string) (policySummaryWire, bool, reply) {
	const maxPages = 20
	cursor := ""
	for range maxPages {
		rep := c.call(r, http.MethodGet, sources+"?limit="+listPageLimit+"&cursor="+url.QueryEscape(cursor), nil)
		if !rep.OK() {
			return policySummaryWire{}, false, rep
		}
		var pageWire policyListWire
		if err := rep.Decode(&pageWire); err != nil {
			return policySummaryWire{}, false, reply{Status: http.StatusInternalServerError, Code: "unexpected_response", Message: err.Error()}
		}
		for _, row := range pageWire.Items {
			if row.SourcePolicyId == id {
				return row, true, rep
			}
		}
		if pageWire.NextCursor == "" {
			return policySummaryWire{}, false, rep
		}
		cursor = pageWire.NextCursor
	}
	return policySummaryWire{}, false, reply{Status: http.StatusOK}
}

func (s *acquireStage) list(w http.ResponseWriter, r *http.Request, c *Console) {
	tenant, sources, _, ok := s.paths(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	rep := c.call(r, http.MethodGet, sources+"?limit="+listPageLimit, nil)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/acquire")
		return
	}
	var pageWire policyListWire
	if err := rep.Decode(&pageWire); err != nil {
		c.refused(w, r, s, reply{Status: http.StatusInternalServerError, Code: "unexpected_response", Message: err.Error()}, "/acquire")
		return
	}
	// The catalogue is a second read of the platform scope under the same
	// admission; the route decides whether this tenant may see it.
	catalogue := c.call(r, http.MethodGet, sources+"/definitions?limit="+listPageLimit, nil)
	if !catalogue.OK() {
		c.refused(w, r, s, catalogue, "/acquire")
		return
	}
	var defs definitionListWire
	if err := catalogue.Decode(&defs); err != nil {
		c.refused(w, r, s, reply{Status: http.StatusInternalServerError, Code: "unexpected_response", Message: err.Error()}, "/acquire")
		return
	}
	c.render(w, r, http.StatusOK, "acquire_list", page{Title: "Acquire", Stage: s.view(), Data: acquireListData{
		Items: pageWire.Items, More: pageWire.NextCursor != "", Catalogue: defs.Items, MoreDefs: defs.NextCursor != "",
		Methods: methods, SourceTypes: sourceTypes,
		Compliance: s.complianceForm(), Runs: s.rememberedRuns(tenant, ""), Notice: acquireNotice(r),
	}})
}

// subscribe binds the tenant to the definition the catalogue row named. The
// id comes from the row the route listed, never typed; the route re-reads
// the definition under the platform scope and refuses one that is gone.
func (s *acquireStage) subscribe(w http.ResponseWriter, r *http.Request, c *Console) {
	_, sources, _, ok := s.paths(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	values, err := form(r)
	if err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	rep := c.call(r, http.MethodPost, sources+"/subscriptions", map[string]any{"definitionId": values.Get("definitionId")})
	if !rep.OK() {
		c.refused(w, r, s, rep, "/acquire")
		return
	}
	var created policySummaryWire
	_ = rep.Decode(&created)
	http.Redirect(w, r, "/acquire/"+url.PathEscape(created.SourcePolicyId)+"?ok=subscribed", http.StatusSeeOther)
}

// platformCatalogue is the harness-only view of platform-source-api: the
// same catalogue read under the system context the console builds, with the
// enablement record it was seeded from beside it. It needs a verified
// operator, not a tenant: the family is platform-scoped by construction.
func (s *acquireStage) platformCatalogue(w http.ResponseWriter, r *http.Request, c *Console) {
	if !c.operators.view(r, c.clock()).Selected {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	rep := c.call(r, http.MethodGet, inbound.PlatformSourcesPath+"?limit="+listPageLimit, nil)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/acquire")
		return
	}
	var defs definitionListWire
	if err := rep.Decode(&defs); err != nil {
		c.refused(w, r, s, reply{Status: http.StatusInternalServerError, Code: "unexpected_response", Message: err.Error()}, "/acquire")
		return
	}
	c.render(w, r, http.StatusOK, "acquire_platform", page{Title: "Acquire · platform catalogue", Stage: s.view(), Data: acquirePlatformData{
		Items: defs.Items, Record: s.record,
	}})
}

type acquirePlatformData struct {
	Items  []definitionWire
	Record platformSourceCatalogue
}

func (s *acquireStage) detail(w http.ResponseWriter, r *http.Request, c *Console) {
	tenant, sources, _, ok := s.paths(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	id := r.PathValue("sourcePolicyId")
	row, found, rep := s.findPolicy(c, r, sources, id)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/acquire")
		return
	}
	data := acquireDetailData{Found: found, Id: id, Notice: acquireNotice(r), Compliance: s.complianceForm(), MaxBatch: domain.MaxBatchLimit}
	if found {
		data.Policy = row
		data.Verbs = policyVerbsFor(row.Enabled, row.IsSubscription)
		data.Runs = s.rememberedRuns(tenant, id)
	}
	c.render(w, r, http.StatusOK, "acquire_detail", page{Title: "Acquire · " + id, Stage: s.view(), Data: data})
}

// complianceBody reads the compliance fieldset into the route's shape. A
// robots check time that does not parse is sent as typed: the route refuses
// it as not the contract, which is true, and the page never substitutes a
// time of its own for an assertion the operator is held to.
func complianceBody(values url.Values) map[string]any {
	interval, _ := strconv.ParseUint(values.Get("fetchIntervalSeconds"), 10, 32)
	perHour, _ := strconv.ParseUint(values.Get("requestsPerHour"), 10, 32)
	body := map[string]any{
		"fetchIntervalSeconds": interval, "requestsPerHour": perHour, "userAgent": values.Get("userAgent"),
		"robotsAllowed": values.Get("robotsAllowed") == "true", "requiresCredential": values.Get("requiresCredential") == "true",
		"hasIssuedCredential": values.Get("hasIssuedCredential") == "true",
	}
	if raw := values.Get("robotsCheckedAt"); raw != "" {
		if at, err := time.Parse(time.RFC3339, raw); err == nil {
			body["robotsCheckedAt"] = at.UTC().Format(time.RFC3339)
		} else {
			body["robotsCheckedAt"] = raw
		}
	}
	return body
}

func (s *acquireStage) register(w http.ResponseWriter, r *http.Request, c *Console) {
	_, sources, _, ok := s.paths(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	values, err := form(r)
	if err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	body := map[string]any{
		"sourcePolicyId": values.Get("sourcePolicyId"), "key": values.Get("key"), "method": values.Get("method"),
		"endpoint": values.Get("endpoint"), "sourceType": values.Get("sourceType"), "compliance": complianceBody(values),
	}
	if language := values.Get("language"); language != "" {
		body["language"] = language
	}
	rep := c.call(r, http.MethodPost, sources, body)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/acquire")
		return
	}
	var created policyWire
	_ = rep.Decode(&created)
	http.Redirect(w, r, "/acquire/"+url.PathEscape(created.SourcePolicyId)+"?ok=registered", http.StatusSeeOther)
}

// act sends one policy verb to its route, or starts a run. The verb must be
// one the guards allow from the state the page saw; the route re-checks that
// against the current state, and a stale page gets the real refusal.
func (s *acquireStage) act(w http.ResponseWriter, r *http.Request, c *Console) {
	tenant, sources, runs, ok := s.paths(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	id, action := r.PathValue("sourcePolicyId"), r.PathValue("action")
	values, err := form(r)
	if err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	back := "/acquire/" + url.PathEscape(id)
	expected, _ := strconv.ParseUint(values.Get("expectedVersion"), 10, 64)

	if action == "run" {
		limit, _ := strconv.ParseUint(values.Get("batchLimit"), 10, 32)
		rep := c.call(r, http.MethodPost, runs, map[string]any{"sourcePolicyId": id, "runId": values.Get("runId"), "batchLimit": limit})
		if !rep.OK() {
			c.refused(w, r, s, rep, back)
			return
		}
		run, ok := s.rememberRun(tenant, rep)
		if !ok {
			c.refused(w, r, s, reply{Status: http.StatusInternalServerError, Code: "unexpected_response", Message: "the run route answered with something that is not a run"}, back)
			return
		}
		http.Redirect(w, r, "/acquire/runs/"+url.PathEscape(run.RunId)+"?ok=started", http.StatusSeeOther)
		return
	}

	if action == "collect" {
		limit, _ := strconv.ParseUint(values.Get("batchLimit"), 10, 32)
		rep := c.call(r, http.MethodPost, runs+"/collections", map[string]any{
			"sourcePolicyId": id, "batchLimit": limit,
		})
		if !rep.OK() {
			// A source that could not be read is a refusal with the
			// connector's own reason in it, which is what the operator needs.
			c.refused(w, r, s, rep, back)
			return
		}
		var collected acquireCollectionWire
		if err := rep.Decode(&collected); err != nil || collected.Run.RunId == "" {
			c.refused(w, r, s, reply{Status: http.StatusInternalServerError, Code: "unexpected_response", Message: "the collection route answered with something that is not a run"}, back)
			return
		}
		s.rememberRunId(tenant, collected.Run.RunId)
		http.Redirect(w, r, "/acquire/runs/"+url.PathEscape(collected.Run.RunId)+"?ok=collected", http.StatusSeeOther)
		return
	}

	route, known := policyVerbRoutes[action]
	if !known {
		http.NotFound(w, r)
		return
	}
	body := map[string]any{"expectedVersion": expected}
	if action == "revise" {
		body["compliance"] = complianceBody(values)
	}
	rep := c.call(r, route.method, sources+"/"+url.PathEscape(id)+route.suffix, body)
	if !rep.OK() {
		c.refused(w, r, s, rep, back)
		return
	}
	http.Redirect(w, r, back+"?ok="+action, http.StatusSeeOther)
}

func (s *acquireStage) run(w http.ResponseWriter, r *http.Request, c *Console) {
	tenant, sources, _, ok := s.paths(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	id := r.PathValue("runId")
	data := acquireRunData{Id: id, Notice: acquireNotice(r)}
	run, known := s.rememberedRun(tenant, id)
	if !known {
		// Nothing to show, but the page still asks the route whether this
		// operator may read this tenant's sources before it says so, so an
		// operator who is not admitted learns nothing from the empty state
		// that they would not learn from the list.
		if rep := c.call(r, http.MethodGet, sources+"?limit=1", nil); !rep.OK() {
			c.refused(w, r, s, rep, "/acquire")
			return
		}
		c.render(w, r, http.StatusOK, "acquire_run", page{Title: "Acquire · run", Stage: s.view(), Data: data})
		return
	}
	// The policy row is the run's context, and reading it is what proves the
	// operator is admitted to this tenant right now.
	row, found, rep := s.findPolicy(c, r, sources, run.SourcePolicyId)
	if !rep.OK() {
		c.refused(w, r, s, rep, "/acquire")
		return
	}
	data.Found, data.Run, data.Verbs, data.Recordable = true, run, acquisitionRunVerbsFor(run.State), runRecordable(run.State)
	if found {
		data.Policy = &row
	}
	c.render(w, r, http.StatusOK, "acquire_run", page{Title: "Acquire · " + id, Stage: s.view(), Data: data})
}

// actOnRun sends one run verb to its harness-only route. The receipt a page
// records is a fixture: the page hashes the bytes typed into it and posts the
// hash, never the bytes, and mints the raw item id the way FN-WRK-03 would.
func (s *acquireStage) actOnRun(w http.ResponseWriter, r *http.Request, c *Console) {
	tenant, _, runs, ok := s.paths(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	id, action := r.PathValue("runId"), r.PathValue("action")
	values, err := form(r)
	if err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	back := "/acquire/runs/" + url.PathEscape(id)
	expected, _ := strconv.ParseUint(values.Get("expectedVersion"), 10, 64)
	body := map[string]any{"expectedVersion": expected}
	var suffix string
	var item *collectedItem
	switch action {
	case "item":
		suffix = "/items"
		// The item is rendered the way Content's normalizer expects a
		// collected item to be (cntin.RawItem), and hashed here, at the moment
		// of "reading". The receipt carries the hash and never the bytes, as
		// the wire contract says; the bytes are kept in the console's raw
		// item store below, once the route has accepted the receipt.
		rendered, err := json.Marshal(cntin.RawItem{Headline: values.Get("headline"), Body: values.Get("body"), Locale: values.Get("locale")})
		if err != nil {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		item = &collectedItem{id: "raw_" + s.ids.NewId(), body: rendered, hash: sk.ContentHashOf(rendered)}
		body["rawItemId"] = item.id
		body["sourceItemId"] = values.Get("sourceItemId")
		body["objectClass"] = values.Get("objectClass")
		body["contentHash"] = item.hash.String()
		body["fetchedAt"] = s.clock.Now().UTC().Format(time.RFC3339)
	case "complete":
		suffix = "/completion"
	case "fail":
		suffix = "/failure"
		body["reason"] = values.Get("reason")
	default:
		http.NotFound(w, r)
		return
	}
	rep := c.call(r, http.MethodPost, runs+"/"+url.PathEscape(id)+suffix, body)
	if !rep.OK() {
		c.refused(w, r, s, rep, back)
		return
	}
	s.rememberRun(tenant, rep)
	if item != nil {
		// Only after the route accepted the receipt for a path naming this
		// tenant — its own proof that the operator was admitted to it — are
		// the bytes filed under that tenant. A body that cannot be kept
		// leaves the receipt standing as evidence pointing at nothing, which
		// the relay will report as unreadable; the operator is told here.
		if err := s.keepBody(r.Context(), tenant, *item); err != nil {
			s.log.Error("localconsole: acquire: keeping a collected body", slog.String("error", err.Error()))
			c.refused(w, r, s, reply{Status: http.StatusInternalServerError, Code: "internal_error", Message: "the receipt was recorded, but the collected bytes could not be kept"}, back)
			return
		}
	}
	http.Redirect(w, r, back+"?ok="+action, http.StatusSeeOther)
}

// collectedItem is what the item form produced: the identity the page minted,
// the bytes it rendered and their hash.
type collectedItem struct {
	id   string
	body []byte
	hash sk.ContentHash
}

// keepBody files the bytes a receipt refers to under the tenant the route
// admitted the operator to, so Content's normalizer can read them back by the
// raw item id and check them against the receipt's hash. The store recomputes
// the hash itself and refuses a body that does not match.
func (s *acquireStage) keepBody(ctx context.Context, tenant string, item collectedItem) error {
	tenantId, err := sk.ParseTenantId(tenant)
	if err != nil {
		return err
	}
	rawId, err := domain.ParseRawItemId(item.id)
	if err != nil {
		return err
	}
	return s.rawItems.Put(ctx, sk.TenantScope(tenantId), rawId, application.RawItem{
		ContentHash: item.hash, MediaType: "application/json", Body: item.body,
	})
}

// --- the console's memory of run replies ---------------------------------------

// replayed rebuilds the memory of run replies from a journal replay: the run
// routes answer the replayed commands exactly as they answered the first
// time, and the page remembers those answers as it did then.
func (s *acquireStage) replayed(entry journalEntry, rep reply) {
	if entry.Kind != entryRoute || entry.Method != http.MethodPost {
		return
	}
	rest, found := strings.CutPrefix(entry.Path, "/v1/tenants/")
	if !found {
		return
	}
	escaped, runs, found := strings.Cut(rest, "/acquisition-runs")
	if !found {
		return
	}
	tenant, err := url.PathUnescape(escaped)
	if err != nil {
		return
	}
	if runs == "/collections" {
		var collected acquireCollectionWire
		if err := rep.Decode(&collected); err == nil && collected.Run.RunId != "" {
			s.rememberRunId(tenant, collected.Run.RunId)
		}
		return
	}
	s.rememberRun(tenant, rep)
}

// rememberRun keeps what a run route answered for the tenant its path named.
// Only a 2xx is remembered: a refusal tells the page nothing new about the
// run, and remembering a stale version would make the next command refuse
// exactly as it would have anyway.
func (s *acquireStage) rememberRun(tenant string, rep reply) (acquisitionRunWire, bool) {
	var run acquisitionRunWire
	if err := rep.Decode(&run); err != nil || run.RunId == "" {
		return acquisitionRunWire{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runs[tenant] == nil {
		s.runs[tenant] = map[string]acquisitionRunWire{}
	}
	s.runs[tenant][run.RunId] = run
	return run, true
}

func (s *acquireStage) rememberedRun(tenant, id string) (acquisitionRunWire, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run, ok := s.runs[tenant][id]
	return run, ok
}

// rememberedRuns lists the runs remembered for a tenant, optionally for one
// policy, in run id order so a page renders the same way twice.
func (s *acquireStage) rememberedRuns(tenant, policyId string) []acquisitionRunWire {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []acquisitionRunWire
	for _, id := range sortedKeys(s.runs[tenant]) {
		run := s.runs[tenant][id]
		if policyId == "" || run.SourcePolicyId == policyId {
			out = append(out, run)
		}
	}
	return out
}

// acquireNotices are the operator's words for what just happened, keyed on
// the flag the redirect carried.
var acquireNotices = map[string]string{
	"registered": "Source policy registered. It starts disabled: a policy existing is not a decision to collect.",
	"subscribed": "Subscribed. The policy follows the definition's current version and inherits its promises; it starts disabled, and enabling it re-checks those promises at that moment.",
	"enable":     "Enabled. The promises were re-checked at that moment and held.",
	"disable":    "Disabled. A disabled policy collects nothing and receives no fan-out.",
	"revise":     "Compliance revised: the new promises are recorded against this policy.",
	"started":    "Run accepted (202). This is a receipt of committed intent, not a claim that anything was read; the harness feeds it by hand.",
	"item":       "Item recorded. Only the hash of the bytes travelled; the bytes were never stored.",
	"complete":   "Run completed. It is immutable evidence now; another attempt is another run.",
	"fail":       "Run failed with the reason recorded. What was collected before stays collected.",
}

func acquireNotice(r *http.Request) string {
	return acquireNotices[r.URL.Query().Get("ok")]
}

const acquireTemplates = `
{{define "acquire_compliance"}}
<label>Fetch interval, seconds <span class="muted">(at least {{.MinInterval}}; a source may ask for slower, never faster)</span> <input name="fetchIntervalSeconds" value="{{.Interval}}" required></label>
<label>Requests per hour <span class="muted">(1 to 120, and no more than the interval allows)</span> <input name="requestsPerHour" value="{{.PerHour}}" required></label>
<label>User agent <span class="muted">(names {{.UserAgentToken}}, carries a contact URL or address, imitates nothing)</span> <input name="userAgent" placeholder="{{.UserAgentToken}}/0.1 (+https://…/bot)" required></label>
<label><input type="checkbox" name="robotsAllowed" value="true" style="width:auto"> robots.txt allows this path</label>
<label>robots.txt checked at <span class="muted">(RFC 3339; a scrape needs a decision within {{.RobotsFreshness}}; leave empty when no check was made)</span> <input name="robotsCheckedAt" placeholder="{{.Now}}"></label>
<label><input type="checkbox" name="requiresCredential" value="true" style="width:auto"> the source is behind a paywall or a login</label>
<label><input type="checkbox" name="hasIssuedCredential" value="true" style="width:auto"> the source issued this platform a credential for this use <span class="muted">(an assertion the operator can be held to)</span></label>
{{end}}

{{define "acquire_list"}}{{template "layout_head" .}}
<h1>Acquire</h1>
<p class="muted">{{.Stage.Summary}}</p>
{{with .Data.Notice}}<div class="ok">{{.}}</div>{{end}}
<h2>Source policies</h2>
{{if .Data.Items}}
<table>
<tr><th>Policy</th><th>Key</th><th>Method</th><th>Type</th><th>Language</th><th>Follows</th><th>Enabled</th><th>Version</th></tr>
{{range .Data.Items}}<tr>
<td><a class="id" href="/acquire/{{.SourcePolicyId}}">{{.SourcePolicyId}}</a></td>
<td>{{.Key}}</td><td class="muted">{{.Method}}</td><td class="muted">{{.SourceType}}</td>
<td>{{if .Language}}{{.Language}}{{else}}<span class="muted">not declared</span>{{end}}</td>
<td class="muted">{{if .IsSubscription}}a platform definition{{else}}its own promises{{end}}</td>
<td><span class="state">{{if .Enabled}}enabled{{else}}disabled{{end}}</span></td><td>{{.Version}}</td>
</tr>{{end}}
</table>
{{if .Data.More}}<p class="muted">The first 100 of more. The count above is of this page, never a total.</p>{{end}}
{{else}}<div class="empty">No source policies in this tenant. A policy existing is not a decision to collect: register a private source, then enable it. Nothing appears here that was not registered here.</div>{{end}}

<h2>Register a private source</h2>
<p class="muted">Validation comes first: <a href="/acquire/validate">read the source before you register it</a>. A source that cannot be read is one that would collect nothing.</p>
<form method="post" action="/acquire/register">
<fieldset><legend>The source, 201 on success; it starts disabled</legend>
<label>Policy id <span class="muted">(optional; the route mints one)</span> <input name="sourcePolicyId" placeholder="src_ followed by 22 characters of 0-9 a-z without i, l, o, u"></label>
<label>Key <span class="muted">(2 to 64 lower-case letters, digits and interior hyphens; every other spelling is an alias)</span> <input name="key" required></label>
<label>Method <select name="method">{{range .Data.Methods}}<option value="{{.}}">{{.}}</option>{{end}}</select></label>
<label>Endpoint <span class="muted">(HTTPS, a public host, no credentials in it)</span> <input name="endpoint" placeholder="https://" required></label>
<label>Source type <select name="sourceType">{{range .Data.SourceTypes}}<option value="{{.}}">{{.}}</option>{{end}}</select></label>
<label>Language <span class="muted">(the language the source publishes in, a BCP 47 tag; Content normalizes only en and tr. A feed entry that names no language of its own is refused when its source declares none)</span>
<select name="language"><option value="tr">tr</option><option value="en">en</option><option value="">not declared</option></select></label>
</fieldset>
<fieldset><legend>The promises this platform makes to it</legend>
{{template "acquire_compliance" .Data.Compliance}}
</fieldset>
<button class="primary">Register</button>
</form>
<h2>Platform source catalogue</h2>
<p class="muted">Sources the platform operates on every tenant's behalf: a licensed feed, a public register, a shared API. A definition is platform-owned and tenant-immutable; subscribing binds this tenant to its current version, and the subscription starts disabled. The endpoint is shown because a subscriber is entitled to know which host it would be reading; the platform's own promises to the source are not shown.</p>
{{if .Data.Catalogue}}
<table>
<tr><th>Key</th><th>Method</th><th>Endpoint</th><th>Type</th><th>Language</th><th>Definition</th><th>Version</th><th></th></tr>
{{range .Data.Catalogue}}<tr>
<td>{{.Key}}</td><td class="muted">{{.Method}}</td><td><code>{{.Endpoint}}</code></td><td class="muted">{{.SourceType}}</td>
<td>{{if .Language}}{{.Language}}{{else}}<span class="muted">not declared</span>{{end}}</td>
<td><span class="state">{{if .Enabled}}enabled{{else}}disabled{{end}}</span></td><td>{{.Version}}</td>
<td><form class="inline" method="post" action="/acquire/subscribe"><input type="hidden" name="definitionId" value="{{.DefinitionId}}"><button>Subscribe</button></form></td>
</tr>{{end}}
</table>
{{if .Data.MoreDefs}}<p class="muted">The first 100 of more.</p>{{end}}
<p class="muted">A disabled definition can be subscribed to, and the subscription can be enabled; a run under it is refused with <code>policy_disabled</code> until the platform enables the definition. <a href="/acquire/platform">See the catalogue as platform-source-api serves it</a> (harness only).</p>
{{else}}<div class="empty">No platform definitions were seeded into this harness, so there is nothing to subscribe to. The catalogue is data: a source enablement record, default off, filed by platform administration.</div>{{end}}

<h2>Runs this session <span class="state">harness only</span></h2>
<p class="muted">The context lists no runs (<code>sources.runs.list</code>, gap G-02, has no use case). What is shown is what this console started for this tenant and what the routes last answered; it is gone when the console restarts.</p>
{{if .Data.Runs}}
<table>
<tr><th>Run</th><th>Policy</th><th>State</th><th>Items</th><th>Version</th></tr>
{{range .Data.Runs}}<tr>
<td><a class="id" href="/acquire/runs/{{.RunId}}">{{.RunId}}</a></td>
<td><a class="id" href="/acquire/{{.SourcePolicyId}}">{{.SourcePolicyId}}</a></td>
<td><span class="state">{{.State}}</span></td><td>{{.ItemCount}}</td><td>{{.Version}}</td>
</tr>{{end}}
</table>
{{else}}<div class="empty">No runs were started from this console in this session. A run is started from an enabled policy.</div>{{end}}
{{template "layout_foot" .}}{{end}}

{{define "acquire_platform"}}{{template "layout_head" .}}
<h1>Platform source catalogue <span class="state">harness only</span></h1>
<p class="muted">{{.Stage.Summary}}</p>
<div class="harness-only">This is <code>GET /v1/platform/sources</code>, the <code>platform.sources.list</code> operation of FN-API-12A <code>platform-source-api</code>: the platform reference plane of DIA-041, a separate deployable and role that reads the platform reference table (DATA-13) and cannot reach a tenant table. No operator can reach it on the platform: the console builds a system context in process for the scheduler so the family can be read at all. <code>platform.sources.change</code> has no use case yet; the definitions below were filed by the composition root from the enablement record.</div>
{{if .Data.Items}}
<table>
<tr><th>Definition</th><th>Key</th><th>Method</th><th>Endpoint</th><th>Type</th><th>Language</th><th>Enabled</th><th>Version</th></tr>
{{range .Data.Items}}<tr>
<td class="id">{{.DefinitionId}}</td><td>{{.Key}}</td><td class="muted">{{.Method}}</td><td><code>{{.Endpoint}}</code></td><td class="muted">{{.SourceType}}</td>
<td>{{if .Language}}{{.Language}}{{else}}<span class="muted">not declared</span>{{end}}</td>
<td><span class="state">{{if .Enabled}}enabled{{else}}disabled{{end}}</span></td><td>{{.Version}}</td>
</tr>{{end}}
</table>
{{else}}<div class="empty">The platform catalogue is empty.</div>{{end}}
<h2>The enablement record it was seeded from</h2>
<p class="muted">Enablement is data, versioned and reviewed, never a code constant: version {{.Data.Record.Version}}, updated {{.Data.Record.UpdatedAt}}, default enabled <strong>{{.Data.Record.DefaultEnabled}}</strong>. Enabled keys: {{range $i, $k := .Data.Record.EnabledKeys}}{{if $i}}, {{end}}<code>{{$k}}</code>{{end}}. Aliases resolve to a canonical key and are never a second key: {{range $alias, $key := .Data.Record.KeyAliases}}<code>{{$alias}}</code> → <code>{{$key}}</code> {{end}}.</p>
<table>
<tr><th>Key</th><th>Display name</th><th>Pace</th><th>Note</th></tr>
{{range .Data.Record.Definitions}}<tr><td>{{.Key}}</td><td>{{.DisplayName}}</td><td class="muted">every {{.FetchIntervalSeconds}} s, at most {{.RequestsPerHour}}/h</td><td class="muted">{{.Note}}</td></tr>{{end}}
</table>
<p><a href="/acquire">Back to the inventory</a></p>
{{template "layout_foot" .}}{{end}}

{{define "acquire_detail"}}{{template "layout_head" .}}
{{if .Data.Found}}{{$p := .Data.Policy}}
<h1>{{$p.Key}}</h1>
<p><span class="id">{{$p.SourcePolicyId}}</span> · <span class="state">{{if $p.Enabled}}enabled{{else}}disabled{{end}}</span> · version {{$p.Version}} · <span class="muted">{{$p.Method}} · {{$p.SourceType}} · {{if $p.IsSubscription}}follows a platform definition{{else}}private: its own promises{{end}}</span></p>
{{with .Data.Notice}}<div class="ok">{{.}}</div>{{end}}
<p class="muted">The endpoint, user agent and robots decision are not shown: no read returns them. A listing is an inventory, not a way to read every source's configuration, so a revision states new promises rather than editing the current ones.</p>

<h2>What can happen next</h2>
<p class="muted">These are the commands the aggregate's guards allow while <span class="state">{{if $p.Enabled}}enabled{{else}}disabled{{end}}</span>{{if $p.IsSubscription}} for a subscription{{end}}. A command the route would refuse is not offered.</p>
{{range .Data.Verbs}}
{{if eq .Action "run"}}
<form method="post" action="/acquire/{{$p.SourcePolicyId}}/run" class="panel">
<strong>{{.Label}}</strong> <span class="state">harness only</span>
<p class="muted">{{.Note}} In the target, FN-WRK-02 schedules and FN-WRK-03 starts, feeds and ends a run as a system principal.</p>
<label>Batch limit <span class="muted">(1 to {{$.Data.MaxBatch}}, fixed when the run is accepted; an unbounded read is a crawl)</span> <input name="batchLimit" value="25" required></label>
<label>Run id <span class="muted">(optional; the route mints one)</span> <input name="runId" placeholder="run_ followed by 22 characters"></label>
<button class="primary">{{.Label}}</button>
</form>
{{else}}
<form method="post" action="/acquire/{{$p.SourcePolicyId}}/{{.Action}}" class="panel">
<input type="hidden" name="expectedVersion" value="{{$p.Version}}">
<strong>{{.Label}}</strong>
<p class="muted">{{.Note}}</p>
{{if eq .Action "revise"}}<fieldset><legend>New promises</legend>{{template "acquire_compliance" $.Data.Compliance}}</fieldset>{{end}}
<button class="primary">{{.Label}}</button>
</form>
{{end}}
{{end}}

<h2>Runs under this policy <span class="state">harness only</span></h2>
{{if .Data.Runs}}
<table>
<tr><th>Run</th><th>State</th><th>Items</th><th>Version</th></tr>
{{range .Data.Runs}}<tr><td><a class="id" href="/acquire/runs/{{.RunId}}">{{.RunId}}</a></td><td><span class="state">{{.State}}</span></td><td>{{.ItemCount}}</td><td>{{.Version}}</td></tr>{{end}}
</table>
{{else}}<div class="empty">No run was started under this policy from this console in this session.</div>{{end}}
{{else}}
<h1>Source policy</h1>
<p><span class="id">{{.Data.Id}}</span></p>
<div class="empty">This policy is not in the current list for this tenant. A policy that exists for another tenant looks exactly the same from here.</div>
{{end}}
<p><a href="/acquire">Back to the inventory</a></p>
{{template "layout_foot" .}}{{end}}

{{define "acquire_run"}}{{template "layout_head" .}}
<h1>Acquisition run <span class="state">harness only</span></h1>
<p class="muted">No BOM row serves these routes: in the target FN-WRK-03 starts, feeds and ends a run as a system principal, and the operator-facing fetch is <code>sources.probe</code>, which persists nothing. This page shows what the routes last answered; a run cannot be read back, so a stale page learns it moved only from the next refusal.</p>
{{if .Data.Found}}{{$r := .Data.Run}}
<p><span class="id">{{$r.RunId}}</span> · <span class="state">{{$r.State}}</span> · items {{$r.ItemCount}}{{if $r.Language}} · language {{$r.Language}}{{end}} · version {{$r.Version}}{{if $r.TerminalReason}} · <span class="muted">reason: {{$r.TerminalReason}}</span>{{end}}</p>
{{with .Data.Policy}}<p class="muted">Under policy <a class="id" href="/acquire/{{.SourcePolicyId}}">{{.SourcePolicyId}}</a> ({{.Key}}, <span class="state">{{if .Enabled}}enabled{{else}}disabled{{end}}</span> now; the run keeps the batch limit and policy version fixed when it was accepted).</p>{{end}}
{{with .Data.Notice}}<div class="ok">{{.}}</div>{{end}}

<h2>What can happen next</h2>
{{if .Data.Recordable}}
<form method="post" action="/acquire/runs/{{$r.RunId}}/item" class="panel">
<input type="hidden" name="expectedVersion" value="{{$r.Version}}">
<strong>Record item</strong> <span class="muted">while FETCHING; not a transition, the aggregate's own guard</span>
<p class="muted">The page mints the raw item id, renders the item the way Content's normalizer expects a collected item (headline, body and locale as JSON), and posts the hash of those bytes; the bytes themselves go to the console's raw item store under this tenant once the route has accepted the receipt, where the <a href="/relay">Relay</a> reads them back. In the target the fetch worker records a receipt after reading; a receipt typed by a person is a fixture, not evidence.</p>
<label>Source item id <input name="sourceItemId" required></label>
<label>Object class <input name="objectClass" value="raw" required></label>
<label>Headline <input name="headline" required></label>
<label>Locale <select name="locale"><option value="tr">tr</option><option value="en">en</option></select></label>
<label>Body <span class="muted">(the text the normalizer turns into a draft; hashed here, never sent to the route)</span> <textarea name="body" required></textarea></label>
<button class="primary">Record item</button>
</form>
{{end}}
{{if .Data.Verbs}}
<p class="muted">These are the transitions the run table allows from <span class="state">{{$r.State}}</span>. A pair the table refuses is not offered.</p>
{{range .Data.Verbs}}
<form method="post" action="/acquire/runs/{{$r.RunId}}/{{.Action}}" class="panel">
<input type="hidden" name="expectedVersion" value="{{$r.Version}}">
<strong>{{.Label}}</strong> <span class="muted">→ {{.To}}</span>
{{if eq .Action "fail"}}<label>Reason <span class="muted">(required: a failed run records why)</span> <input name="reason" required></label>
<p class="muted">What was collected before failing stays collected: the receipts are evidence of reads that happened.</p>{{end}}
{{if eq .Action "complete"}}<p class="muted">Terminal. A completed run is immutable evidence; another attempt is another run with its own identity.</p>{{end}}
<button class="primary">{{.Label}}</button>
</form>
{{end}}
{{else}}{{if not .Data.Recordable}}<div class="empty">Nothing. <span class="state">{{$r.State}}</span> is terminal; the table allows no transition from it, and a run is immutable evidence once it ends.</div>{{end}}{{end}}
{{else}}
<p><span class="id">{{.Data.Id}}</span></p>
<div class="empty">This run is not known to this console session for this tenant. Runs cannot be read back from the context; only a run this console started here can be shown.</div>
{{end}}
<p><a href="/acquire">Back to the inventory</a></p>
{{template "layout_foot" .}}{{end}}
`

// --- the connector: validation before registration, and one collection -----------

// consoleRawItemRoot is where collected bodies are kept. A developer who wants
// them to survive a restart names CONSOLE_DATA_DIR; otherwise they live in a
// temporary directory and go when the machine cleans it up, which is the right
// default for a harness.
func consoleRawItemRoot() string {
	if root := strings.TrimSpace(os.Getenv("CONSOLE_DATA_DIR")); root != "" {
		return filepath.Join(root, "raw-items")
	}
	return filepath.Join(os.TempDir(), "localconsole-raw-items")
}

// acquireValidationWire is the validation route's answer as this client reads
// it. It carries no bodies, which is the route's decision and not this page's.
type acquireValidationWire struct {
	Readable  bool     `json:"readable"`
	ItemCount int      `json:"itemCount"`
	Warnings  []string `json:"warnings"`
	Items     []struct {
		SourceItemId string    `json:"sourceItemId"`
		Title        string    `json:"title"`
		Link         string    `json:"link"`
		PublishedAt  time.Time `json:"publishedAt"`
		BodyBytes    int       `json:"bodyBytes"`
	} `json:"items"`
}

// acquireCollectionWire is the collection route's answer.
type acquireCollectionWire struct {
	Run      acquisitionRunWire `json:"run"`
	Stored   int                `json:"stored"`
	Warnings []string           `json:"warnings"`
}

type acquireValidateData struct {
	Endpoint     string
	Method       string
	UserAgent    string
	Methods      []string
	Ran          bool
	Result       acquireValidationWire
	Refusal      *refusalView
	DefaultAgent string
}

// defaultConsoleUserAgent is the honest identification the harness proposes.
// It names the platform and a contact, because a user agent that does neither
// is a connector pretending to be a browser (P-31).
const defaultConsoleUserAgent = "daily-ev-news-localconsole/0.1 (+https://github.com/COPUR/daily-ev-news-serverless-go)"

func (s *acquireStage) validatePage(w http.ResponseWriter, r *http.Request, c *Console) {
	if _, _, _, ok := s.paths(c, r); !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	c.render(w, r, http.StatusOK, "acquire_validate", page{
		Title: "Validate a source", Stage: s.view(),
		Data: acquireValidateData{
			Method: string(domain.MethodFeed), Methods: methods,
			UserAgent: defaultConsoleUserAgent, DefaultAgent: defaultConsoleUserAgent,
		},
	})
}

// validate runs the connector against the endpoint the operator typed and
// renders what came back on this page rather than on the refusal page: here
// the outcome — readable or not — is the content.
func (s *acquireStage) validate(w http.ResponseWriter, r *http.Request, c *Console) {
	_, sources, _, ok := s.paths(c, r)
	if !ok {
		http.Redirect(w, r, "/console/operator", http.StatusSeeOther)
		return
	}
	values, err := form(r)
	if err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	data := acquireValidateData{
		Endpoint:  strings.TrimSpace(values.Get("endpoint")),
		Method:    values.Get("method"),
		UserAgent: strings.TrimSpace(values.Get("userAgent")),
		Methods:   methods,
		Ran:       true, DefaultAgent: defaultConsoleUserAgent,
	}
	rep := c.call(r, http.MethodPost, sources+"/validations", map[string]any{
		"endpoint": data.Endpoint, "method": data.Method, "userAgent": data.UserAgent,
	})
	if !rep.OK() {
		data.Refusal = &refusalView{
			Status: rep.Status, Code: rep.Code, Message: rep.Message,
			Copy: c.copyFor(s.Slug(), rep.Code),
		}
		c.render(w, r, http.StatusOK, "acquire_validate", page{Title: "Validate a source", Stage: s.view(), Data: data})
		return
	}
	if err := rep.Decode(&data.Result); err != nil {
		c.refused(w, r, s, reply{Status: http.StatusInternalServerError, Code: "unexpected_response", Message: err.Error()}, "/acquire/validate")
		return
	}
	c.render(w, r, http.StatusOK, "acquire_validate", page{Title: "Validate a source", Stage: s.view(), Data: data})
}

// rememberRunId keeps a run the collection route created, so the run page can
// show it. The collection answers a run inside an envelope, so the shared
// rememberRun cannot decode it.
func (s *acquireStage) rememberRunId(tenant, runId string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runs[tenant] == nil {
		s.runs[tenant] = map[string]acquisitionRunWire{}
	}
	if _, known := s.runs[tenant][runId]; !known {
		s.runs[tenant][runId] = acquisitionRunWire{RunId: runId}
	}
}
