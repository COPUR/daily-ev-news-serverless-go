---
name: ev-source-policy-acquisition
description: Compliance-first source acquisition for this platform - source enablement records (default off, canonical keys with aliases, official-source preference, target URL hints), SourcePolicy and PlatformSourceDefinition aggregates, robots.txt and honest User-Agent rules, EPDK read-only access, and the CPO execution-shard versus TenantId distinction. Use this whenever you design or implement a connector, scraper, feed, source catalogue, CPO pricing or station source, source scheduling, fan-out subscriptions, or anything that fetches from an external site or API, and whenever the user mentions scraping, crawling, sources, connectors, CPO, EPDK, robots, rate limits or enablement.
---

# Compliance-first source acquisition

Authoritative sources: principle P-31 and P-22 in
`docs/aws-serverless/ARCHITECTURE_PRINCIPLES.md`, the Acquisition and CPO
intelligence aggregates in `docs/aws-serverless/DOMAIN_AND_INTEGRATION_ARCHITECTURE.md`
(`SourcePolicy`, `PlatformSourceDefinition`, `AcquisitionRun`,
`RawItemReceipt`, `OperatorProfile`, `StationSnapshot`, `TariffSnapshot`,
`CpoWatch`), `docs/aws-serverless/SECURITY_RELIABILITY_OPERATIONS.md` for
egress controls, NFR-CMP-007 and SEC-EPDK-001, and `AGENTS.md`. The
enablement pattern is adapted from the current platform's
`cpo-scraper-enablement.json`.

## Rules that never bend

- Collecting is done as a polite, identifiable client: `robots.txt` honoured,
  honest `User-Agent`, documented rate limits, no paywall or authentication
  bypass, no imitation of another client. An unavailable provider API is an
  unconfigured connector, not a target for workarounds (P-31).
- Every external call has an allowlisted host, public unicast resolution, no
  redirects followed, bounded timeouts and sizes (P-22). A fixed source IP is
  a Conditional connector VPC decided by ADR, never a default NAT.
- EPDK access is authorized read-only integration only: never copy APK
  identity, use a dummy certificate, imitate client identity or bypass
  TLS/WAF controls (`AGENTS.md`, SEC-EPDK-001).
- Legacy CPO `tenantId` and `/pipeline/tenants/run` describe CPO execution
  partitioning (`CpoExecutionShardId`), never SaaS `TenantId`.
- Model output never decides what to fetch or enable; scraper improvement
  proposals are governed and reviewed by a human (P-23).

## Source enablement record

Enablement is data, versioned and reviewed, not a code constant. Mirror the
current platform's shape when you design the aggregate or its fixture:

```json
{
  "version": 1,
  "updatedAt": "2026-09-07T00:00:00Z",
  "defaultEnabled": false,
  "enabledKeys": ["zes", "trugo"],
  "disabledKeys": [],
  "keyAliases": { "e-power": "epower", "eşarj": "esarj" },
  "overrides": {
    "zes": { "displayName": "ZES", "sourceType": "official", "targetUrlHint": "https://zes.net/tr/fiyatlandirma" }
  }
}
```

- `defaultEnabled` is false: nothing is fetched until a key is enabled by a
  reviewed change.
- Canonical keys are lowercase ASCII; every human or diacritic variant is an
  alias resolved at the boundary, never a second key.
- `sourceType` records provenance (`official` first); a non-official source
  needs a written reason and the compliance attributes below.
- `targetUrlHint` is a hint for the connector, not authority; the connector
  still resolves, allowlists and probes the host.

In the target architecture these fields live on `PlatformSourceDefinition`
(platform scope, licensed or shared sources, versioned and tenant-immutable)
or `SourcePolicy` (tenant scope, private or subscribed sources). A tenant
subscription binds an exact platform definition reference and version; a
disabled policy cannot receive fan-out.

## Compliance attributes on every source policy

Method (API, feed, scrape, headless), rate limit and backoff, robots status
at last check, licence or terms reference, `User-Agent` string, allowlisted
hosts, redirect and size bounds, blocked-source continuity intent (governed
channels only), and the acceptance fixture that proves each one.

## Fixtures required

Robots disallow, rate-limit response, redirect, private-address resolution,
oversized body, alias canonicalisation, disabled-key refusal, and the
Tenant A / Tenant B / Platform pairs for subscriptions and `CpoWatch`
fan-out (a disabled or deleted watch receives nothing).
