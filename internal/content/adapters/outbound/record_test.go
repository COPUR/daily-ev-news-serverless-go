package outbound_test

import (
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// Regenerate the golden files with:
//
//	go test ./internal/content/adapters/outbound -update
//
// A golden change without a contract-version change is a defect: the stored
// shape is a contract with everything that has already been written.
var update = flag.Bool("update", false, "rewrite the golden files")

const (
	coverRaw    = "mca_7k3b8vn5htgpr61z2m9q4x"
	articleARaw = "art_2m9q4x7k3b8vn5htgpr61z"
)

// buildArticle produces a fully populated, deterministic article: two revisions,
// one of them model-produced, an approval and a publication.
func buildArticle(t *testing.T, scope sk.DataScope) *domain.Article {
	t.Helper()
	at := time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC)
	actor := mustActor(t, "editor-17")
	human, err := domain.HumanProvenance(actor)
	if err != nil {
		t.Fatalf("HumanProvenance: %v", err)
	}
	model, err := domain.ModelProvenance("bedrock", "claude-x", "localise")
	if err != nil {
		t.Fatalf("ModelProvenance: %v", err)
	}

	a, _, err := domain.DraftArticle(scope, mustArticleId(t, articleARaw),
		mustHeadline(t, "Charging corridor opens"), mustBody(t, "The corridor spans four provinces."),
		mustLocale(t, "en"), human, at)
	if err != nil {
		t.Fatalf("DraftArticle: %v", err)
	}
	at = at.Add(time.Minute)
	if _, err := a.Revise(mustHeadline(t, "Charging corridor opens early"),
		mustBody(t, "The corridor spans four provinces and opened a week early."),
		mustLocale(t, "en"), model, a.Version(), at); err != nil {
		t.Fatalf("Revise: %v", err)
	}
	at = at.Add(time.Minute)
	if _, err := a.SubmitForReview(actor, a.Version(), at); err != nil {
		t.Fatalf("SubmitForReview: %v", err)
	}
	at = at.Add(time.Minute)
	rev := a.CurrentRevision()
	if _, err := a.Approve(mustActor(t, "chief-3"), rev.Number(), rev.ContentHash(), mustCover(t), a.Version(), at); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	at = at.Add(time.Minute)
	if _, err := a.Publish(mustActor(t, "chief-3"), at, a.Version(), at); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	return a
}

func TestGoldenArticleMetaRecord(t *testing.T) {
	p := tenanttest.Paired(t)
	items, err := outbound.ToArticleItems(p.A.Scope, buildArticle(t, p.A.Scope))
	if err != nil {
		t.Fatalf("ToArticleItems: %v", err)
	}
	assertGolden(t, "article_meta_record.golden.json", items.Meta)
}

func TestGoldenArticleRevisionRecords(t *testing.T) {
	p := tenanttest.Paired(t)
	items, err := outbound.ToArticleItems(p.A.Scope, buildArticle(t, p.A.Scope))
	if err != nil {
		t.Fatalf("ToArticleItems: %v", err)
	}
	assertGolden(t, "article_revision_records.golden.json", items.Revisions)
}

func TestGoldenStateIndexEntry(t *testing.T) {
	p := tenanttest.Paired(t)
	items, err := outbound.ToArticleItems(p.A.Scope, buildArticle(t, p.A.Scope))
	if err != nil {
		t.Fatalf("ToArticleItems: %v", err)
	}
	assertGolden(t, "state_index_entry.golden.json", outbound.ProjectStateIndex(items.Meta))
}

// The outbox row of a normalized article's drafting: EVT-CNT-001, pending,
// with its message rendered at commit from the commit's cell and fences.
func TestGoldenOutboxRecord(t *testing.T) {
	p := tenanttest.Paired(t)
	article, events := normalized(t, p.A.Scope, articleARaw, time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC))
	rows, err := outbound.ToOutboxRecords(p.A.Scope, testCell(t), testFences, article, 0, events)
	if err != nil {
		t.Fatalf("ToOutboxRecords: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d", len(rows))
	}
	assertGolden(t, "outbox_record.golden.json", rows[0])
	entry, ok := outbound.ProjectPendingIndex(rows[0])
	if !ok {
		t.Fatal("the drafting fact of a normalized article is not pending")
	}
	assertGolden(t, "pending_index_entry.golden.json", entry)
}

// Every one of the nine domain events, rendered as the row its commit
// writes: the two catalogued facts pending with a message, the rest local.
func TestGoldenOutboxRecordsOfEveryEvent(t *testing.T) {
	p := tenanttest.Paired(t)
	at := time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC)
	article, drafted := normalized(t, p.A.Scope, articleARaw, at)
	var rows []outbound.OutboxRecord
	commit := func(expected domain.Version, events []domain.Event, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		out, err := outbound.ToOutboxRecords(p.A.Scope, testCell(t), testFences, article, expected, events)
		if err != nil {
			t.Fatalf("ToOutboxRecords: %v", err)
		}
		rows = append(rows, out...)
	}
	tick := func() time.Time { at = at.Add(time.Minute); return at }
	editor, chief := mustActor(t, "editor-17"), mustActor(t, "chief-3")
	model, err := domain.ModelProvenance("bedrock", "claude-x", "localise")
	if err != nil {
		t.Fatal(err)
	}
	commit(0, drafted, nil)
	v := article.Version()
	events, err := article.Revise(mustHeadline(t, "Corridor opens early"), mustBody(t, "The corridor opens in February."), mustLocale(t, "en"), model, v, tick())
	commit(v, events, err)
	v = article.Version()
	events, err = article.ProposeEnrichment(model, "Name the operator.", v, tick())
	commit(v, events, err)
	v = article.Version()
	events, err = article.SubmitForReview(editor, v, tick())
	commit(v, events, err)
	v = article.Version()
	events, err = article.Reject(chief, "needs a second source", v, tick())
	commit(v, events, err)
	v = article.Version()
	events, err = article.SubmitForReview(editor, v, tick())
	commit(v, events, err)
	v = article.Version()
	rev := article.CurrentRevision()
	events, err = article.Approve(chief, rev.Number(), rev.ContentHash(), mustCover(t), v, tick())
	commit(v, events, err)
	v = article.Version()
	events, err = article.WithdrawApproval(chief, v, tick())
	commit(v, events, err)
	v = article.Version()
	events, err = article.SubmitForReview(editor, v, tick())
	commit(v, events, err)
	v = article.Version()
	events, err = article.Approve(chief, rev.Number(), rev.ContentHash(), mustCover(t), v, tick())
	commit(v, events, err)
	v = article.Version()
	events, err = article.Publish(chief, tick(), v, at)
	commit(v, events, err)
	v = article.Version()
	events, err = article.Archive(chief, v, tick())
	commit(v, events, err)

	names := map[string]bool{}
	for _, row := range rows {
		names[row.EventName] = true
	}
	if len(names) != 9 {
		t.Fatalf("the fixture renders %d of the nine events: %v", len(names), names)
	}
	assertGolden(t, "outbox_records_every_event.golden.json", rows)
}

// The inbox claim a normalization commits with its article.
func TestGoldenInboxClaimRecord(t *testing.T) {
	p := tenanttest.Paired(t)
	article, _ := normalized(t, p.A.Scope, articleARaw, time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC))
	rec, err := outbound.ToInboxClaimRecord(p.A.Scope, mustClaim(t, "evt_2m9q4x7k3b8vn5htgpr61z"), article)
	if err != nil {
		t.Fatalf("ToInboxClaimRecord: %v", err)
	}
	assertGolden(t, "inbox_claim_record.golden.json", rec)
	if _, err := outbound.ToInboxClaimRecord(p.B.Scope, mustClaim(t, "evt_2m9q4x7k3b8vn5htgpr61z"), article); err == nil {
		t.Error("tenant A's article was claimed under tenant B's scope")
	}
	if _, err := outbound.ToInboxClaimRecord(p.A.Scope, mustClaim(t, "evt_2m9q4x7k3b8vn5htgpr61z"), nil); err == nil {
		t.Error("a claim was mapped with no effect")
	}
}

func assertGolden(t *testing.T, name string, value any) {
	t.Helper()
	got, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	got = append(got, byte(10))
	path := filepath.Join("testdata", name)

	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatalf("writing golden: %v", err)
		}
		t.Logf("rewrote %s", path)
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading golden (run with -update to create it): %v", err)
	}
	if string(got) != string(want) {
		t.Errorf("stored shape changed.\n--- want ---\n%s\n--- got ---\n%s", want, got)
	}
}

// The META item carries a summary of the current revision and no history; the
// index entry carries the summary and nothing META holds besides it.
func TestMetaAndIndexEntryCarryNoBodyOrHistory(t *testing.T) {
	p := tenanttest.Paired(t)
	article := buildArticle(t, p.A.Scope)
	items, err := outbound.ToArticleItems(p.A.Scope, article)
	if err != nil {
		t.Fatalf("ToArticleItems: %v", err)
	}
	if len(items.Revisions) != len(article.Revisions()) {
		t.Fatalf("mapped %d revision items, want %d", len(items.Revisions), len(article.Revisions()))
	}
	for _, value := range []any{items.Meta, outbound.ProjectStateIndex(items.Meta)} {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		for _, rev := range article.Revisions() {
			if strings.Contains(string(encoded), rev.Body().String()) {
				t.Errorf("%T carries a revision body", value)
			}
		}
		for _, attribute := range []string{`"revisions"`, `"body"`} {
			if strings.Contains(string(encoded), attribute) {
				t.Errorf("%T carries %s", value, attribute)
			}
		}
	}
	entry, err := json.Marshal(outbound.ProjectStateIndex(items.Meta))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, attribute := range []string{`"approval"`, `"publication"`, `"origin"`, `"revisedAt"`, `"createdAt"`} {
		if strings.Contains(string(entry), attribute) {
			t.Errorf("the state index projects %s, which no listing returns", attribute)
		}
	}
	current := article.CurrentRevision()
	if items.Meta.CurrentRevision != current.Number().Uint() || items.Meta.ContentHash != current.ContentHash().String() ||
		items.Meta.Headline != current.Headline().String() || items.Meta.Locale != current.Locale().String() {
		t.Error("META does not summarise the current revision")
	}
}

// Mapping is lossless in both directions: an aggregate that survives a write and
// a read is the same aggregate.
func TestArticleItemsRoundTripThroughStorage(t *testing.T) {
	p := tenanttest.Paired(t)
	original := buildArticle(t, p.A.Scope)

	items, err := outbound.ToArticleItems(p.A.Scope, original)
	if err != nil {
		t.Fatalf("ToArticleItems: %v", err)
	}
	// Go through JSON, so a tag or a type that does not survive serialization is
	// caught here rather than in production.
	decoded := cloneItems(t, items)

	got, err := outbound.FromArticleItems(p.A.Scope, decoded)
	if err != nil {
		t.Fatalf("FromArticleItems: %v", err)
	}

	if got.Id() != original.Id() || got.State() != original.State() || got.Version() != original.Version() {
		t.Errorf("identity or state changed: %s/%s v%d vs %s/%s v%d",
			got.Id(), got.State(), got.Version(), original.Id(), original.State(), original.Version())
	}
	if !got.Scope().Equal(original.Scope()) {
		t.Error("scope changed")
	}
	if len(got.Revisions()) != len(original.Revisions()) {
		t.Fatalf("revision count %d, want %d", len(got.Revisions()), len(original.Revisions()))
	}
	for i, want := range original.Revisions() {
		have := got.Revisions()[i]
		if have.ContentHash() != want.ContentHash() || have.Headline() != want.Headline() ||
			have.Body() != want.Body() || have.Locale() != want.Locale() {
			t.Errorf("revision %d content changed", i+1)
		}
		if have.Provenance().Kind() != want.Provenance().Kind() ||
			have.Provenance().Actor() != want.Provenance().Actor() ||
			have.Provenance().Provider() != want.Provenance().Provider() {
			t.Errorf("revision %d provenance changed", i+1)
		}
		if !have.CreatedAt().Equal(want.CreatedAt()) {
			t.Errorf("revision %d timestamp changed", i+1)
		}
	}

	wantApproval, _ := original.Approval()
	gotApproval, ok := got.Approval()
	if !ok || gotApproval != wantApproval {
		t.Errorf("approval changed: %+v vs %+v", gotApproval, wantApproval)
	}
	wantPub, _ := original.Publication()
	gotPub, ok := got.Publication()
	if !ok || gotPub != wantPub {
		t.Errorf("publication changed: %+v vs %+v", gotPub, wantPub)
	}
}

// Bytes are untrusted until validated, including our own.
// A service-produced revision stays attributed to the service through storage:
// were it read back as "human", a normalizer would become an author.
func TestServiceProvenanceRoundTripsThroughStorage(t *testing.T) {
	p := tenanttest.Paired(t)
	service, err := domain.ServiceProvenance(mustActor(t, "svc_content_normalizer"))
	if err != nil {
		t.Fatalf("ServiceProvenance: %v", err)
	}
	original, _, err := domain.DraftArticle(p.A.Scope, mustArticleId(t, articleARaw),
		mustHeadline(t, "Charging corridor opens"), mustBody(t, "The corridor spans four provinces."),
		mustLocale(t, "en"), service, time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("DraftArticle: %v", err)
	}
	items, err := outbound.ToArticleItems(p.A.Scope, original)
	if err != nil {
		t.Fatalf("ToArticleItems: %v", err)
	}
	if items.Revisions[0].ProvenanceKind != "service" || items.Revisions[0].Actor != "svc_content_normalizer" {
		t.Fatalf("stored provenance = %q/%q, want service/svc_content_normalizer",
			items.Revisions[0].ProvenanceKind, items.Revisions[0].Actor)
	}
	got, err := outbound.FromArticleItems(p.A.Scope, items)
	if err != nil {
		t.Fatalf("FromArticleItems: %v", err)
	}
	prov := got.Revisions()[0].Provenance()
	if !prov.IsService() || prov.Actor().String() != "svc_content_normalizer" {
		t.Errorf("rehydrated provenance = kind %d actor %q, want the service", prov.Kind(), prov.Actor())
	}

	items.Revisions[0].Actor = ""
	if _, err := outbound.FromArticleItems(p.A.Scope, items); err == nil {
		t.Error("a stored service revision naming no service was accepted")
	}
}

func TestFromArticleItemsRefusesCorruptStorage(t *testing.T) {
	p := tenanttest.Paired(t)
	good, err := outbound.ToArticleItems(p.A.Scope, buildArticle(t, p.A.Scope))
	if err != nil {
		t.Fatalf("ToArticleItems: %v", err)
	}
	type items = outbound.ArticleItems
	foreignPK, err := outbound.ArticlePartitionKey(p.B.Scope, mustArticleId(t, articleARaw))
	if err != nil {
		t.Fatalf("ArticlePartitionKey: %v", err)
	}

	cases := map[string]func(items) items{
		"foreign tenant":            func(r items) items { r.Meta.TenantId = tenanttest.TenantBRaw; return r },
		"unknown schema":            func(r items) items { r.Meta.SchemaVersion = 1; return r },
		"unknown bucket scheme":     func(r items) items { r.Meta.BucketScheme = 9; return r },
		"unparseable id":            func(r items) items { r.Meta.ArticleId = "nope"; return r },
		"unknown state":             func(r items) items { r.Meta.State = "LIVE"; return r },
		"bad timestamp":             func(r items) items { r.Meta.CreatedAt = "yesterday"; return r },
		"META not at SK META":       func(r items) items { r.Meta.SK = r.Revisions[0].SK; return r },
		"META in a foreign part":    func(r items) items { r.Meta.PK = foreignPK.String(); return r },
		"summary names another rev": func(r items) items { r.Meta.CurrentRevision = 1; return r },
		"summary headline drifted":  func(r items) items { r.Meta.Headline = "Something else"; return r },
		"missing revision":          func(r items) items { r.Revisions = r.Revisions[1:]; return r },
		"unknown provenance": func(r items) items {
			r.Revisions[0].ProvenanceKind = "vibes"
			return r
		},
		"renumbered revisions":           func(r items) items { r.Revisions[0].Number = 7; return r },
		"revision under another ordinal": func(r items) items { r.Revisions[0].SK = r.Revisions[1].SK; return r },
		"revision of another article": func(r items) items {
			r.Revisions[0].ArticleId = "art_3m9q4x7k3b8vn5htgpr61z"
			return r
		},
		"revision of a foreign tenant": func(r items) items { r.Revisions[1].TenantId = tenanttest.TenantBRaw; return r },
		"revision in a foreign part":   func(r items) items { r.Revisions[1].PK = foreignPK.String(); return r },
		"revision of an old schema":    func(r items) items { r.Revisions[1].SchemaVersion = 1; return r },
	}
	for name, corrupt := range cases {
		t.Run(name, func(t *testing.T) {
			rec := cloneItems(t, good)
			if _, err := outbound.FromArticleItems(p.A.Scope, corrupt(rec)); err == nil {
				t.Fatal("corrupt storage was accepted")
			}
		})
	}
}

// The hash is what an approval is bound to, so content that was edited
// underneath its hash must not load at all.
func TestFromArticleItemsRefusesContentThatDoesNotMatchItsHash(t *testing.T) {
	p := tenanttest.Paired(t)
	items, err := outbound.ToArticleItems(p.A.Scope, buildArticle(t, p.A.Scope))
	if err != nil {
		t.Fatalf("ToArticleItems: %v", err)
	}
	tampered := cloneItems(t, items)
	tampered.Revisions[0].Body = "Someone edited this row by hand."

	if _, err := outbound.FromArticleItems(p.A.Scope, tampered); !errors.Is(err, domain.ErrInvalidContentHash) {
		t.Fatalf("err = %v, want ErrInvalidContentHash", err)
	}
}

func cloneItems(t *testing.T, items outbound.ArticleItems) outbound.ArticleItems {
	t.Helper()
	encoded, err := json.Marshal(items)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out outbound.ArticleItems
	if err := json.Unmarshal(encoded, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out
}

func mustArticleId(t *testing.T, raw string) domain.ArticleId {
	t.Helper()
	id, err := domain.ParseArticleId(raw)
	if err != nil {
		t.Fatalf("ParseArticleId: %v", err)
	}
	return id
}

func mustCover(t *testing.T) domain.MediaCorrelationId {
	t.Helper()
	c, err := domain.ParseMediaCorrelationId(coverRaw)
	if err != nil {
		t.Fatalf("ParseMediaCorrelationId: %v", err)
	}
	return c
}

func mustHeadline(t *testing.T, s string) domain.Headline {
	t.Helper()
	h, err := domain.ParseHeadline(s)
	if err != nil {
		t.Fatalf("ParseHeadline: %v", err)
	}
	return h
}

func mustBody(t *testing.T, s string) domain.Body {
	t.Helper()
	b, err := domain.ParseBody(s)
	if err != nil {
		t.Fatalf("ParseBody: %v", err)
	}
	return b
}

func mustLocale(t *testing.T, s string) domain.Locale {
	t.Helper()
	l, err := domain.ParseLocale(s)
	if err != nil {
		t.Fatalf("ParseLocale: %v", err)
	}
	return l
}

func mustActor(t *testing.T, s string) domain.ActorId {
	t.Helper()
	a, err := domain.ParseActorId(s)
	if err != nil {
		t.Fatalf("ParseActorId: %v", err)
	}
	return a
}

func mustHumanProvenance(t *testing.T, actor string) domain.Provenance {
	t.Helper()
	p, err := domain.HumanProvenance(mustActor(t, actor))
	if err != nil {
		t.Fatalf("HumanProvenance: %v", err)
	}
	return p
}

// testFences are the fences every test commit is admitted under. They are not
// zero, so a rendered message that dropped them would show in a golden.
var testFences = sk.Epochs{Lifecycle: 2, Authority: 5}

// testCell is the cell every test store commits in.
func testCell(t *testing.T) keygrammar.CellId {
	t.Helper()
	cell, err := keygrammar.ParseCellId(tenanttest.CellPrimary)
	if err != nil {
		t.Fatalf("ParseCellId: %v", err)
	}
	return cell
}

// newRepo is the store every test composes, as a composition root would: in
// one cell, named up front.
func newRepo(t *testing.T) *outbound.MemoryArticleRepository {
	t.Helper()
	repo, err := outbound.NewMemoryArticleRepository(testCell(t))
	if err != nil {
		t.Fatalf("NewMemoryArticleRepository: %v", err)
	}
	return repo
}
