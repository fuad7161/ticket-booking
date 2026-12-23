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
)

// Money formats an amount in the currency's smallest unit: 30000 BDT →
// "BDT 300", 1050 USD → "USD 10.50". No price means "Free".
func Money(minor *int64, currency string) string {
	if minor == nil || *minor == 0 {
		return "Free"
	}
	digits := 2
	switch currency {
	case "BIF", "CLP", "DJF", "GNF", "ISK", "JPY", "KMF", "KRW", "PYG", "RWF", "UGX", "VND", "VUV", "XAF", "XOF", "XPF":
		digits = 0
	case "BHD", "IQD", "JOD", "KWD", "LYD", "OMR", "TND":
		digits = 3
	}
	unit := int64(1)
	for range digits {
		unit *= 10
	}
	out := currency + " " + groupThousands(*minor/unit)
	if rest := *minor % unit; rest != 0 {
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
func Duration(minutes int) string {
	h, m := minutes/60, minutes%60
	switch {
	case h == 0:
		return fmt.Sprintf("%d min", m)
	case m == 0:
		return fmt.Sprintf("%d hr", h)
	}
	return fmt.Sprintf("%d hr %d min", h, m)
}

// Notice formats a time limit in a sentence: "2 hours", "24 hours", "3 days".
func Notice(minutes int) string {
	switch {
	case minutes >= 2880 && minutes%1440 == 0:
		return plural(minutes/1440, "day")
	case minutes >= 60 && minutes%60 == 0:
		return plural(minutes/60, "hour")
	}
	return plural(minutes, "minute")
}

func plural(n int, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return fmt.Sprintf("%d %ss", n, unit)
}

// Times must already be in the business's timezone.

func Clock(t time.Time) string { return t.Format("3:04 PM") }

func Date(t time.Time) string { return t.Format("Monday, 2 January 2006") }

func DateTime(t time.Time) string { return t.Format("Mon, 2 Jan 2006") + " at " + Clock(t) }

// Zone names a timezone for people: "Asia/Dhaka" → "Dhaka time".
func Zone(iana string) string {
	return strings.ReplaceAll(iana[strings.LastIndexByte(iana, '/')+1:], "_", " ") + " time"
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

// qrBox leaves the 4-module quiet border scanners need.
func qrBox(size int) string {
	return fmt.Sprintf("-4 -4 %d %d", size+8, size+8)
}
