package main

import (
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The declared source language (ADR-0035) as the Acquire pages carry it: the
// register form sends it, the inventory and the catalogue show it, and a
// source that declares none says so rather than borrowing a default.

// languageCell reads the language column of the inventory row for key.
func languageCell(t *testing.T, body, key string) string {
	t.Helper()
	re := regexp.MustCompile(`<td>` + regexp.QuoteMeta(key) + `</td><td class="muted">[^<]*</td><td class="muted">[^<]*</td>\n<td>(.*?)</td>`)
	m := re.FindStringSubmatch(body)
	if m == nil {
		t.Fatalf("no inventory row for %s: %s", key, body[:min(3000, len(body))])
	}
	return m[1]
}

func TestTenantIsolationTheRegisterFormCarriesTheSourcesLanguage(t *testing.T) {
	h := acquireHarness(t)
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	asB := h.as(h.pair.A.Principal.Subject, tenanttest.TenantBRaw)

	turkish := registration("haber")
	turkish.Set("language", "TR-tr")
	if rec := h.post(asA, "/acquire/register", turkish); rec.Code != http.StatusSeeOther {
		t.Fatalf("register with a language: %d %s", rec.Code, head(rec, 600))
	}
	if rec := h.post(asA, "/acquire/register", registration("silent")); rec.Code != http.StatusSeeOther {
		t.Fatalf("register without a language: %d %s", rec.Code, head(rec, 600))
	}

	body := h.get(asA, "/acquire").Body.String()
	if got := languageCell(t, body, "haber"); got != "tr-TR" {
		t.Fatalf("the declared language reads %q, want the canonical tr-TR", got)
	}
	if got := languageCell(t, body, "silent"); !strings.Contains(got, "not declared") {
		t.Fatalf("an undeclared language reads %q; it must not borrow a default", got)
	}
	if !strings.Contains(body, `<select name="language">`) {
		t.Fatal("the register form offers no language")
	}

	// Tenant B's inventory holds neither of A's sources.
	if body := h.get(asB, "/acquire").Body.String(); strings.Contains(body, "haber") || strings.Contains(body, "silent") {
		t.Fatal("tenant B's inventory shows tenant A's sources")
	}

	// A malformed language is the route's refusal, shown, never stored.
	bad := registration("bozuk")
	bad.Set("language", "türkçe")
	rec := h.post(asA, "/acquire/register", bad)
	if rec.Code == http.StatusSeeOther {
		t.Fatalf("a malformed language was accepted: %s", rec.Header().Get("Location"))
	}
	if body := h.get(asA, "/acquire").Body.String(); strings.Contains(body, "bozuk") {
		t.Fatal("a refused registration reached the inventory")
	}
}

func TestTheCatalogueShowsEachDefinitionsLanguage(t *testing.T) {
	h := acquireHarness(t)
	asA := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)
	body := h.get(asA, "/acquire").Body.String()
	for key, want := range map[string]string{seededApiKey: "tr", seededScrapeKey: "tr", seededFeedKey: "en"} {
		re := regexp.MustCompile(`<td>` + regexp.QuoteMeta(key) + `</td><td class="muted">[^<]*</td><td><code>[^<]*</code></td><td class="muted">[^<]*</td>\n<td>([^<]*)</td>`)
		m := re.FindStringSubmatch(body)
		if m == nil || m[1] != want {
			t.Fatalf("catalogue language of %s: %v, want %s", key, m, want)
		}
	}
}
