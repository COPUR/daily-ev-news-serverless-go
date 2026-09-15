package domain

// WatchTargetKind says what a CpoWatch targets.
type WatchTargetKind uint8

const (
	// WatchTargetStation targets exactly one station.
	WatchTargetStation WatchTargetKind = iota + 1
	// WatchTargetOperator targets every station of one operator.
	WatchTargetOperator
)

var watchTargetCodes = map[WatchTargetKind]string{WatchTargetStation: "station", WatchTargetOperator: "operator"}

// String returns the stable code, or "invalid".
func (k WatchTargetKind) String() string {
	if code, ok := watchTargetCodes[k]; ok {
		return code
	}
	return "invalid"
}

// IsValid reports whether the kind is one of the closed set.
func (k WatchTargetKind) IsValid() bool { _, ok := watchTargetCodes[k]; return ok }

// WatchRefInput is the constructor input for a WatchRef.
type WatchRefInput struct {
	Id       WatchId
	Version  uint64
	Kind     WatchTargetKind
	Station  StationId
	Operator CpoOperatorId
	Active   bool
}

// WatchRef is the read-side reference to one tenant's CpoWatch: its
// identity, version, approved target and active flag. It is always read
// under the owning TenantContext and merged onto platform facts by the
// query model; it never carries the tenant identity itself because the
// scope that loaded it does. The write model (freshness policy,
// notification rule, subscription-index transaction) is the M7 CpoWatch
// aggregate.
type WatchRef struct {
	id       WatchId
	version  uint64
	kind     WatchTargetKind
	station  StationId
	operator CpoOperatorId
	active   bool
}

// NewWatchRef validates a watch reference. A station target names a station
// and no operator; an operator target names an operator and no station.
func NewWatchRef(in WatchRefInput) (WatchRef, error) {
	if _, err := ParseWatchId(string(in.Id)); err != nil {
		return WatchRef{}, err
	}
	if in.Version == 0 {
		return WatchRef{}, invalid(CodeInvalidWatch, "version", "must be at least 1")
	}
	switch in.Kind {
	case WatchTargetStation:
		if !in.Station.IsValid() || !in.Operator.IsZero() {
			return WatchRef{}, invalid(CodeInvalidWatch, "target", "a station watch names exactly one station")
		}
	case WatchTargetOperator:
		if !in.Operator.IsValid() || in.Station != "" {
			return WatchRef{}, invalid(CodeInvalidWatch, "target", "an operator watch names exactly one operator")
		}
	default:
		return WatchRef{}, invalid(CodeInvalidWatch, "kind", "invalid target kind")
	}
	return WatchRef{id: in.Id, version: in.Version, kind: in.Kind, station: in.Station, operator: in.Operator, active: in.Active}, nil
}

// Id returns the watch identity.
func (w WatchRef) Id() WatchId { return w.id }

// Version returns the watch version the reference was read at.
func (w WatchRef) Version() uint64 { return w.version }

// Kind returns the target kind.
func (w WatchRef) Kind() WatchTargetKind { return w.kind }

// Station returns the targeted station for a station watch.
func (w WatchRef) Station() StationId { return w.station }

// Operator returns the targeted operator for an operator watch.
func (w WatchRef) Operator() CpoOperatorId { return w.operator }

// Active reports whether the watch is active. A disabled or deleted watch
// receives no fan-out and is not shown as watching anything.
func (w WatchRef) Active() bool { return w.active }

// IsZero reports whether the reference was not constructed.
func (w WatchRef) IsZero() bool { return w.id == "" }

// Matches reports whether an active watch targets the station, either
// directly or through the station's resolved operator.
func (w WatchRef) Matches(station StationSnapshot) bool {
	if !w.active || station.IsZero() {
		return false
	}
	switch w.kind {
	case WatchTargetStation:
		return w.station == station.Id()
	case WatchTargetOperator:
		return !station.Operator().IsZero() && w.operator == station.Operator()
	default:
		return false
	}
}
