package business

// Type is a kind of business. It decides the starting values here and the
// words on the owner's pages (web/components/owner/words.go). To add one, add
// it to both.
type Type struct {
	ID      string
	Group   bool // offers classes or events: many customers at once
	Minutes int  // usual length
	Opens   int  // usual hours, 0-24
	Closes  int
	Daily   bool // usually open on the weekend too
	// OwnPlaces: each service usually has its own places (2 football
	// grounds, 5 badminton courts). Otherwise the same people do everything.
	OwnPlaces bool
	// Noun names places made from a number: "Barber 1". Empty: the service's
	// own name, "Badminton 1".
	Noun string
}

// Types are the choices at setup, in order. The last one fits anything.
var Types = []Type{
	{ID: "barber", Noun: "Barber", Minutes: 30, Opens: 10, Closes: 20},
	{ID: "doctor", Noun: "Doctor", Minutes: 15, Opens: 9, Closes: 17},
	{ID: "turf", OwnPlaces: true, Minutes: 60, Opens: 8, Closes: 23, Daily: true},
	{ID: "yoga", Group: true, Minutes: 60, Opens: 9, Closes: 17},
	{ID: "tutor", Noun: "Teacher", Minutes: 60, Opens: 9, Closes: 17},
	{ID: "event", Group: true, Minutes: 120, Opens: 9, Closes: 17},
	{ID: "room", OwnPlaces: true, Noun: "Room", Minutes: 60, Opens: 9, Closes: 21, Daily: true},
	{ID: "other", Minutes: 30, Opens: 9, Closes: 17},
}

// FindType returns "other" for an unknown ID.
func FindType(id string) Type {
	for _, t := range Types {
		if t.ID == id {
			return t
		}
	}
	return Types[len(Types)-1]
}

// Defaults are the starting values of a new service.
func (t Type) Defaults(group bool) ServiceInput {
	in := Defaults(group)
	if group == t.Group {
		in.Minutes = t.Minutes
	}
	return in
}
