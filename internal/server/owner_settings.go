package server

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"bookingapp/internal/booking"
	businesses "bookingapp/internal/business"
	"bookingapp/internal/i18n"
	"bookingapp/internal/platform/money"
	"bookingapp/internal/platform/phone"
	"bookingapp/internal/store"
	"bookingapp/web/components/owner"
	"bookingapp/web/components/public"
)

// Settings of the owner's business: services, hours, people, time off and
// sharing. The rules are in internal/business and internal/booking.

func (o owned) nav(current string) owner.Nav {
	return owner.Nav{Business: o.Name, Logo: o.view.Logo, Path: o.view.URL, Words: owner.WordsFor(o.lang, o.BusinessType), Current: current, Pays: o.pays}
}

// navOn is the menu on one day's page: "Add booking" starts on that day.
func (o owned) navOn(d owner.Day) owner.Nav {
	n := o.nav("today")
	n.Date = d.Date
	return n
}

// ownerError answers what isn't a form problem.
func (s *Server) ownerError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, businesses.ErrNotFound) || errors.Is(err, booking.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	s.fail(w, r, err)
}

func pathID(r *http.Request, name string) int64 {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id < 1 {
		return 0
	}
	return id
}

// number reads a whole number field; what isn't one fails validation.
func number(r *http.Request, name string) int {
	n, err := strconv.Atoi(strings.TrimSpace(r.PostForm.Get(name)))
	if err != nil {
		return -1
	}
	return n
}

// people returns who and what can be booked, without archived ones.
func (s *Server) people(r *http.Request, o owned) ([]store.Resource, error) {
	all, err := s.Queries.ListResources(r.Context(), o.ID)
	return slices.DeleteFunc(all, func(p store.Resource) bool { return p.ArchivedAt != nil }), err
}

// ---------- Dashboard ----------

// dashboard: GET /dashboard?date=2026-01-02, today by default.
func (s *Server) dashboard(w http.ResponseWriter, r *http.Request, o owned) {
	n, err := s.serviceCount(r.Context(), o)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if n == 0 { // left the setup halfway
		redirect(w, r, "/services/new")
		return
	}
	s.showHome(w, r, o, http.StatusOK, s.dayFrom(o, r.URL.Query().Get("date")), "", "")
}

// showHome shows a day. code and codeError are a check-in that failed.
func (s *Server) showHome(w http.ResponseWriter, r *http.Request, o owned, status int, date time.Time, code, codeError string) {
	ctx := r.Context()
	day, err := s.loadDay(ctx, o, date)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !day.IsToday {
		s.render(w, r, status, owner.HomePage(owner.Home{Nav: o.navOn(day), Day: day}))
		return
	}
	next, err := s.nextStep(r, o)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	pay, err := s.payNext(r, o)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if pay != nil && next != nil && next.URL == pay.URL {
		pay = nil // the same card
	}
	outside, err := s.Business.Conflicts(ctx, o.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	bookings, err := s.Bookings.BookingsInSlots(ctx, o.ID, outside)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, status, owner.HomePage(owner.Home{Nav: o.navOn(day), Next: next, Pay: pay, Conflicts: s.bookingLines(o, bookings), Day: day, Code: code, CodeError: codeError}))
}

func (s *Server) publicLink(o owned) (link, text string) {
	link = s.Config.BaseURL.JoinPath(o.Slug).String()
	_, text, _ = strings.Cut(link, "://")
	return link, text
}

func (s *Server) bookingLines(o owned, list []booking.Booking) []owner.BookingLine {
	out := make([]owner.BookingLine, 0, len(list))
	for _, b := range list { // confirmed ones, so the phone number is there
		when := o.lang.DateTime(b.Start.In(o.loc))
		out = append(out, owner.BookingLine{
			When: when, Service: b.ServiceName, With: b.ResourceName, Name: b.CustomerName,
			Phone: phone.Display(b.CustomerPhone), Tel: "tel:" + b.CustomerPhone,
			WhatsApp: public.WhatsApp(b.CustomerPhone, o.lang.F("Hi %s, this is %s about your booking: %s, %s.", b.CustomerName, o.Name, b.ServiceName, when)),
		})
	}
	return out
}

func (s *Server) sharePage(w http.ResponseWriter, r *http.Request, o owned) {
	next, err := s.nextStep(r, o)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	link, text := s.publicLink(o)
	code, err := shareQR(o, link)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	all, err := s.Queries.ListAccountProviders(r.Context(), o.login.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	mail, sent := "", false
	switch r.URL.Query().Get("mail") {
	case "sent":
		mail, sent = o.lang.T("We sent you a new link."), true
	case "soon":
		mail = o.lang.T(emailSoon)
	case "later":
		mail = o.lang.T(noEmailNow)
	}
	s.render(w, r, http.StatusOK, owner.SharePage(owner.Share{
		Nav: o.nav("share"), Next: next, Mail: mail, MailSent: sent, New: r.URL.Query().Has("new"), Name: o.Name, Logo: o.view.Logo, Link: link, LinkText: text, Path: o.view.URL,
		QR: code, Several: len(all) > 1, Together: o.ShownTogether, Saved: r.URL.Query().Has("saved"),
		WhatsApp: public.WhatsApp("", o.lang.F("Book %s online: %s", o.Name, link)),
	}))
}

// businessForm shows what was typed; businessDetails starts with what is saved.
func (o owned) businessForm(s *Server, d businesses.Details, upcoming string) owner.BusinessForm {
	_, text := s.publicLink(o)
	return owner.BusinessForm{
		Nav: o.nav("business"), Details: d, Types: typeOptions(o.lang, d.Type), Upcoming: upcoming,
		Kind:     o.BusinessType,
		LinkText: text, Place: o.view.Zone, Currency: o.Currency,
		SavedPin: businesses.Pin(o.MapLat, o.MapLng), MapStart: businesses.MapStart(o.Timezone),
	}
}

func (o owned) savedForm(s *Server) owner.BusinessForm {
	d := businesses.Details{
		Name: o.Name, Phone: o.view.Phone, Type: o.BusinessType,
		About: o.About, Email: o.Email, Address: o.Address, Directions: o.Directions, MapLink: o.MapLink, MapPin: businesses.Pin(o.MapLat, o.MapLng),
		VisitNote: o.VisitNote, Website: o.Website, Facebook: o.Facebook, Instagram: o.Instagram,
	}
	if o.Whatsapp != "" {
		d.WhatsApp = phone.Display(o.Whatsapp)
	}
	return o.businessForm(s, d, strconv.Itoa(int(o.MaxUpcoming)))
}

func (s *Server) businessDetails(w http.ResponseWriter, r *http.Request, o owned) {
	f := o.savedForm(s)
	allowMap(w)
	f.Saved, f.Open = r.URL.Query().Has("saved"), r.URL.Query().Get("tab")
	s.render(w, r, http.StatusOK, owner.BusinessPage(f))
}

func (s *Server) saveBusiness(w http.ResponseWriter, r *http.Request, o owned) {
	if !s.parseForm(w, r) {
		return
	}
	form := r.PostForm
	d := businesses.Details{
		Name: form.Get("name"), Phone: form.Get("phone"), Type: cmp.Or(form.Get("type"), o.BusinessType),
		About: form.Get("about"), WhatsApp: form.Get("whatsapp"), Email: form.Get("email"),
		Address: form.Get("address"), Directions: form.Get("directions"), MapLink: form.Get("map_link"), MapPin: form.Get("map_pin"), VisitNote: form.Get("visit_note"),
		Website: form.Get("website"), Facebook: form.Get("facebook"), Instagram: form.Get("instagram"),
	}
	if form.Has("upcoming") { // not on the form: stays as it is
		d.Upcoming = cmp.Or(number(r, "upcoming"), -1)
	}
	err := s.Business.Update(r.Context(), o.ID, d)
	var invalid businesses.Invalid
	switch {
	case errors.As(err, &invalid):
		f := o.businessForm(s, d, form.Get("upcoming"))
		allowMap(w)
		f.Errors, f.Open = invalid.In(o.lang), form.Get("tab")
		s.render(w, r, http.StatusUnprocessableEntity, owner.BusinessPage(f))
	case err != nil:
		s.ownerError(w, r, err)
	default:
		back := "/business?saved"
		if tab := form.Get("tab"); tab != "" { // stay on the same tab
			back += "&tab=" + url.QueryEscape(tab)
		}
		redirect(w, r, back)
	}
}

func typeOptions(l i18n.Lang, current string) []owner.Option {
	out := make([]owner.Option, 0, len(businesses.Types))
	for _, t := range businesses.Types {
		out = append(out, owner.Option{Value: t.ID, Text: owner.WordsFor(l, t.ID).Title, On: t.ID == current})
	}
	return out
}

// ---------- Services ----------

func (s *Server) servicesPage(w http.ResponseWriter, r *http.Request, o owned) {
	services, err := s.Queries.ListServices(r.Context(), o.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	withTimes, err := s.Queries.ListServicesWithTimes(r.Context(), store.ListServicesWithTimesParams{ProviderID: o.ID, Now: s.Clock.Now()})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	rows := make([]owner.ServiceRow, 0, len(services))
	for _, svc := range services {
		row := owner.ServiceRow{
			Name: svc.Name, URL: fmt.Sprintf("/services/%d", svc.ID), Hidden: svc.ArchivedAt != nil,
			Details: public.Duration(o.lang, int(svc.DurationMinutes)) + " · " + public.Money(o.lang, svc.PriceMinor, o.Currency),
		}
		if !row.Hidden && !slices.Contains(withTimes, svc.ID) {
			row.Warning = o.lang.T("No times to book yet")
		}
		rows = append(rows, row)
	}
	s.render(w, r, http.StatusOK, owner.ServicesPage(o.nav("services"), rows, r.URL.Query().Has("added")))
}

// serviceForm fills the form from input. id 0 is a new service.
func (s *Server) serviceForm(r *http.Request, o owned, id int64, in businesses.ServiceInput) (owner.ServiceForm, error) {
	people, err := s.people(r, o)
	if err != nil {
		return owner.ServiceForm{}, err
	}
	f := owner.ServiceForm{
		Nav: o.nav("services"), New: id == 0, Action: "/services/new", Back: "/services", Group: in.Group,
		Name: in.Name, Description: in.Description, Price: in.Price, Currency: o.Currency,
		Words:   o.nav("").Words.For(in.Group),
		Minutes: options(in.Minutes, func(n int) string { return public.Duration(o.lang, n) }, 10, 15, 20, 30, 45, 60, 90, 120, 180, 240),
		Spots:   typed(in.Spots), Max: typed(in.MaxPerBooking), Buffer: typed(in.BufferMinutes),
		Notice:  options(in.NoticeMinutes, func(n int) string { return before(o.lang, n, "No limit") }, 0, 30, 60, 120, 240, 720, 1440, 2880),
		Advance: options(in.AdvanceDays, func(n int) string { return public.Notice(o.lang, n*1440) }, 7, 14, 30, 60, 90, 180, 365),
		Cutoff:  options(in.CutoffMinutes, func(n int) string { return before(o.lang, n, "It starts") }, 0, 60, 120, 360, 720, 1440, 2880),
	}
	for _, p := range people {
		f.People = append(f.People, owner.PersonOption{ID: fmt.Sprint(p.ID), Name: p.Name, On: slices.Contains(in.People, p.ID)})
	}
	if !in.Group {
		if f.Ask, err = s.askPlaces(r, o, id, people); err != nil {
			return f, err
		}
	}
	f.Count = typed(in.NewPlaces)
	if id == 0 {
		n, err := s.serviceCount(r.Context(), o)
		f.Setup = n == 0
		return f, err
	}
	f.Action = fmt.Sprintf("/services/%d", id)
	f.HoursURL, f.HoursLabel = f.Action+"/hours", o.lang.T("Open hours")
	if in.Group {
		f.HoursLabel = o.lang.T("Session times")
	}
	counts, err := s.Queries.CountUpcomingBookings(r.Context(), store.CountUpcomingBookingsParams{ProviderID: o.ID, Now: s.Clock.Now()})
	for _, c := range counts {
		if c.ServiceID == id {
			f.Upcoming += int(c.Bookings)
		}
	}
	return f, err
}

// askPlaces decides how the form asks for people and places.
func (s *Server) askPlaces(r *http.Request, o owned, id int64, people []store.Resource) (string, error) {
	own := businesses.FindType(o.BusinessType).OwnPlaces
	if id != 0 {
		if own {
			return owner.AskMore, nil
		}
		return "", nil
	}
	links, err := s.Queries.ListServiceLinks(r.Context(), o.ID)
	switch {
	case err != nil:
		return "", err
	case len(links) == 0 && len(people) == 1 && people[0].Name == o.Name:
		return owner.AskFirst, nil
	case own:
		return owner.AskWhere, nil
	}
	return "", nil
}

func typed(n int) string {
	if n < 0 {
		return ""
	}
	return strconv.Itoa(n)
}

// before is "2 hours before", or a word for none.
func before(l i18n.Lang, minutes int, none string) string {
	if minutes == 0 {
		return l.T(none)
	}
	return l.F("%s before", public.Notice(l, minutes))
}

// options always include the current value, also an unusual one.
func options(current int, text func(int) string, values ...int) []owner.Option {
	if current >= 0 && !slices.Contains(values, current) {
		values = append(values, current)
		slices.Sort(values)
	}
	out := make([]owner.Option, 0, len(values))
	for _, v := range values {
		out = append(out, owner.Option{Value: strconv.Itoa(v), Text: text(v), On: v == current})
	}
	return out
}

func (s *Server) newServicePage(w http.ResponseWriter, r *http.Request, o owned) {
	t, group := businesses.FindType(o.BusinessType), false
	switch r.URL.Query().Get("kind") {
	case "one":
	case "group":
		group = true
	default:
		if t.ID == "other" { // nothing to go by: ask
			n, err := s.serviceCount(r.Context(), o)
			if err != nil {
				s.fail(w, r, err)
				return
			}
			s.render(w, r, http.StatusOK, owner.KindPage(o.nav("services"), n == 0))
			return
		}
		group = t.Group
	}
	in := t.Defaults(group)
	people, err := s.people(r, o)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for i, p := range people {
		// A class usually has one teacher; ticking more doubles its sessions.
		if i == 0 || !in.Group {
			in.People = append(in.People, p.ID)
		}
	}
	in.NewPlaces = 1
	f, err := s.serviceForm(r, o, 0, in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// Usually the same grounds are used for another game. Starting there also
	// makes the mistake a small one: too few times, not two bookings at once.
	f.UseExisting = f.Ask == owner.AskWhere
	if t.ID == "other" {
		f.Back = "/services/new"
	} else if group {
		f.OtherKindURL = "/services/new?kind=one"
	} else {
		f.OtherKindURL = "/services/new?kind=group"
	}
	s.render(w, r, http.StatusOK, owner.ServicePage(f))
}

func (s *Server) editServicePage(w http.ResponseWriter, r *http.Request, o owned) {
	svc, err := s.ownService(r, o)
	if err != nil {
		s.ownerError(w, r, err)
		return
	}
	links, err := s.Queries.ListServiceLinks(r.Context(), o.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	in := businesses.ServiceInput{
		Name: svc.Name, Description: svc.Description, Price: money.Input(svc.PriceMinor, o.Currency), Minutes: int(svc.DurationMinutes),
		Group: svc.Preset == "ticket", Spots: int(svc.Capacity), MaxPerBooking: int(svc.MaxPerBooking),
		BufferMinutes: int(svc.BufferAfterMinutes), NoticeMinutes: int(svc.MinNoticeMinutes),
		AdvanceDays: int(svc.MaxAdvanceDays), CutoffMinutes: int(svc.CancelCutoffMinutes),
	}
	for _, l := range links {
		if l.ServiceID == svc.ID {
			in.People = append(in.People, l.ResourceID)
		}
	}
	f, err := s.serviceForm(r, o, svc.ID, in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	f.Hidden, f.Saved = svc.ArchivedAt != nil, r.URL.Query().Has("saved")
	s.render(w, r, http.StatusOK, owner.ServicePage(f))
}

// ownService loads the service in the URL, if it is this owner's.
func (s *Server) ownService(r *http.Request, o owned) (store.Service, error) {
	svc, err := s.Queries.GetService(r.Context(), store.GetServiceParams{ID: pathID(r, "service"), ProviderID: o.ID})
	if isNoRows(err) {
		return svc, businesses.ErrNotFound
	}
	return svc, err
}

func (s *Server) saveService(w http.ResponseWriter, r *http.Request, o owned) {
	if !s.parseForm(w, r) {
		return
	}
	var old store.Service
	if r.PathValue("service") != "" {
		var err error
		if old, err = s.ownService(r, o); err != nil {
			s.ownerError(w, r, err)
			return
		}
	}
	group := r.PostForm.Get("kind") == "group"
	in := businesses.ServiceInput{
		Name: r.PostForm.Get("name"), Description: r.PostForm.Get("description"), Price: r.PostForm.Get("price"),
		Minutes: number(r, "minutes"), Group: group, Spots: 1, MaxPerBooking: 1,
		BufferMinutes: number(r, "buffer"), NoticeMinutes: number(r, "notice"), AdvanceDays: number(r, "advance"), CutoffMinutes: number(r, "cutoff"),
	}
	switch {
	case (r.PostForm.Get("was") == "group") != group: // switched: start from that kind's usual values
		d := businesses.Defaults(group)
		in.Spots, in.MaxPerBooking = d.Spots, d.MaxPerBooking
	case group:
		in.Spots, in.MaxPerBooking = number(r, "spots"), number(r, "max")
	case old.ID != 0:
		in.Spots, in.MaxPerBooking = int(old.Capacity), int(old.MaxPerBooking)
	}
	for _, v := range r.PostForm["person"] {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil {
			in.People = append(in.People, id)
		}
	}
	useExisting := r.PostForm.Get("where") == "have"
	switch {
	case group || !r.PostForm.Has("count") || useExisting:
	case r.PostForm.Get("where") == "new":
		in.People = nil
		fallthrough
	default:
		in.NewPlaces = number(r, "count")
		if old.ID == 0 && in.NewPlaces == 0 {
			in.NewPlaces = -1 // at least one
		}
	}
	svc, err := s.Business.SaveService(r.Context(), o.ID, old.ID, in)
	var invalid businesses.Invalid
	switch {
	case errors.As(err, &invalid):
		f, err := s.serviceForm(r, o, old.ID, in)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		f.Errors, f.Hidden, f.UseExisting = invalid.In(o.lang), old.ArchivedAt != nil, useExisting
		if r.PostForm.Has("count") {
			f.Count = r.PostForm.Get("count") // as typed
		}
		s.render(w, r, http.StatusUnprocessableEntity, owner.ServicePage(f))
	case err != nil:
		s.ownerError(w, r, err)
	case old.ID == 0:
		redirect(w, r, fmt.Sprintf("/services/%d/hours?first=1", svc.ID))
	case (old.Preset == "ticket") != group:
		redirect(w, r, fmt.Sprintf("/services/%d/hours?saved", svc.ID)) // the times mean something else now
	default:
		redirect(w, r, fmt.Sprintf("/services/%d?saved", svc.ID))
	}
}

func (s *Server) archiveService(w http.ResponseWriter, r *http.Request, o owned) {
	if !s.parseForm(w, r) {
		return
	}
	id := pathID(r, "service")
	if err := s.Business.ArchiveService(r.Context(), o.ID, id, r.PostForm.Get("hide") == "1"); err != nil {
		s.ownerError(w, r, err)
		return
	}
	redirect(w, r, "/services")
}

// ---------- Hours ----------

// week is the weekdays in the order people read them there.
func week(zone string) []time.Weekday {
	first := time.Monday
	if zone == "Asia/Dhaka" {
		first = time.Saturday
	}
	out := make([]time.Weekday, 7)
	for i := range out {
		out[i] = (first + time.Weekday(i)) % 7
	}
	return out
}

// usualHours is what the form starts with for a type of business.
func usualHours(zone string, t businesses.Type) []businesses.Hours {
	var out []businesses.Hours
	for i, d := range week(zone) {
		if t.Daily || i < 5 || (zone == "Asia/Dhaka" && i == 5) {
			out = append(out, businesses.Hours{Day: d, Start: t.Opens * 60, End: t.Closes * 60})
		}
	}
	return out
}

func clockValue(minute int) string { return fmt.Sprintf("%02d:%02d", minute/60%24, minute%60) }

func parseClock(v string) (int, bool) {
	t, err := time.Parse("15:04", v)
	return t.Hour()*60 + t.Minute(), err == nil
}

func dayRows(l i18n.Lang, zone string, hours []businesses.Hours) []owner.DayHours {
	out := make([]owner.DayHours, 0, 7)
	for _, d := range week(zone) {
		row := owner.DayHours{Key: strconv.Itoa(int(d)), Name: l.Weekday(d), Short: l.ShortWeekday(d)}
		for _, h := range hours {
			if h.Day != d {
				continue
			}
			from, to := clockValue(h.Start), clockValue(h.End)
			if !row.Open {
				row.Open, row.From, row.To = true, from, to
			} else {
				row.From2, row.To2 = from, to
			}
		}
		if !row.Open {
			row.From, row.To = "09:00", "17:00" // ready for when the day is ticked
		}
		out = append(out, row)
	}
	return out
}

// readDays returns the ticked days, and the rows as they were typed.
func readDays(r *http.Request, l i18n.Lang, zone string) (hours []businesses.Hours, rows []owner.DayHours, problem string) {
	get := r.PostForm.Get
	for _, d := range week(zone) {
		k := strconv.Itoa(int(d))
		row := owner.DayHours{
			Key: k, Name: l.Weekday(d), Short: l.ShortWeekday(d), Open: get("open-"+k) != "",
			From: get("from-" + k), To: get("to-" + k), From2: get("from2-" + k), To2: get("to2-" + k),
		}
		if get("asks-break") != "" && get("break") == "" {
			row.From2, row.To2 = "", "" // the break was switched off
		}
		rows = append(rows, row)
		if !row.Open {
			continue
		}
		for i, pair := range [][2]string{{row.From, row.To}, {row.From2, row.To2}} {
			if i == 1 && pair == [2]string{} {
				continue
			}
			start, ok1 := parseClock(pair[0])
			end, ok2 := parseClock(pair[1])
			if !ok1 || !ok2 {
				problem = l.F("Enter both times for %s.", d)
				continue
			}
			if end == 0 { // closing at midnight
				end = 1440
			}
			hours = append(hours, businesses.Hours{Day: d, Start: start, End: end})
		}
	}
	return hours, rows, problem
}

func sessionRow(l i18n.Lang, zone string, day time.Weekday, at string) owner.SessionRow {
	row := owner.SessionRow{Time: at}
	for _, d := range week(zone) {
		row.Days = append(row.Days, owner.Option{Value: strconv.Itoa(int(d)), Text: l.Weekday(d), On: d == day})
	}
	return row
}

func readSessions(r *http.Request, l i18n.Lang, zone string) (hours []businesses.Hours, rows []owner.SessionRow, problem string) {
	days, times := r.PostForm["day"], r.PostForm["time"]
	for i := range min(len(days), len(times)) {
		if times[i] == "" {
			continue
		}
		day, err := strconv.Atoi(days[i])
		start, ok := parseClock(times[i])
		if err != nil || day < 0 || day > 6 || !ok {
			problem = l.T("Check the times.")
			continue
		}
		hours = append(hours, businesses.Hours{Day: time.Weekday(day), Start: start})
		rows = append(rows, sessionRow(l, zone, time.Weekday(day), times[i]))
	}
	return hours, rows, problem
}

// hoursForm fills the page with the saved hours of who (0: everyone's).
func (s *Server) hoursForm(r *http.Request, o owned, svc store.Service, who int64, first bool) (owner.HoursForm, error) {
	ctx, base := r.Context(), fmt.Sprintf("/services/%d", svc.ID)
	f := owner.HoursForm{
		Nav: o.nav("services"), Service: svc.Name, Length: public.Duration(o.lang, int(svc.DurationMinutes)),
		Back: base, Action: base + "/hours", First: first, Group: svc.Preset == "ticket",
		OneOffAction: base + "/sessions", MinDate: s.Clock.Now().In(o.loc).Format(dateFormat),
	}
	if first {
		n, err := s.serviceCount(ctx, o)
		if err != nil {
			return f, err
		}
		f.Setup = n == 1
	}
	doing, err := s.Queries.ListServiceResources(ctx, store.ListServiceResourcesParams{ProviderID: o.ID, ServiceID: svc.ID})
	if err != nil {
		return f, err
	}
	if len(doing) > 1 {
		f.Who = []owner.Tab{{URL: f.Action, Name: o.lang.T("Everyone"), On: who == 0}}
		for _, p := range doing {
			f.Who = append(f.Who, owner.Tab{URL: fmt.Sprintf("%s?who=%d", f.Action, p.ID), Name: p.Name, On: p.ID == who})
			f.People = append(f.People, owner.PersonOption{ID: fmt.Sprint(p.ID), Name: p.Name})
			if p.ID == who {
				f.WhoID, f.WhoName = fmt.Sprint(p.ID), p.Name
			}
		}
	}
	if who != 0 && f.WhoName == "" {
		return f, businesses.ErrNotFound
	}

	rules, err := s.Queries.ListServiceRules(ctx, store.ListServiceRulesParams{ProviderID: o.ID, ServiceID: svc.ID})
	if err != nil {
		return f, err
	}
	var shared, own []businesses.Hours
	for _, rule := range rules {
		h := businesses.Hours{Day: time.Weekday(rule.Weekday), Start: int(rule.StartMinute), End: int(rule.EndMinute)}
		switch {
		case rule.ResourceID == nil:
			shared = append(shared, h)
		case *rule.ResourceID == who:
			own = append(own, h)
		}
	}
	hours := shared
	if len(own) > 0 {
		hours, f.Own = own, true
	}
	if !f.Group {
		if len(hours) == 0 && first {
			hours = usualHours(o.Timezone, businesses.FindType(o.BusinessType))
		}
		f.Days = dayRows(o.lang, o.Timezone, hours)
		services, err := s.Queries.ListActiveServices(ctx, o.ID)
		if err != nil {
			return f, err
		}
		for _, other := range services {
			f.ManyServices = f.ManyServices || (other.ID != svc.ID && other.Preset == svc.Preset)
		}
		return f, nil
	}

	for _, d := range week(o.Timezone) {
		for _, h := range hours {
			if h.Day == d {
				f.Sessions = append(f.Sessions, sessionRow(o.lang, o.Timezone, d, clockValue(h.Start)))
			}
		}
	}
	f.Sessions = blankSessions(o.lang, o.Timezone, f.Sessions)
	oneOffs, err := s.Queries.ListOneOffSlots(ctx, store.ListOneOffSlotsParams{ProviderID: o.ID, ServiceID: svc.ID, Now: s.Clock.Now()})
	if err != nil {
		return f, err
	}
	for _, slot := range oneOffs {
		row := owner.OneOff{
			When: o.lang.DateTime(slot.StartTime.In(o.loc)), Booked: o.lang.F("%d of %d booked", slot.BookedCount, slot.Capacity),
			RemoveURL: fmt.Sprintf("%s/sessions/%d/remove", base, slot.ID),
		}
		if first {
			row.RemoveURL += "?first=1" // stay in the setup
		}
		if len(doing) > 1 {
			row.With = slot.ResourceName
		}
		f.OneOffs = append(f.OneOffs, row)
	}
	return f, nil
}

// blankSessions adds empty lines to fill in.
func blankSessions(l i18n.Lang, zone string, rows []owner.SessionRow) []owner.SessionRow {
	for range max(1, 3-len(rows)) {
		rows = append(rows, sessionRow(l, zone, week(zone)[0], ""))
	}
	return rows
}

func (s *Server) hoursPage(w http.ResponseWriter, r *http.Request, o owned) {
	svc, err := s.ownService(r, o)
	if err != nil {
		s.ownerError(w, r, err)
		return
	}
	who, _ := strconv.ParseInt(r.URL.Query().Get("who"), 10, 64)
	f, err := s.hoursForm(r, o, svc, who, r.URL.Query().Has("first"))
	if err != nil {
		s.ownerError(w, r, err)
		return
	}
	f.Saved = r.URL.Query().Has("saved")
	s.render(w, r, http.StatusOK, owner.HoursPage(f))
}

func (s *Server) saveHours(w http.ResponseWriter, r *http.Request, o owned) {
	if !s.parseForm(w, r) {
		return
	}
	svc, err := s.ownService(r, o)
	if err != nil {
		s.ownerError(w, r, err)
		return
	}
	first := r.PostForm.Get("first") != ""
	who, _ := strconv.ParseInt(r.PostForm.Get("who"), 10, 64)
	in := businesses.HoursInput{ServiceID: svc.ID, PersonID: who, AllServices: r.PostForm.Get("all") != ""}
	var days []owner.DayHours
	var sessions []owner.SessionRow
	problem := ""
	same := r.PostForm.Get("same") != ""
	switch {
	case same: // no hours of their own
	case svc.Preset == "ticket":
		in.Hours, sessions, problem = readSessions(r, o.lang, o.Timezone)
	default:
		in.Hours, days, problem = readDays(r, o.lang, o.Timezone)
	}
	if problem == "" && len(in.Hours) == 0 && !same {
		switch {
		case who != 0:
			problem = o.lang.T("Choose at least one day. If they don't do this service, change that on the service instead.")
		case first && svc.Preset != "ticket":
			problem = o.lang.T("Choose at least one day.")
		case first: // one-time sessions are enough
			withTimes, err := s.Queries.ListServicesWithTimes(r.Context(), store.ListServicesWithTimesParams{ProviderID: o.ID, Now: s.Clock.Now()})
			if err != nil {
				s.fail(w, r, err)
				return
			}
			if !slices.Contains(withTimes, svc.ID) {
				problem = o.lang.T("Add at least one session time.")
			}
		}
	}
	if problem == "" {
		err := s.Business.SaveHours(r.Context(), o.ID, in)
		var invalid businesses.Invalid
		if err != nil && !errors.As(err, &invalid) {
			s.ownerError(w, r, err)
			return
		}
		problem = invalid["hours"].In(o.lang)
	}
	if problem != "" {
		f, err := s.hoursForm(r, o, svc, who, first)
		if err != nil {
			s.ownerError(w, r, err)
			return
		}
		f.Error, f.Days = problem, days
		if f.Group {
			f.Sessions = blankSessions(o.lang, o.Timezone, sessions)
		}
		s.render(w, r, http.StatusUnprocessableEntity, owner.HoursPage(f))
		return
	}
	switch {
	case first:
		n, err := s.serviceCount(r.Context(), o)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if n == 1 {
			redirect(w, r, lastStep)
			return
		}
		redirect(w, r, "/services?added")
	case who != 0:
		redirect(w, r, fmt.Sprintf("/services/%d/hours?who=%d&saved", svc.ID, who))
	default:
		redirect(w, r, fmt.Sprintf("/services/%d/hours?saved", svc.ID))
	}
}

// addSession adds a one-off session of a class or event.
func (s *Server) addSession(w http.ResponseWriter, r *http.Request, o owned) {
	if !s.parseForm(w, r) {
		return
	}
	svc, err := s.ownService(r, o)
	if err != nil {
		s.ownerError(w, r, err)
		return
	}
	first := r.PostForm.Get("first") != ""
	f, err := s.hoursForm(r, o, svc, 0, first)
	if err != nil {
		s.ownerError(w, r, err)
		return
	}
	date, at := r.PostForm.Get("date"), r.PostForm.Get("time")
	person, _ := strconv.ParseInt(r.PostForm.Get("person"), 10, 64)
	if len(f.People) == 0 { // only one: nothing was asked
		doing, err := s.Queries.ListServiceResources(r.Context(), store.ListServiceResourcesParams{ProviderID: o.ID, ServiceID: svc.ID})
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if len(doing) > 0 {
			person = doing[0].ID
		}
	}
	start, err := time.ParseInLocation(dateFormat+" 15:04", date+" "+at, o.loc)
	if err != nil {
		err = businesses.Invalid{"session": i18n.Say("Enter a date and a start time.")}
	} else {
		err = s.Business.AddSession(r.Context(), o.ID, svc.ID, person, start)
	}
	var invalid businesses.Invalid
	if errors.As(err, &invalid) {
		f.OneOffError, f.OneOffDate, f.OneOffTime = invalid["session"].In(o.lang), date, at
		for i := range f.People {
			f.People[i].On = f.People[i].ID == fmt.Sprint(person)
		}
		s.render(w, r, http.StatusUnprocessableEntity, owner.HoursPage(f))
		return
	}
	if err != nil {
		s.ownerError(w, r, err)
		return
	}
	to := "?saved"
	if first {
		to = "?first=1"
	}
	redirect(w, r, fmt.Sprintf("/services/%d/hours%s", svc.ID, to))
}

func (s *Server) removeSession(w http.ResponseWriter, r *http.Request, o owned) {
	svc, err := s.ownService(r, o)
	if err != nil {
		s.ownerError(w, r, err)
		return
	}
	slotID, first := pathID(r, "slot"), r.URL.Query().Has("first")
	slot, err := s.Queries.GetSlot(r.Context(), store.GetSlotParams{ID: slotID, ProviderID: o.ID})
	if isNoRows(err) || (err == nil && (slot.ServiceID != svc.ID || slot.Origin != "manual")) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	_, err = s.Bookings.CancelSlot(r.Context(), booking.CancelSlotInput{ProviderID: o.ID, SlotID: slotID, Actor: o.actor(), OnlyIfEmpty: true})
	switch {
	case errors.Is(err, booking.ErrHasBookings):
		f, err := s.hoursForm(r, o, svc, 0, first)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		f.OneOffError = o.lang.T("People have booked that session, so it can't be removed.")
		s.render(w, r, http.StatusUnprocessableEntity, owner.HoursPage(f))
	case err != nil && !errors.Is(err, booking.ErrSlotCancelled) && !errors.Is(err, booking.ErrAlreadyStarted):
		s.ownerError(w, r, err)
	case first:
		redirect(w, r, fmt.Sprintf("/services/%d/hours?first=1", svc.ID))
	default:
		redirect(w, r, fmt.Sprintf("/services/%d/hours?saved", svc.ID))
	}
}

// ---------- People and places ----------

func (s *Server) peoplePage(w http.ResponseWriter, r *http.Request, o owned) {
	s.showPeople(w, r, o, http.StatusOK, owner.People{Saved: r.URL.Query().Has("saved")}, 0, "", "")
}

// showPeople lists everyone; badID is the one whose change failed.
func (s *Server) showPeople(w http.ResponseWriter, r *http.Request, o owned, status int, p owner.People, badID int64, badName, problem string) {
	ctx := r.Context()
	all, err := s.Queries.ListResources(ctx, o.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	links, err := s.Queries.ListServiceLinks(ctx, o.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	services, err := s.Queries.ListActiveServices(ctx, o.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	counts, err := s.Queries.CountUpcomingBookings(ctx, store.CountUpcomingBookingsParams{ProviderID: o.ID, Now: s.Clock.Now()})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p.Nav = o.nav("people")
	active := 0
	for _, res := range all {
		row := owner.PersonRow{ID: fmt.Sprint(res.ID), Name: res.Name, Action: fmt.Sprintf("/people/%d", res.ID), Archived: res.ArchivedAt != nil}
		if res.ID == badID {
			row.Error = problem
			if badName != "" {
				row.Name = badName
			}
		}
		var does []string
		for _, svc := range services {
			if slices.ContainsFunc(links, func(l store.ListServiceLinksRow) bool { return l.ServiceID == svc.ID && l.ResourceID == res.ID }) {
				does = append(does, svc.Name)
			}
		}
		row.Does = strings.Join(does, ", ")
		if row.Archived {
			row.Does = o.lang.T("Not taking bookings")
		} else {
			active++
		}
		for _, c := range counts {
			if c.ResourceID == res.ID {
				row.Upcoming += int(c.Bookings)
			}
		}
		p.Rows = append(p.Rows, row)
	}
	for i := range p.Rows {
		p.Rows[i].Only = active == 1 && !p.Rows[i].Archived
		p.Rows[i].NeedsName = active > 1 && !p.Rows[i].Archived && p.Rows[i].Name == o.Name
	}
	s.render(w, r, status, owner.PeoplePage(p))
}

func (s *Server) addPerson(w http.ResponseWriter, r *http.Request, o owned) {
	if !s.parseForm(w, r) {
		return
	}
	name := r.PostForm.Get("name")
	err := s.Business.AddPerson(r.Context(), o.ID, name)
	var invalid businesses.Invalid
	switch {
	case errors.As(err, &invalid):
		s.showPeople(w, r, o, http.StatusUnprocessableEntity, owner.People{NewName: name, Error: invalid["name"].In(o.lang)}, 0, "", "")
	case err != nil:
		s.ownerError(w, r, err)
	default:
		redirect(w, r, "/people?saved")
	}
}

func (s *Server) renamePerson(w http.ResponseWriter, r *http.Request, o owned) {
	if !s.parseForm(w, r) {
		return
	}
	id, name := pathID(r, "person"), r.PostForm.Get("name")
	s.personSaved(w, r, o, id, name, s.Business.RenamePerson(r.Context(), o.ID, id, name))
}

func (s *Server) archivePerson(w http.ResponseWriter, r *http.Request, o owned) {
	if !s.parseForm(w, r) {
		return
	}
	id := pathID(r, "person")
	s.personSaved(w, r, o, id, "", s.Business.ArchivePerson(r.Context(), o.ID, id, r.PostForm.Get("hide") == "1"))
}

func (s *Server) personSaved(w http.ResponseWriter, r *http.Request, o owned, id int64, name string, err error) {
	var invalid businesses.Invalid
	switch {
	case errors.As(err, &invalid):
		s.showPeople(w, r, o, http.StatusUnprocessableEntity, owner.People{}, id, name, invalid["name"].In(o.lang))
	case err != nil:
		s.ownerError(w, r, err)
	default:
		redirect(w, r, "/people?saved")
	}
}

// ---------- Time off ----------

func (s *Server) timeOffPage(w http.ResponseWriter, r *http.Request, o owned) {
	s.showTimeOff(w, r, o, http.StatusOK, owner.TimeOff{Saved: r.URL.Query().Has("saved")}, "")
}

func (s *Server) showTimeOff(w http.ResponseWriter, r *http.Request, o owned, status int, p owner.TimeOff, person string) {
	people, err := s.people(r, o)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	rows, err := s.Queries.ListTimeOff(r.Context(), store.ListTimeOffParams{ProviderID: o.ID, Now: s.Clock.Now()})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p.Nav, p.Min = o.nav("timeoff"), s.Clock.Now().In(o.loc).Format(dateFormat)
	if len(people) > 1 {
		for _, x := range people {
			p.People = append(p.People, owner.PersonOption{ID: fmt.Sprint(x.ID), Name: x.Name, On: fmt.Sprint(x.ID) == person})
		}
	}
	for _, t := range rows {
		row := owner.TimeOffRow{When: span(o.lang, t.StartTime.In(o.loc), t.EndTime.In(o.loc)), Note: t.Note, RemoveURL: fmt.Sprintf("/time-off/%d/remove", t.ID)}
		if len(people) > 1 {
			row.Who = t.ResourceName
		}
		p.Rows = append(p.Rows, row)
	}
	s.render(w, r, status, owner.TimeOffPage(p))
}

// span writes time off for people: whole days, or with times.
func span(l i18n.Lang, from, to time.Time) string {
	midnight := func(t time.Time) bool { return t.Hour() == 0 && t.Minute() == 0 }
	same := func(a, b time.Time) bool { return a.Format(dateFormat) == b.Format(dateFormat) }
	if midnight(from) && midnight(to) {
		last := to.AddDate(0, 0, -1)
		if same(last, from) {
			return l.ShortDate(from)
		}
		return l.F("%s to %s", l.ShortDate(from), l.ShortDate(last))
	}
	if same(from, to) || (midnight(to) && to.Sub(from) < 24*time.Hour) {
		return l.F("%s to %s", l.DateTime(from), l.Clock(to))
	}
	return l.F("%s to %s", l.DateTime(from), l.DateTime(to))
}

func (s *Server) addTimeOff(w http.ResponseWriter, r *http.Request, o owned) {
	if !s.parseForm(w, r) {
		return
	}
	get := r.PostForm.Get
	p := owner.TimeOff{From: get("from"), To: get("to"), Start: get("start"), End: get("end"), Note: get("note")}
	person := get("person")
	start, end, problem := timeOffSpan(p, o.loc)
	if problem == "" && !end.After(s.Clock.Now()) {
		problem = "That time has already passed."
	}
	if problem != "" {
		p.Error = o.lang.T(problem)
		s.showTimeOff(w, r, o, http.StatusUnprocessableEntity, p, person)
		return
	}
	people, err := s.people(r, o)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	in := booking.TimeOffInput{ProviderID: o.ID, Start: start, End: end, Note: p.Note, Actor: o.actor()}
	for _, x := range people {
		if person == "" || person == fmt.Sprint(x.ID) {
			in.ResourceIDs = append(in.ResourceIDs, x.ID)
		}
	}
	err = s.Bookings.AddTimeOff(r.Context(), in)
	var clash *booking.TimeOffConflictError
	switch {
	case errors.As(err, &clash):
		p.Error = o.lang.T("You already have time off then.")
		if len(clash.Bookings) > 0 {
			p.Error = o.lang.T("Customers have booked then. Contact them first to change the time, then add the time off.")
			p.Conflicts = s.bookingLines(o, clash.Bookings)
		}
		s.showTimeOff(w, r, o, http.StatusUnprocessableEntity, p, person)
	case err != nil:
		s.ownerError(w, r, err)
	default:
		redirect(w, r, "/time-off?saved")
	}
}

// timeOffSpan turns the form into a time range: whole days unless times are
// given.
func timeOffSpan(p owner.TimeOff, loc *time.Location) (start, end time.Time, problem string) {
	first, err := time.ParseInLocation(dateFormat, p.From, loc)
	if err != nil {
		return start, end, "Enter the first day."
	}
	last := first
	if p.To != "" {
		if last, err = time.ParseInLocation(dateFormat, p.To, loc); err != nil {
			return start, end, "Check the last day."
		}
	}
	if last.Before(first) {
		return start, end, "The last day must be after the first day."
	}
	if last.After(first.AddDate(1, 0, 0)) {
		return start, end, "Time off can be up to a year."
	}
	at := func(day time.Time, minute int) time.Time {
		return time.Date(day.Year(), day.Month(), day.Day(), 0, minute, 0, 0, loc)
	}
	from, to := 0, 1440
	if p.Start != "" {
		var ok bool
		if from, ok = parseClock(p.Start); !ok {
			return start, end, "Check the times."
		}
	}
	if p.End != "" {
		var ok bool
		if to, ok = parseClock(p.End); !ok {
			return start, end, "Check the times."
		}
		if to == 0 {
			to = 1440
		}
	}
	start, end = at(first, from), at(last, to)
	if !end.After(start) {
		return start, end, "The end must be after the start."
	}
	return start, end, ""
}

func (s *Server) removeTimeOff(w http.ResponseWriter, r *http.Request, o owned) {
	err := s.Bookings.RemoveTimeOff(r.Context(), o.ID, pathID(r, "id"), o.actor())
	if err != nil && !errors.Is(err, booking.ErrNotFound) { // a double tap is fine
		s.fail(w, r, err)
		return
	}
	redirect(w, r, "/time-off?saved")
}

// morePage: GET /more, everything that isn't needed every day.
func (s *Server) morePage(w http.ResponseWriter, r *http.Request, o owned) {
	s.render(w, r, http.StatusOK, owner.MorePage(o.nav("more"), cmp.Or(o.login.Name, o.login.Email)))
}
