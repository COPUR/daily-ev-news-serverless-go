package main

import (
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The publish form pre-fills "publish at" with the console's clock. The route
// requires a time at or after the approval, and the approval is stamped to
// the nanosecond, so a default rounded to the second is before it and the
// route refuses the page's own default. Found by driving the console in a
// browser; kept as a test so the default and the route cannot drift apart.
func TestThePublishFormsDefaultTimeIsAcceptedByTheRoute(t *testing.T) {
	const cover = "mca_2m9q4x7k3b8vn5htgpr61z"
	// A clock with a sub-second part: the approval is stamped with it, and
	// the page's default must carry it back or land before the approval.
	h := newStageHarnessAt(t, 1234567*time.Nanosecond, func(adm *admissions, clock sk.Clock, log *slog.Logger) []Stage {
		admission, err := adm.For("content")
		if err != nil {
			t.Fatal(err)
		}
		review, err := newReviewStage(admission, clock, log, []string{cover}, "cell-local", testCursorKeys(t))
		if err != nil {
			t.Fatal(err)
		}
		return []Stage{review}
	})
	as := h.as(h.pair.A.Principal.Subject, tenanttest.TenantARaw)

	rec := h.post(as, "/review/draft", url.Values{"headline": {"Corridor opens"}, "body": {"In March."}, "locale": {"en"}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("draft: %d %s", rec.Code, head(rec, 400))
	}
	article := strings.SplitN(rec.Header().Get("Location"), "?", 2)[0]
	if rec := h.post(as, article+"/submit_for_review", url.Values{"expectedVersion": {"1"}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("submit: %d %s", rec.Code, head(rec, 400))
	}
	detail := h.get(as, article).Body.String()
	hash := regexp.MustCompile(`name="contentHash" value="([0-9a-f]+)"`).FindStringSubmatch(detail)
	if hash == nil {
		t.Fatalf("no content hash on the page: %s", detail[:min(600, len(detail))])
	}
	if rec := h.post(as, article+"/approve", url.Values{"expectedVersion": {"2"}, "revision": {"1"}, "contentHash": {hash[1]}, "coverAsset": {cover}}); rec.Code != http.StatusSeeOther {
		t.Fatalf("approve: %d %s", rec.Code, head(rec, 600))
	}

	// The page's own default, read back from the form it renders.
	detail = h.get(as, article).Body.String()
	def := regexp.MustCompile(`name="publishAt" value="([^"]+)"`).FindStringSubmatch(detail)
	if def == nil {
		t.Fatalf("no publish default on the page: %s", detail[:min(600, len(detail))])
	}
	rec = h.post(as, article+"/publish", url.Values{"expectedVersion": {"3"}, "publishAt": {def[1]}})
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("the route refused the page's own default publish time %q: %d %s", def[1], rec.Code, head(rec, 600))
	}
	if !strings.Contains(rec.Header().Get("Location"), "ok=publication_accepted") {
		t.Fatalf("publish redirected to %q, want the accepted receipt", rec.Header().Get("Location"))
	}
}
