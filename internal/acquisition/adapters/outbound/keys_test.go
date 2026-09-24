package outbound_test

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The golden records pin the stored shape of every Acquisition item. Rewrite
// them with
//
//	go test ./internal/acquisition/adapters/outbound -update
//
// and review the diff: a golden change without a schema-version change is a
// defect, because the stored shape is a contract with everything already
// written.
var update = flag.Bool("update", false, "rewrite the golden files")

const (
	secondItemIdRaw   = "raw_3n8r5y2k7c4wp6jshqt92a"
	secondPolicyIdRaw = "src_3n8r5y2k7c4wp6jshqt92a"
	secondDefIdRaw    = "psd_3n8r5y2k7c4wp6jshqt92a"
)

// collect registers and enables the fixture policy for a tenant, starts the
// fixture run and records the given raw items in order.
func (r *rig) collect(ctx context.Context, tctx sk.TenantContext, tenant string, items ...string) application.RunResult {
	r.t.Helper()
	policy := r.registerAndEnable(ctx, tctx, tenant)
	run, err := r.svc.StartRun(ctx, tctx, application.StartRunCommand{
		AssertedTenant: tenant, SourcePolicyId: policy.SourcePolicyId, RunId: runIdRaw, BatchLimit: 5,
	})
	if err != nil {
		r.t.Fatalf("StartRun: %v", err)
	}
	for i, raw := range items {
		run, err = r.svc.RecordItem(ctx, tctx, application.RecordItemCommand{
			AssertedTenant: tenant, RunId: run.RunId, ExpectedVersion: run.Version,
			RawItemId: raw, SourceItemId: "item-" + strconv.Itoa(i+1),
			ContentHash: sk.ContentHashOf([]byte(raw)).String(), ObjectClass: "raw", FetchedAt: r.now,
		})
		if err != nil {
			r.t.Fatalf("RecordItem %s: %v", raw, err)
		}
	}
	return run
}

func mustRunId(t *testing.T) domain.RunId {
	t.Helper()
	id, err := domain.ParseRunId(runIdRaw)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func mustDefinitionId(t *testing.T, raw string) domain.PlatformSourceDefinitionId {
	t.Helper()
	id, err := domain.ParsePlatformSourceDefinitionId(raw)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// The clause 2 shapes, pinned: one partition per aggregate, the tenant first,
// and identical ids in Tenant A and Tenant B rendering distinct keys.
func TestTenantIsolationIdenticalIdsRenderDistinctAggregateKeys(t *testing.T) {
	p := tenanttest.Paired(t)
	policyId, runId := mustPolicyId(t), mustRunId(t)

	for _, tc := range []struct {
		name  string
		scope sk.DataScope
		raw   string
	}{
		{"tenant A", p.A.Scope, tenanttest.TenantARaw},
		{"tenant B", p.B.Scope, tenanttest.TenantBRaw},
	} {
		t.Run(tc.name, func(t *testing.T) {
			policy, err := outbound.PolicyPartitionKey(tc.scope, policyId)
			if err != nil {
				t.Fatal(err)
			}
			if want := "TENANT#" + tc.raw + "#SOURCE_POLICY#" + policyIdRaw; policy.String() != want {
				t.Errorf("policy PK = %q, want %q", policy, want)
			}
			run, err := outbound.RunPartitionKey(tc.scope, runId)
			if err != nil {
				t.Fatal(err)
			}
			if want := "TENANT#" + tc.raw + "#ACQUISITION_RUN#" + runIdRaw; run.String() != want {
				t.Errorf("run PK = %q, want %q", run, want)
			}
		})
	}

	aPolicy, _ := outbound.PolicyPartitionKey(p.A.Scope, policyId)
	bPolicy, _ := outbound.PolicyPartitionKey(p.B.Scope, policyId)
	aRun, _ := outbound.RunPartitionKey(p.A.Scope, runId)
	bRun, _ := outbound.RunPartitionKey(p.B.Scope, runId)
	if aPolicy.String() == bPolicy.String() || aRun.String() == bRun.String() {
		t.Error("two tenants holding the same id share a partition")
	}

	receipt, err := outbound.ReceiptSortKey(1)
	if err != nil || receipt.String() != "RECEIPT#00000000000000000001" {
		t.Errorf("receipt SK = %q, %v", receipt, err)
	}
	if _, err := outbound.ReceiptSortKey(0); !errors.Is(err, keygrammar.ErrOrdinalInvalid) {
		t.Errorf("a receipt ordinal of zero was rendered: %v", err)
	}

	def, err := outbound.DefinitionPartitionKey(sk.PlatformScope(), mustDefinitionId(t, definitionIdRaw))
	if err != nil || def.String() != "PLATFORM#SOURCE#"+definitionIdRaw {
		t.Errorf("definition PK = %q, %v", def, err)
	}
}

// Every tenant builder refuses the platform scope and an unset one; every
// platform-definition builder refuses Tenant A, Tenant B and an unset scope.
func TestTenantIsolationEveryBuilderRefusesTheOtherKindOfScope(t *testing.T) {
	p := tenanttest.Paired(t)
	policyId, runId, defId := mustPolicyId(t), mustRunId(t), mustDefinitionId(t, definitionIdRaw)
	bucket, err := keygrammar.BucketSchemeV1.Bucket(0)
	if err != nil {
		t.Fatal(err)
	}

	tenantBuilders := map[string]func(sk.DataScope) error{
		"policy": func(s sk.DataScope) error { _, err := outbound.PolicyPartitionKey(s, policyId); return err },
		"run":    func(s sk.DataScope) error { _, err := outbound.RunPartitionKey(s, runId); return err },
		"inventory": func(s sk.DataScope) error {
			store, _ := newStores(t)
			_, err := store.Inventory(context.Background(), s)
			return err
		},
	}
	for name, build := range tenantBuilders {
		if err := build(sk.PlatformScope()); !errors.Is(err, keygrammar.ErrScopeWrong) {
			t.Errorf("%s under the platform scope: %v, want ErrScopeWrong", name, err)
		}
		if err := build(sk.DataScope{}); !errors.Is(err, keygrammar.ErrScopeMissing) {
			t.Errorf("%s under no scope: %v, want ErrScopeMissing", name, err)
		}
		for _, tenant := range []sk.DataScope{p.A.Scope, p.B.Scope} {
			if err := build(tenant); err != nil {
				t.Errorf("%s refused its own tenant: %v", name, err)
			}
		}
	}

	platformBuilders := map[string]func(sk.DataScope) error{
		"definition": func(s sk.DataScope) error { _, err := outbound.DefinitionPartitionKey(s, defId); return err },
		"catalogue":  func(s sk.DataScope) error { _, err := outbound.CataloguePartitionKey(s, bucket); return err },
	}
	for name, build := range platformBuilders {
		for _, tenant := range []sk.DataScope{p.A.Scope, p.B.Scope} {
			if err := build(tenant); !errors.Is(err, keygrammar.ErrScopeWrong) {
				t.Errorf("%s under %s: %v, want ErrScopeWrong", name, tenant, err)
			}
		}
		if err := build(sk.DataScope{}); !errors.Is(err, keygrammar.ErrScopeMissing) {
			t.Errorf("%s under no scope: %v, want ErrScopeMissing", name, err)
		}
		if err := build(sk.PlatformScope()); err != nil {
			t.Errorf("%s refused the platform scope: %v", name, err)
		}
	}
}

// Enumerating a tenant's inventory returns every item of that tenant and no
// item of the other tenant or of the platform (ADR-0003 clauses 9 and 11.7).
// Since DKP-13 that includes every outbox row: there is no exception left.
func TestTenantIsolationTheInventoryEnumeratesEveryItemOfItsTenantAndNoOther(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.putDefinition(true)
	r.collect(ctx, r.pair.A.Context, tenanttest.TenantARaw, itemIdRaw, secondItemIdRaw)
	r.collect(ctx, r.pair.B.Context, tenanttest.TenantBRaw, itemIdRaw, secondItemIdRaw)

	for _, tc := range []struct {
		name  string
		scope sk.DataScope
		own   string
	}{
		{"tenant A", r.pair.A.Scope, tenanttest.TenantARaw},
		{"tenant B", r.pair.B.Scope, tenanttest.TenantBRaw},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entries, err := r.store.Inventory(ctx, tc.scope)
			if err != nil {
				t.Fatal(err)
			}
			ownPrefix := "TENANT#" + tc.own + "#"
			got := map[string]bool{}
			for _, e := range entries {
				if e.INVPK != ownPrefix+"INVENTORY#000" {
					t.Errorf("entry filed under %q", e.INVPK)
				}
				if !strings.HasPrefix(e.PK, ownPrefix) {
					t.Errorf("the inventory of %s lists a foreign item %q", tc.name, e.PK)
				}
				if !strings.HasSuffix(e.INVSK, "#"+e.PK+"#"+e.SK) {
					t.Errorf("INVSK %q does not name its base key", e.INVSK)
				}
				got[e.PK+" | "+e.SK] = true
			}
			want := map[string]bool{}
			outboxRows := 0
			for _, row := range r.store.Rows() {
				if strings.HasPrefix(row, ownPrefix) {
					want[row] = true
					if strings.Contains(row, " | OUTBOX#V#") {
						outboxRows++
					}
				}
			}
			// One policy with its two outbox rows (registered, enabled), and
			// one run with its two receipts and four outbox rows (accepted,
			// started, two items accepted).
			if len(want) != 10 || outboxRows != 6 {
				t.Fatalf("the tenant holds %d items, %d of them outbox rows, want 10 and 6: %v", len(want), outboxRows, want)
			}
			if len(got) != len(want) {
				t.Errorf("the inventory lists %d items, the tenant holds %d", len(got), len(want))
			}
			for row := range want {
				if !got[row] {
					t.Errorf("item %q is missing from its tenant inventory", row)
				}
			}
		})
	}

	if _, err := r.store.Inventory(ctx, sk.PlatformScope()); !errors.Is(err, keygrammar.ErrScopeWrong) {
		t.Errorf("the platform scope enumerated a tenant inventory: %v", err)
	}
	for _, row := range r.store.Rows() {
		if strings.HasPrefix(row, "PLATFORM#") {
			t.Errorf("the tenant table holds a platform item %q", row)
		}
	}
}

// A receipt is found through the inventory alone, by the exact base key its
// entry names, without listing or loading any run first (DKB-08). Tenant B
// holds a receipt with the same raw item id and cannot read Tenant A's through
// Tenant A's entry; the platform scope reads nothing.
func TestTenantIsolationAReceiptIsFoundThroughTheInventoryWithoutListingRuns(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.collect(ctx, r.pair.A.Context, tenanttest.TenantARaw, itemIdRaw, secondItemIdRaw)
	r.collect(ctx, r.pair.B.Context, tenanttest.TenantBRaw, itemIdRaw)

	entries, err := r.store.Inventory(ctx, r.pair.A.Scope)
	if err != nil {
		t.Fatal(err)
	}
	var receipts []outbound.InventoryItem
	var ids []string
	for _, e := range entries {
		if !strings.HasPrefix(e.SK, "RECEIPT#") {
			continue
		}
		receipts = append(receipts, e)
		receipt, err := r.store.Receipt(ctx, r.pair.A.Scope, e)
		if err != nil {
			t.Fatalf("Receipt(%s): %v", e.SK, err)
		}
		if !receipt.ContentHash().Equal(sk.ContentHashOf([]byte(receipt.Id().String()))) {
			t.Errorf("receipt %s carries the wrong hash", receipt.Id())
		}
		ids = append(ids, receipt.Id().String())
	}
	if strings.Join(ids, ",") != itemIdRaw+","+secondItemIdRaw {
		t.Fatalf("receipts found through the inventory = %v, want both, in acceptance order", ids)
	}

	if _, err := r.store.Receipt(ctx, r.pair.B.Scope, receipts[0]); !errors.Is(err, application.ErrNotFound) {
		t.Errorf("tenant B read tenant A receipt through its inventory entry: %v", err)
	}
	if _, err := r.store.Receipt(ctx, sk.PlatformScope(), receipts[0]); err == nil {
		t.Error("the platform scope read a tenant receipt")
	}
	meta := receipts[0]
	meta.SK = keygrammar.Meta().String()
	if _, err := r.store.Receipt(ctx, r.pair.A.Scope, meta); !errors.Is(err, application.ErrNotFound) {
		t.Errorf("an entry naming a run META item was read as a receipt: %v", err)
	}
}

// A run keeps its receipts as child items, reads them back in the order it
// accepted them, and refuses a save that would drop or replace one.
func TestARunKeepsItsReceiptsAsImmutableChildItems(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.collect(ctx, r.pair.A.Context, tenanttest.TenantARaw, itemIdRaw, secondItemIdRaw)

	runPK := "TENANT#" + tenanttest.TenantARaw + "#ACQUISITION_RUN#" + runIdRaw
	var children []string
	for _, row := range r.store.Rows() {
		if strings.HasPrefix(row, runPK+" | ") {
			children = append(children, strings.TrimPrefix(row, runPK+" | "))
		}
	}
	// The run's outbox rows share its partition (DKP-13): accepted, started
	// and one row per accepted item, before the receipts in sort order.
	if strings.Join(children, ",") != "META,"+
		"OUTBOX#V#00000000000000000001#000,OUTBOX#V#00000000000000000002#000,"+
		"OUTBOX#V#00000000000000000003#000,OUTBOX#V#00000000000000000004#000,"+
		"RECEIPT#00000000000000000001,RECEIPT#00000000000000000002" {
		t.Fatalf("run partition = %v", children)
	}

	run, err := r.store.LoadRun(ctx, r.pair.A.Scope, mustRunId(t))
	if err != nil {
		t.Fatal(err)
	}
	stored := run.Receipts()
	if len(stored) != 2 || stored[0].Id().String() != itemIdRaw || stored[1].Id().String() != secondItemIdRaw {
		t.Fatalf("receipts read back = %v", stored)
	}

	rebuild := func(receipts []domain.RawItemReceipt) *domain.AcquisitionRun {
		t.Helper()
		out, err := domain.RehydrateRun(r.pair.A.Scope, run.Id(), run.PolicyId(), run.PolicyVersion(), run.State(),
			run.BatchLimit(), receipts, run.TerminalReason(), run.Version(), run.AcceptedAt(), run.UpdatedAt())
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	var keyErr *outbound.KeyError
	if err := r.store.SaveRun(ctx, r.pair.A.Scope, testFences, rebuild(stored[:1]), run.Version(), nil); !errors.As(err, &keyErr) {
		t.Errorf("a save dropping a receipt was accepted: %v", err)
	}
	swapped := []domain.RawItemReceipt{stored[1], stored[0]}
	if err := r.store.SaveRun(ctx, r.pair.A.Scope, testFences, rebuild(swapped), run.Version(), nil); !errors.As(err, &keyErr) {
		t.Errorf("a save replacing a receipt was accepted: %v", err)
	}
}

// Platform source definitions live in the reference store alone (DKB-11,
// DATA-13). The tenant table holds none, and the reference store answers no
// tenant scope, for reading or writing.
func TestTenantIsolationPlatformDefinitionsLiveOnlyInTheReferenceStore(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	def := r.putDefinition(true)
	r.registerAndEnable(ctx, r.pair.A.Context, tenanttest.TenantARaw)

	refRows := r.refs.Rows()
	if len(refRows) != 1 || refRows[0] != "PLATFORM#SOURCE#"+definitionIdRaw+" | META" {
		t.Fatalf("reference rows = %v", refRows)
	}
	for _, row := range r.store.Rows() {
		if strings.HasPrefix(row, "PLATFORM#") {
			t.Errorf("the tenant table holds a platform item %q", row)
		}
	}

	for _, scope := range []sk.DataScope{r.pair.A.Scope, r.pair.B.Scope} {
		if _, err := r.refs.LoadDefinition(ctx, scope, def.Id()); !errors.Is(err, keygrammar.ErrScopeWrong) {
			t.Errorf("%s loaded a platform definition: %v", scope, err)
		}
		if _, err := r.refs.ListDefinitions(ctx, scope, application.PageRequest{Limit: 10}); !errors.Is(err, keygrammar.ErrScopeWrong) {
			t.Errorf("%s listed the platform catalogue: %v", scope, err)
		}
		if err := r.refs.PutDefinition(scope, def); err == nil {
			t.Errorf("%s wrote a platform definition", scope)
		}
	}
	if _, err := r.refs.LoadDefinition(ctx, sk.PlatformScope(), def.Id()); err != nil {
		t.Errorf("the platform could not read its own definition: %v", err)
	}
}

func (r *rig) putDefinitionAs(raw, key string) {
	r.t.Helper()
	def := r.putDefinition(false)
	sourceKey, err := domain.ParseSourceKey(key)
	if err != nil {
		r.t.Fatal(err)
	}
	other, _, err := domain.DefinePlatformSource(sk.PlatformScope(), mustDefinitionId(r.t, raw), sourceKey,
		def.Method(), def.Endpoint(), def.SourceType(), def.Compliance(), r.now)
	if err != nil {
		r.t.Fatal(err)
	}
	if err := r.refs.PutDefinition(sk.PlatformScope(), other); err != nil {
		r.t.Fatal(err)
	}
}

// Both listings are named queries over an index, page by the id of the last
// item returned rather than by a key, and never cross a scope.
func TestTenantIsolationListingsPageByIdWithinTheirOwnScope(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.registerAndEnable(ctx, r.pair.A.Context, tenanttest.TenantARaw)
	if _, err := r.svc.RegisterPrivateSource(ctx, r.pair.A.Context, application.RegisterPrivateSourceCommand{
		AssertedTenant: tenanttest.TenantARaw, SourcePolicyId: secondPolicyIdRaw, Key: "ionity", Method: "feed",
		Endpoint: "https://example.com/other", SourceType: "official", Compliance: r.compliance(),
	}); err != nil {
		t.Fatal(err)
	}

	first, err := r.store.ListPolicies(ctx, r.pair.A.Scope, application.PageRequest{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Items) != 1 || first.Items[0].Id != policyIdRaw || first.NextCursor != policyIdRaw {
		t.Fatalf("first page = %+v", first)
	}
	second, err := r.store.ListPolicies(ctx, r.pair.A.Scope, application.PageRequest{Limit: 1, Cursor: first.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Items) != 1 || second.Items[0].Id != secondPolicyIdRaw || second.NextCursor != "" {
		t.Fatalf("second page = %+v", second)
	}
	other, err := r.store.ListPolicies(ctx, r.pair.B.Scope, application.PageRequest{Limit: 10})
	if err != nil || len(other.Items) != 0 {
		t.Errorf("tenant B listed %d policies (%v), want none", len(other.Items), err)
	}
	if _, err := r.store.ListPolicies(ctx, sk.PlatformScope(), application.PageRequest{Limit: 10}); !errors.Is(err, keygrammar.ErrScopeWrong) {
		t.Errorf("the platform scope listed tenant policies: %v", err)
	}

	r.putDefinition(true)
	r.putDefinitionAs(secondDefIdRaw, "register")
	defs, err := r.refs.ListDefinitions(ctx, sk.PlatformScope(), application.PageRequest{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(defs.Items) != 1 || defs.Items[0].Id != definitionIdRaw || defs.NextCursor != definitionIdRaw {
		t.Fatalf("first catalogue page = %+v", defs)
	}
	rest, err := r.refs.ListDefinitions(ctx, sk.PlatformScope(), application.PageRequest{Limit: 1, Cursor: defs.NextCursor})
	if err != nil || len(rest.Items) != 1 || rest.Items[0].Id != secondDefIdRaw || rest.NextCursor != "" {
		t.Fatalf("second catalogue page = %+v, %v", rest, err)
	}
}

// The stored shape of every Acquisition item, pinned.
func TestGoldenRecords(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.putDefinition(true)
	r.collect(ctx, r.pair.A.Context, tenanttest.TenantARaw, itemIdRaw)

	policy, err := r.store.LoadPolicy(ctx, r.pair.A.Scope, mustPolicyId(t))
	if err != nil {
		t.Fatal(err)
	}
	policyRecord, err := outbound.ToPolicyRecord(r.pair.A.Scope, policy)
	if err != nil {
		t.Fatal(err)
	}
	assertGolden(t, "policy_record.golden.json", policyRecord)

	run, err := r.store.LoadRun(ctx, r.pair.A.Scope, mustRunId(t))
	if err != nil {
		t.Fatal(err)
	}
	runRecord, receipts, err := outbound.ToRunRecords(r.pair.A.Scope, run)
	if err != nil {
		t.Fatal(err)
	}
	assertGolden(t, "run_record.golden.json", runRecord)
	if len(receipts) != 1 {
		t.Fatalf("receipt records = %d, want 1", len(receipts))
	}
	assertGolden(t, "receipt_record.golden.json", receipts[0])

	def, err := r.refs.LoadDefinition(ctx, sk.PlatformScope(), mustDefinitionId(t, definitionIdRaw))
	if err != nil {
		t.Fatal(err)
	}
	defRecord, err := outbound.ToDefinitionRecord(sk.PlatformScope(), def)
	if err != nil {
		t.Fatal(err)
	}
	assertGolden(t, "definition_record.golden.json", defRecord)

	// The outbox rows (DKP-13): the raw item fact, which crosses and pends
	// with the message its commit rendered; its pending index projection; a
	// policy event that stays local; and a platform row, with no tenant.
	runRows, err := r.store.RunOutbox(ctx, r.pair.A.Scope, mustRunId(t))
	if err != nil || len(runRows) != 3 {
		t.Fatalf("run outbox rows = %d, %v", len(runRows), err)
	}
	assertGolden(t, "outbox_record.golden.json", runRows[2])
	entry, ok := outbound.ProjectPendingIndex(runRows[2])
	if !ok {
		t.Fatal("the raw item row does not pend")
	}
	assertGolden(t, "pending_index_entry.golden.json", entry)
	policyRows, err := r.store.PolicyOutbox(ctx, r.pair.A.Scope, mustPolicyId(t))
	if err != nil || len(policyRows) != 2 {
		t.Fatalf("policy outbox rows = %d, %v", len(policyRows), err)
	}
	assertGolden(t, "outbox_record_local.golden.json", policyRows[0])

	sourceKey, _ := domain.ParseSourceKey("register")
	other, defined, err := domain.DefinePlatformSource(sk.PlatformScope(), mustDefinitionId(t, secondDefIdRaw), sourceKey,
		def.Method(), def.Endpoint(), def.SourceType(), def.Compliance(), r.now)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.refs.CreateDefinition(ctx, sk.PlatformScope(), testFences, other, defined); err != nil {
		t.Fatal(err)
	}
	platformRows, err := r.refs.DefinitionOutbox(ctx, sk.PlatformScope(), other.Id())
	if err != nil || len(platformRows) != 1 {
		t.Fatalf("platform outbox rows = %d, %v", len(platformRows), err)
	}
	assertGolden(t, "platform_outbox_record.golden.json", platformRows[0])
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
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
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
