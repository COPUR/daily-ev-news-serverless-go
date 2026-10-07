package application_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/application"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/newsletter/domain"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

const someArticle = "art_2m9q4x7k3b8vn5htgpr61z"

func newService(t *testing.T, documents application.NewsletterRepository, content application.ContentStore) *application.Service {
	t.Helper()
	svc, err := application.NewService(documents, content, sk.NewFixedClock(time.Now()), sk.NewSequentialIdGenerator())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return svc
}

// A half-wired service refuses to exist rather than failing on the first
// request that happens to reach the missing port.
func TestAHalfWiredServiceRefusesToExist(t *testing.T) {
	documents, content := stubDocuments{}, stubContent{}
	clock, ids := sk.NewFixedClock(time.Now()), sk.NewSequentialIdGenerator()

	for name, build := range map[string]func() (*application.Service, error){
		"no documents": func() (*application.Service, error) { return application.NewService(nil, content, clock, ids) },
		"no content":   func() (*application.Service, error) { return application.NewService(documents, nil, clock, ids) },
		"no clock":     func() (*application.Service, error) { return application.NewService(documents, content, nil, ids) },
		"no ids":       func() (*application.Service, error) { return application.NewService(documents, content, clock, nil) },
	} {
		svc, err := build()
		if !errors.Is(err, application.ErrMisconfigured) || svc != nil {
			t.Errorf("a service with %s was built: %v", name, err)
		}
	}
}

// A malformed command is refused before anything is written.
func TestAMalformedCommandIsRefusedBeforeAnythingIsWritten(t *testing.T) {
	p := tenanttest.Paired(t)
	svc := newService(t, stubDocuments{}, stubContent{})
	ctx := context.Background()
	good := []application.ItemInput{{ArticleId: someArticle, Revision: 1}}

	for name, cmd := range map[string]application.CreateNewsletterCommand{
		"a bad id":          {NewsletterId: "nope", Title: "T", Body: []byte("b"), Items: good},
		"no title":          {Title: "   ", Body: []byte("b"), Items: good},
		"a multiline title": {Title: "one\ntwo", Body: []byte("b"), Items: good},
		"no body":           {Title: "T", Items: good},
		"an oversize body":  {Title: "T", Body: make([]byte, application.MaxBodyBytes+1), Items: good},
		"an item that is not an article": {
			Title: "T", Body: []byte("b"), Items: []application.ItemInput{{ArticleId: "nope", Revision: 1}},
		},
		"an item with no revision": {
			Title: "T", Body: []byte("b"), Items: []application.ItemInput{{ArticleId: someArticle}},
		},
	} {
		if _, err := svc.CreateNewsletter(ctx, p.A.Context, cmd); !errors.Is(err, application.ErrInvalidCommand) {
			t.Errorf("creating with %s was accepted: %v", name, err)
		}
	}
	// No items at all is refused by the aggregate, not the command shape.
	if _, err := svc.CreateNewsletter(ctx, p.A.Context, application.CreateNewsletterCommand{
		Title: "T", Body: []byte("b"),
	}); !errors.Is(err, application.ErrRefused) {
		t.Errorf("an empty issue was accepted: %v", err)
	}

	for name, call := range map[string]func() error{
		"a bad id on read": func() error {
			_, err := svc.GetNewsletter(ctx, p.A.Context, "", "nope")
			return err
		},
		"a bad id on version read": func() error {
			_, _, err := svc.GetVersion(ctx, p.A.Context, "", "nope", 1)
			return err
		},
		"a bad id on rollback": func() error {
			_, err := svc.RollBack(ctx, p.A.Context, application.RollBackCommand{NewsletterId: "nope"})
			return err
		},
		"a bad content hash on approval": func() error {
			_, err := svc.Approve(ctx, p.A.Context, application.ApproveCommand{
				NewsletterId: "nws_5k2m9q4x7b3vn8htgpr61z", ContentHash: "not-a-hash",
			})
			return err
		},
	} {
		if err := call(); !errors.Is(err, application.ErrInvalidCommand) && !application.IsNotFound(err) {
			t.Errorf("%s was accepted: %v", name, err)
		}
	}
}

// A storage failure becomes a refusal, never a leaked storage detail.
func TestAStorageFailureBecomesARefusal(t *testing.T) {
	p := tenanttest.Paired(t)
	boom := errors.New("the table is on fire")
	svc := newService(t, stubDocuments{createErr: boom}, stubContent{})

	_, err := svc.CreateNewsletter(context.Background(), p.A.Context, application.CreateNewsletterCommand{
		Title: "T", Body: []byte("b"), Items: []application.ItemInput{{ArticleId: someArticle, Revision: 1}},
	})
	if !errors.Is(err, application.ErrRefused) {
		t.Fatalf("a storage failure did not refuse: %v", err)
	}
	if !errors.Is(err, boom) {
		t.Error("the cause is not reachable through errors.Is, so an operator cannot diagnose it")
	}
	if strings.Contains(err.Error(), "art_") {
		t.Error("the refusal echoes the command's contents")
	}
	if !application.IsNotFound(application.ErrNotFound) || application.IsNotFound(boom) {
		t.Error("IsNotFound does not answer correctly")
	}
	if application.ErrRefused.Unwrap() != nil || application.ErrNotFound.Error() == "" {
		t.Error("the error type does not report itself")
	}

	// A body that fails to store fails the whole call.
	svc = newService(t, stubDocuments{}, stubContent{putErr: boom})
	if _, err := svc.CreateNewsletter(context.Background(), p.A.Context, application.CreateNewsletterCommand{
		Title: "T", Body: []byte("b"), Items: []application.ItemInput{{ArticleId: someArticle, Revision: 1}},
	}); !errors.Is(err, application.ErrRefused) {
		t.Errorf("a body that could not be stored did not refuse: %v", err)
	}
}

// A store that hands back bytes which do not hash to what the version records
// is refused, because those are not the bytes anyone approved.
func TestABodyThatDoesNotMatchItsVersionIsRefused(t *testing.T) {
	p := tenanttest.Paired(t)
	doc := draftedDocument(t, p.A.Scope)
	svc := newService(t, stubDocuments{doc: doc}, stubContent{body: []byte("substituted bytes")})

	if _, _, err := svc.GetVersion(context.Background(), p.A.Context, "", doc.Id().String(), 1); !errors.Is(err, application.ErrRefused) {
		t.Errorf("a substituted body was returned: %v", err)
	}
	// And a version that does not exist is a refusal rather than a panic.
	if _, _, err := svc.GetVersion(context.Background(), p.A.Context, "", doc.Id().String(), 9); err == nil {
		t.Error("a version that does not exist was read")
	}
}

// A store that answers a version read with a different version is refused
// rather than compared against: an approval must bind the version it names.
func TestAStoreThatAnswersWithAnotherVersionIsRefused(t *testing.T) {
	p := tenanttest.Paired(t)
	doc := draftedDocument(t, p.A.Scope)
	other, err := domain.NewVersion(2, sk.ContentHashOf([]byte("body")), doc.NewVersions()[0].Items(),
		doc.NewVersions()[0].Authorship(), 0, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	svc := newService(t, stubDocuments{doc: doc, answer: &other}, stubContent{body: []byte("body")})
	ctx := context.Background()

	if _, _, err := svc.GetVersion(ctx, p.A.Context, "", doc.Id().String(), 1); !errors.Is(err, application.ErrRefused) {
		t.Errorf("a version read answered with another version was returned: %v", err)
	}
	if _, err := svc.Approve(ctx, p.A.Context, application.ApproveCommand{
		NewsletterId: doc.Id().String(), VersionNumber: 1, ContentHash: doc.Latest().ContentHash().String(),
		Items: []application.ItemInput{{ArticleId: someArticle, Revision: 1}},
	}); !errors.Is(err, application.ErrRefused) {
		t.Errorf("an approval was bound through a version read that answered with another version: %v", err)
	}
	if _, err := svc.RollBack(ctx, p.A.Context, application.RollBackCommand{NewsletterId: doc.Id().String(), ToVersion: 1}); err == nil {
		t.Error("a rollback went ahead on a version read that answered with another version")
	}
}

// A document loaded from a foreign scope is refused by the use case even if an
// adapter returned it. Defence in depth.
func TestAForeignDocumentIsRefusedEvenIfStorageReturnsIt(t *testing.T) {
	p := tenanttest.Paired(t)
	theirs := draftedDocument(t, p.B.Scope)
	svc := newService(t, stubDocuments{doc: theirs}, stubContent{})

	if _, err := svc.GetNewsletter(context.Background(), p.A.Context, "", theirs.Id().String()); !errors.Is(err, application.ErrNotAdmitted) {
		t.Fatalf("a foreign document was returned to tenant A: %v", err)
	}
}

// Listings are bounded by the service, not by the caller.
func TestAListingIsBoundedByTheServiceNotTheCaller(t *testing.T) {
	p := tenanttest.Paired(t)
	documents := &recordingDocuments{}
	svc := newService(t, documents, stubContent{})

	for _, asked := range []int{0, -5, 10, 1000} {
		if _, err := svc.ListNewsletters(context.Background(), p.A.Context, "", application.PageRequest{Limit: asked}); err != nil {
			t.Fatal(err)
		}
		if documents.seen.Limit <= 0 || documents.seen.Limit > application.MaxPageLimit {
			t.Errorf("asking for %d reached the port as %d", asked, documents.seen.Limit)
		}
	}
}

// --- fixtures ------------------------------------------------------------------

func draftedDocument(t *testing.T, scope sk.DataScope) *domain.NewsletterDocument {
	t.Helper()
	id, err := domain.ParseNewsletterId("nws_5k2m9q4x7b3vn8htgpr61z")
	if err != nil {
		t.Fatal(err)
	}
	title, err := domain.ParseTitle("EV Weekly")
	if err != nil {
		t.Fatal(err)
	}
	item, err := domain.NewItemRef(someArticle, 1)
	if err != nil {
		t.Fatal(err)
	}
	by, err := domain.ByPerson("editor-7")
	if err != nil {
		t.Fatal(err)
	}
	doc, _, err := domain.Draft(scope, id, title, sk.ContentHashOf([]byte("body")), []domain.ItemRef{item}, by, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

type stubDocuments struct {
	doc       *domain.NewsletterDocument
	createErr error
	// answer, when set, is the version LoadVersion returns whatever it is
	// asked for.
	answer *domain.Version
}

func (s stubDocuments) Load(context.Context, sk.DataScope, domain.NewsletterId) (*domain.NewsletterDocument, error) {
	if s.doc == nil {
		return nil, application.ErrNotFound
	}
	return s.doc, nil
}
func (s stubDocuments) LoadVersion(_ context.Context, _ sk.DataScope, _ domain.NewsletterId, number uint64) (domain.Version, error) {
	if s.answer != nil {
		return *s.answer, nil
	}
	if s.doc != nil {
		for _, v := range s.doc.NewVersions() {
			if v.Number() == number {
				return v, nil
			}
		}
	}
	return domain.Version{}, application.ErrNotFound
}
func (s stubDocuments) Create(context.Context, sk.DataScope, sk.Epochs, *domain.NewsletterDocument, []domain.Event) error {
	return s.createErr
}
func (s stubDocuments) Save(context.Context, sk.DataScope, sk.Epochs, *domain.NewsletterDocument, uint64, []domain.Event) error {
	return nil
}
func (s stubDocuments) List(context.Context, sk.DataScope, application.PageRequest) (application.DocumentPage, error) {
	return application.DocumentPage{}, nil
}

type recordingDocuments struct {
	stubDocuments
	seen application.PageRequest
}

func (r *recordingDocuments) List(ctx context.Context, scope sk.DataScope, page application.PageRequest) (application.DocumentPage, error) {
	r.seen = page
	return application.DocumentPage{}, nil
}

type stubContent struct {
	body   []byte
	putErr error
}

func (s stubContent) Put(context.Context, sk.DataScope, sk.ContentHash, []byte) error {
	return s.putErr
}
func (s stubContent) Get(context.Context, sk.DataScope, sk.ContentHash) ([]byte, error) {
	if s.body == nil {
		return nil, application.ErrNotFound
	}
	return s.body, nil
}
