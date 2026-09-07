// Command repocheck is the repository-hygiene gate: branch naming, anonymity
// and secret-like literals, hard-coded tenant identifiers in production Go
// code, and the Go dependency allowlist. It is the Go port of the current
// platform's check_branch_naming, check_repo_hygiene and
// check_dependency_guardrails scripts (development plan section 2.3).
//
// Usage: repocheck [-root DIR] [-branch NAME]
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func main() {
	root := flag.String("root", ".", "repository root")
	branch := flag.String("branch", "", "branch name to validate (default: GITHUB_HEAD_REF, then git)")
	flag.Parse()

	name := *branch
	if name == "" {
		name = os.Getenv("GITHUB_HEAD_REF")
	}
	if name == "" {
		name = currentBranch(*root)
	}

	var findings []string
	if name == "" {
		fmt.Println("repocheck: detached HEAD, branch naming not checked")
	} else if err := CheckBranchName(name); err != nil {
		findings = append(findings, err.Error())
	}
	hygiene, err := CheckHygiene(*root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "repocheck: %v\n", err)
		os.Exit(2)
	}
	findings = append(findings, hygiene...)
	deps, err := CheckDependencies(*root)
	if err != nil {
		fmt.Fprintf(os.Stderr, "repocheck: %v\n", err)
		os.Exit(2)
	}
	findings = append(findings, deps...)

	for _, finding := range findings {
		fmt.Fprintln(os.Stderr, finding)
	}
	if len(findings) > 0 {
		fmt.Fprintf(os.Stderr, "repocheck: %d finding(s)\n", len(findings))
		os.Exit(1)
	}
	fmt.Println("repocheck: clean")
}

func currentBranch(root string) string {
	cmd := exec.Command("git", "-C", root, "symbolic-ref", "--quiet", "--short", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
