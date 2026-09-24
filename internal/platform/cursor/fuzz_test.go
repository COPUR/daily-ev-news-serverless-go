package cursor_test

import (
	"bytes"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// FuzzOpenNeverPanicsNorAcceptsAMutation feeds Open arbitrary tokens and
// single-character mutations of a genuine one. Open must never panic; it may
// accept only the genuine token, and only return the inner cursor that token
// was sealed with.
func FuzzOpenNeverPanicsNorAcceptsAMutation(f *testing.F) {
	p := tenanttest.Paired(f)
	s := sealer(f, ring(f, fixedKey(f, "k1", "one")))
	genuine := mustSeal(f, s, p.A.Scope, drafts, inner)

	// The seed corpus lives here and grows by every input a failure finds.
	f.Add(genuine, 0, byte('A'))
	f.Add(genuine, len(genuine)-1, byte('B'))
	f.Add(genuine[:len(genuine)-1], 3, byte('_'))
	f.Add("", 0, byte(0))
	f.Add("AQ", 1, byte('-'))
	f.Add(string(inner), 5, byte('#'))
	f.Add(genuine+"\n", 2, byte('\n'))

	f.Fuzz(func(t *testing.T, candidate string, at int, replacement byte) {
		if got, err := s.Open(p.A.Scope, drafts, candidate); err == nil {
			if candidate != genuine || !bytes.Equal(got, inner) {
				t.Fatalf("a token other than the genuine one opened")
			}
		}
		if at < 0 {
			at = -at
		}
		i := at % len(genuine)
		if genuine[i] == replacement {
			return
		}
		mutated := genuine[:i] + string([]byte{replacement}) + genuine[i+1:]
		if _, err := s.Open(p.A.Scope, drafts, mutated); err == nil {
			t.Fatalf("a token mutated at %d opened", i)
		}
		// Under the other tenant even the genuine token must not open.
		if _, err := s.Open(p.B.Scope, drafts, genuine); err == nil {
			t.Fatal("the genuine token opened under tenant B")
		}
	})
}
