package server

import (
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"bookingapp/internal/booking"
	"bookingapp/internal/i18n"
	"bookingapp/web/components/public"
)

const icsTime = "20060102T150405Z"

// calendarFile builds an iCalendar file for a booking, with an alarm 2 hours
// before: the customer's own phone reminds them, for free. The UID stays the
// same when the booking moves, so adding it again updates the event.
func calendarFile(l i18n.Lang, b booking.Booking, business public.Business, link string, now time.Time) string {
	var sb strings.Builder
	line := func(s string) {
		sb.WriteString(foldLine(s))
		sb.WriteString("\r\n")
	}
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:-//Booking app//EN")
	line("METHOD:PUBLISH")
	line("BEGIN:VEVENT")
	line("UID:" + b.Code + "-" + business.Slug + "@booking")
	line("DTSTAMP:" + now.UTC().Format(icsTime))
	line("DTSTART:" + b.Start.UTC().Format(icsTime))
	line("DTEND:" + b.End.UTC().Format(icsTime))
	line("SUMMARY:" + icsText(eventTitle(l, b, business)))
	line("DESCRIPTION:" + icsText(eventDetails(l, b, business, link)))
	if business.Address != "" {
		line("LOCATION:" + icsText(business.Address))
	}
	line("URL:" + link)
	line("BEGIN:VALARM")
	line("ACTION:DISPLAY")
	line("DESCRIPTION:" + icsText(eventTitle(l, b, business)))
	line("TRIGGER:-PT2H")
	line("END:VALARM")
	line("END:VEVENT")
	line("END:VCALENDAR")
	return sb.String()
}

func googleCalendarURL(l i18n.Lang, b booking.Booking, business public.Business, link string) string {
	q := url.Values{
		"action":  {"TEMPLATE"},
		"text":    {eventTitle(l, b, business)},
		"dates":   {b.Start.UTC().Format(icsTime) + "/" + b.End.UTC().Format(icsTime)},
		"details": {eventDetails(l, b, business, link)},
	}
	if business.Address != "" {
		q.Set("location", business.Address)
	}
	return "https://calendar.google.com/calendar/render?" + q.Encode()
}

func eventTitle(l i18n.Lang, b booking.Booking, business public.Business) string {
	return l.F("%s at %s", b.ServiceName, business.Name)
}

func eventDetails(l i18n.Lang, b booking.Booking, business public.Business, link string) string {
	with := ""
	if b.ResourceName != "" {
		with = l.F("With: %s", b.ResourceName) + "\n"
	}
	return with + l.F("Booking code: %s", public.Code(b.Code)) + "\n" + l.F("Phone: %s", business.Phone) + "\n" + l.F("View or change: %s", link)
}

// icsText escapes text for iCalendar (RFC 5545 §3.3.11).
func icsText(s string) string {
	return strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\r\n", `\n`, "\n", `\n`, "\r", `\n`).Replace(s)
}

// foldLine splits lines longer than 75 bytes (RFC 5545 §3.1) without
// cutting a character in half.
func foldLine(s string) string {
	var sb strings.Builder
	n := 0
	for _, r := range s {
		size := utf8.RuneLen(r)
		if n+size > 73 {
			sb.WriteString("\r\n ")
			n = 1
		}
		sb.WriteRune(r)
		n += size
	}
	return sb.String()
}
