package server

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"crypto/rand"

	"bookingapp/internal/booking"
	"bookingapp/internal/i18n"
	"bookingapp/internal/platform/phone"
	"bookingapp/internal/store"
	"bookingapp/web/components/owner"
	"bookingapp/web/components/public"
)

// Running the day: the owner's bookings, one by one, by day and by week.

// actor is this owner, for the audit log.
func (o owned) actor() booking.Actor {
	return booking.Actor{Kind: booking.ActorProvider, ID: &o.login.ID}
}

// today is the local day now, at midnight.
func (s *Server) today(o owned) time.Time { return midnight(s.Clock.Now().In(o.loc)) }

func midnight(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// dayFrom reads a date, or returns today for nothing or nonsense.
func (s *Server) dayFrom(o owned, date string) time.Time {
	if d, err := time.ParseInLocation(dateFormat, date, o.loc); err == nil && d.Year() > 2000 && d.Year() < 2200 {
		return d
	}
	return s.today(o)
}

func dayURL(d time.Time) string { return "/dashboard?date=" + d.Format(dateFormat) }

// oneOnly: naming the person or place only helps when there are several.
func (s *Server) oneOnly(ctx context.Context, o owned) (bool, error) {
	all, err := s.Queries.ListResources(ctx, o.ID)
	return len(all) == 1, err
}

var ownerStatus = map[booking.Status]string{
	booking.StatusConfirmed: "Booked", booking.StatusCancelled: "Cancelled", booking.StatusAttended: "Attended", booking.StatusNoShow: "No-show",
}

// bookingRow formats one booking and works out what can be done with it now.
func (s *Server) bookingRow(o owned, b booking.Booking, hideWith bool) owner.BookingRow {
	now, start := s.Clock.Now(), b.Start.In(o.loc)
	id := strconv.FormatInt(b.ID, 10)
	row := owner.BookingRow{
		ID: id, URL: "/bookings/" + id, Time: o.lang.Clock(start), When: o.lang.DateTime(start),
		Status: o.lang.T(ownerStatus[b.Status]), StatusKind: string(b.Status), Name: b.CustomerName, Service: b.ServiceName, With: b.ResourceName, Note: b.CancelReason,
	}
	if hideWith {
		row.With = ""
	}
	if b.Quantity > 1 {
		row.Quantity = o.lang.F("%d people", b.Quantity)
	}
	if b.Status == booking.StatusCancelled && b.CancelledBy == booking.ActorCustomer {
		row.Note = ""
	}
	can := func(to booking.Status) bool {
		return booking.CheckTransition(b.Status, to, booking.ActorProvider, now, b.Start, 0) == nil
	}
	row.CanAttend, row.CanMiss = can(booking.StatusAttended), can(booking.StatusNoShow)
	if b.CustomerPhone == "" {
		return row
	}
	row.Phone, row.Tel = phone.Display(b.CustomerPhone), "tel:"+b.CustomerPhone
	row.WhatsApp = public.WhatsApp(b.CustomerPhone, o.lang.F("Hi %s, this is %s about your booking: %s, %s.", b.CustomerName, o.Name, b.ServiceName, row.When))
	if b.Status == booking.StatusConfirmed && now.Before(b.Start) {
		day := s.dayWord(o, start)
		if today := s.today(o); midnight(start).After(today.AddDate(0, 0, 1)) {
			day = o.lang.F("on %s", day)
		}
		text := o.lang.F("Hi %s, a reminder from %s: %s %s at %s. Please reply if you can't come.", b.CustomerName, o.Name, b.ServiceName, day, row.Time)
		row.Remind = public.WhatsApp(b.CustomerPhone, text)
		row.RemindSMS = "sms:" + b.CustomerPhone + "?&body=" + strings.ReplaceAll(url.QueryEscape(text), "+", "%20")
		if b.RemindedAt != nil {
			row.Reminded = o.lang.T("Reminded")
		}
	}
	return row
}

// dayWord is "today", "tomorrow" or "Thursday, 5 March".
func (s *Server) dayWord(o owned, start time.Time) string {
	switch today := s.today(o); midnight(start) {
	case today:
		return o.lang.T("today")
	case today.AddDate(0, 0, 1):
		return o.lang.T("tomorrow")
	}
	return o.lang.DayMonth(start)
}

// day builds one day from its bookings, with cancelled ones last.
func (s *Server) day(o owned, date time.Time, list []booking.Booking, group map[int64]bool, hideWith bool) owner.Day {
	today := s.today(o)
	d := owner.Day{
		Date: date.Format(dateFormat), Full: o.lang.Date(date), Title: o.lang.Weekday(date.Weekday()), IsToday: date.Equal(today),
		Prev: dayURL(date.AddDate(0, 0, -1)), Next: dayURL(date.AddDate(0, 0, 1)),
		CanCancel: !date.Before(today),
	}
	switch {
	case d.IsToday:
		d.Title = o.lang.T("Today")
	case date.Equal(today.AddDate(0, 0, 1)):
		d.Title = o.lang.T("Tomorrow")
	default:
		d.Full = o.lang.PlainDate(date)
	}
	active, people := 0, map[int64]int{}
	for _, b := range list {
		if b.Status != booking.StatusCancelled {
			active++
			people[b.SlotID] += b.Quantity
		}
	}
	if active > 0 {
		d.Summary = count(o.lang, active, "1 booking", "%d bookings")
	}
	at := map[int64]int{} // the group of a session's time
	var cancelled []owner.BookingRow
	for _, b := range list {
		row := s.bookingRow(o, b, hideWith)
		if b.Status == booking.StatusCancelled {
			cancelled = append(cancelled, row)
			continue
		}
		if i, ok := at[b.SlotID]; ok {
			d.Groups[i].Rows = append(d.Groups[i].Rows, row)
			continue
		}
		g := owner.Group{Time: row.Time, Service: row.Service, With: row.With, Rows: []owner.BookingRow{row}}
		if group[b.ServiceID] {
			g.People = count(o.lang, people[b.SlotID], "1 person", "%d people")
			if s.Clock.Now().Before(b.Start) {
				g.CancelURL = fmt.Sprintf("/bookings/session/%d/cancel", b.SlotID)
			}
		}
		at[b.SlotID] = len(d.Groups)
		d.Groups = append(d.Groups, g)
	}
	if len(cancelled) > 0 {
		d.Groups = append(d.Groups, owner.Group{Rows: cancelled})
		if d.Summary == "" {
			d.Summary = o.lang.T("All cancelled")
		}
	}
	return d
}

// count writes a number of things, with its own text for one.
func count(l i18n.Lang, n int, one, many string) string {
	if n == 1 {
		return l.T(one)
	}
	return l.F(many, n)
}

// groupServices are the services many people join together.
func (s *Server) groupServices(ctx context.Context, o owned) (map[int64]bool, error) {
	services, err := s.Queries.ListServices(ctx, o.ID)
	out := map[int64]bool{}
	for _, svc := range services {
		out[svc.ID] = svc.Preset == "ticket"
	}
	return out, err
}

func (s *Server) loadDay(ctx context.Context, o owned, date time.Time) (owner.Day, error) {
	list, err := s.Bookings.Between(ctx, o.ID, date, date.AddDate(0, 0, 1))
	if err != nil {
		return owner.Day{}, err
	}
	group, err := s.groupServices(ctx, o)
	if err != nil {
		return owner.Day{}, err
	}
	hide, err := s.oneOnly(ctx, o)
	return s.day(o, date, list, group, hide), err
}

// weekPage: GET /bookings?date=2026-01-02 or ?q=rahim
func (s *Server) weekPage(w http.ResponseWriter, r *http.Request, o owned) {
	ctx := r.Context()
	page := owner.Week{Nav: o.nav("week"), Query: strings.TrimSpace(r.URL.Query().Get("q"))}
	hide, err := s.oneOnly(ctx, o)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if page.Query != "" {
		if len(page.Query) > 100 {
			page.Query = strings.ToValidUTF8(page.Query[:100], "")
		}
		found, err := s.Bookings.Search(ctx, o.ID, page.Query)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		for _, b := range found {
			page.Results = append(page.Results, s.bookingRow(o, b, hide))
		}
		s.render(w, r, http.StatusOK, owner.WeekPage(page))
		return
	}
	first := s.dayFrom(o, r.URL.Query().Get("date"))
	for first.Weekday() != week(o.Timezone)[0] {
		first = first.AddDate(0, 0, -1)
	}
	end := first.AddDate(0, 0, 7)
	link := func(d time.Time) string { return "/bookings?date=" + d.Format(dateFormat) }
	page.Prev, page.Next = link(first.AddDate(0, 0, -7)), link(end)
	page.Title = o.lang.F("%s to %s", o.lang.ShortDay(first), o.lang.ShortDay(end.AddDate(0, 0, -1)))
	list, err := s.Bookings.Between(ctx, o.ID, first, end)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for d := first; d.Before(end); d = d.AddDate(0, 0, 1) {
		var mine []booking.Booking
		for _, b := range list {
			if midnight(b.Start.In(o.loc)).Equal(d) {
				mine = append(mine, b)
			}
		}
		day := s.day(o, d, mine, nil, hide)
		if len(mine) == 0 {
			day.Summary = o.lang.T("Nothing booked")
		}
		day.Title = o.lang.Weekday(d.Weekday()) + ", " + o.lang.ShortDay(d)
		page.Days = append(page.Days, day)
	}
	s.render(w, r, http.StatusOK, owner.WeekPage(page))
}

// ownBooking loads the booking in the URL, if it is this owner's. On failure
// it has already written the response.
func (s *Server) ownBooking(w http.ResponseWriter, r *http.Request, o owned) (booking.Booking, bool) {
	b, err := s.Bookings.Get(r.Context(), o.ID, pathID(r, "booking"))
	if err != nil {
		s.ownerError(w, r, err)
	}
	return b, err == nil
}

var doneText = map[string]string{
	"added": "Booking added.", "moved": "Moved. Let the customer know.", "cancelled": "Cancelled.", "message": "It's on their booking page now.",
	"block": "This number can't book online any more.", "unblock": "They can book online again.", "forget": "Their name and phone number are deleted.",
}

// bookingPage: GET /bookings/{booking}
func (s *Server) bookingPage(w http.ResponseWriter, r *http.Request, o owned) {
	b, ok := s.ownBooking(w, r, o)
	if !ok {
		return
	}
	// Opening it is reading its news.
	if err := s.Queries.MarkBookingNewsRead(r.Context(), store.MarkBookingNewsReadParams{Now: s.Clock.Now(), ProviderID: o.ID, BookingID: b.ID}); err != nil {
		s.fail(w, r, err)
		return
	}
	s.showBooking(w, r, o, b, http.StatusOK, "")
}

func (s *Server) showBooking(w http.ResponseWriter, r *http.Request, o owned, b booking.Booking, status int, alert string) {
	ctx, now := r.Context(), s.Clock.Now()
	hide, err := s.oneOnly(ctx, o)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p := owner.BookingPage{
		Nav: o.nav("today"), Row: s.bookingRow(o, b, hide), Alert: alert, Code: public.Code(b.Code), Price: total(o.lang, b),
		Made: o.lang.DateTime(b.CreatedAt.In(o.loc)), Back: dayURL(b.Start.In(o.loc)),
	}
	if b.Via == booking.ViaProvider {
		p.Made += ", " + o.lang.T("by you")
	} else {
		p.Made += ", " + o.lang.T("online")
	}
	if alert == "" {
		p.Done = o.lang.T(doneText[r.URL.Query().Get("done")])
	}
	p.CanCancel = booking.CheckTransition(b.Status, booking.StatusCancelled, booking.ActorProvider, now, b.Start, 0) == nil
	svc, err := s.Queries.GetService(ctx, store.GetServiceParams{ID: b.ServiceID, ProviderID: o.ID})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p.CanMove = p.CanCancel && svc.ArchivedAt == nil
	p.CanMessage = b.Status == booking.StatusConfirmed && now.Before(b.End)
	p.CanForgo = b.CustomerPhone != "" && !(b.Status == booking.StatusConfirmed && now.Before(b.End))
	if b.CustomerPhone != "" {
		if p.Blocked, err = s.Bookings.PhoneBlocked(ctx, o.ID, b.CustomerPhone); err != nil {
			s.fail(w, r, err)
			return
		}
		if b.Status == booking.StatusCancelled && b.CancelledBy == booking.ActorProvider && now.Before(b.Start) {
			p.Tell = s.cancelledText(o, b, svc.ArchivedAt == nil)
		}
	}
	s.render(w, r, status, owner.OneBookingPage(p))
}

// cancelledText is a WhatsApp message that says the booking is cancelled,
// with a link to book again.
func (s *Server) cancelledText(o owned, b booking.Booking, rebook bool) string {
	text := o.lang.F("Hi %s, sorry, %s had to cancel your booking: %s, %s.", b.CustomerName, o.Name, b.ServiceName, o.lang.DateTime(b.Start.In(o.loc)))
	if b.CancelReason != "" {
		text += " " + strings.TrimRight(b.CancelReason, ". ") + "."
	}
	link := s.Config.BaseURL.JoinPath(o.Slug)
	if rebook {
		link = link.JoinPath("services", strconv.FormatInt(b.ServiceID, 10))
	}
	return public.WhatsApp(b.CustomerPhone, text+" "+o.lang.F("You can pick another time here: %s", link.String()))
}

// ownerProblem explains why the engine refused, or "" for other errors.
func ownerProblem(l i18n.Lang, err error) string {
	var few *booking.TooFewSpotsError
	var change *booking.TransitionError
	switch {
	case errors.As(err, &few):
		return l.F("Only %s at that time.", spotsLeft(l, few.Left))
	case errors.As(err, &change):
		if change.From == booking.StatusCancelled {
			return l.T("This booking is already cancelled.")
		}
		return l.F("This booking is already marked as %s.", strings.ToLower(l.T(ownerStatus[change.From])))
	case errors.Is(err, booking.ErrSlotFull), errors.Is(err, booking.ErrTimeTaken):
		return l.T("That time was just taken. Pick another one.")
	case errors.Is(err, booking.ErrSlotUnavailable), errors.Is(err, booking.ErrDifferentService):
		return l.T("That time is no longer free. Pick another one.")
	case errors.Is(err, booking.ErrSameSlot):
		return l.T("It is already booked at that time.")
	case errors.Is(err, booking.ErrAlreadyStarted):
		return l.T("It has already started.")
	case errors.Is(err, booking.ErrCheckInNotOpen):
		return l.T("Check-in opens 1 hour before the start.")
	case errors.Is(err, booking.ErrNotStarted):
		return l.T("You can mark a no-show once it has started.")
	case errors.Is(err, booking.ErrCorrectionClosed):
		return l.T("This can only be changed within 7 days.")
	case errors.Is(err, booking.ErrHasBookings):
		return l.T("This customer still has an upcoming booking. Cancel it first.")
	case errors.Is(err, booking.ErrSlotCancelled):
		return l.T("This session is already cancelled.")
	}
	return ""
}

// bookingAction: POST /bookings/{booking}/{action}. It answers with the day
// it was tapped on, or with the booking.
func (s *Server) bookingAction(w http.ResponseWriter, r *http.Request, o owned) {
	if !s.parseForm(w, r) {
		return
	}
	b, ok := s.ownBooking(w, r, o)
	if !ok {
		return
	}
	ctx, action := r.Context(), r.PathValue("action")
	var err error
	done := action
	switch action {
	case "attended":
		_, err = s.Bookings.MarkAttended(ctx, o.ID, b.ID, o.actor())
	case "no-show":
		_, err = s.Bookings.MarkNoShow(ctx, o.ID, b.ID, o.actor())
	case "cancel":
		done = "cancelled"
		_, err = s.Bookings.Cancel(ctx, booking.CancelInput{ProviderID: o.ID, BookingID: b.ID, Actor: o.actor(), Reason: r.PostForm.Get("reason")})
	case "message":
		_, err = s.Bookings.SendMessage(ctx, o.ID, b.ID, r.PostForm.Get("message"), o.actor())
		var bad *booking.InputError
		if errors.As(err, &bad) {
			s.showBooking(w, r, o, b, http.StatusUnprocessableEntity, o.lang.T("Write a message first."))
			return
		}
	case "block", "unblock":
		err = s.Bookings.SetPhoneBlocked(ctx, o.ID, b.ID, action == "block", o.actor())
	case "forget":
		err = s.Bookings.AnonymizeCustomer(ctx, o.ID, b.CustomerID, o.actor())
	case "remind":
		if b, err = s.Bookings.MarkReminded(ctx, o.ID, b.ID, o.actor()); err == nil {
			if isHTMX(r) {
				s.render(w, r, http.StatusOK, owner.RemindButton(s.bookingRow(o, b, false)))
				return
			}
		}
	default:
		s.notFound(w, r)
		return
	}
	if err != nil {
		if msg := ownerProblem(o.lang, err); msg != "" {
			s.showBooking(w, r, o, b, http.StatusUnprocessableEntity, msg)
			return
		}
		s.ownerError(w, r, err)
		return
	}
	if d, err := time.ParseInLocation(dateFormat, r.PostForm.Get("day"), o.loc); err == nil {
		redirect(w, r, fmt.Sprintf("%s#b-%d", dayURL(d), b.ID))
		return
	}
	redirect(w, r, fmt.Sprintf("/bookings/%d?done=%s", b.ID, done))
}

// checkIn: POST /bookings/check-in, with a typed or scanned code.
func (s *Server) checkIn(w http.ResponseWriter, r *http.Request, o owned) {
	if !s.parseForm(w, r) {
		return
	}
	code := strings.TrimSpace(r.PostForm.Get("code"))
	b, err := s.Bookings.CheckIn(r.Context(), o.ID, code, o.actor())
	if err == nil {
		redirect(w, r, fmt.Sprintf("/bookings/%d", b.ID))
		return
	}
	msg := ownerProblem(o.lang, err)
	if errors.Is(err, booking.ErrNotFound) {
		msg = o.lang.T("We couldn't find a booking with that code. Check it and try again.")
	}
	if msg == "" {
		s.fail(w, r, err)
		return
	}
	s.showHome(w, r, o, http.StatusUnprocessableEntity, s.today(o), code, msg)
}

// ---------- Adding and moving ----------

// bookFormInput is what was chosen and typed so far.
type bookFormInput struct {
	date, with, name, phone, quantity, key string
	time                                   int64
}

func readBookForm(r *http.Request) bookFormInput {
	get := r.FormValue
	in := bookFormInput{
		date: get("date"), with: get("with"), name: strings.TrimSpace(get("name")), phone: strings.TrimSpace(get("phone")),
		quantity: strings.TrimSpace(get("quantity")), key: get("key"), time: parseID(get("time")),
	}
	if len(in.key) < 16 || len(in.key) > 100 {
		in.key = rand.Text()
	}
	if in.quantity == "" {
		in.quantity = "1"
	}
	return in
}

// bookFormView fills the form for one service and day. moving is the booking
// to move, or nil to add one.
func (s *Server) bookFormView(r *http.Request, o owned, svc store.Service, moving *booking.Booking, in bookFormInput) (owner.BookForm, error) {
	date := s.dayFrom(o, in.date)
	f := owner.BookForm{
		Nav: o.nav("today"), Page: "/bookings/new", Back: dayURL(date), Date: date.Format(dateFormat), DateText: o.lang.Date(date),
		Service: strconv.FormatInt(svc.ID, 10), Key: in.key, Name: in.name, Phone: in.phone, Quantity: in.quantity, MaxQuantity: int(svc.Capacity),
		Errors: map[string]string{},
	}
	if moving != nil {
		row := s.bookingRow(o, *moving, false)
		f.Move, f.Page, f.Back = &row, row.URL+"/move", row.URL
	}
	who, err := s.whoDoes(r, svc, in.with)
	if err != nil {
		return f, err
	}
	f.With = who.param()
	if len(who.all) > 1 {
		f.People = []owner.Option{{Text: o.lang.T("Any available"), On: f.With == ""}}
		for _, p := range who.all {
			id := strconv.FormatInt(p.ID, 10)
			f.People = append(f.People, owner.Option{Value: id, Text: p.Name, On: id == f.With})
		}
	}
	times, err := s.Bookings.ProviderTimes(r.Context(), svc, date, date.AddDate(0, 0, 1), moving)
	if err != nil {
		return f, err
	}
	for _, t := range who.times(times) {
		if t.Left == 0 || (moving != nil && who.chosen == nil && t.Start.Equal(moving.Start)) {
			continue
		}
		option := owner.BookTime{ID: strconv.FormatInt(t.SlotID, 10), Text: o.lang.Clock(t.Start.In(o.loc)), Part: public.Part(o.lang, t.Start.In(o.loc)), On: t.SlotID == in.time}
		if t.Capacity > 1 {
			option.Spots = spotsLeft(o.lang, t.Left)
		}
		f.Times = append(f.Times, option)
	}
	return f, nil
}

// chosenService returns the active services, and the one asked for (or the first).
func (s *Server) chosenService(r *http.Request, o owned) ([]store.Service, store.Service, error) {
	services, err := s.Queries.ListActiveServices(r.Context(), o.ID)
	if err != nil || len(services) == 0 {
		return nil, store.Service{}, err
	}
	id := parseID(r.FormValue("service"))
	i := max(slices.IndexFunc(services, func(x store.Service) bool { return x.ID == id }), 0)
	return services, services[i], nil
}

func (s *Server) showAddBooking(w http.ResponseWriter, r *http.Request, o owned, status int, in bookFormInput, change func(*owner.BookForm)) {
	services, svc, err := s.chosenService(r, o)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if len(services) == 0 {
		redirect(w, r, "/services/new")
		return
	}
	f, err := s.bookFormView(r, o, svc, nil, in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, x := range services {
		f.Services = append(f.Services, owner.Option{Value: strconv.FormatInt(x.ID, 10), Text: x.Name, On: x.ID == svc.ID})
	}
	if change != nil {
		change(&f)
	}
	s.render(w, r, status, owner.BookFormPage(f))
}

// addBookingPage: GET /bookings/new?service=1&date=2026-01-02&with=3
func (s *Server) addBookingPage(w http.ResponseWriter, r *http.Request, o owned) {
	s.showAddBooking(w, r, o, http.StatusOK, readBookForm(r), nil)
}

// addBooking: POST /bookings/new. Phone calls and walk-ins go through the
// same engine as online bookings.
func (s *Server) addBooking(w http.ResponseWriter, r *http.Request, o owned) {
	if !s.parseForm(w, r) {
		return
	}
	in := readBookForm(r)
	problems := map[string]string{}
	if in.time == 0 {
		problems["time"] = o.lang.T("Pick a time.")
	}
	if problem := nameProblem(o.lang, in.name); problem != "" {
		problems["name"] = problem
	}
	e164, err := phone.Parse(in.phone, phone.Region(o.Phone))
	if err != nil {
		problems["phone"] = o.lang.F("Enter a valid phone number, for example %s.", phone.Example(phone.Region(o.Phone)))
	}
	quantity, err := strconv.Atoi(in.quantity)
	if err != nil || quantity < 1 || quantity > 10000 {
		problems["quantity"] = o.lang.T("Enter how many people, like 2.")
	}
	_, svc, err := s.chosenService(r, o)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	slot, err := s.Queries.GetSlot(r.Context(), store.GetSlotParams{ID: in.time, ProviderID: o.ID})
	if err != nil && !isNoRows(err) {
		s.fail(w, r, err)
		return
	}
	if in.time != 0 && (err != nil || slot.ServiceID != svc.ID) {
		problems["time"] = o.lang.T("That time is no longer free. Pick another one.")
	}
	if len(problems) > 0 {
		s.showAddBooking(w, r, o, http.StatusUnprocessableEntity, in, func(f *owner.BookForm) { f.Errors, f.Alert = problems, o.lang.T("Please check the marked fields.") })
		return
	}
	who, err := s.whoDoes(r, svc, in.with)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	created, err := s.Bookings.Create(r.Context(), booking.CreateInput{
		ProviderID: o.ID, SlotID: slot.ID, AnyResource: who.chosen == nil, Quantity: quantity, IdempotencyKey: in.key,
		Customer: booking.CustomerInput{Name: in.name, Phone: e164}, Via: booking.ViaProvider, Actor: o.actor(),
	})
	if err == nil {
		redirect(w, r, fmt.Sprintf("/bookings/%d?done=added", created.Booking.ID))
		return
	}
	msg := ownerProblem(o.lang, err)
	if msg == "" {
		s.ownerError(w, r, err)
		return
	}
	s.showAddBooking(w, r, o, http.StatusUnprocessableEntity, in, func(f *owner.BookForm) { f.Alert = msg })
}

// moveBookingPage: GET /bookings/{booking}/move
func (s *Server) moveBookingPage(w http.ResponseWriter, r *http.Request, o owned) {
	if b, ok := s.ownBooking(w, r, o); ok {
		in := readBookForm(r)
		if !r.URL.Query().Has("date") {
			in.date = b.Start.In(o.loc).Format(dateFormat)
		}
		if !r.URL.Query().Has("with") {
			in.with = strconv.FormatInt(b.ResourceID, 10)
		}
		s.showMoveBooking(w, r, o, b, http.StatusOK, in, "")
	}
}

func (s *Server) showMoveBooking(w http.ResponseWriter, r *http.Request, o owned, b booking.Booking, status int, in bookFormInput, alert string) {
	if err := booking.CheckTransition(b.Status, booking.StatusCancelled, booking.ActorProvider, s.Clock.Now(), b.Start, 0); err != nil {
		s.showBooking(w, r, o, b, http.StatusUnprocessableEntity, ownerProblem(o.lang, err))
		return
	}
	svc, err := s.Queries.GetService(r.Context(), store.GetServiceParams{ID: b.ServiceID, ProviderID: o.ID})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	f, err := s.bookFormView(r, o, svc, &b, in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	f.Alert = alert
	s.render(w, r, status, owner.BookFormPage(f))
}

// moveBooking: POST /bookings/{booking}/move
func (s *Server) moveBooking(w http.ResponseWriter, r *http.Request, o owned) {
	if !s.parseForm(w, r) {
		return
	}
	b, ok := s.ownBooking(w, r, o)
	if !ok {
		return
	}
	in := readBookForm(r)
	if in.time == 0 {
		s.showMoveBooking(w, r, o, b, http.StatusUnprocessableEntity, in, o.lang.T("Pick a time first."))
		return
	}
	svc, err := s.Queries.GetService(r.Context(), store.GetServiceParams{ID: b.ServiceID, ProviderID: o.ID})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	who, err := s.whoDoes(r, svc, in.with)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	_, err = s.Bookings.Reschedule(r.Context(), booking.RescheduleInput{ProviderID: o.ID, BookingID: b.ID, NewSlotID: in.time, AnyResource: who.chosen == nil, Actor: o.actor()})
	if err == nil {
		redirect(w, r, fmt.Sprintf("/bookings/%d?done=moved", b.ID))
		return
	}
	if msg := ownerProblem(o.lang, err); msg != "" {
		s.showMoveBooking(w, r, o, b, http.StatusUnprocessableEntity, in, msg)
		return
	}
	s.ownerError(w, r, err)
}

// ---------- Cancelling a day or a session ----------

// cancelDayPage: GET /bookings/cancel-day?date=2026-01-02
func (s *Server) cancelDayPage(w http.ResponseWriter, r *http.Request, o owned) {
	date := s.dayFrom(o, r.URL.Query().Get("date"))
	if date.Before(s.today(o)) {
		redirect(w, r, dayURL(date))
		return
	}
	people, err := s.people(r, o)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	list, err := s.Bookings.Between(r.Context(), o.ID, date, date.AddDate(0, 0, 1))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	f := owner.CancelForm{
		Nav: o.nav("today"), Title: o.lang.F("Cancel %s?", s.dayWord(o, date)), Action: "/bookings/cancel-day", Button: o.lang.T("Cancel the day"), Back: dayURL(date), Date: date.Format(dateFormat),
		Text: o.lang.T("Cancels every booking that hasn't started, and stops new ones for the rest of the day. Then you get a list of customers to tell."),
	}
	if len(people) > 1 {
		f.People = []owner.Option{{Text: o.lang.T("Everyone, the whole business"), On: true}}
		for _, p := range people {
			f.People = append(f.People, owner.Option{Value: strconv.FormatInt(p.ID, 10), Text: p.Name})
		}
	}
	for _, b := range list {
		if b.Status == booking.StatusConfirmed && s.Clock.Now().Before(b.Start) {
			f.Rows = append(f.Rows, s.bookingRow(o, b, len(people) == 1))
		}
	}
	s.render(w, r, http.StatusOK, owner.CancelPage(f))
}

func (s *Server) cancelDay(w http.ResponseWriter, r *http.Request, o owned) {
	if !s.parseForm(w, r) {
		return
	}
	// Never guess the day here: a wrong one can't be undone.
	date, err := time.ParseInLocation(dateFormat, r.PostForm.Get("date"), o.loc)
	if err != nil {
		s.notFound(w, r)
		return
	}
	people, err := s.people(r, o)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	in := booking.CancelDayInput{ProviderID: o.ID, Start: date, End: date.AddDate(0, 0, 1), Actor: o.actor(), Reason: r.PostForm.Get("reason")}
	person := r.PostForm.Get("person")
	for _, p := range people {
		if person == "" || person == strconv.FormatInt(p.ID, 10) {
			in.ResourceIDs = append(in.ResourceIDs, p.ID)
		}
	}
	if _, err := s.Bookings.CancelDay(r.Context(), in); err != nil && !errors.Is(err, booking.ErrAlreadyStarted) {
		s.ownerError(w, r, err)
		return
	}
	redirect(w, r, "/bookings/calls?date="+date.Format(dateFormat))
}

// ownSession loads the session in the URL. On failure it has already
// written the response.
func (s *Server) ownSession(w http.ResponseWriter, r *http.Request, o owned) (store.Slot, store.Service, bool) {
	slot, err := s.Queries.GetSlot(r.Context(), store.GetSlotParams{ID: pathID(r, "slot"), ProviderID: o.ID})
	var svc store.Service
	if err == nil {
		svc, err = s.Queries.GetService(r.Context(), store.GetServiceParams{ID: slot.ServiceID, ProviderID: o.ID})
	}
	if isNoRows(err) {
		s.notFound(w, r)
		return slot, svc, false
	}
	if err != nil {
		s.fail(w, r, err)
	}
	return slot, svc, err == nil
}

// cancelSessionPage: GET /bookings/session/{slot}/cancel
func (s *Server) cancelSessionPage(w http.ResponseWriter, r *http.Request, o owned) {
	slot, svc, ok := s.ownSession(w, r, o)
	if !ok {
		return
	}
	list, err := s.Bookings.BookingsInSlots(r.Context(), o.ID, []int64{slot.ID})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	at := slot.StartTime.In(o.loc)
	f := owner.CancelForm{
		Nav: o.nav("today"), Title: o.lang.F("Cancel %s?", svc.Name), Text: o.lang.F("%s. Cancels every booking in it. Then you get a list of customers to tell.", o.lang.DateTime(at)),
		Action: r.URL.Path, Button: o.lang.T("Cancel the session"), Back: dayURL(at),
	}
	for _, b := range list {
		f.Rows = append(f.Rows, s.bookingRow(o, b, true))
	}
	s.render(w, r, http.StatusOK, owner.CancelPage(f))
}

func (s *Server) cancelSession(w http.ResponseWriter, r *http.Request, o owned) {
	if !s.parseForm(w, r) {
		return
	}
	slot, _, ok := s.ownSession(w, r, o)
	if !ok {
		return
	}
	_, err := s.Bookings.CancelSlot(r.Context(), booking.CancelSlotInput{ProviderID: o.ID, SlotID: slot.ID, Actor: o.actor(), Reason: r.PostForm.Get("reason")})
	if err != nil && ownerProblem(o.lang, err) == "" {
		s.ownerError(w, r, err)
		return
	}
	redirect(w, r, "/bookings/calls?date="+slot.StartTime.In(o.loc).Format(dateFormat))
}

// callsPage: GET /bookings/calls?date=2026-01-02, the customers of that day
// whose booking the business cancelled.
func (s *Server) callsPage(w http.ResponseWriter, r *http.Request, o owned) {
	date := s.dayFrom(o, r.URL.Query().Get("date"))
	s.contactPage(w, r, o, date, owner.ContactList{
		Title: o.lang.T("Tell your customers"), Back: dayURL(date), Empty: o.lang.T("No bookings were affected. Nobody to call."),
		Text: o.lang.T("Their bookings are cancelled. We don't send messages for you, so call or write to each one. The WhatsApp message is ready, with a link to book again."),
	}, func(b booking.Booking) bool {
		return b.Status == booking.StatusCancelled && b.CancelledBy == booking.ActorProvider
	})
}

// remindersPage: GET /bookings/reminders?date=2026-01-02, tomorrow by default.
func (s *Server) remindersPage(w http.ResponseWriter, r *http.Request, o owned) {
	date := s.today(o).AddDate(0, 0, 1)
	if d := r.URL.Query().Get("date"); d != "" {
		date = s.dayFrom(o, d)
	}
	s.contactPage(w, r, o, date, owner.ContactList{
		Title: o.lang.F("Reminders for %s", s.dayWord(o, date)), Back: "/dashboard", Reminders: true, Empty: o.lang.T("Nobody is booked that day."),
		Text: o.lang.T("Tap Remind: WhatsApp opens with the message ready, and you send it from your own phone."),
	}, func(b booking.Booking) bool {
		return b.Status == booking.StatusConfirmed && s.Clock.Now().Before(b.Start)
	})
}

func (s *Server) contactPage(w http.ResponseWriter, r *http.Request, o owned, date time.Time, l owner.ContactList, keep func(booking.Booking) bool) {
	list, err := s.Bookings.Between(r.Context(), o.ID, date, date.AddDate(0, 0, 1))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	hide, err := s.oneOnly(r.Context(), o)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	services, err := s.Queries.ListActiveServices(r.Context(), o.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	l.Nav = o.nav("today")
	for _, b := range list {
		if !keep(b) {
			continue
		}
		row := s.bookingRow(o, b, hide)
		if b.Status == booking.StatusCancelled && row.Phone != "" {
			row.WhatsApp = s.cancelledText(o, b, slices.ContainsFunc(services, func(x store.Service) bool { return x.ID == b.ServiceID }))
		}
		l.Rows = append(l.Rows, row)
	}
	s.render(w, r, http.StatusOK, owner.ContactPage(l))
}

// ---------- News ----------

func (s *Server) bell(w http.ResponseWriter, r *http.Request, o owned) {
	n, err := s.Queries.CountUnreadNews(r.Context(), o.ID)
	if err != nil {
		Logger(r.Context()).Error("bell failed", "error", err)
		w.WriteHeader(http.StatusNoContent) // it asks again soon; no message every 30 seconds
		return
	}
	s.render(w, r, http.StatusOK, owner.Bell(int(n)))
}

func (s *Server) newsPage(w http.ResponseWriter, r *http.Request, o owned) {
	rows, err := s.Queries.ListProviderNews(r.Context(), o.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p := owner.NewsPage{Nav: o.nav("news"), Push: s.ownerPush()}
	for i, n := range rows {
		if i == 0 {
			p.Newest = strconv.FormatInt(n.ID, 10)
		}
		text := map[string]string{"new_booking": "New booking from %s", "cancelled": "Cancelled by %s", "rescheduled": "Moved by %s"}[n.Kind]
		p.List = append(p.List, owner.News{
			Text: o.lang.F(text, n.CustomerName), Details: n.ServiceName + ", " + o.lang.DateTime(n.StartTime.In(o.loc)), At: o.lang.DateTime(n.CreatedAt.In(o.loc)),
			URL: fmt.Sprintf("/bookings/%d", *n.BookingID), New: n.ReadAt == nil,
		})
		p.Unread = p.Unread || n.ReadAt == nil
	}
	s.render(w, r, http.StatusOK, owner.NewsListPage(p))
}

func (s *Server) readNews(w http.ResponseWriter, r *http.Request, o owned) {
	if !s.parseForm(w, r) {
		return
	}
	if err := s.Queries.MarkNewsRead(r.Context(), store.MarkNewsReadParams{Now: s.Clock.Now(), ProviderID: o.ID, UpTo: parseID(r.PostForm.Get("newest"))}); err != nil {
		s.fail(w, r, err)
		return
	}
	redirect(w, r, "/dashboard/news")
}

// ---------- Export ----------

// exportBookings: GET /bookings/export.csv
func (s *Server) exportBookings(w http.ResponseWriter, r *http.Request, o owned) {
	const page = 1000
	first, err := s.Bookings.ExportPage(r.Context(), o.ID, 0, page)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="bookings-`+s.today(o).Format(dateFormat)+`.csv"`)
	_, _ = w.Write([]byte("\ufeff")) // Excel needs it to read the text as UTF-8
	out := csv.NewWriter(w)
	head := []string{"Date", "Time", "Service", "With", "Name", "Phone", "People", "Status", "Price each", "Currency", "Code", "Booked on"}
	for i := range head {
		head[i] = o.lang.T(head[i])
	}
	_ = out.Write(head)
	for list := first; len(list) > 0; {
		for _, b := range list {
			start, tel, price := b.Start.In(o.loc), "", ""
			if b.CustomerPhone != "" {
				tel = phone.Display(b.CustomerPhone)
			}
			if b.PriceMinor != nil {
				price = public.Money(i18n.English, b.PriceMinor, b.Currency)
				price = strings.TrimPrefix(price, b.Currency+" ")
			}
			_ = out.Write([]string{
				start.Format(dateFormat), start.Format("15:04"), csvText(b.ServiceName), csvText(b.ResourceName), csvText(b.CustomerName), tel,
				strconv.Itoa(b.Quantity), o.lang.T(ownerStatus[b.Status]), price, b.Currency, b.Code, b.CreatedAt.In(o.loc).Format(dateFormat),
			})
		}
		if len(list) < page {
			break
		}
		if list, err = s.Bookings.ExportPage(r.Context(), o.ID, list[len(list)-1].ID, page); err != nil {
			Logger(r.Context()).Error("export failed", "error", err)
			panic(http.ErrAbortHandler) // a broken download, never one that looks complete
		}
	}
	out.Flush()
}

// csvText stops a spreadsheet from running a customer's "name" as a formula.
func csvText(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}
