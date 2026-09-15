// Command covercheck enforces per-layer coverage floors from a Go coverage
// profile.
//
// It aggregates by package rather than reading `go test`'s per-package summary,
// because the summary attributes a package's coverage only to its own tests. An
// integration test under test/ exercises inbound adapters that have no tests of
// their own, and that work should count where it happened.
//
// Thresholds are recorded here, before the measurement, not chosen after seeing
// the number.
package main

import (
	"bufio"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
)

// floor is a coverage requirement for every package matching a prefix.
type floor struct {
	prefix  string
	minimum float64
	why     string
}

// The floors. Domain packages carry the invariants, so they are held highest;
// application packages orchestrate; adapters translate and are additionally
// covered by golden and integration tests.
// The patterns are by layer rather than by context, so a new bounded context
// is gated the day it appears. Naming contexts here would mean a context
// nobody added to this list is a context nobody covers, and the gap would be
// silent: the gate would pass because it never looked.
//
// "*" matches exactly one path segment.
var floors = []floor{
	{"internal/sharedkernel", 85, "the scope vocabulary every context depends on"},
	{"internal/*/domain", 85, "the aggregates and their invariants"},
	{"internal/*/application", 75, "the use cases"},
	{"internal/*/adapters", 70, "mapping and transport, also covered by golden and integration tests"},
	{"internal/platform", 70, "reusable technical adapters"},
	{"contracts", 70, "the versioned transport contracts"},
}

// exempt packages are test support: their own coverage is meaningless because
// their job is to be called by other packages' tests.
var exempt = []string{"internal/sharedkernel/tenanttest"}

type counts struct{ covered, total int64 }

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: covercheck <coverprofile>")
		os.Exit(2)
	}
	byPackage, err := parseProfile(os.Args[1])
	if err != nil {
		fmt.Fprintf(os.Stderr, "covercheck: %v\n", err)
		os.Exit(2)
	}
	if failed := report(byPackage, os.Stdout); failed {
		os.Exit(1)
	}
}

// parseProfile reads a coverprofile and sums statements per package.
//
// `go test -coverpkg` writes one profile per test binary and concatenates them,
// so the same block appears once for every binary that could have run it. The
// blocks are deduplicated by position and their hits combined — which is what
// "mode: set" means — because counting a block once per binary would inflate
// every total and make a well-covered package look untested.
func parseProfile(path string) (map[string]*counts, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	type blockKey struct {
		location string
		span     string
	}
	type block struct {
		pkg        string
		statements int64
		covered    bool
	}
	blocks := map[blockKey]*block{}

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" || strings.HasPrefix(line, "mode:") {
			continue
		}
		// <file>:<startLine>.<col>,<endLine>.<col> <statements> <count>
		location, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) != 3 {
			continue
		}
		statements, err := strconv.ParseInt(fields[1], 10, 64)
		if err != nil {
			continue
		}
		hits, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil {
			continue
		}

		key := blockKey{location: location, span: fields[0]}
		b, seen := blocks[key]
		if !seen {
			b = &block{pkg: packageOf(location), statements: statements}
			blocks[key] = b
		}
		if hits > 0 {
			b.covered = true
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}

	out := map[string]*counts{}
	for _, b := range blocks {
		c := out[b.pkg]
		if c == nil {
			c = &counts{}
			out[b.pkg] = c
		}
		c.total += b.statements
		if b.covered {
			c.covered += b.statements
		}
	}
	return out, nil
}

// packageOf strips the module prefix and the file name from a profile location.
func packageOf(location string) string {
	dir := location
	if i := strings.LastIndex(location, "/"); i >= 0 {
		dir = location[:i]
	}
	if i := strings.Index(dir, "/internal/"); i >= 0 {
		return dir[i+1:]
	}
	if i := strings.Index(dir, "/cmd/"); i >= 0 {
		return dir[i+1:]
	}
	return dir
}

func report(byPackage map[string]*counts, out *os.File) bool {
	packages := make([]string, 0, len(byPackage))
	for pkg := range byPackage {
		packages = append(packages, pkg)
	}
	sort.Strings(packages)

	failed := false
	for _, pkg := range packages {
		if isExempt(pkg) {
			continue
		}
		required, why, ok := floorFor(pkg)
		if !ok {
			continue
		}
		c := byPackage[pkg]
		if c.total == 0 {
			continue
		}
		pct := 100 * float64(c.covered) / float64(c.total)
		switch {
		case pct+1e-9 < required:
			failed = true
			fmt.Fprintf(out, "FAIL %-55s %5.1f%% < %.0f%%  (%s)\n", pkg, pct, required, why)
		default:
			fmt.Fprintf(out, "ok   %-55s %5.1f%% >= %.0f%%\n", pkg, pct, required)
		}
	}
	return failed
}

func isExempt(pkg string) bool {
	for _, e := range exempt {
		if pkg == e {
			return true
		}
	}
	return false
}

// floorFor picks the most specific matching floor. A pattern with more
// literal segments wins, so internal/sharedkernel beats internal/*/domain.
func floorFor(pkg string) (float64, string, bool) {
	best := floor{}
	bestScore := -1
	found := false
	for _, f := range floors {
		if !matchPrefix(f.prefix, pkg) {
			continue
		}
		score := specificity(f.prefix)
		if score > bestScore {
			best, bestScore, found = f, score, true
		}
	}
	return best.minimum, best.why, found
}

// matchPrefix matches a pattern against a package path, where "*" stands for
// exactly one segment.
func matchPrefix(pattern, pkg string) bool {
	pp := strings.Split(pattern, "/")
	sp := strings.Split(pkg, "/")
	if len(sp) < len(pp) {
		return false
	}
	for i, want := range pp {
		if want != "*" && want != sp[i] {
			return false
		}
	}
	return true
}

// specificity counts the literal segments in a pattern, so a wildcard never
// outranks a name.
func specificity(pattern string) int {
	score := 0
	for _, segment := range strings.Split(pattern, "/") {
		if segment != "*" {
			score += 2
		} else {
			score++
		}
	}
	return score
}
