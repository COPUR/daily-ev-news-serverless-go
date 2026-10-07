package inbound

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The closed refusal set, as statusFor produces it. These are the codes a
// client may key on; unauthenticated and invalid_request_body are produced
// before a use case runs and are covered by the handler tests.
var closedSet = []string{
	"not_admitted", "model_may_not_approve", "newsletter_not_found", "newsletter_already_exists",
	"version_conflict", "illegal_transition", "version_immutable", "approval_stale", "not_approved",
	"invalid_version", "invalid_request", "internal_error",
}

// TestStatusForMapsEveryErrorInTheClosedSet pins each sentinel to one status
// and one code, and pins the ordering the service's translate forces: a domain
// refusal wrapped under the application's version-conflict or generic-refusal
// code keeps its own code, because errors.Is sees through the wrap.
func TestStatusForMapsEveryErrorInTheClosedSet(t *testing.T) {
	under := func(outer, inner error) error { return errors.Join(outer, inner) }

	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"nil", nil, http.StatusOK, ""},

		{"not admitted", application.ErrNotAdmitted, http.StatusForbidden, "not_admitted"},
		{"scope mismatch", sk.ErrScopeMismatch, http.StatusForbidden, "not_admitted"},
		{"invalid scope", domain.ErrInvalidScope, http.StatusForbidden, "not_admitted"},
		{"invalid scope under not admitted", under(application.ErrNotAdmitted, domain.ErrInvalidScope), http.StatusForbidden, "not_admitted"},

		{"model may not approve (application)", application.ErrModelMayNotApprove, http.StatusForbidden, "model_may_not_approve"},
		{"model may not approve (domain)", domain.ErrModelMayNotApprove, http.StatusForbidden, "model_may_not_approve"},
		{"model may not approve under the application code", under(application.ErrModelMayNotApprove, domain.ErrModelMayNotApprove), http.StatusForbidden, "model_may_not_approve"},

		{"not found", application.ErrNotFound, http.StatusNotFound, "newsletter_not_found"},
		{"already exists", application.ErrAlreadyExists, http.StatusConflict, "newsletter_already_exists"},

		{"illegal transition", domain.ErrIllegalTransition, http.StatusConflict, "illegal_transition"},
		{"illegal transition under version conflict", under(application.ErrVersionConflict, domain.ErrIllegalTransition), http.StatusConflict, "illegal_transition"},
		{"version immutable", domain.ErrVersionImmutable, http.StatusConflict, "version_immutable"},
		{"version immutable under version conflict", under(application.ErrVersionConflict, domain.ErrVersionImmutable), http.StatusConflict, "version_immutable"},
		{"approval stale", domain.ErrApprovalStale, http.StatusConflict, "approval_stale"},
		{"approval stale under version conflict", under(application.ErrVersionConflict, domain.ErrApprovalStale), http.StatusConflict, "approval_stale"},
		{"not approved", domain.ErrNotApproved, http.StatusConflict, "not_approved"},
		{"not approved under a refusal", under(application.ErrRefused, domain.ErrNotApproved), http.StatusConflict, "not_approved"},
		{"version conflict (application)", application.ErrVersionConflict, http.StatusConflict, "version_conflict"},
		{"version conflict (domain)", domain.ErrVersionConflict, http.StatusConflict, "version_conflict"},
		{"version conflict under version conflict", under(application.ErrVersionConflict, domain.ErrVersionConflict), http.StatusConflict, "version_conflict"},

		{"invalid version", domain.ErrInvalidVersion, http.StatusUnprocessableEntity, "invalid_version"},
		{"invalid version under a refusal", under(application.ErrRefused, domain.ErrInvalidVersion), http.StatusUnprocessableEntity, "invalid_version"},

		{"invalid command", application.ErrInvalidCommand, http.StatusBadRequest, "invalid_request"},
		{"invalid id under invalid command", under(application.ErrInvalidCommand, domain.ErrInvalidId), http.StatusBadRequest, "invalid_request"},
		{"invalid title", domain.ErrInvalidTitle, http.StatusBadRequest, "invalid_request"},
		{"invalid item", domain.ErrInvalidItem, http.StatusBadRequest, "invalid_request"},
		{"empty version under a refusal", under(application.ErrRefused, domain.ErrEmptyVersion), http.StatusBadRequest, "invalid_request"},
		{"duplicate item under a refusal", under(application.ErrRefused, domain.ErrDuplicateItem), http.StatusBadRequest, "invalid_request"},
		{"invalid actor under a refusal", under(application.ErrRefused, domain.ErrInvalidActor), http.StatusBadRequest, "invalid_request"},

		{"misconfigured", application.ErrMisconfigured, http.StatusInternalServerError, "internal_error"},
		{"refused with no domain cause", application.ErrRefused, http.StatusInternalServerError, "internal_error"},
		{"unknown state", domain.ErrUnknownState, http.StatusInternalServerError, "internal_error"},
		{"unknown state under a refusal", under(application.ErrRefused, domain.ErrUnknownState), http.StatusInternalServerError, "internal_error"},
		{"anything else", errors.New("a storage detail nobody should see"), http.StatusInternalServerError, "internal_error"},
	}

	seen := map[string]bool{}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, p := statusFor(tc.err)
			if status != tc.wantStatus || p.Code != tc.wantCode {
				t.Fatalf("statusFor = %d %q, want %d %q", status, p.Code, tc.wantStatus, tc.wantCode)
			}
			if tc.err == nil {
				return
			}
			seen[p.Code] = true
			if p.Message == "" {
				t.Error("a refusal carries no message")
			}
			if strings.Contains(p.Message, tc.err.Error()) {
				t.Errorf("the message repeats the cause: %q", p.Message)
			}
		})
	}

	got := make([]string, 0, len(seen))
	for code := range seen {
		got = append(got, code)
	}
	sort.Strings(got)
	want := append([]string{}, closedSet...)
	sort.Strings(want)
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("the codes produced are %v, want the closed set %v", got, want)
	}
}

// untouchedPorts fails the test if a use case reaches a port. A platform or
// system context is refused by scopeFor and person() before any port is asked,
// and these tests prove that ordering as well as the mapping.
type untouchedPorts struct{ t *testing.T }

func (p untouchedPorts) reached(what string) {
	p.t.Helper()
	p.t.Errorf("a refused context reached the %s port", what)
}

func (p untouchedPorts) Load(context.Context, sk.DataScope, domain.NewsletterId) (*domain.NewsletterDocument, error) {
	p.reached("Load")
	return nil, application.ErrNotFound
}

func (p untouchedPorts) LoadVersion(context.Context, sk.DataScope, domain.NewsletterId, uint64) (domain.Version, error) {
	p.reached("LoadVersion")
	return domain.Version{}, application.ErrNotFound
}

func (p untouchedPorts) Create(context.Context, sk.DataScope, sk.Epochs, *domain.NewsletterDocument, []domain.Event) error {
	p.reached("Create")
	return application.ErrRefused
}

func (p untouchedPorts) Save(context.Context, sk.DataScope, sk.Epochs, *domain.NewsletterDocument, uint64, []domain.Event) error {
	p.reached("Save")
	return application.ErrRefused
}

func (p untouchedPorts) List(context.Context, sk.DataScope, application.PageRequest) (application.DocumentPage, error) {
	p.reached("List")
	return application.DocumentPage{}, application.ErrRefused
}

func (p untouchedPorts) Put(context.Context, sk.DataScope, sk.ContentHash, []byte) error {
	p.reached("Put")
	return application.ErrRefused
}

func (p untouchedPorts) Get(context.Context, sk.DataScope, sk.ContentHash) ([]byte, error) {
	p.reached("Get")
	return nil, application.ErrNotFound
}

// useCases invokes each of the nine exported use cases under one context, as
// the routes do, and yields the error the adapter would map.
func useCases(svc *application.Service, tctx sk.TenantContext) map[string]func() error {
	ctx := context.Background()
	items := []application.ItemInput{{ArticleId: tenanttest.SharedAggregateId, Revision: 1}}
	return map[string]func() error{
		"newsletters.create": func() error {
			_, err := svc.CreateNewsletter(ctx, tctx, application.CreateNewsletterCommand{
				AssertedTenant: tenanttest.TenantARaw, Title: "t", Body: []byte("b"), Items: items})
			return err
		},
		"newsletters.create-version": func() error {
			_, err := svc.AddVersion(ctx, tctx, application.AddVersionCommand{
				AssertedTenant: tenanttest.TenantARaw, NewsletterId: "nws_2m9q4x7k3b8vn5htgpr61z", ExpectedVersion: 1, Body: []byte("b"), Items: items})
			return err
		},
		"newsletters.rollback": func() error {
			_, err := svc.RollBack(ctx, tctx, application.RollBackCommand{
				AssertedTenant: tenanttest.TenantARaw, NewsletterId: "nws_2m9q4x7k3b8vn5htgpr61z", ExpectedVersion: 2, ToVersion: 1})
			return err
		},
		"newsletters.approve": func() error {
			_, err := svc.Approve(ctx, tctx, application.ApproveCommand{
				AssertedTenant: tenanttest.TenantARaw, NewsletterId: "nws_2m9q4x7k3b8vn5htgpr61z", ExpectedVersion: 1,
				VersionNumber: 1, ContentHash: "sha256:" + tenanttest.SharedContentHash, Items: items})
			return err
		},
		"newsletters.change-lifecycle (sending)": func() error {
			_, err := svc.MarkSent(ctx, tctx, application.MarkSentCommand{
				AssertedTenant: tenanttest.TenantARaw, NewsletterId: "nws_2m9q4x7k3b8vn5htgpr61z", ExpectedVersion: 1})
			return err
		},
		"newsletters.change-lifecycle (archival)": func() error {
			_, err := svc.Archive(ctx, tctx, application.ArchiveCommand{
				AssertedTenant: tenanttest.TenantARaw, NewsletterId: "nws_2m9q4x7k3b8vn5htgpr61z", ExpectedVersion: 1, Reason: "r"})
			return err
		},
		"newsletters.get": func() error {
			_, err := svc.GetNewsletter(ctx, tctx, tenanttest.TenantARaw, "nws_2m9q4x7k3b8vn5htgpr61z")
			return err
		},
		"newsletters.versions.get": func() error {
			_, _, err := svc.GetVersion(ctx, tctx, tenanttest.TenantARaw, "nws_2m9q4x7k3b8vn5htgpr61z", 1)
			return err
		},
		"newsletters.list": func() error {
			_, err := svc.ListNewsletters(ctx, tctx, tenanttest.TenantARaw, application.PageRequest{})
			return err
		},
	}
}

// A platform context cannot act on a tenant route. Over HTTP no such context
// can be derived — admission only ever yields a tenant — so the property is
// proven where it would bite: every use case the routes call refuses it, and
// the adapter maps that refusal to the same 403 a foreign tenant gets.
func TestTenantIsolationAPlatformContextIsRefusedOnEveryRoute(t *testing.T) {
	pair := tenanttest.Paired(t)
	ports := untouchedPorts{t: t}
	svc, err := application.NewService(ports, ports, pair.Clock, pair.Ids)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	for name, call := range useCases(svc, pair.Platform.Context) {
		t.Run(name, func(t *testing.T) {
			err := call()
			if err == nil {
				t.Fatal("a platform context was admitted to a tenant route")
			}
			status, p := statusFor(err)
			if status != http.StatusForbidden || p.Code != "not_admitted" {
				t.Fatalf("mapped to %d %q, want 403 not_admitted", status, p.Code)
			}
		})
	}
}

// A system context confined to a tenant's scope may be admitted as far as the
// scope goes, but every command names the person who decided, and a service
// principal is nobody: the six commands refuse it as model_may_not_approve,
// before any port is touched.
func TestTenantIsolationASystemContextCannotDecideWhatReadersReceive(t *testing.T) {
	pair := tenanttest.Paired(t)
	ports := untouchedPorts{t: t}
	svc, err := application.NewService(ports, ports, pair.Clock, pair.Ids)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	worker, err := sk.NewSystemTenantContext(sk.ServiceReconciler, pair.A.Scope)
	if err != nil {
		t.Fatalf("NewSystemTenantContext: %v", err)
	}
	commands := []string{
		"newsletters.create", "newsletters.create-version", "newsletters.rollback", "newsletters.approve",
		"newsletters.change-lifecycle (sending)", "newsletters.change-lifecycle (archival)",
	}
	calls := useCases(svc, worker)
	for _, name := range commands {
		t.Run(name, func(t *testing.T) {
			err := calls[name]()
			if err == nil {
				t.Fatal("a service principal decided what readers receive")
			}
			status, p := statusFor(err)
			if status != http.StatusForbidden || p.Code != "model_may_not_approve" {
				t.Fatalf("mapped to %d %q, want 403 model_may_not_approve", status, p.Code)
			}
		})
	}
}
