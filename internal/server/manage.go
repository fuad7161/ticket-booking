package server

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"rsc.io/qr"

	"bookingapp/internal/booking"
	"bookingapp/internal/i18n"
	"bookingapp/internal/platform/phone"
	"bookingapp/internal/store"
	"bookingapp/web/components/public"
)

// Managing a booking: the secret link /b/{token}, "Find my booking" and
// "My bookings".

const maxSaved = 20 // bookings one phone can ask about at once

func managePath(token string) string { return "/b/" + token }

func (s *Server) manageLink(token string) string {
	return s.Config.BaseURL.JoinPath("b", token).String()
}

// managed is the booking behind a secret link.
type managed struct {
	booking.Booking
	token string
	biz   business
	svc   store.Service
}

// findManaged loads the booking in the URL. The secret link is the
// customer's only key, so these pages are never cached or indexed and never
// sent to other sites as a referrer.
func (s *Server) findManaged(w http.ResponseWriter, r *http.Request) (managed, bool) {
	noStore(w)
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Referrer-Policy", "same-origin")

	m := managed{token: r.PathValue("token")}
	var err error
	if m.Booking, err = s.Bookings.FindByManageToken(r.Context(), m.token); err != nil {
		switch {
		case !errors.Is(err, booking.ErrNotFound):
			s.fail(w, r, err)
		case !s.badLinkByIP.take(s.clientIP(r)):
			s.message(w, r, http.StatusTooManyRequests, "Please wait", tooManyTries)
		default:
			s.notFound(w, r)
		}
		return m, false
	}
	p, err := s.Queries.GetProvider(r.Context(), m.ProviderID)
	if err == nil {
		m.biz, err = newBusiness(lang(r), p)
	}
	if err == nil {
		m.svc, err = s.Queries.GetService(r.Context(), store.GetServiceParams{ID: m.ServiceID, ProviderID: m.ProviderID})
	}
	if err == nil {
		// Naming the person or place only helps when there are several.
		var all []store.Resource
		all, err = s.Queries.ListResources(r.Context(), m.ProviderID)
		if len(all) == 1 {
			m.ResourceName = ""
		}
	}
	if err != nil {
		s.fail(w, r, err)
		return m, false
	}
	return m, true
}

func (m managed) when() string { return m.biz.lang.DateTime(m.Start.In(m.biz.loc)) }

// managePage: GET /b/{token}
func (s *Server) managePage(w http.ResponseWriter, r *http.Request) {
	m, ok := s.findManaged(w, r)
	if !ok {
		return
	}
	updates, err := s.Bookings.CustomerUpdates(r.Context(), m.ProviderID, m.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	link := s.manageLink(m.token)
	v := public.Manage{
		Business: m.biz.view,
		Service:  m.ServiceName, With: m.ResourceName, When: m.when(), Quantity: m.Quantity, Total: total(m.biz.lang, m.Booking), Free: public.Free(m.PriceMinor),
		Date: m.biz.lang.DayMonth(m.Start.In(m.biz.loc)), Time: m.biz.lang.Clock(m.Start.In(m.biz.loc)),
		Name: m.CustomerName, Code: public.Code(m.Code),
		StatusKind: string(m.Status), Status: m.biz.lang.T(statusText(m.Status)),
		Link: link, Token: m.token, StartUnix: strconv.FormatInt(m.Start.Unix(), 10),
		CancelURL: managePath(m.token) + "/cancel",
	}
	about := m.ServiceName + ", " + v.When
	v.Business.WhatsApp = public.WhatsApp(m.biz.Phone, m.biz.lang.F("Hi, about my booking %s (%s):", v.Code, about)+" ")
	for _, u := range updates {
		v.Updates = append(v.Updates, updateView(m.biz, u))
	}
	if m.svc.ArchivedAt == nil && m.biz.ArchivedAt == nil {
		v.RebookURL = serviceInfo(m.biz, m.svc).URL
	}

	if m.Status == booking.StatusConfirmed {
		v.Upcoming = s.Clock.Now().Before(m.Start)
		v.New = v.Upcoming && r.FormValue("new") == "1"
		switch err := s.Bookings.CustomerCanChange(m.Booking, m.svc); {
		case err == nil:
			v.CanCancel = true
			if v.RebookURL != "" {
				v.MoveURL = managePath(m.token) + "/move"
			}
		case errors.Is(err, booking.ErrCancelClosed):
			v.ChangeNote = m.biz.lang.F("Online changes closed %s before the start. Please contact %s at %s.",
				public.Notice(m.biz.lang, int(m.svc.CancelCutoffMinutes)), m.biz.Name, m.biz.view.Phone)
		case errors.Is(err, booking.ErrAlreadyStarted):
			v.ChangeNote = m.biz.lang.T("This booking has already started, so it can't be changed online.")
		}
	}
	if v.Upcoming {
		v.CalendarURL = managePath(m.token) + "/calendar.ics"
		v.GoogleURL = googleCalendarURL(m.biz.lang, m.Booking, m.biz.view, link)
		v.WhatsAppSelf = public.WhatsApp("", eventTitle(m.biz.lang, m.Booking, m.biz.view)+"\n"+v.When+" ("+m.biz.view.Zone+")\n"+m.biz.lang.F("Booking code: %s", v.Code)+"\n"+link)
		if s.Push != nil {
			v.PushKey, v.PushURL = s.Config.VAPIDPublicKey, managePath(m.token)+"/push"
		}
		if m.svc.Preset == "ticket" {
			if v.QR, v.QRSize, err = qrPath(m.Code, qr.M); err != nil {
				s.fail(w, r, err)
				return
			}
		}
	}
	s.render(w, r, http.StatusOK, public.ManagePage(v))
}

func total(l i18n.Lang, b booking.Booking) string {
	if b.PriceMinor == nil || b.Quantity == 1 {
		return public.Money(l, b.PriceMinor, b.Currency)
	}
	sum := *b.PriceMinor * int64(b.Quantity)
	return public.Money(l, &sum, b.Currency)
}

func statusText(st booking.Status) string {
	switch st {
	case booking.StatusCancelled:
		return "Cancelled"
	case booking.StatusAttended:
		return "Attended"
	case booking.StatusNoShow:
		return "Missed"
	}
	return "Confirmed"
}

func updateView(b business, u booking.Update) public.UpdateView {
	v := public.UpdateView{Message: u.Message, At: b.lang.DateTime(u.At.In(b.loc))}
	switch u.Kind {
	case "cancelled":
		v.Text = b.lang.F("%s cancelled this booking", b.Name)
	case "rescheduled":
		v.Text = b.lang.F("%s moved this booking to a new time", b.Name)
	case "reminder":
		v.Text = b.lang.F("Reminder from %s", b.Name)
	default:
		v.Text = b.lang.F("Message from %s", b.Name)
	}
	return v
}

// qrPath draws a QR code: one SVG path on a size×size grid. For a booking it
// holds only the code (never the secret link), because it is shown to be
// scanned at the door.
func qrPath(text string, level qr.Level) (string, int, error) {
	c, err := qr.Encode(text, level)
	if err != nil {
		return "", 0, err
	}
	var sb strings.Builder
	for y := range c.Size {
		for x := range c.Size {
			if c.Black(x, y) {
				fmt.Fprintf(&sb, "M%d %dh1v1h-1z", x, y)
			}
		}
	}
	return sb.String(), c.Size, nil
}

// calendar: GET /b/{token}/calendar.ics
func (s *Server) calendar(w http.ResponseWriter, r *http.Request) {
	m, ok := s.findManaged(w, r)
	if !ok {
		return
	}
	if m.Status != booking.StatusConfirmed {
		s.notFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="booking-`+m.Code+`.ics"`)
	_, _ = w.Write([]byte(calendarFile(m.biz.lang, m.Booking, m.biz.view, s.manageLink(m.token), s.Clock.Now())))
}

// cancel: POST /b/{token}/cancel
func (s *Server) cancel(w http.ResponseWriter, r *http.Request) {
	m, ok := s.findManaged(w, r)
	if !ok {
		return
	}
	if !s.changeByIP.take(s.clientIP(r)) {
		s.message(w, r, http.StatusTooManyRequests, "Please wait", tooManyTries)
		return
	}
	_, err := s.Bookings.Cancel(r.Context(), booking.CancelInput{
		ProviderID: m.ProviderID, BookingID: m.ID, Actor: booking.Customer,
	})
	if err != nil && !notChangeable(err) {
		s.fail(w, r, err)
		return
	}
	// The page shows the result: cancelled, or why it can't be.
	redirect(w, r, managePath(m.token))
}

// notChangeable: the booking itself can't be changed (any more). The manage
// page explains why.
func notChangeable(err error) bool {
	return errors.Is(err, booking.ErrCancelClosed) || errors.Is(err, booking.ErrAlreadyStarted) ||
		errors.Is(err, booking.ErrInvalidTransition)
}

// movePage: GET /b/{token}/move?date=2026-01-02
func (s *Server) movePage(w http.ResponseWriter, r *http.Request) {
	m, ok := s.findManaged(w, r)
	if !ok {
		return
	}
	if m.svc.ArchivedAt != nil || m.biz.ArchivedAt != nil || s.Bookings.CustomerCanChange(m.Booking, m.svc) != nil {
		redirect(w, r, managePath(m.token))
		return
	}
	s.renderMove(w, r, m, "")
}

func (s *Server) renderMove(w http.ResponseWriter, r *http.Request, m managed, alert string) {
	times, err := s.Bookings.MoveTimes(r.Context(), m.svc, m.Booking)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	page := managePath(m.token) + "/move"
	// Start with whoever is booked now, unless the customer chose otherwise.
	with := r.FormValue("with")
	if with == "" {
		with = strconv.FormatInt(m.ResourceID, 10)
	}
	who, err := s.whoDoes(r, m.svc, with)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if who.chosen == nil {
		// Same time with someone else is no move for "any available".
		times = slices.DeleteFunc(times, func(t booking.OpenTime) bool { return t.Start.Equal(m.Start) })
	}
	date := r.FormValue("date")
	if date == "" { // start on the booking's own day, if it has other times
		day := m.Start.In(m.biz.loc).Format(dateFormat)
		if slices.ContainsFunc(who.times(times), func(t booking.OpenTime) bool { return t.Start.In(m.biz.loc).Format(dateFormat) == day }) {
			date = day
		}
	}
	p := s.picker(m.biz, m.svc, who, times, page, date)
	p.Move = &public.Move{Action: page, Back: managePath(m.token), Now: m.when(), Alert: alert}
	full := public.MovePage(m.biz.view, m.ServiceName, p)
	switch {
	case alert != "":
		s.formError(w, r, public.TimePicker(p), full)
	case isHTMX(r):
		s.render(w, r, http.StatusOK, public.TimePicker(p))
	default:
		s.render(w, r, http.StatusOK, full)
	}
}

// move: POST /b/{token}/move
func (s *Server) move(w http.ResponseWriter, r *http.Request) {
	m, ok := s.findManaged(w, r)
	if !ok || !s.parseForm(w, r) {
		return
	}
	if !s.changeByIP.take(s.clientIP(r)) {
		s.message(w, r, http.StatusTooManyRequests, "Please wait", tooManyTries)
		return
	}
	id := parseID(r.PostFormValue("time"))
	if id == 0 {
		s.renderMove(w, r, m, m.biz.lang.T("Pick a new time first."))
		return
	}
	who, err := s.whoDoes(r, m.svc, r.PostFormValue("with"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	_, err = s.Bookings.Reschedule(r.Context(), booking.RescheduleInput{
		ProviderID: m.ProviderID, BookingID: m.ID, NewSlotID: id, AnyResource: who.chosen == nil, Actor: booking.Customer,
	})
	if err == nil || errors.Is(err, booking.ErrSameSlot) || notChangeable(err) {
		redirect(w, r, managePath(m.token))
		return
	}
	msg := timeProblem(m.biz.lang, err, m.svc)
	if errors.Is(err, booking.ErrDifferentService) {
		msg = m.biz.lang.T("That time is no longer offered.")
	}
	if msg == "" {
		s.fail(w, r, err)
		return
	}
	s.renderMove(w, r, m, msg+" "+m.biz.lang.T("Your booking hasn't changed. Please pick another time."))
}

// findPage: GET /{slug}/find
func (s *Server) findPage(w http.ResponseWriter, r *http.Request) {
	if b, ok := s.findBusiness(w, r); ok {
		s.render(w, r, http.StatusOK, public.FindPage(public.FindForm{Business: b.view}))
	}
}

// find: POST /{slug}/find. Phone + booking code opens the manage page.
// Failed tries are limited per phone number (nobody can guess codes for it)
// and per visitor.
func (s *Server) find(w http.ResponseWriter, r *http.Request) {
	b, ok := s.findBusiness(w, r)
	if !ok || !s.parseForm(w, r) {
		return
	}
	noStore(w)
	f := public.FindForm{
		Business: b.view,
		Phone:    strings.TrimSpace(r.PostFormValue("phone")),
		Code:     strings.TrimSpace(r.PostFormValue("code")),
	}
	show := func(status int, alert string) {
		f.Alert = alert
		s.render(w, r, status, public.FindPage(f))
	}
	e164, err := phone.Parse(f.Phone, phone.Region(b.Phone))
	if err != nil || f.Code == "" {
		show(http.StatusUnprocessableEntity, b.lang.T("Enter the phone number you booked with and your booking code."))
		return
	}

	byPhone, byIP := fmt.Sprintf("%d %s", b.ID, e164), s.clientIP(r)
	if !s.findByIP.take(byIP) {
		show(http.StatusTooManyRequests, b.lang.F("Too many tries. Please wait 15 minutes, or contact %s.", b.Name))
		return
	}
	if !s.findByPhone.take(byPhone) {
		show(http.StatusTooManyRequests, b.lang.F("Too many tries. Please wait 15 minutes, or contact %s.", b.Name))
		return
	}
	bk, err := s.Bookings.FindByCode(r.Context(), b.ID, f.Code)
	if errors.Is(err, booking.ErrNotFound) || (err == nil && bk.CustomerPhone != e164) {
		show(http.StatusUnprocessableEntity, b.lang.T("We couldn't find a booking with that phone number and code. Check both and try again."))
		return
	}
	var token string
	if err == nil {
		token, err = s.Bookings.ManageToken(r.Context(), b.ID, bk.ID)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.findByIP.refund(byIP)
	s.findByPhone.refund(byPhone)
	redirect(w, r, managePath(token))
}

// myBookings: POST /{slug}/my-bookings. The phone sends the secret tokens it
// has saved (in the body, so they stay out of logs) and gets the current
// state of those bookings.
func (s *Server) myBookings(w http.ResponseWriter, r *http.Request) {
	b, ok := s.findBusiness(w, r)
	if !ok || !s.parseForm(w, r) {
		return
	}
	noStore(w)
	tokens := r.PostForm["token"]
	var list []public.SavedBooking
	for _, token := range tokens[:min(len(tokens), maxSaved)] {
		bk, err := s.Bookings.FindByManageToken(r.Context(), token)
		if errors.Is(err, booking.ErrNotFound) || (err == nil && bk.ProviderID != b.ID) {
			continue
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		list = append(list, public.SavedBooking{
			URL: managePath(token), Service: bk.ServiceName, When: b.lang.DateTime(bk.Start.In(b.loc)),
			Status: b.lang.T(statusText(bk.Status)), StatusKind: string(bk.Status),
		})
	}
	s.render(w, r, http.StatusOK, public.MyBookings(list))
}
