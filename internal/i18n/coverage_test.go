package i18n_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"bookingapp/internal/business"
	"bookingapp/internal/i18n"
)

// These tests read the source, so a new text can't be forgotten: every text
// a person may see has to be in bn.go, and every line of bn.go is used.

const root = "../.."

// keyArgs says which arguments of a call are texts to translate.
var keyArgs = map[string][]int{
	"say": {1}, "sayf": {1}, "T": {0}, "F": {0}, "Say": {0}, "count": {2, 3}, "before": {2},
}

// sentence is a literal that looks like a text for people. Handlers and
// templates pass some around before translating them.
var sentence = regexp.MustCompile(`^[A-Z“][a-z'’]+([ ,.?!:-]|$)`)

// notText are literals that look like one but aren't.
var notText = regexp.MustCompile(`^(Content-|Cache-|X-|Accept|Retry-|Referrer-|Vary$|Cookie|Location|Asia/|Referer|Origin|Connection|Set-|(Organization|Offer)$)|/`) // the last two: schema.org

func texts(t *testing.T) map[string]string {
	t.Helper()
	found := map[string]string{}
	for _, dir := range []string{"internal/server", "internal/business", "internal/notify", "web/components"} {
		walk(t, dir, ".go", func(path string) {
			if strings.HasSuffix(path, "_test.go") {
				return
			}
			set := token.NewFileSet()
			file, err := parser.ParseFile(set, path, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			look := func(e ast.Expr, always bool) {
				lit, ok := e.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					return
				}
				s, _ := strconv.Unquote(lit.Value)
				if always || (sentence.MatchString(s) && !notText.MatchString(s)) {
					found[s] = set.Position(lit.Pos()).String()
				}
			}
			loose := (strings.Contains(path, "internal/server") || strings.HasSuffix(path, "words.go") || strings.HasSuffix(path, "push.go"))
			ast.Inspect(file, func(n ast.Node) bool {
				// The words of the business types: all but the IDs.
				if kv, ok := n.(*ast.KeyValueExpr); ok && strings.HasSuffix(path, "words.go") {
					if key, ok := kv.Key.(*ast.Ident); ok && key.Name != "Type" && key.Name != "Area" && key.Name != "ID" && key.Name != "Icon" {
						look(kv.Value, true)
					}
				}
				call, ok := n.(*ast.CallExpr)
				if !ok {
					if lit, isLit := n.(*ast.BasicLit); isLit && loose {
						look(lit, false)
					}
					return true
				}
				name := ""
				switch f := call.Fun.(type) {
				case *ast.Ident:
					name = f.Name
				case *ast.SelectorExpr:
					name = f.Sel.Name
					if name == "Error" || name == "Warn" || name == "Info" || name == "New" || name == "Errorf" || name == "JoinPath" {
						return false // logs and internal errors
					}
				}
				for _, i := range keyArgs[name] {
					if i < len(call.Args) {
						look(call.Args[i], true)
					}
				}
				return true
			})
		})
	}
	say := regexp.MustCompile(`say\("((?:[^"\\]|\\.)*)"\)`)
	walk(t, "web/static/js", ".js", func(path string) {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range say.FindAllStringSubmatch(string(b), -1) {
			if !strings.Contains(js(t), strconv.Quote(m[1])+":") {
				t.Errorf("%s: %q isn't in bn.js", path, m[1])
			}
		}
	})
	for _, p := range business.Places {
		found[p.Name] = "places.go"
		found[strings.ReplaceAll(p.Zone[strings.LastIndexByte(p.Zone, '/')+1:], "_", " ")] = "places.go"
	}
	return found
}

func js(t *testing.T) string {
	b, err := os.ReadFile(filepath.Join(root, "web/static/js/bn.js"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func walk(t *testing.T, dir, ext string, f func(path string)) {
	t.Helper()
	err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(path, ext) {
			f(path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestEverythingHasBangla(t *testing.T) {
	found := texts(t)
	if len(found) < 300 {
		t.Fatalf("only %d texts found: the search is broken", len(found))
	}
	var missing []string
	for s, where := range found {
		if !i18n.Has(s) {
			missing = append(missing, fmt.Sprintf("%s: %q", strings.TrimPrefix(where, "../../"), s))
		}
	}
	slices.Sort(missing)
	for _, m := range missing {
		t.Errorf("no Bangla: %s", m)
	}
	all := source(t)
	for _, s := range i18n.Keys() {
		if _, ok := found[s]; !ok && !strings.Contains(all, strconv.Quote(s)) {
			t.Errorf("in bn.go but not used: %q", s)
		}
	}
}

// source is all code that has texts, to find the ones that go through a
// variable first.
func source(t *testing.T) string {
	var all strings.Builder
	for _, dir := range []string{"internal/server", "internal/business", "internal/notify", "web/components"} {
		walk(t, dir, ".go", func(path string) {
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			all.Write(b)
		})
	}
	return all.String()
}

// A translation has to use every value its English text has.
func TestValuesSurvive(t *testing.T) {
	verb := regexp.MustCompile(`%[sd]`)
	for _, s := range i18n.Keys() {
		n := len(verb.FindAllString(s, -1))
		args := make([]any, n)
		for i := range args {
			args[i] = fmt.Sprintf("<%d>", i)
		}
		out := i18n.Bangla.F(s, args...)
		for i := range args {
			if !strings.Contains(out, fmt.Sprintf("<%d>", i)) {
				t.Errorf("%q loses value %d: %q", s, i+1, out)
			}
		}
		if strings.Contains(out, "%!") {
			t.Errorf("%q: bad format: %q", s, out)
		}
	}
}

// Text written straight into a template stays English in Bangla.
func TestNoBareText(t *testing.T) {
	tag := regexp.MustCompile(`<[^>]*>|^[^<]*>|<[^>]*$`)
	attr := regexp.MustCompile(`(?:aria-label|placeholder|title|alt)="([^"]+)"`)
	word := regexp.MustCompile(`[A-Za-z]{2,}`)
	attribute := regexp.MustCompile(`^ (open|checked|selected|autofocus|data-[a-z-]+)$`)
	same := []string{"WhatsApp", "SMS", "English", "K7QX 3MWD", "9BC4XK72LM", "karims-barber"}
	walk(t, "web/components", "_templ.go", func(path string) {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			f, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || f.Sel.Name != "WriteString" || len(call.Args) != 3 {
				return true
			}
			lit, ok := call.Args[2].(*ast.BasicLit)
			if !ok {
				return true
			}
			s, _ := strconv.Unquote(lit.Value)
			if attribute.MatchString(s) {
				return true
			}
			bare := []string{}
			for _, m := range attr.FindAllStringSubmatch(s, -1) {
				bare = append(bare, m[1])
			}
			if strings.Contains(s, "<") || !strings.ContainsAny(s, `="`) {
				bare = append(bare, tag.ReplaceAllString(s, " "))
			}
			for _, b := range bare {
				b = strings.TrimSpace(html.UnescapeString(b))
				if word.MatchString(b) && !slices.Contains(same, b) {
					t.Errorf("%s: %q isn't translated", filepath.Base(path), b)
				}
			}
			return true
		})
	})
}
