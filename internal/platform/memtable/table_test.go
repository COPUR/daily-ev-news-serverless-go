package memtable_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/memtable"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

type article struct {
	Id      string `json:"id"`
	State   string `json:"state"`
	Version uint64 `json:"version"`
	Body    string `json:"body,omitempty"`
}

const stateIndex = "gsi1"

func newTable(t *testing.T) *memtable.Table {
	t.Helper()
	tbl, err := memtable.New(
		memtable.IndexSpec{Name: stateIndex, Projection: []string{"id", "state"}},
		memtable.IndexSpec{Name: "cell", Projection: []string{"id"}, WorkerOnly: true},
	)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return tbl
}

// pk renders a test key the way keygrammar would, from the scope's own
// rendering, so the fixture cannot drift from the scope under test.
func pk(scope sk.DataScope, rest string) string { return scope.String() + "#" + rest }

func put(scope sk.DataScope, id string, version uint64) memtable.Put {
	return memtable.Put{Item: memtable.Item{
		PK: pk(scope, "ARTICLE#"+id), SK: "META",
		Indexes: map[string]memtable.IndexKey{stateIndex: {PK: pk(scope, "STATE#DRAFT"), SK: "T#" + id}},
		Record:  article{Id: id, State: "DRAFT", Version: version, Body: "body of " + id},
	}}
}

func TestNewRefusesABadIndexDeclaration(t *testing.T) {
	for name, specs := range map[string][]memtable.IndexSpec{
		"unnamed":   {{Name: ""}},
		"duplicate": {{Name: "a"}, {Name: "a"}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := memtable.New(specs...); !errors.Is(err, memtable.ErrIndexUnknown) {
				t.Fatalf("New = %v; want %v", err, memtable.ErrIndexUnknown)
			}
		})
	}
}

func TestPutGetAndConditions(t *testing.T) {
	p := tenanttest.Paired(t)
	tbl := newTable(t)
	a := p.A.Scope

	first := put(a, "art_1", 1)
	first.Condition.IfAbsent = true
	if err := tbl.Transact(a, []memtable.Put{first}, nil); err != nil {
		t.Fatalf("create: %v", err)
	}

	t.Run("a second create at the same key is refused", func(t *testing.T) {
		if err := tbl.Transact(a, []memtable.Put{first}, nil); !errors.Is(err, memtable.ErrConditionFailed) {
			t.Fatalf("got %v; want %v", err, memtable.ErrConditionFailed)
		}
	})

	t.Run("an update at the expected version lands", func(t *testing.T) {
		next := put(a, "art_1", 2)
		next.Condition = memtable.Condition{VersionAttr: "version", Version: 1}
		if err := tbl.Transact(a, []memtable.Put{next}, nil); err != nil {
			t.Fatalf("update: %v", err)
		}
		var got article
		ok, err := tbl.GetInto(a, pk(a, "ARTICLE#art_1"), "META", &got)
		if err != nil || !ok || got.Version != 2 {
			t.Fatalf("GetInto = %+v, %v, %v; want version 2", got, ok, err)
		}
	})

	for name, c := range map[string]memtable.Condition{
		"stale version":            {VersionAttr: "version", Version: 1},
		"version on an absent key": {VersionAttr: "version", Version: 2},
		"present on an absent key": {IfPresent: true},
		"version attribute absent": {VersionAttr: "revision", Version: 2},
	} {
		t.Run(name+" is refused", func(t *testing.T) {
			w := put(a, "art_1", 3)
			if strings.Contains(name, "absent key") {
				w = put(a, "art_missing", 3)
			}
			w.Condition = c
			if err := tbl.Transact(a, []memtable.Put{w}, nil); !errors.Is(err, memtable.ErrConditionFailed) {
				t.Fatalf("got %v; want %v", err, memtable.ErrConditionFailed)
			}
		})
	}

	t.Run("a missing item reads as absent, not as an error", func(t *testing.T) {
		got, ok, err := tbl.Get(a, pk(a, "ARTICLE#nope"), "META")
		if err != nil || ok || got.Record != nil {
			t.Fatalf("Get = %+v, %v, %v; want absent", got, ok, err)
		}
		var dst article
		if ok, err := tbl.GetInto(a, pk(a, "ARTICLE#nope"), "META", &dst); err != nil || ok {
			t.Fatalf("GetInto = %v, %v; want absent", ok, err)
		}
	})

	t.Run("a delete under a condition removes the item and its index entry", func(t *testing.T) {
		del := memtable.Delete{PK: pk(a, "ARTICLE#art_1"), SK: "META", Condition: memtable.Condition{VersionAttr: "version", Version: 2}}
		if err := tbl.Transact(a, nil, []memtable.Delete{del}); err != nil {
			t.Fatalf("delete: %v", err)
		}
		if _, ok, _ := tbl.Get(a, del.PK, del.SK); ok {
			t.Fatal("the item survived its delete")
		}
		page, err := tbl.Query(a, memtable.Query{Index: stateIndex, PK: pk(a, "STATE#DRAFT"), Limit: 10})
		if err != nil || len(page.Items) != 0 {
			t.Fatalf("the index still holds %d items (%v)", len(page.Items), err)
		}
	})
}

func TestGetIntoRefusesAnUndecodableDestination(t *testing.T) {
	p := tenanttest.Paired(t)
	tbl := newTable(t)
	if err := tbl.Transact(p.A.Scope, []memtable.Put{put(p.A.Scope, "art_1", 1)}, nil); err != nil {
		t.Fatal(err)
	}
	var wrong []int
	if _, err := tbl.GetInto(p.A.Scope, pk(p.A.Scope, "ARTICLE#art_1"), "META", &wrong); !errors.Is(err, memtable.ErrRecordInvalid) {
		t.Fatalf("got %v; want %v", err, memtable.ErrRecordInvalid)
	}
}

// TestTransactionsAreAtomic: one failing condition writes nothing, including
// the actions before it.
func TestTransactionsAreAtomic(t *testing.T) {
	p := tenanttest.Paired(t)
	tbl := newTable(t)
	a := p.A.Scope
	if err := tbl.Transact(a, []memtable.Put{put(a, "art_1", 1)}, nil); err != nil {
		t.Fatal(err)
	}
	fresh := put(a, "art_2", 1)
	clash := put(a, "art_1", 1)
	clash.Condition.IfAbsent = true
	if err := tbl.Transact(a, []memtable.Put{fresh, clash}, nil); !errors.Is(err, memtable.ErrConditionFailed) {
		t.Fatalf("got %v; want %v", err, memtable.ErrConditionFailed)
	}
	if _, ok, _ := tbl.Get(a, pk(a, "ARTICLE#art_2"), "META"); ok {
		t.Fatal("a failed transaction wrote its first action")
	}
}

func TestBudgetsAreEnforced(t *testing.T) {
	p := tenanttest.Paired(t)
	a := p.A.Scope

	t.Run("an item over 256 KiB is refused", func(t *testing.T) {
		tbl := newTable(t)
		big := put(a, "art_big", 1)
		big.Item.Record = article{Id: "art_big", Body: strings.Repeat("x", memtable.MaxItemBytes)}
		err := tbl.Transact(a, []memtable.Put{big}, nil)
		if !errors.Is(err, memtable.ErrItemTooLarge) {
			t.Fatalf("got %v; want %v", err, memtable.ErrItemTooLarge)
		}
	})

	t.Run("an item just under the budget is accepted", func(t *testing.T) {
		tbl := newTable(t)
		fits := put(a, "art_fit", 1)
		fits.Item.Record = article{Id: "art_fit", Body: strings.Repeat("x", memtable.MaxItemBytes-1024)}
		if err := tbl.Transact(a, []memtable.Put{fits}, nil); err != nil {
			t.Fatalf("got %v; want the item written", err)
		}
	})

	t.Run("more than 50 actions are refused", func(t *testing.T) {
		tbl := newTable(t)
		var puts []memtable.Put
		for i := range memtable.MaxTransactActions + 1 {
			puts = append(puts, put(a, fmt.Sprintf("art_%d", i), 1))
		}
		if err := tbl.Transact(a, puts, nil); !errors.Is(err, memtable.ErrTransactionLarge) {
			t.Fatalf("got %v; want %v", err, memtable.ErrTransactionLarge)
		}
		if err := tbl.Transact(a, puts[:memtable.MaxTransactActions], nil); err != nil {
			t.Fatalf("exactly %d actions: %v", memtable.MaxTransactActions, err)
		}
	})

	t.Run("an empty transaction is refused", func(t *testing.T) {
		if err := newTable(t).Transact(a, nil, nil); !errors.Is(err, memtable.ErrTransactionLarge) {
			t.Fatalf("got %v; want %v", err, memtable.ErrTransactionLarge)
		}
	})

	t.Run("more than 2 MiB in one transaction is refused", func(t *testing.T) {
		tbl := newTable(t)
		var puts []memtable.Put
		for i := range 9 {
			w := put(a, fmt.Sprintf("art_%d", i), 1)
			w.Item.Record = article{Id: "x", Body: strings.Repeat("x", 250*1024)}
			puts = append(puts, w)
		}
		if err := tbl.Transact(a, puts, nil); !errors.Is(err, memtable.ErrTransactionLarge) {
			t.Fatalf("got %v; want %v", err, memtable.ErrTransactionLarge)
		}
	})

	t.Run("two actions on one key are refused", func(t *testing.T) {
		tbl := newTable(t)
		w := put(a, "art_1", 1)
		d := memtable.Delete{PK: w.Item.PK, SK: w.Item.SK}
		if err := tbl.Transact(a, []memtable.Put{w}, []memtable.Delete{d}); !errors.Is(err, memtable.ErrTransactionLarge) {
			t.Fatalf("got %v; want %v", err, memtable.ErrTransactionLarge)
		}
	})
}

func TestItemsAndKeysAreValidated(t *testing.T) {
	p := tenanttest.Paired(t)
	a := p.A.Scope
	tbl := newTable(t)
	valid := put(a, "art_1", 1)

	for name, tc := range map[string]struct {
		mutate func(*memtable.Put)
		want   error
	}{
		"empty sort key":       {func(w *memtable.Put) { w.Item.SK = "" }, memtable.ErrKeyInvalid},
		"NUL in partition key": {func(w *memtable.Put) { w.Item.PK += "\x00" }, memtable.ErrKeyInvalid},
		"oversized sort key":   {func(w *memtable.Put) { w.Item.SK = strings.Repeat("s", 1025) }, memtable.ErrKeyInvalid},
		"undeclared index": {func(w *memtable.Put) {
			w.Item.Indexes = map[string]memtable.IndexKey{"nope": {PK: pk(a, "X"), SK: "Y"}}
		}, memtable.ErrIndexUnknown},
		"half an index key":      {func(w *memtable.Put) { w.Item.Indexes = map[string]memtable.IndexKey{stateIndex: {PK: pk(a, "X")}} }, memtable.ErrKeyInvalid},
		"record is not object":   {func(w *memtable.Put) { w.Item.Record = []string{"a"} }, memtable.ErrRecordInvalid},
		"record does not encode": {func(w *memtable.Put) { w.Item.Record = make(chan int) }, memtable.ErrRecordInvalid},
	} {
		t.Run(name, func(t *testing.T) {
			w := valid
			w.Item.Indexes = map[string]memtable.IndexKey{stateIndex: valid.Item.Indexes[stateIndex]}
			tc.mutate(&w)
			if err := tbl.Transact(a, []memtable.Put{w}, nil); !errors.Is(err, tc.want) {
				t.Fatalf("got %v; want %v", err, tc.want)
			}
		})
	}

	t.Run("a delete with an invalid key is refused", func(t *testing.T) {
		if err := tbl.Transact(a, nil, []memtable.Delete{{PK: pk(a, "X"), SK: ""}}); !errors.Is(err, memtable.ErrKeyInvalid) {
			t.Fatalf("got %v; want %v", err, memtable.ErrKeyInvalid)
		}
	})

	t.Run("an empty index key leaves the item out of the index", func(t *testing.T) {
		w := put(a, "art_sparse", 1)
		w.Item.Indexes = map[string]memtable.IndexKey{stateIndex: {}}
		if err := tbl.Transact(a, []memtable.Put{w}, nil); err != nil {
			t.Fatal(err)
		}
		page, err := tbl.Query(a, memtable.Query{Index: stateIndex, PK: pk(a, "STATE#DRAFT"), Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range page.Items {
			if strings.Contains(it.PK, "art_sparse") {
				t.Fatal("a sparse item appeared in the index")
			}
		}
	})
}

func TestQueryOrdersFiltersAndPages(t *testing.T) {
	p := tenanttest.Paired(t)
	a := p.A.Scope
	tbl := newTable(t)
	part := pk(a, "ARTICLE#art_1")
	var puts []memtable.Put
	for _, s := range []string{"REV#003", "META", "REV#001", "REV#002", "OUTBOX#V#001"} {
		puts = append(puts, memtable.Put{Item: memtable.Item{PK: part, SK: s, Record: map[string]string{"sk": s}}})
	}
	if err := tbl.Transact(a, puts, nil); err != nil {
		t.Fatal(err)
	}

	sks := func(page memtable.Page) []string {
		out := make([]string, 0, len(page.Items))
		for _, it := range page.Items {
			out = append(out, it.SK)
		}
		return out
	}

	t.Run("begins_with keeps one child kind in order", func(t *testing.T) {
		page, err := tbl.Query(a, memtable.Query{PK: part, SKPrefix: "REV#", Limit: 10})
		if got := strings.Join(sks(page), ","); err != nil || got != "REV#001,REV#002,REV#003" || page.Next != "" {
			t.Fatalf("got %s next=%q (%v)", got, page.Next, err)
		}
		for _, it := range page.Items {
			if it.Index != (memtable.IndexKey{}) {
				t.Fatalf("a base-table read carries index key %+v", it.Index)
			}
		}
	})

	t.Run("between is inclusive", func(t *testing.T) {
		page, err := tbl.Query(a, memtable.Query{PK: part, SKFrom: "REV#002", SKTo: "REV#003", Limit: 10})
		if got := strings.Join(sks(page), ","); err != nil || got != "REV#002,REV#003" {
			t.Fatalf("got %s (%v)", got, err)
		}
	})

	t.Run("pages continue exactly where they stopped", func(t *testing.T) {
		var all []string
		q := memtable.Query{PK: part, Limit: 2}
		for pages := 0; ; pages++ {
			if pages > 5 {
				t.Fatal("paging did not terminate")
			}
			page, err := tbl.Query(a, q)
			if err != nil {
				t.Fatal(err)
			}
			all = append(all, sks(page)...)
			if page.Next == "" {
				break
			}
			q.After = page.Next
		}
		if got := strings.Join(all, ","); got != "META,OUTBOX#V#001,REV#001,REV#002,REV#003" {
			t.Fatalf("paged read returned %s", got)
		}
	})

	for name, q := range map[string]memtable.Query{
		"zero limit":      {PK: part, Limit: 0},
		"limit above 100": {PK: part, Limit: memtable.MaxPageSize + 1},
	} {
		t.Run(name+" is refused", func(t *testing.T) {
			if _, err := tbl.Query(a, q); !errors.Is(err, memtable.ErrPageInvalid) {
				t.Fatalf("got %v; want %v", err, memtable.ErrPageInvalid)
			}
		})
	}
	t.Run("an undeclared index is refused", func(t *testing.T) {
		if _, err := tbl.Query(a, memtable.Query{Index: "nope", PK: part, Limit: 1}); !errors.Is(err, memtable.ErrIndexUnknown) {
			t.Fatalf("got %v; want %v", err, memtable.ErrIndexUnknown)
		}
	})
}

func TestIndexesProjectAndPageWithTies(t *testing.T) {
	p := tenanttest.Paired(t)
	a := p.A.Scope
	tbl := newTable(t)
	var puts []memtable.Put
	for i := range 5 {
		w := put(a, fmt.Sprintf("art_%d", i), 1)
		// Every item shares one index sort key, so only the base keys order them.
		w.Item.Indexes[stateIndex] = memtable.IndexKey{PK: pk(a, "STATE#DRAFT"), SK: "SAME"}
		puts = append(puts, w)
	}
	if err := tbl.Transact(a, puts, nil); err != nil {
		t.Fatal(err)
	}

	seen := map[string]bool{}
	q := memtable.Query{Index: stateIndex, PK: pk(a, "STATE#DRAFT"), Limit: 2}
	for {
		page, err := tbl.Query(a, q)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range page.Items {
			if seen[it.PK] {
				t.Fatalf("%s returned twice across pages", it.PK)
			}
			seen[it.PK] = true
			var fields map[string]any
			if err := json.Unmarshal(it.Record, &fields); err != nil {
				t.Fatal(err)
			}
			if _, has := fields["body"]; has || fields["id"] == nil || fields["state"] == nil {
				t.Fatalf("the index returned %v; want exactly its projection", fields)
			}
			if want := (memtable.IndexKey{PK: pk(a, "STATE#DRAFT"), SK: "SAME"}); it.Index != want {
				t.Fatalf("an index item carries index key %+v; want %+v", it.Index, want)
			}
		}
		if page.Next == "" {
			break
		}
		q.After = page.Next
	}
	if len(seen) != 5 {
		t.Fatalf("paging over tied index keys returned %d of 5 items", len(seen))
	}
}

func TestWorkerOnlyIndex(t *testing.T) {
	p := tenanttest.Paired(t)
	tbl := newTable(t)
	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		w := put(f.Scope, "art_1", 1)
		w.Item.Indexes["cell"] = memtable.IndexKey{PK: "CELL#cell-01#OUTBOX#2026-09-24#00", SK: f.Tenant.String() + "#art_1"}
		if err := tbl.Transact(f.Scope, []memtable.Put{w}, nil); err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
	}

	t.Run("a worker sees every tenant's entry, projected", func(t *testing.T) {
		page, err := tbl.QueryWorkerIndex(memtable.Query{Index: "cell", PK: "CELL#cell-01#OUTBOX#2026-09-24#00", Limit: 10})
		if err != nil || len(page.Items) != 2 {
			t.Fatalf("got %d items (%v); want both tenants' entries", len(page.Items), err)
		}
		if strings.Contains(string(page.Items[0].Record), "body") {
			t.Fatal("the worker index returned attributes outside its projection")
		}
	})

	t.Run("a scoped query cannot read a worker-only index", func(t *testing.T) {
		if _, err := tbl.Query(p.A.Scope, memtable.Query{Index: "cell", PK: "CELL#cell-01#OUTBOX#2026-09-24#00", Limit: 1}); !errors.Is(err, memtable.ErrIndexUnknown) {
			t.Fatalf("got %v; want %v", err, memtable.ErrIndexUnknown)
		}
	})

	t.Run("QueryWorkerIndex refuses a scoped index", func(t *testing.T) {
		if _, err := tbl.QueryWorkerIndex(memtable.Query{Index: stateIndex, PK: pk(p.A.Scope, "STATE#DRAFT"), Limit: 1}); !errors.Is(err, memtable.ErrIndexUnknown) {
			t.Fatalf("got %v; want %v", err, memtable.ErrIndexUnknown)
		}
	})

	t.Run("a query needs a partition key", func(t *testing.T) {
		if _, err := tbl.QueryWorkerIndex(memtable.Query{Index: "cell", Limit: 1}); !errors.Is(err, memtable.ErrKeyInvalid) {
			t.Fatalf("got %v; want %v", err, memtable.ErrKeyInvalid)
		}
	})
}

func TestConcurrentVersionedWritesLetExactlyOneWin(t *testing.T) {
	p := tenanttest.Paired(t)
	a := p.A.Scope
	tbl := newTable(t)
	if err := tbl.Transact(a, []memtable.Put{put(a, "art_1", 1)}, nil); err != nil {
		t.Fatal(err)
	}
	const writers = 16
	var wg sync.WaitGroup
	wins := make(chan int, writers)
	for i := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := put(a, "art_1", 2)
			w.Condition = memtable.Condition{VersionAttr: "version", Version: 1}
			if tbl.Transact(a, []memtable.Put{w}, nil) == nil {
				wins <- i
			}
		}()
	}
	wg.Wait()
	close(wins)
	if n := len(wins); n != 1 {
		t.Fatalf("%d writers won the same expected version; want exactly 1", n)
	}
}

// TestTenantIsolationMemtable proves isolation by scope alone: the paired
// tenants use identical aggregate identifiers, so only the scope separates
// their items, and no operation crosses it even with an exact foreign key.
func TestTenantIsolationMemtable(t *testing.T) {
	p := tenanttest.Paired(t)
	tbl := newTable(t)
	shared := tenanttest.SharedAggregateId
	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		if err := tbl.Transact(f.Scope, []memtable.Put{put(f.Scope, shared, 1)}, nil); err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
	}
	keyA := pk(p.A.Scope, "ARTICLE#"+shared)

	t.Run("each tenant reads only its own item", func(t *testing.T) {
		for _, f := range []tenanttest.Fixture{p.A, p.B} {
			var got article
			ok, err := tbl.GetInto(f.Scope, pk(f.Scope, "ARTICLE#"+shared), "META", &got)
			if err != nil || !ok || got.Id != shared {
				t.Fatalf("%s: %+v %v %v", f.Name, got, ok, err)
			}
		}
	})

	t.Run("Tenant B cannot read Tenant A's item by its exact key", func(t *testing.T) {
		got, ok, err := tbl.Get(p.B.Scope, keyA, "META")
		if !errors.Is(err, sk.ErrScopeMismatch) || ok || got.Record != nil {
			t.Fatalf("Get = %+v, %v, %v; want %v", got, ok, err, sk.ErrScopeMismatch)
		}
	})

	t.Run("the platform scope cannot read a tenant item", func(t *testing.T) {
		if _, _, err := tbl.Get(p.Platform.Scope, keyA, "META"); !errors.Is(err, sk.ErrScopeMismatch) {
			t.Fatalf("got %v; want %v", err, sk.ErrScopeMismatch)
		}
	})

	t.Run("an unset scope is refused everywhere", func(t *testing.T) {
		var unset sk.DataScope
		if _, _, err := tbl.Get(unset, keyA, "META"); !errors.Is(err, sk.ErrScopeMissing) {
			t.Errorf("Get: %v", err)
		}
		if _, err := tbl.Query(unset, memtable.Query{PK: keyA, Limit: 1}); !errors.Is(err, sk.ErrScopeMissing) {
			t.Errorf("Query: %v", err)
		}
		if err := tbl.Transact(unset, []memtable.Put{put(p.A.Scope, "x", 1)}, nil); !errors.Is(err, sk.ErrScopeMissing) {
			t.Errorf("Transact: %v", err)
		}
	})

	t.Run("Tenant B cannot query Tenant A's partition or index", func(t *testing.T) {
		for name, q := range map[string]memtable.Query{
			"base":  {PK: keyA, Limit: 10},
			"index": {Index: stateIndex, PK: pk(p.A.Scope, "STATE#DRAFT"), Limit: 10},
		} {
			if _, err := tbl.Query(p.B.Scope, q); !errors.Is(err, sk.ErrScopeMismatch) {
				t.Errorf("%s: got %v; want %v", name, err, sk.ErrScopeMismatch)
			}
		}
	})

	t.Run("a transaction cannot span two scopes", func(t *testing.T) {
		mixed := []memtable.Put{put(p.A.Scope, "art_new", 1), put(p.B.Scope, "art_new", 1)}
		if err := tbl.Transact(p.A.Scope, mixed, nil); !errors.Is(err, sk.ErrScopeMismatch) {
			t.Fatalf("got %v; want %v", err, sk.ErrScopeMismatch)
		}
		if _, ok, _ := tbl.Get(p.A.Scope, pk(p.A.Scope, "ARTICLE#art_new"), "META"); ok {
			t.Fatal("the refused mixed-scope transaction wrote Tenant A's half")
		}
	})

	t.Run("a scoped index key must lead with the writer's scope", func(t *testing.T) {
		w := put(p.A.Scope, "art_x", 1)
		w.Item.Indexes[stateIndex] = memtable.IndexKey{PK: pk(p.B.Scope, "STATE#DRAFT"), SK: "T"}
		if err := tbl.Transact(p.A.Scope, []memtable.Put{w}, nil); !errors.Is(err, sk.ErrScopeMismatch) {
			t.Fatalf("got %v; want %v", err, sk.ErrScopeMismatch)
		}
	})

	t.Run("Tenant B cannot delete Tenant A's item", func(t *testing.T) {
		if err := tbl.Transact(p.B.Scope, nil, []memtable.Delete{{PK: keyA, SK: "META"}}); !errors.Is(err, sk.ErrScopeMismatch) {
			t.Fatalf("got %v; want %v", err, sk.ErrScopeMismatch)
		}
		if _, ok, _ := tbl.Get(p.A.Scope, keyA, "META"); !ok {
			t.Fatal("Tenant A's item is gone")
		}
	})

	t.Run("platform facts live under the platform scope only", func(t *testing.T) {
		plat := memtable.Put{Item: memtable.Item{PK: pk(p.Platform.Scope, "SOURCE#src_1"), SK: "META", Record: map[string]string{"id": "src_1"}}}
		if err := tbl.Transact(p.Platform.Scope, []memtable.Put{plat}, nil); err != nil {
			t.Fatalf("platform write: %v", err)
		}
		if err := tbl.Transact(p.A.Scope, []memtable.Put{plat}, nil); !errors.Is(err, sk.ErrScopeMismatch) {
			t.Fatalf("a tenant wrote a platform fact: %v", err)
		}
		if _, _, err := tbl.Get(p.A.Scope, plat.Item.PK, "META"); !errors.Is(err, sk.ErrScopeMismatch) {
			t.Fatalf("a tenant read a platform fact: %v", err)
		}
	})
}
