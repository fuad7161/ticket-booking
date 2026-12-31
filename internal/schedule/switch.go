package schedule

import (
	"context"
	"fmt"
	"slices"
	"time"

	"bookingapp/internal/booking"
	"bookingapp/internal/store"
)

// Changing one date: what is on, and its hours. Each change is one
// transaction, so customers never see half of it, and bookings already made
// are never touched.

// maxAhead is how far ahead a date can be changed, in days.
const maxAhead = 366

// Switch turns something on or off for one date.
type Switch struct {
	ServiceID  int64 // 0: every service
	ResourceID int64 // 0: everyone who does it
	Day        Date
	Minute     int // the start time, from local midnight; WholeDay: all of them
	On         bool
}

// pair is one service with one person or place.
type pair struct{ service, resource int64 }

// SwitchDay turns services, people and places on or off for one date.
func (g *Generator) SwitchDay(ctx context.Context, providerID int64, in Switch, by booking.Actor) error {
	return g.changeDays(ctx, providerID, in.Day, in.Day, by, func(q *store.Queries, plan *Plan) (change, error) {
		pairs := plan.pairs(in.ServiceID, in.ResourceID)
		// A single time belongs to one service with one person or place.
		if len(pairs) == 0 || (in.Minute != WholeDay && (len(pairs) > 1 || in.Minute < 0 || in.Minute >= 1440)) {
			return change{}, ErrNotFound
		}
		day := in.Day.midnightUTC()
		off := store.InsertDayOffsParams{ProviderID: providerID, Day: day}
		add := func(p pair, minute int) {
			off.ServiceIds, off.ResourceIds, off.Minutes = append(off.ServiceIds, p.service), append(off.ResourceIds, p.resource), append(off.Minutes, int16(minute))
		}
		clear := store.ClearDayOffsParams{ProviderID: providerID, Day: day}
		for _, p := range pairs {
			clear.ServiceIds, clear.ResourceIds = append(clear.ServiceIds, p.service), append(clear.ResourceIds, p.resource)
			switch whole := plan.offs[offKey{p.service, p.resource, in.Day, WholeDay}]; {
			case in.Minute == WholeDay:
				if !in.On {
					add(p, WholeDay)
				}
			case !in.On:
				if !whole {
					add(p, in.Minute)
				}
			case whole:
				// Only this time is on: the day's switch becomes one for
				// each of the other times.
				svc := plan.service(p.service)
				for _, t := range plan.Times(svc, p.resource, in.Day) {
					if t.Minute != in.Minute {
						add(p, t.Minute)
					}
				}
			}
		}
		if in.Minute != WholeDay && !plan.offs[offKey{pairs[0].service, pairs[0].resource, in.Day, WholeDay}] {
			minute := int16(in.Minute)
			clear.StartMinute = &minute
		}
		if in.On || in.Minute == WholeDay {
			if err := q.ClearDayOffs(ctx, clear); err != nil {
				return change{}, err
			}
		}
		if len(off.Minutes) > 0 {
			if err := q.InsertDayOffs(ctx, off); err != nil {
				return change{}, err
			}
		}
		c := change{services: services(pairs), action: "day.switch", after: map[string]any{
			"day": in.Day.String(), "service_id": in.ServiceID, "resource_id": in.ResourceID, "minute": in.Minute, "on": in.On,
		}}
		if in.On {
			c.reopen = func(s store.Slot) bool {
				at := s.StartTime.In(plan.Loc)
				return slices.Contains(pairs, pair{s.ServiceID, s.ResourceID}) && (in.Minute == WholeDay || in.Minute == at.Hour()*60+at.Minute())
			}
		}
		return c, nil
	})
}

// SetDayHours gives services their own hours for one date, or (nil) the
// weekly ones again.
func (g *Generator) SetDayHours(ctx context.Context, providerID int64, serviceIDs []int64, day Date, w *Window, by booking.Actor) error {
	return g.changeDays(ctx, providerID, day, day, by, func(q *store.Queries, plan *Plan) (change, error) {
		for _, id := range serviceIDs {
			if plan.service(id).ID == 0 {
				return change{}, ErrNotFound
			}
			var err error
			if w == nil {
				err = q.DeleteDayHours(ctx, store.DeleteDayHoursParams{ProviderID: providerID, ServiceID: id, Day: day.midnightUTC()})
			} else {
				err = q.SetDayHours(ctx, store.SetDayHoursParams{ProviderID: providerID, ServiceID: id, Day: day.midnightUTC(), StartMinute: int16(w.Start), EndMinute: int16(w.End)})
			}
			if err != nil {
				return change{}, err
			}
		}
		return change{services: serviceIDs, action: "day.hours", after: map[string]any{"day": day.String(), "service_ids": serviceIDs, "hours": w}}, nil
	})
}

// CopyDay makes other dates like this one: the same switches and the same
// special hours. A date without special hours keeps its weekly ones.
func (g *Generator) CopyDay(ctx context.Context, providerID int64, from Date, to []Date, by booking.Actor) error {
	to = slices.DeleteFunc(slices.Clone(to), func(d Date) bool { return d == from })
	if len(to) == 0 {
		return nil
	}
	first, last := from, from
	for _, d := range to {
		if d.Before(first) {
			first = d
		}
		if last.Before(d) {
			last = d
		}
	}
	return g.changeDays(ctx, providerID, first, last, by, func(q *store.Queries, plan *Plan) (change, error) {
		pairs := plan.pairs(0, 0)
		clear := store.ClearDayOffsParams{ProviderID: providerID}
		off := store.InsertDayOffsParams{ProviderID: providerID}
		for _, p := range pairs {
			clear.ServiceIds, clear.ResourceIds = append(clear.ServiceIds, p.service), append(clear.ResourceIds, p.resource)
		}
		for k := range plan.offs {
			if k.day == from && slices.Contains(pairs, pair{k.service, k.resource}) {
				off.ServiceIds, off.ResourceIds, off.Minutes = append(off.ServiceIds, k.service), append(off.ResourceIds, k.resource), append(off.Minutes, int16(k.minute))
			}
		}
		days := make([]string, 0, len(to))
		for _, d := range to {
			days = append(days, d.String())
			clear.Day, off.Day = d.midnightUTC(), d.midnightUTC()
			if err := q.ClearDayOffs(ctx, clear); err != nil {
				return change{}, err
			}
			if len(off.Minutes) > 0 {
				if err := q.InsertDayOffs(ctx, off); err != nil {
					return change{}, err
				}
			}
			for _, svc := range plan.Services {
				w, special := plan.Special(svc.ID, from)
				_, had := plan.Special(svc.ID, d)
				var err error
				switch {
				case special:
					err = q.SetDayHours(ctx, store.SetDayHoursParams{ProviderID: providerID, ServiceID: svc.ID, Day: d.midnightUTC(), StartMinute: int16(w.Start), EndMinute: int16(w.End)})
				case had:
					err = q.DeleteDayHours(ctx, store.DeleteDayHoursParams{ProviderID: providerID, ServiceID: svc.ID, Day: d.midnightUTC()})
				}
				if err != nil {
					return change{}, err
				}
			}
		}
		return change{
			services: services(pairs), action: "day.copy", after: map[string]any{"from": from.String(), "to": days},
			reopen: func(s store.Slot) bool { return slices.Contains(to, DateOf(s.StartTime.In(plan.Loc))) },
		}, nil
	})
}

// change is what a function given to changeDays did.
type change struct {
	services []int64 // whose times change
	action   string  // for the audit log
	after    any
	reopen   func(store.Slot) bool // see Generator.sync
}

// changeDays runs f with everything locked, writes the audit entry, and makes
// the slots from first to last match.
func (g *Generator) changeDays(ctx context.Context, providerID int64, first, last Date, by booking.Actor, f func(*store.Queries, *Plan) (change, error)) error {
	return g.locked(ctx, providerID, func(q *store.Queries) error {
		plan, err := loadPlan(ctx, q, providerID, first, last)
		if err != nil {
			return err
		}
		today := DateOf(g.clock.Now().In(plan.Loc))
		if first.Before(today) {
			return ErrInPast
		}
		if today.AddDays(maxAhead).Before(last) {
			return ErrTooFar
		}
		c, err := f(q, plan)
		if err != nil {
			return err
		}
		entity, id := "provider", providerID
		if len(c.services) == 1 {
			entity, id = "service", c.services[0]
		}
		if err := booking.AuditTx(ctx, q, providerID, by, c.action, entity, id, nil, c.after); err != nil {
			return err
		}
		if plan, err = loadPlan(ctx, q, providerID, first, last); err != nil {
			return err
		}
		for _, id := range c.services {
			if _, err := g.sync(ctx, q, plan, plan.service(id), plan.midnight(last.AddDays(1)), by, c.reopen); err != nil {
				return fmt.Errorf("service %d: %w", id, err)
			}
		}
		return nil
	})
}

// dayPlan is the plan of the local date of a time.
func (g *Generator) dayPlan(ctx context.Context, q *store.Queries, providerID int64, at time.Time) (*Plan, error) {
	provider, err := q.GetProvider(ctx, providerID)
	if err != nil {
		return nil, notFound(err)
	}
	loc, err := time.LoadLocation(provider.Timezone)
	if err != nil {
		return nil, err
	}
	d := DateOf(at.In(loc))
	return loadPlan(ctx, q, providerID, d, d)
}

// pairs lists who does what, for one service or person, or (0) all.
func (p *Plan) pairs(serviceID, resourceID int64) []pair {
	var out []pair
	for _, svc := range p.Services {
		if serviceID != 0 && svc.ID != serviceID {
			continue
		}
		for _, r := range p.Who(svc.ID) {
			if resourceID == 0 || r.ID == resourceID {
				out = append(out, pair{svc.ID, r.ID})
			}
		}
	}
	return out
}

func (p *Plan) service(id int64) store.Service {
	for _, svc := range p.Services {
		if svc.ID == id {
			return svc
		}
	}
	return store.Service{}
}

func services(pairs []pair) []int64 {
	var out []int64
	for _, p := range pairs {
		if !slices.Contains(out, p.service) {
			out = append(out, p.service)
		}
	}
	return out
}
