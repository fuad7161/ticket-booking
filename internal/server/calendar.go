package server

import (
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"bookingapp/internal/booking"
	"bookingapp/web/components/public"
)

const icsTime = "20060102T150405Z"

// calendarFile builds an iCalendar file for a booking, with an alarm 2 hours
// before: the customer's own phone reminds them, for free. The UID stays the
// same when the booking moves, so adding it again updates the event.
func calendarFile(b booking.Booking, business public.Business, link string, now time.Time) string {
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
	line("SUMMARY:" + icsText(eventTitle(b, business)))
	line("DESCRIPTION:" + icsText(eventDetails(b, business, link)))
	line("URL:" + link)
	line("BEGIN:VALARM")
	line("ACTION:DISPLAY")
	line("DESCRIPTION:" + icsText(eventTitle(b, business)))
	line("TRIGGER:-PT2H")
	line("END:VALARM")
	line("END:VEVENT")
	line("END:VCALENDAR")
	return sb.String()
}

func googleCalendarURL(b booking.Booking, business public.Business, link string) string {
	q := url.Values{
		"action":  {"TEMPLATE"},
		"text":    {eventTitle(b, business)},
		"dates":   {b.Start.UTC().Format(icsTime) + "/" + b.End.UTC().Format(icsTime)},
		"details": {eventDetails(b, business, link)},
	}
	return "https://calendar.google.com/calendar/render?" + q.Encode()
}

func eventTitle(b booking.Booking, business public.Business) string {
	return b.ServiceName + " at " + business.Name
}

func eventDetails(b booking.Booking, business public.Business, link string) string {
	with := ""
	if b.ResourceName != "" {
		with = "With: " + b.ResourceName + "\n"
	}
	return with + "Booking code: " + public.Code(b.Code) + "\nPhone: " + business.Phone + "\nView or change: " + link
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
