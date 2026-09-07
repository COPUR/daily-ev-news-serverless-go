---
name: ev-architecture-audit
description: How to run and write up an architecture drift audit - detecting contaminated domains, missing ports, primitive obsession, cycles and boundary violations in a codebase, classifying findings by priority, and reporting compliance as measured metrics and a phased cleanup plan instead of dates. Use this whenever the user asks to audit, assess, analyse or review an existing codebase or module for architecture compliance, technical debt, DDD or hexagonal conformance, "why are there two architectures", capability inventory (WP-0.1), or wants a migration or cleanup plan; also when a review turns up more than a handful of boundary findings.
---

# Architecture drift audit

Sources this adapts: the owner's banking-platform architectural analysis
(drift root cause, contamination inventory, phased extraction, compliance
metrics), the current platform's guardrail configuration files, and this
repository's principles (`docs/aws-serverless/ARCHITECTURE_PRINCIPLES.md`,
especially P-03, P-11, P-12, P-14, P-29) and roadmap (WP-0.1 capability
inventory, M8 scope classification).

## Why the report shape matters

Drift is gradual: a persistence annotation here, a helper import there, a
service that grew a business rule. An audit is useful only if it (a) measures
the drift so the next audit can show movement, (b) explains the root cause so
the fix is a guardrail and not a cleanup sprint, and (c) orders the work so
the most authoritative aggregates are extracted first. Progress is reported
as compliance measured against recorded thresholds, never as percentage of a
plan or a calendar (P-03, P-04).

## Procedure

1. **Establish the reference shape.** Name the target layout (this
   repository: development plan §2.1, layer table §2.2) and the principle IDs
   the audit tests against. If two shapes coexist in the codebase, say which
   one is the reference and why, before listing findings.
2. **Scan mechanically first.** Run the fitness tools where they exist
   (`make archcheck`, `make repocheck`, `verify_artifacts.py`); for another
   codebase, write a small throwaway import scanner rather than reading every
   file. Collect: infrastructure imports or tags in domain types; ports
   declared or missing; repository access from handlers or routes;
   cross-context imports; package cycles; primitive-typed identifiers and
   money; helper/util packages; hard-coded tenant or sentinel values; secret
   literals. Count each class.
3. **Read the authoritative aggregates by hand.** For every aggregate the
   context map names, check invariants live in the aggregate, transitions are
   explicit, and cross-aggregate effects go through events or commands.
4. **Classify each finding.** Priority by authority and blast radius: root
   aggregates and anything that writes an authoritative fact first;
   supporting entities second; value objects and cosmetic naming last.
   Record file, rule ID, principle ID, and the extraction needed.
5. **Find the root cause.** Missing guardrail, missing template, framework
   convenience, or a decision never recorded. The remediation list must start
   with the guardrail that prevents recurrence (repeated-failure rule).
6. **Plan by extraction phase, not by date.** Typical order: pure domain
   model with separate persistence records and mappers; ports in
   application; adapters; use-case layer; tests at each layer. Each phase
   names its exit evidence and the fitness rule that locks it in.
7. **Record thresholds before the next measurement.** Domain purity,
   architecture-test coverage, cycles, port coverage, repository-pattern
   compliance: write the target numbers into the report now (P-04).

## Report template

```markdown
# Architecture audit: <scope>
Status: Proposed findings | Date | Reference shape and principle IDs

## Summary (five sentences maximum)
## Root cause
## Findings
| # | File or package | Finding | Rule / principle | Priority | Extraction |
## Metrics
| Metric | Measured now | Target (recorded before next audit) | Measured by |
## Cleanup plan
| Phase | Scope | Exit evidence | Guardrail that locks it in |
## Not assessed and why
## Verification performed
```

Keep numbers in the tables, not the prose. Name what was not assessed. If
the audit is of the current Node platform for WP-0.1, map each capability to
`port`, `edge-alias`, `retain`, `companion`, `defer` or `retire` and note the
open readiness items it depends on (roadmap R-26); legacy CPO `tenantId` is
a CPO execution shard, never a `TenantId`.
