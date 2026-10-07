# Operator surfaces

Status: Proposed

Last reviewed: 2026-10-07

These are the documents [ADR-0033](../../adr/ADR-0033-operator-surfaces-and-the-local-console.md)
decision 3 requires: one per bounded context, each derived from that
context's code and recording what an operator can see and do through it.
Each reproduces the transition table from the domain file it cites, lists the
routes with their use case, grant, success status and BOM row, gives the
closed refusal set with the domain and application errors each code maps
from, names the actors and what the platform can prove about them, and
specifies one screen per aggregate list and detail with verbs by state.
Every document shares the same nine sections, in the same order, so a
reviewer can check a screen against a transition table rather than against
an opinion.

## The pipeline, in order

The local operator console (`test/localconsole`, ADR-0033 decision 4)
composes the contexts in this order; the Session stage comes first because
every other stage asks it the same question on every request.

| Order | Stage | Context | BOM deployable | Go package | Surface |
| --- | --- | --- | --- | --- | --- |
| 1 | Session | Tenant Management | FN-API-10 `session-api` (selection); FN-API-11 `tenant-admission-api` (decision, internal) | `internal/tenantmanagement` | [tenantmanagement.md](tenantmanagement.md) |
| 2 | Acquire | Acquisition | FN-API-02 `source-api` | `internal/acquisition` | [acquisition.md](acquisition.md) |
| 3 | Relay | none — the harness-only stand-in for the outbox relays FN-EVT-01/FN-EVT-02, which do not exist yet | none; a relay is a worker, not a route | `test/localconsole/stage_relay.go` over `internal/content/adapters/inbound` (normalizer) and `internal/dedup/adapters/inbound` (projector) | no surface document: it has no routes, verbs or refusal set of its own; [the local development runbook](../../LOCAL_DEVELOPMENT.md) describes what a press does |
| 4 | Deduplicate | Duplicate resolution | none of its own; reads target FN-API-01 `query-api`, the run command targets Q-04 and FN-WRK-05 | `internal/dedup` | [dedup.md](dedup.md) |
| 5 | Review | Content and editorial | FN-API-16 `content-editorial-api` (the one deployable built: `cmd/content-editorial-api`) | `internal/content` | [content.md](content.md) |
| 6 | Assemble | Newsletter | FN-API-05 `newsletter-api` | `internal/newsletter` | [newsletter.md](newsletter.md) |
| 7 | Runs | Workflow operations | FN-API-08 `operations-api` | `internal/workflowops` | [workflowops.md](workflowops.md) |
| 8 | Catalog | Product catalog | FN-API-07 `catalog-api` | `internal/catalog` | [catalog.md](catalog.md) |
| 9 | CPO | CPO intelligence (read pilot) | reads target FN-API-01 `query-api`; FN-API-06 `cpo-api` is M7 and serves nothing here | `internal/cpointelligence` | [cpointelligence.md](cpointelligence.md) |

A BOM row names the deployable that would serve a route in the target. Only
FN-API-16 has a composition root; every other row exists as a row, and its
context's adapter is composed only by the console. A route no BOM row serves
is marked harness-only in its document and is never presented as a target
route (ADR-0033 decision 2). The Relay stage is the one stage that is not a
context's surface: it is the console's in-process stand-in for the relay
deployables, delivering each context's committed facts to the next context's
inbound adapter under the operator's admission, at least once with idempotent
effects, exactly as `cmd/pipeline-worker` and `test/pipeline` do inline. It
is labelled harness-only on its page, mounts no route, and exists so the
pipeline can be driven end to end on a laptop (P-32).

## What these documents are, and are not

They are derived from code: each cites the domain file whose transition
table it reproduces, the application file whose grants it lists and the
adapter files whose routes and refusal codes it tabulates. They are
Proposed, like the code they describe, which was written under the owner's
implementation exception in `docs/gates/G0.md` and has no authority. They
are not the dashboard of `DEVELOPMENT_PLAN.md` §8.3: that is a separate SPA
these documents are input to, not a substitute for. They are not gate
evidence: G0 is `Not held`, and nothing here, nor anything that runs from
it, is evidence that any gate passed.

## How a document is kept current

A verb, state, role or code absent from the code is absent from the
surface. When the code changes — a transition added, a code mapped, a route
mounted — the document is re-derived from it, not edited around it, and the
change is recorded in the document's "Divergences from the earlier design"
subsection so a reviewer can see what moved. When a document is found stale
twice for the same reason, the answer is a check, fixture or guide rather
than a reminder (the repeated-failure rule in `AGENTS.md`): the drift check
ADR-0033 names as a candidate, comparing each adapter's `problem.go` with its
domain's error register, is the first such check owed.
