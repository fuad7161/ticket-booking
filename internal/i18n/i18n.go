// Package i18n shows the site in English or Bangla.
//
// The English text is the key: code reads normally, and text without a
// translation still shows in English. Bangla is in bn.go; coverage_test.go
// fails when a text on a page has none.
package i18n

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Lang is a language of the site.
type Lang string

const (
	English Lang = "en"
	Bangla  Lang = "bn"
)

// Parse reads a language code.
func Parse(code string) (Lang, bool) {
	l := Lang(code)
	return l, l == English || l == Bangla
}

// FromBrowser picks the language a browser asks for first (Accept-Language).
func FromBrowser(header string) Lang {
	first, _, _ := strings.Cut(header, ",")
	first, _, _ = strings.Cut(first, ";")
	base, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(first)), "-")
	if base == "bn" {
		return Bangla
	}
	return English
}

// Other is the language the switch offers.
func (l Lang) Other() Lang {
	if l == Bangla {
		return English
	}
	return Bangla
}

type key int

const (
	langKey key = iota
	pageKey
)

// With returns a context for pages in this language.
func With(ctx context.Context, l Lang) context.Context { return context.WithValue(ctx, langKey, l) }

// From returns the language of a page; English without one.
func From(ctx context.Context) Lang {
	if l, ok := ctx.Value(langKey).(Lang); ok {
		return l
	}
	return English
}

// WithPage remembers the page's own address, for the language switch.
func WithPage(ctx context.Context, path string) context.Context {
	return context.WithValue(ctx, pageKey, path)
}

// Page is the address set by WithPage.
func Page(ctx context.Context) string {
	p, _ := ctx.Value(pageKey).(string)
	return p
}

// T translates a text without values.
func (l Lang) T(text string) string {
	if l == Bangla {
		if s, ok := bangla[text]; ok {
			return s
		}
	}
	return text
}

// F translates a format and fills in the values. It takes only %s and %d.
// Numbers and weekdays are written in the language; other values stay as
// they are.
func (l Lang) F(format string, args ...any) string {
	if l == English {
		return fmt.Sprintf(format, args...)
	}
	local := make([]any, len(args))
	for i, a := range args {
		switch v := a.(type) {
		case int, int32, int64:
			local[i] = l.Digits(fmt.Sprint(v))
		case time.Weekday:
			local[i] = l.Weekday(v)
		case Text:
			local[i] = v.In(l)
		default:
			local[i] = a
		}
	}
	return fmt.Sprintf(strings.ReplaceAll(l.T(format), "%d", "%s"), local...)
}

// Text is a message made where the language isn't known, such as a domain
// package. The page translates it.
type Text struct {
	format string
	args   []any
}

// Say makes a Text.
func Say(format string, args ...any) Text { return Text{format, args} }

// In writes the text in a language.
func (t Text) In(l Lang) string {
	if len(t.args) == 0 {
		return l.T(t.format)
	}
	return l.F(t.format, t.args...)
}

func (t Text) String() string { return t.In(English) }

// Empty reports that there is no message.
func (t Text) Empty() bool { return t.format == "" }

// Digits writes the digits of s in the language.
func (l Lang) Digits(s string) string {
	if l != Bangla {
		return s
	}
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return '০' + (r - '0')
		}
		return r
	}, s)
}

// Int writes a number.
func (l Lang) Int(n int) string { return l.Digits(strconv.Itoa(n)) }

// Has reports a Bangla text; Keys lists the English ones. For tests.
func Has(text string) bool { _, ok := bangla[text]; return ok }

func Keys() []string { return slices.Collect(maps.Keys(bangla)) }
