package business

import (
	"context"
	"errors"
	"strings"
	"time"

	"bookingapp/internal/booking"
	"bookingapp/internal/i18n"
	"bookingapp/internal/platform/phone"
	"bookingapp/internal/schedule"
	"bookingapp/internal/store"
)

func activePeople(ctx context.Context, q *store.Queries, providerID int64) ([]store.Resource, error) {
	all, err := q.ListResources(ctx, providerID)
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, r := range all {
		if r.ArchivedAt == nil {
			out = append(out, r)
		}
	}
	return out, nil
}

// checkPersonName also refuses a name already in use: customers choose by it.
func checkPersonName(people []store.Resource, id int64, name string) (string, error) {
	name, problem := cleanName(name)
	if !problem.Empty() {
		return name, Invalid{"name": problem}
	}
	for _, r := range people {
		if r.ID != id && strings.EqualFold(r.Name, name) {
			return name, Invalid{"name": i18n.Say("You already have %s. Use another name.", name)}
		}
	}
	return name, nil
}

// AddPerson adds a person or place. They do every
// appointment service to start with. Classes are left alone: a second teacher
// would double every session.
func (s *Service) AddPerson(ctx context.Context, providerID int64, name string) error {
	var services []int64
	err := s.change(ctx, providerID, func(q *store.Queries, _ store.Provider) error {
		people, err := activePeople(ctx, q, providerID)
		if err != nil {
			return err
		}
		if len(people) >= 50 {
			return Invalid{"name": i18n.Say("You can have up to 50.")}
		}
		if name, err = checkPersonName(people, 0, name); err != nil {
			return err
		}
		r, err := q.CreateResource(ctx, store.CreateResourceParams{ProviderID: providerID, Name: name})
		if err != nil {
			return err
		}
		all, err := q.ListActiveServices(ctx, providerID)
		if err != nil {
			return err
		}
		for _, svc := range all {
			if svc.Preset != "appointment" {
				continue
			}
			if err := q.LinkServiceResource(ctx, store.LinkServiceResourceParams{ProviderID: providerID, ServiceID: svc.ID, ResourceID: r.ID}); err != nil {
				return err
			}
			services = append(services, svc.ID)
		}
		return booking.AuditTx(ctx, q, providerID, booking.Provider, "resource.create", "resource", r.ID, nil, map[string]any{"name": name})
	})
	if err != nil {
		return err
	}
	return s.sync(ctx, providerID, services...)
}

// RenamePerson changes the name customers see.
func (s *Service) RenamePerson(ctx context.Context, providerID, id int64, name string) error {
	return s.change(ctx, providerID, func(q *store.Queries, _ store.Provider) error {
		people, err := activePeople(ctx, q, providerID)
		if err != nil {
			return err
		}
		if name, err = checkPersonName(people, id, name); err != nil {
			return err
		}
		n, err := q.RenameResource(ctx, store.RenameResourceParams{ID: id, ProviderID: providerID, Name: name})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return booking.AuditTx(ctx, q, providerID, booking.Provider, "resource.rename", "resource", id, nil, map[string]any{"name": name})
	})
}

// ArchivePerson stops offering a person or place, or brings them back.
// Their bookings stay.
func (s *Service) ArchivePerson(ctx context.Context, providerID, id int64, archive bool) error {
	var services []int64
	err := s.change(ctx, providerID, func(q *store.Queries, _ store.Provider) error {
		people, err := activePeople(ctx, q, providerID)
		if err != nil {
			return err
		}
		p := store.SetResourceArchivedParams{ID: id, ProviderID: providerID}
		action := "resource.unarchive"
		if archive {
			if len(people) == 1 && people[0].ID == id {
				return Invalid{"name": i18n.Say("Your business needs at least one.")}
			}
			now := s.clock.Now()
			p.ArchivedAt, action = &now, "resource.archive"
		}
		n, err := q.SetResourceArchived(ctx, p)
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		all, err := q.ListActiveServices(ctx, providerID)
		if err != nil {
			return err
		}
		for _, svc := range all {
			services = append(services, svc.ID)
		}
		return booking.AuditTx(ctx, q, providerID, booking.Provider, action, "resource", id, nil, nil)
	})
	if err != nil {
		return err
	}
	return s.sync(ctx, providerID, services...)
}

// Update changes the business's name, phone number, type (the words on the
// owner's pages) and how many upcoming bookings one customer may have. 0
// keeps that limit as it is. The link and the
// timezone stay: customers have the link, and bookings have their times.
func (s *Service) Update(ctx context.Context, providerID int64, name, number, kind string, maxUpcoming int) error {
	return s.change(ctx, providerID, func(q *store.Queries, p store.Provider) error {
		v := Invalid{}
		name, problem := cleanName(name)
		if !problem.Empty() {
			v["name"] = problem
		}
		region := phone.Region(p.Phone)
		number, err := phone.Parse(number, region)
		if err != nil {
			v["phone"] = i18n.Say("Enter a phone number customers can call, like %s.", phone.Example(region))
		}
		if maxUpcoming == 0 {
			maxUpcoming = int(p.MaxUpcoming)
		}
		if maxUpcoming < 1 || maxUpcoming > 100 {
			v["upcoming"] = i18n.Say("Choose from 1 to 100.")
		}
		if err := v.orNil(); err != nil {
			return err
		}
		if _, err := q.UpdateProvider(ctx, store.UpdateProviderParams{
			ID: p.ID, Name: name, Phone: number, Timezone: p.Timezone, Currency: p.Currency,
			BusinessType: FindType(kind).ID, MaxUpcoming: int32(maxUpcoming),
		}); err != nil {
			return err
		}
		return booking.AuditTx(ctx, q, p.ID, booking.Provider, "provider.update", "provider", p.ID,
			map[string]any{"name": p.Name, "phone": p.Phone, "type": p.BusinessType, "max_upcoming": p.MaxUpcoming},
			map[string]any{"name": name, "phone": number, "type": FindType(kind).ID, "max_upcoming": maxUpcoming})
	})
}

// AddSession adds a one-off time: an event, or an extra class.
func (s *Service) AddSession(ctx context.Context, providerID, serviceID, personID int64, start time.Time) error {
	_, err := s.gen.AddSlot(ctx, providerID, serviceID, personID, start, booking.Provider)
	switch {
	case errors.Is(err, schedule.ErrInPast):
		return Invalid{"session": i18n.Say("That time has already passed.")}
	case errors.Is(err, schedule.ErrSlotExists):
		return Invalid{"session": i18n.Say("There is already a session at that time.")}
	case errors.Is(err, booking.ErrTimeTaken):
		return Invalid{"session": i18n.Say("Something else is planned then: a booking, another session or time off.")}
	case errors.Is(err, schedule.ErrServiceArchived):
		return Invalid{"session": i18n.Say("This service is hidden. Show it to customers first.")}
	case errors.Is(err, schedule.ErrNotDoingService), errors.Is(err, schedule.ErrNotFound):
		return ErrNotFound
	}
	return err
}
