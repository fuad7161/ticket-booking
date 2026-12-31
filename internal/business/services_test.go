package business

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"bookingapp/internal/store"
)

func (e *env) business(email, name string) store.Provider {
	e.t.Helper()
	p, err := e.svc.Create(e.ctx, e.account(email).ID, Input{Name: name, Phone: "01711-000001", Zone: "Asia/Dhaka"})
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

func (e *env) save(p store.Provider, id int64, change func(*ServiceInput), group bool) store.Service {
	e.t.Helper()
	in := Defaults(group)
	in.Name = "Service"
	if change != nil {
		change(&in)
	}
	svc, err := e.svc.SaveService(e.ctx, p.ID, id, in)
	if err != nil {
		e.t.Fatal(err)
	}
	return svc
}

func (e *env) hours(p store.Provider, in HoursInput) {
	e.t.Helper()
	if err := e.svc.SaveHours(e.ctx, p.ID, in); err != nil {
		e.t.Fatal(err)
	}
}

// open counts the open times in the next 7 days (the clock is Mon 10:00).
func (e *env) open(svc store.Service, who int64) int {
	e.t.Helper()
	var n int
	err := e.db.QueryRow(e.ctx, `SELECT count(*) FROM slots WHERE service_id = $1 AND status = 'open'
		AND start_time < '2026-03-09 04:00Z' AND ($2 = 0 OR resource_id = $2)`, svc.ID, who).Scan(&n)
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

func wantInvalid(t *testing.T, err error, field string) {
	t.Helper()
	var v Invalid
	if !errors.As(err, &v) || v[field].Empty() {
		t.Errorf("got %v, want a problem with %q", err, field)
	}
}

func day(d time.Weekday, from, to int) Hours { return Hours{d, from * 60, to * 60} }

func TestServiceHours(t *testing.T) {
	e := newEnv(t)
	p := e.business("a@example.com", "Barber")
	cut := e.save(p, 0, nil, false)
	if n := e.open(cut, 0); n != 0 {
		t.Fatalf("%d times before any hours are set", n)
	}
	e.hours(p, HoursInput{ServiceID: cut.ID, Hours: []Hours{day(2, 10, 12), day(2, 13, 14)}})
	if n := e.open(cut, 0); n != 6 {
		t.Errorf("%d times, want 6", n)
	}
	trim := e.save(p, 0, func(in *ServiceInput) { in.Minutes = 15 }, false) // starts with the same hours
	if n := e.open(trim, 0); n != 12 {
		t.Errorf("%d times for the second service, want 12", n)
	}
	e.hours(p, HoursInput{ServiceID: cut.ID, Hours: []Hours{day(3, 10, 11)}, AllServices: true})
	if a, b := e.open(cut, 0), e.open(trim, 0); a != 2 || b != 4 {
		t.Errorf("%d and %d times, want 2 and 4", a, b)
	}
	e.save(p, cut.ID, func(in *ServiceInput) { in.Minutes = 60 }, false)
	if n := e.open(cut, 0); n != 1 {
		t.Errorf("%d times after a longer duration, want 1", n)
	}
	if err := e.svc.ArchiveService(e.ctx, p.ID, cut.ID, true); err != nil || e.open(cut, 0) != 0 {
		t.Errorf("archived: %v, %d times", err, e.open(cut, 0))
	}
	if err := e.svc.ArchiveService(e.ctx, p.ID, cut.ID, false); err != nil || e.open(cut, 0) != 1 {
		t.Errorf("brought back: %v, %d times", err, e.open(cut, 0))
	}

	for _, h := range [][]Hours{{day(2, 12, 10)}, {day(2, 10, 12), day(2, 11, 13)}, {day(2, 23, 25)}, {{2, 600, 630}}} {
		wantInvalid(t, e.svc.SaveHours(e.ctx, p.ID, HoursInput{ServiceID: cut.ID, Hours: h}), "hours")
	}
	other := e.business("b@example.com", "Other")
	for name, err := range map[string]error{
		"hours":   e.svc.SaveHours(e.ctx, other.ID, HoursInput{ServiceID: cut.ID, Hours: []Hours{day(2, 10, 12)}}),
		"archive": e.svc.ArchiveService(e.ctx, other.ID, cut.ID, true),
		"session": e.svc.AddSession(e.ctx, other.ID, cut.ID, 1, e.svc.clock.Now().Add(time.Hour)),
	} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("%s of another business: %v", name, err)
		}
	}
	if _, err := e.svc.SaveService(e.ctx, other.ID, cut.ID, func() ServiceInput { in := Defaults(false); in.Name = "x"; return in }()); !errors.Is(err, ErrNotFound) {
		t.Errorf("changed another business's service: %v", err)
	}
}

func TestServiceInput(t *testing.T) {
	e := newEnv(t)
	p := e.business("a@example.com", "Barber")
	for field, change := range map[string]func(*ServiceInput){
		"name":    func(in *ServiceInput) { in.Name = " " },
		"price":   func(in *ServiceInput) { in.Price = "lots" },
		"minutes": func(in *ServiceInput) { in.Minutes = 0 },
		"spots":   func(in *ServiceInput) { in.Spots = 0 },
		"max":     func(in *ServiceInput) { in.MaxPerBooking = 2 },
		"advance": func(in *ServiceInput) { in.AdvanceDays = 1000 },
	} {
		in := Defaults(false)
		in.Name = "Fine"
		change(&in)
		_, err := e.svc.SaveService(e.ctx, p.ID, 0, in)
		wantInvalid(t, err, field)
	}
}

func TestGroupSessions(t *testing.T) {
	e := newEnv(t)
	p := e.business("a@example.com", "Yoga")
	yoga := e.save(p, 0, nil, true)
	e.hours(p, HoursInput{ServiceID: yoga.ID, Hours: []Hours{{Day: 2, Start: 18 * 60}, {Day: 4, Start: 23 * 60}}})
	if n := e.open(yoga, 0); n != 2 {
		t.Errorf("%d sessions, want 2", n)
	}
	in := Defaults(true)
	in.Name, in.Minutes = "Yoga", 90
	_, err := e.svc.SaveService(e.ctx, p.ID, yoga.ID, in) // 23:00 + 90 min
	wantInvalid(t, err, "minutes")
	e.save(p, yoga.ID, func(in *ServiceInput) { in.Minutes = 30 }, true)
	if n := e.open(yoga, 0); n != 2 {
		t.Errorf("%d sessions after a shorter length, want 2", n)
	}

	who, _ := e.q.ListResources(e.ctx, p.ID)
	start := time.Date(2026, 3, 6, 9, 0, 0, 0, time.UTC)
	if err := e.svc.AddSession(e.ctx, p.ID, yoga.ID, who[0].ID, start); err != nil {
		t.Fatal(err)
	}
	wantInvalid(t, e.svc.AddSession(e.ctx, p.ID, yoga.ID, who[0].ID, start), "session")
	wantInvalid(t, e.svc.AddSession(e.ctx, p.ID, yoga.ID, who[0].ID, start.Add(10*time.Minute)), "session")
	wantInvalid(t, e.svc.AddSession(e.ctx, p.ID, yoga.ID, who[0].ID, start.AddDate(0, -1, 0)), "session")
}

func TestPeople(t *testing.T) {
	e := newEnv(t)
	p := e.business("a@example.com", "Barber")
	cut := e.save(p, 0, nil, false)
	e.hours(p, HoursInput{ServiceID: cut.ID, Hours: []Hours{day(2, 10, 12)}})
	yoga := e.save(p, 0, nil, true)
	e.hours(p, HoursInput{ServiceID: yoga.ID, Hours: []Hours{{Day: 4, Start: 600}}})
	if err := e.svc.AddPerson(e.ctx, p.ID, "Sumon"); err != nil {
		t.Fatal(err)
	}
	if n := e.open(yoga, 0); n != 1 {
		t.Errorf("a second person made %d sessions of one class", n)
	}
	wantInvalid(t, e.svc.AddPerson(e.ctx, p.ID, "sumon"), "name")
	who, _ := e.q.ListResources(e.ctx, p.ID)
	first, sumon := who[0].ID, who[1].ID
	if err := e.svc.RenamePerson(e.ctx, p.ID, first, "Rahim"); err != nil {
		t.Fatal(err)
	}
	wantInvalid(t, e.svc.RenamePerson(e.ctx, p.ID, first, "Sumon"), "name")
	if a, b := e.open(cut, first), e.open(cut, sumon); a != 4 || b != 4 {
		t.Errorf("%d and %d times, want 4 each", a, b)
	}

	// Sumon's own hours replace the shared ones, until they are removed.
	e.hours(p, HoursInput{ServiceID: cut.ID, PersonID: sumon, Hours: []Hours{day(3, 10, 11)}})
	if a, b := e.open(cut, first), e.open(cut, sumon); a != 4 || b != 2 {
		t.Errorf("%d and %d times, want 4 and 2", a, b)
	}
	e.hours(p, HoursInput{ServiceID: cut.ID, PersonID: sumon})
	if n := e.open(cut, sumon); n != 4 {
		t.Errorf("%d times, want the shared 4", n)
	}

	in := Defaults(false)
	in.Name = "Haircut"
	_, err := e.svc.SaveService(e.ctx, p.ID, cut.ID, in)
	wantInvalid(t, err, "people")
	e.save(p, cut.ID, func(in *ServiceInput) { in.People = []int64{first} }, false)
	if n := e.open(cut, sumon); n != 0 {
		t.Errorf("Sumon still has %d times", n)
	}
	if err := e.svc.ArchivePerson(e.ctx, p.ID, first, true); err != nil || e.open(cut, first) != 0 {
		t.Errorf("archive: %v, %d times", err, e.open(cut, first))
	}
	wantInvalid(t, e.svc.ArchivePerson(e.ctx, p.ID, sumon, true), "name")
	if err := e.svc.ArchivePerson(e.ctx, p.ID, first, false); err != nil || e.open(cut, first) != 4 {
		t.Errorf("brought back: %v, %d times", err, e.open(cut, first))
	}
	other := e.business("b@example.com", "Other")
	if err := e.svc.RenamePerson(e.ctx, other.ID, first, "Hacked"); !errors.Is(err, ErrNotFound) {
		t.Errorf("renamed another business's person: %v", err)
	}
	if err := e.svc.ArchivePerson(e.ctx, other.ID, first, true); !errors.Is(err, ErrNotFound) {
		t.Errorf("archived another business's person: %v", err)
	}
	if err := e.svc.Update(e.ctx, p.ID, Details{Name: "New name", Phone: "01711-000002", Type: "turf"}); err != nil {
		t.Error(err)
	}
	wantInvalid(t, e.svc.Update(e.ctx, p.ID, Details{Name: "", Phone: "1", Type: ""}), "phone")
}

func (e *env) names(p store.Provider, svc store.Service) string {
	e.t.Helper()
	rs, err := e.q.ListServiceResources(e.ctx, store.ListServiceResourcesParams{ProviderID: p.ID, ServiceID: svc.ID})
	if err != nil {
		e.t.Fatal(err)
	}
	var out []string
	for _, r := range rs {
		out = append(out, r.Name)
	}
	return strings.Join(out, ", ")
}

// 2 football grounds and 5 badminton courts, and cricket on a football ground.
func TestPlacesPerGame(t *testing.T) {
	e := newEnv(t)
	p, err := e.svc.Create(e.ctx, e.account("a@example.com").ID, Input{Name: "Goal Box", Phone: "01711-000001", Zone: "Asia/Dhaka", Type: "turf"})
	if err != nil {
		t.Fatal(err)
	}
	game := func(name string, places int, have ...int64) store.Service {
		return e.save(p, 0, func(in *ServiceInput) { in.Name, in.Minutes, in.NewPlaces, in.People = name, 60, places, have }, false)
	}
	football := game("Football, 1 hour", 2)
	e.hours(p, HoursInput{ServiceID: football.ID, Hours: []Hours{day(2, 10, 12)}})
	badminton := game("Badminton", 5)
	if got := e.names(p, football); got != "Football 1, Football 2" {
		t.Errorf("football: %s", got)
	}
	if got := e.names(p, badminton); got != "Badminton 1, Badminton 2, Badminton 3, Badminton 4, Badminton 5" {
		t.Errorf("badminton: %s", got)
	}
	if a, b := e.open(football, 0), e.open(badminton, 0); a != 4 || b != 10 { // 2 times on each
		t.Errorf("%d and %d times, want 4 and 10", a, b)
	}
	who, _ := e.q.ListServiceResources(e.ctx, store.ListServiceResourcesParams{ProviderID: p.ID, ServiceID: football.ID})
	cricket := game("Cricket", 0, who[0].ID)
	// Both games are played there now, so "Football 1" would be confusing.
	if got := e.names(p, cricket); got != "Ground 1" {
		t.Errorf("cricket: %s", got)
	}
	if got := e.names(p, badminton); got != "Badminton 1, Badminton 2, Badminton 3, Badminton 4, Badminton 5" {
		t.Errorf("badminton after cricket: %s", got)
	}

	// One more ground later; the ones it has stay.
	e.save(p, football.ID, func(in *ServiceInput) {
		in.Name, in.Minutes, in.NewPlaces, in.People = "Football", 60, 1, []int64{who[0].ID, who[1].ID}
	}, false)
	if got := e.names(p, football); got != "Ground 1, Ground 2, Ground 3" {
		t.Errorf("football after adding: %s", got)
	}
	for _, n := range []int{-1, 60} {
		in := Defaults(false)
		in.Name, in.NewPlaces = "Tennis", n
		_, err := e.svc.SaveService(e.ctx, p.ID, 0, in)
		wantInvalid(t, err, "count")
	}
}

func TestPlacesOneByOne(t *testing.T) {
	e := newEnv(t)
	for i, c := range []struct {
		kind          string
		first, second int
		want1, want2  string
	}{
		{"turf", 1, 1, "Football 1", "Badminton 1"},
		{"barber", 1, 0, "Shop 1", "Shop 1"},
		{"barber", 3, 0, "Barber 1, Barber 2, Barber 3", ""},
		{"room", 2, 1, "Room 1, Room 2", "Room 3"},
	} {
		name := fmt.Sprintf("Shop %d", i)
		if i == 1 {
			name = "Shop 1"
		}
		p, err := e.svc.Create(e.ctx, e.account(fmt.Sprintf("p%d@example.com", i)).ID, Input{Name: name, Phone: "01711-000001", Zone: "Asia/Dhaka", Type: c.kind})
		if err != nil {
			t.Fatal(err)
		}
		a := e.save(p, 0, func(in *ServiceInput) { in.Name, in.NewPlaces = "Football", c.first }, false)
		if got := e.names(p, a); got != c.want1 {
			t.Errorf("%s %d: %q, want %q", c.kind, c.first, got, c.want1)
		}
		if c.want2 == "" {
			continue
		}
		b := e.save(p, 0, func(in *ServiceInput) { in.Name, in.NewPlaces = "Badminton", c.second }, false)
		if got := e.names(p, b); got != c.want2 {
			t.Errorf("%s then %d: %q, want %q", c.kind, c.second, got, c.want2)
		}
	}
}

// A business from before this question: its game keeps its ground, renamed so
// customers can tell the grounds apart.
func TestAddPlacesToOldService(t *testing.T) {
	e := newEnv(t)
	p := e.business("a@example.com", "Goal Box")
	svc := e.save(p, 0, func(in *ServiceInput) { in.Name = "Football" }, false)
	if err := e.svc.Update(e.ctx, p.ID, Details{Name: p.Name, Phone: "01711-000001", Type: "turf"}); err != nil {
		t.Fatal(err)
	}
	e.save(p, svc.ID, func(in *ServiceInput) { in.Name, in.NewPlaces = "Football", 1 }, false)
	if got := e.names(p, svc); got != "Football 1, Football 2" {
		t.Errorf("got %s", got)
	}

	// The same when the next thing added is another game.
	p = e.business("b@example.com", "Play Zone")
	svc = e.save(p, 0, func(in *ServiceInput) { in.Name = "Football" }, false)
	if err := e.svc.Update(e.ctx, p.ID, Details{Name: p.Name, Phone: "01711-000001", Type: "turf"}); err != nil {
		t.Fatal(err)
	}
	courts := e.save(p, 0, func(in *ServiceInput) { in.Name, in.NewPlaces = "Badminton", 2 }, false)
	if a, b := e.names(p, svc), e.names(p, courts); a != "Football 1" || b != "Badminton 1, Badminton 2" {
		t.Errorf("got %q and %q", a, b)
	}
}
