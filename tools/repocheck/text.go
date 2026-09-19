package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"unicode/utf8"
)

// Everything this repository commits is text a reviewer can read.
//
// That is not an aspiration here, it is a measured fact: at the time this rule
// was written every one of the tracked files was valid UTF-8 with no NUL byte,
// diagrams included, because they are SVG. Stating the property and enforcing
// it closes the hole the compiled-binary rule leaves open.
//
// The hole: compiled-binary reads leading bytes, so a payload with a text
// header walks straight past it. A 31-byte shebang hid a 7.2 MB arm64 ELF from
// repocheck, which reported clean. It hid from the artifact manifest too, but
// only at a path with no text suffix: `scripts/verify_artifacts.py` decodes
// every path whose suffix is in its TEXT_SUFFIXES set, and `.sh` is in it, so
// `zz_smuggler.sh` was already refused there as "text file is not UTF-8" while
// `zz_smuggler` was pinned. The earlier wording here said the manifest pinned
// the `.sh` file, which it did not. Reading further is not the answer, because
// a script may legitimately contain anything. Refusing content review cannot
// read is.
//
// What this does not catch, said plainly: a payload encoded as text — base64
// behind the same shebang — is text, and passes. That is a different defect.
// This rule is about opacity, and base64 is not opaque so much as tedious; a
// reviewer can see it and ask. Nothing here claims to stop obfuscation.

// textExceptions names the files allowed to hold something other than text,
// each with the reason a reviewer needs.
//
// It is empty, and that is the point: this repository has no binary content
// today. Adding an entry is a code change a reviewer sees, which is the right
// friction — a binary file here is a design question, in the same way an
// unfamiliar directory is one for the layer-position rule.
var textExceptions = map[string]bool{}

// isText reports whether a file's contents are text.
//
// A NUL byte is the test that matters: no text format this repository uses
// contains one, and every executable format does. Valid UTF-8 is checked as
// well, so a file that is bytes rather than characters is refused even without
// a NUL.
func isText(content []byte) bool {
	if bytes.IndexByte(content, 0) >= 0 {
		return false
	}
	return utf8.Valid(content)
}

// FindNonTextFiles returns every file under root whose contents are not text.
//
// A file whose leading bytes are a build output is left to the compiled-binary
// rule, which says something more specific about it. Reporting both would put
// one file under two rules and teach a reader that the second is noise.
//
// The handoff had a hole until N-48. looksExecutable is given the whole file
// here, so it confirms a Windows PE by following e_lfanew wherever it points,
// and deferred it to a rule that read only headerLength bytes and could not
// confirm a PE whose e_lfanew exceeds 64 — which is every PE a Go toolchain
// emits. Such a file was reported by neither rule. The compiled-binary rule now
// follows the offset into the file, so what is deferred here is caught there.
func FindNonTextFiles(root string, exceptions map[string]bool) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if path != root && d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		if isText(content) || looksExecutable(content) {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			rel = path
		}
		rel = filepath.ToSlash(rel)
		if exceptions[rel] {
			return nil
		}
		out = append(out, rel)
		return nil
	})
	return out, err
}

// CheckNoNonTextFiles refuses non-text content that could be committed.
//
// Exemption is git's answer rather than a list of directory names, for the same
// reason it is in the compiled-binary rule: whether a path is exempt is not a
// question about its name.
func CheckNoNonTextFiles(root string) ([]string, error) {
	found, err := FindNonTextFiles(root, textExceptions)
	if err != nil {
		return nil, err
	}
	ignored := IgnoredByGit(root, found)
	var out []string
	for _, path := range found {
		if !ignored[path] {
			out = append(out, path)
		}
	}
	return out, nil
}
