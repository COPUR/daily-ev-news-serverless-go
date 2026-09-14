package application

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	tt "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// A wrapped refusal keeps the cause reachable through errors.Is and errors.As,
// and keeps it out of Detail — which is the field a response renders. An
// operator can still find out why from the log; a caller learns only that it
// was refused.
func TestWrappedErrorKeepsTheCauseOutOfTheResponseDetail(t *testing.T) {
	t.Parallel()
	cause := errors.New("dial tcp 10.0.0.7:8000: connection refused")
	err := wrapError(CodeRefused, cause, "the catalogue could not be read")

	if strings.Contains(err.Detail, "10.0.0.7") {
		t.Fatalf("the detail a caller sees must not carry the cause: %q", err.Detail)
	}
	if !errors.Is(err, cause) {
		t.Fatal("the cause stays reachable through errors.Is")
	}
	if !errors.Is(err, ErrRefused) {
		t.Fatal("the code still matches")
	}
	if got := err.Error(); !strings.Contains(got, "connection refused") {
		t.Fatalf("the full error, which is what a log records, does carry it: %q", got)
	}
	if errors.Unwrap(err) != cause {
		t.Fatal("Unwrap returns the cause")
	}
	plain := newError(CodeNotFound, "no such product")
	if errors.Unwrap(plain) != nil {
		t.Fatal("an unwrapped refusal has no cause")
	}
	if got := plain.Error(); got != "catalog_not_found: no such product" {
		t.Fatalf("message: %q", got)
	}
}

// Every port failure surfaces as a refusal rather than as a panic or a partial
// write, and none of them is reported as success.
func TestPortFailuresAreRefusals(t *testing.T) {
	t.Parallel()
	pair := tt.Paired(t)
	ctx := context.Background()
	id, err := domain.ParseProductId("prd_2m9q4x7k3b8vn5htgpr61z")
	if err != nil {
		t.Fatal(err)
	}

	t.Run("the catalogue cannot be read", func(t *testing.T) {
		t.Parallel()
		service, st := newService(t, "mig_9r4t6v8x2z5b7d1f3h5j7k")
		st.err = errors.New("the store is down")
		if _, err := service.GetProduct(ctx, admin(t, pair.A), id); !errors.Is(err, ErrNotFound) {
			t.Errorf("get: %v", err)
		}
		if _, err := service.Reclassify(ctx, admin(t, pair.A), ReclassifyCommand{
			From: "chargers", To: "cables", Reason: "why", ExpectedTotal: 1,
		}); !errors.Is(err, ErrRefused) {
			t.Errorf("reclassify: %v", err)
		}
	})

	t.Run("the run cannot be recorded", func(t *testing.T) {
		t.Parallel()
		service, st := newService(t, "mig_9r4t6v8x2z5b7d1f3h5j7k")
		seedProduct(t, st, pair.A.Scope, "chargers")
		st.err = errors.New("the store went down mid-command")
		if _, err := service.Reclassify(ctx, admin(t, pair.A), ReclassifyCommand{
			From: "chargers", To: "cables", Reason: "why", ExpectedTotal: 1,
		}); err == nil {
			t.Error("a failing store must not report success")
		}
	})

	t.Run("an unusable generated id is a misconfiguration, not a caller error", func(t *testing.T) {
		t.Parallel()
		service, st := newService(t) // the generator yields "bad"
		seedProduct(t, st, pair.A.Scope, "chargers")
		if _, err := service.Reclassify(ctx, admin(t, pair.A), ReclassifyCommand{
			From: "chargers", To: "cables", Reason: "why", ExpectedTotal: 1,
		}); !errors.Is(err, ErrMisconfigured) {
			t.Errorf("reclassify: %v", err)
		}

		ref := "obj_2m9q4x7k3b8vn5htgpr61z"
		st.hashes[key(pair.A.Scope, ref)] = sk.ContentHashOf([]byte("rows"))
		if _, err := service.ImportCatalog(ctx, admin(t, pair.A), ImportCatalogCommand{ObjectRef: ref}); !errors.Is(err, ErrMisconfigured) {
			t.Errorf("import: %v", err)
		}
	})

	t.Run("an object reference the upload flow never issued", func(t *testing.T) {
		t.Parallel()
		service, st := newService(t, "imp_7k3b8vn5htgpr61z2m9q4x")
		// Validation passes, but the reference is a storage key rather than an
		// issued reference, so the domain refuses to bind an import to it.
		st.hashes[key(pair.A.Scope, "s3://bucket/rows.csv")] = sk.ContentHashOf([]byte("rows"))
		if _, err := service.ImportCatalog(ctx, admin(t, pair.A), ImportCatalogCommand{
			ObjectRef: "s3://bucket/rows.csv",
		}); !errors.Is(err, ErrInvalidCommand) {
			t.Errorf("a storage key is not an object reference: %v", err)
		}
	})

	t.Run("applying an import that does not exist", func(t *testing.T) {
		t.Parallel()
		service, _ := newService(t)
		systemCtx, err := sk.NewSystemTenantContext(sk.ServiceScheduler, pair.A.Scope)
		if err != nil {
			t.Fatal(err)
		}
		missing, err := domain.ParseImportId("imp_1f3h5j7k9r4t6v8x2z5b7d")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.ApplyImport(ctx, systemCtx, missing, sk.ContentHashOf([]byte("x")), 1); !errors.Is(err, ErrNotFound) {
			t.Errorf("apply: %v", err)
		}
	})

	t.Run("a system actor with an unusable scope", func(t *testing.T) {
		t.Parallel()
		service, _ := newService(t)
		missing, err := domain.ParseImportId("imp_1f3h5j7k9r4t6v8x2z5b7d")
		if err != nil {
			t.Fatal(err)
		}
		// The platform scope is valid but names no tenant; an import is tenant
		// work, so the lookup finds nothing rather than reaching across.
		platform, err := sk.NewSystemTenantContext(sk.ServiceScheduler, sk.PlatformScope())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := service.ApplyImport(ctx, platform, missing, sk.ContentHashOf([]byte("x")), 1); !errors.Is(err, ErrNotFound) {
			t.Errorf("apply under the platform scope: %v", err)
		}
	})

	t.Run("a rollback whose products have moved on", func(t *testing.T) {
		t.Parallel()
		service, st := newService(t, "mig_9r4t6v8x2z5b7d1f3h5j7k")
		seedProduct(t, st, pair.A.Scope, "chargers")
		run, err := service.Reclassify(ctx, admin(t, pair.A), ReclassifyCommand{
			From: "chargers", To: "cables", Reason: "why", ExpectedTotal: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		// Someone reclassifies the same product again by hand, so the run's
		// evidence no longer matches what the product carries.
		current, err := service.GetProduct(ctx, admin(t, pair.A), run.Products()[0])
		if err != nil {
			t.Fatal(err)
		}
		adapters, err := domain.ParseCategoryRef("adapters")
		if err != nil {
			t.Fatal(err)
		}
		reason, err := domain.ParseReason("moved again")
		if err != nil {
			t.Fatal(err)
		}
		moved, events, err := current.Reclassify(adapters, "sub-a-1042", reason, current.Version(), fixtureNow)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Save(ctx, pair.A.Scope, moved, current.Version(), events); err != nil {
			t.Fatal(err)
		}
		if _, err := service.RollbackReclassification(ctx, admin(t, pair.A), RollbackCommand{
			RunId: run.Id().String(), Reason: "undo",
		}); !errors.Is(err, ErrRefused) {
			t.Fatalf("a run cannot undo a change it did not make: %v", err)
		}
	})
}
