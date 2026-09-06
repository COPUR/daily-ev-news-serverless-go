# AWS Serverless Diagram Catalogue

Status: Frozen pre-tenancy proposed-target diagram baseline plus isolated,
source-only Pool use-case proposals pending the renderer-container ADR
Status: Frozen pre-tenancy proposed-target diagram baseline; pooled-tenancy
detail is source-only pending the renderer-container ADR

Last reviewed: 2026-09-02

PlantUML source is authoritative only for its paired frozen SVG provenance; it
is not the normative post-pool architecture text. SVG files under `rendered/`
are generated artifacts and must never be edited directly. The frozen set
predates Pool recovery-safety refinements. `POOL_MULTI_TENANT_ARCHITECTURE.md`,
`SOLUTION_ARCHITECTURE.md`, `DOMAIN_AND_INTEGRATION_ARCHITECTURE.md`, the BOM and
CI/CD text control wherever a view omits ORG-11, Q-30/31, FN-WRK-26..28,
DATA-20, SEC-32/33 or receipt-before-effect behavior. Current Node/MongoDB
diagrams remain in the private origin repository and are intentionally absent.

| ID | View | Source | Render | Requirements covered |
| --- | --- | --- | --- | --- |
| DIA-001 | System context and legacy authority | [aws-system-context.puml](aws-system-context.puml) | [AwsServerlessSystemContext.svg](rendered/AwsServerlessSystemContext.svg) | USR-ARC-001, MIG-001, AI-002, SEC-EPDK-001 |
| DIA-002 | AWS containers/functions/data/eventing | [aws-containers.puml](aws-containers.puml) | [AwsServerlessContainers.svg](rendered/AwsServerlessContainers.svg) | USR-FN-001, DDD-002, DATA-001, UX-001 |
| DIA-003 | Frozen pre-recovery-safety accounts/Region view; omits ORG-11 | [aws-deployment.puml](aws-deployment.puml) | [AwsServerlessDeployment.svg](rendered/AwsServerlessDeployment.svg) | Historical context only; account table/BOM controls SEC-001 and DR-001 |
| DIA-004 | Transactional outbox/inbox and recovery | [aws-event-flow.puml](aws-event-flow.puml) | [AwsServerlessEventFlow.svg](rendered/AwsServerlessEventFlow.svg) | DATA-001, DATA-002, EVT-001, EVT-004 |
| DIA-005 | Frozen pre-tenancy DDD context map | [aws-domain-map.puml](aws-domain-map.puml) | [AwsServerlessDomainMap.svg](rendered/AwsServerlessDomainMap.svg) | Historical context only; not current evidence for USR-DDD-001, DDD-001..004 or TEN-* |
| DIA-006 | Frozen pre-recovery-safety/object-sandbox security boundaries; omits ORG-11, Q-30/31, SEC-32/33 and the current hostile-parser trust split | [aws-security.puml](aws-security.puml) | [AwsServerlessSecurity.svg](rendered/AwsServerlessSecurity.svg) | Historical context only; Security/Solution/BOM text controls SEC-001..004, SEC-OBJ-001 and AI-004..006 |
| DIA-007 | Frozen pre-cross-account safety rollout CI/CD view | [aws-cicd.puml](aws-cicd.puml) | [AwsServerlessCicd.svg](rendered/AwsServerlessCicd.svg) | Historical context only; CI/CD ordered ORG-11/source text controls CICD-001..004 |
| DIA-008 | Long-running pipeline/progress sequence | [aws-pipeline-sequence.puml](aws-pipeline-sequence.puml) | [AwsServerlessPipelineSequence.svg](rendered/AwsServerlessPipelineSequence.svg) | UX-001, EVT-001, DDD-004 |
| DIA-009 | Frozen pre-safety-receipt X sequence; omits Q-30→S3-02/DATA-20/SEC-32→Q-31 and DATA-19 pre-provider checkpoint | [aws-publication-sequence.puml](aws-publication-sequence.puml) | [AwsServerlessPublicationSequence.svg](rendered/AwsServerlessPublicationSequence.svg) | Historical context only; Solution/Pool/Domain/BOM text controls SEC-PUB-001 and AI-005 |
| DIA-010 | Context cutover, fencing, and rollback | [aws-cutover-recovery.puml](aws-cutover-recovery.puml) | [AwsServerlessCutoverRecovery.svg](rendered/AwsServerlessCutoverRecovery.svg) | MIG-001..003, DR-001 |

## Render and validate

From the repository root:

```bash
python3 scripts/verify_artifacts.py
scripts/verify_rendered_diagrams.sh
```

This repository pins the PlantUML JAR and SHA-256 in `tools.lock.json`. The
portable CI gate decodes the `plantuml-src` provenance embedded in every SVG and
requires it to match the normalized authoritative `.puml` source exactly. It
also XML-parses every SVG, rejects active elements/event handlers/external loads,
and checks the embedded PlantUML version, source/render file set, local links,
and manifest without AWS or deployment credentials. This is source-provenance
and SVG-safety validation, not visual or byte-render equivalence.

`scripts/verify_rendered_diagrams.sh` additionally renders into a clean temporary
directory and compares every SVG byte-for-byte. PlantUML delegates graph layout
and font metrics to Graphviz/JRE/OS dependencies, so that stronger command must
run in the recorded renderer environment. During WP-0.4, the architecture owner
must accept the complete JRE/font/Graphviz renderer-container ADR before current
views are generated; those reviewed views become G0 input, and G0 ratifies the
full baseline rather than first authorizing its renderer. Installing an unpinned
CI package is not an acceptable workaround. Until that pre-G0 ADR lands, CI
freezes all ten root PlantUML/SVG pairs on pull requests and pushes to `main`;
the baseline source or output cannot change through either trigger.

The normative pooled-tenancy detail is currently the source-only Mermaid view in
[Pool multi-tenant architecture](../POOL_MULTI_TENANT_ARCHITECTURE.md). DIA-001
through DIA-010 predate that decision and are not evidence of tenant isolation.
The separately validated
[Pool use-case proposal catalogue](proposals/pool-use-cases/README.md) owns
DIA-011 through DIA-038. Those 28 `.puml` files are syntax-checked source only:
they have no SVG, do not alter the ten frozen pairs, and are not G0/render
evidence. Their explicit addition does not accept WP-0.4 or authorize AWS work.
After the renderer-container gate, their next coordinated source/render revision
must show trusted tenant context, pooled scope-qualified resources, fair queues,
Tenant Management/Placement, tenant-safe cutover/recovery, and Conditional Silo
placement, covering TEN-001 through TEN-010.
CI package is not an acceptable workaround. Until that pre-G0 ADR lands, CI freezes every
rendered SVG path; diagram output cannot change in a pull request.

The normative pooled-tenancy detail is currently the source-only Mermaid view in
[Pool multi-tenant architecture](../POOL_MULTI_TENANT_ARCHITECTURE.md). DIA-001
through DIA-010 predate that decision and are not evidence of tenant isolation.
After the renderer-container gate, their next coordinated source/render revision
must show trusted tenant context, pooled scope-qualified resources, fair queues,
Tenant Management/Placement, tenant-safe cutover/recovery, and Conditional Silo
placement, covering TEN-001 through TEN-010.

## Change rule

A diagram change is complete only when:

1. The `.puml` source and matching named `@startuml` block agree.
2. PlantUML syntax passes with the pinned version.
3. The matching SVG is regenerated.
4. Local links and source/render parity pass.
5. Covered requirement, BOM, ADR, or contract references are updated.
6. The diagram still distinguishes current, shadow, cut-over, conditional, and
   deferred states accurately.

Before renderer-container acceptance, proposal changes are complete only when
the frozen pair diff is empty, the proposal catalogue has one sequence and one
domain/state view for every declared use case, no proposal SVG/include/URI
exists, and both `scripts/verify_proposed_plantuml.sh` and the artifact verifier
pass. Promotion to a rendered baseline remains a separate WP-0.4/WP-0.7 review.
