package main

import (
	"strings"
	"testing"
)

func TestPrefixMatches(t *testing.T) {
	t.Parallel()
	cases := []struct {
		prefix, path string
		want         bool
	}{
		{"internal/content/", "internal/content/domain/", true},
		{"internal/content/", "internal/contentx/domain/", false},
		{"internal/*/adapters/outbound/", "internal/media/adapters/outbound/s3/", true},
		{"internal/*/adapters/outbound/", "internal/media/domain/", false},
		{"internal/*/", "internal/platform/", true},
		{"cmd/*/", "cmd/query-api/", true},
	}
	for _, tc := range cases {
		if got := prefixMatches(tc.prefix, tc.path); got != tc.want {
			t.Errorf("prefixMatches(%q,%q)=%v want %v", tc.prefix, tc.path, got, tc.want)
		}
	}
}

func TestConfiguredRules(t *testing.T) {
	t.Parallel()
	boundaries := `{"schemaVersion":1,"forbiddenImports":[{"fromPrefix":"internal/*/adapters/inbound/","toPrefix":"internal/*/adapters/outbound/","reason":"inbound never binds repositories"}]}`
	inventory := `{"schemaVersion":1,"modules":[{"module":"github.com/aws/aws-sdk-go-v2/service/s3","owner":"o","admittedBy":"ADR-0005","usage":["internal/*/adapters/outbound/"],"rationale":"r"}]}`
	cases := []struct {
		name  string
		files map[string]string
		want  []string
	}{
		{
			name: "boundary rule fires with wildcard contexts",
			files: map[string]string{
				"tools/config/architecture-boundaries.json": boundaries,
				"internal/content/adapters/inbound/h.go":    "package inbound\n\nimport _ \"" + testModule + "/internal/content/adapters/outbound\"\n",
				"internal/content/adapters/outbound/r.go":   "package outbound\n",
			},
			want: []string{"inbound-imports-outbound", "boundary"},
		},
		{
			name: "third-party import admitted from a usage prefix",
			files: map[string]string{
				"tools/config/dependency-inventory.json": inventory,
				"internal/media/adapters/outbound/s3.go": "package outbound\n\nimport _ \"github.com/aws/aws-sdk-go-v2/service/s3\"\n",
			},
		},
		{
			name: "third-party import outside its usage prefixes",
			files: map[string]string{
				"tools/config/dependency-inventory.json": inventory,
				"internal/platform/store/s3.go":          "package store\n\nimport _ \"github.com/aws/aws-sdk-go-v2/service/s3\"\n",
			},
			want: []string{"dependency-usage"},
		},
		{
			name: "third-party import with no inventory entry",
			files: map[string]string{
				"tools/config/dependency-inventory.json": inventory,
				"internal/platform/otel/t.go":            "package otel\n\nimport _ \"go.opentelemetry.io/otel\"\n",
			},
			want: []string{"dependency-admission"},
		},
		{
			name: "malformed boundary rule is a configuration error",
			files: map[string]string{
				"tools/config/architecture-boundaries.json": `{"schemaVersion":1,"forbiddenImports":[{"fromPrefix":"a/","toPrefix":"b/"}]}`,
			},
			want: []string{"config-error"},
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
				if len(tc.want) == 1 && tc.want[0] == "config-error" {
					return
				}
				t.Fatal(err)
			}
			if strings.Join(rules(got), ",") != strings.Join(tc.want, ",") {
				t.Fatalf("rules: got %v want %v (%v)", rules(got), tc.want, got)
			}
		})
	}
}
