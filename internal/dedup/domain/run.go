package domain

import (
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// MaxCandidatesPerRun bounds one pass. Clustering compares every pair, so an
// unbounded run is a quadratic read of a tenant's whole corpus: the bound is
// what keeps one pass a pass rather than a crawl of the archive.
const MaxCandidatesPerRun = 500

// RunState is where a dedup pass sits. The table below is the whole
// specification: a pair absent from it is illegal, including every
// self-transition, so a retried command is refused rather than absorbed.
type RunState string

const (
	// StateAccepted is a pass admitted under a threshold, comparing nothing yet.
	StateAccepted RunState = "ACCEPTED"
	// StateClustering is a pass that is comparing candidates.
	StateClustering RunState = "CLUSTERING"
	// StateCompleted is a pass whose clusters are final.
	StateCompleted RunState = "COMPLETED"
	// StateFailed is a pass that stopped for a recorded reason and decided
	// nothing. A partial merge is worse than no merge.
	StateFailed RunState = "FAILED"
)

// AllRunStates returns every state in lifecycle order.
func AllRunStates() []RunState {
	return []RunState{StateAccepted, StateClustering, StateCompleted, StateFailed}
}

var runTransitions = map[RunState]map[RunState]struct{}{
	StateAccepted:   {StateClustering: {}, StateFailed: {}},
	StateClustering: {StateCompleted: {}, StateFailed: {}},
	// Both terminal. A pass is immutable evidence once it ends; another attempt
	// is another pass with its own identity and its own recorded threshold.
	StateCompleted: {},
	StateFailed:    {},
}

// IsTerminal reports whether a pass has ended.
func (s RunState) IsTerminal() bool { return s == StateCompleted || s == StateFailed }

// CheckRunTransition returns a typed error for an illegal pair, naming both
// states so a reviewer can see what was attempted.
func CheckRunTransition(from, to RunState) error {
	if _, ok := runTransitions[from][to]; !ok {
		return newError(CodeIllegalTransition, "a dedup run cannot move from %s to %s", from, to)
	}
	return nil
}

// ParseRunState validates a state read back from storage or a contract.
func ParseRunState(raw string) (RunState, error) {
	s := RunState(raw)
	if _, ok := runTransitions[s]; !ok {
		return "", newError(CodeUnknownState, "a dedup run state is not one of the four known states")
	}
	return s, nil
}

func (s RunState) String() string { return string(s) }

// FailureReason is why a dedup pass stopped without deciding. It is a closed
// vocabulary so consumers can branch on it reliably and no free text can ever
// travel on an internal integration fact.
type FailureReason string

const (
	// FailureCandidatesUnreadable means reading candidates from the source port failed.
	FailureCandidatesUnreadable FailureReason = "CANDIDATES_UNREADABLE"
	// FailureCompareFailed means comparing or clustering the loaded candidates failed.
	FailureCompareFailed FailureReason = "COMPARE_FAILED"
	// FailureStoreFailed means persisting the decided clusters failed.
	FailureStoreFailed FailureReason = "STORE_FAILED"
)

var failureReasons = map[FailureReason]struct{}{
	FailureCandidatesUnreadable: {},
	FailureCompareFailed:        {},
	FailureStoreFailed:          {},
}

// AllFailureReasons returns every closed failure reason in canonical order.
func AllFailureReasons() []FailureReason {
	return []FailureReason{
		FailureCandidatesUnreadable,
		FailureCompareFailed,
		FailureStoreFailed,
	}
}

// ParseFailureReason validates a failure reason read back from storage or a boundary.
func ParseFailureReason(raw string) (FailureReason, error) {
	r := FailureReason(raw)
	if _, ok := failureReasons[r]; !ok {
		return "", newError(CodeInvalidFailureReason, "a dedup failure reason is not one of the closed reasons")
	}
	return r, nil
}

// IsValid reports whether the reason belongs to the closed vocabulary.
func (r FailureReason) IsValid() bool {
	_, ok := failureReasons[r]
	return ok
}

func (r FailureReason) String() string { return string(r) }

// RunId identifies one pass.
type RunId struct{ value string }

// ParseRunId validates a run identifier.
func ParseRunId(raw string) (RunId, error) {
	if err := sk.ValidateOpaqueId("drn", raw); err != nil {
		return RunId{}, newError(CodeInvalidId, "a dedup run id is a drn_ identifier in the opaque grammar")
	}
	return RunId{value: raw}, nil
}

func (r RunId) String() string { return r.value }
func (r RunId) IsZero() bool   { return r.value == "" }

// DedupRun is one bounded pass over a tenant's candidates under one threshold.
//
// It holds the threshold it was admitted under, not the current policy. That is
// the whole point: an editor asking why two articles were merged last week gets
// last week's answer, and a later change of policy cannot silently re-explain
// an earlier decision.
type DedupRun struct {
	scope          sk.DataScope
	id             RunId
	state          RunState
	threshold      Threshold
	candidateCount uint32
	clusters       []ClusterId
	duplicates     uint32
	terminalReason FailureReason
	version        uint64
	acceptedAt     time.Time
	updatedAt      time.Time
}

// AcceptRun admits a pass under a stated threshold.
func AcceptRun(scope sk.DataScope, id RunId, threshold Threshold, now time.Time) (*DedupRun, []Event, error) {
	if err := requireTenantScope(scope); err != nil {
		return nil, nil, err
	}
	if id.IsZero() {
		return nil, nil, newError(CodeInvalidId, "a dedup run needs an id")
	}
	if threshold.IsZero() {
		return nil, nil, newError(CodeInvalidThreshold,
			"a run records the threshold it decided under; without one its clusters cannot be reproduced")
	}
	at := now.UTC()
	r := &DedupRun{
		scope: scope, id: id, state: StateAccepted, threshold: threshold,
		version: 1, acceptedAt: at, updatedAt: at,
	}
	return r, []Event{RunAccepted{eventBase: r.base(EventRunAccepted, at), ThresholdBits: threshold.Bits()}}, nil
}

// RehydrateRun rebuilds a pass from storage, re-checking what the constructor
// guaranteed. Storage is not trusted to have preserved it.
func RehydrateRun(
	scope sk.DataScope, id RunId, state RunState, threshold Threshold,
	candidateCount uint32, clusters []ClusterId, duplicates uint32,
	terminalReason FailureReason, version uint64, acceptedAt, updatedAt time.Time,
) (*DedupRun, error) {
	if err := requireTenantScope(scope); err != nil {
		return nil, err
	}
	if id.IsZero() {
		return nil, newError(CodeInvalidId, "a stored run has an id")
	}
	if _, err := ParseRunState(string(state)); err != nil {
		return nil, err
	}
	if threshold.IsZero() {
		return nil, newError(CodeInvalidThreshold, "a stored run records the threshold it decided under")
	}
	if version == 0 {
		return nil, newError(CodeVersionConflict, "a stored run has a version")
	}
	if candidateCount > MaxCandidatesPerRun {
		return nil, newError(CodeClusterTooSmall, "a stored run considered more candidates than one pass allows")
	}
	if state == StateFailed && !terminalReason.IsValid() {
		return nil, newError(CodeInvalidFailureReason, "a failed run records a closed failure reason")
	}
	if state != StateFailed && terminalReason != "" {
		return nil, newError(CodeInvalidFailureReason, "only a failed run carries a failure reason")
	}
	if uint32(len(clusters)) > candidateCount {
		return nil, newError(CodeInvalidMember, "a stored run holds more clusters than it had candidates")
	}
	return &DedupRun{
		scope: scope, id: id, state: state, threshold: threshold,
		candidateCount: candidateCount, clusters: append([]ClusterId{}, clusters...), duplicates: duplicates,
		terminalReason: terminalReason, version: version,
		acceptedAt: acceptedAt.UTC(), updatedAt: updatedAt.UTC(),
	}, nil
}

func (r *DedupRun) Scope() sk.DataScope           { return r.scope }
func (r *DedupRun) Id() RunId                     { return r.id }
func (r *DedupRun) State() RunState               { return r.state }
func (r *DedupRun) Threshold() Threshold          { return r.threshold }
func (r *DedupRun) CandidateCount() uint32        { return r.candidateCount }
func (r *DedupRun) ClusterCount() uint32          { return uint32(len(r.clusters)) }
func (r *DedupRun) DuplicateCount() uint32        { return r.duplicates }
func (r *DedupRun) TerminalReason() FailureReason { return r.terminalReason }
func (r *DedupRun) Version() uint64               { return r.version }
func (r *DedupRun) AcceptedAt() time.Time         { return r.acceptedAt }
func (r *DedupRun) UpdatedAt() time.Time          { return r.updatedAt }

// Clusters returns a copy of the decisions this pass produced.
func (r *DedupRun) Clusters() []ClusterId { return append([]ClusterId{}, r.clusters...) }

// Start moves a pass into comparison against a bounded candidate set.
func (r *DedupRun) Start(candidateCount uint32, now time.Time) ([]Event, error) {
	if err := CheckRunTransition(r.state, StateClustering); err != nil {
		return nil, err
	}
	if candidateCount > MaxCandidatesPerRun {
		return nil, newError(CodeInvalidMember,
			"one pass compares at most %d candidates; beyond that this is an archive sweep, not a pass", MaxCandidatesPerRun)
	}
	r.candidateCount = candidateCount
	r.advance(StateClustering, now)
	return []Event{RunStarted{eventBase: r.base(EventRunStarted, r.updatedAt)}}, nil
}

// Complete records the clusters this pass decided and closes it.
//
// The clusters must belong to this pass's scope, and an article may appear in
// only one of them: a run that placed one article in two clusters has not
// decided which story it is.
func (r *DedupRun) Complete(clusters []DuplicateCluster, now time.Time) ([]Event, error) {
	if err := CheckRunTransition(r.state, StateCompleted); err != nil {
		return nil, err
	}
	seen := make(map[string]struct{})
	ids := make([]ClusterId, 0, len(clusters))
	var duplicates uint32
	events := make([]Event, 0, len(clusters)+1)
	for _, c := range clusters {
		if !c.Scope().Equal(r.scope) {
			return nil, newError(CodeInvalidScope, "a run cannot record a cluster belonging to another scope")
		}
		if c.Size() < MinimumClusterSize {
			return nil, newError(CodeClusterTooSmall, "a run cannot record a cluster of fewer than %d articles", MinimumClusterSize)
		}
		for _, m := range c.Members() {
			if _, twice := seen[m.Id()]; twice {
				return nil, newError(CodeDuplicateMember, "a run placed one article in two clusters, so it decided nothing")
			}
			seen[m.Id()] = struct{}{}
		}
		ids = append(ids, c.Id())
		duplicates += uint32(c.Size() - 1)
		events = append(events, ClusterFormed{
			eventBase: eventBase{
				name: EventClusterFormed, scope: r.scope, aggregateType: AggregateCluster,
				aggregate: c.Id().String(), version: 1, at: now.UTC(),
			},
			RunId: r.id.String(), Primary: c.Primary(), Members: c.Members(),
		})
	}
	if uint32(len(seen)) > r.candidateCount {
		return nil, newError(CodeInvalidMember, "a run clustered more articles than it was given")
	}
	r.clusters = ids
	r.duplicates = duplicates
	r.advance(StateCompleted, now)
	return append(events, RunCompleted{
		eventBase:      r.base(EventRunCompleted, r.updatedAt),
		ThresholdBits:  r.threshold.Bits(),
		CandidateCount: r.candidateCount,
		ClusterCount:   uint32(len(ids)),
		DuplicateCount: duplicates,
	}), nil
}

// Fail stops a pass for a closed reason, deciding nothing.
func (r *DedupRun) Fail(reason FailureReason, now time.Time) ([]Event, error) {
	if err := CheckRunTransition(r.state, StateFailed); err != nil {
		return nil, err
	}
	if !reason.IsValid() {
		return nil, newError(CodeInvalidFailureReason, "a failed run records a closed failure reason, so an operator is not left guessing")
	}
	r.terminalReason = reason
	r.clusters = nil
	r.duplicates = 0
	r.advance(StateFailed, now)
	return []Event{RunFailed{
		eventBase:      r.base(EventRunFailed, r.updatedAt),
		Reason:         reason,
		ThresholdBits:  r.threshold.Bits(),
		CandidateCount: r.candidateCount,
	}}, nil
}

func (r *DedupRun) advance(to RunState, now time.Time) {
	r.state = to
	r.version++
	r.updatedAt = now.UTC()
}

func (r *DedupRun) base(name string, at time.Time) eventBase {
	return eventBase{
		name: name, scope: r.scope, aggregateType: AggregateRun,
		aggregate: r.id.String(), version: r.version, at: at,
	}
}
