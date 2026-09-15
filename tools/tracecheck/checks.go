package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// bomPrefixes are the component families allocated in BILL_OF_MATERIALS.md.
// A family is added here in the same change that adds its first row.
const bomPrefixes = `FN|SEC|Q|DATA|RB|ART|TOOL|EDGE|NET|ORG|OBS|SW|EVT|AI|BAK|LEG|S3`

var (
	// A BOM row leads with a one- or two-digit ordinal and an optional letter
	// suffix (DATA-21, FN-API-12A, EDGE-05A). Three digits is a requirement.
	bomRowRe = regexp.MustCompile(
		`(?m)^\|\s*((?:` + bomPrefixes + `)(?:-[A-Z]+)?-[0-9]{1,2}[A-Z]?)\s*\|`)
	bomCiteRe = regexp.MustCompile(
		`\b((?:` + bomPrefixes + `)(?:-[A-Z]+)?-[0-9]{1,2}[A-Z]?)\b`)

	nfrRowRe  = regexp.MustCompile(`(?m)^\|\s*(NFR-[A-Z]+-[0-9]{3})\s*\|`)
	nfrCiteRe = regexp.MustCompile(`\b(NFR-[A-Z]+-[0-9]{3})\b`)

	// Requirement rows are three-digit, with or without a middle segment:
	// USR-ARC-001, DATA-001, SEC-MEDIA-001.
	reqRowRe  = regexp.MustCompile(`(?m)^\|\s*([A-Z]+(?:-[A-Z]+)?-[0-9]{3})\s*\|`)
	reqCiteRe = regexp.MustCompile(`\b([A-Z]+(?:-[A-Z]+)?-[0-9]{3})\b`)
)

// registerFiles are the documents that allocate each identifier namespace.
var registerFiles = struct {
	bom, nfr, requirements string
}{
	bom:          "docs/aws-serverless/BILL_OF_MATERIALS.md",
	nfr:          "docs/aws-serverless/NON_FUNCTIONAL_REQUIREMENTS.md",
	requirements: "docs/aws-serverless/REQUIREMENTS_TRACEABILITY.md",
}

// Registry holds every identifier the package registers allocate, and the
// families they are allocated in.
//
// A family is everything before the final numeric group: DATA-21 and DATA-001
// are both family "DATA", while EVT-ACQ-001 is family "EVT-ACQ". Only
// citations in an allocated family are resolved, because this repository holds
// no register for the diagram, command, event-catalogue or current-platform
// series, and a check must not claim authority over a namespace it cannot
// resolve. Widening the check means adding that namespace's register first.
type Registry struct {
	BOM          map[string]bool
	NFR          map[string]bool
	Requirements map[string]bool

	bomFamilies map[string]bool
	reqFamilies map[string]bool
}

// familyOf strips the final numeric group and any letter suffix.
func familyOf(id string) string {
	if i := strings.LastIndex(id, "-"); i > 0 {
		return id[:i]
	}
	return id
}

func families(ids map[string]bool) map[string]bool {
	out := map[string]bool{}
	for id := range ids {
		out[familyOf(id)] = true
	}
	return out
}

// Finding is one traceability violation, located for a reader.
type Finding struct {
	File   string
	Line   int
	ID     string
	Rule   string
	Detail string
}

func (f Finding) String() string {
	return fmt.Sprintf("%s:%d: %s %s: %s", f.File, f.Line, f.Rule, f.ID, f.Detail)
}

// collect reads one register and returns the identifiers its rows allocate.
// A missing register yields an empty set rather than an error, so the tool
// runs against a partial tree.
func collect(root, rel string, re *regexp.Regexp) (map[string]bool, error) {
	out := map[string]bool{}
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return nil, err
	}
	for _, m := range re.FindAllStringSubmatch(string(raw), -1) {
		out[m[1]] = true
	}
	return out, nil
}

// ParseRegisters reads the three registers that allocate identifiers.
func ParseRegisters(root string) (*Registry, error) {
	bom, err := collect(root, registerFiles.bom, bomRowRe)
	if err != nil {
		return nil, err
	}
	nfr, err := collect(root, registerFiles.nfr, nfrRowRe)
	if err != nil {
		return nil, err
	}
	// The NFR register and the traceability register both allocate requirement
	// rows; the MED and MEDIA families enter through the former.
	req, err := collect(root, registerFiles.requirements, reqRowRe)
	if err != nil {
		return nil, err
	}
	nfrReq, err := collect(root, registerFiles.nfr, reqRowRe)
	if err != nil {
		return nil, err
	}
	for id := range nfrReq {
		req[id] = true
	}
	return &Registry{
		BOM:          bom,
		NFR:          nfr,
		Requirements: req,
		bomFamilies:  families(bom),
		reqFamilies:  families(req),
	}, nil
}

// skipDir reports directories whose identifiers are not this package's to
// resolve. docs/current-platform holds SHA-pinned snapshots of the
// Node.js/MongoDB platform, which keeps an independent identifier series.
func skipDir(rel string) bool {
	switch {
	case rel == "docs/current-platform":
		return true
	case strings.HasPrefix(rel, "docs/current-platform/"):
		return true
	}
	return false
}

// CheckCitations reports every identifier cited under docs/ that does not
// resolve to a row in its register.
func CheckCitations(root string, reg *Registry) ([]Finding, error) {
	var findings []Finding
	docs := filepath.Join(root, "docs")
	if _, err := os.Stat(docs); os.IsNotExist(err) {
		return nil, nil
	}
	err := filepath.WalkDir(docs, func(full string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(root, full)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			if skipDir(rel) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.ToLower(filepath.Ext(full)) != ".md" {
			return nil
		}
		raw, err := os.ReadFile(full)
		if err != nil {
			return err
		}
		for number, line := range strings.Split(string(raw), "\n") {
			findings = append(findings, citationsInLine(rel, number+1, line, reg)...)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(findings, func(i, j int) bool {
		if findings[i].File != findings[j].File {
			return findings[i].File < findings[j].File
		}
		if findings[i].Line != findings[j].Line {
			return findings[i].Line < findings[j].Line
		}
		return findings[i].ID < findings[j].ID
	})
	return findings, nil
}

// citationsInLine resolves one line against all three namespaces. NFR is
// matched first because NFR-CAP-001 also satisfies the requirement grammar.
func citationsInLine(rel string, number int, line string, reg *Registry) []Finding {
	var out []Finding
	claimed := map[string]bool{}

	for _, m := range nfrCiteRe.FindAllStringSubmatch(line, -1) {
		id := m[1]
		claimed[id] = true
		if !reg.NFR[id] {
			out = append(out, Finding{rel, number, id, "nfr",
				"no row in " + registerFiles.nfr})
		}
	}
	for _, m := range reqCiteRe.FindAllStringSubmatch(line, -1) {
		id := m[1]
		if claimed[id] {
			continue
		}
		claimed[id] = true
		if !reg.reqFamilies[familyOf(id)] {
			continue
		}
		if !reg.Requirements[id] {
			out = append(out, Finding{rel, number, id, "requirement",
				"no row in " + registerFiles.requirements})
		}
	}
	for _, m := range bomCiteRe.FindAllStringSubmatch(line, -1) {
		id := m[1]
		if claimed[id] {
			continue
		}
		claimed[id] = true
		if !reg.bomFamilies[familyOf(id)] {
			continue
		}
		if !reg.BOM[id] {
			out = append(out, Finding{rel, number, id, "bom",
				"no row in " + registerFiles.bom})
		}
	}
	return out
}

// CheckDeployables applies the NFR-MNT-003 rule that every deployable maps to
// a BOM component. A deployable is a directory under cmd/; the mapping is a
// FN- row naming it. No cmd/ directory exists before its owning work package
// creates one, so an absent tree is not a violation.
func CheckDeployables(root string, reg *Registry) ([]Finding, error) {
	cmd := filepath.Join(root, "cmd")
	entries, err := os.ReadDir(cmd)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(registerFiles.bom)))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	bom := string(raw)

	var findings []Finding
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if named := deployableHasBomRow(bom, name); !named {
			findings = append(findings, Finding{
				File: "cmd/" + name,
				Line: 0,
				ID:   name,
				Rule: "deployable-bom",
				Detail: "no FN- row in " + registerFiles.bom +
					" names this deployable (NFR-MNT-003)",
			})
		}
	}
	sort.Slice(findings, func(i, j int) bool { return findings[i].ID < findings[j].ID })
	return findings, nil
}

// deployableHasBomRow reports whether a FN- row mentions the deployable name.
func deployableHasBomRow(bom, name string) bool {
	for _, line := range strings.Split(bom, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "| FN-") {
			continue
		}
		if strings.Contains(line, name) {
			return true
		}
	}
	return false
}
