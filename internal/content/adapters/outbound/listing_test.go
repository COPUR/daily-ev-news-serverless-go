package outbound_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/outbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/content/domain"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

type listed struct {
	id string
	at time.Time
}

// DKB-06: rows at "...:00Z" and "...:00.5Z" on either side of a page boundary,
// two rows in the same instant, and a day boundary, are each returned once and
// in time order, for every page size. Tenant B holds the same ids at the same
// instants and never appears in the pages of Tenant A.
func TestTenantIsolationStateListingPagesEveryRowOnceInTimeOrder(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := outbound.NewMemoryArticleRepository()
	ctx := context.Background()
	day := time.Date(2026, 9, 12, 0, 0, 0, 0, time.UTC)
	whole := day.Add(10 * time.Hour)

	// Created out of order, so the store order cannot produce the right answer.
	rows := []listed{
		{"art_5m9q4x7k3b8vn5htgpr61z", whole.Add(500 * time.Millisecond)},
		{"art_2m9q4x7k3b8vn5htgpr61z", whole},
		{"art_7m9q4x7k3b8vn5htgpr61z", day.Add(24 * time.Hour)},
		{"art_4m9q4x7k3b8vn5htgpr61z", whole.Add(500 * time.Millisecond)},
		{"art_3m9q4x7k3b8vn5htgpr61z", whole.Add(time.Second)},
		{"art_6m9q4x7k3b8vn5htgpr61z", day.Add(24*time.Hour - time.Nanosecond)},
		{"art_8m9q4x7k3b8vn5htgpr61z", whole.Add(250 * time.Millisecond)},
	}
	want := []string{
		"art_2m9q4x7k3b8vn5htgpr61z", // 10:00:00Z
		"art_8m9q4x7k3b8vn5htgpr61z", // 10:00:00.25Z
		"art_4m9q4x7k3b8vn5htgpr61z", // 10:00:00.5Z, then by id
		"art_5m9q4x7k3b8vn5htgpr61z", // 10:00:00.5Z
		"art_3m9q4x7k3b8vn5htgpr61z", // 10:00:01Z
		"art_6m9q4x7k3b8vn5htgpr61z", // 23:59:59.999999999Z
		"art_7m9q4x7k3b8vn5htgpr61z", // next day 00:00:00Z
	}
	// The defect this guards: the old rendering sorted a whole second after
	// its own half second.
	if whole.Format(time.RFC3339Nano) <= whole.Add(500*time.Millisecond).Format(time.RFC3339Nano) {
		t.Fatal("the RFC 3339 ordering defect no longer reproduces; the fixture proves nothing")
	}

	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		for _, row := range rows {
			article, events, err := domain.DraftArticle(who.Scope, mustArticleId(t, row.id),
				mustHeadline(t, who.Name+" "+row.id), mustBody(t, "Body"), mustLocale(t, "en"),
				mustHumanProvenance(t, "editor-"+who.Name), row.at)
			if err != nil {
				t.Fatalf("DraftArticle: %v", err)
			}
			if err := repo.Create(ctx, who.Scope, article, events); err != nil {
				t.Fatalf("Create: %v", err)
			}
		}
	}

	for _, who := range []tenanttest.Fixture{p.A, p.B} {
		for limit := 1; limit <= len(rows)+1; limit++ {
			var got []string
			cursor := ""
			for pages := 0; ; pages++ {
				if pages > len(rows)+1 {
					t.Fatalf("%s limit %d: the page walk does not terminate", who.Name, limit)
				}
				page, err := repo.ListByState(ctx, who.Scope, domain.StateDraft, application.PageRequest{
					Limit: limit, Cursor: cursor, Since: day, Until: day.Add(24 * time.Hour)})
				if err != nil {
					t.Fatalf("%s limit %d: %v", who.Name, limit, err)
				}
				for _, item := range page.Items {
					if !strings.HasPrefix(item.Headline.String(), who.Name+" ") {
						t.Fatalf("%s listed a row of another tenant %q", who.Name, item.Headline)
					}
					got = append(got, item.Id.String())
				}
				if page.NextCursor == "" {
					break
				}
				if len(page.Items) != limit {
					t.Errorf("%s limit %d: a page with a cursor held %d items", who.Name, limit, len(page.Items))
				}
				cursor = page.NextCursor
			}
			if strings.Join(got, ",") != strings.Join(want, ",") {
				t.Errorf("%s limit %d listed\n %v\nwant\n %v", who.Name, limit, got, want)
			}
		}
	}

	// A window that covers only the first day stops before the next day.
	page, err := repo.ListByState(ctx, p.A.Scope, domain.StateDraft, application.PageRequest{Limit: 50, Since: day, Until: day})
	if err != nil {
		t.Fatalf("ListByState: %v", err)
	}
	if len(page.Items) != len(rows)-1 {
		t.Errorf("a one-day window listed %d rows, want %d", len(page.Items), len(rows)-1)
	}
}

func TestListingRefusesAForgedCursorAndAnUnboundedWindow(t *testing.T) {
	p := tenanttest.Paired(t)
	repo := outbound.NewMemoryArticleRepository()
	ctx := context.Background()
	seed(t, repo, p.A.Scope, p.Now)

	legacy := "UPDATED#" + p.Now.Format(time.RFC3339Nano) + "#ARTICLE#" + articleARaw
	other := "CREATED#2026-09-12T08:00:30.000000000Z#ARTICLE#" + articleARaw
	requests := map[string]application.PageRequest{
		"garbage cursor":     {Limit: 5, Cursor: "not-a-cursor", Since: p.Now, Until: p.Now},
		"legacy cursor":      {Limit: 5, Cursor: legacy, Since: p.Now, Until: p.Now},
		"wrong label cursor": {Limit: 5, Cursor: other, Since: p.Now, Until: p.Now},
		"no window":          {Limit: 5},
		"inverted window":    {Limit: 5, Since: p.Now, Until: p.Now.AddDate(0, 0, -1)},
		"window too long":    {Limit: 5, Since: p.Now.AddDate(0, 0, -application.ListWindowDays), Until: p.Now},
	}
	for name, request := range requests {
		t.Run(name, func(t *testing.T) {
			if _, err := repo.ListByState(ctx, p.A.Scope, domain.StateDraft, request); !errors.Is(err, application.ErrInvalidCommand) {
				t.Errorf("err = %v, want ErrInvalidCommand", err)
			}
		})
	}
	longest := application.PageRequest{Limit: 5, Since: p.Now.AddDate(0, 0, -(application.ListWindowDays - 1)), Until: p.Now}
	if page, err := repo.ListByState(ctx, p.A.Scope, domain.StateDraft, longest); err != nil || len(page.Items) != 1 {
		t.Errorf("the longest window = %d items, %v", len(page.Items), err)
	}
}
