package owner

import (
	"strings"

	"bookingapp/internal/i18n"
)

// Words are what an owner's pages say for one type of business. Use common
// words an owner would say out loud.
type Words struct {
	Type, Title string // the card at setup
	Area        string // which kinds belong together: the color of the card

	Business, BusinessEx string // the business's name
	Person, People       string // who or what is booked
	PeopleEx             string // names asked at setup when set
	Count                string // "how many" on the service form; not for classes

	One, Many     string // what customers book: "game", "Games"
	Name, NameEx  string
	Length, Price string
	Spots, Max    string // classes and events only

	lang i18n.Lang
}

// Types that work the same way share their words.
var (
	careWords = Words{
		Business: "Shop name", Person: "barber", People: "Barbers",
		Count: "How many barbers do you have?",
		One:   "service", Many: "Services", Name: "Service name",
		Length: "How long does it take?", Price: "Price",
	}
	visitWords = Words{
		Business: "Clinic or doctor name", Person: "doctor", People: "Doctors",
		Count: "How many doctors do you have?",
		One:   "visit", Many: "Visits", Name: "Type of visit", NameEx: "New patient",
		Length: "Time for each patient", Price: "Visit fee",
	}
	groundWords = Words{
		Business: "Turf name", Person: "ground", People: "Grounds",
		Count: "How many grounds for this game?",
		One:   "game", Many: "Games", Name: "Which game?",
		Length: "How long is one booking?", Price: "Price for one booking",
	}
	classWords = Words{
		Business: "Studio name", Person: "teacher", People: "Teachers",
		One: "class", Many: "Classes", Name: "Class name",
		Length: "How long is the class?", Price: "Price for one person",
		Spots: "How many people can join?", Max: "How many people can one customer book for?",
	}
	lessonWords = Words{
		Business: "Your name or coaching name", Person: "teacher", People: "Teachers",
		Count: "How many teachers do you have?",
		One:   "lesson", Many: "Lessons", Name: "Lesson name",
		Length: "How long is the lesson?", Price: "Price for one lesson",
	}
	eventWords = Words{
		Business: "Organizer name", Person: "host", People: "Hosts",
		One: "event", Many: "Events", Name: "Event name",
		Length: "How long is the event?", Price: "Ticket price",
		Spots: "How many tickets?", Max: "How many tickets can one customer take?",
	}
	placeWords = Words{
		Business: "Place name", Person: "room", People: "Rooms",
		Count: "How many rooms for this?",
		One:   "service", Many: "Services", Name: "What is it for?",
		Length: "How long is one booking?", Price: "Price for one booking",
	}
	otherWords = Words{
		Business: "Business name", Person: "person or place", People: "People and places",
		Count: "How many customers can you serve at the same time?",
		One:   "service", Many: "Services", Name: "Service name",
		Length: "How long does it take?", Price: "Price",
	}
)

// allWords is in the order of business.Types.
var allWords = []Words{
	careWords.but(Words{Type: "barber", Area: "care", Title: "Barber shop", BusinessEx: "Karim's Barber", PeopleEx: "Rahim, Sumon", NameEx: "Haircut"}),
	careWords.but(Words{
		Type: "beauty", Area: "care", Title: "Beauty parlour", Business: "Parlour name", BusinessEx: "Nadia's Beauty Parlour",
		Person: "beautician", People: "Beauticians", PeopleEx: "Nadia, Sadia", Count: "How many beauticians do you have?", NameEx: "Facial",
	}),
	careWords.but(Words{
		Type: "spa", Area: "care", Title: "Spa and massage", Business: "Spa name", BusinessEx: "Lotus Spa",
		Person: "therapist", People: "Therapists", PeopleEx: "Nadia, Sadia", Count: "How many therapists do you have?", NameEx: "Body massage",
	}),
	visitWords.but(Words{Type: "doctor", Area: "health", Title: "Doctor or clinic", BusinessEx: "Dr. Rahman's Chamber", PeopleEx: "Dr. Rahman, Dr. Akter"}),
	visitWords.but(Words{
		Type: "dentist", Area: "health", Title: "Dentist", BusinessEx: "Smile Dental Care", PeopleEx: "Dr. Rahman, Dr. Akter",
		Person: "dentist", People: "Dentists", Count: "How many dentists do you have?", NameEx: "Tooth cleaning",
	}),
	visitWords.but(Words{
		Type: "physio", Area: "health", Title: "Physiotherapy", Business: "Center name", BusinessEx: "Dhaka Physio Center", PeopleEx: "Nadia, Sadia",
		Person: "therapist", People: "Therapists", Count: "How many therapists do you have?", NameEx: "Back pain therapy",
	}),
	visitWords.but(Words{
		Type: "vet", Area: "health", Title: "Pet care", BusinessEx: "Happy Paws Pet Clinic", PeopleEx: "Dr. Rahman, Dr. Akter",
		NameEx: "Pet checkup", Length: "Time for each pet",
	}),
	groundWords.but(Words{Type: "turf", Area: "sport", Title: "Football turf", BusinessEx: "Goal Box", NameEx: "Football"}),
	groundWords.but(Words{Type: "cricket", Area: "sport", Title: "Cricket ground", Business: "Ground name", BusinessEx: "Dhaka Cricket Ground", NameEx: "Cricket"}),
	groundWords.but(Words{
		Type: "badminton", Area: "sport", Title: "Badminton court", Business: "Court name", BusinessEx: "Smash Badminton",
		Person: "court", People: "Courts", Count: "How many courts for this game?", NameEx: "Badminton",
	}),
	classWords.but(Words{Type: "swimming", Area: "sport", Title: "Swimming", Business: "Pool name", BusinessEx: "Blue Wave Pool", NameEx: "Morning swim"}),
	classWords.but(Words{Type: "yoga", Area: "sport", Title: "Yoga", BusinessEx: "Sunrise Yoga", NameEx: "Morning Yoga"}),
	classWords.but(Words{
		Type: "gym", Area: "sport", Title: "Gym", Business: "Gym name", BusinessEx: "Power House Gym",
		Person: "trainer", People: "Trainers", NameEx: "Strength training",
	}),
	classWords.but(Words{Type: "dance", Area: "learn", Title: "Dance", BusinessEx: "Nupur Dance Academy", NameEx: "Dance for beginners"}),
	lessonWords.but(Words{Type: "music", Area: "learn", Title: "Music", Business: "Your name or school name", BusinessEx: "Shurer Dhara", NameEx: "Guitar lesson"}),
	lessonWords.but(Words{Type: "tutor", Area: "learn", Title: "Private tutor", Business: "Your name", BusinessEx: "Rahman Sir", NameEx: "Math, class 9"}),
	classWords.but(Words{
		Type: "coaching", Area: "learn", Title: "Coaching center", Business: "Coaching name", BusinessEx: "Rahman Math Coaching", NameEx: "Math, class 9",
		Spots: "How many students can join?", Max: "How many seats can one person book?",
	}),
	eventWords.but(Words{Type: "event", Area: "event", Title: "Event", BusinessEx: "Dhaka Events", NameEx: "Music night"}),
	eventWords.but(Words{
		Type: "workshop", Area: "event", Title: "Workshop", BusinessEx: "Dhaka Workshops",
		One: "workshop", Many: "Workshops", Name: "Workshop name", NameEx: "Photography workshop", Length: "How long is the workshop?",
	}),
	placeWords.but(Words{
		Type: "photo", Area: "event", Title: "Photo studio", Business: "Studio name", BusinessEx: "Studio 71",
		Person: "studio", People: "Studios", Count: "How many studios for this?", NameEx: "Passport photo",
	}),
	placeWords.but(Words{Type: "room", Area: "event", Title: "Meeting room", BusinessEx: "Dhaka Meeting Rooms", NameEx: "Meeting"}),
	otherWords.but(Words{
		Type: "repair", Area: "work", Title: "Repair service", BusinessEx: "Karim's Repairs",
		Person: "technician", People: "Technicians", PeopleEx: "Rahim, Sumon", Count: "How many technicians do you have?", NameEx: "Phone repair",
	}),
	otherWords.but(Words{
		Type: "consultant", Area: "work", Title: "Lawyer or consultant", Business: "Your name or firm name", BusinessEx: "Rahman & Associates",
		Person: "consultant", People: "Consultants", PeopleEx: "Mr. Rahman, Ms. Akter", Count: "How many consultants do you have?",
		One: "meeting", Many: "Meetings", Name: "Type of meeting", NameEx: "First meeting", Length: "How long is one meeting?", Price: "Fee",
	}),
	otherWords.but(Words{Type: "other", Area: "work", Title: "Something else", BusinessEx: "My Business", NameEx: "Appointment"}),
}

// but is the same words with some changed.
func (w Words) but(o Words) Words {
	w.Type, w.Area = o.Type, o.Area
	to := w.texts()
	for i, s := range o.texts() {
		if *s != "" {
			*to[i] = *s
		}
	}
	return w
}

// WordsFor falls back to "Something else".
func WordsFor(l i18n.Lang, businessType string) Words {
	for _, w := range allWords {
		if w.Type == businessType {
			return w.in(l)
		}
	}
	return allWords[len(allWords)-1].in(l)
}

func (w Words) in(l i18n.Lang) Words {
	w.lang = l
	for _, s := range w.texts() {
		*s = l.T(*s)
	}
	return w
}

// texts are the fields people read.
func (w *Words) texts() []*string {
	return []*string{
		&w.Title, &w.Business, &w.BusinessEx, &w.Person, &w.People, &w.PeopleEx, &w.Count,
		&w.One, &w.Many, &w.Name, &w.NameEx, &w.Length, &w.Price, &w.Spots, &w.Max,
	}
}

// For returns the words for one service. A business can offer both kinds (a
// doctor with a group session): the unusual kind gets general words, and the
// people keep their name.
func (w Words) For(group bool) Words {
	if group == (w.Spots != "") {
		return w
	}
	general := WordsFor(w.lang, "other")
	if group {
		general = WordsFor(w.lang, "yoga")
		general.One, general.Name, general.NameEx = w.lang.T("group session"), w.lang.T("Session name"), w.lang.T("Group session")
		general.Spots, general.Max = w.lang.T("How many people can join?"), w.lang.T("How many people can one customer book for?")
		general.Length = w.lang.T("How long is the session?")
	}
	general.Person, general.People, general.Many = w.Person, w.People, w.Many
	if group {
		general.Count = ""
	}
	return general
}

// a puts the right article before an English word: "a game", "an event".
func (w Words) a(word string) string {
	if w.lang == i18n.Bangla {
		return word
	}
	if word != "" && strings.ContainsRune("aeiou", rune(word[0])) {
		return "an " + word
	}
	return "a " + word
}

// AllWords are the choices at setup.
func AllWords(l i18n.Lang) []Words {
	out := make([]Words, len(allWords))
	for i, w := range allWords {
		out[i] = w.in(l)
	}
	return out
}

// title is "Service": what is booked, as the label of a field.
func (w Words) title() string {
	r := []rune(w.One)
	return strings.ToUpper(string(r[:1])) + string(r[1:])
}

// typeGroup is types that belong together: a button above the choice of types.
type typeGroup struct {
	ID, Title, Icon string // ID is the types' Area
}

var typeGroups = []typeGroup{
	{ID: "health", Title: "Health", Icon: "heart"},
	{ID: "care", Title: "Beauty", Icon: "sparkles"},
	{ID: "sport", Title: "Sports", Icon: "trophy"},
	{ID: "learn", Title: "Classes", Icon: "school"},
	{ID: "event", Title: "Events", Icon: "date"},
	{ID: "work", Title: "Services", Icon: "settings"},
}

// inGroups puts the types in the order of the groups.
func inGroups(types []Words) []Words {
	out := make([]Words, 0, len(types))
	for _, g := range typeGroups {
		for _, w := range types {
			if w.Area == g.ID {
				out = append(out, w)
			}
		}
	}
	return out
}

// TypeIcon is the picture of a business type (see components.Icon).
func TypeIcon(businessType string) string {
	if icon, ok := typeIcons[businessType]; ok {
		return icon
	}
	return "apps"
}

// typeIcons are the pictures of the business types.
var typeIcons = map[string]string{
	"barber": "scissors", "beauty": "perfume", "spa": "flower", "doctor": "stethoscope", "dentist": "tooth", "physio": "massage", "vet": "paw",
	"turf": "ball", "cricket": "cricket", "badminton": "shuttle", "swimming": "swimming", "yoga": "yoga", "gym": "dumbbell",
	"dance": "dance", "music": "music", "tutor": "school", "coaching": "chalkboard",
	"event": "event", "workshop": "bulb", "photo": "camera", "room": "door", "repair": "tool", "consultant": "briefcase", "other": "apps",
}
