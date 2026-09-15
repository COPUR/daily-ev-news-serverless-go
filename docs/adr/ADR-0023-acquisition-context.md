# ADR-0023: Acquisition context and compliance-first collection

Status: Proposed

Date: 2026-09-13

## Context

Acquisition is the first business context this repository wrote from nothing
rather than merged from a contribution. It landed on 2026-09-13 as a complete
slice: domain, use cases, storage adapters and both catalogued facts. No record
named it, and the `Scope:` paragraph of [G0](../gates/G0.md) still listed only
the shared kernel, the contracts and the Content slice of ADR-0022. This ADR
closes that gap and states what the context decided, because a context that
exists in code and in no record is exactly the silent inconsistency the review
process is meant to prevent.

The context answers P-31 (compliance-first acquisition): what this platform may
collect is bounded by what it promised, not by what a request would succeed at.

## Decision

1. **A source is collected from only under recorded promises.** `Compliance`
   binds the pace, the identification, the robots decision and whether an access
   wall has an issued credential. A policy whose promises stop holding is
   disabled by the same command that revises them, rather than left enabled with
   a stale promise.

2. **A paywall or login with no issued credential is an unconfigured connector.**
   It is never a target to work around. The refusal is in the constructor, so
   there is no code path that collects from one.

3. **The robots decision expires.** A check never made and a check made more
   than 24 hours ago are the same thing for a scrape. A feed or an API does not
   answer for robots.txt, and the method decides which rule applies.

4. **A platform definition and a tenant's subscription are separate
   aggregates.** A subscription binds an exact definition version, so a
   definition that changed or was disabled stops its subscribers rather than
   silently changing what they collect.

5. **A run's batch limit is fixed when the run is accepted.** A policy change
   mid-run cannot turn a bounded read into a crawl.

6. **Two facts cross the context boundary and no more:** EVT-ACQ-001
   `raw.item.accepted.v1` and EVT-ACQ-002 `acquisition.run.completed.v1`. Every
   policy change stays local. What a tenant decided about a source is that
   tenant's business, and exporting it would make an administrative step another
   context's dependency.

7. **No deployable yet.** The use cases are reachable only in-process. A
   deployable waits on the identity decision (ADR-0006), like Content's.

## Consequences

### Positive

- The promises are in the domain, so the compliance rules are testable offline
  and are not a property of whichever adapter happens to make the request.
- A tenant's source configuration never leaves the tenant.

### Negative and accepted risks

- There is no fetcher. An outbound HTTP client and the egress controls it must
  honour are cloud-tier concerns and are excluded from the G0 exception, so the
  compliance rules are currently proven against a port and not against traffic.
- The robots freshness rule is deliberately not re-run on rehydration: a stale
  policy must stay readable to be fixable. Staleness is caught at `AuthoriseRun`.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Compliance as adapter configuration | It would make the promise a property of a deployment rather than of the decision, and untestable without one |
| A tenant subscribing to a definition by key | A key survives a change of terms; binding the version is what makes a changed definition stop its subscribers |
| Publishing policy changes as integration facts | It would make another context depend on a tenant's administration |

### Affected requirement, NFR and principle IDs

P-06 (explicit scope), P-07 (verified identity), P-12 (dependencies inward),
P-13 (one deployable, one role), P-31 (compliance-first acquisition).
Events EVT-ACQ-001 and EVT-ACQ-002.

### Enforcement

`make verify`, which runs `archcheck` (layer table and dependency admission),
`repocheck`, the module-wide `TestTenantIsolation*` family, and `covercheck`
against the per-layer floors. The compliance rules are held down by
`internal/acquisition/domain/compliance_test.go`; the subscription binding by
`TestASubscriptionBindsAnExactDefinitionVersion`.

### Ratified at

G0.

## Related backlog items

WP-0.3 (grant register), ADR-0006 (identity provider), ADR-0003/0004 (AWS SDK
admission, which a real storage adapter and an outbox relay both need).
