package phone

import "testing"

func TestParse(t *testing.T) {
	tests := []struct{ in, region, want string }{
		{"01711000001", "BD", "+8801711000001"},
		{" 01711-000 001 ", "BD", "+8801711000001"},
		{"+880 1711 000001", "US", "+8801711000001"},
		{"8801711000001", "BD", "+8801711000001"},
		{"০১৭১১০০০০০১", "BD", "+8801711000001"}, // Bengali digits
		{"020 7946 0958", "GB", "+442079460958"},
		{"01711000001", "", ""}, // no country to assume
		{"0171100", "BD", ""},
		{"hello", "BD", ""},
		{"", "BD", ""},
	}
	for _, tt := range tests {
		got, err := Parse(tt.in, tt.region)
		if got != tt.want || (err == nil) != (tt.want != "") {
			t.Errorf("Parse(%q, %q) = %q, %v; want %q", tt.in, tt.region, got, err, tt.want)
		}
	}
}

func TestRegionAndDisplay(t *testing.T) {
	if got := Region("+8801711000001"); got != "BD" {
		t.Errorf("Region = %q", got)
	}
	if got := Region("junk"); got != "" {
		t.Errorf("Region(junk) = %q", got)
	}
	if got := Display("+8801711000001"); got != "+880 1711-000001" {
		t.Errorf("Display = %q", got)
	}
}
