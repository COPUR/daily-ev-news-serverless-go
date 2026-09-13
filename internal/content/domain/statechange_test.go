package domain_test

import (
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
)

// stateChanger is what a consumer of a transition binds to.
type stateChanger interface {
	domain.Event
	Change() domain.StateChange
}

// Every event that announces a transition says which transition it was. One of
// them cannot be derived from the event name at all: ARCHIVED is reachable
// from DRAFT and from PUBLISHED, so an event that omitted the transition would
// make those two indistinguishable to a consumer.
func TestEveryStateChangeEventCarriesItsTransition(t *testing.T) {
	cases := []struct {
		name  string
		drive func(h *harness) []domain.Event
		want  domain.StateChange
	}{
		{"submit", func(h *harness) []domain.Event {
			ev, err := h.article.SubmitForReview(h.actor, h.article.Version(), h.tick())
			if err != nil {
				h.t.Fatal(err)
			}
			return ev
		}, domain.StateChange{From: domain.StateDraft, To: domain.StateUnderReview}},

		{"reject", func(h *harness) []domain.Event {
			if _, err := h.article.SubmitForReview(h.actor, h.article.Version(), h.tick()); err != nil {
				h.t.Fatal(err)
			}
			ev, err := h.article.Reject(h.actor, "not ready", h.article.Version(), h.tick())
			if err != nil {
				h.t.Fatal(err)
			}
			return ev
		}, domain.StateChange{From: domain.StateUnderReview, To: domain.StateDraft}},

		{"approve", func(h *harness) []domain.Event {
			if _, err := h.article.SubmitForReview(h.actor, h.article.Version(), h.tick()); err != nil {
				h.t.Fatal(err)
			}
			rev := h.article.CurrentRevision()
			ev, err := h.article.Approve(h.actor, rev.Number(), rev.ContentHash(), h.cover, h.article.Version(), h.tick())
			if err != nil {
				h.t.Fatal(err)
			}
			return ev
		}, domain.StateChange{From: domain.StateUnderReview, To: domain.StateApproved}},

		{"withdraw", func(h *harness) []domain.Event {
			h.toApproved()
			ev, err := h.article.WithdrawApproval(h.actor, h.article.Version(), h.tick())
			if err != nil {
				h.t.Fatal(err)
			}
			return ev
		}, domain.StateChange{From: domain.StateApproved, To: domain.StateDraft}},

		{"publish", func(h *harness) []domain.Event {
			h.toApproved()
			ev, err := h.article.Publish(h.actor, h.tick(), h.article.Version(), h.now)
			if err != nil {
				h.t.Fatal(err)
			}
			return ev
		}, domain.StateChange{From: domain.StateApproved, To: domain.StatePublished}},

		{"archive from draft", func(h *harness) []domain.Event {
			ev, err := h.article.Archive(h.actor, h.article.Version(), h.tick())
			if err != nil {
				h.t.Fatal(err)
			}
			return ev
		}, domain.StateChange{From: domain.StateDraft, To: domain.StateArchived}},

		{"archive from published", func(h *harness) []domain.Event {
			h.toApproved()
			if _, err := h.article.Publish(h.actor, h.tick(), h.article.Version(), h.now); err != nil {
				h.t.Fatal(err)
			}
			ev, err := h.article.Archive(h.actor, h.article.Version(), h.tick())
			if err != nil {
				h.t.Fatal(err)
			}
			return ev
		}, domain.StateChange{From: domain.StatePublished, To: domain.StateArchived}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			events := tc.drive(h)
			if len(events) == 0 {
				t.Fatal("no event was produced")
			}
			last, ok := events[len(events)-1].(stateChanger)
			if !ok {
				t.Fatalf("%T does not announce a transition", events[len(events)-1])
			}
			if got := last.Change(); got != tc.want {
				t.Errorf("transition = %+v, want %+v", got, tc.want)
			}
			// A transition the table calls illegal would be worse than none.
			if err := domain.CheckTransition(tc.want.From, tc.want.To); err != nil {
				t.Errorf("the event announces an illegal transition: %v", err)
			}
		})
	}
}
