# Pool use-case PlantUML proposals

Status: Proposed source-only; not G0/render evidence
Last reviewed: 2026-09-02

This catalogue contains complementary sequence and domain/state UML sources for
all fourteen Pool multi-tenant use cases. The files are architecture-review
proposals: they are syntax-checked from the pinned PlantUML toolchain, have no
rendered SVG companions, and do not change the frozen pre-G0 provenance baseline.
Retries, overdue reconciliation, idempotent redelivery, and safety-receipt
recovery are shared subflows within these use cases rather than independent use
cases.

| Use case | Sequence proposal | Domain/state proposal | Entry point and contract focus |
| --- | --- | --- | --- |
| UC-TEN-001 | DIA-011 [`uc-ten-001-tenant-provisioning-sequence.puml`](uc-ten-001-tenant-provisioning-sequence.puml) | DIA-012 [`uc-ten-001-tenant-provisioning-domain.puml`](uc-ten-001-tenant-provisioning-domain.puml) | Tenant provisioning through receipt-gated initial-holding activation; CMD-TEN-010/017/021 and EVT-TEN-011/017 |
| UC-TEN-002 | DIA-013 [`uc-ten-002-holding-registration-sequence.puml`](uc-ten-002-holding-registration-sequence.puml) | DIA-014 [`uc-ten-002-holding-registration-domain.puml`](uc-ten-002-holding-registration-domain.puml) | Register or enable a later tenant-data holding/lane; CMD-TEN-017/021 and EVT-TEN-017 |
| UC-TEN-003 | DIA-015 [`uc-ten-003-policy-change-sequence.puml`](uc-ten-003-policy-change-sequence.puml) | DIA-016 [`uc-ten-003-policy-change-domain.puml`](uc-ten-003-policy-change-domain.puml) | Membership, grant, and entitlement changes; CMD-TEN-001/004/021 and EVT-TEN-001/006 |
| UC-TEN-004 | DIA-017 [`uc-ten-004-usage-accounting-sequence.puml`](uc-ten-004-usage-accounting-sequence.puml) | DIA-018 [`uc-ten-004-usage-accounting-domain.puml`](uc-ten-004-usage-accounting-domain.puml) | Usage reserve, settle, and expiry; CMD-TEN-005/006 and EVT-TEN-007 |
| UC-TEN-005 | DIA-019 [`uc-ten-005-lifecycle-sequence.puml`](uc-ten-005-lifecycle-sequence.puml) | DIA-020 [`uc-ten-005-lifecycle-domain.puml`](uc-ten-005-lifecycle-domain.puml) | Suspend and reactivate with start/final receipts and context fences; CMD-TEN-002/007/021/022 and EVT-TEN-002/003/004 |
| UC-TEN-006 | DIA-021 [`uc-ten-006-placement-change-sequence.puml`](uc-ten-006-placement-change-sequence.puml) | DIA-022 [`uc-ten-006-placement-change-domain.puml`](uc-ten-006-placement-change-domain.puml) | Pool-to-cell, cell-to-cell, and Silo placement change; CMD-TEN-003/009/013/014/017/018/021 and EVT-TEN-005/009/010/015/017/018 |
| UC-TEN-007 | DIA-023 [`uc-ten-007-tenant-export-sequence.puml`](uc-ten-007-tenant-export-sequence.puml) | DIA-024 [`uc-ten-007-tenant-export-domain.puml`](uc-ten-007-tenant-export-domain.puml) | Non-destructive tenant export; CMD-TEN-008/011 and EVT-TEN-008/012 |
| UC-TEN-008 | DIA-025 [`uc-ten-008-tenant-offboarding-sequence.puml`](uc-ten-008-tenant-offboarding-sequence.puml) | DIA-026 [`uc-ten-008-tenant-offboarding-domain.puml`](uc-ten-008-tenant-offboarding-domain.puml) | Offboard, erase, verify absence, and tombstone; CMD-TEN-012/015/016/020/021, RES-TEN-001/002, and EVT-TEN-013/014/017 |
| UC-TEN-009 | DIA-027 [`uc-ten-009-recovery-restore-sequence.puml`](uc-ten-009-recovery-restore-sequence.puml) | DIA-028 [`uc-ten-009-recovery-restore-domain.puml`](uc-ten-009-recovery-restore-domain.puml) | Restore and advance recovery authorization; CMD-TEN-019/021 and EVT-TEN-019 |
| UC-POOL-001 | DIA-029 [`uc-pool-001-session-tenant-selection-sequence.puml`](uc-pool-001-session-tenant-selection-sequence.puml) | DIA-030 [`uc-pool-001-session-tenant-selection-domain.puml`](uc-pool-001-session-tenant-selection-domain.puml) | Exact-subject membership discovery and authoritative tenant selection |
| UC-POOL-002 | DIA-031 [`uc-pool-002-tenant-request-admission-sequence.puml`](uc-pool-002-tenant-request-admission-sequence.puml) | DIA-032 [`uc-pool-002-tenant-request-admission-domain.puml`](uc-pool-002-tenant-request-admission-domain.puml) | Verified tenant request admission, placement routing, usage reservation, and scoped persistence |
| UC-POOL-003 | DIA-033 [`uc-pool-003-platform-fact-fanout-sequence.puml`](uc-pool-003-platform-fact-fanout-sequence.puml) | DIA-034 [`uc-pool-003-platform-fact-fanout-domain.puml`](uc-pool-003-platform-fact-fanout-domain.puml) | Immutable platform fact fan-out into independently authorized tenant work |
| UC-POOL-004 | DIA-035 [`uc-pool-004-object-validation-sequence.puml`](uc-pool-004-object-validation-sequence.puml) | DIA-036 [`uc-pool-004-object-validation-domain.puml`](uc-pool-004-object-validation-domain.puml) | Tenant object reservation, quarantine validation, attested promotion, and safe read; CMD-OBJ-001/002 and RES-OBJ-001/002 |
| UC-POOL-005 | DIA-037 [`uc-pool-005-receipt-gated-publication-sequence.puml`](uc-pool-005-receipt-gated-publication-sequence.puml) | DIA-038 [`uc-pool-005-receipt-gated-publication-domain.puml`](uc-pool-005-receipt-gated-publication-domain.puml) | Hash-bound approval and receipt-gated provider effect; CMD-PUB-001/002/003 and EVT-PUB-001/002 |

## Promotion blocker

The holding-registration pair requires the dedicated
`tenant.data-holding.changed` (`EVT-TEN-017`) DATA-23 fact lane to be registered
before it can write that lane's first event. The normative bootstrap currently
pre-registers only the minimal `tenant.provisioned` DATA-23 lane, so the first
holding-change lane has no approved enablement path. WP-0.4 must either add that
lane to the closed bootstrap manifest or define a separate, recoverable
post-registration audit protocol with explicit atomicity and ordering. Until
that decision updates contracts and fixtures, the pair cannot be promoted to
rendered/G0 evidence; it retains the precondition shown in its sequence source.

Before promotion, only syntax/catalogue validators and human architecture review
consume these sources; they are neither rendered nor treated as evidence.
Acceptance as rendered architecture evidence requires a separate renderer ADR,
deterministic rendering review, and an explicit G0 baseline decision.
