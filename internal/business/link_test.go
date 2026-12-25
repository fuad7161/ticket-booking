package business

import (
	"strings"
	"testing"
)

func TestLinkIdeas(t *testing.T) {
	got := linkIdeas("dbox-turf", "Asia/Kuala_Lumpur", "turf")
	if got[0] != "dbox-turf-kuala-lumpur" || got[1] != "dbox-turf-my" || got[2] != "dbox-turf-2" {
		t.Errorf("got %v", got)
	}
	for _, idea := range linkIdeas(strings.Repeat("a", 50), "Asia/Dhaka", "badminton") {
		if !slugFormat.MatchString(idea) {
			t.Errorf("%q isn't a link", idea)
		}
	}
}
