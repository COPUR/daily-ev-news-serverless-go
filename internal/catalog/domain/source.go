package domain

import (
	"strconv"
	"strings"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// ChunkDigest is one part of a file and the digest of the bytes it was read
// from. It is what lets this context check a claim about a file it never sees.
type ChunkDigest struct {
	Number uint32
	Digest sk.ContentHash
}

// SourceDigestOf combines a file's chunk digests into the digest that names the
// file as a whole.
//
// This is the rule a caller must follow to compute the digest it declares, so
// it is stated exactly: the digests are taken in ascending chunk order and
// rendered one per line as "<number>:<digest>\n", and the whole is hashed. A
// caller chunks the file to send it, so it has every part this needs.
//
// Combining rather than hashing the whole file is what makes the claim
// checkable incrementally. Each part commits to its own bytes, the commitment
// is made before any part arrives, and nothing can be swapped afterwards
// without changing the total. Order is inside the digest because two files with
// the same parts in a different order are two different files.
func SourceDigestOf(chunks []ChunkDigest) sk.ContentHash {
	ordered := append([]ChunkDigest{}, chunks...)
	for i := 1; i < len(ordered); i++ {
		for j := i; j > 0 && ordered[j].Number < ordered[j-1].Number; j-- {
			ordered[j], ordered[j-1] = ordered[j-1], ordered[j]
		}
	}
	var b strings.Builder
	for _, c := range ordered {
		b.WriteString(strconv.FormatUint(uint64(c.Number), 10))
		b.WriteByte(':')
		b.WriteString(c.Digest.String())
		b.WriteByte('\n')
	}
	return sk.ContentHashOf([]byte(b.String()))
}
