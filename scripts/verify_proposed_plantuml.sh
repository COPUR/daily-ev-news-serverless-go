#!/bin/sh
set -eu

repository_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
lock_file="$repository_root/tools.lock.json"
proposal_dir="$repository_root/docs/aws-serverless/diagrams/proposals/pool-use-cases"

plantuml_version=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["tools"]["plantuml"]["version"])' "$lock_file")
plantuml_url=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["tools"]["plantuml"]["url"])' "$lock_file")
plantuml_sha256=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["tools"]["plantuml"]["sha256"])' "$lock_file")

if ! command -v java >/dev/null 2>&1; then
  echo "Java is required for PlantUML proposal syntax validation" >&2
  exit 1
fi

# PlantUML 1.2026.x names its deny-local-file-and-network profile SANDBOX.
# Set it explicitly because proposal sources are pull-request-authored input.
export PLANTUML_SECURITY_PROFILE=SANDBOX

proposal_count=$(find "$proposal_dir" -maxdepth 1 -type f -name '*.puml' | wc -l | tr -d ' ')
if [ "$proposal_count" != "28" ]; then
  echo "expected 28 source-only Pool use-case PlantUML files, found $proposal_count" >&2
  exit 1
fi

temporary_dir=$(mktemp -d "${TMPDIR:-/tmp}/daily-ev-news-plantuml-proposals.XXXXXX")
trap 'rm -rf "$temporary_dir"' EXIT HUP INT TERM

if [ "${PLANTUML_JAR:-}" ]; then
  plantuml_jar=$PLANTUML_JAR
else
  plantuml_jar="$temporary_dir/plantuml.jar"
  curl --proto '=https' --tlsv1.2 --http1.1 --fail --location --silent \
    --show-error --retry 5 --retry-all-errors --output "$plantuml_jar" \
    "$plantuml_url"
fi

if command -v sha256sum >/dev/null 2>&1; then
  actual_sha256=$(sha256sum "$plantuml_jar" | awk '{print $1}')
elif command -v shasum >/dev/null 2>&1; then
  actual_sha256=$(shasum -a 256 "$plantuml_jar" | awk '{print $1}')
else
  echo "sha256sum or shasum is required" >&2
  exit 1
fi

if [ "$actual_sha256" != "$plantuml_sha256" ]; then
  echo "PlantUML SHA-256 mismatch" >&2
  exit 1
fi

version_output=$(java -Djava.awt.headless=true -jar "$plantuml_jar" -version)
case "$version_output" in
  *"PlantUML version $plantuml_version"*) ;;
  *)
    echo "PlantUML version does not match tools.lock.json" >&2
    exit 1
    ;;
esac

mkdir -p "$temporary_dir/source"
cp "$proposal_dir"/*.puml "$temporary_dir/source/"
java -Djava.awt.headless=true -jar "$plantuml_jar" \
  -checkonly "$temporary_dir/source"/*.puml

echo "proposal syntax verification passed: 28 source-only diagrams, PlantUML $plantuml_version"
