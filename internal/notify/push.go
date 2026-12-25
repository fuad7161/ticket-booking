package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"bookingapp/internal/booking"
	"bookingapp/internal/i18n"
	"bookingapp/internal/platform/clock"
	"bookingapp/internal/store"
)

// ReminderLead is how long before a visit a customer's phone reminds them.
const ReminderLead = 2 * time.Hour

const (
	toProvider = "provider"
	toCustomer = "customer"
)

// ErrGone: the browser dropped this push address for good.
var ErrGone = errors.New("notify: push address is gone")

// PayloadText is a notification in one language.
type PayloadText struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

// Payload is what the service worker (web/static/js/sw.js) shows.
type Payload struct {
	Title  string      `json:"title"`
	Body   string      `json:"body"`
	Bangla PayloadText `json:"bn"` // the service worker picks the language
	URL    string      `json:"url"`
	Tag    string      `json:"tag"` // a newer one with the same tag replaces the older
}

// Pusher delivers one payload to one browser.
type Pusher interface {
	Push(ctx context.Context, sub store.PushSubscription, payload []byte) error
}

// WebPush sends through the browser makers' free push services.
type WebPush struct {
	PublicKey, PrivateKey string
	Subject               string // the site's https address or a contact email
	Client                *http.Client
}

// NewWebPush never follows redirects: only known push services are called.
func NewWebPush(public, private, subject string) *WebPush {
	return &WebPush{PublicKey: public, PrivateKey: private, Subject: subject, Client: &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (p *WebPush) Push(ctx context.Context, s store.PushSubscription, payload []byte) error {
	res, err := webpush.SendNotificationWithContext(ctx, payload, &webpush.Subscription{
		Endpoint: s.Endpoint, Keys: webpush.Keys{P256dh: s.P256dh, Auth: s.Auth},
	}, &webpush.Options{
		HTTPClient: p.Client, Subscriber: p.Subject, VAPIDPublicKey: p.PublicKey, VAPIDPrivateKey: p.PrivateKey,
		TTL: int((12 * time.Hour).Seconds()), Urgency: webpush.UrgencyHigh,
	})
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	switch {
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return ErrGone
	case res.StatusCode >= 300:
		return fmt.Errorf("push service answered %d", res.StatusCode)
	}
	return nil
}

// pushHosts are the push services of the browsers there are.
var pushHosts = []string{
	"fcm.googleapis.com", "android.googleapis.com", ".push.services.mozilla.com", ".push.apple.com", ".notify.windows.com",
}

// ValidSubscription accepts only real push services. Our server calls the
// address, so anything else could make it call private machines.
func ValidSubscription(endpoint, p256dh, auth string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || len(endpoint) > 2000 {
		return false
	}
	known := false
	for _, h := range pushHosts {
		known = known || u.Host == h || (h[0] == '.' && strings.HasSuffix(u.Host, h))
	}
	return known && len(p256dh) > 60 && len(p256dh) < 200 && len(auth) > 10 && len(auth) < 100
}

// ---------- Jobs ----------

// PushArgs announces one booking change to everyone who follows it.
type PushArgs struct {
	To         string            `json:"to"`
	ProviderID int64             `json:"provider_id"`
	BookingID  int64             `json:"booking_id"`
	Event      booking.EventKind `json:"event"`
}

func (PushArgs) Kind() string { return "notify.push" }

func (PushArgs) InsertOpts() river.InsertOpts { return river.InsertOpts{MaxAttempts: 3} }

// ReminderArgs reminds the customer shortly before the visit. Start is the
// time it was planned for: a booking moved since then has its own reminder.
type ReminderArgs struct {
	ProviderID int64 `json:"provider_id"`
	BookingID  int64 `json:"booking_id"`
	Start      int64 `json:"start"`
}

func (ReminderArgs) Kind() string { return "notify.reminder" }

func (ReminderArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByArgs: true}}
}

// Hooks queues pushes inside the booking's transaction (booking.Hooks).
type Hooks struct {
	Jobs  *river.Client[pgx.Tx]
	Clock clock.Clock
	Queue string // see QueueName
}

// recipient is whoever did not make the change.
func recipient(ev booking.Event) string {
	switch {
	case ev.Kind == booking.EventAttendance:
		return ""
	case ev.Actor.Kind == booking.ActorCustomer:
		return toProvider
	case ev.Kind == booking.EventCreated: // the owner added it: the customer isn't subscribed yet
		return ""
	}
	return toCustomer
}

func (h *Hooks) BookingChanged(ctx context.Context, tx pgx.Tx, ev booking.Event) error {
	q, b := store.New(tx), ev.Booking
	if to := recipient(ev); to != "" {
		subs, err := subscribers(ctx, q, to, b.ProviderID, b.ID)
		if err != nil {
			return err
		}
		if len(subs) > 0 {
			if _, err := h.Jobs.InsertTx(ctx, tx, PushArgs{To: to, ProviderID: b.ProviderID, BookingID: b.ID, Event: ev.Kind}, &river.InsertOpts{Queue: h.Queue}); err != nil {
				return err
			}
		}
	}
	if ev.Kind != booking.EventRescheduled {
		return nil
	}
	subs, err := subscribers(ctx, q, toCustomer, b.ProviderID, b.ID)
	if err != nil || len(subs) == 0 {
		return err
	}
	return h.remind(ctx, tx, b)
}

func (h *Hooks) remind(ctx context.Context, tx pgx.Tx, b booking.Booking) error {
	at := b.Start.Add(-ReminderLead)
	if b.Status != booking.StatusConfirmed || !at.After(h.Clock.Now()) {
		return nil
	}
	_, err := h.Jobs.InsertTx(ctx, tx, ReminderArgs{ProviderID: b.ProviderID, BookingID: b.ID, Start: b.Start.Unix()}, &river.InsertOpts{Queue: h.Queue, ScheduledAt: at})
	return err
}

func subscribers(ctx context.Context, q *store.Queries, to string, providerID, bookingID int64) ([]store.PushSubscription, error) {
	if to == toProvider {
		return q.ListProviderPush(ctx, providerID)
	}
	return q.ListBookingPush(ctx, store.ListBookingPushParams{ProviderID: providerID, BookingID: bookingID})
}

// Subscriptions saves who wants pushes.
type Subscriptions struct {
	DB    *pgxpool.Pool
	Hooks *Hooks
}

// ErrBadSubscription: not an address of a known push service.
var ErrBadSubscription = errors.New("notify: not a valid push address")

// Follow subscribes a browser to the business (b nil) or to one booking.
func (s *Subscriptions) Follow(ctx context.Context, providerID int64, b *booking.Booking, endpoint, p256dh, auth string) error {
	if !ValidSubscription(endpoint, p256dh, auth) {
		return ErrBadSubscription
	}
	return pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		p := store.SavePushSubscriptionParams{ProviderID: providerID, Recipient: toProvider, Endpoint: endpoint, P256dh: p256dh, Auth: auth}
		if b != nil {
			p.Recipient, p.BookingID = toCustomer, &b.ID
			if err := s.Hooks.remind(ctx, tx, *b); err != nil {
				return err
			}
		}
		return store.New(tx).SavePushSubscription(ctx, p)
	})
}

// Unfollow undoes Follow.
func (s *Subscriptions) Unfollow(ctx context.Context, providerID int64, bookingID *int64, endpoint string) error {
	p := store.DeletePushParams{ProviderID: providerID, Recipient: toProvider, Endpoint: endpoint, BookingID: bookingID}
	if bookingID != nil {
		p.Recipient = toCustomer
	}
	return store.New(s.DB).DeletePush(ctx, p)
}

// Sender does the work of both kinds of push job.
type Sender struct {
	DB     *pgxpool.Pool
	Clock  clock.Clock
	Engine *booking.Engine
	Pusher Pusher
}

type PushWorker struct {
	river.WorkerDefaults[PushArgs]
	*Sender
}

func (w *PushWorker) Work(ctx context.Context, job *river.Job[PushArgs]) error {
	a := job.Args
	if w.Clock.Now().Sub(job.CreatedAt) > 12*time.Hour {
		return nil // old news, after an outage
	}
	return w.send(ctx, a.To, a.ProviderID, a.BookingID, func(l i18n.Lang, b booking.Booking, p store.Provider, when string) (string, string) {
		if a.To == toProvider {
			title := map[booking.EventKind]string{booking.EventCreated: "New booking", booking.EventCancelled: "Booking cancelled", booking.EventRescheduled: "Booking moved"}[a.Event]
			return l.T(title), b.CustomerName + ": " + b.ServiceName + ", " + when
		}
		title := map[booking.EventKind]string{booking.EventCancelled: "Your booking is cancelled", booking.EventRescheduled: "Your booking has a new time", booking.EventMessage: "Message about your booking"}[a.Event]
		return l.T(title), p.Name + ": " + b.ServiceName + ", " + when
	})
}

type ReminderWorker struct {
	river.WorkerDefaults[ReminderArgs]
	*Sender
}

func (w *ReminderWorker) Work(ctx context.Context, job *river.Job[ReminderArgs]) error {
	a := job.Args
	return w.send(ctx, toCustomer, a.ProviderID, a.BookingID, func(l i18n.Lang, b booking.Booking, p store.Provider, when string) (string, string) {
		if b.Status != booking.StatusConfirmed || b.Start.Unix() != a.Start || !w.Clock.Now().Before(b.Start) {
			return "", ""
		}
		return l.F("See you soon at %s", p.Name), b.ServiceName + ", " + when
	})
}

// send writes the text from the booking as it is now and pushes it to every
// subscriber. An empty title sends nothing.
func (s *Sender) send(ctx context.Context, to string, providerID, bookingID int64, write func(i18n.Lang, booking.Booking, store.Provider, string) (title, body string)) error {
	q := store.New(s.DB)
	b, err := s.Engine.Get(ctx, providerID, bookingID)
	if err != nil {
		return err
	}
	p, err := q.GetProvider(ctx, providerID)
	if err != nil {
		return err
	}
	loc, err := time.LoadLocation(p.Timezone)
	if err != nil {
		return err
	}
	msg := Payload{Tag: fmt.Sprintf("booking-%d", b.ID), URL: fmt.Sprintf("/bookings/%d", b.ID)}
	when := func(l i18n.Lang) string {
		start := b.Start.In(loc)
		return l.F("%s, %s at %s", l.ShortWeekday(start.Weekday()), l.ShortDay(start), l.Clock(start))
	}
	msg.Title, msg.Body = write(i18n.English, b, p, when(i18n.English))
	msg.Bangla.Title, msg.Bangla.Body = write(i18n.Bangla, b, p, when(i18n.Bangla))
	if msg.Title == "" {
		return nil
	}
	if to == toProvider { // an owner may have another business open
		msg.URL += fmt.Sprintf("?business=%d", providerID)
	}
	if to == toCustomer {
		token, err := s.Engine.CurrentToken(ctx, providerID, bookingID)
		if err != nil {
			return err
		}
		msg.URL = "/" + p.Slug
		if token != "" {
			msg.URL = "/b/" + token
		}
	}
	payload, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	subs, err := subscribers(ctx, q, to, providerID, bookingID)
	if err != nil {
		return err
	}
	var failed error
	for _, sub := range subs {
		err := s.Pusher.Push(ctx, sub, payload)
		if errors.Is(err, ErrGone) {
			err = q.DeletePushEndpoint(ctx, sub.Endpoint)
		}
		if err != nil {
			failed = err // the others still get theirs; a repeat replaces itself (same tag)
		}
	}
	return failed
}
