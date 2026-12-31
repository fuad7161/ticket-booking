package public

import "strings"

// View structs: everything is already formatted for display, in the
// business's timezone.

// Business is the business a page belongs to.
type Business struct {
	Name     string
	URL      string // /{slug}
	Slug     string
	Phone    string // "+880 1711-000001"
	Tel      string // tel: link
	WhatsApp string // wa.me link
	Zone     string // "Dhaka time"
	Closed   bool   // the subscription ended: no new bookings
	Logo     string // empty: none
	Link     string // full address, on the business's own page only

	// What the owner added about the business; each may be empty.
	About, Address, Directions, VisitNote string
	Email, Website, WebsiteText           string
	Map, Facebook, Instagram              string
	Pinned                                bool // Map is the way to the exact spot
}

// place reports that customers can be told where to go.
func (b Business) place() bool { return b.Address != "" || b.Directions != "" || b.Map != "" }

func (b Business) online() bool {
	return b.Website != "" || b.Facebook != "" || b.Instagram != ""
}

func (b Business) info() bool {
	return b.About != "" || b.VisitNote != "" || b.place() || b.online()
}

// picture is the logo's full address.
func (b Business) picture() string {
	if b.Logo == "" {
		return ""
	}
	return strings.TrimSuffix(b.Link, b.URL) + b.Logo
}

// OtherBusiness is another business of the same owner, on the business page.
type OtherBusiness struct {
	Name, URL, Logo string
	Services        []ServiceInfo
}

// ServiceInfo is one service, on the business page and as a page header.
type ServiceInfo struct {
	URL         string
	Name        string
	Description string
	Price       string // "BDT 500", "BDT 500 each" or "Free"
	Free        bool
	Duration    string
	Button      string // "Book this time" / "Get tickets"
	ListButton  string // "Book" / "Get tickets"
}

// Picker is the day + time chooser. With Move set, picking a time selects
// it for a form instead of opening the booking page.
type Picker struct {
	URL      string // page the day links reload
	Days     []Day
	Date     string // chosen day, 2006-01-02
	DateText string
	Min, Max string // limits for the date input
	Free     string // every day with a free time, for the calendar
	Times    []TimeOption
	Zone     string
	NextDay  *Day     // the next day with free times, when the chosen day has none
	With     string   // chosen person or place ID; empty for any
	Choices  []Choice // empty when there is only one
	Move     *Move
}

// Choice is one person or place to book, or "Any available".
type Choice struct {
	ID       string // element id
	URL      string
	Name     string
	Selected bool
	None     bool // nothing free on the chosen day
}

// Move is the extra state of a picker that moves a booking.
type Move struct {
	Action string
	Back   string
	Now    string // the booking's current time
	Alert  string
}

// Day is one day with free times.
type Day struct {
	ID       string // keeps keyboard focus when the picker is replaced
	URL      string
	Weekday  string
	Number   string
	Month    string
	Full     string // for screen readers
	Selected bool
}

// TimeOption is one time to choose.
type TimeOption struct {
	ID    string
	URL   string
	Text  string // "10:00 AM" (with the date when offered as an alternative)
	Spots string // "12 spots left"; empty for one-at-a-time services
	Part  string // "Morning", "Afternoon", "Evening"
	Full  bool
}

// BookForm is the "your details" step.
type BookForm struct {
	Business Business
	Service  ServiceInfo
	Action   string
	Back     string // choose another time
	When     string // empty when the chosen time is gone
	Date     string // "Monday, 2 March"
	Time     string // "3:00 PM"
	With     string // chosen person or place ID; empty for any
	WithName string
	Spots    string

	TimeID string
	Key    string
	Name   string
	Phone  string
	Qty    int
	MaxQty int // the quantity field shows only above 1

	Alert        string
	Alternatives []TimeOption
	NameError    string
	PhoneError   string
}

// Gone reports that the chosen time can't be booked any more.
func (f BookForm) Gone() bool { return f.When == "" }

// Manage is one customer's booking.
type Manage struct {
	Business Business
	New      bool // just booked: show the confirmation

	Service  string
	With     string // who or what is booked; empty when there is only one
	When     string
	Date     string // "Monday, 2 March"
	Time     string // "3:00 PM"
	Quantity int
	Total    string
	Free     bool
	Name     string
	Code     string
	QR       string // SVG path; empty when no QR is shown
	QRSize   int

	Status     string // "Confirmed"
	StatusKind string // confirmed, cancelled, attended, no_show
	Upcoming   bool   // confirmed and not started: show calendar, code tips
	Updates    []UpdateView

	Link      string // full manage link
	Token     string
	StartUnix string
	CalendarURL,
	GoogleURL,
	WhatsAppSelf string

	CanCancel  bool
	MoveURL    string // empty when moving isn't possible
	CancelURL  string
	ChangeNote string // why it can't be changed online
	PushKey    string // empty: notifications are off
	PushURL    string
	RebookURL  string
}

// UpdateView is one line of the booking's timeline.
type UpdateView struct{ Text, Message, At string }

// FindForm is "Find my booking".
type FindForm struct {
	Business Business
	Phone    string
	Code     string
	Alert    string
}

// SavedBooking is one row of "My bookings".
type SavedBooking struct {
	URL, Service, When, Status, StatusKind string
}
