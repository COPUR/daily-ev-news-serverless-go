# Architecture Views: C4, Sequence and Flow

Status: Proposed source-only Mermaid views (DIA-040..DIA-052); they describe the
Proposed target and authorize no resource, route or cutover. Rendered
PlantUML/SVG paths are untouched, per the WP-0.4 freeze

Last reviewed: 2026-09-10

## 1. What these are, and why they are Mermaid

`AGENTS.md` and `CONTRIBUTING.md` freeze `.puml` and rendered SVG paths until
the architecture owner accepts WP-0.4's pinned renderer-container ADR
(ADR-0020), and direct new detail to "a clearly labeled source-only
text/Mermaid view and manual review". These views take that route. DIA-039
(the Media view) set the precedent; DIA-011..038 are allocated to the
source-only PlantUML proposals in pull request #2 and are not touched here.

They are **manually reviewed source-only proposals**. They become part of the
rendered baseline only through WP-0.7, after ADR-0020 is accepted — at which
point the source of record for any of them may change from Mermaid to
PlantUML. Nothing here is generated, so nothing here is a verified artifact in
the P-30 sense; the prose documents remain authoritative wherever a view and a
document disagree.

Sources: `POOL_MULTI_TENANT_ARCHITECTURE.md` §2, §5, §6, §8, §10;
`DOMAIN_AND_INTEGRATION_ARCHITECTURE.md` §2, §5, §6, §7, §10, §11;
`SOLUTION_ARCHITECTURE.md`; `BILL_OF_MATERIALS.md` (FN-, DATA-, Q-, S3-, SEC-
identifiers); `MEDIA_AND_DOCUMENT_STORAGE_ARCHITECTURE.md` §4, §6.

| ID | View | Level | Answers |
| --- | --- | --- | --- |
| DIA-040 | System context | C4 L1 | Who uses the platform and which external authorities it depends on |
| DIA-041 | Pooled cell containers | C4 L2 | What is deployed, and which containers may touch tenant versus platform data |
| DIA-042 | Publishing components | C4 L3 | How an irreversible external effect is receipted before it happens |
| DIA-043 | Tenant Management components | C4 L3 | How admission, lifecycle and the protected-write broker fit together |
| DIA-044 | Admission and scope derivation | Sequence | Why a token is not authority |
| DIA-045 | Accepted command, outbox, inbox | Sequence | The atomic-intent pattern end to end |
| DIA-046 | Publication approve to deliver | Sequence | The approval/delivery split and the safety receipt |
| DIA-047 | Tenant provisioning | Sequence | The one place PlatformScope and TenantScope commit together |
| DIA-048 | Object upload and promotion | Sequence | Scan before serve, and why no S3 capability crosses the API |
| DIA-049 | Daily editorial pipeline | Flow | The common end-to-end path, with its context boundaries |
| DIA-050 | Per-cohort cutover wave | Flow | How authority moves without a second writer |
| DIA-051 | Scaling escalation ladder | Flow | What to do before reaching for a shard key |
| DIA-052 | Tenant lifecycle | State | The states a tenant moves through and what fences each |

Reading note: the views use BOM identifiers (`FN-API-04`, `DATA-04`, `Q-30`)
rather than invented names, so that a reader can follow any box back to its
row in `BILL_OF_MATERIALS.md`. Where a view simplifies, it says so underneath;
the most common simplification is showing one context where the target has
several with the same shape.

## 2. DIA-040 — System context (C4 L1)

```mermaid
C4Context
    title DIA-040 System context — Daily EV News pooled multi-tenant platform

    Person(tenantOperator, "Tenant editorial operator", "Reviews articles, approves publications and newsletters for one tenant")
    Person(tenantAdmin, "Tenant administrator", "Manages memberships and watches within one tenant")
    Person(platformOperator, "Platform operator", "Separate client, MFA, short TTL; acts on a named tenant only through the platform-administration route")
    Person(reader, "Reader", "Receives published output through external channels, not through this platform")

    System(platform, "Daily EV News platform", "Pooled multi-tenant newsroom: acquisition, editorial, publishing, newsletters, CPO intelligence, media")

    System_Ext(idp, "Identity provider", "Authenticates the subject and issues tokens. Proves who, never which tenant")
    System_Ext(epdk, "EPDK Sarj@TR", "Authorized read-only station and tariff upstream")
    System_Ext(cpoSites, "CPO tariff and policy pages", "Operator-published pricing, read under source policy")
    System_Ext(feeds, "News feeds and article sites", "RSS and HTML sources, read under robots and rate policy")
    System_Ext(xapi, "X API", "External publication channel; effects here are irreversible")
    System_Ext(models, "Model providers", "Advisory only; no publish, secret, migration or configuration authority")
    System_Ext(legacy, "Node/MongoDB platform", "Still authoritative for every binding not yet cut over")

    Rel(tenantOperator, platform, "Reviews, approves", "HTTPS /v1")
    Rel(tenantAdmin, platform, "Administers own tenant", "HTTPS /v1")
    Rel(platformOperator, platform, "Platform administration with reason and audit", "HTTPS /v1/platform")
    Rel(tenantOperator, idp, "Authenticates", "OIDC")
    Rel(platform, idp, "Validates token, derives ActorContext", "JWKS")
    Rel(platform, epdk, "Reads stations and tariffs", "HTTPS, allowlisted, no credential")
    Rel(platform, cpoSites, "Reads published tariffs", "HTTPS under source policy")
    Rel(platform, feeds, "Acquires raw items", "HTTPS, robots honoured")
    Rel(platform, xapi, "Publishes an approved revision, once", "HTTPS, receipt first")
    Rel(platform, models, "Requests bounded advisory tasks", "HTTPS through one gateway")
    Rel(xapi, reader, "Delivers", "")
    Rel(legacy, platform, "Hands over authority one cohort at a time", "Signed cutover")

    UpdateLayoutConfig($c4ShapeInRow="3", $c4BoundaryInRow="1")
```

Two things this view exists to make unmissable. **The identity provider is not
in the authority path for tenancy** — it proves a subject; Tenant Management
decides what that subject may do in which tenant (P-07). And **the Node
platform is still the authority**, not a legacy system waiting to be switched
off; every binding it holds stays authoritative until that binding's cohort
passes a signed cutover gate (P-02).

## 3. DIA-041 — Pooled cell containers (C4 L2)

```mermaid
C4Container
    title DIA-041 Containers in one pooled cell — deliberately showing the scope boundary

    Person(operator, "Tenant operator", "Holds a business token for one tenant")
    Person(platformOperator, "Platform operator", "Separate client and grant")

    Container_Boundary(edge, "Edge") {
        Container(waf, "AWS WAF and Regional REST API", "API Gateway", "Rate rules, size limits, Cognito authorizer, T0..T3 throttle classes")
    }

    Container_Boundary(tenantPlane, "Tenant-scoped plane — every key leads with TENANT#tenantId") {
        Container(queryApi, "query-api", "FN-API-01, Go on Lambda arm64", "Read model and prebuilt safe views only. No mutation, secret, publish or KMS-decrypt permission")
        Container(commandApis, "Context command APIs", "FN-API-02..07, Go on Lambda", "source, content, publishing, newsletter, cpo, catalog. One deployable, one context, one role")
        Container(objectApis, "Object upload and read APIs", "FN-API-13/14 per owning context", "Reservation, exact part lease, capped Range read. No presign, list or cross-context authority")
        Container(workers, "Context workers", "FN-WRK-*, Go on Lambda", "Consume commands under durable inbox claims; perform provider effects after a receipt")
        Container(dispatchers, "Outbox dispatchers", "FN-EVT-*, Go on Lambda", "Publish committed outbox items to the bus; per-context, exact source and detail-type sets")
        ContainerDb(contextTables, "Context tables", "DynamoDB", "One per bounded context. Tenant-leading keys, scope-leading GSIs, no tenant-facing Scan")
        ContainerDb(readModel, "Read model", "DynamoDB", "Rebuildable versioned projections; responses carry freshness")
        ContainerDb(quarantine, "Quarantine bucket", "S3-09 per object-owning context", "Untrusted bytes; nothing is served from here")
    }

    Container_Boundary(controlPlane, "Control plane — separately permissioned") {
        Container(tenantApi, "tenant-api", "FN-API-09, Go on Lambda", "Writes the ORCH prefix only; never protected tenant state")
        Container(admission, "tenant-admission-api", "FN-API-11, internal, IAM SigV4", "Issues TenantAccessDecision and usage reservations. Not routable from the edge")
        Container(sessionApi, "session-api", "FN-API-10, Go on Lambda", "Exact-subject membership discovery and tenant selection. Bootstrap tokens only")
        Container(broker, "Protected-write broker", "FN-WRK-29 exact aliases", "The sole writer of protected tenant authority state")
        ContainerDb(tenantTables, "Tenant Management tables", "DATA-11/12/16/18", "Accounts, memberships, entitlements, usage, holdings, journal")
    }

    Container_Boundary(platformPlane, "Platform-reference plane — separate tables and roles") {
        Container(platformApis, "Platform reference APIs", "FN-API-12A/12B", "platform-source-api and platform-cpo-api. Cannot reach a tenant table")
        ContainerDb(platformTables, "Platform reference tables", "DATA-13/14", "PlatformScope facts: source definitions, operators, tariff and station snapshots")
    }

    Container_Boundary(safety, "Recovery safety plane — separate account and Region") {
        Container(safetyWriter, "safety-evidence-writer", "One role per lane", "Persists an intent to Object Lock and returns a signed receipt")
        ContainerDb(safetyStore, "Safety evidence", "S3-02 Object Lock, DATA-20", "Immutable intent records; monotonic receipt index")
    }

    System_Ext(providers, "External providers", "X, EPDK, CPO sites, feeds, model providers")

    Rel(operator, waf, "HTTPS /v1", "")
    Rel(platformOperator, waf, "HTTPS /v1/platform", "")
    Rel(waf, queryApi, "Reads", "")
    Rel(waf, commandApis, "Commands", "")
    Rel(waf, objectApis, "Uploads and range reads", "")
    Rel(waf, tenantApi, "Tenant control commands", "")
    Rel(waf, sessionApi, "Bootstrap only", "")
    Rel(waf, platformApis, "Platform reference commands", "")

    Rel(commandApis, admission, "Verifies membership, lifecycle, epochs; reserves usage", "SigV4")
    Rel(queryApi, admission, "Verifies membership before reading", "SigV4")
    Rel(objectApis, admission, "Verifies membership and byte quota", "SigV4")
    Rel(admission, tenantTables, "Bounded read; usage write only", "")

    Rel(commandApis, contextTables, "One TransactWriteItems: aggregate, idempotency claim, outbox", "")
    Rel(dispatchers, contextTables, "Reads the outbox lane", "Stream")
    Rel(workers, contextTables, "Inbox claim committed with the effect", "")
    Rel(queryApi, readModel, "Projection reads only", "")
    Rel(workers, readModel, "Projection reducers write", "")
    Rel(objectApis, quarantine, "Exact part upload capability", "")

    Rel(tenantApi, tenantTables, "ORCH prefix only", "")
    Rel(broker, tenantTables, "Sole protected writer", "")
    Rel(platformApis, platformTables, "PlatformScope only", "")

    Rel(workers, safetyWriter, "Persists intent before an irreversible effect", "Q-30")
    Rel(safetyWriter, safetyStore, "Object Lock write", "")
    Rel(safetyWriter, workers, "Signed receipt", "Q-31")
    Rel(workers, providers, "Effect, only after the receipt", "HTTPS")

    UpdateLayoutConfig($c4ShapeInRow="3", $c4BoundaryInRow="2")
```

The boundaries in this view are the point, not the boxes. Four planes exist
because a tenant wildcard must not be able to reach platform reference data, a
tenant API must not be able to write protected tenant authority state, and the
safety evidence that proves an irreversible effect was authorized must survive
the failure of the account that performed it. `query-api` is drawn touching
only the read model because that is a permission, not a convention (P-19).

Simplifications: one context table is drawn where the target has one per
context; workers, dispatchers and object APIs are each drawn once where the
target instantiates them per context; the model gateway, event bus and queues
are omitted for legibility and appear in the sequence views.

How the platform-reference plane is exercised in code today, so the view and
the implementation can be held together: `source-api` (FN-API-02) reads the
platform reference table for exactly two purposes, loading one definition to
create a subscription and listing the catalogue a tenant may subscribe from
(`ListPlatformSources`, under tenant admission and the read grant, with the
platform scope named explicitly on the port); it never writes it.
`platform-source-api` (FN-API-12A) lists the same catalogue under a system
context in the platform scope (`ListPlatformSourcesForPlatform`) and is the
only deployable that will change it, once `platform.sources.change`
(CMD-ACQ-003) has a use case. Neither path lets a tenant wildcard reach the
platform table: the tenant-side read is a projection of platform facts, and
the platform-side family refuses anything but a system context. The
`platformOperator` client and grant drawn above do not exist in code; until
they do, the platform family answers only where a composition root hands it a
context, which today is the local console alone (ADR-0033).

## 4. DIA-042 — Publishing components (C4 L3)

```mermaid
C4Component
    title DIA-042 Publishing — the receipt-before-effect path

    Container_Boundary(pub, "Publishing context") {
        Component(api, "publishing-api", "FN-API-04", "Approves a publication and returns 202. Has no provider or Q-30 permission")
        Component(approval, "Approval application", "Go application layer", "Binds an exact content hash, version, actor and expiry")
        Component(ledger, "Delivery ledger", "Domain", "PublicationAttempt, ExternalEffectLease, per-connection ordering")
        Component(oauth, "Publisher connection", "Domain", "KMS-encrypted token envelope; written once, never read back through an API")
        ComponentDb(data04, "Publishing table", "DATA-04", "Aggregates, idempotency claims, semantic outbox")
        ComponentDb(data21, "Safety intent outbox", "DATA-21, metadata only", "Separately permissioned; carries no content or credential")
        ComponentDb(data19, "Recovery checkpoints", "DATA-19", "Immutable external-effect checkpoints, separately retained")
        Component(evt1011, "Safety intent dispatcher", "FN-EVT-10/11", "Reads only DATA-21 and sends to one fixed Q-30 lane. No provider or decrypt authority")
        Component(router, "Publication command router", "FN-EVT-12", "Consumes publication.approved.v1 and derives the FIFO group without a table read")
        Component(deliver, "Delivery worker", "FN-WRK-11A", "Consumes Q-10, reloads DATA-04, condition-matches every field")
        Component(continue, "Receipt continuation", "FN-WRK-11B / FN-WRK-28", "Consumes the matching Q-31 receipt and checkpoints before the provider call")
    }

    Container_Boundary(safety, "Recovery Safety Evidence — separate account and Region") {
        Component(writer, "safety-evidence-writer", "One role per SafetyLaneId", "Object Lock write, monotonic index, signs the receipt")
    }

    System_Ext(x, "X API", "Irreversible effect")

    Rel(api, approval, "Approve", "")
    Rel(approval, data04, "Atomic: approval + idempotency + outbox + DATA-21 intent", "TransactWriteItems")
    Rel(approval, data21, "Metadata-only intent in the same transaction", "")
    Rel(data21, evt1011, "Stream", "")
    Rel(evt1011, writer, "CMD-TEN-021 on the bound lane", "Q-30")
    Rel(writer, continue, "RES-TEN-002 signed receipt", "Q-31")
    Rel(data04, router, "publication.approved.v1 through the outbox", "EventBridge")
    Rel(router, deliver, "CMD-PUB-003, FIFO group per connection", "Q-10")
    Rel(deliver, ledger, "Reserve attempt, lease the effect", "")
    Rel(continue, data19, "Checkpoint commits with the receipt, before the call", "")
    Rel(continue, x, "One create, provider retries disabled", "HTTPS")
    Rel(oauth, continue, "Decrypts the token envelope in-request only", "")

    UpdateLayoutConfig($c4ShapeInRow="3", $c4BoundaryInRow="1")
```

Read this view as an answer to one question: *what stops a duplicate
publication?* Four separate things, and no single one of them is trusted. The
API cannot call the provider at all. The dispatcher that carries the safety
intent cannot decrypt or publish. The receipt must exist and be verified before
`posting` commits. And the delivery ledger's uniqueness key
(`channel + connection + contentHash + approvalId`) makes a second attempt a
condition failure rather than a second tweet.

## 5. DIA-043 — Tenant Management components (C4 L3)

```mermaid
C4Component
    title DIA-043 Tenant Management — admission, orchestration and the protected-write broker

    Container_Boundary(tm, "Tenant Management") {
        Component(tenantApi, "tenant-api", "FN-API-09", "Writes only TENANT#t#ORCH#action#requestId. Denied raw protected writes")
        Component(sessionApi, "session-api", "FN-API-10", "Reads the exact-subject membership projection; returns no business data")
        Component(admissionApi, "tenant-admission-api", "FN-API-11", "TenantAccessDecision and TenantUsagePort. Internal, SigV4, not routable")
        Component(broker, "Protected-write broker", "FN-WRK-29 exact aliases", "The only writer of AUTH, ERASURE and SECJOURNAL partitions")
        Component(lifecycle, "Lifecycle orchestration", "FN-WRK-13A/13B", "Fence waves, drain, final negative barrier")
        Component(placement, "Placement orchestration", "FN-WRK-15A/15B", "Source fence, target prepare, finalize, activate")
        Component(offboard, "Offboarding orchestration", "FN-WRK-18A", "Export, erasure decision, absence verification")
        Component(receipts, "Receipt continuation", "FN-WRK-27", "Verifies Q-31 and invokes only the named broker alias")
        ComponentDb(data11, "Accounts and memberships", "DATA-11", "ORCH prefix, AUTH prefix, placement, entitlements")
        ComponentDb(data12, "Usage ledger", "DATA-12", "Reservations and settlements with a co-located outbox item")
        ComponentDb(data16, "Identifier reservations", "DATA-16", "TenantId reservation; never reused")
        ComponentDb(data18, "Security journal", "DATA-18", "Append-only lifecycle and security evidence")
        ComponentDb(data22, "Command fan-out lanes", "DATA-22", "One physical lane per origin action and target")
    }

    Component_Ext(contexts, "Business contexts", "Every tenant-scoped context", "Verify SEC-32 receipts independently before fencing")
    Component_Ext(safety, "Recovery Safety Evidence", "ORG-11", "Signs the receipts every protected transition waits for")

    Rel(sessionApi, data11, "Exact subject projection read", "")
    Rel(sessionApi, admissionApi, "Verifies membership before token issuance", "SigV4")
    Rel(contexts, admissionApi, "TenantAccessDecision per request; usage reserve and settle", "SigV4")
    Rel(admissionApi, data11, "Bounded TransactGetItems", "")
    Rel(admissionApi, data12, "Reservation write plus co-located outbox", "")
    Rel(tenantApi, data11, "ORCH pending record and manifest only", "")
    Rel(tenantApi, safety, "Intent through its DATA-21 lane, never directly", "")
    Rel(safety, receipts, "Signed receipt", "Q-31")
    Rel(receipts, broker, "Invokes only the exact named alias", "")
    Rel(broker, data11, "Sole protected writer", "")
    Rel(broker, data16, "Reserves the identifier", "")
    Rel(broker, data18, "Appends evidence", "")
    Rel(broker, data22, "Creates one control and leaf intent", "")
    Rel(data22, lifecycle, "Fan-out through the fixed lane", "Q-16")
    Rel(data22, placement, "Fan-out through the fixed lane", "Q-18")
    Rel(data22, offboard, "Fan-out through the fixed lane", "Q-23")
    Rel(lifecycle, contexts, "CMD-TEN-007 fence", "")
    Rel(placement, contexts, "CMD-TEN-009/013/014/018", "")
    Rel(offboard, contexts, "CMD-TEN-011/012/015", "")

    UpdateLayoutConfig($c4ShapeInRow="3", $c4BoundaryInRow="1")
```

The A/B split is the mechanism worth understanding here. The API (A) writes a
pending record and returns `202`; a separate continuation (B) verifies an
off-account receipt and then invokes one named alias; the broker alone writes
protected state. No single compromised component can both request and commit a
reduction in a tenant's access. This is why `tenants.memberships.change` and
`tenants.entitlements.change` return `202` for reductions but may return `200`
for increases: an increase is monotonic and safe, a reduction is a security
negative that needs the receipt.

## 6. DIA-044 — Admission and scope derivation (sequence)

```mermaid
sequenceDiagram
    autonumber
    actor U as Tenant operator
    participant E as WAF + API Gateway
    participant A as Cognito authorizer
    participant API as content-api (FN-API-03)
    participant ADM as tenant-admission-api (FN-API-11)
    participant DB as Content table (DynamoDB)

    U->>E: POST /v1/articles/{id}/reviews<br/>Bearer token, Idempotency-Key
    E->>E: WAF rules, size limit, throttle class T2
    E->>A: Validate signature, issuer, expiry, route scope
    A-->>E: Claims (sub, tenant_id, membership_version, placement, recovery_auth_epoch)
    E->>API: Invoke with claims
    API->>API: Assert token_use=access and client_id allowlisted
    Note over API: The token is evidence, not authority.<br/>Nothing has been decided yet.
    API->>ADM: TenantAccessDecision(subject, tenant_id, grant, expected versions)
    ADM->>ADM: Reload lifecycle, membership version, entitlement, placement, epochs
    alt Suspended, stale membership, wrong cell, or missing grant
        ADM-->>API: Denied
        API-->>U: 403 forbidden_scope (no repository call was made)
    else Admitted
        ADM-->>API: AdmissionDecision (grants, epochs, cell, decision id)
        API->>API: Construct immutable TenantContext from principal + decision
        API->>DB: Strong read of the aggregate at TENANT#t#ARTICLE#id
        API->>DB: TransactWriteItems — transition + idempotency claim + outbox item
        DB-->>API: Committed
        API-->>U: 200 with the new revision, or 409 stale_version
    end
```

If a path tenant identifier appears in the URL it is compared with the derived
context and must match exactly; it never selects the context (P-07). The
admission decision is cached for at most the NFR-TEN-004 staleness window
(5 minutes, `Proposed`), never globally, and a membership removal or suspension
blocks new commands inside that window.

## 7. DIA-045 — Accepted command, outbox and inbox (sequence)

```mermaid
sequenceDiagram
    autonumber
    actor O as Operator
    participant API as catalog-api (FN-API-07)
    participant T as Catalog table (DATA-07)
    participant D as Outbox dispatcher (FN-EVT)
    participant B as EventBridge + SQS (Q-09)
    participant W as Catalog worker (FN-WRK)
    participant R as Read-model reducer
    participant RM as Read model (DATA-09)

    O->>API: POST /v1/catalog/imports<br/>objectRef, Idempotency-Key
    API->>API: Admission, usage reservation, request hash
    API->>T: TransactWriteItems<br/>• CatalogImport run (pending)<br/>• IDEMPOTENCY claim (conditional)<br/>• audit record<br/>• outbox item CMD-CAT-001
    alt Idempotency claim conflicts, same request
        T-->>API: Condition failure
        API-->>O: 200 with the original outcome
    else Committed
        T-->>API: Committed
        API-->>O: 202 CommandAccepted { commandId, statusUrl }
    end
    Note over API,T: Nothing has been published yet.<br/>The event is durable because it is in the transaction.
    T->>D: Stream wakes the dispatcher
    D->>B: Publish CMD-CAT-001 (at least once)
    B->>W: Deliver, possibly more than once
    W->>T: Conditional inbox claim + batch effect in one transaction
    alt Claim already exists
        W->>W: Duplicate — no second effect
    else Claimed
        W->>T: Apply the bounded batch, advance progress, write EVT-CAT-001 to the outbox
    end
    W->>T: Terminal state + evidence + activation fact
    T->>D: Stream
    D->>B: Publish EVT-CAT-001
    B->>R: Deliver
    R->>RM: Rebuildable projection updated, freshness advanced
    O->>API: GET /v1/catalog/commands/{commandId}
    API-->>O: CommandStatus (authoritative, not a projection)
```

The two failure windows this shape closes: publishing before the commit would
announce a change that may roll back, and publishing after the commit would
lose the fact if the process died in between. Putting the outbox item inside
the transaction converts "possibly lost" into "possibly twice", and the inbox
claim makes the duplicate harmless (P-15, NFR-DAT-002/003).

## 8. DIA-046 — Publication approve to deliver (sequence)

```mermaid
sequenceDiagram
    autonumber
    actor O as Approver
    participant API as publishing-api (FN-API-04)
    participant D4 as DATA-04
    participant D21 as DATA-21 safety outbox
    participant EV as FN-EVT-10/11
    participant SW as safety-evidence-writer (ORG-11)
    participant K as FN-WRK-28 continuation
    participant RT as FN-EVT-12 router
    participant WK as FN-WRK-11A/11B
    participant X as X API

    O->>API: POST /v1/publications/{id}/approvals<br/>contentHash, expectedVersion, reason
    API->>API: Step-up profile: recent auth, MFA, actor bound
    API->>D4: TransactWriteItems — approval + delivery uniqueness key + outbox + DATA-21 intent
    API->>D21: Metadata-only intent (no content, no credential)
    API-->>O: 202 CommandAccepted
    Note over API: The API has no provider permission<br/>and no Q-30 permission. It stops here.
    D4->>RT: publication.approved.v1
    RT->>WK: CMD-PUB-003 on the per-connection FIFO group (Q-10)
    D21->>EV: Stream
    EV->>SW: CMD-TEN-021 EXTERNAL_EFFECT on the bound Q-30 lane
    SW->>SW: Object Lock write, monotonic DATA-20 advance
    SW->>K: RES-TEN-002 signed receipt (Q-31)
    K->>K: Verify signature, lane, epochs, sequence
    K->>D4: Commit posting + receipt + ExternalEffectLease + DATA-19 checkpoint
    Note over K: Only now may a provider call happen.
    K->>X: POST /2/tweets (create retries disabled)
    alt Provider confirms
        X-->>K: id
        K->>D4: posted + result checkpoint
    else Timeout or ambiguous
        X-->>K: timeout
        K->>D4: uncertain — resolved through the ledger, never a blind retry
    end
    K->>D4: EVT-PUB-002 delivery resolved
```

The reason approval and delivery are separate operations is in the middle of
this diagram: between them sits an off-account, immutable receipt. A duplicate
post cannot be retracted, so the protection has to be preventive. The
`uncertain` state is deliberate — it is better than a retry that might publish
twice, and NFR-SEC-013 accepts it as an outcome (SLO-PUB-01: zero duplicate
publications).

## 9. DIA-047 — Tenant provisioning (sequence)

```mermaid
sequenceDiagram
    autonumber
    actor P as Platform operator
    participant API as tenant-api (FN-API-09)
    participant O as PLATFORM#ORCH partition
    participant D21 as DATA-21 bootstrap lane
    participant SW as safety-evidence-writer
    participant W27 as FN-WRK-27 continuation
    participant BR as FN-WRK-29 broker
    participant D11 as DATA-11 / DATA-16 / DATA-18

    P->>API: POST /v1/platform/tenants<br/>reason, Idempotency-Key (no client-chosen id)
    API->>API: Generate prospectiveTenantId (tnt_ + ULID), reject a client id
    API->>O: TransactWriteItems — pending request + frozen holding manifest
    API->>D21: TENANT_BOOTSTRAP intent (PlatformScope, prospective id)
    API-->>P: 202 CommandAccepted
    D21->>SW: CMD-TEN-021 on the bootstrap lane
    SW->>W27: RES-TEN-002 receipt bound to the prospective id and request hash
    W27->>W27: Verify receipt, request version, control-plane epoch
    W27->>BR: Invoke only the bootstrap alias
    BR->>D11: One bounded transaction — TENANT_BOOTSTRAP_TRANSITION
    Note over BR,D11: The single closed exception where a PlatformScope request<br/>and its same-id TenantScope records commit together.
    BR->>D11: DATA-16 reservation, account, membership, entitlement, holdings, first DATA-18 entry
    loop For each initial context holding
        BR->>BR: Receipt-bound registration, conditional
    end
    BR->>D11: Last conditional registration commits active + EVT-TEN-011
    Note over BR: TenantId is now real and is never reused,<br/>including after erasure (P-10).
```

Every other command in the platform is forbidden from mixing scopes in one
transaction. This is the one exception, and it is closed: ordinary business
code cannot reach the alias, the intent class is fixed, and the receipt binds
the prospective identifier before any tenant-scoped record exists.

## 10. DIA-048 — Object upload and promotion (sequence)

```mermaid
sequenceDiagram
    autonumber
    actor U as Tenant user
    participant UP as object-upload-api-media (FN-API-13)
    participant ADM as tenant-admission-api
    participant S3Q as Quarantine bucket (S3-09)
    participant BK as Capability broker
    participant SB as Hostile-input sandbox (PER_TENANT, no AWS, no network)
    participant SV as Scan supervisor (non-parsing)
    participant GD as GuardDuty
    participant PR as Promoter (non-parsing)
    participant S3V as Validated prefix

    U->>UP: POST /v1/media/uploads<br/>purpose, mediaType, size, sha256, Idempotency-Key
    UP->>ADM: Reserve byte quota (DATA-12) before any capability
    UP->>UP: Create reservation, generate the key server-side
    UP-->>U: 201 UploadReservation (no bucket, no key, no general put)
    U->>UP: POST .../part-authorizations (exact part number)
    UP-->>U: One short-lived UploadPart URL with signed checksum and length headers
    U->>S3Q: PUT that one part only
    U->>UP: POST .../completion
    UP->>S3Q: Broker completes the multipart, HEADs the generated key
    UP->>UP: Commit exact version and hash as pending_validation + CMD-OBJ-001
    UP-->>U: 202 (status only)
    Note over U,S3Q: Bytes exist but are not claimable and not readable<br/>through any business path.
    GD->>SV: Object result, normalized to RES-OBJ-002 by FN-WRK-25
    BK->>SB: Nonce-bound presigned GET, passed directly
    SB-->>BK: At most 4 KiB of untrusted output
    BK->>BK: Closed-schema validation — invalid output discarded without logging
    BK->>SV: Sanitized DTO or fixed unknown
    SV->>PR: RES-OBJ-001 signed, joining the sanitized DTO and the service verdict
    alt Clean, still pending_validation, same attempt and profile
        PR->>S3V: Conditionally copy exactly one attested version
        PR->>PR: available — only now may an opaque objectRef be issued
    else Failure, unknown, timeout or late
        PR->>PR: Non-serving — reconciled, never promoted
    end
    U->>UP: GET /v1/media/assets/{id}/versions/{v}/content
    UP-->>U: 206 one server-capped Range, nosniff, validated media type
```

Scan before serve is the rule this whole chain implements. Note what never
crosses a boundary: the client gets one part URL and never a bucket, key or
list capability; the sandbox has no AWS, log or network authority; the
supervisor never sees the bytes or the raw sandbox output; and no S3 URL is
ever returned to a reader — the read is a bounded Lambda Range response
(P-17, NFR-SEC-009).

## 11. DIA-049 — Daily editorial pipeline (flow)

```mermaid
flowchart TB
    S(["EventBridge Scheduler<br/>daily run"]) --> R1

    subgraph WFL["Workflow operations — coordinates, owns only run state"]
        R1["runs.start<br/>CMD-WFL-001 accepted, 202 + receipt"]
        R9["Run terminal<br/>EVT-WFL-002"]
    end

    subgraph ACQ["Acquisition — Core"]
        A1["Fetch under source policy<br/>robots, honest UA, bounded"]
        A2["RawItemReceipt committed<br/>+ outbox EVT-ACQ-001"]
    end

    subgraph CNT["Content and editorial — Core"]
        C1["Normalize, enrich, extract<br/>CMD-CNT-001"]
        C2["Article revision<br/>+ outbox EVT-CNT-001"]
        C3{"Editorial review<br/>articles.review"}
    end

    subgraph DED["Duplicate resolution — Supporting"]
        D1["Deterministic clustering<br/>CMD-DED-001"]
        D2["Primary chosen<br/>EVT-DED-001"]
    end

    subgraph AI["Model gateway — Generic platform"]
        M1["Bounded advisory task<br/>CMD-AI-001, DLP, budget"]
    end

    subgraph NWS["Newsletter — Supporting"]
        N1["Build version<br/>CMD-NWS-001"]
        N2{"newsletters.approve<br/>exact version + item revisions"}
    end

    subgraph PUB["Publishing — Core"]
        P1["publications.prepare<br/>content hash bound"]
        P2{"publications.approve<br/>step-up, hash-bound"}
        P3["Receipt, then deliver once<br/>see DIA-046"]
    end

    RM[("Read model<br/>rebuildable projections")]

    R1 --> A1 --> A2 --> C1 --> C2 --> D1 --> D2
    C2 -.->|"advisory only"| M1
    M1 -.->|"proposal, never a decision"| C3
    D2 --> C3
    C3 -->|"selected"| N1
    C3 -->|"selected"| P1
    N1 --> N2
    P1 --> P2 --> P3
    P3 --> R9
    N2 --> R9
    A2 -.-> RM
    C2 -.-> RM
    D2 -.-> RM
    P3 -.-> RM

    classDef core fill:#0b3d5c,stroke:#0b3d5c,color:#ffffff
    classDef sup fill:#1f6f8b,stroke:#1f6f8b,color:#ffffff
    classDef gen fill:#4a5568,stroke:#4a5568,color:#ffffff
    class ACQ,CNT,PUB core
    class DED,NWS sup
    class AI,WFL gen
```

Solid arrows are commands and facts that carry authority; dotted arrows are
advisory or projection paths that carry none. The two diamonds are the only
places a human decision is required, and they are deliberately in different
contexts: Content decides whether an article is fit to publish, Publishing
decides whether an approved revision may leave the platform. Workflow appears
at both ends and nowhere in the middle, because it coordinates and never
decides.

## 12. DIA-050 — Per-cohort cutover wave (flow)

```mermaid
flowchart TB
    G{{"Entry: the context's own gate<br/>plus G2"}} --> F1
    F1["WP-8.x.1 Freeze source schema,<br/>contract and transformation version"] --> F2
    F2["WP-8.x.2 Snapshot MongoDB and objects<br/>with manifest and hashes"] --> F3
    F3["WP-8.x.3 Transform into an isolated<br/>tenant-leading target; record rejects"] --> F4
    F4["WP-8.x.4 Replay deltas through<br/>stable versioned contracts"] --> F5
    F5["WP-8.x.5 Shadow and dual-read compare<br/>— no second writer"] --> F6
    F6["WP-8.x.6 Implement and rehearse the<br/>reverse delta path Go → Node"] --> F7
    F7["WP-8.x.7 Brief freeze of the current writer"] --> F8
    F8["Drain and reconcile<br/>counts, hashes, references, outbox, fences"] --> D1
    D1{"Zero unexplained<br/>difference?"}
    D1 -->|No| F4
    D1 -->|Yes| SW["Sign the authority switch<br/>advance the context authority epoch"]
    SW --> F9["WP-8.x.8 Observe"]
    F9 --> D2{"Healthy?"}
    D2 -->|Yes| K["Keep the rollback delta<br/>until the window expires"]
    D2 -->|No| RB["Controlled rollback:<br/>fence the new writer first,<br/>then re-enable the old"]
    RB --> F9
    K --> DONE(["G8 accepted for this cohort"])

    N1["One tenant and context cohort at a time"] -.-> G
    N2["Exactly one writer at every instant.<br/>A projection switch is not an authority switch"] -.-> SW
    N3["Rollback requires REL-003 restore evidence<br/>on the Node side (R-26)"] -.-> RB
```

The loop back from reconciliation to delta replay is the part people cut when
schedules tighten, and it is the part that makes the switch safe. Note that
rollback fences the new writer *before* re-enabling the old one — the failure
this prevents is two writers during the recovery, which is worse than the
outage that triggered it.

## 13. DIA-051 — Scaling escalation ladder (flow)

```mermaid
flowchart TB
    H(["Symptom: throttling, hot partition,<br/>or one tenant degrading others"]) --> Q0
    Q0{"Is the query bounded?<br/>Fixed page, time horizon, fair lease"}
    Q0 -->|No| S1["Bound it. Most hot-partition reports<br/>are unbounded pages"]
    Q0 -->|Yes| Q1
    Q1{"Is this one tenant<br/>consuming the cell?"}
    Q1 -->|Yes| S2["Fair-share admission and usage<br/>reservations, P-09. A fairness problem<br/>is not a key problem"]
    Q1 -->|No| Q2
    Q2{"Genuinely one key absorbing<br/>writes faster than a partition can?"}
    Q2 -->|No| S3["Re-measure. Do not add buckets<br/>on suspicion — the count is fixed<br/>per table version"]
    Q2 -->|Yes| S4["Fixed-count, schema-versioned buckets.<br/>Every read now fans out across them"]
    S4 --> Q3{"Still hot after<br/>the measured window?"}
    Q3 -->|Yes| S5["Split for heat:<br/>separate the hot item family"]
    S5 --> Q4{"Cell-level impact<br/>on other tenants?"}
    Q4 -->|Yes| S6["Another pooled cell;<br/>TenantPlacement routes to it"]
    S6 --> Q5{"Measured trigger for<br/>dedicated isolation?"}
    Q5 -->|Yes| S7["Silo: one tenant, one cell.<br/>Same contracts, same artifacts"]

    X1["Never: a hand-built hash ring.<br/>DynamoDB already partitions, and automatic<br/>rebalancing is the property this platform<br/>may not have — tenant data moves only with<br/>a fence, a receipt and reconciliation"]
    X2["Every step from buckets onward needs<br/>measured evidence and an ADR, with the<br/>threshold written down BEFORE the<br/>measurement (P-04)"]

    S4 -.-> X2
    S6 -.-> X2
    Q2 -.-> X1
```

The ladder exists because the two cheapest rungs fix most reported cases and
neither of them touches a key. Salting a whale tenant spreads its storage and
leaves its consumption exactly where it was, so the quiet tenants stay starved
and the team has spent a migration to learn it.

## 14. DIA-052 — Tenant lifecycle (state)

```mermaid
stateDiagram-v2
    direction TB
    [*] --> requested: tenants.provision (202)
    requested --> active: TENANT_BOOTSTRAP receipt,<br/>every initial holding registered<br/>EVT-TEN-011

    active --> suspending: LIFECYCLE_START_FENCE receipt<br/>CMD-TEN-002
    suspending --> suspended: all contexts fenced and drained,<br/>final negative receipt<br/>EVT-TEN-004
    suspended --> active: reactivate — monotonic increase alias

    active --> placing: CMD-TEN-003
    placing --> active: source fenced, target prepared,<br/>finalized and activated<br/>EVT-TEN-018

    suspended --> exporting: tenants.exports.create
    active --> exporting: tenants.exports.create
    exporting --> suspended: EVT-TEN-008 export completed
    exporting --> active: EVT-TEN-008 export completed

    suspended --> offboardDecided: tenants.offboarding-decisions.create<br/>reason, policy versions, approvals
    offboardDecided --> erasing: ERASURE_START_FENCE receipt
    erasing --> erased: every participant staged,<br/>absence independently verified,<br/>ERASURE_TERMINAL_INTENT receipt<br/>EVT-TEN-014
    erased --> [*]

    note right of suspending
        Suspension blocks new commands and
        external effects while preserving
        evidence (NFR-TEN-006)
    end note

    note right of erased
        TenantId is never reused.
        The tombstone survives the data.
    end note
```

Nothing in this machine moves on a timer or an inference. Every transition into
a state that reduces access waits for a receipt from a separate account, and
every transition out of one is a distinct authorized command. The path from
`active` to `erased` cannot be short-circuited: it runs through suspension, an
explicit recorded decision, a fence, per-participant staging and independent
absence verification (NFR-CMP-003).

## 15. What these views deliberately omit

- **Every AWS resource that is not yet authorized.** These are Proposed views
  of a Proposed architecture; G0 is not held and no account, stack or resource
  exists.
- **The current Node platform's internals.** It appears once, in DIA-040, as
  the still-authoritative system. Its route inventory lives in
  `docs/current-platform/`.
- **Cell topology beyond one cell.** The first release has one pooled cell;
  a second cell and a silo are Conditional on measured triggers and an ADR.
- **Media renditions, newsletter delivery and WebSocket progress**, each of
  which has an open decision (ADR-0017, WP-6.6, NFR-AVL-007).

## 16. Verification and identifier allocation

- DIA-040..DIA-052 are allocated here from the next free block after DIA-039;
  DIA-011..038 belong to pull request #2's source-only PlantUML proposals.
  Identifiers are allocated from `main` after rebasing and are never reused.
- No `.puml` file and no file under `diagrams/rendered/` is added or changed by
  this document, and no file is added under `docs/aws-serverless/`, so the
  verifier's 36-file package count and the frozen source/render pairs are
  unaffected.
- Every Mermaid block in this document parses under the pinned
  `@mermaid-js/mermaid-cli` used for the check; parsing is not the same as
  correctness, and each view was read back against its source document by hand.
- These views become rendered artifacts only through WP-0.7, after ADR-0020 is
  accepted. Until then they are input to a gate, not evidence from one.
