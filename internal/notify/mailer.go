package notify

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strings"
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

// SMTP sends through a mail service, always encrypted (STARTTLS).
type SMTP struct {
	Host, Port, User, Pass string
	From                   *mail.Address
	TLS                    *tls.Config // tests only
}

// Send delivers m, or returns an error. One the server calls permanent is
// a *textproto.Error with a 5xx code.
func (s SMTP) Send(ctx context.Context, m Message) error {
	msg, err := s.compose(m, time.Now())
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	conn, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(s.Host, s.Port))
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		return err
	}
	conf := &tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12}
	if s.TLS != nil {
		conf = s.TLS
	}
	if err := c.StartTLS(conf); err != nil {
		return fmt.Errorf("starttls: %w", err)
	}
	if err := c.Auth(smtp.PlainAuth("", s.User, s.Pass, s.Host)); err != nil {
		return fmt.Errorf("smtp login: %w", err)
	}
	if err := c.Mail(s.From.Address); err != nil {
		return err
	}
	if err := c.Rcpt(m.To); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	_ = c.Quit() // accepted already; a failed goodbye must not send it twice
	return nil
}

func (s SMTP) compose(m Message, at time.Time) ([]byte, error) {
	if strings.ContainsAny(m.To+m.Subject, "\r\n") {
		return nil, errors.New("notify: line break in an email header")
	}
	_, domain, _ := strings.Cut(s.From.Address, "@")
	var b bytes.Buffer
	for _, h := range [][2]string{
		{"From", s.From.String()}, {"To", (&mail.Address{Address: m.To}).String()},
		{"Subject", mime.QEncoding.Encode("utf-8", m.Subject)},
		{"Date", at.UTC().Format(time.RFC1123Z)}, {"Message-ID", "<" + rand.Text() + "@" + domain + ">"},
		{"MIME-Version", "1.0"}, {"Content-Type", "text/plain; charset=utf-8"}, {"Content-Transfer-Encoding", "quoted-printable"},
	} {
		b.WriteString(h[0] + ": " + h[1] + "\r\n")
	}
	b.WriteString("\r\n")
	q := quotedprintable.NewWriter(&b)
	if _, err := io.WriteString(q, strings.ReplaceAll(m.Text, "\n", "\r\n")); err != nil {
		return nil, err
	}
	return b.Bytes(), q.Close()
}

// permanent: trying again won't help (unknown address, wrong login).
func permanent(err error) bool {
	var p *textproto.Error
	return errors.As(err, &p) && p.Code >= 500
}

// NewMailer picks the mailer from the settings; nil when email is off.
func NewMailer(c config.Mail, out io.Writer) Mailer {
	switch c.Driver {
	case config.MailSMTP:
		return SMTP{Host: c.Host, Port: c.Port, User: c.User, Pass: c.Pass, From: c.From}
	case config.MailConsole:
		return Console{Out: out}
	}
	return nil
}
