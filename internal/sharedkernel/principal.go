package sharedkernel

import (
	"errors"
	"fmt"
	"sort"
)

// ErrInvalidPrincipal is returned when a principal lacks its identity fields.
var ErrInvalidPrincipal = errors.New("sharedkernel: invalid principal")

// ActorSubjectId is the verified subject of a human or M2M actor token.
type ActorSubjectId string

// AuthClientId is the verified OAuth client the actor authenticated through.
type AuthClientId string

// ServiceId names an allowlisted internal service principal.
type ServiceId string

// Grant is one named permission, for example "media.read".
type Grant string

// GrantSet is an immutable, sorted, de-duplicated set of grants.
type GrantSet struct {
	grants []Grant
}

// NewGrantSet builds a grant set; an empty grant name is rejected.
func NewGrantSet(grants ...Grant) (GrantSet, error) {
	seen := make(map[Grant]struct{}, len(grants))
	out := make([]Grant, 0, len(grants))
	for _, grant := range grants {
		if grant == "" {
			return GrantSet{}, fmt.Errorf("%w: empty grant", ErrInvalidPrincipal)
		}
		if _, dup := seen[grant]; dup {
			continue
		}
		seen[grant] = struct{}{}
		out = append(out, grant)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return GrantSet{grants: out}, nil
}

// Has reports whether the grant is present.
func (g GrantSet) Has(grant Grant) bool {
	i := sort.Search(len(g.grants), func(i int) bool { return g.grants[i] >= grant })
	return i < len(g.grants) && g.grants[i] == grant
}

// Len returns the number of grants.
func (g GrantSet) Len() int { return len(g.grants) }

// Grants returns a copy of the grants in sorted order.
func (g GrantSet) Grants() []Grant {
	out := make([]Grant, len(g.grants))
	copy(out, g.grants)
	return out
}

// PrincipalKind discriminates the two closed principal branches.
type PrincipalKind uint8

const (
	// PrincipalKindActor is a human or M2M actor at ingress.
	PrincipalKindActor PrincipalKind = iota + 1
	// PrincipalKindSystem is an allowlisted internal service.
	PrincipalKindSystem
)

// PrincipalContext says who, or which named service, is acting. It never says
// what data may be changed; that is DataScope. The interface is sealed.
type PrincipalContext interface {
	PrincipalKind() PrincipalKind
	sealedPrincipal()
}

// ActorPrincipal is the actor branch: a verified subject, the client it
// authenticated through, the authentication version and the actor-level
// grants carried by the token. It carries no tenant.
type ActorPrincipal struct {
	subject      ActorSubjectId
	client       AuthClientId
	authnVersion uint64
	grants       GrantSet
}

// ActorContext is the actor branch of PrincipalContext as it exists at
// human or M2M ingress, before any tenant admission. Bootstrap routes use
// exactly this and nothing more.
type ActorContext = ActorPrincipal

// NewActorPrincipal builds an actor principal from verified token claims.
func NewActorPrincipal(subject ActorSubjectId, client AuthClientId, authnVersion uint64, grants GrantSet) (ActorPrincipal, error) {
	if subject == "" || client == "" {
		return ActorPrincipal{}, fmt.Errorf("%w: subject and client are required", ErrInvalidPrincipal)
	}
	return ActorPrincipal{subject: subject, client: client, authnVersion: authnVersion, grants: grants}, nil
}

// Subject returns the verified subject.
func (p ActorPrincipal) Subject() ActorSubjectId { return p.subject }

// Client returns the verified client.
func (p ActorPrincipal) Client() AuthClientId { return p.client }

// AuthnVersion returns the authentication version.
func (p ActorPrincipal) AuthnVersion() uint64 { return p.authnVersion }

// Grants returns the actor-level grant set.
func (p ActorPrincipal) Grants() GrantSet { return p.grants }

// IsZero reports whether the principal was not constructed.
func (p ActorPrincipal) IsZero() bool { return p.subject == "" }

// PrincipalKind returns PrincipalKindActor.
func (ActorPrincipal) PrincipalKind() PrincipalKind { return PrincipalKindActor }

func (ActorPrincipal) sealedPrincipal() {}

// SystemPrincipal is the system branch: an allowlisted internal service
// bound to one policy version and exactly one command family. It cannot
// invent an actor or inherit a membership.
type SystemPrincipal struct {
	service       ServiceId
	policyVersion uint64
	commandFamily string
}

// NewSystemPrincipal builds a system principal.
func NewSystemPrincipal(service ServiceId, policyVersion uint64, commandFamily string) (SystemPrincipal, error) {
	if service == "" || commandFamily == "" {
		return SystemPrincipal{}, fmt.Errorf("%w: service and command family are required", ErrInvalidPrincipal)
	}
	return SystemPrincipal{service: service, policyVersion: policyVersion, commandFamily: commandFamily}, nil
}

// Service returns the service identity.
func (p SystemPrincipal) Service() ServiceId { return p.service }

// PolicyVersion returns the policy version the service is bound to.
func (p SystemPrincipal) PolicyVersion() uint64 { return p.policyVersion }

// CommandFamily returns the single command family the service may issue.
func (p SystemPrincipal) CommandFamily() string { return p.commandFamily }

// IsZero reports whether the principal was not constructed.
func (p SystemPrincipal) IsZero() bool { return p.service == "" }

// PrincipalKind returns PrincipalKindSystem.
func (SystemPrincipal) PrincipalKind() PrincipalKind { return PrincipalKindSystem }

func (SystemPrincipal) sealedPrincipal() {}
