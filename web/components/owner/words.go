package owner

import "strings"

// Words are what an owner's pages say for one type of business. Use common
// words an owner would say out loud.
type Words struct {
	Type, Title, Help string // the choice at setup

	Business, BusinessEx string // the business's name
	Person, People       string // who or what is booked
	PeopleEx             string // names asked at setup when set
	Count                string // "how many" on the service form; not for classes

	One, Many     string // what customers book: "game", "Games"
	Name, NameEx  string
	Length, Price string
	Spots, Max    string // classes and events only
}

// allWords is in the order of business.Types.
var allWords = []Words{
	{
		Type: "barber", Title: "Barber or salon", Help: "Haircut, beard trim, facial",
		Business: "Shop name", BusinessEx: "Karim's Barber", Person: "barber", People: "Barbers", PeopleEx: "Rahim, Sumon",
		Count: "How many barbers do you have?",
		One:   "service", Many: "Services", Name: "Service name", NameEx: "Haircut",
		Length: "How long does it take?", Price: "Price",
	},
	{
		Type: "doctor", Title: "Doctor or clinic", Help: "Patient visits by appointment",
		Business: "Clinic or doctor name", BusinessEx: "Dr. Rahman's Chamber", Person: "doctor", People: "Doctors", PeopleEx: "Dr. Rahman, Dr. Akter",
		Count: "How many doctors do you have?",
		One:   "visit", Many: "Visits", Name: "Type of visit", NameEx: "New patient",
		Length: "Time for each patient", Price: "Visit fee",
	},
	{
		Type: "turf", Title: "Turf or sports ground", Help: "Football, cricket, badminton",
		Business: "Turf name", BusinessEx: "Goal Box", Person: "ground", People: "Grounds",
		Count: "How many grounds for this game?",
		One:   "game", Many: "Games", Name: "Which game?", NameEx: "Football",
		Length: "How long is one booking?", Price: "Price for one booking",
	},
	{
		Type: "yoga", Title: "Yoga, gym or dance", Help: "Classes many people join together",
		Business: "Studio name", BusinessEx: "Sunrise Yoga", Person: "teacher", People: "Teachers",
		One: "class", Many: "Classes", Name: "Class name", NameEx: "Morning Yoga",
		Length: "How long is the class?", Price: "Price for one person",
		Spots: "How many people can join?", Max: "How many people can one customer book for?",
	},
	{
		Type: "tutor", Title: "Tutor or coaching", Help: "Lessons with one student at a time",
		Business: "Your name or coaching name", BusinessEx: "Rahman Math Coaching", Person: "teacher", People: "Teachers",
		Count: "How many teachers do you have?",
		One:   "lesson", Many: "Lessons", Name: "Lesson name", NameEx: "Math, class 9",
		Length: "How long is the lesson?", Price: "Price for one lesson",
	},
	{
		Type: "event", Title: "Event or workshop", Help: "Sell or give out tickets",
		Business: "Organizer name", BusinessEx: "Dhaka Workshops", Person: "host", People: "Hosts",
		One: "event", Many: "Events", Name: "Event name", NameEx: "Photography workshop",
		Length: "How long is the event?", Price: "Ticket price",
		Spots: "How many tickets?", Max: "How many tickets can one customer take?",
	},
	{
		Type: "room", Title: "Room or studio", Help: "Meeting room, photo studio, practice room",
		Business: "Place name", BusinessEx: "Studio 71", Person: "room", People: "Rooms",
		Count: "How many rooms for this?",
		One:   "service", Many: "Services", Name: "What is it for?", NameEx: "Meeting",
		Length: "How long is one booking?", Price: "Price for one booking",
	},
	{
		Type: "other", Title: "Something else", Help: "Anything people book a time for",
		Business: "Business name", BusinessEx: "Karim's Repairs", Person: "person or place", People: "People and places",
		Count: "How many customers can you serve at the same time?",
		One:   "service", Many: "Services", Name: "Service name", NameEx: "Phone repair",
		Length: "How long does it take?", Price: "Price",
	},
}

// WordsFor falls back to "Something else".
func WordsFor(businessType string) Words {
	for _, w := range allWords {
		if w.Type == businessType {
			return w
		}
	}
	return allWords[len(allWords)-1]
}

// For returns the words for one service. A business can offer both kinds (a
// doctor with a group session): the unusual kind gets general words, and the
// people keep their name.
func (w Words) For(group bool) Words {
	if group == (w.Spots != "") {
		return w
	}
	general := WordsFor("other")
	if group {
		general = WordsFor("yoga")
		general.One, general.Name, general.NameEx = "group session", "Session name", "Group session"
		general.Length = "How long is the session?"
	}
	general.Person, general.People, general.Many = w.Person, w.People, w.Many
	if group {
		general.Count = ""
	}
	return general
}

// a puts the right article before a word: "a game", "an event".
func a(word string) string {
	if word != "" && strings.ContainsRune("aeiou", rune(word[0])) {
		return "an " + word
	}
	return "a " + word
}
