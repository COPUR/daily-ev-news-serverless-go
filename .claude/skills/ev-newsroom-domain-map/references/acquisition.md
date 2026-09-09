# Acquisition (the study's "Ingestion Directorate")

**Role:** Core. **Owns:** which sources exist, whether a fetch was
compliant, what a raw item is.

The study classified news gathering as a *Supporting* subdomain and the
target classifies it as *Core*. The disagreement is instructive rather than
an error: if a platform's edge is editorial judgement, gathering is
commodity plumbing; if its edge is reaching sources nobody else reaches
lawfully and reliably, gathering is the product. This platform bets on the
second, which is why source policy, compliance evidence and error
classification are first-class aggregates here instead of configuration.

## Ubiquitous language

- **Source** — a named, enabled origin of items. Not a URL: a policy.
- **Source policy** (`SourcePolicy`, tenant scope) — the tenant's own
  private or subscribed sources and the terms under which they may be
  fetched: method, rate limit, backoff, robots status at last check, licence
  reference, honest User-Agent, allowlisted hosts, redirect and size bounds.
- **Platform source definition** (`PlatformSourceDefinition`, platform
  scope) — a licensed or shared source, versioned, immutable to tenants; a
  tenant subscription binds an exact definition version.
- **Acquisition run** — one bounded attempt to fetch from a set of sources.
- **Raw item receipt** — the evidence that one item was fetched: source,
  observed time, content hash, and the *classification* of the outcome.
- **Classification** — the safe outcome vocabulary: `ok`, `unauthorized`,
  `blocked` (403), `rate_limited`, `upstream_error`, `dns_blocked`,
  `tls_error`, `timeout`, `oversize`, `schema`, `policy`. A blocked
  response is a recorded fact, never a signal to try harder.

Note the word that is *not* here: "scrape" describes a technique, not a
domain concept. A source is fetched under a policy; how is an adapter
detail.

## Aggregates and invariants

| Aggregate | Invariant that must hold |
| --- | --- |
| `SourcePolicy` | Enabled by an explicit, reviewed change; default is off. Canonical lowercase key; every human or diacritic variant is an alias resolved at the boundary, never a second key |
| `PlatformSourceDefinition` | Versioned and tenant-immutable; a subscription references an exact version |
| `AcquisitionRun` | Bounded in items, time and concurrency; a run that exceeds its budget stops and records why |
| `RawItemReceipt` | Immutable; carries source, observed time and content hash; never the response body of a failed fetch |

## What crosses the boundary

Outward, Acquisition supplies **standardised facts** to Content — never
upstream HTML, never a provider DTO. This is the platform's most important
anti-corruption layer: dirty structure from an external newsroom, an RSS
feed or a foreign-language portal is normalised here or it does not enter.

Inward, Acquisition is **conformist** to approved feed and API contracts:
it takes the upstream shape as given and does not negotiate. That is the
correct relationship with a party who will never change for you.

## Business competencies this context needs

- Reading source terms: licensing, `robots.txt`, rate limits, attribution
  requirements, and what "public" does and does not permit.
- Recognising structural variation across media cultures — tagging,
  metadata, date conventions and category schemes differ by region and
  outlet, and a parser that assumes one shape silently drops the rest.
- Distinguishing an unavailable provider from a hostile one: an
  unconfigured connector is a product gap to be filled by asking, not an
  obstacle to be routed around.

## Compliance rules that are not negotiable

Collecting is done as a polite, identifiable client. No paywall or
authentication bypass, no imitation of another client's identity, no
copied certificates, no CAPTCHA or WAF evasion. These are stated in
`AGENTS.md` and principle P-31, and they exist because the platform's
licence to operate depends on them — a newsroom that steals its inputs has
no defensible product.

`ev-source-policy-acquisition` carries the enforcement detail (enablement
record shape, compliance attributes, required fixtures). Read it before
writing any connector.
