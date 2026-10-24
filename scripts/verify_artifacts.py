#!/usr/bin/env python3
"""Verify the standalone architecture artifact repository without dependencies."""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import subprocess
import sys
import xml.etree.ElementTree as ElementTree
import zlib
from pathlib import Path
from typing import NamedTuple
from urllib.parse import unquote


ROOT = Path(__file__).resolve().parents[1]
MANIFEST = ROOT / "ARTIFACT_MANIFEST.sha256"
PROPOSAL_DIR = (
    ROOT / "docs/aws-serverless/diagrams/proposals/pool-use-cases"
)
CANONICAL_REPOSITORY = "COPUR/daily-ev-news-serverless-go"
CANONICAL_SLUG = "daily-ev-news-serverless-go"
OBSOLETE_SLUGS = ("daily-ev-news-" "aws-serverless",)
FROZEN_SNAPSHOT_SHA256 = {
    "docs/current-platform/API_CATALOGUE.md": (
        "d633ade1303e93c4c8a9c20c3ee5915db6efb6901289fdbcd81842c60d7246f3"
    ),
    "docs/current-platform/CURRENT_DOMAIN_DATA_OWNERSHIP.md": (
        "7bd2c890fc43085bf52f92bf018f58c385ef52e8f6b8aab839531fc1e15a900f"
    ),
}

REQUIRED_FILES = (
    "README.md",
    "AGENTS.md",
    "CONTRIBUTING.md",
    "SECURITY.md",
    "tools.lock.json",
    ".github/CODEOWNERS",
    ".github/workflows/artifact-integrity.yml",
    "docs/GO_AWS_SERVERLESS_REPOSITORY_PLAN.md",
    "docs/NAMING_AND_GUARDRAILS.md",
    "docs/SOURCE_PROVENANCE.md",
    "docs/current-platform/API_CATALOGUE.md",
    "docs/current-platform/CURRENT_DOMAIN_DATA_OWNERSHIP.md",
    "docs/aws-serverless/README.md",
    "docs/aws-serverless/POOL_MULTI_TENANT_ARCHITECTURE.md",
    "docs/aws-serverless/SOLUTION_ARCHITECTURE.md",
    "docs/aws-serverless/BILL_OF_MATERIALS.md",
    "docs/aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md",
    "docs/aws-serverless/CI_CD_ARCHITECTURE.md",
    "docs/aws-serverless/SECURITY_RELIABILITY_OPERATIONS.md",
    "docs/aws-serverless/IMPLEMENTATION_PROJECT_PLAN.md",
    "docs/aws-serverless/REQUIREMENTS_TRACEABILITY.md",
    "docs/aws-serverless/ARCHITECTURE_PRINCIPLES.md",
    "docs/aws-serverless/NON_FUNCTIONAL_REQUIREMENTS.md",
    "docs/aws-serverless/DEVELOPMENT_PLAN.md",
    "docs/aws-serverless/IMPLEMENTATION_ROADMAP.md",
    "docs/aws-serverless/MEDIA_AND_DOCUMENT_STORAGE_ARCHITECTURE.md",
    "docs/aws-serverless/PACKAGE_REVIEW_LOG.md",
    "docs/aws-serverless/diagrams/README.md",
    "docs/adr/README.md",
    "docs/adr/template.md",
    "docs/gates/README.md",
    "docs/gates/G0.md",
    "docs/aws-serverless/diagrams/proposals/pool-use-cases/README.md",
    "scripts/download_pinned_plantuml.py",
    "scripts/verify_rendered_diagrams.sh",
    "scripts/verify_proposed_plantuml.sh",
    "scripts/verify_svg_change_policy.py",
)

TEXT_NAMES = {".editorconfig", ".gitignore", "CODEOWNERS", "Makefile", ".tool-versions"}
TEXT_SUFFIXES = {".md", ".puml", ".py", ".sh", ".svg", ".json", ".yml", ".yaml", ".go", ".mod", ".sum", ".txt"}
LINK_RE = re.compile(r"!?\[[^\]]*\]\(([^)]+)\)")
ORDERED_ITEM_RE = re.compile(r"^(\s*)(\d+)\.\s")
FENCE_RE = re.compile(r"^\s*(```|~~~)")
USES_RE = re.compile(r"^\s*uses:\s*[^\s@]+@([^\s#]+)", re.MULTILINE)
PLANTUML_NAME_RE = re.compile(r"(?m)^@startuml\s+([A-Za-z][A-Za-z0-9_-]*)\s*$")
PLANTUML_SOURCE_MARKER_RE = re.compile(r"<\?plantuml-src ([A-Za-z0-9_-]+)\?>")
PLANTUML_VERSION_MARKER_RE = re.compile(r"<\?plantuml ([^?]+)\?>")
PROPOSAL_FILE_RE = re.compile(
    r"^(uc-(?:ten|pool)-\d{3})-([a-z0-9]+(?:-[a-z0-9]+)*)-"
    r"(sequence|domain)\.puml$"
)
POOL_USE_CASE_SPECS = (
    ("UC-TEN-001", "tenant-provisioning"),
    ("UC-TEN-002", "holding-registration"),
    ("UC-TEN-003", "policy-change"),
    ("UC-TEN-004", "usage-accounting"),
    ("UC-TEN-005", "lifecycle"),
    ("UC-TEN-006", "placement-change"),
    ("UC-TEN-007", "tenant-export"),
    ("UC-TEN-008", "tenant-offboarding"),
    ("UC-TEN-009", "recovery-restore"),
    ("UC-POOL-001", "session-tenant-selection"),
    ("UC-POOL-002", "tenant-request-admission"),
    ("UC-POOL-003", "platform-fact-fanout"),
    ("UC-POOL-004", "object-validation"),
    ("UC-POOL-005", "receipt-gated-publication"),
)
POOL_USE_CASE_IDS = tuple(use_case_id for use_case_id, _ in POOL_USE_CASE_SPECS)
PLANTUML_EXTERNAL_RESOURCE_RE = re.compile(
    r"(?i)(?:\[\[|<img\s*:|\b[a-z][a-z0-9+.-]*://|"
    r"\b(?:data|file|ftp|jar|mailto|s3):)"
)
UNSAFE_SVG_ELEMENTS = {
    "a",
    "animate",
    "animatemotion",
    "animatetransform",
    "audio",
    "discard",
    "embed",
    "foreignobject",
    "iframe",
    "link",
    "mpath",
    "object",
    "script",
    "set",
    "style",
    "video",
}
UNSAFE_STYLE_RE = re.compile(r"(?i)(?:url\s*\(|@import|expression\s*\(|javascript:|data:)")

ADR_DIR = ROOT / "docs/adr"
ADR_FILE_RE = re.compile(r"^ADR-(\d{4})-[a-z0-9]+(?:-[a-z0-9]+)*\.md$")
ADR_TITLE_RE = re.compile(r"^# ADR-(\d{4}): \S")
ADR_STATUS_RE = re.compile(
    r"(?m)^Status: (Proposed|Accepted|Superseded by ADR-(\d{4})|Rejected)\s*$"
)
ADR_DATE_RE = re.compile(r"(?m)^Date: \d{4}-\d{2}-\d{2}\s*$")
ADR_REQUIRED_HEADINGS = (
    "## Context",
    "## Decision",
    "## Consequences",
    "### Alternatives considered",
    "### Enforcement",
    "### Ratified at",
    "## Related backlog items",
)
# The agent harness: every project agent names the model tier and effort its
# row in the roster names (docs/AGENT_HARNESS.md section 2). Paths are joined to
# ROOT at call time, so a test can point the check at a tree of its own.
AGENT_DIR = ".claude/agents"
AGENT_HARNESS = "docs/AGENT_HARNESS.md"
AGENT_TIERS = frozenset({"haiku", "sonnet", "opus"})
AGENT_EFFORTS = frozenset({"low", "medium", "high", "xhigh", "max"})
AGENT_FRONTMATTER_RE = re.compile(r"\A---\n(.*?)\n---\n", re.S)
AGENT_ROSTER_SECTION_RE = re.compile(r"(?ms)^## 2\. Roster\s*$(.*?)(?=^## |\Z)")
AGENT_ROSTER_ROW_RE = re.compile(r"(?m)^\| `([a-z0-9-]+)` \| [^|\n]+ \| `([^`]*)` \| `([^`]*)` \|")
G0_RECORD = ROOT / "docs/gates/G0.md"
GATE_STATUS_RE = re.compile(r"(?m)^Status: (Not held|Held — failed|Approved)\s*$")

G0_EXCEPTION_RE = re.compile(r"(?m)^Implementation exception: (None|Granted)\s*$")
G0_EXCEPTION_FIELDS = ("Granted by:", "Granted on:", "Scope:", "Excluded:", "Confirmed by:")

# Pre-G0 boundary, code tier: lifted only by the owner's recorded
# implementation exception in docs/gates/G0.md (ADR-0021).
PRE_G0_CODE_SUFFIXES = {".go"}
PRE_G0_CODE_NAMES = {"go.mod", "go.sum", "go.work", "go.work.sum", "makefile", "dockerfile", ".tool-versions"}
PRE_G0_CODE_TOP_DIRS = {"cmd", "internal", "pkg", "contracts", "migrations", "requirements", "test", "tools", "build", "dist"}

# Pre-G0 boundary, cloud tier: nothing below may exist until G0 is Approved.
PRE_G0_FORBIDDEN_SUFFIXES = {
    ".tf",
    ".tfvars",
    ".apk",
    ".xapk",
    ".pem",
    ".key",
    ".p12",
    ".pfx",
    ".jks",
    ".crt",
    ".cer",
}
PRE_G0_FORBIDDEN_NAMES = {
    "template.yaml",
    "template.yml",
    "samconfig.toml",
    "bootstrap",
    ".env",
}
PRE_G0_FORBIDDEN_TOP_DIRS = {"infra"}
PRE_G0_FORBIDDEN_WORKFLOW_RE = re.compile(
    r"(?i)(?:aws-actions/|configure-aws-credentials|\bsam\s+deploy\b|"
    r"cloudformation\s+deploy|\bcdk\s+deploy\b|\bterraform\s+apply\b|"
    r"\baws_access_key_id\b|\baws_secret_access_key\b)"
)

SECRET_PATTERNS = (
    ("private key", re.compile(r"-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----")),
    ("certificate material", re.compile(r"-----BEGIN " r"CERTIFICATE-----")),
    ("AWS access key ID", re.compile(r"\b(?:AKIA|ASIA)[A-Z0-9]{16}\b")),
    ("GitHub token", re.compile(r"\bgh[pousr]_[A-Za-z0-9]{30,}\b")),
    ("OpenAI API key", re.compile(r"\bsk-(?:proj-)?[A-Za-z0-9_-]{24,}\b")),
    ("Slack token", re.compile(r"\bxox[baprs]-[A-Za-z0-9-]{20,}\b")),
)


# Paths that exist in a working copy but never in a clean checkout: per-machine
# settings and nested git worktrees. The walk is over the filesystem rather
# than over git, so a file like this would otherwise be pinned in the manifest
# and then fail verification in CI, which cannot have it.
#
# Asking git what it would refuse to commit (below) does not subsume this list:
# neither `.claude/worktrees/` nor `settings.local.json` is in `.gitignore`, so
# git would happily commit both. The two exemptions answer different questions
# and the list stays. It is also the floor when git cannot answer at all.
MACHINE_LOCAL_DIRS = ((".claude", "worktrees"),)
MACHINE_LOCAL_NAMES = ("settings.local.json",)


def is_machine_local(parts: tuple[str, ...]) -> bool:
    """Report whether a repository-relative path is a per-machine artifact."""

    for prefix in MACHINE_LOCAL_DIRS:
        if parts[: len(prefix)] == prefix:
            return True
    return parts[0] == ".claude" and parts[-1] in MACHINE_LOCAL_NAMES


def relative(path: Path) -> str:
    return path.relative_to(ROOT).as_posix()


def git_refuses_to_commit(paths: list[Path]) -> set[Path]:
    """Return the subset of paths git would refuse to commit.

    This is the question `tools/repocheck` asks, and it is asked here for the
    same reason: building is not the offence, putting the result somewhere it
    would be committed is. A developer who runs `go build ./tools/archcheck`
    leaves an executable at a path `.gitignore` names explicitly, and until
    this existed that file failed verification and blocked `--write-manifest` —
    the step this repository mandates after every artifact change — until it
    was deleted. It was also, before the content rule, silently *pinned*.

    A tracked file is never exempt, whatever `.gitignore` says, because
    `check-ignore` consults the index unless told not to: a path already in it
    is reported as not ignored. `--no-index` is the flag that would turn that
    off, and it is deliberately not passed. This matters more than it looks —
    without it a committed file that happened to match a pattern would drop out
    of the manifest with nothing said, the exact defect the manifest exists to
    prevent. An earlier draft filtered `ls-files` out by hand first; that was a
    second implementation of a guarantee git already gives, and no test could
    tell whether it or git was doing the work, so it is gone. Asking git rather
    than reproducing its rules is the same argument `tools/repocheck` makes.

    When git cannot answer — not installed, not a repository, an error — the
    answer is that nothing is exempt, and the walk is what it was before. This
    check still runs with no git at all; git widens the exemption rather than
    the check depending on git.
    """

    if not paths:
        return set()

    def ask(arguments: tuple[str, ...], stdin: bytes | None = None) -> bytes | None:
        try:
            result = subprocess.run(
                ("git", "-C", str(ROOT)) + arguments,
                input=stdin,
                stdout=subprocess.PIPE,
                stderr=subprocess.DEVNULL,
            )
        except OSError:
            return None
        # `check-ignore` exits 1 when nothing matched, which is an answer.
        # Anything else is git failing, and a non-answer is not an exemption.
        if result.returncode not in (0, 1):
            return None
        return result.stdout

    matched = ask(
        ("check-ignore", "-z", "--stdin"),
        "\0".join(relative(path) for path in paths).encode("utf-8", "surrogateescape"),
    )
    if matched is None:
        return set()
    ignored = {name for name in matched.decode("utf-8", "surrogateescape").split("\0") if name}
    return {path for path in paths if relative(path) in ignored}


def repository_files() -> list[Path]:
    files: list[Path] = []
    for path in ROOT.rglob("*"):
        parts = path.relative_to(ROOT).parts
        if ".git" in parts or "__pycache__" in parts or parts[0] == "build":
            continue
        if is_machine_local(parts):
            continue
        if path.suffix.lower() in {".pyc", ".pyo"}:
            continue
        if path.is_symlink():
            raise ValueError(f"symlinks are not allowed: {relative(path)}")
        if path.is_file() and path != MANIFEST:
            files.append(path)
    exempt = git_refuses_to_commit(files)
    return sorted((path for path in files if path not in exempt), key=relative)


def text_files(files: list[Path]) -> list[Path]:
    return [
        path
        for path in files
        if path.name in TEXT_NAMES or path.suffix.lower() in TEXT_SUFFIXES
    ]


def sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for block in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def write_manifest(files: list[Path]) -> None:
    lines = [f"{sha256(path)}  {relative(path)}" for path in files]
    MANIFEST.write_text("\n".join(lines) + "\n", encoding="utf-8")
    print(f"wrote {MANIFEST.name} with {len(lines)} entries")


def validate_manifest(files: list[Path], errors: list[str]) -> None:
    if not MANIFEST.is_file():
        errors.append(f"missing {MANIFEST.name}; run with --write-manifest")
        return

    expected: dict[str, str] = {}
    for line_number, line in enumerate(
        MANIFEST.read_text(encoding="utf-8").splitlines(), start=1
    ):
        if not line:
            continue
        parts = line.split("  ", 1)
        if len(parts) != 2 or not re.fullmatch(r"[0-9a-f]{64}", parts[0]):
            errors.append(f"invalid manifest line {line_number}")
            continue
        digest, name = parts
        if name in expected:
            errors.append(f"duplicate manifest entry: {name}")
            continue
        if name.startswith("/") or ".." in Path(name).parts:
            errors.append(f"unsafe manifest path: {name}")
            continue
        expected[name] = digest

    actual = {relative(path): path for path in files}
    for name in sorted(set(expected) - set(actual)):
        errors.append(f"manifest references missing file: {name}")
    for name in sorted(set(actual) - set(expected)):
        errors.append(f"file missing from manifest: {name}")
    for name in sorted(set(actual) & set(expected)):
        digest = sha256(actual[name])
        if digest != expected[name]:
            errors.append(f"manifest digest mismatch: {name}")


# What this repository will accept as committed content is defined in
# `tools/config/committed-content.json`, which `tools/repocheck` reads as well.
#
# It lives there rather than here because that tool applies the same byte test
# in Go and the two cannot call each other: the artifact-integrity workflow
# installs no Go toolchain — its steps are `actions/checkout`, `python3` and
# `sh`, with no `setup-go` — so this gate cannot shell out to `repocheck`, and
# `repocheck` must run with no Python assumption. N-47 named the two ways out of
# that, one calling the other or a third artefact both read, and this is the
# third artefact. Neither holds these bytes privately any more, so the two
# cannot disagree about what a compiled executable is, which formats count, or
# what the exception list allows.
#
# One difference remains and is deliberate rather than drift: this walk also
# skips `.claude/worktrees/` and `settings.local.json`, which `repocheck` scans.
# The two answer different questions — what the integrity manifest may pin, and
# what the working tree may hold — and a per-machine file is legitimately
# outside the first and inside the second.
CONTENT_POLICY = ROOT / "tools/config/committed-content.json"


class ContentPolicy(NamedTuple):
    """The bytes both gates refuse, and the paths both gates excuse."""

    magic: tuple[bytes, ...]
    dos_signature: bytes
    lfanew_offset: int
    lfanew_length: int
    pe_signature: bytes
    exceptions: frozenset[str]


def load_content_policy(path: Path) -> ContentPolicy:
    """Read the shared definition, or raise.

    Every failure raises rather than falling back. The built-in copy a fallback
    would use is exactly the private second definition this file exists to
    remove, and a gate that quietly narrows itself when its rules go missing is
    worse than one that stops.
    """

    try:
        source = json.loads(path.read_text(encoding="utf-8"))
    except OSError as exc:
        raise ValueError(f"cannot read {path.name}: {exc}") from exc
    except json.JSONDecodeError as exc:
        raise ValueError(f"cannot parse {path.name}: {exc}") from exc
    if source.get("schemaVersion") != 1:
        raise ValueError(f"{path.name}: schemaVersion {source.get('schemaVersion')!r} is not one this script reads")

    def decode(value: object, field: str) -> bytes:
        if not isinstance(value, str):
            raise ValueError(f"{path.name}: {field} is not a hex string")
        try:
            return bytes.fromhex(value)
        except ValueError as exc:
            raise ValueError(f"{path.name}: {field} is not hex: {exc}") from exc

    magic: list[bytes] = []
    for entry in source.get("executableMagic", ()):
        decoded = decode(entry.get("hex"), f"executableMagic {entry.get('hex')!r}")
        # Shorter than four bytes and it starts matching prose, which is how a
        # rule becomes one reviewers learn to skip.
        if len(decoded) < 4:
            raise ValueError(f"{path.name}: executableMagic {entry.get('hex')!r} is shorter than four bytes")
        magic.append(decoded)
    if not magic:
        raise ValueError(f"{path.name}: executableMagic is empty, which would refuse nothing")

    pe = source.get("portableExecutable") or {}
    dos = decode(pe.get("dosSignatureHex"), "portableExecutable.dosSignatureHex")
    signature = decode(pe.get("signatureHex"), "portableExecutable.signatureHex")
    offset, length = pe.get("lfanewOffset"), pe.get("lfanewLength")
    if not dos or not signature:
        raise ValueError(f"{path.name}: the PE signatures must not be empty")
    # Four bytes is what a little-endian uint32 e_lfanew occupies, and reading
    # any other width would mean a different field.
    if not isinstance(offset, int) or not isinstance(length, int) or offset < len(dos) or length != 4:
        raise ValueError(f"{path.name}: portableExecutable offset {offset!r}/length {length!r} cannot describe e_lfanew")

    exceptions: set[str] = set()
    for entry in source.get("exceptions", ()):
        # A path with no reason is an allowlist entry nobody has to justify,
        # which is the failure mode an allowlist has.
        if not entry.get("path") or not entry.get("reason"):
            raise ValueError(f"{path.name}: every exception needs a path and a reason")
        exceptions.add(entry["path"])

    return ContentPolicy(
        magic=tuple(magic),
        dos_signature=dos,
        lfanew_offset=offset,
        lfanew_length=length,
        pe_signature=signature,
        exceptions=frozenset(exceptions),
    )


def looks_executable(content: bytes, policy: ContentPolicy) -> bool:
    """Report whether these bytes are a format a Go build can produce.

    A Windows PE is confirmed by following the DOS header's e_lfanew to the
    signature it names, never by the leading bytes alone: "MZ" is the ISO 3166
    code for Mozambique and the opening of one base64 blob in 4096, and a rule
    that refuses ordinary text is one that gets disabled. `tools/repocheck` has
    followed the offset since N-48 and this did not, which is why a PE was
    reported here as merely "not text"; both now read the same offsets from the
    shared policy.
    """

    if content.startswith(policy.magic):
        return True
    end = policy.lfanew_offset + policy.lfanew_length
    if len(content) < end or not content.startswith(policy.dos_signature):
        return False
    offset = int.from_bytes(content[policy.lfanew_offset:end], "little")
    return content[offset:offset + len(policy.pe_signature)] == policy.pe_signature


def validate_committed_content(files: list[Path], errors: list[str]) -> None:
    """Refuse to manifest anything that is not text.

    This runs before the manifest is written, which is the whole point. The
    compiled binaries of C-07 were not merely missed by this script. At
    `08516fd` all three then at the repository root — 11.4 MB of macOS arm64 —
    carried a manifest line matching the bytes committed, and this script
    reported "artifact verification passed: 169 files": the integrity check was
    asserting they belonged. A manifest that guarantees the presence of
    something nobody can read is worse than one that ignores it. By `617b7b7` a
    fourth binary had arrived and `archcheck` had been rebuilt for another
    architecture without re-pinning, so the check rejected those two and failed;
    that is the tree C-07 describes.

    `repocheck` applies the same byte test in Go, and the two cannot call each
    other, so what they test is loaded from one file both read rather than
    written twice (N-47). See `CONTENT_POLICY` above for why that file exists
    and for the one difference between the two gates that is deliberate. The
    byte test itself is repocheck's: a NUL byte, which no text format here
    contains and every executable format does, and valid UTF-8.
    """
    try:
        policy = load_content_policy(CONTENT_POLICY)
    except ValueError as exc:
        errors.append(f"committed-content policy: {exc}")
        return
    for path in files:
        try:
            content = path.read_bytes()
        except OSError as exc:
            errors.append(f"unreadable file: {relative(path)}: {exc}")
            continue
        if looks_executable(content, policy):
            errors.append(
                f"compiled executable, which the manifest must never pin: {relative(path)}"
            )
            continue
        if relative(path) in policy.exceptions:
            continue
        if b"\x00" in content:
            errors.append(f"not text, so the manifest must not pin it: {relative(path)}")
            continue
        try:
            content.decode("utf-8")
        except UnicodeDecodeError:
            errors.append(f"not valid UTF-8, so the manifest must not pin it: {relative(path)}")


def validate_required_files(errors: list[str]) -> None:
    for name in REQUIRED_FILES:
        if not (ROOT / name).is_file():
            errors.append(f"required file missing: {name}")


def validate_source_provenance(decoded: dict[Path, str], errors: list[str]) -> None:
    package_root = ROOT / "docs/aws-serverless"
    top_level_docs = sorted(package_root.glob("*.md"))
    catalogue = package_root / "diagrams/README.md"
    sources = sorted((package_root / "diagrams").glob("*.puml"))
    renders = sorted((package_root / "diagrams/rendered").glob("*.svg"))
    package_files = [path for path in package_root.rglob("*") if path.is_file()]
    proposal_sources = sorted(PROPOSAL_DIR.glob("*.puml"))
    # One count, covering both what the package held before consolidation and
    # the source-only proposals the use-case branch added. The two branches
    # each asserted their own totals; consolidating them means one assertion
    # over the consolidated package, not two that cannot both be true.
    counts = (
        len(package_files),
        len(top_level_docs),
        int(catalogue.is_file()),
        len(sources),
        len(renders),
        len(proposal_sources),
    )
    if counts != (77, 18, 1, 10, 10, 28):
        errors.append(
            "AWS package provenance count mismatch: expected "
            "77 total / 18 top-level docs / 1 frozen catalogue / 10 frozen "
            "PlantUML / 10 frozen SVG / 28 proposals, got "
            f"{counts[0]} / {counts[1]} / {counts[2]} / {counts[3]} / "
            f"{counts[4]} / {counts[5]}"
        )

    provenance = " ".join(
        decoded.get(ROOT / "docs/SOURCE_PROVENANCE.md", "").split()
    )
    for marker in (
        "initial 29-file",
        "eight architecture",
        "current package to 38 files",
        "ten PlantUML",
        "ten rendered SVG",
        "package to 59 files",
        "twenty-eight source-only Pool use-case PlantUML",
        "package to 76 files",
    ):
        if marker not in provenance:
            errors.append(f"source provenance count marker missing: {marker}")

    for name, expected in FROZEN_SNAPSHOT_SHA256.items():
        path = ROOT / name
        if path.is_file() and sha256(path) != expected:
            errors.append(f"frozen current-platform snapshot changed: {name}")


def decode_text(path: Path, errors: list[str]) -> str | None:
    try:
        return path.read_text(encoding="utf-8")
    except UnicodeDecodeError:
        errors.append(f"text file is not UTF-8: {relative(path)}")
        return None


def validate_text_hygiene(files: list[Path], errors: list[str]) -> dict[Path, str]:
    decoded: dict[Path, str] = {}
    for path in text_files(files):
        text = decode_text(path, errors)
        if text is None:
            continue
        decoded[path] = text
        if "\x00" in text:
            errors.append(f"NUL byte in text file: {relative(path)}")
        if path.suffix.lower() != ".md":
            for line_number, line in enumerate(text.splitlines(), start=1):
                if line.rstrip(" \t") != line:
                    errors.append(
                        f"trailing whitespace: {relative(path)}:{line_number}"
                    )
        for label, pattern in SECRET_PATTERNS:
            if pattern.search(text):
                errors.append(f"possible {label} in {relative(path)}")
    return decoded


def validate_markdown_links(decoded: dict[Path, str], errors: list[str]) -> None:
    for path, text in decoded.items():
        if path.suffix.lower() != ".md":
            continue
        for match in LINK_RE.finditer(text):
            target = match.group(1).strip()
            if target.startswith("<") and target.endswith(">"):
                target = target[1:-1]
            else:
                target = target.split(maxsplit=1)[0]
            if (
                not target
                or target.startswith("#")
                or re.match(r"^[A-Za-z][A-Za-z0-9+.-]*:", target)
            ):
                continue
            target = unquote(target.split("#", 1)[0].split("?", 1)[0])
            if not target:
                continue
            if target.startswith("/"):
                errors.append(f"absolute local link in {relative(path)}: {target}")
                continue
            resolved = (path.parent / target).resolve()
            try:
                resolved.relative_to(ROOT)
            except ValueError:
                errors.append(f"link escapes repository in {relative(path)}: {target}")
                continue
            if not resolved.exists():
                errors.append(f"broken local link in {relative(path)}: {target}")


def validate_markdown_ordered_lists(decoded: dict[Path, str], errors: list[str]) -> None:
    """Refuse an ordered list that uses one number twice at the same indent.

    A consolidation that inserts a rewritten step above the step it replaces,
    instead of over it, leaves both behind and the list reads 1, 2, 3, 4, 5,
    4, 5, 6. Markdown renders it without complaint, so nothing but a reader
    notices, and the two numbered instructions then disagree. That is how
    AGENTS.md carried two items numbered 2 and CONTRIBUTING.md carried two
    numbered 4 and 5 for eighteen days. Numbering is structure here, because
    the checklists are cited by step number.

    A blank line followed by unindented prose ends a list, so a document may
    number as many separate lists as it likes; only a repeat inside one list
    at one indent is an error. Fenced blocks are skipped: a numbered line in a
    code sample is a sample, not an instruction. A fence at column 0 ends the
    list around it, but one indented into a list item does not, so a checklist
    that shows a command between two steps is still one list.
    """
    for path, text in decoded.items():
        if path.suffix.lower() != ".md":
            continue
        seen: dict[int, dict[int, int]] = {}
        fence: str | None = None
        blank = False
        for number, line in enumerate(text.splitlines(), start=1):
            opener = FENCE_RE.match(line)
            if fence is not None:
                if opener and opener.group(1).startswith(fence):
                    fence = None
                continue
            if opener:
                fence = opener.group(1)
                if not line.startswith((" ", "\t")):
                    seen.clear()
                blank = False
                continue
            item = ORDERED_ITEM_RE.match(line)
            if item:
                indent = len(item.group(1))
                value = int(item.group(2))
                first = seen.setdefault(indent, {}).get(value)
                if first is not None:
                    errors.append(
                        f"ordered list repeats item {value} in {relative(path)}: "
                        f"line {number} after line {first}"
                    )
                seen[indent][value] = number
                blank = False
                continue
            if not line.strip():
                blank = True
                continue
            if blank and not line.startswith((" ", "\t")):
                seen.clear()
            blank = False


# The span length above which a repeat inside one paragraph is a merge artifact
# rather than a writer repeating themselves. Written down, with its argument, in
# PACKAGE_REVIEW_LOG.md before this check existed and before it had been run over
# the repository (P-04). It sits between two measured shapes: the garbling in
# `65bdec3:README.md` repeats about 235 characters, and the one legitimate prose
# refrain in the package is a single sentence, where sentences here run 100-180.
#
# It does not move because a run came back red. A number revised upward to make
# an invalid artifact pass is the thing writing it down first exists to prevent.
PROSE_REPEAT_LIMIT = 200

# A paragraph is prose only if it is none of these. The exclusions are
# structural rather than tuning knobs, and they are what keeps the legitimate
# repeats out: a long first cell repeated across table rows, and two list items
# citing the same source document. Numbered lists are checked structurally by
# validate_markdown_ordered_lists, so excluding list items loses no coverage of
# any instance that is known.
NON_PROSE_RE = re.compile(r"^\s*(#{1,6}\s|\||>|[-*+]\s|\d+[.)]\s|\[[^\]]+\]:)")


def prose_paragraphs(text: str) -> list[tuple[int, str]]:
    """Split Markdown into body paragraphs, each with the line it starts on.

    Fenced blocks are dropped whole: a command shown twice in a code sample is
    a sample, not a garbling. A paragraph containing any non-prose line is
    dropped entirely rather than partially, because a table or list whose rows
    happen to be separated by a blank line is still a table or a list.
    """

    paragraphs: list[tuple[int, str]] = []
    current: list[str] = []
    start = 0
    prose = True
    fence: str | None = None

    def flush() -> None:
        nonlocal current, prose
        if current and prose:
            paragraphs.append((start, " ".join(" ".join(current).split())))
        current = []
        prose = True

    for number, line in enumerate(text.splitlines(), start=1):
        opener = FENCE_RE.match(line)
        if fence is not None:
            if opener and opener.group(1).startswith(fence):
                fence = None
            continue
        if opener:
            flush()
            fence = opener.group(1)
            continue
        if not line.strip():
            flush()
            continue
        if not current:
            start = number
        current.append(line)
        if NON_PROSE_RE.match(line):
            prose = False
    flush()
    return paragraphs


def repeated_span(paragraph: str, limit: int) -> str | None:
    """Return a span of `limit` characters that occurs twice, or None.

    Every window of exactly `limit` characters is kept by its own text rather
    than by a hash of it. Hashing would be cheaper, but two different windows
    that collide would make the first one hide a genuine repeat of the second,
    and `hash` is seeded per process, so which repeat a run reports would depend
    on the run. A gate that reports different findings on the same input is not
    one a reviewer can act on. Finding one such window is enough — a longer
    repeat contains one.
    """

    if len(paragraph) < limit * 2:
        return None
    seen: set[str] = set()
    for index in range(len(paragraph) - limit + 1):
        window = paragraph[index:index + limit]
        if window in seen:
            return window
        seen.add(window)
    return None


def validate_markdown_prose_repeats(decoded: dict[Path, str], errors: list[str]) -> None:
    """Refuse a body paragraph that repeats a long span of itself.

    A merge that keeps a fragment of each side leaves one paragraph carrying a
    re-wrapped, truncated copy of text already in it. `65bdec3` did exactly that
    to `README.md` and nothing noticed for eighteen days: a line-level scan
    found nothing because the copies wrap differently, a sentence-level scan
    found nothing because the first copy is cut mid-clause, and the repeated
    span carries one sentence ending and one sentence opening with no whole
    sentence between them, so counting sentences would have missed it too.

    What survives all three is the span itself, compared after whitespace is
    normalised. See PROSE_REPEAT_LIMIT for the threshold and where its argument
    is recorded.

    The check compares a paragraph against itself, so a span duplicated across
    two paragraphs is outside it (N-52 records that limit). The observed defect
    is within one paragraph, because the merge left no blank line in it.
    """

    for path, text in decoded.items():
        if path.suffix.lower() != ".md":
            continue
        for line, paragraph in prose_paragraphs(text):
            span = repeated_span(paragraph, PROSE_REPEAT_LIMIT)
            if span is not None:
                errors.append(
                    f"paragraph repeats {PROSE_REPEAT_LIMIT} characters of itself in "
                    f"{relative(path)}: line {line}: {span[:60]}..."
                )


def validate_diagrams(decoded: dict[Path, str], errors: list[str]) -> None:
    diagram_dir = ROOT / "docs/aws-serverless/diagrams"
    rendered_dir = diagram_dir / "rendered"
    sources = sorted(diagram_dir.glob("*.puml"))
    renders = sorted(rendered_dir.glob("*.svg"))
    if len(sources) != 10:
        errors.append(f"expected 10 PlantUML sources, found {len(sources)}")
    if len(renders) != 10:
        errors.append(f"expected 10 rendered SVG files, found {len(renders)}")

    expected_renders: dict[str, str] = {}
    for source in sources:
        text = decoded.get(source)
        if text is None:
            continue
        names = PLANTUML_NAME_RE.findall(text)
        if len(names) != 1:
            errors.append(f"expected one named @startuml block: {relative(source)}")
            continue
        if text.count("@enduml") != 1:
            errors.append(f"expected one @enduml block: {relative(source)}")
        source_lines = text.splitlines()
        expected_renders[f"{names[0]}.svg"] = "\n".join(source_lines[1:-1]).strip()

    actual_renders = {path.name for path in renders}
    for name in sorted(set(expected_renders) - actual_renders):
        errors.append(f"missing rendered diagram: {name}")
    for name in sorted(actual_renders - set(expected_renders)):
        errors.append(f"render has no named PlantUML source: {name}")

    try:
        plantuml_version = str(
            json.loads((ROOT / "tools.lock.json").read_text(encoding="utf-8"))["tools"][
                "plantuml"
            ]["version"]
        )
    except (KeyError, json.JSONDecodeError):
        plantuml_version = ""

    for render in renders:
        text = render.read_text(encoding="utf-8")
        validate_svg_safety(render, text, errors)
        version_markers = PLANTUML_VERSION_MARKER_RE.findall(text)
        source_markers = PLANTUML_SOURCE_MARKER_RE.findall(text)
        if len(version_markers) != 1 or len(source_markers) != 1:
            errors.append(f"SVG lacks unique PlantUML provenance: {relative(render)}")
            continue
        if plantuml_version and version_markers[0] != plantuml_version:
            errors.append(
                f"SVG PlantUML version mismatch in {relative(render)}: "
                f"{version_markers[0]}"
            )
        try:
            embedded_source = decode_plantuml_source(source_markers[0])
        except (KeyError, UnicodeDecodeError, zlib.error, ValueError) as exc:
            errors.append(f"invalid PlantUML source provenance in {relative(render)}: {exc}")
            continue
        expected_source = expected_renders.get(render.name)
        if expected_source is not None and embedded_source != expected_source:
            errors.append(f"stale rendered diagram source provenance: {relative(render)}")


def validate_proposed_use_case_diagrams(
    decoded: dict[Path, str], errors: list[str]
) -> None:
    """Validate source-only proposals without treating them as rendered evidence."""

    catalogue_path = PROPOSAL_DIR / "README.md"
    catalogue = decoded.get(catalogue_path, "")
    if not PROPOSAL_DIR.is_dir():
        errors.append("Pool use-case proposal directory is missing")
        return

    proposal_files = sorted(path for path in PROPOSAL_DIR.iterdir() if path.is_file())
    unexpected = [
        relative(path)
        for path in proposal_files
        if path.name != "README.md" and path.suffix != ".puml"
    ]
    for name in unexpected:
        errors.append(f"unexpected Pool use-case proposal artifact: {name}")

    rendered = sorted(PROPOSAL_DIR.rglob("*.svg"))
    for path in rendered:
        errors.append(f"source-only proposal SVG is forbidden: {relative(path)}")

    sources = sorted(PROPOSAL_DIR.glob("*.puml"))
    if len(sources) != 28:
        errors.append(
            f"expected 28 source-only Pool use-case PlantUML files, found {len(sources)}"
        )

    for marker in (
        "Status: Proposed source-only; not G0/render evidence",
        "all fourteen Pool multi-tenant use cases",
    ):
        if marker not in catalogue:
            errors.append(f"proposal catalogue marker missing: {marker}")

    linked_sources = []
    for match in LINK_RE.finditer(catalogue):
        target = match.group(1).strip().split(maxsplit=1)[0]
        if target.endswith(".puml"):
            linked_sources.append(target)
    for source in sources:
        if linked_sources.count(source.name) != 1:
            errors.append(
                "proposal catalogue must link each source exactly once: "
                f"{source.name}"
            )

    views_by_use_case: dict[str, set[str]] = {}
    diagram_names: set[str] = set()
    for source in sources:
        match = PROPOSAL_FILE_RE.fullmatch(source.name)
        if match is None:
            errors.append(f"invalid Pool use-case proposal filename: {relative(source)}")
            continue
        use_case_id = match.group(1).upper()
        view = match.group(3)
        views_by_use_case.setdefault(use_case_id, set()).add(view)

        text = decoded.get(source, "")
        expected_view = "Sequence" if view == "sequence" else "Domain UML"
        for marker in (
            "' Status: Proposed source-only; not G0/render evidence",
            f"' Use case: {use_case_id}",
            f"' View: {expected_view}",
        ):
            if marker not in text:
                errors.append(f"proposal marker missing in {relative(source)}: {marker}")

        names = PLANTUML_NAME_RE.findall(text)
        if len(names) != 1 or text.count("@startuml") != 1:
            errors.append(f"expected one named @startuml block: {relative(source)}")
        elif names[0] in diagram_names:
            errors.append(f"duplicate PlantUML diagram name: {names[0]}")
        else:
            diagram_names.add(names[0])
            if not names[0].startswith("PoolUc"):
                errors.append(
                    f"proposal PlantUML name must start PoolUc: {relative(source)}"
                )
        if text.count("@enduml") != 1:
            errors.append(f"expected one @enduml block: {relative(source)}")
        if re.search(r"(?im)^\s*!", text):
            errors.append(f"PlantUML directives/includes are forbidden: {relative(source)}")
        if PLANTUML_EXTERNAL_RESOURCE_RE.search(text):
            errors.append(
                f"external URI/resource syntax is forbidden: {relative(source)}"
            )
        if view == "sequence":
            if "autonumber" not in text or "->" not in text or "actor " not in text:
                errors.append(
                    f"sequence proposal lacks actor/autonumber/messages: {relative(source)}"
                )
        elif re.search(r"(?m)^(?:class|state|interface|enum|entity)\s", text) is None:
            errors.append(f"domain proposal lacks UML elements: {relative(source)}")

    if set(views_by_use_case) != set(POOL_USE_CASE_IDS):
        missing = sorted(set(POOL_USE_CASE_IDS) - set(views_by_use_case))
        extra = sorted(set(views_by_use_case) - set(POOL_USE_CASE_IDS))
        errors.append(f"Pool use-case proposal ID mismatch: missing={missing}, extra={extra}")
    for use_case_id in POOL_USE_CASE_IDS:
        if views_by_use_case.get(use_case_id) != {"sequence", "domain"}:
            errors.append(
                f"Pool use case must have sequence and domain views: {use_case_id}"
            )

    catalogue_lines = catalogue.splitlines()
    previous_row = -1
    for index, (use_case_id, label) in enumerate(POOL_USE_CASE_SPECS):
        sequence_id = f"DIA-{11 + (index * 2):03d}"
        domain_id = f"DIA-{12 + (index * 2):03d}"
        file_prefix = use_case_id.lower()
        sequence_file = f"{file_prefix}-{label}-sequence.puml"
        domain_file = f"{file_prefix}-{label}-domain.puml"
        expected_prefix = (
            f"| {use_case_id} | {sequence_id} "
            f"[`{sequence_file}`]({sequence_file}) | {domain_id} "
            f"[`{domain_file}`]({domain_file}) |"
        )
        matching_rows = [
            (line_number, line)
            for line_number, line in enumerate(catalogue_lines)
            if line.startswith(f"| {use_case_id} |")
        ]
        if len(matching_rows) != 1:
            errors.append(
                f"proposal catalogue must have one row for {use_case_id}"
            )
            continue
        row_number, row = matching_rows[0]
        if row_number <= previous_row:
            errors.append(
                f"proposal catalogue use-case order is invalid at {use_case_id}"
            )
        previous_row = row_number
        if not row.startswith(expected_prefix):
            errors.append(
                "proposal catalogue mapping mismatch for "
                f"{use_case_id}: expected {sequence_id}/{domain_id} and exact files"
            )

    for number in range(11, 39):
        diagram_id = f"DIA-{number:03d}"
        if catalogue.count(diagram_id) != 1:
            errors.append(
                f"proposal catalogue must contain {diagram_id} exactly once"
            )
    for use_case_id in POOL_USE_CASE_IDS:
        if catalogue.count(use_case_id) != 1:
            errors.append(
                f"proposal catalogue must contain {use_case_id} exactly once"
            )


def validate_svg_safety(render: Path, text: str, errors: list[str]) -> None:
    """Reject active or externally loaded content in a generated SVG."""

    lowered = text.lower()
    if "<!doctype" in lowered or "<!entity" in lowered:
        errors.append(f"DOCTYPE or entity is forbidden in {relative(render)}")
        return
    if "<?xml-stylesheet" in lowered:
        errors.append(f"external XML stylesheet is forbidden in {relative(render)}")
        return
    try:
        root = ElementTree.fromstring(text)
    except ElementTree.ParseError as exc:
        errors.append(f"invalid SVG XML in {relative(render)}: {exc}")
        return

    if root.tag.rsplit("}", 1)[-1].lower() != "svg":
        errors.append(f"SVG root element is invalid in {relative(render)}")
        return

    for element in root.iter():
        element_name = element.tag.rsplit("}", 1)[-1].lower()
        if element_name in UNSAFE_SVG_ELEMENTS:
            errors.append(
                f"active SVG element <{element_name}> is forbidden in {relative(render)}"
            )
        for attribute, value in element.attrib.items():
            attribute_name = attribute.rsplit("}", 1)[-1].lower()
            normalized_value = value.strip()
            if attribute_name.startswith("on"):
                errors.append(
                    f"SVG event attribute {attribute_name} is forbidden in {relative(render)}"
                )
            if attribute_name == "href" and not normalized_value.startswith("#"):
                errors.append(f"external SVG href is forbidden in {relative(render)}")
            if UNSAFE_STYLE_RE.search(normalized_value):
                errors.append(
                    f"active SVG attribute {attribute_name} is forbidden in "
                    f"{relative(render)}"
                )


def decode_plantuml_source(encoded: str) -> str:
    """Decode PlantUML's custom base64 plus raw-DEFLATE SVG source marker."""

    alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz-_"
    values = {character: index for index, character in enumerate(alphabet)}
    compressed = bytearray()
    for offset in range(0, len(encoded), 4):
        chunk = (encoded[offset : offset + 4] + "0000")[:4]
        first, second, third, fourth = (values[character] for character in chunk)
        compressed.extend(
            (
                (first << 2) | (second >> 4),
                ((second & 0x0F) << 4) | (third >> 2),
                ((third & 0x03) << 6) | fourth,
            )
        )
    return zlib.decompress(bytes(compressed), wbits=-15).decode("utf-8")


def validate_nomenclature(decoded: dict[Path, str], errors: list[str]) -> None:
    joined = "\n".join(decoded.values())
    root_readme = decoded.get(ROOT / "README.md", "")
    package_readme = decoded.get(ROOT / "docs/aws-serverless/README.md", "")
    tenancy = decoded.get(
        ROOT / "docs/aws-serverless/POOL_MULTI_TENANT_ARCHITECTURE.md", ""
    )
    bom = decoded.get(ROOT / "docs/aws-serverless/BILL_OF_MATERIALS.md", "")
    ci = decoded.get(ROOT / "docs/aws-serverless/CI_CD_ARCHITECTURE.md", "")
    plan = decoded.get(ROOT / "docs/aws-serverless/IMPLEMENTATION_PROJECT_PLAN.md", "")

    if CANONICAL_REPOSITORY not in root_readme:
        errors.append("root README lacks the canonical GitHub repository identity")
    if CANONICAL_SLUG not in plan:
        errors.append("implementation plan lacks the canonical repository slug")
    for obsolete in OBSOLETE_SLUGS:
        if obsolete in joined:
            errors.append(f"obsolete repository slug present: {obsolete}")
    architecture_text = "\n".join(
        value for path, value in decoded.items() if path.suffix == ".md"
    )
    if "provisioning-finalize" in architecture_text:
        errors.append(
            "orphan provisioning finalizer identity is forbidden; activation belongs "
            "to the last receipt-bound holding-registration transaction"
        )
    for required in (
        "provided.al2023",
        "linux/arm64",
        "bootstrap",
        "Regional API Gateway REST API plus AWS WAF",
        "Models are advisory",
    ):
        if required not in package_readme:
            errors.append(f"canonical architecture decision missing: {required}")
    if "no production cutover is authorized" not in package_readme:
        errors.append("architecture package status boundary is missing")
    for required in (
        "**pool model**",
        "`TenantContext`",
        "`PlatformScope`",
        "pool-to-cell/silo",
        "`Tenant A`",
        "`Tenant B`",
        "`ForAllValues:StringEquals`",
        "service-verdict",
        "event-source mappings",
        "`TENANT_BOOTSTRAP_TRANSITION`",
        "`IdentityRecoveryGeneration`",
        "`PLACEMENT_START_FENCE`",
        "last holding-registration transaction",
    ):
        if required not in tenancy:
            errors.append(f"canonical pooled-tenancy decision missing: {required}")
    for required in (
        "| ORG-11 |",
        "| DATA-20 |",
        "| DATA-21 |",
        "| DATA-22 |",
        "| DATA-23 |",
        "| ART-21 |",
        "| SEC-31 |",
        "| SEC-32 |",
        "| SEC-33 |",
        "| SEC-34 |",
        "| FN-EVT-12 |",
        "| FN-EVT-13 |",
        "| FN-EVT-14 |",
        "| FN-EVT-15 |",
        "| FN-EVT-16 |",
        "| FN-WRK-11A |",
        "| FN-WRK-11B |",
        "| FN-WRK-29 |",
        "| FN-WRK-30 |",
        "| FN-EVT-06A |",
        "| FN-EVT-06B |",
        "| FN-EVT-06C |",
        "default-bus ARN",
        "queue ARN selects one closed schema",
        "LIFECYCLE_START_FENCE",
        "SafetyLaneId",
    ):
        if required not in bom:
            errors.append(f"event producer boundary missing from BOM: {required}")
    for required in (
        "mixed allowed/foreign",
        "cross-lane impersonation",
        "preflight/Q-30-producer",
        "`MaximumConcurrency`",
        "FN-EVT-12 alone",
    ):
        if required not in ci:
            errors.append(f"event producer negative-test gate missing: {required}")


def gate_g0_approved(decoded: dict[Path, str], errors: list[str]) -> bool:
    """Return True only when docs/gates/G0.md records an approved gate."""

    text = decoded.get(G0_RECORD)
    if text is None:
        errors.append("gate record missing: docs/gates/G0.md")
        return False
    statuses = GATE_STATUS_RE.findall(text)
    if len(statuses) != 1:
        errors.append("docs/gates/G0.md must carry exactly one recognised Status line")
        return False
    if statuses[0] != "Approved":
        return False
    # An approved record must show every evidence row accepted and every
    # sign-off row filled; an unfilled cell keeps the boundary closed.
    complete = True
    for line in text.splitlines():
        cells = [cell.strip() for cell in line.strip().strip("|").split("|")]
        if len(cells) == 5 and cells[0].isdigit() and cells[4] != "Yes":
            errors.append(f"G0 approved but evidence row {cells[0]} is not accepted")
            complete = False
        if len(cells) == 4 and cells[0].endswith("owner") and "—" in cells[1:]:
            errors.append(f"G0 approved but sign-off row is unfilled: {cells[0]}")
            complete = False
    return complete


def implementation_exception_granted(decoded: dict[Path, str], errors: list[str]) -> bool:
    """Return True only when G0.md records a complete owner implementation exception."""

    text = decoded.get(G0_RECORD, "")
    grants = G0_EXCEPTION_RE.findall(text)
    if len(grants) != 1:
        errors.append("docs/gates/G0.md must carry exactly one 'Implementation exception:' line")
        return False
    if grants[0] != "Granted":
        return False
    complete = True
    for field in G0_EXCEPTION_FIELDS:
        if field not in text:
            errors.append(f"G0 implementation exception lacks the '{field}' field")
            complete = False
    return complete


def validate_pre_g0_boundary(
    files: list[Path], decoded: dict[Path, str], errors: list[str]
) -> None:
    """Reject implementation, infrastructure and credential material before G0."""

    if gate_g0_approved(decoded, errors):
        return
    code_locked = not implementation_exception_granted(decoded, errors)
    for path in files:
        name = relative(path)
        parts = path.relative_to(ROOT).parts
        lowered = path.name.lower()
        reason = None
        if path.suffix.lower() in PRE_G0_FORBIDDEN_SUFFIXES:
            reason = f"file type {path.suffix} is not permitted before G0"
        elif lowered in PRE_G0_FORBIDDEN_NAMES or lowered.startswith(".env."):
            reason = "infrastructure, build output or credential file is not permitted before G0"
        elif parts[0] in PRE_G0_FORBIDDEN_TOP_DIRS:
            reason = f"top-level directory {parts[0]}/ is cloud material locked until G0"
        elif code_locked and (
            path.suffix.lower() in PRE_G0_CODE_SUFFIXES
            or lowered in PRE_G0_CODE_NAMES
            or parts[0] in PRE_G0_CODE_TOP_DIRS
        ):
            reason = "application code requires the owner's recorded implementation exception (ADR-0021)"
        if reason:
            errors.append(f"pre-G0 boundary: {name}: {reason}")

    for path, text in decoded.items():
        if ".github/workflows" not in relative(path):
            continue
        match = PRE_G0_FORBIDDEN_WORKFLOW_RE.search(text)
        if match:
            errors.append(
                f"pre-G0 boundary: {relative(path)} references deployment or "
                f"AWS credential tooling: {match.group(0)!r}"
            )


def validate_adrs(decoded: dict[Path, str], errors: list[str]) -> None:
    """Enforce ADR naming, status vocabulary, template sections and indexing."""

    index_text = decoded.get(ADR_DIR / "README.md", "")
    numbers: dict[str, str] = {}
    superseded_targets: list[tuple[str, str]] = []
    for path in sorted(ADR_DIR.glob("*")):
        if not path.is_file() or path.name in {"README.md", "template.md"}:
            continue
        name = relative(path)
        match = ADR_FILE_RE.match(path.name)
        if not match:
            errors.append(f"ADR file name must be ADR-NNNN-<lower-kebab-slug>.md: {name}")
            continue
        number = match.group(1)
        if number in numbers:
            errors.append(f"duplicate ADR number {number}: {name} and {numbers[number]}")
        numbers[number] = name
        text = decoded.get(path)
        if text is None:
            continue
        first_line = text.splitlines()[0] if text else ""
        title = ADR_TITLE_RE.match(first_line)
        if not title or title.group(1) != number:
            errors.append(f"ADR title line must be '# ADR-{number}: <title>': {name}")
        statuses = ADR_STATUS_RE.findall(text)
        if len(statuses) != 1:
            errors.append(f"ADR must carry exactly one recognised Status line: {name}")
        elif statuses[0][1]:
            superseded_targets.append((name, statuses[0][1]))
        if not ADR_DATE_RE.search(text):
            errors.append(f"ADR lacks a 'Date: YYYY-MM-DD' line: {name}")
        for heading in ADR_REQUIRED_HEADINGS:
            if not re.search(rf"(?m)^{re.escape(heading)}\s*$", text):
                errors.append(f"ADR lacks template section '{heading}': {name}")
        if f"({path.name})" not in index_text:
            errors.append(f"ADR is not listed in docs/adr/README.md: {name}")
    for name, target in superseded_targets:
        if target not in numbers:
            errors.append(f"ADR {name} is superseded by unknown ADR-{target}")


def agent_frontmatter(text: str) -> dict[str, str] | None:
    """The top-level `key: value` lines of an agent file's frontmatter."""

    match = AGENT_FRONTMATTER_RE.match(text)
    if not match:
        return None
    fields: dict[str, str] = {}
    for line in match.group(1).splitlines():
        if line[:1] in (" ", "\t"):
            continue
        key, separator, value = line.partition(":")
        if separator:
            fields[key.strip()] = value.strip()
    return fields


def validate_agent_roster(decoded: dict[Path, str], errors: list[str]) -> None:
    """Hold every project agent to its row in the harness roster.

    An agent that inherits the caller's model costs whatever the caller runs
    on, and a versioned model identifier goes stale with the next release, so
    both are refused. The roster is the authority; an agent file that drifts
    from it, or a row with no file, is an error rather than a second opinion.
    """

    agent_dir = ROOT / AGENT_DIR
    agents = sorted(agent_dir.glob("*.md")) if agent_dir.is_dir() else []
    if not agents:
        return
    text = decoded.get(ROOT / AGENT_HARNESS)
    if text is None:
        errors.append(f"{AGENT_HARNESS} is missing, so no project agent's model tier has an authority")
        return
    section = AGENT_ROSTER_SECTION_RE.search(text)
    if not section:
        errors.append(f"{AGENT_HARNESS} lacks the '## 2. Roster' section the agent files are held to")
        return
    roster: dict[str, tuple[str, str]] = {}
    for name, tier, effort in AGENT_ROSTER_ROW_RE.findall(section.group(1)):
        if name in roster:
            errors.append(f"{AGENT_HARNESS} roster lists {name} twice")
            continue
        if tier not in AGENT_TIERS or effort not in AGENT_EFFORTS:
            errors.append(f"{AGENT_HARNESS} roster gives {name} an unknown tier or effort: {tier!r}, {effort!r}")
        roster[name] = (tier, effort)

    seen: set[str] = set()
    for path in agents:
        name = relative(path)
        content = decoded.get(path)
        if content is None:
            continue
        fields = agent_frontmatter(content)
        if fields is None:
            errors.append(f"agent file has no frontmatter: {name}")
            continue
        if fields.get("name") != path.stem:
            errors.append(f"agent name {fields.get('name')!r} does not match its file name: {name}")
        seen.add(path.stem)
        model, effort = fields.get("model"), fields.get("effort")
        if model is None:
            errors.append(f"agent declares no model tier: {name}")
        elif model not in AGENT_TIERS:
            errors.append(
                f"agent model must be one of {', '.join(sorted(AGENT_TIERS))}, not {model!r}; "
                f"'inherit' and versioned model identifiers are refused: {name}"
            )
        if effort is None:
            errors.append(f"agent declares no effort: {name}")
        elif effort not in AGENT_EFFORTS:
            errors.append(f"agent effort must be one of {', '.join(sorted(AGENT_EFFORTS))}, not {effort!r}: {name}")
        row = roster.get(path.stem)
        if row is None:
            errors.append(f"agent has no row in the {AGENT_HARNESS} roster: {name}")
            continue
        if model in AGENT_TIERS and model != row[0]:
            errors.append(f"agent model {model} differs from the roster's {row[0]}: {name}")
        if effort in AGENT_EFFORTS and effort != row[1]:
            errors.append(f"agent effort {effort} differs from the roster's {row[1]}: {name}")
    for missing in sorted(set(roster) - seen):
        errors.append(f"{AGENT_HARNESS} roster lists {missing}, which has no file in {AGENT_DIR}/")


def validate_document_headers(decoded: dict[Path, str], errors: list[str]) -> None:
    """Every package, ADR-index and gate document declares its status."""

    for directory, need_review in (
        ("docs/aws-serverless", True),
        ("docs/gates", False),
    ):
        for path in sorted((ROOT / directory).glob("*.md")):
            text = decoded.get(path, "")
            if not re.search(r"(?m)^Status: \S", text):
                errors.append(f"document lacks a 'Status:' line: {relative(path)}")
            if need_review and not re.search(r"(?m)^Last reviewed: \d{4}-\d{2}-\d{2}", text):
                errors.append(f"document lacks a 'Last reviewed:' date: {relative(path)}")


def validate_workflow(decoded: dict[Path, str], errors: list[str]) -> None:
    workflow_dir = ROOT / ".github/workflows"
    workflows = sorted(path for path in workflow_dir.glob("*.y*ml") if path.is_file())
    if (workflow_dir / "artifact-integrity.yml") not in workflows:
        errors.append("artifact-integrity workflow is missing")
    refs: list[str] = []
    for workflow_path in workflows:
        name = relative(workflow_path)
        # Comments are stripped first: a commented-out line must not satisfy a
        # check, and a commented-in one must not evade it.
        active_lines = []
        for raw_line in decoded.get(workflow_path, "").splitlines():
            line = raw_line.split("#", 1)[0].rstrip()
            if line.strip():
                active_lines.append(line)
        workflow = "\n".join(active_lines) + "\n"

        if re.search(r"(?m)^\s*pull_request_target\s*:", workflow):
            errors.append(f"pull_request_target is forbidden: {name}")
        if not re.search(r"(?m)^permissions:\n  contents: read\n(?=\S)", workflow):
            errors.append(f"workflow must declare read-only contents permission: {name}")
        if re.search(r"(?m)^\s{4,}permissions\s*:", workflow):
            errors.append(f"job or step level permissions override is forbidden: {name}")
        if re.search(r"\bid-token:\s*write\b", workflow):
            errors.append(f"pre-G0 workflow must not request AWS OIDC token authority: {name}")
        if re.search(r"(?m)^\s+(?:contents|packages|deployments|actions|pull-requests|issues|statuses|checks):\s*write\b", workflow):
            errors.append(f"pre-G0 workflow must not request write permissions: {name}")
        workflow_refs = USES_RE.findall(workflow)
        if not workflow_refs:
            errors.append(f"workflow contains no pinned actions: {name}")
        for ref in workflow_refs:
            if not re.fullmatch(r"[0-9a-f]{40}", ref):
                errors.append(f"GitHub Action is not pinned to a commit SHA: {ref} ({name})")
        refs.extend(workflow_refs)

        if workflow_path.name == "artifact-integrity.yml":
            freeze_step = "\n".join(
                (
                    "      - name: Enforce pre-G0 baseline diagram freeze",
                    "        if: github.event_name == 'pull_request' || github.event_name == 'push'",
                    "        env:",
                    "          BASE_SHA: ${{ github.event_name == 'pull_request' && github.event.pull_request.base.sha || github.event.before }}",
                    "          COMPARE_MODE: ${{ github.event_name == 'pull_request' && 'pull-request' || 'push' }}",
                    '        run: python3 scripts/verify_svg_change_policy.py "$BASE_SHA" "$COMPARE_MODE"',
                )
            )
            if freeze_step not in workflow:
                errors.append("active pre-G0 push/PR diagram-freeze step is missing or altered")

    try:
        lock = json.loads((ROOT / "tools.lock.json").read_text(encoding="utf-8"))
        checkout_sha = lock["tools"]["githubActions"]["actions/checkout"]["commit"]
        plantuml = lock["tools"]["plantuml"]
    except (KeyError, json.JSONDecodeError) as exc:
        errors.append(f"invalid tools.lock.json: {exc}")
        return
    if checkout_sha not in refs:
        errors.append("checkout workflow pin differs from tools.lock.json")
    if not re.fullmatch(r"[0-9a-f]{64}", str(plantuml.get("sha256", ""))):
        errors.append("PlantUML lock lacks a SHA-256 digest")
    plantuml_version = str(plantuml.get("version", ""))
    if not re.fullmatch(r"\d+\.\d+\.\d+", plantuml_version):
        errors.append("PlantUML lock version is not an exact numeric release")
    expected_plantuml_url = (
        "https://github.com/plantuml/plantuml/releases/download/"
        f"v{plantuml_version}/plantuml-{plantuml_version}.jar"
    )
    if str(plantuml.get("url", "")) != expected_plantuml_url:
        errors.append("PlantUML lock URL does not exactly match its official release")


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument(
        "--write-manifest",
        action="store_true",
        help="replace the SHA-256 manifest after an intentional reviewed change",
    )
    args = parser.parse_args()

    errors: list[str] = []
    try:
        files = repository_files()
    except ValueError as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        return 1

    validate_required_files(errors)
    decoded = validate_text_hygiene(files, errors)
    validate_markdown_links(decoded, errors)
    validate_markdown_ordered_lists(decoded, errors)
    validate_markdown_prose_repeats(decoded, errors)
    validate_diagrams(decoded, errors)
    validate_proposed_use_case_diagrams(decoded, errors)
    validate_source_provenance(decoded, errors)
    validate_nomenclature(decoded, errors)
    validate_workflow(decoded, errors)
    validate_document_headers(decoded, errors)
    validate_adrs(decoded, errors)
    validate_agent_roster(decoded, errors)
    validate_pre_g0_boundary(files, decoded, errors)
    validate_committed_content(files, errors)

    if args.write_manifest and not errors:
        write_manifest(files)
        return 0
    if not args.write_manifest:
        validate_manifest(files, errors)

    if errors:
        for error in errors:
            print(f"ERROR: {error}", file=sys.stderr)
        print(f"artifact verification failed with {len(errors)} error(s)", file=sys.stderr)
        return 1

    print(
        "artifact verification passed: "
        f"{len(files)} files, 10 source-bound PlantUML/SVG pairs, "
        "28 source-only Pool use-case PlantUML proposals, "
        "ADR and gate records valid, pre-G0 boundary intact, "
        "links and manifest valid"
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
