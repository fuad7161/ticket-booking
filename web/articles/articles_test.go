package articles

import (
	"strings"
	"testing"

	"bookingapp/internal/i18n"
)

func TestArticles(t *testing.T) {
	names, err := files.ReadDir(".")
	if err != nil || len(names) != 2*len(published) {
		t.Errorf("%d files for %d articles: is one missing in published? %v", len(names), len(published), err)
	}
	english, bangla := All(i18n.English), All(i18n.Bangla)
	for i, en := range english {
		bn := bangla[i]
		if i > 0 && en.Date.After(english[i-1].Date) {
			t.Errorf("%s: the newest comes first", en.Slug)
		}
		// Both languages say the same, in the same order.
		if len(en.Blocks) != len(bn.Blocks) {
			t.Errorf("%s: %d parts in English, %d in Bangla", en.Slug, len(en.Blocks), len(bn.Blocks))
			continue
		}
		for j, b := range en.Blocks {
			if o := bn.Blocks[j]; b.Kind != o.Kind || len(b.Lines) != len(o.Lines) {
				t.Errorf("%s: part %d is %s with %d lines in English, %s with %d in Bangla", en.Slug, j, b.Kind, len(b.Lines), o.Kind, len(o.Lines))
			}
		}
		for _, a := range []Article{en, bn} {
			if n := len([]rune(a.Description)); n > 170 {
				t.Errorf("%s: a description of %d letters is cut off in search results", a.Title, n)
			}
			for _, b := range a.Blocks {
				for _, line := range b.Lines {
					for _, s := range line {
						if strings.Contains(s.Text, "**") || strings.Contains(s.Text, "](") {
							t.Errorf("%s: unread mark in %q", a.Title, s.Text)
						}
						if slug, ok := strings.CutPrefix(s.URL, "/blog/"); ok {
							if _, ok := Find(i18n.English, slug); !ok {
								t.Errorf("%s: dead link %s", a.Title, s.URL)
							}
						} else if s.URL != "" && s.URL != "/signup" {
							t.Errorf("%s: unknown link %s", a.Title, s.URL)
						}
					}
				}
			}
		}
	}
}

func TestParse(t *testing.T) {
	a, err := parse("title: T: one\ndescription: D\n\nA **b** [c](/d).\n\n## H\n\n- x\n- y\n\n1. z")
	if err != nil || a.Title != "T: one" || len(a.Blocks) != 4 {
		t.Fatalf("%+v, %v", a, err)
	}
	if line := a.Blocks[0].Lines[0]; len(line) != 5 || !line[1].Bold || line[3].URL != "/d" || line[4].Text != "." {
		t.Errorf("%+v", line)
	}
	if a.Blocks[1].Kind != "h2" || a.Blocks[2].Kind != "ul" || len(a.Blocks[2].Lines) != 2 || a.Blocks[3].Kind != "ol" || a.Blocks[3].Lines[0][0].Text != "z" {
		t.Errorf("%+v", a.Blocks)
	}
	for _, bad := range []string{"title: T\n\ntext", "title: T\ndescription: D", "what: no\n\ntext"} {
		if _, err := parse(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
