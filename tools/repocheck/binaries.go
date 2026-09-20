package main

import (
	"bytes"
	"encoding/binary"
	"io"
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

// looksExecutable reports whether the bytes it is given are a format a Go build
// can produce, according to the shared policy in tools/config/committed-content.json.
//
// For PE this answers only within those bytes. A caller holding a whole file —
// the non-text rule does — gets a complete answer; a caller holding a header
// uses looksExecutableFile instead.
func looksExecutable(header []byte, policy contentPolicy) bool {
	for _, magic := range policy.Magic {
		if len(header) >= len(magic) && bytes.Equal(header[:len(magic)], magic) {
			return true
		}
	}
	return isPE(header, policy)
}

// looksExecutableFile reports whether an open file is a compiled executable,
// reading past its header only to follow a DOS stub to the signature it names.
//
// This is what closes N-48. `GOOS=windows go build` emits e_lfanew = 0x80, past
// headerLength, so the header alone could never confirm one: the file was
// dropped by this rule and by the non-text rule, which defers to this one for
// anything looksExecutable accepts. Following the offset costs one four-byte
// read for a file beginning "MZ" and nothing for every other file, which is
// cheaper than reading a larger header for all of them and exact rather than a
// guess at how far a signature might sit.
func looksExecutableFile(file io.ReaderAt, header []byte, policy contentPolicy) bool {
	if looksExecutable(header, policy) {
		return true
	}
	offset, ok := peSignatureOffset(header, policy)
	if !ok {
		return false
	}
	signature := make([]byte, len(policy.PESignature))
	// Short of the offset, or unreadable: not a PE this can confirm, and
	// guessing is how false positives start.
	if _, err := file.ReadAt(signature, offset); err != nil {
		return false
	}
	return bytes.Equal(signature, policy.PESignature)
}

// peSignatureOffset reports where a DOS header says its PE signature is. It
// does not confirm a PE — prose beginning "MZ" has an offset too, and the
// bytes there have to be read before anything is claimed.
func peSignatureOffset(header []byte, policy contentPolicy) (int64, bool) {
	end := policy.LfanewOffset + policy.LfanewLength
	if len(header) < end || !bytes.HasPrefix(header, policy.DOSSignature) {
		return 0, false
	}
	// int64, because e_lfanew is a uint32 a crafted file chooses: computing
	// offset+4 in uint32 wraps, and 0xffffffff once passed a length test and
	// then sliced [4294967295:3], panicking the whole run.
	return int64(binary.LittleEndian.Uint32(header[policy.LfanewOffset:end])), true
}

// isPE identifies a Windows executable by following the DOS stub to the PE
// signature within the bytes given. Matching "MZ" alone would refuse ordinary
// text, and a rule that refuses ordinary text is one that gets disabled.
func isPE(header []byte, policy contentPolicy) bool {
	offset, ok := peSignatureOffset(header, policy)
	if !ok {
		return false
	}
	width := int64(len(policy.PESignature))
	if offset+width > int64(len(header)) {
		return false
	}
	return bytes.Equal(header[offset:offset+width], policy.PESignature)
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
func FindCompiledBinaries(root string, policy contentPolicy) ([]string, error) {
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
		header := make([]byte, policy.headerLength())
		n, readErr := file.Read(header)
		if n <= 0 || (readErr != nil && n == 0) {
			return nil
		}
		if looksExecutableFile(file, header[:n], policy) {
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
func CheckNoCompiledBinaries(root string, policy contentPolicy) ([]string, error) {
	found, err := FindCompiledBinaries(root, policy)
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
