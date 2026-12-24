package server

import (
	"errors"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"bookingapp/internal/auth"
	businesses "bookingapp/internal/business"
	"bookingapp/internal/i18n"
	"bookingapp/internal/store"
	"bookingapp/web/components/owner"
)

// The owner's side of the site: accounts, setup and the dashboard.

// owned is the logged-in owner with their business.
type owned struct {
	business
	login login
}

// login is the logged-in visitor.
type login struct {
	store.Account
	token string
}

func (s *Server) cookieName() string {
	if s.Config.IsProd() {
		return "__Host-session" // the browser insists on Secure and Path=/
	}
	return "session"
}

func (s *Server) setSession(w http.ResponseWriter, token string) {
	c := &http.Cookie{
		Name: s.cookieName(), Value: token, Path: "/", MaxAge: int(auth.SessionLength.Seconds()),
		HttpOnly: true, Secure: s.Config.IsProd(), SameSite: http.SameSiteLaxMode,
	}
	if token == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

func (s *Server) sessionToken(r *http.Request) string {
	c, err := r.Cookie(s.cookieName())
	if err != nil {
		return ""
	}
	return c.Value
}

// loggedIn runs next for a logged-in visitor and sends others to log in.
func (s *Server) loggedIn(next func(http.ResponseWriter, *http.Request, login)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		noStore(w)
		token := s.sessionToken(r)
		a, renewed, err := s.Auth.Account(r.Context(), token)
		if errors.Is(err, auth.ErrNoSession) {
			redirect(w, r, loginURL(r))
			return
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if renewed {
			s.setSession(w, token)
		}
		next(w, r, login{a, token})
	}
}

// ownerOf is loggedIn plus the visitor's own business. The business always
// comes from the session, never from the URL or a form, so nobody can reach
// another one's data.
func (s *Server) ownerOf(next func(http.ResponseWriter, *http.Request, owned)) http.HandlerFunc {
	return s.loggedIn(func(w http.ResponseWriter, r *http.Request, l login) {
		if l.ProviderID == nil {
			redirect(w, r, "/setup")
			return
		}
		p, err := s.Queries.GetProvider(r.Context(), *l.ProviderID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		b, err := newBusiness(lang(r), p)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		next(w, r, owned{b, l})
	})
}

// guest is for sign up and log in: someone already logged in goes on.
func (s *Server) guest(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		noStore(w)
		if token := s.sessionToken(r); token != "" {
			if _, _, err := s.Auth.Account(r.Context(), token); err == nil {
				redirect(w, r, afterLogin(r.URL.Query().Get("next")))
				return
			}
		}
		next(w, r)
	}
}

const tooManyTries = "Too many tries. Please wait 15 minutes and try again."

func (s *Server) signupPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, owner.SignupPage(owner.LoginForm{}))
}

func (s *Server) signup(w http.ResponseWriter, r *http.Request) {
	if !s.parseForm(w, r) {
		return
	}
	f := owner.LoginForm{Email: strings.TrimSpace(r.PostForm.Get("email")), Errors: map[string]string{}}
	if r.PostForm.Get("website") != "" || !s.signupByIP.take(s.clientIP(r)) {
		f.Alert = lang(r).T(tooManyTries)
		s.render(w, r, http.StatusTooManyRequests, owner.SignupPage(f))
		return
	}
	token, err := s.Auth.SignUp(r.Context(), f.Email, r.PostForm.Get("password"))
	switch {
	case errors.Is(err, auth.ErrInvalidEmail):
		f.Errors["email"] = lang(r).T("Enter your email address, like name@example.com.")
	case errors.Is(err, auth.ErrEmailTaken):
		f.Errors["email"] = lang(r).T("This email already has an account. Log in instead.")
	case err != nil && passwordProblem(err) != "":
		f.Errors["password"] = lang(r).T(passwordProblem(err))
	case err != nil:
		s.fail(w, r, err)
		return
	default:
		s.setSession(w, token)
		redirect(w, r, "/setup")
		return
	}
	s.render(w, r, http.StatusUnprocessableEntity, owner.SignupPage(f))
}

func passwordProblem(err error) string {
	switch {
	case errors.Is(err, auth.ErrShortPassword):
		return "Use at least 8 characters."
	case errors.Is(err, auth.ErrLongPassword):
		return "That password is too long. Use a shorter one."
	}
	return ""
}

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := owner.LoginForm{Next: q.Get("next")}
	switch {
	case q.Has("out"):
		f.Done = lang(r).T("You're logged out.")
	case q.Has("confirmed"):
		f.Done = lang(r).T("Email confirmed. Log in to go on.")
	case q.Has("reset"):
		f.Done = lang(r).T("Password saved. Log in with your new one.")
	}
	s.render(w, r, http.StatusOK, owner.LoginPage(f))
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if !s.parseForm(w, r) {
		return
	}
	f := owner.LoginForm{Email: strings.TrimSpace(r.PostForm.Get("email")), Next: r.PostForm.Get("next")}
	// By email too: the visitor's address can be faked.
	ip, email := s.clientIP(r), strings.ToLower(f.Email)
	if !s.loginByIP.take(ip) || !s.loginByEmail.take(email) {
		f.Alert = lang(r).T(tooManyTries)
		s.render(w, r, http.StatusTooManyRequests, owner.LoginPage(f))
		return
	}
	token, err := s.Auth.LogIn(r.Context(), f.Email, r.PostForm.Get("password"))
	if errors.Is(err, auth.ErrBadLogin) {
		f.Alert = lang(r).T("Wrong email or password. Please try again.")
		s.render(w, r, http.StatusUnprocessableEntity, owner.LoginPage(f))
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.loginByIP.refund(ip)
	s.loginByEmail.refund(email)
	s.setSession(w, token)
	redirect(w, r, afterLogin(f.Next))
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if err := s.Auth.LogOut(r.Context(), s.sessionToken(r)); err != nil {
		s.fail(w, r, err)
		return
	}
	s.setSession(w, "")
	redirect(w, r, "/login?out")
}

// ownerNav is empty before setup.
func (s *Server) ownerNav(r *http.Request, l login, current string) (owner.Nav, error) {
	n := owner.Nav{Current: current}
	if l.ProviderID != nil {
		p, err := s.Queries.GetProvider(r.Context(), *l.ProviderID)
		if err != nil {
			return n, err
		}
		n.Business, n.Path, n.Words = p.Name, "/"+p.Slug, owner.WordsFor(lang(r), p.BusinessType)
	}
	return n, nil
}

func (s *Server) accountPage(w http.ResponseWriter, r *http.Request, l login) {
	f := owner.PasswordForm{OpenEmail: r.URL.Query().Has("email")}
	switch q := r.URL.Query(); {
	case q.Has("changed"):
		f.Done = lang(r).T("Password changed. Other devices were logged out.")
	case q.Has("sent"):
		f.Done = lang(r).T("We sent a link to your new email address. Tap it to finish.")
	case q.Has("confirmed"):
		f.Done = lang(r).T("Your new email address is saved.")
	}
	s.showAccount(w, r, l, http.StatusOK, f)
}

func (s *Server) showAccount(w http.ResponseWriter, r *http.Request, l login, status int, f owner.PasswordForm) {
	n, err := s.ownerNav(r, l, "account")
	if err != nil {
		s.fail(w, r, err)
		return
	}
	f.Email, f.MailOn = l.Email, s.Auth.MailOn()
	s.render(w, r, status, owner.AccountPage(n, f))
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request, l login) {
	if !s.parseForm(w, r) {
		return
	}
	f := owner.PasswordForm{Errors: map[string]string{}}
	if !s.loginByEmail.take(l.Email) {
		f.Errors["current"] = lang(r).T(tooManyTries)
		s.showAccount(w, r, l, http.StatusTooManyRequests, f)
		return
	}
	err := s.Auth.ChangePassword(r.Context(), l.ID, l.token, r.PostForm.Get("current"), r.PostForm.Get("password"))
	switch {
	case err == nil:
		s.loginByEmail.refund(l.Email)
		redirect(w, r, "/account?changed")
		return
	case errors.Is(err, auth.ErrBadLogin):
		f.Errors["current"] = lang(r).T("That isn't your current password.")
	case passwordProblem(err) != "":
		s.loginByEmail.refund(l.Email)
		f.Errors["password"] = lang(r).T(passwordProblem(err))
	default:
		s.fail(w, r, err)
		return
	}
	s.showAccount(w, r, l, http.StatusUnprocessableEntity, f)
}

func (s *Server) setupForm(l i18n.Lang, f owner.SetupForm) owner.SetupForm {
	f.Host = s.Config.BaseURL.Host + "/"
	for _, p := range businesses.Places {
		f.Places = append(f.Places, owner.PlaceOption{Zone: p.Zone, Name: l.T(p.Name)})
	}
	return f
}

func (s *Server) setupPage(w http.ResponseWriter, r *http.Request, l login) {
	if l.ProviderID != nil {
		redirect(w, r, "/dashboard")
		return
	}
	kind := r.URL.Query().Get("type")
	if kind == "" {
		s.render(w, r, http.StatusOK, owner.TypePage(owner.AllWords(lang(r))))
		return
	}
	s.render(w, r, http.StatusOK, owner.SetupPage(s.setupForm(lang(r), owner.SetupForm{Words: owner.WordsFor(lang(r), kind), Fresh: true})))
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request, l login) {
	if !s.parseForm(w, r) {
		return
	}
	in := businesses.Input{
		Name: r.PostForm.Get("name"), Phone: r.PostForm.Get("phone"),
		Link: r.PostForm.Get("link"), Zone: r.PostForm.Get("zone"),
		Type: r.PostForm.Get("type"), People: r.PostForm.Get("people"),
	}
	_, err := s.Business.Create(r.Context(), l.ID, in)
	var invalid businesses.Invalid
	if errors.As(err, &invalid) {
		s.render(w, r, http.StatusUnprocessableEntity, owner.SetupPage(s.setupForm(lang(r), owner.SetupForm{
			Name: in.Name, Phone: in.Phone, Link: in.Link, Zone: in.Zone, People: in.People,
			Words: owner.WordsFor(lang(r), in.Type), Errors: invalid.In(lang(r)),
		})))
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	redirect(w, r, "/services/new")
}

func isNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }
