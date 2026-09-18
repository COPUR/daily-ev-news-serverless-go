# ADR-0011: Runtime lifecycle replacement before provided.al2023 retirement

Status: Proposed

Date: 2026-09-11

## Context

Decision register row 11 in `docs/aws-serverless/IMPLEMENTATION_ROADMAP.md`
section 6 is "Runtime lifecycle replacement before `provided.al2023`
retirement", needed by WP-1.1 and noted "Scheduled lifecycle check". WP-1.1 is
the repository scaffold, so the check must be buildable before the scaffold
closes; it cannot wait for the milestone that first deploys a function.

Most of the subject is already settled, and this record files the settlement
rather than re-deciding it. `docs/aws-serverless/SOLUTION_ARCHITECTURE.md`
section 9 compiles every deployable `GOOS=linux GOARCH=arm64 CGO_ENABLED=0`
into a static `bootstrap` at the ZIP root and says CI raises an owned upgrade
item well before all three dates and verifies the dates against the published
runtime support table; `docs/aws-serverless/BILL_OF_MATERIALS.md` section 3
fixes `Runtime: provided.al2023`, `Architectures: [arm64]` and
`Handler: bootstrap` for every function, section 10 records the Go toolchain
(SW-01) and `aws-lambda-go` (SW-02), section 11 records TOOL-16, the
Dependabot/Renovate policy whose duties include runtime-lifecycle issue
automation, and section 12 records the Lambda ZIP (ART-07); NFR-MNT-005 in
`docs/aws-serverless/NON_FUNCTIONAL_REQUIREMENTS.md` states the three announced
dates — deprecation 2029-06-30, create block 2029-07-31, update block
2029-08-31 — and names the platform owner and the scheduled lifecycle check as
its evidence at G1 and ongoing; `docs/aws-serverless/CI_CD_ARCHITECTURE.md`
section 12 lists that check and section 2 puts it in
`.github/workflows/scheduled-assurance.yml`; P-24 calls the lifecycle a tracked
dependency; and RAID row R-14 in
`docs/aws-serverless/IMPLEMENTATION_PROJECT_PLAN.md` carries the risk.

Four things are written nowhere, and WP-1.1 cannot implement prose. How much
lead time "well before" is. What happens when AWS moves a published date. Which
of two independently versioned things the schedule governs, since the Go
toolchain and the runtime image retire on unrelated clocks. And what a
replacement actually costs, which decides whether this is a scheduling
obligation or a latent re-architecture. This record closes those four and
nothing else; everything here is Proposed and carries no authority, and the
Node.js/MongoDB platform remains the sole authority for every binding.

## Decision

1. **Subject under management.** This record governs one identifier: the
   OS-only Lambda runtime `provided.al2023` on `linux/arm64` with a static
   `CGO_ENABLED=0` `bootstrap`, as section 9 of the solution architecture builds
   it and section 3 of the BOM records it. The Go toolchain and `aws-lambda-go`
   (SW-01, SW-02) move on their own cadence — the toolchain pin under the first
   half of NFR-MNT-005, the module under NFR-MNT-004's dependency admission.
   NFR-MNT-005 carries both clocks in one register row; this record splits the
   obligations that row merges: a runtime retirement never forces a toolchain
   bump and a toolchain bump never counts as replacement progress. Separating
   them inside NFR-MNT-005 is a register amendment this record proposes, not a
   fact it asserts.

2. **Replacement is a rebuild and a re-promote of the same source, not a
   rewrite.** The runtime is OS-only: it ships no vendor language runtime, the
   Go runtime is linked into `bootstrap`, and `CGO_ENABLED=0` removes the
   dynamic link to the image's C library. Moving to a successor OS-only runtime
   is therefore: change the `Runtime:` value in the owning IaC unit, rebuild the
   identical source commit, re-run `make verify`, and promote that one bundle
   unchanged through dev, stage and prod under P-27 and NFR-DEP-001, with the
   alias and rollback behaviour of NFR-DEP-002 and NFR-DEP-004 unchanged. No
   handler source change, contract change or data migration is authorized here.
   If the replacement needs one, that is evidence clause 3 was not held, and it
   stops being a scheduled rebuild and becomes its own work package and record.

3. **Named residual coupling, because no requirement row states it.** A static
   Go binary still takes three things from the runtime image: the trust store
   used for outbound TLS, the zoneinfo database, and the kernel and CPU feature
   baseline for `linux/arm64`. No NFR or BOM row records this, so this record
   states the rule rather than citing an identifier that does not exist. Every
   deployable embeds its timezone data in the binary instead of reading the
   image; the image trust store is the only certificate source and is asserted
   by a fixture rather than assumed; no build pins a CPU feature above the
   baseline `arm64` target in the section 9 build line. Those three are the
   entire ABI surface clause 2 rests on, and clause 4's rehearsal exercises all
   three before any alias moves.

4. **Recorded lead time, written before the measurement that uses it (P-04).**
   Measured back from the announced deprecation date, the earliest of the three
   NFR-MNT-005 dates: at T-24 months an owned replacement item exists with a
   named owner and a scheduled milestone; at T-12 months a successor-runtime
   rehearsal has passed in a preview or `dev` environment against clause 3's
   fixtures and the NFR-AVL-009 cold-start budget and the NFR-MNT-007 package
   budget as they stand when the rehearsal is scheduled; at T-6 months every
   production `live` alias serves from the successor runtime, leaving the
   create-block and update-block dates as margin, not as the target. Both
   budgets are unratified today — NFR-AVL-009 is `Proposed` and NFR-MNT-007's
   15 MB compressed target is `Proposed` until the WP-0.5 approvers record them
   under section 14 of the non-functional requirements — so the rehearsal
   measures against the then-recorded values, never against a number chosen
   after the run (P-04).
   **These three intervals are Proposed:** neither NFR-MNT-005 nor the threshold
   register in section 14 of the non-functional requirements carries a lead
   time, and NFR-MNT-005 says only "owned before". G0 ratifies or replaces them;
   afterwards a change is an amendment to this record, never a slip absorbed by
   the schedule.

5. **Announced dates are recorded data, not code.** WP-1.1 creates one
   repository-owned record, `tools/config/runtime-lifecycle.json`, on the
   pattern of `tools/config/dependency-inventory.json`, holding the runtime
   identifier, the three dates, the owner, the source and that source's
   retrieval date. `tools/repocheck` gains a rule that compares the build clock
   against those dates and clause 4's intervals and fails when a boundary is
   crossed with no owned item recorded. It makes no network call, so `make verify` stays
   credential-free and offline (P-32). A published date that moves is a pull
   request citing the source and retrieval date, reviewed by the platform owner,
   never an automatic in-place rewrite: moving a date earlier recomputes every
   clause 4 boundary and may put the repository immediately past one.

6. **The manual stand-in until the scheduled half exists.** Until
   `.github/workflows/scheduled-assurance.yml` exists — CI/CD sections 2 and 12
   already own comparing recorded dates against the published AWS runtime
   support table and opening the TOOL-16 item — the platform owner re-checks the
   three dates by hand at every gate rebaseline and records the retrieval date
   and the outcome in that gate record. A missing scheduled job is never a
   reason to relax clause 5's offline rule. That workflow carries read-only AWS
   roles, so it is not created before G0; it is WP-1.4 and WP-2.8 work.

7. **Successor identity is explicitly left open.** AWS has announced no
   successor OS-only runtime identifier, so this record names none, and it does
   not authorize a Lambda container image or an x86_64 move as the replacement.
   Architecture belongs to ADR-0001's closed comparison set (arms B and C), and
   a change there is an amendment to ADR-0001 with its own pre-recorded
   thresholds and benchmark. A Lambda container image is not an arm at all; it
   is ADR-0001 clause 5's escalation rung, and it needs that clause's evidence —
   a measured bottleneck, named ownership, failure and cost analysis, a
   migration and rollback plan, an amending ADR and a BOM row removing it from
   section 15's exclusions. Neither is a side effect of a retirement date. If no
   OS-only successor is announced at T-24 months, the owned item's first
   deliverable is a record choosing between the successor image and a container
   image, due at T-18 months and carrying that same bar for the container
   option. The platform owner named in NFR-MNT-005 owns that trigger.

## Consequences

### Positive

- The expensive question is answered early and cheaply: because the runtime
  holds no vendor language runtime, retirement is a rebuild of the same commit,
  so the programme carries a scheduling obligation, not a latent rewrite.
- The obligation becomes machine-checked at WP-1.1, years before it bites, and
  will fail on a developer machine with no cloud credential (P-32); until that
  package lands, nothing in the repository checks it.
- Clause 3 turns an implicit assumption into three testable properties, so
  clause 2's claim is falsifiable rather than asserted.

### Negative and accepted risks

- The T-24, T-12 and T-6 intervals are judgement, not measurement, and this is
  the first place they appear. They may prove too generous for a small team or
  too tight if the successor image diverges; G0 is where they are argued.
- A date-driven `repocheck` rule can fail a pull request unrelated to the
  runtime, on a day nobody expected. That is intended and it is disruptive; the
  failure message must name the owned item and this record.
- Until the scheduled workflow exists, a silently moved date is detected only at
  a gate rebaseline. Accepted: clause 4's margin absorbs months of staleness and
  the block dates are years away.
- Embedding timezone data costs binary size against NFR-MNT-007, measured at
  WP-1.1 rather than assumed negligible.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Leave it at NFR-MNT-005's prose and revisit nearer the dates | Register row 11 makes it a WP-1.1 blocker so the check exists before anyone relies on remembering; R-14's response names a check, not an intention |
| Track the runtime as one more entry in the dependency inventory | That schema admits Go modules by owner and usage prefix; a vendor-published platform identifier needs announced dates, a source and a retrieval date, which it does not carry |
| Let the scheduled workflow be the only control | It cannot exist before G0, needs network access and AWS roles, and would leave the whole pre-G0 period unchecked |
| Fetch the support table from `make verify` | Breaks P-32's credential-free, network-free local verification and makes the build depend on a vendor page's availability |
| Pre-commit now to a container image as the successor | Re-opens ADR-0001's closed comparison set without evidence, against an unannounced successor; deferred to clause 7's trigger |
| Treat toolchain currency and runtime retirement as one item | Couples a quarterly cadence to a multi-year one; a Go release would appear to discharge an obligation it does not touch |

### Affected requirement, NFR and principle IDs

USR-RUN-001, USR-PACK-001, USR-DEP-001; NFR-MNT-004, NFR-MNT-005, NFR-MNT-007,
NFR-DEP-001, NFR-DEP-002, NFR-DEP-004, NFR-AVL-009, NFR-CAP-001; P-03, P-04,
P-05, P-24, P-27, P-28, P-30, P-32; BOM SW-01, SW-02, ART-07, TOOL-16; RAID
R-14, with R-08 for the rollback window during the alias move and R-12 for the
named-owner dependency.

### Enforcement

- **No runtime-lifecycle check exists yet**, and clause 5 depends on it. The
  rule is that `tools/repocheck` reads `tools/config/runtime-lifecycle.json` and
  fails when that file is absent or does not name the runtime identifier, the
  three dates, an owner and a cited source with a retrieval date, or when the
  build clock has crossed a clause 4 boundary with no recorded owned item;
  offline, inside `make verify-fast` and `make verify`, with a repository
  self-test carrying before, at and after fixtures for each boundary.
  `tools/repocheck` today runs exactly five checks — branch naming, hygiene
  including hard-coded tenant identifiers, committed compiled binaries, non-text
  content, and dependency admission — and none of them reads a date; `tools/config/` holds only
  `architecture-boundaries.json` and `dependency-inventory.json`. The owner's
  recorded implementation exception in `docs/gates/G0.md` already opens `tools/`
  and `tools/config/` pre-G0 (ADR-0021), so nothing but sequencing prevents the
  JSON record and the `repocheck` rule from landing before G0; register row 11
  assigns them to WP-1.1 and this record follows that assignment, and anything
  built under the exception is Proposed and is not evidence that G0 or G1
  passed. WP-1.1 lands both the record and the rule, and G1 is the gate at which
  they become evidence. Until then the dates are held by review, not by the
  build, and this record says so rather than implying a check already catches
  them.
- **Exists today, in part.** `make build-arm64` carries section 9's environment
  and flags — `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 ... -trimpath -tags
  lambda.norpc -ldflags="-s -w"` — over every `cmd/*` directory, emitting
  `bootstrap` into a per-deployable output directory under `build/` where
  section 9 writes `-o bootstrap ./cmd/<handler>`, and `make verify` runs it, so
  clause 2's rebuild is already a command rather than a description. Nothing yet
  asserts that the `Makefile` line and section 9 stay equal, which is a WP-1.1
  check. It builds nothing yet: `cmd/` does not exist and the target
  reports no deployables, so no `bootstrap` has been produced under it. The
  NFR-MNT-007 package budget has no check here either — the `package` target the
  development plan assigns to WP-1.1 and WP-1.6 is not in the `Makefile`, and
  `pr-verify` runs one job, `go-quality`, which runs `make verify`. G1 is the
  gate at which the built binary and its budget become evidence, and only then
  is clause 2's claim measured rather than reasoned.
- **To be added by the package that introduces the pattern.** Clause 3 needs
  three fixtures in the deployable's own suite: an outbound TLS call proving the
  image trust store is the only certificate source, a conversion proving
  embedded zoneinfo, and an assertion that the build line pins no CPU feature
  above the `arm64` baseline. None of the three exists, there being no `cmd/`
  tree and no deployable suite in this repository; they are WP-1.6 harness
  deliverables and G1 evidence, and until they land clause 3 is asserted, not
  proven.
- **Exists today.** `make docs-verify` runs `python3
  scripts/verify_artifacts.py`, which keeps this record's status, date, template
  sections and index row honest (P-30). It does not police this record's runtime
  vocabulary: its nomenclature rule asserts `provided.al2023`, `linux/arm64` and
  `bootstrap` in `docs/aws-serverless/README.md` only, and no rule compares an
  ADR's runtime wording against the package documents.
- **To be added by WP-1.4 and WP-2.8.**
  `.github/workflows/scheduled-assurance.yml` does not exist — this repository
  holds two workflows, `pr-verify.yml` and `artifact-integrity.yml` — so nothing
  compares the recorded dates against the published AWS runtime support table or
  opens the TOOL-16 item. That workflow is first evidenced at G1 with WP-1.4 and
  completed at G2 with WP-2.8; clause 6's manual gate re-check stands in for it
  until then.

### Ratified at

G0 ratifies or rejects this record as register row 11 and as part of G0 evidence
row 6 in `docs/gates/G0.md`; clause 4's intervals are the part G0 must argue
explicitly, since G0 is where thresholds are recorded. Reviewers per
`docs/aws-serverless/DEVELOPMENT_PLAN.md` section 3.3: the architecture owner
for the decision record, and the SRE owner and platform owner for the workflow,
promotion and rollback surface, with the platform owner also the NFR-MNT-005
requirement owner. Re-verified at G1 with the rest of NFR-MNT-005 and at every
gate rebaseline thereafter, which is what that row's "ongoing" means.

## Related backlog items

WP-1.1 (needed by; `tools/config/runtime-lifecycle.json` and the `repocheck`
rule), WP-1.4 and WP-2.8 (scheduled workflow and TOOL-16 automation), WP-1.5
(the first Arm `provided.al2023` sandbox canary, which exercises clause 2's
promotion path), WP-1.6 (harness for clause 3's fixtures), G0 evidence row 6,
the G1 exit criterion in section 4 M1 of the implementation roadmap, roadmap
section 6 row 11, and RAID row R-14. Clause 4's lead-time row is absent from
section 14 of the non-functional requirements and is a candidate addition there
if G0 ratifies the intervals.
