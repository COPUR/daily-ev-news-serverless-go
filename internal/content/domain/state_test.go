package domain_test

import (
	"errors"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
)

// The transition table is the specification. This test enumerates every
// ordered pair of states, so a new state or a quietly widened transition
// cannot be added without this test being updated deliberately.
func TestEditorialStateTransitionTableIsExhaustive(t *testing.T) {
	all := domain.AllEditorialStates()
	if len(all) != 5 {
		t.Fatalf("got %d states, want 5", len(all))
	}

	legal := map[domain.EditorialState]map[domain.EditorialState]domain.EditorialAction{
		domain.StateDraft: {
			domain.StateUnderReview: domain.ActionSubmitForReview,
			domain.StateArchived:    domain.ActionArchive,
		},
		domain.StateUnderReview: {
			domain.StateDraft:    domain.ActionReject,
			domain.StateApproved: domain.ActionApprove,
		},
		domain.StateApproved: {
			domain.StateDraft:     domain.ActionWithdrawApproval,
			domain.StatePublished: domain.ActionPublish,
		},
		domain.StatePublished: {
			domain.StateArchived: domain.ActionArchive,
		},
		domain.StateArchived: {},
	}

	for _, from := range all {
		for _, to := range all {
			wantAction, wantLegal := legal[from][to]
			gotAction, gotLegal := domain.Transition(from, to)
			if gotLegal != wantLegal {
				t.Errorf("Transition(%s, %s) legal = %v, want %v", from, to, gotLegal, wantLegal)
				continue
			}
			if wantLegal && gotAction != wantAction {
				t.Errorf("Transition(%s, %s) action = %s, want %s", from, to, gotAction, wantAction)
			}
		}
	}
}

func TestIllegalTransitionIsATypedErrorNotASilentNoOp(t *testing.T) {
	err := domain.CheckTransition(domain.StateDraft, domain.StatePublished)
	if err == nil {
		t.Fatal("DRAFT -> PUBLISHED was accepted")
	}
	if !errors.Is(err, domain.ErrIllegalTransition) {
		t.Errorf("error = %v, want ErrIllegalTransition", err)
	}
	if err := domain.CheckTransition(domain.StateDraft, domain.StateUnderReview); err != nil {
		t.Errorf("legal transition rejected: %v", err)
	}
}

// Staying put is not a transition: a repeated command must be refused, not
// silently absorbed.
func TestSelfTransitionIsAlwaysIllegal(t *testing.T) {
	for _, s := range domain.AllEditorialStates() {
		if _, ok := domain.Transition(s, s); ok {
			t.Errorf("Transition(%s, %s) is legal; a repeated command would be a silent no-op", s, s)
		}
	}
}

func TestArchivedIsTerminal(t *testing.T) {
	for _, to := range domain.AllEditorialStates() {
		if _, ok := domain.Transition(domain.StateArchived, to); ok {
			t.Errorf("ARCHIVED -> %s is legal; ARCHIVED must be terminal", to)
		}
	}
}

func TestParseEditorialStateRejectsUnknownValues(t *testing.T) {
	for _, raw := range []string{"DRAFT", "UNDER_REVIEW", "APPROVED", "PUBLISHED", "ARCHIVED"} {
		if _, err := domain.ParseEditorialState(raw); err != nil {
			t.Errorf("ParseEditorialState(%q) = %v", raw, err)
		}
	}
	for _, raw := range []string{"", "draft", "LIVE", "DELETED", "UNDER-REVIEW"} {
		if _, err := domain.ParseEditorialState(raw); !errors.Is(err, domain.ErrUnknownState) {
			t.Errorf("ParseEditorialState(%q) = %v, want ErrUnknownState", raw, err)
		}
	}
}
