# ADR-0033: Operator surfaces derived from each context's code, and a local console that composes them as a developer harness

Status: Proposed

Date: 2026-09-20

## Context

Eight bounded contexts are built under the owner's implementation exception
(`docs/gates/G0.md`): Acquisition, Content, Duplicate resolution, Newsletter,
Workflow operations, Tenant Management, Product catalog and the CPO
intelligence read pilot. `test/pipeline` drives a story from source to
newsletter through all of them in one process. Exactly one has an HTTP
surface — Content, under `/v1/tenants/{tenantId}/articles` (ADR-0022) — and
exactly one deployable exists, `cmd/content-editorial-api` (FN-API-16).

The owner has asked for every pipeline component to have a UI and a UX. Three
decisions already on record constrain how that can be answered before G0:

- The target dashboard is a separate Vite/TypeScript SPA deployed from
  S3/CloudFront (`DEVELOPMENT_PLAN.md` §8.3; BOM EDGE-03/04, S3-03) and the
  domain architecture disposes of it as "build separately; keeps backend
  repository Go-native" (`DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` §12). No JS
  toolchain is admitted here, and admitting one is a supply-chain decision
  with its own CI, inventory and review rules.
- A `cmd/<deployable>` composes one context (`DEVELOPMENT_PLAN.md` §2.2) and
  is created only with its BOM ID, IaC function, execution role and
  requirement IDs (ADR-0021, G0 exception scope). A process that composes
  every context is therefore not a deployable and cannot live under `cmd/`.
- The cloud data tier (DynamoDB and S3 adapters, WP-2.1) is locked until G0
  reads `Approved`. Everything a UI shows before then runs over the in-memory
  adapters the contexts already have.

A fourth constraint surfaced only by trying: the transport's principal and
admission ports, and the request-context key a verifier attaches the
principal under, lived inside Content's inbound adapter. That key is
unexported. A second context's handler could not read a principal Content's
verifier attached, so one process serving two contexts behind one verifier
could never work — not by policy but by construction. That is what stopped
any multi-context surface, local or otherwise, from being written.

Two agent definitions added in #27 (`.claude/agents/ev-ux-researcher.md`,
`ev-ui-designer.md`) already fix how a surface is derived here: verbs come
from the transition table, presentation is keyed on the closed refusal set,
grants are what the application declares, and nothing is invented. This ADR
adopts that as the rule for every context, not only Content.

WP-1.6 (developer harness: "deterministic fixtures, local handler tests,
make targets, one-command documented verify") is the work package that
cannot proceed coherently without this decision.

## Decision

1. **The transport's admission ports live once, in
   `internal/platform/httpauth`.** `PrincipalSource`, `AdmissionSource`, the
   request-context key, `WithVerifiedPrincipal`, `RequestContextPrincipals`
   and `TenantContextFor` — which derives the `TenantContext` and collapses
   every failure into `401 unauthenticated` or `403 not_admitted` with a fixed
   message — are the platform layer's, and every context's inbound adapter
   uses them. Content keeps its exported names as aliases so nothing written
   against it changes; its wire output is byte-identical.

2. **Every context gets an inbound HTTP adapter under
   `internal/<context>/adapters/inbound`**, built to the same shape as
   Content's: a `Handler` with `Routes()`, a closed refusal set in a
   `problem.go`, wire types separate from application results in a
   `response.go`, strict bounded JSON decoding, and paired
   `TestTenantIsolation*` fixtures through the routes. Tenant-owned routes
   are under `/v1/tenants/{tenantId}/...` (ADR-0022 decision 3); platform
   routes under `/v1/platform/...`; bootstrap routes under `/v1/session/...`.
   Each route is mapped to the BOM deployable already allocated for its
   context (FN-API-02, -05, -07, -08, -09, -10); a route that no BOM row
   serves is marked **harness-only** in that context's surface document, with
   the reason, and is never presented as a target route.

3. **A context's operator surface is derived from its code and recorded in
   `docs/aws-serverless/operator-surfaces/<context>.md`.** The document
   reproduces the transition table from the domain file it cites, lists the
   routes with their use case, grant, success status and BOM row, the refusal
   set with the domain and application errors each code maps from, the
   actors and what the platform can prove about them, and one screen per
   aggregate list and detail with verbs by state. A verb, state, role or code
   absent from the code is absent from the surface. These documents are what
   the §8.3 SPA is built from; they are not a substitute for it.

4. **A local operator console composes every context's inbound adapter in
   one process, as a developer harness at `test/localconsole`.** It is placed
   at the integration-test position deliberately: `test/` is the one place
   where wiring real adapters across contexts is permitted, `test/pipeline`
   already does exactly that, and `tools/archcheck` forbids shipped code from
   importing anything under it. The console serves stdlib `html/template`
   pages with no client-side script, mounts each context's real `Routes()`
   under `/v1/...`, and its own pages act only by issuing requests to those
   routes — so what an operator sees is keyed on the real status and
   `{code, message}` a browser would receive, never a mock. The operator is
   established through ADR-0029's local development credential class, which
   confers no authority; admission is answered by Tenant Management
   in-process over its in-memory store. The console has no BOM ID, is never
   built by `make build-arm64` (which iterates `cmd/*` only), is not a
   deployable, is not the dashboard of §8.3, and refuses to start when any
   deployed-runtime marker is set. One page is not a context's surface: a
   harness-only Relay stage stands in for the outbox relay deployables
   (FN-EVT-01/FN-EVT-02) that do not exist yet, delivering Acquisition's
   committed facts to Content's normalizer and Content's to Duplicate
   resolution's projector in process, under the operator's admission to
   Content, the way `cmd/pipeline-worker` and `test/pipeline` do inline. It
   mounts no route because a relay has none; it is the one press that makes
   the console a pipeline rather than eight islands, and it is labelled as
   the stand-in it is.

5. **Left open, deliberately.** Whether `LocalTokenVerifier` (ADR-0029)
   moves from Content to `httpauth` — it is context-agnostic and belongs
   there, but moving it is a second shared change and this one is kept to the
   ports and the key. Whether the console's page structure seeds the §8.3
   SPA's information architecture. The cloud data tier, unchanged and locked.

## Consequences

### Positive

- Every pipeline component is reachable over HTTP with a verified tenant
  context, refuses identically, and can be driven end to end on a laptop with
  no cloud credential (P-32).
- The UX of every context is a derived artifact with a cited source, so a
  reviewer can check a screen against a transition table rather than against
  an opinion.
- The console gives the owner what was asked for — a UI and a UX per pipeline
  component — without contradicting §8.3, §12 or §2.2, and without admitting
  a toolchain.

### Negative and accepted risks

- Seven new adapters is seven new refusal sets to keep honest. Each is tested
  against the domain's error codes, but a code added to a domain later
  without a route mapping is a silent gap until the surface document is
  re-derived. A drift check comparing `problem.go` to `domain/errors.go` is
  a candidate follow-up, not part of this decision.
- The console under `test/` can import anything. It is trusted not to hold a
  business rule by review, not by the analyzer. Its pages act only through
  the mounted routes, which is the enforceable version of that trust: a rule
  the console needed would have to bypass a route to exist.
- A harness that is pleasant to use will be mistaken for a product. Its home
  page, its process name and this record all say what it is.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| A `cmd/local-console` deployable composing every context | Rejected: `DEVELOPMENT_PLAN.md` §2.2 gives a deployable one context, and a `cmd/` needs a BOM row, IaC function and execution role it would never have. Building it for arm64 Lambda would produce a bootstrap for something that must never deploy |
| Stand up the §8.3 Vite/TypeScript SPA in this repository | Deferred: it needs a toolchain admission in `tools/config/dependency-inventory.json`'s regime extended to npm, a CI job, the §8.3 supply-chain rules (typecheck, DOM XSS sink guard, PKCE, strict CSP) and an amendment to DIA §12. That is its own ADR; this one produces the surface documents it would consume |
| One console per context | Rejected: the operator's job is the pipeline. A stage-by-stage view that cannot follow a story from acquisition to newsletter is seven consoles, not a harness |
| Keep the ports in each context's adapter | Rejected by construction: an unexported key in one package cannot be read by another, so no single-process composition is possible while each context owns its own |
| Derive surfaces by hand from the package documents | Rejected: the documents are Proposed and the code is what a browser receives (ev-ui-designer). A hand-kept verb list drifts from the table, and the table is the specification |

### Affected requirement, NFR and principle IDs

TEN-001..004, NFR-TEN-001, NFR-TEN-003, NFR-MNT-001, NFR-MNT-002; P-06,
P-07, P-11, P-12, P-13, P-32. ADR-0022 (route shape, port to Media), ADR-0029
(the operator's credential class).

### Enforcement

- `tools/archcheck`: `internal/platform` may import only the standard library
  and the shared kernel; `internal/*/adapters/inbound` may import `platform`;
  no shipped layer may import `test/`. All three are existing rules.
- `internal/platform/httpauth`: a test proves a principal placed under a
  foreign context key is not read, and `TestTenantIsolationEveryAdmissionNegativeCollapsesToOneRefusal`
  ranges over every `tenanttest` negative and requires the same 403.
- Per context: `TestTenantIsolation*` through the routes — Tenant A's
  aggregate is 404 for Tenant B on reads and refused on commands, every
  negative is 403, a missing principal is 401, a platform context is refused.
  `make test-tenant-isolation` counts them module-wide.
- `test/localconsole`: a test proves it refuses to start with
  `AWS_LAMBDA_FUNCTION_NAME`, `AWS_EXECUTION_ENV` or
  `AWS_LAMBDA_RUNTIME_API` set; a test proves the verbs a screen offers equal
  the transition table's; every stage test runs over Tenant Management's real
  use case and seeded store, and one proves that a tenant the store never
  seeded, and a context the tenant holds no authority binding for, are
  refused through the page; `make build-arm64` iterates `cmd/*` only, and
  `make run-console` and `make run-local` (the same console with two tenants,
  a cover asset and a data directory under `build/`) are the ways the console
  is started.
- Each `docs/aws-serverless/operator-surfaces/<context>.md` cites the domain
  file whose transition table it reproduces.

### Ratified at

Reviewed at WP-0.4 with the other decisions; accepted or rejected at G0. The
adapters and the console are WP-1.6 harness material and G1 candidate
evidence; none of it is evidence that any gate passed.

## Related backlog items

WP-1.6, WP-4.x (Acquisition surface), WP-5.1..5.3, WP-6.1, WP-7.2, WP-0.8
(client scope migration: every route here is a named grant, not `baseline`).
