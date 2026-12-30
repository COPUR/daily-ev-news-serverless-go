package ciworkflow_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

type gherkinScenario struct {
	name  string
	steps []string
}

func parseFeatureFile(path string) ([]gherkinScenario, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var scenarios []gherkinScenario
	var current *gherkinScenario
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "@") {
			continue
		}
		if strings.HasPrefix(trimmed, "Scenario:") {
			if current != nil {
				scenarios = append(scenarios, *current)
			}
			current = &gherkinScenario{name: strings.TrimSpace(strings.TrimPrefix(trimmed, "Scenario:"))}
			continue
		}
		if current == nil {
			continue
		}
		for _, kw := range []string{"Given ", "When ", "Then ", "And ", "But "} {
			if strings.HasPrefix(trimmed, kw) {
				current.steps = append(current.steps, strings.TrimSpace(strings.TrimPrefix(trimmed, kw)))
				break
			}
		}
	}
	if current != nil {
		scenarios = append(scenarios, *current)
	}
	if len(scenarios) == 0 {
		return nil, fmt.Errorf("%s: no scenarios found", path)
	}
	return scenarios, nil
}

type cucumberWorld struct {
	root          string
	ctx           evalContext
	evaluated     map[string][]resolvedRunner
	auditedRaw    map[string]string
	auditedJobs   map[string][]parsedJob
	workflowFiles []string
}

type stepDef struct {
	pattern *regexp.Regexp
	fn      func(w *cucumberWorld, matches []string) error
}

func buildStepDefinitions() []stepDef {
	return []stepDef{
		{
			pattern: regexp.MustCompile(`^visibility is "(public|private)" and variable "([A-Za-z0-9_]+)" is "([^"]+)"$`),
			fn: func(w *cucumberWorld, m []string) error {
				w.ctx.isPrivate = m[1] == "private"
				if w.ctx.vars == nil {
					w.ctx.vars = map[string]string{}
				}
				w.ctx.vars[m[2]] = m[3]
				return nil
			},
		},
		{
			pattern: regexp.MustCompile(`^visibility is "(public|private)"$`),
			fn: func(w *cucumberWorld, m []string) error {
				w.ctx.isPrivate = m[1] == "private"
				if w.ctx.vars == nil {
					w.ctx.vars = map[string]string{"CI_RUNNER": "self-hosted"}
				}
				return nil
			},
		},
		{
			pattern: regexp.MustCompile(`^GitHub Actions evaluates runs-on for artifact-integrity\.yml and pr-verify\.yml$`),
			fn: func(w *cucumberWorld, _ []string) error {
				w.evaluated = map[string][]resolvedRunner{}
				for _, spec := range listedWorkflows {
					rawBytes, err := os.ReadFile(filepath.Join(w.root, spec.file))
					if err != nil {
						return err
					}
					jobs, err := parseWorkflowJobs(spec.file, string(rawBytes))
					if err != nil {
						return err
					}
					for _, job := range jobs {
						res, err := evalRunsOn(job.runsOn, w.ctx)
						if err != nil {
							return fmt.Errorf("%s (%s): %w", spec.file, job.id, err)
						}
						w.evaluated[spec.file] = append(w.evaluated[spec.file], res)
					}
				}
				return nil
			},
		},
		{
			pattern: regexp.MustCompile(`^each job resolves to "([^"]+)" unwrapped from any self-hosted list$`),
			fn: func(w *cucumberWorld, m []string) error {
				want := m[1]
				if len(w.evaluated) != len(listedWorkflows) {
					return fmt.Errorf("expected %d evaluated workflows, got %d", len(listedWorkflows), len(w.evaluated))
				}
				for file, results := range w.evaluated {
					for _, r := range results {
						if r.isList() || r.scalar != want {
							return fmt.Errorf("%s: expected unwrapped %q, got %+v", file, want, r)
						}
					}
				}
				return nil
			},
		},
		{
			pattern: regexp.MustCompile(`^zero listed jobs select a self-hosted or paid runner$`),
			fn: func(w *cucumberWorld, _ []string) error {
				for file, results := range w.evaluated {
					for _, r := range results {
						if isPaidOrSelfHosted(r) {
							return fmt.Errorf("%s: selected self-hosted or paid runner %+v", file, r)
						}
					}
				}
				return nil
			},
		},
		{
			pattern: regexp.MustCompile(`^each job resolves to (\[.+\])$`),
			fn: func(w *cucumberWorld, m []string) error {
				var want []string
				if err := json.Unmarshal([]byte(m[1]), &want); err != nil {
					return err
				}
				if len(w.evaluated) != len(listedWorkflows) {
					return fmt.Errorf("expected %d evaluated workflows, got %d", len(listedWorkflows), len(w.evaluated))
				}
				for file, results := range w.evaluated {
					for _, r := range results {
						if !reflect.DeepEqual(r.labels, want) {
							return fmt.Errorf("%s: expected labels %v, got %+v", file, want, r)
						}
					}
				}
				return nil
			},
		},
		{
			pattern: regexp.MustCompile(`^repo variables and runner registrations stay unchanged$`),
			fn: func(w *cucumberWorld, _ []string) error {
				for _, spec := range listedWorkflows {
					rawBytes, err := os.ReadFile(filepath.Join(w.root, spec.file))
					if err != nil {
						return err
					}
					text := string(rawBytes)
					if strings.Contains(text, "gh variable set") || strings.Contains(text, "vars.CI_RUNNER") {
						return fmt.Errorf("%s: workflow references or mutates CI_RUNNER variable", spec.file)
					}
				}
				return nil
			},
		},
		{
			pattern: regexp.MustCompile(`^artifact-integrity\.yml and pr-verify\.yml are audited$`),
			fn: func(w *cucumberWorld, _ []string) error {
				w.auditedRaw = map[string]string{}
				w.auditedJobs = map[string][]parsedJob{}
				for _, spec := range listedWorkflows {
					rawBytes, err := os.ReadFile(filepath.Join(w.root, spec.file))
					if err != nil {
						return err
					}
					raw := string(rawBytes)
					jobs, err := parseWorkflowJobs(spec.file, raw)
					if err != nil {
						return err
					}
					w.auditedRaw[spec.file] = raw
					w.auditedJobs[spec.file] = jobs
					w.workflowFiles = append(w.workflowFiles, spec.file)
				}
				return nil
			},
		},
		{
			pattern: regexp.MustCompile(`^the runner guardrail and Cucumber suites run$`),
			fn: func(w *cucumberWorld, _ []string) error {
				w.evaluated = map[string][]resolvedRunner{}
				publicCtx := evalContext{isPrivate: false, vars: map[string]string{"CI_RUNNER": "self-hosted"}}
				for file, jobs := range w.auditedJobs {
					for _, job := range jobs {
						res, err := evalRunsOn(job.runsOn, publicCtx)
						if err != nil {
							return fmt.Errorf("%s (%s): %w", file, job.id, err)
						}
						w.evaluated[file] = append(w.evaluated[file], res)
					}
				}
				return nil
			},
		},
		{
			pattern: regexp.MustCompile(`^zero listed jobs select self-hosted while public$`),
			fn: func(w *cucumberWorld, _ []string) error {
				for file, results := range w.evaluated {
					for _, r := range results {
						if r.isList() || r.scalar != "ubuntu-latest" || isPaidOrSelfHosted(r) {
							return fmt.Errorf("%s: public evaluation selected non-ubuntu-latest runner %+v", file, r)
						}
					}
				}
				return nil
			},
		},
		{
			pattern: regexp.MustCompile(`^all triggers, gates, tests, checks, coverage, and security scans remain intact$`),
			fn: func(w *cucumberWorld, _ []string) error {
				for _, spec := range listedWorkflows {
					raw := w.auditedRaw[spec.file]
					jobs := w.auditedJobs[spec.file]
					if len(jobs) != 1 || jobs[0].id != spec.expectedJobID || jobs[0].name != spec.expectedJobName {
						return fmt.Errorf("%s: job identity changed: %+v", spec.file, jobs)
					}
					for _, snip := range spec.requiredSnips {
						if !strings.Contains(raw, snip) {
							return fmt.Errorf("%s: missing required trigger/gate snippet %q", spec.file, snip)
						}
					}
				}
				return nil
			},
		},
	}
}

func TestCucumberCIRunnerByRepositoryVisibility(t *testing.T) {
	t.Parallel()
	root := repoRoot(t)
	featurePath := filepath.Join(root, "tests", "features", "ci_runner_by_repository_visibility.feature")
	scenarios, err := parseFeatureFile(featurePath)
	if err != nil {
		t.Fatalf("parse feature file: %v", err)
	}
	if len(scenarios) != 3 {
		t.Fatalf("expected 3 scenarios in %s, got %d", featurePath, len(scenarios))
	}
	defs := buildStepDefinitions()

	for _, sc := range scenarios {
		sc := sc
		t.Run(sc.name, func(t *testing.T) {
			t.Parallel()
			world := &cucumberWorld{root: root}
			for _, stepText := range sc.steps {
				matched := false
				for _, def := range defs {
					if m := def.pattern.FindStringSubmatch(stepText); m != nil {
						matched = true
						if err := def.fn(world, m); err != nil {
							t.Fatalf("step %q failed: %v", stepText, err)
						}
						break
					}
				}
				if !matched {
					t.Fatalf("no Cucumber step definition matched %q", stepText)
				}
			}
		})
	}
}
