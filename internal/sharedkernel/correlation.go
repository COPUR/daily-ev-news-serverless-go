package sharedkernel

// CausationKind names what caused an effect: a command, a fact or an
// operational result.
type CausationKind string

const (
	CausationCommand CausationKind = "command"
	CausationFact    CausationKind = "fact"
	CausationResult  CausationKind = "result"
)

// Correlation carries the correlation identifier and the direct cause through
// every hop so that logs, traces and audit records join.
type Correlation struct {
	CorrelationId string
	CausationKind CausationKind
	CausationId   string
}

// IsZero reports whether no correlation was provided.
func (c Correlation) IsZero() bool { return c.CorrelationId == "" }
