// Package articles holds the texts of the blog. Each is written twice, in
// <slug>.en.md and <slug>.bn.md: a title, a description, and below them
// paragraphs, "## headings", "- " and "1. " lists, **bold** and [links](/to).
package articles

import (
	"embed"
	"fmt"
	"regexp"
	"strings"
	"time"

	"bookingapp/internal/i18n"
)

//go:embed *.md
var files embed.FS

// published is every article, the newest first. To add one, write its two
// files and put it here.
var published = []struct{ slug, date string }{
	{"online-booking-guide", "2027-01-02"},
	{"turf-booking", "2027-01-02"},
}

// Article is one text in one language.
type Article struct {
	Slug, Title, Description string
	Date                     time.Time
	Minutes                  int // to read it
	Blocks                   []Block
}

// Path is the article's address on the site.
func (a Article) Path() string { return "/blog/" + a.Slug }

// Block is a heading ("h2"), a paragraph ("p") or a list ("ul", "ol"), which
// has one line for each item.
type Block struct {
	Kind  string
	Lines [][]Span
}

// Span is a piece of a line. It is a link if it has a URL.
type Span struct {
	Text, URL string
	Bold      bool
}

// All are the articles in a language, the newest first.
func All(l i18n.Lang) []Article { return byLang[l] }

// Find looks an article up by the end of its address.
func Find(l i18n.Lang, slug string) (Article, bool) {
	for _, a := range byLang[l] {
		if a.Slug == slug {
			return a, true
		}
	}
	return Article{}, false
}

// The texts are part of the program, so a mistake in one is found by the
// first test that runs.
var byLang = map[i18n.Lang][]Article{i18n.English: load(i18n.English), i18n.Bangla: load(i18n.Bangla)}

func load(l i18n.Lang) []Article {
	var all []Article
	for _, p := range published {
		name := p.slug + "." + string(l) + ".md"
		text, err := files.ReadFile(name)
		if err != nil {
			panic(err)
		}
		a, err := parse(string(text))
		if err != nil {
			panic(name + ": " + err.Error())
		}
		a.Slug = p.slug
		if a.Date, err = time.Parse(time.DateOnly, p.date); err != nil {
			panic(err)
		}
		all = append(all, a)
	}
	return all
}

var number = regexp.MustCompile(`^\d+\. `)

func parse(text string) (Article, error) {
	var a Article
	head, body, _ := strings.Cut(strings.TrimSpace(text), "\n\n")
	for line := range strings.Lines(head) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), ": ")
		switch key {
		case "title":
			a.Title = value
		case "description":
			a.Description = value
		default:
			return a, fmt.Errorf("unknown line %q at the top", line)
		}
	}
	if a.Title == "" || a.Description == "" || body == "" {
		return a, fmt.Errorf("needs a title, a description and a text")
	}
	for part := range strings.SplitSeq(body, "\n\n") {
		part = strings.TrimSpace(part)
		b := Block{Kind: "p"}
		switch {
		case strings.HasPrefix(part, "## "):
			b.Kind = "h2"
		case strings.HasPrefix(part, "- "):
			b.Kind = "ul"
		case number.MatchString(part):
			b.Kind = "ol"
		}
		for line := range strings.Lines(part) {
			line = strings.TrimSpace(line)
			line = strings.TrimPrefix(strings.TrimPrefix(line, "## "), "- ")
			b.Lines = append(b.Lines, spans(number.ReplaceAllString(line, "")))
		}
		a.Blocks = append(a.Blocks, b)
	}
	a.Minutes = max(1, (len(strings.Fields(body))+199)/200)
	return a, nil
}

var mark = regexp.MustCompile(`\*\*([^*]+)\*\*|\[([^\]]+)\]\(([^)]+)\)`)

func spans(line string) []Span {
	var out []Span
	at := 0
	for _, m := range mark.FindAllStringSubmatchIndex(line, -1) {
		if m[0] > at {
			out = append(out, Span{Text: line[at:m[0]]})
		}
		if m[2] >= 0 {
			out = append(out, Span{Text: line[m[2]:m[3]], Bold: true})
		} else {
			out = append(out, Span{Text: line[m[4]:m[5]], URL: line[m[6]:m[7]]})
		}
		at = m[1]
	}
	if at < len(line) {
		out = append(out, Span{Text: line[at:]})
	}
	return out
}
