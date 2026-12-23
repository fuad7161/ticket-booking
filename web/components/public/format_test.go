package public

import "testing"

func TestMoney(t *testing.T) {
	n := func(v int64) *int64 { return &v }
	tests := []struct {
		minor    *int64
		currency string
		want     string
	}{
		{nil, "BDT", "Free"},
		{n(0), "BDT", "Free"},
		{n(30000), "BDT", "BDT 300"},
		{n(123456789), "USD", "USD 1,234,567.89"},
		{n(1005), "USD", "USD 10.05"},
		{n(1500), "JPY", "JPY 1,500"},
		{n(1500), "KWD", "KWD 1.500"},
	}
	for _, tt := range tests {
		if got := Money(tt.minor, tt.currency); got != tt.want {
			t.Errorf("Money(%s) = %q, want %q", tt.currency, got, tt.want)
		}
	}
}

func TestWords(t *testing.T) {
	for _, tt := range []struct{ got, want string }{
		{Duration(45), "45 min"}, {Duration(60), "1 hr"}, {Duration(90), "1 hr 30 min"},
		{Notice(30), "30 minutes"}, {Notice(60), "1 hour"}, {Notice(1440), "24 hours"}, {Notice(2880), "2 days"},
		{Zone("America/New_York"), "New York time"}, {Zone("UTC"), "UTC time"},
		{Code("K7QX3MWD"), "K7QX 3MWD"},
		{WhatsApp("+8801711000001", "Hi & bye"), "https://wa.me/8801711000001?text=Hi%20%26%20bye"},
	} {
		if tt.got != tt.want {
			t.Errorf("got %q, want %q", tt.got, tt.want)
		}
	}
}
