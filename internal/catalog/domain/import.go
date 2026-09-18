package domain

import (
	"sort"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Chunk is one part of an import file, and whether it has been checked.
//
// An import is chunked because a vendor file is large and a partial read is
// normal. What is not normal is a partial read becoming visible, which is what
// the completeness rule below prevents.
type Chunk struct {
	number    uint32
	products  []CatalogProduct
	digest    sk.ContentHash
	validated bool
	problem   string
}

func (c Chunk) Number() uint32         { return c.number }
func (c Chunk) Digest() sk.ContentHash { return c.digest }
func (c Chunk) Validated() bool        { return c.validated }
func (c Chunk) Problem() string        { return c.problem }
func (c Chunk) ProductCount() int      { return len(c.products) }

// Products returns a copy, so a caller cannot add a product to a chunk that has
// already been checked.
func (c Chunk) Products() []CatalogProduct { return append([]CatalogProduct{}, c.products...) }

// RehydrateChunk rebuilds a stored chunk. It takes what storage holds without
// re-deciding it: whether the file was complete and well formed is re-checked
// by the import as a whole, which is where that question belongs.
func RehydrateChunk(number uint32, products []CatalogProduct, digest sk.ContentHash, validated bool, problem string) Chunk {
	return Chunk{
		number: number, products: append([]CatalogProduct{}, products...),
		digest: digest, validated: validated, problem: problem,
	}
}

// CatalogImport is one attempt to load a vendor's product file.
//
// Its identity for idempotency purposes is the hash of the source file, not the
// import id: the same bytes offered twice is the same import, however many
// times a caller retries.
type CatalogImport struct {
	scope       sk.DataScope
	id          ImportId
	sourceHash  sk.ContentHash
	vendor      Reference
	state       ImportState
	chunkCount  uint32
	chunks      map[uint32]Chunk
	reason      string
	supersedes  ImportId
	requestedBy string
	version     uint64
	requestedAt time.Time
	updatedAt   time.Time
}

// RequestImport records a vendor file offered for loading.
//
// The chunk count is declared up front. Without it "every chunk has been
// checked" is unanswerable: a file that stopped early would look complete.
func RequestImport(scope sk.DataScope, id ImportId, sourceHash sk.ContentHash, vendor Reference, chunkCount uint32, requestedBy string, now time.Time) (*CatalogImport, []Event, error) {
	if err := requireTenantScope(scope); err != nil {
		return nil, nil, err
	}
	if id.IsZero() {
		return nil, nil, newError(CodeInvalidId, "an import needs an id")
	}
	if sourceHash.IsZero() {
		return nil, nil, newError(CodeInvalidSource,
			"an import records the hash of exactly the file offered; it is both the provenance and what makes a retry the same import")
	}
	if vendor.IsZero() {
		return nil, nil, newError(CodeInvalidSource, "an import names the vendor whose file it is")
	}
	if chunkCount == 0 || chunkCount > MaxChunksPerImport {
		return nil, nil, newError(CodeChunkOutOfRange,
			"an import declares between 1 and %d chunks, so completeness is answerable", MaxChunksPerImport)
	}
	if requestedBy == "" {
		return nil, nil, newError(CodeInvalidActor, "an import names who asked for it")
	}
	at := now.UTC()
	i := &CatalogImport{
		scope: scope, id: id, sourceHash: sourceHash, vendor: vendor,
		state: StateReceived, chunkCount: chunkCount, chunks: map[uint32]Chunk{},
		requestedBy: requestedBy, version: 1, requestedAt: at, updatedAt: at,
	}
	return i, []Event{ImportRequested{
		eventBase: i.base(EventImportRequested, at),
		Vendor:    vendor.String(), SourceHash: sourceHash.String(),
		ChunkCount: chunkCount, RequestedBy: requestedBy,
	}}, nil
}

// RehydrateImport rebuilds an import from storage, re-checking what the
// constructor guaranteed.
func RehydrateImport(
	scope sk.DataScope, id ImportId, sourceHash sk.ContentHash, vendor Reference, state ImportState,
	chunkCount uint32, chunks []Chunk, reason string, supersedes ImportId, requestedBy string,
	version uint64, requestedAt, updatedAt time.Time,
) (*CatalogImport, error) {
	if err := requireTenantScope(scope); err != nil {
		return nil, err
	}
	if id.IsZero() || sourceHash.IsZero() || vendor.IsZero() || requestedBy == "" {
		return nil, newError(CodeInvalidId, "a stored import is incomplete")
	}
	if _, err := ParseImportState(string(state)); err != nil {
		return nil, err
	}
	if version == 0 {
		return nil, newError(CodeVersionConflict, "a stored import has a version")
	}
	if chunkCount == 0 || chunkCount > MaxChunksPerImport {
		return nil, newError(CodeChunkOutOfRange, "a stored import declares a chunk count within bounds")
	}
	byNumber := make(map[uint32]Chunk, len(chunks))
	for _, c := range chunks {
		if c.number == 0 || c.number > chunkCount {
			return nil, newError(CodeChunkOutOfRange, "a stored chunk is outside the declared range")
		}
		if _, twice := byNumber[c.number]; twice {
			return nil, newError(CodeDuplicateChunk, "a stored import holds one chunk twice")
		}
		byNumber[c.number] = c
	}
	if state == StateRejected && reason == "" {
		return nil, newError(CodeInvalidReason, "a rejected import records why")
	}
	i := &CatalogImport{
		scope: scope, id: id, sourceHash: sourceHash, vendor: vendor, state: state,
		chunkCount: chunkCount, chunks: byNumber, reason: reason, supersedes: supersedes,
		requestedBy: requestedBy, version: version,
		requestedAt: requestedAt.UTC(), updatedAt: updatedAt.UTC(),
	}
	// A stored import that claims to be validated or activated must still be
	// complete. Storage is not trusted to have kept it so.
	if state == StateValidated || state == StateActivated {
		if err := i.requireComplete(); err != nil {
			return nil, err
		}
	}
	return i, nil
}

func (i *CatalogImport) Scope() sk.DataScope        { return i.scope }
func (i *CatalogImport) Id() ImportId               { return i.id }
func (i *CatalogImport) SourceHash() sk.ContentHash { return i.sourceHash }
func (i *CatalogImport) Vendor() Reference          { return i.vendor }
func (i *CatalogImport) State() ImportState         { return i.state }
func (i *CatalogImport) ChunkCount() uint32         { return i.chunkCount }
func (i *CatalogImport) Reason() string             { return i.reason }
func (i *CatalogImport) Supersedes() ImportId       { return i.supersedes }
func (i *CatalogImport) RequestedBy() string        { return i.requestedBy }
func (i *CatalogImport) Version() uint64            { return i.version }
func (i *CatalogImport) RequestedAt() time.Time     { return i.requestedAt }
func (i *CatalogImport) UpdatedAt() time.Time       { return i.updatedAt }

// Chunks returns a copy of the chunks read so far, in order.
func (i *CatalogImport) Chunks() []Chunk {
	out := make([]Chunk, 0, len(i.chunks))
	for _, c := range i.chunks {
		out = append(out, c)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].number < out[b].number })
	return out
}

// Products returns every product this import states, in chunk order.
func (i *CatalogImport) Products() []CatalogProduct {
	out := make([]CatalogProduct, 0)
	for _, c := range i.Chunks() {
		out = append(out, c.products...)
	}
	return out
}

// ProductCount is how many products this import states.
func (i *CatalogImport) ProductCount() int {
	total := 0
	for _, c := range i.chunks {
		total += len(c.products)
	}
	return total
}

// ReadChunk records one part of the file as read and checked.
//
// A chunk is accepted once. Re-reading one would let a second attempt change
// what an earlier validation approved, which is the same defect as editing an
// activated version, one step earlier.
func (i *CatalogImport) ReadChunk(number uint32, products []CatalogProduct, digest sk.ContentHash, now time.Time) ([]Event, error) {
	if i.state != StateReceived && i.state != StateValidating {
		return nil, newError(CodeIllegalTransition, "an import in %s takes no more chunks", i.state)
	}
	if number == 0 || number > i.chunkCount {
		return nil, newError(CodeChunkOutOfRange,
			"this import declared %d chunks; a chunk outside that range is a different file", i.chunkCount)
	}
	if _, twice := i.chunks[number]; twice {
		return nil, newError(CodeDuplicateChunk,
			"chunk %d has already been read; re-reading it would change what an earlier check approved", number)
	}
	if digest.IsZero() {
		return nil, newError(CodeInvalidChunk,
			"a chunk carries the digest of the bytes it was read from; without it nothing ties this import to a file")
	}
	if len(products) > MaxProductsPerChunk {
		return nil, newError(CodeInvalidChunk, "a chunk holds at most %d products", MaxProductsPerChunk)
	}
	seen := make(map[string]struct{}, len(products))
	for _, p := range products {
		if p.IsZero() {
			return nil, newError(CodeInvalidProduct, "a chunk holds no unset product")
		}
		if !p.ImportId().Equal(i.id) {
			return nil, newError(CodeInvalidProduct, "a chunk holds only products stated by this import")
		}
		if p.Chunk() != number {
			return nil, newError(CodeInvalidProduct, "a product names a different chunk than the one it arrived in")
		}
		if _, twice := seen[p.Id().String()]; twice {
			return nil, newError(CodeDuplicateProduct, "one chunk states the same product twice")
		}
		seen[p.Id().String()] = struct{}{}
	}

	if i.state == StateReceived {
		if err := CheckTransition(i.state, StateValidating); err != nil {
			return nil, err
		}
		i.state = StateValidating
	}
	i.chunks[number] = Chunk{number: number, products: append([]CatalogProduct{}, products...), digest: digest, validated: true}
	i.touch(now)
	return []Event{ChunkRead{
		eventBase: i.base(EventChunkRead, i.updatedAt),
		Chunk:     number, ProductCount: len(products), Remaining: i.remaining(),
	}}, nil
}

// FailChunk records a chunk that could not be read, with the problem.
//
// It is recorded rather than dropped so that "why did this import never
// validate" is answerable from the import itself.
func (i *CatalogImport) FailChunk(number uint32, problem string, now time.Time) ([]Event, error) {
	if i.state != StateReceived && i.state != StateValidating {
		return nil, newError(CodeIllegalTransition, "an import in %s takes no more chunks", i.state)
	}
	if number == 0 || number > i.chunkCount {
		return nil, newError(CodeChunkOutOfRange, "a chunk outside the declared range is a different file")
	}
	if problem == "" {
		return nil, newError(CodeInvalidReason, "a chunk that could not be read records the problem")
	}
	if _, twice := i.chunks[number]; twice {
		return nil, newError(CodeDuplicateChunk, "chunk %d has already been accounted for", number)
	}
	if i.state == StateReceived {
		i.state = StateValidating
	}
	i.chunks[number] = Chunk{number: number, validated: false, problem: problem}
	i.touch(now)
	return []Event{ChunkFailed{
		eventBase: i.base(EventChunkFailed, i.updatedAt),
		Chunk:     number, Problem: problem,
	}}, nil
}

// MarkValidated declares the file complete and well formed.
//
// This is the rule the whole context exists for: nothing becomes visible until
// every declared chunk has been read and checked. A missing chunk and a failed
// chunk both refuse here, which is why a partial file cannot be activated.
func (i *CatalogImport) MarkValidated(now time.Time) ([]Event, error) {
	if err := CheckTransition(i.state, StateValidated); err != nil {
		return nil, err
	}
	if err := i.requireComplete(); err != nil {
		return nil, err
	}
	i.state = StateValidated
	i.touch(now)
	return []Event{ImportValidated{
		eventBase:    i.base(EventImportValidated, i.updatedAt),
		ProductCount: i.ProductCount(), ChunkCount: i.chunkCount,
	}}, nil
}

// Reject stops an import for a recorded reason.
func (i *CatalogImport) Reject(reason string, now time.Time) ([]Event, error) {
	if err := CheckTransition(i.state, StateRejected); err != nil {
		return nil, err
	}
	if reason == "" {
		return nil, newError(CodeInvalidReason, "a rejected import records why")
	}
	i.reason = reason
	i.state = StateRejected
	i.touch(now)
	return []Event{ImportRejected{
		eventBase: i.base(EventImportRejected, i.updatedAt), Reason: reason,
	}}, nil
}

// markActivated is called by the catalogue when this import becomes the active
// version. It is unexported because activation is the catalogue's decision: an
// import that could activate itself would make the pointer switch two writes.
func (i *CatalogImport) markActivated(now time.Time) error {
	if err := CheckTransition(i.state, StateActivated); err != nil {
		return err
	}
	if err := i.requireComplete(); err != nil {
		return err
	}
	i.state = StateActivated
	i.touch(now)
	return nil
}

// DerivedFrom records that this import supersedes an earlier one, which is what
// a reclassification is.
func (i *CatalogImport) DerivedFrom(previous ImportId) error {
	if i.state != StateReceived && i.state != StateValidating {
		return newError(CodeIllegalTransition, "an import in %s cannot change what it supersedes", i.state)
	}
	if previous.Equal(i.id) {
		return newError(CodeInvalidId, "an import cannot supersede itself")
	}
	i.supersedes = previous
	return nil
}

// requireComplete is the completeness rule, in one place so every caller that
// needs it gets the same answer.
func (i *CatalogImport) requireComplete() error {
	if uint32(len(i.chunks)) != i.chunkCount {
		return newError(CodeValidationIncomplete,
			"%d of %d declared chunks have been read; a partial file is not a catalogue",
			len(i.chunks), i.chunkCount)
	}
	for _, c := range i.Chunks() {
		if !c.validated {
			return newError(CodeValidationIncomplete,
				"chunk %d did not pass its check, so this import states an incomplete catalogue", c.number)
		}
	}
	// A product may appear once across the whole file. Two chunks stating the
	// same product would make "what does the catalogue say" ambiguous.
	seen := make(map[string]uint32, i.ProductCount())
	for _, c := range i.Chunks() {
		for _, p := range c.products {
			if first, twice := seen[p.Id().String()]; twice {
				return newError(CodeDuplicateProduct,
					"the same product is stated in chunks %d and %d", first, c.number)
			}
			seen[p.Id().String()] = c.number
		}
	}
	return i.requireDeclaredSource()
}

// requireDeclaredSource checks the digest declared before any chunk arrived
// against the chunks that actually did.
//
// This is what makes the declared digest a commitment rather than a caller's
// word. Without it a fabricated digest validates, and a second file's chunks
// load under the first file's name. It runs inside requireComplete so every
// path that treats an import as finished — validating it, activating it, and
// reading one back from storage — asks the same question.
func (i *CatalogImport) requireDeclaredSource() error {
	digests := make([]ChunkDigest, 0, len(i.chunks))
	for _, c := range i.Chunks() {
		digests = append(digests, ChunkDigest{Number: c.number, Digest: c.digest})
	}
	if actual := SourceDigestOf(digests); !actual.Equal(i.sourceHash) {
		return newError(CodeSourceMismatch,
			"this import declared the file %s, and the chunks read combine to %s; one of them is not the file that was loaded",
			i.sourceHash.String(), actual.String())
	}
	return nil
}

func (i *CatalogImport) remaining() uint32 {
	if uint32(len(i.chunks)) >= i.chunkCount {
		return 0
	}
	return i.chunkCount - uint32(len(i.chunks))
}

func (i *CatalogImport) touch(now time.Time) {
	i.version++
	i.updatedAt = now.UTC()
}

func (i *CatalogImport) base(name string, at time.Time) eventBase {
	return eventBase{
		name: name, scope: i.scope, aggregateType: AggregateImport,
		aggregate: i.id.String(), version: i.version, at: at,
	}
}

// requireTenantScope refuses the platform scope. A catalogue is one tenant's
// product list.
func requireTenantScope(scope sk.DataScope) error {
	if err := scope.Validate(); err != nil {
		return newError(CodeInvalidScope, "no usable data scope was supplied")
	}
	if !scope.IsTenant() {
		return newError(CodeInvalidScope, "a product catalogue is tenant-owned; the platform scope has none")
	}
	return nil
}
