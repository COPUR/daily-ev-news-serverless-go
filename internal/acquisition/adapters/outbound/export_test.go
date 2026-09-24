package outbound

// The record mappers are unexported: nothing outside this package should hold
// a storage record. The golden tests in package outbound_test pin the stored
// shape through these aliases.
var (
	ToPolicyRecord     = toPolicyRecord
	ToRunRecords       = toRunRecords
	ToDefinitionRecord = toDefinitionRecord
)
