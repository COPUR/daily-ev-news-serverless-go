#!/bin/sh
set -eu

repository_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
lock_file="$repository_root/tools.lock.json"
source_dir="$repository_root/docs/aws-serverless/diagrams"
rendered_dir="$source_dir/rendered"

plantuml_version=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["tools"]["plantuml"]["version"])' "$lock_file")
plantuml_url=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["tools"]["plantuml"]["url"])' "$lock_file")
plantuml_sha256=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["tools"]["plantuml"]["sha256"])' "$lock_file")
graphviz_version=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["tools"]["initialRenderEnvironment"]["graphviz"])' "$lock_file")
java_version=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["tools"]["initialRenderEnvironment"]["java"])' "$lock_file")
expected_os=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["tools"]["initialRenderEnvironment"]["os"])' "$lock_file")
expected_architecture=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["tools"]["initialRenderEnvironment"]["architecture"])' "$lock_file")

if ! command -v java >/dev/null 2>&1 || ! command -v dot >/dev/null 2>&1; then
  echo "the recorded Java and Graphviz renderer tools are required" >&2
  exit 1
fi

java_output=$(java -version 2>&1)
graphviz_output=$(dot -V 2>&1)
case "$java_output" in
  *"$java_version"*) ;;
  *)
    echo "Java version differs from the recorded renderer environment" >&2
    exit 1
    ;;
esac
case "$graphviz_output" in
  *"graphviz version $graphviz_version"*) ;;
  *)
    echo "Graphviz version differs from the recorded renderer environment" >&2
    exit 1
    ;;
esac

current_architecture=$(uname -m)
if [ "$(uname -s)" = "Darwin" ]; then
  current_os="macOS $(sw_vers -productVersion)"
else
  current_os=$(uname -s)
fi
if [ "$current_os" != "$expected_os" ] || [ "$current_architecture" != "$expected_architecture" ]; then
  echo "OS or architecture differs from the recorded renderer environment" >&2
  exit 1
fi

temporary_dir=$(mktemp -d "${TMPDIR:-/tmp}/daily-ev-news-plantuml.XXXXXX")
trap 'rm -rf "$temporary_dir"' EXIT HUP INT TERM

if [ "${PLANTUML_JAR:-}" ]; then
  plantuml_jar=$PLANTUML_JAR
else
  plantuml_jar="$temporary_dir/plantuml.jar"
  curl --proto '=https' --tlsv1.2 --http1.1 --fail --location --silent \
    --show-error --retry 5 --retry-all-errors --output "$plantuml_jar" \
    "$plantuml_url"
fi

if [ ! -f "$plantuml_jar" ]; then
  echo "PlantUML JAR not found: $plantuml_jar" >&2
  exit 1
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

PLANTUML_JAR="$plantuml_jar" sh "$repository_root/scripts/verify_proposed_plantuml.sh"

mkdir -p "$temporary_dir/source"
cp "$source_dir"/*.puml "$temporary_dir/source/"

java -Djava.awt.headless=true -jar "$plantuml_jar" \
  -checkonly "$temporary_dir/source"/*.puml
java -Djava.awt.headless=true -jar "$plantuml_jar" \
  -tsvg "$temporary_dir/source"/*.puml

find "$temporary_dir/source" -maxdepth 1 -type f -name '*.svg' \
  -exec basename {} \; | LC_ALL=C sort >"$temporary_dir/fresh-names"
find "$rendered_dir" -maxdepth 1 -type f -name '*.svg' \
  -exec basename {} \; | LC_ALL=C sort >"$temporary_dir/tracked-names"

if ! cmp -s "$temporary_dir/fresh-names" "$temporary_dir/tracked-names"; then
  echo "PlantUML source/render file sets differ" >&2
  diff -u "$temporary_dir/tracked-names" "$temporary_dir/fresh-names" >&2 || true
  exit 1
fi

while IFS= read -r name; do
  if ! cmp -s "$temporary_dir/source/$name" "$rendered_dir/$name"; then
    echo "stale rendered diagram: $name" >&2
    exit 1
  fi
done <"$temporary_dir/tracked-names"

echo "render verification passed: 10 frozen diagrams, PlantUML $plantuml_version"
