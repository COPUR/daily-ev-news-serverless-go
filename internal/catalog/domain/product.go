package domain

import (
	"strings"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// ProductDraft is everything needed to mint a product, and nothing else.
//
// It deliberately carries no scope, no identity and no version. Those are the
// aggregate's to assign: a caller that could supply them could mint a product
// into another tenant, or overwrite one that already exists.
type ProductDraft struct {
	Sku      Sku
	Name     Name
	Vendor   ReferenceRef
	Category ReferenceRef
	Price    sk.Money
}

// Reclassification is the evidence one category change leaves behind.
//
// It names both ends, the actor and the reason. A rollback that cannot say what
// to restore is not a rollback, and one that cannot say who asked for the
// original change is not evidence.
type Reclassification struct {
	From   ReferenceRef
	To     ReferenceRef
	Actor  string
	Reason Reason
	At     time.Time
	Run    MigrationRunId
}

// Product is one item in a tenant's catalogue, with its stock held inside.
//
// Inventory is part of this aggregate rather than a neighbour of it, because a
// stock level is meaningless apart from the product it counts and the two have
// to change together. Vendors, categories and warehouses are held as references
// and never created here: this context counts stock and classifies products, it
// does not run warehouses or own the vendor list (P-01).
//
// Every mutating method is copy-on-write and returns the new value plus the
// facts it produced, so a caller cannot half-apply a change, and the facts
// cannot drift from the decision that caused them.
type Product struct {
	scope     sk.DataScope
	id        ProductId
	sku       Sku
	name      Name
	vendor    ReferenceRef
	category  ReferenceRef
	price     sk.Money
	inventory []InventoryLevel
	state     ProductState
	version   uint64
	lastMove  *Reclassification
}

// NewProduct mints a product inside a scope at version 1.
func NewProduct(scope sk.DataScope, id ProductId, draft ProductDraft, at time.Time) (*Product, []Event, error) {
	if err := scope.Validate(); err != nil {
		return nil, nil, newError(CodeInvalidProduct, "a product is minted inside a scope: %v", err)
	}
	if id.IsZero() {
		return nil, nil, newError(CodeInvalidId, "a product needs an identity")
	}
	if draft.Sku.IsZero() {
		return nil, nil, newError(CodeInvalidSku, "a product carries the vendor's SKU")
	}
	if draft.Name.IsZero() {
		return nil, nil, newError(CodeInvalidProduct, "a product has a name")
	}
	if draft.Vendor.IsZero() {
		return nil, nil, newError(CodeInvalidReference, "a product names its vendor")
	}
	if draft.Category.IsZero() {
		return nil, nil, newError(CodeInvalidReference, "a product names its category")
	}
	if err := validPrice(draft.Price); err != nil {
		return nil, nil, err
	}

	product := &Product{
		scope:    scope,
		id:       id,
		sku:      draft.Sku,
		name:     draft.Name,
		vendor:   draft.Vendor,
		category: draft.Category,
		price:    draft.Price,
		state:    StateActive,
		version:  1,
	}
	return product, []Event{productEvent(EventProductCreated, product, at)}, nil
}

func validPrice(price sk.Money) error {
	if price.IsZero() && price.Micro() == 0 && price.Currency() == "" {
		return newError(CodeInvalidPrice, "a product has a price")
	}
	if price.IsNegative() {
		return newError(CodeInvalidPrice, "a price cannot be negative")
	}
	if !price.Currency().IsValid() {
		return newError(CodeInvalidPrice, "a price carries a valid currency")
	}
	return nil
}

// Scope returns the scope this product belongs to.
func (p *Product) Scope() sk.DataScope { return p.scope }

// Id returns the product identity.
func (p *Product) Id() ProductId { return p.id }

// Sku returns the vendor's identifier.
func (p *Product) Sku() Sku { return p.sku }

// Name returns the display name.
func (p *Product) Name() Name { return p.name }

// Vendor returns the vendor reference.
func (p *Product) Vendor() ReferenceRef { return p.vendor }

// Category returns the current category reference.
func (p *Product) Category() ReferenceRef { return p.category }

// Price returns the current price.
func (p *Product) Price() sk.Money { return p.price }

// State returns the lifecycle position.
func (p *Product) State() ProductState { return p.state }

// Version returns the aggregate version, which every governed command checks.
func (p *Product) Version() uint64 { return p.version }

// Inventory returns a copy of the stock levels, so a caller cannot reach in and
// change the aggregate's own slice.
func (p *Product) Inventory() []InventoryLevel {
	return append([]InventoryLevel(nil), p.inventory...)
}

// TotalOnHand sums stock across every warehouse.
func (p *Product) TotalOnHand() int64 {
	var total int64
	for _, level := range p.inventory {
		total += level.onHand
	}
	return total
}

// OnHandAt returns the stock at one warehouse, and false when the product is
// not stocked there. Absent is deliberately distinguishable from zero: "we do
// not stock this here" and "we are out of it here" are different answers.
func (p *Product) OnHandAt(warehouse ReferenceRef) (int64, bool) {
	if warehouse.IsZero() {
		return 0, false
	}
	for _, level := range p.inventory {
		if level.warehouse.Equal(warehouse) {
			return level.onHand, true
		}
	}
	return 0, false
}

// LastReclassification returns the evidence from the most recent category
// change, and false when the product has never been reclassified.
func (p *Product) LastReclassification() (Reclassification, bool) {
	if p.lastMove == nil {
		return Reclassification{}, false
	}
	return *p.lastMove, true
}

// AssertScope refuses any scope but this product's own.
//
// It is what a repository calls on the way back out, so a row fetched under the
// wrong key is caught here rather than being returned to a caller who would
// have no way to tell.
func (p *Product) AssertScope(scope sk.DataScope) error {
	if err := scope.Validate(); err != nil {
		return newError(CodeScopeMismatch, "the asserted scope is not usable: %v", err)
	}
	if !p.scope.Equal(scope) {
		return newError(CodeScopeMismatch, "this product belongs to another scope")
	}
	return nil
}

func (p *Product) requireVersion(expected uint64) error {
	if p.version != expected {
		return newError(CodeVersionConflict, "product is at version %d, command expected %d", p.version, expected)
	}
	return nil
}

func requireActor(actor string) (string, error) {
	trimmed := strings.TrimSpace(actor)
	if trimmed == "" {
		return "", newError(CodeInvalidActor, "a governed command names the actor that issued it")
	}
	return trimmed, nil
}

func (p *Product) copy() *Product {
	next := *p
	next.inventory = append([]InventoryLevel(nil), p.inventory...)
	next.version = p.version + 1
	return &next
}

// Reclassify moves a product to another category.
//
// It is version-checked, actor-bound and evidence-producing, which is what the
// route disposition requires of it. The actor is a parameter rather than
// something read from the command body: a caller-supplied actor field is the
// confused-deputy pattern this context's current routes are recorded as having
// (finding A-1), and the application layer takes this value from the verified
// tenant context instead.
//
// Moving to the category it already has is refused rather than absorbed,
// because such a "move" would record rollback evidence that restores nothing.
func (p *Product) Reclassify(to ReferenceRef, actor string, reason Reason, expected uint64, at time.Time) (*Product, []Event, error) {
	if err := p.requireVersion(expected); err != nil {
		return nil, nil, err
	}
	if p.state != StateActive {
		return nil, nil, newError(CodeInvalidTransition, "a %s product is not reclassified", strings.ToLower(string(p.state)))
	}
	trimmedActor, err := requireActor(actor)
	if err != nil {
		return nil, nil, err
	}
	if reason.IsZero() {
		return nil, nil, newError(CodeInvalidReason, "a reclassification records why it was issued")
	}
	if to.IsZero() {
		return nil, nil, newError(CodeInvalidReference, "a reclassification names its target category")
	}
	if p.category.Equal(to) {
		return nil, nil, newError(CodeInvalidTransition, "the product is already in that category")
	}

	next := p.copy()
	next.category = to
	next.lastMove = &Reclassification{
		From:   p.category,
		To:     to,
		Actor:  trimmedActor,
		Reason: reason,
		At:     at.UTC(),
	}
	return next, []Event{productEvent(EventProductReclassified, next, at)}, nil
}

// RestoreCategory puts a product back where a reclassification found it.
//
// It exists so a migration rollback has a way to undo its own work without
// being able to set a category to anything it likes: the caller supplies the
// run it is undoing and the value that run recorded, and this method refuses
// unless the product's own evidence agrees.
func (p *Product) RestoreCategory(run MigrationRunId, from ReferenceRef, actor string, reason Reason, expected uint64, at time.Time) (*Product, []Event, error) {
	if err := p.requireVersion(expected); err != nil {
		return nil, nil, err
	}
	if _, err := requireActor(actor); err != nil {
		return nil, nil, err
	}
	if reason.IsZero() {
		return nil, nil, newError(CodeInvalidReason, "a rollback records why it was issued")
	}
	if p.lastMove == nil {
		return nil, nil, newError(CodeNothingToRollBack, "this product has not been reclassified")
	}
	if !p.lastMove.Run.Equal(run) || run.IsZero() {
		return nil, nil, newError(CodeNothingToRollBack, "this product was not changed by that run")
	}
	if !p.lastMove.From.Equal(from) {
		return nil, nil, newError(CodeInvalidMigration, "the run's evidence does not match this product's own")
	}

	next := p.copy()
	next.category = from
	next.lastMove = nil
	return next, []Event{productEvent(EventProductReclassified, next, at)}, nil
}

// AttributeToRun stamps a reclassification with the run that performed it, so a
// rollback can later find exactly the products one run touched.
func (p *Product) AttributeToRun(run MigrationRunId) (*Product, error) {
	if run.IsZero() {
		return nil, newError(CodeInvalidMigration, "a run attribution names the run")
	}
	if p.lastMove == nil {
		return nil, newError(CodeInvalidMigration, "this product has no reclassification to attribute")
	}
	next := *p
	next.inventory = append([]InventoryLevel(nil), p.inventory...)
	move := *p.lastMove
	move.Run = run
	next.lastMove = &move
	return &next, nil
}

// SetInventory replaces the stock levels wholesale.
//
// Replacement rather than adjustment is deliberate: a catalogue import states
// what the stock is, not how it changed, and applying a delta to a number the
// importer never saw is how stock drifts. The same warehouse appearing twice is
// a broken import rather than a sum, so it is refused.
func (p *Product) SetInventory(levels []InventoryLevel, expected uint64, at time.Time) (*Product, []Event, error) {
	if err := p.requireVersion(expected); err != nil {
		return nil, nil, err
	}
	if p.state != StateActive {
		return nil, nil, newError(CodeInvalidTransition, "a %s product is not restocked", strings.ToLower(string(p.state)))
	}
	if len(levels) > MaxInventoryLevels {
		return nil, nil, newError(CodeInvalidInventory, "a product is stocked in at most %d warehouses", MaxInventoryLevels)
	}
	seen := make(map[string]struct{}, len(levels))
	for _, level := range levels {
		if level.IsZero() {
			return nil, nil, newError(CodeInvalidInventory, "a stock level names its warehouse")
		}
		key := level.warehouse.String()
		if _, duplicate := seen[key]; duplicate {
			return nil, nil, newError(CodeInvalidInventory, "warehouse %q appears twice; that is a broken import, not a sum", key)
		}
		seen[key] = struct{}{}
	}

	next := p.copy()
	next.inventory = append([]InventoryLevel(nil), levels...)
	return next, []Event{productEvent(EventProductRestocked, next, at)}, nil
}

// Reprice changes the price, keeping the currency.
//
// A currency change is refused rather than applied. Replacing EUR 19.99 with
// USD 19.99 is not a price change; it is a different product record, and
// letting it through as a reprice would silently restate every historical
// figure that was compared against it.
func (p *Product) Reprice(price sk.Money, expected uint64, at time.Time) (*Product, []Event, error) {
	if err := p.requireVersion(expected); err != nil {
		return nil, nil, err
	}
	if p.state != StateActive {
		return nil, nil, newError(CodeInvalidTransition, "a %s product is not repriced", strings.ToLower(string(p.state)))
	}
	if err := validPrice(price); err != nil {
		return nil, nil, err
	}
	if !p.price.SameCurrency(price) {
		return nil, nil, newError(CodeInvalidPrice, "a currency change is not a price change")
	}

	next := p.copy()
	next.price = price
	return next, []Event{productEvent(EventProductRepriced, next, at)}, nil
}

// Discontinue withdraws a product from sale.
func (p *Product) Discontinue(actor string, reason Reason, expected uint64, at time.Time) (*Product, []Event, error) {
	if err := p.requireVersion(expected); err != nil {
		return nil, nil, err
	}
	if !p.state.canMoveTo(StateDiscontinued) {
		return nil, nil, newError(CodeInvalidTransition, "a %s product cannot be discontinued", strings.ToLower(string(p.state)))
	}
	if _, err := requireActor(actor); err != nil {
		return nil, nil, err
	}
	if reason.IsZero() {
		return nil, nil, newError(CodeInvalidReason, "withdrawing a product records why")
	}

	next := p.copy()
	next.state = StateDiscontinued
	return next, []Event{productEvent(EventProductDiscontinued, next, at)}, nil
}
