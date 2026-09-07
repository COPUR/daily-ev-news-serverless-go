# ADR-0019: Public media delivery to readers

Status: Proposed

Date: 2026-09-07

## Context

The Media and Documents context serves authenticated tenant users through
`object-read-api-media`. Delivering media to anonymous newsletter or web
readers would change the data class of validated objects, add an edge
(CloudFront) cost line, and require a public-delivery threat model. The
[Implementation roadmap](../aws-serverless/IMPLEMENTATION_ROADMAP.md)
decision register lists this capability as **Deferred** and the
[Media and Document Storage Architecture](../aws-serverless/MEDIA_AND_DOCUMENT_STORAGE_ARCHITECTURE.md)
keeps it out of the first release. Renumbered from the extension documents'
"ADR-16" (roadmap REC-16).

## Decision

Public media delivery is **Deferred** from the first serverless release. No
validated Media object receives a public or unauthenticated read path, no
CloudFront distribution is planned for tenant media, and the `tenant
confidential` data class for Media objects stands. Reopening this decision
requires: a product requirement naming the reader surface, a data-class change
for the affected objects, an edge cost line in the cost worksheet, and a
threat-model update covering hotlinking, enumeration and takedown.

## Consequences

### Positive

- The first release has exactly one read path for Media bytes.

### Negative and accepted risks

- Newsletter and publication surfaces cannot embed tenant media directly; they
  reference the Viewer or omit the asset.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Public CloudFront distribution over the validated prefix | Fixed cost and a new data class without a measured trigger (P-26) |
| Signed CloudFront URLs per reader | Capability in the browser; contradicts P-17 for the first release |

### Affected requirement, NFR and principle IDs

NFR-CMP-001 (data classification), NFR-CST-001, P-17, P-26.

### Enforcement

- IaC policy rejects any public bucket policy or distribution over the Media
  validated prefix.
- OpenAPI lint rejects an unauthenticated Media content route.

### Ratified at

Reviewed in WP-0.4 as a Deferred capability; a superseding ADR is required to
change the status. Reviewers: product owner, security owner.

## Related backlog items

Roadmap decision register row 19; WP-7.4 remaining-capability disposition.
