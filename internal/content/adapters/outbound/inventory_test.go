package outbound_test

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The clause 9 inventory attribute on every article base item (ADR-0003
// clause 11.7; data key design slice DKP-09, the record half of DKB-08).

const secondArticleRaw = "art_7k3b8vn5htgpr61z2m9q4x"

// articleKeys is the base keys of one article's META, its first n revision
// children and the outbox rows of its first v versions (one event each),
// rendered from the scope, never spelled.
func articleKeys(t *testing.T, scope sk.DataScope, raw string, revisions, versions uint64) []string {
	t.Helper()
	pk, err := outbound.ArticlePartitionKey(scope, mustArticleId(t, raw))
	if err != nil {
		t.Fatal(err)
	}
	out := []string{pk.String() + "|" + outbound.MetaSortKey().String()}
	for n := uint64(1); n <= revisions; n++ {
		number, err := domain.ParseRevisionNumber(n)
		if err != nil {
			t.Fatal(err)
		}
		sortKey, err := outbound.RevisionSortKey(number)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, pk.String()+"|"+sortKey.String())
	}
	for v := uint64(1); v <= versions; v++ {
		sortKey, err := outbound.OutboxSortKey(domain.Version(v), 0)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, pk.String()+"|"+sortKey.String())
	}
	return out
}

// TestTenantIsolationInventoryEnumeratesOnlyTheTenantsOwnArticleItems gives
// Tenant A and Tenant B an article under the identical id, with identical
// revision numbers, and gives Tenant A a second one. Enumerating each
// tenant's inventory returns exactly its own META, REV and OUTBOX items and
// nothing of the other's (the outbox rows gained the attribute in DKP-10),
// and the platform and unset scopes have no inventory at all.
func TestTenantIsolationInventoryEnumeratesOnlyTheTenantsOwnArticleItems(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := newRepo(t)
	ctx := context.Background()

	draftAndRevise(t, repo, p.A, p.Now)
	draftAndRevise(t, repo, p.B, p.Now)
	second, events, err := domain.DraftArticle(p.A.Scope, mustArticleId(t, secondArticleRaw),
		mustHeadline(t, "Another headline"), mustBody(t, "Another body"),
		mustLocale(t, "en"), mustHumanProvenance(t, "editor-A"), p.Now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(ctx, p.A.Scope, testFences, second, events); err != nil {
		t.Fatal(err)
	}

	want := map[string][]string{
		p.A.Name: append(articleKeys(t, p.A.Scope, articleARaw, 2, 2), articleKeys(t, p.A.Scope, secondArticleRaw, 1, 1)...),
		p.B.Name: articleKeys(t, p.B.Scope, articleARaw, 2, 2),
	}
	listedAnywhere := map[string]bool{}
	for _, fixture := range []tenanttest.Fixture{p.A, p.B} {
		entries, err := repo.Inventory(ctx, fixture.Scope)
		if err != nil {
			t.Fatalf("%s: Inventory: %v", fixture.Name, err)
		}
		own := "TENANT#" + fixture.Tenant.String() + "#"
		got := make([]string, 0, len(entries))
		for _, e := range entries {
			got = append(got, e.PK+"|"+e.SK)
			listedAnywhere[e.PK+"|"+e.SK] = true
			if e.InventoryPK != own+"INVENTORY#000" {
				t.Errorf("%s: an entry is filed under %q", fixture.Name, e.InventoryPK)
			}
			if !strings.HasPrefix(e.PK, own) || !strings.HasSuffix(e.InventorySK, "#"+e.PK+"#"+e.SK) {
				t.Errorf("%s: the inventory lists %+v", fixture.Name, e)
			}
			for _, other := range []tenanttest.Fixture{p.A, p.B} {
				if other.Name != fixture.Name && strings.Contains(e.InventoryPK+e.InventorySK+e.PK, other.Tenant.String()) {
					t.Errorf("%s: the inventory names %s: %+v", fixture.Name, other.Name, e)
				}
			}
		}
		expected := append([]string(nil), want[fixture.Name]...)
		sort.Strings(got)
		sort.Strings(expected)
		if strings.Join(got, ",") != strings.Join(expected, ",") {
			t.Errorf("%s: the inventory lists\n%v\nwant\n%v", fixture.Name, got, expected)
		}
	}

	// Every stored row is listed, the outbox rows included.
	outbox := 0
	for _, row := range repo.Rows() {
		key := strings.Replace(row, " | ", "|", 1)
		if strings.Contains(row, " | OUTBOX#") {
			outbox++
		}
		if !listedAnywhere[key] {
			t.Errorf("stored row %s is in no inventory", row)
		}
	}
	if outbox == 0 {
		t.Error("the fixture wrote no outbox row, so their inventory was not tested")
	}

	for name, scope := range map[string]sk.DataScope{"platform": p.Platform.Scope, "unset": {}} {
		if got, err := repo.Inventory(ctx, scope); !errors.Is(err, outbound.ErrUnscoped) || got != nil {
			t.Errorf("the %s scope read an inventory: %v, %v", name, got, err)
		}
		if keys, err := outbound.InventoryPartitionKeys(scope); err == nil || keys != nil {
			t.Errorf("the %s scope rendered inventory partitions: %v", name, keys)
		}
	}
}

// The inventory pair names its own tenant, its bucket and the base key, and
// the same article id in two tenants renders two disjoint pairs.
func TestTenantIsolationInventoryAttributesAreTenantLeadingAndDisjoint(t *testing.T) {
	p := tenanttest.Paired(t)
	seen := map[string]string{}
	for _, fixture := range []tenanttest.Fixture{p.A, p.B} {
		items, err := outbound.ToArticleItems(fixture.Scope, buildArticle(t, fixture.Scope))
		if err != nil {
			t.Fatalf("%s: ToArticleItems: %v", fixture.Name, err)
		}
		pairs := [][4]string{{items.Meta.PK, items.Meta.SK, items.Meta.InvPK, items.Meta.InvSK}}
		for _, rev := range items.Revisions {
			pairs = append(pairs, [4]string{rev.PK, rev.SK, rev.InvPK, rev.InvSK})
		}
		partitions, err := outbound.InventoryPartitionKeys(fixture.Scope)
		if err != nil || len(partitions) != keygrammar.BucketCountV1 {
			t.Fatalf("%s: InventoryPartitionKeys: %v, %v", fixture.Name, partitions, err)
		}
		for _, pair := range pairs {
			if pair[2] != partitions[0].String() {
				t.Errorf("%s: %s|%s is filed under %q, want %q", fixture.Name, pair[0], pair[1], pair[2], partitions[0])
			}
			if want := "ARTICLE#" + articleARaw + "#" + pair[0] + "#" + pair[1]; pair[3] != want {
				t.Errorf("%s: inventory sort key %q, want %q", fixture.Name, pair[3], want)
			}
			if owner, taken := seen[pair[2]+"|"+pair[3]]; taken {
				t.Errorf("%s and %s share the inventory entry %s|%s", owner, fixture.Name, pair[2], pair[3])
			}
			seen[pair[2]+"|"+pair[3]] = fixture.Name
		}
	}
}
