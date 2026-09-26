// Package cursor seals a listing's page cursor into an opaque, signed token and
// opens it again, bound to the admitted scope and to the query it pages.
//
// Status: Proposed. It is written under the owner's implementation exception
// (ADR-0021, docs/gates/G0.md) and has authority over nothing. It is the data
// key design plan's slice DKP-17 (backlog DKB-12) and answers NFR-CAP-009's
// "opaque signed cursor": an unsigned or caller-forgeable cursor is a
// violation of that requirement.
//
// # Why a cursor is sealed
//
// An outbound adapter pages with a sort key. Handed to a caller as it is, the
// key is a statement of the table layout, and a caller who edits it chooses
// where the next query starts. The partition is still built by the server from
// the admitted scope, so an edited key never crossed a tenant, but it could
// start a page anywhere inside the caller's own partition and it told every
// client how keys are spelled. A sealed cursor is the adapter's own key, with
// a MAC the caller cannot compute, carried in a token the caller can only hand
// back.
//
// # What a token binds
//
// The MAC is HMAC-SHA256 over a domain-separation label, the token version,
// the signing key's id, the admitted DataScope (its kind and its tenant), the
// Binding (the listing it pages and every caller-chosen filter that selects
// the rows) and the inner cursor, each length-prefixed so no two inputs share
// an encoding. So a cursor issued to Tenant A fails under Tenant B, and one
// issued for state DRAFT fails for state PUBLISHED, even though the inner key
// alone would be accepted by the adapter in both places.
//
// # Token format, version 1
//
//	token = base64url-nopad( 0x01 | len(keyId) | keyId | inner | mac[32] )
//
// The key id is 1..32 bytes of [a-z0-9-]; the inner cursor is 1..MaxInnerBytes
// bytes; the whole token is at most MaxTokenLength characters. A token is
// accepted only in its canonical encoding, so no two strings open to the same
// cursor. The inner cursor is encoded, not encrypted: signing makes it
// unforgeable, and a caller who decodes one sees a sort key it can do nothing
// with.
//
// # Keys and rotation
//
// Keys come from a KeyRing port: one signing key, and the keys a cursor may
// still be verified with (the signing key and any previous keys not yet
// retired). A token carries the id of the key that signed it, so a ring can
// rotate without invalidating every open listing, and retiring a key refuses
// every cursor it signed. The one implementation here, StaticKeyRing, is
// filled by a composition root: tests use a fixed key, and development roots
// read LoadDevelopmentKeyRing's environment variables, which are never
// committed. LoadDevelopmentKeyRing refuses to run in a deployed runtime, so a
// Lambda function cannot start on a key from its environment; the Secrets
// Manager key ring that a deployed runtime needs is future work and is not
// written here.
//
// # Errors
//
// Every failure is a typed *Error with a stable Code. No error carries the
// token, the inner cursor, a filter value or key material, and a Key never
// renders its material through fmt or log/slog. A caller maps every Open
// failure onto its context's single invalid-request refusal: whether a cursor
// was forged, truncated, re-keyed or presented under another tenant is not the
// caller's business.
package cursor
