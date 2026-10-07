---
name: ev-change-governance
description: The change process for the daily-ev-news-serverless-go repository - the pre-G0 boundary and the owner implementation exception, ADR authoring and numbering, gate records, branch and identifier naming, status vocabulary, the pull-request description checklist, and the artifact verification and manifest sequence. Use this whenever you create a branch, commit, or pull request here, add or edit any Markdown under docs/, write or update an ADR, touch a diagram, change scripts/verify_artifacts.py or a workflow, allocate a requirement/BOM/DIA/ADR ID, or the user asks what is allowed before G0, how to record a decision, or how to get a change accepted.
---

# Change governance for this repository

Authoritative sources: `AGENTS.md` (working rules, change checklist, artifact
rules), `CONTRIBUTING.md`, `docs/NAMING_AND_GUARDRAILS.md`,
`docs/aws-serverless/DEVELOPMENT_PLAN.md` sections 3 and 4,
`docs/adr/README.md` and `docs/gates/README.md`. Read the matching section
before acting; this skill only orders the steps and names the traps.

## The boundary

The repository is pre-G0. `scripts/verify_artifacts.py` refuses to manifest
anything that is not text — a compiled executable, or a payload behind a text
header — because a manifest that pins one is not ignoring it but guaranteeing
it belongs. When that refusal fires the remedy is to delete the file, not to
re-run `--write-manifest`, which refuses with it. A build output git would
refuse to commit does not trip it: the walk exempts what `git check-ignore`
matches and git does not already track, so a stray `./archcheck` or anything
under `build/` is left alone. When the content genuinely belongs, its path goes
in the `exceptions` list of `tools/config/committed-content.json`, with its
reason, which a reviewer sees and which never admits a compiled executable. That
file is the one definition both this script and `tools/repocheck` read, so
neither gate can drift from the other (N-47). `AGENTS.md` step 8 and `README.md` carry the same
remedy; they are authoritative and this restates them. It also enforces two
tiers from `docs/gates/G0.md`:

- Code tier (Go sources, `go.mod`, Makefile, `internal/`, `tools/`, `test/`,
  `cmd/`) is open only while the record carries the owner's
  `Implementation exception: Granted` section (ADR-0021). Code written under
  it is Proposed, has no authority and is not gate evidence.
- Cloud tier (AWS credentials, OIDC, SAM/CloudFormation/Terraform templates,
  deployment or promotion workflows, credential, certificate or APK files)
  stays locked until the record reads `Status: Approved` with every evidence
  row accepted and every sign-off filled.

Never fabricate a gate outcome or widen the exception in prose. If a task
needs the cloud tier, say so and stop at the boundary; the owner records G0.

## Sequence for any change

1. Branch from `main`: `<prefix>/<lower-kebab-slug>` with prefix in
   `feature bugfix hotfix release chore docs refactor test codex claude
   dependabot infra contract ci adr`; start the slug with the bounded-context
   shorthand where one applies (`tools/repocheck` enforces this). `codex/` and
   `claude/` are the coding-agent prefixes; neither carries authority of its
   own.
2. State up front: bounded context and work package, requirement/NFR/principle
   IDs, authority implication (writer, scope, epoch), failure modes and the
   fixtures covering them, every new permission, secret, model, queue or bus
   topic, and where the evidence will be stored.
3. Change the smallest coherent set of source documents or packages. One pull
   request never spans two bounded contexts' authority. Generated files
   (contracts, renders, manifests) change with their source.
4. Allocate IDs (`REQ`, BOM, `DIA-nnn`, `ADR-NNNN`, `CMD`/`EVT`) from `main`
   after rebasing; never reuse or renumber. PR #2 holds DIA-011..038; DIA-039
   is the Media view; ADR-0001..0021 are allocated.
5. Verify in order: narrowest tests, `make verify-fast`, `make verify`, then
   `python3 scripts/verify_artifacts.py`. After every intentional artifact
   change run `python3 scripts/verify_artifacts.py --write-manifest` **last**
   and verify again. Never weaken a check to make an invalid artifact pass;
   raising a file count for an intentional addition is fine, silencing a rule
   is not.
6. Commit with the repository's subject prefixes (`docs:`, `ci:`, `feat:`,
   `fix:`, `refactor:`, `test:`, `chore:`), imperative mood, body naming the
   requirement IDs touched. Pull requests are squash-merged.
7. Pull-request description follows the seven items in `CONTRIBUTING.md`
   (context and work package; IDs; authority; failure modes and fixtures;
   contract/IaC/IAM/alarm/runbook/cost impact and every new permission or
   secret; evidence location; confirmation of the verification sequence).
   CODEOWNER approval is required; reviewers approve against principles by ID.

## Decision records

- Location `docs/adr/ADR-NNNN-<lower-kebab-slug>.md` from
  `docs/adr/template.md`; sections Status, Date, Context, Decision,
  Consequences (Positive; Negative and accepted risks; Alternatives
  considered; Affected requirement, NFR and principle IDs; Enforcement;
  Ratified at), Related backlog items. The verifier rejects a record missing
  any of these or absent from `docs/adr/README.md`.
- Status is exactly `Proposed`, `Accepted`, `Superseded by ADR-NNNN` or
  `Rejected`. A record is `Accepted` only by the named reviewers at the named
  gate, or by the owner's explicit acceptance recorded in its "Ratified at"
  section with the date and what it covers (`docs/adr/README.md`); never mark
  your own draft accepted.
- Thresholds go into the ADR before measurement, marked `Proposed` (P-04).
- Cross-repository references name the repository ("serverless ADR-0012 Pool
  isolation"); the current platform has its own ADR sequence.
- Anything in the change-gate list (runtime, Region, accounts, edge type,
  identity, data authority, event delivery, AI authority, recovery targets,
  migration strategy, tenant isolation, placement, new pooled cell or silo)
  is an ADR, never a pull-request side effect.

## Documents and diagrams

- Every package document carries `Status:` and `Last reviewed: YYYY-MM-DD`;
  the status vocabulary is Current, Proposed, Conditional, Deferred and
  nothing else describes a resource as deployed or production-ready.
- Rendered SVGs and the ten `.puml` sources are frozen until ADR-0020 is
  accepted. New views are clearly labelled source-only Mermaid or PlantUML
  proposals; never hand-edit a render.
- Local links must resolve; the two `docs/current-platform/` snapshots are
  byte-frozen; `docs/SOURCE_PROVENANCE.md` records every consolidation.
- Append a dated entry to `docs/aws-serverless/PACKAGE_REVIEW_LOG.md` for a
  review or refactor pass: findings, actions, what was left out and why, and
  the verification performed.

## Reporting

Report progress as gate evidence accepted, requirements verified by priority,
open decisions and isolation/skew/lifecycle indicators. Never percentage
complete or calendar burn-down. When work is left out, name it and the reason
in the review log and the pull request; scaling scope down is the owner's
call.
