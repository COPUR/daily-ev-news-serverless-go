#!/bin/sh
set -eu

repository_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
lock_file="$repository_root/tools.lock.json"
proposal_dir="$repository_root/docs/aws-serverless/diagrams/proposals/pool-use-cases"

plantuml_version=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["tools"]["plantuml"]["version"])' "$lock_file")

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
  python3 "$repository_root/scripts/download_pinned_plantuml.py" \
    --lock "$lock_file" --output "$plantuml_jar" --verify-only
else
  plantuml_jar="$temporary_dir/plantuml.jar"
  python3 "$repository_root/scripts/download_pinned_plantuml.py" \
    --lock "$lock_file" --output "$plantuml_jar"
fi

mkdir -p "$temporary_dir/source"
cp "$proposal_dir"/*.puml "$temporary_dir/source/"
echo "checking syntax for $proposal_count source-only diagrams"
java -Djava.awt.headless=true -jar "$plantuml_jar" \
  --check-syntax "$temporary_dir/source"/*.puml

echo "proposal syntax verification passed: 28 source-only diagrams, PlantUML $plantuml_version"
