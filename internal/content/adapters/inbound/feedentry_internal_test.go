package inbound

import (
	"errors"
	"strings"
	"testing"
)

// The translation from what the feed connector keeps — the inner XML of one
// RSS item or Atom entry, exactly as read — to the item an article is built
// from (ADR-0035). The fragments below are shaped like real feeds: CDATA
// descriptions full of markup, HTML entities, undeclared prefixes.

func TestAnRSSItemBecomesAHeadlineAndPlainText(t *testing.T) {
	entry := `
<title>Türkiye'de hızlı şarj ağı &amp; koridorlar büyüyor</title>
<link>https://example.com/haber/1</link>
<guid isPermaLink="false">haber-1</guid>
<pubDate>Wed, 07 Oct 2026 08:00:00 +0300</pubDate>
<description><![CDATA[<p>Enerji Bakanlığı, <b>DC hızlı şarj</b> istasyonlarının&nbsp;sayısını açıkladı.</p><script>alert("x")</script><p>İkinci paragraf &lt;önemli&gt;.</p><img src="https://example.com/x.png">]]></description>
<category>Şarj</category>`
	item, err := translateFeedEntry([]byte(entry))
	if err != nil {
		t.Fatalf("translateFeedEntry: %v", err)
	}
	if item.Headline != "Türkiye'de hızlı şarj ağı & koridorlar büyüyor" {
		t.Errorf("headline = %q", item.Headline)
	}
	want := "Enerji Bakanlığı, DC hızlı şarj istasyonlarının sayısını açıkladı.\n\nİkinci paragraf <önemli>."
	if item.Body != want {
		t.Errorf("body = %q\nwant  %q", item.Body, want)
	}
	if strings.Contains(item.Body, "alert") || strings.Contains(item.Body, "img") {
		t.Errorf("markup or script survived: %q", item.Body)
	}
	if item.Locale != "" {
		t.Errorf("an item that states no language was given %q", item.Locale)
	}
}

func TestFullContentIsPreferredAndTheEntrysOwnLanguageIsRead(t *testing.T) {
	rss := `<title>Short</title><description>Teaser only.</description>
<content:encoded><![CDATA[<div><p>The full story.</p><p>Second part.</p></div>]]></content:encoded>
<dc:language>en-GB</dc:language>`
	item, err := translateFeedEntry([]byte(rss))
	if err != nil {
		t.Fatal(err)
	}
	if item.Body != "The full story.\n\nSecond part." || item.Locale != "en-GB" {
		t.Errorf("rss with content:encoded = %+v", item)
	}

	atomHTML := `<title type="html">EV &lt;b&gt;sales&lt;/b&gt; rise</title><id>urn:1</id>
<summary>Summary text.</summary>
<content type="html" xml:lang="tr">&lt;p&gt;Satışlar arttı.&lt;/p&gt;&lt;p&gt;Ayrıntılar.&lt;/p&gt;</content>`
	item, err = translateFeedEntry([]byte(atomHTML))
	if err != nil {
		t.Fatal(err)
	}
	if item.Headline != "EV sales rise" || item.Body != "Satışlar arttı.\n\nAyrıntılar." || item.Locale != "tr" {
		t.Errorf("atom html = %+v", item)
	}

	atomXHTML := `<title>Charging</title><content type="xhtml"><div xmlns="http://www.w3.org/1999/xhtml"><p>One.</p><p>Two <em>words</em>.</p></div></content>`
	item, err = translateFeedEntry([]byte(atomXHTML))
	if err != nil {
		t.Fatal(err)
	}
	if item.Body != "One.\n\nTwo words." {
		t.Errorf("atom xhtml body = %q", item.Body)
	}

	summaryOnly := `<title>Only a summary</title><summary type="text">Plain &amp; simple.</summary>`
	item, err = translateFeedEntry([]byte(summaryOnly))
	if err != nil || item.Body != "Plain & simple." {
		t.Errorf("atom summary = %+v (%v)", item, err)
	}
}

func TestAnEntryWithNothingToReadIsRefused(t *testing.T) {
	for name, entry := range map[string]string{
		"no title":       `<description>Text.</description>`,
		"no text":        `<title>Headline</title><link>https://example.com</link>`,
		"only markup":    `<title>Headline</title><description><![CDATA[<script>x()</script><img src="a">]]></description>`,
		"empty fragment": ``,
	} {
		if _, err := translateFeedEntry([]byte(entry)); !errors.Is(err, ErrFeedEntryNoText) {
			t.Errorf("%s: %v, want ErrFeedEntryNoText", name, err)
		}
	}
	if _, err := translateFeedEntry([]byte(strings.Repeat("a", MaxFeedEntryBytes+1))); !errors.Is(err, ErrFeedEntryTooLarge) {
		t.Errorf("an oversized entry: %v", err)
	}
	if _, err := translateFeedEntry([]byte(`<title>x</title><description><![CDATA[never closed`)); err == nil {
		t.Error("an entry that is not readable XML was translated")
	}
}

func TestHTMLIsReducedToTextAndNeverExecuted(t *testing.T) {
	for in, want := range map[string]string{
		`<p>a</p><p>b</p>`:                            "\na\n\nb\n",
		`x<br/>y`:                                     "x\ny",
		`<style>p{}</style>keep`:                      "keep",
		`<SCRIPT type="x">bad()</SCRIPT>ok`:           "ok",
		`<script>never closed`:                        "",
		`a &lt;b&gt; &amp;amp; &#304;`:                "a <b> &amp; İ",
		`5 < 6 and 7 > 6`:                             "5 < 6 and 7 > 6",
		`<a href="javascript:alert(1)">link text</a>`: "link text",
	} {
		if got := htmlToText(in); got != want {
			t.Errorf("htmlToText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTheLanguageIsItsPrimarySubtag(t *testing.T) {
	for in, want := range map[string]string{"tr": "tr", "tr-TR": "tr", "TR_tr": "tr", " en-GB ": "en", "": ""} {
		if got := primaryLanguage(in); got != want {
			t.Errorf("primaryLanguage(%q) = %q, want %q", in, got, want)
		}
	}
	if !isJSONItem([]byte("\xef\xbb\xbf \n{\"headline\":\"x\"}")) || isJSONItem([]byte("<title>x</title>")) || isJSONItem(nil) {
		t.Error("the JSON item shape is not told apart from a feed entry")
	}
}

// The translation reads untrusted bytes. Whatever they are, it answers with
// an item or an error without panicking, and an item has a headline and a
// body, both valid UTF-8. It runs in make verify (test-fuzz).
func FuzzTranslateFeedEntry(f *testing.F) {
	for _, seed := range []string{
		`<title>t</title><description><![CDATA[<p>b</p>]]></description>`,
		`<title type="html">&lt;b&gt;x</title><content type="xhtml"><div><p>y</p></div></content>`,
		`<title>t</title><description>&nbsp;&#x0;&#xD800;</description>`,
		`<title><title>nested</title></title><description>x</description>`,
		`<a:title xmlns:a="urn:x">t</a:title><content:encoded>c</content:encoded>`,
		"\xff\xfe<title>t</title>",
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, body []byte) {
		item, err := translateFeedEntry(body)
		if err != nil {
			return
		}
		for _, s := range []string{item.Headline, item.Body} {
			if !strings.Contains(s, "�") && !isValidUTF8(s) {
				t.Fatalf("invalid UTF-8 in %q", s)
			}
		}
		if item.Headline == "" || item.Body == "" {
			t.Fatalf("an item with no headline or body was answered: %+v", item)
		}
	})
}

func isValidUTF8(s string) bool { return strings.ToValidUTF8(s, "") == s }
