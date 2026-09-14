# ADR-0001: Workload evidence and compute choice

Status: Proposed

Date: 2026-09-11

## Context

Decision register row 1 in `docs/aws-serverless/IMPLEMENTATION_ROADMAP.md`
section 6 is "Workload evidence and compute choice (Node, Lambda ZIP, Fargate)",
needed by G0, noted "Thresholds recorded before WP-0.5 results are visible";
`docs/GO_AWS_SERVERLESS_REPOSITORY_PLAN.md` states the same as its first required
ADR. Two rows in `docs/gates/G0.md` are the artefacts: row 4, the signed WP-0.2
dataset manifest with tenant skew, quiet-tenant thresholds and Media dimensions
recorded before benchmarks; row 7, the WP-0.5 compute/TCO benchmark report against
pre-recorded thresholds. Row 6 is this record's disposition.
`docs/aws-serverless/IMPLEMENTATION_PROJECT_PLAN.md` fixes the order (WP-0.5
follows WP-0.2) and lists the dimensions approvers must price first.

What the default should be is already settled:
`docs/aws-serverless/SOLUTION_ARCHITECTURE.md` sections 1 and 9 and the
"Architecture choice" section of `docs/GO_AWS_SERVERLESS_REPOSITORY_PLAN.md`
select Go on Lambda ZIP, `provided.al2023`, `linux/arm64`, and P-24 uses the same
vocabulary. What is not settled is the evidence regime that entitles anyone to
keep that default, and the rule for a workload that fails it. P-04 governs: a
number chosen after results are visible voids the evidence. No manifest is signed
and no benchmark has run, so this record fixes the decision rule and the order of
evidence, not the outcome. WP-0.5 and WP-0.6 cannot proceed without it.

## Decision

1. **Default compute, not re-decided here.** The default is already recorded:
   `docs/aws-serverless/SOLUTION_ARCHITECTURE.md` section 9 compiles every
   deployable as a Go binary packaged as a Lambda ZIP on `provided.al2023` for
   `linux/arm64`, built `CGO_ENABLED=0` with a static `bootstrap` at the ZIP root,
   and `docs/aws-serverless/BILL_OF_MATERIALS.md` records it as ART-07. This record
   does not re-choose it. It makes that default the single subject WP-0.5 must
   defend against a pre-recorded bar, and clauses 2 to 6 are the rule by which the
   default is kept or lost. It is Proposed and carries no authority; the
   Node.js/MongoDB platform remains the sole authority for every binding.
2. **Closed comparison set.** WP-0.5 measures exactly four arms over the one
   read-only pilot workload WP-0.5 itself names against the frozen WP-0.2
   manifest — the low-risk read-only candidate, EPDK/read projection expected —
   which WP-0.6 afterwards ratifies as the first context with owner and rollback.
   The order is the package documents' order: WP-0.5 depends on WP-0.2 alone and
   unblocks WP-0.6, so the benchmark never waits on the context decision it feeds.
   The four arms are: (A) the current Node.js/MongoDB platform left in place, the
   do-nothing baseline; (B) Go Lambda ZIP on `linux/arm64`; (C) Go Lambda ZIP on
   x86_64; (D) a long-running ECS/Fargate task. A Lambda container image is not an
   arm; it is a rung in clause 5. Adding, dropping or substituting an arm amends
   this record; it is never a choice the benchmark makes for itself.
3. **Evidence order.** The WP-0.2 manifest is signed and merged before the first
   WP-0.5 run and frozen for its duration, carrying tenant population, tier and
   residency, the per-tenant request, payload, data, event, queue and replay,
   connector, publication and model distributions, bursts, top-tenant share and
   sampling limits, and the Media dimensions the roadmap adds. It is sanitized and
   holds no production record or credential (NFR-CMP-006). The report cites the
   manifest version and hash; a run against an unrecorded or mutated manifest is
   not evidence and is inadmissible at G0.
4. **Pre-recorded threshold set, closed.** Before any result is visible, the
   WP-0.5 approvers record numeric pass/fail values for the dimensions the project
   plan already fixes: p95 and p99 latency, cold-start tail, error rate, package
   size, monthly fixed and variable cost, cost per successful operation, backlog
   drain, RPO/RTO, staffing and operational burden, and the maximum quiet-tenant
   p95/p99 latency, error and queue-dwell impact while one tenant dominates the
   cell. Values the NFR register already carries are the recorded values, not
   re-chosen at the bench: NFR-AVL-009 (p99 init-plus-first-invoke at or below 1 s,
   Proposed), NFR-AVL-002 (p95 under 2 s, Stated), NFR-MNT-007 with NFR-CAP-001
   (every ZIP at or below 25 MB, Stated; 15 MB compressed for API and dispatcher
   functions, Proposed) and NFR-TEN-002 (Proposed; numbers from WP-0.2, ratified
   at G0). Adding, removing or relaxing a value once any result is visible voids
   the run; the remedy is a new threshold record, a new manifest version and a
   re-run, never an edited number.
5. **Escalation ladder, per workload family, one rung at a time.** The default
   applies per family (synchronous API, acquisition worker, content worker,
   object-validation lane, projection builder), never as one platform-wide
   verdict, and one family's escalation never moves another family's default. A
   family that breaches a recorded threshold escalates only on the named evidence:
   - to an x86_64 ZIP, only for a reproduced Arm-specific correctness or
     performance defect (USR-ARM-001 makes Arm the baseline to verify, not assume);
   - to a Lambda container image, only for a packaging breach of NFR-MNT-007 and
     NFR-CAP-001 that no dependency or build change removes. Section 15 of
     `docs/aws-serverless/BILL_OF_MATERIALS.md` excludes that image from the
     initial BOM, so the rung needs a measured bottleneck, named ownership,
     failure and cost analysis, a migration and rollback plan, an amending ADR and
     an updated BOM row first;
   - to an ECS/Fargate task, only where a bound Lambda cannot hold the work:
     execution beyond the NFR-CAP-001 timeout budget, a memory demand no
     per-function sizing left open in clause 7 can meet, a browser or Chromium
     acquisition path, or a stateful session. Section 2 of
     `docs/aws-serverless/SOLUTION_ARCHITECTURE.md` already names a separately
     approved Fargate task as the Chromium adapter and an App Runner/Fargate
     companion for stateful MCP. Roadmap risk R-23 keeps a Conditional Fargate
     copy path for import-to-validate copies that exceed Lambda time or memory
     budgets, and ADR-0017 owns its activation trigger; this list neither restates
     nor narrows that trigger, and an escalation ADR-0017 provides for needs no
     further warrant here. Such a task is Conditional and carries its own approved
     monthly ceiling under NFR-CST-002.
6. **Rejection is an available outcome.** If arm B fails the recorded thresholds
   for the pilot workload and arm A does not, G0 records this decision as Rejected
   and the roadmap rebaselines around the current platform rather than re-reading
   the numbers. The benchmark tests the default, it does not confirm it.
7. **Explicitly left open.** Per-function memory, timeout and concurrency stay
   open to Lambda Power Tuning (TOOL-13) at WP-3.4, ratified at G3 where
   NFR-AVL-009 is re-measured in the cloud; the Region under WP-0.4; the first
   context under WP-0.6; monthly cost ceilings per environment under the WP-0.4
   cost worksheet (NFR-CST-001, NFR-CST-003); and the WP-0.5 approvers are not yet
   named people, which is G0 evidence row 10 and blocks acceptance of this record.
   Nothing here is evidence that G0, or any of its rows, passed.

## Consequences

### Positive

- Arms and thresholds are closed before measurement, so WP-0.5 can only confirm
  or refute the default; it cannot select its own bar (P-03, P-04).
- Each rung needs named evidence, so a slow p99 cannot buy a container registry
  or a standing Fargate fleet without the measured trigger and the BOM and cost
  work P-26 and NFR-CST-002 require.
- Clause 1 is wired into the code tier ahead of its first deployable: `make verify`
  already runs `build-arm64`, so from the moment `cmd/` holds a deployable the
  default cannot drift in prose while the build says otherwise (P-32);
  per-family scoping keeps the acknowledged Fargate exceptions from reading as a
  platform-wide retreat from Lambda.

### Negative and accepted risks

- The default is written down before it is measured and may be read as settled;
  clause 6 and the Proposed status are the only mitigations. Four arms over one
  pilot workload also consume M0 capacity that risk R-26 shows is contended by the
  current platform's open readiness items.
- One read-only pilot will not exercise the bounds that decide later families.
  No RAID row records pilot non-representativeness today; R-02 records the same
  shape one tier down for the data model ("DynamoDB keys/transactions do not fit
  real access/volume"), and its remedy — reject the candidate if unsuitable — is
  the one adopted here in clause 6. Clause 5 accepts that a later family may still
  escalate, on thresholds recorded before its own benchmark, not borrowed here.
- Cost figures will be pricing-snapshot estimates under COST-001, not invoices;
  risks R-06 and R-07 can move the answer after G0, and risk R-14 puts a dated
  lifecycle limit on `provided.al2023` that ADR-0011 must carry.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Record the compute choice only, leave thresholds to WP-0.5 | Lets the benchmark pick its bar after seeing results, voiding the evidence (P-04) and making G0 rows 4 and 7 unreviewable |
| Benchmark first, record thresholds around the outcome | The same P-04 breach, named as an anti-pattern in the principles |
| Lambda container image as the default package | Excluded from the initial BOM (section 15); no measured packaging bottleneck exists, and it adds registry, digest promotion and cold-start cost with no trigger (P-26, NFR-CST-002) |
| ECS/Fargate as the default compute | Standing cost and capacity management for bursty, low-to-moderate volume work; loses per-request scaling; contradicts P-26 and NFR-CST-002 |
| x86_64 as the default architecture | USR-ARM-001 makes Arm the price/performance baseline to verify; x86_64 stays arm C, not the default |
| Keep Node.js on Lambda, port without the rebuild | Does not address the bounded-context, scope-first and authority work the package requires; it remains arm A, which this record makes mandatory rather than rhetorical |
| One platform-wide compute verdict | Families have different bounds; a single verdict forces either an over-provisioned default or an unjustified escalation for everyone |

### Affected requirement, NFR and principle IDs

USR-RUN-001, USR-RUN-002, USR-ARM-001, USR-MEM-001, USR-PACK-001, COST-001,
COST-003, COST-005, TEN-005; NFR-AVL-001, NFR-AVL-002, NFR-AVL-003, NFR-AVL-009,
NFR-CAP-001, NFR-CAP-002, NFR-CAP-003, NFR-CAP-006, NFR-CAP-007, NFR-TEN-002,
NFR-CST-001, NFR-CST-002, NFR-CST-003, NFR-CMP-006, NFR-MNT-004, NFR-MNT-005,
NFR-MNT-007, NFR-DEP-005; P-03, P-04, P-05, P-24, P-26, P-29, P-32.

### Enforcement

- **Exists today.** `make verify` runs `build-arm64`, which cross-compiles every
  deployable under `cmd/` with `GOOS=linux GOARCH=arm64 CGO_ENABLED=0` to a
  static `bootstrap`. No `cmd/` directory exists yet, so the target today reports
  that there is no deployable to build and its Arm and static-link assertions
  first bite on the deployable WP-1.1 adds. The cgo half of the clause is live
  now: `tools/archcheck` fails a build on an `import "C"` (its `cgo` rule), so a
  change needing cgo fails the target rather than the review.
- **Exists today.** `tools/repocheck` (its dependency check) and
  `tools/config/dependency-inventory.json` admit no module without an owner,
  admitting decision, usage prefixes and rationale (NFR-MNT-004), so a
  cgo-linked or architecture-specific dependency cannot arrive unnoticed between
  this decision and the benchmark.
- **To be added by the package that introduces the pattern.** Nothing in the
  repository asserts the NFR-MNT-007 and NFR-CAP-001 ZIP budgets that clause 5
  uses as the container-image trigger: there is no `package` make target and no
  package-inspection job in `.github/workflows/pr-verify.yml`, whose only job is
  `go-quality` running `make verify`. Both are WP-1.1 and WP-1.6 deliverables
  under the `Makefile` row of `docs/aws-serverless/DEVELOPMENT_PLAN.md` section
  2.3, and the budget becomes gate evidence at G1, which has no gate record yet.
- **Checkable today in this record, verifier rule still owed.** Clauses 2 and 4
  are closed lists of text in this file, so no new path has to exist before a
  machine reads them: an ADR-0001 rule in `scripts/verify_artifacts.py` asserting
  that this record carries exactly the four arm labels (A) to (D) of clause 2 and
  every threshold dimension clause 4 names would make a silent widening of either
  list fail `make verify` rather than a reviewer's memory. That rule is not in the
  verifier today; adding it is the first enforcement item this record owes, and
  the AGENTS.md repeated-failure rule (add a check, not a reminder) is why it is
  named here rather than left to review habit.
- **Review rule, no machine check today.** Evidence order is provable from commit
  order: the WP-0.2 manifest and the WP-0.5 threshold record must sit on `main` at
  commits strictly earlier than the first commit adding a WP-0.5 result artefact.
  Until a result path exists the G0 reviewer checks this by hand — for each path,
  `git log --format=%H --reverse -- <path>` gives its first commit, and a report
  whose threshold record is not strictly older than its own first result artefact
  is refused. When those paths exist, the same comparison moves into
  `scripts/verify_artifacts.py` together with a check that the report cites the
  WP-0.2 manifest version and hash and that no recorded threshold changed after
  the threshold record's commit.

### Ratified at

G0. Reviewed by the architecture owner under the "Architecture documents,
diagrams, ADRs" row of `docs/aws-serverless/DEVELOPMENT_PLAN.md` section 3.3; the
platform owner owns NFR-AVL-009, NFR-CAP-001/002 and NFR-CST-001/002 and is the
approver of record for the threshold values; the SRE and platform owners review
the benchmark harness under that table's "IaC, workflows, promotion, rollback" row
when WP-0.5 builds one. G0 sign-off is the architecture, product, security,
platform and data owners named in `docs/gates/G0.md`. Accepting or rejecting this
record closes G0 evidence row 6 for decision 1; G3 re-measures NFR-AVL-009 in the
cloud at WP-3.4.

## Related backlog items

WP-0.2, WP-0.4, WP-0.5, WP-0.6, WP-1.1, WP-3.4; G0 evidence rows 4, 6, 7, 10 and
11; roadmap section 6 decision register row 1 and section 9 steps 5, 7 and 8;
RAID entries R-02, R-06, R-07, R-14; roadmap risks R-23 and R-26; the M0 threshold
paragraph in `docs/aws-serverless/IMPLEMENTATION_PROJECT_PLAN.md`; BOM section 15
and TOOL-13; current-platform backlog item ARCH-001.
