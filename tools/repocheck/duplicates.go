package main

import (
	"io/fs"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// A file-sync duplicate in the working copy breaks the build, and .gitignore
// cannot fix it.
//
// Desktop file sync — iCloud Drive, Dropbox, OneDrive — resolves a collision by
// keeping both sides and appending an index to the stem: `money.go` stays and
// `money 2.go` appears beside it. The copy is never added to git, so every rule
// that reads the index calls the tree clean and `git status` says nothing to
// anyone who has not looked.
//
// Two things then go wrong, and neither is a question about what git would
// commit:
//
//   - `go build ./...` stops. A directory may hold one package clause, and a
//     duplicate of a `_test.go` file carries the `_test` variant of the name,
//     so the loader reports "found packages sharedkernel (clock.go) and
//     sharedkernel_test (kernel_values_test 2.go)" and compiles nothing. The
//     failure names a file its author never wrote and cannot find in git.
//
//   - A gate that walks the filesystem rather than the index measures the
//     debris. A duplicate of a document is a second copy of every identifier in
//     it, so a count diverges from the committed tree for no reason a reader
//     can see, and the divergence looks like a defect in the gate.
//
// So this rule does not exempt what .gitignore covers, which is the one place
// it departs from the compiled-binary and non-text rules. Ignoring the pattern
// would be the worse answer rather than the cheap one: it would quiet
// `git status` while the Go loader still refuses to build, leaving the same
// breakage with its only evidence suppressed. The offence here is the file
// being on disk, not its being committable, and neither the loader nor a
// filesystem walk reads .gitignore.

// syncDuplicate matches a stem ending in the index a sync tool appends: a space
// and a whole number of two or more.
//
// The number has to be the entire final token, so a version inside a name is
// left alone — `FAPI 2.0 + DPoP.svg` and `go 1.22.md` both end in a token with
// a dot in it and neither matches. A ` 1` suffix is not matched either: sync
// tools start at 2, and a name ending in ` 1` is far more often deliberate.
var syncDuplicate = regexp.MustCompile(`^.*\S ([2-9]|[1-9][0-9]+)$`)

// syncDuplicateExceptions names paths allowed to carry the shape while
// untracked, each with the reason a reviewer needs.
//
// It is empty. Adding an entry is a code change a reviewer sees, which is the
// right friction, and the ordinary way past this rule is not an entry here: a
// file the repository genuinely means gets committed, and being tracked is
// itself the exemption.
var syncDuplicateExceptions = map[string]bool{}

// isSyncDuplicateName reports whether a name carries a sync tool's index.
//
// A file is judged on its stem, so the index is read where a sync tool puts it
// — before the extension. A directory is judged on the whole name, because a
// directory's last dot is not an extension.
func isSyncDuplicateName(name string, isDir bool) bool {
	stem := name
	if !isDir {
		stem = strings.TrimSuffix(name, filepath.Ext(name))
	}
	return syncDuplicate.MatchString(stem)
}

// trackedByGit returns the paths in git's index, relative to root and
// slash-separated.
//
// Being tracked is what separates a deliberate name from sync debris. A file
// the repository genuinely calls `chapter 2.md` was added by someone and seen
// in review; the sync copy of `money.go` was added by nobody. Staging is enough,
// because the index is what `git ls-files` reads — an author who meant the file
// runs `git add` and the rule goes quiet.
//
// When git cannot answer — not a repository, not installed — nothing is treated
// as tracked, so the rule reports what it finds rather than silently exempting a
// tree it cannot read. That is the direction IgnoredByGit fails in too.
func trackedByGit(root string) map[string]bool {
	tracked := make(map[string]bool)
	cmd := exec.Command("git", "ls-files", "-z")
	cmd.Dir = root
	output, err := cmd.Output()
	if err != nil {
		return tracked
	}
	for _, path := range strings.Split(string(output), "\x00") {
		if path != "" {
			tracked[filepath.ToSlash(path)] = true
		}
	}
	return tracked
}

// tracksAnythingUnder reports whether git holds any path inside dir. Git tracks
// files rather than directories, so this is the closest thing to asking whether
// a directory is one the repository means.
func tracksAnythingUnder(tracked map[string]bool, dir string) bool {
	prefix := dir + "/"
	for path := range tracked {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}

// FindSyncDuplicates returns every untracked path under root whose name carries
// a sync tool's index.
//
// A matching directory is reported once and not descended into. Sync tools
// duplicate whole directories as readily as files, and the copies inside carry
// their original names — reporting each of them would bury the one fact a
// reader needs, which is that the directory should not be there.
func FindSyncDuplicates(root string) ([]string, error) {
	tracked := trackedByGit(root)
	var out []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			// An unreadable directory is not this rule's business to fail on.
			if d != nil && d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)

		if d.IsDir() {
			if path == root {
				return nil
			}
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			if !isSyncDuplicateName(d.Name(), true) || syncDuplicateExceptions[rel] {
				return nil
			}
			if tracksAnythingUnder(tracked, rel) {
				return nil
			}
			out = append(out, rel+"/")
			return filepath.SkipDir
		}

		// Only regular files. A symlink resolves to whatever it points at, and
		// a device or FIFO is not a duplicate of anything.
		if !d.Type().IsRegular() {
			return nil
		}
		if !isSyncDuplicateName(d.Name(), false) || tracked[rel] || syncDuplicateExceptions[rel] {
			return nil
		}
		out = append(out, rel)
		return nil
	})
	return out, err
}

// CheckNoSyncDuplicates refuses sync debris in the working copy.
//
// Unlike CheckNoCompiledBinaries and CheckNoNonTextFiles it does not subtract
// what git ignores, and the difference is the point rather than an oversight.
// Those rules ask whether a file would be committed. This one asks whether a
// file is on disk, because that is what breaks the build.
func CheckNoSyncDuplicates(root string) ([]string, error) {
	return FindSyncDuplicates(root)
}
