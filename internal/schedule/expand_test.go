package schedule

import (
	"testing"
	"time"
)

func mustLoad(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func hm(h, m int) int { return h*60 + m }

// local formats instants in loc for readable comparisons.
func local(ts []time.Time, loc *time.Location) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.In(loc).Format("Mon 2006-01-02 15:04 MST")
	}
	return out
}

func equal(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d starts, want %d\n got: %q\nwant: %q", len(got), len(want), got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("start %d: got %q, want %q\n got: %q", i, got[i], want[i], got)
		}
	}
}

func TestStartsEveryDuration(t *testing.T) {
	dhaka := mustLoad(t, "Asia/Dhaka") // UTC+6, no DST
	day := Date{2026, 3, 2}            // a Monday
	rules := []Rule{{Weekday: time.Monday, Start: hm(9, 0), End: hm(11, 0)}}
	got := Starts(rules, dhaka, 30*time.Minute, day, day)
	equal(t, local(got, dhaka), []string{
		"Mon 2026-03-02 09:00 +06", "Mon 2026-03-02 09:30 +06",
		"Mon 2026-03-02 10:00 +06", "Mon 2026-03-02 10:30 +06",
	})
	if got[0] != time.Date(2026, 3, 2, 3, 0, 0, 0, time.UTC) {
		t.Errorf("stored as %v, want 03:00 UTC", got[0])
	}
	if got[0].Location() != time.UTC {
		t.Error("starts must be UTC")
	}
}

func TestStartsIntervalAndFit(t *testing.T) {
	dhaka := mustLoad(t, "Asia/Dhaka")
	day := Date{2026, 3, 2}
	// 45-min service offered every 30 min between 9:00 and 10:30: the last
	// start that fits is 9:30 (ends 10:15); 10:00 would end at 10:45.
	rules := []Rule{{Weekday: time.Monday, Start: hm(9, 0), End: hm(10, 30), Every: 30}}
	equal(t, local(Starts(rules, dhaka, 45*time.Minute, day, day), dhaka), []string{
		"Mon 2026-03-02 09:00 +06", "Mon 2026-03-02 09:30 +06",
	})
	// A class: the window is exactly one duration long, so one session.
	class := []Rule{{Weekday: time.Monday, Start: hm(18, 0), End: hm(19, 0)}}
	equal(t, local(Starts(class, dhaka, time.Hour, day, day), dhaka), []string{"Mon 2026-03-02 18:00 +06"})
	// Running until midnight.
	late := []Rule{{Weekday: time.Monday, Start: hm(23, 0), End: 1440}}
	equal(t, local(Starts(late, dhaka, 30*time.Minute, day, day), dhaka), []string{
		"Mon 2026-03-02 23:00 +06", "Mon 2026-03-02 23:30 +06",
	})
}

func TestStartsWeekdaysAndValidity(t *testing.T) {
	dhaka := mustLoad(t, "Asia/Dhaka")
	until := Date{2026, 3, 10}
	from := Date{2026, 3, 4}
	rules := []Rule{
		{Weekday: time.Tuesday, Start: hm(18, 0), End: hm(19, 0)},
		{Weekday: time.Thursday, Start: hm(18, 0), End: hm(19, 0), From: &from, Until: &until},
	}
	// Mon 2 March .. Sun 15 March: Tuesdays 3 and 10; Thursday 5 only
	// (12 March is after the rule's end date).
	got := Starts(rules, dhaka, time.Hour, Date{2026, 3, 2}, Date{2026, 3, 15})
	equal(t, local(got, dhaka), []string{
		"Tue 2026-03-03 18:00 +06", "Thu 2026-03-05 18:00 +06", "Tue 2026-03-10 18:00 +06",
	})
}

func TestStartsOverlappingRules(t *testing.T) {
	dhaka := mustLoad(t, "Asia/Dhaka")
	day := Date{2026, 3, 2}
	rules := []Rule{
		{Weekday: time.Monday, Start: hm(9, 0), End: hm(10, 0)},
		{Weekday: time.Monday, Start: hm(9, 30), End: hm(10, 30)},
		{Weekday: time.Monday, Start: hm(9, 15), End: hm(9, 45)},
	}
	equal(t, local(Starts(rules, dhaka, 30*time.Minute, day, day), dhaka), []string{
		"Mon 2026-03-02 09:00 +06", "Mon 2026-03-02 09:15 +06",
		"Mon 2026-03-02 09:30 +06", "Mon 2026-03-02 10:00 +06",
	})
}

func TestStartsDSTSpringForward(t *testing.T) {
	ny := mustLoad(t, "America/New_York")
	day := Date{2026, 3, 8} // 02:00 → 03:00
	rules := []Rule{{Weekday: time.Sunday, Start: hm(1, 0), End: hm(4, 0)}}
	got := Starts(rules, ny, 30*time.Minute, day, day)
	// 02:00 and 02:30 don't exist that night and are skipped.
	equal(t, local(got, ny), []string{
		"Sun 2026-03-08 01:00 EST", "Sun 2026-03-08 01:30 EST",
		"Sun 2026-03-08 03:00 EDT", "Sun 2026-03-08 03:30 EDT",
	})
	if gap := got[2].Sub(got[1]); gap != 30*time.Minute {
		t.Errorf("01:30 EST → 03:00 EDT is %v of real time, want 30m", gap)
	}
}

func TestStartsDSTFallBack(t *testing.T) {
	ny := mustLoad(t, "America/New_York")
	day := Date{2026, 11, 1} // 02:00 EDT → 01:00 EST
	rules := []Rule{{Weekday: time.Sunday, Start: hm(0, 30), End: hm(3, 0)}}
	got := Starts(rules, ny, 30*time.Minute, day, day)
	// 01:00 and 01:30 happen twice; only the first (EDT) is offered.
	equal(t, local(got, ny), []string{
		"Sun 2026-11-01 00:30 EDT", "Sun 2026-11-01 01:00 EDT", "Sun 2026-11-01 01:30 EDT",
		"Sun 2026-11-01 02:00 EST", "Sun 2026-11-01 02:30 EST",
	})
}

func TestStartsHalfHourDST(t *testing.T) {
	lordHowe := mustLoad(t, "Australia/Lord_Howe") // DST shifts by 30 minutes
	day := Date{2026, 10, 4}                       // 02:00 → 02:30
	rules := []Rule{{Weekday: time.Sunday, Start: hm(1, 30), End: hm(3, 30), Every: 15}}
	got := Starts(rules, lordHowe, 30*time.Minute, day, day)
	var walls []string
	for _, t := range got {
		walls = append(walls, t.In(lordHowe).Format("15:04"))
	}
	equal(t, walls, []string{"01:30", "01:45", "02:30", "02:45", "03:00"})
}

func TestStartsTimezoneOffsets(t *testing.T) {
	day := Date{2026, 3, 2}
	rules := []Rule{{Weekday: time.Monday, Start: hm(9, 0), End: hm(9, 30)}}
	for _, tc := range []struct {
		zone string
		utc  string
	}{
		{"Asia/Dhaka", "2026-03-02T03:00:00Z"},
		{"Asia/Kolkata", "2026-03-02T03:30:00Z"},
		{"Asia/Kathmandu", "2026-03-02T03:15:00Z"},
		{"America/St_Johns", "2026-03-02T12:30:00Z"},
		{"Pacific/Kiritimati", "2026-03-01T19:00:00Z"}, // UTC+14: the UTC date is the day before
		{"UTC", "2026-03-02T09:00:00Z"},
	} {
		got := Starts(rules, mustLoad(t, tc.zone), 30*time.Minute, day, day)
		if len(got) != 1 || got[0].Format(time.RFC3339) != tc.utc {
			t.Errorf("%s: got %v, want %s", tc.zone, got, tc.utc)
		}
	}
}

func TestDate(t *testing.T) {
	d := Date{2026, 12, 31}
	if got := d.AddDays(1); got != (Date{2027, 1, 1}) {
		t.Errorf("AddDays: %v", got)
	}
	if got := (Date{2028, 3, 1}).AddDays(-1); got != (Date{2028, 2, 29}) {
		t.Errorf("leap day: %v", got)
	}
	if d.Weekday() != time.Thursday || !d.Before(Date{2027, 1, 1}) || d.String() != "2026-12-31" {
		t.Error("Weekday/Before/String")
	}
}
