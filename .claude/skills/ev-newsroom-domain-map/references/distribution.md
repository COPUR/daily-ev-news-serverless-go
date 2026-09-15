# Publishing, Newsletter, and the unmodelled broadcast capability

The study's "Broadcasting & Distribution Directorate" is one org unit
covering three different domain problems. The target splits the two it
models and has no home for the third.

| Study capability | Target context | Role |
| --- | --- | --- |
| Social distribution (X posts) | Publishing | **Core** |
| Compiled editions | Newsletter | Supporting |
| 24/7 live and synthetic streaming | *no context exists* | undecided |

## Publishing — the dangerous edge

**Owns:** whether an approved revision may leave the platform, and that it
leaves at most once.

Publishing is Core because it is the only place where the platform performs
an act it cannot take back. A duplicate post, a post of the wrong revision,
or a post after a retraction is a public, permanent editorial failure. Every
piece of apparent over-engineering here exists for that reason.

### Ubiquitous language

- **Publication** — the intent to deliver an exact content revision to a
  channel, prepared before it is approved.
- **Approval** — a step-up decision binding the exact revision, content
  hash, actor and expiry. It authorises one act; it never authorises a
  second.
- **Delivery attempt** — one provider interaction, with a result that may
  be `posted`, `failed` or `uncertain`.
- **`uncertain`** — the honest state after a timeout or ambiguous 5xx when
  the provider may or may not have accepted the post. It is reconciled with
  evidence, never blindly retried.
- **Publisher connection** — a tenant's provider credential state, with an
  OAuth lifecycle whose every transition is checkpointed.
- **Safety receipt** — durable proof that the intent to act was persisted
  *before* the provider was called, so a crash mid-flight is recoverable.

### Invariants

| Rule | Why |
| --- | --- |
| Unique `(tenant, channel, connection, contentHash, approval)` | Makes a duplicate publication impossible to represent, not merely unlikely |
| No transition out of `posted` | A published fact is permanent; a retraction is a new act |
| Provider `create` retries disabled | An automatic retry of an irreversible call is how duplicates happen |
| Receipt before provider call | Recovery needs to know what was attempted, not guess |
| No model call after approval | The approved bytes are the bytes that ship |

## Newsletter — composition, not delivery

**Owns:** which approved articles make an edition and in what order.

Newsletter is Supporting: valuable, but the competitive edge is the
journalism, not the compiler. Its documents have immutable versions, item
approvals reference exact article revisions, and rollback creates a new
version rather than restoring an old one.

The important boundary: approving a newsletter is **not** authorisation to
post it externally. That remains a separate Publishing approval. The study's
single "distribution" directorate blurs this; keeping them separate is what
stops one click from doing two irreversible things.

## The unmodelled capability: live and synthetic broadcast

The study describes continuous 24/7 streams assembled from published
articles and media (RTMP/HLS output, playlist scheduling, prime-time logic,
and breaking-news tickers that preempt a running stream). Nothing in the
target owns this.

It does not belong inside Publishing. Publishing's aggregate is a *discrete,
irreversible delivery of one approved revision*; a stream is a **continuous,
long-lived, preemptible** thing whose invariants are about schedule
continuity and interruption, not about exactly-once. Forcing it into
Publishing would break the one aggregate the platform most needs to keep
simple.

If it is built, it needs its own bounded context with roughly this shape:

- **Aggregates:** `BroadcastSchedule` (an ordered, time-boxed playlist),
  `StreamSession` (one running output with a lifecycle), `Interruption`
  (a preemption with a reason, an authoriser and a resume point).
- **Relationship:** customer of Publishing's approved-revision facts and of
  Media's scanned asset versions. It renders; it does not decide what is
  publishable.
- **Hard questions to answer first:** who authorises a preemption and under
  what step-up; what happens to the interrupted item; whether a stream is
  tenant-scoped output or a platform channel; and whether a long-running
  encoder fits the serverless runtime at all (it probably does not, which
  makes this a compute-model decision as much as a domain one).

Treat this as an ADR-shaped question, not a backlog item. Until that
decision exists, do not add stream fields to publication aggregates.
