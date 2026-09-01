# Contributing

This repository is a pre-G0 architecture baseline. Contributions improve the
decision package; they do not authorize implementation or deployment.

## Change workflow

1. Create a short-lived branch from `main`.
2. State the affected bounded context, requirement IDs, authority implications,
   failure modes, and evidence needed for acceptance.
3. Update the smallest coherent set of source documents.
4. Regenerate derived diagrams; never hand-edit SVG output.
5. Run both repository verification commands from the root.
6. Regenerate `ARTIFACT_MANIFEST.sha256` after all changes.
7. Open a pull request and obtain CODEOWNER approval. Direct pushes, force
   pushes, and branch deletion are not the intended workflow.

Architecture decisions that change runtime, Region, accounts, edge type,
identity, data authority, event delivery, AI authority, recovery targets, or
migration strategy require an ADR and the appropriate gate approval.

Before Gate G0, rendered SVG changes are blocked. A diagram-source change that
requires a new render must wait for the accepted renderer-container ADR and its
immutable JRE/Graphviz/font image digest; hand-edited output is never accepted.

Do not include credentials, tokens, private keys, certificate material, copied
APK identity, production records, or unredacted model/provider payloads.
