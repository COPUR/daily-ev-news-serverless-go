package application_test

import (
	"context"
	"errors"
	"testing"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/workflowops/domain"
)

// A key reused for a different request is refused, on the first lookup and on
// the lookup after a lost create alike; the same request is answered with the
// earlier run. A claim that names a foreign run, or none, is refused too.
func TestAReusedKeyIsCheckedAgainstTheFirstRequest(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	mine := runFor(t, p.A.Scope)
	unnamed := domain.StartRunFingerprint(domain.RunId{})
	named := domain.StartRunFingerprint(mine.Id())
	begin := func(runs stubRuns, cmd application.StartRunCommand) (application.RunResult, error) {
		t.Helper()
		svc, err := application.NewService(runs, sk.NewFixedClock(time.Now()), sk.NewSequentialIdGenerator())
		if err != nil {
			t.Fatal(err)
		}
		return svc.StartRun(ctx, p.A.Context, cmd)
	}
	byKey := application.StartRunCommand{IdempotencyKey: "k"}
	byKeyAndId := application.StartRunCommand{IdempotencyKey: "k", RunId: mine.Id().String()}

	if res, err := begin(stubRuns{claim: &application.KeyClaim{Run: mine, Fingerprint: unnamed}}, byKey); err != nil || !res.Reused || res.RunId != mine.Id().String() {
		t.Errorf("the same request was not given the earlier run: %+v, %v", res, err)
	}
	if res, err := begin(stubRuns{claim: &application.KeyClaim{Run: mine, Fingerprint: named}}, byKeyAndId); err != nil || !res.Reused {
		t.Errorf("the same named request was not given the earlier run: %+v, %v", res, err)
	}
	if _, err := begin(stubRuns{claim: &application.KeyClaim{Run: mine, Fingerprint: unnamed}}, byKeyAndId); !errors.Is(err, application.ErrIdempotencyMismatch) {
		t.Errorf("a key reused with a run id the first request did not name was not refused: %v", err)
	}
	if _, err := begin(stubRuns{claim: &application.KeyClaim{Run: mine, Fingerprint: named}}, byKey); !errors.Is(err, application.ErrIdempotencyMismatch) {
		t.Errorf("a key reused without the run id the first request named was not refused: %v", err)
	}
	if _, err := begin(stubRuns{claim: &application.KeyClaim{Run: mine}}, byKey); !errors.Is(err, application.ErrIdempotencyMismatch) {
		t.Errorf("a claim with no fingerprint was taken as a match: %v", err)
	}
	if _, err := begin(stubRuns{claim: &application.KeyClaim{Run: mine, Fingerprint: unnamed}}, application.StartRunCommand{IdempotencyKey: "k", RunId: "nope"}); !errors.Is(err, application.ErrInvalidCommand) {
		t.Errorf("a malformed run id was answered from the key claim: %v", err)
	}

	// Create loses to a concurrent request, and the winner's claim is held to
	// the same check.
	lost := false
	if _, err := begin(stubRuns{createErr: application.ErrAlreadyExists, created: &lost,
		claimAfterCreate: &application.KeyClaim{Run: mine, Fingerprint: named}}, byKey); !errors.Is(err, application.ErrIdempotencyMismatch) {
		t.Errorf("a create lost to a different request returned its run: %v", err)
	}
	lost = false
	if res, err := begin(stubRuns{createErr: application.ErrAlreadyExists, created: &lost,
		claimAfterCreate: &application.KeyClaim{Run: mine, Fingerprint: unnamed}}, byKey); err != nil || !res.Reused {
		t.Errorf("a create lost to the same request did not return the winner: %+v, %v", res, err)
	}

	// Defence in depth: a foreign run, or no run, behind a claim is refused.
	theirs := runFor(t, p.B.Scope)
	if _, err := begin(stubRuns{claim: &application.KeyClaim{Run: theirs, Fingerprint: unnamed}}, byKey); !errors.Is(err, application.ErrNotAdmitted) {
		t.Errorf("tenant A was given tenant B's run through a key claim: %v", err)
	}
	if _, err := begin(stubRuns{claim: &application.KeyClaim{Fingerprint: unnamed}}, byKey); !errors.Is(err, application.ErrRefused) {
		t.Errorf("a claim naming no run was answered: %v", err)
	}
}
