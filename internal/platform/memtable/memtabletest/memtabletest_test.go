package memtabletest_test

import (
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/memtable"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/memtable/memtabletest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// Items returns every tenant's items with their index keys, in base-key
// order, and returns copies: changing what it returns changes nothing stored.
func TestItemsReadsEveryScopeInKeyOrder(t *testing.T) {
	p := tenanttest.Paired(t)
	tbl, err := memtable.New(memtable.IndexSpec{Name: "list", Projection: []string{"id"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []tenanttest.Fixture{p.B, p.A} {
		base := f.Scope.String() + "#THING#t_1"
		put := memtable.Put{Item: memtable.Item{
			PK: base, SK: "META",
			Indexes: map[string]memtable.IndexKey{"list": {PK: f.Scope.String() + "#LIST#0", SK: "THING#t_1"}},
			Record:  map[string]string{"id": "t_1"},
		}}
		if err := tbl.Transact(f.Scope, []memtable.Put{put}, nil); err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
	}

	items := memtabletest.Items(t, tbl)
	if len(items) != 2 {
		t.Fatalf("got %d items; want both tenants' one", len(items))
	}
	if items[0].PK >= items[1].PK {
		t.Fatalf("items are not in base-key order: %s, %s", items[0].PK, items[1].PK)
	}
	for _, it := range items {
		if it.Indexes["list"].PK == "" || string(it.Record) != `{"id":"t_1"}` {
			t.Fatalf("an item came back without its index key or record: %+v", it)
		}
	}

	items[0].Record[0] = 'X'
	again := memtabletest.Items(t, tbl)
	if again[0].Record[0] != '{' {
		t.Fatal("changing an audited record changed the stored one")
	}
}
