package i18n

import (
	"fmt"
	"time"
)

// Dates and times. They must already be in the right timezone.

var (
	bnDays       = [7]string{"রবিবার", "সোমবার", "মঙ্গলবার", "বুধবার", "বৃহস্পতিবার", "শুক্রবার", "শনিবার"}
	bnShortDays  = [7]string{"রবি", "সোম", "মঙ্গল", "বুধ", "বৃহঃ", "শুক্র", "শনি"}
	bnMonths     = [12]string{"জানুয়ারি", "ফেব্রুয়ারি", "মার্চ", "এপ্রিল", "মে", "জুন", "জুলাই", "আগস্ট", "সেপ্টেম্বর", "অক্টোবর", "নভেম্বর", "ডিসেম্বর"}
	bnShortMonth = [12]string{"জানু", "ফেব", "মার্চ", "এপ্রিল", "মে", "জুন", "জুলাই", "আগস্ট", "সেপ্টে", "অক্টো", "নভে", "ডিসে"}
)

// Weekday is "Monday".
func (l Lang) Weekday(d time.Weekday) string {
	if l == Bangla && d >= 0 && d < 7 {
		return bnDays[d]
	}
	return d.String()
}

// ShortWeekday is "Mon".
func (l Lang) ShortWeekday(d time.Weekday) string {
	if l == Bangla {
		return bnShortDays[d]
	}
	return d.String()[:3]
}

// ShortMonth is "Jan".
func (l Lang) ShortMonth(m time.Month) string {
	if l == Bangla {
		return bnShortMonth[m-1]
	}
	return m.String()[:3]
}

// Month is "January 2006".
func (l Lang) Month(t time.Time) string {
	if l == Bangla {
		return bnMonths[t.Month()-1] + " " + l.Int(t.Year())
	}
	return t.Format("January 2006")
}

// Clock is "3:04 PM"; in Bangla the part of the day comes first.
func (l Lang) Clock(t time.Time) string {
	if l != Bangla {
		return t.Format("3:04 PM")
	}
	return bnPart(t.Hour()) + " " + l.Digits(t.Format("3:04"))
}

func bnPart(hour int) string {
	switch {
	case hour < 4 || hour >= 20:
		return "রাত"
	case hour < 6:
		return "ভোর"
	case hour < 12:
		return "সকাল"
	case hour < 15:
		return "দুপুর"
	case hour < 18:
		return "বিকেল"
	}
	return "সন্ধ্যা"
}

// Date is "Monday, 2 January 2006".
func (l Lang) Date(t time.Time) string { return l.DayMonth(t) + " " + l.Int(t.Year()) }

// DayMonth is "Monday, 2 January".
func (l Lang) DayMonth(t time.Time) string {
	if l == Bangla {
		return fmt.Sprintf("%s, %s", bnDays[t.Weekday()], l.dayMonth(t))
	}
	return t.Format("Monday, 2 January")
}

// PlainDate is "2 January 2006".
func (l Lang) PlainDate(t time.Time) string {
	if l == Bangla {
		return l.dayMonth(t) + " " + l.Int(t.Year())
	}
	return t.Format("2 January 2006")
}

func (l Lang) dayMonth(t time.Time) string { return l.Int(t.Day()) + " " + bnMonths[t.Month()-1] }

// ShortDate is "Mon, 2 Jan 2006".
func (l Lang) ShortDate(t time.Time) string {
	return fmt.Sprintf("%s, %s %s", l.ShortWeekday(t.Weekday()), l.ShortDay(t), l.Int(t.Year()))
}

// ShortDay is "2 Jan".
func (l Lang) ShortDay(t time.Time) string { return l.Int(t.Day()) + " " + l.ShortMonth(t.Month()) }

// DateTime is "Mon, 2 Jan 2006 at 3:04 PM".
func (l Lang) DateTime(t time.Time) string {
	if l == Bangla {
		return l.ShortDate(t) + ", " + l.Clock(t)
	}
	return l.ShortDate(t) + " at " + l.Clock(t)
}
