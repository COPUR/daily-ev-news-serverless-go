package domain

import (
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// RawItemReceipt is the immutable record of one item this platform collected.
//
// It holds the hash of exactly the bytes that were read, never the bytes: a
// large or untrusted body lives behind an object reference, and what makes the
// receipt evidence is that the hash was taken at the moment of reading.
type RawItemReceipt struct {
	id           RawItemId
	sourceItemId string
	contentHash  sk.ContentHash
	objectClass  string
	fetchedAt    time.Time
}

func (r RawItemReceipt) Id() RawItemId               { return r.id }
func (r RawItemReceipt) SourceItemId() string        { return r.sourceItemId }
func (r RawItemReceipt) ContentHash() sk.ContentHash { return r.contentHash }
func (r RawItemReceipt) ObjectClass() string         { return r.objectClass }
func (r RawItemReceipt) FetchedAt() time.Time        { return r.fetchedAt }

// RehydrateRawItemReceipt rebuilds a receipt from storage.
func RehydrateRawItemReceipt(id RawItemId, sourceItemId string, hash sk.ContentHash, objectClass string, fetchedAt time.Time) (RawItemReceipt, error) {
	if id.IsZero() || sourceItemId == "" || hash.IsZero() || objectClass == "" || fetchedAt.IsZero() {
		return RawItemReceipt{}, newError(CodeInvalidReceipt, "a stored receipt is incomplete")
	}
	return RawItemReceipt{id: id, sourceItemId: sourceItemId, contentHash: hash, objectClass: objectClass, fetchedAt: fetchedAt.UTC()}, nil
}

// AcquisitionRun is one bounded attempt to collect from one policy.
//
// Its scope is inherited from the policy rather than supplied: a run is not a
// place where a tenant is chosen. Its batch limit is fixed when it is accepted,
// so a policy change mid-run cannot turn a bounded read into a crawl, and so
// is the source's declared language, which every receipt carries (ADR-0035).
type AcquisitionRun struct {
	scope          sk.DataScope
	id             RunId
	policyId       SourcePolicyId
	policyVersion  uint64
	state          RunState
	batchLimit     uint32
	language       SourceLanguage
	receipts       []RawItemReceipt
	seen           map[string]struct{}
	terminalReason string
	version        uint64
	acceptedAt     time.Time
	updatedAt      time.Time
}

// AcceptRun admits a run against a policy that authorises it now.
//
// The policy is checked here rather than at the edge, because this is the last
// point before an outbound request where the decision is still reversible.
func AcceptRun(id RunId, policy *SourcePolicy, definition *PlatformSourceDefinition, batchLimit uint32, now time.Time) (*AcquisitionRun, []Event, error) {
	if policy == nil {
		return nil, nil, newError(CodeInvalidId, "a run names the policy it collects under")
	}
	if err := requireTenantScope(policy.Scope()); err != nil {
		return nil, nil, err
	}
	if id.IsZero() {
		return nil, nil, newError(CodeInvalidId, "a run needs an id")
	}
	if batchLimit == 0 || batchLimit > MaxBatchLimit {
		return nil, nil, newError(CodeInvalidBatchLimit, "a batch limit is between 1 and %d; an unbounded read is a crawl", MaxBatchLimit)
	}
	if err := policy.AuthoriseRun(definition, now); err != nil {
		return nil, nil, err
	}
	// The language is the policy's; a subscription copied its definition's
	// when it subscribed, and falls back to the definition's current one only
	// when it subscribed before languages were declared.
	language := policy.Language()
	if language.IsZero() && definition != nil {
		language = definition.Language()
	}
	at := now.UTC()
	r := &AcquisitionRun{
		scope: policy.Scope(), id: id, policyId: policy.Id(), policyVersion: policy.Version(),
		state: StateAccepted, batchLimit: batchLimit, language: language, seen: map[string]struct{}{},
		version: 1, acceptedAt: at, updatedAt: at,
	}
	return r, []Event{RunAccepted{
		eventBase: r.base(EventRunAccepted, at),
		PolicyId:  policy.Id(), PolicyVersion: policy.Version(), BatchLimit: batchLimit,
	}}, nil
}

// RehydrateRun rebuilds a run from storage.
func RehydrateRun(
	scope sk.DataScope, id RunId, policyId SourcePolicyId, policyVersion uint64, state RunState,
	batchLimit uint32, receipts []RawItemReceipt, terminalReason string, version uint64, acceptedAt, updatedAt time.Time,
	opts ...SourceOption,
) (*AcquisitionRun, error) {
	if err := requireTenantScope(scope); err != nil {
		return nil, err
	}
	if _, err := ParseRunState(string(state)); err != nil {
		return nil, err
	}
	if version == 0 {
		return nil, newError(CodeVersionConflict, "a stored run has a version")
	}
	if uint32(len(receipts)) > batchLimit {
		return nil, newError(CodeBatchLimitExceeded, "a stored run holds more receipts than its batch limit allowed")
	}
	seen := make(map[string]struct{}, len(receipts))
	for _, r := range receipts {
		if _, duplicate := seen[r.SourceItemId()]; duplicate {
			return nil, newError(CodeDuplicateItem, "a stored run holds the same source item twice")
		}
		seen[r.SourceItemId()] = struct{}{}
	}
	if state.IsTerminal() && state == StateFailed && terminalReason == "" {
		return nil, newError(CodeInvalidReason, "a failed run records why")
	}
	return &AcquisitionRun{
		scope: scope, id: id, policyId: policyId, policyVersion: policyVersion, state: state,
		batchLimit: batchLimit, language: applySourceOptions(opts).language, receipts: append([]RawItemReceipt{}, receipts...), seen: seen,
		terminalReason: terminalReason, version: version, acceptedAt: acceptedAt.UTC(), updatedAt: updatedAt.UTC(),
	}, nil
}

func (r *AcquisitionRun) Scope() sk.DataScope      { return r.scope }
func (r *AcquisitionRun) Id() RunId                { return r.id }
func (r *AcquisitionRun) PolicyId() SourcePolicyId { return r.policyId }
func (r *AcquisitionRun) PolicyVersion() uint64    { return r.policyVersion }
func (r *AcquisitionRun) State() RunState          { return r.state }
func (r *AcquisitionRun) BatchLimit() uint32       { return r.batchLimit }
func (r *AcquisitionRun) Language() SourceLanguage { return r.language }
func (r *AcquisitionRun) ItemCount() uint32        { return uint32(len(r.receipts)) }
func (r *AcquisitionRun) TerminalReason() string   { return r.terminalReason }
func (r *AcquisitionRun) Version() uint64          { return r.version }
func (r *AcquisitionRun) AcceptedAt() time.Time    { return r.acceptedAt }
func (r *AcquisitionRun) UpdatedAt() time.Time     { return r.updatedAt }

// Receipts returns a copy, so a caller cannot append to the run's evidence.
func (r *AcquisitionRun) Receipts() []RawItemReceipt {
	return append([]RawItemReceipt{}, r.receipts...)
}

// Start records that reading began.
func (r *AcquisitionRun) Start(expected uint64, now time.Time) ([]Event, error) {
	if err := r.guard(expected, StateFetching); err != nil {
		return nil, err
	}
	at := now.UTC()
	r.commit(StateFetching, at)
	return []Event{RunStarted{eventBase: r.base(EventRunStarted, at), PolicyId: r.policyId}}, nil
}

// AcceptItem records one collected item.
//
// The same source item is never recorded twice in one run, and the batch limit
// fixed at acceptance is the ceiling: both refusals happen here because both
// are promises about how this platform behaves towards the source.
func (r *AcquisitionRun) AcceptItem(
	id RawItemId, sourceItemId string, hash sk.ContentHash, objectClass string, fetchedAt time.Time, expected uint64, now time.Time,
) ([]Event, error) {
	if err := r.guard(expected, ""); err != nil {
		return nil, err
	}
	if r.state != StateFetching {
		return nil, newError(CodeIllegalTransition, "items are accepted while a run is fetching, not in %s", r.state)
	}
	if id.IsZero() || sourceItemId == "" || objectClass == "" {
		return nil, newError(CodeInvalidReceipt, "a receipt needs an id, a source item id and an object class")
	}
	if hash.IsZero() {
		return nil, newError(CodeInvalidReceipt,
			"a receipt carries the hash of exactly the bytes that were read; without it the receipt is not evidence")
	}
	if fetchedAt.IsZero() {
		return nil, newError(CodeInvalidReceipt, "a receipt records when the item was read")
	}
	if _, duplicate := r.seen[sourceItemId]; duplicate {
		return nil, newError(CodeDuplicateItem, "this run already accepted that source item")
	}
	if uint32(len(r.receipts)) >= r.batchLimit {
		return nil, newError(CodeBatchLimitExceeded,
			"the run reached the batch limit fixed when it was accepted; a policy change mid-run does not raise it")
	}
	at := now.UTC()
	receipt := RawItemReceipt{id: id, sourceItemId: sourceItemId, contentHash: hash, objectClass: objectClass, fetchedAt: fetchedAt.UTC()}
	r.receipts = append(r.receipts, receipt)
	r.seen[sourceItemId] = struct{}{}
	r.commit("", at)
	return []Event{RawItemAccepted{
		eventBase: r.base(EventRawItemAccepted, at),
		RawItemId: id, RunId: r.id, PolicyId: r.policyId, SourceItemId: sourceItemId,
		ContentHash: hash, ObjectClass: objectClass, FetchedAt: receipt.fetchedAt, Language: r.language,
	}}, nil
}

// Complete ends a run successfully.
func (r *AcquisitionRun) Complete(expected uint64, now time.Time) ([]Event, error) {
	if err := r.guard(expected, StateCompleted); err != nil {
		return nil, err
	}
	at := now.UTC()
	r.commit(StateCompleted, at)
	return r.finished(at), nil
}

// Fail ends a run with a recorded reason. What it collected before failing
// stays collected: the receipts are evidence of reads that happened.
func (r *AcquisitionRun) Fail(reason string, expected uint64, now time.Time) ([]Event, error) {
	if err := r.guard(expected, StateFailed); err != nil {
		return nil, err
	}
	if reason == "" {
		return nil, newError(CodeInvalidReason, "a failed run records why, so an operator is not left guessing")
	}
	at := now.UTC()
	r.terminalReason = reason
	r.commit(StateFailed, at)
	return r.finished(at), nil
}

func (r *AcquisitionRun) finished(at time.Time) []Event {
	return []Event{RunFinished{
		eventBase: r.base(runFinishedName(r.state), at),
		PolicyId:  r.policyId, PolicyVersion: r.policyVersion, Outcome: r.state,
		ItemCount: r.ItemCount(), TerminalReason: r.terminalReason,
	}}
}

func runFinishedName(state RunState) string {
	if state == StateCompleted {
		return EventRunCompleted
	}
	return EventRunFailed
}

// guard checks the expected version and, when the command changes state, that
// the transition is legal. A refused command mutates nothing.
func (r *AcquisitionRun) guard(expected uint64, to RunState) error {
	if expected != r.version {
		return newError(CodeVersionConflict,
			"the run has moved on; reload it and decide again rather than retrying blindly")
	}
	if to != "" {
		return CheckRunTransition(r.state, to)
	}
	return nil
}

func (r *AcquisitionRun) base(name string, at time.Time) eventBase {
	return eventBase{name: name, scope: r.scope, aggregateType: "AcquisitionRun", aggregate: r.id.String(), version: r.version, at: at}
}

func (r *AcquisitionRun) commit(to RunState, at time.Time) {
	if to != "" {
		r.state = to
	}
	r.version++
	r.updatedAt = at
}
