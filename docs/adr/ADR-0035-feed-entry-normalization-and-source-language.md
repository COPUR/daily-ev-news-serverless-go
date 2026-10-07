# ADR-0035: Feed entry normalization: Content translates the collected bytes, and a source declares the language it publishes in

Status: Proposed

Date: 2026-10-07

## Context

The feed connector collects each RSS `<item>` or Atom `<entry>` as the raw
inner XML of the element, files those bytes in the raw item store, and records
a receipt carrying their hash (NEWS-005, ADR-0023). Content's normalizer
(`NormalizeRawItem`, ADR-0026) read only a `{headline, body, locale}` JSON
document. A connector-collected item therefore reached the relay as a pending
EVT-ACQ-001 fact whose delivery Content refused (`the collected item is not in
a shape this platform normalizes`). It stayed pending, which the [local
development runbook](../LOCAL_DEVELOPMENT.md) recorded as a known gap. Only
hand-fed items, already in the JSON shape, became drafts.

Three placements were open: the connector, a normalizer that understands feed
entries, or a new step between them. Each choice also has to say where an
article's language comes from. A feed entry rarely names one: RSS puts it on
the channel, which the connector does not keep with the item; Atom may carry
`xml:lang`; some feeds carry `dc:language` per item. Content accepts only `en`
and `tr`, and it has no default it could defend. A process-wide default would
be wrong in a Pool platform, where Tenant A collects Turkish sources and
Tenant B English ones through the same deployment.

NEWS-009 has read "owner undecided" in the [functional
requirements](../aws-serverless/NEWS_AGENT_FUNCTIONAL_REQUIREMENTS.md) section
7 and the [traceability](../aws-serverless/REQUIREMENTS_TRACEABILITY.md) row.
ADR-0026 already placed `NormalizeRawItem` in Content, and the output is a
Content aggregate. This record makes that placement explicit and closes the
shape gap.

The decisions this one sits inside are:

- P-14 (contracts between contexts), P-17 (untrusted bytes stay inert) and
  P-21.
- ADR-0022 (Content's value rules).
- ADR-0023 (Acquisition, the raw item store, EVT-ACQ-001).
- ADR-0026 decision 4: the fetched bytes are checked against the receipt's
  hash before anything is built from them.
- ADR-0033 (the console acts only through the routes).

## Decision

1. **Content owns normalization, including the translation of a feed entry.**
   Content's inbound raw item adapter is the anti-corruption layer at the
   EVT-ACQ-001 seam. It reads the stored bytes, verifies them against the
   receipt's hash, and only then translates them. A body that starts with `{`
   (after a byte order mark and whitespace) keeps the JSON path. Anything else
   is read as one RSS item or Atom entry
   (`internal/content/adapters/inbound/feedentry.go`). Acquisition is not
   changed to rewrite what it read. The receipt's hash stays evidence of
   exactly the bytes the connector received, and a translation done before
   the hash would make the hash evidence of the translation.

2. **The translation is a reading, never an interpretation.**
   - The decoder is `encoding/xml` in non-strict mode with HTML entities. It
     resolves no external entity and fetches nothing.
   - The headline is the entry's `title`, collapsed to one line.
   - The body prefers `content:encoded` or Atom `content` over `description`
     or `summary`. Markup is reduced to text. `script`, `style`, `noscript`,
     `iframe`, `object`, `template`, `svg` and `math` are dropped together
     with their content. Block elements become line breaks, and entities are
     resolved last.
   - A fragment over 1 MiB, a fragment without a title, or one whose text is
     empty after reduction is refused. A refused item stays pending under the
     at-least-once relay with its refusal listed. It is never turned into an
     article with invented content.

3. **A source declares the language it publishes in.** A private source policy
   may carry a BCP 47 `language`, set at registration. A platform source
   definition may carry one, and a subscription inherits it. The value is
   canonicalised: lower-case primary subtag, upper-case region, title-case
   script, at most 35 bytes. A malformed tag is refused as an invalid
   command. Declaring nothing is allowed and is recorded as nothing, never as
   a default.

4. **A run snapshots the language, and EVT-ACQ-001 carries it.**
   - `AcceptRun` fixes the language from the policy, falling back to the
     definition. A policy changed mid-run does not relabel items already
     accepted.
   - `RawItemAcceptedV1` gains an optional `locale` field. The field is
     additive and omitted when empty, so the contract stays `v1`, and a
     consumer that predates it reads the same fact it always did.

5. **Content resolves an article's language from the most specific claim.**
   - First the item's own: the JSON `locale`, then `xml:lang` on the title,
     content or summary, then the item's `dc:language`.
   - Next, the fact's `locale` (the source's declaration).
   - If neither exists, the item is refused with `ErrNoLanguage`.
   - A tag is reduced to its primary subtag (`tr-TR` becomes `tr`), and
     Content's own value rules then accept `en` or `tr` or refuse.
   - There is no process-wide or tenant-wide fallback.

6. **Tenancy is unchanged.** The language is a property of a tenant's own
   policy, or of a platform definition the tenant subscribed to. It travels
   inside the tenant's fact and is read by the same-tenant Content adapter,
   which still asserts the envelope's tenant against the admitted one
   (ADR-0026 decision 5).

What is left open:

- Detecting a language from text. That would be a model or heuristic output,
  and NEWS-008 holds that such output authorizes nothing, an article's
  language included.
- Locales beyond `en` and `tr`.
- A scrape or API connector's own shape. Those items keep the JSON path until
  their connectors exist.

## Consequences

### Positive

- A feed source registered, enabled and collected now yields DRAFT articles
  with recorded origins. The relay's pending count drains instead of holding
  refusals.
- The receipt hash keeps its meaning, so ADR-0026 decision 4 is untouched.
- Two tenants collecting in different languages through one deployment each
  get their own, and neither inherits the other's or a global default.

### Negative and accepted risks

- An HTML-to-text reduction is lossy. Tables, figures and links lose their
  structure. The article is a DRAFT a person reviews (P-23), and the original
  bytes stay in the raw item store.
- A source that declares the wrong language produces articles labelled
  wrongly. The declaration is an operator's assertion, shown on the inventory
  and the catalogue, and a person corrects it with a revision.
- Atom `type="xhtml"` content is read as text from its XML children, not as
  HTML, which is accurate for well-formed feeds and may drop stray markup.

### Alternatives considered

| Alternative | Why rejected or deferred |
| --- | --- |
| The connector stores JSON instead of the entry | The receipt would hash the connector's translation, not what the source served, which defeats NEWS-005 and ADR-0026 decision 4 |
| A new step between Acquisition and Content | A third owner for one translation, with its own store and contract, and no rule it would enforce that Content's adapter cannot |
| A process-wide default locale | Wrong for a Pool platform: one deployment serves tenants collecting in different languages, and a default silently mislabels whichever tenant it does not fit |
| Keep the RSS channel's language with each item in the connector | Changes the stored bytes for the same reason as the first row; the source's declaration carries the same information without touching them |

### Affected requirement, NFR and principle IDs

NEWS-005, NEWS-009, NEWS-008 (held: no detection), EVT-ACQ-001; P-14, P-17,
P-21, P-23.

### Enforcement

- **Domain and adapter tests.**
  - `internal/acquisition/domain/language_test.go` covers canonicalisation,
    refusals, the run snapshot and inheritance through a subscription.
  - `internal/acquisition/adapters/outbound/language_test.go`
    (`TestTenantIsolation*`): Tenant A's declaration travels from
    registration to the relayed fact, and Tenant B, with no declaration,
    gets none.
- **Translation tests.** `internal/content/adapters/inbound/feedentry_internal_test.go`
  covers RSS, Atom, xhtml, CDATA, dropped elements, entities and the refusals,
  plus the fuzz target `FuzzTranslateFeedEntry`.
- **Pipeline tests.** `test/pipeline/feed_test.go` reads a served TLS feed
  through the real connector, records the receipts, and checks:
  - two Turkish drafts with recorded origins;
  - an entry's own `xml:lang` overriding the source;
  - Tenant B's article invisible to Tenant A;
  - a source with no language refused with `ErrNoLanguage`.
- **Console tests.** `test/localconsole/stage_acquisition_language_test.go`
  covers the register form, the inventory, the catalogue and Tenant B's
  inventory.
- `make verify`.

### Ratified at

G0 reviews the record. The Acquisition and Content owners named in the
development plan's review table accept or amend it, and the raw item store's
S3 row (S3-09) owner confirms that the bytes at rest are unchanged.

## Related backlog items

NEWS-009 in [traceability](../aws-serverless/REQUIREMENTS_TRACEABILITY.md);
the known gap in the [local development runbook](../LOCAL_DEVELOPMENT.md);
ADR-0023, ADR-0026.
