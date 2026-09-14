// Command tracecheck is the traceability gate required by NFR-MNT-003: every
// deployable, table, queue, event, API, role and alarm maps to a BOM ID, IaC
// unit and requirement, and this command fails otherwise.
//
// It resolves two things today. Every identifier cited under docs/ must have a
// row in the register that allocates it, which is the mechanical form of the
// identifier review that WP-0.4 ran by hand. And every deployable under cmd/
// must be named by a FN- row in the bill of materials. The IaC half of
// NFR-MNT-003 cannot be checked before G0, because no infrastructure unit
// exists; that half arrives with WP-1.5.
//
// Only namespaces this repository holds a register for are resolved. The
// diagram, command, event-catalogue and current-platform series have no
// register here, so citing one is not reported: a check must not claim
// authority over a namespace it cannot resolve. Widening the check means
// adding that register first.
//
// Usage: tracecheck [-root DIR] [-rule RULE]
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
)

func main() {
	root := flag.String("root", ".", "repository root")
	rule := flag.String("rule", "", "report only this rule (nfr, requirement, bom, deployable-bom)")
	exclude := flag.String("exclude", "", "comma-separated rules to omit; the reason belongs in the caller")
	flag.Parse()

	omitted := map[string]bool{}
	for _, name := range strings.Split(*exclude, ",") {
		if name = strings.TrimSpace(name); name != "" {
			omitted[name] = true
		}
	}

	registry, err := ParseRegisters(*root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tracecheck: %v\n", err)
		os.Exit(2)
	}

	citations, err := CheckCitations(*root, registry)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tracecheck: %v\n", err)
		os.Exit(2)
	}
	deployables, err := CheckDeployables(*root, registry)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tracecheck: %v\n", err)
		os.Exit(2)
	}

	all := append(citations, deployables...)
	var findings []Finding
	for _, f := range all {
		if *rule != "" && f.Rule != *rule {
			continue
		}
		if omitted[f.Rule] {
			continue
		}
		findings = append(findings, f)
	}

	for _, f := range findings {
		fmt.Fprintln(os.Stderr, f.String())
	}
	if len(findings) > 0 {
		byRule := map[string]int{}
		for _, f := range findings {
			byRule[f.Rule]++
		}
		var parts []string
		for _, name := range []string{"nfr", "requirement", "bom", "deployable-bom"} {
			if byRule[name] > 0 {
				parts = append(parts, fmt.Sprintf("%s=%d", name, byRule[name]))
			}
		}
		fmt.Fprintf(os.Stderr, "tracecheck: %d finding(s) [%s]\n",
			len(findings), strings.Join(parts, " "))
		os.Exit(1)
	}
	fmt.Printf("tracecheck: clean (%d BOM, %d NFR, %d requirement ids registered)\n",
		len(registry.BOM), len(registry.NFR), len(registry.Requirements))
}
