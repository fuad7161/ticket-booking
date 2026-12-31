package owner

import (
	"testing"

	"bookingapp/internal/business"
)

func TestEveryTypeIsInAGroup(t *testing.T) {
	if got := inGroups(allWords); len(got) != len(allWords) {
		t.Errorf("%d of %d types are in a group", len(got), len(allWords))
	}
}

func TestEveryTypeHasWords(t *testing.T) {
	if len(allWords) != len(business.Types) {
		t.Fatalf("%d types but %d sets of words", len(business.Types), len(allWords))
	}
	for i, bt := range business.Types {
		w := allWords[i]
		if w.Type != bt.ID {
			t.Errorf("place %d: words for %q, type %q", i, w.Type, bt.ID)
		}
		if bt.Group != (w.Spots != "") || bt.Group != (w.Max != "") {
			t.Errorf("%s: only classes and events ask for spots", bt.ID)
		}
		if typeIcons[bt.ID] == "" {
			t.Errorf("%s has no icon", bt.ID)
		}
		for _, group := range []bool{false, true} {
			g := w.For(group)
			for _, s := range []string{g.Title, g.Area, g.Business, g.Person, g.People, g.One, g.Many, g.Name, g.NameEx, g.Length, g.Price} {
				if s == "" {
					t.Errorf("%s (group %v): a word is missing", bt.ID, group)
				}
			}
			if group && (g.Spots == "" || g.Max == "") {
				t.Errorf("%s: no words for a group", bt.ID)
			}
			if group == (g.Count != "") {
				t.Errorf("%s (group %v): only one-at-a-time services ask how many", bt.ID, group)
			}
			if g.People != w.People {
				t.Errorf("%s: people changed name", bt.ID)
			}
		}
	}
}

// A QR code of level H can lose up to 30%; the logo must stay far below that,
// in the middle, and off the squares in the corners (8 dots).
func TestLogoFitsInQR(t *testing.T) {
	for size := 21; size <= 97; size += 4 {
		at, side := QR{Size: size}.hole()
		if 2*at+side != size || side*side*100 > 8*size*size || at < 8 {
			t.Errorf("%d: a hole of %d at %d", size, side, at)
		}
	}
}
