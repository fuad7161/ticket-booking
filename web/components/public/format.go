// Package public has the pages customers see: a business's page, booking a
// time and managing a booking. Presentation only: handlers build the view
// structs in view.go and these components render them.
package public

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"bookingapp/internal/i18n"
	"bookingapp/internal/platform/money"
)

// Money formats an amount in the currency's smallest unit: 30000 BDT →
// "BDT 300" (৳৩০০ in Bangla), 1050 USD → "USD 10.50". No price means "Free".
func Money(l i18n.Lang, minor *int64, currency string) string {
	if Free(minor) {
		return l.T("Free")
	}
	if l == i18n.Bangla && currency == "BDT" {
		return "৳" + l.Digits(Amount(*minor, currency))
	}
	return currency + " " + l.Digits(Amount(*minor, currency))
}

// Free reports that nothing has to be paid.
func Free(minor *int64) bool { return minor == nil || *minor == 0 }

// Amount writes only the number: 105000 USD → "1,050".
func Amount(minor int64, currency string) string {
	digits := money.Digits(currency)
	unit := int64(1)
	for range digits {
		unit *= 10
	}
	out := groupThousands(minor / unit)
	if rest := minor % unit; rest != 0 {
		out += fmt.Sprintf(".%0*d", digits, rest)
	}
	return out
}

func groupThousands(n int64) string {
	s := strconv.FormatInt(n, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// Duration formats a service's length: "45 min", "1 hr 30 min".
func Duration(l i18n.Lang, minutes int) string {
	h, m := minutes/60, minutes%60
	switch {
	case h == 0:
		return l.F("%d min", m)
	case m == 0:
		return l.F("%d hr", h)
	}
	return l.F("%d hr %d min", h, m)
}

// Notice formats a time limit in a sentence: "2 hours", "24 hours", "3 days".
func Notice(l i18n.Lang, minutes int) string {
	switch {
	case minutes >= 2880 && minutes%1440 == 0:
		return l.F("%d days", minutes/1440)
	case minutes == 60:
		return l.T("1 hour")
	case minutes >= 60 && minutes%60 == 0:
		return l.F("%d hours", minutes/60)
	case minutes == 1:
		return l.T("1 minute")
	}
	return l.F("%d minutes", minutes)
}

// Part is the part of the day a time belongs to: long lists are easier to
// read in three short ones.
func Part(l i18n.Lang, t time.Time) string {
	evening := 17
	if l == i18n.Bangla {
		evening = 18 // 5 PM is still বিকেল
	}
	switch h := t.Hour(); {
	case h < 12:
		return l.T("Morning")
	case h < evening:
		return l.T("Afternoon")
	}
	return l.T("Evening")
}

// Zone names a timezone for people: "Asia/Dhaka" → "Dhaka time".
func Zone(l i18n.Lang, iana string) string {
	return l.F("%s time", l.T(strings.ReplaceAll(iana[strings.LastIndexByte(iana, '/')+1:], "_", " ")))
}

// Code splits a booking code so it is easy to read aloud: "K7QX 3MWD".
func Code(c string) string {
	if len(c) != 8 {
		return c
	}
	return c[:4] + " " + c[4:]
}

// WhatsApp is a click-to-chat link. An empty phone lets the person choose
// the chat (used for "Send to myself").
func WhatsApp(e164, text string) string {
	u := "https://wa.me/" + strings.TrimPrefix(e164, "+")
	if text != "" {
		u += "?text=" + strings.ReplaceAll(url.QueryEscape(text), "+", "%20")
	}
	return u
}

// QRBox leaves the 4-module quiet border scanners need.
func QRBox(size int) string {
	return fmt.Sprintf("-4 -4 %d %d", size+8, size+8)
}
