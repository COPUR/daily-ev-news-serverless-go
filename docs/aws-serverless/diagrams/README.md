# AWS Serverless Diagram Catalogue

Status: Canonical proposed-target diagram sources

Last reviewed: 2026-09-01

PlantUML source is authoritative. SVG files under `rendered/` are generated
artifacts and must never be edited directly. These diagrams describe the
proposed Go/AWS target and migration path. Current Node/MongoDB diagrams remain
in the private origin repository and are intentionally not copied here.

| ID | View | Source | Render | Requirements covered |
| --- | --- | --- | --- | --- |
| DIA-001 | System context and legacy authority | [aws-system-context.puml](aws-system-context.puml) | [AwsServerlessSystemContext.svg](rendered/AwsServerlessSystemContext.svg) | USR-ARC-001, MIG-001, AI-002, SEC-EPDK-001 |
| DIA-002 | AWS containers/functions/data/eventing | [aws-containers.puml](aws-containers.puml) | [AwsServerlessContainers.svg](rendered/AwsServerlessContainers.svg) | USR-FN-001, DDD-002, DATA-001, UX-001 |
| DIA-003 | Accounts, Region, edge, release, and backup | [aws-deployment.puml](aws-deployment.puml) | [AwsServerlessDeployment.svg](rendered/AwsServerlessDeployment.svg) | SEC-001, USR-CICD-001, DR-001 |
| DIA-004 | Transactional outbox/inbox and recovery | [aws-event-flow.puml](aws-event-flow.puml) | [AwsServerlessEventFlow.svg](rendered/AwsServerlessEventFlow.svg) | DATA-001, DATA-002, EVT-001, EVT-004 |
| DIA-005 | DDD context map | [aws-domain-map.puml](aws-domain-map.puml) | [AwsServerlessDomainMap.svg](rendered/AwsServerlessDomainMap.svg) | USR-DDD-001, DDD-001..004 |
| DIA-006 | Security trust boundaries | [aws-security.puml](aws-security.puml) | [AwsServerlessSecurity.svg](rendered/AwsServerlessSecurity.svg) | SEC-001..004, AI-004..006 |
| DIA-007 | CI/CD immutable promotion and rollback | [aws-cicd.puml](aws-cicd.puml) | [AwsServerlessCicd.svg](rendered/AwsServerlessCicd.svg) | USR-CICD-001, CICD-001..004 |
| DIA-008 | Long-running pipeline/progress sequence | [aws-pipeline-sequence.puml](aws-pipeline-sequence.puml) | [AwsServerlessPipelineSequence.svg](rendered/AwsServerlessPipelineSequence.svg) | UX-001, EVT-001, DDD-004 |
| DIA-009 | Governed X publication sequence | [aws-publication-sequence.puml](aws-publication-sequence.puml) | [AwsServerlessPublicationSequence.svg](rendered/AwsServerlessPublicationSequence.svg) | SEC-PUB-001, AI-005 |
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
run in the recorded renderer environment. Gate G0 must pin the complete
JRE/font/Graphviz container before portable byte equality becomes a release
requirement; installing an unpinned CI package is not an acceptable workaround.
Until that container lands through an accepted Gate G0 ADR, CI freezes every
rendered SVG path; diagram output cannot change in a pull request.

## Change rule

A diagram change is complete only when:

1. The `.puml` source and matching named `@startuml` block agree.
2. PlantUML syntax passes with the pinned version.
3. The matching SVG is regenerated.
4. Local links and source/render parity pass.
5. Covered requirement, BOM, ADR, or contract references are updated.
6. The diagram still distinguishes current, shadow, cut-over, conditional, and
   deferred states accurately.
