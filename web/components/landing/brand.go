// Package landing renders the public marketing homepage. It is
// presentation only: no domain logic, no database access.
package landing

import (
	"fmt"
	"strings"
)

// Brand is the product name shown on the homepage. It is a working name:
// change it here and everywhere on the page follows.
const Brand = "Kept"

// SignupURL is where "create your booking page" buttons go. The sign-up
// flow arrives in M4 (PLAN.md); until then this route does not exist yet.
const SignupURL = "/signup"

// words splits a phrase for the word-by-word heading reveal.
func words(s string) []string { return strings.Fields(s) }

// navItem is one link in the header and footer.
type navItem struct{ Label, Href, Section string }

var navItems = []navItem{
	{"Product", "#showcase", "showcase"},
	{"Features", "#features", "features"},
	{"How it works", "#how", "how"},
	{"Who it's for", "#stories", "stories"},
}

// qrPath is a fixed, decorative QR-like pattern (not a real code) for the
// "share your link" illustration: a 21x21 grid with finder squares in three
// corners, drawn as one SVG path.
func qrPath() string {
	var b strings.Builder
	for _, c := range qrCells() {
		fmt.Fprintf(&b, "M%d %dh1v1h-1z", c[0], c[1])
	}
	return b.String()
}

func qrCells() [][2]int {
	const n = 21
	var cells [][2]int
	finder := func(x, y int) bool {
		in := func(ox, oy int) bool {
			dx, dy := x-ox, y-oy
			if dx < 0 || dy < 0 || dx > 6 || dy > 6 {
				return false
			}
			return dx == 0 || dy == 0 || dx == 6 || dy == 6 || (dx >= 2 && dx <= 4 && dy >= 2 && dy <= 4)
		}
		return in(0, 0) || in(n-7, 0) || in(0, n-7)
	}
	reserved := func(x, y int) bool {
		return (x < 8 && y < 8) || (x >= n-8 && y < 8) || (x < 8 && y >= n-8)
	}
	for y := range n {
		for x := range n {
			switch {
			case finder(x, y):
				cells = append(cells, [2]int{x, y})
			case !reserved(x, y) && (x*7+y*13+x*y)%5 < 2:
				cells = append(cells, [2]int{x, y})
			}
		}
	}
	return cells
}
