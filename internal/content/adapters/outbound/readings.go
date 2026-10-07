package outbound

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/keygrammar"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Article readings (ADR-0034 decision 9): the in-memory repository and the
// file-backed audio store the harness composes. Both are stand-ins for the
// target's rows and objects, and both keep the two things that matter from
// that design — every key leads with the tenant and is rendered by the key
// grammar, and the bytes are inert and hashed.

// readingLabel is the child label a reading occupies under its article's
// partition: TENANT#…#ARTICLE#<id> / READING#<ard_…>.
const readingLabel keygrammar.Label = "READING"

// ReadingSortKey renders the sort key of one reading under its article.
func ReadingSortKey(id domain.ReadingId) (keygrammar.SortKey, error) {
	if id.IsZero() {
		return keygrammar.SortKey{}, &KeyError{detail: "a reading key needs a reading id"}
	}
	key, err := keygrammar.SortKeyOf(keygrammar.IdPart(readingLabel, id))
	if err != nil {
		return keygrammar.SortKey{}, keyFailure("a reading key could not be rendered", err)
	}
	return key, nil
}

// --- the repository ---------------------------------------------------------------

type readingRow struct {
	reading *domain.ArticleReading
	fences  sk.Epochs
	seq     uint64
}

// MemoryReadingRepository is the in-memory ReadingRepository. Rows are keyed by
// the article partition and the reading sort key, so a listing is a bounded
// walk of one partition and a reading of another tenant, or of another
// article, is not found rather than reachable.
type MemoryReadingRepository struct {
	mu   sync.Mutex
	rows map[string]readingRow
	seq  uint64
}

// NewMemoryReadingRepository builds an empty repository.
func NewMemoryReadingRepository() *MemoryReadingRepository {
	return &MemoryReadingRepository{rows: map[string]readingRow{}}
}

var _ application.ReadingRepository = (*MemoryReadingRepository)(nil)

func readingAddress(scope sk.DataScope, article domain.ArticleId, id domain.ReadingId) (string, string, error) {
	pk, err := ArticlePartitionKey(scope, article)
	if err != nil {
		return "", "", err
	}
	sortKey, err := ReadingSortKey(id)
	if err != nil {
		return "", "", err
	}
	return pk.String(), sortKey.String(), nil
}

// snapshot rebuilds a reading from its accessors, so the repository holds and
// hands out copies that share no pointer with the caller's aggregate. It is
// the record mapper of the target, applied in both directions.
func snapshot(r *domain.ArticleReading) (*domain.ArticleReading, error) {
	var rendering *domain.Rendering
	if rr, ok := r.Rendering(); ok {
		rendering = &rr
	}
	var decision *domain.ReadingDecision
	if d, ok := r.Decision(); ok {
		decision = &d
	}
	return domain.RestoreArticleReading(r.Scope(), r.Id(), r.ArticleId(), r.SourceRevision(), r.SourceContentHash(), r.Locale(),
		r.Script(), r.Settings(), r.ScriptBy(), rendering, decision, r.State(), r.Version(), r.CreatedAt(), r.UpdatedAt())
}

// Load returns the reading, or application.ErrReadingNotFound.
func (m *MemoryReadingRepository) Load(_ context.Context, scope sk.DataScope, article domain.ArticleId, id domain.ReadingId) (*domain.ArticleReading, error) {
	pk, sortKey, err := readingAddress(scope, article, id)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.rows[rowKey(pk, sortKey)]
	if !ok {
		return nil, application.ErrReadingNotFound
	}
	return snapshot(row.reading)
}

// Create stores a new reading under its article's partition.
func (m *MemoryReadingRepository) Create(_ context.Context, scope sk.DataScope, fences sk.Epochs, reading *domain.ArticleReading) error {
	if reading == nil {
		return &KeyError{detail: "no reading was given to store"}
	}
	if !reading.Scope().Equal(scope) {
		return ErrUnscoped
	}
	pk, sortKey, err := readingAddress(scope, reading.ArticleId(), reading.Id())
	if err != nil {
		return err
	}
	stored, err := snapshot(reading)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := rowKey(pk, sortKey)
	if _, exists := m.rows[key]; exists {
		return application.ErrAlreadyExists
	}
	m.seq++
	m.rows[key] = readingRow{reading: stored, fences: fences, seq: m.seq}
	return nil
}

// Save stores a changed reading if the stored version is the expected one.
func (m *MemoryReadingRepository) Save(_ context.Context, scope sk.DataScope, fences sk.Epochs, reading *domain.ArticleReading, expected domain.Version) error {
	if reading == nil {
		return &KeyError{detail: "no reading was given to store"}
	}
	if !reading.Scope().Equal(scope) {
		return ErrUnscoped
	}
	pk, sortKey, err := readingAddress(scope, reading.ArticleId(), reading.Id())
	if err != nil {
		return err
	}
	stored, err := snapshot(reading)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := rowKey(pk, sortKey)
	row, exists := m.rows[key]
	if !exists {
		return application.ErrReadingNotFound
	}
	if row.reading.Version() != expected {
		return application.ErrVersionConflict
	}
	m.rows[key] = readingRow{reading: stored, fences: fences, seq: row.seq}
	return nil
}

// ListByArticle walks the article's partition for reading rows, oldest first.
func (m *MemoryReadingRepository) ListByArticle(_ context.Context, scope sk.DataScope, article domain.ArticleId) ([]*domain.ArticleReading, error) {
	pk, err := ArticlePartitionKey(scope, article)
	if err != nil {
		return nil, err
	}
	prefix := pk.String() + "\x00" + string(readingLabel) + "#"
	m.mu.Lock()
	defer m.mu.Unlock()
	var rows []readingRow
	for key, row := range m.rows {
		if strings.HasPrefix(key, prefix) {
			rows = append(rows, row)
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].seq < rows[j].seq })
	out := make([]*domain.ArticleReading, 0, len(rows))
	for _, row := range rows {
		copied, err := snapshot(row.reading)
		if err != nil {
			return nil, err
		}
		out = append(out, copied)
	}
	return out, nil
}

// Fences returns the fences a reading was last written under, for a test.
func (m *MemoryReadingRepository) Fences(scope sk.DataScope, article domain.ArticleId, id domain.ReadingId) (sk.Epochs, bool) {
	pk, sortKey, err := readingAddress(scope, article, id)
	if err != nil {
		return sk.Epochs{}, false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	row, ok := m.rows[rowKey(pk, sortKey)]
	return row.fences, ok
}

// Keys returns every stored row key, for an isolation test to assert that each
// leads with its tenant.
func (m *MemoryReadingRepository) Keys() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	keys := make([]string, 0, len(m.rows))
	for key := range m.rows {
		keys = append(keys, strings.ReplaceAll(key, "\x00", " / "))
	}
	sort.Strings(keys)
	return keys
}

// --- the audio store ----------------------------------------------------------------

// FileAudioObjectStore keeps renderings on local disk under a directory per
// tenant, the harness stand-in for the Media object a rendering would be in
// the target. The bytes are written once under the hash that names them and
// re-hashed on every read; a body that no longer hashes to its name is refused.
// Nothing here opens, decodes or renders the audio (P-17).
//
//	<root>/<tenantId>/<readingId>/<digest>.bin
//	<root>/<tenantId>/<readingId>/<digest>.json   (media type, byte count)
type FileAudioObjectStore struct {
	root string
}

var _ application.AudioObjectStore = (*FileAudioObjectStore)(nil)

// AudioStoreError is a typed failure of the audio store, logged by its code.
type AudioStoreError struct {
	Code   string
	detail string
	cause  error
}

func (e *AudioStoreError) Error() string {
	if e.cause == nil {
		return e.Code + ": " + e.detail
	}
	return e.Code + ": " + e.detail + ": " + e.cause.Error()
}

// Is matches another AudioStoreError by code.
func (e *AudioStoreError) Is(target error) bool {
	other, ok := target.(*AudioStoreError)
	return ok && other.Code == e.Code
}

func (e *AudioStoreError) Unwrap() error { return e.cause }

// The store's failures.
var (
	ErrAudioUnsafeIdentifier = &AudioStoreError{Code: "audio_unsafe_identifier", detail: "an identifier that is not a single safe path segment"}
	ErrAudioHashMismatch     = &AudioStoreError{Code: "audio_hash_mismatch", detail: "the bytes do not hash to the name they are kept under"}
	ErrAudioTooLarge         = &AudioStoreError{Code: "audio_too_large", detail: "the rendering exceeds what the store keeps"}
)

// NewFileAudioObjectStore prepares the root directory.
func NewFileAudioObjectStore(root string) (*FileAudioObjectStore, error) {
	trimmed := strings.TrimSpace(root)
	if trimmed == "" {
		return nil, errors.New("content/outbound: an audio store needs a root directory")
	}
	if err := os.MkdirAll(trimmed, 0o700); err != nil {
		return nil, fmt.Errorf("content/outbound: audio root: %w", err)
	}
	return &FileAudioObjectStore{root: trimmed}, nil
}

type audioMeta struct {
	MediaType string `json:"mediaType"`
	ByteCount int    `json:"byteCount"`
	Hash      string `json:"hash"`
}

// pathFor renders the one directory and file stem a rendering may occupy,
// refusing anything that is not a single safe segment. The tenant directory is
// the tenant identifier itself, never the scope's log rendering; the platform
// scope has no directory here.
func (s *FileAudioObjectStore) pathFor(scope sk.DataScope, reading domain.ReadingId, hash sk.ContentHash) (string, error) {
	if scope.Validate() != nil {
		return "", ErrUnscoped
	}
	tenant, ok := scope.TenantId()
	if !ok {
		return "", ErrUnscoped
	}
	digest, found := strings.CutPrefix(hash.String(), "sha256:")
	if !found || digest == "" {
		return "", ErrAudioUnsafeIdentifier
	}
	for _, segment := range []string{tenant.String(), reading.String(), digest} {
		if !safePathSegment(segment) {
			return "", ErrAudioUnsafeIdentifier
		}
	}
	return filepath.Join(s.root, tenant.String(), reading.String(), digest), nil
}

func safePathSegment(value string) bool {
	if value == "" || value == "." || value == ".." {
		return false
	}
	if strings.ContainsAny(value, `/\:`) || strings.Contains(value, "..") {
		return false
	}
	return value == filepath.Base(value)
}

// Put writes the bytes under the hash that names them. The hash is recomputed
// here rather than taken on trust, so a rendering and its name cannot diverge
// through a caller's mistake. Writing the same bytes twice is a no-op.
func (s *FileAudioObjectStore) Put(_ context.Context, scope sk.DataScope, reading domain.ReadingId, hash sk.ContentHash, mediaType string, audio []byte) error {
	stem, err := s.pathFor(scope, reading, hash)
	if err != nil {
		return err
	}
	if len(audio) == 0 || len(audio) > domain.MaxAudioBytes {
		return ErrAudioTooLarge
	}
	if !sk.ContentHashOf(audio).Equal(hash) {
		return ErrAudioHashMismatch
	}
	typ, err := domain.ParseAudioMediaType(mediaType)
	if err != nil {
		return &AudioStoreError{Code: "audio_media_type", detail: "the media type is not one a rendering may declare", cause: err}
	}
	if err := os.MkdirAll(filepath.Dir(stem), 0o700); err != nil {
		return &AudioStoreError{Code: "audio_write_failed", detail: "the rendering's directory could not be made", cause: err}
	}
	meta, err := json.Marshal(audioMeta{MediaType: typ, ByteCount: len(audio), Hash: hash.String()})
	if err != nil {
		return &AudioStoreError{Code: "audio_write_failed", detail: "the rendering's metadata could not be encoded", cause: err}
	}
	// Write and rename, so a reader never sees half a rendering.
	for _, file := range []struct {
		path string
		body []byte
	}{{stem + ".bin", audio}, {stem + ".json", meta}} {
		temporary := file.path + ".partial"
		if err := os.WriteFile(temporary, file.body, 0o600); err != nil {
			return &AudioStoreError{Code: "audio_write_failed", detail: "the rendering could not be written", cause: err}
		}
		if err := os.Rename(temporary, file.path); err != nil {
			_ = os.Remove(temporary)
			return &AudioStoreError{Code: "audio_write_failed", detail: "the rendering could not be committed", cause: err}
		}
	}
	return nil
}

// Open reads the bytes back and re-checks them against the hash they are kept
// under. Nothing stored there in this scope is application.ErrNoRendering.
func (s *FileAudioObjectStore) Open(_ context.Context, scope sk.DataScope, reading domain.ReadingId, hash sk.ContentHash) (application.AudioObject, error) {
	stem, err := s.pathFor(scope, reading, hash)
	if err != nil {
		return application.AudioObject{}, err
	}
	rawMeta, err := os.ReadFile(stem + ".json")
	if errors.Is(err, os.ErrNotExist) {
		return application.AudioObject{}, application.ErrNoRendering
	}
	if err != nil {
		return application.AudioObject{}, &AudioStoreError{Code: "audio_read_failed", detail: "the rendering's metadata could not be read", cause: err}
	}
	var meta audioMeta
	if err := json.Unmarshal(rawMeta, &meta); err != nil {
		return application.AudioObject{}, &AudioStoreError{Code: "audio_read_failed", detail: "the rendering's metadata could not be decoded", cause: err}
	}
	audio, err := os.ReadFile(stem + ".bin")
	if errors.Is(err, os.ErrNotExist) {
		return application.AudioObject{}, application.ErrNoRendering
	}
	if err != nil {
		return application.AudioObject{}, &AudioStoreError{Code: "audio_read_failed", detail: "the rendering could not be read", cause: err}
	}
	if len(audio) > domain.MaxAudioBytes || !sk.ContentHashOf(audio).Equal(hash) || meta.Hash != hash.String() {
		return application.AudioObject{}, ErrAudioHashMismatch
	}
	typ, err := domain.ParseAudioMediaType(meta.MediaType)
	if err != nil {
		return application.AudioObject{}, &AudioStoreError{Code: "audio_media_type", detail: "the stored media type is not one a rendering may declare", cause: err}
	}
	return application.AudioObject{MediaType: typ, Bytes: audio}, nil
}
