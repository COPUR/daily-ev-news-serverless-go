package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPackageOfStripsTheModulePrefix(t *testing.T) {
	cases := map[string]string{
		"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain/article.go": "internal/content/domain",
		"github.com/COPUR/daily-ev-news-serverless-go/cmd/content-editorial-api/main.go":  "cmd/content-editorial-api",
	}
	for location, want := range cases {
		if got := packageOf(location); got != want {
			t.Errorf("packageOf(%q) = %q, want %q", location, got, want)
		}
	}
}

func TestFloorForPrefersTheMostSpecificRule(t *testing.T) {
	got, _, ok := floorFor("internal/content/adapters/outbound")
	if !ok || got != 70 {
		t.Errorf("adapters floor = %v (%v), want 70", got, ok)
	}
	got, _, ok = floorFor("internal/content/domain")
	if !ok || got != 85 {
		t.Errorf("domain floor = %v (%v), want 85", got, ok)
	}
	if _, _, ok := floorFor("tools/archcheck"); ok {
		t.Error("tools should carry no floor")
	}
}

func TestParseProfileSumsStatementsPerPackage(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "coverage.out")
	// The same block appears twice, as it does when several test binaries each
	// write a profile over the same -coverpkg set. It must be counted once, and
	// a hit from any binary counts as covered.
	body := "mode: set\n" +
		"m/internal/content/domain/article.go:10.2,12.3 4 0\n" +
		"m/internal/content/domain/article.go:10.2,12.3 4 1\n" +
		"m/internal/content/domain/article.go:20.2,21.3 6 0\n" +
		"m/internal/content/domain/article.go:20.2,21.3 6 0\n" +
		"m/internal/content/application/service.go:5.2,6.3 2 1\n"
	if err := os.WriteFile(profile, []byte(body), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	got, err := parseProfile(profile)
	if err != nil {
		t.Fatalf("parseProfile: %v", err)
	}
	domain := got["internal/content/domain"]
	if domain == nil || domain.total != 10 || domain.covered != 4 {
		t.Fatalf("domain counts = %+v, want 4/10", domain)
	}
	app := got["internal/content/application"]
	if app == nil || app.total != 2 || app.covered != 2 {
		t.Fatalf("application counts = %+v, want 2/2", app)
	}
}

func TestReportFailsBelowTheFloor(t *testing.T) {
	devnull, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatalf("devnull: %v", err)
	}
	defer devnull.Close()

	below := map[string]*counts{"internal/content/domain": {covered: 5, total: 10}}
	if !report(below, devnull) {
		t.Error("50% domain coverage passed an 85% floor")
	}
	above := map[string]*counts{"internal/content/domain": {covered: 9, total: 10}}
	if report(above, devnull) {
		t.Error("90% domain coverage failed an 85% floor")
	}
	// Test-support packages carry no floor of their own.
	exemptPkg := map[string]*counts{"internal/sharedkernel/tenanttest": {covered: 0, total: 10}}
	if report(exemptPkg, devnull) {
		t.Error("a test-support package was held to a floor")
	}
}

// A floor is by layer, not by context, so a bounded context that nobody
// remembered to add to a list is still gated. Naming contexts would make the
// gap silent: the gate would pass because it never looked.
func TestANewContextIsGatedWithoutBeingNamed(t *testing.T) {
	cases := []struct {
		pkg  string
		want float64
	}{
		{"internal/acquisition/domain", 85},
		{"internal/newsletter/domain", 85},
		{"internal/publishing/application", 75},
		{"internal/media/adapters/outbound", 70},
		{"internal/sharedkernel", 85},
		{"contracts/events", 70},
	}
	for _, tc := range cases {
		got, why, ok := floorFor(tc.pkg)
		if !ok {
			t.Errorf("%s has no floor, so it would be ungated", tc.pkg)
			continue
		}
		if got != tc.want {
			t.Errorf("%s floor = %.0f, want %.0f", tc.pkg, got, tc.want)
		}
		if why == "" {
			t.Errorf("%s has a floor with no reason", tc.pkg)
		}
	}

	// A name still beats a wildcard: the shared kernel is not an adapter.
	if got, _, _ := floorFor("internal/sharedkernel"); got != 85 {
		t.Errorf("a literal pattern lost to a wildcard: %.0f", got)
	}

	// Something outside the layered tree has no floor, and says so rather than
	// defaulting to zero.
	if _, _, ok := floorFor("cmd/content-editorial-api"); ok {
		t.Error("a composition root was given a coverage floor")
	}
}
