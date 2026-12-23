package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"

	"bookingapp/internal/booking"
	"bookingapp/internal/platform/clock"
	"bookingapp/internal/platform/config"
	"bookingapp/internal/platform/db"
	"bookingapp/internal/schedule"
	"bookingapp/internal/store"
)

// Demo data for development (`make seed`): one provider per preset. Running
// it again only rolls the slots forward.

type seedService struct {
	params store.CreateServiceParams
	rules  []store.CreateAvailabilityRuleParams
	by     []int           // who or what does it, as indexes of people; empty: all
	oneOff []time.Duration // one-off times, as an offset from next Saturday 00:00 local
}

type seedProvider struct {
	provider store.CreateProviderParams
	people   []string // people or places to book; empty: just the business itself
	services []seedService
}

func price(minor int64) *int64 { return &minor }

func weekly(from, to int, days ...time.Weekday) []store.CreateAvailabilityRuleParams {
	out := make([]store.CreateAvailabilityRuleParams, 0, len(days))
	for _, d := range days {
		out = append(out, store.CreateAvailabilityRuleParams{Weekday: int16(d), StartMinute: int16(from), EndMinute: int16(to)})
	}
	return out
}

func hourly(name string, minutes int32, minor int64) store.CreateServiceParams {
	return store.CreateServiceParams{
		Name: name, PriceMinor: price(minor), DurationMinutes: minutes,
		Capacity: 1, MaxPerBooking: 1, MinNoticeMinutes: 60, MaxAdvanceDays: 30, CancelCutoffMinutes: 720, Preset: "appointment",
	}
}

// Bangladesh: the weekend is Friday.
var (
	satToThu = []time.Weekday{time.Saturday, time.Sunday, time.Monday, time.Tuesday, time.Wednesday, time.Thursday}
	everyDay = append([]time.Weekday{time.Friday}, satToThu...)
)

var seedData = []seedProvider{
	{
		provider: store.CreateProviderParams{
			Slug: "karims-barber", BusinessType: "barber", Name: "Karim's Barber", Timezone: "Asia/Dhaka", Currency: "BDT", Phone: "+8801711000001",
		},
		services: []seedService{
			{
				params: store.CreateServiceParams{
					Name: "Haircut", Description: "Classic cut, wash and style.", PriceMinor: price(30000),
					DurationMinutes: 30, Capacity: 1, MaxPerBooking: 1, ReservesTime: false,
					MinNoticeMinutes: 120, MaxAdvanceDays: 60, CancelCutoffMinutes: 1440, Preset: "appointment",
				},
				rules: weekly(10*60, 20*60, satToThu...),
			},
			{
				params: store.CreateServiceParams{
					Name: "Beard trim", PriceMinor: price(15000),
					DurationMinutes: 15, Capacity: 1, MaxPerBooking: 1, ReservesTime: false,
					MinNoticeMinutes: 120, MaxAdvanceDays: 60, CancelCutoffMinutes: 1440, Preset: "appointment",
				},
				rules: weekly(10*60, 20*60, satToThu...),
			},
		},
	},
	{
		provider: store.CreateProviderParams{
			Slug: "sunrise-yoga", BusinessType: "yoga", Name: "Sunrise Yoga Studio", Timezone: "Asia/Dhaka", Currency: "BDT", Phone: "+8801711000002",
		},
		services: []seedService{
			{
				params: store.CreateServiceParams{
					Name: "Morning Yoga", Description: "All levels. Bring your own mat.", PriceMinor: price(50000),
					DurationMinutes: 60, Capacity: 20, MaxPerBooking: 5, ReservesTime: true,
					MinNoticeMinutes: 120, MaxAdvanceDays: 60, CancelCutoffMinutes: 1440, Preset: "ticket",
				},
				rules: weekly(7*60, 8*60, time.Sunday, time.Tuesday, time.Thursday),
			},
			{
				params: store.CreateServiceParams{
					Name: "Weekend Workshop: Breathing", PriceMinor: price(120000),
					DurationMinutes: 180, Capacity: 15, MaxPerBooking: 3, ReservesTime: true,
					MinNoticeMinutes: 120, MaxAdvanceDays: 60, CancelCutoffMinutes: 2880, Preset: "ticket",
				},
				oneOff: []time.Duration{15 * time.Hour, 7*24*time.Hour + 15*time.Hour}, // next two Saturdays, 15:00
			},
		},
	},
	{ // two barbers; only the first trims beards
		provider: store.CreateProviderParams{
			Slug: "two-chairs", BusinessType: "barber", Name: "Two Chairs Salon", Timezone: "Asia/Dhaka", Currency: "BDT", Phone: "+8801711000003",
		},
		people: []string{"Rahim", "Sumon"},
		services: []seedService{
			{params: hourly("Haircut", 30, 40000), rules: weekly(10*60, 20*60, satToThu...)},
			{params: hourly("Beard trim", 15, 20000), rules: weekly(10*60, 20*60, satToThu...), by: []int{0}},
		},
	},
	{ // two turfs, several games on each
		provider: store.CreateProviderParams{
			Slug: "goal-box", BusinessType: "turf", Name: "Goal Box Turf", Timezone: "Asia/Dhaka", Currency: "BDT", Phone: "+8801711000004",
		},
		people: []string{"Turf A", "Turf B"},
		services: []seedService{
			{params: hourly("Football, 1 hour", 60, 250000), rules: weekly(8*60, 23*60, everyDay...)},
			{params: hourly("Football, 2 hours", 120, 450000), rules: weekly(8*60, 22*60, everyDay...)},
			{params: hourly("Cricket, 1 hour", 60, 200000), rules: weekly(8*60, 23*60, everyDay...), by: []int{1}},
		},
	},
}

func seed(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	if cfg.IsProd() {
		return errors.New("seed adds demo data and is for development only")
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL, 4)
	if err != nil {
		return err
	}
	defer pool.Close()
	q := store.New(pool)
	clk := clock.Real{}
	gen := schedule.NewGenerator(pool, clk)

	for _, sp := range seedData {
		if _, err := q.GetProviderBySlug(ctx, sp.provider.Slug); err == nil {
			logger.Info("seed: provider exists, only rolling slots forward", "slug", sp.provider.Slug)
			continue
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		var providerID int64
		var oneOffs []func() error
		err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			q := store.New(tx)
			p, err := q.CreateProvider(ctx, sp.provider)
			if err != nil {
				return err
			}
			providerID = p.ID
			names := sp.people
			if len(names) == 0 {
				names = []string{p.Name}
			}
			var people []int64
			for _, name := range names {
				res, err := q.CreateResource(ctx, store.CreateResourceParams{ProviderID: p.ID, Name: name})
				if err != nil {
					return err
				}
				people = append(people, res.ID)
			}
			loc, err := time.LoadLocation(p.Timezone)
			if err != nil {
				return err
			}
			for _, ss := range sp.services {
				ss.params.ProviderID = p.ID
				svc, err := q.CreateService(ctx, ss.params)
				if err != nil {
					return err
				}
				does := people
				if len(ss.by) > 0 {
					does = nil
					for _, i := range ss.by {
						does = append(does, people[i])
					}
				}
				for _, id := range does {
					if err := q.LinkServiceResource(ctx, store.LinkServiceResourceParams{ProviderID: p.ID, ServiceID: svc.ID, ResourceID: id}); err != nil {
						return err
					}
				}
				for _, r := range ss.rules {
					r.ProviderID, r.ServiceID = p.ID, svc.ID
					if _, err := q.CreateAvailabilityRule(ctx, r); err != nil {
						return err
					}
				}
				for _, off := range ss.oneOff {
					start := nextSaturday(clk.Now().In(loc)).Add(off)
					oneOffs = append(oneOffs, func() error {
						_, err := gen.AddSlot(ctx, p.ID, svc.ID, does[0], start, booking.System)
						return err
					})
				}
			}
			return nil
		})
		if err != nil {
			return fmt.Errorf("seed %s: %w", sp.provider.Slug, err)
		}
		for _, add := range oneOffs {
			if err := add(); err != nil && !errors.Is(err, schedule.ErrSlotExists) {
				return fmt.Errorf("seed %s one-off time: %w", sp.provider.Slug, err)
			}
		}
		logger.Info("seed: provider created", "slug", sp.provider.Slug, "id", providerID)
	}

	if err := gen.SyncAll(ctx, logger); err != nil {
		return fmt.Errorf("generate slots: %w", err)
	}
	for _, sp := range seedData {
		logger.Info("seed: ready", "page", cfg.BaseURL.JoinPath(sp.provider.Slug).String())
	}
	return nil
}

// nextSaturday returns 00:00 local time of the next Saturday after t.
func nextSaturday(t time.Time) time.Time {
	days := (int(time.Saturday) - int(t.Weekday()) + 7) % 7
	if days == 0 {
		days = 7
	}
	y, m, d := t.AddDate(0, 0, days).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}
