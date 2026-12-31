package schedule

import (
	"context"
	"fmt"
	"slices"
	"time"

	"bookingapp/internal/store"
)

// Plan is what a business offers on some dates, before anyone books: its
// weekly hours, the dates with other hours, and what is switched off.
type Plan struct {
	Loc      *time.Location
	Services []store.Service  // active ones
	People   []store.Resource // active ones

	provider store.Provider
	first    Date // switches and special hours are loaded for these dates
	last     Date
	does     map[[2]int64]bool // service, resource
	rules    map[int64][]store.AvailabilityRule
	offs     map[offKey]bool
	hours    map[dayKey]Window
	starts   map[startsKey][]Time
}

// Window is one opening, in minutes from local midnight.
type Window struct{ Start, End int }

// Time is one start time on offer.
type Time struct {
	Start  time.Time // UTC
	Minute int       // from local midnight
}

// WholeDay is the minute of a switch for all times of a day.
const WholeDay = -1

type (
	dayKey struct {
		service int64
		day     Date
	}
	offKey struct {
		service, resource int64
		day               Date
		minute            int
	}
	startsKey struct {
		service, resource int64 // resource 0: whoever has no hours of their own
		day               Date
	}
)

// Plan loads what a business offers from first to last.
func (g *Generator) Plan(ctx context.Context, providerID int64, first, last Date) (*Plan, error) {
	return loadPlan(ctx, store.New(g.db), providerID, first, last)
}

func loadPlan(ctx context.Context, q *store.Queries, providerID int64, first, last Date) (*Plan, error) {
	provider, err := q.GetProvider(ctx, providerID)
	if err != nil {
		return nil, notFound(err)
	}
	loc, err := time.LoadLocation(provider.Timezone)
	if err != nil {
		return nil, fmt.Errorf("provider %d timezone %q: %w", providerID, provider.Timezone, err)
	}
	p := &Plan{
		Loc: loc, provider: provider, first: first, last: last,
		does: map[[2]int64]bool{}, rules: map[int64][]store.AvailabilityRule{},
		offs: map[offKey]bool{}, hours: map[dayKey]Window{}, starts: map[startsKey][]Time{},
	}
	if p.Services, err = q.ListActiveServices(ctx, providerID); err != nil {
		return nil, err
	}
	all, err := q.ListResources(ctx, providerID)
	if err != nil {
		return nil, err
	}
	p.People = slices.DeleteFunc(all, func(r store.Resource) bool { return r.ArchivedAt != nil })
	links, err := q.ListServiceLinks(ctx, providerID)
	if err != nil {
		return nil, err
	}
	for _, l := range links {
		p.does[[2]int64{l.ServiceID, l.ResourceID}] = true
	}
	rules, err := q.ListProviderRules(ctx, providerID)
	if err != nil {
		return nil, err
	}
	for _, r := range rules {
		p.rules[r.ServiceID] = append(p.rules[r.ServiceID], r)
	}
	offs, err := q.ListDayOffs(ctx, store.ListDayOffsParams{ProviderID: providerID, FirstDay: first.midnightUTC(), LastDay: last.midnightUTC()})
	if err != nil {
		return nil, err
	}
	for _, o := range offs {
		minute := WholeDay
		if o.StartMinute != nil {
			minute = int(*o.StartMinute)
		}
		p.offs[offKey{o.ServiceID, o.ResourceID, DateOf(o.Day), minute}] = true
	}
	hours, err := q.ListDayHours(ctx, store.ListDayHoursParams{ProviderID: providerID, FirstDay: first.midnightUTC(), LastDay: last.midnightUTC()})
	if err != nil {
		return nil, err
	}
	for _, h := range hours {
		p.hours[dayKey{h.ServiceID, DateOf(h.Day)}] = Window{int(h.StartMinute), int(h.EndMinute)}
	}
	return p, nil
}

// Does reports whether this person or place does this service.
func (p *Plan) Does(serviceID, resourceID int64) bool {
	return p.does[[2]int64{serviceID, resourceID}]
}

// Who is everyone who does a service.
func (p *Plan) Who(serviceID int64) []store.Resource {
	var out []store.Resource
	for _, r := range p.People {
		if p.Does(serviceID, r.ID) {
			out = append(out, r)
		}
	}
	return out
}

// Special is a service's own hours for one date, if it has them.
func (p *Plan) Special(serviceID int64, d Date) (Window, bool) {
	w, ok := p.hours[dayKey{serviceID, d}]
	return w, ok
}

// Off reports whether a time is switched off. With WholeDay it asks for the
// day's own switch, not whether every time happens to be off.
func (p *Plan) Off(serviceID, resourceID int64, d Date, minute int) bool {
	return p.offs[offKey{serviceID, resourceID, d, WholeDay}] || p.offs[offKey{serviceID, resourceID, d, minute}]
}

// Times are the start times the hours offer on a date with one person or
// place, also those switched off. The caller checks Does.
func (p *Plan) Times(svc store.Service, resourceID int64, d Date) []Time {
	key := startsKey{svc.ID, 0, d}
	special, has := p.Special(svc.ID, d)
	if !has && slices.ContainsFunc(p.rules[svc.ID], func(r store.AvailabilityRule) bool { return r.ResourceID != nil && *r.ResourceID == resourceID }) {
		key.resource = resourceID
	}
	if t, ok := p.starts[key]; ok {
		return t
	}
	rules := []Rule{{Weekday: d.Weekday(), Start: special.Start, End: special.End}}
	if !has {
		rules = rulesFor(p.rules[svc.ID], resourceID)
	}
	var out []Time
	for _, s := range Starts(rules, p.Loc, minutes(svc.DurationMinutes), d, d) {
		at := s.In(p.Loc)
		out = append(out, Time{Start: s, Minute: at.Hour()*60 + at.Minute()})
	}
	p.starts[key] = out
	return out
}

// horizon is the last local date a service gets times for: one day more than
// customers can book, so the last day is never half empty.
func (p *Plan) horizon(svc store.Service, now time.Time) Date {
	return DateOf(now.In(p.Loc)).AddDays(int(svc.MaxAdvanceDays) + 1)
}

// offers is every start time of a service after now, on the plan's dates up
// to the service's horizon, and whether it is switched on.
func (p *Plan) offers(svc store.Service, now time.Time) map[slotKey]offer {
	out := map[slotKey]offer{}
	if svc.ArchivedAt != nil || p.provider.ArchivedAt != nil {
		return out
	}
	last := p.horizon(svc, now)
	if p.last.Before(last) {
		last = p.last
	}
	for _, r := range p.Who(svc.ID) {
		for d := p.first; !last.Before(d); d = d.AddDays(1) {
			for _, t := range p.Times(svc, r.ID, d) {
				if t.Start.After(now) {
					out[slotKey{r.ID, t.Start.Unix()}] = offer{start: t.Start, on: !p.Off(svc.ID, r.ID, d, t.Minute)}
				}
			}
		}
	}
	return out
}

type offer struct {
	start time.Time
	on    bool
}

// offAt reports whether the time a slot starts at is switched off.
func (p *Plan) offAt(s store.Slot) bool {
	at := s.StartTime.In(p.Loc)
	return p.Off(s.ServiceID, s.ResourceID, DateOf(at), at.Hour()*60+at.Minute())
}

// midnight is the start of a local date.
func (p *Plan) midnight(d Date) time.Time {
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, p.Loc)
}
