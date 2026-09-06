# Architecture Repository Working Rules

## Purpose

This is an architecture-and-evidence repository for a proposed Go-native AWS
serverless platform. It is not an implementation or deployment repository until
Gate G0 is explicitly approved and recorded.

## Boundaries

- Preserve the status vocabulary: Current, Proposed, Conditional, and Deferred.
- Do not describe proposed resources as deployed, production-ready, or
  authoritative.
- Keep the current Node.js/MongoDB platform authoritative for a binding until its
  named tenant/platform scope cohort and bounded context pass a signed cutover
  gate.
- Pool is the default proposed tenant-isolation model. Tenant-member routes
  derive an immutable, request-local `TenantContext` from verified identity and
  server-side membership. Bootstrap routes use exact-subject `ActorContext`
  only. A separately granted platform-admin adapter may resolve and audit an
  explicit tenant target through Tenant Management; a raw body/path/query/header
  value, object key, model output, or missing/default context never grants
  authority.
- Tenant-owned ports, keys, GSIs, object references, cache entries, commands,
  events, inbox/outbox claims, model tasks, audit and usage evidence must carry
  an opaque `TenantId`. Platform data uses an explicit `PlatformScope`, never a
  magic tenant such as `global`.
- Every behavioral boundary change needs Tenant A, Tenant B, and platform-scope
  positive/negative fixtures. A silo or new cell is Conditional on a measured
  trigger, placement/fencing ADR, reconciliation, and rollback evidence.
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
- Legacy CPO `tenantId` and `/pipeline/tenants/run` describe CPO execution
  partitioning, not SaaS tenancy. Target architecture calls this a CPO execution
  shard and never maps it to `TenantId`.

## Artifact changes

1. Until the architecture owner accepts WP-0.4's pinned renderer-container ADR
   before G0, keep the ten baseline PlantUML/rendered SVG paths byte-unchanged.
   A user-explicit architecture task may add self-contained, source-only
   proposals only under
   `docs/aws-serverless/diagrams/proposals/pool-use-cases/`; every proposal is
   marked non-evidentiary, has no SVG, external include, URI or generated
   output, and passes the pinned-JAR syntax-only gate. Other essential new
   relationships remain clearly labeled text/Mermaid with manual review.
2. Source-only proposals do not accept the renderer ADR, update the frozen
   baseline, or become G0 evidence. After the renderer-container ADR is accepted,
   edit reviewed PlantUML source, never a
   before G0, do not change PlantUML/rendered SVG paths; use a clearly labeled
   source-only text/Mermaid view and manual review for essential new detail.
2. After the renderer-container ADR is accepted, edit PlantUML source, never a
   generated SVG directly, and regenerate the matching SVG with the pinned
   PlantUML/JRE/Graphviz/font image digest.
3. Keep local Markdown links and source/render pairs complete.
4. Update requirements, BOM, ADR, or contract references affected by the change.
5. Run `scripts/verify_proposed_plantuml.sh` for source-only proposal syntax.
6. Run `scripts/verify_rendered_diagrams.sh` in the recorded renderer environment.
7. Run `python3 scripts/verify_artifacts.py --write-manifest` last.
8. Run `python3 scripts/verify_artifacts.py` and inspect the diff.

Do not weaken a check merely to make an invalid artifact pass. Changes to
security, authority, migration, IAM, identity, external publication, or model
capabilities require the named reviewers and evidence in the architecture plan.
Rendered SVG changes are frozen until pre-G0 WP-0.4 architecture-owner
acceptance pins the complete renderer image by immutable digest; reviewed
current views then become G0 input and G0 ratifies the baseline.
