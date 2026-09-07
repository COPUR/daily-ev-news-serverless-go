---
name: ev-hexagonal-boundaries
description: Hexagonal and DDD boundary review for this Go repository - ports and adapters, aggregate purity, value objects over primitives, repository access only through application ports, named cross-package prohibitions in tools/config/architecture-boundaries.json, and the review checklist that goes with them. Use this whenever you add or review a package, port, repository, adapter, mapper, aggregate or value object, wire a composition root, see an archcheck "boundary", "cross-context" or "layer" finding, or the user mentions hexagonal, clean architecture, DDD, ports, adapters, contamination or drift.
---

# Hexagonal and DDD boundaries

Authoritative sources: `docs/aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md`
(context map, aggregates, invariants, ports), `docs/aws-serverless/DEVELOPMENT_PLAN.md`
sections 2.1–2.2 and 7.3, principles P-11..P-14 and P-16..P-17 in
`docs/aws-serverless/ARCHITECTURE_PRINCIPLES.md`, and the rule files
`tools/config/architecture-boundaries.json` and `tools/archcheck/check.go`.
The practice is adapted from the current platform's `ddd-hex-guardrails.json`,
`boundary-checklist.json` and `architecture-boundaries.json`, and from the
banking-platform hexagonal guardrails the owner maintains elsewhere; Java and
Node specifics are translated to Go below.

## The shape every context has

```text
internal/<context>/
  domain/        aggregates, value objects, domain events, domain services,
                 typed errors; imports only stdlib and sharedkernel
  application/   use cases (commands, queries), the port interfaces the
                 context needs (repositories, publishers, gateways), and
                 their orchestration; no transport, no SDK
  adapters/inbound/   Lambda/API/SQS handlers, request/response DTOs, mappers
                      to application commands; calls application only
  adapters/outbound/  repository, object store, secret, provider and outbox
                      implementations of the application ports; persistence
                      record types and mappers live here
cmd/<deployable>/    composition only; one context per deployable
```

Ports are interfaces declared where they are consumed (application). Inbound
adapters depend on application; outbound adapters implement application
ports; nothing depends on an adapter except `cmd`. Persistence records, HTTP
DTOs, event contracts and provider DTOs are separate types from domain types,
with explicit mapping functions and golden tests (P-12, P-14).

## What contaminates a domain (refuse on sight)

- Serialization or persistence tags on a domain type (`json:`, `dynamodbav:`),
  or a domain method that persists itself.
- AWS SDK, Lambda event, `net/http`, provider SDK or `internal/platform`
  imports in `domain` or `application`.
- Primitive obsession: a `string` where the package defines a value type
  (`sharedkernel.TenantId`, a `Money` of integer minor units plus currency, an
  opaque aggregate ID with a named grammar); a `float64` for money.
- Business rules in an application service or a handler instead of the
  aggregate (`if amount > limit { status = ... }` outside `domain`).
- A repository interface declared in the adapter that implements it, or an
  inbound adapter that constructs or calls a repository directly.
- A package named `utils`, `helpers`, `common`, `models`, `services`,
  `shared` or `base`; ownerless code has no contract (P-12).
- A cross-context import of another context's domain, application or
  adapters; cross-context work is a port, a named command to one consumer, or
  a versioned past-tense integration event under `contracts/` (P-11).

## Named prohibitions with reasons

`tools/config/architecture-boundaries.json` holds `forbiddenImports` rules of
the form `{fromPrefix, toPrefix, reason}`; `*` matches one directory. Add a
rule in the same pull request that introduces the boundary it protects, and
make the reason cite the principle, ADR or requirement, because the reason is
what the reviewer reads when the rule fires. Examples already recorded:
Workflow Operations never imports a foreign repository (P-11, DDD-004);
inbound adapters never bind outbound adapters; model providers are reached
only through the governed gateway port (P-23). Never satisfy a rule by adding
an allowlist entry for the offending file; the current platform's legacy
`allowImporters` lists are the debt this repository starts without.

## Review checklist (say each item's outcome by ID)

1. Domain free of infrastructure imports and tags. (P-12, archcheck `domain-imports`, `third-party-in-core`)
2. Ports declared in `application`; every tenant-owned port takes
   `TenantContext` or `DataScope`. (P-06, P-11)
3. Aggregates enforce invariants and return domain events or typed errors;
   state machines have a full transition test. (P-11, development plan §7.3)
4. Value objects instead of primitives for IDs, money, hashes, locales. (P-12)
5. Adapters translate only; mapping has golden tests; no domain mutation
   outside a port. (P-12, P-14)
6. Inbound adapters call application, never repositories; outbound adapters
   implement ports, never call inbound. (archcheck, boundaries.json)
7. Composition root wires one context and contains no business logic. (P-13)
8. No cross-context import; integration through `contracts/`. (P-11)
9. Tenant A / Tenant B / Platform fixtures at every new mapping. (P-08)
10. `make verify-fast` clean, including `archcheck` and `repocheck`.

## When you find drift

Do not patch around it with an allowlist or a wrapper. Record it as a finding
with the file, the rule ID and the principle, propose the extraction
(separate persistence record, mapper, port in application, adapter), and
size it in the review log or the pull request. The `ev-architecture-audit`
skill describes the full audit report when drift is widespread.
