package schedule

import (
	"slices"
	"time"
)

// Date is a calendar date in the provider's timezone.
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// DateOf returns t's calendar date in t's location.
func DateOf(t time.Time) Date {
	y, m, d := t.Date()
	return Date{y, m, d}
}

func (d Date) midnightUTC() time.Time { return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC) }

// AddDays returns the date n days later (or earlier, for negative n).
func (d Date) AddDays(n int) Date { return DateOf(d.midnightUTC().AddDate(0, 0, n)) }

// Weekday returns the day of the week.
func (d Date) Weekday() time.Weekday { return d.midnightUTC().Weekday() }

// Before reports whether d is before o.
func (d Date) Before(o Date) bool { return d.midnightUTC().Before(o.midnightUTC()) }

func (d Date) String() string { return d.midnightUTC().Format(time.DateOnly) }

// Rule is a repeating window of open hours, in local wall-clock time.
type Rule struct {
	Weekday     time.Weekday
	Start, End  int   // minutes from local midnight; End may be 1440
	Every       int   // minutes between start times; 0 means every service duration
	From, Until *Date // inclusive validity; nil means no limit
}

func (r Rule) appliesOn(d Date) bool {
	return d.Weekday() == r.Weekday &&
		(r.From == nil || !d.Before(*r.From)) &&
		(r.Until == nil || !r.Until.Before(d))
}

// Starts returns every start time the rules offer on local dates from..to
// (inclusive) for a service of the given length: UTC, ascending, without
// duplicates (overlapping rules offer a time once).
//
// A start is offered while start + duration still fits inside the rule's
// window (in wall-clock minutes). On DST days, wall-clock times that don't
// exist are skipped, and repeated times are used once, at their first
// occurrence (PLAN.md §6 rule 7).
func Starts(rules []Rule, loc *time.Location, duration time.Duration, from, to Date) []time.Time {
	durMin := int(duration / time.Minute)
	if durMin <= 0 {
		return nil
	}
	seen := map[int64]bool{}
	var out []time.Time
	for d := from; !to.Before(d); d = d.AddDays(1) {
		for _, r := range rules {
			if !r.appliesOn(d) {
				continue
			}
			step := r.Every
			if step <= 0 {
				step = durMin
			}
			for m := r.Start; m+durMin <= r.End; m += step {
				t, ok := LocalTime(loc, d, m)
				if !ok || seen[t.Unix()] {
					continue
				}
				seen[t.Unix()] = true
				out = append(out, t)
			}
		}
	}
	slices.SortFunc(out, func(a, b time.Time) int { return a.Compare(b) })
	return out
}

// LocalTime returns the instant (UTC) when the wall clock in loc shows
// minute m of date d. ok is false when that wall-clock time doesn't exist
// (the clocks jump over it). When it exists twice (clocks go back), the
// first occurrence is returned.
func LocalTime(loc *time.Location, d Date, m int) (t time.Time, ok bool) {
	h, mm := m/60, m%60
	guess := time.Date(d.Year, d.Month, d.Day, h, mm, 0, 0, loc)
	// time.Date picks one of the candidate offsets without saying which, so
	// look around the guess for every instant showing exactly this wall
	// time and keep the earliest. Offsets change by at most a few hours.
	for delta := -3 * time.Hour; delta <= 3*time.Hour; delta += 15 * time.Minute {
		c := guess.Add(delta)
		l := c.In(loc)
		if l.Year() == d.Year && l.Month() == d.Month && l.Day() == d.Day && l.Hour() == h && l.Minute() == mm {
			if !ok || c.Before(t) {
				t, ok = c, true
			}
		}
	}
	return t.UTC(), ok
}
