package editorial_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The remaining editorial endpoints, end to end over HTTP against the real
// repository: revision, rejection, withdrawal, archival and enrichment.

func TestReviseRejectAndResubmitOverHttp(t *testing.T) {
	r := newRig(t)
	created := r.draft(tenanttest.TenantARaw)
	base := r.articlesPath(tenanttest.TenantARaw) + "/" + created["articleId"].(string)

	resp, raw := r.do(http.MethodPost, base+"/revisions", map[string]any{
		"expectedVersion": created["version"], "headline": "Charging corridor opens early",
		"body": "It opened a week ahead of schedule.", "locale": "en"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("revise: %d %s", resp.StatusCode, raw)
	}
	var revised map[string]any
	mustJSON(t, raw, &revised)
	if revised["currentRevision"].(float64) != 2 {
		t.Fatalf("revision = %v, want 2", revised["currentRevision"])
	}

	resp, raw = r.do(http.MethodPost, base+"/submit-for-review", map[string]any{
		"expectedVersion": revised["version"]})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("submit: %d %s", resp.StatusCode, raw)
	}
	var submitted map[string]any
	mustJSON(t, raw, &submitted)

	resp, raw = r.do(http.MethodPost, base+"/rejection", map[string]any{
		"expectedVersion": submitted["version"], "reason": "needs a second source"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reject: %d %s", resp.StatusCode, raw)
	}
	var rejected map[string]any
	mustJSON(t, raw, &rejected)
	if rejected["state"] != "DRAFT" {
		t.Errorf("state after rejection = %v, want DRAFT", rejected["state"])
	}
}

func TestWithdrawApprovalAndArchiveOverHttp(t *testing.T) {
	r := newRig(t)
	created := r.draft(tenanttest.TenantARaw)
	base := r.articlesPath(tenanttest.TenantARaw) + "/" + created["articleId"].(string)

	resp, raw := r.do(http.MethodPost, base+"/submit-for-review", map[string]any{
		"expectedVersion": created["version"]})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("submit: %d %s", resp.StatusCode, raw)
	}
	var submitted map[string]any
	mustJSON(t, raw, &submitted)

	resp, raw = r.do(http.MethodPost, base+"/approval", map[string]any{
		"expectedVersion": submitted["version"], "revision": submitted["currentRevision"],
		"contentHash": submitted["contentHash"], "coverAsset": coverRaw})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("approve: %d %s", resp.StatusCode, raw)
	}
	var approved map[string]any
	mustJSON(t, raw, &approved)

	resp, raw = r.do(http.MethodDelete, base+"/approval", map[string]any{
		"expectedVersion": approved["version"]})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("withdraw: %d %s", resp.StatusCode, raw)
	}
	var withdrawn map[string]any
	mustJSON(t, raw, &withdrawn)
	if withdrawn["state"] != "DRAFT" {
		t.Fatalf("state after withdrawal = %v, want DRAFT", withdrawn["state"])
	}

	// Publication is refused now that the approval is gone.
	r.clock.Advance(time.Minute)
	resp, raw = r.do(http.MethodPost, base+"/publication", map[string]any{
		"expectedVersion": withdrawn["version"], "publishAt": r.clock.Now().Format(time.RFC3339)})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("publish after withdrawal: %d %s", resp.StatusCode, raw)
	}

	resp, raw = r.do(http.MethodPost, base+"/archival", map[string]any{
		"expectedVersion": withdrawn["version"]})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("archive: %d %s", resp.StatusCode, raw)
	}
	var archived map[string]any
	mustJSON(t, raw, &archived)
	if archived["state"] != "ARCHIVED" {
		t.Errorf("state = %v, want ARCHIVED", archived["state"])
	}
}

// A model may populate a draft and propose against it; once a human has
// approved, it is refused.
func TestEnrichmentOverHttpIsAdvisoryAndStopsAtApproval(t *testing.T) {
	r := newRig(t)
	created := r.draft(tenanttest.TenantARaw)
	base := r.articlesPath(tenanttest.TenantARaw) + "/" + created["articleId"].(string)
	model := map[string]any{"provider": "bedrock", "model": "claude-x", "mode": "summarise"}

	resp, raw := r.do(http.MethodPost, base+"/enrichments", map[string]any{
		"expectedVersion": created["version"], "proposal": "A two-line summary.", "model": model})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("enrichment: %d %s", resp.StatusCode, raw)
	}
	var enriched map[string]any
	mustJSON(t, raw, &enriched)
	if enriched["state"] != "DRAFT" {
		t.Fatalf("an enrichment moved the state to %v", enriched["state"])
	}

	resp, raw = r.do(http.MethodPost, base+"/submit-for-review", map[string]any{
		"expectedVersion": enriched["version"]})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("submit: %d %s", resp.StatusCode, raw)
	}
	var submitted map[string]any
	mustJSON(t, raw, &submitted)

	resp, raw = r.do(http.MethodPost, base+"/approval", map[string]any{
		"expectedVersion": submitted["version"], "revision": submitted["currentRevision"],
		"contentHash": submitted["contentHash"], "coverAsset": coverRaw})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("approve: %d %s", resp.StatusCode, raw)
	}
	var approved map[string]any
	mustJSON(t, raw, &approved)

	resp, raw = r.do(http.MethodPost, base+"/enrichments", map[string]any{
		"expectedVersion": approved["version"], "proposal": "Another summary.", "model": model})
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("enrichment after approval: %d %s", resp.StatusCode, raw)
	}
	if code := problemCode(t, raw); code != "model_may_not_decide" {
		t.Errorf("code = %q, want model_may_not_decide", code)
	}
}

// A model draft is accepted, and every transition is recorded under the admitted
// subject. A body that names its own actor is refused as an unknown field rather
// than ignored, so a caller that believes it chose the actor learns it did not.
func TestAModelMayDraftButNoBodyNamesItsActor(t *testing.T) {
	r := newRig(t)
	resp, raw := r.do(http.MethodPost, r.articlesPath(tenanttest.TenantARaw), map[string]any{
		"headline": "Model-drafted headline", "body": "Model-drafted body.", "locale": "en",
		"model": map[string]any{"provider": "bedrock", "model": "claude-x", "mode": "localise"}})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("model draft: %d %s", resp.StatusCode, raw)
	}
	var created map[string]any
	mustJSON(t, raw, &created)
	base := r.articlesPath(tenanttest.TenantARaw) + "/" + created["articleId"].(string)

	for _, actor := range []string{"", "chief-editor"} {
		resp, raw = r.do(http.MethodPost, base+"/submit-for-review", map[string]any{
			"expectedVersion": created["version"], "actorId": actor})
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("a transition naming actor %q: %d %s", actor, resp.StatusCode, raw)
		}
		if code := problemCode(t, raw); code != "invalid_request_body" {
			t.Errorf("a transition naming actor %q: code = %q, want invalid_request_body", actor, code)
		}
	}

	// The refused bodies moved nothing: this submit names the version the draft
	// was created at, and would be a version conflict otherwise.
	resp, raw = r.do(http.MethodPost, base+"/submit-for-review", map[string]any{
		"expectedVersion": created["version"]})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("submit: %d %s", resp.StatusCode, raw)
	}
	var submitted map[string]any
	mustJSON(t, raw, &submitted)

	resp, raw = r.do(http.MethodPost, base+"/approval", map[string]any{
		"expectedVersion": submitted["version"], "revision": submitted["currentRevision"],
		"contentHash": submitted["contentHash"], "coverAsset": coverRaw, "actorId": "chief-editor"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("an approval naming its actor: %d %s", resp.StatusCode, raw)
	}
}

func TestUnknownRoutesAndMethodsAreNotServed(t *testing.T) {
	r := newRig(t)
	base := r.articlesPath(tenanttest.TenantARaw)

	if resp, _ := r.do(http.MethodPatch, base, nil); resp.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("PATCH on the collection: %d, want 405", resp.StatusCode)
	}
	if resp, _ := r.do(http.MethodGet, "/articles", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("an untenanted path: %d, want 404", resp.StatusCode)
	}
	if resp, _ := r.do(http.MethodPost, base+"/art_2m9q4x7k3b8vn5htgpr61z/teleport", nil); resp.StatusCode != http.StatusNotFound {
		t.Errorf("an unknown sub-resource: %d, want 404", resp.StatusCode)
	}
}
