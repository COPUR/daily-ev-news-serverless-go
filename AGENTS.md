# Architecture Repository Working Rules

## Purpose

This is an architecture-and-evidence repository for a proposed Go-native AWS
serverless platform. It is not an implementation or deployment repository until
Gate G0 is explicitly approved and recorded in `docs/gates/G0.md`.
`scripts/verify_artifacts.py` enforces that boundary mechanically in two
tiers. The code tier (Go sources, module identity, Makefile, `internal/`,
`tools/`, `test/`, `cmd/`) is closed unless the gate record carries the
owner's `Implementation exception: Granted` section (ADR-0021). The cloud
tier (AWS credentials, OIDC, infrastructure templates, deployment workflows,
credential and APK material) stays closed until the record reads
`Status: Approved`. Code written under the exception is Proposed and has no
authority.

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
- Do not add AWS credentials, deployment workflows, provider tokens,
  certificates, APK material, production payloads, or live runtime data before
  Gate G0. Application code is permitted only within the scope of the owner's
  recorded implementation exception in `docs/gates/G0.md`; it must pass
  `make verify` (format, vet, unit and race tests, `archcheck`, `repocheck`,
  tidy, coverage, fuzz, tenant-isolation, Arm64 cross-compile, the Python
  script tests, docs).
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

## Skills

Twelve project skills under `.claude/skills/` carry these rules into every
Claude Code session. Seven are technical and governance skills:
`ev-architecture-principles` (P-01..P-32 applied to
design and review), `ev-scope-first-go` (Go-on-Lambda and scope-first coding
standards, fixtures, `make verify`), `ev-change-governance` (pre-G0 boundary,
ADRs, gates, naming, pull-request sequence), `ev-dependency-admission`
(inventory in `tools/config/dependency-inventory.json`),
`ev-hexagonal-boundaries` (ports, adapters, aggregate purity, named
prohibitions in `tools/config/architecture-boundaries.json`),
`ev-architecture-audit` (drift audit procedure and report) and
`ev-source-policy-acquisition` (compliance-first connectors and enablement
records).

Three carry the business and design knowledge those rules serve:
`ev-newsroom-domain-map` (what each bounded context is for, its ubiquitous
language and aggregates, and which context owns a given fact, with a
reference file per context), `ev-ddd-context-design` (how a boundary is
derived, classified and validated before code exists) and
`ev-multi-agent-ownership` (how several agents or sessions divide work along
context boundaries without colliding on the shared kernel, contracts,
identifier allocation or the manifest).

Two carry the cloud and SaaS reasoning those choices sit inside:
`ev-aws-well-architected` (how a design is reviewed against this package's
own NFRs, SLOs and gates rather than generic best practice, and which
landing-zone controls will later accept or reject the infrastructure) and
`ev-saas-tenancy-models` (how an isolation model is chosen, defended and
revisited, and where external SaaS material is superseded here).

They point at the authoritative documents rather than restating
them; a rule change is made in the document first and the skill second.

## Model routing

Each agent in `.claude/agents/` names the model it runs on in its `model:`
field, so a subagent call costs what its lane needs rather than what the
calling session runs on. The rule: a lane runs on `opus` when its output is a
ruling that no mechanical check verifies (requirement intake, fact ownership,
data authority and cutover); it runs on `sonnet` when `make verify`,
`archcheck`, `tracecheck` or `verify_artifacts.py` checks what it produces, or
when it collates rather than decides (planning, status, test design, surface
derivation, CI triage).

| Agent | Model | Task type |
| --- | --- | --- |
| `ev-business-architect` | opus | Requirements: intake, capability disposition, ownership rulings |
| `ev-data-architect` | opus | Data authority, keys, migration and cutover safety |
| `ev-project-manager` | sonnet | Planning: sequence, batching, dispatch, status |
| `ev-technology-architect` | sonnet | BOM rows, NFRs, quotas, cost worksheets |
| `ev-application-architect` | sonnet | Seams, ports and adapters, `archcheck` findings |
| `ev-sre-devsecops` | sonnet | CI triage, manifest, supply chain, runbooks |
| `ev-test-engineer` | sonnet | Test requirements, fixtures, coverage |
| `ev-ux-researcher`, `ev-ui-designer` | sonnet | Operator surfaces derived from the code |

A `sonnet` lane hands a question back to its caller, naming the `opus` lane,
when the answer would be a ruling of that kind. A plan batches `opus` work per
bounded context so one session reads the context once. Changing a lane's model
is a reviewed pull request to its agent file and this table together.

## Working rules

- Read `AGENTS.md`, the [architecture principles](docs/aws-serverless/ARCHITECTURE_PRINCIPLES.md)
  (cite `P-nn`), the accepted ADRs in `docs/adr/` and the affected package
  document before changing anything; a change that conflicts with a principle
  needs an ADR or a principle amendment in the same pull request.
- One pull request is one reviewable change to the smallest coherent set of
  source documents; it never spans two bounded contexts' authority.
- Thresholds, limits and numeric targets are written down before the
  measurement that uses them (P-04); a number chosen after results are visible
  voids the evidence.
- Allocate requirement, BOM, DIA and ADR identifiers from `main` after
  rebasing; never reuse or renumber an allocated identifier.
- When a defect or review finding repeats, add a check, fixture or guide rather
  than a reminder (repeated-failure rule).
- Report progress as gate evidence accepted, never as percentage complete or
  calendar burn-down.

## Change checklist

Before opening a pull request, confirm each item in the description:

1. Affected bounded context(s), work package and requirement/NFR/principle IDs.
2. Authority implications: writer, scope, epoch; tenant/platform scope stated.
3. Failure modes introduced or changed, and the Tenant A / Tenant B / platform
   positive and negative fixtures that will cover them.
4. Contract, persistence, IaC, IAM, alarm, runbook and cost impact; every new
   permission, secret, model, queue or bus topic named explicitly.
5. Evidence needed for acceptance and where it will be stored.
6. `python3 scripts/verify_artifacts.py` passes and the manifest was
   regenerated last; the rendered-output freeze was not touched.
7. No credential, token, certificate, APK material, production record or
   unredacted model payload is included.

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
   baseline, or become G0 evidence.
3. After the renderer-container ADR is accepted, edit PlantUML source, never a
   generated SVG directly, and regenerate the matching SVG with the pinned
   PlantUML/JRE/Graphviz/font image digest.
4. Keep local Markdown links and source/render pairs complete.
5. Update requirements, BOM, ADR, or contract references affected by the change.
6. Run `scripts/verify_proposed_plantuml.sh` for source-only proposal syntax.
7. Run `scripts/verify_rendered_diagrams.sh` in the recorded renderer environment.
8. Run `python3 scripts/verify_artifacts.py --write-manifest` last. It writes
   only when there are no errors, so content the verifier refuses stops the
   regeneration instead of being pinned. When a file that is not text stops it,
   delete the file; do not re-run the flag, which refuses with it. If the
   content genuinely belongs, add its path and reason to the `exceptions` list
   in `tools/config/committed-content.json`, which `tools/repocheck` reads too
   — a reviewed change, and never available to a compiled executable. A
   build output `git check-ignore` matches and git does not track is exempt and
   does not trip it.
9. Run `python3 scripts/verify_artifacts.py` and inspect the diff.

Do not weaken a check merely to make an invalid artifact pass. Changes to
security, authority, migration, IAM, identity, external publication, or model
capabilities require the named reviewers and evidence in the architecture plan.
Rendered SVG changes are frozen until pre-G0 WP-0.4 architecture-owner
acceptance pins the complete renderer image by immutable digest; reviewed
current views then become G0 input and G0 ratifies the baseline.
