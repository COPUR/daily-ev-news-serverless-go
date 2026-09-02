#!/bin/sh
set -eu

repository_root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
lock_file="$repository_root/tools.lock.json"
source_dir="$repository_root/docs/aws-serverless/diagrams"
rendered_dir="$source_dir/rendered"

plantuml_version=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["tools"]["plantuml"]["version"])' "$lock_file")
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
  python3 "$repository_root/scripts/download_pinned_plantuml.py" \
    --lock "$lock_file" --output "$plantuml_jar" --verify-only
else
  plantuml_jar="$temporary_dir/plantuml.jar"
  python3 "$repository_root/scripts/download_pinned_plantuml.py" \
    --lock "$lock_file" --output "$plantuml_jar"
fi

if [ ! -f "$plantuml_jar" ]; then
  echo "PlantUML JAR not found: $plantuml_jar" >&2
  exit 1
fi

PLANTUML_JAR="$plantuml_jar" sh "$repository_root/scripts/verify_proposed_plantuml.sh"

mkdir -p "$temporary_dir/source"
cp "$source_dir"/*.puml "$temporary_dir/source/"

java -Djava.awt.headless=true -jar "$plantuml_jar" \
  --check-syntax "$temporary_dir/source"/*.puml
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
