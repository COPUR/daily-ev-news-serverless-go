package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckBranchName(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		"main":                              true,
		"feature/acquisition-source-policy": true,
		"docs/wp-0.0-package-consolidation": true,
		"adr/0016-credential-policy":        true,
		"dependabot/go_modules/x-1.2.3":     true,
		"infra/edge-identity/waf":           true,
		"master":                            false,
		"develop":                           false,
		"Feature/Upper":                     false,
		"feature/":                          false,
		"feature/has space":                 false,
		"unknown/prefix":                    false,
		"feature/trailing-":                 false,
		"feature/double--dash":              false,
	}
	for name, ok := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := CheckBranchName(name)
			if ok && err != nil {
				t.Fatalf("expected valid: %v", err)
			}
			if !ok && err == nil {
				t.Fatal("expected invalid")
			}
		})
	}
}

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCheckHygiene(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "docs/a.md", "see /Users/someone/project/file and mail someone@corp.example.net\n")
	write(t, root, "docs/ok.md", "tenant ids look like tnt_01J8ZQ5X6M2N4P8R9S0T1V2W3X and contact ops@example.com\n")
	write(t, root, "internal/x/domain/a.go", "package domain\n\nvar id = \"tnt_01J8ZQ5X6M2N4P8R9S0T1V2W3X\"\n")
	write(t, root, "internal/x/domain/a_test.go", "package domain\n\nvar id2 = \"tnt_01J8ZQ5X6M2N4P8R9S0T1V2W3X\"\n")
	write(t, root, "fixtures/k.txt", "aws_access_key_id = AKIA"+strings.Repeat("A", 16)+"\n")
	write(t, root, "bin.svg", "<svg>/Users/x/y</svg>")
	findings, err := CheckHygiene(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"docs/a.md:1: user-home path literal",
		"docs/a.md:1: external e-mail literal",
		"fixtures/k.txt:1: AWS access key id",
		"internal/x/domain/a.go:3: hard-coded tenant id in production code",
	}
	joined := strings.Join(findings, "\n")
	for _, w := range want {
		if !strings.Contains(joined, w) {
			t.Fatalf("missing finding %q in\n%s", w, joined)
		}
	}
	if len(findings) != len(want) {
		t.Fatalf("unexpected findings:\n%s", joined)
	}
}

func TestCheckDependencies(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "go.mod", "module example.invalid/m\n\ngo 1.27.0\n\nrequire (\n\tgithub.com/aws/aws-sdk-go-v2 v1.30.0\n\tgithub.com/aws/aws-sdk-go v1.55.0\n\tgithub.com/aws/aws-sdk-go-v2/service/s3 v1.60.0 // indirect\n)\n")
	write(t, root, "tools/repocheck/dependency-allowlist.txt", "# admitted\ngithub.com/aws/aws-sdk-go-v2 ADR-0003\n")
	findings, err := CheckDependencies(root)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(findings, "\n")
	if !strings.Contains(joined, "aws-sdk-go is a forbidden dependency") || !strings.Contains(joined, "aws-sdk-go-v2/service/s3 is not on") || strings.Contains(joined, "aws-sdk-go-v2 is not on") {
		t.Fatalf("findings:\n%s", joined)
	}
	empty := t.TempDir()
	if findings, err := CheckDependencies(empty); err != nil || len(findings) != 0 {
		t.Fatalf("no go.mod must be clean: %v %v", findings, err)
	}
}

func TestRepositoryIsClean(t *testing.T) {
	t.Parallel()
	hygiene, err := CheckHygiene("../..")
	if err != nil {
		t.Fatal(err)
	}
	deps, err := CheckDependencies("../..")
	if err != nil {
		t.Fatal(err)
	}
	if len(hygiene)+len(deps) != 0 {
		t.Fatalf("repository findings: %v %v", hygiene, deps)
	}
}
