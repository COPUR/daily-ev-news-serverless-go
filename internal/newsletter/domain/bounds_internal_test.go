package domain

import (
	"errors"
	"strings"
	"testing"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// The item-list byte bound cannot be reached through NewItemRef today: fifty
// references of at most MaxItemFieldBytes each render far below it. It is
// tested here, below the grammar, because it is the bound the stored version's
// size budget relies on if the article id grammar ever widens.
func TestTheItemListByteBoundIsEnforcedBelowTheGrammar(t *testing.T) {
	by := Authorship{actor: "editor-7"}
	hash := sk.ContentHashOf([]byte("body"))
	at := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

	// Each reference renders len(id) + len("1") + 1 bytes.
	build := func(total int) []ItemRef {
		per := total / MaxItemsPerVersion
		items := make([]ItemRef, 0, MaxItemsPerVersion)
		used := 0
		for i := 0; i < MaxItemsPerVersion; i++ {
			size := per
			if i == MaxItemsPerVersion-1 {
				size = total - used
			}
			id := string(rune('a'+i%26)) + string(rune('a'+i/26)) + strings.Repeat("x", size-4)
			items = append(items, ItemRef{articleId: id, revision: 1})
			used += size
		}
		return items
	}

	atBound := build(MaxItemsBytes)
	if got := renderedItemsBytes(atBound); got != MaxItemsBytes {
		t.Fatalf("the fixture renders %d bytes, want exactly %d", got, MaxItemsBytes)
	}
	if _, err := NewVersion(1, hash, atBound, by, 0, at); err != nil {
		t.Errorf("an item list at the byte bound was refused: %v", err)
	}
	beyond := build(MaxItemsBytes + 1)
	if _, err := NewVersion(1, hash, beyond, by, 0, at); !errors.Is(err, ErrInvalidItem) {
		t.Errorf("an item list one byte beyond the bound was accepted: %v", err)
	}
}
