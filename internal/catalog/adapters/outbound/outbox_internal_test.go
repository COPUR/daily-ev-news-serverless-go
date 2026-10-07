package outbound

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The attribute_not_exists condition on an outbox row is what refuses a
// second commit of one aggregate version, independently of META: here the
// row a Save would write already exists while META still says the version is
// free, as it would after a writer that committed the row and then lost its
// META update to a restore. The Save is refused and nothing moves.
func TestAnExistingOutboxRowRefusesTheCommitThatWouldRewriteIt(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newTestStore(t)
	ctx := context.Background()
	fences := p.A.Context.Epochs()
	id, err := domain.ParseImportId("imp_2m9q4x7k3b8vn5htgpr61z")
	if err != nil {
		t.Fatal(err)
	}
	vendor, _ := domain.ParseReference("Acme Charging")
	source := sk.ContentHashOf([]byte("a file"))
	now := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	imp, evts, err := domain.RequestImport(p.A.Scope, id, source, vendor, 1, "operator-7", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Imports().Create(ctx, p.A.Scope, fences, imp, evts); err != nil {
		t.Fatal(err)
	}
	expected := imp.Version()
	failed, err := imp.FailChunk(1, "unreadable", now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := ToImportOutboxItems(p.A.Scope, store.cell, fences, imp, expected, failed)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %v, %v", rows, err)
	}
	store.mu.Lock()
	store.table.put(rows[0])
	store.mu.Unlock()
	before := store.Rows()
	meta, _ := store.table.get(rows[0].PK, "META")

	if err := store.Imports().Save(ctx, p.A.Scope, fences, imp, expected, failed); !errors.Is(err, application.ErrVersionConflict) {
		t.Fatalf("a commit over an existing outbox row = %v, want ErrVersionConflict", err)
	}
	if after := store.Rows(); strings.Join(after, ";") != strings.Join(before, ";") {
		t.Errorf("a refused commit changed the rows")
	}
	if now, _ := store.table.get(rows[0].PK, "META"); now.Import.Version != meta.Import.Version {
		t.Error("a refused commit moved META")
	}
}

// The pending index projects only what a relay routes by, and only for a row
// that still carries the pending pair.
func TestThePendingIndexProjectsOnlyPendingRows(t *testing.T) {
	if _, ok := ProjectPendingIndex(Item{}); ok {
		t.Error("an item with no outbox body projected a pending entry")
	}
	local := Item{Keys: Keys{PK: "p", SK: "s"}, Outbox: &OutboxRecord{}}
	if _, ok := ProjectPendingIndex(local); ok || local.Pending() {
		t.Error("a row without the pending pair projected a pending entry")
	}
}
