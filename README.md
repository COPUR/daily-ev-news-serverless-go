# Multi-Tenant News Platform — Go/AWS Serverless Architecture

> **Status:** Pre-G0 architecture baseline with an owner-recorded
> implementation exception (ADR-0021). That exception covers application code
> under `internal/`, `contracts/`, `tools/` and `test/`, the Go module
> identity, the Makefile, `.tool-versions` and the `pr-verify` workflow, and
> `cmd/` only for a deployable whose BOM ID, IaC function, execution role and
> requirement IDs are recorded with it. [`docs/gates/G0.md`](docs/gates/G0.md)
> is the governing record: it names the bounded contexts admitted so far, the
> ADR behind each one that has one, and the single deployable
> `cmd/content-editorial-api`.
> Code written under the exception is Proposed and carries no authority. No AWS
> provisioning, production deployment, data migration, or authority cutover is
> authorized by this repository.

Canonical repository: `COPUR/daily-ev-news-serverless-go`

The repository name and the Go module path
`github.com/COPUR/daily-ev-news-serverless-go` are unchanged and are opaque
identifiers (ADR-0031 clause 1, preserving ADR-0021 clause 2): they name this repository, not the subject scope of the
platform. Only the product framing changed, and no rename is implied by it.

This private repository contains the decision package and generated diagrams for
a proposed Go-native AWS serverless platform for multi-tenant news publishing.
The platform is general-purpose rather than tied to a single subject: news scope
is differentiated per tenant, and a tenant's editorial remit and its **tenant
persona** — a first-class named concept — decide what that tenant publishes.
ADR-0031 records that positioning; the CPO and EPDK intelligence capability is
planned for extraction into a separate product under ADR-0031. The repository
separates reviewed architecture artifacts from the current Node.js/MongoDB
runtime while keeping that runtime the sole authority until each tenant/platform
scope cohort and bounded context passes an explicit cutover gate.

The proposed SaaS isolation model is **Pool**: eligible tenants share one
environment cell while tenant identity, data, events, cache, model work, usage,
and credentials remain explicitly scoped. **Silo** is Conditional and uses the
same contracts and release artifacts only after a measured isolation trigger.

## Start here

- [Architecture package](docs/aws-serverless/README.md)
- [Pool multi-tenant architecture](docs/aws-serverless/POOL_MULTI_TENANT_ARCHITECTURE.md)
- [Go repository decision plan](docs/GO_AWS_SERVERLESS_REPOSITORY_PLAN.md)
- [Implementation project plan](docs/aws-serverless/IMPLEMENTATION_PROJECT_PLAN.md)
- [Requirements traceability](docs/aws-serverless/REQUIREMENTS_TRACEABILITY.md)
- [Architecture principles](docs/aws-serverless/ARCHITECTURE_PRINCIPLES.md)
- [Non-functional requirements](docs/aws-serverless/NON_FUNCTIONAL_REQUIREMENTS.md)
- [Development plan](docs/aws-serverless/DEVELOPMENT_PLAN.md)
- [Implementation roadmap](docs/aws-serverless/IMPLEMENTATION_ROADMAP.md)
- [Media and Document Storage architecture](docs/aws-serverless/MEDIA_AND_DOCUMENT_STORAGE_ARCHITECTURE.md)
- [Tenant access implementation plan](docs/aws-serverless/TENANT_ACCESS_IMPLEMENTATION_PLAN.md)
- [Invariants and boundaries](docs/aws-serverless/INVARIANTS_AND_BOUNDARIES.md)
- [Target API catalogue](docs/api/API_CATALOGUE.md) with the generated [OpenAPI skeleton](docs/api/contracts/openapi-v1.yaml)
- [Architecture decision records](docs/adr/README.md), including ADR-0031
  (general-purpose news positioning and the tenant persona) and ADR-0031
  (CPO and EPDK intelligence extraction to a separate product)
- [Gate records](docs/gates/README.md) (G0 is not held)
- [Naming and guardrails](docs/NAMING_AND_GUARDRAILS.md)
- Project skills for Claude Code: `.claude/skills/` (principles, scope-first Go, change governance, dependency admission, hexagonal boundaries, architecture audit, source-policy acquisition, newsroom domain map, DDD context design, multi-agent ownership,
  AWS Well-Architected review, SaaS tenancy models)
- [Source provenance](docs/SOURCE_PROVENANCE.md)
- [Current API catalogue snapshot](docs/current-platform/API_CATALOGUE.md)
- [Current data-ownership snapshot](docs/current-platform/CURRENT_DOMAIN_DATA_OWNERSHIP.md)
- [Current API inventory by bounded context](docs/current-platform/API_CATALOGUE_BY_BOUNDED_CONTEXT.md)
- [Route-to-operation disposition (WP-0.1)](docs/current-platform/ROUTE_TO_OPERATION_DISPOSITION.md)

PlantUML source under `docs/aws-serverless/diagrams/` is authoritative for each
frozen source/render pair. Those pre-tenancy diagrams are historical context;
the pooled-tenancy prose/catalogues and manually reviewed source-only Mermaid
view are normative until the architecture owner accepts WP-0.4's pinned
renderer-container ADR before G0. SVG files
under `rendered/` are generated outputs and must not be edited directly.

## Status vocabulary

- **Current:** implemented in and authoritative through the Node.js/MongoDB
  platform.
- **Proposed:** designed here but not provisioned.
- **Conditional:** permitted only after its documented evidence and approval
  trigger passes.
- **Deferred:** deliberately outside the first serverless release.

`Pool` and `Silo` describe tenant placement, not implementation status or data
authority. Neither authorizes provisioning or cutover.

## Local verification

```sh
python3 scripts/verify_artifacts.py
sh scripts/verify_proposed_plantuml.sh
scripts/verify_rendered_diagrams.sh
```

After any intentional artifact change, regenerate the integrity manifest and
then verify again:

```sh
python3 scripts/verify_artifacts.py --write-manifest
python3 scripts/verify_artifacts.py
```

`--write-manifest` writes only when there are no errors, so it cannot pin
something the same run would refuse. A file that is not text — a compiled
executable, or a payload behind a text header — stops the regeneration rather
than being recorded as expected content. The remedy is to delete the file, not
to re-run the flag, which refuses with it; if the content genuinely belongs,
its path goes in the `exceptions` list of
`tools/config/committed-content.json`, with the reason beside it — a reviewed
change, never available to a compiled executable, and read by `tools/repocheck`
too, so the two gates cannot disagree about it. A build output that
`git check-ignore` matches and git does not already track is exempt and does
not trip this, so a stray `./archcheck` or anything under `build/` is left
alone.

The verifier also enforces the pre-G0 boundary in two tiers. Code (Go
sources, `go.mod`, Makefile, `internal/`, `tools/`, `test/`, `cmd/`) is
permitted only under the owner's recorded implementation exception in
`docs/gates/G0.md` (ADR-0021). Cloud material (SAM/CloudFormation/Terraform
templates, deployment workflows, AWS credential actions, credential or
APK files) fails verification until that record reads `Approved`. A workflow
requesting `id-token: write` is refused outright, `Approved` or not. Every
record under `docs/adr/` is checked for a valid status, date, template
sections and index row.

Code verification (no cloud credentials needed):

```sh
make verify
```

To run the whole proposed pipeline on one machine — every context's real
adapter over in-memory stores, behind the local operator console — see
[docs/LOCAL_DEVELOPMENT.md](docs/LOCAL_DEVELOPMENT.md) (`make run-local`). It is
a developer harness under ADR-0033, not an environment: G0 is `Not held`, and
nothing that runs in it is gate evidence.

The CI workflow uses read-only GitHub permissions, an exact commit pin for every
action, and no AWS credentials or deployment permissions. The proposal gate
downloads only the exact PlantUML release recorded in `tools.lock.json`, rejects
non-HTTPS redirects and oversized responses, and verifies SHA-256 plus the JAR
main class and embedded version before Java loads it. Separately, its portable
diagram gate decodes each SVG's embedded PlantUML source and requires an exact
match with the authoritative `.puml` file, XML-parses it, and rejects active or
external SVG content. Pull requests cannot change rendered SVGs until the
architecture owner accepts WP-0.4's full renderer container; the resulting
current views are G0 input and G0 ratifies, rather than first authorizes, that
ADR. The byte-for-byte re-render command is an additional controlled-environment
check and requires the renderer prerequisites described in the diagram
catalogue.

## Repository boundary

This repository intentionally contains no copied application source, secrets,
APK material, Postman credentials, runtime data, cloud credentials, or deployment
workflow. Implementation starts only after Gate G0. No license has been selected;
that remains an owner decision at G0.
