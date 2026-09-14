package application

// Commands are the shape of an intent, validated by the use case rather than
// trusted from the edge. None carries a scope: the scope comes from the
// admitted tenant context, never from the request body.

// RequestImportCommand offers a vendor file for loading.
//
// The source hash is the idempotency key. The same file offered twice is the
// same import, which is why the caller does not supply a separate one: a hash
// of the bytes cannot disagree with the bytes.
type RequestImportCommand struct {
	AssertedTenant string
	ImportId       string
	SourceHash     string
	Vendor         string
	ChunkCount     uint32
}

// ProductInput is one product as a chunk states it.
type ProductInput struct {
	Sku       string
	Name      string
	Vendor    string
	Category  string
	Warehouse string
	UnitCount uint32
}

// ReadChunkCommand records one part of an import file as read and checked.
type ReadChunkCommand struct {
	AssertedTenant  string
	ImportId        string
	ExpectedVersion uint64
	Chunk           uint32
	Products        []ProductInput
}

// FailChunkCommand records one part that could not be read.
type FailChunkCommand struct {
	AssertedTenant  string
	ImportId        string
	ExpectedVersion uint64
	Chunk           uint32
	Problem         string
}

// ImportCommand names an import and the version the caller read.
type ImportCommand struct {
	AssertedTenant  string
	ImportId        string
	ExpectedVersion uint64
	Reason          string
}

// GovernedCommand is the shape of a command an operator must confirm.
//
// Confirmation empty asks for a preview and changes nothing. Confirmation set
// applies the change, and is checked against the phrase the preview derived, so
// an operator confirms one specific change rather than a category of action.
type GovernedCommand struct {
	AssertedTenant string
	Reason         string
	Confirmation   string
}

// ReclassifyCommand moves every product in one category to another.
//
// It creates a new import derived from the live one rather than editing
// anything, so the version it came from stays a usable rollback target.
type ReclassifyCommand struct {
	GovernedCommand
	ImportId string // optional; the service mints one when empty
	From     string
	To       string
}

// RollBackCommand returns the catalogue to a version that was live before.
type RollBackCommand struct {
	GovernedCommand
	To string
}
