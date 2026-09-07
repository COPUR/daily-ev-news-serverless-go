package domain

import (
	"sort"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Tariff bounds.
const (
	MaxTariffLines         = 512
	MaxTariffCodeLength    = 64
	MaxTariffCategoryLen   = 120
	MaxTariffLabelLength   = 160
	MaxOperatorNameLength  = 300
	MaxLicenseNumberLength = 64
	MaxOperatorBrands      = 50
)

// ConnectorClass is the coarse connector class of a tariff line.
type ConnectorClass uint8

const (
	// ConnectorAC is alternating-current charging.
	ConnectorAC ConnectorClass = iota + 1
	// ConnectorDC is direct-current charging.
	ConnectorDC
	// ConnectorOther is a line the source does not attribute to AC or DC.
	ConnectorOther
)

var connectorCodes = map[ConnectorClass]string{ConnectorAC: "ac", ConnectorDC: "dc", ConnectorOther: "other"}

// ParseConnectorClass parses a connector class code.
func ParseConnectorClass(code string) (ConnectorClass, error) {
	for class, known := range connectorCodes {
		if known == code {
			return class, nil
		}
	}
	return 0, invalid(CodeInvalidTariff, "connector", "unknown connector class")
}

// IsValid reports whether the class is one of the closed set.
func (c ConnectorClass) IsValid() bool { _, ok := connectorCodes[c]; return ok }

// String returns the stable code, or "invalid".
func (c ConnectorClass) String() string {
	if code, ok := connectorCodes[c]; ok {
		return code
	}
	return "invalid"
}

// TariffLine is one priced product of an operator tariff.
type TariffLine struct {
	Code        string
	Category    string
	Label       string
	Connector   ConnectorClass
	PricePerKwh sharedkernel.Money
}

func validTariffCode(code string) bool {
	if code == "" || len(code) > MaxTariffCodeLength {
		return false
	}
	for i := 0; i < len(code); i++ {
		c := code[i]
		if (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && (c < '0' || c > '9') && c != '.' && c != '_' && c != '-' && c != ':' {
			return false
		}
	}
	return true
}

// TariffSnapshotInput is the constructor input for a TariffSnapshot.
type TariffSnapshotInput struct {
	Operator CpoOperatorId
	Revision SnapshotRevision
	// EffectiveFrom is the validity start the source states; zero when the
	// source does not state one.
	EffectiveFrom time.Time
	Lines         []TariffLine
	Provenance    Provenance
}

// TariffSnapshot is the immutable platform-scope observation of one
// operator's tariff at one revision. All lines share one currency; line
// codes are unique; lines are kept sorted by code so that hashing,
// comparison and serialization are deterministic.
type TariffSnapshot struct {
	operator      CpoOperatorId
	revision      SnapshotRevision
	currency      sharedkernel.Currency
	effectiveFrom time.Time
	lines         []TariffLine
	provenance    Provenance
}

// NewTariffSnapshot validates a tariff snapshot.
func NewTariffSnapshot(in TariffSnapshotInput) (TariffSnapshot, error) {
	if !in.Operator.IsValid() {
		return TariffSnapshot{}, invalid(CodeInvalidTariff, "operator", "invalid operator id")
	}
	if !in.Revision.IsValid() {
		return TariffSnapshot{}, invalid(CodeInvalidTariff, "revision", "must be at least 1")
	}
	if in.Provenance.IsZero() {
		return TariffSnapshot{}, invalid(CodeInvalidTariff, "provenance", "required")
	}
	if len(in.Lines) == 0 || len(in.Lines) > MaxTariffLines {
		return TariffSnapshot{}, invalid(CodeInvalidTariff, "lines", "between 1 and 512 lines are required")
	}
	seen := make(map[string]struct{}, len(in.Lines))
	var currency sharedkernel.Currency
	lines := make([]TariffLine, 0, len(in.Lines))
	for _, line := range in.Lines {
		if !validTariffCode(line.Code) {
			return TariffSnapshot{}, invalid(CodeInvalidTariff, "lines", "code must be 1-64 characters of [A-Za-z0-9._:-]")
		}
		if _, dup := seen[line.Code]; dup {
			return TariffSnapshot{}, invalid(CodeInvalidTariff, "lines", "duplicate line code")
		}
		seen[line.Code] = struct{}{}
		if !validText(line.Category, MaxTariffCategoryLen) || !validText(line.Label, MaxTariffLabelLength) {
			return TariffSnapshot{}, invalid(CodeInvalidTariff, "lines", "category or label is not printable or too long")
		}
		if !line.Connector.IsValid() {
			return TariffSnapshot{}, invalid(CodeInvalidTariff, "lines", "invalid connector class")
		}
		if line.PricePerKwh.IsZero() || line.PricePerKwh.IsNegative() {
			return TariffSnapshot{}, invalid(CodeInvalidTariff, "lines", "price per kWh must be a non-negative amount")
		}
		if currency == "" {
			currency = line.PricePerKwh.Currency()
		} else if currency != line.PricePerKwh.Currency() {
			return TariffSnapshot{}, invalid(CodeCurrencyMismatch, "lines", "lines use more than one currency")
		}
		lines = append(lines, line)
	}
	sort.Slice(lines, func(i, j int) bool { return lines[i].Code < lines[j].Code })
	effective := in.EffectiveFrom
	if !effective.IsZero() {
		effective = effective.UTC()
	}
	return TariffSnapshot{operator: in.Operator, revision: in.Revision, currency: currency, effectiveFrom: effective, lines: lines, provenance: in.Provenance}, nil
}

// Scope is always the platform scope.
func (t TariffSnapshot) Scope() sharedkernel.PlatformScope { return sharedkernel.NewPlatformScope() }

// IsZero reports whether the snapshot was not constructed.
func (t TariffSnapshot) IsZero() bool { return t.operator == "" }

// Operator returns the operator.
func (t TariffSnapshot) Operator() CpoOperatorId { return t.operator }

// Revision returns the revision.
func (t TariffSnapshot) Revision() SnapshotRevision { return t.revision }

// Currency returns the single currency of all lines.
func (t TariffSnapshot) Currency() sharedkernel.Currency { return t.currency }

// EffectiveFrom returns the stated validity start, zero when not stated.
func (t TariffSnapshot) EffectiveFrom() time.Time { return t.effectiveFrom }

// Lines returns a copy of the lines sorted by code.
func (t TariffSnapshot) Lines() []TariffLine { return append([]TariffLine(nil), t.lines...) }

// Provenance returns the observation provenance.
func (t TariffSnapshot) Provenance() Provenance { return t.provenance }

// Line returns the line with the code.
func (t TariffSnapshot) Line(code string) (TariffLine, bool) {
	i := sort.Search(len(t.lines), func(i int) bool { return t.lines[i].Code >= code })
	if i < len(t.lines) && t.lines[i].Code == code {
		return t.lines[i], true
	}
	return TariffLine{}, false
}

// Correct creates the next revision from a new observation of the same
// operator's tariff under the same rules as StationSnapshot.Correct.
func (t TariffSnapshot) Correct(next TariffSnapshotInput) (TariffSnapshot, error) {
	if t.IsZero() {
		return TariffSnapshot{}, invalid(CodeRevisionConflict, "revision", "cannot correct a zero snapshot")
	}
	if next.Operator != t.operator {
		return TariffSnapshot{}, invalid(CodeRevisionConflict, "operator", "a correction keeps the operator identity")
	}
	if next.Revision != t.revision.Next() {
		return TariffSnapshot{}, invalid(CodeRevisionConflict, "revision", "a correction is exactly the next revision")
	}
	if next.Provenance.IsZero() {
		return TariffSnapshot{}, invalid(CodeInvalidTariff, "provenance", "required")
	}
	if next.Provenance.Hash() == t.provenance.Hash() {
		return TariffSnapshot{}, invalid(CodeRevisionConflict, "provenance", "observation is identical to the current revision")
	}
	if next.Provenance.ObservedAt().Before(t.provenance.ObservedAt()) {
		return TariffSnapshot{}, invalid(CodeRevisionConflict, "provenance", "observation predates the current revision")
	}
	return NewTariffSnapshot(next)
}

// TariffSnapshotAccepted is the domain event behind EVT-CPO-001
// (`cpo.tariff.snapshot.accepted.v1`).
type TariffSnapshotAccepted struct {
	Operator   CpoOperatorId
	Revision   SnapshotRevision
	Hash       ContentHash
	ObservedAt time.Time
}

// EventName returns the catalogue name of the event.
func (TariffSnapshotAccepted) EventName() string { return "cpo.tariff.snapshot.accepted.v1" }

// Accepted returns the acceptance event for this revision.
func (t TariffSnapshot) Accepted() TariffSnapshotAccepted {
	return TariffSnapshotAccepted{Operator: t.operator, Revision: t.revision, Hash: t.provenance.Hash(), ObservedAt: t.provenance.ObservedAt()}
}

// ChangeKind classifies one tariff line between two revisions.
type ChangeKind uint8

const (
	// ChangeUnchanged means the price is identical.
	ChangeUnchanged ChangeKind = iota + 1
	// ChangeIncrease means the price went up.
	ChangeIncrease
	// ChangeDecrease means the price went down.
	ChangeDecrease
	// ChangeAdded means the line exists only in the current revision.
	ChangeAdded
	// ChangeRemoved means the line exists only in the previous revision.
	ChangeRemoved
)

var changeCodes = map[ChangeKind]string{
	ChangeUnchanged: "unchanged", ChangeIncrease: "increase", ChangeDecrease: "decrease",
	ChangeAdded: "added", ChangeRemoved: "removed",
}

// String returns the stable code, or "invalid".
func (k ChangeKind) String() string {
	if code, ok := changeCodes[k]; ok {
		return code
	}
	return "invalid"
}

// TariffLineChange is the exact integer difference of one line.
type TariffLineChange struct {
	Code     string
	Kind     ChangeKind
	Previous sharedkernel.Money // zero when added
	Current  sharedkernel.Money // zero when removed
	Delta    sharedkernel.Money // zero when added or removed
	// DeltaBasisPoints is Delta/Previous in basis points; HasBasisPoints is
	// false when there is no previous price or it was zero.
	DeltaBasisPoints int64
	HasBasisPoints   bool
}

// TariffDelta is the platform-fact comparison of two revisions of one
// operator's tariff. It is a value: the tenant-scoped TariffComparison
// aggregate binds a CpoWatch to exactly one of these revisions pairs (domain
// document, TariffComparison row); this value never carries tenant identity.
type TariffDelta struct {
	Operator         CpoOperatorId
	PreviousRevision SnapshotRevision
	CurrentRevision  SnapshotRevision
	Changes          []TariffLineChange
	NetDelta         sharedkernel.Money
	MaxAbsoluteDelta sharedkernel.Money
	Increased        int
	Decreased        int
	Added            int
	Removed          int
	Unchanged        int
}

// HasPriceChange reports whether any line changed, appeared or disappeared.
func (d TariffDelta) HasPriceChange() bool {
	return d.Increased+d.Decreased+d.Added+d.Removed > 0
}

// Compare computes the delta from previous to t. Both snapshots must name
// the same operator and currency; previous must be an earlier revision.
func (t TariffSnapshot) Compare(previous TariffSnapshot) (TariffDelta, error) {
	if t.IsZero() || previous.IsZero() {
		return TariffDelta{}, invalid(CodeInvalidTariff, "compare", "zero snapshot")
	}
	if previous.operator != t.operator {
		return TariffDelta{}, invalid(CodeInvalidTariff, "compare", "snapshots name different operators")
	}
	if previous.revision >= t.revision {
		return TariffDelta{}, invalid(CodeRevisionConflict, "compare", "previous revision must be earlier")
	}
	if previous.currency != t.currency {
		return TariffDelta{}, invalid(CodeCurrencyMismatch, "compare", "snapshots use different currencies")
	}
	zero, err := sharedkernel.NewMoneyMicro(0, t.currency)
	if err != nil {
		return TariffDelta{}, invalid(CodeInvalidTariff, "compare", "invalid currency")
	}
	delta := TariffDelta{Operator: t.operator, PreviousRevision: previous.revision, CurrentRevision: t.revision, NetDelta: zero, MaxAbsoluteDelta: zero}
	codes := map[string]struct{}{}
	for _, line := range previous.lines {
		codes[line.Code] = struct{}{}
	}
	for _, line := range t.lines {
		codes[line.Code] = struct{}{}
	}
	ordered := make([]string, 0, len(codes))
	for code := range codes {
		ordered = append(ordered, code)
	}
	sort.Strings(ordered)
	for _, code := range ordered {
		before, hadBefore := previous.Line(code)
		after, hasAfter := t.Line(code)
		change := TariffLineChange{Code: code}
		switch {
		case hadBefore && !hasAfter:
			change.Kind, change.Previous = ChangeRemoved, before.PricePerKwh
			delta.Removed++
		case !hadBefore && hasAfter:
			change.Kind, change.Current = ChangeAdded, after.PricePerKwh
			delta.Added++
		default:
			change.Previous, change.Current = before.PricePerKwh, after.PricePerKwh
			diff, err := after.PricePerKwh.Sub(before.PricePerKwh)
			if err != nil {
				return TariffDelta{}, invalid(CodeInvalidTariff, "compare", "price arithmetic failed")
			}
			change.Delta = diff
			cmp, _ := after.PricePerKwh.Compare(before.PricePerKwh)
			switch {
			case cmp > 0:
				change.Kind = ChangeIncrease
				delta.Increased++
			case cmp < 0:
				change.Kind = ChangeDecrease
				delta.Decreased++
			default:
				change.Kind = ChangeUnchanged
				delta.Unchanged++
			}
			if before.PricePerKwh.Micro() != 0 {
				if bps, err := sharedkernel.RatioBasisPoints(diff, before.PricePerKwh); err == nil {
					change.DeltaBasisPoints, change.HasBasisPoints = bps, true
				}
			}
			if delta.NetDelta, err = delta.NetDelta.Add(diff); err != nil {
				return TariffDelta{}, invalid(CodeInvalidTariff, "compare", "net delta overflow")
			}
			absolute := diff
			if absolute.IsNegative() {
				if absolute, err = zero.Sub(diff); err != nil {
					return TariffDelta{}, invalid(CodeInvalidTariff, "compare", "delta overflow")
				}
			}
			if cmp, _ := absolute.Compare(delta.MaxAbsoluteDelta); cmp > 0 {
				delta.MaxAbsoluteDelta = absolute
			}
		}
		delta.Changes = append(delta.Changes, change)
	}
	return delta, nil
}
