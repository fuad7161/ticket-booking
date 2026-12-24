package public

import (
	"testing"

	"bookingapp/internal/i18n"
)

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
		if got := Money(i18n.English, tt.minor, tt.currency); got != tt.want {
			t.Errorf("Money(%s) = %q, want %q", tt.currency, got, tt.want)
		}
	}
}

func TestWords(t *testing.T) {
	const en, bn = i18n.English, i18n.Bangla
	price := int64(150000)
	for _, tt := range []struct{ got, want string }{
		{Duration(en, 45), "45 min"}, {Duration(en, 60), "1 hr"}, {Duration(en, 90), "1 hr 30 min"},
		{Notice(en, 30), "30 minutes"}, {Notice(en, 60), "1 hour"}, {Notice(en, 1440), "24 hours"}, {Notice(en, 2880), "2 days"},
		{Zone(en, "America/New_York"), "New York time"}, {Zone(en, "UTC"), "UTC time"},
		{Duration(bn, 90), "১ ঘণ্টা ৩০ মিনিট"}, {Notice(bn, 2880), "২ দিন"}, {Zone(bn, "Asia/Dhaka"), "ঢাকা সময়"},
		{Money(bn, &price, "BDT"), "৳১,৫০০"}, {Money(bn, &price, "USD"), "USD ১,৫০০"}, {Money(bn, nil, "BDT"), "ফ্রি"},
		{Code("K7QX3MWD"), "K7QX 3MWD"},
		{WhatsApp("+8801711000001", "Hi & bye"), "https://wa.me/8801711000001?text=Hi%20%26%20bye"},
	} {
		if tt.got != tt.want {
			t.Errorf("got %q, want %q", tt.got, tt.want)
		}
	}
}
