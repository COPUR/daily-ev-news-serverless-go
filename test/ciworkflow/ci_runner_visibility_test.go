package ciworkflow_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

type workflowSpec struct {
	file            string
	expectedJobID   string
	expectedJobName string
	requiredSnips   []string
}

var listedWorkflows = []workflowSpec{
	{
		file:            ".github/workflows/artifact-integrity.yml",
		expectedJobID:   "artifact-integrity",
		expectedJobName: "artifact-integrity",
		requiredSnips: []string{
			"pull_request:",
			"push:",
			"- main",
			"workflow_dispatch:",
			"contents: read",
			"python3 scripts/verify_artifacts.py",
			"sh scripts/verify_proposed_plantuml.sh",
			"sh -n scripts/verify_rendered_diagrams.sh",
			`python3 scripts/verify_svg_change_policy.py "$BASE_SHA" "$COMPARE_MODE"`,
		},
	},
	{
		file:            ".github/workflows/pr-verify.yml",
		expectedJobID:   "go-quality",
		expectedJobName: "go-quality",
		requiredSnips: []string{
			"pull_request:",
			"push:",
			"- main",
			"workflow_dispatch:",
			"contents: read",
			"go-version-file: go.mod",
			"make verify",
		},
	},
}

type parsedJob struct {
	workflow string
	id       string
	name     string
	runsOn   string
}

type evalContext struct {
	isPrivate bool
	vars      map[string]string
}

type resolvedRunner struct {
	scalar string
	labels []string
}

func (r resolvedRunner) isList() bool {
	return len(r.labels) > 0
}

func (r resolvedRunner) allLabels() []string {
	if r.isList() {
		return r.labels
	}
	if r.scalar == "" {
		return nil
	}
	return []string{r.scalar}
}

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("unable to locate test file path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

var (
	jobHeaderRe = regexp.MustCompile(`^  ([a-zA-Z0-9_-]+):\s*$`)
	jobNameRe   = regexp.MustCompile(`^    name:\s*(.+?)\s*$`)
	runsOnRe    = regexp.MustCompile(`^    runs-on:\s*(.+?)\s*$`)
	usesPinRe   = regexp.MustCompile(`^\s*uses:\s*[^\s@]+@([0-9a-f]{40})\b`)
	usesAnyRe   = regexp.MustCompile(`^\s*uses:\s*(\S+)`)
)

func parseWorkflowJobs(relPath string, raw string) ([]parsedJob, error) {
	var jobs []parsedJob
	inJobs := false
	var current *parsedJob

	for _, line := range strings.Split(raw, "\n") {
		clean := strings.SplitN(line, "#", 2)[0]
		if strings.TrimSpace(clean) == "" {
			continue
		}
		if strings.TrimSpace(clean) == "jobs:" && !strings.HasPrefix(clean, " ") {
			inJobs = true
			continue
		}
		if inJobs && !strings.HasPrefix(clean, " ") {
			inJobs = false
			if current != nil {
				jobs = append(jobs, *current)
				current = nil
			}
			continue
		}
		if !inJobs {
			continue
		}
		if m := jobHeaderRe.FindStringSubmatch(clean); m != nil {
			if current != nil {
				jobs = append(jobs, *current)
			}
			current = &parsedJob{workflow: relPath, id: m[1]}
			continue
		}
		if current == nil {
			continue
		}
		if m := jobNameRe.FindStringSubmatch(clean); m != nil {
			current.name = strings.Trim(strings.TrimSpace(m[1]), `"'`)
		}
		if m := runsOnRe.FindStringSubmatch(clean); m != nil {
			current.runsOn = strings.TrimSpace(m[1])
		}
	}
	if current != nil {
		jobs = append(jobs, *current)
	}
	if len(jobs) == 0 {
		return nil, fmt.Errorf("%s: no jobs found", relPath)
	}
	return jobs, nil
}

var (
	exprWrapperRe = regexp.MustCompile(`^\$\{\{\s*(.+?)\s*\}\}$`)
	fromJSONRe    = regexp.MustCompile(`^fromJSON\(\s*'([^']+)'\s*\)$`)
	singleQuoteRe = regexp.MustCompile(`^'([^']*)'$`)
	varExprRe     = regexp.MustCompile(`^vars\.([A-Za-z0-9_]+)$`)
)

func evalRunsOn(expr string, ctx evalContext) (resolvedRunner, error) {
	trimmed := strings.TrimSpace(expr)
	if strings.HasPrefix(trimmed, "[") {
		var labels []string
		if err := json.Unmarshal([]byte(trimmed), &labels); err != nil {
			return resolvedRunner{}, fmt.Errorf("invalid runs-on JSON array %q: %w", trimmed, err)
		}
		return resolvedRunner{labels: labels}, nil
	}
	m := exprWrapperRe.FindStringSubmatch(trimmed)
	if m == nil {
		return resolvedRunner{scalar: strings.Trim(trimmed, `"'`)}, nil
	}
	inner := strings.TrimSpace(m[1])

	// Split top-level || branches (not inside single quotes).
	orParts := splitTopLevel(inner, "||")
	for _, branch := range orParts {
		val, truthy, err := evalAndBranch(strings.TrimSpace(branch), ctx)
		if err != nil {
			return resolvedRunner{}, err
		}
		if truthy {
			return val, nil
		}
	}
	return resolvedRunner{}, nil
}

func evalAndBranch(branch string, ctx evalContext) (resolvedRunner, bool, error) {
	andParts := splitTopLevel(branch, "&&")
	var last resolvedRunner
	for _, term := range andParts {
		val, truthy, err := evalAtom(strings.TrimSpace(term), ctx)
		if err != nil {
			return resolvedRunner{}, false, err
		}
		if !truthy {
			return resolvedRunner{}, false, nil
		}
		last = val
	}
	return last, true, nil
}

func evalAtom(atom string, ctx evalContext) (resolvedRunner, bool, error) {
	switch atom {
	case "github.event.repository.private":
		if ctx.isPrivate {
			return resolvedRunner{scalar: "true"}, true, nil
		}
		return resolvedRunner{}, false, nil
	case "!github.event.repository.private":
		if !ctx.isPrivate {
			return resolvedRunner{scalar: "true"}, true, nil
		}
		return resolvedRunner{}, false, nil
	}
	if m := varExprRe.FindStringSubmatch(atom); m != nil {
		v := ctx.vars[m[1]]
		if v == "" {
			return resolvedRunner{}, false, nil
		}
		return resolvedRunner{scalar: v}, true, nil
	}
	if m := fromJSONRe.FindStringSubmatch(atom); m != nil {
		var labels []string
		if err := json.Unmarshal([]byte(m[1]), &labels); err == nil {
			return resolvedRunner{labels: labels}, len(labels) > 0, nil
		}
		var scalar string
		if err := json.Unmarshal([]byte(m[1]), &scalar); err == nil {
			return resolvedRunner{scalar: scalar}, scalar != "", nil
		}
		return resolvedRunner{}, false, fmt.Errorf("fromJSON payload %q is neither string nor string[]", m[1])
	}
	if m := singleQuoteRe.FindStringSubmatch(atom); m != nil {
		return resolvedRunner{scalar: m[1]}, m[1] != "", nil
	}
	return resolvedRunner{}, false, fmt.Errorf("unsupported GitHub Actions expression atom %q", atom)
}

func splitTopLevel(s, op string) []string {
	var parts []string
	inQuote := false
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\'':
			inQuote = !inQuote
		case '(':
			if !inQuote {
				depth++
			}
		case ')':
			if !inQuote && depth > 0 {
				depth--
			}
		}
		if !inQuote && depth == 0 && strings.HasPrefix(s[i:], op) {
			parts = append(parts, s[start:i])
			i += len(op) - 1
			start = i + 1
		}
	}
	parts = append(parts, s[start:])
	return parts
}

func isPaidOrSelfHosted(r resolvedRunner) bool {
	for _, label := range r.allLabels() {
		lower := strings.ToLower(strings.TrimSpace(label))
		if lower == "self-hosted" || strings.HasPrefix(lower, "copur-") {
			return true
		}
		if strings.HasPrefix(lower, "macos") || strings.HasPrefix(lower, "windows") {
			return true
		}
		if strings.HasPrefix(lower, "ubuntu-") && lower != "ubuntu-latest" && lower != "ubuntu-24.04" && lower != "ubuntu-22.04" {
			return true
		}
	}
	return false
}

func TestRunsOnEvaluatorContracts(t *testing.T) {
	t.Parallel()

	expr := `${{ github.event.repository.private && fromJSON('["self-hosted","linux","copur-free"]') || 'ubuntu-latest' }}`

	pubRes, err := evalRunsOn(expr, evalContext{isPrivate: false, vars: map[string]string{"CI_RUNNER": "self-hosted"}})
	if err != nil {
		t.Fatalf("eval public: %v", err)
	}
	if pubRes.isList() || pubRes.scalar != "ubuntu-latest" {
		t.Fatalf("public expected scalar ubuntu-latest, got %+v", pubRes)
	}
	if isPaidOrSelfHosted(pubRes) {
		t.Fatalf("public resolved to paid or self-hosted runner: %+v", pubRes)
	}

	privRes, err := evalRunsOn(expr, evalContext{isPrivate: true, vars: map[string]string{"CI_RUNNER": "self-hosted"}})
	if err != nil {
		t.Fatalf("eval private: %v", err)
	}
	wantPrivate := []string{"self-hosted", "linux", "copur-free"}
	if !reflect.DeepEqual(privRes.labels, wantPrivate) {
		t.Fatalf("private expected %v, got %+v", wantPrivate, privRes)
	}

	legacyExpr := `${{ vars.CI_RUNNER || 'self-hosted' }}`
	legacyPub, err := evalRunsOn(legacyExpr, evalContext{isPrivate: false, vars: map[string]string{"CI_RUNNER": "self-hosted"}})
	if err != nil {
		t.Fatalf("eval legacy: %v", err)
	}
	if !isPaidOrSelfHosted(legacyPub) {
		t.Fatalf("legacy expression must be detected as self-hosted when public, got %+v", legacyPub)
	}

	wrapped, err := evalRunsOn(`["self-hosted", "ubuntu-latest"]`, evalContext{isPrivate: false})
	if err != nil {
		t.Fatalf("eval wrapped: %v", err)
	}
	if !wrapped.isList() || !isPaidOrSelfHosted(wrapped) {
		t.Fatalf("wrapped ubuntu-latest list must be rejected, got %+v", wrapped)
	}

	paid, err := evalRunsOn(`macos-latest`, evalContext{isPrivate: false})
	if err != nil {
		t.Fatalf("eval paid: %v", err)
	}
	if !isPaidOrSelfHosted(paid) {
		t.Fatalf("macos-latest must be detected as paid runner")
	}
}

func TestListedWorkflowsSelectRunnerByVisibility(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	wantPrivate := []string{"self-hosted", "linux", "copur-free"}

	for _, spec := range listedWorkflows {
		rawBytes, err := os.ReadFile(filepath.Join(root, spec.file))
		if err != nil {
			t.Fatalf("read %s: %v", spec.file, err)
		}
		raw := string(rawBytes)
		jobs, err := parseWorkflowJobs(spec.file, raw)
		if err != nil {
			t.Fatalf("parse %s: %v", spec.file, err)
		}
		if len(jobs) != 1 {
			t.Fatalf("%s: expected 1 job, got %d", spec.file, len(jobs))
		}
		job := jobs[0]
		if job.id != spec.expectedJobID || job.name != spec.expectedJobName {
			t.Fatalf("%s: expected job %q (name %q), got %q (name %q)",
				spec.file, spec.expectedJobID, spec.expectedJobName, job.id, job.name)
		}
		if strings.Contains(job.runsOn, "vars.CI_RUNNER") {
			t.Errorf("%s (%s): runs-on must not depend on read-only vars.CI_RUNNER, got %q",
				spec.file, job.id, job.runsOn)
		}

		pubRes, err := evalRunsOn(job.runsOn, evalContext{
			isPrivate: false,
			vars:      map[string]string{"CI_RUNNER": "self-hosted"},
		})
		if err != nil {
			t.Fatalf("%s (%s): evaluate public runs-on %q: %v", spec.file, job.id, job.runsOn, err)
		}
		if pubRes.isList() || pubRes.scalar != "ubuntu-latest" {
			t.Errorf("%s (%s): public repo with CI_RUNNER=self-hosted must resolve to unwrapped \"ubuntu-latest\", got %+v",
				spec.file, job.id, pubRes)
		}
		if isPaidOrSelfHosted(pubRes) {
			t.Errorf("%s (%s): public repo selected self-hosted or paid runner: %+v",
				spec.file, job.id, pubRes)
		}

		privRes, err := evalRunsOn(job.runsOn, evalContext{
			isPrivate: true,
			vars:      map[string]string{"CI_RUNNER": "self-hosted"},
		})
		if err != nil {
			t.Fatalf("%s (%s): evaluate private runs-on %q: %v", spec.file, job.id, job.runsOn, err)
		}
		if !reflect.DeepEqual(privRes.labels, wantPrivate) {
			t.Errorf("%s (%s): private repo must resolve to %v, got %+v",
				spec.file, job.id, wantPrivate, privRes)
		}

		for _, snip := range spec.requiredSnips {
			if !strings.Contains(raw, snip) {
				t.Errorf("%s: required trigger/gate snippet missing: %q", spec.file, snip)
			}
		}
		for _, line := range strings.Split(raw, "\n") {
			if usesAnyRe.MatchString(line) && !usesPinRe.MatchString(line) {
				t.Errorf("%s: action reference is not SHA-pinned: %s", spec.file, strings.TrimSpace(line))
			}
		}
	}
}
