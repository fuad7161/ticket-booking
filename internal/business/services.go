package business

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"bookingapp/internal/booking"
	"bookingapp/internal/i18n"
	"bookingapp/internal/platform/money"
	"bookingapp/internal/store"
)

// ServiceInput is the service form.
type ServiceInput struct {
	Name        string
	Description string
	Price       string // as typed; empty: free
	Minutes     int
	Group       bool    // classes and events: many customers at once
	People      []int64 // who or what does it; ignored when there is only one
	// NewPlaces makes this many people or places and gives them this
	// service. On a business's first service it is how many there are.
	NewPlaces int

	Spots         int // customers at the same time, for each person or place
	MaxPerBooking int
	BufferMinutes int
	NoticeMinutes int // online booking closes this long before
	AdvanceDays   int
	CutoffMinutes int // online cancellation closes this long before
}

// Defaults are the starting values of the two kinds of service.
func Defaults(group bool) ServiceInput {
	in := ServiceInput{Minutes: 30, Spots: 1, MaxPerBooking: 1, NoticeMinutes: 120, AdvanceDays: 30, CutoffMinutes: 1440}
	if group {
		in.Group, in.Minutes, in.Spots, in.MaxPerBooking = true, 60, 20, 5
	}
	return in
}

func (in ServiceInput) check(currency string, v Invalid) (name string, price *int64) {
	name, problem := cleanName(in.Name)
	if !problem.Empty() {
		v["name"] = problem
	}
	if utf8.RuneCountInString(in.Description) > 2000 || !utf8.ValidString(in.Description) || strings.ContainsRune(in.Description, 0) {
		v["description"] = i18n.Say("Use 2,000 letters or fewer.")
	}
	price, err := money.Parse(in.Price, currency)
	if err != nil {
		v["price"] = i18n.Say("Enter a number, like 500. Leave it empty if it's free.")
	}
	between := func(field string, n, low, high int) {
		if n < low || n > high {
			v[field] = i18n.Say("Enter a number from %d to %d.", low, high)
		}
	}
	between("minutes", in.Minutes, 5, 1440)
	between("spots", in.Spots, 1, 1000)
	between("max", in.MaxPerBooking, 1, 100)
	between("buffer", in.BufferMinutes, 0, 240)
	between("notice", in.NoticeMinutes, 0, 43200)
	between("advance", in.AdvanceDays, 1, 365)
	between("cutoff", in.CutoffMinutes, 0, 43200)
	if v["spots"].Empty() && v["max"].Empty() && in.MaxPerBooking > in.Spots {
		v["max"] = i18n.Say("This can't be more than the %d available.", in.Spots)
	}
	return name, price
}

// SaveService creates a service (id 0) or changes one, then updates its
// times. Changes apply to times nobody has booked. A new service starts with
// the hours of the last similar one.
func (s *Service) SaveService(ctx context.Context, providerID, id int64, in ServiceInput) (store.Service, error) {
	var svc store.Service
	err := s.change(ctx, providerID, func(q *store.Queries, p store.Provider) error {
		v := Invalid{}
		name, price := in.check(p.Currency, v)
		people, err := activePeople(ctx, q, providerID)
		if err != nil {
			return err
		}
		var does []int64
		for _, r := range people {
			if len(people) == 1 || slices.Contains(in.People, r.ID) {
				does = append(does, r.ID)
			}
		}
		unused, err := unusedPlaceholder(ctx, q, p, people)
		if err != nil {
			return err
		}
		if in.NewPlaces > 0 && len(people) == 1 && id == 0 && unused == nil {
			does = nil // new places only: the one there belongs to other services
			if slices.Contains(in.People, people[0].ID) {
				does = append(does, people[0].ID)
			}
		}
		if in.NewPlaces < 0 || in.NewPlaces+len(people) > 50 {
			v["count"] = i18n.Say("Enter a number. You can have up to 50 in total.")
		}
		if len(does) == 0 && in.NewPlaces == 0 {
			v["people"] = i18n.Say("Choose at least one.")
		}
		preset := "appointment"
		if in.Group {
			preset = "ticket"
		}

		var before any
		action := "service.create"
		if id != 0 {
			old, err := q.GetService(ctx, store.GetServiceParams{ID: id, ProviderID: providerID})
			if err != nil {
				return notFound(err)
			}
			before, action = old, "service.update"
			if in.Group && v["minutes"].Empty() {
				if err := s.fitSessions(ctx, q, old, in.Minutes, v); err != nil {
					return err
				}
			}
		}
		if err := v.orNil(); err != nil {
			return err
		}

		if in.NewPlaces > 0 {
			made, err := makePlaces(ctx, q, p, people, unused, does, name, in.NewPlaces)
			if err != nil {
				return err
			}
			does = append(does, made...)
		}

		c := store.CreateServiceParams{
			ProviderID: providerID, Name: name, Description: strings.TrimSpace(in.Description), PriceMinor: price,
			DurationMinutes: int32(in.Minutes), BufferAfterMinutes: int32(in.BufferMinutes),
			Capacity: int32(in.Spots), MaxPerBooking: int32(in.MaxPerBooking), ReservesTime: in.Group,
			MinNoticeMinutes: int32(in.NoticeMinutes), MaxAdvanceDays: int32(in.AdvanceDays),
			CancelCutoffMinutes: int32(in.CutoffMinutes), Preset: preset,
		}
		if id == 0 {
			if svc, err = q.CreateService(ctx, c); err != nil {
				return err
			}
			if err := copyHours(ctx, q, svc); err != nil {
				return err
			}
		} else {
			if svc, err = q.UpdateService(ctx, store.UpdateServiceParams{
				ID: id, ProviderID: providerID, Name: c.Name, Description: c.Description, PriceMinor: c.PriceMinor,
				DurationMinutes: c.DurationMinutes, BufferAfterMinutes: c.BufferAfterMinutes, Capacity: c.Capacity,
				MaxPerBooking: c.MaxPerBooking, ReservesTime: c.ReservesTime, MinNoticeMinutes: c.MinNoticeMinutes,
				MaxAdvanceDays: c.MaxAdvanceDays, CancelCutoffMinutes: c.CancelCutoffMinutes, Preset: c.Preset,
			}); err != nil {
				return notFound(err)
			}
			if err := q.UnlinkServiceResources(ctx, store.UnlinkServiceResourcesParams{ProviderID: providerID, ServiceID: id}); err != nil {
				return err
			}
		}
		for _, r := range does {
			if err := q.LinkServiceResource(ctx, store.LinkServiceResourceParams{ProviderID: providerID, ServiceID: svc.ID, ResourceID: r}); err != nil {
				return err
			}
		}
		if err := nameShared(ctx, q, p); err != nil {
			return err
		}
		return booking.AuditTx(ctx, q, providerID, booking.Provider, action, "service", svc.ID, before,
			map[string]any{"service": svc, "people": does})
	})
	if err != nil {
		return svc, err
	}
	return svc, s.sync(ctx, providerID, svc.ID)
}

// unusedPlaceholder returns the one person or place every business starts
// with, while it still has the business's name and does nothing.
func unusedPlaceholder(ctx context.Context, q *store.Queries, p store.Provider, people []store.Resource) (*store.Resource, error) {
	if len(people) != 1 || people[0].Name != p.Name {
		return nil, nil
	}
	links, err := q.ListServiceLinks(ctx, p.ID)
	if err != nil || slices.ContainsFunc(links, func(l store.ListServiceLinksRow) bool { return l.ResourceID == people[0].ID }) {
		return nil, err
	}
	return &people[0], nil
}

// makePlaces adds n people or places called "Badminton 1", "Badminton 2".
// The one a business starts with counts as the first when it is unused, and
// gets such a name too as soon as customers could see it next to others.
func makePlaces(ctx context.Context, q *store.Queries, p store.Provider, people []store.Resource, unused *store.Resource, does []int64, service string, n int) ([]int64, error) {
	t := FindType(p.BusinessType)
	all, err := q.ListResources(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	taken := map[string]bool{}
	for _, r := range all {
		taken[strings.ToLower(r.Name)] = true
	}
	name := func(service string) string {
		noun := t.Noun
		if noun == "" && t.Place != "" && slices.ContainsFunc(all, func(r store.Resource) bool {
			return slices.Contains(does, r.ID) && strings.HasPrefix(r.Name, t.Place+" ") && numbered.MatchString(r.Name)
		}) {
			noun = t.Place // its other places have such names, see nameShared
		}
		if noun == "" {
			noun = placeNoun(service)
		}
		for i := 1; ; i++ {
			candidate := strings.TrimSpace(fmt.Sprintf("%s %d", noun, i))
			if key := strings.ToLower(candidate); !taken[key] {
				taken[key] = true
				return candidate
			}
		}
	}
	if len(people) == 1 && people[0].Name == p.Name && (t.OwnPlaces || n > 1 || unused == nil) {
		first := people[0]
		uses := service
		if unused == nil { // named after what it is already used for
			if uses, err = firstServiceOf(ctx, q, first); err != nil {
				return nil, err
			}
		}
		to := name(uses)
		if _, err := q.RenameResource(ctx, store.RenameResourceParams{ID: first.ID, ProviderID: p.ID, Name: to}); err != nil {
			return nil, err
		}
		if err := booking.AuditTx(ctx, q, p.ID, booking.Provider, "resource.rename", "resource", first.ID,
			map[string]any{"name": first.Name}, map[string]any{"name": to}); err != nil {
			return nil, err
		}
	}
	if unused != nil {
		n-- // SaveService already gives it the service
	}
	var out []int64
	for range n {
		r, err := q.CreateResource(ctx, store.CreateResourceParams{ProviderID: p.ID, Name: name(service)})
		if err != nil {
			return nil, err
		}
		if err := booking.AuditTx(ctx, q, p.ID, booking.Provider, "resource.create", "resource", r.ID, nil, map[string]any{"name": r.Name}); err != nil {
			return nil, err
		}
		out = append(out, r.ID)
	}
	return out, nil
}

// placeNoun is "Football" for "Football, 2 hours".
func placeNoun(service string) string {
	noun, _, _ := strings.Cut(service, ",")
	if r := []rune(noun); len(r) > 80 {
		noun = string(r[:80])
	}
	return strings.TrimSpace(noun)
}

// firstServiceOf names the oldest service a person or place does.
func firstServiceOf(ctx context.Context, q *store.Queries, r store.Resource) (string, error) {
	links, err := q.ListServiceLinks(ctx, r.ProviderID)
	if err != nil {
		return "", err
	}
	for _, l := range links { // by service ID
		if l.ResourceID == r.ID {
			svc, err := q.GetService(ctx, store.GetServiceParams{ID: l.ServiceID, ProviderID: r.ProviderID})
			return svc.Name, err
		}
	}
	return r.Name, nil
}

// fitSessions gives a group service's weekly sessions their new length, if
// they still fit.
func (s *Service) fitSessions(ctx context.Context, q *store.Queries, svc store.Service, length int, v Invalid) error {
	rules, err := q.ListServiceRules(ctx, store.ListServiceRulesParams{ProviderID: svc.ProviderID, ServiceID: svc.ID})
	if err != nil {
		return err
	}
	byWho := map[int64][]Hours{}
	for _, r := range rules {
		who := int64(0)
		if r.ResourceID != nil {
			who = *r.ResourceID
		}
		byWho[who] = append(byWho[who], Hours{time.Weekday(r.Weekday), int(r.StartMinute), int(r.StartMinute) + length})
	}
	for _, hours := range byWho {
		if problem := checkHours(hours, true); !problem.Empty() {
			v["minutes"] = i18n.Say("That's too long for your weekly sessions. %s", problem)
			return nil
		}
	}
	return q.SetRulesOneSession(ctx, store.SetRulesOneSessionParams{
		ProviderID: svc.ProviderID, ServiceID: svc.ID, DurationMinutes: int32(length),
	})
}

// copyHours starts a new one-at-a-time service with the shared hours of the
// newest other one. Sessions are not copied: classes rarely share times.
func copyHours(ctx context.Context, q *store.Queries, svc store.Service) error {
	if svc.Preset != "appointment" {
		return nil
	}
	all, err := q.ListActiveServices(ctx, svc.ProviderID)
	if err != nil {
		return err
	}
	slices.SortFunc(all, func(a, b store.Service) int { return cmp.Compare(b.ID, a.ID) })
	for _, other := range all {
		if other.ID == svc.ID || other.Preset != svc.Preset {
			continue
		}
		rules, err := q.ListServiceRules(ctx, store.ListServiceRulesParams{ProviderID: svc.ProviderID, ServiceID: other.ID})
		if err != nil {
			return err
		}
		var hours []Hours
		for _, r := range rules {
			if r.ResourceID == nil {
				hours = append(hours, Hours{time.Weekday(r.Weekday), int(r.StartMinute), int(r.EndMinute)})
			}
		}
		if len(hours) > 0 {
			return setHours(ctx, q, svc.ProviderID, svc.ID, nil, hours)
		}
	}
	return nil
}

// ArchiveService hides a service from customers, or brings it back. Its
// bookings stay.
func (s *Service) ArchiveService(ctx context.Context, providerID, id int64, archive bool) error {
	err := s.change(ctx, providerID, func(q *store.Queries, _ store.Provider) error {
		p := store.SetServiceArchivedParams{ID: id, ProviderID: providerID}
		action := "service.unarchive"
		if archive {
			now := s.clock.Now()
			p.ArchivedAt, action = &now, "service.archive"
		}
		n, err := q.SetServiceArchived(ctx, p)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return booking.AuditTx(ctx, q, providerID, booking.Provider, action, "service", id, nil, nil)
	})
	if err != nil {
		return err
	}
	return s.sync(ctx, providerID, id)
}

// Hours is one opening on a weekday, in minutes from local midnight. For a
// group service it is one session, and End is set from the service's length.
type Hours struct {
	Day        time.Weekday
	Start, End int
}

// checkHours returns what is wrong, if anything.
func checkHours(hours []Hours, sessions bool) i18n.Text {
	sorted := slices.SortedFunc(slices.Values(hours), func(a, b Hours) int {
		return cmp.Or(cmp.Compare(a.Day, b.Day), cmp.Compare(a.Start, b.Start))
	})
	for i, h := range sorted {
		switch {
		case h.Day < 0 || h.Day > 6 || h.Start < 0 || h.Start > 1439:
			return i18n.Say("Check the times.")
		case h.End > 1440 && sessions:
			return i18n.Say("The %s session would run past midnight.", h.Day)
		case h.End <= h.Start || h.End > 1440:
			return i18n.Say("On %s, closing must be after opening. Open past midnight? Close at 12:00 AM and add the early hours to the next day.", h.Day)
		case i > 0 && sorted[i-1].Day == h.Day && sorted[i-1].End > h.Start:
			return i18n.Say("Two times on %s overlap.", h.Day)
		}
	}
	return i18n.Text{}
}

// HoursInput is the weekly hours form.
type HoursInput struct {
	ServiceID int64
	PersonID  int64 // hours of one person or place instead of the shared ones; 0: shared
	Hours     []Hours
	// AllServices also sets them for every other one-at-a-time service.
	AllServices bool
}

// SaveHours replaces weekly hours. No hours for a person means they follow
// the shared ones.
func (s *Service) SaveHours(ctx context.Context, providerID int64, in HoursInput) error {
	var changed []int64
	err := s.change(ctx, providerID, func(q *store.Queries, _ store.Provider) error {
		svc, err := q.GetService(ctx, store.GetServiceParams{ID: in.ServiceID, ProviderID: providerID})
		if err != nil {
			return notFound(err)
		}
		group := svc.Preset == "ticket"
		hours := slices.Clone(in.Hours)
		if group {
			for i := range hours {
				hours[i].End = hours[i].Start + int(svc.DurationMinutes)
			}
		}
		if problem := checkHours(hours, group); !problem.Empty() {
			return Invalid{"hours": problem}
		}
		if len(hours) > 60 {
			return Invalid{"hours": i18n.Say("That's too many times. Use 60 or fewer.")}
		}
		if !group {
			for _, h := range hours {
				if h.End-h.Start < int(svc.DurationMinutes) {
					return Invalid{"hours": i18n.Say("%s is too short: this service takes %d minutes.", h.Day, svc.DurationMinutes)}
				}
			}
		}
		var person *int64
		if in.PersonID != 0 {
			does, err := q.ResourceDoesService(ctx, store.ResourceDoesServiceParams{ProviderID: providerID, ServiceID: svc.ID, ResourceID: in.PersonID})
			if err != nil {
				return err
			}
			if !does {
				return ErrNotFound
			}
			person = &in.PersonID
		}
		changed = []int64{svc.ID}
		if in.AllServices && !group && person == nil {
			all, err := q.ListActiveServices(ctx, providerID)
			if err != nil {
				return err
			}
			for _, other := range all {
				if other.ID != svc.ID && other.Preset == svc.Preset {
					changed = append(changed, other.ID)
				}
			}
		}
		for _, id := range changed {
			if err := setHours(ctx, q, providerID, id, person, hours); err != nil {
				return err
			}
			if err := booking.AuditTx(ctx, q, providerID, booking.Provider, "hours.update", "service", id, nil,
				map[string]any{"resource_id": person, "hours": hours}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return s.sync(ctx, providerID, changed...)
}

func setHours(ctx context.Context, q *store.Queries, providerID, serviceID int64, person *int64, hours []Hours) error {
	if err := q.DeleteServiceHours(ctx, store.DeleteServiceHoursParams{ProviderID: providerID, ServiceID: serviceID, ResourceID: person}); err != nil {
		return err
	}
	for _, h := range hours {
		if _, err := q.CreateAvailabilityRule(ctx, store.CreateAvailabilityRuleParams{
			ProviderID: providerID, ServiceID: serviceID, ResourceID: person,
			Weekday: int16(h.Day), StartMinute: int16(h.Start), EndMinute: int16(h.End),
		}); err != nil {
			return err
		}
	}
	return nil
}

// Conflicts returns the booked times that current hours no longer offer.
func (s *Service) Conflicts(ctx context.Context, providerID int64) ([]int64, error) {
	return s.gen.Conflicts(ctx, providerID)
}

// change runs one settings change at a time per business.
func (s *Service) change(ctx context.Context, providerID int64, f func(*store.Queries, store.Provider) error) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := store.New(tx)
		p, err := q.LockProvider(ctx, providerID)
		if err != nil {
			return notFound(err)
		}
		return f(q, p)
	})
}

// sync updates bookable times after a change is saved. If it fails the
// settings are still right, and the daily run catches up.
func (s *Service) sync(ctx context.Context, providerID int64, serviceIDs ...int64) error {
	for _, id := range serviceIDs {
		if _, err := s.gen.SyncService(ctx, providerID, id, booking.Provider); err != nil {
			return fmt.Errorf("update times of service %d: %w", id, err)
		}
	}
	return nil
}
