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
4. Until pre-G0 WP-0.4 architecture-owner acceptance of the renderer ADR, do not
   change `.puml` or rendered SVG paths; use a clearly labeled,
   manually reviewed source-only text/Mermaid view when a new relationship is
   essential. After the renderer ADR is accepted, change PlantUML source and
   regenerate matching SVG together; never hand-edit SVG output.
5. Run the controlled diagram verification in the recorded renderer environment.
6. Regenerate `ARTIFACT_MANIFEST.sha256` after all intentional changes.
7. Run `python3 scripts/verify_artifacts.py`, inspect the diff, and confirm the
   expected source/render policy result.
8. Open a pull request and obtain CODEOWNER approval. Direct pushes, force
   pushes, and branch deletion are not the intended workflow.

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
