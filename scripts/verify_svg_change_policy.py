#!/usr/bin/env python3
"""Freeze baseline diagram sources/renders until the renderer gate is accepted."""

from __future__ import annotations

import re
import subprocess
import sys


ZERO_SHA = "0" * 40
FROZEN_PATHS = (
    ":(glob)docs/aws-serverless/diagrams/*.puml",
    ":(glob)docs/aws-serverless/diagrams/rendered/*.svg",
)


def main() -> int:
    if (
        len(sys.argv) != 3
        or not re.fullmatch(r"[0-9a-fA-F]{40}", sys.argv[1])
        or sys.argv[2] not in {"pull-request", "push"}
    ):
        print(
            "ERROR: expected a 40-character base SHA and pull-request|push mode",
            file=sys.stderr,
        )
        return 2

    base_sha = sys.argv[1].lower()
    compare_mode = sys.argv[2]
    if base_sha == ZERO_SHA:
        empty_tree = subprocess.run(
            ["git", "hash-object", "-t", "tree", "--stdin"],
            check=True,
            input="",
            capture_output=True,
            text=True,
        ).stdout.strip()
        command = [
            "git",
            "diff",
            "--name-only",
            "--diff-filter=ACDMRTUXB",
            empty_tree,
            "HEAD",
            "--",
            *FROZEN_PATHS,
        ]
    else:
        exists = subprocess.run(
            ["git", "cat-file", "-e", f"{base_sha}^{{commit}}"],
            check=False,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
        )
        if exists.returncode != 0:
            print(f"ERROR: base commit is unavailable: {base_sha}", file=sys.stderr)
            return 2
        revision_range = (
            f"{base_sha}...HEAD"
            if compare_mode == "pull-request"
            else f"{base_sha}..HEAD"
        )
        command = [
            "git",
            "diff",
            "--name-only",
            "--diff-filter=ACDMRTUXB",
            revision_range,
            "--",
            *FROZEN_PATHS,
        ]

    diff = subprocess.run(
        command,
        check=True,
        capture_output=True,
        text=True,
    )
    changed = diff.stdout.splitlines()
    if changed:
        print(
            "ERROR: baseline PlantUML/SVG changes are frozen before Gate G0 "
            "pins the complete renderer container:",
            file=sys.stderr,
        )
        for name in changed:
            print(f"  {name}", file=sys.stderr)
        print(
            "Land the approved renderer-container ADR and guardrail first; do not "
            "hand-edit or attest generated output manually.",
            file=sys.stderr,
        )
        return 1

    print("pre-G0 diagram freeze passed: no baseline PlantUML/SVG changed")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
