package inbound

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The feed-entry translation (ADR-0035): the anti-corruption layer between
// what Acquisition's feed connector keeps and what Content normalizes.
//
// The connector keeps, for each item, exactly the bytes it read: the inner XML
// of one RSS <item> or one Atom <entry>. Those bytes are the evidence the
// receipt's hash was taken over, so they are never rewritten into another
// shape before they reach Content. Content reads them here instead, after the
// hash has been checked, and takes only what an article is made of: a headline,
// a plain-text body and, when the entry states one, its language. Everything
// else the source published — links, media, categories, markup — is dropped
// here rather than carried into the aggregate.
//
// The bytes are untrusted (P-17). They are read with the standard library's
// XML decoder in its lenient mode, because feeds in the wild use HTML entities
// and undeclared prefixes; markup inside them is reduced to text and never
// rendered or executed; and every input and output is bounded.

// MaxFeedEntryBytes bounds the entry this translation will read. The
// connector's own response bound is larger; an entry this size is already far
// beyond any article Content would hold (domain.MaxBodyBytes).
const MaxFeedEntryBytes = 1 << 20

// Errors the translation answers with. Each leaves the fact undelivered, so a
// relay keeps it pending with the reason rather than inventing an article.
var (
	ErrFeedEntryTooLarge = errors.New("content: the collected feed entry is larger than an entry this platform reads")
	ErrFeedEntryNoText   = errors.New("content: the collected feed entry has no headline or no text to normalize")
	ErrNoLanguage        = errors.New("content: neither the collected item nor its source states a language")
)

// isJSONItem reports whether a collected body is the JSON item shape (a hand-
// fed item, or a source that already speaks it) rather than a feed entry.
func isJSONItem(body []byte) bool {
	trimmed := bytes.TrimLeft(bytes.TrimPrefix(body, []byte("\xef\xbb\xbf")), " \t\r\n")
	return len(trimmed) > 0 && trimmed[0] == '{'
}

// feedEntryField is where a child element's text goes, in priority order for
// the body: full content first, then a description or summary.
type feedEntryField int

const (
	fieldNone feedEntryField = iota
	fieldTitle
	fieldContent
	fieldDescription
	fieldLanguage
)

func classify(name xml.Name) feedEntryField {
	switch strings.ToLower(name.Local) {
	case "title":
		return fieldTitle
	case "encoded", "content": // content:encoded (RSS), content (Atom)
		return fieldContent
	case "description", "summary":
		return fieldDescription
	case "language": // dc:language
		return fieldLanguage
	}
	return fieldNone
}

// translateFeedEntry reads one RSS item's or Atom entry's inner XML into the
// item shape the normalizer builds an article from.
func translateFeedEntry(body []byte) (RawItem, error) {
	if len(body) > MaxFeedEntryBytes {
		return RawItem{}, ErrFeedEntryTooLarge
	}
	wrapped := make([]byte, 0, len(body)+32)
	wrapped = append(wrapped, "<entry>"...)
	wrapped = append(wrapped, body...)
	wrapped = append(wrapped, "</entry>"...)
	decoder := xml.NewDecoder(bytes.NewReader(wrapped))
	// Lenient for entities and undeclared prefixes, which real feeds use
	// freely. No auto-close list: the HTML one treats <link> as void, and in
	// RSS <link> holds the article's address.
	decoder.Strict = false
	decoder.Entity = xml.HTMLEntity

	var (
		texts    = map[feedEntryField]*strings.Builder{}
		language string
		depth    int
		current  feedEntryField
		markup   bool // the current field's text is escaped HTML to reduce
	)
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return RawItem{}, fmt.Errorf("content: the collected feed entry is not readable XML: %w", err)
		}
		switch t := token.(type) {
		case xml.StartElement:
			depth++
			if depth == 2 { // a direct child of the entry
				current = classify(t.Name)
				markup = false
				for _, attr := range t.Attr {
					switch {
					case attr.Name.Local == "lang" && (attr.Name.Space == "xml" || attr.Name.Space == "http://www.w3.org/XML/1998/namespace"):
						if language == "" && (current == fieldTitle || current == fieldContent || current == fieldDescription) {
							language = strings.TrimSpace(attr.Value)
						}
					case attr.Name.Local == "type":
						// Atom: text, html or xhtml. Only html is escaped markup.
						markup = strings.EqualFold(strings.TrimSpace(attr.Value), "html")
					}
				}
				// RSS descriptions and content:encoded are escaped HTML by
				// convention, whatever they declare.
				if current == fieldContent && strings.EqualFold(t.Name.Local, "encoded") || current == fieldDescription && strings.EqualFold(t.Name.Local, "description") {
					markup = true
				}
				if current != fieldNone && texts[current] == nil {
					texts[current] = &strings.Builder{}
				} else if current != fieldNone && texts[current].Len() > 0 {
					current = fieldNone // the first occurrence wins
				}
			} else if depth > 2 && current != fieldNone && isBlockElement(t.Name.Local) {
				texts[current].WriteString("\n")
			}
		case xml.EndElement:
			if depth > 2 && current != fieldNone && isBlockElement(t.Name.Local) {
				texts[current].WriteString("\n")
			}
			if depth == 2 {
				if current != fieldNone && markup {
					reduced := htmlToText(texts[current].String())
					texts[current].Reset()
					texts[current].WriteString(reduced)
				}
				current = fieldNone
			}
			depth--
		case xml.CharData:
			if depth >= 2 && current != fieldNone {
				texts[current].Write(t)
			}
		}
	}

	text := func(f feedEntryField) string {
		if b := texts[f]; b != nil {
			return b.String()
		}
		return ""
	}
	headline := oneLine(text(fieldTitle))
	bodyText := tidy(text(fieldContent))
	if bodyText == "" {
		bodyText = tidy(text(fieldDescription))
	}
	if headline == "" || bodyText == "" {
		return RawItem{}, ErrFeedEntryNoText
	}
	if language == "" {
		language = strings.TrimSpace(text(fieldLanguage))
	}
	return RawItem{Headline: headline, Body: bodyText, Locale: language}, nil
}

// isBlockElement names the elements whose boundaries are line breaks in text.
func isBlockElement(name string) bool {
	switch strings.ToLower(name) {
	case "p", "br", "div", "li", "ul", "ol", "h1", "h2", "h3", "h4", "h5", "h6", "tr", "blockquote", "pre", "section", "article", "figure", "figcaption":
		return true
	}
	return false
}

// htmlToText reduces an escaped-HTML string to text. It is not an HTML parser
// and does not need to be: the result is only ever text, so a tag it misreads
// costs a stray character, never an executed one. Script, style and similar
// elements are dropped with their content; block boundaries become line
// breaks; every other tag is removed; entities are decoded last, so an
// encoded "<" in the source text stays text.
func htmlToText(s string) string {
	var out strings.Builder
	lower := strings.ToLower(s)
	for i := 0; i < len(s); {
		if s[i] != '<' {
			next := strings.IndexByte(s[i:], '<')
			if next < 0 {
				out.WriteString(s[i:])
				break
			}
			out.WriteString(s[i : i+next])
			i += next
			continue
		}
		// As in HTML, "<" opens a tag only before a letter, "/", "!" or "?";
		// "5 < 6" is text.
		if i+1 >= len(s) || !opensTag(s[i+1]) {
			out.WriteByte('<')
			i++
			continue
		}
		end := strings.IndexByte(s[i:], '>')
		if end < 0 { // an unclosed "<" is text
			out.WriteString(s[i:])
			break
		}
		tag := strings.TrimSpace(strings.TrimLeft(lower[i+1:i+end], "/!"))
		name := tag
		if cut := strings.IndexAny(tag, " \t\r\n/"); cut >= 0 {
			name = tag[:cut]
		}
		switch name {
		case "script", "style", "noscript", "iframe", "object", "template", "svg", "math":
			closing := strings.Index(lower[i+end:], "</"+name)
			if closing < 0 {
				return finishText(out.String()) // the rest is inside an unclosed dropped element
			}
			after := strings.IndexByte(lower[i+end+closing:], '>')
			if after < 0 {
				return finishText(out.String())
			}
			i += end + closing + after + 1
			continue
		}
		if isBlockElement(name) {
			out.WriteString("\n")
		}
		i += end + 1
	}
	return finishText(out.String())
}

func finishText(s string) string { return html.UnescapeString(s) }

func opensTag(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '/' || c == '!' || c == '?'
}

// tidy normalizes whitespace in a body: runs of spaces and tabs become one
// space, lines are trimmed, and at most one blank line separates paragraphs.
func tidy(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(s, "\n")
	var out []string
	blank := false
	for _, line := range lines {
		line = strings.Join(strings.FieldsFunc(line, func(r rune) bool { return r == ' ' || r == '\t' || r == ' ' || r == '\r' }), " ")
		if line == "" {
			blank = len(out) > 0
			continue
		}
		if blank {
			out = append(out, "")
			blank = false
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// oneLine collapses every run of whitespace, line breaks included, to one
// space: a headline is one line.
func oneLine(s string) string {
	s = htmlToTextIfMarked(s)
	return strings.Join(strings.FieldsFunc(strings.ToValidUTF8(s, ""), unicode.IsSpace), " ")
}

// htmlToTextIfMarked reduces a title that carries markup. RSS titles are
// plain by specification and escaped HTML in practice; a title with no "<"
// in it is returned as it is, entities decoded.
func htmlToTextIfMarked(s string) string {
	if strings.ContainsRune(s, '<') {
		return htmlToText(s)
	}
	return html.UnescapeString(s)
}

// primaryLanguage maps a BCP 47 tag to the primary language subtag Content's
// locales are keyed on: "tr-TR" and "TR" are "tr". Whether that is a locale
// Content supports is the domain's decision, not this function's.
func primaryLanguage(tag string) string {
	tag = strings.TrimSpace(tag)
	if cut := strings.IndexAny(tag, "-_"); cut >= 0 {
		tag = tag[:cut]
	}
	if !utf8.ValidString(tag) {
		return ""
	}
	return strings.ToLower(tag)
}
