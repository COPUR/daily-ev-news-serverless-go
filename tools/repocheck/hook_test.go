package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// shippedHook is the hook as it is committed. Every test here runs that file
// verbatim rather than a copy written for the occasion, because a hook that is
// tested in paraphrase is a hook nobody has tested.
const shippedHook = "../githooks/pre-commit"

// installedHooksDir is the same directory named from the repository root, which
// is how `make hooks` has to spell it. The two constants are what the last test
// below keeps in agreement.
const installedHooksDir = "tools/githooks"

// buildRepocheck builds the gate once so the hook can call it by path.
//
// The hook's default is `go run ./tools/repocheck`, which resolves against the
// working directory — and a hook runs in whatever repository is committing,
// not in this module. The REPOCHECK seam exists for exactly this, so the script
// under test is the shipped one and only the command it calls is redirected.
func buildRepocheck(t *testing.T) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "repocheck")
	build := exec.Command("go", "build", "-o", binary, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build repocheck: %v: %s", err, out)
	}
	return binary
}

// hookRepo makes a repository whose pre-commit hook is the shipped file.
func hookRepo(t *testing.T) (root, binary string) {
	t.Helper()
	root = t.TempDir()
	binary = buildRepocheck(t)

	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Skipf("git unavailable: %v: %s", err, out)
		}
	}
	// -b main because the branch-name rule refuses master, and a hook that
	// fails for the wrong reason would prove nothing about this one.
	run("init", "-q", "-b", "main")
	run("config", "user.email", "test@example.com")
	run("config", "user.name", "hook test")

	hooks := filepath.Join(root, ".hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	body, err := os.ReadFile(shippedHook)
	if err != nil {
		t.Fatalf("read the shipped hook: %v", err)
	}
	if err := os.WriteFile(filepath.Join(hooks, "pre-commit"), body, 0o755); err != nil {
		t.Fatalf("write hook: %v", err)
	}
	run("config", "core.hooksPath", ".hooks")

	// repocheck reads the committed-content policy from the repository it
	// checks, and refuses to run without one. The real policy is copied in, so
	// the hook is exercised against the rules a clone of this repository gets
	// rather than against a policy written for the test.
	policy, err := os.ReadFile(filepath.Join("..", "config", "committed-content.json"))
	if err != nil {
		t.Fatalf("read the committed-content policy: %v", err)
	}
	dest := filepath.Join(root, filepath.FromSlash(ContentPolicyPath))
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(dest, policy, 0o644); err != nil {
		t.Fatalf("write the committed-content policy: %v", err)
	}
	return root, binary
}

// commit stages everything tracked and commits, returning git's combined output
// and whether it succeeded.
func commit(t *testing.T, root, binary, message string) (string, bool) {
	t.Helper()
	cmd := exec.Command("git", "commit", "-q", "-m", message)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "REPOCHECK="+binary)
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

// The defect this hook exists for: debris that breaks nothing visible. The
// commit itself is legitimate and the duplicate is untracked, so without the
// hook git would write it and say nothing.
func TestThePreCommitHookRefusesACommitWhileSyncDebrisIsPresent(t *testing.T) {
	root, binary := hookRepo(t)
	writeFile(t, root, "money.go", "package sharedkernel\n")
	writeFile(t, root, "money 2.go", "package sharedkernel\n")

	add := exec.Command("git", "add", "money.go")
	add.Dir = root
	if out, err := add.CombinedOutput(); err != nil {
		t.Fatalf("git add: %v: %s", err, out)
	}

	out, ok := commit(t, root, binary, "add money")
	if ok {
		t.Fatalf("the commit was written while the duplicate was present:\n%s", out)
	}
	if !strings.Contains(out, "money 2.go") {
		t.Errorf("the refusal does not name the offending path:\n%s", out)
	}
	if !strings.Contains(out, "sync-duplicate") {
		t.Errorf("the refusal does not name the rule:\n%s", out)
	}
	// The remedy has to travel with the refusal, or the next person reaches
	// for .gitignore, which hides the finding and fixes nothing.
	if !strings.Contains(out, ".gitignore") {
		t.Errorf("the refusal does not warn against the .gitignore non-fix:\n%s", out)
	}
	if !strings.Contains(out, "--no-verify") {
		t.Errorf("the refusal does not say how to override it:\n%s", out)
	}
}

// The other half of a usable hook: it has to get out of the way. A hook that
// refuses a clean tree is one that is uninstalled the same afternoon.
func TestThePreCommitHookAllowsACleanCommit(t *testing.T) {
	root, binary := hookRepo(t)
	writeFile(t, root, "money.go", "package sharedkernel\n")

	add := exec.Command("git", "add", "money.go")
	add.Dir = root
	if out, err := add.CombinedOutput(); err != nil {
		t.Fatalf("git add: %v: %s", err, out)
	}

	if out, ok := commit(t, root, binary, "add money"); !ok {
		t.Fatalf("a clean tree was refused:\n%s", out)
	}
}

// A hook committed without its executable bit is silently never run, which is
// the worst failure this could have: a guardrail everyone believes is on.
func TestTheShippedHookIsExecutableInTheIndex(t *testing.T) {
	cmd := exec.Command("git", "ls-files", "-s", installedHooksDir+"/pre-commit")
	cmd.Dir = "../.."
	out, err := cmd.Output()
	if err != nil {
		t.Skipf("git unavailable: %v", err)
	}
	line := strings.TrimSpace(string(out))
	if line == "" {
		t.Fatalf("%s/pre-commit is not tracked, so nothing ships it", installedHooksDir)
	}
	if !strings.HasPrefix(line, "100755") {
		t.Fatalf("the hook is not executable in the index, so git would never run it: %s", line)
	}
}

// The Makefile target and the directory that ships have to be the same place.
// Moving one without the other leaves `make hooks` pointing at nothing, and
// git treats a missing hooks directory as no hooks at all — silently.
func TestTheMakefileInstallsTheDirectoryTheHookShipsIn(t *testing.T) {
	makefile, err := os.ReadFile("../../Makefile")
	if err != nil {
		t.Fatalf("read Makefile: %v", err)
	}
	if !strings.Contains(string(makefile), "git config core.hooksPath "+installedHooksDir) {
		t.Fatalf("no `make hooks` target sets core.hooksPath to %s", installedHooksDir)
	}
	// The path the Makefile names, resolved from the repository root, has to be
	// the file these tests ran.
	installed := filepath.Join("../..", installedHooksDir, "pre-commit")
	if _, err := os.Stat(installed); err != nil {
		t.Fatalf("the hook the Makefile points at is not there: %v", err)
	}
	shipped, err := os.ReadFile(shippedHook)
	if err != nil {
		t.Fatalf("read the shipped hook: %v", err)
	}
	pointedAt, err := os.ReadFile(installed)
	if err != nil {
		t.Fatalf("read the installed hook: %v", err)
	}
	if string(shipped) != string(pointedAt) {
		t.Fatalf("%s and %s are different files", shippedHook, installed)
	}
}
