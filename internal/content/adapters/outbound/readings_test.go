package outbound_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The reading repository and the audio store (ADR-0034 decision 9). Tenant A
// and tenant B hold the same article id and the same reading id throughout.

const (
	readingARaw = "ard_2m9q4x7k3b8vn5htgpr61z"
	readingBRaw = "ard_7k3b8vn5htgpr61z2m9q4x"
	articleCRaw = "art_7k3b8vn5htgpr61z2m9q4x"
)

func approvedArticleIn(t *testing.T, scope sk.DataScope, raw string, at time.Time) *domain.Article {
	t.Helper()
	article, _, err := domain.DraftArticle(scope, mustArticleId(t, raw), mustHeadline(t, "Hızlı şarj ağı genişliyor"),
		mustBody(t, "Koridorlar ikiye katlanıyor."), mustLocale(t, "tr"), mustHumanProvenance(t, "editor-17"), at)
	if err != nil {
		t.Fatalf("DraftArticle: %v", err)
	}
	actor := mustActor(t, "editor-17")
	if _, err := article.SubmitForReview(actor, article.Version(), at); err != nil {
		t.Fatalf("SubmitForReview: %v", err)
	}
	rev := article.CurrentRevision()
	if _, err := article.Approve(actor, rev.Number(), rev.ContentHash(), mustCover(t), article.Version(), at); err != nil {
		t.Fatalf("Approve: %v", err)
	}
	return article
}

func readingOf(t *testing.T, article *domain.Article, raw string, at time.Time) *domain.ArticleReading {
	t.Helper()
	id, err := domain.ParseReadingId(raw)
	if err != nil {
		t.Fatal(err)
	}
	script, err := domain.DefaultScript(article.CurrentRevision())
	if err != nil {
		t.Fatal(err)
	}
	settings, err := domain.NewSynthesisSettings("default", 0)
	if err != nil {
		t.Fatal(err)
	}
	reading, err := domain.NewArticleReading(article.Scope(), id, article, script, settings, mustActor(t, "editor-17"), at)
	if err != nil {
		t.Fatalf("NewArticleReading: %v", err)
	}
	return reading
}

func TestTenantIsolationReadingRowsLeadWithTheirTenantAndNeverCollide(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := outbound.NewMemoryReadingRepository()
	ctx := context.Background()
	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		reading := readingOf(t, approvedArticleIn(t, who.Scope, articleARaw, p.Now), readingARaw, p.Now)
		if err := repo.Create(ctx, who.Scope, testFences, reading); err != nil {
			t.Fatalf("Create for %s: %v", who.Name, err)
		}
	}
	keys := repo.Keys()
	if len(keys) != 2 {
		t.Fatalf("keys = %v, want one row per tenant", keys)
	}
	for i, tenant := range []string{tenanttest.TenantARaw, tenanttest.TenantBRaw} {
		if want := "TENANT#" + tenant + "#ARTICLE#" + articleARaw + " / READING#" + readingARaw; keys[i] != want {
			t.Errorf("key %d = %q, want %q", i, keys[i], want)
		}
	}
	// A second reading exists in A only; B's partition does not reach it.
	onlyA := readingOf(t, approvedArticleIn(t, p.A.Scope, articleARaw, p.Now), readingBRaw, p.Now)
	if err := repo.Create(ctx, p.A.Scope, testFences, onlyA); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Load(ctx, p.B.Scope, mustArticleId(t, articleARaw), onlyA.Id()); !errors.Is(err, application.ErrReadingNotFound) {
		t.Fatalf("tenant B loaded tenant A's reading: %v", err)
	}
	listedB, err := repo.ListByArticle(ctx, p.B.Scope, mustArticleId(t, articleARaw))
	if err != nil || len(listedB) != 1 || !listedB[0].Scope().Equal(p.B.Scope) {
		t.Fatalf("tenant B lists %d readings (%v)", len(listedB), err)
	}
	if _, err := repo.ListByArticle(ctx, p.Platform.Scope, mustArticleId(t, articleARaw)); err == nil {
		t.Fatal("the platform scope listed readings")
	}
	// A reading may not be written under a scope other than its own.
	if err := repo.Create(ctx, p.B.Scope, testFences, onlyA); !errors.Is(err, outbound.ErrUnscoped) {
		t.Fatalf("tenant A's reading written under tenant B: %v", err)
	}
}

func TestTheReadingRepositoryVersionsListsAndCopies(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := outbound.NewMemoryReadingRepository()
	ctx := context.Background()
	article := approvedArticleIn(t, p.A.Scope, articleARaw, p.Now)
	first := readingOf(t, article, readingARaw, p.Now)
	if err := repo.Create(ctx, p.A.Scope, testFences, first); err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(ctx, p.A.Scope, testFences, first); !errors.Is(err, application.ErrAlreadyExists) {
		t.Fatalf("duplicate Create: %v", err)
	}
	second := readingOf(t, article, readingBRaw, p.Now)
	if err := repo.Create(ctx, p.A.Scope, testFences, second); err != nil {
		t.Fatal(err)
	}
	// Another article's reading is in another partition.
	other := readingOf(t, approvedArticleIn(t, p.A.Scope, articleCRaw, p.Now), readingARaw, p.Now)
	if err := repo.Create(ctx, p.A.Scope, testFences, other); err != nil {
		t.Fatal(err)
	}
	listed, err := repo.ListByArticle(ctx, p.A.Scope, article.Id())
	if err != nil || len(listed) != 2 || listed[0].Id() != first.Id() || listed[1].Id() != second.Id() {
		t.Fatalf("ListByArticle = %d readings (%v), want the two of this article in creation order", len(listed), err)
	}

	loaded, err := repo.Load(ctx, p.A.Scope, article.Id(), first.Id())
	if err != nil {
		t.Fatal(err)
	}
	script, err := domain.ParseScript("Düzeltilmiş metin.")
	if err != nil {
		t.Fatal(err)
	}
	if err := loaded.EditScript(script, loaded.Settings(), mustActor(t, "editor-17"), loaded.Version(), p.Now); err != nil {
		t.Fatal(err)
	}
	if again, _ := repo.Load(ctx, p.A.Scope, article.Id(), first.Id()); again.Version() != 1 || again.Script().Text() == "Düzeltilmiş metin." {
		t.Fatal("a change to a loaded reading reached the store without a Save")
	}
	if err := repo.Save(ctx, p.A.Scope, testFences, loaded, 7); !errors.Is(err, application.ErrVersionConflict) {
		t.Fatalf("Save with a stale version: %v", err)
	}
	if err := repo.Save(ctx, p.A.Scope, sk.Epochs{Lifecycle: 3, Authority: 9}, loaded, 1); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if fences, ok := repo.Fences(p.A.Scope, article.Id(), first.Id()); !ok || fences != (sk.Epochs{Lifecycle: 3, Authority: 9}) {
		t.Fatalf("fences = %+v", fences)
	}
	saved, err := repo.Load(ctx, p.A.Scope, article.Id(), first.Id())
	if err != nil || saved.Version() != 2 || saved.Script().Text() != "Düzeltilmiş metin." {
		t.Fatalf("after Save = v%d %q (%v)", saved.Version(), saved.Script().Text(), err)
	}
	ghost := readingOf(t, approvedArticleIn(t, p.A.Scope, articleCRaw, p.Now), readingBRaw, p.Now)
	if err := repo.Save(ctx, p.A.Scope, testFences, ghost, 1); !errors.Is(err, application.ErrReadingNotFound) {
		t.Fatalf("Save of a reading never created: %v", err)
	}
	if err := repo.Create(ctx, p.A.Scope, testFences, nil); err == nil {
		t.Fatal("a nil reading was stored")
	}
}

func TestTenantIsolationAudioIsFiledUnderItsOwnTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	root := t.TempDir()
	store, err := outbound.NewFileAudioObjectStore(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	id, _ := domain.ParseReadingId(readingARaw)
	audio := []byte("RIFF fake wav bytes")
	hash := sk.ContentHashOf(audio)
	if err := store.Put(ctx, p.A.Scope, id, hash, "audio/wav", audio); err != nil {
		t.Fatalf("Put: %v", err)
	}
	got, err := store.Open(ctx, p.A.Scope, id, hash)
	if err != nil || string(got.Bytes) != string(audio) || got.MediaType != "audio/wav" {
		t.Fatalf("Open = %q %q, %v", got.MediaType, got.Bytes, err)
	}
	if _, err := store.Open(ctx, p.B.Scope, id, hash); !errors.Is(err, application.ErrNoRendering) {
		t.Fatalf("tenant B opened tenant A's audio: %v", err)
	}
	if err := store.Put(ctx, p.Platform.Scope, id, hash, "audio/wav", audio); !errors.Is(err, outbound.ErrUnscoped) {
		t.Fatalf("the platform scope stored audio: %v", err)
	}
	digest := strings.TrimPrefix(hash.String(), "sha256:")
	if _, err := os.Stat(filepath.Join(root, tenanttest.TenantARaw, readingARaw, digest+".bin")); err != nil {
		t.Fatalf("the bytes are not under tenant A's directory: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, tenanttest.TenantBRaw)); !os.IsNotExist(err) {
		t.Fatal("tenant B has a directory nothing was written for")
	}
}

func TestTheAudioStoreRefusesBytesThatAreNotWhatTheyClaim(t *testing.T) {
	p := tenanttest.Paired(t)
	root := t.TempDir()
	store, err := outbound.NewFileAudioObjectStore(root)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	id, _ := domain.ParseReadingId(readingARaw)
	audio := []byte("RIFF fake wav bytes")
	hash := sk.ContentHashOf(audio)

	if err := store.Put(ctx, p.A.Scope, id, sk.ContentHashOf([]byte("other")), "audio/wav", audio); !errors.Is(err, outbound.ErrAudioHashMismatch) {
		t.Fatalf("bytes under another hash: %v", err)
	}
	if err := store.Put(ctx, p.A.Scope, id, sk.ContentHashOf(nil), "audio/wav", nil); !errors.Is(err, outbound.ErrAudioTooLarge) {
		t.Fatalf("no bytes: %v", err)
	}
	var typed *outbound.AudioStoreError
	if err := store.Put(ctx, p.A.Scope, id, hash, "text/html", audio); !errors.As(err, &typed) || typed.Code != "audio_media_type" {
		t.Fatalf("a media type off the list: %v", err)
	}
	if err := store.Put(ctx, p.A.Scope, id, hash, "audio/wav", audio); err != nil {
		t.Fatal(err)
	}
	// Bytes changed on disk are refused, not served.
	digest := strings.TrimPrefix(hash.String(), "sha256:")
	if err := os.WriteFile(filepath.Join(root, tenanttest.TenantARaw, readingARaw, digest+".bin"), []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Open(ctx, p.A.Scope, id, hash); !errors.Is(err, outbound.ErrAudioHashMismatch) {
		t.Fatalf("tampered bytes: %v", err)
	}
	if _, err := outbound.NewFileAudioObjectStore("  "); err == nil {
		t.Fatal("an audio store with no root was built")
	}
	if !strings.Contains(outbound.ErrAudioHashMismatch.Error(), "audio_hash_mismatch") {
		t.Fatal("the store's error does not carry its code")
	}
}
