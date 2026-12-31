package business

import (
	"context"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"bookingapp/internal/auth"
	"bookingapp/internal/booking"
	"bookingapp/internal/i18n"
	"bookingapp/internal/platform/phone"
	"bookingapp/internal/store"
)

// Details is "Business details", as typed. Everything but the name and the
// phone number may be empty.
type Details struct {
	Name  string
	Phone string
	Type  string // it only picks the words on the owner's pages
	// Upcoming is how many upcoming bookings one customer may have. 0 keeps
	// that limit as it is.
	Upcoming int

	About                        string // who they are, in a few sentences
	WhatsApp                     string // empty: the phone number
	Email                        string
	Address                      string
	Directions                   string // "Second floor, next to the pharmacy"
	MapPin                       string // the spot chosen on the map, see Pin
	MapLink                      string // instead of a pin; neither: a search for the address
	VisitNote                    string // what to know before coming
	Website, Facebook, Instagram string
}

// Update changes the details. The link and the timezone stay: customers have
// the link, and bookings have their times.
func (s *Service) Update(ctx context.Context, providerID int64, d Details) error {
	return s.change(ctx, providerID, func(q *store.Queries, p store.Provider) error {
		next, err := d.check(p)
		if err != nil {
			return err
		}
		if _, err := q.UpdateProvider(ctx, next); err != nil {
			return err
		}
		return booking.AuditTx(ctx, q, p.ID, booking.Provider, "provider.update", "provider", p.ID, detailsAudit(store.UpdateProviderParams{
			Name: p.Name, Phone: p.Phone, BusinessType: p.BusinessType, MaxUpcoming: p.MaxUpcoming,
			About: p.About, Whatsapp: p.Whatsapp, Email: p.Email, Address: p.Address, Directions: p.Directions, MapLink: p.MapLink, MapLat: p.MapLat, MapLng: p.MapLng,
			VisitNote: p.VisitNote, Website: p.Website, Facebook: p.Facebook, Instagram: p.Instagram,
		}), detailsAudit(next))
	})
}

func detailsAudit(p store.UpdateProviderParams) map[string]any {
	return map[string]any{
		"name": p.Name, "phone": p.Phone, "type": p.BusinessType, "max_upcoming": p.MaxUpcoming,
		"about": p.About, "whatsapp": p.Whatsapp, "email": p.Email, "address": p.Address, "directions": p.Directions, "map_link": p.MapLink, "map_pin": Pin(p.MapLat, p.MapLng),
		"visit_note": p.VisitNote, "website": p.Website, "facebook": p.Facebook, "instagram": p.Instagram,
	}
}

func (d Details) check(p store.Provider) (store.UpdateProviderParams, error) {
	v := Invalid{}
	out := store.UpdateProviderParams{
		ID: p.ID, Timezone: p.Timezone, Currency: p.Currency, BusinessType: FindType(d.Type).ID, MaxUpcoming: p.MaxUpcoming,
		About:      cleanText(d.About, 600, "about", v),
		Address:    cleanText(d.Address, 300, "address", v),
		Directions: cleanText(d.Directions, 300, "directions", v),
		VisitNote:  cleanText(d.VisitNote, 600, "visit_note", v),
	}
	name, problem := cleanName(d.Name)
	if !problem.Empty() {
		v["name"] = problem
	}
	out.Name = name

	region := phone.Region(p.Phone)
	number := func(field, typed string) string {
		n, err := phone.Parse(typed, region)
		if err != nil {
			v[field] = i18n.Say("Enter a phone number customers can call, like %s.", phone.Example(region))
		}
		return n
	}
	out.Phone = number("phone", d.Phone)
	if strings.TrimSpace(d.WhatsApp) != "" {
		if out.Whatsapp = number("whatsapp", d.WhatsApp); out.Whatsapp == out.Phone {
			out.Whatsapp = "" // follows the phone number when that changes
		}
	}
	if d.Upcoming != 0 {
		if d.Upcoming < 1 || d.Upcoming > 100 {
			v["upcoming"] = i18n.Say("Choose from 1 to 100.")
		} else {
			out.MaxUpcoming = int32(d.Upcoming)
		}
	}
	if strings.TrimSpace(d.Email) != "" {
		email, err := auth.NormalizeEmail(d.Email)
		if err != nil {
			v["email"] = i18n.Say("Enter an email address, like name@example.com.")
		}
		out.Email = email
	}
	var ok bool
	if out.MapLink, ok = webLink(d.MapLink); !ok {
		v["map_link"] = i18n.Say("Paste the link from your map app. It starts with https://")
	}
	if out.MapLat, out.MapLng, ok = readPin(d.MapPin); !ok {
		v["map_pin"] = i18n.Say("Choose the spot on the map again.")
	}
	if out.MapLat != nil && out.MapLink != "" { // only one counts: the new one
		if out.MapLink != p.MapLink {
			out.MapLat, out.MapLng = nil, nil
		} else {
			out.MapLink = ""
		}
	}
	if out.Website, ok = webLink(d.Website); !ok {
		v["website"] = i18n.Say("Enter a web address, like example.com.")
	}
	if out.Facebook, ok = profileLink(d.Facebook, "facebook.com", "fb.com", "fb.me"); !ok {
		v["facebook"] = i18n.Say("Paste the link to your page, like %s.", "facebook.com/yourpage")
	}
	if out.Instagram, ok = profileLink(d.Instagram, "instagram.com", "instagr.am"); !ok {
		v["instagram"] = i18n.Say("Paste the link to your page, like %s.", "instagram.com/yourpage")
	}
	return out, v.orNil()
}

// cleanText trims a longer text and keeps its lines.
func cleanText(s string, limit int, field string, v Invalid) string {
	s = strings.TrimSpace(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(s))
	switch {
	case !utf8.ValidString(s) || strings.ContainsRune(s, 0):
		v[field] = i18n.Say("Use normal letters.")
	case utf8.RuneCountInString(s) > limit:
		v[field] = i18n.Say("Use %d letters or fewer.", limit)
	}
	return s
}

// webLink checks a link to another site. Only http and https: it becomes a
// link on a public page, so "javascript:" and the like must never pass.
func webLink(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", true
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || len(s) > 500 || strings.ContainsAny(s, " \t\r\n\\\x00") {
		return "", false
	}
	host := u.Hostname()
	if before, after, _ := strings.Cut(host, "."); before == "" || after == "" {
		return "", false
	}
	return u.String(), true
}

var handleFormat = regexp.MustCompile(`^[A-Za-z0-9._-]{1,80}$`)

// profileLink reads a page on one site: its link, or only its name, like
// "@karimsbarber". The first host is the one used for a name.
func profileLink(s string, hosts ...string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", true
	}
	name := strings.TrimPrefix(s, "@")
	onSite := func(host string) bool {
		host = strings.ToLower(host)
		return slices.ContainsFunc(hosts, func(h string) bool { return host == h || strings.HasSuffix(host, "."+h) })
	}
	if handleFormat.MatchString(name) && !onSite(name) {
		return "https://www." + hosts[0] + "/" + name, true
	}
	link, ok := webLink(s)
	if !ok {
		return "", false
	}
	u, err := url.Parse(link)
	if err != nil || !onSite(u.Hostname()) || strings.Trim(u.Path, "/") == "" {
		return "", false
	}
	return link, true
}
