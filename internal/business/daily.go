package business

import (
	"context"
	"errors"
	"slices"

	"bookingapp/internal/booking"
	"bookingapp/internal/i18n"
	"bookingapp/internal/schedule"
)

// One date: what can be booked, and its hours. The generator does the work
// in one transaction; here is what an owner may ask and what to say.

// Plan is what the business offers from first to last.
func (s *Service) Plan(ctx context.Context, providerID int64, first, last schedule.Date) (*schedule.Plan, error) {
	p, err := s.gen.Plan(ctx, providerID, first, last)
	return p, dayError(err)
}

// SwitchDay turns services, people and places on or off for one date.
func (s *Service) SwitchDay(ctx context.Context, providerID int64, in schedule.Switch, by booking.Actor) error {
	return dayError(s.gen.SwitchDay(ctx, providerID, in, by))
}

// DayHoursInput gives one date its own hours.
type DayHoursInput struct {
	ServiceID   int64
	AllServices bool // every one-at-a-time service
	Day         schedule.Date
	Start, End  int  // minutes from local midnight
	Weekly      bool // back to the weekly hours
}

// SetDayHours changes the hours of one date. Classes have sessions instead.
func (s *Service) SetDayHours(ctx context.Context, providerID int64, in DayHoursInput, by booking.Actor) error {
	plan, err := s.Plan(ctx, providerID, in.Day, in.Day)
	if err != nil {
		return err
	}
	var ids []int64
	longest := 0
	for _, svc := range plan.Services {
		if svc.Preset == "appointment" && (svc.ID == in.ServiceID || in.AllServices) {
			ids = append(ids, svc.ID)
			longest = max(longest, int(svc.DurationMinutes))
		}
	}
	if len(ids) == 0 || (in.ServiceID != 0 && !slices.Contains(ids, in.ServiceID)) {
		return ErrNotFound
	}
	if in.Weekly {
		return dayError(s.gen.SetDayHours(ctx, providerID, ids, in.Day, nil, by))
	}
	switch {
	case in.Start < 0 || in.Start > 1439 || in.End < 0 || in.End > 1440:
		return Invalid{"day": i18n.Say("Check the times.")}
	case in.End <= in.Start:
		return Invalid{"day": i18n.Say("Closing must be after opening. Open past midnight? Close at 12:00 AM and add the early hours to the next day.")}
	case in.End-in.Start < longest:
		return Invalid{"day": i18n.Say("That is too short: one booking takes %d minutes.", longest)}
	}
	return dayError(s.gen.SetDayHours(ctx, providerID, ids, in.Day, &schedule.Window{Start: in.Start, End: in.End}, by))
}

// CopyDay makes later dates like this one: every such weekday, or (weekday
// false) every day, up to and including last.
func (s *Service) CopyDay(ctx context.Context, providerID int64, from, last schedule.Date, weekday bool, by booking.Actor) (int, error) {
	step := 1
	if weekday {
		step = 7
	}
	var to []schedule.Date
	for d := from.AddDays(step); !last.Before(d) && len(to) < 100; d = d.AddDays(step) {
		to = append(to, d)
	}
	return len(to), dayError(s.gen.CopyDay(ctx, providerID, from, to, by))
}

func dayError(err error) error {
	switch {
	case errors.Is(err, schedule.ErrInPast):
		return Invalid{"day": i18n.Say("That day is over.")}
	case errors.Is(err, schedule.ErrTooFar):
		return Invalid{"day": i18n.Say("You can plan up to a year ahead.")}
	case errors.Is(err, schedule.ErrNotFound):
		return ErrNotFound
	}
	return err
}
