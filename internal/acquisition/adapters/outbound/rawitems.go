package outbound

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// FileRawItemStore keeps collected bodies on local disk, one file per item,
// under a directory per tenant.
//
// It is the local stand-in for the S3-09 quarantine prefix, and the two things
// it copies from that design are the two that matter. First, the bytes are
// filed under the tenant that collected them and nothing reads across that
// boundary: the tenant's partition is a directory, and an identifier that
// could climb out of one is refused rather than cleaned up. Second, the bytes
// are inert. They are written, hashed and read back as bytes; this package
// never interprets them, never executes them, and never lets a stored media
// type become a licence to render them (P-13).
//
// What it is not: the target store. S3-09 adds object-level validation, a
// separate reader role, versioning and a retention policy, and no S3 or DATA
// row is allocated for this yet. A file tree has none of that, which is why
// this type names itself after the filesystem rather than after the prefix.
//
// The layout is deliberately boring, because a body is addressed and never
// scanned:
//
//	<root>/<tenantId>/<rawItemId>.json
type FileRawItemStore struct {
	root string
}

var _ application.RawItemStore = (*FileRawItemStore)(nil)

// ErrUnsafeIdentifier refuses an identifier that would not stay inside its
// tenant's directory. The identifier grammars already forbid a separator, so
// reaching this is a defect on the calling side rather than a user's input —
// which is exactly why it refuses instead of sanitising.
var ErrUnsafeIdentifier = application.NewRawItemStoreError(application.RawItemUnsafeIdentifier, nil)

// NewFileRawItemStore prepares the root directory.
func NewFileRawItemStore(root string) (*FileRawItemStore, error) {
	trimmed := strings.TrimSpace(root)
	if trimmed == "" {
		return nil, errors.New("acquisition/outbound: a raw item store needs a root directory")
	}
	if err := os.MkdirAll(trimmed, 0o700); err != nil {
		return nil, fmt.Errorf("acquisition/outbound: raw item root: %w", err)
	}
	return &FileRawItemStore{root: trimmed}, nil
}

// storedItem is the on-disk shape. The body is a []byte, which encoding/json
// writes as base64, so a file is valid JSON whatever the bytes were and
// nothing has to guess at an encoding when reading it back.
type storedItem struct {
	ContentHash string `json:"contentHash"`
	MediaType   string `json:"mediaType"`
	Body        []byte `json:"body"`
}

// Put writes one body under the tenant's directory.
//
// Every failure past the scope check is an application.RawItemStoreError. A
// filesystem error names the path it failed on, and the path carries the
// tenant and the raw item id, so it is kept as the cause and never rendered.
//
// The hash is recomputed here rather than taken on trust. The caller has
// already hashed the bytes to build the receipt; doing it again costs one pass
// and means a body and a receipt cannot diverge through a caller's mistake.
func (s *FileRawItemStore) Put(_ context.Context, scope sk.DataScope, id domain.RawItemId, item application.RawItem) error {
	path, err := s.pathFor(scope, id)
	if err != nil {
		return err
	}
	computed := sk.ContentHashOf(item.Body)
	if !item.ContentHash.IsZero() && !item.ContentHash.Equal(computed) {
		return application.ErrRawItemHashMismatch
	}
	encoded, err := json.Marshal(storedItem{
		ContentHash: computed.String(),
		MediaType:   item.MediaType,
		Body:        item.Body,
	})
	if err != nil {
		return application.NewRawItemStoreError(application.RawItemWriteFailed, err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return application.NewRawItemStoreError(application.RawItemWriteFailed, err)
	}
	// Write and rename, so a reader never sees half a body and an interrupted
	// write leaves the previous one intact.
	temporary := path + ".partial"
	if err := os.WriteFile(temporary, encoded, 0o600); err != nil {
		return application.NewRawItemStoreError(application.RawItemWriteFailed, err)
	}
	if err := os.Rename(temporary, path); err != nil {
		_ = os.Remove(temporary)
		return application.NewRawItemStoreError(application.RawItemWriteFailed, err)
	}
	return nil
}

// Get reads one body back and checks it against the hash it was stored with.
// A body that no longer hashes to its recorded value is refused: it is not the
// body its receipt is evidence for, and returning it would quietly break the
// chain between the two.
func (s *FileRawItemStore) Get(_ context.Context, scope sk.DataScope, id domain.RawItemId) (application.RawItem, error) {
	path, err := s.pathFor(scope, id)
	if err != nil {
		return application.RawItem{}, err
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return application.RawItem{}, notFound("raw item body")
	}
	if err != nil {
		return application.RawItem{}, application.NewRawItemStoreError(application.RawItemReadFailed, err)
	}
	var stored storedItem
	if err := json.Unmarshal(raw, &stored); err != nil {
		return application.RawItem{}, application.NewRawItemStoreError(application.RawItemUnreadable, err)
	}
	recorded, err := sk.ParseContentHash(stored.ContentHash)
	if err != nil {
		return application.RawItem{}, application.NewRawItemStoreError(application.RawItemUnreadable, err)
	}
	if !recorded.Equal(sk.ContentHashOf(stored.Body)) {
		return application.RawItem{}, application.ErrRawItemHashMismatch
	}
	return application.RawItem{ContentHash: recorded, MediaType: stored.MediaType, Body: stored.Body}, nil
}

// pathFor renders the one path an item may occupy, refusing anything that is
// not a single safe segment at either level. The tenant directory is the
// tenant identifier itself: a directory is not a table key, so it is not
// rendered through the key grammar, and it is never read from the scope's log
// rendering. The platform scope has no directory here.
func (s *FileRawItemStore) pathFor(scope sk.DataScope, id domain.RawItemId) (string, error) {
	if scope.Validate() != nil {
		return "", ErrUnscoped
	}
	tenant, err := tenantOf(scope)
	if err != nil {
		return "", err
	}
	partition := tenant.String()
	if !safeSegment(partition) || !safeSegment(id.String()) {
		return "", ErrUnsafeIdentifier
	}
	return filepath.Join(s.root, partition, id.String()+".json"), nil
}

// safeSegment reports whether a value is one path segment that cannot climb
// out of its directory on any platform this runs on.
func safeSegment(value string) bool {
	if value == "" || value == "." || value == ".." {
		return false
	}
	if strings.ContainsAny(value, `/\:`) || strings.Contains(value, "..") {
		return false
	}
	return value == filepath.Base(value)
}
