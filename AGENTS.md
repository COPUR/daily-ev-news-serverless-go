# Architecture Repository Working Rules

## Purpose

This is an architecture-and-evidence repository for a proposed Go-native AWS
serverless platform. It is not an implementation or deployment repository until
Gate G0 is explicitly approved and recorded.

## Boundaries

- Preserve the status vocabulary: Current, Proposed, Conditional, and Deferred.
- Do not describe proposed resources as deployed, production-ready, or
  authoritative.
- Keep the current Node.js/MongoDB platform authoritative until a named bounded
  context passes its own signed cutover gate.
- Do not add application code, AWS credentials, deployment workflows, provider
  tokens, certificates, APK material, production payloads, or live runtime data
  before Gate G0.
- Do not add a generic agent runtime, MCP server, autonomous infrastructure
  mutation, or direct model-provider integration without an approved ADR and
  product requirement.
- AI/model output is untrusted and advisory. It cannot authorize publishing,
  secrets, configuration, infrastructure, data migration, or other irreversible
  actions.
- EPDK access is authorized read-only integration only. Never copy APK identity,
  use a dummy certificate, imitate client identity, or bypass TLS/WAF controls.
- Use `provided.al2023`, `linux/arm64`, static `bootstrap`, and
  `CGO_ENABLED=0` as the proposed runtime vocabulary unless an accepted ADR
  changes the decision.
- Delivery semantics are at least once with idempotent effects. Never claim
  exactly-once delivery.
- Production edge wording is Regional API Gateway REST API with AWS WAF. Do not
  claim direct WAF association with API Gateway HTTP API.

## Artifact changes

1. Edit PlantUML source, never a generated SVG directly.
2. Regenerate the matching SVG with the pinned PlantUML version and record the
   known JRE, Graphviz, and OS renderer environment. The initial resolved font
   package was not captured, so do not claim portable reproduction.
3. Keep local Markdown links and source/render pairs complete.
4. Update requirements, BOM, ADR, or contract references affected by the change.
5. Run `scripts/verify_rendered_diagrams.sh` in the recorded renderer environment.
6. Run `python3 scripts/verify_artifacts.py --write-manifest` last.
7. Run `python3 scripts/verify_artifacts.py` and inspect the diff.

Do not weaken a check merely to make an invalid artifact pass. Changes to
security, authority, migration, IAM, identity, external publication, or model
capabilities require the named reviewers and evidence in the architecture plan.
Rendered SVG changes are frozen until an accepted Gate G0 ADR pins the complete
renderer image, including its JRE, Graphviz, and fonts, by immutable digest.
