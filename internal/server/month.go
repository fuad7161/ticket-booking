package server

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	businesses "bookingapp/internal/business"
	"bookingapp/internal/i18n"
	"bookingapp/internal/schedule"
	"bookingapp/internal/store"
	"bookingapp/web/components/owner"
)

// The owner's calendar: a month with what can be booked on each day, and a
// switch for every service, person or place, and time of one day.

// monthView is what the calendar shows: which day, and how.
type monthView struct {
	day     time.Time // local midnight
	byPlace bool
	open    []string // items whose times are on the screen
}

func (s *Server) readMonthView(r *http.Request, o owned) monthView {
	v := monthView{day: s.dayFrom(o, r.FormValue("date")), byPlace: r.FormValue("by") == "place"}
	if open := r.FormValue("open"); open != "" && len(open) < 2000 {
		v.open = strings.Split(open, ",")
	}
	return v
}

func (v monthView) url(day time.Time) string {
	q := url.Values{"date": {day.Format(dateFormat)}}
	if v.byPlace {
		q.Set("by", "place")
	}
	return "/calendar?" + q.Encode()
}

// monthPage: GET /calendar?date=2027-01-02&by=place
func (s *Server) monthPage(w http.ResponseWriter, r *http.Request, o owned) {
	n, err := s.serviceCount(r.Context(), o)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if n == 0 {
		redirect(w, r, "/services/new")
		return
	}
	s.showMonth(w, r, o, http.StatusOK, s.readMonthView(r, o), "", "")
}

func (s *Server) showMonth(w http.ResponseWriter, r *http.Request, o owned, status int, v monthView, alert, done string) {
	m, err := s.month(r.Context(), o, v)
	if err != nil {
		s.ownerError(w, r, err)
		return
	}
	m.Day.Alert, m.Day.Done = alert, done
	noStore(w)
	if isHTMX(r) {
		s.render(w, r, status, owner.Calendar(m))
		return
	}
	s.render(w, r, status, owner.MonthPage(m))
}

// dayChanged answers a change to the day: the calendar again, or what was wrong.
func (s *Server) dayChanged(w http.ResponseWriter, r *http.Request, o owned, v monthView, err error, done string) {
	var invalid businesses.Invalid
	switch {
	case errors.As(err, &invalid):
		s.showMonth(w, r, o, http.StatusUnprocessableEntity, v, invalid["day"].In(o.lang), "")
	case err != nil:
		s.ownerError(w, r, err)
	case isHTMX(r):
		s.showMonth(w, r, o, http.StatusOK, v, "", done)
	default:
		to := v.url(v.day)
		if len(v.open) > 0 {
			to += "&open=" + url.QueryEscape(strings.Join(v.open, ","))
		}
		redirect(w, r, to+"#day-plan")
	}
}

// switchValue is what a switch sends: "off.12.5.480" is service 12 with
// place 5 at 8:00. 0 means all, and -1 the whole day.
func switchValue(on bool, service, place int64, minute int) string {
	word := "off"
	if on {
		word = "on"
	}
	return fmt.Sprintf("%s.%d.%d.%d", word, service, place, minute)
}

func readSwitch(value string) (in schedule.Switch, ok bool) {
	p := strings.Split(value, ".")
	if len(p) != 4 || (p[0] != "on" && p[0] != "off") {
		return in, false
	}
	service, err1 := strconv.ParseInt(p[1], 10, 64)
	place, err2 := strconv.ParseInt(p[2], 10, 64)
	minute, err3 := strconv.Atoi(p[3])
	return schedule.Switch{ServiceID: service, ResourceID: place, Minute: minute, On: p[0] == "on"}, err1 == nil && err2 == nil && err3 == nil
}

// switchDay: POST /calendar
func (s *Server) switchDay(w http.ResponseWriter, r *http.Request, o owned) {
	if !s.parseForm(w, r) {
		return
	}
	v, ok := s.changedDay(w, r, o)
	if !ok {
		return
	}
	in, ok := readSwitch(r.PostForm.Get("set"))
	if !ok {
		s.notFound(w, r)
		return
	}
	in.Day = schedule.DateOf(v.day)
	if key := itemKey(in.ServiceID, in.ResourceID); in.Minute != schedule.WholeDay && !slices.Contains(v.open, key) {
		v.open = append(v.open, key)
	}
	s.dayChanged(w, r, o, v, s.Business.SwitchDay(r.Context(), o.ID, in, o.actor()), "")
}

// changedDay reads the day of a change. Never guess it: a wrong one would
// close another day.
func (s *Server) changedDay(w http.ResponseWriter, r *http.Request, o owned) (monthView, bool) {
	v := s.readMonthView(r, o)
	if v.day.Format(dateFormat) != r.PostForm.Get("date") {
		s.notFound(w, r)
		return v, false
	}
	return v, true
}

// dayHours: POST /calendar/hours
func (s *Server) dayHours(w http.ResponseWriter, r *http.Request, o owned) {
	if !s.parseForm(w, r) {
		return
	}
	v, ok := s.changedDay(w, r, o)
	if !ok {
		return
	}
	in := businesses.DayHoursInput{
		ServiceID: parseID(r.PostForm.Get("service")), AllServices: r.PostForm.Get("all") == "1",
		Day: schedule.DateOf(v.day), Weekly: r.PostForm.Get("weekly") == "1", Start: -1, End: -1,
	}
	if m, ok := parseClock(r.PostForm.Get("from")); ok {
		in.Start = m
	}
	if m, ok := parseClock(r.PostForm.Get("to")); ok {
		in.End = m
		if m == 0 {
			in.End = 1440 // closes at midnight
		}
	}
	s.dayChanged(w, r, o, v, s.Business.SetDayHours(r.Context(), o.ID, in, o.actor()), o.lang.T("Saved."))
}

// Ways to copy a day.
const (
	copyWeekday = "weekday" // this weekday, the rest of the month
	copyMonth   = "month"   // every day, the rest of the month
	copyLong    = "long"    // this weekday, for 3 months
)

func copyUntil(day time.Time, how string) (last time.Time, weekday bool) {
	if how == copyLong {
		return day.AddDate(0, 0, 13*7), true
	}
	return time.Date(day.Year(), day.Month()+1, 0, 0, 0, 0, 0, day.Location()), how == copyWeekday
}

// copyDay: POST /calendar/copy
func (s *Server) copyDay(w http.ResponseWriter, r *http.Request, o owned) {
	if !s.parseForm(w, r) {
		return
	}
	v, ok := s.changedDay(w, r, o)
	if !ok {
		return
	}
	how := r.PostForm.Get("to")
	if how != copyWeekday && how != copyMonth && how != copyLong {
		s.notFound(w, r)
		return
	}
	last, weekday := copyUntil(v.day, how)
	n, err := s.Business.CopyDay(r.Context(), o.ID, schedule.DateOf(v.day), schedule.DateOf(last), weekday, o.actor())
	s.dayChanged(w, r, o, v, err, count(o.lang, n, "Done. 1 more day is the same now.", "Done. %d more days are the same now."))
}

// ---------- Working out the month ----------

func itemKey(service, place int64) string { return fmt.Sprintf("%d-%d", service, place) }

// offered is how open one service with one person or place is on one day.
type offered struct {
	total  int  // times by the hours, switched off or not, that are still to come
	on     int  // of those, switched on and not in time off
	off    bool // nothing on, because of a switch
	away   bool // nothing on, because of time off
	free   int  // times nobody has taken; only for days that can be booked now
	booked int
}

func (f offered) tone(bookable bool) string {
	switch {
	case f.total == 0:
		return owner.ToneClosed
	case f.on == 0:
		return owner.ToneOff
	case bookable && f.free == 0:
		return owner.ToneFull
	case f.on < f.total:
		return owner.ToneSome
	}
	return owner.ToneOpen
}

// monthData is everything the calendar is worked out from.
type monthData struct {
	o      owned
	plan   *schedule.Plan
	now    time.Time
	counts map[string]store.CountDayTimesRow // by date and item
	away   []store.ListTimeOffInRow
}

func (m *monthData) isAway(place int64, start time.Time) bool {
	return slices.ContainsFunc(m.away, func(t store.ListTimeOffInRow) bool {
		return t.ResourceID == place && !start.Before(t.StartTime) && start.Before(t.EndTime)
	})
}

// bookable: customers can book this day now.
func (m *monthData) bookable(svc store.Service, day time.Time) bool {
	return !day.After(m.lastDay(svc))
}

func (m *monthData) lastDay(svc store.Service) time.Time {
	return midnight(m.now.In(m.o.loc)).AddDate(0, 0, int(svc.MaxAdvanceDays))
}

func (m *monthData) item(svc store.Service, place int64, day time.Time) offered {
	date := schedule.DateOf(day)
	row := m.counts[date.String()+"/"+itemKey(svc.ID, place)]
	f := offered{free: int(row.Free), booked: int(row.Booked)}
	away := 0
	for _, t := range m.plan.Times(svc, place, date) {
		if !t.Start.After(m.now) {
			continue
		}
		f.total++
		switch {
		case m.plan.Off(svc.ID, place, date, t.Minute):
		case m.isAway(place, t.Start):
			away++
		default:
			f.on++
		}
	}
	// One-time sessions, on top of the hours.
	if n := int(row.OneOff); n > 0 {
		f.total += n
		if !m.plan.Off(svc.ID, place, date, schedule.WholeDay) {
			f.on += n
		}
	}
	f.away = f.on == 0 && away > 0
	f.off = f.on == 0 && f.total > 0 && !f.away
	return f
}

func (s *Server) month(ctx context.Context, o owned, v monthView) (owner.Month, error) {
	first := time.Date(v.day.Year(), v.day.Month(), 1, 0, 0, 0, 0, o.loc)
	end := first.AddDate(0, 1, 0)
	d := &monthData{o: o, now: s.Clock.Now(), counts: map[string]store.CountDayTimesRow{}}
	var err error
	if d.plan, err = s.Business.Plan(ctx, o.ID, schedule.DateOf(first), schedule.DateOf(end.AddDate(0, 0, -1))); err != nil {
		return owner.Month{}, err
	}
	rows, err := s.Queries.CountDayTimes(ctx, store.CountDayTimesParams{ProviderID: o.ID, Timezone: o.Timezone, Now: d.now, FromTime: first, ToTime: end})
	if err != nil {
		return owner.Month{}, err
	}
	for _, r := range rows {
		d.counts[r.Day.Format(dateFormat)+"/"+itemKey(r.ServiceID, r.ResourceID)] = r
	}
	if d.away, err = s.Queries.ListTimeOffIn(ctx, store.ListTimeOffInParams{ProviderID: o.ID, FromTime: first, ToTime: end}); err != nil {
		return owner.Month{}, err
	}

	today := s.today(o)
	m := owner.Month{Nav: o.nav("calendar"), Title: o.lang.Month(first)}
	m.Nav.Date = v.day.Format(dateFormat)
	if len(d.plan.People) > 1 {
		m.Unit = m.Nav.Words.People
	}
	month := func(d time.Time) string { // today, when it is in that month
		if d.Year() == today.Year() && d.Month() == today.Month() {
			d = today
		}
		return v.url(d)
	}
	m.Prev = month(first.AddDate(0, -1, 0))
	if first.Before(today.AddDate(0, 11, 0)) {
		m.Next = month(end)
	}
	days := week(o.Timezone)
	for _, wd := range days {
		m.Weekdays = append(m.Weekdays, o.lang.ShortWeekday(wd))
	}
	for range slices.Index(days, first.Weekday()) {
		m.Days = append(m.Days, owner.MonthDay{Blank: true})
	}
	for day := first; day.Before(end); day = day.AddDate(0, 0, 1) {
		sq := d.square(day)
		sq.ID, sq.URL, sq.Number = "day-"+day.Format(dateFormat), v.url(day), o.lang.Int(day.Day())
		sq.Selected, sq.Today, sq.Past = day.Equal(v.day), day.Equal(today), day.Before(today)
		m.Later = m.Later || sq.Later
		m.Days = append(m.Days, sq)
	}
	m.Day, err = s.dayPlan(ctx, d, v)
	return m, err
}

// square sums up one day of the month.
func (m *monthData) square(day time.Time) owner.MonthDay {
	l := m.o.lang
	sq := owner.MonthDay{Tone: owner.ToneClosed}
	allTones, several := map[string]int{}, len(m.plan.People) > 1
	places, openPlaces := map[int64]bool{}, map[int64]bool{}
	services, openServices, booked, free := 0, 0, 0, 0
	soon := false // some of it can be booked now
	label := []string{l.Date(day)}
	for _, svc := range m.plan.Services {
		total, on, full, svcFree, times := 0, 0, 0, 0, 0
		tones := map[string]int{}
		bookable := m.bookable(svc, day)
		for _, r := range m.plan.Who(svc.ID) {
			f := m.item(svc, r.ID, day)
			booked += f.booked
			tone := f.tone(bookable)
			if tone == owner.ToneClosed {
				continue
			}
			tones[tone]++
			total++
			places[r.ID] = true
			svcFree += f.free
			if bookable {
				times += f.free
			} else {
				times += f.on // some of them may be made already
			}
			if f.on > 0 {
				on++
				openPlaces[r.ID] = true
			}
			if tone == owner.ToneFull {
				full++
			}
		}
		if total == 0 {
			continue
		}
		for tone, n := range tones {
			allTones[tone] += n
		}
		services++
		free += svcFree
		soon = soon || bookable
		line := owner.MonthLine{Name: svc.Name, Tone: owner.ToneOpen}
		switch {
		case on == 0:
			line.Text, line.Tone = l.T("Off"), owner.ToneOff
		case full == on:
			line.Text, line.Tone = l.T("Full"), owner.ToneFull
		case several:
			line.Text = fraction(l, on, total)
			if on < total {
				line.Tone = owner.ToneSome
			}
		default:
			line.Text = l.Int(times)
			if tones[owner.ToneSome] > 0 {
				line.Tone = owner.ToneSome
			}
		}
		if on > 0 {
			openServices++
		}
		sq.Lines = append(sq.Lines, line)
		label = append(label, svc.Name+": "+line.Text)
	}
	sq.Later = services > 0 && !soon
	open, all := len(openPlaces), len(places)
	if !several {
		open, all = openServices, services
	}
	switch {
	case services == 0:
		label = append(label, l.T("Closed"))
	case open == 0:
		sq.Tone, sq.Short = owner.ToneOff, l.T("Off")
	case soon && free == 0:
		sq.Tone, sq.Short = owner.ToneFull, l.T("Full")
	default:
		sq.Tone, sq.Short = owner.ToneOpen, fraction(l, open, all)
		if allTones[owner.ToneOff]+allTones[owner.ToneSome] > 0 {
			sq.Tone = owner.ToneSome
		}
		if !several && open == all {
			sq.Short = l.T("Open")
		}
	}
	const most = 3
	if extra := len(sq.Lines) - most; extra > 0 {
		sq.Lines, sq.More = sq.Lines[:most], l.F("+%d more", extra)
	}
	if booked > 0 {
		sq.Booked = l.F("%d booked", booked)
		label = append(label, sq.Booked)
	}
	sq.Label = strings.Join(label, ". ")
	return sq
}

// fraction is "3" for all, or "2/3".
func fraction(l i18n.Lang, n, of int) string {
	if n == of {
		return l.Int(n)
	}
	return l.Int(n) + "/" + l.Int(of)
}

// dayPlan is one day with every switch.
func (s *Server) dayPlan(ctx context.Context, m *monthData, v monthView) (owner.DayPlan, error) {
	o, l, date := m.o, m.o.lang, schedule.DateOf(v.day)
	words := o.nav("").Words
	p := owner.DayPlan{Date: date.String(), Title: l.DayMonth(v.day), BookingsURL: dayURL(v.day), ByPlace: v.byPlace}
	slots, err := s.Queries.ListDayTimes(ctx, store.ListDayTimesParams{ProviderID: o.ID, FromTime: v.day, ToTime: v.day.AddDate(0, 0, 1)})
	if err != nil {
		return p, err
	}
	past := v.day.Before(s.today(o))
	items := map[string]owner.DayItem{}
	booked, anyOn, anyOff, last := 0, false, false, time.Time{}
	for _, svc := range m.plan.Services {
		if d := m.lastDay(svc); d.After(last) {
			last = d
		}
		for _, r := range m.plan.Who(svc.ID) {
			f := m.item(svc, r.ID, v.day)
			it := m.dayItem(svc, r, v, f, slots, past)
			booked += f.booked
			if it.Switch.Set != "" {
				anyOn, anyOff = anyOn || it.Switch.On, anyOff || !it.Switch.On
			}
			items[it.Key] = it
		}
	}
	if !past && (anyOn || anyOff) {
		p.All = owner.DaySwitch{Set: switchValue(!anyOn, 0, 0, schedule.WholeDay), On: anyOn, What: l.T("Everything on this day")}
	}
	if booked > 0 {
		p.Bookings = count(l, booked, "1 booking", "%d bookings")
	}
	switch {
	case past:
		p.Note = l.T("This day is over.")
	case v.day.After(last) && len(m.plan.Services) > 0:
		opens := v.day.AddDate(0, 0, -int(last.Sub(s.today(o)).Hours()/24+0.5))
		p.Note = l.F("Customers can book this day from %s. You can already plan it.", l.DayMonth(opens))
	}

	group := func(id, title string, sw owner.DaySwitch, keys []string) owner.DayGroup {
		g := owner.DayGroup{ID: id, Title: title, Switch: sw}
		on, can := 0, 0
		for _, k := range keys {
			it := items[k]
			g.Rows = append(g.Rows, it)
			if it.Switch.Set != "" {
				can++
				if it.Switch.On {
					on++
				}
			}
		}
		if g.Switch.On = on > 0; can == 0 {
			g.Switch.Set = ""
		}
		g.Switch.What = title
		return g
	}
	several := len(m.plan.People) > 1
	p.ByPlace = v.byPlace && several && len(m.plan.Services) > 1
	if p.ByPlace {
		for _, r := range m.plan.People {
			var keys []string
			on, all := 0, 0
			for _, svc := range m.plan.Services {
				if !m.plan.Does(svc.ID, r.ID) {
					continue
				}
				k := itemKey(svc.ID, r.ID)
				it := items[k]
				it.Title = svc.Name
				items[k] = it
				keys = append(keys, k)
				if it.Switch.Set != "" {
					all++
					if it.Switch.On {
						on++
					}
				}
			}
			if len(keys) == 0 {
				continue
			}
			g := group("place-"+strconv.FormatInt(r.ID, 10), r.Name, owner.DaySwitch{Set: switchValue(on == 0, 0, r.ID, schedule.WholeDay)}, keys)
			if all > 0 {
				g.Text = l.F("%d of %d open", on, all)
			}
			p.Groups = append(p.Groups, g)
		}
	} else {
		one := 0
		for _, svc := range m.plan.Services {
			if svc.Preset == "appointment" {
				one++
			}
		}
		for _, svc := range m.plan.Services {
			var keys []string
			on, all := 0, 0
			for _, r := range m.plan.Who(svc.ID) {
				k := itemKey(svc.ID, r.ID)
				keys = append(keys, k)
				if items[k].Switch.Set != "" {
					all++
					if items[k].Switch.On {
						on++
					}
				}
			}
			if len(keys) == 0 {
				continue
			}
			g := group("service-"+strconv.FormatInt(svc.ID, 10), svc.Name, owner.DaySwitch{Set: switchValue(on == 0, svc.ID, 0, schedule.WholeDay)}, keys)
			hours := m.hoursOn(svc, v.day)
			switch {
			case hours == "":
				g.Text = l.F("Closed on %s", v.day.Weekday())
			case len(keys) > 1 && all > 0:
				g.Text = hours + " · " + l.F("%d of %d open", on, all)
			default:
				g.Text = hours
			}
			g.Single = len(keys) == 1
			if !past {
				if svc.Preset == "appointment" {
					g.Hours = m.hoursForm(svc, v.day, one > 1)
				} else {
					g.SessionsURL = fmt.Sprintf("/services/%d/hours#one-time", svc.ID)
				}
			}
			p.Groups = append(p.Groups, g)
		}
	}

	if several {
		people, one := strings.ToLower(words.People), strings.ToLower(words.One)
		p.Shared = l.F("%d %s in all. Each takes one booking at a time, whatever the %s.", len(m.plan.People), people, one)
		if businesses.FindType(o.BusinessType).OwnPlaces && !m.sharing() && len(m.plan.Services) > 1 {
			p.Shared = l.F("%d %s in all: every %s has its own. Are some of them the same place?", len(m.plan.People), people, one)
			p.JoinURL = "/people/join"
		}
	}
	if several && len(m.plan.Services) > 1 {
		other := v
		other.byPlace = !p.ByPlace
		here := v
		here.byPlace = p.ByPlace
		byService, byPlace := here, other
		if p.ByPlace {
			byService, byPlace = other, here
		}
		p.Tabs = []owner.Tab{
			{Name: words.Many, URL: byService.url(v.day), On: !p.ByPlace},
			{Name: words.People, URL: byPlace.url(v.day), On: p.ByPlace},
		}
	}
	if !past && len(p.Groups) > 0 {
		weekday := v.day.Weekday()
		if d, _ := copyUntil(v.day, copyMonth); d.After(v.day) {
			if !v.day.AddDate(0, 0, 7).After(d) {
				p.Copy = append(p.Copy, owner.Option{Value: copyWeekday, Text: l.F("Every %s this month", weekday)})
			}
			p.Copy = append(p.Copy, owner.Option{Value: copyMonth, Text: l.T("Every day, the rest of this month")})
		}
		p.Copy = append(p.Copy, owner.Option{Value: copyLong, Text: l.F("Every %s for 3 months", weekday)})
	}
	return p, nil
}

// sharing reports whether any person or place does more than one service.
func (m *monthData) sharing() bool {
	return slices.ContainsFunc(m.plan.People, func(r store.Resource) bool {
		n := 0
		for _, svc := range m.plan.Services {
			if m.plan.Does(svc.ID, r.ID) {
				n++
			}
		}
		return n > 1
	})
}

// window is the first opening and the last closing of a service on a day.
func (m *monthData) window(svc store.Service, day time.Time) (from, to int, ok bool) {
	from, to = 1440, 0
	for _, r := range m.plan.Who(svc.ID) {
		for _, t := range m.plan.Times(svc, r.ID, schedule.DateOf(day)) {
			from, to = min(from, t.Minute), max(to, t.Minute+int(svc.DurationMinutes))
		}
	}
	return from, to, to > 0
}

// hoursOn is "8:00 AM to 11:00 PM", or empty when closed.
func (m *monthData) hoursOn(svc store.Service, day time.Time) string {
	from, to, ok := m.window(svc, day)
	if !ok {
		return ""
	}
	at := func(minute int) string {
		return m.o.lang.Clock(time.Date(day.Year(), day.Month(), day.Day(), 0, minute%1440, 0, 0, m.o.loc))
	}
	return m.o.lang.F("%s to %s", at(from), at(to))
}

func (m *monthData) hoursForm(svc store.Service, day time.Time, many bool) *owner.DayHoursOnce {
	f := &owner.DayHoursOnce{ID: strconv.FormatInt(svc.ID, 10), Many: many}
	from, to, ok := m.window(svc, day)
	if w, special := m.plan.Special(svc.ID, schedule.DateOf(day)); special {
		from, to, ok, f.Special = w.Start, w.End, true, true
	}
	if ok {
		f.From, f.To = clockValue(from), clockValue(to%1440)
	}
	return f
}

// dayItem is one service with one person or place, with every start time.
func (m *monthData) dayItem(svc store.Service, r store.Resource, v monthView, f offered, slots []store.ListDayTimesRow, past bool) owner.DayItem {
	l, date := m.o.lang, schedule.DateOf(v.day)
	bookable := m.bookable(svc, v.day)
	it := owner.DayItem{Key: itemKey(svc.ID, r.ID), Title: r.Name, Tone: f.tone(bookable)}
	it.Open = slices.Contains(v.open, it.Key)

	type start struct {
		at    time.Time
		slot  *store.ListDayTimesRow
		rules bool
	}
	starts := map[int64]*start{}
	for _, t := range m.plan.Times(svc, r.ID, date) {
		starts[t.Start.Unix()] = &start{at: t.Start, rules: true}
	}
	for i := range slots {
		x := &slots[i]
		if x.ServiceID != svc.ID || x.ResourceID != r.ID {
			continue
		}
		at, ok := starts[x.StartTime.Unix()]
		if !ok {
			if x.BookedCount == 0 && (x.Origin != "manual" || x.Status == "cancelled") {
				continue // left over from other hours
			}
			at = &start{at: x.StartTime}
			starts[x.StartTime.Unix()] = at
		}
		at.slot = x
	}
	bookedTimes := 0
	for _, x := range starts {
		local := x.at.In(m.o.loc)
		minute := local.Hour()*60 + local.Minute()
		t := owner.DayTime{ID: fmt.Sprintf("time-%s-%d", it.Key, minute), Text: l.Clock(local)}
		t.What = strings.Join([]string{svc.Name, r.Name, t.Text}, ", ")
		off := m.plan.Off(svc.ID, r.ID, date, minute)
		taken := 0
		if x.slot != nil {
			taken = int(x.slot.BookedCount)
			off = off || (x.slot.Status == "closed" && (taken > 0 || x.slot.Origin == "manual"))
		}
		if taken > 0 {
			bookedTimes++
		}
		switch {
		case x.slot != nil && x.slot.Status == "cancelled":
			t.Kind, t.State = "cancelled", l.T("Cancelled")
		case taken > 0 && int(x.slot.Capacity) == 1:
			t.Kind, t.State = "booked", l.T("Booked")
		case past || !x.at.After(m.now):
			t.Kind, t.State = "past", l.T("Over")
			if taken > 0 {
				t.State = l.F("%d booked", taken)
			}
		case taken > 0 && taken >= int(x.slot.Capacity):
			t.Kind, t.State = "booked", l.T("Full")
		case m.isAway(r.ID, x.at):
			t.Kind, t.State = "away", l.T("Time off")
		case x.slot != nil && x.slot.TakenBy != "" && !off:
			t.Kind, t.State = "taken", x.slot.TakenBy
		case off:
			t.Kind, t.State, t.Set = "off", l.T("Off"), switchValue(true, svc.ID, r.ID, minute)
		default:
			t.Kind, t.State, t.Set = "free", l.T("Open"), switchValue(false, svc.ID, r.ID, minute)
			if taken > 0 {
				t.State = l.F("%d booked", taken)
			}
		}
		it.Times = append(it.Times, t)
	}
	at := func(t owner.DayTime) int { n, _ := strconv.Atoi(t.ID[strings.LastIndex(t.ID, "-")+1:]); return n }
	slices.SortFunc(it.Times, func(a, b owner.DayTime) int { return cmp.Compare(at(a), at(b)) })

	free := 0
	for _, t := range it.Times {
		if t.Kind == "free" {
			free++
		}
	}
	var text []string
	switch {
	case past:
	case f.total == 0 && len(it.Times) > 0:
		text = append(text, l.T("Over for today"))
	case f.total == 0:
		text = append(text, l.T("Closed"))
	case f.away:
		text = append(text, l.T("Time off"))
	case f.off:
		text = append(text, l.T("Off"))
	case !bookable || svc.Preset == "ticket" && free > 0:
		text = append(text, count(l, free, "1 time open", "%d times open"))
	case free == 0:
		text = append(text, l.T("Full"))
	default:
		text = append(text, l.F("%d free", free))
	}
	if bookedTimes > 0 {
		text = append(text, l.F("%d booked", bookedTimes))
	}
	it.Text = strings.Join(text, " · ")
	if !past && f.total > 0 && !f.away {
		it.Switch = owner.DaySwitch{On: !f.off, Set: switchValue(f.off, svc.ID, r.ID, schedule.WholeDay), What: svc.Name + ", " + r.Name}
	}
	return it
}
