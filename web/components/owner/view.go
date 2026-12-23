// Package owner renders the business owner's pages: sign up, log in, setup
// and the dashboard.
package owner

// Nav is what every logged-in page shows.
type Nav struct {
	Business string // empty before setup
	Words    Words  // what this type of business calls things
	Current  string // "home", "services", "timeoff" or "account"
}

// LoginForm is used by both sign up and log in.
type LoginForm struct {
	Email string
	Alert string
	// Errors by field: "email", "password".
	Errors map[string]string
}

// PlaceOption is one "where is your business?" choice.
type PlaceOption struct{ Zone, Name string }

// SetupForm is "About your business".
type SetupForm struct {
	Words                   Words // of the chosen type
	Name, Phone, Link, Zone string
	People                  string
	Host                    string // "book.example/"
	Places                  []PlaceOption
	Fresh                   bool // first visit: the browser may pick the place
	Errors                  map[string]string
}

// PasswordForm is "Change password".
type PasswordForm struct {
	Email  string
	Done   bool
	Errors map[string]string // "current", "password"
}

// Home is the dashboard.
type Home struct {
	Nav       Nav
	Link      string // full public URL
	LinkText  string // without https://
	Path      string
	Steps     []Step // setup checklist; empty when done
	Conflicts []BookingLine
}

// Step is one line of the setup checklist.
type Step struct {
	Text, URL string
	Done      bool
}

// BookingLine is a booking the owner may have to call about.
type BookingLine struct {
	When, Service, With, Name, Phone, Tel, WhatsApp string
}

// ServiceRow is one service in the list.
type ServiceRow struct {
	Name, Details, URL string
	Warning            string // "No open hours yet"
	Hidden             bool
}

// PersonOption is one person or place to choose.
type PersonOption struct {
	ID   string
	Name string
	On   bool
}

// Option is one choice of a select.
type Option struct {
	Value, Text string
	On          bool
}

// ServiceForm creates or edits a service. Values are as typed.
type ServiceForm struct {
	Nav    Nav
	New    bool
	Action string
	Back   string
	Saved  bool
	Hidden bool
	Group  bool

	Name, Description, Price, Currency string
	Spots, Max, Buffer                 string
	Minutes, Notice, Advance, Cutoff   []Option
	Words                              Words          // for this kind of service
	Ask                                string         // see AskFirst; empty: only choose from People
	Count                              string         // the number typed
	UseExisting                        bool           // AskWhere: the answer is "already there"
	OtherKindURL                       string         // new service: the kind this business rarely offers
	People                             []PersonOption // empty when there is only one
	Errors                             map[string]string

	HoursURL   string
	HoursLabel string
	Upcoming   int // future bookings, for the warning
}

// How the form asks for people and places.
const (
	AskFirst = "first" // a number: how many there are
	AskWhere = "where" // new ones (a number) or ones already there
	AskMore  = "more"  // the ones it has, and a number to add
)

// AdvancedOpen shows the extra settings when one of them has a problem.
func (f ServiceForm) AdvancedOpen() bool {
	for _, k := range []string{"spots", "max", "buffer", "notice", "advance", "cutoff"} {
		if f.Errors[k] != "" && (!f.Group || (k != "spots" && k != "max")) {
			return true
		}
	}
	return false
}

// DayHours is one weekday of the open hours form. The second opening is for
// a day with a break.
type DayHours struct {
	Key, Name            string
	Open                 bool
	From, To, From2, To2 string // 15:04
}

// SessionRow is one weekly session.
type SessionRow struct {
	Days []Option
	Time string
}

// OneOff is one single session.
type OneOff struct{ When, With, Booked, RemoveURL string }

// HoursForm edits when a service can be booked.
type HoursForm struct {
	Nav          Nav
	Service      string
	Length       string
	Back         string
	Action       string
	First        bool // part of the first setup
	Saved        bool
	Error        string
	Who          []Tab // everyone, then each person; empty when there is only one
	WhoID        string
	WhoName      string // empty for everyone
	Own          bool   // this person has their own hours
	Days         []DayHours
	ManyServices bool

	Group                           bool
	Sessions                        []SessionRow
	OneOffs                         []OneOff
	OneOffAction                    string
	OneOffError                     string
	OneOffDate, OneOffTime, MinDate string
	People                          []PersonOption
}

// Tab is one link of a small menu.
type Tab struct {
	ID, URL, Name string
	On            bool
}

// PersonRow is one person or place.
type PersonRow struct {
	NeedsName bool // still called like the business, next to others
	ID, Name  string
	Action    string
	Does      string
	Upcoming  int
	Archived  bool
	Error     string
	Only      bool
}

// People lists people and places.
type People struct {
	Nav     Nav
	Rows    []PersonRow
	NewName string
	Error   string
	Saved   bool
}

// TimeOff lists days off and adds one.
type TimeOff struct {
	Nav        Nav
	Rows       []TimeOffRow
	People     []PersonOption // empty when there is only one
	From, To   string
	Start, End string
	Min        string
	Note       string
	Error      string
	Conflicts  []BookingLine
	Saved      bool
}

type TimeOffRow struct{ When, Who, Note, RemoveURL string }

// Share is "Your page is ready" and the poster.
type Share struct {
	Nav                        Nav
	New                        bool
	Name, Link, LinkText, Path string
	WhatsApp                   string
	QR, QRBox                  string
}

// BusinessForm edits the name and phone number.
type BusinessForm struct {
	Nav         Nav
	Types       []Option
	Name, Phone string
	Saved       bool
	Errors      map[string]string
}
