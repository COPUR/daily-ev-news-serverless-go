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
    "docs/aws-serverless/diagrams/README.md",
    "scripts/verify_rendered_diagrams.sh",
    "scripts/verify_svg_change_policy.py",
)

TEXT_NAMES = {".editorconfig", ".gitignore", "CODEOWNERS"}
TEXT_SUFFIXES = {".md", ".puml", ".py", ".sh", ".svg", ".json", ".yml", ".yaml"}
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

SECRET_PATTERNS = (
    ("private key", re.compile(r"-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----")),
    ("certificate material", re.compile(r"-----BEGIN " r"CERTIFICATE-----")),
    ("AWS access key ID", re.compile(r"\b(?:AKIA|ASIA)[A-Z0-9]{16}\b")),
    ("GitHub token", re.compile(r"\bgh[pousr]_[A-Za-z0-9]{30,}\b")),
    ("OpenAI API key", re.compile(r"\bsk-(?:proj-)?[A-Za-z0-9_-]{24,}\b")),
    ("Slack token", re.compile(r"\bxox[baprs]-[A-Za-z0-9-]{20,}\b")),
)


def relative(path: Path) -> str:
    return path.relative_to(ROOT).as_posix()


def repository_files() -> list[Path]:
    files: list[Path] = []
    for path in ROOT.rglob("*"):
        if ".git" in path.relative_to(ROOT).parts:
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
    if counts != (30, 9, 1, 10, 10):
        errors.append(
            "AWS package provenance count mismatch: expected "
            "30 total / 9 docs / 1 catalogue / 10 PlantUML / 10 SVG, got "
            f"{counts[0]} / {counts[1]} / {counts[2]} / {counts[3]} / {counts[4]}"
        )

    provenance = " ".join(
        decoded.get(ROOT / "docs/SOURCE_PROVENANCE.md", "").split()
    )
    for marker in (
        "initial 29-file",
        "eight architecture",
        "current package to 30 files",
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


def validate_workflow(decoded: dict[Path, str], errors: list[str]) -> None:
    workflow_path = ROOT / ".github/workflows/artifact-integrity.yml"
    workflow = decoded.get(workflow_path, "")
    if "pull_request_target" in workflow:
        errors.append("pull_request_target is forbidden")
    if "permissions:\n  contents: read" not in workflow:
        errors.append("workflow must declare read-only contents permission")
    if re.search(r"\bid-token:\s*write\b", workflow):
        errors.append("pre-G0 workflow must not request AWS OIDC token authority")
    refs = USES_RE.findall(workflow)
    if not refs:
        errors.append("workflow contains no pinned actions")
    for ref in refs:
        if not re.fullmatch(r"[0-9a-f]{40}", ref):
            errors.append(f"GitHub Action is not pinned to a commit SHA: {ref}")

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
        "links and manifest valid"
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
