// Package business is the owner's side: setting up a business and changing
// its settings. Every change is one transaction with an audit entry, and
// bookings are never touched here (package booking does that).
package business

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"bookingapp/internal/billing"
	"bookingapp/internal/booking"
	"bookingapp/internal/i18n"
	"bookingapp/internal/platform/clock"
	"bookingapp/internal/platform/phone"
	"bookingapp/internal/schedule"
	"bookingapp/internal/store"
)

var (
	// ErrNotFound also covers other businesses' data.
	ErrNotFound = errors.New("business: not found")
	// ErrUnpaid: the owner already has an extra business that was never paid
	// for. Without this, one account could take any number of links.
	ErrUnpaid = errors.New("business: pay for the last new business first")
)

// Invalid is a form's problems: field name to a message for the owner.
type Invalid map[string]i18n.Text

func (v Invalid) Error() string {
	return fmt.Sprintf("business: invalid input: %v", map[string]i18n.Text(v))
}

// In writes the problems in a language.
func (v Invalid) In(l i18n.Lang) map[string]string {
	out := make(map[string]string, len(v))
	for field, problem := range v {
		out[field] = problem.In(l)
	}
	return out
}

func (v Invalid) orNil() error {
	if len(v) == 0 {
		return nil
	}
	return v
}

// Service changes business settings.
type Service struct {
	db    *pgxpool.Pool
	clock clock.Clock
	gen   *schedule.Generator
}

func New(db *pgxpool.Pool, clk clock.Clock, gen *schedule.Generator) *Service {
	return &Service{db: db, clock: clk, gen: gen}
}

// Input is "About your business".
type Input struct {
	Name  string
	Phone string
	Link  string // the slug; empty: made from the name. Fixed once created
	Zone  string // a Places zone
	Type  string // a Types ID
	// People are the names of who or what is booked, separated by commas.
	// Empty: only one, named after the business.
	People string
}

var slugFormat = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,48}[a-z0-9]$`)

// reserved are links the site uses or may need itself.
var reserved = strings.Fields(`about account accounts admin api app assets auth billing blog book booking bookings
business businesses contact customers dashboard docs explore favicon find healthz help home language legal login logout manage me more my new
owner owners people pricing privacy readyz reset robots search security service services settings setup share signin signup sitemap
static status support terms time-off today verify www`)

// Slug makes a link from a name: "Karim's Barber" gives "karims-barber". It
// is empty when the name has no usable letters.
func Slug(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '\'', r == '’', r == '.':
		default:
			if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
				b.WriteByte('-')
			}
		}
	}
	s := b.String()
	if len(s) > 50 {
		s = s[:50]
	}
	return strings.Trim(s, "-")
}

func cleanName(s string) (string, i18n.Text) {
	s = strings.Join(strings.Fields(s), " ")
	switch {
	case s == "":
		return s, i18n.Say("Enter a name.")
	case utf8.RuneCountInString(s) > 100:
		return s, i18n.Say("Use 100 letters or fewer.")
	case !utf8.ValidString(s) || strings.ContainsRune(s, 0):
		return "", i18n.Say("Use normal letters.")
	}
	return s, i18n.Text{}
}

func (in Input) check(v Invalid) (name, number string, place Place) {
	name, problem := cleanName(in.Name)
	if !problem.Empty() {
		v["name"] = problem
	}
	place, ok := findPlace(in.Zone)
	if !ok {
		v["zone"] = i18n.Say("Choose where your business is.")
	}
	number, err := phone.Parse(in.Phone, place.Region)
	if err != nil {
		v["phone"] = i18n.Say("Enter a phone number customers can call, like %s.", phone.Example(place.Region))
	}
	return name, number, place
}

// Create sets up the account's first business, which starts with free months,
// and who or what can be booked. A second try (double tap) returns the
// business already made.
func (s *Service) Create(ctx context.Context, accountID int64, in Input) (store.Provider, error) {
	return s.create(ctx, accountID, in, false)
}

// Add sets up another business for an owner who has one. Its page stays
// closed until it is paid for. A second try returns the one already made.
func (s *Service) Add(ctx context.Context, accountID int64, in Input) (store.Provider, error) {
	return s.create(ctx, accountID, in, true)
}

func (s *Service) create(ctx context.Context, accountID int64, in Input, extra bool) (store.Provider, error) {
	v := Invalid{}
	name, number, place := in.check(v)
	slug := strings.ToLower(strings.TrimSpace(in.Link))
	if slug == "" {
		slug = Slug(name)
	}
	if problem := linkProblem(slug); !problem.Empty() {
		v["link"] = problem
	}
	people := splitNames(in.People, name, v)
	kind := FindType(in.Type).ID
	if err := v.orNil(); err != nil {
		return store.Provider{}, err
	}
	var p store.Provider
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := store.New(tx)
		a, err := q.LockAccount(ctx, accountID)
		if err != nil {
			return notFound(err)
		}
		all, err := q.ListAccountProviders(ctx, a.ID)
		if err != nil {
			return err
		}
		plan, until := billing.Trial, s.clock.Now().AddDate(0, billing.TrialMonths, 0)
		openUntil := &until
		if extra && len(all) > 0 {
			plan, openUntil = billing.Unpaid, nil
			for _, other := range all {
				if other.Slug == slug {
					p = other
					return nil
				}
			}
			if slices.ContainsFunc(all, func(o store.Provider) bool { return o.Plan == billing.Unpaid }) {
				return ErrUnpaid
			}
		} else if len(all) > 0 {
			p = all[0]
			return nil
		}
		p, err = q.CreateProvider(ctx, store.CreateProviderParams{
			Slug: slug, Name: name, Timezone: place.Zone, Currency: place.Currency, Phone: number, BusinessType: kind,
			AccountID: &a.ID, Plan: plan, OpenUntil: openUntil,
		})
		if isUnique(err) {
			return Invalid{"link": i18n.Say(linkTaken)}
		}
		if err != nil {
			return err
		}
		for _, person := range people {
			if _, err := q.CreateResource(ctx, store.CreateResourceParams{ProviderID: p.ID, Name: person}); err != nil {
				return err
			}
		}
		if len(all) == 0 {
			if err := q.SetAccountProvider(ctx, store.SetAccountProviderParams{ID: accountID, ProviderID: p.ID}); err != nil {
				return err
			}
		}
		return booking.AuditTx(ctx, q, p.ID, booking.Provider, "provider.create", "provider", p.ID, nil,
			map[string]any{"slug": slug, "name": name, "phone": number, "timezone": place.Zone, "type": kind, "people": people, "plan": plan})
	})
	return p, err
}

// splitNames reads "Turf A, Turf B".
func splitNames(s, business string, v Invalid) []string {
	var out []string
	for part := range strings.FieldsFuncSeq(s, func(r rune) bool { return r == ',' || r == '\n' || r == '،' }) {
		if strings.TrimSpace(part) == "" {
			continue
		}
		name, problem := cleanName(part)
		if !problem.Empty() {
			v["people"] = problem
			return nil
		}
		if slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, name) }) {
			v["people"] = i18n.Say("You wrote %s twice. Give each one its own name.", name)
			return nil
		}
		out = append(out, name)
	}
	if len(out) > 50 {
		v["people"] = i18n.Say("You can have up to 50.")
	}
	if len(out) == 0 {
		out = []string{business}
	}
	return out
}

func trimTo(s string, n int) string {
	if len(s) > n {
		s = s[:n]
	}
	return strings.Trim(s, "-")
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}
