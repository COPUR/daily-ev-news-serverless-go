#!/usr/bin/env python3
"""Tests for `scripts/verify_artifacts.py`, the gate that had none (N-46).

Three behaviour changes to that script — N-40's content rule, the corrections
that followed it, and N-49's git exemption — were each proved by running the
script by hand and reading the output. `AGENTS.md` says that when a finding
repeats, add a check rather than a reminder. Written by hand three times, the
reminder is now this file.

No dependency: `unittest` and the standard library, like the script itself. The
script is loaded by path rather than imported as a package, because `scripts/`
is not one.

`ROOT` and `MANIFEST` are module globals the script reads at call time, so each
test points them at a tree of its own. The exception is the write gate, which
lives in `main()` beside validators a synthetic tree cannot satisfy, so it is
exercised against the real repository: the manifest is saved and restored
whatever happens, probes are removed, and the two tests that need the write to
*succeed* skip when the tree is already red for reasons of its own. The one
that needs it to *fail* runs regardless, because it asserts on its own probe.
"""

from __future__ import annotations

import contextlib
import importlib.util
import io
import json
import shutil
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).resolve().with_name("verify_artifacts.py")
REPOSITORY = SCRIPT.parent.parent

# The definition tools/repocheck reads too. Tests use the committed file rather
# than a fixture on purpose: a policy the script cannot load is a failure of the
# suite, not of one case, and a fixture would let the real one rot unnoticed.
REAL_POLICY = REPOSITORY / "tools/config/committed-content.json"


def load_script():
    """Load verify_artifacts.py as a module without importing `scripts` itself."""

    spec = importlib.util.spec_from_file_location("verify_artifacts_under_test", SCRIPT)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


va = load_script()

# A build output's leading bytes plus enough NUL bytes to be unmistakably not
# text. The trailing zeros matter: they are what the NUL test would catch if the
# magic test did not catch it first.
ELF = bytes([0x7F]) + b"ELF" + bytes(64)


def windows_pe() -> bytes:
    """A PE laid out the way a Go toolchain lays one out: e_lfanew at 0x80."""

    image = bytearray(0x200)
    image[0:2] = b"MZ"
    image[0x3C:0x40] = (0x80).to_bytes(4, "little")
    image[0x80:0x84] = b"PE\x00\x00"
    return bytes(image)


class TreeTestCase(unittest.TestCase):
    """Each test gets a tree of its own, with the script pointed at it."""

    def setUp(self) -> None:
        self.tree = Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.tree, True)
        saved = (va.ROOT, va.MANIFEST, va.CONTENT_POLICY)

        def restore() -> None:
            va.ROOT, va.MANIFEST, va.CONTENT_POLICY = saved

        self.addCleanup(restore)
        va.ROOT = self.tree
        va.MANIFEST = self.tree / "ARTIFACT_MANIFEST.sha256"

    def write(self, name: str, content: bytes | str) -> Path:
        path = self.tree / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(content.encode("utf-8") if isinstance(content, str) else content)
        return path

    def git(self, *arguments: str) -> subprocess.CompletedProcess:
        return subprocess.run(
            ("git", "-C", str(self.tree)) + arguments,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
        )

    def init_repository(self) -> None:
        if self.git("init", "-q").returncode != 0:
            self.skipTest("git unavailable")

    def write_manifest(self, files: list[Path]) -> None:
        """Write the manifest without the progress line landing in test output."""

        with contextlib.redirect_stdout(io.StringIO()):
            va.write_manifest(files)

    def refusals(self, *paths: Path) -> list[str]:
        errors: list[str] = []
        va.validate_committed_content(list(paths), errors)
        return errors


class ContentRefusal(TreeTestCase):
    """What the manifest must never pin, and what it is told about it."""

    def test_a_compiled_executable_is_named_as_one(self) -> None:
        path = self.write("archcheck", ELF)
        self.assertEqual(
            self.refusals(path),
            ["compiled executable, which the manifest must never pin: archcheck"],
        )

    def test_a_payload_behind_a_text_header_is_refused_as_not_text(self) -> None:
        # N-39's smuggler. The magic test is a byte-0 prefix match, so anything
        # ahead of the payload demotes it to the generic message. It is still
        # refused; it is named less precisely, which is the limit of the test.
        path = self.write("helper", b"#!/bin/sh\n" + ELF)
        self.assertEqual(
            self.refusals(path),
            ["not text, so the manifest must not pin it: helper"],
        )

    def test_one_byte_ahead_of_the_payload_is_enough_to_demote_it(self) -> None:
        for name, header in (("space", b" "), ("newline", b"\n"), ("bom", b"\xef\xbb\xbf")):
            with self.subTest(header=name):
                path = self.write(name, header + ELF)
                self.assertEqual(
                    self.refusals(path),
                    [f"not text, so the manifest must not pin it: {name}"],
                )

    def test_a_windows_executable_is_named_as_one(self) -> None:
        # PE is a signature the DOS stub points at rather than a leading prefix.
        # This used to fall through to the NUL test and be reported as "not
        # text" while `tools/repocheck` named it, which is the last of the three
        # disagreements N-47 recorded. Both now follow e_lfanew, using the same
        # offsets from the shared policy.
        path = self.write("tool.exe", windows_pe())
        self.assertEqual(
            self.refusals(path),
            ["compiled executable, which the manifest must never pin: tool.exe"],
        )

    def test_prose_beginning_mz_is_left_alone(self) -> None:
        # "MZ" is the ISO 3166 code for Mozambique. A rule that refuses ordinary
        # text is one that gets disabled, so the offset is followed and the
        # bytes there are read before anything is claimed.
        path = self.write("codes.md", "MZ is Mozambique, and MZN is its metical.\n")
        self.assertEqual(self.refusals(path), [])

    def test_bytes_that_are_not_utf8_are_refused(self) -> None:
        # No NUL byte, so this is the third branch rather than the second.
        path = self.write("latin", b"caf\xe9 au lait\n")
        self.assertEqual(
            self.refusals(path),
            ["not valid UTF-8, so the manifest must not pin it: latin"],
        )

    def test_text_is_left_alone(self) -> None:
        paths = [
            self.write("notes.md", "# Notes\n\nOrdinary prose.\n"),
            self.write("data.json", '{"ok": true}\n'),
            self.write("alphabets.txt", "Ünicode, Türkçe, 中文, العربية\n"),
            self.write("empty", b""),
        ]
        self.assertEqual(self.refusals(*paths), [])


class ContentExceptions(TreeTestCase):
    """The allowlist admits content review cannot read, never a build output."""

    def policy_excepting(self, *paths: str) -> None:
        """Point the script at a policy that allows these paths."""

        source = json.loads(REAL_POLICY.read_text(encoding="utf-8"))
        source["exceptions"] = [
            {"path": path, "reason": "the test needs one"} for path in paths
        ]
        written = self.tree / "policy.json"
        written.write_text(json.dumps(source), encoding="utf-8")
        va.CONTENT_POLICY = written

    def test_a_named_exception_is_honoured(self) -> None:
        path = self.write("docs/logo.png", b"\x89PNG\r\n\x1a\n" + bytes(32))
        self.assertEqual(
            self.refusals(path),
            ["not text, so the manifest must not pin it: docs/logo.png"],
        )
        self.policy_excepting("docs/logo.png")
        self.assertEqual(self.refusals(path), [])

    def test_an_exception_never_admits_a_compiled_executable(self) -> None:
        path = self.write("archcheck", ELF)
        self.policy_excepting("archcheck")
        self.assertEqual(
            self.refusals(path),
            ["compiled executable, which the manifest must never pin: archcheck"],
        )

    def test_the_shipped_list_is_empty(self) -> None:
        # Emptiness is the claim the shared file makes about itself. An entry
        # arriving without a reviewer noticing is what this catches.
        self.assertEqual(va.load_content_policy(REAL_POLICY).exceptions, frozenset())


class SharedPolicy(TreeTestCase):
    """N-47: one definition of acceptable content, read by both gates."""

    def test_the_shipped_policy_is_the_one_repocheck_reads(self) -> None:
        # Not a copy of it, and not a fixture standing in for it: the path this
        # script uses by default is the path the Go tool names.
        self.assertEqual(va.CONTENT_POLICY, REPOSITORY / "tools/config/committed-content.json")
        policy = va.load_content_policy(REAL_POLICY)
        self.assertTrue(policy.magic)
        for magic in policy.magic:
            # Shorter than four bytes and it starts matching prose.
            self.assertGreaterEqual(len(magic), 4, magic.hex())
        self.assertEqual(policy.dos_signature, b"MZ")
        self.assertEqual(policy.pe_signature, b"PE\x00\x00")

    def test_the_policy_drives_the_rule_rather_than_decorating_it(self) -> None:
        # A format removed from the file stops being named, with no code change.
        path = self.write("thing", ELF)
        self.assertEqual(
            self.refusals(path),
            ["compiled executable, which the manifest must never pin: thing"],
        )
        source = json.loads(REAL_POLICY.read_text(encoding="utf-8"))
        source["executableMagic"] = [
            entry for entry in source["executableMagic"] if entry["hex"] != "7f454c46"
        ]
        written = self.tree / "policy.json"
        written.write_text(json.dumps(source), encoding="utf-8")
        va.CONTENT_POLICY = written
        self.assertEqual(
            self.refusals(path),
            ["not text, so the manifest must not pin it: thing"],
        )

    def test_an_unreadable_policy_stops_the_run_rather_than_narrowing_it(self) -> None:
        # Falling back to a built-in copy is the private second definition this
        # change removes. A gate that quietly narrows itself when its rules go
        # missing is worse than one that stops.
        path = self.write("archcheck", ELF)
        bad = {
            "missing": None,
            "not json": "{",
            "no formats": json.dumps({"schemaVersion": 1, "executableMagic": []}),
            "unknown version": json.dumps(
                {"schemaVersion": 99, "executableMagic": [{"hex": "7f454c46"}]}
            ),
            "odd hex": json.dumps(
                {"schemaVersion": 1, "executableMagic": [{"hex": "7f454c4"}]}
            ),
            "magic short enough to match prose": json.dumps(
                {"schemaVersion": 1, "executableMagic": [{"hex": "7f45"}]}
            ),
            "exception without a reason": json.dumps(
                {
                    "schemaVersion": 1,
                    "executableMagic": [{"hex": "7f454c46"}],
                    "portableExecutable": {
                        "dosSignatureHex": "4d5a",
                        "lfanewOffset": 60,
                        "lfanewLength": 4,
                        "signatureHex": "50450000",
                    },
                    "exceptions": [{"path": "a.bin"}],
                }
            ),
        }
        for name, body in bad.items():
            with self.subTest(name):
                written = self.tree / "policy.json"
                if body is None:
                    written.unlink(missing_ok=True)
                else:
                    written.write_text(body, encoding="utf-8")
                va.CONTENT_POLICY = written
                found = self.refusals(path)
                self.assertEqual(len(found), 1, found)
                self.assertIn("committed-content policy", found[0])


class GitExemption(TreeTestCase):
    """N-49: what git would refuse to commit is not repository content."""

    def test_an_untracked_ignored_path_is_exempt(self) -> None:
        self.init_repository()
        self.write(".gitignore", "/archcheck\nbuild/\n")
        stray = self.write("archcheck", ELF)
        output = self.write("build/bootstrap", ELF)
        self.assertEqual(
            va.git_refuses_to_commit([stray, output]), {stray, output}
        )

    def test_a_tracked_path_is_never_exempt(self) -> None:
        # The failure mode this exemption could introduce, and it is silent:
        # `check-ignore` answers about ignore rules and not about tracking, so
        # without the `ls-files` guard a committed file matching a pattern
        # would drop out of the manifest with nothing said.
        self.init_repository()
        self.write(".gitignore", "*.log\n")
        tracked = self.write("keep.log", "committed anyway\n")
        if self.git("add", "-f", "keep.log").returncode != 0:
            self.skipTest("git unavailable")
        self.assertEqual(va.git_refuses_to_commit([tracked]), set())

    def test_an_untracked_path_git_would_commit_is_not_exempt(self) -> None:
        self.init_repository()
        self.write(".gitignore", "*.log\n")
        ordinary = self.write("docs/notes.md", "# Notes\n")
        self.assertEqual(va.git_refuses_to_commit([ordinary]), set())

    def test_outside_a_repository_nothing_is_exempt(self) -> None:
        # No `git init`. The walk is what it was before the exemption existed.
        self.write(".gitignore", "/archcheck\n")
        stray = self.write("archcheck", ELF)
        self.assertEqual(va.git_refuses_to_commit([stray]), set())

    def test_with_no_git_at_all_nothing_is_exempt(self) -> None:
        self.init_repository()
        self.write(".gitignore", "/archcheck\n")
        stray = self.write("archcheck", ELF)

        def unavailable(*_args, **_kwargs):
            raise OSError("git is not installed")

        saved = va.subprocess.run
        va.subprocess.run = unavailable
        self.addCleanup(setattr, va.subprocess, "run", saved)
        self.assertEqual(va.git_refuses_to_commit([stray]), set())

    def test_nothing_to_ask_about_asks_nothing(self) -> None:
        def refuse(*_args, **_kwargs):
            raise AssertionError("git was consulted for an empty walk")

        saved = va.subprocess.run
        va.subprocess.run = refuse
        self.addCleanup(setattr, va.subprocess, "run", saved)
        self.assertEqual(va.git_refuses_to_commit([]), set())


class WalkExemptions(TreeTestCase):
    """What `repository_files` collects, and what it refuses to collect."""

    def test_a_gitignored_build_output_is_not_walked(self) -> None:
        self.init_repository()
        self.write(".gitignore", "/archcheck\n")
        self.write("docs/notes.md", "# Notes\n")
        self.write("archcheck", ELF)
        self.assertEqual(
            [va.relative(path) for path in va.repository_files()],
            [".gitignore", "docs/notes.md"],
        )

    def test_machine_local_paths_are_not_walked(self) -> None:
        # Neither is in `.gitignore`, so git would commit both: the hand-kept
        # list is doing work the git question does not do.
        self.init_repository()
        self.write("docs/notes.md", "# Notes\n")
        self.write(".claude/worktrees/scratch/file.md", "# Scratch\n")
        self.write(".claude/settings.local.json", "{}\n")
        self.assertEqual(
            [va.relative(path) for path in va.repository_files()], ["docs/notes.md"]
        )

    def test_the_manifest_does_not_pin_itself(self) -> None:
        self.write("docs/notes.md", "# Notes\n")
        va.MANIFEST.write_text("placeholder\n", encoding="utf-8")
        self.assertEqual(
            [va.relative(path) for path in va.repository_files()], ["docs/notes.md"]
        )

    def test_a_symlink_stops_the_walk(self) -> None:
        self.write("docs/notes.md", "# Notes\n")
        try:
            (self.tree / "link.md").symlink_to(self.tree / "docs/notes.md")
        except OSError:
            self.skipTest("symlinks unavailable")
        with self.assertRaises(ValueError):
            va.repository_files()


class ManifestRoundTrip(TreeTestCase):
    """A written manifest validates, and a changed byte stops validating."""

    def test_written_then_validated(self) -> None:
        self.write("docs/notes.md", "# Notes\n")
        files = va.repository_files()
        self.write_manifest(files)
        errors: list[str] = []
        va.validate_manifest(files, errors)
        self.assertEqual(errors, [])

    def test_a_changed_file_is_caught(self) -> None:
        path = self.write("docs/notes.md", "# Notes\n")
        self.write_manifest(va.repository_files())
        path.write_text("# Notes\n\nEdited after pinning.\n", encoding="utf-8")
        errors: list[str] = []
        va.validate_manifest(va.repository_files(), errors)
        self.assertEqual(errors, ["manifest digest mismatch: docs/notes.md"])

    def test_an_unpinned_file_is_caught(self) -> None:
        self.write("docs/notes.md", "# Notes\n")
        self.write_manifest(va.repository_files())
        self.write("docs/later.md", "# Later\n")
        errors: list[str] = []
        va.validate_manifest(va.repository_files(), errors)
        self.assertEqual(errors, ["file missing from manifest: docs/later.md"])


class OrderedLists(TreeTestCase):
    """N-51: a numbered list that uses one number twice is a garbled list."""

    def complaints(self, name: str, body: str) -> list[str]:
        errors: list[str] = []
        va.validate_markdown_ordered_lists({self.tree / name: body}, errors)
        return errors

    def test_the_garbling_agents_md_carried_is_caught(self) -> None:
        # A rewritten step landed above the step it replaced, not over it.
        found = self.complaints(
            "AGENTS.md",
            "1. First.\n2. Rewritten second.\n2. Superseded second.\n3. Third.\n",
        )
        self.assertEqual(len(found), 1)
        self.assertIn("repeats item 2", found[0])
        self.assertIn("line 3 after line 2", found[0])

    def test_the_garbling_contributing_md_carried_is_caught(self) -> None:
        # The same commit duplicated a two-step block, so two numbers repeat.
        found = self.complaints(
            "CONTRIBUTING.md",
            "3. Third.\n4. Rewritten.\n5. Rewritten.\n4. Superseded.\n5. Superseded.\n6. Sixth.\n",
        )
        self.assertEqual(len(found), 2)
        self.assertTrue(any("repeats item 4" in line for line in found))
        self.assertTrue(any("repeats item 5" in line for line in found))

    def test_a_list_that_counts_once_is_left_alone(self) -> None:
        self.assertEqual(self.complaints("ok.md", "1. One.\n2. Two.\n3. Three.\n"), [])

    def test_two_lists_in_one_document_may_both_start_at_one(self) -> None:
        # Prose at column 0 after a blank line ends a list, so the next one is
        # a new list and not a repeat of the first.
        body = "1. One.\n2. Two.\n\nAnd then, separately:\n\n1. One again.\n2. Two again.\n"
        self.assertEqual(self.complaints("two.md", body), [])

    def test_a_continuation_line_does_not_end_the_list(self) -> None:
        # An indented wrap is part of the item above it, so the duplicate that
        # follows is still inside the same list.
        body = "1. One,\n   wrapped onto a second line.\n\n1. One again.\n"
        found = self.complaints("wrapped.md", body)
        self.assertEqual(len(found), 1)
        self.assertIn("repeats item 1", found[0])

    def test_nesting_is_counted_at_its_own_indent(self) -> None:
        body = "1. One.\n   1. Nested one.\n   2. Nested two.\n2. Two.\n"
        self.assertEqual(self.complaints("nested.md", body), [])

    def test_a_repeat_inside_a_nested_list_is_caught(self) -> None:
        body = "1. One.\n   1. Nested one.\n   1. Nested one again.\n2. Two.\n"
        found = self.complaints("nested-bad.md", body)
        self.assertEqual(len(found), 1)
        self.assertIn("repeats item 1", found[0])
        self.assertIn("line 3 after line 2", found[0])

    def test_a_numbered_line_in_a_code_fence_is_a_sample_not_an_instruction(self) -> None:
        body = "1. Run it:\n\n```\n1. this is output\n1. so is this\n```\n\n2. Then stop.\n"
        self.assertEqual(self.complaints("fenced.md", body), [])

    def test_an_unclosed_fence_swallows_the_rest_rather_than_complaining(self) -> None:
        # Refusing a document for a numbering defect on the strength of lines
        # that may be a code sample would be the wrong way to be wrong.
        body = "1. One.\n\n```\n1. sample\n1. sample\n"
        self.assertEqual(self.complaints("unclosed.md", body), [])

    def test_a_command_shown_between_two_steps_keeps_one_list(self) -> None:
        # The fence is indented into item 1, so the list continues across it
        # and the repeat after it is still caught.
        body = (
            "1. One:\n\n   ```\n   run me\n   ```\n\n"
            "2. Two.\n\n   ```\n   run me too\n   ```\n\n1. One again.\n"
        )
        found = self.complaints("checklist.md", body)
        self.assertEqual(len(found), 1)
        self.assertIn("repeats item 1", found[0])

    def test_a_fence_at_column_zero_ends_the_list_around_it(self) -> None:
        # Unindented, it interrupts the list, so what follows is a new one.
        body = "1. One.\n2. Two.\n\n```\nsample\n```\n\n1. One again.\n2. Two again.\n"
        self.assertEqual(self.complaints("interrupted.md", body), [])

    def test_only_markdown_is_read_this_way(self) -> None:
        body = "1. One.\n1. One again.\n"
        self.assertEqual(self.complaints("notes.txt", body), [])
        self.assertEqual(len(self.complaints("notes.md", body)), 1)


class RepeatedProseSpans(TreeTestCase):
    """N-52: a merge that keeps a fragment of each side repeats itself."""

    # `git show 65bdec3:README.md`, lines 97-111, verbatim: the paragraph the
    # consolidation garbled and nothing noticed for eighteen days. Kept exactly
    # rather than paraphrased, so this is a regression test for the real defect
    # and not for a fixture built to be caught.
    GARBLED = (
        "The CI workflow uses read-only GitHub permissions, an exact commit pin for every\n"
        "action, and no AWS credentials or deployment permissions. The proposal gate\n"
        "downloads only the exact PlantUML release recorded in `tools.lock.json`, rejects\n"
        "non-HTTPS redirects and oversized responses, and verifies SHA-256 plus the JAR\n"
        "main class and embedded version before Java loads it. Separately, its portable\n"
        "diagram gate decodes each SVG's embedded PlantUML source and requires an exact\n"
        "match with the authoritative `.puml` file, XML-parses it, and rejects active or\n"
        "external SVG content. Pull requests cannot change rendered SVGs until the\n"
        "architecture owner\n"
        "action, and no AWS credentials or deployment permissions. Its portable diagram\n"
        "gate decodes each SVG's embedded PlantUML source and requires an exact match with\n"
        "the authoritative `.puml` file, XML-parses it, and rejects active or external SVG\n"
        "content. Pull requests cannot change rendered SVGs until the architecture owner\n"
        "accepts WP-0.4's full renderer container; the resulting current views are G0\n"
        "input and G0 ratifies, rather than first authorizes, that ADR.\n"
    )

    # The same paragraph as `main` carries it today, repaired. It must pass, or
    # the check would be refusing the fix as well as the defect.
    REPAIRED = (
        "The CI workflow uses read-only GitHub permissions, an exact commit pin for every\n"
        "action, and no AWS credentials or deployment permissions. The proposal gate\n"
        "downloads only the exact PlantUML release recorded in `tools.lock.json`, rejects\n"
        "non-HTTPS redirects and oversized responses, and verifies SHA-256 plus the JAR\n"
        "main class and embedded version before Java loads it. Separately, its portable\n"
        "diagram gate decodes each SVG's embedded PlantUML source and requires an exact\n"
        "match with the authoritative `.puml` file, XML-parses it, and rejects active or\n"
        "external SVG content. Pull requests cannot change rendered SVGs until the\n"
        "architecture owner accepts WP-0.4's full renderer container; the resulting\n"
        "current views are G0 input and G0 ratifies, rather than first authorizes, that\n"
        "ADR.\n"
    )

    def complaints(self, name: str, body: str) -> list[str]:
        errors: list[str] = []
        va.validate_markdown_prose_repeats({self.tree / name: body}, errors)
        return errors

    def test_the_garbling_the_consolidation_left_is_caught(self) -> None:
        found = self.complaints("README.md", self.GARBLED)
        self.assertEqual(len(found), 1, found)
        self.assertIn("README.md", found[0])
        self.assertIn("repeats", found[0])

    def test_re_wrapping_does_not_hide_it(self) -> None:
        # The same paragraph on one line must be caught identically: the check
        # normalises whitespace, so how a merge re-flowed the text is irrelevant.
        found = self.complaints("README.md", " ".join(self.GARBLED.split()) + "\n")
        self.assertEqual(len(found), 1, found)

    def test_the_repaired_paragraph_passes(self) -> None:
        self.assertEqual(self.complaints("README.md", self.REPAIRED), [])

    def test_ordinary_prose_is_left_alone(self) -> None:
        body = (
            "The package is an architecture baseline. Nothing in it is deployed,\n"
            "and nothing in it authorizes deployment. Gate G0 decides that, and\n"
            "the record lives in docs/gates/G0.md rather than in this paragraph.\n"
        )
        self.assertEqual(self.complaints("README.md", body), [])

    def test_a_repeated_sentence_is_a_refrain_rather_than_a_defect(self) -> None:
        # Two provenance entries closing with the same standing assurance is the
        # legitimate case the threshold was set above, not a garbling.
        sentence = (
            "The frozen current-platform snapshots are unchanged by this entry "
            "and remain byte-identical to the versions recorded at intake."
        )
        self.assertLess(len(sentence), 200, "the fixture must sit below the threshold")
        self.assertEqual(self.complaints("notes.md", f"{sentence} {sentence}\n"), [])

    def test_a_table_row_that_repeats_its_long_first_cell_is_not_prose(self) -> None:
        # Four of these exist in the package and every one is legitimate.
        cell = "A" * 260
        body = f"| # | Item |\n| --- | --- |\n| {cell} | one |\n| {cell} | two |\n"
        self.assertEqual(self.complaints("BILL_OF_MATERIALS.md", body), [])

    def test_two_list_items_citing_the_same_source_are_not_prose(self) -> None:
        citation = "B" * 260
        body = f"- {citation} first\n- {citation} second\n"
        self.assertEqual(self.complaints("API_CATALOGUE.md", body), [])

    def test_a_fenced_block_is_not_prose(self) -> None:
        sample = "C" * 260
        body = f"Run it twice:\n\n```\n{sample}\n{sample}\n```\n"
        self.assertEqual(self.complaints("README.md", body), [])

    def test_headings_and_quotes_are_not_prose(self) -> None:
        span = "D" * 260
        self.assertEqual(self.complaints("a.md", f"## {span}\n\n## {span}\n"), [])
        self.assertEqual(self.complaints("b.md", f"> {span}\n> {span}\n"), [])

    def test_the_boundary_is_the_number_that_was_written_down(self) -> None:
        # 200 characters, declared before this check existed. A repeat one byte
        # short passes and one byte over is refused, so the entry's number and
        # the code's number are the same number.
        under = "E" * 199
        self.assertEqual(self.complaints("a.md", f"{under}x{under}\n"), [])
        over = "F" * 200
        self.assertEqual(len(self.complaints("b.md", f"{over}x{over}\n")), 1)

    def test_a_span_split_across_two_paragraphs_is_out_of_scope(self) -> None:
        # Stated in the threshold entry rather than discovered later: the check
        # compares a paragraph against itself.
        span = "G" * 260
        self.assertEqual(self.complaints("a.md", f"{span}\n\n{span}\n"), [])

    def test_only_markdown_is_read_this_way(self) -> None:
        span = "H" * 260
        self.assertEqual(self.complaints("notes.txt", f"{span} {span}\n"), [])
        self.assertEqual(len(self.complaints("notes.md", f"{span} {span}\n")), 1)


class WriteGate(unittest.TestCase):
    """`--write-manifest` writes only when there are no errors.

    This is the whole mechanism of N-40: raising an error is what stops the pin.
    It lives in `main()` next to validators a synthetic tree cannot satisfy, so
    it is exercised against the real repository. The test refuses to run on a
    dirty tree, and restores the manifest whatever happens.
    """

    def setUp(self) -> None:
        # The manifest is restored whatever happens, before anything is planted.
        self.manifest = REPOSITORY / "ARTIFACT_MANIFEST.sha256"
        self.saved = self.manifest.read_bytes()
        self.addCleanup(self.manifest.write_bytes, self.saved)
        self.probe = REPOSITORY / "docs" / "zz_write_gate_probe"
        self.addCleanup(self.probe.unlink, True)

    def run_script(self, *arguments: str) -> subprocess.CompletedProcess:
        return subprocess.run(
            (sys.executable, str(SCRIPT)) + arguments,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
        )

    def require_green_baseline(self) -> None:
        """Skip when the tree already fails for reasons of its own.

        A test that needs the write to succeed cannot distinguish its own
        failure from a tree that was already red — mid-edit, before the manifest
        is regenerated. A test that needs the write to *fail* needs no such
        guard, and gets none: it asserts on the probe's own error.
        """

        if self.run_script().returncode != 0:
            self.skipTest("the repository does not currently verify; nothing to add here")

    def test_an_error_leaves_the_manifest_untouched(self) -> None:
        self.probe.write_bytes(ELF)
        result = self.run_script("--write-manifest")
        self.assertEqual(result.returncode, 1)
        self.assertIn(
            b"compiled executable, which the manifest must never pin: docs/zz_write_gate_probe",
            result.stderr,
        )
        self.assertEqual(self.manifest.read_bytes(), self.saved)

    def test_a_clean_tree_writes_and_then_validates(self) -> None:
        self.require_green_baseline()
        self.assertEqual(self.run_script("--write-manifest").returncode, 0)
        self.assertEqual(self.manifest.read_bytes(), self.saved)
        self.assertEqual(self.run_script().returncode, 0)

    def test_a_gitignored_build_output_does_not_block_the_write(self) -> None:
        # N-49 end to end: the step the change process mandates still works
        # with a stray build output in the tree.
        self.require_green_baseline()
        stray = REPOSITORY / "archcheck"
        if stray.exists():
            self.skipTest("a real archcheck build is present")
        self.addCleanup(stray.unlink, True)
        stray.write_bytes(ELF)
        self.assertEqual(self.run_script("--write-manifest").returncode, 0)
        self.assertEqual(self.manifest.read_bytes(), self.saved)



ROSTER_HEADER = """# The agent harness

## 2. Roster

| Agent | Lane | Tier | Effort | Writes | Why this tier |
| --- | --- | --- | --- | --- | --- |
"""


class AgentRoster(TreeTestCase):
    """Every project agent names the tier and effort its roster row names."""

    def harness(self, *rows: tuple[str, str, str]) -> None:
        body = "".join(f"| `{name}` | Lane | `{tier}` | `{effort}` | No | Reason |\n" for name, tier, effort in rows)
        self.write(va.AGENT_HARNESS, ROSTER_HEADER + body + "\n## 3. Routing\n\n| `ev-ghost` | in another section | `opus` | `max` |\n")

    def agent(self, name: str, *lines: str) -> None:
        frontmatter = "\n".join(("---", f"name: {name}", "description: A test agent.", "tools: Read") + lines + ("---",))
        self.write(f"{va.AGENT_DIR}/{name}.md", frontmatter + "\n\n# Body\n")

    def errors(self) -> list[str]:
        decoded = {path: path.read_text(encoding="utf-8") for path in self.tree.rglob("*.md")}
        errors: list[str] = []
        va.validate_agent_roster(decoded, errors)
        return errors

    def test_an_agent_that_agrees_with_its_row_passes(self) -> None:
        self.harness(("ev-a", "sonnet", "medium"), ("ev-b", "haiku", "low"))
        self.agent("ev-a", "model: sonnet", "effort: medium")
        self.agent("ev-b", "model: haiku", "effort: low")
        self.assertEqual(self.errors(), [])

    def test_inherit_is_refused(self) -> None:
        self.harness(("ev-a", "sonnet", "medium"))
        self.agent("ev-a", "model: inherit", "effort: medium")
        self.assertTrue(any("not 'inherit'" in e for e in self.errors()), self.errors())

    def test_a_versioned_model_identifier_is_refused(self) -> None:
        self.harness(("ev-a", "sonnet", "medium"))
        self.agent("ev-a", "model: claude-example-9-9", "effort: medium")
        self.assertTrue(any("versioned model identifiers are refused" in e for e in self.errors()), self.errors())

    def test_a_tier_that_drifts_from_the_roster_is_refused(self) -> None:
        self.harness(("ev-a", "sonnet", "medium"))
        self.agent("ev-a", "model: opus", "effort: medium")
        self.assertIn("agent model opus differs from the roster's sonnet: .claude/agents/ev-a.md", self.errors())

    def test_an_effort_that_drifts_from_the_roster_is_refused(self) -> None:
        self.harness(("ev-a", "sonnet", "medium"))
        self.agent("ev-a", "model: sonnet", "effort: max")
        self.assertIn("agent effort max differs from the roster's medium: .claude/agents/ev-a.md", self.errors())

    def test_a_missing_tier_or_effort_is_refused(self) -> None:
        self.harness(("ev-a", "sonnet", "medium"))
        self.agent("ev-a")
        errors = self.errors()
        self.assertIn("agent declares no model tier: .claude/agents/ev-a.md", errors)
        self.assertIn("agent declares no effort: .claude/agents/ev-a.md", errors)

    def test_an_agent_without_a_row_is_refused(self) -> None:
        self.harness(("ev-a", "sonnet", "medium"))
        self.agent("ev-a", "model: sonnet", "effort: medium")
        self.agent("ev-new", "model: haiku", "effort: low")
        self.assertIn(f"agent has no row in the {va.AGENT_HARNESS} roster: .claude/agents/ev-new.md", self.errors())

    def test_a_row_without_an_agent_is_refused(self) -> None:
        self.harness(("ev-a", "sonnet", "medium"), ("ev-gone", "opus", "high"))
        self.agent("ev-a", "model: sonnet", "effort: medium")
        self.assertIn(f"{va.AGENT_HARNESS} roster lists ev-gone, which has no file in {va.AGENT_DIR}/", self.errors())

    def test_rows_outside_the_roster_section_are_not_the_roster(self) -> None:
        # ev-ghost appears in section 3 only; it must neither satisfy nor demand a file.
        self.harness(("ev-a", "sonnet", "medium"))
        self.agent("ev-a", "model: sonnet", "effort: medium")
        self.agent("ev-ghost", "model: opus", "effort: max")
        self.assertIn(f"agent has no row in the {va.AGENT_HARNESS} roster: .claude/agents/ev-ghost.md", self.errors())

    def test_a_missing_harness_document_is_refused(self) -> None:
        self.agent("ev-a", "model: sonnet", "effort: medium")
        self.assertEqual(
            self.errors(), [f"{va.AGENT_HARNESS} is missing, so no project agent's model tier has an authority"]
        )

    def test_the_shipped_agents_agree_with_the_shipped_roster(self) -> None:
        va.ROOT = REPOSITORY
        decoded = {path: path.read_text(encoding="utf-8") for path in (REPOSITORY / va.AGENT_DIR).glob("*.md")}
        decoded[REPOSITORY / va.AGENT_HARNESS] = (REPOSITORY / va.AGENT_HARNESS).read_text(encoding="utf-8")
        errors: list[str] = []
        va.validate_agent_roster(decoded, errors)
        self.assertEqual(errors, [])
        self.assertGreaterEqual(len(decoded) - 1, 11)

if __name__ == "__main__":
    unittest.main(verbosity=2)
