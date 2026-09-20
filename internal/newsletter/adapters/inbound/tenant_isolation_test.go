package inbound_test

import (
	"errors"
	"net/http"
	"testing"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The transport half of the isolation gate for this context. The question
// every test here answers is the same one: can anything a caller writes — a
// path segment, a header, a body field, a shared identifier — choose which
// tenant a newsletter route acts as? Every answer is no, and every refusal is
// the same refusal.

// The path segment is an assertion. When it disagrees with the admitted tenant
// the request is refused — it is not helpfully rerouted to the admitted one.
func TestTenantIsolationPathTenantCannotSelectAnotherTenant(t *testing.T) {
	r := newRig(t)
	created := r.create(tenanttest.TenantARaw, namedNewsletter)

	// The principal stays tenant A's. The caller writes tenant B in the path.
	resp, raw := r.do(http.MethodGet, r.base(tenanttest.TenantBRaw)+"/"+created.NewsletterId, nil)
	expectRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")

	// A malformed or sentinel tenant in the path is refused the same way, on a
	// read and on a write, and the write leaves nothing behind.
	for _, bogus := range []string{"global", "public", "platform", "tnt_notarealtenantidentifier", ""} {
		resp, raw := r.do(http.MethodGet, r.base(bogus)+"/"+created.NewsletterId, nil)
		if bogus == "" {
			// An empty segment does not match the route at all.
			if resp.StatusCode == http.StatusOK {
				t.Errorf("an empty path tenant answered 200")
			}
			continue
		}
		expectRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")
		resp, raw = r.do(http.MethodPost, r.base(bogus), map[string]any{"title": "t", "body": firstBody, "items": itemBodies(articleOne)})
		expectRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")
	}
	if r.store.documents(r.pair.A.Scope) != 1 || r.store.documents(r.pair.B.Scope) != 0 {
		t.Errorf("a bogus path tenant moved a write: A has %d, B has %d", r.store.documents(r.pair.A.Scope), r.store.documents(r.pair.B.Scope))
	}
}

// A document tenant A created does not exist for tenant B: every read route
// answers as it would for an id nobody ever allocated, and every command route
// refuses the same way, so B cannot even learn that A holds that id.
func TestTenantIsolationADocumentOfTenantAIsNotFoundForTenantB(t *testing.T) {
	r := newRig(t)
	created := r.create(tenanttest.TenantARaw, namedNewsletter)
	approved := r.approveLatest(tenanttest.TenantARaw, created)

	r.principals.set(r.pair.B.Principal, nil)
	base := r.base(tenanttest.TenantBRaw)
	doc := base + "/" + created.NewsletterId
	never := base + "/" + unknownNewsletter

	resp, raw := r.do(http.MethodGet, base, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("B list: %d %s", resp.StatusCode, raw)
	}
	var page listOut
	mustJSON(t, raw, &page)
	if len(page.Items) != 0 {
		t.Fatalf("B's listing shows A's document: %+v", page)
	}

	reads := map[string]string{
		"get":          doc,
		"versions.get": doc + "/versions/1",
	}
	for name, path := range reads {
		t.Run(name, func(t *testing.T) {
			resp, raw := r.do(http.MethodGet, path, nil)
			expectRefusal(t, resp, raw, http.StatusNotFound, "newsletter_not_found")
			_, unknownRaw := r.do(http.MethodGet, never+path[len(doc):], nil)
			if string(raw) != string(unknownRaw) {
				t.Errorf("A's document and a never-allocated id answer differently to B:\n%s\n%s", raw, unknownRaw)
			}
		})
	}

	commands := map[string]struct {
		path string
		body map[string]any
	}{
		"create-version": {doc + "/versions", map[string]any{"expectedVersion": approved.Version, "body": secondBody, "items": itemBodies(articleOne)}},
		"rollback":       {doc + "/rollbacks", map[string]any{"expectedVersion": approved.Version, "toVersion": 1}},
		"approve":        {doc + "/approval", map[string]any{"expectedVersion": approved.Version, "versionNumber": 1, "contentHash": created.LatestHash, "items": itemBodies(articleOne, articleTwo)}},
		"sending":        {doc + "/sending", map[string]any{"expectedVersion": approved.Version}},
		"archival":       {doc + "/archival", map[string]any{"expectedVersion": approved.Version, "reason": "r"}},
	}
	for name, tc := range commands {
		t.Run(name, func(t *testing.T) {
			resp, raw := r.do(http.MethodPost, tc.path, tc.body)
			expectRefusal(t, resp, raw, http.StatusNotFound, "newsletter_not_found")
		})
	}

	// Nothing B did reached A's document or A's outbox.
	r.principals.set(r.pair.A.Principal, nil)
	resp, raw = r.do(http.MethodGet, r.base(tenanttest.TenantARaw)+"/"+created.NewsletterId, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("A get: %d %s", resp.StatusCode, raw)
	}
	var after documentOut
	mustJSON(t, raw, &after)
	if after != approved {
		t.Errorf("B's refused commands changed A's document: %+v", after)
	}
	if r.store.documents(r.pair.B.Scope) != 0 || r.store.committed(r.pair.B.Scope) != 0 {
		t.Errorf("B's refused commands wrote into B's partition: %d documents, %d facts", r.store.documents(r.pair.B.Scope), r.store.committed(r.pair.B.Scope))
	}
}

// Two tenants, the same newsletter id, over the wire. Scope is the only thing
// that separates the rows, so the identifier is shared on purpose.
func TestTenantIsolationTwoTenantsHoldTheSameNewsletterIdOverHttp(t *testing.T) {
	r := newRig(t)

	bodies := map[string]string{}
	for _, who := range []tenanttest.Fixture{r.pair.A, r.pair.B} {
		r.principals.set(who.Principal, nil)
		bodies[who.Name] = "Body for " + who.Name
		resp, raw := r.do(http.MethodPost, r.base(who.Tenant.String()), map[string]any{
			"newsletterId": namedNewsletter, "title": "Title for " + who.Name, "body": bodies[who.Name], "items": itemBodies(articleOne),
		})
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("%s create: %d %s", who.Name, resp.StatusCode, raw)
		}
		var out documentOut
		mustJSON(t, raw, &out)
		if out.NewsletterId != namedNewsletter {
			t.Fatalf("%s got id %q, want the shared %q; the test is vacuous", who.Name, out.NewsletterId, namedNewsletter)
		}
	}
	if r.store.documents(r.pair.A.Scope) != 1 || r.store.documents(r.pair.B.Scope) != 1 {
		t.Fatalf("rows: A %d, B %d", r.store.documents(r.pair.A.Scope), r.store.documents(r.pair.B.Scope))
	}

	for _, who := range []tenanttest.Fixture{r.pair.A, r.pair.B} {
		r.principals.set(who.Principal, nil)
		doc := r.base(who.Tenant.String()) + "/" + namedNewsletter

		resp, raw := r.do(http.MethodGet, doc, nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s get: %d %s", who.Name, resp.StatusCode, raw)
		}
		var read documentOut
		mustJSON(t, raw, &read)
		if want := "Title for " + who.Name; read.Title != want {
			t.Errorf("%s read %q, want %q — a document crossed the tenant boundary", who.Name, read.Title, want)
		}

		resp, raw = r.do(http.MethodGet, doc+"/versions/1", nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s versions.get: %d %s", who.Name, resp.StatusCode, raw)
		}
		var version versionOut
		mustJSON(t, raw, &version)
		if version.Body != bodies[who.Name] {
			t.Errorf("%s read body %q, want %q — a body crossed the tenant boundary", who.Name, version.Body, bodies[who.Name])
		}

		resp, raw = r.do(http.MethodGet, r.base(who.Tenant.String()), nil)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s list: %d %s", who.Name, resp.StatusCode, raw)
		}
		var page listOut
		mustJSON(t, raw, &page)
		if len(page.Items) != 1 || page.Items[0].Title != "Title for "+who.Name {
			t.Errorf("%s listing = %+v", who.Name, page)
		}
	}
}

// Every admission failure looks the same from outside: the client learns that
// it was refused, never which of the checks refused it, on a read and a write.
func TestTenantIsolationEveryAdmissionNegativeIsRefusedIdentically(t *testing.T) {
	var (
		wantGet  string
		wantPost string
	)
	for i, n := range tenanttest.Paired(t).Negatives() {
		t.Run(n.Name, func(t *testing.T) {
			r := newRig(t)
			r.principals.set(n.Principal, nil)
			r.admission.set(map[string]sk.AdmissionDecision{n.Principal.Subject: n.Admission}, nil)
			// Advance the clock the handler is holding; replacing it would leave
			// the handler on the original instant and turn "stale" into fresh.
			r.clock.Advance(n.At.Sub(r.clock.Now()))

			resp, raw := r.do(http.MethodGet, r.base(tenanttest.TenantARaw)+"/"+namedNewsletter, nil)
			expectRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")
			got := string(raw)

			resp, raw = r.do(http.MethodPost, r.base(tenanttest.TenantARaw), map[string]any{"title": "t", "body": firstBody, "items": itemBodies(articleOne)})
			expectRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")
			gotPost := string(raw)

			if r.store.documents(r.pair.A.Scope) != 0 {
				t.Error("a refused admission still stored a document")
			}
			if i == 0 {
				wantGet, wantPost = got, gotPost
				return
			}
			if got != wantGet || gotPost != wantPost {
				t.Errorf("refusal for %q differs from the others; it tells the caller which check failed", n.Name)
			}
		})
	}
}

func TestTenantIsolationAnUnverifiedPrincipalIs401AndNeverReachesAdmission(t *testing.T) {
	r := newRig(t)
	r.principals.set(sk.Principal{}, errors.New("token verification failed"))

	for _, route := range []struct {
		method, path string
		body         any
	}{
		{http.MethodGet, r.base(tenanttest.TenantARaw), nil},
		{http.MethodGet, r.base(tenanttest.TenantARaw) + "/" + namedNewsletter, nil},
		{http.MethodGet, r.base(tenanttest.TenantARaw) + "/" + namedNewsletter + "/versions/1", nil},
		{http.MethodPost, r.base(tenanttest.TenantARaw), map[string]any{"title": "t", "body": firstBody, "items": itemBodies(articleOne)}},
		{http.MethodPost, r.base(tenanttest.TenantARaw) + "/" + namedNewsletter + "/sending", map[string]any{"expectedVersion": 1}},
	} {
		resp, raw := r.do(route.method, route.path, route.body)
		expectRefusal(t, resp, raw, http.StatusUnauthorized, "unauthenticated")
	}
	if asked := r.admission.questions(); len(asked) != 0 {
		t.Errorf("an unverified principal reached tenant management: %v", asked)
	}
	if r.store.documents(r.pair.A.Scope) != 0 {
		t.Error("an unauthenticated request stored a document")
	}
}

func TestTenantIsolationADeniedAdmissionNeverReachesTheUseCase(t *testing.T) {
	r := newRig(t)
	r.admission.set(nil, errors.New("not a member"))

	resp, raw := r.do(http.MethodPost, r.base(tenanttest.TenantARaw), map[string]any{"title": "t", "body": firstBody, "items": itemBodies(articleOne)})
	expectRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")
	if r.store.documents(r.pair.A.Scope) != 0 || r.store.committed(r.pair.A.Scope) != 0 {
		t.Error("a denied admission produced stored rows")
	}
}

// A tenant header is not read at all. Sending one changes nothing.
func TestTenantIsolationTenantHeadersAreIgnored(t *testing.T) {
	r := newRig(t)

	resp, raw := r.do(http.MethodPost, r.base(tenanttest.TenantARaw), map[string]any{
		"title": "t", "body": firstBody, "items": itemBodies(articleOne),
	},
		[2]string{"X-Tenant-Id", tenanttest.TenantBRaw},
		[2]string{"X-Tenant", tenanttest.TenantBRaw},
		[2]string{"X-Forwarded-Tenant", tenanttest.TenantBRaw},
	)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status %d: %s", resp.StatusCode, raw)
	}
	if r.store.documents(r.pair.A.Scope) != 1 || r.store.documents(r.pair.B.Scope) != 0 {
		t.Fatalf("headers moved the write: A has %d, B has %d", r.store.documents(r.pair.A.Scope), r.store.documents(r.pair.B.Scope))
	}
	if r.store.committed(r.pair.A.Scope) == 0 || r.store.committed(r.pair.B.Scope) != 0 {
		t.Fatalf("headers moved the facts: A has %d, B has %d", r.store.committed(r.pair.A.Scope), r.store.committed(r.pair.B.Scope))
	}
}

// A tenant in the body is refused as an unknown field, never read.
func TestTenantIsolationABodyTenantIsRefusedNotRead(t *testing.T) {
	r := newRig(t)
	for _, field := range []string{"tenantId", "tenant", "scope", "actorId"} {
		resp, raw := r.do(http.MethodPost, r.base(tenanttest.TenantARaw), map[string]any{
			"title": "t", "body": firstBody, "items": itemBodies(articleOne), field: tenanttest.TenantBRaw,
		})
		expectRefusal(t, resp, raw, http.StatusBadRequest, "invalid_request_body")
	}
	if r.store.documents(r.pair.A.Scope) != 0 || r.store.documents(r.pair.B.Scope) != 0 {
		t.Error("a body naming a tenant stored a document")
	}
}

// A membership without the grant a route needs is refused exactly like a
// foreign tenant: the caller cannot tell "not in this tenant" from "in it, but
// without this capability".
func TestTenantIsolationAMissingGrantIsRefusedLikeAForeignTenant(t *testing.T) {
	r := newRig(t)
	created := r.create(tenanttest.TenantARaw, namedNewsletter)
	doc := r.base(tenanttest.TenantARaw) + "/" + created.NewsletterId

	// What a foreign tenant is answered on the same route.
	r.principals.set(r.pair.B.Principal, nil)
	resp, raw := r.do(http.MethodPost, r.base(tenanttest.TenantARaw), map[string]any{"title": "t", "body": firstBody, "items": itemBodies(articleOne)})
	expectRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")
	foreign := string(raw)
	r.principals.set(r.pair.A.Principal, nil)

	grantsOf := func(grants ...sk.Grant) sk.AdmissionDecision {
		set, err := sk.NewGrantSet(grants...)
		if err != nil {
			t.Fatalf("NewGrantSet: %v", err)
		}
		admission := r.pair.A.Admission
		admission.TenantGrants = set
		return admission
	}

	cases := []struct {
		name   string
		grants []sk.Grant
		method string
		path   string
		body   any
	}{
		{"read-only cannot create", []sk.Grant{"newsletter:read"}, http.MethodPost, r.base(tenanttest.TenantARaw), map[string]any{"title": "t", "body": firstBody, "items": itemBodies(articleOne)}},
		{"read-only cannot add a version", []sk.Grant{"newsletter:read"}, http.MethodPost, doc + "/versions", map[string]any{"expectedVersion": 1, "body": secondBody, "items": itemBodies(articleOne)}},
		{"read-only cannot roll back", []sk.Grant{"newsletter:read"}, http.MethodPost, doc + "/rollbacks", map[string]any{"expectedVersion": 1, "toVersion": 1}},
		{"read-only cannot archive", []sk.Grant{"newsletter:read"}, http.MethodPost, doc + "/archival", map[string]any{"expectedVersion": 1, "reason": "r"}},
		{"an editor cannot approve", []sk.Grant{"newsletter:read", "newsletter:edit"}, http.MethodPost, doc + "/approval", map[string]any{"expectedVersion": 1, "versionNumber": 1, "contentHash": created.LatestHash, "items": itemBodies(articleOne, articleTwo)}},
		{"an editor cannot record a send", []sk.Grant{"newsletter:read", "newsletter:edit"}, http.MethodPost, doc + "/sending", map[string]any{"expectedVersion": 1}},
		{"an approver alone cannot archive", []sk.Grant{"newsletter:approve"}, http.MethodPost, doc + "/archival", map[string]any{"expectedVersion": 1, "reason": "r"}},
		{"an editor alone cannot read", []sk.Grant{"newsletter:edit"}, http.MethodGet, doc, nil},
		{"an editor alone cannot list", []sk.Grant{"newsletter:edit"}, http.MethodGet, r.base(tenanttest.TenantARaw), nil},
		{"an editor alone cannot read a version", []sk.Grant{"newsletter:edit"}, http.MethodGet, doc + "/versions/1", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r.admission.set(map[string]sk.AdmissionDecision{r.pair.A.Principal.Subject: grantsOf(tc.grants...)}, nil)
			resp, raw := r.do(tc.method, tc.path, tc.body)
			expectRefusal(t, resp, raw, http.StatusForbidden, "not_admitted")
			if string(raw) != foreign {
				t.Errorf("a missing grant answers differently from a foreign tenant:\n%s\n%s", raw, foreign)
			}
		})
	}

	// The full membership still works, so the refusals above were the grant.
	r.admission.set(map[string]sk.AdmissionDecision{r.pair.A.Principal.Subject: r.pair.A.Admission}, nil)
	if resp, raw := r.do(http.MethodGet, doc, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("the full membership was refused: %d %s", resp.StatusCode, raw)
	}
	if r.store.documents(r.pair.A.Scope) != 1 || r.store.committed(r.pair.A.Scope) != 2 {
		t.Errorf("a refused grant still wrote: %d documents, %d facts", r.store.documents(r.pair.A.Scope), r.store.committed(r.pair.A.Scope))
	}
}
