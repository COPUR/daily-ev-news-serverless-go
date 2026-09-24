package outbound_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// candidateRev is candidate at a given revision of article n.
func candidateRev(t *testing.T, n int, revision uint64, body string, learned time.Time) domain.Candidate {
	t.Helper()
	ref, err := domain.NewArticleRef(article(t, n), revision)
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := domain.Canonicalize("https://news.example/corridor")
	if err != nil {
		t.Fatal(err)
	}
	c, err := domain.NewCandidate(ref, canonical, domain.ComputeFingerprint("Corridor opens", body), learned)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// held is what the pool holds for article n in one scope: the revisions of
// its listed candidates, and every base item in its article partition.
func held(t *testing.T, store *outbound.Store, scope sk.DataScope, n int) ([]uint64, []outbound.ItemKeys) {
	t.Helper()
	listed, err := store.Candidates().Candidates(context.Background(), scope, 0)
	if err != nil {
		t.Fatal(err)
	}
	var revisions []uint64
	for _, c := range listed {
		if c.Ref().Id() == article(t, n) {
			revisions = append(revisions, c.Ref().Revision())
		}
	}
	pk, err := outbound.ArticleKey(scope, article(t, n))
	if err != nil {
		t.Fatal(err)
	}
	return revisions, store.ItemsUnder(pk.String())
}

// Offering the same article twice is one candidate, and the second offer
// finds the article by the exact key of its pointer: one GetItem, no Query of
// the pool and no write, however many other candidates the pool holds
// (backlog DKB-10).
func TestOfferingTheSameArticleTwiceIsOneCandidateFoundByItsPointer(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	store.StartAccessLog()
	ctx := context.Background()
	pool := store.Candidates()
	for n := 2; n <= 5; n++ {
		if err := pool.Offer(ctx, p.A.Scope, candidateRev(t, n, 1, "Other.", at)); err != nil {
			t.Fatal(err)
		}
	}
	offered := candidateRev(t, 1, 1, "One.", at)
	pointer, err := outbound.ArticleKey(p.A.Scope, article(t, 1))
	if err != nil {
		t.Fatal(err)
	}
	read := outbound.Access{Operation: outbound.OperationGetItem, PartitionKey: pointer.String(), SortKey: "META"}

	before := len(store.Accesses())
	if err := pool.Offer(ctx, p.A.Scope, offered); err != nil {
		t.Fatalf("Offer: %v", err)
	}
	first := store.Accesses()[before:]
	if want := []outbound.Access{read, {Operation: outbound.OperationTransact, Writes: 2}}; !reflect.DeepEqual(first, want) {
		t.Errorf("the first offer made %+v, want the pointer read and one transaction of pointer and candidate", first)
	}

	before = len(store.Accesses())
	if err := pool.Offer(ctx, p.A.Scope, offered); err != nil {
		t.Fatalf("the redelivered Offer: %v", err)
	}
	if second := store.Accesses()[before:]; !reflect.DeepEqual(second, []outbound.Access{read}) {
		t.Errorf("the redelivered offer made %+v, want exactly the pointer read", second)
	}

	revisions, items := held(t, store, p.A.Scope, 1)
	if !reflect.DeepEqual(revisions, []uint64{1}) {
		t.Errorf("the pool lists revisions %v of the article, want one candidate at revision 1", revisions)
	}
	if len(items) != 2 || items[0].Kind != "candidate" || items[1].Kind != "pointer" {
		t.Errorf("the article partition holds %+v, want one candidate and its pointer", items)
	}
}

// An older revision offered after a newer one does not move the pointer
// back, and a newer one replaces the candidate by the exact key the pointer
// names, in one transaction, so the pool never holds two revisions of one
// article.
func TestAnOlderRevisionOfferedAfterANewerOneDoesNotRegressThePointer(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	store.StartAccessLog()
	ctx := context.Background()
	pool := store.Candidates()

	if err := pool.Offer(ctx, p.A.Scope, candidateRev(t, 1, 2, "Two.", at.Add(time.Hour))); err != nil {
		t.Fatal(err)
	}
	before := len(store.Accesses())
	if err := pool.Offer(ctx, p.A.Scope, candidateRev(t, 1, 1, "One.", at)); err != nil {
		t.Fatalf("an out-of-order delivery was refused: %v", err)
	}
	for _, access := range store.Accesses()[before:] {
		if access.Operation != outbound.OperationGetItem {
			t.Errorf("an older revision caused %+v", access)
		}
	}
	revisions, items := held(t, store, p.A.Scope, 1)
	if !reflect.DeepEqual(revisions, []uint64{2}) || len(items) != 2 || items[0].SK != "CANDIDATE#00000000000000000002" {
		t.Fatalf("after an older revision the pool holds %v and %+v, want revision 2 alone", revisions, items)
	}

	before = len(store.Accesses())
	if err := pool.Offer(ctx, p.A.Scope, candidateRev(t, 1, 3, "Three.", at.Add(2*time.Hour))); err != nil {
		t.Fatal(err)
	}
	if got := store.Accesses()[before:]; len(got) != 2 || got[1].Operation != outbound.OperationTransact || got[1].Writes != 3 {
		t.Errorf("a newer revision made %+v, want the pointer read and one transaction of pointer, delete and candidate", got)
	}
	revisions, items = held(t, store, p.A.Scope, 1)
	if !reflect.DeepEqual(revisions, []uint64{3}) || len(items) != 2 || items[0].SK != "CANDIDATE#00000000000000000003" {
		t.Errorf("after a newer revision the pool holds %v and %+v, want revision 3 alone", revisions, items)
	}
}

// The pool is read oldest first, by when the platform learned of each
// article, across every bucket of the listing, and a limit takes the oldest.
func TestThePoolIsReadOldestFirstThroughItsListing(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	store.StartAccessLog()
	ctx := context.Background()
	pool := store.Candidates()
	learned := []time.Duration{3 * time.Hour, 0, 500 * time.Millisecond, time.Hour}
	for i, offset := range learned {
		if err := pool.Offer(ctx, p.A.Scope, candidateRev(t, i+1, 1, "Body.", at.Add(offset))); err != nil {
			t.Fatal(err)
		}
	}
	listed, err := pool.Candidates(ctx, p.A.Scope, 3)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range listed {
		got = append(got, c.Ref().Id())
	}
	if want := []string{article(t, 2), article(t, 3), article(t, 4)}; !reflect.DeepEqual(got, want) {
		t.Errorf("the pool read %v, want the three oldest %v", got, want)
	}
}

// TestTenantIsolationTheSameArticleIsOneCandidatePerTenant: Tenant A and
// Tenant B are told about the same article id at different revisions. Each
// pointer is its own tenant's, so B's older revision is written for B and
// never compared with A's newer one, and neither tenant lists the other's.
func TestTenantIsolationTheSameArticleIsOneCandidatePerTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	store.StartAccessLog()
	ctx := context.Background()
	pool := store.Candidates()

	if err := pool.Offer(ctx, p.A.Scope, candidateRev(t, 1, 2, "Two.", at)); err != nil {
		t.Fatal(err)
	}
	before := len(store.Accesses())
	if err := pool.Offer(ctx, p.B.Scope, candidateRev(t, 1, 1, "One.", at)); err != nil {
		t.Fatal(err)
	}
	if got := store.Accesses()[before:]; len(got) != 2 || got[1].Operation != outbound.OperationTransact {
		t.Errorf("Tenant B's first offer of the article made %+v; it saw Tenant A's pointer", got)
	}
	for _, tc := range []struct {
		fixture tenanttest.Fixture
		want    []uint64
	}{{p.A, []uint64{2}}, {p.B, []uint64{1}}} {
		if revisions, _ := held(t, store, tc.fixture.Scope, 1); !reflect.DeepEqual(revisions, tc.want) {
			t.Errorf("%s lists revisions %v, want %v", tc.fixture.Name, revisions, tc.want)
		}
	}

	// The platform scope, and no scope, can neither offer nor read.
	all := len(store.ItemsUnder(""))
	for name, scope := range map[string]sk.DataScope{"platform": p.Platform.Scope, "unset": {}} {
		if err := pool.Offer(ctx, scope, candidateRev(t, 1, 3, "Three.", at)); !errors.Is(err, outbound.ErrUnscoped) {
			t.Errorf("the %s scope offered a candidate: %v", name, err)
		}
		if _, err := pool.Candidates(ctx, scope, 0); !errors.Is(err, outbound.ErrUnscoped) {
			t.Errorf("the %s scope read a candidate pool: %v", name, err)
		}
	}
	if got := len(store.ItemsUnder("")); got != all {
		t.Errorf("a refused offer changed the table from %d to %d items", all, got)
	}
}

// The access log is off until a test starts it, so a store a composition
// root holds for a process's lifetime accumulates nothing.
func TestTheAccessLogIsOffUntilStarted(t *testing.T) {
	p := tenanttest.Paired(t)
	store := outbound.NewStore()
	if err := store.Candidates().Offer(context.Background(), p.A.Scope, candidateRev(t, 1, 1, "One.", at)); err != nil {
		t.Fatal(err)
	}
	if got := store.Accesses(); len(got) != 0 {
		t.Errorf("a store that never started its log recorded %+v", got)
	}
}
