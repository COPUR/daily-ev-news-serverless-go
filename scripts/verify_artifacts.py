#!/usr/bin/env python3
"""Verify the standalone architecture artifact repository without dependencies."""

from __future__ import annotations

import argparse
import hashlib
import json
import re
import sys
import xml.etree.ElementTree as ElementTree
import zlib
from pathlib import Path
from urllib.parse import unquote


ROOT = Path(__file__).resolve().parents[1]
MANIFEST = ROOT / "ARTIFACT_MANIFEST.sha256"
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
    "scripts/verify_rendered_diagrams.sh",
    "scripts/verify_svg_change_policy.py",
)

TEXT_NAMES = {".editorconfig", ".gitignore", "CODEOWNERS", "Makefile", ".tool-versions"}
TEXT_SUFFIXES = {".md", ".puml", ".py", ".sh", ".svg", ".json", ".yml", ".yaml", ".go", ".mod", ".sum", ".txt"}
LINK_RE = re.compile(r"!?\[[^\]]*\]\(([^)]+)\)")
USES_RE = re.compile(r"^\s*uses:\s*[^\s@]+@([^\s#]+)", re.MULTILINE)
PLANTUML_NAME_RE = re.compile(r"(?m)^@startuml\s+([A-Za-z][A-Za-z0-9_-]*)\s*$")
PLANTUML_SOURCE_MARKER_RE = re.compile(r"<\?plantuml-src ([A-Za-z0-9_-]+)\?>")
PLANTUML_VERSION_MARKER_RE = re.compile(r"<\?plantuml ([^?]+)\?>")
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
    return sorted(files, key=relative)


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
    counts = (len(package_files), len(top_level_docs), int(catalogue.is_file()), len(sources), len(renders))
    if counts != (38, 17, 1, 10, 10):
        errors.append(
            "AWS package provenance count mismatch: expected "
            "38 total / 17 docs / 1 catalogue / 10 PlantUML / 10 SVG, got "
            f"{counts[0]} / {counts[1]} / {counts[2]} / {counts[3]} / {counts[4]}"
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
        workflow = decoded.get(workflow_path, "")
        name = relative(workflow_path)
        if "pull_request_target" in workflow:
            errors.append(f"pull_request_target is forbidden: {name}")
        if "permissions:\n  contents: read" not in workflow:
            errors.append(f"workflow must declare read-only contents permission: {name}")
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
    if not str(plantuml.get("url", "")).startswith("https://github.com/plantuml/"):
        errors.append("PlantUML lock URL is not an official HTTPS GitHub release")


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
    validate_diagrams(decoded, errors)
    validate_source_provenance(decoded, errors)
    validate_nomenclature(decoded, errors)
    validate_workflow(decoded, errors)
    validate_document_headers(decoded, errors)
    validate_adrs(decoded, errors)
    validate_pre_g0_boundary(files, decoded, errors)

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
        "ADR and gate records valid, pre-G0 boundary intact, "
        "links and manifest valid"
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
