package domain_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// TestADeclaredSourceDigestIsCheckedAgainstTheChunksActuallyRead closes N-37.
//
// The declared digest used to be a caller's word and nothing else: a fabricated
// one was accepted, and chunks from a different file could be loaded under it.
// This context never sees the file's bytes, but whatever parses a chunk does,
// so a chunk now carries the digest of the bytes it was read from and the
// import checks that they combine to the digest declared before any chunk
// arrived.
func TestADeclaredSourceDigestIsCheckedAgainstTheChunksActuallyRead(t *testing.T) {
	p := tenanttest.Paired(t)
	id := firstImport(t)
	vendor := reference(t, "Acme Charging")

	chunkOne := sk.ContentHashOf([]byte("chunk one raw bytes"))
	chunkTwo := sk.ContentHashOf([]byte("chunk two raw bytes"))
	declared := domain.SourceDigestOf([]domain.ChunkDigest{
		{Number: 1, Digest: chunkOne},
		{Number: 2, Digest: chunkTwo},
	})

	read := func(t *testing.T, imp *domain.CatalogImport, number uint32, digest sk.ContentHash) {
		t.Helper()
		if _, err := imp.ReadChunk(number, []domain.CatalogProduct{
			product(t, "EV-000"+string(rune('0'+number)), "Wallbox", "Chargers", id, number),
		}, digest, t0); err != nil {
			t.Fatalf("chunk %d: %v", number, err)
		}
	}

	t.Run("chunks that combine to the declared digest validate", func(t *testing.T) {
		imp, _, err := domain.RequestImport(p.A.Scope, id, declared, vendor, 2, "ops-7", t0)
		if err != nil {
			t.Fatalf("RequestImport: %v", err)
		}
		read(t, imp, 1, chunkOne)
		read(t, imp, 2, chunkTwo)
		if _, err := imp.MarkValidated(t0); err != nil {
			t.Fatalf("the declared digest should have been satisfied: %v", err)
		}
	})

	t.Run("a fabricated digest cannot be validated", func(t *testing.T) {
		fabricated, err := sk.ParseContentHash("sha256:" + strings.Repeat("a", 64))
		if err != nil {
			t.Fatalf("ParseContentHash: %v", err)
		}
		imp, _, err := domain.RequestImport(p.A.Scope, id, fabricated, vendor, 2, "ops-7", t0)
		if err != nil {
			t.Fatalf("RequestImport: %v", err)
		}
		read(t, imp, 1, chunkOne)
		read(t, imp, 2, chunkTwo)
		_, err = imp.MarkValidated(t0)
		if err == nil {
			t.Fatal("a digest naming a file nobody read was accepted")
		}
		var typed *domain.Error
		if !errors.As(err, &typed) || typed.Code != domain.CodeSourceMismatch {
			t.Fatalf("expected %s, got %v", domain.CodeSourceMismatch, err)
		}
	})

	t.Run("chunks from a different file cannot be loaded under a declared digest", func(t *testing.T) {
		imp, _, err := domain.RequestImport(p.A.Scope, id, declared, vendor, 2, "ops-7", t0)
		if err != nil {
			t.Fatalf("RequestImport: %v", err)
		}
		read(t, imp, 1, chunkOne)
		read(t, imp, 2, sk.ContentHashOf([]byte("a different file's second chunk")))
		if _, err := imp.MarkValidated(t0); err == nil {
			t.Fatal("a second file's chunk was accepted under the first file's declared digest")
		}
	})

	t.Run("the order of the chunks is part of what was declared", func(t *testing.T) {
		swapped := domain.SourceDigestOf([]domain.ChunkDigest{
			{Number: 1, Digest: chunkTwo},
			{Number: 2, Digest: chunkOne},
		})
		if swapped.Equal(declared) {
			t.Fatal("two orderings produced one digest, so the combination ignores order")
		}
	})

	t.Run("a chunk arrives with the digest of what was read", func(t *testing.T) {
		imp, _, err := domain.RequestImport(p.A.Scope, id, declared, vendor, 2, "ops-7", t0)
		if err != nil {
			t.Fatalf("RequestImport: %v", err)
		}
		if _, err := imp.ReadChunk(1, nil, sk.ContentHash{}, t0); err == nil {
			t.Fatal("a chunk with no digest was accepted; then nothing binds it to a file")
		}
	})

	t.Run("an import stored as validated is re-checked against its chunks", func(t *testing.T) {
		chunks := []domain.Chunk{
			domain.RehydrateChunk(1, nil, chunkOne, true, ""),
			domain.RehydrateChunk(2, nil, sk.ContentHashOf([]byte("swapped in storage")), true, ""),
		}
		_, err := domain.RehydrateImport(p.A.Scope, id, declared, vendor, domain.StateValidated,
			2, chunks, "", domain.ImportId{}, "ops-7", 4, t0, t0)
		if err == nil {
			t.Fatal("storage was trusted to have kept the declared digest true")
		}
	})
}
