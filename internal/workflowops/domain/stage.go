package domain

// Stage is one step of the editorial pipeline.
//
// The stages are ordered and a run moves through them in order. The order is
// the specification: it is what makes "monotonic" checkable rather than a
// property someone remembers to preserve.
type Stage string

const (
	// StageAcquire collects from a tenant's enabled sources.
	StageAcquire Stage = "ACQUIRE"
	// StageNormalize turns collected items into articles.
	StageNormalize Stage = "NORMALIZE"
	// StageDeduplicate decides which articles are the same story.
	StageDeduplicate Stage = "DEDUPLICATE"
	// StageReview is where a person reads what the machine produced. A run
	// resting here is not stuck: it is waiting for the decision it exists to
	// obtain.
	StageReview Stage = "REVIEW"
	// StageAssemble puts the approved articles into a newsletter issue.
	StageAssemble Stage = "ASSEMBLE"
)

// orderedStages is the pipeline. Position in this slice is the stage's rank.
var orderedStages = []Stage{StageAcquire, StageNormalize, StageDeduplicate, StageReview, StageAssemble}

// AllStages returns the pipeline in order.
func AllStages() []Stage { return append([]Stage{}, orderedStages...) }

// ParseStage validates a stage read back from storage or a command.
func ParseStage(raw string) (Stage, error) {
	for _, s := range orderedStages {
		if Stage(raw) == s {
			return s, nil
		}
	}
	return "", newError(CodeInvalidStage, "a pipeline stage is not one of the %d known stages", len(orderedStages))
}

// Rank is the stage's position in the pipeline, from zero.
func (s Stage) Rank() int {
	for i, other := range orderedStages {
		if s == other {
			return i
		}
	}
	return -1
}

// IsLast reports whether this is the final stage.
func (s Stage) IsLast() bool { return s.Rank() == len(orderedStages)-1 }

// Next is the stage that follows, and false at the end of the pipeline.
func (s Stage) Next() (Stage, bool) {
	rank := s.Rank()
	if rank < 0 || rank >= len(orderedStages)-1 {
		return "", false
	}
	return orderedStages[rank+1], true
}

// NeedsAPerson reports whether a run resting at this stage is waiting for a
// human rather than for a machine.
func (s Stage) NeedsAPerson() bool { return s == StageReview }

func (s Stage) String() string { return string(s) }
