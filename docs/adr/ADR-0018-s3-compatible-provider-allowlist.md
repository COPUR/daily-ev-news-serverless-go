# ADR-0018: S3-compatible provider allowlist and probe minimums

Status: Proposed

Date: 2026-09-07

## Context

Media storage model C connects S3-compatible endpoints outside AWS. The
[Media and Document Storage Architecture](../aws-serverless/MEDIA_AND_DOCUMENT_STORAGE_ARCHITECTURE.md)
sections 5.3 and 5.4 define the SSRF policy (NET-15) and the capability probe.
Provider behaviour diverges on presigned-URL expiry, checksums, multipart
limits and listing consistency (RAID R-22). This record is a stub: it fixes
the shape of the decision so WP-7A.1 can build against it, and leaves the
production allowlist itself to be filled by the platform and security owners
when a tenant requests model C. Renumbered from the extension documents'
"ADR-15" (roadmap REC-16).

This decision blocks WP-7A.1 in production only. Development and staging may
probe unknown providers.

## Decision

1. Production model C connections are accepted only for endpoints on the
   allowlist maintained in this record. The allowlist starts **empty**.
2. Every allowlisted provider carries the minimum probe results it must pass:
   SigV4 with the declared region string, path-style or virtual-host style as
   declared, multipart create/part/complete/abort, `X-Amz-Expires` honoured
   within a 60-second tolerance, HTTPS with full chain validation, no redirect
   on any probed operation, and bounded listing pagination.
3. A capability regression on re-probe downgrades the connection's capability
   profile and raises an alarm; it never widens a profile automatically.
4. The NET-15 SSRF policy applies to every model C endpoint in every
   environment: public unicast resolution at registration and every probe,
   pinned resolved address per request, no private, link-local, loopback or
   metadata ranges, no custom CA before a superseding ADR, bounded timeouts
   and response sizes.

## Consequences

### Positive

- Production exposure to unknown providers is zero until an owner adds a row.
- Probe minimums are the same in every environment, so a provider that works
  in staging is known to satisfy production checks before the allowlist row.

### Negative and accepted risks

- A tenant whose provider is not allowlisted waits for the owners' review.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Accept any endpoint that passes the probe in production | Probe passing at registration does not bound later provider drift (R-22) |
| Hard-code a vendor list in the adapter | Moves a security decision into code without an ADR trail (P-05) |

### Affected requirement, NFR and principle IDs

MEDIA-005 (after WP-0.3), NFR-SEC-005, NFR-SEC-008, NFR-MED-003, P-22.

### Enforcement

- Probe fixture suite per provider in `test/integration`, including hostile
  endpoints, DNS rebinding, redirect and TLS-chain cases (WP-7A.1).
- Contract check that a production configuration references only allowlisted
  endpoint hosts.

### Ratified at

Reviewed in WP-0.4; `Accepted` required before the first production model C
connection. Reviewers: security owner and platform owner. Verified at G7A.

## Allowlist

| Provider | Endpoint host pattern | Region string | Style | Minimum probe evidence | Added by | Date |
| --- | --- | --- | --- | --- | --- | --- |

## Related backlog items

WP-7A.1, WP-7A.7; roadmap REC-16; RAID R-22; ADR-0016, ADR-0017.
