package notify

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"

	"bookingapp/internal/i18n"
)

// Kinds of email. These are the only ones there are (PLAN.md §6 rule 16).
const (
	MailVerify          = "verify"
	MailReset           = "reset"
	MailChangeEmail     = "change_email"
	MailPasswordChanged = "password_changed"
	MailEmailChanged    = "email_changed"
)

func priority(kind string) Priority {
	if kind == MailReset {
		return Critical
	}
	return Notice
}

// hasLink: these emails carry a one-time link.
func hasLink(kind string) bool {
	return kind == MailVerify || kind == MailReset || kind == MailChangeEmail
}

// EmailArgs is an email waiting to be sent. Nonce stands in for the secret
// link: the job table must not hold anything that opens an account.
type EmailArgs struct {
	Mail  string `json:"mail"`
	To    string `json:"to"`
	Nonce string `json:"nonce,omitempty"`
	Lang  string `json:"lang,omitempty"` // empty: English
}

func (EmailArgs) Kind() string { return "notify.email" }

func (EmailArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 3} }

// QueueName keeps the jobs of dev and prod apart. Both may use one database,
// and only the process with the same secret and settings can do them right.
func QueueName(env string) string { return "notify_" + env }

// Outbox queues account emails.
type Outbox struct {
	Jobs   *river.Client[pgx.Tx]
	Key    []byte  // derives link secrets
	Budget *Budget // nil when emails are only printed
	Queue  string  // see QueueName
}

// Check says whether an email of this kind could be sent now.
func (o *Outbox) Check(ctx context.Context, kind string) error {
	if o.Budget == nil {
		return nil
	}
	return o.Budget.Check(ctx, priority(kind))
}

// Add queues an email in the caller's transaction. For an email with a link
// it returns the link's secret, of which the caller stores only the hash.
func (o *Outbox) Add(ctx context.Context, tx pgx.Tx, kind, to string) (secret string, err error) {
	args := EmailArgs{Mail: kind, To: to, Lang: string(i18n.From(ctx))}
	if hasLink(kind) {
		args.Nonce = rand.Text()
		secret = linkSecret(o.Key, args.Nonce)
	}
	_, err = o.Jobs.InsertTx(ctx, tx, args, &river.InsertOpts{Queue: o.Queue})
	return secret, err
}

func linkSecret(key []byte, nonce string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("account-link\x00" + nonce))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// EmailWorker sends queued emails.
type EmailWorker struct {
	river.WorkerDefaults[EmailArgs]
	Mailer  Mailer
	Budget  *Budget // nil: not counted
	Key     []byte
	BaseURL *url.URL
	Site    string
	Contact string // for owners who need help; may be empty
}

func (w *EmailWorker) Timeout(*river.Job[EmailArgs]) time.Duration { return 30 * time.Second }

func (w *EmailWorker) Work(ctx context.Context, job *river.Job[EmailArgs]) error {
	m, err := w.write(job.Args)
	if err != nil {
		return river.JobCancel(err)
	}
	done := func(error) {}
	if w.Budget != nil {
		if done, err = w.Budget.reserve(ctx, job.Args.Mail, priority(job.Args.Mail), m.To); err != nil {
			if errors.Is(err, ErrBudget) {
				return river.JobCancel(err)
			}
			return err
		}
	}
	err = w.Mailer.Send(ctx, m)
	done(err)
	if permanent(err) {
		return river.JobCancel(err)
	}
	return err
}

func (w *EmailWorker) write(a EmailArgs) (Message, error) {
	link := func(path string) string { return w.BaseURL.JoinPath(path, linkSecret(w.Key, a.Nonce)).String() }
	m, l := Message{To: a.To}, i18n.English
	if chosen, ok := i18n.Parse(a.Lang); ok {
		l = chosen
	}
	paragraphs := func(p ...string) string { return strings.Join(p, "\n\n") }
	switch a.Mail {
	case MailVerify:
		m.Subject = l.F("Confirm your email for %s", w.Site)
		m.Text = paragraphs(l.F("Welcome to %s!", w.Site),
			l.T("Confirm your email to open your booking page to customers:")+"\n"+link("verify"),
			l.T("The link works for 2 days. If you didn't sign up, ignore this email."))
	case MailReset:
		m.Subject = l.F("Choose a new password for %s", w.Site)
		m.Text = paragraphs(l.T("Choose a new password here:")+"\n"+link("reset"),
			l.T("The link works for 1 hour. If you didn't ask for this, ignore this email: your password stays the same."))
	case MailChangeEmail:
		m.Subject = l.F("Confirm your new email for %s", w.Site)
		m.Text = paragraphs(l.F("Confirm that you want to log in to %s with this email address:", w.Site)+"\n"+link("verify"),
			l.T("The link works for 2 days. If you didn't ask for this, ignore this email."))
	case MailPasswordChanged:
		m.Subject = l.F("Your %s password was changed", w.Site)
		m.Text = paragraphs(l.T("The password of your account was just changed, and other devices were logged out."),
			l.T("If this wasn't you, choose a new password now:")+"\n"+w.BaseURL.JoinPath("reset").String())
	case MailEmailChanged:
		m.Subject = l.F("Your %s email was changed", w.Site)
		m.Text = l.T("Your account now uses a different email address, so this one no longer logs in.")
		if w.Contact != "" {
			m.Text = paragraphs(m.Text, l.F("If this wasn't you, contact us as soon as possible at %s.", w.Contact))
		} else {
			m.Text = paragraphs(m.Text, l.T("If this wasn't you, contact us as soon as possible."))
		}
	default:
		return m, fmt.Errorf("notify: unknown email %q", a.Mail)
	}
	return m, nil
}
