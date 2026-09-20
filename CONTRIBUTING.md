# Contributing

This repository is a pre-G0 architecture baseline. Contributions improve the
decision package; they do not authorize implementation or deployment.

## Change workflow

1. Create a short-lived branch from `main`.
2. State the affected bounded context, requirement IDs, authority implications,
   tenant/platform scope, isolation and fairness impact, placement impact,
   cross-tenant failure modes, and evidence needed for acceptance.
3. Update the smallest coherent set of source documents.
4. Until pre-G0 WP-0.4 architecture-owner acceptance of the renderer ADR, keep
   the ten baseline `.puml`/SVG pairs byte-unchanged. An explicitly requested
   source-only Pool use-case proposal may be added only below
   `docs/aws-serverless/diagrams/proposals/pool-use-cases/`, with no SVG,
   external include/URI or claim of baseline evidence. Other new relationships
   remain labeled text/Mermaid. After renderer acceptance, change reviewed
   PlantUML source and regenerate matching SVG together; never hand-edit SVG.
5. Run `scripts/verify_proposed_plantuml.sh`; run controlled render verification
   in the recorded renderer environment when it is available.
6. Regenerate `ARTIFACT_MANIFEST.sha256` after all intentional changes.
7. Run `python3 scripts/verify_artifacts.py`, inspect the diff, and confirm the
   expected source/render policy result.
8. Open a pull request and obtain CODEOWNER approval. Direct pushes, force
   pushes, and branch deletion are not the intended workflow.

Every pull request description states, in this order (development plan §3.2):

1. Affected bounded context(s) and work package.
2. Requirement, NFR and principle IDs touched.
3. Authority implications: which writer, which scope, which epoch.
4. Failure modes introduced or changed and the fixtures that cover them.
5. Contract, persistence, IaC, IAM, alarm, runbook and cost impact, and every
   new infrastructure permission, secret, model, queue or bus topic.
6. Evidence needed for acceptance and where it will be stored.
7. Confirmation that the narrowest relevant checks ran first, then the full
   local verification, before the pull request was opened.

Decision records go in `docs/adr/` from `docs/adr/template.md`, numbered from
`main` after rebasing and indexed in `docs/adr/README.md`. Gate outcomes are
recorded only in `docs/gates/`; G0 approval there is the sole act that lifts
the pre-G0 boundary enforced by `scripts/verify_artifacts.py`.

Architecture decisions that change runtime, Region, accounts, edge type,
identity, data authority, event delivery, AI authority, recovery targets, or
migration strategy require an ADR and the appropriate gate approval.
Activating a new pooled cell or silo likewise requires measured thresholds, an
accepted placement/fencing ADR, and Tenant A/Tenant B/platform-scope fixtures.

Rendered SVG changes are blocked until the architecture owner accepts WP-0.4's
renderer-container ADR and immutable JRE/Graphviz/font image digest before G0.
Reviewed current views then become G0 input; hand-edited output is never accepted.
Source-only proposal syntax validation does not waive that block.

Do not include credentials, tokens, private keys, certificate material, copied
APK identity, production records, or unredacted model/provider payloads.

## Running the hygiene gate before each commit

`make hooks` points `core.hooksPath` at `tools/githooks`, so `repocheck` runs
before every commit; `make hooks-off` undoes it and `git commit --no-verify`
skips it once. It is opt-in because it writes to your git config, and it is a
convenience rather than an authority — `make verify-fast` runs the same gate and
CI runs it again on a clean clone. Nothing the hook reports is gate evidence.

It earns its place on the findings nothing else surfaces. A desktop file sync
tool that duplicates a `.go` file announces itself, because the build stops. One
that leaves an empty `* 2` directory announces nothing: git names no empty
directory, so `git status` stays quiet, and a directory name has no extension,
so a `* 2.*` search misses it. Twenty-three of those sat in this repository
until `repocheck` was pointed at the working copy.
