# ADR-0025: Newsletter: immutable versions and an approval that cannot migrate

Status: Proposed

Date: 2026-09-13

## Context

Newsletter is the last step before content reaches readers directly. Two
properties decide whether the record of that is trustworthy afterwards: whether
what was approved can still be identified, and whether the person named on an
approval actually saw what was sent.

The current platform's newsletter surface has `save-draft`, `rollback`,
`refine`, `approve-convert`, `authorize`, `manual-posted` and `delete`
([Tenant access implementation plan](../aws-serverless/TENANT_ACCESS_IMPLEMENTATION_PLAN.md)
§3.5). Read literally, several of those mutate a document in place, and one
deletes it. This record states what they become here and why.

The context is Proposed code under the ADR-0021 exception, in the same scope as
ADR-0022, ADR-0023 and ADR-0024.

## Decision

1. **Versions are append-only and immutable.** There is no method that edits
   one. A revision is a new version; a rollback is a new version derived from an
   earlier one, recording which; a delete is archival, which withdraws the
   document from use and leaves its history readable. Removing versions would
   destroy the evidence of what readers were sent.

2. **A version records the hash of exactly its content, computed by the use case
   at the moment of writing.** The body itself lives behind a separate port,
   addressed by that hash, so storing it is idempotent and a body can never be
   silently replaced under a hash that no longer describes it. A body read back
   is re-hashed before it is returned.

3. **An approval binds one exact version, its exact content hash and its exact
   article revisions.** The approver states all three; all three are checked. An
   approval given against a stale view is refused rather than applied to
   whatever is there now.

4. **A new version after approval drops the approval and says so**, as the fact
   `newsletter.approval.superseded.v1`. Content nobody approved must not inherit
   somebody's name, and "who approved this, and when did that stop being true"
   is a question an audit asks.

5. **A model may draft; only a person may approve or send.** A model-written
   version records both the model and the person who asked for it, on the
   version itself, so an approver sees what they are approving before they
   approve it. `Service.person` refuses a system principal for every decision
   that ends with readers receiving something.

6. **Drafting and approving are separate grants**, `newsletter:edit` and
   `newsletter:approve`. That separation is the whole value of an approval:
   someone other than the drafter can be required to give it.

7. **The actor is the admitted subject, never a command field.** A command that
   named its own actor would let one person record a decision as another.

8. **What was sent cannot be unsent.** `SENT` takes no new versions and no
   second send; a correction is a new issue.

9. **One fact crosses the context boundary:** EVT-NWS-001
   `newsletter.version.created.v1`, carrying the version's identity, its hash,
   its item count and who produced it, never the body. Approval, supersession,
   sending and archival stay local: who approved an issue is the tenant's own
   record, and a context that consumed it would make an editorial judgement its
   own dependency.

10. **No deployable yet**, and no inbound adapter. Like the three contexts
    before it, this waits on the identity decision.

## Consequences

### Positive

- "Which bytes did the person named here approve, and did readers get those
  bytes" is answerable from the record alone, at any later date.
- Rollback is cheap and lossless, so an editor can undo without an administrator.

### Negative and accepted risks

- The history grows monotonically, bounded at 200 versions per document. Beyond
  that the document is refused rather than trimmed, because trimming would be
  the deletion this decision exists to avoid. A document reaching that bound is
  a new issue.
- The body is stored per tenant even when two tenants render identical bytes.
  Deduplicating across tenants would put one tenant's content in a partition the
  other can address, which is exactly the leak the key layout prevents.
- There is no delivery. Sending is recorded, not performed; the provider
  integration is a cloud-tier concern.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| Mutable drafts with a version snapshot taken at approval | The unapproved history is then unrecoverable, and "what changed between drafts" cannot be answered |
| Rollback by removing later versions | Destroys the record of what was approved and when |
| One `newsletter:write` grant | Collapses drafting and approving, so the drafter approves their own issue and the approval means nothing |
| Carrying the body on EVT-NWS-001 | An unbounded payload for a fact whose purpose is to say a version exists |
| Deleting a document outright | The evidence of what readers received would go with it |

### Affected requirement, NFR and principle IDs

P-06 (explicit scope), P-07 (verified identity), P-12 (dependencies inward),
P-23 (models advisory). Event EVT-NWS-001. Grants `newsletter:read`,
`newsletter:edit`, `newsletter:approve`.

### Enforcement

`make verify`. Specifically:
`TestAnApprovalBindsOneExactVersionAndItsExactRevisions`,
`TestANewVersionAfterApprovalDropsTheApproval`,
`TestARollbackAddsHistoryRatherThanRemovingIt`,
`TestWhatReadersReceivedCannotBeUnsent`,
`TestAModelMayDraftAnIssueButNeverApproveOne`,
`TestDraftingAndApprovingAreSeparateCapabilities`,
`TestABodyThatDoesNotMatchItsVersionIsRefused`, and
`TestTenantIsolationANewsletterIsReadableOnlyInsideItsOwnTenant`. Dropping the
tenant from the partition key, allowing a service principal to approve, and
letting an approval survive a new version each fail a named test.

### Ratified at

G0.

## Related backlog items

WP-6.1, WP-6.2, WP-6.3, WP-8.x (`newsletter_documents`), ADR-0006 (identity
provider), ADR-0003/0004 (AWS SDK admission).
