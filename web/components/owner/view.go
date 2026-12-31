// Package owner renders the business owner's pages: sign up, log in, setup
// and the dashboard.
package owner

import (
	"context"
	"strconv"
	"strings"

	"bookingapp/internal/business"
)

// Nav is what every logged-in page shows.
type Nav struct {
	Business string // empty before setup
	Logo     string // the business's own; empty: none
	Words    Words  // what this type of business calls things
	Path     string // the public page: /{slug}
	Current  string // "today", "calendar", "week", "services" or anything else, which is under "more"
	Date     string // the day on the screen, for "Add booking"
	Pays     bool   // subscriptions are on: show them, and the other businesses
}

// LoginForm is used by both sign up and log in.
type LoginForm struct {
	Email string
	Alert string
	Done  string // what was just done, such as logging out
	Next  string // the page to open after logging in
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
	Check                   LinkCheck
	Action                  string // this page: the first business, or one more
	Price                   string // a month, for one more; empty: the first
	Places                  []PlaceOption
	Fresh                   bool // first visit: the browser may pick the place
	Errors                  map[string]string
}

// LinkCheck says whether a booking link can still be had.
type LinkCheck struct {
	Host    string // "book.example/"
	Link    string // empty: nothing typed yet
	OK      bool
	Problem string
	Free    []string // similar links nobody has
}

// PasswordForm is the account page.
type PasswordForm struct {
	Name      string // the owner's own, as typed
	Phone     string
	Email     string
	Confirmed bool              // the email address is known to work
	Devices   int               // logged in now, this one too
	Contact   string            // who to write to; may be empty
	Done      string            // what was just done; empty: nothing
	Errors    map[string]string // "name", "phone", "current", "password", "email", "email_password"
	MailOn    bool              // the email address can be changed
	NewEmail  string            // as typed
	Open      string            // the tab to open; empty: the first
	SavedName string            // the name before any typing
}

// Push is what the browser needs to turn on notifications. An empty Key
// means they are off for the whole site.
type Push struct{ Key, URL string }

// LinkPage is a page opened from an email, or about one.
type LinkPage struct {
	Title, Text string
	Alert       string
	Action      string // the form's address
	Button      string
	URL         string // where the button leads when there is no Action; empty: the dashboard
	Email       string
	Contact     string // who to ask when email is off
	Errors      map[string]string
}

// Home is the dashboard.
type Home struct {
	Nav       Nav
	Next      *Next // what still keeps customers from booking; nil: nothing
	Pay       *Next // the subscription ends soon; nil: nothing to do
	Conflicts []BookingLine
	Day       Day
	CodeError string
	Code      string
}

// Day is one day of bookings.
type Day struct {
	Date      string // 2006-01-02
	Title     string // "Today", "Tomorrow" or the weekday
	Full      string // "Monday, 2 March 2026"
	Prev      string // links
	Next      string
	IsToday   bool
	CanCancel bool // something is left of the day
	Groups    []Group
	Summary   string // "5 bookings"
}

// Group is what happens at one time: one visit, or a session with everyone in it.
type Group struct {
	Time, Service, With string
	People              string // "12 people"; empty for one-at-a-time services
	CancelURL           string // cancel the whole session
	Rows                []BookingRow
}

// BookingRow is one booking on the owner's pages.
type BookingRow struct {
	ID, URL                       string
	Time, When                    string
	Status, StatusKind            string
	Name, Service, With, Quantity string
	Phone, Tel, WhatsApp          string // empty once the customer's data is deleted
	Remind, RemindSMS             string // links that open with the reminder written
	Reminded                      string // "Reminded"; empty: not yet
	CanAttend, CanMiss            bool
	Note                          string // why it was cancelled
}

// Week is seven days, short.
type Week struct {
	Nav        Nav
	Title      string
	Prev, Next string
	Days       []Day
	Query      string
	Results    []BookingRow
}

// BookingPage is one booking with everything that can be done with it.
type BookingPage struct {
	Nav                  Nav
	Row                  BookingRow
	Alert, Done          string
	Code, Price, Made    string
	Back                 string
	CanMove, CanCancel   bool
	CanMessage, CanForgo bool // CanForgo: the customer's data can be deleted
	Blocked              bool
	Tell                 string // WhatsApp link that tells the customer it is cancelled
}

// BookForm adds a booking, or moves one (Move set).
type BookForm struct {
	Nav                  Nav
	Move                 *BookingRow
	Services, People     []Option
	Page                 string // address of this page
	Back                 string
	Date, DateText, Zone string
	Times                []BookTime
	Service, With        string
	Key, Name, Phone     string
	Time                 string
	Quantity             string
	MaxQuantity          int
	Alert                string
	Errors               map[string]string
}

// BookTime is one free time.
type BookTime struct {
	ID, Text, Spots string
	Part            string // "Morning"
	On              bool
}

// CancelForm cancels a day or one session.
type CancelForm struct {
	Nav            Nav
	Title, Text    string
	Action, Button string
	Back, Date     string
	People         []Option // a day only; empty when there is only one
	Rows           []BookingRow
}

// ContactList is a list of customers to reach.
type ContactList struct {
	Nav         Nav
	Title, Text string
	Back        string
	Empty       string
	Reminders   bool
	Rows        []BookingRow
}

// News is one line of the bell's list.
type News struct {
	Text, Details, At, URL string
	New                    bool
}

// NewsPage is the bell's list.
type NewsPage struct {
	Nav    Nav
	List   []News
	Newest string // mark as read up to this one
	Unread bool
	Push   Push
}

// Next is the one thing to do before customers can book.
type Next struct {
	Title, Text, URL string
	NoTimes          bool   // there is nothing to book at all
	Confirm          string // the email address to confirm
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
	Setup  bool // the first service: a step of the setup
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
	if f.New && f.Errors["description"] != "" {
		return true
	}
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
	Key, Name, Short     string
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
	First        bool // the service was just made
	Setup        bool // and it is the first one: a step of the setup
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

// QR is the code that opens a business's page.
type QR struct {
	Path, Box string
	Size      int
	Logo      string // in the middle; empty: none
}

// hole is the white square for the logo: where it starts and its side, in dots
// of the code. About a fifth of the side hides 5% of the code, far below what
// it can lose.
func (q QR) hole() (at, side int) {
	side = q.Size*22/100 | 1 // odd, like the code, so it is in the middle
	return (q.Size - side) / 2, side
}

// Share is "Your page is ready" and the poster.
type Share struct {
	Nav                        Nav
	New                        bool   // the end of the setup
	Next                       *Next  // customers can't book yet
	Mail                       string // about the confirmation email just asked for
	MailSent                   bool
	Name, Link, LinkText, Path string
	Logo                       string
	WhatsApp                   string
	QR                         QR
	Offers                     []string // what customers can book, on the poster
	Several                    bool     // the owner has other businesses
	Together, Saved            bool     // they are listed on each other's pages
}

// slug names the files.
func (p Share) slug() string { return strings.TrimPrefix(p.Path, "/") }

// BusinessForm is "Business details".
type BusinessForm struct {
	Nav              Nav
	Types            []Option
	business.Details        // as typed
	Upcoming         string // most upcoming bookings per customer, as typed
	Kind             string // the type that is saved, for the icon
	Open             string // the tab to open; empty: the first
	Saved            bool
	Errors           map[string]string

	SavedPin string // the spot on the map that is saved
	MapStart string // where the map opens without one

	LinkText, Place, Currency string // what can't be changed
}

// still is the form without "Saved.": the page says that once.
func (f BusinessForm) still() BusinessForm {
	f.Saved = false
	return f
}

// Subscription is what one business pays.
type Subscription struct {
	Nav       Nav
	Free      bool   // never has to pay
	Status    string // "Free until 2 March 2026"
	Open      bool   // customers can book
	Price     string // a month
	PayTo     string
	Options   []Option // how long to pay for
	Months    int
	Reference string // as typed
	Fresh     bool   // the business was just added
	Waiting   string // transaction being checked
	Refused   string // the last one, when it wasn't found
	Payments  []PaymentLine
	Errors    map[string]string // "months", "reference"
}

// PaymentLine is one payment of the subscription.
type PaymentLine struct{ Amount, At, Reference, Status string }

// Businesses is the list of an owner's businesses.
type Businesses struct {
	Nav    Nav
	List   []BusinessLine
	Price  string // a month
	CanAdd bool
	Unpaid string // the one to pay for before adding another
}

// BusinessLine is one of them.
type BusinessLine struct {
	Name, Kind, Status, URL, Logo string
	Type                          string // for the picture
	On                            bool   // open in this browser
}

type businessKey struct{}

// WithBusiness says which business a page is about. Every page carries it, so
// a form left open in one tab can't change the business opened in another.
func WithBusiness(ctx context.Context, id int64) context.Context {
	return context.WithValue(ctx, businessKey{}, strconv.FormatInt(id, 10))
}

func openBusiness(ctx context.Context) string {
	id, _ := ctx.Value(businessKey{}).(string)
	return id
}

// count is how many bookings of the day have a status.
func (d Day) count(status string) int {
	n := 0
	for _, g := range d.Groups {
		for _, b := range g.Rows {
			if b.StatusKind == status {
				n++
			}
		}
	}
	return n
}

// Preview is the customer's page next to a setup form. Empty values show the
// example (Ex) instead.
type Preview struct {
	Host, Link           string
	Business, BusinessEx string
	Phone                string
	Service              bool // the service form, not the one about the business
	Name, NameEx         string
	Length               string
	Currency, Price      string
}

// field is the id of the field a text on the preview follows; empty: none.
func (p Preview) field(what string) string {
	switch {
	case what == "name" && !p.Service, what == "minutes" && p.Service:
		return what
	case what == "service" && p.Service:
		return "name"
	}
	return ""
}

// line is the date, and how full the day is.
func (d Day) line() string {
	if d.Summary == "" {
		return d.Full
	}
	return d.Full + " · " + d.Summary
}

// Month is the owner's calendar: every day of a month with what can be
// booked, and one of its days in detail.
type Month struct {
	Nav        Nav
	Title      string // "January 2027"
	Prev, Next string
	Weekdays   []string
	Days       []MonthDay
	Later      bool   // some of it can't be booked yet
	Unit       string // what the numbers count: "Grounds"; empty: free times
	Day        DayPlan
}

// MonthDay is one square. A blank one only fills the first week.
type MonthDay struct {
	Blank, Selected, Today, Past bool
	Later                        bool // customers can't book it yet
	ID, URL, Number              string
	Label                        string // all of it, read out loud
	Tone                         string // see the Tone constants
	Short                        string // "3", "2/3", "Full"
	Lines                        []MonthLine
	More                         string // "+2 more"
	Booked                       string // "4 booked"
}

// MonthLine is one service on one day.
type MonthLine struct{ Name, Text, Tone string }

// How open a day, or a part of it, is.
const (
	ToneOpen   = "open"
	ToneSome   = "some" // part of it is switched off
	ToneOff    = "off"  // switched off, or time off
	ToneClosed = "closed"
	ToneFull   = "full"
)

// DayPlan is one day: every service with every person or place, and a switch
// for each.
type DayPlan struct {
	Date, Title string
	Note        string // "Customers can book this day from 3 February."
	Shared      string // how many places there really are
	JoinURL     string // when some of them may be the same place
	Bookings    string // "4 bookings"
	BookingsURL string
	ByPlace     bool
	Tabs        []Tab // by service or by place; empty when there is only one way
	Groups      []DayGroup
	All         DaySwitch
	Copy        []Option // other days to do the same on
	Alert, Done string
}

// DaySwitch turns something on or off.
type DaySwitch struct {
	Set  string // what a tap asks for; empty: nothing to switch
	On   bool
	What string // for people who don't see it
}

// DayGroup is one service with its places, or one place with its services.
type DayGroup struct {
	ID          string
	Title, Text string
	Switch      DaySwitch
	Rows        []DayItem
	Single      bool // one row that says the same: only its times are shown
	Hours       *DayHoursOnce
	SessionsURL string // a class: add a one-time session
}

// DayItem is one service with one person or place.
type DayItem struct {
	Key         string
	Title, Text string
	Tone        string
	Switch      DaySwitch
	Open        bool // its times are on the screen
	Times       []DayTime
}

// DayTime is one start time.
type DayTime struct {
	ID, Text, State string
	Kind            string // "free", "off", or anything that can't be switched
	Set             string
	What            string
}

// DayHoursOnce is the form for other hours on one day.
type DayHoursOnce struct {
	ID       string
	From, To string
	Special  bool // it has them now
	Many     bool // offer to set them for every service
	Open     bool
}

// JoinForm says which people or places are really the same one.
type JoinForm struct {
	Nav   Nav
	Rows  []JoinRow
	Error string
	Left  []BookingLine // joined, but these clash with another booking
}

// JoinRow is one person or place.
type JoinRow struct {
	Field, Name string
	Does        []string
	Others      []Option
}
