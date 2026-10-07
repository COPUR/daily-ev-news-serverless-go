# ADR-0034: Article audio readings: a Content aggregate behind one speech-synthesis port, with the model's rendering as a proposal a person answers

Status: Accepted

Date: 2026-10-07

## Context

The owner asked for an audio reader of the news this platform produces in
Turkish: after an article exists, a locally hosted text-to-speech model reads
it aloud, the rendering is kept with the article, and an operator can edit the
text that is read and decide whether the reading is any good. The model named
is EMA Lightning (`canberkkkkkk/ema-lightning`): a Turkish-only, single-voice
model of 8.6 million parameters under Apache-2.0, run from its own Python
inference code on the developer's machine, producing 48 kHz mono PCM. Neither
LM Studio nor ComfyUI serves it: LM Studio's local API serves text models and
embeddings only, and no ComfyUI node pack loads this architecture. What serves
it is a small HTTP wrapper around the model's own code, on loopback, on the
developer's machine.

This is the first model call this package makes. `AGENTS.md` forbids "direct
model-provider integration without an approved ADR and product requirement",
and section 6 of the [functional requirements](../aws-serverless/NEWS_AGENT_FUNCTIONAL_REQUIREMENTS.md)
says what such an ADR has to decide: the provider seam, what a prompt and an
output may contain, how evidence is redacted, what happens on repeated
failure, and that a model's output enters as a proposal a person answers,
never as a transition. NEWS-008 has so far been satisfied trivially because
nothing called a model; this record is where it stops being trivial. The
product requirement is NEWS-022, allocated with this record.

The decisions this one sits inside: P-23 (a machine may draft, a person
decides; no model call after approval), P-17 (inert bytes), P-21, P-22, P-25
and P-32; ADR-0007 (one gateway, a registered task, closed advisory output,
redacted evidence, budgets); ADR-0022 (the editorial lifecycle, the route
shape, the Media port, the identifier grammars); ADR-0017 (tenant-owned bytes
are read through a validated read path, never a storage key); ADR-0019
(public media delivery is Deferred); ADR-0024 decisions 4 and 5 (a model may
propose, only a named person answers, the actor is the admitted subject);
ADR-0026 (identity-based idempotency; a handler takes its scope from the
admitted context); ADR-0029 (a development-only capability is off unless it is
named exactly); ADR-0033 (the local console). The work that cannot proceed
without it is the local development harness (WP-1.6) carrying this reader,
inside the Content slice (WP-5.1); the production provider seam remains
WP-5.4's.

## Decision

1. **Content owns the reading, as a second aggregate root beside the
   article.** `ArticleReading` (`internal/content/domain/reading.go`) is a
   spoken rendering of one exact article revision, the way `Variant` is a
   localised one: it is bound at creation to the article, the revision
   number, that revision's content hash and its locale, and it is never
   re-pointed. When the article moves on, the reading is stale, which a page
   shows and nobody repairs; a new revision gets a new reading. Its identity
   is `ard_` plus 22 lower-case Crockford characters under
   `sharedkernel.ValidateOpaqueId` (ADR-0022 decision 5; the naming guardrails
   gain the prefix). A separate "Audio" context was considered and rejected:
   it would be a status field over Content's revision, which is the DDD-004
   smell, and Media (WP-7A) owns whether bytes are safe to serve, not what a
   rendering means editorially.
2. **A reading is made only from an approved or published revision.** A draft
   changes; a reading of unreviewed text would put a model artefact nobody
   approved beside text nobody approved. The reading binds to the revision
   the approval or publication binds to, and that revision is immutable
   input: nothing here calls a model *about* the approved text or changes it,
   so P-23's "no model call after approval" is kept rather than contradicted.
   Approval and publication know nothing about readings; publishing never
   attaches one.
3. **The script is a person's text, edited freely, hashed exactly.** A new
   reading's script defaults to the revision's headline, a blank line and its
   body. An operator may edit it; editing the script never changes the
   article. The script is bounded (`MaxScriptBytes`, below) and hashed with
   the shared kernel's `sha256:` content hash. The synthesis settings — voice
   from a closed list, speed in per-mille within a fixed range, the model
   name the adapter reports — are hashed too. A rendering is accepted only
   while the script hash and the settings hash it was made from are the
   reading's current ones, so nobody can accept audio of text they did not
   read.
4. **The lifecycle is `SCRIPT → PROPOSED → ACCEPTED | REJECTED`, with
   `REJECTED → SCRIPT`.** Requesting synthesis moves a reading to `PROPOSED`
   with exactly one rendering; the rendering is the model's proposal. Only a
   named person with `editorial:review` accepts or rejects it, and a
   rejection records a reason. `ACCEPTED` is terminal: a later edit is a new
   reading. A rejected reading returns to `SCRIPT` when its script is edited,
   dropping the rendering. Every mutation names the version it read and is
   refused when the reading has moved. A service principal is refused on
   accept and reject exactly as it is on an editorial approval (`person` in
   `internal/content/application/service.go`), and a model-attributed command
   cannot reach either verb because neither takes an attribution: the
   advisory boundary of NEWS-008 is a refusal in the use case, not a
   convention.
5. **One port, and one development-only adapter behind it.**
   `SpeechSynthesizer` is declared in `internal/content/application`
   (scope-first, no transport type) and is Content's face of AI-01, the
   provider-neutral task gateway of ADR-0007 decision 1, for a task named
   `article.reading.synthesize.v1`. The task registry that ADR-0007 decision
   2 requires has no package yet; its entry for this task — input (script,
   locale, voice, speed), closed output (bytes of one declared media type,
   sample rate, duration, model), allowed data class (Tenant-confidential
   editorial text), ceilings and owner — is owed by WP-5.4 and recorded here
   so the task is not unregistered by omission. Until the gateway exists the
   port has exactly one implementation, `LocalSpeechSynthesizer` in
   `internal/content/adapters/outbound`: a loopback HTTP client to the
   developer's wrapper, in the development-only class of AI-05 and ADR-0029 —
   off unless its endpoint is named exactly, refusing any host that is not
   loopback, with a bounded deadline, a bounded response, no redirects and a
   closed response contract. It cannot appear in a deployed configuration
   because no deployable reads its variable. A production provider is
   Conditional on the gateway, DLP and budget work of WP-5.4 and is not
   decided here.
6. **What leaves the process, and what comes back.** The request carries the
   script text, the locale, the voice and the speed, and nothing else: no
   tenant identifier, no subject, no article identifier, no header the
   wrapper could correlate a tenant by. The response is bytes with a declared
   media type from a closed list (`audio/wav`) and the provider's claims about
   sample rate and duration, which are recorded as claims and never verified
   by decoding: the server does not parse, decode, render or execute audio
   (P-17), and a decoder would be a dependency admission and a hostile-parser
   surface. The bytes are hashed on receipt; the hash is the rendering's
   identity and is bound to the acceptance. They are Tenant-confidential
   (NFR-CMP-001), stored under the tenant's own scope, and served only
   through the tenant's authenticated route with a fixed `Content-Type`,
   `nosniff` and `no-store` — the ADR-0017 pattern, with no storage key ever
   leaving the adapter and no public URL (ADR-0019 is Deferred).
7. **Evidence is redacted.** Logs, receipts and the reading's own record
   carry the reading id, the script and settings hashes, the audio hash and
   byte count, the model name, the latency and the outcome. The script text
   and the audio never enter a log, a trace, an event or a metric (UX-002,
   ADR-0007 decision 9, P-25).
8. **Failure is bounded and visible, never retried into a loop.** A synthesis
   request is one call with one deadline; a failure answers
   `speech_unavailable` and records nothing on the reading, which stays in
   `SCRIPT` with its script intact. The local adapter pauses itself after
   `PauseAfterConsecutiveFailures` failures for `PauseDuration`, answering
   `speech_unavailable` without calling the wrapper, and resumes after one
   success; a page says so. There is no autonomous retry (ADR-0007 decision
   7).
9. **Storage.** `ReadingRepository` holds readings under the article's own
   partition as child rows (`TENANT#…#ARTICLE#<id>` with a `READING#<ard_>`
   sort key rendered by `internal/platform/keygrammar`), so listing an
   article's readings is a bounded child query and never a scan. The
   in-memory adapter is the harness's; the DynamoDB rows follow the same
   keys. `AudioObjectStore` holds the bytes: the harness's adapter is a file
   tree `<root>/<tenantId>/<readingId>/<sha256>` that refuses the platform
   scope and re-hashes on read, the local stand-in for a Media object. The
   scan verdict Media would attach is skipped here and said so: a reading's
   bytes are never served to readers from this harness.
10. **Routes**, under FN-API-16's family: `POST
    /v1/tenants/{tenantId}/articles/{articleId}/readings` creates; `GET
    …/readings` lists (bounded by `MaxReadingsPerArticle`, so no cursor); `GET
    …/readings/{readingId}` reads; `POST …/readings/{readingId}/script` edits
    the script; `POST …/readings/{readingId}/synthesis` requests a rendering
    (synchronous in the harness, answering `200` with the proposal; the
    catalogue records the target shape as `202`); `POST
    …/readings/{readingId}/acceptance` and `…/rejection` decide; `GET
    …/readings/{readingId}/audio` serves the bytes and is harness-only,
    because FN-API-16 serves no bytes and the target reads them through the
    object-read family of ADR-0017. Reads need `news:read`; every mutation
    needs `editorial:review`; a narrower grant is WP-0.3's to add.
11. **Numbers, fixed before anything is measured (P-04).** `MaxScriptBytes`
    12,000 (about ten minutes spoken); `MaxAudioBytes` 96 MiB (ten minutes of
    48 kHz 16-bit mono WAV is about 58 MiB); `SynthesisTimeout` 180 s;
    `MaxReadingsPerArticle` 20; speed 500–2,000 per mille;
    `PauseAfterConsecutiveFailures` 3 and `PauseDuration` 30 s. They are
    recorded in the NFR register's section 14 and in `reading.go`; changing
    one is a register change.
12. **Left open, deliberately.** The production provider and its DLP, budget
    and quality fixtures (WP-5.4); the task registry's package; whether a
    reading is a public read-model fact (today it is not, and no integration
    event is allocated — a consumer would have to be named first); the Media
    scan verdict and the object-read deployable; a narrower grant for
    accepting a reading; the §8.3 dashboard's reader screen, for which the
    console's page and `operator-surfaces/content.md` are input.

## Consequences

### Positive

- The owner's reader runs on a laptop today, end to end, with the model on
  the owner's own machine and nothing in the cloud, and every rendering is a
  proposal a named person accepted or rejected, recorded by hash.
- The first model call in the package arrives behind the port ADR-0007 asked
  for, with the task named, the evidence redacted and the provider
  development-only, so the production seam inherits a contract rather than a
  habit.
- The reading is a sibling of `Variant`: the same binding, the same staleness
  rule, the same refusal to re-point, so a reviewer who knows one knows both.

### Negative and accepted risks

- Audio bytes are opaque to the server by design, so a wrapper that returns
  the wrong media type or a corrupt file is discovered by a person listening,
  not by a check. The media type is a closed list and the bytes are bounded
  and hashed; that is the whole of what the server asserts.
- The harness's synthesis is synchronous; a slow model makes a slow page. The
  deadline bounds it, and the target shape is `202` with a receipt (UX-001).
  Making the harness asynchronous was deferred because it needs a worker the
  harness does not have.
- The local wrapper is Python running the model's own code, outside this
  repository's module. It is documented and development-only; it is not
  admitted as a dependency and never runs in CI.
- `editorial:review` is a broad grant for accepting a reading. ADR-0022 left a
  narrower grant to WP-0.3; this record does not draw one either.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| A new "Audio" or "Media rendering" bounded context | Rejected: it would hold a state over Content's revision and nothing else (DDD-004). Media owns bytes' safety and currency, not editorial meaning |
| A field on the `Article` aggregate | Rejected: approval and publication bind a revision, a hash and a cover asset and nothing else (ADR-0022 decision 1); a reading changing under an approved article would change what the approval covers |
| Readings of drafts, so an editor can hear text before review | Rejected for this record: a draft changes, and the harness would then hold a model artefact beside unreviewed text. The script stays editable on an approved revision, which is the editing the owner asked for |
| Serve the model through LM Studio or ComfyUI | Not possible as built: LM Studio exposes text-model and embedding endpoints only, and no ComfyUI node pack loads this architecture. A custom ComfyUI node is possible and not built here; the wrapper over the model's own inference code is the smaller thing |
| A cloud text-to-speech provider now | Rejected before G0: no cloud credential, no provider adapter, and the gateway, DLP and budget work it needs is WP-5.4's (P-26) |
| Route the call through `internal/platform/httpclient` | Not possible as built: the governed client admits `GET` and `HEAD` only and refuses a loopback host outside tests, both for good reasons about public sources. The adapter uses `net/http` directly with the same bounds the admission client applies |
| Decode the audio to verify duration and sample rate | Rejected: a decoder is a dependency admission and a hostile-parser surface (P-17); the values are recorded as the provider's claims |
| Auto-generate a reading on publication | Rejected: a model call on publication is a model call after approval, and an unreviewed rendering would attach itself to a published article |

### Affected requirement, NFR and principle IDs

NEWS-008, NEWS-022; AI-001, AI-002, AI-005, AI-007; UX-001, UX-002, UX-003;
NFR-SEC-015, NFR-CAP-010, NFR-CMP-001, NFR-CMP-008; P-04, P-06, P-07, P-15,
P-17, P-21, P-22, P-23, P-25, P-26, P-32. ADR-0007, ADR-0017, ADR-0019,
ADR-0022, ADR-0024, ADR-0026, ADR-0029, ADR-0033.

### Enforcement

- `tools/archcheck`: the port carries a `DataScope` first and no transport
  type; `net/http` appears only in the outbound adapter; the domain carries
  no serialization tag; keys are rendered by `keygrammar`. Existing rules.
- `internal/content/domain`: a reading cannot be created from a draft or an
  article under review, cannot be re-pointed, refuses a rendering whose
  script or settings hash is not current, and refuses acceptance in any
  state but `PROPOSED`.
- `internal/content/application`: `TestTenantIsolation*` — Tenant A and
  Tenant B create readings of the same article id and script; B cannot read,
  edit, synthesize, accept or find A's reading; the platform scope is
  refused; a system principal is refused on acceptance and rejection; the
  audio of A's reading is not readable under B's scope; a redelivered
  synthesis result with the same hashes is one rendering.
- `internal/content/adapters/outbound`: the local synthesizer refuses a
  non-loopback endpoint at construction, refuses a response above
  `MaxAudioBytes` or outside the media-type list, follows no redirect, and
  pauses after the fixed number of consecutive failures; the audio store
  refuses the platform scope and a body whose hash does not match.
- `test/localconsole`: the reader page offers exactly the verbs the reading's
  state allows, says the audio is model-generated and unreviewed until a
  person accepts it, marks a stale reading, and renders every refusal by
  code; the console wires the synthesizer only when `CONSOLE_TTS_ENDPOINT` is
  set, and otherwise answers `speech_unavailable`.
- `tools/tracecheck` resolves NEWS-022, AI-007, UX-003 and the NFR rows; the
  API catalogue rows are generated from `scripts/api_catalogue/inventory.py`.

### Ratified at

Accepted by the owner on 2026-10-07, before G0, in the session that built it,
so that the model integration `AGENTS.md` allows only under an approved ADR
and product requirement (NEWS-022) has both. The acceptance covers the
decisions above and nothing beyond them: the code they govern is still
Proposed under the implementation exception in `docs/gates/G0.md`, the only
adapter is still development-only and default-off (AI-05, NFR-SEC-015), and
a production provider is still a WP-5.4 decision ratified at G5. The
aggregate, port, harness adapter and console page are WP-1.6 harness
material and G1 candidate evidence; G0 reviews the record with the rest of
the baseline. Nothing here is evidence that any gate passed.

## Related backlog items

WP-1.6 (the harness), WP-5.1 (Content), WP-5.4 (model gateway, registry,
DLP, budgets), WP-7A.0 and WP-7A.4 (Media read path and validation),
WP-0.3 (grants). N-68 in the package review log: register
`article.reading.synthesize.v1` in the task registry when WP-5.4 creates it.
