package server

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"bookingapp/internal/store"
	"bookingapp/web/components/owner"
)

// The owner's way from sign up to an open booking page, in one place:
//
//	1 type → 2 business → 3 first service → 4 times → 5 page open
//
// An extra business (billing.go) goes the same way, with paying after 2.
//
// Every page asks nextStep what is left instead of deciding for itself, so
// leaving and coming back always leads to the same place.

// lastStep is the page that ends the setup: confirm the email, then share.
const lastStep = "/share?new"

// nextStep is what still keeps customers from booking; nil: nothing.
func (s *Server) nextStep(r *http.Request, o owned) (*owner.Next, error) {
	ctx := r.Context()
	services, err := s.Queries.ListActiveServices(ctx, o.ID)
	if err != nil {
		return nil, err
	}
	if len(services) == 0 {
		return &owner.Next{Title: o.lang.T("Nothing to book yet"), Text: o.lang.T("Add what customers can book, or show a hidden one again."), URL: "/services", NoTimes: true}, nil
	}
	withTimes, err := s.Queries.ListServicesWithTimes(ctx, store.ListServicesWithTimesParams{ProviderID: o.ID, Now: s.Clock.Now()})
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(services, func(v store.Service) bool { return slices.Contains(withTimes, v.ID) }) {
		return &owner.Next{Title: o.lang.T("Set when you're open"), Text: o.lang.T("Customers can't pick a time yet."), URL: fmt.Sprintf("/services/%d/hours?first=1", services[0].ID), NoTimes: true}, nil
	}
	if s.unconfirmed(o.login) {
		return &owner.Next{Title: o.lang.T("Confirm your email"), Text: o.lang.T("Your page opens for customers after that."), URL: lastStep, Confirm: o.login.Email}, nil
	}
	if !s.open(o.Provider) {
		return s.payNext(r, o)
	}
	return nil, nil
}

func (s *Server) unconfirmed(l login) bool { return s.Auth.MailOn() && l.ConfirmedAt == nil }

// serviceCount also counts hidden ones: 0 or 1 means the owner is still in
// the setup, and an owner who hid everything is not.
func (s *Server) serviceCount(ctx context.Context, o owned) (int, error) {
	all, err := s.Queries.ListServices(ctx, o.ID)
	return len(all), err
}

// waiting is asked every few seconds by the "confirm your email" page: the
// link is often opened on another device.
func (s *Server) waiting(w http.ResponseWriter, r *http.Request, l login) {
	if s.unconfirmed(l) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	redirect(w, r, lastStep)
}

// loginURL remembers the page someone wanted, such as a booking from a
// notification. The dashboard and the setup find their own way.
func loginURL(r *http.Request) string {
	if r.Method != http.MethodGet || isHTMX(r) || r.URL.Path == "/dashboard" || r.URL.Path == "/setup" {
		return "/login"
	}
	return "/login?next=" + url.QueryEscape(r.URL.RequestURI())
}

// afterLogin is the page to open after logging in. next comes from the
// address bar, so only a path on this site counts.
func afterLogin(next string) string {
	u, err := url.Parse(next)
	if err != nil || u.IsAbs() || u.Host != "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.Contains(next, `\`) {
		return "/dashboard"
	}
	return next
}
