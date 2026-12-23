package money

import "testing"

func TestParse(t *testing.T) {
	for _, c := range []struct {
		in, currency string
		want         int64 // 0: free, -1: invalid
		back         string
	}{
		{"300", "BDT", 30000, "300"}, {" 1,200 ", "BDT", 120000, "1200"}, {"10.5", "USD", 1050, "10.50"},
		{"1.250", "KWD", 1250, "1.250"}, {"500", "JPY", 500, "500"}, {"", "BDT", 0, ""}, {"0", "BDT", 0, ""},
		{"-5", "BDT", -1, ""}, {"abc", "BDT", -1, ""}, {"1.234", "BDT", -1, ""}, {"1.2.3", "KWD", -1, ""},
		{"99999999999", "BDT", -1, ""}, {"5 taka", "BDT", -1, ""}, {"+5", "BDT", -1, ""},
	} {
		got, err := Parse(c.in, c.currency)
		var n int64
		if err != nil {
			n = -1
		} else if got != nil {
			n = *got
		}
		if n != c.want {
			t.Errorf("Parse(%q, %s) = %d, want %d", c.in, c.currency, n, c.want)
		}
		if back := Input(got, c.currency); back != c.back {
			t.Errorf("Input(%q) = %q, want %q", c.in, back, c.back)
		}
	}
}
