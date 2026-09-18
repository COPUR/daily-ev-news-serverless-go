# ADR-0008: CI identity, artifact signing and provenance, environments, canary and rollback

Status: Proposed

Date: 2026-09-11

## Context

Decision register row 8 in `docs/aws-serverless/IMPLEMENTATION_ROADMAP.md` section 6 reads "CI
identity, artifact signing/provenance, environments, canary, rollback", needed by WP-1.4 and
WP-2.8; `docs/GO_AWS_SERVERLESS_REPOSITORY_PLAN.md` lists the same as its eighth required ADR.
WP-1.4 (accounts and OIDC) starts on G0 day alongside WP-1.1 and blocks WP-1.5 and all of M2;
WP-2.8 (immutable promotion) runs alongside WP-2.1–2.7 and G2 needs it complete. Neither starts
from prose: a CI role's trust policy, a release artifact's identity and a Lambda alias's traffic
identity are one-way doors once a pipeline exists, which is why they are decided here rather than
as pull-request side effects (P-05).

Most of the substance is settled and this record ratifies rather than reopens it: sections 1, 5,
6, 7, 8, 9 and 10 of `docs/aws-serverless/CI_CD_ARCHITECTURE.md`; section 4 of
`docs/aws-serverless/DEVELOPMENT_PLAN.md`; P-19, P-27, P-28 and P-32 in
`docs/aws-serverless/ARCHITECTURE_PRINCIPLES.md`; NFR-DEP-001..008 with NFR-SEC-010 and
NFR-OBS-008 in `docs/aws-serverless/NON_FUNCTIONAL_REQUIREMENTS.md`. Four things are genuinely
open: TOOL-08 in `docs/aws-serverless/BILL_OF_MATERIALS.md` leaves the SBOM tool to "one selected
by ADR"; no document carries a numeric preview TTL although NFR-DEP-006 requires one; CI/CD
section 6 bounds the OIDC session without a number; and the canary volume floor is unwritten.
Clauses 2, 6 and 11 close the first three; clause 8 names the closer for the fourth.
`.github/workflows/pr-verify.yml` and `.github/workflows/artifact-integrity.yml` are the only
workflows on this branch, hold no AWS trust and already pin every action by commit SHA.

## Decision

1. **CI identity is OIDC only.** GitHub Actions obtains AWS credentials solely by
   `AssumeRoleWithWebIdentity` through the SEC-02 GitHub OIDC provider. No long-lived AWS access
   key, IAM user or static credential exists in a GitHub secret, variable, runner image or
   template, in any environment (SEC-004, NFR-SEC-010, P-19).
2. **Trust is exact, never a wildcard.** Each trust policy pins audience, organization, repository
   and the workflow or reusable-workflow identity together with the branch, tag or GitHub
   environment; a `sub` condition wildcarding ref, repository or environment is rejected. Session
   duration is capped at 60 minutes and the session name carries the run identity so CloudTrail
   reconstructs the deployment context. The cap is recorded in advance of any measurement (P-04)
   and is Proposed until the WP-1.4 trust review.
3. **Roles are separated by act.** The eight roles of CI/CD section 6 stand: pull-request
   validation (SEC-03), preview deploy, release writer, development, staging and production deploy
   (SEC-04), recovery-safety deploy for ORG-11, and rollback. No role both writes the artifact
   store and deploys an environment, and none deploys two environments. CloudFormation assumes
   separate SEC-05 execution roles under permissions boundaries, so GitHub holds no raw resource
   permission and neither the source nor the recovery-safety role crosses the other's authority
   (P-13, P-19).
4. **Everything a workflow executes is pinned.** Every GitHub Action by full commit SHA, never a
   tag or branch; every reusable workflow by a commit of this repository; every tool by exact
   version and checksum (TOOL-01..16). A caller may not weaken a reusable workflow's required
   inputs, permissions or gates.
5. **Build once, promote hashes.** One bundle per protected commit; identical ZIP, template,
   contract and SBOM hashes move dev → stage → prod with no rebuild. Release admission requires the
   release commit to equal the protected `main` tip, reads the effective branch rules and fails
   closed if they are absent; an existing release locator is never overwritten (P-27, CICD-001,
   CICD-002; NFR-DEP-001, whose rule verification is Proposed pending harmonization with the
   current platform).
6. **Artifact identity is hash, signature and provenance together, re-verified at every
   promotion.** Production-eligible ZIPs (ART-07) are signed by the SEC-19 AWS Signer profile under
   a Lambda code-signing configuration; provenance (ART-09) is an in-toto/SLSA-compatible statement
   whose subject digest equals the ZIP SHA-256; the bundle SBOM (ART-08) is **CycloneDX JSON**
   produced by `cyclonedx-gomod`, which settles TOOL-08's "one selected by ADR". The generator is
   pinned to an exact version and SHA-256 in `tools.lock.json` under the WP-1.1 toolchain pin of
   section 6.2 of `docs/aws-serverless/DEVELOPMENT_PLAN.md` — not through
   `tools/config/dependency-inventory.json`, which admits modules of `go.mod` only and cannot hold
   a standalone generator binary (NFR-MNT-004). The store is S3-05, content-addressed, versioned
   and encrypted with the SEC-12 key; the release role writes a new hash and can neither overwrite
   nor delete an existing one.
   `tools/releasecheck` re-verifies the ART-10 manifest, hashes, signature, provenance subject,
   SBOM and exact release SHA before each of dev, stage and prod; an unverifiable attestation is a
   promotion failure, not a warning a human waves through.
7. **The environment set is closed at seven** — Local, pull-request verification, Preview, `dev`,
   `stage`, `prod` and the separately protected `recovery-safety` (ORG-11) — as section 4 of
   `docs/aws-serverless/DEVELOPMENT_PLAN.md` tabulates them. No eighth environment and no
   additional approval path is created without a superseding ADR, and no environment gains an
   AWS authority wider than the row that names it. Release admission runs under its own protected
   GitHub environment with required human reviewers and no administrator bypass; each deployment
   approval is a different protected environment. Admission blocks on any HIGH or CRITICAL finding
   in the bundle's modules or SBOM unless a reviewed exception with an expiry exists (NFR-SEC-010,
   whose blocking policy is Proposed pending harmonization with the current platform's PLAT-009).
8. **Progressive delivery is the only production traffic path.** Immutable Lambda versions with a
   `live` alias moved by CodeDeploy; `$LATEST` and mutable tags are never a traffic or rollback
   identity. The canary is 10% for 5 minutes where volume makes that statistically useful; below
   that volume a function uses synthetic pre- and post-traffic hooks and a longer observation
   window rather than pretending 10% is meaningful. Alarm breach or hook failure routes traffic
   back automatically (NFR-DEP-002, CICD-003). The volume floor separating the two modes is **left
   open** and is recorded in the WP-0.2 signed workload manifest before the first canary, never
   after (P-04).
9. **Rollback is bounded, verified and never a data operation.** Alias rollback to the recorded
   prior version, with health, version, queue and outbox age and business-invariant checks,
   completes within 15 minutes of the decision (NFR-DEP-003, Proposed, recorded before the G2
   rollback game day). The previous binary reads all active data and events throughout the window;
   destructive cleanup ships only in a later approved release (NFR-DEP-004, NFR-DEP-008, P-28). A
   function rollback never reverses data; repair is a domain-owned audited command under RB-11 and
   RB-05, and the safety-path rollback order of CI/CD section 9 is unchanged here.
10. **Infrastructure failure is a separate path.** Every promotion creates and reviews a change set
    (ART-11); stateful authorities carry explicit `DeletionPolicy` and `UpdateReplacePolicy`; the
    pipeline verifies the terminal stack event, drift, edge routing, IAM, alarms and event mappings
    before any traffic decision; `UPDATE_ROLLBACK_FAILED` invokes a protected incident runbook,
    never an automatic blanket retry (NFR-DEP-007, CICD-004).
11. **Preview stacks are ephemeral with an enforced TTL.** Created only from a trusted branch,
    tagged with owner, branch, commit and expiry timestamp, and carrying synthetic Tenant A, Tenant
    B and PlatformScope fixtures only — never a production record. The TTL is **24 hours from
    creation**, extendable once by a further 24 hours by a named owner with a recorded reason;
    teardown deletes anything past expiry and a survivor opens both an incident and a cost issue
    (NFR-DEP-006). The value is recorded in advance of any measurement (P-04) and is Proposed until
    WP-1.6 rehearses teardown.
12. **Pull-request verification holds no production trust.** Deterministic clocks, identifiers and
    fixtures, no live production call, 20 minutes of wall time for the standard job DAG
    (NFR-DEP-005, Proposed, recorded before the G1 measurement). A clean clone proves the domain,
    application, contract and adapter layers with no cloud credential; the cloud proves only what
    emulators cannot — IAM, streams, KMS, CodeDeploy and edge behaviour (P-32).
13. **This record authorizes nothing.** It decides design only. The OIDC provider, every role above,
    every deployment and promotion workflow and every infrastructure template stay locked until
    `docs/gates/G0.md` reads `Status: Approved`; the implementation exception recorded by ADR-0021
    covers the code tier and explicitly excludes all of them. `scripts/verify_artifacts.py`
    continues to reject deployment and AWS-credential tooling inside `.github/workflows/`, and that
    check is not weakened for this decision. Nothing here is deployed and the Node.js/MongoDB
    platform remains the sole authority for every binding.

Also left open, with its closer: the stage soak period and per-environment cost ceiling (SRE owner
at WP-2.8 against the WP-0.4 cost worksheet); the provenance tooling behind TOOL-09, where the
requirement fixed here is the verified subject digest, not the vendor (WP-1.4); and whether release
admission reads the effective branch rules live or from a stored snapshot (WP-2.8).

## Consequences

### Positive

- A stolen GitHub token yields no standing AWS access, and a short exactly-scoped session cannot be
  replayed from another repository, ref or environment.
- Promotion becomes a hash comparison rather than an act of faith, so staging evidence keeps its
  meaning in production, and rollback stays a traffic decision on an immutable version.
- Preview stacks supply the cloud-only evidence emulators cannot without becoming a permanent
  drifting sandbox; naming both the SBOM format and its generator lets WP-1.1 pin the producer
  with the rest of the toolchain instead of pinning around a hole.

### Negative and accepted risks

- Full-SHA pinning makes updates noisy; without the scheduled action-SHA and dependency assurance
  job the repository silently ages on stale actions. That job is a condition of this decision.
- Eight roles and several protected environments are real overhead for a small team and one absent
  approver stalls a release; build-once also forbids a quick rebuild to fix staging. Accepted: the
  alternative is a role that can both mint and deploy an artifact.
- The 60-minute session cap, 24-hour preview TTL and 15- and 20-minute targets are proposals
  recorded before measurement; those rows stay Proposed until measured, and changing a number after
  results are visible voids the evidence (P-04). Canary statistics on a low-volume function are
  weak, which is why the volume floor is an explicit open item, not an assumed 10%.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Long-lived AWS access keys held as GitHub secrets | Standing credential with no expiry, run binding or deployment context; contradicts SEC-004 and NFR-SEC-010 |
| One broad CI role for all environments | A pull-request or preview compromise reaches production; violates P-19 and the CI/CD section 6 matrix |
| Pin actions by major version tag | A tag is mutable; a compromised upstream silently enters every workflow (NFR-SEC-010) |
| Rebuild per environment from the same commit | Toolchain or module drift yields a different binary, so staging evidence no longer describes the production artifact (P-27) |
| Sign at promotion rather than at release | Moves signing authority into every deploy role and breaks the write-once property of the artifact store |
| All-at-once alias shift with manual rollback | Removes the automatic alarm-driven return path required by NFR-DEP-002 and CICD-003 |
| A long-lived shared development stack instead of ephemeral previews | Drifts from IaC, accumulates untracked cost and cannot prove teardown safety (NFR-DEP-006) |
| Automatic data rollback alongside alias rollback | A blind overwrite of DynamoDB or S3 content destroys authoritative state; repair stays a runbook (P-28) |
| Defer the SBOM tool choice to WP-2.8 | TOOL-08 reads "one selected by ADR"; leaving it open past WP-1.1 means the toolchain is pinned around a hole and the first bundle SBOM has no named producer |
| Keep ART-08's "CycloneDX or SPDX" and let each workflow choose | Two bundle SBOM formats mean two verifiers in `tools/releasecheck` and a promotion comparison that can pass on the wrong pair (P-01) |

### Affected requirement, NFR and principle IDs

USR-CICD-001, USR-DEP-001, SEC-001, SEC-004, CICD-001, CICD-002, CICD-003, CICD-004, OPS-001;
NFR-DEP-001..008, NFR-SEC-004, NFR-SEC-010, NFR-OBS-008, NFR-MNT-004, NFR-MNT-005;
P-01, P-03, P-04, P-05, P-13, P-19, P-27, P-28, P-30, P-32. BOM: ORG-04, ORG-05,
ORG-06, ORG-11, SEC-02..SEC-05, SEC-12, SEC-19, S3-05, ART-07..ART-12, TOOL-01..TOOL-16.

### Enforcement

- **No such tool exists yet.** The rule stands: the ART-10 manifest, hashes,
  signatures, provenance subjects and the exact release SHA are verified before
  every promotion, and manifests are cross-compared between environments. There
  is no `tools/releasecheck` in this repository; `tools/` holds `archcheck`,
  `repocheck` and `config` only. Section 2.3 of
  `docs/aws-serverless/DEVELOPMENT_PLAN.md` assigns that tool to WP-2.8 and G2 is
  the gate at which it becomes evidence.
- **Exists today, narrowly.** `scripts/verify_artifacts.py`, run by
  `.github/workflows/artifact-integrity.yml`, fails any `uses:` reference under
  `.github/workflows/` that is not a full 40-character commit SHA, fails a
  workflow that uses `pull_request_target` or requests `id-token: write` or a
  write scope from its named list (`contents`, `packages`, `deployments`,
  `actions`, `pull-requests`, `issues`, `statuses`, `checks`), and cross-checks
  the `actions/checkout` pin and each rendered SVG's PlantUML version marker
  against `tools.lock.json`, requiring the PlantUML lock entry to carry a
  SHA-256 and an official HTTPS release URL. **Not enforced yet:**
  `attestations: write` and `security-events: write` fall outside that named
  list, so a provenance or attestation workflow of the kind clause 6 and TOOL-09
  imply could request them today; extending the list is a condition of this
  decision, carried by the closing bullet. Nor is the wider rule that every
  tool carries an exact version and checksum (TOOL-01..16) checked —
  `tools.lock.json` locks `actions/checkout`, `actions/setup-go`, PlantUML, the
  render environment and Go, and `scripts/verify_artifacts.py` cross-checks only
  the `actions/checkout` pin — and there is no pull-request metadata and hygiene
  job to carry it. `.github/workflows/pr-verify.yml` defines a single job, `go-quality`,
  whose only substantive step runs `make verify`, and `tools/repocheck` runs
  exactly five checks: branch name, hygiene literals, committed compiled
  binaries, non-text content, and the `tools/config/dependency-inventory.json` dependency
  allowlist. The job DAG of
  section 6.1 of `docs/aws-serverless/DEVELOPMENT_PLAN.md` is a WP-1.1 and WP-1.3
  deliverable, first evidenced at G1. **No scheduled assurance exists yet:**
  `.github/workflows/` holds no scheduled workflow, so nothing re-checks action
  SHAs, dependencies or the `provided.al2023` lifecycle; section 6.3 of the same
  document owns that work, the lifecycle item from WP-1.1 under NFR-MNT-005 and
  the remainder fully active only at M9.
- **No such tests exist yet.** The rule stands: OIDC negative tests must prove
  that an untrusted ref, repository, workflow or environment cannot assume any
  environment role and that the pull-request role holds no deployment permission
  (SEC-004). This repository holds no AWS account, OIDC provider, role or
  deployment workflow, and no test tree beyond `test/tenantisolation`. They are a
  WP-1.4 deliverable and G1 is the gate at which they become evidence.
- **No such evidence exists yet.** The rule stands: a forced canary failure test
  and a rollback game day must prove automatic traffic return and the 15-minute
  bound; an injected change-set failure must prove the NFR-DEP-007 drift path;
  migrator fixtures must prove the previous binary reads active data throughout
  the window; preview teardown evidence and a residual-resource alarm must prove
  the TTL; and a signed deployment receipt (ART-12) must reconstruct commit,
  artifacts, templates, approver, target, versions, alarms, tests and outcome
  with no mutable tag (NFR-OBS-008). None of that is producible here today:
  there is no `cmd/` deployable (`make build-arm64` reports none), no
  infrastructure template, no `test/fault`, `test/migration` or `test/e2e` tree
  and no deployment or preview workflow. These are WP-1.5, WP-1.6, WP-2.8 and
  WP-9.2 deliverables, first evidenced at G1 and G2 and re-run under scheduled
  assurance from M9.
- **Exists today.** `scripts/verify_artifacts.py` keeps the pre-G0 cloud tier
  closed, rejecting deployment or AWS-credential tooling in `.github/workflows/`
  and infrastructure file types, `infra/`, `template.yaml`, `samconfig.toml` and
  credential material anywhere, until the G0 record reads `Status: Approved`; it
  also keeps this record's status, date, sections and index row honest (P-30).
  `make verify` passes on a clean clone with no cloud credential (P-32, G1
  evidence).
- **What acceptance itself must carry.** Of the thirteen decided clauses only 4
  (full-SHA pinning) and 13 (the pre-G0 cloud lock) are checked by anything that
  runs on this branch today; the rest bind at the gates named above and this
  record does not pretend otherwise (P-03). Accepting it therefore carries four
  amendments in the same pull request, and none of the clauses they serve is
  evidence until they land:
  1. ART-08 in `docs/aws-serverless/BILL_OF_MATERIALS.md` and section 3.5 of
     `docs/aws-serverless/CI_CD_ARCHITECTURE.md` are narrowed from "CycloneDX or
     SPDX" to CycloneDX JSON for the bundle SBOM, and TOOL-08's "one selected by
     ADR" is resolved to `cyclonedx-gomod`; SPDX stays permitted for
     source-level scans only. Until that lands the package documents still allow
     SPDX and clause 6 states a rule the branch contradicts (P-01).
  2. NFR-DEP-006 gains the value `TTL 24 hours, one 24-hour extension by a named
     owner with a recorded reason` and a new NFR-SEC row gains
     `GitHub OIDC session ≤60 minutes`, both `Proposed`. Clauses 2 and 11 then
     cite those rows rather than owning the numbers, which is the only way a
     threshold recorded before measurement has one authority (P-01, P-04).
  3. The write-scope list in `scripts/verify_artifacts.py` gains
     `attestations` and `security-events`, closing the gap named above.
  4. `tools.lock.json` gains the `cyclonedx-gomod` version and SHA-256 with the
     rest of the WP-1.1 toolchain pin.

### Ratified at

Reviewed in WP-0.4 as G0 evidence row 6 in `docs/gates/G0.md`; `Accepted` is required before WP-1.4
creates the OIDC provider, any role or any deployment workflow, and before WP-2.8 builds the
promotion path. Reviewers per section 3.3 of `docs/aws-serverless/DEVELOPMENT_PLAN.md`: the SRE owner
and platform owner for IaC, workflows, promotion and rollback; the security owner and platform owner
for the OIDC trust, IAM, KMS and signing clauses; the architecture owner for the record itself.
Verified again at G1 (OIDC negatives, clean-clone verification, canary and rollback on the WP-1.5
baseline) and at G2 (immutable promotion, manifest comparison, injected stack failure, receipt).

## Related backlog items

WP-1.4, WP-1.5, WP-1.6, WP-2.8, WP-1.1 (toolchain pin for the SBOM generator), WP-0.2 (canary
volume floor), WP-0.4 (ADR review and cost worksheet); G0 evidence rows 4, 6 and 11; RAID R-08, R-12
and R-14; runbooks RB-05, RB-11, RB-13, RB-21; package review log finding F-14; ADR-0021 (exception
scope keeping the cloud tier locked), ADR-0001 (the compute choice this pipeline packages), ADR-0004
(event and contract compatibility across a rollback window), ADR-0010 (ORG-11 recovery-safety
environment deployed first in a safety-contract change), ADR-0011 (runtime lifecycle replacement);
current platform `daily-ev-news-agent` item PLAT-009 for the vulnerability-blocking release policy
this record keeps parity with.
