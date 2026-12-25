package server

import (
	"errors"
	"net/http"
	"strings"

	"bookingapp/internal/auth"
	"bookingapp/internal/booking"
	"bookingapp/internal/notify"
	"bookingapp/web/components/owner"
	"bookingapp/web/components/public"
)

// Pages behind links in emails, web push, and the legal pages.

const (
	noEmailNow = "We couldn't send the email right now. Please try again later."
	emailSoon  = "We sent you an email a few minutes ago. Check your spam folder, or try again in 10 minutes."
)

// secretPage keeps a page with a secret in its address out of caches,
// search engines and other sites' logs.
func secretPage(w http.ResponseWriter) {
	noStore(w)
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("Referrer-Policy", "same-origin")
}

// verifyPage: GET /verify/{token}
func (s *Server) verifyPage(w http.ResponseWriter, r *http.Request) {
	secretPage(w)
	s.render(w, r, http.StatusOK, owner.ButtonPage(owner.LinkPage{
		Title: lang(r).T("Confirm your email"), Text: lang(r).T("One tap and you're done."), Action: "/verify/" + r.PathValue("token"), Button: lang(r).T("Confirm my email"),
	}))
}

func (s *Server) verify(w http.ResponseWriter, r *http.Request) {
	secretPage(w)
	was, _, _ := s.Auth.Account(r.Context(), s.sessionToken(r)) // zero: not logged in here
	err := s.Auth.Confirm(r.Context(), r.PathValue("token"))
	if err == nil {
		now, _, _ := s.Auth.Account(r.Context(), s.sessionToken(r))
		switch {
		case was.ID == 0 || now.ID == 0:
			redirect(w, r, "/login?confirmed")
		case was.Email != now.Email && was.ConfirmedAt != nil:
			redirect(w, r, "/account?confirmed")
		case now.ProviderID == nil:
			redirect(w, r, "/setup")
		default:
			redirect(w, r, lastStep)
		}
		return
	}
	var p owner.LinkPage
	status := http.StatusUnprocessableEntity
	switch {
	case errors.Is(err, auth.ErrBadLink):
		p.Title, p.Text = "This link doesn't work any more", "It may be used already, or too old. Go on to see if anything is left to do."
	case errors.Is(err, auth.ErrEmailTaken):
		p.Title, p.Text = "That email is taken", "Another account uses this email address now, so yours stayed the same."
	default:
		s.fail(w, r, err)
		return
	}
	p.Title, p.Text = lang(r).T(p.Title), lang(r).T(p.Text)
	s.render(w, r, status, owner.ButtonPage(p))
}

// resendConfirmation: POST /account/confirm
func (s *Server) resendConfirmation(w http.ResponseWriter, r *http.Request, l login) {
	err := s.Auth.SendConfirmation(r.Context(), l.ID)
	switch {
	case errors.Is(err, auth.ErrMailSoon):
		redirect(w, r, lastStep+"&mail=soon")
	case errors.Is(err, auth.ErrMailBudget):
		redirect(w, r, lastStep+"&mail=later")
	case err != nil && !errors.Is(err, auth.ErrMailOff):
		s.fail(w, r, err)
	default:
		redirect(w, r, lastStep+"&mail=sent")
	}
}

func (s *Server) resetRequestPage(w http.ResponseWriter, r *http.Request) {
	s.showResetRequest(w, r, http.StatusOK, owner.LinkPage{})
}

func (s *Server) showResetRequest(w http.ResponseWriter, r *http.Request, status int, p owner.LinkPage) {
	noStore(w)
	p.Contact = s.Config.ContactEmail
	if s.Auth.MailOn() {
		p.Action = "/reset"
	}
	s.render(w, r, status, owner.ResetRequestPage(p))
}

// requestReset: POST /reset. The answer is the same whether or not the
// account exists.
func (s *Server) requestReset(w http.ResponseWriter, r *http.Request) {
	if !s.parseForm(w, r) {
		return
	}
	p := owner.LinkPage{Email: strings.TrimSpace(r.PostForm.Get("email"))}
	if r.PostForm.Get("website") != "" || !s.resetByIP.take(s.clientIP(r)) {
		p.Alert = lang(r).T(tooManyTries)
		s.showResetRequest(w, r, http.StatusTooManyRequests, p)
		return
	}
	err := s.Auth.RequestReset(r.Context(), p.Email)
	switch {
	case errors.Is(err, auth.ErrInvalidEmail):
		p.Errors = map[string]string{"email": lang(r).T("Enter your email address, like name@example.com.")}
		s.showResetRequest(w, r, http.StatusUnprocessableEntity, p)
	case errors.Is(err, auth.ErrMailBudget), errors.Is(err, auth.ErrMailOff):
		p.Alert = lang(r).T(noEmailNow)
		s.showResetRequest(w, r, http.StatusServiceUnavailable, p)
	case err != nil:
		s.fail(w, r, err)
	default:
		noStore(w)
		s.render(w, r, http.StatusOK, owner.ButtonPage(owner.LinkPage{Title: lang(r).T("Check your email"), URL: "/login", Button: lang(r).T("Back to log in"),
			Text: lang(r).F("If %s has an account, a link to choose a new password is on its way. It works for 1 hour. Check your spam folder too.", p.Email)}))
	}
}

func (s *Server) oldResetLink(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusUnprocessableEntity, owner.ButtonPage(owner.LinkPage{
		Title: lang(r).T("This link doesn't work any more"), Text: lang(r).T("This link was used already, or it is more than an hour old."),
		URL: "/reset", Button: lang(r).T("Get a new link"),
	}))
}

// newPasswordPage: GET /reset/{token}
func (s *Server) newPasswordPage(w http.ResponseWriter, r *http.Request) {
	secretPage(w)
	err := s.Auth.CheckReset(r.Context(), r.PathValue("token"))
	switch {
	case errors.Is(err, auth.ErrBadLink):
		s.oldResetLink(w, r)
	case err != nil:
		s.fail(w, r, err)
	default:
		s.render(w, r, http.StatusOK, owner.NewPasswordPage(owner.LinkPage{Action: r.URL.Path}))
	}
}

func (s *Server) newPassword(w http.ResponseWriter, r *http.Request) {
	secretPage(w)
	if !s.parseForm(w, r) {
		return
	}
	if !s.resetByIP.take(s.clientIP(r)) {
		s.message(w, r, http.StatusTooManyRequests, "Please wait", tooManyTries)
		return
	}
	err := s.Auth.Reset(r.Context(), r.PathValue("token"), r.PostForm.Get("password"))
	switch {
	case errors.Is(err, auth.ErrBadLink):
		s.oldResetLink(w, r)
	case err != nil && passwordProblem(err) != "":
		s.render(w, r, http.StatusUnprocessableEntity, owner.NewPasswordPage(owner.LinkPage{Action: r.URL.Path, Errors: map[string]string{"password": lang(r).T(passwordProblem(err))}}))
	case err != nil:
		s.fail(w, r, err)
	default:
		s.setSession(w, "")
		redirect(w, r, "/login?reset")
	}
}

// changeEmail: POST /account/email
func (s *Server) changeEmail(w http.ResponseWriter, r *http.Request, l login) {
	if !s.parseForm(w, r) {
		return
	}
	f := owner.PasswordForm{NewEmail: strings.TrimSpace(r.PostForm.Get("email")), Errors: map[string]string{}}
	if !s.loginByEmail.take(l.Email) {
		f.Errors["email_password"] = lang(r).T(tooManyTries)
		s.showAccount(w, r, l, http.StatusTooManyRequests, f)
		return
	}
	err := s.Auth.ChangeEmail(r.Context(), l.ID, r.PostForm.Get("email_password"), f.NewEmail)
	if !errors.Is(err, auth.ErrBadLogin) {
		s.loginByEmail.refund(l.Email)
	}
	switch {
	case err == nil:
		redirect(w, r, "/account?sent")
		return
	case errors.Is(err, auth.ErrBadLogin):
		f.Errors["email_password"] = lang(r).T("That isn't your current password.")
	case errors.Is(err, auth.ErrInvalidEmail):
		f.Errors["email"] = lang(r).T("Enter your email address, like name@example.com.")
	case errors.Is(err, auth.ErrEmailTaken):
		f.Errors["email"] = lang(r).T("This email already has an account.")
	case errors.Is(err, auth.ErrMailSoon):
		f.Errors["email"] = lang(r).T(emailSoon)
	case errors.Is(err, auth.ErrMailBudget), errors.Is(err, auth.ErrMailOff):
		f.Errors["email"] = lang(r).T(noEmailNow)
	default:
		s.fail(w, r, err)
		return
	}
	s.showAccount(w, r, l, http.StatusUnprocessableEntity, f)
}

// ---------- Web push ----------

func (s *Server) ownerPush() owner.Push {
	if s.Push == nil {
		return owner.Push{}
	}
	return owner.Push{Key: s.Config.VAPIDPublicKey, URL: "/account/push"}
}

func (s *Server) ownerFollows(w http.ResponseWriter, r *http.Request, o owned) {
	all, err := s.Queries.ListAccountProviders(r.Context(), o.login.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ids := make([]int64, 0, len(all))
	for _, p := range all {
		ids = append(ids, p.ID)
	}
	s.follow(w, r, nil, ids...)
}

// customerFollows: POST /b/{token}/push
func (s *Server) customerFollows(w http.ResponseWriter, r *http.Request) {
	if m, ok := s.findManaged(w, r); ok {
		s.follow(w, r, &m.Booking, m.ProviderID)
	}
}

// follow turns notifications on, or off with stop=1, for one browser: about
// a booking, or (b nil) about all of the owner's businesses.
func (s *Server) follow(w http.ResponseWriter, r *http.Request, b *booking.Booking, providers ...int64) {
	if !s.parseForm(w, r) {
		return
	}
	if s.Push == nil {
		s.notFound(w, r)
		return
	}
	if !s.pushByIP.take(s.clientIP(r)) {
		http.Error(w, lang(r).T(tooManyTries), http.StatusTooManyRequests)
		return
	}
	get := r.PostForm.Get
	var err error
	var id *int64
	if b != nil {
		id = &b.ID
	}
	for _, p := range providers {
		if get("stop") == "1" {
			err = s.Push.Unfollow(r.Context(), p, id, get("endpoint"))
		} else {
			err = s.Push.Follow(r.Context(), p, b, get("endpoint"), get("p256dh"), get("auth"))
		}
		if err != nil {
			break
		}
	}
	switch {
	case errors.Is(err, notify.ErrBadSubscription):
		http.Error(w, lang(r).T("This browser can't get notifications from us."), http.StatusUnprocessableEntity)
	case err != nil:
		Logger(r.Context()).Error("push subscription failed", "error", err)
		http.Error(w, lang(r).T(oops), http.StatusInternalServerError)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// ---------- Legal ----------

func (s *Server) privacyPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, public.PrivacyPage(s.Config.ContactEmail, s.Config.RetentionMonths))
}

func (s *Server) termsPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, public.TermsPage(s.Config.ContactEmail, s.Billing.On()))
}
