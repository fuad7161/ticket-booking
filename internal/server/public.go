package server

import (
	"cmp"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"bookingapp/internal/booking"
	businesses "bookingapp/internal/business"
	"bookingapp/internal/i18n"
	"bookingapp/internal/platform/phone"
	"bookingapp/internal/store"
	"bookingapp/web/components/public"
)

// The customer's side of the site: a business's page, picking a time and
// booking it. Managing a booking is in manage.go.

var slugFormat = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,48}[a-z0-9]$`)

const (
	dateFormat       = "2006-01-02"
	daysShown        = 14 // day buttons on the picker; the date field reaches the rest
	alternativeTimes = 4
	maxFormBytes     = 64 << 10
)

// business is a provider plus what its pages need.
type business struct {
	store.Provider
	loc  *time.Location
	lang i18n.Lang // of the visitor
	view public.Business
}

func newBusiness(l i18n.Lang, p store.Provider) (business, error) {
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		return business{}, fmt.Errorf("provider %d timezone: %w", p.ID, err)
	}
	return business{Provider: p, loc: loc, lang: l, view: public.Business{
		Name: p.Name, Slug: p.Slug, URL: "/" + p.Slug, Logo: logoURL(p),
		Phone: phone.Display(p.Phone), Tel: "tel:" + p.Phone,
		WhatsApp: public.WhatsApp(cmp.Or(p.Whatsapp, p.Phone), ""), Zone: public.Zone(l, p.Timezone),
		Email: p.Email, About: p.About, Address: p.Address, Directions: p.Directions, VisitNote: p.VisitNote,
		Map: mapURL(p), Pinned: p.MapLat != nil, Website: p.Website, WebsiteText: siteName(p.Website), Facebook: p.Facebook, Instagram: p.Instagram,
	}}, nil
}

// mapURL is the way to the spot chosen on the map, or the owner's own link, or
// a search for the address.
func mapURL(p store.Provider) string {
	if pin := businesses.Pin(p.MapLat, p.MapLng); pin != "" {
		return "https://www.google.com/maps/dir/?" + url.Values{"api": {"1"}, "destination": {pin}}.Encode()
	}
	if p.MapLink != "" || p.Address == "" {
		return p.MapLink
	}
	q := url.Values{"api": {"1"}, "query": {strings.Join(strings.Fields(p.Address), " ")}}
	return "https://www.google.com/maps/search/?" + q.Encode()
}

// siteName is how people write a web address: "example.com".
func siteName(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

// findBusiness loads the business in the URL. On failure it has already
// written the response.
func (s *Server) findBusiness(w http.ResponseWriter, r *http.Request) (business, bool) {
	slug := strings.ToLower(r.PathValue("slug"))
	if !slugFormat.MatchString(slug) {
		s.notFound(w, r)
		return business{}, false
	}
	p, err := s.Queries.GetProviderBySlug(r.Context(), slug)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && p.ArchivedAt != nil) {
		s.notFound(w, r)
		return business{}, false
	}
	if err != nil {
		s.fail(w, r, err)
		return business{}, false
	}
	b, err := newBusiness(lang(r), p)
	if err != nil {
		s.fail(w, r, err)
		return business{}, false
	}
	// With email on, a page opens once its owner confirmed their address.
	if s.Auth != nil && s.Auth.MailOn() {
		a, err := s.Queries.GetAccountByProvider(r.Context(), p.ID)
		if err != nil && !isNoRows(err) { // demo businesses have no account
			s.fail(w, r, err)
			return business{}, false
		}
		if err == nil && a.ConfirmedAt == nil {
			s.message(w, r, http.StatusNotFound, "This page isn't open yet",
				"The owner still has to confirm their email address. If this is your business, tap the link we emailed you.")
			return business{}, false
		}
	}
	return b, true
}

// findService loads the business and the active service in the URL.
func (s *Server) findService(w http.ResponseWriter, r *http.Request) (business, store.Service, bool) {
	b, ok := s.findBusiness(w, r)
	if !ok {
		return b, store.Service{}, false
	}
	if !s.open(b.Provider) {
		s.message(w, r, http.StatusNotFound, "Online booking is closed", "This business isn't taking online bookings right now. Please contact it directly.")
		return b, store.Service{}, false
	}
	id, err := strconv.ParseInt(r.PathValue("service"), 10, 64)
	if err != nil {
		s.notFound(w, r)
		return b, store.Service{}, false
	}
	svc, err := s.Queries.GetService(r.Context(), store.GetServiceParams{ID: id, ProviderID: b.ID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && svc.ArchivedAt != nil) {
		s.notFound(w, r)
		return b, svc, false
	}
	if err != nil {
		s.fail(w, r, err)
		return b, svc, false
	}
	return b, svc, true
}

func serviceInfo(b business, svc store.Service) public.ServiceInfo {
	info := public.ServiceInfo{
		URL:         fmt.Sprintf("/%s/services/%d", b.Slug, svc.ID),
		Name:        svc.Name,
		Description: svc.Description,
		Price:       public.Money(b.lang, svc.PriceMinor, b.Currency),
		PriceMinor:  svc.PriceMinor,
		Free:        public.Free(svc.PriceMinor),
		Duration:    public.Duration(b.lang, int(svc.DurationMinutes)),
		Button:      b.lang.T("Book this time"),
		ListButton:  b.lang.T("Book"),
	}
	if svc.Preset == "ticket" { // the preset only picks the words (PLAN.md §2)
		info.Button, info.ListButton = b.lang.T("Get tickets"), b.lang.T("Get tickets")
	}
	if svc.MaxPerBooking > 1 && !info.Free {
		info.Price = b.lang.F("%s each", info.Price)
	}
	return info
}

// businessPage: GET /{slug}
func (s *Server) businessPage(w http.ResponseWriter, r *http.Request) {
	b, ok := s.findBusiness(w, r)
	if !ok {
		return
	}
	b.view.Closed = !s.open(b.Provider)
	services, err := s.offers(r.Context(), b)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	others, err := s.together(r.Context(), b)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	b.view.Meta = s.businessMeta(b, services)
	s.render(w, r, http.StatusOK, public.BusinessPage(b.view, services, others))
}

// who is the people or places that do a service, and the one the customer
// prefers.
type who struct {
	all    []store.Resource
	chosen *store.Resource // nil: any available
}

// whoDoes reads the customer's choice from the "with" parameter. Without a
// (valid) choice it is "any available".
func (s *Server) whoDoes(r *http.Request, svc store.Service, with string) (who, error) {
	all, err := s.Queries.ListServiceResources(r.Context(), store.ListServiceResourcesParams{ProviderID: svc.ProviderID, ServiceID: svc.ID})
	out := who{all: all}
	if len(all) > 1 { // with one there is nothing to choose
		id := parseID(with)
		for i := range all {
			if all[i].ID == id {
				out.chosen = &all[i]
			}
		}
	}
	return out, err
}

// param is the choice as a form or URL value; empty for any.
func (p who) param() string {
	if p.chosen == nil {
		return ""
	}
	return strconv.FormatInt(p.chosen.ID, 10)
}

// times keeps the chosen person's times, or merges everyone's.
func (p who) times(all []booking.OpenTime) []booking.OpenTime {
	if p.chosen == nil {
		merged := booking.AnyOf(all)
		if len(p.all) < 2 { // nothing to count
			for i := range merged {
				merged[i].Choices = 0
			}
		}
		return merged
	}
	return booking.With(all, p.chosen.ID)
}

func pickerURL(page, date, with string) string {
	q := url.Values{}
	if date != "" {
		q.Set("date", date)
	}
	if with != "" {
		q.Set("with", with)
	}
	if len(q) == 0 {
		return page
	}
	return page + "?" + q.Encode()
}

// servicePage: GET /{slug}/services/{service}?date=2026-01-02
// An HTMX request (a tap on another day) gets only the picker.
func (s *Server) servicePage(w http.ResponseWriter, r *http.Request) {
	b, svc, ok := s.findService(w, r)
	if !ok {
		return
	}
	times, err := s.Bookings.OpenTimes(r.Context(), svc)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	who, err := s.whoDoes(r, svc, r.FormValue("with"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	info := serviceInfo(b, svc)
	p := s.picker(b, svc, who, times, info.URL, r.FormValue("date"))
	noStore(w)
	if isHTMX(r) {
		s.render(w, r, http.StatusOK, public.TimePicker(p))
		return
	}
	b.view.Meta = s.serviceMeta(b, info)
	s.render(w, r, http.StatusOK, public.ServicePage(b.view, info, p))
}

// picker groups times by local day and shows the chosen day, or the first
// day with free times when none (or nonsense) was asked for.
func (s *Server) picker(b business, svc store.Service, who who, times []booking.OpenTime, pageURL, date string) public.Picker {
	now := s.Clock.Now().In(b.loc)
	with, everyone := who.param(), times
	times = who.times(times)
	p := public.Picker{
		URL: pageURL, With: with, Zone: b.view.Zone,
		Min: now.Format(dateFormat),
		Max: now.AddDate(0, 0, int(svc.MaxAdvanceDays)).Format(dateFormat),
	}
	byDay := map[string][]booking.OpenTime{}
	var dayKeys []string // days with at least one free time, in order
	free := map[string]bool{}
	for _, t := range times {
		// A one-at-a-time service just hides what is taken; a class is
		// shown as full.
		if t.Left == 0 && t.Capacity == 1 {
			continue
		}
		k := t.Start.In(b.loc).Format(dateFormat)
		byDay[k] = append(byDay[k], t)
		if t.Left > 0 && !free[k] {
			free[k] = true
			dayKeys = append(dayKeys, k)
		}
	}
	if _, err := time.Parse(dateFormat, date); err != nil {
		date = p.Min
		if len(dayKeys) > 0 {
			date = dayKeys[0]
		}
	}
	p.Date, p.Free = date, strings.Join(dayKeys, " ")
	if len(who.all) > 1 {
		// "any" is spelled out: the move page starts on the booked person.
		p.Choices = append(p.Choices, public.Choice{ID: "with-any", Name: b.lang.T("Any available"), URL: pickerURL(pageURL, date, "any"), Selected: with == ""})
		for _, r := range who.all {
			id := strconv.FormatInt(r.ID, 10)
			p.Choices = append(p.Choices, public.Choice{ID: "with-" + id, Name: r.Name, URL: pickerURL(pageURL, date, id), Selected: with == id, None: !slices.ContainsFunc(everyone, func(t booking.OpenTime) bool {
				return t.ResourceID == r.ID && t.Left > 0 && t.Start.In(b.loc).Format(dateFormat) == date
			})})
		}
		if with == "" {
			with = "any"
		}
	}
	p.With = with
	chosen, _ := time.ParseInLocation(dateFormat, date, b.loc)
	p.DateText = b.lang.Date(chosen)

	day := func(k string) public.Day {
		d, _ := time.Parse(dateFormat, k)
		weekday := b.lang.ShortWeekday(d.Weekday())
		if k == p.Min {
			weekday = b.lang.T("Today")
		}
		return public.Day{
			ID: "day-" + k, URL: pickerURL(pageURL, k, with), Selected: k == date,
			Weekday: weekday, Number: b.lang.Int(d.Day()), Month: b.lang.ShortMonth(d.Month()), Full: b.lang.Date(d),
		}
	}
	// Show the first days, or start from the chosen day when it is later.
	from := 0
	for i, k := range dayKeys {
		if k == date && i >= daysShown {
			from = i
		}
		if k > date && !free[date] && p.NextDay == nil {
			next := day(k)
			p.NextDay = &next
		}
	}
	for _, k := range dayKeys[from:min(from+daysShown, len(dayKeys))] {
		p.Days = append(p.Days, day(k))
	}
	for _, t := range byDay[date] {
		p.Times = append(p.Times, timeOption(b, t, pageURL, who.param(), false))
	}
	return p
}

func timeOption(b business, t booking.OpenTime, serviceURL, with string, withDate bool) public.TimeOption {
	id := strconv.FormatInt(t.SlotID, 10)
	o := public.TimeOption{ID: id, URL: serviceURL + "/book?time=" + id, Full: t.Left == 0}
	if with != "" {
		o.URL += "&with=" + with
	}
	local := t.Start.In(b.loc)
	o.Text, o.Part = b.lang.Clock(local), public.Part(b.lang, local)
	if withDate {
		o.Text = b.lang.DateTime(local)
	}
	switch {
	case t.Capacity > 1:
		o.Spots = spotsLeft(b.lang, t.Left)
	case t.Choices > 0:
		o.Spots = b.lang.F("%d free", t.Choices)
	}
	return o
}

func spotsLeft(l i18n.Lang, n int) string {
	switch n {
	case 0:
		return l.T("Full")
	case 1:
		return l.T("1 spot left")
	}
	return l.F("%d spots left", n)
}

// bookPage: GET /{slug}/services/{service}/book?time=ID
func (s *Server) bookPage(w http.ResponseWriter, r *http.Request) {
	b, svc, ok := s.findService(w, r)
	if !ok {
		return
	}
	in := bookInput{timeID: parseID(r.FormValue("time")), with: r.FormValue("with"), key: rand.Text(), qty: 1}
	form, err := s.bookForm(r, b, svc, in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	noStore(w) // Back must give a fresh form with a new key
	s.render(w, r, http.StatusOK, public.BookPage(form))
}

// bookInput is what the customer sent (or the defaults of a new form).
type bookInput struct {
	timeID int64
	with   string // person or place ID; anything else means any
	key    string
	name   string
	phone  string
	qty    int
}

// bookForm builds the form for the chosen time. When that time can't be
// booked (any more), the form offers the nearest free times instead and
// keeps everything the customer typed.
func (s *Server) bookForm(r *http.Request, b business, svc store.Service, in bookInput) (public.BookForm, error) {
	info := serviceInfo(b, svc)
	f := public.BookForm{
		Business: b.view, Service: info, Action: info.URL + "/book", Back: info.URL,
		Key: in.key, Name: in.name, Phone: in.phone, Qty: max(in.qty, 1), MaxQty: int(svc.MaxPerBooking),
	}
	times, err := s.Bookings.OpenTimes(r.Context(), svc)
	if err != nil {
		return f, err
	}
	who, err := s.whoDoes(r, svc, in.with)
	if err != nil {
		return f, err
	}
	times = who.times(times)
	f.With = who.param()
	if who.chosen != nil {
		f.WithName = who.chosen.Name
	}

	target := s.Clock.Now()
	if in.timeID > 0 {
		slot, err := s.Queries.GetSlot(r.Context(), store.GetSlotParams{ID: in.timeID, ProviderID: b.ID})
		if err == nil && slot.ServiceID == svc.ID {
			target = slot.StartTime
		} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return f, err
		} else {
			in.timeID = 0
		}
	}
	for _, t := range times {
		// By start time, not ID: with "any available" it doesn't matter
		// whose time it was.
		if in.timeID > 0 && t.Start.Equal(target) && t.Left > 0 {
			local := t.Start.In(b.loc)
			f.TimeID = strconv.FormatInt(t.SlotID, 10)
			f.When, f.Date, f.Time = b.lang.DateTime(local), b.lang.DayMonth(local), b.lang.Clock(local)
			f.Back = pickerURL(info.URL, local.Format(dateFormat), f.With)
			f.MaxQty = min(f.MaxQty, t.Left)
			f.Qty = min(f.Qty, f.MaxQty)
			if t.Capacity > 1 {
				f.Spots = spotsLeft(b.lang, t.Left)
			}
			return f, nil
		}
	}

	// The time is gone. Look for others around it.
	f.Alert = b.lang.T(timeGone)
	f.Qty = min(f.Qty, f.MaxQty)
	s.offerAlternatives(&f, b, times, target)
	return f, nil
}

const timeGone = "That time isn't available any more."

func (s *Server) offerAlternatives(f *public.BookForm, b business, times []booking.OpenTime, target time.Time) {
	near := booking.Nearest(times, target, f.Qty, alternativeTimes)
	if len(near) == 0 && f.WithName != "" {
		f.Alert += " " + b.lang.F("%s has no other free times right now.", f.WithName)
		return
	}
	if len(near) == 0 {
		f.Alert += " " + b.lang.T("There are no other free times right now.")
		return
	}
	f.Alert += " " + b.lang.T("Here are the nearest free times:")
	for _, t := range near {
		f.Alternatives = append(f.Alternatives, timeOption(b, t, f.Service.URL, f.With, true))
	}
}

// book: POST /{slug}/services/{service}/book
func (s *Server) book(w http.ResponseWriter, r *http.Request) {
	b, svc, ok := s.findService(w, r)
	if !ok || !s.parseForm(w, r) {
		return
	}
	in := bookInput{
		timeID: parseID(r.PostFormValue("time")),
		with:   r.PostFormValue("with"),
		key:    r.PostFormValue("key"),
		name:   strings.TrimSpace(r.PostFormValue("name")),
		phone:  strings.TrimSpace(r.PostFormValue("phone")),
		qty:    1,
	}
	if q := r.PostFormValue("quantity"); q != "" {
		in.qty, _ = strconv.Atoi(q)
	}
	if len(in.key) < 16 || len(in.key) > 100 {
		in.key = rand.Text()
	}
	noStore(w)

	// invalid shows the form again with everything the customer typed.
	invalid := func(change func(*public.BookForm)) {
		f, err := s.bookForm(r, b, svc, in)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		change(&f)
		s.formError(w, r, public.BookCard(f), public.BookPage(f))
	}

	if r.PostFormValue("website") != "" || !s.bookByIP.take(s.clientIP(r)) {
		invalid(func(f *public.BookForm) { f.Alert = b.lang.T(tooManyTries) })
		return
	}
	nameErr, phoneErr := nameProblem(b.lang, in.name), ""
	if in.name == "" {
		nameErr = b.lang.T("Enter your name.")
	}
	e164, err := phone.Parse(in.phone, phone.Region(b.Phone))
	if err != nil {
		phoneErr = b.lang.F("Enter a valid phone number, for example %s.", phone.Example(phone.Region(b.Phone)))
	}
	if nameErr != "" || phoneErr != "" {
		invalid(func(f *public.BookForm) { f.NameError, f.PhoneError = nameErr, phoneErr })
		return
	}
	if in.qty < 1 {
		in.qty = 1
		invalid(func(f *public.BookForm) { f.Alert = b.lang.T("Choose how many you need.") })
		return
	}

	if !s.bookByPhone.take(fmt.Sprintf("%d %s", b.ID, e164)) {
		invalid(func(f *public.BookForm) { f.Alert = b.lang.T(tooManyTries) })
		return
	}

	// The time must belong to the service on this page.
	slot, err := s.Queries.GetSlot(r.Context(), store.GetSlotParams{ID: in.timeID, ProviderID: b.ID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && slot.ServiceID != svc.ID) {
		in.timeID = 0
		invalid(func(*public.BookForm) {})
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}

	who, err := s.whoDoes(r, svc, in.with)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	created, err := s.Bookings.Create(r.Context(), booking.CreateInput{
		ProviderID: b.ID, SlotID: slot.ID, AnyResource: who.chosen == nil, Quantity: in.qty,
		Customer:       booking.CustomerInput{Name: in.name, Phone: e164},
		IdempotencyKey: in.key, Via: booking.ViaOnline,
	})
	if err == nil {
		redirect(w, r, managePath(created.ManageToken)+"?new=1")
		return
	}

	var few *booking.TooFewSpotsError
	switch {
	case errors.As(err, &few):
		in.qty = few.Left
		invalid(func(f *public.BookForm) {
			if !f.Gone() {
				f.Alert = b.lang.F("Only %s. Want to book %d?", spotsLeft(b.lang, few.Left), few.Left)
			}
		})
	case errors.Is(err, booking.ErrTooMany):
		in.qty = int(svc.MaxPerBooking)
		invalid(func(f *public.BookForm) {
			if !f.Gone() {
				f.Alert = b.lang.F("You can book up to %d at a time.", svc.MaxPerBooking)
			}
		})
	case errors.Is(err, booking.ErrTooManyUpcoming):
		invalid(func(f *public.BookForm) {
			f.Alert = b.lang.F("This phone number already has the most upcoming bookings %s allows. Cancel one first, or contact them below.", b.Name)
		})
	case errors.Is(err, booking.ErrPhoneBlocked):
		invalid(func(f *public.BookForm) {
			f.Alert = b.lang.F("This phone number can't book online. Please contact %s below.", b.Name)
		})
	default:
		msg := timeProblem(b.lang, err, svc)
		if msg == "" {
			s.fail(w, r, err)
			return
		}
		invalid(func(f *public.BookForm) {
			if f.Gone() {
				f.Alert = strings.Replace(f.Alert, b.lang.T(timeGone), msg, 1)
				return
			}
			// Free again since we tried: let them press the button once more.
			f.Alert = b.lang.T("That didn't go through. Please try again.")
		})
	}
}

// nameProblem checks a customer's name.
func nameProblem(l i18n.Lang, name string) string {
	switch {
	case name == "":
		return l.T("Enter a name.")
	case utf8.RuneCountInString(name) > 100 || !utf8.ValidString(name) || strings.ContainsRune(name, 0):
		return l.T("Enter a shorter name (up to 100 letters).")
	}
	return ""
}

// timeProblem says why a time can't be taken, or "" for other errors.
func timeProblem(l i18n.Lang, err error, svc store.Service) string {
	switch {
	case errors.Is(err, booking.ErrSlotFull), errors.Is(err, booking.ErrTimeTaken):
		return l.T("Sorry, that time was just taken.")
	case errors.Is(err, booking.ErrTooFewSpots):
		return l.T("Sorry, that time doesn't have enough spots left.")
	case errors.Is(err, booking.ErrSlotUnavailable), errors.Is(err, booking.ErrNotFound):
		return l.T("That time is no longer offered.")
	case errors.Is(err, booking.ErrTooLate):
		if svc.MinNoticeMinutes == 0 {
			return l.T("That time has already started.")
		}
		return l.F("Bookings for that time closed %s before the start.", public.Notice(l, int(svc.MinNoticeMinutes)))
	case errors.Is(err, booking.ErrTooEarly):
		return l.F("Bookings open %d days ahead.", svc.MaxAdvanceDays)
	}
	return ""
}

func parseID(v string) int64 {
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return 0
	}
	return id
}
