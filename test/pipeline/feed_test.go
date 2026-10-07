package pipeline_test

import (
	"context"
	"crypto/x509"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	acqout "github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/adapters/outbound"
	acqapp "github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/application"
	acqdomain "github.com/COPUR/daily-ev-news-serverless-go/internal/acquisition/domain"
	cntin "github.com/COPUR/daily-ev-news-serverless-go/internal/content/adapters/inbound"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/platform/httpclient"
	sk "github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel"
	"github.com/COPUR/daily-ev-news-serverless-go/internal/sharedkernel/tenanttest"
)

// The feed normalization gap, closed (ADR-0035). The feed connector keeps
// the inner XML of each entry, exactly as read; Content reads those bytes
// after checking them against the receipt, and the language comes from the
// entry when it states one, otherwise from the source's declared language
// carried on EVT-ACQ-001.
//
// These tests read a real feed through the real connector, over TLS, from a
// server on loopback — the connector's own test seam. A policy cannot name a
// loopback endpoint (domain.ParseEndpoint refuses one, rightly), so the bytes
// the connector returned are stored and recorded here exactly as Collect
// does: body first, then the receipt with the hash of those bytes.

const turkishRSS = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/">
<channel>
<title>EV Haber</title>
<language>tr</language>
<item>
<title>Türkiye'de hızlı şarj ağı 2026'da iki katına çıkıyor</title>
<link>https://haber.example.com/1</link>
<guid>haber-1</guid>
<pubDate>Wed, 07 Oct 2026 08:00:00 +0300</pubDate>
<description><![CDATA[<p>Enerji Bakanlığı, otoyol koridorlarındaki <b>DC hızlı şarj</b> istasyonlarının sayısının yıl sonuna kadar iki katına çıkarılacağını açıkladı.</p><script>track()</script>]]></description>
</item>
<item>
<title>Elektrikli otobüs filosu büyüyor</title>
<link>https://haber.example.com/2</link>
<guid>haber-2</guid>
<pubDate>Wed, 07 Oct 2026 09:00:00 +0300</pubDate>
<description>Belediye 40 yeni elektrikli otobüs aldı.</description>
<content:encoded><![CDATA[<p>Belediye 40 yeni elektrikli otobüs aldı.</p><p>Otobüsler ilkbaharda sefere başlayacak.</p>]]></content:encoded>
</item>
</channel>
</rss>`

const englishAtom = `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
<title>EV Wire</title>
<entry>
<title type="html">Battery &lt;i&gt;prices&lt;/i&gt; fall again</title>
<id>urn:ev-wire:1</id>
<link href="https://wire.example.com/1"/>
<updated>2026-10-07T08:00:00Z</updated>
<content type="html" xml:lang="en">&lt;p&gt;Pack prices fell for the third year.&lt;/p&gt;</content>
</entry>
</feed>`

// readFeed serves one document over TLS on loopback and reads it through the
// real connector.
func readFeed(t *testing.T, scope sk.DataScope, mediaType, document string) acqapp.FetchResult {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", mediaType)
		_, _ = w.Write([]byte(document))
	}))
	t.Cleanup(server.Close)
	pool := x509.NewCertPool()
	pool.AddCert(server.Certificate())
	fetcher := acqout.NewFeedFetcher(httpclient.WithLoopbackForTests(pool))
	result, err := fetcher.Fetch(context.Background(), scope, acqapp.FetchRequest{
		Endpoint: server.URL + "/feed.xml", Method: acqdomain.MethodFeed,
		UserAgent: "daily-ev-news/1.0 (+https://example.com/bot)", MaxItems: 10,
	})
	if err != nil {
		t.Fatalf("the connector could not read the served feed: %v", err)
	}
	return result
}

// collectFetched registers and enables a source declaring the language given
// (or none), starts a run, and stores and records each fetched item the way
// Collect does: the body under its raw item id, then the receipt with the hash
// of exactly those bytes.
func (p *platform) collectFetched(t *testing.T, ctx context.Context, fixture tenanttest.Fixture, language string, fetched acqapp.FetchResult) {
	t.Helper()
	cmd := registerCommand(fixture.Tenant.String())
	cmd.Language = language
	policy, err := p.acquisition.RegisterPrivateSource(ctx, fixture.Context, cmd)
	if err != nil {
		t.Fatalf("RegisterPrivateSource: %v", err)
	}
	if _, err := p.acquisition.Enable(ctx, fixture.Context, acqapp.PolicyStateCommand{SourcePolicyId: policy.SourcePolicyId, ExpectedVersion: policy.Version}); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	run, err := p.acquisition.StartRun(ctx, fixture.Context, acqapp.StartRunCommand{SourcePolicyId: policy.SourcePolicyId, BatchLimit: 10})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	if run.Language != language {
		t.Fatalf("the run snapshotted language %q, want %q", run.Language, language)
	}
	rawIds := []string{"raw_2m9q4x7k3b8vn5htgpr61z", "raw_7h3k9m2q4x8vn5btgpr61z", "raw_9k3m2q4x8vn5btgpr61z7"}
	for i, item := range fetched.Items {
		p.objects.bodies[rawIds[i]] = item.Body
		run, err = p.acquisition.RecordItem(ctx, fixture.Context, acqapp.RecordItemCommand{
			RunId: run.RunId, ExpectedVersion: run.Version, RawItemId: rawIds[i], SourceItemId: item.SourceItemId,
			ContentHash: sk.ContentHashOf(item.Body).String(), ObjectClass: "raw-source-item", FetchedAt: at,
		})
		if err != nil {
			t.Fatalf("RecordItem %s: %v", item.SourceItemId, err)
		}
	}
}

func TestAFeedEntryTheConnectorReadBecomesADraftInTheSourcesLanguage(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	plat := wire(t)

	fetched := readFeed(t, p.A.Scope, "application/rss+xml", turkishRSS)
	if len(fetched.Items) != 2 || !strings.Contains(string(fetched.Items[0].Body), "<description>") {
		t.Fatalf("the connector did not keep the entries' inner XML: %d items", len(fetched.Items))
	}
	plat.collectFetched(t, ctx, p.A, "tr", fetched)

	// Delivered twice each, as the relay contract allows: two articles.
	articles := plat.relayAcquisition(t, ctx, p.A, 2)
	got := map[string]string{}
	for _, id := range articles {
		view, err := plat.content.GetArticle(ctx, p.A.Context, "", id)
		if err != nil {
			t.Fatal(err)
		}
		if view.Locale != "tr" || view.State != "DRAFT" {
			t.Errorf("article %s is %s in %q, want a DRAFT in tr", id, view.State, view.Locale)
		}
		got[view.Headline] = view.Body
	}
	if body := got["Türkiye'de hızlı şarj ağı 2026'da iki katına çıkıyor"]; body != "Enerji Bakanlığı, otoyol koridorlarındaki DC hızlı şarj istasyonlarının sayısının yıl sonuna kadar iki katına çıkarılacağını açıkladı." {
		t.Errorf("the first entry's body = %q", body)
	}
	if body := got["Elektrikli otobüs filosu büyüyor"]; body != "Belediye 40 yeni elektrikli otobüs aldı.\n\nOtobüsler ilkbaharda sefere başlayacak." {
		t.Errorf("the second entry's body (full content preferred) = %q", body)
	}
	for _, id := range articles {
		if !recordsItsOrigin(t, ctx, plat, p.A, id) {
			t.Errorf("article %s does not record the raw item it came from", id)
		}
	}
}

func TestTenantIsolationAnEntrysOwnLanguageWinsAndNoLanguageIsARefusal(t *testing.T) {
	p := tenanttest.Paired(t)
	ctx := context.Background()
	plat := wire(t)

	// Tenant B declares no language for its source; its Atom entry states
	// English itself, so it normalizes in English.
	plat.collectFetched(t, ctx, p.B, "", readFeed(t, p.B.Scope, "application/atom+xml", englishAtom))
	articles := plat.relayAcquisition(t, ctx, p.B, 1)
	view, err := plat.content.GetArticle(ctx, p.B.Context, "", articles[0])
	if err != nil {
		t.Fatal(err)
	}
	if view.Locale != "en" || view.Headline != "Battery prices fall again" || view.Body != "Pack prices fell for the third year." {
		t.Fatalf("the Atom entry normalized to %+v", view)
	}
	// Tenant A never sees it.
	if _, err := plat.content.GetArticle(ctx, p.A.Context, "", articles[0]); err == nil {
		t.Fatal("tenant A reads tenant B's normalized entry")
	}

	// Tenant A declares no language, and its RSS entries state none: the
	// normalizer refuses rather than guessing, and the fact stays pending.
	plat.collectFetched(t, ctx, p.A, "", readFeed(t, p.A.Scope, "application/rss+xml", turkishRSS))
	pending := plat.pendingAcquisitionFacts(t, ctx, p.A)
	refused := 0
	for _, fact := range pending {
		if fact.message.Envelope.EventType != "raw.item.accepted.v1" {
			continue
		}
		_, err := plat.normalizer.Handle(ctx, p.A.Context, fact.message.Envelope, fact.payload(t))
		if !errors.Is(err, cntin.ErrNoLanguage) {
			t.Fatalf("an entry with no language anywhere: %v, want ErrNoLanguage", err)
		}
		refused++
	}
	if refused != 2 {
		t.Fatalf("%d entries were refused, want both", refused)
	}
}
