# Source Provenance

Status: Export evidence for the initial architecture baseline and target-native
refactors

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
  resolved font package and hash were not captured. The architecture owner must
  accept WP-0.4's full JRE/font/Graphviz container before G0 and before any
  rendered output changes; those reviewed views then become G0 input.

## Included set

- The initial 29-file `docs/aws-serverless/` export: eight architecture
  documents, one diagram catalogue, ten PlantUML sources, and ten rendered SVG
  outputs. The target-native refactor below adds the ninth architecture document,
  and the WP-0.0 consolidation below adds six more documents, bringing the
  current package to 38 files without changing the frozen diagram or
  current-platform evidence.
- `docs/GO_AWS_SERVERLESS_REPOSITORY_PLAN.md`.
- Read-only current-platform evidence snapshots:
  `docs/current-platform/API_CATALOGUE.md` and
  `docs/current-platform/CURRENT_DOMAIN_DATA_OWNERSHIP.md`.
- Standalone repository policy, verification scripts, CI, lock data, and
  integrity manifest created for this export.

The current-platform snapshots preserve source-path notation such as
`$REPO_ROOT/nodejs/...`; those paths refer to the origin repository at the base
commit and are evidence labels, not paths expected to exist here.

## Subsequent target-native refactor

On 2026-09-01 the standalone target package was refactored to make pooled SaaS
tenancy a first-class proposed architecture. That work adds normative target
analysis and updates target documents only; it is not evidence extracted from
the origin application and does not claim the current platform is multi-tenant.
The two files under `docs/current-platform/` remain byte-unchanged provenance
snapshots. In particular, their legacy CPO “tenant” terminology denotes CPO
execution partitioning and is translated only in target migration design.

## WP-0.0 package consolidation

On 2026-09-07 the six documents drafted in the project workspace after the Pool
merge were added to `docs/aws-serverless/`: the architecture principles, the
non-functional requirements register, the development plan, the implementation
roadmap, the Media and Document Storage architecture (revision 2) and the
package review log. They are target analysis, not evidence extracted from the
origin application. Two extension documents were deliberately left out: the
superseded Tenancy foundation pointer and the Media storage package deltas
(revision 2); the deltas' BOM, traceability and diagram-catalogue rows remain
to be applied under WP-0.0 (see the review log). The same change added the ADR
directory (`docs/adr/`, records 0016–0020 as `Proposed`), the gate records
(`docs/gates/`, G0 `Not held`), and the pre-G0 boundary and ADR checks in
`scripts/verify_artifacts.py`. The ten frozen diagram pairs and the two
current-platform snapshots are byte-unchanged.

## Tenant access implementation plan

On 2026-09-08 the tenant access implementation plan was added to
`docs/aws-serverless/` (37 files). Its input is the current-platform API
catalogue evidence generated the same day from `COPUR/daily-ev-news-agent` at
`07fc717`; only route paths, scope names, topic names, collection names and
configuration keys were used, never values. The two frozen current-platform
snapshots are unchanged.

## Content and Editorial slice

On 2026-09-13 the Content and Editorial vertical slice was contributed as a
standalone Go module declaring this repository's module path, together with its
specification. The specification became
`docs/aws-serverless/INVARIANTS_AND_BOUNDARIES.md` (38 files), with its line
citations replaced by the symbols they named. The code is target analysis, not
evidence extracted from the origin application, and it is Proposed under the
ADR-0021 exception. The two frozen current-platform snapshots are unchanged.
## Source-only Pool use-case proposals

On 2026-09-02 an explicit architecture task added one proposal catalogue and
twenty-eight source-only Pool use-case PlantUML files, bringing the current
`docs/aws-serverless/` package to 59 files. They are new target-native analysis,
not source-application evidence. The files are isolated below
`diagrams/proposals/pool-use-cases/`, syntax-checked with the SHA-pinned
PlantUML JAR under its no-local-file/no-network `SANDBOX` profile, and
deliberately have no rendered SVG. The original ten
PlantUML/SVG pairs and both current-platform snapshots remain byte-unchanged.
This proposal lane does not fill the missing font/JRE/Graphviz container digest,
accept WP-0.4, or make DIA-011 through DIA-038 G0 evidence.

## Operator surfaces

On 2026-09-21 the nine operator-surface documents under
`docs/aws-serverless/operator-surfaces/` were added under ADR-0033 (Proposed),
bringing the current `docs/aws-serverless/` package to 76 files. Each is
derived from one bounded context's code on this repository's branch — its
transition table, routes, refusal set and grants — and from nothing in the
origin application. They are target analysis, not source-application
evidence, and not gate evidence. The ten PlantUML/SVG pairs, the proposal
lane and both current-platform snapshots remain byte-unchanged.

## News agent functional requirements

On 2026-09-21 `docs/aws-serverless/NEWS_AGENT_FUNCTIONAL_REQUIREMENTS.md` was
added, bringing the current `docs/aws-serverless/` package to 77 files. Unlike
the operator surfaces, it is **not** derived from this repository's code: it is
derived from the origin application's own records — its news agent installation
guide, its DDD/hexagonal consolidation plan, its EDA/DDD roadmap and backlog,
and its 48-collection domain data ownership catalogue — supplied by the
architecture owner.

It is therefore a refactoring of what the origin platform already does into
requirements this package can be gated against, and it says so in its own first
section. It records no behaviour of this repository as working that is not, and
it asserts no authority over the origin platform, which stays authoritative
until a signed cutover (P-02). The ten PlantUML/SVG pairs, the proposal lane and
both current-platform snapshots remain byte-unchanged.

## Deliberately excluded

Application source, Git history from the source repository, runtime databases,
logs, APK/XAPK material, certificates, Postman credentials, `.env` files,
provider tokens, cloud credentials, generated runtime output, and unrelated
dirty-working-tree changes were not copied.

Future refreshes must identify their origin commit and evidence date, use a pull
request, preserve the status/authority boundary, rerun the pinned diagram tool,
and regenerate the integrity manifest.
