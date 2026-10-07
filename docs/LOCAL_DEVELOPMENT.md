# Local development: running the whole pipeline on one machine

Status: Proposed developer harness; nothing here is deployed, authoritative or gate evidence

Last reviewed: 2026-10-07

This is the walk-through for running the proposed platform end to end on a
laptop, with no cloud account and no credential of any kind. It uses the local
operator console (`test/localconsole`, ADR-0033 decision 4): one process that
composes every bounded context's real inbound adapter over its in-memory
store, serves plain HTML pages that act only through those adapters' `/v1`
routes, and adds one harness-only Relay stage that carries each context's
committed facts to the next context's inbound adapter, as the relay
deployables would in the target.

What runs here is the code written under the owner's implementation exception
in `docs/gates/G0.md`. It is Proposed. G0 is `Not held`, so there is no test,
staging or production environment anywhere: this console is the only place
the pipeline runs, and nothing that happens in it is evidence that any gate
passed. The status vocabulary in `AGENTS.md` applies to every sentence below.

## Start it

```sh
make run-local
```

That serves the console on `http://127.0.0.1:8090` with two seeded tenants,
one validated cover asset and a data directory under `build/localconsole`
for what the harness keeps on disk (collected item bodies). `make run-console`
is the same with one tenant and nothing on disk. Both refuse to start where a
deployed-runtime marker (`AWS_LAMBDA_FUNCTION_NAME` and friends) is set.

Everything is configuration, read once at start:

| Variable | Default under `make run-local` | What it is |
| --- | --- | --- |
| `CONSOLE_ADDR` | `127.0.0.1:8090` | Where to listen. Loopback only is the intended use. |
| `CONSOLE_TENANTS` | Tenant A and Tenant B of the paired fixtures | The tenant ids the in-memory Tenant Management store is seeded with. Every configured subject is a member of every configured tenant; the seed is the harness's one liberty (`test/localconsole/admission.go`). |
| `CONSOLE_SUBJECTS` | `op-editor,op-chief,op-reader` | The operators the console can mint a local development credential for (ADR-0029). A subject whose name contains `reader` holds only the `:read` grants. |
| `CONSOLE_PLACEMENT` | `cell-local` | The cell every store commits in. |
| `CONSOLE_COVER_ASSETS` | one `mca_` id | The cover assets the development Media gateway validates. Without one, approval is unreachable, exactly as in `cmd/content-editorial-api`. |
| `CONSOLE_DATA_DIR` | `build/localconsole` | Where collected bodies are kept (`<dir>/raw-items/<tenantId>/<rawItemId>.json`). Unset, a temporary directory. |
| `CONSOLE_LOCAL_KEY`, `CONSOLE_CURSOR_KEY`, `CONSOLE_CURSOR_PREVIOUS_KEYS` | generated per process | The credential signing key and the page-cursor key ring (DKP-17). A key that is never written down cannot be committed. |

Open `http://127.0.0.1:8090/`, pick an operator and a tenant on
`/console/operator`, and the stage tabs are the pipeline in order: Session,
Acquire, Relay, Deduplicate, Review, Assemble, Runs, Catalog, CPO and
Administration. The credential is a cookie the console copies into the
`Authorization` header the real verifier reads; it names a subject and a
session and confers no authority. Whether that subject may act in the tenant
you picked, and with which grants, is Tenant Management's answer on every
request, as the Session tab shows.

## The business story, through the pages

This is the walk the console's own test
(`TestTheRelayCarriesACollectionThroughToAnApprovedIssue` in
`test/localconsole/stage_relay_test.go`) makes in process, and that
`make run-local` makes over HTTP. Act as `op-editor` in Tenant A.

1. **Acquire.** Register a private feed source (key, method `feed`, an
   `https://` endpoint, source type, the compliance fields the form asks
   for), then enable it from its detail page. Start a run from the same page
   (`batchLimit` 2). The run page is harness-only: in the target FN-WRK-03
   starts, feeds and ends a run as a system principal. Record two items on
   it, each with a headline, a body and a locale (`tr` or `en`), under two
   different source item ids; then complete the run. The page renders each
   item the way Content's normalizer expects a collected item (headline,
   body and locale as JSON), posts the hash of those bytes as the receipt,
   and keeps the bytes under `CONSOLE_DATA_DIR` for the tenant the route
   admitted you to.
2. **Relay.** The Relay tab counts the facts pending in Acquisition's and
   Content's outboxes for your tenant: three after the step above, two raw
   item receipts and one run completion. Press *Deliver now*. The relay
   reloads each pending row under your tenant, delivers `raw.item.accepted.v1`
   to Content's `RawItemNormalizer`, dispatches the run completion to nobody
   (nothing in the harness subscribes to it), then delivers the
   `article.normalized.v1` facts the normalization just committed to
   Duplicate resolution's `ArticleProjector`, and marks each row dispatched.
   The receipts table says exactly what happened to each fact. A second press
   dispatches nothing: the rows are marked, and the consumers' inbox claims
   would make a redelivery a recorded no-op anyway.
3. **Review.** Two drafts now exist, normalized by `svc_content_normalizer`
   (a service identity: nobody wrote them, so the provenance says so, P-23).
   Open one, submit it for review, approve it (the form carries the revision
   and the content hash it read back, and the cover asset), then publish it
   with the page's default time. Publication answers `202`: a receipt of
   committed intent, never a claim that anything was posted anywhere.
4. **Deduplicate.** Start a pass (threshold 3 bits). It compares the two
   candidates the relay offered and records one cluster with one duplicate;
   the Clusters tab shows the primary and the members. A model's merge
   proposal can be recorded and answered on the Merge proposals tab; only a
   named person answers, and the stand-in form is labelled harness-only.
5. **Assemble.** Create an issue with the published article as its one item
   (`<articleId> 1`) and a body, then approve the version you read: the form
   carries the version number, its hash and its items back exactly. The
   issue is `APPROVED`; marking it sent records that it went to readers and
   performs nothing.

Then pick `op-editor` in Tenant B. The Relay tab counts nothing, Review lists
nothing, Clusters has no decision: Tenant A's facts were never read under
Tenant B's context, and the collected bodies on disk sit under Tenant A's
directory alone. Pick `op-reader` in Tenant A and press *Deliver now* with
facts pending: every raw item fact stays pending with Content's refusal on
its receipt (`editorial_not_admitted`), because the relay acts under the
operator's own admission here, where the target's relay is a system
principal. The editor's next press delivers what was left — at least once,
nothing lost, never twice.

## What runs, and what does not

Runs, in memory, in one process:

- every bounded context's domain, use cases and inbound HTTP adapter, over
  its in-memory repository, outbox and inbox (`internal/<context>/...`);
- Tenant Management's real admission use case over a seeded store;
- Acquisition's real feed connector, reading the public internet or nothing
  (`sources.validate` and *collect* on the Acquire tab);
- the Relay stage described above, over the stores' pending outbox indexes
  (DKP-10, DKP-13), with at-least-once delivery and idempotent consumers.

Does not run, and cannot before Gate G0:

- any deployable as a process. `cmd/content-editorial-api` is the one
  deployable with a composition root and needs the cloud data tier;
  `cmd/pipeline-worker` refuses to start by design (it has no admitted
  principal source), which is how the worker is kept honest until the
  tenant-admission adapter exists;
- any cloud adapter, bus, queue, table, bucket, key or credential — there is
  no AWS account in this repository and the artifact verifier refuses cloud
  material until the gate record reads `Approved`;
- the dashboard of `DEVELOPMENT_PLAN.md` §8.3; the console is a developer
  harness and is not it (ADR-0033 decision 4).

Known gap, a contract decision rather than a defect to fix here: items the
feed connector collects are stored as the raw feed entry bytes, while
Content's normalizer expects a `{headline, body, locale}` JSON document whose
hash is the receipt's. A connector-collected item therefore reaches the Relay
as a pending fact whose delivery Content refuses (`the collected item is not
in a shape this platform normalizes`), and it stays pending, listed with that
refusal. Closing it means deciding where a feed entry becomes that shape —
in the connector, in a normalizer that understands feed entries, or in a new
step between them — and that decision belongs to the Acquisition and Content
owners with the raw item store's S3 row. The hash check is not weakened to
make it pass. Hand-fed items on the run page already carry the right shape,
which is why the story above runs through.

## Verifying before a change goes anywhere

```sh
make verify
```

runs everything the pull-request gate runs: format, vet, unit and race
tests, the fuzz targets, the tenant isolation gate, `archcheck`,
`repocheck`, the traceability subset, tidy, coverage floors, the Arm64 build
of every deployable, the Python script tests and the artifact verifier. The
console's own tests are in `test/localconsole/*_test.go`; the relay's are
`TestTheRelay*`. After any artifact change, regenerate the manifest last:

```sh
python3 scripts/verify_artifacts.py --write-manifest
python3 scripts/verify_artifacts.py
```

## Where the design lives

- [ADR-0033](adr/ADR-0033-operator-surfaces-and-the-local-console.md) — the
  console and the operator surfaces.
- [Operator surfaces](aws-serverless/operator-surfaces/README.md) — one
  derived document per context, in pipeline order, and the Relay row.
- [Architecture principles](aws-serverless/ARCHITECTURE_PRINCIPLES.md) —
  P-32 is why a harness that runs on a laptop with no credential exists at
  all.
- [Gate G0](gates/G0.md) — the record that decides what may run beyond this.
