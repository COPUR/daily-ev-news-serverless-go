package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testModule = "example.invalid/mod"

func writeFixture(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newModule(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFixture(t, root, "go.mod", "module "+testModule+"\n\ngo 1.27.0\n")
	return root
}

func rules(violations []Violation) []string {
	out := make([]string, 0, len(violations))
	for _, v := range violations {
		out = append(out, v.Rule)
	}
	return out
}

func TestCheckRules(t *testing.T) {
	t.Parallel()
	imp := func(pkg, name string, imports ...string) string {
		var b strings.Builder
		b.WriteString("package " + pkg + "\n\nimport (\n")
		for _, i := range imports {
			b.WriteString("\t_ \"" + i + "\"\n")
		}
		b.WriteString(")\n\nvar _ = \"" + name + "\"\n")
		return b.String()
	}
	cases := []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{
			name: "clean layout",
			files: map[string]string{
				"internal/sharedkernel/k.go":                   "package sharedkernel\n",
				"internal/content/domain/article.go":           imp("domain", "ok", testModule+"/internal/sharedkernel"),
				"internal/content/application/service.go":      imp("application", "ok", testModule+"/internal/content/domain"),
				"internal/content/adapters/inbound/http.go":    imp("inbound", "ok", testModule+"/internal/content/application", "github.com/aws/aws-lambda-go/events"),
				"internal/content/adapters/outbound/dynamo.go": imp("outbound", "ok", testModule+"/internal/content/application", "github.com/aws/aws-sdk-go-v2/service/dynamodb"),
				"internal/platform/telemetry/log.go":           imp("telemetry", "ok", "go.opentelemetry.io/otel"),
				"cmd/content-api/main.go":                      imp("main", "ok", testModule+"/internal/content/adapters/inbound", testModule+"/internal/platform/telemetry"),
				"tools/x/main.go":                              "package main\n",
				"test/tenantisolation/x_test.go":               imp("x_test", "ok", testModule+"/internal/sharedkernel/tenanttest"),
			},
		},
		{
			name:  "domain imports aws sdk",
			files: map[string]string{"internal/content/domain/a.go": imp("domain", "x", "github.com/aws/aws-sdk-go-v2/service/s3")},
			want:  []string{"third-party-in-core"},
		},
		{
			name:  "domain imports net/http",
			files: map[string]string{"internal/content/domain/a.go": imp("domain", "x", "net/http")},
			want:  []string{"transport-in-core"},
		},
		{
			name:  "domain imports own application",
			files: map[string]string{"internal/content/domain/a.go": imp("domain", "x", testModule+"/internal/content/application")},
			want:  []string{"domain-imports"},
		},
		{
			name:  "application imports other context",
			files: map[string]string{"internal/content/application/a.go": imp("application", "x", testModule+"/internal/newsletter/domain")},
			want:  []string{"cross-context"},
		},
		{
			name:  "application imports own adapters",
			files: map[string]string{"internal/content/application/a.go": imp("application", "x", testModule+"/internal/content/adapters/outbound")},
			want:  []string{"application-imports"},
		},
		{
			name:  "inbound imports outbound",
			files: map[string]string{"internal/content/adapters/inbound/a.go": imp("inbound", "x", testModule+"/internal/content/adapters/outbound")},
			want:  []string{"inbound-imports-outbound"},
		},
		{
			name:  "cmd imports two contexts",
			files: map[string]string{"cmd/api/main.go": imp("main", "x", testModule+"/internal/content/adapters/inbound", testModule+"/internal/newsletter/adapters/inbound")},
			want:  []string{"one-context-per-deployable"},
		},
		{
			name:  "cmd imports domain",
			files: map[string]string{"cmd/api/main.go": imp("main", "x", testModule+"/internal/content/domain")},
			want:  []string{"cmd-imports-domain"},
		},
		{
			name:  "platform imports context",
			files: map[string]string{"internal/platform/auth/a.go": imp("auth", "x", testModule+"/internal/content/domain")},
			want:  []string{"platform-imports"},
		},
		{
			name:  "aws sdk v1 anywhere",
			files: map[string]string{"internal/content/adapters/outbound/a.go": imp("outbound", "x", "github.com/aws/aws-sdk-go/aws")},
			want:  []string{"forbidden-dependency"},
		},
		{
			name:  "unknown layer",
			files: map[string]string{"internal/content/repo/a.go": "package repo\n"},
			want:  []string{"layer"},
		},
		{
			name:  "dumping ground package",
			files: map[string]string{"internal/platform/utils/a.go": "package utils\n"},
			want:  []string{"package-name"},
		},
		{
			name:  "sentinel literal",
			files: map[string]string{"internal/content/application/a.go": "package application\n\nvar key = \"TENANT#global\"\nvar id = \"tnt_01J8ZQ5X6M2N4P8R9S0T1V2W3X\"\n"},
			want:  []string{"sentinel-tenant", "sentinel-tenant"},
		},
		{
			name:  "sentinel literal allowed in tests",
			files: map[string]string{"internal/content/application/a_test.go": "package application\n\nvar id = \"tnt_01J8ZQ5X6M2N4P8R9S0T1V2W3X\"\n"},
		},
		{
			name:  "test helper in production code",
			files: map[string]string{"internal/content/application/a.go": imp("application", "x", testModule+"/internal/sharedkernel/tenanttest")},
			want:  []string{"test-helper-in-production"},
		},
		{
			name:  "tool with third-party import",
			files: map[string]string{"tools/x/main.go": imp("main", "x", "golang.org/x/tools/go/analysis")},
			want:  []string{"tool-imports"},
		},
		{
			name:  "cgo",
			files: map[string]string{"internal/platform/native/a.go": "package native\n\nimport \"C\"\n"},
			want:  []string{"cgo"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			root := newModule(t)
			for rel, content := range tc.files {
				writeFixture(t, root, rel, content)
			}
			got, err := Check(root)
			if err != nil {
				t.Fatal(err)
			}
			gotRules := rules(got)
			if strings.Join(gotRules, ",") != strings.Join(tc.want, ",") {
				t.Fatalf("rules: got %v want %v (%v)", gotRules, tc.want, got)
			}
		})
	}
}

func TestCheckRepository(t *testing.T) {
	t.Parallel()
	violations, err := Check("../..")
	if err != nil {
		t.Fatal(err)
	}
	if len(violations) != 0 {
		t.Fatalf("repository has architecture violations: %v", violations)
	}
}
