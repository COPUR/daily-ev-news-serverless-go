---
name: ev-aws-well-architected
description: How to run an AWS Well-Architected review of a design, ADR or change in this platform and turn it into gate evidence - the six pillars plus the SaaS lens answered from this package's own NFRs, SLOs, principles and BOM rather than from generic best practice, and the landing-zone control model (preventive, detective and proactive controls; SCPs, Config rules and CloudFormation hooks) that will accept or reject the infrastructure later. Use this whenever you are reviewing an architecture or a design decision, writing or challenging an ADR, preparing gate evidence, sizing or costing a component, choosing a Region or account layout, deciding retention or encryption, or the user mentions Well-Architected, WAFR, the pillars, resilience, cost optimization, sustainability, guardrails, landing zone, Control Tower, SCPs, AWS Config, CloudFormation hooks, compliance frameworks or an AWS review of any kind - even when they only say "is this design any good".
---

# Well-Architected review in this platform

Authoritative sources: `docs/aws-serverless/SOLUTION_ARCHITECTURE.md` §11
(the pillar alignment this platform claims), `NON_FUNCTIONAL_REQUIREMENTS.md`
(102 NFRs across twelve families and the gate matrix),
`ARCHITECTURE_PRINCIPLES.md` (P-01..P-32),
`BILL_OF_MATERIALS.md` (ORG-, FN-, DATA-, S3-, Q-, SEC-, NET-, OBS-, RB- and
AI- component IDs), `SECURITY_RELIABILITY_OPERATIONS.md`,
`POOL_MULTI_TENANT_ARCHITECTURE.md` (the SaaS lens material) and
`IMPLEMENTATION_ROADMAP.md` §7 (gates G0..G9 and G7A).

Read `references/pillars.md` when you are working through a review, and
`references/landing-zone-controls.md` when the question is what the account
guardrails will allow.

## What a review here is actually for

A generic Well-Architected review asks open questions and gets open answers:
*do you encrypt data at rest?* Yes. *Do you have runbooks?* Yes. That review
is worth very little to this platform, because this platform has already
written down what it will do — 102 numbered NFRs, thirty-two principles, ten
gates with named evidence, and a bill of materials where every component has
an ID and an owner.

So the useful question is not "does this design follow best practice" but
**"where does this design fail a target this project has already committed
to, and what does that do to its gate?"** A review that produces advice has
failed. A review that produces a numbered gap against an NFR, with the gate
it blocks, has succeeded — because that is a thing an owner can accept,
reject or schedule.

The second job is anticipation. Nothing is provisioned before G0, so a
review's other value is catching the design decisions that a landing zone
would later refuse — a Lambda outside a VPC, a bucket without Object Lock, a
KMS key without rotation — while they are still cheap to change.

## Procedure

1. **Scope it.** One design, one ADR, one work package or one context slice.
   A review that spans two contexts' authority produces findings nobody owns.
2. **For each pillar, find the written target first.** The NFR family, SLO
   or principle that already governs this. If there is none, that absence is
   itself the finding — an unstated target (P-04: thresholds are recorded
   before the measurement that uses them).
3. **Check the design against the target**, not against your instincts. Cite
   the ID. "This is under-instrumented" is unusable; "NFR-OBS-003 requires
   bounded-cardinality metrics and this design adds a per-tenant dimension"
   is a finding.
4. **Check the tenancy overlay** on every pillar, not just Security. In a
   pooled cell, reliability, performance, cost and operations are all
   per-tenant questions. One tenant's retry storm is another tenant's
   availability incident.
5. **Check what the guardrails will do to it** —
   `references/landing-zone-controls.md`. A proactive control rejects a
   CloudFormation resource before it is provisioned, so a design that
   assumes it can be fixed later cannot be.
6. **Record each gap with an ID, a severity and a gate.** Severity is about
   reversibility, not effort: a gap that can only be fixed by migrating data
   or retracting an external effect outranks one that is a redeploy.
7. **Say what you did not review and why.** A review with no stated scope
   limit reads as complete and is not.

## Review record format

```markdown
# Well-Architected review: <scope>

Reviewed: <date> · Against: <documents and IDs> · Gate: <G-n>

## Findings

| # | Pillar | Finding | Written target it misses | Severity | Gate impact |

## What was not reviewed, and why

## Evidence required before the gate
```

Findings numbered `WA-1..n` within the review. Do not allocate repository
requirement or ADR identifiers from inside a review; propose them, and let
the change that fixes the gap allocate them from `main` after rebasing.

## The six pillars, in one line each

The detail — what this platform's answer already is, what to check, the IDs
that are the evidence, and the failure mode — is in `references/pillars.md`.

| Pillar | The question that actually bites here |
| --- | --- |
| Operational excellence | Can an operator tell *which tenant* is affected, and is every irreversible operator action receipted, idempotent and attributable? |
| Security | Is authority derived from verified identity plus admission on every request, or is something else — a header, a network position, a key name — deciding? |
| Reliability | Does the design still hold when the effect already happened but the acknowledgement did not? |
| Performance efficiency | Are the numbers written down before the benchmark, and is the skew between tenants measured rather than assumed? |
| Cost optimization | Is there a cost per outcome, and does a pooled resource have an allocation policy rather than a per-tenant tag fantasy? |
| Sustainability | Is anything running that no request needs — idle compute, unused renditions, retention nobody chose? |

## The SaaS lens is not optional here

`POOL_MULTI_TENANT_ARCHITECTURE.md` cites the AWS Well-Architected SaaS
Lens, and in a pooled cell the lens questions are the sharpest ones in the
review. Four of them recur:

- **Tenant isolation** is a property of the code path, not of the account
  layout. Shared infrastructure is not isolation (P-08). Ask what proves it,
  and the answer must be a paired Tenant A / Tenant B / platform fixture that
  fails when the isolation is removed — not a policy document.
- **Tenant-aware operations.** Every log, metric, alarm, trace and runbook
  step must be able to answer "which tenant" without putting a tenant ID
  into a metric dimension. Attributes, not dimensions (NFR-OBS-003).
- **Noisy neighbour** is a design property, not an incident category.
  Admission is hard, usage is reserved, and one tenant's burst is bounded
  before it becomes another tenant's latency (P-09).
- **Tenant cost** in a pool is an estimate produced by a scoped usage ledger
  and an approved allocation policy. A design that promises exact per-tenant
  cost from resource tags is promising something a pool cannot give.

Companion skill `ev-saas-tenancy-models` covers how the isolation model is
chosen and defended; this skill covers how a design is reviewed against it.

## Landing-zone controls: design for what will reject you

The account guardrails come in three behaviours, and the difference matters
at design time rather than at deploy time:

| Behaviour | Mechanism | When it acts | Consequence for a design |
| --- | --- | --- | --- |
| **Preventive** | Service control, resource control and declarative policies | On the API call | The action is refused. Nothing partial happens |
| **Detective** | Config rules | After the resource exists | You get a finding, and drift to explain |
| **Proactive** | CloudFormation hooks | Before provisioning | The stack fails. A non-compliant resource never exists |

Guidance is a separate axis: **mandatory** controls protect the landing
zone's own resources, **strongly recommended** ones encode common practice
for a multi-account environment, and **elective** ones lock down what an
enterprise commonly restricts.

Two consequences worth designing around:

1. **Proactive controls are the ones that change how you write the
   template.** They are CloudFormation hooks, so a resource that fails one is
   never created. "We will turn encryption on afterwards" is not a plan.
2. **A control can contradict this platform's own rules.** The clearest case
   is X-Ray: a strongly-recommended API Gateway control requires X-Ray
   tracing on a REST API stage, and this repository's `archcheck` bans the
   X-Ray SDK outright. That is a real conflict and it needs an ADR that
   either lifts the ban for the infrastructure-level tracing or records the
   control as one this landing zone will not enable — not a silent choice at
   deployment time. `references/landing-zone-controls.md` lists the conflicts
   known so far.

## Pre-G0: this skill designs and reviews, it provisions nothing

No account, organizational unit, service control policy, Config rule, hook
or landing zone is created by anything this skill produces. The cloud tier of
the pre-G0 boundary stays closed until `docs/gates/G0.md` reads
`Status: Approved`, and `scripts/verify_artifacts.py` enforces that
mechanically. What a review may produce is a document, an ADR proposal, a
BOM row proposal and a list of gaps.

If a review concludes that a control should be enabled or an OU restructured,
that is an ADR and a gate decision, and it names the owner rather than
performing the change.

## Failure modes this review is meant to catch

- **A claim with no measurement behind it.** "Highly available" with no SLO,
  no error budget and no burn-rate alert. The pillar table in
  `SOLUTION_ARCHITECTURE.md` §11 is a set of claims; a review tests them.
- **A number chosen after the results were visible** (P-04). This voids the
  evidence and it is one of the few findings that cannot be fixed by
  changing the design — only by re-running the measurement.
- **Security reviewed and the other five pillars waved through.** Cost and
  performance gaps in a pooled system become isolation gaps: the usual way
  one tenant reads another's data is a cache added for speed.
- **A control assumed rather than checked.** "Config will catch it" — only if
  a detective control for it is enabled in that OU and Region, and only after
  the resource exists.
- **Reviewing the diff instead of the design.** The interesting failures are
  in what the design does not do: the retry it has no budget for, the tenant
  it cannot fence, the effect it cannot prove happened once.
- **Advice instead of findings.** If a line in the review cannot be accepted,
  rejected or scheduled by an owner, it is not a finding.
