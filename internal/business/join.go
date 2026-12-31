package business

import (
	"cmp"
	"context"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"bookingapp/internal/booking"
	"bookingapp/internal/i18n"
	"bookingapp/internal/store"
)

// JoinPlaces is for one real place with two names: "Football 1" and
// "Cricket 1" are the same ground, so it can only be booked once at a time.
// same says which place is really which other one. The other one takes over
// the services, and the first is archived. Bookings are moved by
// booking.Engine.MoveUpcoming afterwards.
func (s *Service) JoinPlaces(ctx context.Context, providerID int64, same map[int64]int64) error {
	var changed []int64
	err := s.change(ctx, providerID, func(q *store.Queries, p store.Provider) error {
		people, err := activePeople(ctx, q, providerID)
		if err != nil {
			return err
		}
		find := func(id int64) *store.Resource {
			for i := range people {
				if people[i].ID == id {
					return &people[i]
				}
			}
			return nil
		}
		if len(same) == 0 {
			return Invalid{"join": i18n.Say("Choose which ones are the same.")}
		}
		off, err := q.ListTimeOff(ctx, store.ListTimeOffParams{ProviderID: providerID, Now: s.clock.Now()})
		if err != nil {
			return err
		}
		links, err := q.ListServiceLinks(ctx, providerID)
		if err != nil {
			return err
		}
		for _, from := range slices.Sorted(maps.Keys(same)) {
			a, b := find(from), find(same[from])
			if a == nil || b == nil || a.ID == b.ID {
				return ErrNotFound
			}
			if _, both := same[b.ID]; both {
				return Invalid{"join": i18n.Say("%s can't be joined twice. Choose the one that stays.", b.Name)}
			}
			// Its time off would be lost, and customers could book then.
			if slices.ContainsFunc(off, func(t store.ListTimeOffRow) bool { return t.ResourceID == a.ID }) {
				return Invalid{"join": i18n.Say("%s has time off planned. Add that to %s first and remove it from %s.", a.Name, b.Name, a.Name)}
			}
			for _, l := range links {
				if (l.ResourceID == a.ID || l.ResourceID == b.ID) && !slices.Contains(changed, l.ServiceID) {
					changed = append(changed, l.ServiceID)
				}
			}
			// The hours and switches first: they look at who does what now.
			if err := q.MoveOwnHours(ctx, store.MoveOwnHoursParams{ProviderID: providerID, FromID: a.ID, ToID: b.ID}); err != nil {
				return err
			}
			if err := q.MoveDayOffs(ctx, store.MoveDayOffsParams{ProviderID: providerID, FromID: a.ID, ToID: b.ID}); err != nil {
				return err
			}
			if err := q.MoveServiceLinks(ctx, store.MoveServiceLinksParams{ProviderID: providerID, FromID: a.ID, ToID: b.ID}); err != nil {
				return err
			}
			if err := q.UnlinkResource(ctx, store.UnlinkResourceParams{ProviderID: providerID, ResourceID: a.ID}); err != nil {
				return err
			}
			now := s.clock.Now()
			if _, err := q.SetResourceArchived(ctx, store.SetResourceArchivedParams{ID: a.ID, ProviderID: providerID, ArchivedAt: &now}); err != nil {
				return err
			}
			if err := booking.AuditTx(ctx, q, providerID, booking.Provider, "resource.join", "resource", a.ID, map[string]any{"name": a.Name}, map[string]any{"same_as": b.ID}); err != nil {
				return err
			}
		}
		return nameShared(ctx, q, p)
	})
	if err != nil {
		return err
	}
	return s.sync(ctx, providerID, changed...)
}

var numbered = regexp.MustCompile(`^(.+) [0-9]+$`)

// nameShared gives places names that fit every service once one of them is
// used for several: "Football 1" and "Football 2" become "Ground 1" and
// "Ground 2" when cricket is played on one too. Only names this app made up
// are changed, and "Badminton 1" stays if nothing else is played there.
func nameShared(ctx context.Context, q *store.Queries, p store.Provider) error {
	word := FindType(p.BusinessType).Place
	if word == "" {
		return nil
	}
	services, err := q.ListServices(ctx, p.ID)
	if err != nil {
		return err
	}
	all, err := q.ListResources(ctx, p.ID)
	if err != nil {
		return err
	}
	links, err := q.ListServiceLinks(ctx, p.ID)
	if err != nil {
		return err
	}
	uses, shared, taken := map[int64]string{}, map[string]bool{}, map[string]bool{}
	for _, svc := range services {
		noun := strings.ToLower(placeNoun(svc.Name)) // the same for "Football, 1 hour" and "Football, 2 hours"
		for _, l := range links {
			if l.ServiceID == svc.ID && svc.ArchivedAt == nil {
				if had := uses[l.ResourceID]; had != "" && had != noun {
					shared[had], shared[noun] = true, true
				}
				uses[l.ResourceID] = noun
			}
		}
	}
	for _, r := range all {
		taken[strings.ToLower(r.Name)] = true
	}
	slices.SortFunc(all, func(a, b store.Resource) int { return cmp.Compare(a.ID, b.ID) })
	next := 1
	for _, r := range all {
		m := numbered.FindStringSubmatch(r.Name)
		if r.ArchivedAt != nil || m == nil || strings.EqualFold(m[1], word) || !shared[strings.ToLower(m[1])] {
			continue
		}
		for taken[strings.ToLower(word+" "+strconv.Itoa(next))] {
			next++
		}
		to := word + " " + strconv.Itoa(next)
		taken[strings.ToLower(to)] = true
		if _, err := q.RenameResource(ctx, store.RenameResourceParams{ID: r.ID, ProviderID: p.ID, Name: to}); err != nil {
			return err
		}
		if err := booking.AuditTx(ctx, q, p.ID, booking.Provider, "resource.rename", "resource", r.ID, map[string]any{"name": r.Name}, map[string]any{"name": to}); err != nil {
			return err
		}
	}
	return nil
}
