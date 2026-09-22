package application

import (
	"context"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
)

// Validating a source and collecting from one: the two use cases that make
// this context read something rather than describe reading it.
//
// They are the Go form of the first two steps the current platform's operator
// guide prescribes (NEWS-002, NEWS-004, NEWS-005). Validation runs the
// connector against the real endpoint and writes nothing, so a source that
// cannot be read is never registered and an operator sees why before they
// commit to it. Collection is a run: admitted, started, fed by what the
// connector returned, and ended.
//
// Neither is available unless a composition root wired a connector. A
// deployable that does not read sources is built without one and refuses both,
// which is the same shape the platform families use: a seam nobody wired
// answers nothing rather than answering by default.

// ValidateSourceCommand previews a source without creating it.
//
// It names the endpoint and method directly rather than a stored policy id,
// because the whole point is to run before anything is stored. The user agent
// is the one the policy would promise; a validation that identified this
// platform differently from the eventual run would be validating a different
// request (P-31).
type ValidateSourceCommand struct {
	AssertedTenant string
	Endpoint       string
	Method         string
	UserAgent      string
	// MaxItems bounds the preview. It is small by default because a preview
	// is for a person to read, not for a machine to consume.
	MaxItems uint32
}

// DefaultPreviewItems is how much of a source a validation shows when the
// command names no bound.
const DefaultPreviewItems uint32 = 5

// ValidationResult is what an operator is shown before they save a source.
//
// It carries no bodies. A preview proves the source is readable and shows what
// the items look like; handing an operator's screen the untrusted bytes would
// make the preview the first thing to render them (P-13).
type ValidationResult struct {
	Readable  bool
	ItemCount int
	Warnings  []string
	Items     []ValidationItem
}

// ValidationItem is one previewed item, without its body.
type ValidationItem struct {
	SourceItemId string
	Title        string
	Link         string
	PublishedAt  time.Time
	// BodyBytes is how large the item's stored body would be, so an operator
	// can see that a source returns empty items before they register it.
	BodyBytes int
}

// CollectCommand runs one collection against a registered, enabled policy.
type CollectCommand struct {
	AssertedTenant string
	SourcePolicyId string
	RunId          string
	BatchLimit     uint32
}

// CollectResult is the run as it ended, plus what the connector reported.
type CollectResult struct {
	Run      RunResult
	Stored   int
	Warnings []string
}

// ValidateSource reads a source and reports what it found, creating nothing.
//
// It requires the administration grant rather than the read grant: a validation
// makes this platform issue a request to a host an operator chose, which is an
// act with an outside effect even though it stores nothing.
func (s *Service) ValidateSource(ctx context.Context, tctx sk.TenantContext, cmd ValidateSourceCommand) (ValidationResult, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantAdmin)
	if err != nil {
		return ValidationResult{}, err
	}
	if s.fetcher == nil {
		return ValidationResult{}, newError(CodeMisconfigured, "this deployable has no source connector wired; it cannot read a source")
	}
	method, err := domain.ParseMethod(cmd.Method)
	if err != nil {
		return ValidationResult{}, refusal(err)
	}
	endpoint, err := domain.ParseEndpoint(cmd.Endpoint)
	if err != nil {
		return ValidationResult{}, refusal(err)
	}
	agent, err := domain.ParseUserAgent(cmd.UserAgent)
	if err != nil {
		return ValidationResult{}, refusal(err)
	}
	limit := cmd.MaxItems
	if limit == 0 {
		limit = DefaultPreviewItems
	}

	fetched, err := s.fetcher.Fetch(ctx, scope, FetchRequest{
		Endpoint:  endpoint.String(),
		Method:    method,
		UserAgent: agent.String(),
		MaxItems:  limit,
	})
	if err != nil {
		return ValidationResult{Readable: false}, connectorError(err, "validating the source")
	}

	out := ValidationResult{Readable: true, ItemCount: len(fetched.Items), Warnings: fetched.Warnings}
	for _, item := range fetched.Items {
		out.Items = append(out.Items, ValidationItem{
			SourceItemId: item.SourceItemId,
			Title:        item.Title,
			Link:         item.Link,
			PublishedAt:  item.PublishedAt,
			BodyBytes:    len(item.Body),
		})
	}
	if out.ItemCount == 0 {
		out.Warnings = append(out.Warnings,
			"the source was reachable and returned no usable items; saving it would register a source that collects nothing")
	}
	return out, nil
}

// Collect runs one collection: it starts a run, reads the source, records what
// it read, and ends the run either way.
//
// The run is always ended. A connector failure fails the run with the class the
// client reported rather than leaving it fetching forever, because a run that
// never terminates is a run nothing can reconcile. What was collected before a
// failure stays on the run: the aggregate says so, and it is true — those bytes
// were read.
//
// Collection is idempotent within a run and deliberately not across runs. A
// run refuses a source item id it has already accepted; two runs over the same
// feed will both collect the same items, because deciding that two collected
// items are one story is Deduplication's judgement and not a connector's
// (P-01). Delivery here is at least once with idempotent effects; nothing in
// this path claims otherwise.
func (s *Service) Collect(ctx context.Context, tctx sk.TenantContext, cmd CollectCommand) (CollectResult, error) {
	scope, err := s.scopeFor(tctx, cmd.AssertedTenant, GrantAdmin)
	if err != nil {
		return CollectResult{}, err
	}
	if s.fetcher == nil || s.rawItems == nil {
		return CollectResult{}, newError(CodeMisconfigured, "this deployable has no source connector wired; it cannot collect")
	}
	policyId, err := domain.ParseSourcePolicyId(cmd.SourcePolicyId)
	if err != nil {
		return CollectResult{}, wrapError(CodeInvalidCommand, err, "the command names no valid source policy id")
	}
	policy, err := s.policies.Load(ctx, scope, policyId)
	if err != nil {
		return CollectResult{}, storeError(err, "loading the source policy")
	}
	if !policy.Scope().Equal(scope) {
		return CollectResult{}, newError(CodeNotAdmitted, "the stored policy belongs to another scope")
	}

	// The run is admitted through the ordinary use case, so a disabled policy,
	// a moved subscription and a stale definition all refuse here exactly as
	// they refuse a hand-started run.
	started, err := s.StartRun(ctx, tctx, StartRunCommand{
		AssertedTenant: cmd.AssertedTenant,
		SourcePolicyId: cmd.SourcePolicyId,
		RunId:          cmd.RunId,
		BatchLimit:     cmd.BatchLimit,
	})
	if err != nil {
		return CollectResult{}, err
	}

	fetched, err := s.fetcher.Fetch(ctx, scope, FetchRequest{
		Endpoint:  policy.Endpoint().String(),
		Method:    policy.Method(),
		UserAgent: policy.Compliance().UserAgent().String(),
		MaxItems:  started.BatchLimit,
	})
	if err != nil {
		failed, failErr := s.FailRun(ctx, tctx, FinishRunCommand{
			AssertedTenant:  cmd.AssertedTenant,
			RunId:           started.RunId,
			ExpectedVersion: started.Version,
			Reason:          collectFailureReason(err),
		})
		if failErr != nil {
			return CollectResult{}, failErr
		}
		return CollectResult{Run: failed}, connectorError(err, "reading the source")
	}

	current := started
	stored := 0
	for _, item := range fetched.Items {
		rawId, err := domain.ParseRawItemId("raw_" + s.ids.NewId())
		if err != nil {
			return CollectResult{}, wrapError(CodeInvalidCommand, err, "minting a raw item id")
		}
		hash := sk.ContentHashOf(item.Body)
		// The body is stored before the receipt is recorded. A body with no
		// receipt is an orphan a sweep can find and remove; a receipt with no
		// body is evidence pointing at nothing, which nothing can repair.
		if err := s.rawItems.Put(ctx, scope, rawId, RawItem{
			ContentHash: hash,
			MediaType:   item.MediaType,
			Body:        item.Body,
		}); err != nil {
			return CollectResult{}, storeError(err, "storing a collected body")
		}
		recorded, err := s.RecordItem(ctx, tctx, RecordItemCommand{
			AssertedTenant:  cmd.AssertedTenant,
			RunId:           current.RunId,
			ExpectedVersion: current.Version,
			RawItemId:       rawId.String(),
			SourceItemId:    item.SourceItemId,
			ContentHash:     hash.String(),
			ObjectClass:     collectedObjectClass,
			FetchedAt:       s.clock.Now(),
		})
		if err != nil {
			return CollectResult{}, err
		}
		current = recorded
		stored++
	}

	completed, err := s.CompleteRun(ctx, tctx, FinishRunCommand{
		AssertedTenant:  cmd.AssertedTenant,
		RunId:           current.RunId,
		ExpectedVersion: current.Version,
	})
	if err != nil {
		return CollectResult{}, err
	}
	return CollectResult{Run: completed, Stored: stored, Warnings: fetched.Warnings}, nil
}

// collectedObjectClass is what a collected item is until something validates
// it. It is deliberately one value: this context does not classify what it
// collected, it records that it collected something (P-13).
const collectedObjectClass = "raw-source-item"

// collectFailureReason is what a failed run records. It is the connector's own
// reason, never the upstream's words: an error message from outside the
// platform is untrusted input and a run's terminal reason is evidence.
func collectFailureReason(err error) string {
	if reason := ReasonOf(err); reason != "" {
		return "the source could not be read: " + string(reason)
	}
	return "the source could not be read"
}

// connectorError maps a connector refusal onto this context's codes. A request
// this platform declined to make, or a document it cannot read as the method
// promised, is the caller's to fix; everything else is the read being refused.
func connectorError(err error, doing string) error {
	switch ReasonOf(err) {
	case FetchRefusedLocally, FetchUnreadable:
		return wrapError(CodeInvalidCommand, err, "%s: %s", doing, ReasonOf(err))
	case "":
		return wrapError(CodeRefused, err, "%s", doing)
	default:
		return wrapError(CodeRefused, err, "%s: %s", doing, ReasonOf(err))
	}
}
