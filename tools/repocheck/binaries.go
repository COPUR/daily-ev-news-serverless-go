package main

import (
	"bytes"
	"encoding/binary"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// A compiled executable in the tree is always a mistake.
//
// It is platform-specific, so it is megabytes of somebody else's architecture
// that nobody else can run; it is a build output, so it is stale the moment the
// source changes; and it is opaque, so no review can read it. Four of them
// reached this repository — `covercheck` and `repocheck` as Mach-O arm64,
// `archcheck` and `tracecheck` as Linux ELF — and this tool reported clean,
// because the line scanner only opens files whose extension it recognises and a
// compiled binary has no extension at all. The integrity manifest was no
// backstop either: it pinned three of the four names, never `tracecheck`, and
// its `archcheck` line still held the hash of a superseded Mach-O build while
// the tree carried an ELF.
//
// This check reads leading bytes instead of the name, so an executable is
// caught whatever it is called.

// executableMagic is the leading bytes of the formats a Go toolchain can emit.
// Images, fonts and archives of content are deliberately absent: they are
// legitimate here, and flagging them would make this rule something a reviewer
// learns to skip.
//
// Every entry is at least four bytes and begins with a byte no UTF-8 text can
// start with. A shorter prefix would collide with prose: "MZ" alone is the ISO
// 3166 code for Mozambique and the first two characters of one base64 blob in
// 4096, so PE is identified by its signature below rather than by a prefix.
var executableMagic = [][]byte{
	{0xcf, 0xfa, 0xed, 0xfe},            // Mach-O 64-bit, little-endian
	{0xce, 0xfa, 0xed, 0xfe},            // Mach-O 32-bit, little-endian
	{0xfe, 0xed, 0xfa, 0xcf},            // Mach-O 64-bit, big-endian
	{0xfe, 0xed, 0xfa, 0xce},            // Mach-O 32-bit, big-endian
	{0xca, 0xfe, 0xba, 0xbe},            // Mach-O universal binary
	{0x7f, 'E', 'L', 'F'},               // ELF
	{0x00, 'a', 's', 'm'},               // WebAssembly, which GOOS=wasip1 and js emit
	{'!', '<', 'a', 'r', 'c', 'h', '>'}, // ar archive, which -buildmode=archive emits
}

// headerLength covers every prefix above, and a PE whose DOS header points at
// its signature within these bytes.
//
// It does not cover the PE a Go toolchain actually emits, whose e_lfanew is
// 0x80. isPE refuses to guess past what it was given, so that file is confirmed
// by neither this rule nor the non-text rule, which defers to this one for
// anything looksExecutable accepts. A `GOOS=windows` build therefore passes
// repocheck entirely, while `scripts/verify_artifacts.py` refuses it as
// "not text". Recorded as N-48 rather than changed here: raising this constant
// changes what a gate accepts, which is its own change with its own argument.
const headerLength = 0x40 + 4

// looksExecutable reports whether a file's leading bytes are a format a Go
// build can produce.
func looksExecutable(header []byte) bool {
	for _, magic := range executableMagic {
		if len(header) >= len(magic) && bytes.Equal(header[:len(magic)], magic) {
			return true
		}
	}
	return isPE(header)
}

// isPE identifies a Windows executable by following the DOS stub to the PE
// signature. Matching "MZ" alone would refuse ordinary text, and a rule that
// refuses ordinary text is one that gets disabled.
func isPE(header []byte) bool {
	if len(header) < 0x40+4 || header[0] != 'M' || header[1] != 'Z' {
		return false
	}
	offset := binary.LittleEndian.Uint32(header[0x3c:0x40])
	// The signature must lie inside what we read; a larger offset means the
	// file is not a PE we can confirm, and guessing is how false positives start.
	if offset+4 > uint32(len(header)) {
		return false
	}
	return bytes.Equal(header[offset:offset+4], []byte{'P', 'E', 0x00, 0x00})
}

// FindCompiledBinaries returns every file under root whose leading bytes say it
// is a compiled executable.
//
// It descends into everything except `.git`. The earlier form of this rule
// skipped any dot-directory, `vendor` and `node_modules` by name, which exempted
// `.github/` and `.claude/` — two directories whose contents are committed
// source — and any nested `vendor/`. Whether a path is exempt is not a question
// about its name; it is a question about whether git would commit it, which
// IgnoredByGit answers.
func FindCompiledBinaries(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			// An unreadable directory is not this rule's business to fail on.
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
		// Only regular files. A symlink is followed by whatever it points at,
		// and a device or FIFO would block on read.
		if !d.Type().IsRegular() {
			return nil
		}
		file, openErr := os.Open(path)
		if openErr != nil {
			return nil
		}
		defer file.Close()
		header := make([]byte, headerLength)
		n, readErr := file.Read(header)
		if n <= 0 || (readErr != nil && n == 0) {
			return nil
		}
		if looksExecutable(header[:n]) {
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				rel = path
			}
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	return out, err
}

// IgnoredByGit returns the subset of paths git would refuse to commit.
//
// It asks git rather than reproducing its rules, because a second
// implementation of .gitignore is a second thing to be wrong. When git cannot
// answer — not a repository, not installed — nothing is treated as ignored, so
// the rule fails loud rather than silently exempting the tree it cannot read.
func IgnoredByGit(root string, paths []string) map[string]bool {
	ignored := make(map[string]bool)
	if len(paths) == 0 {
		return ignored
	}
	cmd := exec.Command("git", "check-ignore", "--stdin")
	cmd.Dir = root
	cmd.Stdin = strings.NewReader(strings.Join(paths, "\n") + "\n")
	output, err := cmd.Output()
	if err != nil {
		// Exit 1 means nothing matched, which is not an error. Anything else
		// means git could not answer, and then nothing is exempt.
		if exitErr, ok := err.(*exec.ExitError); !ok || exitErr.ExitCode() != 1 {
			return ignored
		}
	}
	for _, line := range strings.Split(strings.TrimSpace(string(output)), "\n") {
		if line != "" {
			ignored[filepath.ToSlash(line)] = true
		}
	}
	return ignored
}

// CheckNoCompiledBinaries refuses a compiled executable that could be committed.
//
// A build output under an ignored path is left alone: building is not the
// offence, putting the result somewhere it would be committed is.
func CheckNoCompiledBinaries(root string) ([]string, error) {
	found, err := FindCompiledBinaries(root)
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
