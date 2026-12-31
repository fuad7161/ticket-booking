package server

import (
	"errors"
	"net/http"
	"slices"
	"strconv"

	"bookingapp/internal/booking"
	businesses "bookingapp/internal/business"
	"bookingapp/internal/schedule"
	"bookingapp/internal/store"
	"bookingapp/web/components/owner"
)

// joinPage: GET /people/join, for one real place with two names.
func (s *Server) joinPage(w http.ResponseWriter, r *http.Request, o owned) {
	s.showJoin(w, r, o, http.StatusOK, nil, owner.JoinForm{})
}

// showJoin lists every person or place with "the same as". chosen is what was
// asked for; nil: our guess.
func (s *Server) showJoin(w http.ResponseWriter, r *http.Request, o owned, status int, chosen map[int64]int64, f owner.JoinForm) {
	today := schedule.DateOf(s.today(o))
	plan, err := s.Business.Plan(r.Context(), o.ID, today, today)
	if err != nil {
		s.ownerError(w, r, err)
		return
	}
	if chosen == nil {
		chosen = guessSame(plan)
	}
	f.Nav = o.nav("people")
	for _, p := range plan.People {
		row := owner.JoinRow{Field: "same-" + strconv.FormatInt(p.ID, 10), Name: p.Name}
		for _, svc := range plan.Services {
			if plan.Does(svc.ID, p.ID) {
				row.Does = append(row.Does, svc.Name)
			}
		}
		for _, other := range plan.People {
			if other.ID != p.ID {
				row.Others = append(row.Others, owner.Option{Value: strconv.FormatInt(other.ID, 10), Text: o.lang.F("The same as %s", other.Name), On: chosen[p.ID] == other.ID})
			}
		}
		f.Rows = append(f.Rows, row)
	}
	s.render(w, r, status, owner.JoinPage(f))
}

// guessSame pairs the places of later services with those of the first one:
// "Cricket 1" with "Football 1". Only places used for one thing.
func guessSame(plan *schedule.Plan) map[int64]int64 {
	out := map[int64]int64{}
	if len(plan.Services) < 2 {
		return out
	}
	base := plan.Who(plan.Services[0].ID)
	for _, svc := range plan.Services[1:] {
		who := plan.Who(svc.ID)
		if slices.ContainsFunc(who, func(a store.Resource) bool {
			return slices.ContainsFunc(plan.Services, func(x store.Service) bool { return x.ID != svc.ID && plan.Does(x.ID, a.ID) })
		}) {
			continue
		}
		for i := range min(len(who), len(base)) {
			out[who[i].ID] = base[i].ID
		}
	}
	return out
}

// joinPlaces: POST /people/join
func (s *Server) joinPlaces(w http.ResponseWriter, r *http.Request, o owned) {
	if !s.parseForm(w, r) {
		return
	}
	people, err := s.people(r, o)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	same := map[int64]int64{}
	for _, p := range people {
		if to := parseID(r.PostForm.Get("same-" + strconv.FormatInt(p.ID, 10))); to != 0 {
			same[p.ID] = to
		}
	}
	err = s.Business.JoinPlaces(r.Context(), o.ID, same)
	var invalid businesses.Invalid
	if errors.As(err, &invalid) {
		s.showJoin(w, r, o, http.StatusUnprocessableEntity, same, owner.JoinForm{Error: invalid["join"].In(o.lang)})
		return
	}
	if err != nil {
		s.ownerError(w, r, err)
		return
	}
	// Bookings made under the old name go along, one by one.
	var left []booking.Booking
	for _, p := range people {
		if to := same[p.ID]; to != 0 {
			_, stay, err := s.Bookings.MoveUpcoming(r.Context(), o.ID, p.ID, to, o.actor())
			if err != nil {
				s.fail(w, r, err)
				return
			}
			left = append(left, stay...)
		}
	}
	if len(left) == 0 {
		redirect(w, r, "/people?saved")
		return
	}
	s.showJoin(w, r, o, http.StatusOK, map[int64]int64{}, owner.JoinForm{Left: s.bookingLines(o, left)})
}
