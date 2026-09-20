package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"testing"
)

// writeFile puts a file at rel under root, creating the directories above it.
func writeFile(t *testing.T, root, rel, body string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// gitRepo makes root a repository and returns a runner for further git
// commands, skipping the test when git cannot be used.
func gitRepo(t *testing.T, root string) func(args ...string) {
	t.Helper()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("git unavailable: %v: %s", err, out)
		}
	}
	run("init", "-q")
	return run
}

func duplicatesIn(t *testing.T, root string) []string {
	t.Helper()
	found, err := CheckNoSyncDuplicates(root)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	sort.Strings(found)
	return found
}

// TestSyncDuplicatesAreRefused uses the names that actually broke the build:
// the loader reported "found packages sharedkernel (clock.go) and
// sharedkernel_test (kernel_values_test 2.go)" and compiled nothing.
func TestSyncDuplicatesAreRefused(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "internal/sharedkernel/money.go", "package sharedkernel\n")
	writeFile(t, root, "internal/sharedkernel/money 2.go", "package sharedkernel\n")
	writeFile(t, root, "internal/sharedkernel/kernel_values_test 2.go", "package sharedkernel_test\n")
	writeFile(t, root, "docs/api/API_CATALOGUE 2.md", "# copy\n")
	writeFile(t, root, "scripts/test_verify_artifacts 2.py", "print('copy')\n")
	// No extension at all: the index still sits at the end of the name.
	writeFile(t, root, "tools/bootstrap 2", "#!/bin/sh\n")
	// A second-generation duplicate, which is what a sync tool produces when it
	// collides with its own earlier copy.
	writeFile(t, root, "tools/archcheck/scope 2 3.go", "package main\n")

	want := []string{
		"docs/api/API_CATALOGUE 2.md",
		"internal/sharedkernel/kernel_values_test 2.go",
		"internal/sharedkernel/money 2.go",
		"scripts/test_verify_artifacts 2.py",
		"tools/archcheck/scope 2 3.go",
		"tools/bootstrap 2",
	}
	got := duplicatesIn(t, root)
	if len(got) != len(want) {
		t.Fatalf("expected %d duplicates, got %d: %v", len(want), len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("expected %q, got %q", want[i], got[i])
		}
	}
}

// A rule that refuses legitimate content is one a reviewer learns to skip, and
// skipping is how the next real finding gets waved through.
func TestSyncDuplicateRuleLeavesDeliberateNamesAlone(t *testing.T) {
	root := t.TempDir()
	for _, rel := range []string{
		"internal/sharedkernel/money.go",
		"docs/diagrams/FAPI 2.0 + DPoP Security Architecture.svg",
		"docs/go 1.22.md",
		"docs/Part 1.md",
		"docs/release-2.md",
		"docs/v2.md",
		"tools/archcheck/scope.go",
	} {
		writeFile(t, root, rel, "content\n")
	}
	if found := duplicatesIn(t, root); len(found) != 0 {
		t.Fatalf("legitimate names were refused: %v", found)
	}
}

// Being tracked is the exemption: a file the repository genuinely calls
// "chapter 2.md" was added by someone and seen in review, and an untracked one
// beside it was added by nobody.
func TestATrackedNameCarryingTheShapeIsLeftAlone(t *testing.T) {
	root := t.TempDir()
	run := gitRepo(t, root)
	writeFile(t, root, "docs/chapter 2.md", "# chapter two\n")
	writeFile(t, root, "docs/chapter 3.md", "# an unwanted copy\n")
	run("add", "docs/chapter 2.md")

	found := duplicatesIn(t, root)
	if len(found) != 1 || found[0] != "docs/chapter 3.md" {
		t.Fatalf("expected only the untracked copy, got %v", found)
	}
}

// TestSyncDuplicateRuleIgnoresGitignore is the reason this rule does not
// subtract what git ignores, and it is the test that would go green if someone
// later "fixed" the problem by adding the pattern to .gitignore.
//
// Ignoring the pattern quiets `git status` and changes nothing the Go loader
// does: the duplicate is still on disk, the directory still holds two package
// clauses, and `go build ./...` still compiles nothing. That is the same
// breakage with its only evidence suppressed.
func TestSyncDuplicateRuleIgnoresGitignore(t *testing.T) {
	root := t.TempDir()
	gitRepo(t, root)
	writeFile(t, root, ".gitignore", "* 2.*\n* 2\n")
	writeFile(t, root, "internal/sharedkernel/money 2.go", "package sharedkernel\n")

	// The premise: git really is now hiding it.
	ignored := IgnoredByGit(root, []string{"internal/sharedkernel/money 2.go"})
	if !ignored["internal/sharedkernel/money 2.go"] {
		t.Fatalf("the fixture does not hide the file from git, so this proves nothing")
	}

	found := duplicatesIn(t, root)
	if len(found) != 1 || found[0] != "internal/sharedkernel/money 2.go" {
		t.Fatalf("a .gitignore entry silenced the rule: %v", found)
	}
}

// A sync tool duplicates directories as readily as files, and the copies inside
// carry their original names. One finding names the directory; a finding per
// file inside it would bury the only fact that matters.
func TestADuplicatedDirectoryIsReportedOnceAndNotDescended(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "internal/content/article.go", "package content\n")
	writeFile(t, root, "internal/content 2/article.go", "package content\n")
	writeFile(t, root, "internal/content 2/domain/value.go", "package domain\n")
	writeFile(t, root, "internal/content 2/domain/value 2.go", "package domain\n")

	found := duplicatesIn(t, root)
	if len(found) != 1 || found[0] != "internal/content 2/" {
		t.Fatalf("expected the directory reported once, got %v", found)
	}
}

// A directory git has content in is one the repository means, whatever it is
// called, so the walk goes through it and judges the files inside on their own.
func TestADirectoryGitTracksIsNotDebris(t *testing.T) {
	root := t.TempDir()
	run := gitRepo(t, root)
	writeFile(t, root, "docs/volume 2/intro.md", "# intro\n")
	writeFile(t, root, "docs/volume 2/intro 2.md", "# a copy\n")
	run("add", "docs/volume 2/intro.md")

	found := duplicatesIn(t, root)
	if len(found) != 1 || found[0] != "docs/volume 2/intro 2.md" {
		t.Fatalf("expected the copy inside the tracked directory, got %v", found)
	}
}

// The walk stays out of git's own storage, where a pack file's name is none of
// this rule's business.
func TestSyncDuplicateRuleSkipsGitInternals(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, ".git/objects/pack 2.idx", "not really an index\n")
	if found := duplicatesIn(t, root); len(found) != 0 {
		t.Fatalf(".git was scanned: %v", found)
	}
}

// This repository is clean of sync debris, and the rule says so. A guardrail
// that fires on the tree it ships with is one that gets disabled on day one.
func TestThisRepositoryHasNoSyncDuplicates(t *testing.T) {
	if found := duplicatesIn(t, ".."+string(filepath.Separator)+".."); len(found) != 0 {
		t.Fatalf("sync duplicates in the working copy: %v", found)
	}
}
