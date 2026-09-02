#!/usr/bin/env python3
"""Download the locked PlantUML JAR over HTTPS and verify it before use."""

from __future__ import annotations

import argparse
import hashlib
import json
import os
import re
import sys
import time
import zipfile
from pathlib import Path
from urllib.error import HTTPError, URLError
from urllib.parse import urljoin, urlsplit
from urllib.request import HTTPRedirectHandler, Request, build_opener


CHUNK_SIZE = 1024 * 1024
MAX_DOWNLOAD_BYTES = 64 * 1024 * 1024
MAX_MANIFEST_BYTES = 64 * 1024
MAX_ATTEMPTS = 5


class HttpsOnlyRedirectHandler(HTTPRedirectHandler):
    """Reject a redirect that would downgrade the pinned HTTPS download."""

    def redirect_request(  # type: ignore[override]
        self,
        request: Request,
        file_pointer: object,
        code: int,
        message: str,
        headers: object,
        new_url: str,
    ) -> Request | None:
        resolved_url = urljoin(request.full_url, new_url)
        if urlsplit(resolved_url).scheme != "https":
            raise URLError(f"refusing non-HTTPS redirect to {resolved_url}")
        return super().redirect_request(
            request,
            file_pointer,
            code,
            message,
            headers,
            resolved_url,
        )


def parse_args() -> argparse.Namespace:
    parser = argparse.ArgumentParser()
    parser.add_argument("--lock", required=True, type=Path)
    parser.add_argument("--output", required=True, type=Path)
    parser.add_argument(
        "--verify-only",
        action="store_true",
        help="verify an existing JAR without downloading it",
    )
    return parser.parse_args()


def read_lock(lock_path: Path) -> tuple[str, str, str]:
    try:
        plantuml = json.loads(lock_path.read_text(encoding="utf-8"))["tools"][
            "plantuml"
        ]
        version = str(plantuml["version"])
        url = str(plantuml["url"])
        expected_sha256 = str(plantuml["sha256"])
    except (OSError, KeyError, TypeError, json.JSONDecodeError) as error:
        raise ValueError(f"invalid PlantUML lock file: {error}") from error

    if not re.fullmatch(r"\d+\.\d+\.\d+", version):
        raise ValueError("invalid PlantUML version in lock file")
    expected_url = (
        "https://github.com/plantuml/plantuml/releases/download/"
        f"v{version}/plantuml-{version}.jar"
    )
    if url != expected_url:
        raise ValueError("PlantUML URL does not match the pinned release URL")
    if not re.fullmatch(r"[0-9a-f]{64}", expected_sha256):
        raise ValueError("invalid PlantUML SHA-256 in lock file")

    return version, url, expected_sha256


def read_jar_manifest(jar_path: Path) -> dict[str, str]:
    try:
        with zipfile.ZipFile(jar_path) as archive:
            manifest_entries = [
                entry
                for entry in archive.infolist()
                if entry.filename.casefold() == "meta-inf/manifest.mf"
            ]
            if len(manifest_entries) != 1:
                raise ValueError(
                    "PlantUML JAR must contain exactly one manifest entry"
                )
            manifest_info = manifest_entries[0]
            if manifest_info.file_size > MAX_MANIFEST_BYTES:
                raise ValueError("PlantUML JAR manifest exceeds the size limit")
            with archive.open(manifest_info) as manifest_file:
                manifest_bytes = manifest_file.read(MAX_MANIFEST_BYTES + 1)
    except (KeyError, OSError, zipfile.BadZipFile) as error:
        raise ValueError(f"invalid PlantUML JAR archive: {error}") from error

    if len(manifest_bytes) > MAX_MANIFEST_BYTES:
        raise ValueError("PlantUML JAR manifest exceeds the size limit")
    try:
        physical_lines = manifest_bytes.decode("utf-8").splitlines()
    except UnicodeDecodeError as error:
        raise ValueError("PlantUML JAR manifest is not UTF-8") from error

    logical_lines: list[str] = []
    for line in physical_lines:
        if line.startswith(" "):
            if not logical_lines:
                raise ValueError("invalid continuation in PlantUML JAR manifest")
            logical_lines[-1] += line[1:]
        else:
            logical_lines.append(line)

    attributes: dict[str, str] = {}
    for line in logical_lines:
        if not line:
            break
        key, separator, value = line.partition(": ")
        normalized_key = key.casefold()
        if (
            not separator
            or not re.fullmatch(r"[A-Za-z0-9_-]+", key)
            or normalized_key in attributes
        ):
            raise ValueError("invalid PlantUML JAR manifest attribute")
        attributes[normalized_key] = value
    return attributes


def verify_jar(
    jar_path: Path, expected_sha256: str, expected_version: str
) -> int:
    try:
        total_bytes = jar_path.stat().st_size
    except OSError as error:
        raise ValueError(f"cannot read PlantUML JAR: {error}") from error
    if not 0 < total_bytes <= MAX_DOWNLOAD_BYTES:
        raise ValueError("PlantUML JAR has an invalid size")

    digest = hashlib.sha256()
    try:
        with jar_path.open("rb") as jar_file:
            while chunk := jar_file.read(CHUNK_SIZE):
                digest.update(chunk)
    except OSError as error:
        raise ValueError(f"cannot hash PlantUML JAR: {error}") from error
    if digest.hexdigest() != expected_sha256:
        raise ValueError("PlantUML SHA-256 mismatch")

    manifest = read_jar_manifest(jar_path)
    if manifest.get("main-class") != "net.sourceforge.plantuml.Run":
        raise ValueError("PlantUML JAR main class does not match")
    if manifest.get("implementation-version") != expected_version:
        raise ValueError("PlantUML JAR version does not match the lock file")
    return total_bytes


def download(
    url: str,
    destination: Path,
    expected_sha256: str,
    expected_version: str,
) -> int:
    destination.parent.mkdir(parents=True, exist_ok=True)
    partial = destination.with_name(f"{destination.name}.part")
    opener = build_opener(HttpsOnlyRedirectHandler())
    last_error: Exception | None = None

    for attempt in range(1, MAX_ATTEMPTS + 1):
        partial.unlink(missing_ok=True)
        try:
            request = Request(
                url,
                headers={
                    "Accept": "application/octet-stream",
                    "Connection": "close",
                    "User-Agent": "daily-ev-news-artifact-verifier/1",
                },
            )
            digest = hashlib.sha256()
            total_bytes = 0
            with opener.open(request, timeout=60) as response:
                if urlsplit(response.geturl()).scheme != "https":
                    raise URLError("refusing a non-HTTPS final download URL")

                content_length = response.headers.get("Content-Length")
                if content_length and int(content_length) > MAX_DOWNLOAD_BYTES:
                    raise ValueError("PlantUML download exceeds the size limit")

                with partial.open("xb") as output:
                    while chunk := response.read(CHUNK_SIZE):
                        total_bytes += len(chunk)
                        if total_bytes > MAX_DOWNLOAD_BYTES:
                            raise ValueError(
                                "PlantUML download exceeds the size limit"
                            )
                        digest.update(chunk)
                        output.write(chunk)

            if total_bytes == 0:
                raise ValueError("PlantUML download is empty")
            if digest.hexdigest() != expected_sha256:
                raise ValueError("PlantUML SHA-256 mismatch")

            verify_jar(partial, expected_sha256, expected_version)
            os.replace(partial, destination)
            return total_bytes
        except (HTTPError, URLError, TimeoutError, OSError, ValueError) as error:
            last_error = error
            partial.unlink(missing_ok=True)
            if attempt < MAX_ATTEMPTS:
                print(
                    f"PlantUML download attempt {attempt} failed: {error}; retrying",
                    file=sys.stderr,
                )
                time.sleep(min(attempt, 3))

    raise RuntimeError(
        f"PlantUML download failed after {MAX_ATTEMPTS} attempts: {last_error}"
    )


def main() -> int:
    args = parse_args()
    try:
        version, url, expected_sha256 = read_lock(args.lock)
        if args.verify_only:
            total_bytes = verify_jar(args.output, expected_sha256, version)
        else:
            print(f"downloading pinned PlantUML {version} with HTTPS/1.1")
            total_bytes = download(
                url,
                args.output,
                expected_sha256,
                version,
            )
        print(
            f"verified PlantUML {version}: {total_bytes} bytes, SHA-256 matches"
        )
    except (RuntimeError, ValueError) as error:
        print(error, file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
