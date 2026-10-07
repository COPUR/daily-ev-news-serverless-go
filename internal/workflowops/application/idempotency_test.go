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

// A key already used is judged by the run id the new request names, on the
// first lookup and on the lookup after a lost create alike: no run id, or the
// claimed run's own, is the same intent and gets the earlier run; another run
// id is refused. The stored fingerprint is a record of the first request and
// does not decide (#58's rule). A claim that names a foreign run, or none, is
// refused too.
func TestAReusedKeyIsJudgedByTheRunIdItNames(t *testing.T) {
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
	byKeyAndOther := application.StartRunCommand{IdempotencyKey: "k", RunId: otherRun}

	for _, first := range []domain.RequestFingerprint{unnamed, named, {}} {
		for _, cmd := range []application.StartRunCommand{byKey, byKeyAndId} {
			if res, err := begin(stubRuns{claim: &application.KeyClaim{Run: mine, Fingerprint: first}}, cmd); err != nil || !res.Reused || res.RunId != mine.Id().String() {
				t.Errorf("run id %q after a first request %v was not given the earlier run: %+v, %v", cmd.RunId, first, res, err)
			}
		}
		if _, err := begin(stubRuns{claim: &application.KeyClaim{Run: mine, Fingerprint: first}}, byKeyAndOther); !errors.Is(err, application.ErrIdempotencyMismatch) {
			t.Errorf("a key reused for another run after a first request %v was not refused: %v", first, err)
		}
	}
	if _, err := begin(stubRuns{claim: &application.KeyClaim{Run: mine, Fingerprint: unnamed}}, application.StartRunCommand{IdempotencyKey: "k", RunId: "nope"}); !errors.Is(err, application.ErrInvalidCommand) {
		t.Errorf("a malformed run id was answered from the key claim: %v", err)
	}

	// Create loses to a concurrent request, and the winner's claim is held to
	// the same rule.
	lost := false
	if _, err := begin(stubRuns{createErr: application.ErrAlreadyExists, created: &lost,
		claimAfterCreate: &application.KeyClaim{Run: mine, Fingerprint: named}}, byKeyAndOther); !errors.Is(err, application.ErrIdempotencyMismatch) {
		t.Errorf("a create lost to a start of another run returned its run: %v", err)
	}
	lost = false
	if res, err := begin(stubRuns{createErr: application.ErrAlreadyExists, created: &lost,
		claimAfterCreate: &application.KeyClaim{Run: mine, Fingerprint: named}}, byKey); err != nil || !res.Reused {
		t.Errorf("a create lost to the same intent did not return the winner: %+v, %v", res, err)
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
