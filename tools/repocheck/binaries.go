package main

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// A compiled executable in the tree is always a mistake.
//
// It is platform-specific, so it is 4 MB of somebody else's architecture that
// nobody else can run; it is a build output, so it is stale the moment the
// source changes; and it is opaque, so no review can read it. Four of them
// reached this repository — `archcheck`, `covercheck` and `repocheck` as Mach-O
// and `tracecheck` as ELF — were pinned by the integrity manifest, and were
// reported clean by this tool, because the line scanner only reads files whose
// extension it recognises and a compiled binary has no extension at all.
//
// This check reads the first bytes instead of the name, so an executable is
// caught whatever it is called.

// executableMagic is the leading bytes of the formats a Go build can produce on
// the platforms this repository targets. Images, fonts and archives are
// deliberately absent: they are legitimate content, and flagging them would
// make this rule something a reviewer learns to skip.
var executableMagic = [][]byte{
	{0xcf, 0xfa, 0xed, 0xfe}, // Mach-O 64-bit, little-endian
	{0xce, 0xfa, 0xed, 0xfe}, // Mach-O 32-bit, little-endian
	{0xfe, 0xed, 0xfa, 0xcf}, // Mach-O 64-bit, big-endian
	{0xfe, 0xed, 0xfa, 0xce}, // Mach-O 32-bit, big-endian
	{0xca, 0xfe, 0xba, 0xbe}, // Mach-O universal binary
	{0x7f, 'E', 'L', 'F'},    // ELF
	{'M', 'Z'},               // PE and DOS
}

// CheckNoCompiledBinaries refuses a compiled executable anywhere in the tree.
//
// It walks the same positions the line scanner does and skips the same
// directories, so a build output under build/ is still ignored: what is refused
// is one that has been put somewhere it would be committed.
func CheckNoCompiledBinaries(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") || name == "build" || name == "vendor" || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		info, statErr := d.Info()
		if statErr != nil || info.Size() < 4 {
			return nil
		}
		file, openErr := os.Open(path)
		if openErr != nil {
			return nil
		}
		defer file.Close()
		header := make([]byte, 4)
		n, readErr := file.Read(header)
		if readErr != nil || n < 2 {
			return nil
		}
		header = header[:n]
		for _, magic := range executableMagic {
			if len(header) >= len(magic) && bytes.Equal(header[:len(magic)], magic) {
				rel, relErr := filepath.Rel(root, path)
				if relErr != nil {
					rel = path
				}
				out = append(out, filepath.ToSlash(rel))
				return nil
			}
		}
		return nil
	})
	return out, err
}
