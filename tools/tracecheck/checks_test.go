package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeFile creates a file under root, making parent directories as needed.
func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fixture builds a miniature package whose registers hold a known, closed set
// of identifiers: two BOM rows, two NFR rows and two requirement rows.
func fixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, root, "docs/aws-serverless/BILL_OF_MATERIALS.md", `# BOM

| ID | Component |
| --- | --- |
| FN-API-01 | query-api |
| DATA-21 | Safety intent outbox |
`)
	writeFile(t, root, "docs/aws-serverless/NON_FUNCTIONAL_REQUIREMENTS.md", `# NFR

| ID | Requirement |
| --- | --- |
| NFR-TEN-001 | Isolation |
| NFR-MNT-003 | Traceability |
`)
	writeFile(t, root, "docs/aws-serverless/REQUIREMENTS_TRACEABILITY.md", `# Requirements

| ID | Requirement |
| --- | --- |
| USR-ARC-001 | Architecture package |
| DATA-001 | Atomic intent |
`)
	return root
}

func ids(findings []Finding) []string {
	out := make([]string, 0, len(findings))
	for _, f := range findings {
		out = append(out, f.ID)
	}
	return out
}

func TestParseRegisters(t *testing.T) {
	t.Parallel()
	reg, err := ParseRegisters(fixture(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"FN-API-01", "DATA-21"} {
		if !reg.BOM[id] {
			t.Errorf("BOM id %q not parsed", id)
		}
	}
	for _, id := range []string{"NFR-TEN-001", "NFR-MNT-003"} {
		if !reg.NFR[id] {
			t.Errorf("NFR id %q not parsed", id)
		}
	}
	for _, id := range []string{"USR-ARC-001", "DATA-001"} {
		if !reg.Requirements[id] {
			t.Errorf("requirement id %q not parsed", id)
		}
	}
	// A three-digit requirement row must never be admitted as a BOM row.
	if reg.BOM["DATA-001"] {
		t.Error("DATA-001 is a requirement row and must not be registered as a BOM id")
	}
}

func TestCheckCitationsResolvesRegisteredIds(t *testing.T) {
	t.Parallel()
	root := fixture(t)
	writeFile(t, root, "docs/adr/ADR-0001-example.md",
		"Cites NFR-TEN-001, DATA-21, FN-API-01, USR-ARC-001 and DATA-001.\n")
	reg, err := ParseRegisters(root)
	if err != nil {
		t.Fatal(err)
	}
	findings, err := CheckCitations(root, reg)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("registered ids must not be reported: %v", ids(findings))
	}
}

func TestCheckCitationsReportsUnresolvedIds(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		body    string
		wantID  string
		wantVia string
	}{
		"unregistered NFR":         {"See NFR-TEN-999 for the rule.\n", "NFR-TEN-999", "nfr"},
		"unregistered BOM":         {"Stored in DATA-24 today.\n", "DATA-24", "bom"},
		"unregistered requirement": {"Governed by DATA-999 above.\n", "DATA-999", "requirement"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := fixture(t)
			writeFile(t, root, "docs/adr/ADR-0002-example.md", tc.body)
			reg, err := ParseRegisters(root)
			if err != nil {
				t.Fatal(err)
			}
			findings, err := CheckCitations(root, reg)
			if err != nil {
				t.Fatal(err)
			}
			if len(findings) != 1 {
				t.Fatalf("want exactly one finding, got %v", ids(findings))
			}
			got := findings[0]
			if got.ID != tc.wantID {
				t.Errorf("id: want %q, got %q", tc.wantID, got.ID)
			}
			if got.Rule != tc.wantVia {
				t.Errorf("rule: want %q, got %q", tc.wantVia, got.Rule)
			}
			if got.Line != 1 {
				t.Errorf("line: want 1, got %d", got.Line)
			}
			if !strings.HasSuffix(got.File, "ADR-0002-example.md") {
				t.Errorf("file: got %q", got.File)
			}
		})
	}
}

// The current-platform snapshots describe the Node.js/MongoDB platform, carry
// their own independent identifier series, and are SHA-pinned by the artifact
// verifier. Scanning them would report that system's identifiers as defects.
func TestCheckCitationsSkipsFrozenSnapshots(t *testing.T) {
	t.Parallel()
	root := fixture(t)
	writeFile(t, root, "docs/current-platform/API_CATALOGUE.md",
		"Current platform items REL-001, DATA-999 and NFR-TEN-999.\n")
	reg, err := ParseRegisters(root)
	if err != nil {
		t.Fatal(err)
	}
	findings, err := CheckCitations(root, reg)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("frozen snapshots must not be scanned: %v", ids(findings))
	}
}

// DATA-001 is a requirement and DATA-21 is a BOM row. The same prefix in two
// namespaces is resolved by arity: three digits is a requirement, one or two
// digits with an optional letter is a BOM row.
func TestCheckCitationsSeparatesNamespacesByArity(t *testing.T) {
	t.Parallel()
	root := fixture(t)
	writeFile(t, root, "docs/adr/ADR-0003-example.md", "DATA-001 and DATA-21 both resolve.\n")
	reg, err := ParseRegisters(root)
	if err != nil {
		t.Fatal(err)
	}
	findings, err := CheckCitations(root, reg)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 0 {
		t.Fatalf("both namespaces must resolve: %v", ids(findings))
	}
}

// NFR-MNT-003: every deployable maps to a BOM ID. A cmd/ directory with no
// FN- row naming it is the violation that rule describes.
func TestCheckDeployables(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		bomRow      string
		wantFinding bool
	}{
		"deployable named by a BOM row": {"| FN-API-01 | query-api |\n", false},
		"deployable with no BOM row":    {"| FN-API-01 | something-else |\n", true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeFile(t, root, "docs/aws-serverless/BILL_OF_MATERIALS.md",
				"| ID | Component |\n| --- | --- |\n"+tc.bomRow)
			writeFile(t, root, "docs/aws-serverless/NON_FUNCTIONAL_REQUIREMENTS.md", "| ID |\n")
			writeFile(t, root, "docs/aws-serverless/REQUIREMENTS_TRACEABILITY.md", "| ID |\n")
			writeFile(t, root, "cmd/query-api/main.go", "package main\n\nfunc main() {}\n")
			reg, err := ParseRegisters(root)
			if err != nil {
				t.Fatal(err)
			}
			findings, err := CheckDeployables(root, reg)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantFinding && len(findings) != 1 {
				t.Fatalf("want one finding, got %v", ids(findings))
			}
			if !tc.wantFinding && len(findings) != 0 {
				t.Fatalf("want no finding, got %v", ids(findings))
			}
			if tc.wantFinding && findings[0].Rule != "deployable-bom" {
				t.Errorf("rule: got %q", findings[0].Rule)
			}
		})
	}
}

// No cmd/ directory exists before its owning work package creates one, so the
// deployable rule must pass vacuously rather than error.
func TestCheckDeployablesWithoutCmdDirectory(t *testing.T) {
	t.Parallel()
	root := fixture(t)
	reg, err := ParseRegisters(root)
	if err != nil {
		t.Fatal(err)
	}
	findings, err := CheckDeployables(root, reg)
	if err != nil {
		t.Fatalf("absent cmd/ must not be an error: %v", err)
	}
	if len(findings) != 0 {
		t.Fatalf("absent cmd/ must produce no finding: %v", ids(findings))
	}
}

// Regression guard on the real package: the requirement and NFR namespaces
// resolve completely today, and must stay that way. The BOM namespace is
// deliberately not asserted clean here — see TestRepositoryBomGapIsVisible.
func TestRepositoryRequirementAndNfrCitationsResolve(t *testing.T) {
	t.Parallel()
	reg, err := ParseRegisters("../..")
	if err != nil {
		t.Fatal(err)
	}
	findings, err := CheckCitations("../..", reg)
	if err != nil {
		t.Fatal(err)
	}
	var unresolved []string
	for _, f := range findings {
		if f.Rule == "nfr" || f.Rule == "requirement" {
			unresolved = append(unresolved, f.ID+" at "+f.File)
		}
	}
	if len(unresolved) != 0 {
		t.Fatalf("requirement and NFR citations must all resolve:\n%s",
			strings.Join(unresolved, "\n"))
	}
}

// The Media delta identifiers that IMPLEMENTATION_ROADMAP.md REC-18 records as
// allocated are cited across the package but were never added to the bill of
// materials; roadmap section 1 says the deltas rows are "not yet applied".
// This test pins that gap so it is visible rather than silently tolerated, and
// fails once WP-0.0 applies the rows, at which point it should be deleted.
func TestRepositoryBomGapIsVisible(t *testing.T) {
	t.Parallel()
	reg, err := ParseRegisters("../..")
	if err != nil {
		t.Fatal(err)
	}
	findings, err := CheckCitations("../..", reg)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, f := range findings {
		if f.Rule == "bom" {
			seen[f.ID] = true
		}
	}
	if len(seen) == 0 {
		t.Fatal("expected the unapplied WP-0.0 delta rows to be reported; " +
			"if WP-0.0 has applied them, delete this test")
	}
	for _, id := range []string{"AI-10", "DATA-24"} {
		if !seen[id] {
			t.Errorf("expected %q to be reported as an unresolved BOM citation", id)
		}
	}
}
