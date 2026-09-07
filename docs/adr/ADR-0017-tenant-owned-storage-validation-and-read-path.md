# ADR-0017: Tenant-owned storage validation and read path

Status: Proposed

Date: 2026-09-07

## Context

The package's object-owning-context pattern assumes platform-owned quarantine
buckets, GuardDuty Malware Protection plans, a `PER_TENANT` sandbox and a DNS
firewall pinned to one regional S3 hostname (FN-WRK-20..25, S3-09, NET-13/14).
Tenant-owned buckets (Media models A, B and C) and S3-compatible endpoints
cannot enter that chain in place. The first Media draft proposed Conditional
scanning with an `unscanned` serving state and a presigned GET read path; the
Pool baseline forbids serving unvalidated bytes and forbids returning any S3
capability to a browser (roadmap REC-08, REC-09, REC-10; principle P-17). This
record replaces the extension documents' "ADR-14 Conditional scanning"
(roadmap REC-16) and decides how tenant-owned objects are validated and read.

This decision blocks WP-7A.0 and WP-7A.4 and shapes the entitlement keys
reserved in M2 (roadmap M2 "Media hook"). It does not block G0.

## Decision

1. **Import-to-validate or reference-only.** A tenant-owned object that the
   platform will render, extract, parse, preview or hand to a model task is
   first **imported**: copied into the Media quarantine bucket (server-side
   `CopyObject` for model A; bounded worker copy for models B and C) and passed
   through the standard validation chain to a promoted, exact-version,
   hash-bound copy. Every other tenant-owned object is a **reference-only**
   ledger entry with metadata (size, declared MIME, ETag or checksum where the
   provider supplies one, last-seen time) and no rendition, no model extract
   and no inline preview.
2. **Scan-before-serve is mandatory.** There is no `unscanned` serving state.
   An asset version reaches `available` only with an independent verdict or an
   audited override recorded through the platform-administration route.
3. **Platform-managed and imported reads.** Reads of model D objects and of
   imported versions go through `object-read-api-media` as authenticated,
   capped, exact-version Range responses after an admission recheck. No S3
   capability, key or listing is returned.
4. **Reference-only reads in the first release.** In the first release, a
   `reference_only` version is **not readable through the platform**: the
   Viewer shows metadata and the tenant's own storage location label only. The
   short-TTL, exact-version, attachment-disposition presigned GET discussed in
   the Media document is **not adopted** in the first release. It remains the
   single candidate exception to the no-S3-capability rule and may be
   reconsidered by a superseding ADR only with a fitness rule that allowlists
   the exact shape (`reference_only` version, `Content-Disposition: attachment`,
   TTL at most 5 minutes, tenant credential scope, audit record) and negative
   fixtures for every near-miss.
5. **Import size bound and the Conditional copier.** An import for models B
   and C is accepted at session creation only when the declared size is at or
   below **512 MiB** (Proposed; recorded before the WP-0.2 object-size
   distribution is visible). Larger objects are reference-only until the
   Conditional Fargate copier (FN-WRK-34) is activated by a measured trigger:
   more than 1% of import requests in a rolling 30 days refused for size, with
   an approved cost line.
6. **Disposition on offboarding.** For tenant-owned storage the platform
   erases its ledger entries, credentials, imports and renditions and never
   deletes tenant bucket objects (roadmap REC-12).

## Consequences

### Positive

- One validation chain for every byte the platform serves or parses; no second
  scanner, no scanner-less path.
- Reference-only keeps the Manager useful for inventory and reconciliation
  without moving bytes the platform will never process.
- No browser ever holds an S3 capability in the first release, so the SPA CSP
  and the `no S3 capability in the browser` fixture have no exception to model.

### Negative and accepted risks

- Import doubles storage for validated tenant-owned objects; the usage ledger
  attributes the imported bytes to the tenant.
- Reference-only objects have no preview, which the Viewer must present
  honestly rather than as an error.
- The 512 MiB bound is a hypothesis; a tenant with large documents may see
  refusals until the copier trigger is met.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Scan tenant-owned objects in place with a Fargate scanner | Tenant buckets cannot be covered by GuardDuty plans, the DNS firewall or the `PER_TENANT` sandbox; a second scanner path weakens P-17 |
| `unscanned` flag with client-side warning | Serves unvalidated bytes; forbidden by the Pool baseline and P-17 |
| Presigned GET (≤5 min) for every tenant-owned object | Reusable capability until expiry; contradicts the no-S3-capability rule; kept only as a documented future exception candidate |
| Always import every tenant-owned object | Unbounded copy cost and time budget; most inventory objects are never rendered |

### Affected requirement, NFR and principle IDs

MEDIA-001 (narrowed to uploads), MEDIA-002, MEDIA-004..008 (after WP-0.3),
NFR-SEC-009, NFR-DAT-004, NFR-CAP-005, NFR-MED-001..005, P-17, P-22, P-26.

### Enforcement

- Media asset state-machine tests enumerate every legal and illegal transition;
  `quarantined` never reaches `available` without a verdict or audited override.
- Contract checks (WP-1.2 analyzer and OpenAPI lint) reject any response schema
  containing a presigned URL, S3 key, bucket name or listing.
- Import size refusal, `reference_only` read refusal and offboarding
  disposition are Tenant A / Tenant B / Platform fixtures.
- The object gate rerun (FN-WRK-20..25, Q-26/28/29) is G7A evidence.

### Ratified at

Reviewed in WP-0.4; must be `Accepted` before WP-7A.0. Reviewers: security
owner, platform owner and Media owner. Verified at G7A.

## Related backlog items

WP-0.2 (object-size distribution), WP-7A.0, WP-7A.3, WP-7A.4, WP-7A.6,
WP-7A.8; roadmap REC-08, REC-09, REC-10, REC-12; RAID R-23; ADR-0016,
ADR-0018; NFR §14 threshold row "Media rotation age, probe cadence,
read-capability TTL".
