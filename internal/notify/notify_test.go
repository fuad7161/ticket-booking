package notify_test

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivertype"

	"bookingapp/internal/booking"
	"bookingapp/internal/booking/bookingtest"
	"bookingapp/internal/notify"
	"bookingapp/internal/platform/clock"
	"bookingapp/internal/platform/db/dbtest"
	"bookingapp/internal/store"
)

var now0 = time.Date(2026, 3, 2, 4, 0, 0, 0, time.UTC)

// outbox records emails; fail makes sending fail.
type outbox struct {
	mu   sync.Mutex
	sent []notify.Message
	fail error
}

func (o *outbox) Send(_ context.Context, m notify.Message) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.fail != nil {
		return o.fail
	}
	o.sent = append(o.sent, m)
	return nil
}

func emailJob(kind string) *river.Job[notify.EmailArgs] {
	return &river.Job[notify.EmailArgs]{JobRow: &rivertype.JobRow{}, Args: notify.EmailArgs{Mail: kind, To: "a@example.com", Nonce: "n"}}
}

func TestEmailBudget(t *testing.T) {
	t.Parallel()
	db, clk, box := dbtest.New(t), clock.NewFake(now0), &outbox{}
	b := &notify.Budget{DB: db, Clock: clk, Log: slog.New(slog.DiscardHandler), Daily: 10, Monthly: 15}
	base, _ := url.Parse("https://book.example")
	w := &notify.EmailWorker{Mailer: box, Budget: b, Key: []byte("k"), BaseURL: base, Site: "Site"}
	send := func(kind string, want bool) {
		t.Helper()
		err := w.Work(t.Context(), emailJob(kind))
		if (err == nil) != want {
			t.Fatalf("%s with %d sent: %v", kind, len(box.sent), err)
		}
		var cancel *river.JobCancelError
		if err != nil && !errors.As(err, &cancel) {
			t.Errorf("a refused email would be tried again: %v", err)
		}
	}
	// 20 at once can't pass the limit together, and 20% stays for critical mail.
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() { _ = w.Work(context.Background(), emailJob(notify.MailPasswordChanged)) })
	}
	wg.Wait()
	if len(box.sent) != 8 {
		t.Fatalf("%d notices sent, want 8", len(box.sent))
	}
	if err := b.Check(t.Context(), notify.Notice); !errors.Is(err, notify.ErrBudget) {
		t.Errorf("notices: %v", err)
	}
	send(notify.MailVerify, false) // many sign-ups can't use up what resets need
	send(notify.MailReset, true)
	box.fail = errors.New("connection lost")
	if err := w.Work(t.Context(), emailJob(notify.MailReset)); err == nil || err.Error() != "connection lost" {
		t.Errorf("a passing problem must be tried again: %v", err)
	}
	box.fail = &notify.BrevoError{Status: 400, Code: "invalid_parameter"}
	send(notify.MailReset, false)
	box.fail = nil
	send(notify.MailReset, true) // failed ones gave their place back
	send(notify.MailReset, false)
	u, err := b.Usage(t.Context())
	if err != nil || u.Today != 10 || u.Skipped != 14 {
		t.Errorf("usage %+v %v", u, err)
	}
	clk.Advance(25 * time.Hour)
	for range 5 {
		send(notify.MailReset, true)
	}
	send(notify.MailReset, false) // the month
	if n := bookingtest.Count(t, db, `SELECT count(*) FROM email_log WHERE encode(to_hash, 'escape') LIKE '%example%'`); n != 0 {
		t.Error("an address is in the log")
	}
}

func TestBrevo(t *testing.T) {
	t.Parallel()
	status, answer := 201, `{"messageId":"<1@x>"}`
	var got map[string]any
	var key string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key, got = r.Header.Get("api-key"), nil
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	defer srv.Close()
	m := notify.Brevo{Key: "secret-key", From: &mail.Address{Name: "Site", Address: "no-reply@site.example"}, URL: srv.URL}
	msg := notify.Message{To: "a@example.com", Subject: "ইমেইল", Text: "One\nhttps://book.example/verify/x"}
	if err := m.Send(t.Context(), msg); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"sender": map[string]any{"name": "Site", "email": "no-reply@site.example"}, "to": []any{map[string]any{"email": "a@example.com"}},
		"subject": "ইমেইল", "textContent": msg.Text,
	}
	if key != "secret-key" || !reflect.DeepEqual(got, want) {
		t.Errorf("key %q, sent %v", key, got)
	}

	// A refused email stops at once; a busy or empty account is tried again.
	for _, tt := range []struct {
		status int
		code   string
		stop   bool
	}{{400, "invalid_parameter", true}, {401, "unauthorized", true}, {400, "not_enough_credits", false}, {402, "", false}, {429, "", false}, {500, "", false}} {
		status, answer = tt.status, fmt.Sprintf(`{"code":%q,"message":"why"}`, tt.code)
		err := m.Send(t.Context(), msg)
		if err == nil || !strings.Contains(err.Error(), "why") || strings.Contains(err.Error(), "secret-key") {
			t.Errorf("status %d: error %v", tt.status, err)
		}
		var refused *notify.BrevoError
		if !errors.As(err, &refused) || refused.Permanent() != tt.stop {
			t.Errorf("status %d %s: stop = %v, want %v", tt.status, tt.code, !tt.stop, tt.stop)
		}
	}
}

func TestValidSubscription(t *testing.T) {
	key, auth := strings.Repeat("k", 87), strings.Repeat("a", 22)
	for endpoint, want := range map[string]bool{
		"https://fcm.googleapis.com/fcm/send/abc": true, "https://updates.push.services.mozilla.com/wpush/v2/x": true, "https://web.push.apple.com/x": true,
		"http://fcm.googleapis.com/x": false, "https://localhost/x": false, "https://169.254.169.254/latest": false, "https://fcm.googleapis.com.evil.example/x": false,
		"https://evilpush.apple.com.example/": false, "https://fcm.googleapis.com:8080/x": false, "https://a@fcm.googleapis.com/x": false, "": false, "https://xpush.apple.com/": false,
	} {
		if got := notify.ValidSubscription(endpoint, key, auth); got != want {
			t.Errorf("%q: %v", endpoint, got)
		}
	}
	if notify.ValidSubscription("https://fcm.googleapis.com/x", "", auth) || notify.ValidSubscription("https://fcm.googleapis.com/x", key, "") {
		t.Error("accepted missing keys")
	}
}

// pushed records what each browser got.
type pushed struct {
	got  map[string][]notify.Payload
	gone map[string]bool
}

func (p *pushed) Push(_ context.Context, s store.PushSubscription, raw []byte) error {
	if p.gone[s.Endpoint] {
		return notify.ErrGone
	}
	var m notify.Payload
	_ = json.Unmarshal(raw, &m)
	p.got[s.Endpoint] = append(p.got[s.Endpoint], m)
	return nil
}

type pushEnv struct {
	t    *testing.T
	db   *pgxpool.Pool
	clk  *clock.Fake
	eng  *booking.Engine
	p    bookingtest.Provider
	subs *notify.Subscriptions
	out  *pushed
	work func()
}

func newPushEnv(t *testing.T) *pushEnv {
	t.Parallel()
	db, clk := dbtest.New(t), clock.NewFake(now0)
	jobs, err := river.NewClient(riverpgxv5.New(db), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	hooks := &notify.Hooks{Jobs: jobs, Clock: clk, Queue: notify.QueueName("test")}
	eng, err := booking.New(booking.Config{DB: db, Clock: clk, TokenKey: bookingtest.TokenKey, Hooks: hooks})
	if err != nil {
		t.Fatal(err)
	}
	e := &pushEnv{t: t, db: db, clk: clk, eng: eng, p: bookingtest.NewProvider(t, db), subs: &notify.Subscriptions{DB: db, Hooks: hooks}, out: &pushed{got: map[string][]notify.Payload{}, gone: map[string]bool{}}}
	sender := &notify.Sender{DB: db, Clock: clk, Engine: eng, Pusher: e.out}
	// work does every waiting job in order, whatever its planned time.
	e.work = func() {
		t.Helper()
		type row struct {
			id   int64
			kind string
			args []byte
		}
		rows, err := db.Query(t.Context(), `SELECT id, kind, args FROM river_job WHERE queue = 'notify_test' ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (x row, err error) { return x, r.Scan(&x.id, &x.kind, &x.args) })
		if err != nil {
			t.Fatal(err)
		}
		meta := &rivertype.JobRow{CreatedAt: clk.Now()}
		for _, j := range list {
			if j.kind == "notify.push" {
				a := notify.PushArgs{}
				_ = json.Unmarshal(j.args, &a)
				err = (&notify.PushWorker{Sender: sender}).Work(t.Context(), &river.Job[notify.PushArgs]{JobRow: meta, Args: a})
			} else {
				a := notify.ReminderArgs{}
				_ = json.Unmarshal(j.args, &a)
				err = (&notify.ReminderWorker{Sender: sender}).Work(t.Context(), &river.Job[notify.ReminderArgs]{JobRow: meta, Args: a})
			}
			if err != nil {
				t.Error(err)
			}
			if _, err := db.Exec(t.Context(), `DELETE FROM river_job WHERE id = $1`, j.id); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Cleanup(func() { bookingtest.AssertInvariants(t, db) })
	return e
}

const host = "https://fcm.googleapis.com/fcm/send/"

func (e *pushEnv) follow(name string, b *booking.Booking) {
	e.t.Helper()
	if err := e.subs.Follow(e.t.Context(), e.p.Provider.ID, b, host+name, strings.Repeat("k", 87), strings.Repeat("a", 22)); err != nil {
		e.t.Fatal(err)
	}
}

// took returns the titles a browser got since the last call.
func (e *pushEnv) took(name string) []string {
	var out []string
	for _, m := range e.out.got[host+name] {
		out = append(out, m.Title)
	}
	delete(e.out.got, host+name)
	return out
}

func (e *pushEnv) want(name string, titles ...string) {
	e.t.Helper()
	if got := e.took(name); !slices.Equal(got, titles) {
		e.t.Errorf("%s got %q, want %q", name, got, titles)
	}
}

func TestPush(t *testing.T) {
	e := newPushEnv(t)
	svc := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	at := func(h int) store.Slot { return e.p.Slot(t, svc, now0.Add(time.Duration(48+h)*time.Hour)) }
	n := 0
	book := func(s store.Slot, via booking.Via) booking.Booking {
		t.Helper()
		n++
		c, err := e.eng.Create(t.Context(), booking.CreateInput{
			ProviderID: e.p.Provider.ID, SlotID: s.ID, Quantity: 1, Via: via, IdempotencyKey: strings.Repeat("k", 16) + string(rune('a'+n)),
			Customer: booking.CustomerInput{Name: "Rahim", Phone: "+8801711000001"},
		})
		if err != nil {
			t.Fatal(err)
		}
		return c.Booking
	}
	a := book(at(0), booking.ViaOnline)
	if c := bookingtest.Count(t, e.db, `SELECT count(*) FROM river_job`); c != 0 {
		t.Error("a job was queued with nobody to tell")
	}
	e.follow("owner", nil)
	e.follow("owner", nil) // again: replaced, not doubled
	e.follow("rahim", &a)
	b := book(at(1), booking.ViaOnline)
	e.follow("rahim", &b) // one browser, two bookings
	book(at(2), booking.ViaProvider)
	if _, err := e.eng.Reschedule(t.Context(), booking.RescheduleInput{ProviderID: b.ProviderID, BookingID: b.ID, NewSlotID: at(5).ID, Actor: booking.Provider}); err != nil {
		t.Fatal(err)
	}
	e.work() // includes the reminders: too early for none, the old time of b is stale
	e.want("owner", "New booking")
	e.want("rahim", "See you soon at "+e.p.Provider.Name, "Your booking has a new time", "See you soon at "+e.p.Provider.Name)

	if _, err := e.eng.SendMessage(t.Context(), a.ProviderID, a.ID, "Bring a towel", booking.Provider); err != nil {
		t.Fatal(err)
	}
	if _, err := e.eng.Cancel(t.Context(), booking.CancelInput{ProviderID: a.ProviderID, BookingID: a.ID, Actor: booking.Customer}); err != nil {
		t.Fatal(err)
	}
	e.work()
	e.want("owner", "Booking cancelled")
	if m := e.out.got[host+"rahim"]; len(m) != 1 || !strings.HasPrefix(m[0].URL, "/b/") || strings.Contains(m[0].Body, "towel") ||
		m[0].Bangla.Title == "" || m[0].Bangla.Title == m[0].Title {
		t.Errorf("message push %+v", m)
	}
	e.took("rahim")

	// A rolled-back change tells nobody.
	if _, err := e.eng.Cancel(t.Context(), booking.CancelInput{ProviderID: a.ProviderID, BookingID: a.ID, Actor: booking.Provider}); err == nil {
		t.Fatal("cancelled twice")
	}
	e.work()
	e.want("rahim")

	// A dead address is forgotten everywhere; others still get theirs.
	e.follow("tablet", &b)
	e.out.gone[host+"rahim"] = true
	if _, err := e.eng.Cancel(t.Context(), booking.CancelInput{ProviderID: b.ProviderID, BookingID: b.ID, Actor: booking.Provider}); err != nil {
		t.Fatal(err)
	}
	e.work()
	e.want("tablet", "Your booking is cancelled")
	if c := bookingtest.Count(t, e.db, `SELECT count(*) FROM push_subscriptions WHERE endpoint LIKE '%rahim'`); c != 0 {
		t.Errorf("%d dead addresses kept", c)
	}
	if err := e.subs.Unfollow(t.Context(), b.ProviderID, nil, host+"owner"); err != nil {
		t.Fatal(err)
	}
	if c := bookingtest.Count(t, e.db, `SELECT count(*) FROM push_subscriptions`); c != 1 {
		t.Errorf("%d subscriptions left, want the tablet", c)
	}
	if err := e.subs.Follow(t.Context(), b.ProviderID, nil, "https://localhost/", "", ""); !errors.Is(err, notify.ErrBadSubscription) {
		t.Errorf("bad address: %v", err)
	}
}

// The real sender, against a stand-in for the browser maker's service.
func TestWebPush(t *testing.T) {
	t.Parallel()
	status := http.StatusCreated
	var auth, body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		auth, body = r.Header.Get("Authorization"), string(b)
		w.WriteHeader(status)
	}))
	defer srv.Close()
	private, public, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	browser, _ := ecdh.P256().GenerateKey(rand.Reader)
	sub := store.PushSubscription{Endpoint: srv.URL, P256dh: base64.RawURLEncoding.EncodeToString(browser.PublicKey().Bytes()), Auth: base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef"))}
	p := notify.NewWebPush(public, private, "https://book.example")
	if err := p.Push(t.Context(), sub, []byte("private words")); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(auth, "vapid t=") || body == "" || strings.Contains(body, "private words") {
		t.Errorf("not signed or not encrypted: %q", auth)
	}
	status = http.StatusGone
	if err := p.Push(t.Context(), sub, []byte("x")); !errors.Is(err, notify.ErrGone) {
		t.Errorf("gone: %v", err)
	}
	status = http.StatusInternalServerError
	if err := p.Push(t.Context(), sub, []byte("x")); err == nil || errors.Is(err, notify.ErrGone) {
		t.Errorf("down: %v", err)
	}
}
