# Current Domain Data Ownership Catalogue

Status: current implementation inventory

Evidence date: 2026-09-01

Code baseline: `9185d5a2190c`

## Purpose and scope

This catalogue assigns every MongoDB collection declared by the current Node.js
runtime to exactly one bounded-context owner. It distinguishes business domain
authority from operational control state, operational evidence, and technical
delivery state. It is an implementation inventory, not a proposal for a future
database split.

The source of truth for this inventory is
`nodejs/src/infrastructure/mongodb/models.ts`. At the evidence date, that file is
the only production TypeScript file under `nodejs/src/` that declares Mongoose
models. It contains 47 explicit `collection` bindings and 47 model registrations.

This document closes the collection-ownership catalogue needed by
`DDD-EDA-029`; it does **not** by itself satisfy that backlog item's route/port or
machine-enforced fitness-rule exit criteria. The remaining boundary drift is
listed below.

## Record-role taxonomy

| Role | Meaning | May authorize a business mutation? |
| --- | --- | --- |
| Domain authority | The local source of truth for a business aggregate, entity, reference, immutable observation, or persisted domain result | Yes, through the owning context's application rules |
| Operational authority | Security, workflow, configuration, lease, job, or session state used to gate or coordinate execution | Only for its bounded operational purpose; never as a substitute for a business aggregate |
| Operational evidence | Audit, log, run, evaluation, or reconciliation history used to explain what happened | No; evidence can inform a decision but cannot silently become the decision |
| Technical delivery | Outbox, dead-letter, delivery, or offset state used to move and recover messages/projections | No; the originating aggregate owns the business fact carried by a message |

`authoritativeMongoModels` in `models.ts` contains all 47 runtime-managed models
so index synchronization and reconciliation can cover the complete database. Its
name does not mean that every listed collection is a business domain authority;
the role column below is the controlling distinction.

## Complete model and collection catalogue

The order matches `models.ts`. Each row has one and only one owning context.
The model column is the Mongoose registration name; every registration is
exported with the corresponding `Model` suffix (for example, `Source` is
`SourceModel`).

| # | Mongoose model | MongoDB collection | Sole owning context | Record role | Owned state |
| ---: | --- | --- | --- | --- | --- |
| 1 | `Source` | `sources` | Source acquisition | Domain authority | Connector identity, policy, schedule, source configuration, and fetch state |
| 2 | `RawItem` | `raw_items` | Source acquisition | Domain authority | Captured ingestion receipt, normalized source identity, and untrusted raw payload |
| 3 | `Article` | `articles` | Content and editorial | Domain authority | Normalized article, editorial status, enrichment, embedded variants, links, and content signals |
| 4 | `DedupCluster` | `dedup_clusters` | Deduplication | Domain authority | Current deterministic cluster membership and primary-article decision |
| 5 | `DedupRun` | `dedup_runs` | Deduplication | Operational evidence | Immutable run inputs, cluster output, counters, errors, and emitted-event evidence |
| 6 | `DailyPost` | `daily_posts` | Publishing | Domain authority | Ranked daily composition and rendered post content |
| 7 | `PipelineRun` | `pipeline_runs` | Workflow operations | Operational authority | Pipeline lifecycle, correlation, counters, completion, and recovery state |
| 8 | `PipelineOperationCommand` | `pipeline_operation_commands` | Workflow operations | Operational authority | Attributable manual command, idempotency claim, dispatch claim, and execution status |
| 9 | `PipelineOperationAudit` | `pipeline_operation_audit` | Workflow operations | Operational evidence | Immutable accept/reject/dispatch/run decision trail |
| 10 | `PipelineLog` | `pipeline_logs` | Workflow operations | Operational evidence | Run-scoped structured progress and diagnostic records |
| 11 | `ScraperImprovementProposal` | `scraper_improvement_proposals` | Source acquisition | Operational authority | Governed advisory proposal, human decision, and restricted implementation-dispatch state |
| 12 | `PostedNews` | `posted_news` | Publishing | Domain authority | Approved external-publication ledger, deduplication key, approval history, and X delivery result |
| 13 | `AiHarnessRun` | `ai_harness_runs` | Model gateway and harness | Operational evidence | Data-minimized model-run, step, evaluation, policy, and failure evidence |
| 14 | `InternalAuthToken` | `internal_auth_tokens` | Identity and administration | Operational authority | Internal session/token identity, expiry, use, and revocation state |
| 15 | `InternalAuthPasskey` | `internal_auth_passkeys` | Identity and administration | Operational authority | Registered passkey credential and replay counter |
| 16 | `InternalAuthPasskeyChallenge` | `internal_auth_passkey_challenges` | Identity and administration | Operational authority | One-use, TTL-bound registration/authentication challenge |
| 17 | `RuntimeSecret` | `runtime_secrets` | Identity and administration | Operational authority | Encrypted runtime secret material and masked metadata |
| 18 | `XOAuthAttempt` | `x_oauth_attempts` | Publishing | Operational authority | Ephemeral PKCE authorization-attempt state |
| 19 | `XOAuthConnection` | `x_oauth_connections` | Publishing | Operational authority | X account connection, scope, token-expiry, refresh, and disconnect state |
| 20 | `NewsletterDocument` | `newsletter_documents` | Newsletter | Domain authority | Newsletter draft/document status and links to its source publication records |
| 21 | `LocalLlmPromptRun` | `local_llm_prompt_runs` | Model gateway and harness | Operational evidence | Local-provider prompt request/response trace, model choice, timing, and error evidence |
| 22 | `LocalLlmChatSession` | `local_llm_chat_sessions` | Model gateway and harness | Operational authority | Bounded local-model chat session and embedded message history; never editorial authority |
| 23 | `CatalogVendor` | `catalog_vendors` | Catalog | Domain authority | Vendor reference identity and display name |
| 24 | `CatalogCategory` | `catalog_categories` | Catalog | Domain authority | Category reference identity and display name |
| 25 | `CatalogWarehouse` | `catalog_warehouses` | Catalog | Domain authority | Warehouse reference identity and name |
| 26 | `CatalogProduct` | `catalog_products` | Catalog | Domain authority | Product aggregate, price, version, and aggregate-owned embedded inventory |
| 27 | `CatalogImportJob` | `catalog_import_jobs` | Catalog | Operational authority | Import idempotency, input hash, lifecycle, and summary |
| 28 | `CatalogMigrationRun` | `catalog_migration_runs` | Catalog | Operational authority | Versioned catalog migration, applied changes, actor, and rollback coordination |
| 29 | `CatalogOutboxEvent` | `catalog_outbox_events` | Catalog | Technical delivery | Catalog event plus independent projection and broker delivery/retry state |
| 30 | `RuntimeLease` | `runtime_leases` | Identity and administration | Operational authority | TTL-bound scheduler/worker lease and fencing token |
| 31 | `EventOutbox` | `event_outbox` | Event delivery | Technical delivery | Canonical event dispatch claim, retry, ordering metadata, and delivery status |
| 32 | `EventDeadLetter` | `event_dead_letters` | Event delivery | Technical delivery | Terminal delivery failure, replay count, and resolution state |
| 33 | `EventReplayAudit` | `event_replay_audit` | Event delivery | Operational evidence | Attributable replay request, state transition, and error snapshot |
| 34 | `EventDispatchRun` | `event_dispatch_runs` | Event delivery | Operational evidence | Dispatcher batch result and delivery counters |
| 35 | `EventConsumerOffset` | `event_consumer_offsets` | Event delivery | Technical delivery | Last-dispatched marker by consumer/topic; explicitly not a durable consumer inbox claim |
| 36 | `CpoSourceConfig` | `cpo_source_configs` | CPO pricing | Domain authority | CPO source policy, license/catalog metadata, tenant scheduling, and latest source run state |
| 37 | `CpoRegistry` | `cpo_registry` | CPO pricing | Domain authority | Canonical local CPO identity and latest snapshot/review references |
| 38 | `CpoPricingSnapshot` | `cpo_pricing_snapshots` | CPO pricing | Domain authority | Immutable local observation and fingerprint of an upstream pricing publication |
| 39 | `CpoPricingProduct` | `cpo_pricing_products` | CPO pricing | Domain authority | Normalized CPO charging product and connector classification |
| 40 | `CpoPricingLine` | `cpo_pricing_lines` | CPO pricing | Domain authority | Snapshot-owned tariff line, power band, currency, and `TL/kWh` amount |
| 41 | `CpoPolicySnapshot` | `cpo_policy_snapshots` | CPO pricing | Domain authority | Immutable local observation and fingerprint of upstream policy terms |
| 42 | `CpoPolicyClause` | `cpo_policy_clauses` | CPO pricing | Domain authority | Normalized clause attached to a policy snapshot |
| 43 | `CpoReviewEvent` | `cpo_review_events` | CPO pricing | Domain authority | Domain review provenance, warnings, notes, and invariant violations for paired snapshots |
| 44 | `CpoPriceComparison` | `cpo_price_comparisons` | CPO pricing | Domain authority | Persisted domain comparison and price/policy change summary |
| 45 | `CpoComparisonLine` | `cpo_comparison_lines` | CPO pricing | Domain authority | Persisted per-tariff comparison result and deltas |
| 46 | `CpoNotification` | `cpo_notifications` | CPO pricing | Domain authority | Domain notification generated from a reviewed comparison and its acknowledgement state |
| 47 | `DataMigrationRun` | `data_migration_runs` | Data migration and reconciliation | Operational evidence | Versioned source fingerprint, counts, status, and immutable migration failure evidence |

### Count reconciliation

| Owning context | Collections |
| --- | ---: |
| Source acquisition | 3 |
| Content and editorial | 1 |
| Deduplication | 2 |
| Publishing | 4 |
| Newsletter | 1 |
| Catalog | 7 |
| CPO pricing | 11 |
| Workflow operations | 4 |
| Identity and administration | 5 |
| Event delivery | 5 |
| Model gateway and harness | 3 |
| Data migration and reconciliation | 1 |
| **Total** | **47** |

| Record role | Collections |
| --- | ---: |
| Domain authority | 22 |
| Operational authority | 13 |
| Operational evidence | 8 |
| Technical delivery | 4 |
| **Total** | **47** |

## Ownership rules and non-owners

- A MongoDB reference does not transfer ownership. For example, an article can
  retain opaque source/raw-item/cluster identities, and publishing can retain an
  article identity, without gaining permission to mutate the referenced
  collection. Cross-context behavior must use an application port or a versioned
  integration event.
- CPO comparisons and comparison lines are computed, but they are persisted
  domain results with their own provenance and lifecycle. They are not disposable
  infrastructure projections. EPDK/CPO publications remain the external upstream
  authorities; the snapshot records are the authoritative local observations of
  what was fetched.
- `catalog_outbox_events.projection` is projection **delivery state**, not the
  projected catalog data. Redis and Elasticsearch remain rebuildable downstream
  projections and own no business facts.
- Prometheus metrics, traces, log aggregation, dashboards, Redis caches,
  Elasticsearch documents, Kafka/Redpanda records, and RabbitMQ deliveries are
  derived telemetry, projections, or transports. They are deliberately absent
  from this Mongoose catalogue and cannot authorize a MongoDB mutation.
- Embedded schemas are aggregate-owned values, not collections. This includes
  article variants/related links, daily-post items, dedup candidates/clusters/run
  events, harness steps/evaluations, local-chat messages, catalog inventory and
  migration changes, and catalog delivery subdocuments.
- Model output stored in `articles`, `ai_harness_runs`, or local-LLM records does
  not give a model provider domain authority. Editorial and publishing
  transitions remain governed by their owning contexts and human/policy gates.

## Reproducible inventory evidence

Run from the repository root:

```bash
# Prove all production model declarations are centralized.
rg -l '\b(?:mongoose\.)?model\s*(?:<[^>]+>)?\s*\(' \
  nodejs/src --glob '*.ts'

# Count explicit collection bindings and registrations; both must print 47.
rg -c 'collection:\s*"[^"]+"' \
  nodejs/src/infrastructure/mongodb/models.ts
rg -c 'mongoose\.model\("[^"]+"' \
  nodejs/src/infrastructure/mongodb/models.ts

# Emit the model/collection pairs in their common declaration order.
bash -lc 'paste \
  <(rg -o '\''mongoose\.model\("[^"]+"'\'' nodejs/src/infrastructure/mongodb/models.ts \
    | sed -E '\''s/.*"([^"]+)"/\1/'\'') \
  <(rg -o '\''collection:\s*"[^"]+"'\'' nodejs/src/infrastructure/mongodb/models.ts \
    | sed -E '\''s/.*"([^"]+)"/\1/'\'')'
```

At the evidence date the first command prints only
`nodejs/src/infrastructure/mongodb/models.ts`; the two counts are `47`, and the
pair command emits 47 rows matching the catalogue above.

## Unresolved code and documentation drift

1. **The route/application boundary remains open.** A current scan finds direct
   imports of `infrastructure/mongodb/models` in seven route adapters:
   `routes/api.ts`, `routes/health.ts`, `routes/localLlm.ts`, `routes/pipeline.ts`,
   `routes/posts.ts`, `routes/sources.ts`, and `routes/system.ts`. The catalogue
   and DDD refactor plan now name all seven; the routes still must move to bounded
   application command/query ports, and the machine-readable context-map check
   must deny all seven import paths before `DDD-EDA-029` can meet its stated exit
   criterion.
2. **Adapter placement remains inconsistent.** Several modules under
   `nodejs/src/services/` import Mongoose models directly. Some are explicitly
   named adapters/repositories; others (`pipeline.ts`, `newsletterStore.ts`,
   `enrichment.ts`, `eventing/outbox.ts`, `internalAuth.ts`, `runtimeAdmin.ts`,
   and `runtimeLease.ts`) combine service-namespace placement with infrastructure
   access. They need classification and movement behind owner-specific ports;
   this catalogue does not bless those dependencies.
3. **The migration reports are point-in-time evidence, not the current schema
   inventory.** `MONGODB_MIGRATION_REPORT.md` and
   `DOCUMENTATION_CONSOLIDATION_REPORT.md` correctly record a 40-collection
   reconciliation at commit `6566438`, but the current model file has 47. The
   seven later collections are `pipeline_operation_commands`,
   `pipeline_operation_audit`, `scraper_improvement_proposals`,
   `internal_auth_passkeys`, `internal_auth_passkey_challenges`,
   `x_oauth_attempts`, and `x_oauth_connections`. Historical counts/hashes must
   remain unchanged; current operational reconciliation and capacity policy must
   use the 47-model inventory.
4. **Wildcard ownership is now expanded but not yet machine-readable.** The DDD
   context map uses `catalog_*` and `cpo_*`. This catalogue resolves those
   wildcards to seven Catalog and eleven CPO collections, but a CI fitness rule
   still needs an executable owner map to detect new unassigned or multiply
   assigned collections.
5. **Dispatch offsets are not consumer idempotency.**
   `event_consumer_offsets` records a dispatcher marker only. It must not be
   documented or used as a durable inbox claim for a downstream mutation;
   durable inbox coverage remains a separate platform gap.

## Change-control gate

Any future Mongoose collection is incomplete until the same change:

1. assigns exactly one owner and one record role in this catalogue;
2. adds the model to runtime index/reconciliation coverage;
3. declares retention, backup/restore, encryption, and residency requirements;
4. exposes writes only through the owner's application port;
5. defines outbox/inbox and idempotency behavior when crossing a context; and
6. extends a machine-readable fitness rule that fails on missing or duplicate
   ownership.
