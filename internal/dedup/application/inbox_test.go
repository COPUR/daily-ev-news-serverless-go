package application_test

import (
	"errors"
	"testing"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/dedup/application"
)

// An inbox claim names a consumer this context has and the message it
// consumed; anything else is refused before it can reach a key.
func TestAnInboxClaimNamesAKnownConsumerAndAMessage(t *testing.T) {
	claim, err := application.NewInboxClaim(application.ConsumerArticleProjector, "evt_2m9q4x7k3b8vn5htgpr61z")
	if err != nil {
		t.Fatalf("NewInboxClaim: %v", err)
	}
	if claim.Consumer() != application.ConsumerArticleProjector || claim.MessageId() != "evt_2m9q4x7k3b8vn5htgpr61z" || claim.IsZero() {
		t.Errorf("the claim is %+v", claim)
	}
	if !(application.InboxClaim{}).IsZero() {
		t.Error("the zero claim is not zero")
	}
	for name, build := range map[string]func() error{
		"an unknown consumer": func() error { _, err := application.NewInboxClaim("raw-item-normalizer", "evt_1"); return err },
		"no message": func() error {
			_, err := application.NewInboxClaim(application.ConsumerArticleProjector, "")
			return err
		},
	} {
		if err := build(); !errors.Is(err, application.ErrInvalidCommand) {
			t.Errorf("a claim with %s = %v, want ErrInvalidCommand", name, err)
		}
	}
}
