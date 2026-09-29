package httpjson

// limitCeiling is the largest page limit PageLimit answers. It is far above
// any use case's own maximum, which is what actually bounds a page; it exists
// so that parsing a caller's digits never overflows.
const limitCeiling = 1_000_000

// PageLimit reads a listing's limit query parameter. A value made only of
// ASCII decimal digits is answered as its number, saturated at a ceiling far
// above any page size; anything else — empty, signed, spaced, fractional or
// not a number — is 0, which every use case reads as "the default page".
//
// A limit is clamped by the use case, never refused here: a client that sends
// nonsense gets a page, because a refusal would tell it nothing it can act on.
func PageLimit(raw string) int {
	n := 0
	for i := range len(raw) {
		c := raw[i]
		if c < '0' || c > '9' {
			return 0
		}
		if n <= limitCeiling {
			n = n*10 + int(c-'0')
		}
	}
	return min(n, limitCeiling)
}
