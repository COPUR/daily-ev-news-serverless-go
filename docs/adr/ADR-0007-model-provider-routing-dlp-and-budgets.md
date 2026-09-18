# ADR-0007: Model-provider routing, DLP, quality, fallback and budgets

Status: Proposed

Date: 2026-09-11

## Context

Decision register row 7 in `docs/aws-serverless/IMPLEMENTATION_ROADMAP.md` section 6
reads "Model-provider routing, DLP, quality, fallback, budgets", needed by WP-5.4,
noting AI-10 `media.correlate.v1` is registered under it;
`docs/GO_AWS_SERVERLESS_REPOSITORY_PLAN.md` lists the same as its seventh required
ADR. WP-5.4 builds the provider-neutral task gateway and WP-5.5 the adapters,
guardrails, DLP, cache and reservations; neither can start from prose, because
routing order, budget authority and the output contract are cross-cutting and become
irreversible once contexts call providers directly. WP-7A.5 waits here too, since
`media.correlate.v1` is the only model task outside M5.

Most of the substance is already settled and this record ratifies rather than reopens
it: P-23 in `docs/aws-serverless/ARCHITECTURE_PRINCIPLES.md`, section 6 of
`docs/aws-serverless/BILL_OF_MATERIALS.md` (AI-01..AI-09, the five initial task
contracts), section 8 of `docs/aws-serverless/SECURITY_RELIABILITY_OPERATIONS.md`
(call table, budget dimensions, cache-key composition, degradation order), section 6.3
of `docs/aws-serverless/SOLUTION_ARCHITECTURE.md`, CMD-AI-001 in
`docs/aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md`, section 7 of
`docs/aws-serverless/MEDIA_AND_DOCUMENT_STORAGE_ARCHITECTURE.md`. What they leave open
is the enforcement shape: where task policy lives as an artefact, what refuses a call
before a provider is reached, which numbers are recorded in advance, and who closes the
provider list. This record decides those and marks the residue. It is a pre-G0
proposal; the Node.js/MongoDB platform remains the sole authority.

## Decision

1. **One gateway, one port.** Every model call goes through the application
   `TaskGateway` port (AI-01) into the Model gateway generic context, which alone holds
   provider endpoints, credentials, model identifiers and task policy. A business
   context sends CMD-AI-001 and receives a proposal; `llm-task-worker` (FN-WRK-06,
   Q-05) and `media-storage-worker` (FN-WRK-31) are callers, not provider clients, and
   no domain or application package imports a provider type.
2. **No call without a registered task.** The task registry is a versioned contract
   artefact under P-14 holding, per task name and major version, the input and closed
   output schemas, allowed data classes, allowed provider and model or inference profile
   per environment, maximum calls, timeout, token and spend ceilings, fallback, stop
   condition, quality fixture family and owner. It opens with `news.localize.v1`,
   `news.translate.v1`, `news.homologate.v1`, `newsletter.refine.v1`,
   `scraper.proposal.v1` and AI-10 `media.correlate.v1`. An unregistered task, model or
   caller-supplied model identifier is rejected before any provider call.
3. **Routing order is fixed and policy-selected.** Deterministic rule or
   tenant-qualified exact-hash cache, then the primary approved model, then at most one
   bounded fallback, then the task's deterministic failure state (review-needed,
   delayed, original version, "no proposal"), then hard stop. Deployed configuration in
   every environment carries the AI-02 Bedrock Runtime adapter only, with the model or
   inference profile and Region pinned in the registry; AI-04 may not be enabled in any
   environment without a recorded data-processing agreement, egress allowlist entry and
   classification approval (P-22); AI-05 must be absent from every deployed
   configuration and a configuration naming it fails the build (AI-002). Registered
   policy alone selects the route, never a request body, header or model output (P-07).
4. **Output is closed-schema and advisory.** Output is parsed against the registered
   closed schema with strict unknown-field rejection; a deviation is a rejection, never
   a repair or a re-prompt. The result is a proposal with its own identity
   (`ProposedVariant`, or `model_proposed` for AI-10): it never advances an aggregate
   version, never emits a domain fact, and cannot authorize publishing, approval,
   secrets, configuration, infrastructure, data migration or any other irreversible
   action (AI-005). Identifiers, hosts or keys inside output are data, never decisions.
5. **DLP runs on input and on output.** Before the call: class check against the
   registered allowed classes (Restricted never enters a prompt, Confidential only as a
   bounded redacted extract, NFR-CMP-002), size and type validation, untrusted text
   isolated in a non-instruction position, prompt-attack checks. After the call: DLP
   re-scan before the proposal is stored, returned or logged. The deterministic
   validators (AI-08) hold hard-stop authority on both sides; a version-pinned Guardrail
   (AI-03) supplements them but is not a verdict and not the authorization system.
6. **Budget is reserved before the call, not alarmed after it.** The gateway reserves
   calls, tokens, wall time and spend for the tenant and the cell against DATA-12
   `tenant-usage` through the `TenantUsagePort` (FN-API-11) before the first provider
   call and settles actual usage at the terminal state; an abandoned reservation expires
   through FN-WRK-14. A refused reservation is an explicit audited refusal returning the
   deterministic failure state without reaching a provider, making model spend a hard
   admission dimension under NFR-TEN-005 alongside the NFR-CST-003 circuit.
7. **Bounded retries, no autonomous loop.** Two provider calls per task is the ceiling
   (primary plus one bounded fallback); `scraper.proposal.v1` and AI-10
   `media.correlate.v1` are each one call with no fallback per Security section 8 and
   roadmap REC-15, and a transport-level retry counts against the ceiling. The gateway has no planner, no
   tool-calling loop, no self-evaluation re-prompt and no path by which output selects
   the next call. No shell, browser, filesystem, fetch, AWS, secret, migration,
   catalogue, publishing or administrative capability is exposed to a model as a tool. A
   bounded model call is never called an agent (P-30).
8. **The gateway is tenant-local.** Every task request, prompt, retrieval input, cache
   item (AI-06), evidence record (AI-07), reservation and quality sample carries
   `DataScope`, and the cache key is composed so that a cross-scope hit is impossible by
   key construction. No cross-tenant retrieval, cache, evidence, training or
   fine-tuning; approved immutable platform inputs use a separate `PlatformScope`
   namespace, never a magic tenant. Semantic caching of fresh news stays disabled
   pending a separate staleness, cross-tenant and licensing decision (NFR-CST-002).
9. **Evidence is redacted and bounded.** Each attempt writes an AI-07 record carrying
   scope, task and version, input hashes, policy decision, route taken, provider and
   model version, tokens, latency, cost, validator and guardrail outcomes and terminal
   state. Raw sensitive prompts and outputs never enter logs, traces, events or metrics;
   provider and model names are log and trace attributes, never metric dimensions
   (NFR-OBS-003).
10. **Numbers are written before the measurement.** Per-task token, time, call and spend
    ceilings, the per-tenant and per-cell budgets and the SLO-AI-01 accepted-result
    threshold are recorded in the registry and the WP-0.4 cost worksheet before the
    WP-5.6 evaluation that measures them (P-04), and stay Proposed until G0 records the
    monthly ceilings and G5 accepts the quality evidence. The one value carried forward
    is `max_tokens=900` for X-bound localization, translation and homologation (AI-003),
    a model-output budget and not the deterministic X length postcondition.
11. **AI-10 registration.** `media.correlate.v1` takes sanitized metadata plus a bounded
    text extract from a promoted, validated version only, never a `reference_only`,
    `quarantined` or restricted-class object; one call, no fallback, hard stop to "no
    proposal", output validated against the Content read model and stored as
    `model_proposed`. A proposal cannot self-confirm: only a human confirmation emits
    `media.correlation.confirmed.v1`, and a changed asset content hash invalidates the
    approval (roadmap REC-15 for the extract source; roadmap WP-7A.5 and the
    `DocumentCorrelation` invariant plus EVT-MED-007 in
    `docs/aws-serverless/MEDIA_AND_DOCUMENT_STORAGE_ARCHITECTURE.md` for human-only
    confirmation and changed-hash invalidation).
12. **Explicitly left open.** The production provider list beyond Bedrock (each AI-04
    activation needs a data-processing agreement and a classification approval) and the
    exact model, inference-profile and Region values, closed by the AI/content owner and
    the security owner at WP-5.5 once G0 and G5 quota discovery reports Bedrock feature
    and model access; the ceilings of clause 10, closed by the platform owner at WP-0.4
    and G0; and whether a semantic cache is ever admitted, which needs its own record
    and a measured trigger. Until then deployed configuration carries Bedrock adapters
    only.

## Consequences

### Positive

- One choke point owns credentials, DLP, budget and evidence, so a new task or provider
  is a registry row plus fixtures, not a new trust boundary.
- An unregistered task and a refused reservation both fail before a provider is reached,
  bounding R-05 by construction rather than by alarm.
- The closed schema plus the proposal identity turn "model output became an authority"
  into something a build can decide once the checks below exist, rather than a standing
  review opinion.

### Negative and accepted risks

- One gateway adds a hop and latency to every task; WP-5.6 measures it against the
  editorial and NFR-MED-002 budgets.
- A registry change per new task slows experimentation; accepted, because the
  unregistered call is the failure this record exists to prevent.
- Bedrock-only deployed configuration concentrates availability risk; degradation to the
  deterministic failure state is the mitigation (NFR-AVL-012, RB-06) and a second
  provider stays Conditional.
- The ceilings are hypotheses until G5. A task that cannot meet SLO-AI-01 within two
  calls is made deterministic or rejected; the ceiling is not raised after results are
  visible (P-04).

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Provider SDK calls inside each business context | Duplicates credentials, DLP and budget per context and breaks the inward dependency rule (P-12, P-23) |
| Agentic planner or tool-calling loop over model output | Unbounded amplification with an untrusted proposal selecting the next action; barred by the no-generic-agent-runtime rule in `AGENTS.md` |
| Model output emitted as a domain fact or auto-approved publication | Contradicts AI-005 and the human authorization behind SEC-PUB-001 |
| Spend enforced by budget alarms only | Alarms detect after the spend; NFR-TEN-005 requires admission before the effect |
| Shared or provider-side semantic cache across tenants | Cross-tenant leakage, staleness on fresh news, unresolved licensing (TEN-006, NFR-CMP-005); deferred to its own record |
| Guardrails as the primary control | A guardrail pass is not a verdict; AI-08 validators must hold hard-stop authority |
| Caller-supplied model or prompt passthrough | A request field would grant routing authority (P-07) and defeat the model allowlist |

### Affected requirement, NFR and principle IDs

AI-001..AI-006, TEN-005, TEN-006, SEC-PUB-001, MEDIA-010 (after WP-0.3), NFR-CST-002,
NFR-CST-003, NFR-CST-005, NFR-CMP-001, NFR-CMP-002, NFR-CMP-005, NFR-TEN-003,
NFR-TEN-005, NFR-AVL-012, NFR-OBS-003, NFR-MNT-001, SLO-AI-01, P-04, P-06, P-07, P-09,
P-11, P-12, P-14, P-22, P-23, P-25, P-26, P-30. BOM: AI-01..AI-09, FN-WRK-06,
FN-API-11, FN-WRK-14, Q-05, DATA-12, OBS-05, OBS-11, RB-06. AI-10 and FN-WRK-31 are
allocated in roadmap REC-18 and specified in
`docs/aws-serverless/MEDIA_AND_DOCUMENT_STORAGE_ARCHITECTURE.md`; they enter the BOM
with WP-0.0 and are cited here on that basis.

### Enforcement

- **Exists today.** `tools/archcheck` already stops a context reaching a provider
  directly: `tools/config/architecture-boundaries.json` carries the named prohibition
  that `internal/*/` must not import `internal/platform/modelgateway/providers/`, fired
  by the analyzer's `boundary` rule, and its `third-party-in-core` rule rejects any
  third-party import — a provider SDK among them — in a domain, application or shared
  kernel package (P-12). `make verify-fast` and `make verify` run it with no cloud
  credential (P-32), and `pr-verify`'s single `go-quality` job runs `make verify` on
  every pull request.
- **To be added by the package that introduces the pattern.** The rule that would reject
  a provider client or a model-identifier literal outside the gateway adapter package,
  and the rule that would make a model task, cache or evidence key built without a
  `DataScope` value a violation, **do not exist yet**: `archcheck` reads string literals
  only against the `sentinel-tenant` regex, and no rule inspects a constructor's
  parameters. The provider-SDK-outside-adapters rule is a named WP-1.2 analyzer delta in
  the M1 section of `docs/aws-serverless/IMPLEMENTATION_ROADMAP.md` and is G1 evidence;
  the `DataScope`-parameter rule is a WP-1.2 and WP-2.1 deliverable at G2 and belongs in
  the definition of done of the package that first writes a model task key (P-29).
- **No registry check exists yet**, and clause 2 depends on it. Every task name and model
  identifier reachable from code must resolve to a registry row, and a deployed
  configuration naming the AI-05 local adapter must fail the build. `tools/repocheck`
  today runs exactly five checks — branch naming, hygiene including hard-coded tenant
  identifiers, committed compiled binaries, non-text content, and dependency admission — and none of
  them reads a task registry; no
  registry artefact exists in the repository either. WP-5.4 lands the registry and the
  check that reads it, and G5 is the gate at which it becomes evidence. Until then an
  unregistered task or model identifier is caught by review, not by the build, and this
  record says so rather than implying a check already catches it.
- **No contract-compatibility job exists yet.** The registry and the closed output
  schemas need a compatibility job with golden fixtures and strict unknown-field
  rejection. `pr-verify` runs one job today, `go-quality`, which runs `make verify`;
  there is no `contracts/` tree and no `test-contract` target in the `Makefile`. WP-1.3
  builds the contract toolchain and G1 is the gate at which this becomes evidence; the
  registry and task schemas it would check arrive with WP-5.4 and are re-evidenced at G5.
- **To be added by WP-5.5 and WP-5.6.** The fixture families — hostile corpus
  (injection, oversize, wrong class, secret-bearing input), input and output DLP
  negatives, schema-deviation rejection, reservation-refused, fallback-exhausted, and a
  no-loop assertion that a task issues at most its registered number of provider calls —
  **do not exist yet**, there being no gateway, adapter or task package in the
  repository; they are WP-5.5 and WP-5.6 acceptance evidence at G5.
- **Exists today, in part.** `internal/sharedkernel/tenanttest` supplies the Tenant A /
  Tenant B / Platform triple whose identifiers are deliberately identical, and
  `test/tenantisolation` runs it under `make test-tenant-isolation` and `make verify`.
  The model-gateway cases — the same triple extended over task request, cache key,
  retrieval input, evidence record and reservation, including the negative that a Tenant
  A key cannot reach a Tenant B cache item — **do not exist yet**, there being no such
  types; they are WP-5.4 and WP-5.5 deliverables and G5 evidence.
- **No IAM negatives exist yet.** The `llm-task-worker` role must be unable to publish,
  approve, write a business table, reach another context's secrets, or assume or pass the
  X delivery role. This repository holds no IaC template, stack, AWS account or execution
  role, and `make build-arm64` reports no deployables; WP-1.4 and WP-1.5 land the accounts
  and the SAM baseline at G1, the role itself arrives with WP-5.4, and G5 accepts its
  negatives.
- **Exists today.** `make verify` runs the checks above that exist, without a cloud
  credential (P-32), and its `docs-verify` target runs
  `python3 scripts/verify_artifacts.py`, which keeps this record's status, date, sections
  and index row honest (P-30). G5 accepts the measured quality, budget and DLP evidence
  against the pre-recorded thresholds.

### Ratified at

Reviewed in WP-0.4 as G0 evidence row 6 in `docs/gates/G0.md`; `Accepted` is required
before WP-5.4 builds the gateway. Reviewers per section 3.3 of
`docs/aws-serverless/DEVELOPMENT_PLAN.md`: AI/content owner and security owner for model
tasks, prompts and gateway policy, with the architecture owner for the record itself and
the tenant platform owner for the scope and reservation clauses. Verified at G5; clause
11 again at G7A.

## Related backlog items

WP-5.4, WP-5.5, WP-5.6, WP-7A.5, WP-0.3 (MEDIA requirement rows), WP-0.4 (cost worksheet
and ADR review), WP-6.2 (approval-hash input contract); G0 evidence row 6; roadmap
REC-15 and REC-18; RAID R-05; runbook RB-06; ADR-0004 (envelope for CMD-AI-001),
ADR-0006 (caller identity), ADR-0012 (Pool isolation), ADR-0017 (promoted-version read
path feeding AI-10); current platform `daily-ev-news-agent` item DDD-EDA-023 for
governed blocked-source continuity, which bounds the `scraper.proposal.v1` task (P-31).
