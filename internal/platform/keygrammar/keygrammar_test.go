package keygrammar_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	kg "github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The two tenants share every identifier on purpose (tenanttest): if two keys
// differ, it is because the scope differed.
func sharedId(t *testing.T) kg.Id {
	t.Helper()
	id, err := kg.ParseId(tenanttest.SharedAggregateId)
	if err != nil {
		t.Fatalf("parsing the shared aggregate id: %v", err)
	}
	return id
}

func mustId(t *testing.T, value string) kg.Id {
	t.Helper()
	id, err := kg.ParseId(value)
	if err != nil {
		t.Fatalf("ParseId(%q): %v", value, err)
	}
	return id
}

func bucket0(t *testing.T) kg.FixedBucket {
	t.Helper()
	b, err := kg.BucketSchemeV1.Bucket(0)
	if err != nil {
		t.Fatalf("bucket 0: %v", err)
	}
	return b
}

func wantCode(t *testing.T, err error, want error) {
	t.Helper()
	if err == nil {
		t.Fatalf("want %v, got no error", want)
	}
	if !errors.Is(err, want) {
		t.Fatalf("want %v, got %v", want, err)
	}
}

// The renderings are pinned literally: a key's text is the contract a table,
// an IAM LeadingKeys condition and a restore tool all read.
func TestEveryFormRendersItsNamedShape(t *testing.T) {
	p := tenanttest.Paired(t)
	id := sharedId(t)
	a := "TENANT#" + tenanttest.TenantARaw
	day := time.Date(2026, 9, 24, 23, 30, 0, 0, time.UTC)
	cases := []struct {
		name  string
		build func() (string, error)
		want  string
	}{
		{"aggregate", func() (string, error) { k, err := kg.TenantPartition(p.A.Scope, "ARTICLE", id); return k.String(), err },
			a + "#ARTICLE#" + tenanttest.SharedAggregateId},
		{"platform fact", func() (string, error) {
			k, err := kg.PlatformPartition(p.Platform.Scope, "SOURCE", id)
			return k.String(), err
		},
			"PLATFORM#SOURCE#" + tenanttest.SharedAggregateId},
		{"tenant ORCH", func() (string, error) {
			k, err := kg.TenantOrchPartition(p.A.Scope, "ACCOUNT", p.A.Tenant)
			return k.String(), err
		}, a + "#ORCH#ACCOUNT#" + tenanttest.TenantARaw},
		{"tenant AUTH", func() (string, error) {
			k, err := kg.TenantAuthPartition(p.A.Scope, "BINDING", id)
			return k.String(), err
		}, a + "#AUTH#BINDING#" + tenanttest.SharedAggregateId},
		{"tenant ERASURE ledger", func() (string, error) {
			k, err := kg.TenantErasurePartition(p.A.Scope, "RESERVATION", p.A.Tenant)
			return k.String(), err
		}, a + "#ERASURE#RESERVATION#" + tenanttest.TenantARaw},
		{"platform ORCH registry", func() (string, error) {
			k, err := kg.PlatformOrchPartition(p.Platform.Scope, "TENANTS", bucket0(t))
			return k.String(), err
		}, "PLATFORM#ORCH#TENANTS#000"},
		{"tenant inbox", func() (string, error) {
			k, err := kg.TenantInboxPartition(p.A.Scope, "DEDUP_ARTICLES", kg.InboxFact, id)
			return k.String(), err
		}, a + "#INBOX#DEDUP_ARTICLES#FACT#" + tenanttest.SharedAggregateId},
		{"platform inbox", func() (string, error) {
			k, err := kg.PlatformInboxPartition(p.Platform.Scope, "CATALOG", kg.InboxCommand, id)
			return k.String(), err
		}, "PLATFORM#INBOX#CATALOG#COMMAND#" + tenanttest.SharedAggregateId},
		{"inbox result kind", func() (string, error) {
			k, err := kg.TenantInboxPartition(p.A.Scope, "WORKFLOW", kg.InboxResult, id)
			return k.String(), err
		}, a + "#INBOX#WORKFLOW#RESULT#" + tenanttest.SharedAggregateId},
		{"idempotency", func() (string, error) {
			k, err := kg.TenantIdempotencyPartition(p.A.Scope, "START_RUN", mustId(t, tenanttest.SharedIdempotencyKey))
			return k.String(), err
		}, a + "#IDEMPOTENCY#START_RUN#" + tenanttest.SharedIdempotencyKey},
		{"meta", func() (string, error) { return kg.Meta().String(), nil }, "META"},
		{"revision child", func() (string, error) { k, err := kg.ChildSortKey("REV", 7); return k.String(), err },
			"REV#00000000000000000007"},
		{"version child", func() (string, error) { k, err := kg.ChildSortKey("VER", 200); return k.String(), err },
			"VER#00000000000000000200"},
		{"outbox", func() (string, error) { k, err := kg.OutboxSortKey(12, 3); return k.String(), err },
			"OUTBOX#V#00000000000000000012#003"},
		{"composite", func() (string, error) {
			k, err := kg.SortKeyOf(kg.TimePart("UPDATED", day), kg.IdPart("ARTICLE", id))
			return k.String(), err
		}, "UPDATED#2026-09-24T23:30:00.000000000Z#ARTICLE#" + tenanttest.SharedAggregateId},
		{"state list", func() (string, error) {
			k, err := kg.TenantIndexPartition(p.A.Scope, "STATE", bucket0(t), kg.By(mustId(t, "PUBLISHED")), kg.OnDay(day))
			return k.String(), err
		}, a + "#STATE#PUBLISHED#2026-09-24#000"},
		{"membership inventory", func() (string, error) {
			k, err := kg.TenantIndexPartition(p.A.Scope, "MEMBERSHIP", bucket0(t))
			return k.String(), err
		}, a + "#MEMBERSHIP#000"},
		{"platform listing", func() (string, error) {
			k, err := kg.PlatformIndexPartition(p.Platform.Scope, "DUE", bucket0(t))
			return k.String(), err
		}, "PLATFORM#DUE#000"},
		{"inventory", func() (string, error) { k, err := kg.InventoryPartition(p.A.Scope, bucket0(t)); return k.String(), err },
			a + "#INVENTORY#000"},
		{"pending outbox partition", func() (string, error) {
			k, err := kg.CellOutboxPartition(mustCell(t, tenanttest.CellPrimary), dayBucket(t, day), bucket0(t))
			return k.String(), err
		}, "CELL#" + tenanttest.CellPrimary + "#OUTBOX#2026-09-24#000"},
		{"pending outbox sort key", func() (string, error) {
			k, err := kg.CellOutboxSortKey(day, p.A.Scope, id)
			return k.String(), err
		}, "2026-09-24T23:30:00.000000000Z#" + a + "#" + tenanttest.SharedAggregateId},
		{"platform pending outbox partition", func() (string, error) {
			k, err := kg.PlatformOutboxPartition(p.Platform.Scope, dayBucket(t, day), bucket0(t))
			return k.String(), err
		}, "PLATFORM#OUTBOX#2026-09-24#000"},
		{"platform pending outbox sort key", func() (string, error) {
			k, err := kg.PlatformOutboxSortKey(day, p.Platform.Scope, id)
			return k.String(), err
		}, "2026-09-24T23:30:00.000000000Z#" + tenanttest.SharedAggregateId},
		{"time bucket", func() (string, error) { return dayBucket(t, day).String(), nil }, "2026-09-24"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := c.build()
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != c.want {
				t.Fatalf("got  %q\nwant %q", got, c.want)
			}
		})
	}
}

func TestTenantIsolationAggregateKeysDifferOnlyByScope(t *testing.T) {
	p := tenanttest.Paired(t)
	id := sharedId(t)
	ka, err := kg.TenantPartition(p.A.Scope, "ARTICLE", id)
	if err != nil {
		t.Fatal(err)
	}
	kb, err := kg.TenantPartition(p.B.Scope, "ARTICLE", id)
	if err != nil {
		t.Fatal(err)
	}
	if ka == kb || ka.String() == kb.String() {
		t.Fatal("Tenant A and Tenant B rendered the same key for the same aggregate id")
	}
	if !strings.HasPrefix(ka.String(), "TENANT#"+tenanttest.TenantARaw+"#") || !strings.HasPrefix(kb.String(), "TENANT#"+tenanttest.TenantBRaw+"#") {
		t.Fatalf("keys are not tenant-leading: %q, %q", ka, kb)
	}
	if !ka.Scope().Equal(p.A.Scope) || !kb.Scope().Equal(p.B.Scope) || ka.Scope().Equal(p.B.Scope) {
		t.Fatal("a key does not remember the scope it was built for")
	}

	_, err = kg.TenantPartition(p.Platform.Scope, "ARTICLE", id)
	wantCode(t, err, kg.ErrScopeWrong)
	_, err = kg.TenantPartition(sk.DataScope{}, "ARTICLE", id)
	wantCode(t, err, kg.ErrScopeMissing)
	if !errors.Is(err, sk.ErrScopeMissing) {
		t.Fatalf("an unset scope must also match the kernel's ErrScopeMissing: %v", err)
	}
	_, err = kg.TenantPartition(sk.TenantScope(sk.TenantId{}), "ARTICLE", id)
	wantCode(t, err, kg.ErrScopeMissing)
}

func TestTenantIsolationPlatformKeysRefuseEveryTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	id := sharedId(t)
	k, err := kg.PlatformPartition(p.Platform.Scope, "OPERATOR", id)
	if err != nil {
		t.Fatal(err)
	}
	if !k.Scope().IsPlatform() {
		t.Fatal("a platform key does not report the platform scope")
	}
	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		_, err := kg.PlatformPartition(f.Scope, "OPERATOR", id)
		wantCode(t, err, kg.ErrScopeWrong)
		_, err = kg.PlatformOrchPartition(f.Scope, "TENANTS", bucket0(t))
		wantCode(t, err, kg.ErrScopeWrong)
		_, err = kg.PlatformInboxPartition(f.Scope, "CATALOG", kg.InboxFact, id)
		wantCode(t, err, kg.ErrScopeWrong)
		_, err = kg.PlatformIndexPartition(f.Scope, "DUE", bucket0(t))
		wantCode(t, err, kg.ErrScopeWrong)
	}
	_, err = kg.PlatformPartition(sk.DataScope{}, "OPERATOR", id)
	wantCode(t, err, kg.ErrScopeMissing)
}

// DATA-11: an orchestration writer and the protected authority writer never
// share a key, and neither namespace is a prefix of the other or of a plain
// aggregate key, so a LeadingKeys condition on one cannot match the other.
func TestTenantIsolationOrchAndAuthNamespacesNeverMeet(t *testing.T) {
	p := tenanttest.Paired(t)
	id := sharedId(t)
	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		orch, err := kg.TenantOrchPartition(f.Scope, "ACCOUNT", id)
		if err != nil {
			t.Fatal(err)
		}
		auth, err := kg.TenantAuthPartition(f.Scope, "ACCOUNT", id)
		if err != nil {
			t.Fatal(err)
		}
		tenant := "TENANT#" + f.Tenant.String()
		if !strings.HasPrefix(orch.String(), tenant+"#ORCH#") || !strings.HasPrefix(auth.String(), tenant+"#AUTH#") {
			t.Fatalf("namespaces are not where DATA-11 puts them: %q, %q", orch, auth)
		}
		if strings.HasPrefix(orch.String(), tenant+"#AUTH#") || strings.HasPrefix(auth.String(), tenant+"#ORCH#") {
			t.Fatal("one namespace rendered under the other")
		}
		if !orch.Scope().Equal(f.Scope) || !auth.Scope().Equal(f.Scope) || orch.IsZero() || auth.IsZero() {
			t.Fatal("a namespaced key lost its scope")
		}
		// The generic builders cannot reach either namespace.
		for _, reserved := range []kg.AggregateType{"ORCH", "AUTH", "ERASURE", "INBOX", "IDEMPOTENCY", "INVENTORY"} {
			_, err := kg.TenantPartition(f.Scope, reserved, id)
			wantCode(t, err, kg.ErrTokenReserved)
			_, err = kg.TenantOrchPartition(f.Scope, reserved, id)
			wantCode(t, err, kg.ErrTokenReserved)
		}
		_, err = kg.TenantAuthPartition(p.Platform.Scope, "ACCOUNT", id)
		wantCode(t, err, kg.ErrScopeWrong)
		_, err = kg.TenantOrchPartition(p.Platform.Scope, "ACCOUNT", id)
		wantCode(t, err, kg.ErrScopeWrong)
	}
	_, err := kg.PlatformPartition(p.Platform.Scope, "ORCH", id)
	wantCode(t, err, kg.ErrTokenReserved)
}

// DATA-16: the erasure ledger is a third namespace with its own builder and
// key type. For Tenant A and Tenant B the same TYPE and identity render
// distinct keys under each tenant's own ERASURE prefix, never under ORCH or
// AUTH and never a prefix of either; no generic, ORCH or AUTH builder can
// render ERASURE; the platform scope and the unset scope are refused; and a
// ledger key is not a BaseKey, so no inventory entry can name it.
func TestTenantIsolationErasureLedgerIsItsOwnNamespace(t *testing.T) {
	p := tenanttest.Paired(t)
	id := sharedId(t)
	rendered := map[string]string{}
	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		tenant := "TENANT#" + f.Tenant.String()
		for _, typ := range []kg.AggregateType{"RESERVATION", "TOMBSTONE"} {
			ledger, err := kg.TenantErasurePartition(f.Scope, typ, id)
			if err != nil {
				t.Fatal(err)
			}
			if ledger.String() != tenant+"#ERASURE#"+string(typ)+"#"+tenanttest.SharedAggregateId {
				t.Fatalf("%s: ledger key %q", f.Name, ledger)
			}
			if other, seen := rendered[ledger.String()]; seen {
				t.Fatalf("%s and %s rendered one ledger key %q", other, f.Name, ledger)
			}
			rendered[ledger.String()] = f.Name
			if !ledger.Scope().Equal(f.Scope) || ledger.IsZero() {
				t.Fatalf("%s: the ledger key lost its scope", f.Name)
			}
			orch, err := kg.TenantOrchPartition(f.Scope, typ, id)
			if err != nil {
				t.Fatal(err)
			}
			auth, err := kg.TenantAuthPartition(f.Scope, typ, id)
			if err != nil {
				t.Fatal(err)
			}
			for _, k := range []string{orch.String(), auth.String()} {
				if k == ledger.String() || strings.HasPrefix(k, tenant+"#ERASURE#") || strings.HasPrefix(ledger.String(), k) {
					t.Fatalf("%s: %q and the ledger key %q meet", f.Name, k, ledger)
				}
			}
			if strings.HasPrefix(ledger.String(), tenant+"#ORCH#") || strings.HasPrefix(ledger.String(), tenant+"#AUTH#") {
				t.Fatalf("%s: the ledger key %q is under a DATA-11 namespace", f.Name, ledger)
			}
		}
		_, err := kg.TenantPartition(f.Scope, "ERASURE", id)
		wantCode(t, err, kg.ErrTokenReserved)
		_, err = kg.TenantOrchPartition(f.Scope, "ERASURE", id)
		wantCode(t, err, kg.ErrTokenReserved)
		_, err = kg.TenantAuthPartition(f.Scope, "ERASURE", id)
		wantCode(t, err, kg.ErrTokenReserved)
		_, err = kg.TenantIndexPartition(f.Scope, "ERASURE", bucket0(t))
		wantCode(t, err, kg.ErrTokenReserved)
		for _, reserved := range []kg.AggregateType{"ORCH", "AUTH", "ERASURE", "INBOX", "IDEMPOTENCY", "INVENTORY"} {
			_, err = kg.TenantErasurePartition(f.Scope, reserved, id)
			wantCode(t, err, kg.ErrTokenReserved)
		}
	}
	_, err := kg.TenantErasurePartition(p.Platform.Scope, "RESERVATION", id)
	wantCode(t, err, kg.ErrScopeWrong)
	_, err = kg.TenantErasurePartition(sk.DataScope{}, "RESERVATION", id)
	wantCode(t, err, kg.ErrScopeMissing)
	_, err = kg.PlatformPartition(p.Platform.Scope, "ERASURE", id)
	wantCode(t, err, kg.ErrTokenReserved)
	_, err = kg.PlatformOrchPartition(p.Platform.Scope, "ERASURE", id)
	wantCode(t, err, kg.ErrTokenReserved)
	_, err = kg.PlatformIndexPartition(p.Platform.Scope, "ERASURE", bucket0(t))
	wantCode(t, err, kg.ErrTokenReserved)
	_, err = kg.TenantErasurePartition(p.A.Scope, "RESERVATION", stringer("a#b"))
	wantCode(t, err, kg.ErrIdentifierInvalid)

	baseKey := reflect.TypeOf((*kg.BaseKey)(nil)).Elem()
	if reflect.TypeOf(kg.ErasurePartitionKey{}).Implements(baseKey) {
		t.Fatal("a ledger key is a BaseKey, so an inventory entry could name a ledger item")
	}
	for _, k := range []any{kg.PartitionKey{}, kg.OrchPartitionKey{}, kg.AuthPartitionKey{}} {
		if !reflect.TypeOf(k).Implements(baseKey) {
			t.Fatalf("%T is no longer a BaseKey", k)
		}
	}
}

func TestTenantIsolationInboxAndIdempotencyKeysAreTenantQualified(t *testing.T) {
	p := tenanttest.Paired(t)
	msg := sharedId(t)
	key := mustId(t, tenanttest.SharedIdempotencyKey)
	ia, err := kg.TenantInboxPartition(p.A.Scope, "DEDUP", kg.InboxFact, msg)
	if err != nil {
		t.Fatal(err)
	}
	ib, err := kg.TenantInboxPartition(p.B.Scope, "DEDUP", kg.InboxFact, msg)
	if err != nil {
		t.Fatal(err)
	}
	ip, err := kg.PlatformInboxPartition(p.Platform.Scope, "DEDUP", kg.InboxFact, msg)
	if err != nil {
		t.Fatal(err)
	}
	if ia.String() == ib.String() || ia.String() == ip.String() || ib.String() == ip.String() {
		t.Fatal("the same message id claimed in two scopes rendered one key")
	}
	da, err := kg.TenantIdempotencyPartition(p.A.Scope, "START", key)
	if err != nil {
		t.Fatal(err)
	}
	db, err := kg.TenantIdempotencyPartition(p.B.Scope, "START", key)
	if err != nil {
		t.Fatal(err)
	}
	other, err := kg.TenantIdempotencyPartition(p.A.Scope, "CANCEL", key)
	if err != nil {
		t.Fatal(err)
	}
	if da.String() == db.String() || da.String() == other.String() {
		t.Fatal("an idempotency key collided across tenants or operations")
	}
	_, err = kg.TenantInboxPartition(p.Platform.Scope, "DEDUP", kg.InboxFact, msg)
	wantCode(t, err, kg.ErrScopeWrong)
	_, err = kg.TenantIdempotencyPartition(p.Platform.Scope, "START", key)
	wantCode(t, err, kg.ErrScopeWrong)
	_, err = kg.PlatformInboxPartition(sk.DataScope{}, "DEDUP", kg.InboxFact, msg)
	wantCode(t, err, kg.ErrScopeMissing)
	for _, kind := range []kg.InboxKind{0, 4, 255} {
		_, err = kg.TenantInboxPartition(p.A.Scope, "DEDUP", kind, msg)
		wantCode(t, err, kg.ErrTokenInvalid)
		_, err = kg.PlatformInboxPartition(p.Platform.Scope, "DEDUP", kind, msg)
		wantCode(t, err, kg.ErrTokenInvalid)
	}
	_, err = kg.TenantInboxPartition(p.A.Scope, "dedup", kg.InboxFact, msg)
	wantCode(t, err, kg.ErrTokenInvalid)
	_, err = kg.TenantInboxPartition(p.A.Scope, "DEDUP", kg.InboxFact, nil)
	wantCode(t, err, kg.ErrIdentifierInvalid)
	_, err = kg.TenantIdempotencyPartition(p.A.Scope, "start", key)
	wantCode(t, err, kg.ErrTokenInvalid)
	_, err = kg.TenantIdempotencyPartition(p.A.Scope, "START", kg.Id{})
	wantCode(t, err, kg.ErrIdentifierInvalid)
}

func TestTenantIsolationIndexPartitionsLeadWithTheirScope(t *testing.T) {
	p := tenanttest.Paired(t)
	state := kg.By(mustId(t, "PUBLISHED"))
	ka, err := kg.TenantIndexPartition(p.A.Scope, "STATE", bucket0(t), state)
	if err != nil {
		t.Fatal(err)
	}
	kb, err := kg.TenantIndexPartition(p.B.Scope, "STATE", bucket0(t), state)
	if err != nil {
		t.Fatal(err)
	}
	if ka.String() == kb.String() || !ka.Scope().Equal(p.A.Scope) || !kb.Scope().Equal(p.B.Scope) {
		t.Fatal("Tenant A's and Tenant B's listings share a partition")
	}
	kp, err := kg.PlatformIndexPartition(p.Platform.Scope, "STATE", bucket0(t), state)
	if err != nil {
		t.Fatal(err)
	}
	if !kp.Scope().IsPlatform() || !strings.HasPrefix(kp.String(), "PLATFORM#") {
		t.Fatalf("a platform listing does not lead with PLATFORM#: %q", kp)
	}
	_, err = kg.TenantIndexPartition(p.Platform.Scope, "STATE", bucket0(t))
	wantCode(t, err, kg.ErrScopeWrong)
	_, err = kg.TenantIndexPartition(sk.DataScope{}, "STATE", bucket0(t))
	wantCode(t, err, kg.ErrScopeMissing)
	_, err = kg.InventoryPartition(p.Platform.Scope, bucket0(t))
	wantCode(t, err, kg.ErrScopeWrong)
	for _, reserved := range []kg.Query{"INVENTORY", "ORCH", "AUTH", "INBOX", "IDEMPOTENCY", "OUTBOX"} {
		_, err = kg.TenantIndexPartition(p.A.Scope, reserved, bucket0(t))
		wantCode(t, err, kg.ErrTokenReserved)
		_, err = kg.PlatformIndexPartition(p.Platform.Scope, reserved, bucket0(t), kg.OnDay(p.Now))
		wantCode(t, err, kg.ErrTokenReserved)
	}
}

// Clause 11.7: enumerating Tenant A's inventory reaches only Tenant A's items.
func TestTenantIsolationInventoryEntryListsOnlyItsOwnTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	id := sharedId(t)
	pkA, err := kg.TenantPartition(p.A.Scope, "ARTICLE", id)
	if err != nil {
		t.Fatal(err)
	}
	rev, err := kg.ChildSortKey("REV", 1)
	if err != nil {
		t.Fatal(err)
	}
	invPK, invSK, err := kg.InventoryEntry(p.A.Scope, kg.BucketSchemeV1, pkA, rev)
	if err != nil {
		t.Fatal(err)
	}
	a := "TENANT#" + tenanttest.TenantARaw
	if invPK.String() != a+"#INVENTORY#000" {
		t.Fatalf("inventory partition %q", invPK)
	}
	wantSK := "ARTICLE#" + tenanttest.SharedAggregateId + "#" + pkA.String() + "#REV#00000000000000000001"
	if invSK.String() != wantSK {
		t.Fatalf("inventory sort key\n got %q\nwant %q", invSK, wantSK)
	}

	authA, err := kg.TenantAuthPartition(p.A.Scope, "BINDING", id)
	if err != nil {
		t.Fatal(err)
	}
	if _, invSK, err = kg.InventoryEntry(p.A.Scope, kg.BucketSchemeV1, authA, kg.Meta()); err != nil {
		t.Fatal(err)
	} else if !strings.HasPrefix(invSK.String(), "BINDING#"+tenanttest.SharedAggregateId+"#"+a+"#AUTH#") {
		t.Fatalf("an AUTH item's inventory entry does not name its base key: %q", invSK)
	}

	orchA, err := kg.TenantOrchPartition(p.A.Scope, "ACCOUNT", p.A.Tenant)
	if err != nil {
		t.Fatal(err)
	}
	if _, invSK, err = kg.InventoryEntry(p.A.Scope, kg.BucketSchemeV1, orchA, kg.Meta()); err != nil {
		t.Fatal(err)
	} else if invSK.String() != "ACCOUNT#"+tenanttest.TenantARaw+"#"+orchA.String()+"#META" {
		t.Fatalf("an ORCH item's inventory entry: %q", invSK)
	}

	// Tenant A's base key offered to Tenant B's inventory is refused.
	_, _, err = kg.InventoryEntry(p.B.Scope, kg.BucketSchemeV1, pkA, rev)
	wantCode(t, err, kg.ErrScopeMismatch)
	// A platform fact has no tenant inventory.
	pkP, err := kg.PlatformPartition(p.Platform.Scope, "SOURCE", id)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = kg.InventoryEntry(p.A.Scope, kg.BucketSchemeV1, pkP, kg.Meta())
	wantCode(t, err, kg.ErrScopeMismatch)
	_, _, err = kg.InventoryEntry(p.Platform.Scope, kg.BucketSchemeV1, pkP, kg.Meta())
	wantCode(t, err, kg.ErrScopeWrong)
	_, _, err = kg.InventoryEntry(p.A.Scope, kg.BucketSchemeV1, kg.PartitionKey{}, kg.Meta())
	wantCode(t, err, kg.ErrKeyInvalid)
	_, _, err = kg.InventoryEntry(p.A.Scope, kg.BucketSchemeV1, nil, kg.Meta())
	wantCode(t, err, kg.ErrKeyInvalid)
	_, _, err = kg.InventoryEntry(p.A.Scope, kg.BucketSchemeV1, pkA, kg.SortKey{})
	wantCode(t, err, kg.ErrKeyInvalid)
	_, _, err = kg.InventoryEntry(p.A.Scope, kg.BucketScheme(9), pkA, kg.Meta())
	wantCode(t, err, kg.ErrBucketInvalid)
}

func TestTokensAreValidatedAndNeverCarryASeparator(t *testing.T) {
	p := tenanttest.Paired(t)
	id := sharedId(t)
	for name, typ := range map[string]kg.AggregateType{
		"empty":          "",
		"lower case":     "article",
		"leading digit":  "1ARTICLE",
		"leading score":  "_ARTICLE",
		"separator":      "ART#ICLE",
		"space":          "ART ICLE",
		"hyphen":         "ART-ICLE",
		"too long":       kg.AggregateType(strings.Repeat("A", kg.MaxTokenBytes+1)),
		"non-ASCII":      "ARTİCLE",
		"trailing colon": "ARTICLE:",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := kg.TenantPartition(p.A.Scope, typ, id)
			wantCode(t, err, kg.ErrTokenInvalid)
		})
	}
	if _, err := kg.TenantPartition(p.A.Scope, kg.AggregateType(strings.Repeat("A", kg.MaxTokenBytes)), id); err != nil {
		t.Fatalf("a token at the bound was refused: %v", err)
	}
	if _, err := kg.TenantPartition(p.A.Scope, "SOURCE_POLICY_2", id); err != nil {
		t.Fatalf("digits and underscores after the first letter were refused: %v", err)
	}
}

type stringer string

func (s stringer) String() string { return string(s) }

type pointerId struct{ v string }

func (p *pointerId) String() string { return p.v }

func TestIdentifiersCannotSpliceIntoAnotherKey(t *testing.T) {
	p := tenanttest.Paired(t)
	var nilPointer *pointerId
	scope := p.A.Scope
	platform := p.Platform.Scope
	for name, id := range map[string]kg.Identifier{
		"nil":                nil,
		"typed nil pointer":  nilPointer,
		"empty":              stringer(""),
		"separator":          stringer("art_1#REV"),
		"splice attempt":     stringer("x#TENANT#" + tenanttest.TenantBRaw),
		"space":              stringer("a b"),
		"tab":                stringer("a\tb"),
		"newline":            stringer("a\nb"),
		"nul":                stringer("a\x00b"),
		"non-breaking space": stringer("a b"),
		"invalid UTF-8":      stringer("a\xffb"),
		"too long":           stringer(strings.Repeat("a", kg.MaxIdentifierBytes+1)),
		"a tenant scope":     scope,
		"the platform scope": platform,
		"a scope pointer":    &platform,
		"the zero Id":        kg.Id{},
		"the zero bucket":    kg.FixedBucket{},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := kg.TenantPartition(p.A.Scope, "ARTICLE", id)
			wantCode(t, err, kg.ErrIdentifierInvalid)
		})
	}
	for _, ok := range []kg.Identifier{
		stringer(strings.Repeat("a", kg.MaxIdentifierBytes)),
		stringer("sha256:9f2c"), stringer("epdk:ST-001"), stringer("çağrı"),
		&pointerId{v: "ptr_1"}, p.A.Tenant,
	} {
		if _, err := kg.TenantPartition(p.A.Scope, "ARTICLE", ok); err != nil {
			t.Errorf("a legal identifier was refused: %v", err)
		}
	}
	for _, bad := range []string{"", "a#b", "a b", strings.Repeat("x", kg.MaxIdentifierBytes+1)} {
		if id, err := kg.ParseId(bad); err == nil || !id.IsZero() {
			t.Errorf("ParseId accepted an invalid identifier")
		}
	}
	if id := mustId(t, "run_1"); id.IsZero() || id.String() != "run_1" {
		t.Fatal("ParseId does not keep the identifier")
	}
}

func TestSortKeys(t *testing.T) {
	id := mustId(t, "art_1")
	t.Run("child ordinals sort as numbers", func(t *testing.T) {
		prev := ""
		for _, n := range []uint64{0, 1, 9, 10, 99, 100, 1 << 40, ^uint64(0)} {
			k, err := kg.ChildSortKey("REV", n)
			if err != nil {
				t.Fatal(err)
			}
			if len(k.String()) != len("REV#")+20 || k.String() <= prev {
				t.Fatalf("child key %q is not fixed width or not after %q", k, prev)
			}
			prev = k.String()
		}
	})
	t.Run("outbox keys sort by version then ordinal", func(t *testing.T) {
		prev := ""
		for _, v := range []uint64{1, 2, 10, ^uint64(0)} {
			for _, o := range []int{0, 1, 10, kg.MaxOutboxOrdinal} {
				k, err := kg.OutboxSortKey(v, o)
				if err != nil {
					t.Fatal(err)
				}
				if k.String() <= prev {
					t.Fatalf("outbox key %q is not after %q", k, prev)
				}
				prev = k.String()
			}
		}
	})
	t.Run("outbox refusals", func(t *testing.T) {
		_, err := kg.OutboxSortKey(0, 0)
		wantCode(t, err, kg.ErrOrdinalInvalid)
		_, err = kg.OutboxSortKey(1, kg.MaxOutboxOrdinal+1)
		wantCode(t, err, kg.ErrOrdinalInvalid)
		_, err = kg.OutboxSortKey(1, -1)
		wantCode(t, err, kg.ErrOrdinalInvalid)
	})
	t.Run("reserved labels", func(t *testing.T) {
		for _, label := range []kg.Label{"META", "OUTBOX"} {
			_, err := kg.ChildSortKey(label, 1)
			wantCode(t, err, kg.ErrTokenReserved)
			_, err = kg.SortKeyOf(kg.IdPart(label, id))
			wantCode(t, err, kg.ErrTokenReserved)
			_, err = kg.SortKeyOf(kg.TimePart(label, time.Unix(1, 0)))
			wantCode(t, err, kg.ErrTokenReserved)
		}
	})
	t.Run("composite refusals", func(t *testing.T) {
		_, err := kg.SortKeyOf()
		wantCode(t, err, kg.ErrKeyInvalid)
		five := make([]kg.Part, kg.MaxSortKeyParts+1)
		for i := range five {
			five[i] = kg.OrdinalPart("N", uint64(i))
		}
		_, err = kg.SortKeyOf(five...)
		wantCode(t, err, kg.ErrKeyInvalid)
		_, err = kg.SortKeyOf(kg.Part{})
		wantCode(t, err, kg.ErrKeyInvalid)
		_, err = kg.SortKeyOf(kg.IdPart("ARTICLE", stringer("a#b")))
		wantCode(t, err, kg.ErrIdentifierInvalid)
		_, err = kg.SortKeyOf(kg.TimePart("UPDATED", time.Time{}))
		wantCode(t, err, kg.ErrTimeInvalid)
		_, err = kg.SortKeyOf(kg.OrdinalPart("rev", 1))
		wantCode(t, err, kg.ErrTokenInvalid)
		long := stringer(strings.Repeat("a", kg.MaxIdentifierBytes))
		_, err = kg.SortKeyOf(kg.IdPart("A", long), kg.IdPart("B", long), kg.IdPart("C", long), kg.IdPart("D", long))
		wantCode(t, err, kg.ErrKeyTooLong)
	})
	if kg.Meta().IsZero() || !(kg.SortKey{}).IsZero() {
		t.Fatal("IsZero does not tell a built key from an unbuilt one")
	}
}

// Clause 11.4: "...:00Z" must sort before "...:00.5Z". RFC3339Nano gets this
// wrong, which is the defect DKB-06 records.
func TestKeyTimeIsFixedWidthAndSortsAsTime(t *testing.T) {
	whole := time.Date(2026, 9, 24, 10, 0, 0, 0, time.UTC)
	half := whole.Add(500 * time.Millisecond)
	if whole.Format(time.RFC3339Nano) < half.Format(time.RFC3339Nano) {
		t.Fatal("the premise changed: RFC3339Nano now sorts whole seconds first")
	}
	kw, err := kg.KeyTime(whole)
	if err != nil {
		t.Fatal(err)
	}
	kh, err := kg.KeyTime(half)
	if err != nil {
		t.Fatal(err)
	}
	if kw != "2026-09-24T10:00:00.000000000Z" || kh != "2026-09-24T10:00:00.500000000Z" {
		t.Fatalf("renderings %q, %q", kw, kh)
	}
	if len(kw) != kg.KeyTimeBytes || len(kh) != kg.KeyTimeBytes || kg.KeyTimeBytes != 30 {
		t.Fatal("a key time is not 30 bytes")
	}
	if !(kw < kh) {
		t.Fatal("a whole second sorts after the half second that follows it")
	}

	// A time in another zone renders as the same instant in UTC.
	east := whole.In(time.FixedZone("UTC+3", 3*3600))
	if k, _ := kg.KeyTime(east); k != kw {
		t.Fatalf("a non-UTC time rendered %q, want %q", k, kw)
	}

	for name, bad := range map[string]time.Time{
		"zero":       {},
		"year 10000": time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC),
		"year -1":    time.Date(-1, 1, 1, 0, 0, 0, 0, time.UTC),
	} {
		_, err := kg.KeyTime(bad)
		if !errors.Is(err, kg.ErrTimeInvalid) {
			t.Errorf("%s: want ErrTimeInvalid, got %v", name, err)
		}
		_, err = kg.DayBucket(bad)
		if !errors.Is(err, kg.ErrTimeInvalid) {
			t.Errorf("%s: day bucket: want ErrTimeInvalid, got %v", name, err)
		}
	}
	if k, err := kg.KeyTime(time.Date(0, 1, 1, 0, 0, 0, 1, time.UTC)); err != nil || len(k) != kg.KeyTimeBytes {
		t.Fatalf("year 0000 must keep the width: %q, %v", k, err)
	}
	if k, err := kg.KeyTime(time.Date(9999, 12, 31, 23, 59, 59, 999999999, time.UTC)); err != nil || k != "9999-12-31T23:59:59.999999999Z" {
		t.Fatalf("the last key time: %q, %v", k, err)
	}
}

func TestParseKeyTimeAcceptsOnlyTheCanonicalRendering(t *testing.T) {
	at := time.Date(2026, 9, 24, 10, 0, 0, 500, time.FixedZone("x", -5*3600))
	k, err := kg.KeyTime(at)
	if err != nil {
		t.Fatal(err)
	}
	back, err := kg.ParseKeyTime(k)
	if err != nil || !back.Equal(at) || back.Location() != time.UTC {
		t.Fatalf("round trip: %v, %v", back, err)
	}
	for _, bad := range []string{
		"",
		"2026-09-24T10:00:00Z",
		"2026-09-24T10:00:00.5Z",
		"2026-09-24T10:00:00.000000000+00:00",
		"2026-09-24 10:00:00.000000000Z",
		"2026-13-24T10:00:00.000000000Z",
		"2026-09-24T10:00:00.000000000z",
	} {
		if _, err := kg.ParseKeyTime(bad); !errors.Is(err, kg.ErrTimeInvalid) {
			t.Errorf("ParseKeyTime(%q) = %v, want ErrTimeInvalid", bad, err)
		}
	}
}

func TestDayBucketIsTheUTCDay(t *testing.T) {
	// 23:30 at UTC-05:00 is 04:30 the next day in UTC.
	evening := time.Date(2026, 9, 24, 23, 30, 0, 0, time.FixedZone("UTC-5", -5*3600))
	day, err := kg.DayBucket(evening)
	if err != nil {
		t.Fatal(err)
	}
	if day != "2026-09-25" {
		t.Fatalf("day bucket %q, want 2026-09-25", day)
	}
	// And 00:30 at UTC+03:00 is still the previous day in UTC.
	morning := time.Date(2026, 9, 25, 0, 30, 0, 0, time.FixedZone("UTC+3", 3*3600))
	if day, _ := kg.DayBucket(morning); day != "2026-09-24" {
		t.Fatalf("day bucket %q, want 2026-09-24", day)
	}
	p := tenanttest.Paired(t)
	k, err := kg.TenantIndexPartition(p.A.Scope, "STATE", bucket0(t), kg.By(mustId(t, "DRAFT")), kg.OnDay(evening))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(k.String(), "#DRAFT#2026-09-25#000") {
		t.Fatalf("state list key %q does not carry the UTC day", k)
	}
	_, err = kg.TenantIndexPartition(p.A.Scope, "STATE", bucket0(t), kg.OnDay(time.Time{}))
	wantCode(t, err, kg.ErrTimeInvalid)
}

// Clause 11.6: the bucket segment is present from the first schema version,
// with a count of one.
func TestFixedBucketsStartAtOne(t *testing.T) {
	if kg.BucketCountV1 != 1 || kg.BucketSchemeV1.Count() != kg.BucketCountV1 {
		t.Fatalf("the first scheme's count is %d, want 1", kg.BucketSchemeV1.Count())
	}
	all, err := kg.BucketSchemeV1.Buckets()
	if err != nil || len(all) != 1 || all[0].String() != "000" || all[0].Index() != 0 || all[0].Scheme() != kg.BucketSchemeV1 {
		t.Fatalf("buckets %v, %v", all, err)
	}
	for _, identity := range []kg.Identifier{stringer("a"), stringer("TENANT#x#ARTICLE#y"), sharedId(t)} {
		b, err := kg.BucketSchemeV1.BucketFor(identity)
		if err != nil || b != all[0] {
			t.Fatalf("BucketFor under V1 = %v, %v; want bucket 000", b, err)
		}
	}
	_, err = kg.BucketSchemeV1.Bucket(1)
	wantCode(t, err, kg.ErrBucketInvalid)
	_, err = kg.BucketSchemeV1.Bucket(-1)
	wantCode(t, err, kg.ErrBucketInvalid)
	unknown := kg.BucketScheme(0)
	if unknown.Count() != 0 {
		t.Fatal("an unknown scheme has a count")
	}
	_, err = unknown.Bucket(0)
	wantCode(t, err, kg.ErrBucketInvalid)
	_, err = unknown.Buckets()
	wantCode(t, err, kg.ErrBucketInvalid)
	_, err = unknown.BucketFor(stringer("a"))
	wantCode(t, err, kg.ErrBucketInvalid)
	_, err = kg.BucketSchemeV1.BucketFor(nil)
	wantCode(t, err, kg.ErrIdentifierInvalid)
	_, err = kg.BucketSchemeV1.BucketFor(stringer(""))
	wantCode(t, err, kg.ErrIdentifierInvalid)

	// A forgotten bucket fails closed in every listing builder.
	p := tenanttest.Paired(t)
	if (kg.FixedBucket{}).String() != "" {
		t.Fatal("the zero bucket renders")
	}
	_, err = kg.TenantIndexPartition(p.A.Scope, "STATE", kg.FixedBucket{})
	wantCode(t, err, kg.ErrBucketInvalid)
	_, err = kg.InventoryPartition(p.A.Scope, kg.FixedBucket{})
	wantCode(t, err, kg.ErrBucketInvalid)
	_, err = kg.PlatformIndexPartition(p.Platform.Scope, "DUE", kg.FixedBucket{})
	wantCode(t, err, kg.ErrBucketInvalid)
}

func TestListingQualifiersAreBounded(t *testing.T) {
	p := tenanttest.Paired(t)
	q := kg.By(mustId(t, "X"))
	_, err := kg.TenantIndexPartition(p.A.Scope, "STATE", bucket0(t), q, q, q, q, q)
	wantCode(t, err, kg.ErrKeyInvalid)
	_, err = kg.TenantIndexPartition(p.A.Scope, "STATE", bucket0(t), kg.Qualifier{})
	wantCode(t, err, kg.ErrKeyInvalid)
	_, err = kg.TenantIndexPartition(p.A.Scope, "STATE", bucket0(t), kg.By(stringer("a#b")))
	wantCode(t, err, kg.ErrIdentifierInvalid)
	_, err = kg.TenantIndexPartition(p.A.Scope, "state", bucket0(t))
	wantCode(t, err, kg.ErrTokenInvalid)
	if (kg.IndexKey{}).Scope().Validate() == nil || !(kg.IndexKey{}).IsZero() {
		t.Fatal("the zero index key claims a scope")
	}
}

func TestZeroKeysClaimNoScope(t *testing.T) {
	for name, scope := range map[string]sk.DataScope{
		"partition": kg.PartitionKey{}.Scope(),
		"orch":      kg.OrchPartitionKey{}.Scope(),
		"auth":      kg.AuthPartitionKey{}.Scope(),
		"erasure":   kg.ErasurePartitionKey{}.Scope(),
		"index":     kg.IndexKey{}.Scope(),
	} {
		if scope.Validate() == nil {
			t.Errorf("the zero %s key reports a usable scope", name)
		}
	}
	if !(kg.PartitionKey{}).IsZero() || !(kg.OrchPartitionKey{}).IsZero() || !(kg.AuthPartitionKey{}).IsZero() ||
		!(kg.ErasurePartitionKey{}).IsZero() {
		t.Fatal("a zero key does not report IsZero")
	}
}

func TestErrorsCarryAStableCodeAndNoInput(t *testing.T) {
	secret := "tenant-secret-value#"
	_, err := kg.ParseId(secret)
	if err == nil || strings.Contains(err.Error(), secret) || !strings.HasPrefix(err.Error(), string(kg.CodeIdentifierInvalid)) {
		t.Fatalf("error %v leaks its input or lacks its code", err)
	}
	if got := (&kg.Error{Code: kg.CodeKeyTooLong}).Error(); got != "key_too_long" {
		t.Fatalf("a detail-less error renders %q", got)
	}
	if errors.Is(err, kg.ErrTokenInvalid) {
		t.Fatal("errors.Is matched a different code")
	}
	if errors.Is(err, errors.New("key_identifier_invalid")) {
		t.Fatal("errors.Is matched a foreign error type")
	}
}
