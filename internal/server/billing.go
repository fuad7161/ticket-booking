package server

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"bookingapp/internal/billing"
	businesses "bookingapp/internal/business"
	"bookingapp/internal/i18n"
	"bookingapp/internal/store"
	"bookingapp/web/components/owner"
	"bookingapp/web/components/public"
)

// An owner's businesses and what they pay for each. The rules are in
// internal/billing.

const (
	billingURL = "/business/subscription"
	addURL     = "/businesses/new"
)

// open reports whether customers can book: the subscription isn't over.
func (s *Server) open(p store.Provider) bool { return !s.Billing.On() || s.Billing.Check(p).Open }

// whileOpen is for what a business can't do until it is paid for. Bookings
// that were made before can still be seen, moved and cancelled.
func (s *Server) whileOpen(next func(http.ResponseWriter, *http.Request, owned)) func(http.ResponseWriter, *http.Request, owned) {
	return func(w http.ResponseWriter, r *http.Request, o owned) {
		if !s.open(o.Provider) {
			redirect(w, r, billingURL)
			return
		}
		next(w, r, o)
	}
}

// monthly is what one business costs; empty: nobody pays.
func (s *Server) monthly(l i18n.Lang) string {
	if !s.Billing.On() {
		return ""
	}
	return public.Money(l, &s.Billing.Price, billing.Currency)
}

// planText is one line about a business's subscription; empty: it never pays.
func (s *Server) planText(l i18n.Lang, p store.Provider, loc *time.Location) string {
	if !s.Billing.On() || p.Plan == billing.None {
		return ""
	}
	st := s.Billing.Check(p)
	day := func(t time.Time) string { return l.PlainDate(t.In(loc)) }
	switch {
	case st.Until.IsZero():
		return l.T("Closed until you pay")
	case !st.Open:
		return l.F("Ended on %s. The page is closed.", day(st.Until))
	case st.Late:
		return l.F("Ended on %s. The page closes on %s.", day(st.Until), day(st.CloseAt))
	case st.Trial:
		return l.F("Free until %s", day(st.Until))
	}
	return l.F("Paid until %s", day(st.Until))
}

// payNext asks the owner to pay when it is time to; nil: nothing to do. It
// says nothing while a payment for an open page is being checked.
func (s *Server) payNext(r *http.Request, o owned) (*owner.Next, error) {
	if !s.Billing.On() {
		return nil, nil
	}
	st := s.Billing.Check(o.Provider)
	if !st.Due {
		return nil, nil
	}
	payments, err := s.Queries.ListSubscriptionPayments(r.Context(), o.ID)
	if err != nil {
		return nil, err
	}
	waiting := len(payments) > 0 && payments[0].Status == billing.Pending
	n := &owner.Next{URL: billingURL}
	switch {
	case waiting && st.Open:
		return nil, nil
	case waiting:
		n.Title, n.Text = o.lang.T("We're checking your payment"), o.lang.T("Your page opens for customers after that.")
	case !st.Open:
		n.Title, n.Text = o.lang.T("Pay to open your page"), o.lang.T("Customers can't book until then.")
	default:
		n.Title, n.Text = s.planText(o.lang, o.Provider, o.loc), o.lang.T("Pay now to keep your page open.")
	}
	return n, nil
}

// subscriptionPage: GET /business/subscription
func (s *Server) subscriptionPage(w http.ResponseWriter, r *http.Request, o owned) {
	s.showSubscription(w, r, o, http.StatusOK, owner.Subscription{Months: 1, Fresh: r.URL.Query().Has("new")})
}

func (s *Server) showSubscription(w http.ResponseWriter, r *http.Request, o owned, status int, f owner.Subscription) {
	if !s.Billing.On() {
		s.notFound(w, r)
		return
	}
	payments, err := s.Queries.ListSubscriptionPayments(r.Context(), o.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	f.Nav, f.Status, f.Open = o.nav("billing"), s.planText(o.lang, o.Provider, o.loc), s.open(o.Provider)
	f.Price, f.PayTo = s.monthly(o.lang), s.Billing.PayTo
	f.Free = o.Plan == billing.None
	for _, n := range billing.Months {
		total := s.Billing.Price * int64(n)
		label := o.lang.F("%d months", n)
		if n == 1 {
			label = o.lang.T("1 month")
		}
		f.Options = append(f.Options, owner.Option{Value: strconv.Itoa(n), Text: label + " · " + public.Money(o.lang, &total, billing.Currency), On: n == f.Months})
	}
	for i, p := range payments {
		line := owner.PaymentLine{
			Reference: p.Reference, Amount: public.Money(o.lang, &p.AmountMinor, p.Currency), At: o.lang.PlainDate(p.CreatedAt.In(o.loc)),
		}
		switch p.Status {
		case billing.Pending:
			line.Status, f.Waiting = o.lang.T("Being checked"), p.Reference
		case billing.Rejected:
			line.Status = o.lang.T("Not found")
			if i == 0 {
				f.Refused = p.Reference
			}
		default:
			line.Status = o.lang.T("Paid")
		}
		f.Payments = append(f.Payments, line)
	}
	s.render(w, r, status, owner.SubscriptionPage(f))
}

// paySubscription: POST /business/subscription
func (s *Server) paySubscription(w http.ResponseWriter, r *http.Request, o owned) {
	if !s.parseForm(w, r) {
		return
	}
	if !s.Billing.On() || o.Plan == billing.None {
		s.notFound(w, r)
		return
	}
	f := owner.Subscription{Months: number(r, "months"), Reference: r.PostForm.Get("reference"), Errors: map[string]string{}}
	err := s.Billing.Submit(r.Context(), o.ID, f.Months, f.Reference)
	switch {
	case errors.Is(err, billing.ErrMonths):
		f.Errors["months"] = o.lang.T("Choose how long to pay for.")
	case errors.Is(err, billing.ErrReference):
		f.Errors["reference"] = o.lang.T("Enter the transaction ID from the bKash or Nagad message. It has letters and numbers, like 9BC4XK72LM.")
	case errors.Is(err, billing.ErrUsed):
		f.Errors["reference"] = o.lang.T("That transaction ID was used already. Check it for typos.")
	case errors.Is(err, billing.ErrPending): // the page shows which one
	case err != nil:
		s.fail(w, r, err)
		return
	default:
		redirect(w, r, billingURL)
		return
	}
	s.showSubscription(w, r, o, http.StatusUnprocessableEntity, f)
}

// businessesPage: GET /businesses, all of the owner's.
func (s *Server) businessesPage(w http.ResponseWriter, r *http.Request, o owned) {
	all, err := s.Queries.ListAccountProviders(r.Context(), o.login.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	p := owner.Businesses{Nav: o.nav("businesses"), Price: s.monthly(o.lang), CanAdd: s.Billing.On()}
	for _, b := range all {
		biz, err := newBusiness(o.lang, b)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		words := owner.WordsFor(o.lang, b.BusinessType)
		p.List = append(p.List, owner.BusinessLine{
			Name: b.Name, Logo: biz.view.Logo, Type: words.Type, Kind: words.Title,
			Status: s.planText(o.lang, b, biz.loc), URL: fmt.Sprintf("/dashboard?business=%d", b.ID), On: b.ID == o.ID,
		})
		if b.Plan == billing.Unpaid {
			p.CanAdd, p.Unpaid = false, b.Name
		}
	}
	s.render(w, r, http.StatusOK, owner.BusinessesPage(p))
}

// addBusinessPage: GET /businesses/new, the first setup steps once more.
func (s *Server) addBusinessPage(w http.ResponseWriter, r *http.Request, l login) {
	if l.ProviderID == nil || !s.Billing.On() {
		redirect(w, r, "/dashboard")
		return
	}
	s.showSetup(w, r, addURL)
}

// addBusiness: POST /businesses/new
func (s *Server) addBusiness(w http.ResponseWriter, r *http.Request, l login) {
	if l.ProviderID == nil || !s.Billing.On() {
		redirect(w, r, "/dashboard")
		return
	}
	in, ok := s.setupInput(w, r)
	if !ok {
		return
	}
	p, err := s.Business.Add(r.Context(), l.ID, in)
	if errors.Is(err, businesses.ErrUnpaid) {
		redirect(w, r, "/businesses") // says which one
		return
	}
	if err != nil {
		s.setupError(w, r, addURL, in, err)
		return
	}
	if _, err := s.Auth.OpenBusiness(r.Context(), l.token, p.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	redirect(w, r, billingURL+"?new")
}
