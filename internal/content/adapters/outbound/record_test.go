package outbound_test

import (
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// Regenerate the golden files with:
//
//	go test ./internal/content/adapters/outbound/ -run TestGolden -update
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

func TestGoldenArticleRecord(t *testing.T) {
	p := tenanttest.Paired(t)
	rec, err := outbound.ToArticleRecord(p.A.Scope, buildArticle(t, p.A.Scope))
	if err != nil {
		t.Fatalf("ToArticleRecord: %v", err)
	}
	assertGolden(t, "article_record.golden.json", rec)
}

func TestGoldenOutboxRecord(t *testing.T) {
	p := tenanttest.Paired(t)
	at := time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC)

	article, events, err := domain.DraftArticle(p.A.Scope, mustArticleId(t, articleARaw),
		mustHeadline(t, "Charging corridor opens"), mustBody(t, "The corridor spans four provinces."),
		mustLocale(t, "en"), mustHumanProvenance(t, "editor-17"), at)
	if err != nil {
		t.Fatalf("DraftArticle: %v", err)
	}
	_ = article

	rec, err := outbound.ToOutboxRecord(p.A.Scope, 1, events[0])
	if err != nil {
		t.Fatalf("ToOutboxRecord: %v", err)
	}
	assertGolden(t, "outbox_record.golden.json", rec)
}

func assertGolden(t *testing.T, name string, value any) {
	t.Helper()
	got, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	got = append(got, '\n')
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

// Mapping is lossless in both directions: an aggregate that survives a write and
// a read is the same aggregate.
func TestArticleRecordRoundTripsThroughStorage(t *testing.T) {
	p := tenanttest.Paired(t)
	original := buildArticle(t, p.A.Scope)

	rec, err := outbound.ToArticleRecord(p.A.Scope, original)
	if err != nil {
		t.Fatalf("ToArticleRecord: %v", err)
	}
	// Go through JSON, so a tag or a type that does not survive serialization is
	// caught here rather than in production.
	encoded, err := json.Marshal(rec)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded outbound.ArticleRecord
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	got, err := outbound.FromArticleRecord(p.A.Scope, decoded)
	if err != nil {
		t.Fatalf("FromArticleRecord: %v", err)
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
// A service-produced revision stays a service's through storage: were it read
// back as "human", a normalizer would become an author.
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
	rec, err := outbound.ToArticleRecord(p.A.Scope, original)
	if err != nil {
		t.Fatalf("ToArticleRecord: %v", err)
	}
	if rec.Revisions[0].ProvenanceKind != "service" || rec.Revisions[0].Actor != "svc_content_normalizer" {
		t.Fatalf("stored provenance = %q/%q, want service/svc_content_normalizer",
			rec.Revisions[0].ProvenanceKind, rec.Revisions[0].Actor)
	}
	got, err := outbound.FromArticleRecord(p.A.Scope, rec)
	if err != nil {
		t.Fatalf("FromArticleRecord: %v", err)
	}
	prov := got.Revisions()[0].Provenance()
	if !prov.IsService() || prov.Actor().String() != "svc_content_normalizer" {
		t.Errorf("rehydrated provenance = kind %d actor %q, want the service", prov.Kind(), prov.Actor())
	}

	rec.Revisions[0].Actor = ""
	if _, err := outbound.FromArticleRecord(p.A.Scope, rec); err == nil {
		t.Error("a stored service revision naming no service was accepted")
	}
}

func TestFromArticleRecordRefusesCorruptStorage(t *testing.T) {
	p := tenanttest.Paired(t)
	good, err := outbound.ToArticleRecord(p.A.Scope, buildArticle(t, p.A.Scope))
	if err != nil {
		t.Fatalf("ToArticleRecord: %v", err)
	}

	cases := map[string]func(outbound.ArticleRecord) outbound.ArticleRecord{
		"foreign tenant": func(r outbound.ArticleRecord) outbound.ArticleRecord { r.TenantId = tenanttest.TenantBRaw; return r },
		"unknown schema": func(r outbound.ArticleRecord) outbound.ArticleRecord { r.SchemaVersion = 99; return r },
		"unparseable id": func(r outbound.ArticleRecord) outbound.ArticleRecord { r.ArticleId = "nope"; return r },
		"unknown state":  func(r outbound.ArticleRecord) outbound.ArticleRecord { r.State = "LIVE"; return r },
		"bad timestamp":  func(r outbound.ArticleRecord) outbound.ArticleRecord { r.CreatedAt = "yesterday"; return r },
		"unknown provenance": func(r outbound.ArticleRecord) outbound.ArticleRecord {
			r.Revisions[0].ProvenanceKind = "vibes"
			return r
		},
		"renumbered revisions": func(r outbound.ArticleRecord) outbound.ArticleRecord { r.Revisions[0].Number = 7; return r },
	}
	for name, corrupt := range cases {
		t.Run(name, func(t *testing.T) {
			rec := cloneRecord(t, good)
			if _, err := outbound.FromArticleRecord(p.A.Scope, corrupt(rec)); err == nil {
				t.Fatal("corrupt storage was accepted")
			}
		})
	}
}

// The hash is what an approval is bound to, so content that was edited
// underneath its hash must not load at all.
func TestFromArticleRecordRefusesContentThatDoesNotMatchItsHash(t *testing.T) {
	p := tenanttest.Paired(t)
	rec, err := outbound.ToArticleRecord(p.A.Scope, buildArticle(t, p.A.Scope))
	if err != nil {
		t.Fatalf("ToArticleRecord: %v", err)
	}
	tampered := cloneRecord(t, rec)
	tampered.Revisions[0].Body = "Someone edited this row by hand."

	if _, err := outbound.FromArticleRecord(p.A.Scope, tampered); !errors.Is(err, domain.ErrInvalidContentHash) {
		t.Fatalf("err = %v, want ErrInvalidContentHash", err)
	}
}

func cloneRecord(t *testing.T, rec outbound.ArticleRecord) outbound.ArticleRecord {
	t.Helper()
	encoded, err := json.Marshal(rec)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out outbound.ArticleRecord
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
