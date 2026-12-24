package notify

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"slices"
	"time"

	"bookingapp/internal/platform/config"
)

// Message is one plain-text email.
type Message struct{ To, Subject, Text string }

// Mailer sends one email.
type Mailer interface {
	Send(ctx context.Context, m Message) error
}

// Console prints emails instead of sending them (development).
type Console struct{ Out io.Writer }

func (c Console) Send(_ context.Context, m Message) error {
	_, err := fmt.Fprintf(c.Out, "\n---------- email (not sent) ----------\nTo: %s\nSubject: %s\n\n%s\n--------------------------------------\n\n", m.To, m.Subject, m.Text)
	return err
}

// brevoURL is Brevo's address for sending one email.
const brevoURL = "https://api.brevo.com/v3/smtp/email"

// Brevo sends through Brevo's web API. (The path says smtp; it is plain HTTPS,
// so it also works on hosts that block mail ports.)
type Brevo struct {
	Key    string
	From   *mail.Address
	URL    string       // empty: the real one; tests set it
	Client *http.Client // nil: a default one
}

// BrevoError is an answer other than "accepted".
type BrevoError struct {
	Status  int
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *BrevoError) Error() string {
	return fmt.Sprintf("brevo: status %d %s: %s", e.Status, e.Code, e.Message)
}

// Send delivers m, or returns an error (see permanent).
func (b Brevo) Send(ctx context.Context, m Message) error {
	type person struct {
		Name  string `json:"name,omitempty"`
		Email string `json:"email"`
	}
	body, err := json.Marshal(struct {
		Sender  person   `json:"sender"`
		To      []person `json:"to"`
		Subject string   `json:"subject"`
		Text    string   `json:"textContent"`
	}{person{b.From.Name, b.From.Address}, []person{{Email: m.To}}, m.Subject, m.Text})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cmp.Or(b.URL, brevoURL), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("api-key", b.Key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	client := b.Client
	if client == nil {
		// A redirect would send the key somewhere else.
		client = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 == 2 {
		return nil
	}
	e := &BrevoError{}
	_ = json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(e) // the status says enough
	e.Status = res.StatusCode
	return e
}

// Permanent: trying again won't help (wrong key, unknown sender, bad address).
// Used-up credits (402) and too many requests (429) get better by waiting.
func (e *BrevoError) Permanent() bool {
	return e.Status >= 400 && e.Status < 500 && !slices.Contains([]int{402, 408, 429}, e.Status) && e.Code != "not_enough_credits"
}

func permanent(err error) bool {
	var e *BrevoError
	return errors.As(err, &e) && e.Permanent()
}

// NewMailer picks the mailer from the settings; nil when email is off.
func NewMailer(c config.Mail, out io.Writer) Mailer {
	switch c.Driver {
	case config.MailBrevo:
		return Brevo{Key: c.Key, From: c.From}
	case config.MailConsole:
		return Console{Out: out}
	}
	return nil
}
