package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	acqapp "github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/inbound"
	cntapp "github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpauth"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The journal is what makes `make run-local` remember. These tests drive a
// console that keeps one, stop it, start a second console over the same data
// directory, and check that the second shows what the first left: the same
// records under the same identities, each tenant's in its own tenant, without
// the second reading a source or calling a model.

// tickingClock moves on every time it is read, so the commands a test sends
// land at distinct, increasing instants, as a person's do.
type tickingClock struct{ c *sk.FixedClock }

func (t tickingClock) Now() time.Time {
	t.c.Advance(10 * time.Millisecond)
	return t.c.Now()
}

// journaledHarness builds the pipeline stages over a journal in dir, every
// component on the journal's clock, and replays what dir remembers, the way
// run() does for the process. start is the machine's clock at this start.
func journaledHarness(t *testing.T, dir string, start time.Time) (*stageHarness, journalSummary, error) {
	t.Helper()
	pair := tenanttest.Paired(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	j, err := openJournal(dir, tickingClock{c: sk.NewFixedClock(start)}, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = j.close() })
	clock := j.clock()
	key := []byte("0123456789abcdef0123456789abcdef")
	subjects := []string{pair.A.Principal.Subject, pair.B.Principal.Subject, "op-reader"}
	tenants := []string{tenanttest.TenantARaw, tenanttest.TenantBRaw}

	adm, err := newAdmissions(tenants, subjects, tenanttest.CellPrimary, stageContexts, clock, nil)
	if err != nil {
		t.Fatal(err)
	}
	sources := map[string]httpauth.AdmissionSource{}
	for _, boundedContext := range []string{"acquisition", "dedup", "content", "newsletter"} {
		source, err := adm.For(boundedContext)
		if err != nil {
			t.Fatal(err)
		}
		sources[boundedContext] = source
	}
	opts := []stageOption{withIds(j.ids()), withFetcher(j.fetcher)}
	acquire, err := newAcquireStage(sources["acquisition"], clock, log, tenanttest.CellPrimary, opts...)
	if err != nil {
		t.Fatal(err)
	}
	dedup, err := newDedupStage(sources["dedup"], clock, log, tenanttest.CellPrimary, opts...)
	if err != nil {
		t.Fatal(err)
	}
	review, err := newReviewStage(sources["content"], clock, log, []string{relayCover}, tenanttest.CellPrimary, testCursorKeys(t), opts...)
	if err != nil {
		t.Fatal(err)
	}
	relay, err := newRelayStage(sources["content"], clock, log, acquire.store, acquire.rawItems, review.articles, review.svc, dedup.store)
	if err != nil {
		t.Fatal(err)
	}
	assemble, err := newAssembleStage(sources["newsletter"], clock, log, tenanttest.CellPrimary, opts...)
	if err != nil {
		t.Fatal(err)
	}

	ops := newOperators(key, subjects, tenants, clock.Now)
	verifier, err := inbound.NewLocalTokenVerifier(key, clock, inbound.LocalTokenOptions{Placement: tenanttest.CellPrimary, Logger: log})
	if err != nil {
		t.Fatal(err)
	}
	console, err := New([]Stage{acquire, relay, dedup, review, assemble}, ops,
		func(next http.Handler) http.Handler { return ops.asHeaderMiddleware(verifier.Middleware(next)) }, log, clock.Now)
	if err != nil {
		t.Fatal(err)
	}
	console.journal = j
	summary, err := console.replayJournal(context.Background())
	if err == nil {
		console.restored = &summary
	}
	return &stageHarness{t: t, console: console, pair: pair, adm: adm, log: log}, summary, err
}

// restart starts a console over dir an hour after the last one, as a
// developer coming back to it would, and fails the test if it cannot.
func restart(t *testing.T, dir string, after time.Time) (*stageHarness, journalSummary) {
	t.Helper()
	h, summary, err := journaledHarness(t, dir, after.Add(time.Hour))
	if err != nil {
		t.Fatalf("restart: %v", err)
	}
	return h, summary
}

// remembered reads the journal file as entries.
func remembered(t *testing.T, dir string) []journalEntry {
	t.Helper()
	j, err := openJournal(dir, sk.SystemClock{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	entries, err := j.load()
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

// writeJournal replaces the journal file with entries.
func writeJournal(t *testing.T, dir string, entries ...journalEntry) {
	t.Helper()
	var buf bytes.Buffer
	for _, e := range entries {
		line, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		buf.Write(append(line, '\n'))
	}
	if err := os.WriteFile(filepath.Join(dir, journalFileName), buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

// journalStory is the business story through the pages: collect two items,
// relay them, find one story, publish the primary and approve an issue
// around it. It returns the drafts in list order and the issue.
func journalStory(t *testing.T, h *stageHarness, as []*http.Cookie) ([]string, string) {
	t.Helper()
	collectTwoItems(t, h, as)
	press(t, h, as)
	ids := articleIds(h.get(as, "/review").Body.String())
	if len(ids) != 2 {
		t.Fatalf("drafts after the relay: %v, want two", ids)
	}
	if rec := h.post(as, "/dedup/runs", url.Values{"thresholdBits": {"3"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("start pass: %d %s", rec.Code, head(rec, 600))
	}
	article := "/review/" + ids[0]
	if rec := h.post(as, article+"/submit_for_review", url.Values{"expectedVersion": {"1"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("submit: %d %s", rec.Code, head(rec, 600))
	}
	hash := regexp.MustCompile(`name="contentHash" value="([0-9a-f]+)"`).FindStringSubmatch(h.get(as, article).Body.String())
	if hash == nil {
		t.Fatal("no content hash on the detail page")
	}
	if rec := h.post(as, article+"/approve", url.Values{"expectedVersion": {"2"}, "revision": {"1"}, "contentHash": {hash[1]}, "coverAsset": {relayCover}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("approve: %d %s", rec.Code, head(rec, 600))
	}
	publishAt := regexp.MustCompile(`name="publishAt" value="([^"]+)"`).FindStringSubmatch(h.get(as, article).Body.String())
	if publishAt == nil {
		t.Fatal("no publish default on the page")
	}
	if rec := h.post(as, article+"/publish", url.Values{"expectedVersion": {"3"}, "publishAt": {publishAt[1]}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("publish: %d %s", rec.Code, head(rec, 600))
	}
	issue := assembleCreated(t, h, as, ids[0]+" 1", relayIssue)
	if rec := h.post(as, "/assemble/"+issue+"/approve", url.Values{
		"expectedVersion": {"1"}, "versionNumber": {"1"}, "contentHash": {sk.ContentHashOf([]byte(relayIssue)).String()}, "item": {ids[0] + " 1"},
	}); rec.Code != http.StatusSeeOther {
		t.Fatalf("approve issue: %d %s", rec.Code, head(rec, 600))
	}
	return ids, issue
}

// inventoryOf is the tenant's source policy table on the Acquire page, without
// the platform catalogue below it, which every tenant sees.
func inventoryOf(body string) string {
	start := strings.Index(body, "<h2>Source policies</h2>")
	end := strings.Index(body, "<h2>Register a private source</h2>")
	if start < 0 || end < start {
		return ""
	}
	return body[start:end]
}

// stateOf reads the state badge off an article or issue page.
func stateOf(t *testing.T, body string) string {
	t.Helper()
	m := regexp.MustCompile(`<span class="state">([A-Z_]+)</span>`).FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no state on the page: %s", body[:min(1500, len(body))])
	}
	return m[1]
}

func TestAJournalReplaysTheStoryIntoTheSameState(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CONSOLE_DATA_DIR", dir)
	start := time.Date(2026, 10, 8, 9, 0, 0, 0, time.UTC)

	first, summary, err := journaledHarness(t, dir, start)
	if err != nil || summary.Entries != 0 {
		t.Fatalf("an empty data directory: %+v %v", summary, err)
	}
	asA := first.as(first.pair.A.Principal.Subject, tenanttest.TenantARaw)
	ids, issue := journalStory(t, first, asA)
	before := map[string]string{
		ids[0]: stateOf(t, first.get(asA, "/review/"+ids[0]).Body.String()),
		ids[1]: stateOf(t, first.get(asA, "/review/"+ids[1]).Body.String()),
		issue:  stateOf(t, first.get(asA, "/assemble/"+issue).Body.String()),
	}
	if before[ids[0]] != "PUBLISHED" || before[ids[1]] != "DRAFT" || before[issue] != "APPROVED" {
		t.Fatalf("the story did not end where it should: %v", before)
	}
	drafts := articleIds(first.get(asA, "/review").Body.String())
	relayBefore := first.get(asA, "/relay").Body.String()
	pendingBefore := [2]int{pending(t, relayBefore, hopNormalize), pending(t, relayBefore, hopProject)}
	entries := remembered(t, dir)
	if len(entries) == 0 {
		t.Fatal("the console remembered nothing")
	}
	for _, e := range entries {
		if e.Subject != first.pair.A.Principal.Subject {
			t.Errorf("command %d is remembered under %q", e.Seq, e.Subject)
		}
		if strings.Contains(string(e.Body), "Authorization") || strings.Contains(string(e.Body), inbound.LocalTokenScheme) {
			t.Errorf("command %d carries a credential", e.Seq)
		}
	}
	last := entries[len(entries)-1].At

	// A second console over the same directory comes back to the same place.
	second, summary := restart(t, dir, last)
	if summary.Entries != len(entries) || summary.Replayed != len(entries) || summary.Refused != 0 || summary.Unfaithful != 0 {
		t.Fatalf("replay summary %+v for %d remembered commands", summary, len(entries))
	}
	asA = second.as(second.pair.A.Principal.Subject, tenanttest.TenantARaw)
	if got := articleIds(second.get(asA, "/review").Body.String()); !reflect.DeepEqual(got, drafts) {
		t.Fatalf("drafts after the replay %v, want the same identities %v", got, drafts)
	}
	if got := articleIds(second.get(asA, "/review?state=PUBLISHED").Body.String()); !reflect.DeepEqual(got, ids[:1]) {
		t.Fatalf("published after the replay %v, want %v", got, ids[:1])
	}
	for id, want := range before {
		path := "/review/" + id
		if id == issue {
			path = "/assemble/" + issue
		}
		if got := stateOf(t, second.get(asA, path).Body.String()); got != want {
			t.Errorf("%s is %s after the replay, was %s", id, got, want)
		}
	}
	// The page-side memory of runs comes back from the routes' answers, and
	// the relay has exactly what it had left: the facts the review commands
	// committed after the last press.
	if body := second.get(asA, "/acquire").Body.String(); !strings.Contains(body, "COMPLETED") {
		t.Error("the Acquire page does not remember the completed run")
	}
	relay := second.get(asA, "/relay").Body.String()
	if after := [2]int{pending(t, relay, hopNormalize), pending(t, relay, hopProject)}; after != pendingBefore {
		t.Errorf("after the replay %v facts are pending, before the restart %v", after, pendingBefore)
	}
	if home := second.get(asA, "/").Body.String(); !strings.Contains(home, "This console remembers") {
		t.Error("the home page does not say the console remembers")
	}

	// A command after the replay is remembered after the replayed ones, and
	// a third start replays both.
	if rec := second.post(asA, "/review/"+ids[1]+"/submit_for_review", url.Values{"expectedVersion": {"1"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("submit after the replay: %d %s", rec.Code, head(rec, 600))
	}
	again := remembered(t, dir)
	if len(again) != len(entries)+1 || again[len(again)-1].Seq != entries[len(entries)-1].Seq+1 {
		t.Fatalf("after one more command the journal holds %d entries ending at %d", len(again), again[len(again)-1].Seq)
	}
	third, summary := restart(t, dir, again[len(again)-1].At)
	if summary.Replayed != len(again) || summary.Refused != 0 {
		t.Fatalf("third start: %+v", summary)
	}
	asA = third.as(third.pair.A.Principal.Subject, tenanttest.TenantARaw)
	if got := stateOf(t, third.get(asA, "/review/"+ids[1]).Body.String()); got != "UNDER_REVIEW" {
		t.Errorf("the command sent after a replay is not remembered: %s", got)
	}
}

func TestTenantIsolationAReplayRestoresEachTenantToItsOwn(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CONSOLE_DATA_DIR", dir)
	first, _, err := journaledHarness(t, dir, time.Date(2026, 10, 8, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	asA := first.as(first.pair.A.Principal.Subject, tenanttest.TenantARaw)
	asB := first.as(first.pair.B.Principal.Subject, tenanttest.TenantBRaw)

	// Tenant A collects and relays; it also subscribes to a platform
	// definition, which is platform-owned and stays where it is.
	collectTwoItems(t, first, asA)
	press(t, first, asA)
	if rec := first.post(asA, "/acquire/subscribe", url.Values{"definitionId": {"psd_0epdksarjtr00000000001"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("subscribe: %d %s", rec.Code, head(rec, 600))
	}
	// Tenant B registers its own source and drafts by hand.
	if rec := first.post(asB, "/acquire/register", registration("ev-b")); rec.Code != http.StatusSeeOther {
		t.Fatalf("B register: %d %s", rec.Code, head(rec, 600))
	}
	rec := first.post(asB, "/review/draft", url.Values{"headline": {"Tenant B's own story"}, "body": {"Written in tenant B."}, "locale": {"en"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("B draft: %d %s", rec.Code, head(rec, 600))
	}
	idsA := articleIds(first.get(asA, "/review").Body.String())
	idsB := articleIds(first.get(asB, "/review").Body.String())
	if len(idsA) != 2 || len(idsB) != 1 {
		t.Fatalf("before the restart A has %v and B has %v", idsA, idsB)
	}
	entries := remembered(t, dir)

	second, summary := restart(t, dir, entries[len(entries)-1].At)
	if summary.Refused != 0 || summary.Replayed != len(entries) {
		t.Fatalf("replay: %+v", summary)
	}
	asA = second.as(second.pair.A.Principal.Subject, tenanttest.TenantARaw)
	asB = second.as(second.pair.B.Principal.Subject, tenanttest.TenantBRaw)

	if got := articleIds(second.get(asA, "/review").Body.String()); !reflect.DeepEqual(got, idsA) {
		t.Errorf("Tenant A's drafts after the replay %v, want %v", got, idsA)
	}
	if got := articleIds(second.get(asB, "/review").Body.String()); !reflect.DeepEqual(got, idsB) {
		t.Errorf("Tenant B's drafts after the replay %v, want %v", got, idsB)
	}
	inventoryA := inventoryOf(second.get(asA, "/acquire").Body.String())
	inventoryB := inventoryOf(second.get(asB, "/acquire").Body.String())
	if !strings.Contains(inventoryA, "<td>zes</td>") || strings.Contains(inventoryA, "<td>ev-b</td>") {
		t.Error("Tenant A's inventory after the replay is not Tenant A's")
	}
	if !strings.Contains(inventoryB, "<td>ev-b</td>") || strings.Contains(inventoryB, "<td>zes</td>") {
		t.Error("Tenant B's inventory after the replay is not Tenant B's")
	}
	if !strings.Contains(inventoryA, "a platform definition") || strings.Contains(inventoryB, "a platform definition") {
		t.Error("the platform subscription came back in the wrong tenant")
	}
	// B never pressed the relay: nothing was delivered under B's context.
	if relayB := second.get(asB, "/relay").Body.String(); !strings.Contains(relayB, "Nothing has been relayed") {
		t.Error("Tenant B's relay shows deliveries it never made")
	}
}

func TestTheJournalRefusesWhatThisConsoleCannotReplayFaithfully(t *testing.T) {
	at := time.Date(2026, 10, 8, 9, 0, 0, 0, time.UTC)
	register := journalEntry{Seq: 1, At: at, Kind: entryRoute, Subject: tenanttest.SubjectA, Method: http.MethodPost,
		Path: "/v1/tenants/" + tenanttest.TenantARaw + "/sources", Body: json.RawMessage(`{}`)}
	cases := []struct {
		name   string
		entry  func(journalEntry) journalEntry
		reason string
	}{
		{"an operator this console was not started with", func(e journalEntry) journalEntry { e.Subject = "op-intruder"; return e }, "subject this console was not started with"},
		{"a page rather than a route", func(e journalEntry) journalEntry { e.Path = "/acquire/register"; return e }, "not a command the journal keeps"},
		{"a source validation, which reads a source", func(e journalEntry) journalEntry {
			e.Path = "/v1/tenants/" + tenanttest.TenantARaw + "/sources/validations"
			return e
		}, "not a command the journal keeps"},
		{"a read", func(e journalEntry) journalEntry { e.Method = http.MethodGet; return e }, "not a command the journal keeps"},
		{"a relay press for the platform scope", func(e journalEntry) journalEntry {
			e.Kind, e.Tenant, e.Method, e.Path, e.Body = entryRelay, sk.PlatformScope().String(), "", "", nil
			return e
		}, "tenant this console was not started with"},
		{"a relay press for a magic tenant", func(e journalEntry) journalEntry {
			e.Kind, e.Tenant, e.Method, e.Path, e.Body = entryRelay, "global", "", "", nil
			return e
		}, "tenant this console was not started with"},
		{"an unknown kind", func(e journalEntry) journalEntry { e.Kind = "store"; return e }, "kind is unknown"},
		{"an instant after this machine's clock", func(e journalEntry) journalEntry { e.At = at.Add(48 * time.Hour); return e }, "after this machine's clock"},
		{"no instant", func(e journalEntry) journalEntry { e.At = time.Time{}; return e }, "out of order"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("CONSOLE_DATA_DIR", dir)
			writeJournal(t, dir, tc.entry(register))
			_, _, err := journaledHarness(t, dir, at.Add(time.Hour))
			if err == nil || !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("got %v, want a refusal naming %q", err, tc.reason)
			}
		})
	}

	t.Run("out of order", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("CONSOLE_DATA_DIR", dir)
		later := register
		later.Seq, later.At = 2, at.Add(-time.Second)
		writeJournal(t, dir, register, later)
		if _, _, err := journaledHarness(t, dir, at.Add(time.Hour)); err == nil || !strings.Contains(err.Error(), "out of order") {
			t.Fatalf("got %v", err)
		}
	})
}

func TestARefusalIsNotRememberedAndARefusalOnReplayDoesNotStopIt(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CONSOLE_DATA_DIR", dir)
	first, _, err := journaledHarness(t, dir, time.Date(2026, 10, 8, 9, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	asA := first.as(first.pair.A.Principal.Subject, tenanttest.TenantARaw)
	rec := first.post(asA, "/acquire/register", registration("zes"))
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("register: %d %s", rec.Code, head(rec, 600))
	}
	// A stale version is refused, and a refusal changed nothing to remember.
	if rec := first.post(asA, location(t, rec)+"/enable", url.Values{"expectedVersion": {"7"}}); rec.Code == http.StatusSeeOther {
		t.Fatal("a stale enable was accepted")
	}
	entries := remembered(t, dir)
	if len(entries) != 1 {
		t.Fatalf("the journal holds %d commands, want only the accepted registration", len(entries))
	}

	// A remembered command the route refuses on replay is counted and the
	// replay goes on to the next.
	refused := entries[0]
	refused.Seq, refused.At = 1, entries[0].At.Add(-time.Second)
	refused.Path = entries[0].Path + "/src_000000000000000000000z/enablement"
	refused.Body, refused.Ids = json.RawMessage(`{"expectedVersion":1}`), nil
	accepted := entries[0]
	accepted.Seq = 2
	writeJournal(t, dir, refused, accepted)

	second, summary := restart(t, dir, entries[0].At)
	if summary.Refused != 1 || summary.Replayed != 1 {
		t.Fatalf("replay: %+v", summary)
	}
	asA = second.as(second.pair.A.Principal.Subject, tenanttest.TenantARaw)
	if body := second.get(asA, "/acquire").Body.String(); !strings.Contains(body, "<td>zes</td>") {
		t.Error("the command after the refused one was not replayed")
	}
}

func TestATornLastLineIsCutOffAndAnUnreadableLineStopsTheStart(t *testing.T) {
	at := time.Date(2026, 10, 8, 9, 0, 0, 0, time.UTC)
	good := journalEntry{Seq: 1, At: at, Kind: entryRelay, Subject: tenanttest.SubjectA, Tenant: tenanttest.TenantARaw}

	dir := t.TempDir()
	t.Setenv("CONSOLE_DATA_DIR", dir)
	writeJournal(t, dir, good)
	path := filepath.Join(dir, journalFileName)
	intact, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(append([]byte(nil), intact...), []byte(`{"seq":2,"at":"2026-10`)...), 0o600); err != nil {
		t.Fatal(err)
	}
	_, summary, err := journaledHarness(t, dir, at.Add(time.Hour))
	if err != nil || summary.Entries != 1 {
		t.Fatalf("a torn last line: %+v %v", summary, err)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(after, intact) {
		t.Fatalf("the torn line was not cut off: %q", after)
	}

	broken := t.TempDir()
	t.Setenv("CONSOLE_DATA_DIR", broken)
	if err := os.WriteFile(filepath.Join(broken, journalFileName), append([]byte("not json\n"), intact...), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := journaledHarness(t, broken, at.Add(time.Hour)); err == nil || !strings.Contains(err.Error(), "cannot be read") {
		t.Fatalf("an unreadable line: %v", err)
	}
}

// countingFetcher is a connector that counts how often it is asked to read.
type countingFetcher struct {
	calls  int
	result acqapp.FetchResult
	err    error
}

func (f *countingFetcher) Fetch(context.Context, sk.DataScope, acqapp.FetchRequest) (acqapp.FetchResult, error) {
	f.calls++
	return f.result, f.err
}

// countingSynthesizer is a speech model that counts how often it is called.
type countingSynthesizer struct {
	calls  int
	result cntapp.SynthesisResult
	err    error
}

func (s *countingSynthesizer) Synthesize(context.Context, sk.DataScope, cntapp.SynthesisRequest) (cntapp.SynthesisResult, error) {
	s.calls++
	return s.result, s.err
}

func TestAReplayNeverReadsASourceOrCallsAModelAgain(t *testing.T) {
	pair := tenanttest.Paired(t)
	ctx := context.Background()
	j, err := openJournal(t.TempDir(), sk.NewFixedClock(pair.Now), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = j.close() })
	connector := &countingFetcher{result: acqapp.FetchResult{
		Items:    []acqapp.FetchedItem{{SourceItemId: "guid-1", Title: "Başlık", Body: []byte("<title>Başlık</title>"), MediaType: "application/rss+xml"}},
		Warnings: []string{"an item carried no date"},
	}}
	model := &countingSynthesizer{result: cntapp.SynthesisResult{Audio: []byte("RIFF....WAVE"), MediaType: "audio/wav", SampleRateHz: 48000, DurationMs: 1200, Model: "ema-lightning"}}
	fetcher, synthesizer := j.fetcher(connector), j.synthesizer(model)
	entry := journalEntry{Kind: entryRoute, Subject: tenanttest.SubjectA, Method: http.MethodPost, Path: "/v1/tenants/" + tenanttest.TenantARaw + "/acquisition-runs/collections"}

	j.record(entry, func() reply {
		if _, err := fetcher.Fetch(ctx, pair.A.Scope, acqapp.FetchRequest{}); err != nil {
			t.Fatal(err)
		}
		if _, err := synthesizer.Synthesize(ctx, pair.A.Scope, cntapp.SynthesisRequest{}); err != nil {
			t.Fatal(err)
		}
		return reply{Status: http.StatusAccepted}
	})
	// A read outside a remembered command, such as a validation, keeps nothing.
	if _, err := fetcher.Fetch(ctx, pair.A.Scope, acqapp.FetchRequest{}); err != nil {
		t.Fatal(err)
	}
	entries, err := j.load()
	if err != nil || len(entries) != 1 || len(entries[0].Reads) != 2 {
		t.Fatalf("remembered %+v %v", entries, err)
	}

	var fetched acqapp.FetchResult
	var rendered cntapp.SynthesisResult
	_, faithful := j.replaying(entries[0], func() reply {
		fetched, err = fetcher.Fetch(ctx, pair.A.Scope, acqapp.FetchRequest{})
		if err != nil {
			t.Fatal(err)
		}
		rendered, err = synthesizer.Synthesize(ctx, pair.A.Scope, cntapp.SynthesisRequest{})
		if err != nil {
			t.Fatal(err)
		}
		return reply{Status: http.StatusAccepted}
	})
	if connector.calls != 2 || model.calls != 1 {
		t.Fatalf("the replay reached outside: connector %d, model %d", connector.calls, model.calls)
	}
	if !faithful || !reflect.DeepEqual(fetched, connector.result) || !reflect.DeepEqual(rendered, model.result) {
		t.Fatalf("the replay handed back %+v / %+v, faithful %v", fetched, rendered, faithful)
	}

	// A replay asking for a read its first run did not make is refused rather
	// than sent.
	_, faithful = j.replaying(entries[0], func() reply {
		_, _ = fetcher.Fetch(ctx, pair.A.Scope, acqapp.FetchRequest{})
		if _, err := fetcher.Fetch(ctx, pair.A.Scope, acqapp.FetchRequest{}); !errors.Is(err, errNoRecordedRead) {
			t.Errorf("an extra read: %v", err)
		}
		return reply{Status: http.StatusAccepted}
	})
	if faithful || connector.calls != 2 {
		t.Fatalf("an extra read was faithful %v or reached the connector (%d)", faithful, connector.calls)
	}

	// A refusal the first run met is the refusal the replay meets.
	connector.err, model.err = acqapp.NewFetchError(acqapp.FetchRefused, false, errors.New("403")), cntapp.ErrUnsupportedVoice
	j.record(entry, func() reply {
		_, _ = fetcher.Fetch(ctx, pair.A.Scope, acqapp.FetchRequest{})
		_, _ = synthesizer.Synthesize(ctx, pair.A.Scope, cntapp.SynthesisRequest{})
		return reply{Status: http.StatusAccepted}
	})
	entries, _ = j.load()
	j.replaying(entries[1], func() reply {
		if _, err := fetcher.Fetch(ctx, pair.A.Scope, acqapp.FetchRequest{}); acqapp.ReasonOf(err) != acqapp.FetchRefused {
			t.Errorf("a replayed refusal: %v", err)
		}
		if _, err := synthesizer.Synthesize(ctx, pair.A.Scope, cntapp.SynthesisRequest{}); !errors.Is(err, cntapp.ErrUnsupportedVoice) {
			t.Errorf("a replayed voice refusal: %v", err)
		}
		return reply{Status: http.StatusAccepted}
	})
	if connector.calls != 3 || model.calls != 2 {
		t.Fatalf("replaying refusals reached outside: connector %d, model %d", connector.calls, model.calls)
	}
}

func TestTheJournalFollowsTheDataDirectory(t *testing.T) {
	env := func(pairs map[string]string) func(string) string {
		return func(k string) string {
			if k == "CONSOLE_TENANTS" {
				return tenanttest.TenantARaw
			}
			return pairs[k]
		}
	}
	cfg, err := loadConfig(env(map[string]string{"CONSOLE_DATA_DIR": "build/localconsole"}))
	if err != nil || cfg.journalDir != "build/localconsole" {
		t.Fatalf("with a data directory: %q %v", cfg.journalDir, err)
	}
	if cfg, err = loadConfig(env(map[string]string{})); err != nil || cfg.journalDir != "" {
		t.Fatalf("without one the console remembers nothing: %q %v", cfg.journalDir, err)
	}
	if cfg, err = loadConfig(env(map[string]string{"CONSOLE_DATA_DIR": "build/localconsole", "CONSOLE_JOURNAL": "off"})); err != nil || cfg.journalDir != "" {
		t.Fatalf("switched off: %q %v", cfg.journalDir, err)
	}
	if _, err = loadConfig(env(map[string]string{"CONSOLE_JOURNAL": "sometimes"})); err == nil {
		t.Fatal("an unknown CONSOLE_JOURNAL was accepted")
	}
}
