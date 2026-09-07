// Command archcheck is the repository's architecture-fitness analyzer. It
// enforces the dependency table in the development plan (section 2.2), the
// forbidden dumping-ground package names, the cross-context isolation rule,
// the one-context-per-deployable rule, the AWS SDK v1 / X-Ray / cgo bans and
// the sentinel-tenant literal ban. It uses only the standard library.
//
// Usage: archcheck [-root DIR]
package main

import (
	"flag"
	"fmt"
	"os"
	"sort"
)

func main() {
	root := flag.String("root", ".", "module root containing go.mod")
	flag.Parse()
	violations, err := Check(*root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "archcheck: %v\n", err)
		os.Exit(2)
	}
	sort.Slice(violations, func(i, j int) bool {
		if violations[i].File != violations[j].File {
			return violations[i].File < violations[j].File
		}
		return violations[i].Rule < violations[j].Rule
	})
	for _, v := range violations {
		fmt.Fprintf(os.Stderr, "%s: %s: %s\n", v.File, v.Rule, v.Detail)
	}
	if len(violations) > 0 {
		fmt.Fprintf(os.Stderr, "archcheck: %d violation(s)\n", len(violations))
		os.Exit(1)
	}
	fmt.Println("archcheck: no violations")
}
