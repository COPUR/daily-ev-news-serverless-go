// Package keygrammar renders every DynamoDB key form ADR-0003 names, and is the
// only package outside the shared kernel that may spell a TENANT# or PLATFORM#
// prefix (ADR-0003 clauses 2 and 3, and clause 11 as proposed by the data key
// plan's DKP-00 amendment; P-06, P-16).
//
// It exists because each bounded context used to build its own keys from
// DataScope.String() plus a suffix, and each one invented a different layout:
// a partition per tenant instead of per aggregate, history as a growing list,
// key times that did not sort, an outbox sequence held in memory. The data key
// design review (backlog DKB-01..DKB-13) found all of them, and nothing had
// failed, because nothing checked. This package is the one place the grammar
// lives, and tools/archcheck's key-grammar rule refuses a hand-built prefix
// anywhere else. That makes a drifted key a build failure instead of a review
// finding.
//
// The forms:
//
//	base partition      TENANT#<tenantId>#<TYPE>#<aggregateId>      TenantAggregate
//	namespaced (DATA-11) TENANT#<tenantId>#<NS>#<TYPE>#<aggregateId> TenantNamespacedAggregate
//	platform partition  PLATFORM#<TYPE>#<aggregateId>               PlatformAggregate
//	tenant index        TENANT#<tenantId>#<KIND>#<value>...         TenantIndex
//	platform index      PLATFORM#<KIND>#<value>...                  PlatformIndex
//	inventory index     TENANT#<tenantId>#INVENTORY#<bucket>        Inventory
//	sort keys           META | <CHILD>#<020d> | OUTBOX#V#<020d>#<03d> Meta, Child, Outbox
//	key time            2006-01-02T15:04:05.000000000Z (UTC)         KeyTime
//	day bucket          2006-01-02 (UTC)                             DayBucket
//	fixed bucket        00..99                                       FixedBucket
//
// Every builder takes a sharedkernel.DataScope and refuses one that is unset or
// of the wrong kind, so a tenant form can never be rendered for the platform
// scope or the other way round. Every segment is checked: a type or kind is an
// upper-case constant, and a value is printable ASCII with no '#'. Because no
// part can contain the separator, two different inputs to one builder can never
// render the same key, and splitting a key on '#' returns exactly the parts it
// was built from; the fuzz targets hold both properties. Different builders
// fill different key attributes — a base partition and an index partition are
// never compared — so the grammar does not need them disjoint from each other.
//
// The package decides no layout. Which aggregate lives under which type, which
// index a query needs and how many buckets a table uses are decided per
// context by ADR-0003's named-query rule. It imports the standard library and
// the shared kernel only, and knows nothing about any bounded context.
//
// Everything here is Proposed code written under the implementation exception
// (ADR-0021); it is backed by in-memory adapters and provisions nothing.
package keygrammar
