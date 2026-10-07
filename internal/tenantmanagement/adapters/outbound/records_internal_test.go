package outbound

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// Regenerate the golden file with:
//
//	go test ./internal/tenantmanagement/adapters/outbound/ -run TestGoldenRecords -update
//
// The golden pins what every item of DATA-11 and DATA-16 holds beside its
// keys. A change to it without a change to recordSchemaVersion is a defect:
// items already written would decode differently.

// sampleRecords renders one of every record for a scope, with the in-flight
// forms (a placement move, an authority transfer, a tombstone) beside the
// settled ones, so the golden pins every optional attribute.
func sampleRecords(t *testing.T, scope sk.DataScope) map[string]any {
	t.Helper()
	tenant, ok := scope.TenantId()
	if !ok {
		t.Fatal("sampleRecords needs a tenant scope")
	}
	region, err := domain.ParseRegion(sharedRegion)
	mustOK(t, err)
	grants, err := sk.NewGrantSet(tenanttest.FullGrants...)
	mustOK(t, err)
	membership, err := domain.GrantMembership(scope, sharedSubject, grants)
	mustOK(t, err)
	placement, err := domain.PlaceTenant(scope, domain.CellId(tenanttest.CellPrimary), region)
	mustOK(t, err)
	moving, err := placement.BeginPlacementChange(domain.CellId("cell-02"), region)
	mustOK(t, err)
	budget, err := domain.ParseBudgetPolicyRef(sharedBudget)
	mustOK(t, err)
	feature, err := domain.ParseFeatureKey(sharedFeature)
	mustOK(t, err)
	profile, err := domain.GrantEntitlements(scope, 1, budget, map[domain.FeatureKey]uint64{feature: 20})
	mustOK(t, err)
	writer, err := domain.ParseWriterId(sharedWriter)
	mustOK(t, err)
	binding, err := domain.BindAuthority(scope, boundedContextOf(t), writer)
	mustOK(t, err)
	successor, err := domain.ParseWriterId("acquisition-worker")
	mustOK(t, err)
	transferring, err := binding.BeginTransfer(successor)
	mustOK(t, err)
	provisioned, err := domain.ProvisionAccount(scope, residencyOf(t))
	mustOK(t, err)
	reservation := reservationFor(t, scope)
	tombstoned, entry, err := reservation.Tombstone(receipt(t, scope, domain.ReceiptErasureTerminalIntent, 5))
	mustOK(t, err)
	return map[string]any{
		"account":             accountRecordOf(provisioned),
		"membership":          membershipRecordOf(membership),
		"placement.settled":   placementRecordOf(placement),
		"placement.fencing":   placementRecordOf(moving),
		"entitlement":         entitlementRecordOf(profile),
		"authority.current":   authorityRecordOf(binding),
		"authority.transfer":  authorityRecordOf(transferring),
		"serviceGrant":        serviceGrantRecordOf(scope, sk.ServiceScheduler, sharedFamily),
		"registry":            registryRecordOf(tenant),
		"erasure.reservation": reservationRecordOf(reservation),
		"erasure.tombstone":   tombstoneRecordOf(tombstoned, entry),
	}
}

func TestGoldenRecords(t *testing.T) {
	p := tenanttest.Paired(t)
	got, err := json.MarshalIndent(sampleRecords(t, p.A.Scope), "", "  ")
	mustOK(t, err)
	got = append(got, '\n')
	path := filepath.Join("testdata", "records.golden.json")
	if *update {
		mustOK(t, os.WriteFile(path, got, 0o644))
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s (regenerate with -update): %v", path, err)
	}
	if string(got) != string(want) {
		t.Fatalf("the stored records changed; bump recordSchemaVersion, review the diff, then regenerate with -update\n got: %s\nwant: %s", got, want)
	}
}

// codec is one record's way back to the domain and out again: it decodes
// the stored bytes under a scope, rebuilds the aggregate and renders it as a
// record once more, so a round trip compares record to record.
type codec struct {
	// state is the attribute that names a state, if the record has one.
	state     string
	roundTrip func(raw []byte, scope sk.DataScope) (any, error)
}

// decodeAs unmarshals stored bytes into a record type.
func decodeAs[R any](t *testing.T, raw []byte) R {
	t.Helper()
	var record R
	mustOK(t, json.Unmarshal(raw, &record))
	return record
}

func codecs(t *testing.T) map[string]codec {
	t.Helper()
	account := codec{"state", func(raw []byte, s sk.DataScope) (any, error) {
		a, err := decodeAs[accountRecord](t, raw).domain(s)
		return accountRecordOf(a), err
	}}
	membership := codec{"", func(raw []byte, s sk.DataScope) (any, error) {
		m, err := decodeAs[membershipRecord](t, raw).domain(s)
		return membershipRecordOf(m), err
	}}
	placement := codec{"state", func(raw []byte, s sk.DataScope) (any, error) {
		p, err := decodeAs[placementRecord](t, raw).domain(s)
		return placementRecordOf(p), err
	}}
	entitlement := codec{"", func(raw []byte, s sk.DataScope) (any, error) {
		e, err := decodeAs[entitlementRecord](t, raw).domain(s)
		return entitlementRecordOf(e), err
	}}
	authority := codec{"phase", func(raw []byte, s sk.DataScope) (any, error) {
		b, err := decodeAs[authorityRecord](t, raw).domain(s)
		return authorityRecordOf(b), err
	}}
	serviceGrant := codec{"", func(raw []byte, s sk.DataScope) (any, error) {
		granted, err := decodeAs[serviceGrantRecord](t, raw).grants(s, sk.ServiceScheduler, sharedFamily)
		if !granted {
			return nil, err
		}
		return serviceGrantRecordOf(s, sk.ServiceScheduler, sharedFamily), err
	}}
	reservation := codec{"", func(raw []byte, s sk.DataScope) (any, error) {
		r, err := decodeAs[reservationRecord](t, raw).domain(s)
		return reservationRecordOf(r), err
	}}
	tombstone := codec{"", func(raw []byte, s sk.DataScope) (any, error) {
		r, e, err := decodeAs[tombstoneRecord](t, raw).domain(s)
		return tombstoneRecordOf(r, e), err
	}}
	return map[string]codec{
		"account": account, "membership": membership, "entitlement": entitlement, "serviceGrant": serviceGrant,
		"placement.settled": placement, "placement.fencing": placement,
		"authority.current": authority, "authority.transfer": authority,
		"erasure.reservation": reservation, "erasure.tombstone": tombstone,
	}
}

// edited renders a record with its attributes changed, as a stored item a
// later read would find.
func edited(t *testing.T, record any, edit func(map[string]any)) []byte {
	t.Helper()
	raw, err := json.Marshal(record)
	mustOK(t, err)
	attrs := map[string]any{}
	mustOK(t, json.Unmarshal(raw, &attrs))
	edit(attrs)
	raw, err = json.Marshal(attrs)
	mustOK(t, err)
	return raw
}

// Every tenant-owned record read back under its own tenant's scope is the
// aggregate that was written. Read under the other tenant's scope, or the
// platform scope, it is refused as a record of another tenant; with an
// unknown schema version or a state no aggregate can be in, it is refused as
// a storage defect. Tenant A and Tenant B hold identical identities, so only
// the tenant attribute tells their records apart.
func TestTenantIsolationRecordsReadBackOnlyUnderTheirOwnTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	for _, pair := range [][2]tenanttest.Fixture{{p.A, p.B}, {p.B, p.A}} {
		own, other := pair[0], pair[1]
		written := sampleRecords(t, own.Scope)
		for name, c := range codecs(t) {
			record, ok := written[name]
			if !ok {
				t.Fatalf("no sample %s", name)
			}
			t.Run(own.Name+"/"+name, func(t *testing.T) {
				raw, err := json.Marshal(record)
				mustOK(t, err)
				back, err := c.roundTrip(raw, own.Scope)
				mustOK(t, err)
				if !reflect.DeepEqual(back, record) {
					t.Errorf("read back as %+v, want %+v", back, record)
				}
				for label, scope := range map[string]sk.DataScope{other.Name: other.Scope, "the platform": sk.PlatformScope()} {
					if _, err := c.roundTrip(raw, scope); !errors.Is(err, errRecordScope) {
						t.Errorf("read under %s: err = %v, want errRecordScope", label, err)
					}
				}
				edits := map[string]func(map[string]any){
					"a later schema": func(a map[string]any) { a["schemaVersion"] = recordSchemaVersion + 1 },
					"no schema":      func(a map[string]any) { delete(a, "schemaVersion") },
					"no tenant":      func(a map[string]any) { delete(a, "tenantId") },
					"another tenant": func(a map[string]any) { a["tenantId"] = other.Tenant.String() },
				}
				if c.state != "" {
					edits["an unknown state"] = func(a map[string]any) { a[c.state] = "SOMEWHERE_ELSE" }
				}
				for label, edit := range edits {
					want := domain.ErrInvalidStoredRecord
					if label == "no tenant" || label == "another tenant" {
						want = errRecordScope
					}
					if _, err := c.roundTrip(edited(t, record, edit), own.Scope); !errors.Is(err, want) {
						t.Errorf("%s: err = %v, want %v", label, err, want)
					}
				}
			})
		}
	}
}

// The registry entry is platform scope and names the tenant it lists; an
// entry with another schema or no valid tenant is refused.
func TestRegistryRecordsReadBackTheirTenant(t *testing.T) {
	p := tenanttest.Paired(t)
	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		record := registryRecordOf(f.Tenant)
		tenant, err := decodeAs[registryRecord](t, edited(t, record, func(map[string]any) {})).tenant()
		if err != nil || tenant != f.Tenant {
			t.Errorf("%s: read back %v, %v", f.Name, tenant, err)
		}
		for label, edit := range map[string]func(map[string]any){
			"a later schema": func(a map[string]any) { a["schemaVersion"] = recordSchemaVersion + 1 },
			"no tenant":      func(a map[string]any) { delete(a, "tenantId") },
			"not a tenant":   func(a map[string]any) { a["tenantId"] = "global" },
		} {
			if _, err := decodeAs[registryRecord](t, edited(t, record, edit)).tenant(); !errors.Is(err, domain.ErrInvalidStoredRecord) {
				t.Errorf("%s %s: err = %v, want ErrInvalidStoredRecord", f.Name, label, err)
			}
		}
	}
}
