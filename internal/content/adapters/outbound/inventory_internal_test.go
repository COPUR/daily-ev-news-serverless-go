package outbound

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// testFences are the fences every commit in these tests is admitted under.
var testFences = sk.Epochs{Lifecycle: 2, Authority: 5}

// newTestRepo is a store in the fixtures' primary cell.
func newTestRepo(t *testing.T) *MemoryArticleRepository {
	t.Helper()
	cell, err := keygrammar.ParseCellId(tenanttest.CellPrimary)
	if err != nil {
		t.Fatal(err)
	}
	repo, err := NewMemoryArticleRepository(cell)
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

// These tests read the repository's maps directly, which only this package
// can, so that the inventory is checked against everything that was stored
// rather than against a list the test keeps in step with the store.

// populate stores three articles in one tenant: one drafted, revised and
// submitted (META saved twice, two REV children, three outbox rows), one
// drafted only, and one normalized from a claimed message (an inbox claim).
func populate(t *testing.T, repo *MemoryArticleRepository, who tenanttest.Fixture, at time.Time) {
	t.Helper()
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	actor, err := domain.ParseActorId("editor-" + who.Name)
	must(err)
	human, err := domain.HumanProvenance(actor)
	must(err)
	locale, err := domain.ParseLocale("en")
	must(err)
	for i, raw := range []string{"art_2m9q4x7k3b8vn5htgpr61z", "art_7k3b8vn5htgpr61z2m9q4x"} {
		id, err := domain.ParseArticleId(raw)
		must(err)
		headline, err := domain.ParseHeadline("Headline")
		must(err)
		body, err := domain.ParseBody("Body")
		must(err)
		article, events, err := domain.DraftArticle(who.Scope, id, headline, body, locale, human, at)
		must(err)
		must(repo.Create(ctx, who.Scope, testFences, article, events))
		if i > 0 {
			continue
		}
		revised, err := domain.ParseBody("Body, revised")
		must(err)
		expected := article.Version()
		events, err = article.Revise(headline, revised, locale, human, expected, at.Add(time.Minute))
		must(err)
		must(repo.Save(ctx, who.Scope, testFences, article, expected, events))
		expected = article.Version()
		events, err = article.SubmitForReview(actor, expected, at.Add(2*time.Minute))
		must(err)
		must(repo.Save(ctx, who.Scope, testFences, article, expected, events))
	}
	id, err := domain.ParseArticleId("art_3k3b8vn5htgpr61z2m9q4x")
	must(err)
	origin, err := domain.NewOrigin("raw_3k3b8vn5htgpr61z2m9q4x", "src_3k3b8vn5htgpr61z2m9q4x", sk.ContentHashOf([]byte("collected")))
	must(err)
	service, err := domain.ServiceProvenance(actor)
	must(err)
	headline, err := domain.ParseHeadline("Collected")
	must(err)
	body, err := domain.ParseBody("Collected body")
	must(err)
	article, events, err := domain.DraftArticleFrom(who.Scope, id, headline, body, locale, service, origin, at)
	must(err)
	claim, err := application.NewInboxClaim(application.ConsumerRawItemNormalizer, "evt_3k3b8vn5htgpr61z2m9q4x")
	must(err)
	must(repo.CreateWithClaim(ctx, who.Scope, testFences, claim, article, events))
}

// inventoryGaps compares the stored base items with each tenant's inventory
// and describes every disagreement: an item without the attribute, an item
// missing from its owner's inventory or listed in another's, an entry that
// points at nothing, and an entry listed twice.
func inventoryGaps(t *testing.T, repo *MemoryArticleRepository, fixtures ...tenanttest.Fixture) []string {
	t.Helper()
	ctx := context.Background()
	var gaps []string
	listed := map[string]string{} // base key -> tenant whose inventory lists it
	for _, fixture := range fixtures {
		entries, err := repo.Inventory(ctx, fixture.Scope)
		if err != nil {
			t.Fatalf("%s: Inventory: %v", fixture.Name, err)
		}
		for _, e := range entries {
			key := e.PK + "|" + e.SK
			if owner, twice := listed[key]; twice {
				gaps = append(gaps, key+" is listed by "+owner+" and "+fixture.Tenant.String())
			}
			listed[key] = fixture.Tenant.String()
		}
	}
	stored := map[string]bool{}
	check := func(pk, sortKey, invPK, invSK string) {
		key := pk + "|" + sortKey
		stored[key] = true
		if invPK == "" || invSK == "" {
			gaps = append(gaps, key+" carries no inventory attribute")
		}
		owner, ok := listed[key]
		switch {
		case !ok:
			gaps = append(gaps, key+" is in no inventory")
		case !strings.HasPrefix(pk, "TENANT#"+owner+"#"):
			gaps = append(gaps, key+" is listed in the inventory of "+owner)
		}
	}
	repo.mu.RLock()
	for _, meta := range repo.metas {
		check(meta.PK, meta.SK, meta.InvPK, meta.InvSK)
	}
	for _, children := range repo.revisions {
		for _, rev := range children {
			check(rev.PK, rev.SK, rev.InvPK, rev.InvSK)
		}
	}
	for _, children := range repo.outbox {
		for _, row := range children {
			check(row.PK, row.SK, row.InvPK, row.InvSK)
		}
	}
	for _, claim := range repo.claims {
		check(claim.PK, claim.SK, claim.InvPK, claim.InvSK)
	}
	repo.mu.RUnlock()
	for key := range listed {
		if !stored[key] {
			gaps = append(gaps, key+" is listed but not stored")
		}
	}
	return gaps
}

// TestTenantIsolationEveryStoredArticleItemIsInItsOwnTenantsInventory: after
// creates and saves in two tenants with identical article ids, every META and
// REV item carries the attribute and is in its own tenant's inventory only.
func TestTenantIsolationEveryStoredArticleItemIsInItsOwnTenantsInventory(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := newTestRepo(t)
	populate(t, repo, p.A, p.Now)
	populate(t, repo, p.B, p.Now)
	if gaps := inventoryGaps(t, repo, p.A, p.B); len(gaps) != 0 {
		t.Errorf("the inventory disagrees with the table:\n%s", strings.Join(gaps, "\n"))
	}
	if n := len(repo.metas); n != 6 {
		t.Fatalf("the fixture stored %d articles, want 6", n)
	}
	if n := len(repo.claims); n != 2 {
		t.Fatalf("the fixture stored %d inbox claims, want 2", n)
	}
}

// TestTenantIsolationAnItemStrippedOfItsInventoryAttributeIsDetected proves
// the check above can fail: one item of Tenant A written without the
// attribute, whether the index still holds a stale entry or (as a sparse
// DynamoDB index would) none, is reported, for a META, REV, OUTBOX and inbox
// claim item alike.
func TestTenantIsolationAnItemStrippedOfItsInventoryAttributeIsDetected(t *testing.T) {
	for _, c := range []struct {
		name  string
		item  string
		stale bool
	}{
		{"META, dropped from the index", "META", false},
		{"META, stale index entry", "META", true},
		{"REV, dropped from the index", "REV", false},
		{"REV, stale index entry", "REV", true},
		{"OUTBOX, dropped from the index", "OUTBOX", false},
		{"OUTBOX, stale index entry", "OUTBOX", true},
		{"inbox claim, dropped from the index", "INBOX", false},
		{"inbox claim, stale index entry", "INBOX", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := tenanttest.Paired(t)
			repo := newTestRepo(t)
			populate(t, repo, p.A, p.Now)
			populate(t, repo, p.B, p.Now)

			id, err := domain.ParseArticleId("art_2m9q4x7k3b8vn5htgpr61z")
			if err != nil {
				t.Fatal(err)
			}
			pk, err := ArticlePartitionKey(p.A.Scope, id)
			if err != nil {
				t.Fatal(err)
			}
			strip := func(invPK, invSK *string) {
				if !c.stale {
					repo.unindexInventory(*invPK, *invSK)
				}
				*invPK, *invSK = "", ""
			}
			var stripped string
			repo.mu.Lock()
			switch c.item {
			case "REV":
				rev := repo.revisions[pk.String()]["REV#00000000000000000002"]
				strip(&rev.InvPK, &rev.InvSK)
				repo.revisions[pk.String()][rev.SK] = rev
				stripped = rev.PK + "|" + rev.SK
			case "OUTBOX":
				row := repo.outbox[pk.String()]["OUTBOX#V#00000000000000000002#000"]
				strip(&row.InvPK, &row.InvSK)
				repo.outbox[pk.String()][row.SK] = row
				stripped = row.PK + "|" + row.SK
			case "INBOX":
				claim, err := application.NewInboxClaim(application.ConsumerRawItemNormalizer, "evt_3k3b8vn5htgpr61z2m9q4x")
				if err != nil {
					t.Fatal(err)
				}
				claimPK, err := InboxPartitionKey(p.A.Scope, claim)
				if err != nil {
					t.Fatal(err)
				}
				rec := repo.claims[claimPK.String()]
				strip(&rec.InvPK, &rec.InvSK)
				repo.claims[rec.PK] = rec
				stripped = rec.PK + "|" + rec.SK
			default:
				meta := repo.metas[pk.String()]
				strip(&meta.InvPK, &meta.InvSK)
				repo.metas[pk.String()] = meta
				stripped = meta.PK + "|" + meta.SK
			}
			repo.mu.Unlock()
			if stripped == "|" {
				t.Fatal("the fixture did not store the item this case strips")
			}

			gaps := inventoryGaps(t, repo, p.A, p.B)
			if len(gaps) == 0 {
				t.Fatal("an item without its inventory attribute went unnoticed")
			}
			for _, gap := range gaps {
				if !strings.HasPrefix(gap, stripped+" ") {
					t.Errorf("a gap names another item than the stripped one: %s", gap)
				}
			}
		})
	}
}
