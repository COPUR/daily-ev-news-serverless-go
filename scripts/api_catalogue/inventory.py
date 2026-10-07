"""Single source of truth for the target /v1 API catalogue.

Each operation is one dict. Fields:
  id        operation ID (family.action; dotted, as the domain BOM uses)
  ctx       bounded context / capability
  method    HTTP method
  path      /v1 path template
  summary   one line
  params    list of (name, in, type, required, description)
  body      request schema name or None
  responses dict status -> (schema or None, description)
  profile   security profile ID (SP-*)
  grant     required grant (admission decision) or route rule
  idem      idempotency rule
  fn        deployable / BOM function ID
  ms        milestone / gate
  contracts list of CMD/EVT/RES IDs the operation starts or reads
  origin    BOM | MEDIA | NEW
  notes     free text
"""

OPS = []


def op(id, ctx, method, path, summary, params=(), body=None, responses=None,
       profile="SP-TR", grant="", idem="n/a", fn="", ms="", contracts=(),
       origin="NEW", notes=""):
    OPS.append(dict(id=id, ctx=ctx, method=method, path=path, summary=summary,
                    params=list(params), body=body, responses=responses or {},
                    profile=profile, grant=grant, idem=idem, fn=fn, ms=ms,
                    contracts=list(contracts), origin=origin, notes=notes))


CURSOR = ("cursor", "query", "string", False, "Opaque signed pagination token; scoped to the verified tenant")
LIMIT = ("limit", "query", "integer", False, "Page size, 1-100, default 25")
CMDID = ("commandId", "path", "string", True, "Command identifier returned by an accepted command")
IDEMP = "Idempotency-Key required; scoped to (tenant, subject, operation); 24 h dedupe window"
IDEMV = "Idempotency-Key required plus expectedVersion in body"
VER = "expectedVersion in body; 409 on stale version"

# ---------------------------------------------------------------- platform
op("health.get", "Platform", "GET", "/v1/health", "Liveness and version; no dependency detail",
   responses={"200": ("Health", "Bounded public status")}, profile="SP-PUB", grant="none",
   fn="FN-API-01 `query-api` (WP-1.5 health/query function)", ms="M1 / G1", origin="BOM",
   notes="No secrets, dependency names or internal identifiers in the body")

op("commands.get", "Platform (every command API)", "GET", "/v1/{family}/commands/{commandId}",
   "Status resource for any 202-accepted command of that family",
   params=[("family", "path", "string", True, "Route family that accepted the command (sources, runs, publications, ...)"), CMDID],
   responses={"200": ("CommandStatus", "accepted, duplicate, running, completed, rejected, or dependency-failed with a stable errorCode"),
              "404": ("Problem", "Unknown or foreign-tenant command")},
   profile="SP-TR", grant="read grant of the family", fn="Accepting API of the family", ms="M2 / G2",
   notes="The `statusUrl` in every CommandAccepted body points here; a command is never looked up across tenants")

# ---------------------------------------------------------- identity bootstrap
op("session.memberships.list", "Identity bootstrap (session-api)", "GET", "/v1/session/memberships",
   "Memberships of the exact verified subject from the derived DATA-15 projection",
   responses={"200": ("MembershipList", "Candidate tenants: tenantId, display name, membership version, lifecycle; no business data")},
   profile="SP-BOOT", grant="bootstrap client class only", fn="FN-API-10 `session-api`", ms="M2 / G2", origin="BOM",
   notes="Denied on every business route; returns no tenant business data")
op("session.tenant.select", "Identity bootstrap (session-api)", "POST", "/v1/session/tenant-selections",
   "Select one membership; FN-API-11 verifies subject/tenant/lifecycle/versions in DATA-11 before the identity-ADR token flow",
   body="TenantSelection",
   responses={"200": ("TenantSelectionResult", "Selection accepted; token issuance per ADR-0006"),
              "403": ("Problem", "Subject is not a current member or tenant not active")},
   profile="SP-BOOT", grant="bootstrap client class only", idem="Natural: (subject, tenantId, nonce)",
   fn="FN-API-10 `session-api` + FN-API-11 `tenant-admission-api`", ms="M2 / G2", origin="BOM")

# ------------------------------------------------------------ tenant management
TM = "Tenant Management (tenant-api)"
op("tenant.get", TM, "GET", "/v1/tenant", "Own tenant account summary: lifecycle, entitlement policy version, placement, holdings summary",
   responses={"200": ("TenantSummary", "Own tenant only")}, profile="SP-TR", grant="tenant:read",
   fn="FN-API-01 `query-api` (tenant projection)", ms="M2 / G2")
op("tenant.memberships.list", TM, "GET", "/v1/tenant/memberships", "Members and grants of the own tenant",
   params=[CURSOR, LIMIT], responses={"200": ("MembershipPage", "Subjects, grant sets, membership versions")},
   profile="SP-TR", grant="tenant:memberships:admin", fn="FN-API-01 `query-api`", ms="M2 / G2")
op("tenants.memberships.change", TM, "POST", "/v1/tenant/memberships",
   "Add, grant-change or revoke one membership of the own tenant",
   body="MembershipChange",
   responses={"200": ("Membership", "Increase applied through the monotonic broker alias"),
              "202": ("CommandAccepted", "Reduction: ORCH pending plus DATA-21 SECURITY_NEGATIVE committed; effective when FN-WRK-27 claims Q-31")},
   profile="SP-TCX", grant="tenant:memberships:admin", idem=IDEMV, fn="FN-API-09 `tenant-api`", ms="M2 / G2",
   contracts=["CMD-TEN-001", "EVT-TEN-001"], origin="BOM",
   notes="API writes the ORCH prefix only; protected state is written by FN-WRK-29 alone")

PA = "Tenant Management, platform administration (tenant-api)"
op("platform.tenants.list", PA, "GET", "/v1/platform/tenants", "Operator list of tenant accounts",
   params=[("lifecycle", "query", "string", False, "Filter by lifecycle state"), CURSOR, LIMIT],
   responses={"200": ("TenantPage", "Operator projection")}, profile="SP-PA", grant="platform:tenants:read",
   fn="FN-API-01 `query-api` (operator projection)", ms="M2 / G2")
op("platform.tenants.get", PA, "GET", "/v1/platform/tenants/{tenantId}", "Operator view of one tenant",
   params=[("tenantId", "path", "TenantId", True, "Explicit target; resolved and audited through Tenant Management")],
   responses={"200": ("TenantSummary", "Lifecycle, entitlement, placement, holdings, open runs")},
   profile="SP-PA", grant="platform:tenants:read", fn="FN-API-01 `query-api` (operator projection)", ms="M2 / G2")
op("tenants.provision", PA, "POST", "/v1/platform/tenants", "Provision a tenant; server generates the TenantId",
   body="TenantProvision",
   responses={"202": ("CommandAccepted", "Only after DATA-11 PLATFORM#ORCH pending plus DATA-21 TENANT_BOOTSTRAP commit")},
   profile="SP-PA", grant="platform:tenants:admin", idem="Idempotency-Key plus request hash; a client-chosen tenant ID is rejected",
   fn="FN-API-09 `tenant-api`", ms="M2 / G2", contracts=["CMD-TEN-010", "CMD-TEN-021", "EVT-TEN-011"], origin="BOM",
   notes="FN-WRK-27 verifies the Q-31 receipt and may invoke only the FN-WRK-29 bootstrap alias")
op("tenants.lifecycle.change", PA, "POST", "/v1/platform/tenants/{tenantId}/lifecycle", "Suspend or reactivate",
   params=[("tenantId", "path", "TenantId", True, "Explicit target")], body="LifecycleChange",
   responses={"202": ("CommandAccepted", "Suspend commits ORCH plus DATA-21 and returns; reactivate uses the increase alias")},
   profile="SP-PA", grant="platform:tenants:admin", idem="Idempotency-Key plus expectedTenantEpoch and reason",
   fn="FN-API-09 `tenant-api`", ms="M2 / G2", contracts=["CMD-TEN-002", "EVT-TEN-002", "EVT-TEN-004"], origin="BOM")
op("tenants.entitlements.change", PA, "PUT", "/v1/platform/tenants/{tenantId}/entitlements", "Replace the entitlement profile",
   params=[("tenantId", "path", "TenantId", True, "Explicit target")], body="EntitlementChange",
   responses={"200": ("Entitlement", "Increase applied"), "202": ("CommandAccepted", "Reduction pending Q-31 receipt")},
   profile="SP-PA", grant="platform:tenants:admin", idem="expectedPolicyVersion plus Idempotency-Key",
   fn="FN-API-09 `tenant-api`", ms="M2 / G2", contracts=["CMD-TEN-004", "EVT-TEN-006"], origin="BOM")
op("tenants.placement.change", PA, "POST", "/v1/platform/tenants/{tenantId}/placements", "Move the tenant to another cell (Conditional capability)",
   params=[("tenantId", "path", "TenantId", True, "Explicit target")], body="PlacementChange",
   responses={"202": ("CommandAccepted", "After idempotent ORCH plus DATA-22 Q-18 control intent commit")},
   profile="SP-PA", grant="platform:tenants:place", idem="Idempotency-Key plus expected epochs and cell",
   fn="FN-API-09 `tenant-api`", ms="M2 design; drills G8/G9", contracts=["CMD-TEN-003", "EVT-TEN-005"], origin="BOM")
op("tenants.exports.create", PA, "POST", "/v1/platform/tenants/{tenantId}/exports", "Start a tenant export run",
   params=[("tenantId", "path", "TenantId", True, "Explicit target")], body="ExportRequest",
   responses={"202": ("CommandAccepted", "After idempotent ORCH plus DATA-22 Q-23 export-start intent commit")},
   profile="SP-PA", grant="platform:tenants:export", idem="Idempotency-Key plus reason",
   fn="FN-API-09 `tenant-api`", ms="M2 / G2; drills G7", contracts=["CMD-TEN-008", "EVT-TEN-008"], origin="BOM")
op("tenants.offboarding-decisions.create", PA, "POST", "/v1/platform/tenants/{tenantId}/offboarding-decisions",
   "Record a destructive offboarding decision; erasure only after the later SEC-32 receipt",
   params=[("tenantId", "path", "TenantId", True, "Explicit target")], body="OffboardingDecision",
   responses={"202": ("CommandAccepted", "ORCH plus exact DATA-22 Q-23 CMD-TEN-020 intent committed")},
   profile="SP-PD", grant="platform:tenants:offboard", idem="Idempotency hash over decision kind, policy versions and approval references",
   fn="FN-API-09 `tenant-api`", ms="M2 / G2; drills G7/G9", contracts=["CMD-TEN-020", "EVT-TEN-014"], origin="BOM")

# ---------------------------------------------------------------- acquisition
ACQ = "Acquisition (source-api, platform-source-api)"
op("sources.list", ACQ, "GET", "/v1/sources", "Tenant source policies", params=[("enabled", "query", "boolean", False, "Filter"), CURSOR, LIMIT],
   responses={"200": ("SourcePage", "Projection with policy versions")}, profile="SP-TR", grant="sources:read",
   fn="FN-API-01 `query-api`", ms="M4 / G4")
op("sources.get", ACQ, "GET", "/v1/sources/{sourceId}", "One source policy with health counters",
   params=[("sourceId", "path", "string", True, "Opaque source ID")], responses={"200": ("Source", "Exact policy version")},
   profile="SP-TR", grant="sources:read", fn="FN-API-01 `query-api`", ms="M4 / G4")
op("sources.health.get", ACQ, "GET", "/v1/sources/health", "Ingestion and signal counters per source (projection)",
   responses={"200": ("SourceHealth", "Bounded counters and freshness")}, profile="SP-TR", grant="sources:read",
   fn="FN-API-01 `query-api`", ms="M4 / G4")
op("taxonomy.packs.list", ACQ, "GET", "/v1/taxonomy/packs", "Approved taxonomy/trend packs (PlatformScope reference read)",
   responses={"200": ("TaxonomyPackList", "Immutable, version-bound reference facts")}, profile="SP-TR", grant="news:read",
   fn="FN-API-01 `query-api`", ms="M4 / G4", notes="Read of a platform reference; never written by a tenant route")
op("sources.create", ACQ, "POST", "/v1/sources", "Create a source policy", body="SourceCreate",
   responses={"201": ("Source", "Committed in the Acquisition transaction with outbox"), "409": ("Problem", "Duplicate idempotency key with different payload")},
   profile="SP-TC", grant="sources:admin", idem=IDEMP, fn="FN-API-02 `source-api`", ms="M4 / G4", contracts=["CMD-ACQ-001"], origin="BOM")
op("sources.change", ACQ, "PATCH", "/v1/sources/{sourceId}", "Change policy fields, including enabled flag",
   params=[("sourceId", "path", "string", True, "Opaque source ID")], body="SourcePatch",
   responses={"200": ("Source", "New policy version"), "409": ("Problem", "Stale expectedPolicyVersion")},
   profile="SP-TC", grant="sources:admin", idem="expectedPolicyVersion", fn="FN-API-02 `source-api`", ms="M4 / G4", contracts=["CMD-ACQ-001"], origin="BOM")
op("sources.retire", ACQ, "POST", "/v1/sources/{sourceId}/retirements", "Retire a source (soft; receipts and evidence retained)",
   params=[("sourceId", "path", "string", True, "Opaque source ID")], body="Retirement",
   responses={"200": ("Source", "Retired policy version")}, profile="SP-TCX", grant="sources:admin", idem=IDEMV,
   fn="FN-API-02 `source-api`", ms="M4 / G4", contracts=["CMD-ACQ-001"], notes="Replaces the current DELETE; nothing is physically deleted")
op("sources.probe", ACQ, "POST", "/v1/sources/{sourceId}/probes", "Bounded connector probe and signal preview (current test-scrape)",
   params=[("sourceId", "path", "string", True, "Opaque source ID")], body="ProbeRequest",
   responses={"202": ("CommandAccepted", "Probe runs in the source-fetch worker under the source's rate policy; result on the status resource")},
   profile="SP-TC", grant="sources:admin", idem=IDEMP, fn="FN-API-02 `source-api` → Q-02", ms="M4 / G4", contracts=["CMD-ACQ-002"],
   notes="Response-size, timeout and host policy identical to a scheduled fetch; no persistence of body text")
op("sources.proposals.list", ACQ, "GET", "/v1/sources/proposals", "Scraper improvement proposals with decision state",
   params=[("state", "query", "string", False, "proposed, approved, rejected"), CURSOR, LIMIT],
   responses={"200": ("ProposalPage", "Cache-Control: no-store")}, profile="SP-TR", grant="sources:read",
   fn="FN-API-01 `query-api`", ms="M5 / G5", notes="Model output is advisory evidence; no implementation authority")
op("sources.proposals.request", ACQ, "POST", "/v1/sources/{sourceId}/proposals", "Ask the model gateway for a tool-free proposal from persisted run evidence",
   params=[("sourceId", "path", "string", True, "Opaque source ID")], body="ProposalRequest",
   responses={"202": ("CommandAccepted", "One `scraper.proposal.v1` task; budget-checked")},
   profile="SP-TC", grant="sources:admin", idem=IDEMP, fn="FN-API-02 `source-api` → Q-05", ms="M5 / G5", contracts=["CMD-AI-001"])
op("sources.proposals.decide", ACQ, "POST", "/v1/sources/proposals/{proposalId}/decisions", "Record a reasoned human decision on a proposal",
   params=[("proposalId", "path", "string", True, "Proposal ID")], body="ProposalDecision",
   responses={"200": ("Proposal", "Decision recorded; approval queues one bounded policy-change command, never deployment")},
   profile="SP-TCX", grant="sources:admin", idem=IDEMV, fn="FN-API-02 `source-api`", ms="M5 / G5", contracts=["CMD-ACQ-001"])
op("platform.sources.list", ACQ, "GET", "/v1/platform/sources", "Platform source definitions (PlatformScope)",
   params=[CURSOR, LIMIT], responses={"200": ("PlatformSourcePage", "Definition versions and provenance")},
   profile="SP-PA", grant="platform:sources:read", fn="FN-API-12A `platform-source-api`", ms="M4 / G4")
op("platform.sources.change", ACQ, "PUT", "/v1/platform/sources/{sourceId}", "Create or replace a platform source definition",
   params=[("sourceId", "path", "string", True, "Platform source ID")], body="PlatformSourceDefinition",
   responses={"200": ("PlatformSource", "New definition version with provenance and reason")},
   profile="SP-PA", grant="platform:sources:admin", idem="expectedDefinitionVersion plus reason", fn="FN-API-12A `platform-source-api`",
   ms="M4 / G4", contracts=["CMD-ACQ-003"], origin="BOM", notes="Runs only in the Acquisition PlatformAuthorityBinding cell; no tenant-table access")

# --------------------------------------------------------------------- content
CNT = "Content and editorial (content-api)"
op("articles.list", CNT, "GET", "/v1/articles", "Article projection with trend, state and time filters",
   params=[("state", "query", "string", False, "new, selected, ignored, duplicate"), ("trend", "query", "string", False, "Taxonomy tag"),
           ("from", "query", "date-time", False, "Lower bound on observedAt"), ("to", "query", "date-time", False, "Upper bound"), CURSOR, LIMIT],
   responses={"200": ("ArticlePage", "Eventual projection with freshness and projection version")}, profile="SP-TR", grant="news:read",
   fn="FN-API-01 `query-api`", ms="M5 / G5", origin="BOM")
op("articles.get", CNT, "GET", "/v1/articles/{articleId}", "Article detail plus exact revision",
   params=[("articleId", "path", "string", True, "Opaque article ID")], responses={"200": ("Article", "Projection plus revision and content hash; body via objects read family")},
   profile="SP-TR", grant="news:read", fn="FN-API-01 `query-api`", ms="M5 / G5", origin="BOM")
op("articles.review", CNT, "POST", "/v1/articles/{articleId}/reviews", "Editorial state transition: select, ignore, mark duplicate, reopen",
   params=[("articleId", "path", "string", True, "Opaque article ID")], body="ArticleReview",
   responses={"200": ("ArticleReviewResult", "New article revision"), "409": ("Problem", "Illegal transition or stale expectedRevision")},
   profile="SP-TC", grant="editorial:review", idem="Unique review command ID plus expectedRevision", fn="FN-API-03 `content-api`",
   ms="M5 / G5", contracts=["EVT-CNT-002"], origin="BOM", notes="Replaces the current PATCH status route; transition table is an explicit state machine")
op("articles.enrichments.request", CNT, "POST", "/v1/articles/{articleId}/enrichments", "Re-run deterministic normalization and governed enrichment",
   params=[("articleId", "path", "string", True, "Opaque article ID")], body="EnrichmentRequest",
   responses={"202": ("CommandAccepted", "Queued to the content worker")}, profile="SP-TC", grant="editorial:review", idem=IDEMP,
   fn="FN-API-03 `content-api` → Q-03", ms="M5 / G5", contracts=["CMD-CNT-001", "EVT-CNT-001"])
op("articles.enrichments.backfill", CNT, "POST", "/v1/articles/enrichment-backfills", "Bounded backfill over a time window; usage-reserved",
   body="BackfillRequest", responses={"202": ("CommandAccepted", "Reservation against the tenant's daily budget; refused explicitly when exhausted")},
   profile="SP-TCX", grant="editorial:admin", idem=IDEMP, fn="FN-API-03 `content-api`", ms="M5 / G5", contracts=["CMD-CNT-001", "CMD-TEN-005"])
op("article-variants.list", CNT, "GET", "/v1/article-variants", "Localized variants", params=[("locale", "query", "string", False, "BCP 47"), CURSOR, LIMIT],
   responses={"200": ("VariantPage", "Projection")}, profile="SP-TR", grant="news:read", fn="FN-API-01 `query-api`", ms="M5 / G5")
op("article-variants.get", CNT, "GET", "/v1/article-variants/{variantId}", "Variant plus parent article and source",
   params=[("variantId", "path", "string", True, "Opaque variant ID")], responses={"200": ("Variant", "Projection")},
   profile="SP-TR", grant="news:read", fn="FN-API-01 `query-api`", ms="M5 / G5")
op("clusters.get", "Duplicate resolution (read model)", "GET", "/v1/clusters/{clusterId}", "Cluster membership and primary article",
   params=[("clusterId", "path", "string", True, "Opaque cluster ID")], responses={"200": ("Cluster", "Projection of EVT-DED-001")},
   profile="SP-TR", grant="news:read", fn="FN-API-01 `query-api`", ms="M5 / G5")
op("dedup-runs.latest", "Duplicate resolution (read model)", "GET", "/v1/dedup-runs/latest", "Latest dedup run summary",
   responses={"200": ("DedupRun", "Projection")}, profile="SP-TR", grant="news:read", fn="FN-API-01 `query-api`", ms="M5 / G5")
op("dedup-runs.request", CNT, "POST", "/v1/dedup-runs", "Request a deterministic dedup run over a frozen revision set",
   body="DedupRunRequest", responses={"202": ("CommandAccepted", "Content issues the named dedup command")},
   profile="SP-TC", grant="editorial:admin", idem=IDEMP, fn="FN-API-03 `content-api` → Q-04", ms="M5 / G5", contracts=["CMD-DED-001", "EVT-DED-001"],
   notes="Duplicate resolution has no HTTP surface of its own; Content owns the command")

# Article readings (ADR-0034): a spoken rendering of an approved revision, made
# by a speech model and accepted or rejected by a named person. The harness
# mounts these under /v1/tenants/{tenantId}/articles/... (ADR-0022 decision 3).
READING = ("readingId", "path", "string", True, "Opaque reading ID (ard_)")
ARTICLE = ("articleId", "path", "string", True, "Opaque article ID")
READINGS_NOTE = "Harness route shape is /v1/tenants/{tenantId}/articles/... (ADR-0022 decision 3)"
op("article-readings.create", CNT, "POST", "/v1/articles/{articleId}/readings", "Start an audio reading of the article's approved revision",
   params=[ARTICLE], body="ReadingCreate",
   responses={"201": ("Reading", "SCRIPT; bound to the approved revision, its content hash and locale"), "409": ("Problem", "Article not approved, or the reading limit reached")},
   profile="SP-TC", grant="editorial:review", idem="Server-minted reading ID", fn="FN-API-16 `content-editorial-api`", ms="M5 / G5", notes=READINGS_NOTE)
op("article-readings.list", CNT, "GET", "/v1/articles/{articleId}/readings", "An article's readings, oldest first; at most 20, so no cursor",
   params=[ARTICLE], responses={"200": ("ReadingList", "Each with its stale flag derived at read time")},
   profile="SP-TR", grant="news:read", fn="FN-API-16 `content-editorial-api`", ms="M5 / G5", notes=READINGS_NOTE)
op("article-readings.get", CNT, "GET", "/v1/articles/{articleId}/readings/{readingId}", "One reading: script, settings, the model's rendering and the person's decision",
   params=[ARTICLE, READING], responses={"200": ("Reading", "Hashes and claims, never bytes")},
   profile="SP-TR", grant="news:read", fn="FN-API-16 `content-editorial-api`", ms="M5 / G5", notes=READINGS_NOTE)
op("article-readings.script", CNT, "POST", "/v1/articles/{articleId}/readings/{readingId}/script", "Replace the script and the synthesis settings; never changes the article",
   params=[ARTICLE, READING], body="ReadingScript",
   responses={"200": ("Reading", "SCRIPT; a rejected reading returns to SCRIPT"), "409": ("Problem", "Stale version, or a proposal awaiting a decision")},
   profile="SP-TC", grant="editorial:review", idem=VER, fn="FN-API-16 `content-editorial-api`", ms="M5 / G5", notes=READINGS_NOTE)
op("article-readings.synthesize", CNT, "POST", "/v1/articles/{articleId}/readings/{readingId}/synthesis", "Ask the speech model for a rendering of the current script and settings",
   params=[ARTICLE, READING], body="ReadingVersion",
   responses={"200": ("Reading", "PROPOSED with the model's rendering; the harness answers synchronously"), "503": ("Problem", "speech_unavailable; nothing recorded, the script kept")},
   profile="SP-TC", grant="editorial:review", idem=VER, fn="FN-API-16 `content-editorial-api`", ms="M5 / G5",
   notes="Target shape is 202 CommandAccepted (UX-001); one call, one deadline, no retry, development-only adapter (ADR-0034 decisions 5 and 8)")
op("article-readings.accept", CNT, "POST", "/v1/articles/{articleId}/readings/{readingId}/acceptance", "A named person accepts the rendering they heard, named by its audio hash",
   params=[ARTICLE, READING], body="ReadingAcceptance",
   responses={"200": ("Reading", "ACCEPTED, final"), "409": ("Problem", "Stale version, or the hash is not the current rendering's")},
   profile="SP-TCX", grant="editorial:review", idem=VER, fn="FN-API-16 `content-editorial-api`", ms="M5 / G5",
   notes="A service principal is refused; no body names its actor")
op("article-readings.reject", CNT, "POST", "/v1/articles/{articleId}/readings/{readingId}/rejection", "A named person rejects the rendering, with the reason",
   params=[ARTICLE, READING], body="ReadingRejection",
   responses={"200": ("Reading", "REJECTED; editing the script starts over")},
   profile="SP-TC", grant="editorial:review", idem=VER, fn="FN-API-16 `content-editorial-api`", ms="M5 / G5", notes=READINGS_NOTE)
op("article-readings.audio", CNT, "GET", "/v1/articles/{articleId}/readings/{readingId}/audio", "The rendering's exact bytes, for the tenant's own client",
   params=[ARTICLE, READING], responses={"200": ("AudioBytes", "audio/wav, nosniff, no-store; re-hashed before it is served")},
   profile="SP-TR", grant="news:read", fn="harness only", ms="M5 / G5",
   notes="FN-API-16 serves no bytes; the target reads a rendering through FN-API-14 `object-read-api-<context>` (ADR-0017)")

# -------------------------------------------------------------------- workflow
WFL = "Workflow operations (operations-api)"
op("runs.preflight.get", WFL, "GET", "/v1/runs/preflight", "Required and warning cross-checks before starting a run",
   responses={"200": ("Preflight", "Sources, active runs, schedules, outbox age, model availability; no secrets")},
   profile="SP-TR", grant="pipeline:read", fn="FN-API-08 `operations-api`", ms="M4 / G4")
op("runs.start", WFL, "POST", "/v1/runs", "Accept a pipeline run; never executes inline", body="RunStart",
   responses={"202": ("CommandAccepted", "Returned only after the authoritative PipelineRun record exists; statusUrl to runs.get"),
              "429": ("Problem", "Tenant reservation exhausted; stable throttled result with retry guidance")},
   profile="SP-TC", grant="pipeline:run", idem=IDEMP, fn="FN-API-08 `operations-api` → Q-01", ms="M4 / G4",
   contracts=["CMD-WFL-001", "CMD-TEN-005", "EVT-WFL-001"], origin="BOM")
op("runs.list", WFL, "GET", "/v1/runs", "Run history", params=[("state", "query", "string", False, "Filter"), CURSOR, LIMIT],
   responses={"200": ("RunPage", "Projection")}, profile="SP-TR", grant="pipeline:read", fn="FN-API-01 `query-api`", ms="M4 / G4")
op("runs.get", WFL, "GET", "/v1/runs/{runId}", "Authoritative run state, stages, counters and output references",
   params=[("runId", "path", "string", True, "Run ID")], responses={"200": ("Run", "Authoritative Workflow table read")},
   profile="SP-TR", grant="pipeline:read", fn="FN-API-08 `operations-api`", ms="M2 / G2 (status); M4 first real runs", origin="BOM")
op("runs.trace.get", WFL, "GET", "/v1/runs/{runId}/trace", "Redacted stage, source, advisory and correlation evidence",
   params=[("runId", "path", "string", True, "Run ID")], responses={"200": ("RunTrace", "No prompts, bodies, tokens or stack traces")},
   profile="SP-TR", grant="pipeline:read", fn="FN-API-01 `query-api`", ms="M4 / G4")
op("runs.retry-stage", WFL, "POST", "/v1/runs/{runId}/stage-retries", "Retry one failed stage",
   params=[("runId", "path", "string", True, "Run ID")], body="StageRetry",
   responses={"202": ("CommandAccepted", "Retry accepted or rejected with reason")}, profile="SP-TCX", grant="pipeline:recover",
   idem="Idempotency-Key plus stage identity, reason and expectedRunVersion", fn="FN-API-08 `operations-api`", ms="M4 / G4",
   contracts=["CMD-WFL-002"], origin="BOM")
op("events.replay", WFL, "POST", "/v1/event-replays", "Audited replay of one dead-lettered or missing event",
   body="EventReplay", responses={"202": ("CommandAccepted", "Replay controller executes; payload is never edited in place")},
   profile="SP-TCX", grant="events:replay", idem="Unique replay ID plus original event reference and reason",
   fn="FN-API-08 `operations-api` → Q-13 `replay-controller`", ms="M2 / G2", contracts=["CMD-EVT-001"], origin="BOM")
op("run-schedules.list", WFL, "GET", "/v1/run-schedules", "Tenant run schedules (EventBridge Scheduler backed)",
   responses={"200": ("ScheduleList", "Expression, enabled flag, next run, last outcome")}, profile="SP-TR", grant="pipeline:read",
   fn="FN-API-08 `operations-api`", ms="M4 / G4", notes="Scope decision (tenant vs platform schedule) is a WP-0.1 disposition item")
op("run-schedules.change", WFL, "PUT", "/v1/run-schedules/{scheduleId}", "Change expression or enabled flag within entitlement",
   params=[("scheduleId", "path", "string", True, "Schedule ID")], body="ScheduleChange",
   responses={"200": ("Schedule", "Applied through the Scheduler adapter; audited")}, profile="SP-TC", grant="pipeline:admin",
   idem=VER, fn="FN-API-08 `operations-api`", ms="M4 / G4")
op("run-schedules.trigger", WFL, "POST", "/v1/run-schedules/{scheduleId}/runs", "Manual dispatch of a scheduled run",
   params=[("scheduleId", "path", "string", True, "Schedule ID")], body="RunStart",
   responses={"202": ("CommandAccepted", "Same admission as runs.start")}, profile="SP-TC", grant="pipeline:run", idem=IDEMP,
   fn="FN-API-08 `operations-api`", ms="M4 / G4", contracts=["CMD-WFL-001"])

# ------------------------------------------------------------------ publishing
PUB = "Publishing (publishing-api)"
op("publications.prepare", PUB, "POST", "/v1/publications", "Freeze text, locale, source link, DLP and length results and content hash as pending_approval",
   body="PublicationPrepare", responses={"202": ("CommandAccepted", "publicationId and statusUrl; never calls the provider")},
   profile="SP-TC", grant="publication:prepare", idem="Idempotency-Key plus content revision/hash", fn="FN-API-04 `publishing-api`",
   ms="M6 / G6", contracts=["CMD-PUB-001"], origin="BOM")
op("publications.approve", PUB, "POST", "/v1/publications/{publicationId}/approvals", "Human approval bound to the exact content hash; delivery follows through the FIFO lane",
   params=[("publicationId", "path", "string", True, "Publication ID")], body="PublicationApproval",
   responses={"202": ("CommandAccepted", "Approval fact recorded; FN-EVT-12 routes CMD-PUB-003 to Q-10"), "409": ("Problem", "Hash, version or expiry mismatch")},
   profile="SP-TCX", grant="publication:approve", idem="Approval bound to contentHash, expectedVersion, actor and expiry; no model call after approval",
   fn="FN-API-04 `publishing-api`", ms="M6 / G6", contracts=["CMD-PUB-002", "EVT-PUB-001", "CMD-PUB-003"], origin="BOM")
op("publications.cancel", PUB, "POST", "/v1/publications/{publicationId}/cancellations", "Cancel before delivery reservation",
   params=[("publicationId", "path", "string", True, "Publication ID")], body="Cancellation",
   responses={"200": ("Publication", "Cancelled"), "409": ("Problem", "Delivery already reserved; use reconciliation")},
   profile="SP-TCX", grant="publication:approve", idem=IDEMV, fn="FN-API-04 `publishing-api`", ms="M6 / G6")
op("publications.list", PUB, "GET", "/v1/publications", "Publication ledger (prepared, approved, posting, posted, failed, uncertain)",
   params=[("targetType", "query", "string", False, "article or newsletter_item"), ("targetId", "query", "string", False, "Opaque target ID"),
           ("state", "query", "string", False, "Filter"), CURSOR, LIMIT],
   responses={"200": ("PublicationPage", "Projection; approvalHistory never contains tokens")}, profile="SP-TR", grant="publication:read",
   fn="FN-API-01 `query-api`", ms="M6 / G6")
op("publications.get", PUB, "GET", "/v1/publications/{publicationId}", "Projection with link to authoritative status",
   params=[("publicationId", "path", "string", True, "Publication ID")], responses={"200": ("Publication", "Projection")},
   profile="SP-TR", grant="publication:read", fn="FN-API-01 `query-api`", ms="M6 / G6", origin="BOM")
op("publications.deliveries.get", PUB, "GET", "/v1/publications/{publicationId}/deliveries/{deliveryId}", "Delivery attempt ledger entry",
   params=[("publicationId", "path", "string", True, "Publication ID"), ("deliveryId", "path", "string", True, "Delivery attempt ID")],
   responses={"200": ("Delivery", "posted, failed or uncertain with provider evidence reference")}, profile="SP-TR", grant="publication:read",
   fn="FN-API-01 `query-api`", ms="M6 / G6")
op("publications.deliveries.reconcile", PUB, "POST", "/v1/publications/{publicationId}/deliveries/{deliveryId}/reconciliations",
   "Resolve an uncertain delivery against provider evidence; never a blind retry",
   params=[("publicationId", "path", "string", True, "Publication ID"), ("deliveryId", "path", "string", True, "Delivery attempt ID")],
   body="Reconciliation", responses={"202": ("CommandAccepted", "Separate reconciliation permission; provider evidence recorded")},
   profile="SP-TCX", grant="publication:reconcile", idem=IDEMP, fn="FN-API-04 `publishing-api`", ms="M6 / G6", contracts=["EVT-PUB-002"])
op("publishing.connections.x.connect", PUB, "POST", "/v1/publishing/connections/x/authorization-requests", "Create one encrypted, TTL-bound PKCE attempt and return the X authorization URL",
   body="ConnectRequest", responses={"202": ("AuthorizationRequest", "authorizationUrl, attemptId, expiresAt; no client secret in the browser")},
   profile="SP-TCX", grant="publication:connection:admin", idem=IDEMP, fn="FN-API-04 `publishing-api`", ms="M6 / G6",
   notes="Static client credentials stay in Secrets Manager; dynamic tokens become KMS-encrypted Publishing aggregate state")
op("publishing.connections.x.callback", PUB, "GET", "/v1/publishing/connections/x/callback", "Provider redirect; state and PKCE bound, single use, short TTL",
   params=[("code", "query", "string", True, "Provider code; never logged or persisted"), ("state", "query", "string", True, "One-time state; never logged")],
   responses={"303": (None, "Redirect to the dashboard status page carrying only attemptId"), "400": ("Problem", "State, PKCE or issuer mismatch")},
   profile="SP-CALLBACK", grant="none (state-bound)", idem="Single-use state", fn="FN-API-04 `publishing-api`", ms="M6 / G6",
   contracts=["CMD-TEN-021"], notes="Stores the KMS-encrypted pending intent plus the exact DATA-21 safety-intent outbox item; FN-WRK-28 continues after the Q-31 receipt")
op("publishing.connections.x.get", PUB, "GET", "/v1/publishing/connections/x", "Sanitized account, scope and expiry metadata; never tokens",
   responses={"200": ("XConnectionStatus", "Cache-Control: no-store")}, profile="SP-TR", grant="publication:read", fn="FN-API-01 `query-api`", ms="M6 / G6")
op("publishing.connections.x.refresh", PUB, "POST", "/v1/publishing/connections/x/refreshes", "Force a token refresh through the receipt-gated lane",
   responses={"202": ("CommandAccepted", "Pending intent plus DATA-21 committed; no provider call before receipt")},
   profile="SP-TCX", grant="publication:connection:admin", idem=IDEMP, fn="FN-API-04 `publishing-api`", ms="M6 / G6", contracts=["CMD-TEN-021"])
op("publishing.connections.x.revoke", PUB, "DELETE", "/v1/publishing/connections/x", "Delete the token envelope and deactivate the connection",
   responses={"202": ("CommandAccepted", "Atomic envelope deletion and metadata deactivation")}, profile="SP-TCX", grant="publication:connection:admin",
   idem="Idempotent by connection version", fn="FN-API-04 `publishing-api`", ms="M6 / G6")
op("daily-publications.latest", PUB, "GET", "/v1/daily-publications/latest", "Latest daily publication (current /posts/latest)",
   responses={"200": ("DailyPublication", "Projection")}, profile="SP-TR", grant="publication:read", fn="FN-API-01 `query-api`", ms="M6 / G6")
op("daily-publications.get", PUB, "GET", "/v1/daily-publications/{date}", "Daily publication by date",
   params=[("date", "path", "date", True, "ISO date in the tenant's publication zone")], responses={"200": ("DailyPublication", "Projection")},
   profile="SP-TR", grant="publication:read", fn="FN-API-01 `query-api`", ms="M6 / G6")
op("stats.get", "Read model", "GET", "/v1/stats", "Top-level tenant counters (articles, runs, publications)",
   responses={"200": ("Stats", "Projection with freshness")}, profile="SP-TR", grant="news:read", fn="FN-API-01 `query-api`", ms="M5 / G5")

# ------------------------------------------------------------------ newsletter
NWS = "Newsletter (newsletter-api)"
op("newsletters.build", NWS, "POST", "/v1/newsletters", "Build a newsletter document from a run or selection", body="NewsletterBuild",
   responses={"202": ("CommandAccepted", "Version created by the newsletter worker")}, profile="SP-TC", grant="newsletter:edit", idem=IDEMP,
   fn="FN-API-05 `newsletter-api` → Q-07", ms="M6 / G6", contracts=["CMD-NWS-001", "EVT-NWS-001"])
op("newsletters.list", NWS, "GET", "/v1/newsletters", "Newsletter documents", params=[("state", "query", "string", False, "Filter"), CURSOR, LIMIT],
   responses={"200": ("NewsletterPage", "Projection")}, profile="SP-TR", grant="newsletter:read", fn="FN-API-01 `query-api`", ms="M6 / G6")
op("newsletters.latest", NWS, "GET", "/v1/newsletters/latest", "Latest document", responses={"200": ("Newsletter", "Projection")},
   profile="SP-TR", grant="newsletter:read", fn="FN-API-01 `query-api`", ms="M6 / G6")
op("newsletters.get", NWS, "GET", "/v1/newsletters/{newsletterId}", "Document detail", params=[("newsletterId", "path", "string", True, "Newsletter ID")],
   responses={"200": ("Newsletter", "Projection with current version")}, profile="SP-TR", grant="newsletter:read", fn="FN-API-01 `query-api`", ms="M6 / G6")
op("newsletters.versions.list", NWS, "GET", "/v1/newsletters/{newsletterId}/versions", "Immutable version history",
   params=[("newsletterId", "path", "string", True, "Newsletter ID"), CURSOR, LIMIT], responses={"200": ("VersionPage", "Projection")},
   profile="SP-TR", grant="newsletter:read", fn="FN-API-01 `query-api`", ms="M6 / G6")
op("newsletters.create-version", NWS, "POST", "/v1/newsletters/{newsletterId}/versions", "Save manual edits as a new immutable version",
   params=[("newsletterId", "path", "string", True, "Newsletter ID")], body="NewsletterVersionCreate",
   responses={"201": ("NewsletterVersion", "New version"), "409": ("Problem", "baseVersion is not the current version")},
   profile="SP-TC", grant="newsletter:edit", idem="Idempotency-Key plus baseVersion", fn="FN-API-05 `newsletter-api`", ms="M6 / G6",
   contracts=["EVT-NWS-001"], origin="BOM")
op("newsletters.refine", NWS, "POST", "/v1/newsletters/{newsletterId}/refinements", "Governed model refinement for a target language (advisory; creates a draft version)",
   params=[("newsletterId", "path", "string", True, "Newsletter ID")], body="RefinementRequest",
   responses={"202": ("CommandAccepted", "`newsletter.refine.v1`; max two calls; deterministic fallback keeps the original")},
   profile="SP-TC", grant="newsletter:edit", idem=IDEMP, fn="FN-API-05 `newsletter-api` → Q-05", ms="M6 / G6", contracts=["CMD-AI-001"])
op("newsletters.items.approval", NWS, "POST", "/v1/newsletters/{newsletterId}/items/{articleId}/approvals", "Approve or revoke one item at an exact article revision",
   params=[("newsletterId", "path", "string", True, "Newsletter ID"), ("articleId", "path", "string", True, "Article ID")], body="ItemApproval",
   responses={"200": ("NewsletterVersion", "Approval recorded in a new version")}, profile="SP-TCX", grant="newsletter:approve", idem=IDEMV,
   fn="FN-API-05 `newsletter-api`", ms="M6 / G6")
op("newsletters.approve", NWS, "POST", "/v1/newsletters/{newsletterId}/approvals", "Approve a version (including locale conversion and variant authorization)",
   params=[("newsletterId", "path", "string", True, "Newsletter ID")], body="NewsletterApproval",
   responses={"200": ("NewsletterVersion", "Approved version"), "409": ("Problem", "Version or item revisions stale")},
   profile="SP-TCX", grant="newsletter:approve", idem="Exact version and item revisions", fn="FN-API-05 `newsletter-api`", ms="M6 / G6",
   origin="BOM", notes="Authorization to publish to X remains a separate Publishing approval")
op("newsletters.rollback", NWS, "POST", "/v1/newsletters/{newsletterId}/rollbacks", "Restore an earlier version as a new version",
   params=[("newsletterId", "path", "string", True, "Newsletter ID")], body="Rollback",
   responses={"201": ("NewsletterVersion", "History is never rewritten")}, profile="SP-TC", grant="newsletter:edit", idem=IDEMV,
   fn="FN-API-05 `newsletter-api`", ms="M6 / G6")
op("newsletters.manual-posted", NWS, "POST", "/v1/newsletters/{newsletterId}/manual-postings", "Record an out-of-band manual posting",
   params=[("newsletterId", "path", "string", True, "Newsletter ID")], body="ManualPosting",
   responses={"200": ("Newsletter", "Recorded with actor and reason")}, profile="SP-TCX", grant="newsletter:approve", idem=IDEMV,
   fn="FN-API-05 `newsletter-api`", ms="M6 / G6")
op("newsletters.delete", NWS, "POST", "/v1/newsletters/{newsletterId}/deletions", "Soft delete with retention window",
   params=[("newsletterId", "path", "string", True, "Newsletter ID")], body="Deletion",
   responses={"200": ("Newsletter", "Marked deleted")}, profile="SP-TCX", grant="newsletter:edit", idem=IDEMV,
   fn="FN-API-05 `newsletter-api`", ms="M6 / G6")

# ------------------------------------------------------------------------- cpo
CPO = "CPO intelligence (query-api, cpo-api, platform-cpo-api)"
op("cpo.stations.list", CPO, "GET", "/v1/cpo/stations", "Station projection; bounded geo and filter page",
   params=[("near", "query", "string", False, "lat,lng"), ("radiusKm", "query", "number", False, "≤ policy maximum"), ("bbox", "query", "string", False, "minLng,minLat,maxLng,maxLat"),
           ("operator", "query", "string", False, "Operator ID"), ("connector", "query", "string", False, "Connector type"), ("minPowerKw", "query", "number", False, "Filter"),
           ("profile", "query", "string", False, "full or mobile (bandwidth-optimized DTO)"), CURSOR, LIMIT],
   responses={"200": ("StationPage", "Eventual projection of EVT-CPO-005; freshness metadata; user location never persisted")},
   profile="SP-TR", grant="cpo:read", fn="FN-API-01 `query-api`", ms="M3 / G3", origin="BOM")
op("cpo.stations.get", CPO, "GET", "/v1/cpo/stations/{stationId}", "Station, sockets, availability and tariff detail at an exact projection revision",
   params=[("stationId", "path", "string", True, "Station ID")], responses={"200": ("Station", "Projection revision and freshness")},
   profile="SP-TR", grant="cpo:read", fn="FN-API-01 `query-api`", ms="M3 / G3", origin="BOM")
op("cpo.price-bounds.get", CPO, "GET", "/v1/cpo/stations/price-bounds", "Cached minimum and maximum tariff bounds",
   responses={"200": ("PriceBounds", "Integer minor units plus currency")}, profile="SP-TR", grant="cpo:read", fn="FN-API-01 `query-api`", ms="M3 / G3")
op("cpo.operators.list", CPO, "GET", "/v1/cpo/operators", "Operators/brands", params=[CURSOR, LIMIT], responses={"200": ("OperatorPage", "Projection")},
   profile="SP-TR", grant="cpo:read", fn="FN-API-01 `query-api`", ms="M3 / G3")
op("cpo.operators.get", CPO, "GET", "/v1/cpo/operators/{operatorId}", "Operator profile and latest reviewed snapshot",
   params=[("operatorId", "path", "string", True, "Operator ID")], responses={"200": ("Operator", "Projection")}, profile="SP-TR", grant="cpo:read",
   fn="FN-API-01 `query-api`", ms="M7 / G7")
op("cpo.operators.tariffs.list", CPO, "GET", "/v1/cpo/operators/{operatorId}/tariffs", "Tariff snapshot history",
   params=[("operatorId", "path", "string", True, "Operator ID"), ("from", "query", "date-time", False, "Lower bound"), CURSOR, LIMIT],
   responses={"200": ("TariffPage", "Immutable snapshots with source hash and observed time")}, profile="SP-TR", grant="cpo:read",
   fn="FN-API-01 `query-api`", ms="M7 / G7")
op("cpo.comparisons.latest", CPO, "GET", "/v1/cpo/operators/{operatorId}/comparisons/latest", "Latest reviewed comparison for the tenant's watch",
   params=[("operatorId", "path", "string", True, "Operator ID")], responses={"200": ("Comparison", "Tenant-scoped result of EVT-CPO-002")},
   profile="SP-TR", grant="cpo:read", fn="FN-API-01 `query-api`", ms="M7 / G7")
op("cpo.reference.cities.list", CPO, "GET", "/v1/cpo/reference/cities", "City reference data (PlatformScope reference)",
   responses={"200": ("ReferenceList", "Immutable, version-bound")}, profile="SP-TR", grant="cpo:read", fn="FN-API-01 `query-api`", ms="M3 / G3")
op("cpo.reference.districts.list", CPO, "GET", "/v1/cpo/reference/cities/{cityId}/districts", "Districts for one validated city",
   params=[("cityId", "path", "string", True, "City ID")], responses={"200": ("ReferenceList", "Immutable, version-bound")},
   profile="SP-TR", grant="cpo:read", fn="FN-API-01 `query-api`", ms="M3 / G3")
op("cpo.watches.list", CPO, "GET", "/v1/cpo/watches", "Tenant watches", params=[CURSOR, LIMIT], responses={"200": ("WatchPage", "Projection")},
   profile="SP-TR", grant="cpo:read", fn="FN-API-01 `query-api`", ms="M7 / G7")
op("cpo.watches.change", CPO, "PUT", "/v1/cpo/watches/{watchId}", "Create or replace a watch with filters and notification policy",
   params=[("watchId", "path", "string", True, "Client-generated watch ID (ULID) inside the tenant scope")], body="WatchChange",
   responses={"200": ("Watch", "Watch and fan-out subscription index changed atomically"), "201": ("Watch", "Created")},
   profile="SP-TC", grant="cpo:watches:write", idem=IDEMV, fn="FN-API-06 `cpo-api`", ms="M7 / G7", contracts=["CMD-CPO-003", "EVT-CPO-003"], origin="BOM")
op("cpo.watches.remove", CPO, "DELETE", "/v1/cpo/watches/{watchId}", "Remove a watch and its subscription index entry",
   params=[("watchId", "path", "string", True, "Watch ID"), ("expectedVersion", "query", "integer", True, "Optimistic version")],
   responses={"204": (None, "Removed"), "409": ("Problem", "Stale version")}, profile="SP-TC", grant="cpo:watches:write", idem="expectedVersion",
   fn="FN-API-06 `cpo-api`", ms="M7 / G7", contracts=["CMD-CPO-004", "EVT-CPO-004"], origin="BOM")
op("cpo.alerts.list", CPO, "GET", "/v1/cpo/alerts", "In-app price-change alerts derived from reviewed comparisons",
   params=[("acknowledged", "query", "boolean", False, "Filter"), CURSOR, LIMIT], responses={"200": ("AlertPage", "Projection")},
   profile="SP-TR", grant="cpo:read", fn="FN-API-01 `query-api`", ms="M7 / G7")
op("cpo.alerts.acknowledge", CPO, "POST", "/v1/cpo/alerts/{alertId}/acknowledgements", "Acknowledge an alert",
   params=[("alertId", "path", "string", True, "Alert ID")], responses={"200": ("Alert", "Acknowledged with actor")},
   profile="SP-TC", grant="cpo:watches:write", idem="Natural: acknowledgement is idempotent", fn="FN-API-06 `cpo-api`", ms="M7 / G7")
op("cpo.sync", CPO, "POST", "/v1/platform/cpo/syncs", "Request a PlatformScope EPDK/CPO sync",
   body="CpoSyncRequest", responses={"202": ("CommandAccepted", "Snapshot accepted, blocked (403 upstream) or failed on the status resource")},
   profile="SP-PA", grant="platform:cpo:admin", idem=IDEMP, fn="FN-API-12B `platform-cpo-api` → Q-08", ms="M7 / G7",
   contracts=["CMD-CPO-001", "EVT-CPO-001", "EVT-CPO-005"], origin="BOM", notes="M3 sync runs on the platform schedule only; the API arrives with the platform-CPO cell in M7")
op("platform.cpo.source-configs.list", CPO, "GET", "/v1/platform/cpo/source-configs", "Platform CPO source configurations",
   params=[CURSOR, LIMIT], responses={"200": ("SourceConfigPage", "Definition versions")}, profile="SP-PA", grant="platform:cpo:read",
   fn="FN-API-12B `platform-cpo-api`", ms="M7 / G7")
op("platform.cpo.source-configs.change", CPO, "PUT", "/v1/platform/cpo/source-configs/{cpoKey}", "Create, replace, enable or disable a CPO source configuration",
   params=[("cpoKey", "path", "string", True, "CPO key")], body="SourceConfig", responses={"200": ("SourceConfig", "New version with reason")},
   profile="SP-PA", grant="platform:cpo:admin", idem="expectedVersion plus reason", fn="FN-API-12B `platform-cpo-api`", ms="M7 / G7")
op("platform.cpo.reviews.request", CPO, "POST", "/v1/platform/cpo/reviews", "Trigger a review for one or many CPOs",
   body="ReviewRequest", responses={"202": ("CommandAccepted", "Comparison commands fan out to watching tenants through the planner")},
   profile="SP-PA", grant="platform:cpo:admin", idem=IDEMP, fn="FN-API-12B `platform-cpo-api`", ms="M7 / G7", contracts=["CMD-CPO-002"])

# --------------------------------------------------------------------- catalog
CAT = "Product catalog (catalog-api)"
op("catalog.import", CAT, "POST", "/v1/catalog/imports", "Import a validated vendor catalog object", body="CatalogImportRequest",
   responses={"202": ("CommandAccepted", "Chunk validation then atomic active-version pointer switch")}, profile="SP-TC", grant="catalog:admin",
   idem="Idempotency-Key plus immutable object hash", fn="FN-API-07 `catalog-api` → Q-09", ms="M7 / G7", contracts=["CMD-CAT-001", "EVT-CAT-001"], origin="BOM",
   notes="The object reference comes from uploads.complete.catalog; a client never names an S3 key")
op("catalog.imports.get", CAT, "GET", "/v1/catalog/imports/{importId}", "Import status and chunk results",
   params=[("importId", "path", "string", True, "Import ID")], responses={"200": ("CatalogImport", "Authoritative import state")},
   profile="SP-TR", grant="catalog:read", fn="FN-API-07 `catalog-api`", ms="M7 / G7")
op("catalog.products.get", CAT, "GET", "/v1/catalog/products/{productId}", "Product at the active version",
   params=[("productId", "path", "string", True, "Product ID")], responses={"200": ("Product", "Projection with version and provenance")},
   profile="SP-TR", grant="catalog:read", fn="FN-API-01 `query-api`", ms="M7 / G7")
op("catalog.reclassify", CAT, "POST", "/v1/catalog/reclassifications", "Bounded, version-checked category reclassification",
   body="Reclassification", responses={"202": ("CommandAccepted", "Migration run with rollback evidence")}, profile="SP-TCX", grant="catalog:admin",
   idem=IDEMV, fn="FN-API-07 `catalog-api`", ms="M7 / G7")
op("catalog.migrations.rollback", CAT, "POST", "/v1/catalog/migrations/{runId}/rollbacks", "Version-safe rollback of a migration run",
   params=[("runId", "path", "string", True, "Migration run ID")], body="RollbackRequest",
   responses={"202": ("CommandAccepted", "Rollback to the immutable target")}, profile="SP-TCX", grant="catalog:admin", idem=IDEMV,
   fn="FN-API-07 `catalog-api`", ms="M7 / G7")

# ------------------------------------------------------------- object transfer
OBJ = "Object upload and read (object-upload-api-<context>, object-read-api-<context>)"
# The media context reuses this family behind its own routes (section 4.16);
# listing it here twice would duplicate /v1/media/uploads.
for ctx in ("content", "catalog"):
    ms = {"content": "M5 / G5", "catalog": "M7 / G7"}[ctx]
    op(f"uploads.create.{ctx}", OBJ, "POST", f"/v1/{ctx}/uploads", f"Reserve an upload for the {ctx} context; server generates key and multipart ID",
       body="UploadReservationRequest", responses={"201": ("UploadReservation", "uploadId, partSize, maxParts, expiresAt; no S3 capability returned"),
                                                   "429": ("Problem", "Byte or session reservation refused")},
       profile="SP-OU", grant=f"{ctx}:write", idem="Idempotency-Key plus request hash (purpose, media type, declared size, declared SHA-256)",
       fn=f"FN-API-13 `object-upload-api-{ctx}`", ms=ms, contracts=["CMD-TEN-005"], origin="BOM")
    op(f"uploads.authorize-part.{ctx}", OBJ, "POST", f"/v1/{ctx}/uploads/{{uploadId}}/part-authorizations", "Lease one part and return one very short-lived UploadPart URL",
       params=[("uploadId", "path", "string", True, "Upload reservation ID")], body="PartAuthorizationRequest",
       responses={"200": ("PartAuthorization", "URL bound to one key, upload, part, content length and checksum; expiry ≤ 5 minutes (hypothesis)")},
       profile="SP-OU", grant=f"{ctx}:write", idem="Natural: same part number returns the current lease", fn=f"FN-API-13 `object-upload-api-{ctx}`", ms=ms, origin="BOM")
    op(f"uploads.complete.{ctx}", OBJ, "POST", f"/v1/{ctx}/uploads/{{uploadId}}/completion", "Complete the multipart candidate into quarantine as pending_validation",
       params=[("uploadId", "path", "string", True, "Upload reservation ID")], body="UploadCompletion",
       responses={"202": ("UploadStatus", "completing then pending_validation; CMD-OBJ-001 scan requested")},
       profile="SP-OU", grant=f"{ctx}:write", idem="Repeated completion returns the existing outcome", fn=f"FN-API-13 `object-upload-api-{ctx}`", ms=ms,
       contracts=["CMD-OBJ-001", "RES-OBJ-001", "RES-OBJ-002"], origin="BOM")
    op(f"uploads.get.{ctx}", OBJ, "GET", f"/v1/{ctx}/uploads/{{uploadId}}", "Bounded upload status",
       params=[("uploadId", "path", "string", True, "Upload reservation ID")],
       responses={"200": ("UploadStatus", "pending, validating, validated, rejected, expired; only validated exposes the opaque objectRef")},
       profile="SP-OU", grant=f"{ctx}:write", fn=f"FN-API-13 `object-upload-api-{ctx}`", ms=ms, origin="BOM")
    op(f"uploads.abort.{ctx}", OBJ, "DELETE", f"/v1/{ctx}/uploads/{{uploadId}}", "Fence the reservation and abort the multipart candidate",
       params=[("uploadId", "path", "string", True, "Upload reservation ID")], responses={"204": (None, "Aborted or already terminal")},
       profile="SP-OU", grant=f"{ctx}:write", idem="Natural", fn=f"FN-API-13 `object-upload-api-{ctx}`", ms=ms, origin="BOM")
    op(f"objects.read-range.{ctx}", OBJ, "GET", f"/v1/{ctx}/objects/{{objectRef}}", "One server-capped Range of a validated object",
       params=[("objectRef", "path", "string", True, "Opaque validated exact key/version reference"), ("Range", "header", "string", False, "bytes=start-end; capped server-side (initial hypothesis 4 MiB)")],
       responses={"206": (None, "Partial content with validated media type, safe disposition and nosniff"), "200": (None, "Whole object when below the cap")},
       profile="SP-OR", grant=f"{ctx}:read", fn=f"FN-API-14 `object-read-api-{ctx}`", ms=ms, origin="BOM")

# ----------------------------------------------------------------------- media
MED = "Media and Documents (media-api)"
op("media.connections.create", MED, "POST", "/v1/media/storage-connections", "Register a tenant storage connection (cross-account role, static key, S3-compatible, platform-managed)",
   body="StorageConnectionCreate", responses={"202": ("StorageConnectionAccepted", "connectionId, validation command ID, generated trust/CORS/lifecycle templates")},
   profile="SP-TCX", grant="media:admin:connection", idem=IDEMP, fn="FN-API-15 `media-api`", ms="M7A / G7A", contracts=["CMD-MED-*"], origin="MEDIA",
   notes="Secret values are written once to Secrets Manager under the SEC-36 key and never returned")
op("media.connections.list", MED, "GET", "/v1/media/storage-connections", "Connections with capability profile and health; secrets masked",
   params=[CURSOR, LIMIT], responses={"200": ("StorageConnectionPage", "Cache-Control: no-store")}, profile="SP-TR", grant="media:read",
   fn="FN-API-01 `query-api`", ms="M7A / G7A", origin="MEDIA")
op("media.connections.get", MED, "GET", "/v1/media/storage-connections/{connectionId}", "One connection",
   params=[("connectionId", "path", "string", True, "Connection ID")], responses={"200": ("StorageConnection", "Masked; last four characters of an access key ID at most")},
   profile="SP-TR", grant="media:read", fn="FN-API-01 `query-api`", ms="M7A / G7A", origin="MEDIA")
op("media.connections.validate", MED, "POST", "/v1/media/storage-connections/{connectionId}/validations", "Re-probe capabilities and health",
   params=[("connectionId", "path", "string", True, "Connection ID")], responses={"202": ("CommandAccepted", "Probe by the media storage worker")},
   profile="SP-TC", grant="media:admin:connection", idem=IDEMP, fn="FN-API-15 `media-api`", ms="M7A / G7A", origin="MEDIA")
op("media.connections.rotate", MED, "POST", "/v1/media/storage-connections/{connectionId}/rotations", "Begin two-key rotation (models B and C)",
   params=[("connectionId", "path", "string", True, "Connection ID")], body="RotationRequest",
   responses={"202": ("CommandAccepted", "Add new, verify, retire old; overdue rotation alarms")}, profile="SP-TCX", grant="media:admin:connection",
   idem=IDEMV, fn="FN-API-15 `media-api`", ms="M7A / G7A", origin="MEDIA")
for _t, _s in (("suspensions", "Suspend: no new session or effect; evidence preserved"),
               ("resumptions", "Resume after a successful re-probe"),
               ("revocations", "Revoke; receipt-gated where ADR-0016 selects the DATA-21 pattern")):
    op(f"media.connections.{_t[:-1]}", MED, "POST", f"/v1/media/storage-connections/{{connectionId}}/{_t}", _s,
       params=[("connectionId", "path", "string", True, "Connection ID")], body="ConnectionTransition",
       responses={"202": ("CommandAccepted", "State transition committed with audit")},
       profile="SP-TCX", grant="media:admin:connection", idem=IDEMV, fn="FN-API-15 `media-api`", ms="M7A / G7A", origin="MEDIA")
op("media.uploads.create", MED, "POST", "/v1/media/uploads", "Create a tenant-owned upload session, or a platform-managed reservation delegated to object-upload-api-media",
   body="MediaUploadCreate", responses={"201": ("MediaUploadSession", "Session ID and first capability batch; usage reserved first")},
   profile="SP-OU", grant="media:upload", idem="Idempotency-Key plus request hash", fn="FN-API-15 `media-api`; platform-managed reservations delegate to FN-API-13 `object-upload-api-media` behind this route",
   ms="M7A / G7A", contracts=["CMD-TEN-005"], origin="MEDIA", notes="Same path fronts both storage families; ADR-0017 fixes the split")
op("media.uploads.capabilities", MED, "POST", "/v1/media/uploads/{sessionId}/part-urls", "Next batch of short-lived part capabilities (revision 2 spelling)",
   params=[("sessionId", "path", "string", True, "Session ID")], body="CapabilityBatchRequest",
   responses={"200": ("CapabilityBatch", "Presigned part URLs against the tenant's storage; TTL ≤ 15 minutes")}, profile="SP-OU", grant="media:upload",
   idem="Natural", fn="FN-API-15 `media-api`", ms="M7A / G7A", origin="MEDIA", notes="Harmonize with part-authorizations of the generic family in WP-7A.0")
op("media.uploads.complete", MED, "POST", "/v1/media/uploads/{sessionId}/complete", "Finalize a session",
   params=[("sessionId", "path", "string", True, "Session ID")], body="UploadCompletion", responses={"202": ("CommandAccepted", "Verify, then validation chain")},
   profile="SP-OU", grant="media:upload", idem="Repeated completion returns the existing outcome", fn="FN-API-15 `media-api`", ms="M7A / G7A", origin="MEDIA")
op("media.uploads.abort", MED, "POST", "/v1/media/uploads/{sessionId}/abort", "Abort a session",
   params=[("sessionId", "path", "string", True, "Session ID")], responses={"202": ("CommandAccepted", "Best-effort AbortMultipartUpload; lifecycle rule is the durable cleanup")},
   profile="SP-OU", grant="media:upload", idem="Natural", fn="FN-API-15 `media-api`", ms="M7A / G7A", origin="MEDIA")
op("media.uploads.get", MED, "GET", "/v1/media/uploads/{sessionId}", "Session status", params=[("sessionId", "path", "string", True, "Session ID")],
   responses={"200": ("MediaUploadSession", "State and part receipts")}, profile="SP-OU", grant="media:upload", fn="FN-API-15 `media-api`", ms="M7A / G7A", origin="MEDIA")
op("media.assets.list", MED, "GET", "/v1/media/assets", "Tenant library", params=[("state", "query", "string", False, "Filter"), ("mimeClass", "query", "string", False, "Filter"), CURSOR, LIMIT],
   responses={"200": ("AssetPage", "Projection with freshness")}, profile="SP-TR", grant="media:read", fn="FN-API-01 `query-api`", ms="M7A / G7A", origin="MEDIA")
op("media.assets.get", MED, "GET", "/v1/media/assets/{assetId}", "Asset detail", params=[("assetId", "path", "string", True, "Asset ID")],
   responses={"200": ("Asset", "Versions, renditions, scan state, audit trail")}, profile="SP-TR", grant="media:read", fn="FN-API-01 `query-api`", ms="M7A / G7A", origin="MEDIA")
op("media.assets.versions.list", MED, "GET", "/v1/media/assets/{assetId}/versions", "Version chain", params=[("assetId", "path", "string", True, "Asset ID"), CURSOR, LIMIT],
   responses={"200": ("AssetVersionPage", "Projection")}, profile="SP-TR", grant="media:read", fn="FN-API-01 `query-api`", ms="M7A / G7A", origin="MEDIA")
op("media.assets.content.read", MED, "GET", "/v1/media/assets/{assetId}/versions/{version}/content", "Capped exact-version Range through object-read-api-media",
   params=[("assetId", "path", "string", True, "Asset ID"), ("version", "path", "integer", True, "Version"), ("Range", "header", "string", False, "Server-capped")],
   responses={"206": (None, "Validated media type, safe disposition, nosniff; renditions preferred for previews")},
   profile="SP-OR", grant="media:read", fn="FN-API-14 `object-read-api-media`", ms="M7A / G7A", origin="MEDIA", notes="Platform-managed and imported versions only; reference-only versions per ADR-0017")
op("media.assets.import", MED, "POST", "/v1/media/assets/{assetId}/imports", "Import a tenant-owned version into platform validation",
   params=[("assetId", "path", "string", True, "Asset ID")], body="ImportRequest", responses={"202": ("CommandAccepted", "Import-to-validate copy; usage reserved")},
   profile="SP-TC", grant="media:upload", idem=IDEMP, fn="FN-API-15 `media-api`", ms="M7A / G7A", contracts=["CMD-OBJ-001"], origin="MEDIA")
op("media.assets.delete", MED, "DELETE", "/v1/media/assets/{assetId}", "Soft delete with retention window",
   params=[("assetId", "path", "string", True, "Asset ID"), ("expectedVersion", "query", "integer", True, "Optimistic version")],
   responses={"202": ("CommandAccepted", "Storage object removed only after the window")}, profile="SP-TCX", grant="media:delete", idem="expectedVersion",
   fn="FN-API-15 `media-api`", ms="M7A / G7A", origin="MEDIA")
op("media.assets.restore", MED, "POST", "/v1/media/assets/{assetId}/restorations", "Restore within the window",
   params=[("assetId", "path", "string", True, "Asset ID")], responses={"200": ("Asset", "Restored as a new version")}, profile="SP-TCX", grant="media:delete",
   idem=IDEMV, fn="FN-API-15 `media-api`", ms="M7A / G7A", origin="MEDIA")
op("media.correlations.create", MED, "POST", "/v1/media/correlations", "Human correlation of an asset version to an exact target revision",
   body="CorrelationCreate", responses={"201": ("Correlation", "Confirmed immediately when origin is human")}, profile="SP-TC", grant="media:correlate",
   idem=IDEMP, fn="FN-API-15 `media-api`", ms="M7A / G7A", contracts=["EVT-MED-*"], origin="MEDIA")
for _d in ("confirmations", "rejections"):
    op(f"media.correlations.{_d[:-1]}", MED, "POST", f"/v1/media/correlations/{{correlationId}}/{_d}", f"Human {_d[:-1]} of a model proposal",
       params=[("correlationId", "path", "string", True, "Correlation ID")], body="CorrelationDecision",
       responses={"200": ("Correlation", "Human decision; approval hashes of consumers include the asset hash")},
       profile="SP-TCX", grant="media:correlate", idem=IDEMV, fn="FN-API-15 `media-api`", ms="M7A / G7A", origin="MEDIA")
op("media.correlations.list", MED, "GET", "/v1/media/correlations", "By target or asset",
   params=[("target", "query", "string", False, "type:id"), ("assetId", "query", "string", False, "Asset ID"), CURSOR, LIMIT],
   responses={"200": ("CorrelationPage", "Projection")}, profile="SP-TR", grant="media:read", fn="FN-API-01 `query-api`", ms="M7A / G7A", origin="MEDIA")
op("media.reconciliations.create", MED, "POST", "/v1/media/reconciliations", "Compare ledger and storage inventory for one connection",
   body="ReconciliationRequest", responses={"202": ("CommandAccepted", "Drift classified; nothing deleted silently")}, profile="SP-TC", grant="media:admin:connection",
   idem=IDEMP, fn="FN-API-15 `media-api` → Q-34", ms="M7A / G7A", origin="MEDIA")
op("media.reconciliations.get", MED, "GET", "/v1/media/reconciliations/{reconciliationId}", "Report", params=[("reconciliationId", "path", "string", True, "Reconciliation ID")],
   responses={"200": ("ReconciliationReport", "Orphans, missing, size drift with dispositions")}, profile="SP-TR", grant="media:read", fn="FN-API-01 `query-api`", ms="M7A / G7A", origin="MEDIA")
op("platform.media.tenants.list", MED, "GET", "/v1/platform/media/tenants", "Cross-tenant connection health, drift, quota and usage",
   params=[CURSOR, LIMIT], responses={"200": ("PlatformMediaTenantPage", "Operator projection")}, profile="SP-PA", grant="platform:media:admin",
   fn="FN-API-01 `query-api` (operator projection)", ms="M7A / G7A", origin="MEDIA")
op("platform.media.connections.act", MED, "POST", "/v1/platform/media/connections/{tenantId}/{connectionId}/{transition}", "Operator transition on a tenant's connection with explicit target, reason and MFA/TTL",
   params=[("tenantId", "path", "TenantId", True, "Explicit target"), ("connectionId", "path", "string", True, "Connection ID"), ("transition", "path", "string", True, "validations, rotations, suspensions, resumptions or revocations")],
   body="ConnectionTransition", responses={"202": ("CommandAccepted", "Audited against the target tenant")}, profile="SP-PA", grant="platform:media:admin", idem=IDEMV,
   fn="FN-API-15 `media-api` (platform-administration adapter)", ms="M7A / G7A", origin="MEDIA")
op("platform.media.reconciliations.create", MED, "POST", "/v1/platform/media/reconciliations", "Run reconciliation for any tenant connection",
   body="PlatformReconciliationRequest", responses={"202": ("CommandAccepted", "Audited")}, profile="SP-PA", grant="platform:media:admin", idem=IDEMP,
   fn="FN-API-15 `media-api` (platform-administration adapter)", ms="M7A / G7A", origin="MEDIA")
