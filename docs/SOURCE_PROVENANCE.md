# Source Provenance

Status: Export evidence for the initial architecture baseline

Export date: 2026-09-01

## Origin

- Source repository: `COPUR/daily-ev-news-agent` (private)
- Source base commit: `9185d5a2190cb0210b9e10d676f026ef552157b9`
- Export type: selected reviewed artifacts from a working tree based on that
  commit; the source working tree itself was not committed, reset, or pushed by
  this export.
- Integrity authority: the exact standalone content is identified by
  `ARTIFACT_MANIFEST.sha256` and the commit in this repository.
- Initial SVG renderer: PlantUML `1.2026.7`, Graphviz `15.1.1`, Java
  `26.0.2.1`, macOS `26.6.2`, and `arm64`. This records provenance but is not a
  portable renderer image. SVG declares the logical `sans-serif` family, but the
  resolved font package and hash were not captured. Gate G0 must pin the full
  JRE/font/Graphviz container before any rendered output changes.

## Included set

- The complete 29-file `docs/aws-serverless/` architecture package: eight
  architecture documents, one diagram catalogue, ten PlantUML sources, and ten
  rendered SVG outputs.
- `docs/GO_AWS_SERVERLESS_REPOSITORY_PLAN.md`.
- Read-only current-platform evidence snapshots:
  `docs/current-platform/API_CATALOGUE.md` and
  `docs/current-platform/CURRENT_DOMAIN_DATA_OWNERSHIP.md`.
- Standalone repository policy, verification scripts, CI, lock data, and
  integrity manifest created for this export.

The current-platform snapshots preserve source-path notation such as
`$REPO_ROOT/nodejs/...`; those paths refer to the origin repository at the base
commit and are evidence labels, not paths expected to exist here.

## Deliberately excluded

Application source, Git history from the source repository, runtime databases,
logs, APK/XAPK material, certificates, Postman credentials, `.env` files,
provider tokens, cloud credentials, generated runtime output, and unrelated
dirty-working-tree changes were not copied.

Future refreshes must identify their origin commit and evidence date, use a pull
request, preserve the status/authority boundary, rerun the pinned diagram tool,
and regenerate the integrity manifest.
