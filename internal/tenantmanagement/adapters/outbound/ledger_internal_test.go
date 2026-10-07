package outbound

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	kg "github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/memtable"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/memtable/memtabletest"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/tenantmanagement/domain"
)

// The DATA-16 never-reuse ledger (ADR-0013 clause 8; ledger.go). Every test
// here runs Tenant A and Tenant B with identical identities, and refuses the
// platform scope, so a ledger that keyed by anything but the tenant, or let
// one tenant's tombstone touch another, fails here.

// tenantLedgerTemplate is the ledger's leading prefix. No API role holds it:
// FN-WRK-29 is the ledger's sole raw writer.
const tenantLedgerTemplate = "TENANT#{tenantId}#ERASURE#"

func residencyOf(t *testing.T) domain.ResidencyEligibility {
	t.Helper()
	region, err := domain.ParseRegion(sharedRegion)
	mustOK(t, err)
	residency, err := domain.NewResidencyEligibility(region)
	mustOK(t, err)
	return residency
}

// receipt issues one of the tenant's security receipts. Sequence 1 is the
// bootstrap receipt; the lifecycle receipts follow it.
func receipt(t *testing.T, scope sk.DataScope, kind domain.ReceiptKind, sequence uint64) domain.SecurityReceipt {
	t.Helper()
	r, err := domain.NewSecurityReceipt(scope, kind, sequence, "sjr-ledger-"+kind.String())
	mustOK(t, err)
	return r
}

// reservationFor opens the tenant's erasure record against its bootstrap
// receipt, as the bootstrap alias does.
func reservationFor(t *testing.T, scope sk.DataScope) domain.TenantErasureRecord {
	t.Helper()
	record, err := domain.ReserveErasureRecord(scope, receipt(t, scope, domain.ReceiptTenantBootstrap, 1))
	mustOK(t, err)
	return record
}

// bootstrapActive runs the bootstrap transaction for a new tenant and saves
// its activation, the way the harness seeds an admissible tenant.
func bootstrapActive(t *testing.T, store *MemoryStore, scope sk.DataScope, residency domain.ResidencyEligibility) domain.TenantAccount {
	t.Helper()
	ctx := context.Background()
	provisioned, err := domain.ProvisionAccount(scope, residency)
	mustOK(t, err)
	mustOK(t, store.Bootstrapper().Bootstrap(ctx, scope, provisioned, reservationFor(t, scope)))
	active, err := provisioned.Activate()
	mustOK(t, err)
	mustOK(t, store.Administration().Save(ctx, scope, active, provisioned.TenantEpoch()))
	return active
}

// toTerminalIntent walks an active account to terminal_receipt_pending
// through ordinary, epoch-conditioned saves, and returns it with the
// terminal-intent receipt that tombstones it.
func toTerminalIntent(t *testing.T, store *MemoryStore, scope sk.DataScope) (domain.TenantAccount, domain.SecurityReceipt) {
	t.Helper()
	ctx := context.Background()
	account, err := store.Accounts().Load(ctx, scope)
	mustOK(t, err)
	steps := []func(domain.TenantAccount) (domain.TenantAccount, error){
		domain.TenantAccount.RequestSuspension,
		func(a domain.TenantAccount) (domain.TenantAccount, error) {
			return a.ApplyLifecycleStartFence(receipt(t, scope, domain.ReceiptLifecycleStartFence, 2))
		},
		domain.TenantAccount.BeginFinalSecurityCheck,
		func(a domain.TenantAccount) (domain.TenantAccount, error) {
			return a.ApplySecurityNegative(receipt(t, scope, domain.ReceiptSecurityNegative, 3))
		},
		domain.TenantAccount.RequestOffboarding,
		domain.TenantAccount.BeginFencing,
		domain.TenantAccount.AwaitErasureStartFence,
		func(a domain.TenantAccount) (domain.TenantAccount, error) {
			return a.ApplyErasureStartFence(receipt(t, scope, domain.ReceiptErasureStartFence, 4))
		},
		domain.TenantAccount.BeginDeletion,
		domain.TenantAccount.BeginVerification,
		domain.TenantAccount.AwaitTerminalIntent,
	}
	for _, step := range steps {
		next, err := step(account)
		mustOK(t, err)
		mustOK(t, store.Administration().Save(ctx, scope, next, account.TenantEpoch()))
		account = next
	}
	return account, receipt(t, scope, domain.ReceiptErasureTerminalIntent, 5)
}

func terminationOver(t *testing.T, store *MemoryStore) *application.TerminationService {
	t.Helper()
	svc, err := application.NewTerminationService(store.Accounts(), store.Termination())
	mustOK(t, err)
	return svc
}

func provisioningOver(t *testing.T, store *MemoryStore) *application.ProvisioningService {
	t.Helper()
	svc, err := application.NewProvisioningService(store.Ledger(), store.Bootstrapper())
	mustOK(t, err)
	return svc
}

// tombstone takes a seeded, active tenant to its tombstone through the
// terminal use case, and returns the tombstoned account.
func tombstone(t *testing.T, store *MemoryStore, p tenanttest.Pair, f tenanttest.Fixture) domain.TenantAccount {
	t.Helper()
	pending, terminal := toTerminalIntent(t, store, f.Scope)
	account, err := terminationOver(t, store).ApplyErasureTerminalIntent(context.Background(), p.Platform.Context, terminal, pending.TenantEpoch())
	mustOK(t, err)
	if !account.IsTombstoned() {
		t.Fatalf("%s: the terminal transaction left the account %s", f.Name, account.State())
	}
	return account
}

func provisioningRequest(t *testing.T, tenant sk.TenantId) domain.TenantProvisioningRequest {
	t.Helper()
	hash, err := domain.ParseRequestHash("sha256:" + strings.Repeat("ab", 32))
	mustOK(t, err)
	request, err := domain.RequestProvisioning(hash, tenant)
	mustOK(t, err)
	return request
}

// ledgerSnapshot is every ledger item and its record bytes, so two readings
// compare.
func ledgerSnapshot(t *testing.T, store *MemoryStore) map[string]string {
	t.Helper()
	store.mu.RLock()
	defer store.mu.RUnlock()
	out := map[string]string{}
	for _, item := range memtabletest.Items(t, store.ledger.table) {
		out[item.PK+"|"+item.SK] = string(item.Record)
	}
	return out
}

func standingOf(t *testing.T, store *MemoryStore, scope sk.DataScope) domain.TenantIdStanding {
	t.Helper()
	standing, err := store.Ledger().Standing(context.Background(), scope)
	mustOK(t, err)
	return standing
}

// thirdTenant is an identifier neither fixture holds, generated from a fixed
// clock and entropy so the test stays deterministic.
func thirdTenant(t *testing.T) sk.TenantId {
	t.Helper()
	id, err := sk.GenerateTenantId(sk.NewFixedClock(time.Date(2026, 9, 24, 0, 0, 0, 0, time.UTC)), bytes.NewReader(bytes.Repeat([]byte{7}, 10)))
	mustOK(t, err)
	return id
}

// --- re-provisioning is denied --------------------------------------------------

// ADR-0013's never-reuse fixture: Tenant A is provisioned, served and taken
// to its tombstone, and then neither the exact tenant-id check nor the
// bootstrap transaction will provision its identifier again, whatever the
// request. Tenant B, holding the identical identities in everything else, is
// provisioned after A's tombstone exactly as it would have been before it.
func TestTenantIsolationReprovisioningATombstonedIdIsDenied(t *testing.T) {
	p := tenanttest.Paired(t)
	store := NewMemoryStore()
	ctx := context.Background()
	seed(t, store, p.A.Scope)
	tombstone(t, store, p, p.A)
	if standing := standingOf(t, store, p.A.Scope); !standing.IsTombstoned() || standing.PermitsProvisioning() {
		t.Fatalf("tenant A's standing after its tombstone: %+v", standing)
	}

	provisioning := provisioningOver(t, store)
	if _, err := provisioning.ReserveTenantId(ctx, p.Platform.Context, provisioningRequest(t, p.A.Tenant)); !errors.Is(err, application.ErrTenantIdNotReusable) {
		t.Fatalf("the exact tenant-id check on a tombstoned id = %v, want ErrTenantIdNotReusable", err)
	}
	before := ledgerSnapshot(t, store)
	store.log.enabled = true
	fresh, err := domain.ProvisionAccount(p.A.Scope, residencyOf(t))
	mustOK(t, err)
	if err := store.Bootstrapper().Bootstrap(ctx, p.A.Scope, fresh, reservationFor(t, p.A.Scope)); !errors.Is(err, application.ErrTenantIdNotReusable) {
		t.Fatalf("a bootstrap on a tombstoned id = %v, want ErrTenantIdNotReusable", err)
	}
	if writes := writesOf(store.log); len(writes) != 0 {
		t.Fatalf("a refused bootstrap wrote %+v", writes)
	}
	if !reflect.DeepEqual(before, ledgerSnapshot(t, store)) {
		t.Fatal("a refused bootstrap changed the ledger")
	}
	account, err := store.Accounts().Load(ctx, p.A.Scope)
	mustOK(t, err)
	if !account.IsTombstoned() {
		t.Fatalf("a refused bootstrap replaced the tombstoned account with %s", account.State())
	}

	// Tenant B is unaffected: unseen before, provisioned through the same
	// check and transaction, reserved after.
	if standing := standingOf(t, store, p.B.Scope); !standing.PermitsProvisioning() {
		t.Fatalf("tenant A's tombstone changed tenant B's standing: %+v", standing)
	}
	reserved, err := provisioning.ReserveTenantId(ctx, p.Platform.Context, provisioningRequest(t, p.B.Tenant))
	mustOK(t, err)
	_, accountB, err := provisioning.Bootstrap(ctx, p.Platform.Context, reserved, receipt(t, p.B.Scope, domain.ReceiptTenantBootstrap, 1), residencyOf(t))
	if err != nil || accountB.State() != domain.LifecycleProvisioning {
		t.Fatalf("tenant B's provisioning after tenant A's tombstone: %v %v", accountB.State(), err)
	}
	if standing := standingOf(t, store, p.B.Scope); !standing.PermitsAdmission() || standing.IsTombstoned() {
		t.Fatalf("tenant B after its bootstrap: %+v", standing)
	}
	if standing := standingOf(t, store, p.A.Scope); !standing.IsTombstoned() {
		t.Fatal("tenant B's bootstrap changed tenant A's standing")
	}

	// The platform scope provisions nothing and has no standing.
	if _, err := store.Ledger().Standing(ctx, sk.PlatformScope()); !errors.Is(err, errPlatformScope) {
		t.Errorf("the platform scope's standing = %v, want errPlatformScope", err)
	}
	if _, err := provisioning.ReserveTenantId(ctx, p.A.Context, provisioningRequest(t, thirdTenant(t))); !errors.Is(err, application.ErrNotPlatformScoped) {
		t.Errorf("a tenant context reserving an id = %v, want ErrNotPlatformScoped", err)
	}
}

// A reserved identifier is refused too, while its tenant is live: a second
// bootstrap is not an upsert, and the account it would have replaced is the
// one still stored, at the same epoch.
func TestTenantIsolationReprovisioningAReservedActiveIdIsDenied(t *testing.T) {
	p := tenanttest.Paired(t)
	store := NewMemoryStore()
	ctx := context.Background()
	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		seed(t, store, f.Scope)
	}
	provisioning := provisioningOver(t, store)
	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		live, err := store.Accounts().Load(ctx, f.Scope)
		mustOK(t, err)
		if _, err := provisioning.ReserveTenantId(ctx, p.Platform.Context, provisioningRequest(t, f.Tenant)); !errors.Is(err, application.ErrTenantIdNotReusable) {
			t.Errorf("%s: the exact tenant-id check on a live id = %v, want ErrTenantIdNotReusable", f.Name, err)
		}
		before := ledgerSnapshot(t, store)
		store.log.enabled, store.log.entries = true, nil
		fresh, err := domain.ProvisionAccount(f.Scope, residencyOf(t))
		mustOK(t, err)
		if err := store.Bootstrapper().Bootstrap(ctx, f.Scope, fresh, reservationFor(t, f.Scope)); !errors.Is(err, application.ErrTenantIdNotReusable) {
			t.Errorf("%s: a second bootstrap = %v, want ErrTenantIdNotReusable", f.Name, err)
		}
		if writes := writesOf(store.log); len(writes) != 0 {
			t.Errorf("%s: a refused bootstrap wrote %+v", f.Name, writes)
		}
		store.log.enabled = false
		if !reflect.DeepEqual(before, ledgerSnapshot(t, store)) {
			t.Errorf("%s: a refused bootstrap changed the ledger", f.Name)
		}
		after, err := store.Accounts().Load(ctx, f.Scope)
		mustOK(t, err)
		if after.State() != domain.LifecycleActive || after.TenantEpoch() != live.TenantEpoch() {
			t.Errorf("%s: a refused bootstrap replaced the live account: %s epoch %d", f.Name, after.State(), after.TenantEpoch())
		}
	}

	// An account filed without its reservation, which only writing around the
	// bootstrap transaction can produce, still makes the identifier used.
	third := sk.TenantScope(thirdTenant(t))
	planted, err := domain.ProvisionAccount(third, residencyOf(t))
	mustOK(t, err)
	pk, err := accountKey(third)
	mustOK(t, err)
	mustOK(t, store.auth.put(pk, kg.Meta(), accountRecordOf(planted)))
	if err := store.Bootstrapper().Bootstrap(ctx, third, planted, reservationFor(t, third)); !errors.Is(err, application.ErrTenantIdNotReusable) {
		t.Errorf("a bootstrap over an account with no reservation = %v, want ErrTenantIdNotReusable", err)
	}
	if standing := standingOf(t, store, third); standing.IsReserved() {
		t.Error("a refused bootstrap left a reservation behind")
	}
}

// A refused bootstrap leaves no reservation, no account and no registry
// entry, whichever condition refused it; and one that was refused because the
// identifier's reservation was taken first leaves nothing of its own either.
func TestTenantIsolationARefusedBootstrapLeavesNoReservationAccountOrRegistryEntry(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	residency := residencyOf(t)
	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		store := NewMemoryStore()
		provisioned, err := domain.ProvisionAccount(f.Scope, residency)
		mustOK(t, err)
		active, err := provisioned.Activate()
		mustOK(t, err)
		other := p.B
		if f.Name == p.B.Name {
			other = p.A
		}
		refusals := map[string]func() error{
			"an account past provisioning": func() error {
				return store.Bootstrapper().Bootstrap(ctx, f.Scope, active, reservationFor(t, f.Scope))
			},
			"the other tenant's reservation": func() error {
				return store.Bootstrapper().Bootstrap(ctx, f.Scope, provisioned, reservationFor(t, other.Scope))
			},
			"the platform scope": func() error {
				return store.Bootstrapper().Bootstrap(ctx, sk.PlatformScope(), provisioned, reservationFor(t, f.Scope))
			},
		}
		for name, refuse := range refusals {
			if err := refuse(); err == nil {
				t.Errorf("%s %s: accepted", f.Name, name)
			}
		}
		ledgerItems, authItems, orchItems := memtabletest.Items(t, store.ledger.table), memtabletest.Items(t, store.auth.table), memtabletest.Items(t, store.orch.table)
		if len(ledgerItems) != 0 || len(authItems) != 0 || len(orchItems) != 0 {
			t.Errorf("%s: refused bootstraps left items: ledger %d auth %d orch %d", f.Name,
				len(ledgerItems), len(authItems), len(orchItems))
		}
		page, err := store.Administration().List(ctx, sk.PlatformScope(), application.PageRequest{Limit: 10})
		mustOK(t, err)
		if len(page.Items) != 0 {
			t.Errorf("%s: a refused bootstrap is listed: %+v", f.Name, page.Items)
		}
		if standing := standingOf(t, store, f.Scope); standing.IsReserved() {
			t.Errorf("%s: a refused bootstrap reserved the id", f.Name)
		}
	}

	// The race the condition exists for: the check passed, then another
	// bootstrap reserved the identifier first. The loser writes nothing.
	store := NewMemoryStore()
	provisioning := provisioningOver(t, store)
	checked, err := provisioning.ReserveTenantId(ctx, p.Platform.Context, provisioningRequest(t, p.A.Tenant))
	mustOK(t, err)
	winner, err := domain.ProvisionAccount(p.A.Scope, residency)
	mustOK(t, err)
	mustOK(t, store.Bootstrapper().Bootstrap(ctx, p.A.Scope, winner, reservationFor(t, p.A.Scope)))
	before := ledgerSnapshot(t, store)
	store.log.enabled = true
	if _, _, err := provisioning.Bootstrap(ctx, p.Platform.Context, checked, receipt(t, p.A.Scope, domain.ReceiptTenantBootstrap, 1), residency); !errors.Is(err, application.ErrTenantIdNotReusable) {
		t.Fatalf("the losing bootstrap = %v, want ErrTenantIdNotReusable", err)
	}
	if writes := writesOf(store.log); len(writes) != 0 || !reflect.DeepEqual(before, ledgerSnapshot(t, store)) {
		t.Fatalf("the losing bootstrap wrote %+v", writes)
	}
}

// --- the tombstone is written once ------------------------------------------------

// The terminal transaction appends the tombstone and writes the tombstoned
// account together, and exactly once: a second terminal attempt, through the
// use case or straight at the port, is refused and changes nothing, and no
// account save reaches the tombstoned tenant or writes a tombstoned account
// without the ledger.
func TestTenantIsolationTheTombstoneIsWrittenExactlyOnce(t *testing.T) {
	p := tenanttest.Paired(t)
	store := NewMemoryStore()
	ctx := context.Background()
	seed(t, store, p.A.Scope)
	seed(t, store, p.B.Scope)

	pending, terminal := toTerminalIntent(t, store, p.A.Scope)
	store.log.enabled = true
	tombstoned, err := terminationOver(t, store).ApplyErasureTerminalIntent(ctx, p.Platform.Context, terminal, pending.TenantEpoch())
	mustOK(t, err)
	accountKeyA, err := accountKey(p.A.Scope)
	mustOK(t, err)
	tombstoneKeyA, err := tombstoneKey(p.A.Scope)
	mustOK(t, err)
	writes := writesOf(store.log)
	if len(writes) != 2 || writes[0].space != spaceErasure || writes[0].partition != tombstoneKeyA.String() ||
		writes[1].space != spaceAuth || writes[1].partition != accountKeyA.String() {
		t.Fatalf("the terminal transaction wrote %+v, want the tombstone and the account", writes)
	}
	var stored tombstoneRecord
	found, err := store.ledger.get(tombstoneKeyA, kg.Meta(), &stored)
	mustOK(t, err)
	storedRecord, storedEntry, err := stored.domain(p.A.Scope)
	if !found || err != nil || !storedRecord.IsTombstoned() || storedEntry.Kind() != domain.ErasureTombstone || storedEntry.Subject() != terminal.Identity() {
		t.Fatalf("the tombstone item holds %+v (%v)", stored, err)
	}
	record, err := store.Termination().Reservation(ctx, p.A.Scope)
	mustOK(t, err)
	if record.IsTombstoned() || record.LastSequence() != 0 {
		t.Fatal("the terminal transaction rewrote the reservation")
	}

	before := ledgerSnapshot(t, store)
	store.log.entries = nil
	again := receipt(t, p.A.Scope, domain.ReceiptErasureTerminalIntent, 6)
	if _, err := terminationOver(t, store).ApplyErasureTerminalIntent(ctx, p.Platform.Context, again, tombstoned.TenantEpoch()); !errors.Is(err, application.ErrTenantTombstoned) {
		t.Errorf("a second terminal attempt = %v, want ErrTenantTombstoned", err)
	}
	second, entry, err := record.Tombstone(again)
	mustOK(t, err)
	for name, epoch := range map[string]uint64{"at the old epoch": pending.TenantEpoch(), "at the current epoch": tombstoned.TenantEpoch()} {
		if err := store.Termination().Terminate(ctx, p.A.Scope, tombstoned, second, entry, epoch); !errors.Is(err, application.ErrTenantTombstoned) {
			t.Errorf("a second tombstone straight at the port %s = %v, want ErrTenantTombstoned", name, err)
		}
	}
	for name, save := range map[string]domain.TenantAccount{"the tombstoned account": tombstoned, "a living account": pending} {
		if err := store.Administration().Save(ctx, p.A.Scope, save, tombstoned.TenantEpoch()); err == nil {
			t.Errorf("saving %s over the tombstone was accepted", name)
		}
	}
	if w := writesOf(store.log); len(w) != 0 || !reflect.DeepEqual(before, ledgerSnapshot(t, store)) {
		t.Errorf("refused terminal attempts wrote %+v", w)
	}

	// Tenant B is untouched, and a save cannot put Tenant B in the terminal
	// state around the terminal transaction.
	liveB, err := store.Accounts().Load(ctx, p.B.Scope)
	mustOK(t, err)
	if liveB.State() != domain.LifecycleActive || standingOf(t, store, p.B.Scope).IsTombstoned() {
		t.Fatal("tenant A's terminal transaction reached tenant B")
	}
	pendingB, terminalB := toTerminalIntent(t, store, p.B.Scope)
	tombstonedB, err := pendingB.ApplyErasureTerminalIntent(terminalB)
	mustOK(t, err)
	if err := store.Administration().Save(ctx, p.B.Scope, tombstonedB, pendingB.TenantEpoch()); !errors.Is(err, application.ErrIllegalTransition) {
		t.Errorf("a save that tombstones without the ledger = %v, want ErrIllegalTransition", err)
	}
	// Tenant A's receipt cannot tombstone Tenant B.
	if _, err := terminationOver(t, store).ApplyErasureTerminalIntent(ctx, p.Platform.Context, terminal, pendingB.TenantEpoch()); !errors.Is(err, application.ErrTenantTombstoned) {
		t.Errorf("tenant A's receipt replayed = %v, want ErrTenantTombstoned (it names tenant A)", err)
	}
	if standingOf(t, store, p.B.Scope).IsTombstoned() {
		t.Fatal("tenant B was tombstoned by another tenant's receipt")
	}
	// A terminal transaction the port is handed for the wrong tenant, or
	// under the platform scope, is refused.
	if err := store.Termination().Terminate(ctx, p.B.Scope, tombstoned, second, entry, pendingB.TenantEpoch()); !errors.Is(err, application.ErrScopeMismatch) {
		t.Errorf("tenant A's tombstone under tenant B = %v, want ErrScopeMismatch", err)
	}
	if err := store.Termination().Terminate(ctx, sk.PlatformScope(), tombstoned, second, entry, 1); !errors.Is(err, errPlatformScope) {
		t.Errorf("the platform scope = %v, want errPlatformScope", err)
	}
	if _, err := store.Termination().Reservation(ctx, sk.PlatformScope()); !errors.Is(err, errPlatformScope) {
		t.Errorf("the platform scope's reservation = %v, want errPlatformScope", err)
	}
	if _, err := terminationOver(t, store).ApplyErasureTerminalIntent(ctx, p.A.Context, terminalB, pendingB.TenantEpoch()); !errors.Is(err, application.ErrNotPlatformScoped) {
		t.Errorf("a tenant context running the terminal transaction = %v, want ErrNotPlatformScoped", err)
	}
}

// --- admission reads the ledger ---------------------------------------------------

// Defence in depth: an account planted under a tombstoned identifier, active
// and with every other admission record still in place, admits nobody,
// because admission reads the ledger as well as the account. So does an
// account planted under an identifier no bootstrap ever reserved. Tenant B,
// seeded through the bootstrap transaction, is admitted throughout.
func TestTenantIsolationAdmissionRefusesAnAccountPlantedUnderATombstonedId(t *testing.T) {
	p := tenanttest.Paired(t)
	store := NewMemoryStore()
	ctx := context.Background()
	seed(t, store, p.A.Scope)
	seed(t, store, p.B.Scope)
	admission, err := application.NewAdmissionService(
		store.Accounts(), store.Memberships(), store.Placements(), store.Entitlements(), store.Authorities(), store.Allowlist(),
		store.Ledger(), sk.NewFixedClock(p.Now),
	)
	mustOK(t, err)
	admit := func(f tenanttest.Fixture) (error, error) {
		requested, err := domain.ParseRequestedTenant(f.Tenant.String())
		mustOK(t, err)
		_, actorErr := admission.AdmitActor(ctx, application.ActorAdmissionRequest{
			Actor: verified(sharedSubject), Requested: requested, Context: boundedContextOf(t), Nonce: "req_ledger",
		})
		_, serviceErr := admission.AdmitService(ctx, application.ServiceAdmissionRequest{
			Service: sk.ServiceScheduler, CommandFamily: sharedFamily, Requested: requested, Context: boundedContextOf(t), Nonce: "req_ledger",
		})
		return actorErr, serviceErr
	}
	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		if actorErr, serviceErr := admit(f); actorErr != nil || serviceErr != nil {
			t.Fatalf("%s before: %v %v", f.Name, actorErr, serviceErr)
		}
	}

	live, err := store.Accounts().Load(ctx, p.A.Scope)
	mustOK(t, err)
	tombstone(t, store, p, p.A)
	pk, err := accountKey(p.A.Scope)
	mustOK(t, err)
	mustOK(t, store.auth.put(pk, kg.Meta(), accountRecordOf(live)))
	planted, err := store.Accounts().Load(ctx, p.A.Scope)
	mustOK(t, err)
	if !planted.MayAdmit() {
		t.Fatal("the plant did not take: the account would refuse on its own")
	}
	actorErr, serviceErr := admit(p.A)
	if !errors.Is(actorErr, application.ErrTenantNotAdmissible) || !errors.Is(serviceErr, application.ErrTenantNotAdmissible) {
		t.Fatalf("an account planted under a tombstoned id: actor %v, service %v, want ErrTenantNotAdmissible", actorErr, serviceErr)
	}

	// An identifier no bootstrap reserved, with every record planted.
	third := tenanttest.Fixture{Name: "tenant C", Tenant: thirdTenant(t), Scope: sk.TenantScope(thirdTenant(t))}
	seedWithoutBootstrap(t, store, third.Scope, live)
	actorErr, serviceErr = admit(third)
	if !errors.Is(actorErr, application.ErrTenantNotAdmissible) || !errors.Is(serviceErr, application.ErrTenantNotAdmissible) {
		t.Fatalf("an account no bootstrap reserved: actor %v, service %v, want ErrTenantNotAdmissible", actorErr, serviceErr)
	}

	if actorErr, serviceErr := admit(p.B); actorErr != nil || serviceErr != nil {
		t.Fatalf("tenant B after tenant A's tombstone: %v %v", actorErr, serviceErr)
	}
}

func verified(subject string) sk.Principal {
	return sk.Principal{Subject: subject, SessionId: "ses_" + subject, Verified: true}
}

// seedWithoutBootstrap files every admission record for a tenant, the
// account included, straight into the AUTH namespace: what a writer that went
// around the bootstrap transaction would leave.
func seedWithoutBootstrap(t *testing.T, store *MemoryStore, scope sk.DataScope, like domain.TenantAccount) {
	t.Helper()
	provisioned, err := domain.ProvisionAccount(scope, like.Residency())
	mustOK(t, err)
	active, err := provisioned.Activate()
	mustOK(t, err)
	pk, err := accountKey(scope)
	mustOK(t, err)
	mustOK(t, store.auth.put(pk, kg.Meta(), accountRecordOf(active)))
	grants, err := sk.NewGrantSet(tenanttest.FullGrants...)
	mustOK(t, err)
	membership, err := domain.GrantMembership(scope, sharedSubject, grants)
	mustOK(t, err)
	region, err := domain.ParseRegion(sharedRegion)
	mustOK(t, err)
	placement, err := domain.PlaceTenant(scope, domain.CellId(tenanttest.CellPrimary), region)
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
	mustOK(t, store.PutMembership(scope, membership))
	mustOK(t, store.PutPlacement(scope, placement))
	mustOK(t, store.PutEntitlements(scope, profile))
	mustOK(t, store.PutAuthority(scope, binding))
	mustOK(t, store.Allow(scope, sk.ServiceScheduler, sharedFamily))
}

// --- nothing else reaches the ledger -----------------------------------------------

// Structurally: the ORCH path, the AUTH namespace, a staged item and an
// inventory entry hold nothing from which a ledger item can be reached; the
// files that are those namespaces never name a ledger builder, key type,
// record or namespace; the ledger namespace stages a create and reads, and
// has no other method; nothing in the package deletes an item except the
// compensating undo of a failed transaction's own write; and its create is
// called from the bootstrap and terminal transactions and nowhere else.
func TestTenantIsolationLedgerIsUnreachableFromOrchAuthAndErasurePaths(t *testing.T) {
	forbidden := map[reflect.Type]string{
		reflect.TypeOf(ledgerNamespace{}):        "the DATA-16 ledger namespace",
		reflect.TypeOf(kg.ErasurePartitionKey{}): "a ledger partition key",
		reflect.TypeOf(reservationRecord{}):      "a never-reuse reservation",
		reflect.TypeOf(tombstoneRecord{}):        "a tombstone",
		reflect.TypeOf(MemoryStore{}):            "the store that owns the ledger",
	}
	for _, root := range []reflect.Type{
		reflect.TypeOf(accountRegistry{}), reflect.TypeOf(orchNamespace{}),
		reflect.TypeOf(authNamespace{}), reflect.TypeOf(listingEntry{}), reflect.TypeOf(staged{}),
		reflect.TypeOf(InventoryEntry{}),
	} {
		seen := map[reflect.Type]bool{}
		reachableTypes(root, seen)
		for typ := range seen {
			if what, bad := forbidden[typ]; bad {
				t.Errorf("%s reaches %s (%s)", root, what, typ)
			}
		}
	}

	ledgerNames := map[string]bool{}
	for _, name := range strings.Fields("TenantErasurePartition ErasurePartitionKey ledgerNamespace ledger ledgerPartition " +
		"reservationKey tombstoneKey reservationRecord reservationRecordOf tombstoneRecord tombstoneRecordOf reservationType tombstoneType " +
		"spaceErasure standing tombstoned") {
		ledgerNames[name] = true
	}
	for _, file := range []string{"orch.go", "auth.go", "inventory.go", "table.go"} {
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		mustOK(t, err)
		ast.Inspect(parsed, func(n ast.Node) bool {
			if ident, ok := n.(*ast.Ident); ok && ledgerNames[ident.Name] {
				t.Errorf("%s names %s: only the bootstrap and terminal transactions reach the ledger", file, ident.Name)
			}
			return true
		})
	}

	methods := map[string]bool{}
	ptr := reflect.TypeOf(&ledgerNamespace{})
	for i := 0; i < ptr.NumMethod(); i++ {
		methods[ptr.Method(i).Name] = true
	}
	// Unexported methods are not in the reflect method set, so read them
	// from the source: every method declared on ledgerNamespace.
	declared := map[string]bool{}
	sources, err := filepath.Glob("*.go")
	mustOK(t, err)
	fset := token.NewFileSet()
	creators := map[string]bool{}
	deleters := map[string]bool{}
	for _, file := range sources {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(fset, file, nil, 0)
		mustOK(t, err)
		for _, decl := range parsed.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			onLedger := false
			if fn.Recv != nil && len(fn.Recv.List) == 1 {
				if star, ok := fn.Recv.List[0].Type.(*ast.StarExpr); ok {
					if ident, ok := star.X.(*ast.Ident); ok && ident.Name == "ledgerNamespace" {
						declared[fn.Name.Name] = true
						onLedger = true
					}
				}
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				if ident, ok := call.Fun.(*ast.Ident); ok && ident.Name == "delete" && len(call.Args) > 0 {
					if onLedger || strings.Contains(exprText(call.Args[0]), "ledger") {
						t.Errorf("%s: %s deletes from the ledger", file, fn.Name.Name)
					}
				}
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Transact" && len(call.Args) == 3 {
					if ident, ok := call.Args[2].(*ast.Ident); !ok || ident.Name != "nil" {
						deleters[file+":"+fn.Name.Name] = true
					}
				}
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "stage" && strings.HasSuffix(exprText(sel.X), "ledger") {
					creators[fn.Name.Name] = true
				}
				return true
			})
		}
	}
	names := make([]string, 0, len(declared))
	for name := range declared {
		names = append(names, name)
	}
	sort.Strings(names)
	if strings.Join(names, ",") != "get,held,stage" {
		t.Errorf("ledgerNamespace declares %v, want exactly get, held and stage: a ledger item is never updated or deleted", names)
	}
	// The one delete in the package is the undo stage captures, which removes
	// only the item its own failed transaction created; a ledger stage is
	// always attribute_not_exists, so that is never a pre-existing item.
	if len(deleters) != 1 || !deleters["table.go:stage"] {
		t.Errorf("the package deletes items from %v, want only table.go's compensating undo", deleters)
	}
	if len(methods) != 0 {
		t.Errorf("ledgerNamespace exports %v", methods)
	}
	got := make([]string, 0, len(creators))
	for name := range creators {
		got = append(got, name)
	}
	sort.Strings(got)
	if strings.Join(got, ",") != "Terminate,bootstrapTransition" {
		t.Errorf("a ledger item is staged from %v, want only bootstrapTransition and Terminate", got)
	}
}

// exprText renders an expression's selector chain, enough to recognise which
// field a call or a delete addresses.
func exprText(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.Ident:
		return v.Name
	case *ast.SelectorExpr:
		return exprText(v.X) + "." + v.Sel.Name
	case *ast.IndexExpr:
		return exprText(v.X) + "[]"
	case *ast.StarExpr:
		return exprText(v.X)
	default:
		return ""
	}
}

// The ledger namespace's methods are typed on kg.ErasurePartitionKey. These
// method expressions stop compiling if either is widened to another key type.
var (
	_ func(*ledgerNamespace, kg.ErasurePartitionKey, kg.SortKey, any) (staged, error) = (*ledgerNamespace).stage
	_ func(*ledgerNamespace, kg.ErasurePartitionKey, kg.SortKey, any) (bool, error)   = (*ledgerNamespace).get
	_ func(*ledgerNamespace, kg.ErasurePartitionKey) (bool, error)                    = (*ledgerNamespace).held
)

// Behaviourally, for Tenant A and Tenant B: the ORCH and AUTH writers, handed
// the ledger's own TYPE and identity, write under their own prefixes and leave
// the ledger as it was; and an erasure worker that deletes every item the
// tenant's clause 9 inventory enumerates, which is the only enumeration an
// erasure, export or restore worker is given, removes the tenant's account
// and leaves the reservation and the tombstone, so the identifier stays
// unprovisionable after its data is gone.
func TestTenantIsolationOrchAuthAndErasureWritersCannotReachTheLedger(t *testing.T) {
	p := tenanttest.Paired(t)
	store := NewMemoryStore()
	ctx := context.Background()
	seed(t, store, p.A.Scope)
	seed(t, store, p.B.Scope)
	tombstone(t, store, p, p.A)
	before := ledgerSnapshot(t, store)
	if len(before) != 3 {
		t.Fatalf("the ledger holds %d items, want two reservations and one tombstone", len(before))
	}

	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		ledgerPrefix := prefixFor(tenantLedgerTemplate, f.Tenant)
		for _, typ := range []kg.AggregateType{reservationType, tombstoneType} {
			ledgerKey, err := ledgerPartition(f.Scope, typ)
			mustOK(t, err)
			orchKey, err := kg.TenantOrchPartition(f.Scope, typ, f.Tenant)
			mustOK(t, err)
			authKey, err := kg.TenantAuthPartition(f.Scope, typ, f.Tenant)
			mustOK(t, err)
			for _, k := range []string{orchKey.String(), authKey.String()} {
				if k == ledgerKey.String() || strings.HasPrefix(k, ledgerPrefix) {
					t.Fatalf("%s: %q addresses the ledger", f.Name, k)
				}
			}
			mustOK(t, store.orch.put(orchKey, kg.Meta(), map[string]string{"state": "pending"}))
			mustOK(t, store.auth.put(authKey, kg.Meta(), map[string]string{"state": "forged"}))
		}
	}
	if !reflect.DeepEqual(before, ledgerSnapshot(t, store)) {
		t.Fatal("an ORCH or AUTH write changed the ledger")
	}

	// The erasure worker's view: the inventory. It lists no ledger item.
	for _, f := range []tenanttest.Fixture{p.A, p.B} {
		entries, err := store.Inventory(ctx, f.Scope)
		mustOK(t, err)
		for _, e := range entries {
			if strings.Contains(e.PK, "#ERASURE#") || strings.Contains(e.InventorySK, "#ERASURE#") {
				t.Errorf("%s's inventory names a ledger item: %+v", f.Name, e)
			}
		}
	}
	eraseInventoried(t, store, p.A.Scope)
	if _, err := store.Accounts().Load(ctx, p.A.Scope); !errors.Is(err, application.ErrNotFound) {
		t.Fatalf("tenant A's account after erasure: %v, want it gone", err)
	}
	if !reflect.DeepEqual(before, ledgerSnapshot(t, store)) {
		t.Fatal("the erasure worker changed the ledger")
	}
	if standing := standingOf(t, store, p.A.Scope); !standing.IsTombstoned() {
		t.Fatalf("tenant A's standing after erasure: %+v", standing)
	}
	fresh, err := domain.ProvisionAccount(p.A.Scope, residencyOf(t))
	mustOK(t, err)
	if err := store.Bootstrapper().Bootstrap(ctx, p.A.Scope, fresh, reservationFor(t, p.A.Scope)); !errors.Is(err, application.ErrTenantIdNotReusable) {
		t.Fatalf("re-provisioning tenant A once its data is erased = %v, want ErrTenantIdNotReusable", err)
	}
	if _, err := provisioningOver(t, store).ReserveTenantId(ctx, p.Platform.Context, provisioningRequest(t, p.A.Tenant)); !errors.Is(err, application.ErrTenantIdNotReusable) {
		t.Fatalf("the exact tenant-id check once tenant A's data is erased = %v, want ErrTenantIdNotReusable", err)
	}
	if _, err := store.Accounts().Load(ctx, p.B.Scope); err != nil {
		t.Fatalf("erasing tenant A reached tenant B: %v", err)
	}
}

// eraseInventoried is the erasure worker as ADR-0013 clause 6 shapes it: it
// is given the tenant's inventory and deletes exactly the base items the
// inventory names, and it holds no other key. It stands in for a worker that
// does not exist yet (FN-EVT-06B), so it lives in a test.
func eraseInventoried(t *testing.T, store *MemoryStore, scope sk.DataScope) {
	t.Helper()
	entries, err := store.Inventory(context.Background(), scope)
	mustOK(t, err)
	store.mu.Lock()
	defer store.mu.Unlock()
	for _, e := range entries {
		gone := []memtable.Delete{{PK: e.PK, SK: e.SK, Condition: memtable.Condition{IfPresent: true}}}
		mustOK(t, store.auth.table.Transact(scope, nil, gone))
	}
}

// Every ledger builder refuses the platform scope and an unset scope.
func TestTenantIsolationEveryLedgerBuilderRefusesThePlatformScope(t *testing.T) {
	p := tenanttest.Paired(t)
	builders := map[string]func(sk.DataScope) (kg.ErasurePartitionKey, error){
		"reservation": reservationKey,
		"tombstone":   tombstoneKey,
	}
	for name, build := range builders {
		if _, err := build(sk.PlatformScope()); !errors.Is(err, errPlatformScope) {
			t.Errorf("%s under the platform scope = %v, want errPlatformScope", name, err)
		}
		if _, err := build(sk.DataScope{}); !errors.Is(err, ErrUnscoped) {
			t.Errorf("%s under an unset scope = %v, want ErrUnscoped", name, err)
		}
		a, err := build(p.A.Scope)
		mustOK(t, err)
		b, err := build(p.B.Scope)
		mustOK(t, err)
		if a.String() == b.String() || !strings.HasPrefix(a.String(), prefixFor(tenantLedgerTemplate, p.A.Tenant)) ||
			!strings.HasPrefix(b.String(), prefixFor(tenantLedgerTemplate, p.B.Tenant)) {
			t.Errorf("%s: %q and %q", name, a, b)
		}
		for _, other := range []string{tenantOrchTemplate, tenantAuthTemplate, tenantInventoryTemplate} {
			if strings.HasPrefix(a.String(), prefixFor(other, p.A.Tenant)) {
				t.Errorf("%s: %q is under %s", name, a, other)
			}
		}
	}
	if _, err := ledgerPartition(sk.PlatformScope(), reservationType); !errors.Is(err, errPlatformScope) {
		t.Errorf("ledgerPartition under the platform scope = %v", err)
	}
	if _, err := NewMemoryStore().ledger.stage(kg.ErasurePartitionKey{}, kg.Meta(), nil); !errors.Is(err, errKeyNotBuilt) {
		t.Errorf("a zero ledger key = %v, want errKeyNotBuilt", err)
	}
}

// Regenerate with:
//
//	go test ./internal/tenantmanagement/adapters/outbound/ -run TestGoldenData16Keys -update
//
// The golden pins the DATA-16 ledger keys and the one leading prefix the
// ledger lives under. No API role is granted it; a change is reviewed as an
// IAM change.
func TestGoldenData16Keys(t *testing.T) {
	p := tenanttest.Paired(t)
	render := func(scope sk.DataScope) map[string]map[string]string {
		reservation, err := reservationKey(scope)
		mustOK(t, err)
		tomb, err := tombstoneKey(scope)
		mustOK(t, err)
		return map[string]map[string]string{
			"erasure.reservation": keyPair(reservation, kg.Meta()),
			"erasure.tombstone":   keyPair(tomb, kg.Meta()),
		}
	}
	golden := map[string]any{
		"leadingKeyPrefixes": map[string]string{"tenantErasure": tenantLedgerTemplate},
		"tenantA":            render(p.A.Scope),
		"tenantB":            render(p.B.Scope),
	}
	got, err := json.MarshalIndent(golden, "", "  ")
	mustOK(t, err)
	got = append(got, '\n')
	path := filepath.Join("testdata", "data16_keys.golden.json")
	if *update {
		mustOK(t, os.WriteFile(path, got, 0o644))
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s (regenerate with -update): %v", path, err)
	}
	if string(got) != string(want) {
		t.Fatalf("the DATA-16 keys changed; review the diff, then regenerate with -update\n got: %s\nwant: %s", got, want)
	}
}
