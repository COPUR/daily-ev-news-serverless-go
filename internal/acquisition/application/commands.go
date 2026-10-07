package application

import "time"

// Every command carries the tenant the caller asserted. It is checked against
// the admitted context and can only reject; it never selects the tenant.

// RegisterPrivateSourceCommand records a tenant's own source.
type RegisterPrivateSourceCommand struct {
	AssertedTenant string
	SourcePolicyId string
	Key            string
	Method         string
	Endpoint       string
	SourceType     string
	Compliance     ComplianceInput
	// Language is the BCP 47 tag of the language the source publishes in
	// (ADR-0035). Optional: a source registered without one is valid, but
	// its collected items reach Content without a language and are refused
	// there unless an item states its own.
	Language string
}

// SubscribeCommand binds a tenant to an exact version of a platform definition.
type SubscribeCommand struct {
	AssertedTenant string
	SourcePolicyId string
	DefinitionId   string
}

// PolicyStateCommand enables or disables a policy.
type PolicyStateCommand struct {
	AssertedTenant  string
	SourcePolicyId  string
	ExpectedVersion uint64
}

// ReviseComplianceCommand records new promises for a private policy.
type ReviseComplianceCommand struct {
	AssertedTenant  string
	SourcePolicyId  string
	ExpectedVersion uint64
	Compliance      ComplianceInput
}

// ComplianceInput is the promises a caller states. It is a transport shape, not
// a domain type: the domain assembles and checks them.
//
// HasIssuedCredential is stated separately from RequiresCredential because the
// question is not whether a source is paywalled, it is whether that source gave
// this platform a way in. Answering yes is an assertion an operator makes and
// can be held to.
type ComplianceInput struct {
	FetchIntervalSeconds uint32
	RequestsPerHour      uint32
	UserAgent            string
	RobotsAllowed        bool
	RobotsCheckedAt      time.Time
	RequiresCredential   bool
	HasIssuedCredential  bool
}

// StartRunCommand admits and starts one bounded run.
type StartRunCommand struct {
	AssertedTenant string
	SourcePolicyId string
	RunId          string
	BatchLimit     uint32
}

// RecordItemCommand records one collected item against a run.
type RecordItemCommand struct {
	AssertedTenant  string
	RunId           string
	ExpectedVersion uint64
	RawItemId       string
	SourceItemId    string
	ContentHash     string
	ObjectClass     string
	FetchedAt       time.Time
}

// FinishRunCommand ends a run. A reason is required to fail and refused to
// complete, so the two outcomes cannot be confused in a log.
type FinishRunCommand struct {
	AssertedTenant  string
	RunId           string
	ExpectedVersion uint64
	Reason          string
}

// PolicyResult is what a command returns: enough to act on, never the
// configuration itself.
type PolicyResult struct {
	SourcePolicyId string
	Key            string
	Enabled        bool
	Version        uint64
}

// RunResult is the state of one run.
type RunResult struct {
	RunId          string
	SourcePolicyId string
	State          string
	// Language is the source language the run snapshotted; every receipt
	// it issues carries it (ADR-0035).
	Language  string
	ItemCount uint32
	// BatchLimit is the bound the run was admitted with. It is reported
	// because a caller that collects for this run must not read more than the
	// run will accept, and because a policy change mid-run does not raise it.
	BatchLimit     uint32
	Version        uint64
	TerminalReason string
}
