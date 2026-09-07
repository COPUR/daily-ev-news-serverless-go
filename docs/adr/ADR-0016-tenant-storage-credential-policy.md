# ADR-0016: Tenant storage credential policy

Status: Proposed

Date: 2026-09-07

## Context

The Media and Documents context connects many tenant storage locations from one
control plane. Four storage models are proposed in
[Media and Document Storage Architecture](../aws-serverless/MEDIA_AND_DOCUMENT_STORAGE_ARCHITECTURE.md)
section 5: a tenant AWS bucket reached through a cross-account role (model A),
a tenant-supplied static key (model B), an S3-compatible non-AWS endpoint
(model C), and platform-managed pooled storage (model D). Models B and C
require the platform to hold a long-lived tenant secret. The Pool baseline
([Pool multi-tenant architecture](../aws-serverless/POOL_MULTI_TENANT_ARCHITECTURE.md))
keeps first-cell isolation application-enforced with IAM as defence in depth,
and does not adopt session-tag attribute-based access control as a
platform-wide foundation (roadmap reconciliation REC-07). This record decides
the Media-specific credential controls so that WP-7A.0 has a closed rule set
and WP-0.4 can review it with the other decisions. It is renumbered from the
extension documents' "ADR-13" (roadmap REC-16).

This decision blocks WP-7A.0 and WP-7A.2. It does not block G0.

## Decision

1. **Permitted models per environment.** Development and staging may register
   all four models. Production permits model A and model D by default; models
   B and C are permitted in production only for a named tenant with a recorded
   reason, and model C additionally requires the provider to be on the
   ADR-0018 allowlist.
2. **Preferred model.** Model A with a platform-generated per-connection
   `ExternalId` (at least 32 random bytes, encoded) is the preferred tenant-owned
   model because the platform stores no long-lived secret. The `ExternalId` is
   shown once inside the generated trust-policy template and stored only as a
   KMS-encrypted envelope.
3. **Secret storage.** Each model B or C connection has exactly one Secrets
   Manager secret (SEC-37) encrypted under the dedicated Media credential KMS
   key (SEC-36) with encryption context `{tenantId, connectionId}` and resource
   tags carrying the opaque `TenantId` and connection ID. No credential value is
   ever written to DynamoDB, logs, traces, events, URLs, fixtures or responses.
4. **Session-tag ABAC as a Media-specific control.** `media-api`,
   `media-storage-worker` and `storage-reconciler` reach a tenant secret only
   after assuming the tenant-access role (SEC-35) with `sts:TagSession`
   `tenantId` and `connectionId` session tags equal to the secret's tags. This
   is defence in depth beneath the application-level `TenantContext` check and
   does not change the package rule that isolation is proven at the application
   layer. `query-api`, projection workers, model workers, the validation chain,
   CI roles and operator identities cannot read Media secrets.
5. **Rotation.** Static-key connections rotate by two-key overlap (add new,
   verify by probe, retire old). The maximum credential age before a rotation
   alarm is **90 days** (Proposed; recorded here before any measurement per
   NFR §14). A connection whose credential exceeds the maximum age is
   `suspended` for uploads and remains readable for reconciliation only.
6. **Revocation and hard delete.** Connection revoke and connection hard delete
   are access-reducing operations. They use the DATA-21 direct-negative safety
   handoff pattern from ADR-0014 rather than a plain `202` command, so that an
   access reduction is receipted before the effect and can never be regressed
   or repeated silently. Until ADR-0014 is accepted, the Media document's
   interim `202` modelling stands and is marked as superseded by this rule.
7. **Break-glass.** Break-glass access to a tenant secret follows the package
   break-glass rules (separate short-lived grant, MFA, TTL, reason, immutable
   audit, post-use review) and additionally notifies the tenant administrator
   of the affected connection within the audit event's delivery window.
8. **Masking and audit.** Masked previews return at most the last four
   characters of an access key ID and never any part of a secret. Every use of
   a tenant credential produces a domain audit record with actor, command,
   connection and outcome class, never the value.

## Consequences

### Positive

- One closed rule set for every credential path in Media; no per-adapter
  interpretation.
- Model A removes stored secrets for the preferred path, shrinking the blast
  radius of a platform compromise.
- Session tags give an IAM-level negative that can be proven by policy
  simulation and by real temporary credentials (P-19).

### Negative and accepted risks

- Session-tag ABAC is an exception to the package's "no platform-wide ABAC
  foundation" stance; it is bounded to SEC-35..37 and Media roles only.
- Two-key overlap requires provider support; a provider that cannot hold two
  keys forces a short unavailability window that the Manager must display.
- A 90-day rotation ceiling is a hypothesis; tenants with stricter policies
  need a per-connection override that stays below the ceiling.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Platform-wide shared connector credential | Violates P-20 and the Security policy: intentionally shared service credentials never permit shared tenant input, output or evidence |
| Storing credentials as KMS-encrypted DynamoDB attributes | Puts secret material in a business table read by many roles; the secret-pattern gate and SEC-37 rule forbid it |
| Per-tenant customer-managed KMS keys for every connection (SEC-38) | Conditional on a contractual requirement; cost and key-count growth without a measured trigger (P-26) |
| Plain `202` command for revoke and hard delete | An access reduction without a receipt can be regressed or repeated; contradicts P-21 |

### Affected requirement, NFR and principle IDs

MEDIA-003, SEC-MEDIA-001 (after WP-0.3), NFR-SEC-006, NFR-SEC-014,
NFR-MED-006, NFR-MED-007, P-19, P-20, P-21, P-08.

### Enforcement

- Secret-pattern gate (WP-1.3) rejects access key IDs, secret values and
  presigned-URL signatures in fixtures, code and documentation.
- IAM negatives in WP-7A.2: `query-api`, projection, model and CI roles cannot
  read a Media secret; a Media role without matching session tags is denied.
- Rotation and revocation receipts are Tenant A / Tenant B / Platform fixture
  families in `test/tenantisolation`.
- Log-schema tests prove no credential field enters telemetry.

### Ratified at

Reviewed in WP-0.4; must be `Accepted` before WP-7A.0. Reviewers: security
owner and platform owner (development plan review table, "IAM, KMS, secrets").
Verified at G7A.

## Related backlog items

WP-7A.0, WP-7A.2, WP-7A.8; roadmap REC-07, REC-16; RAID R-21; ADR-0014
(safety handoff), ADR-0018 (provider allowlist); NFR §14 threshold row "Media
rotation age, probe cadence, read-capability TTL".
