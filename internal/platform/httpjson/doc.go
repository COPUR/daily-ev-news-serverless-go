// Package httpjson is the JSON side of every inbound HTTP adapter: the
// response headers, the bounded strict decode of a request body, the page
// limit read from a query string, and the one rendering of an error chain
// that is allowed into a log line (P-12, P-14, P-25).
//
// It exists because each bounded context's inbound adapter carried its own
// copy of these four things, and the copies drifted (structure review finding
// SR-2). Acquisition's copy rendered a logged cause as the stable codes of the
// typed errors in the chain and dropped the caller-controlled tail of the
// decoder's "json: unknown field" refusal; the other seven logged
// cause.Error(), so a field name the caller chose reached the warning log. A
// fix that lives in one copy never reaches the others, so the fix lives here.
//
// What stays in each context is what is that context's language: the closed
// set of problem codes and messages it answers with, and the statusFor that
// maps its own domain and application errors onto them. Nothing here chooses a
// status for a domain error or writes a response body; the package reads,
// writes and renders, and the context decides.
//
// It imports the standard library, the shared kernel and httpauth, whose
// refusal it knows how to render; it knows nothing about a bounded context, a
// route or a use case.
package httpjson
