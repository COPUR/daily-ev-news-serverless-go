#!/usr/bin/env python3
"""Freeze generated SVG changes until Gate G0 pins the full render container."""

from __future__ import annotations

import re
import subprocess
import sys


RENDERED_PATH = "docs/aws-serverless/diagrams/rendered"


def main() -> int:
    if len(sys.argv) != 2 or not re.fullmatch(r"[0-9a-fA-F]{40}", sys.argv[1]):
        print("ERROR: expected one 40-character pull-request base SHA", file=sys.stderr)
        return 2

    base_sha = sys.argv[1].lower()
    exists = subprocess.run(
        ["git", "cat-file", "-e", f"{base_sha}^{{commit}}"],
        check=False,
        stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL,
    )
    if exists.returncode != 0:
        print(f"ERROR: base commit is unavailable: {base_sha}", file=sys.stderr)
        return 2

    diff = subprocess.run(
        [
            "git",
            "diff",
            "--name-only",
            "--diff-filter=ACMRTUXB",
            f"{base_sha}...HEAD",
            "--",
            RENDERED_PATH,
        ],
        check=True,
        capture_output=True,
        text=True,
    )
    changed = [name for name in diff.stdout.splitlines() if name.endswith(".svg")]
    if changed:
        print(
            "ERROR: rendered SVG changes are frozen before Gate G0 pins the "
            "complete renderer container:",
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

    print("pre-G0 SVG freeze passed: no rendered SVG changed")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
