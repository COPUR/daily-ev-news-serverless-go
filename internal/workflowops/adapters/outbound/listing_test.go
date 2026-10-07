package outbound_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/application"
)

// The runs listing's own cursor is adapter-internal (DKP-17): the inbound
// adapter seals it before a caller sees it. The store still accepts only a
// cursor that re-renders as a runs index sort key it would build, so a
// wiring that skipped the seal could not position a query anywhere else.
func TestTheRunsListingAcceptsOnlyACursorItWouldRender(t *testing.T) {
	p := tenanttest.Paired(t)
	store := newStore(t)
	svc := service(t, store)
	ctx := context.Background()
	for i := range 3 {
		if _, err := svc.StartRun(ctx, p.A.Context, application.StartRunCommand{IdempotencyKey: fmt.Sprintf("nightly-%d", i)}); err != nil {
			t.Fatalf("StartRun: %v", err)
		}
	}
	first, err := store.List(ctx, p.A.Scope, application.PageRequest{Limit: 1})
	if err != nil || first.NextCursor == "" {
		t.Fatalf("first page: %+v %v", first, err)
	}
	second, err := store.List(ctx, p.A.Scope, application.PageRequest{Limit: 1, Cursor: first.NextCursor})
	if err != nil || len(second.Items) != 1 || second.Items[0].RunId == first.Items[0].RunId {
		t.Fatalf("second page from the store's own cursor: %+v %v", second, err)
	}

	id := mustRunId(t, sharedRun)
	rendered, err := outbound.RunsIndexSortKey(at, id)
	if err != nil {
		t.Fatal(err)
	}
	for name, cursor := range map[string]string{
		"a bare prefix":                "STARTED#",
		"a byte past the key":          rendered.String() + "x",
		"another label":                "CREATED#2026-03-01T09:00:00.000000000Z#RUN#" + sharedRun,
		"a non-canonical time":         "STARTED#2026-03-01T09:00:00Z#RUN#" + sharedRun,
		"a run id outside the grammar": "STARTED#2026-03-01T09:00:00.000000000Z#RUN#run_x",
		"a sealed-looking token":       "AQJrMQ",
	} {
		if _, err := store.List(ctx, p.A.Scope, application.PageRequest{Limit: 1, Cursor: cursor}); !errors.Is(err, application.ErrInvalidCommand) {
			t.Errorf("%s: %v, want invalid command", name, err)
		}
	}
	if _, err := store.List(ctx, p.A.Scope, application.PageRequest{Limit: 1, Cursor: rendered.String()}); err != nil {
		t.Errorf("a rendered key was refused: %v", err)
	}
}
