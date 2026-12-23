package business

// Place is where a business is. One answer gives its timezone, currency and
// the country assumed for phone numbers typed without a country code.
type Place struct {
	Zone     string // IANA timezone
	Name     string
	Region   string // ISO country
	Currency string
}

// Places are the choices when setting up a business, the first one being the
// default.
var Places = []Place{
	{"Asia/Dhaka", "Bangladesh", "BD", "BDT"},
	{"Australia/Sydney", "Australia (Sydney, Melbourne)", "AU", "AUD"},
	{"Australia/Perth", "Australia (Perth)", "AU", "AUD"},
	{"Asia/Bahrain", "Bahrain", "BH", "BHD"},
	{"Asia/Thimphu", "Bhutan", "BT", "BTN"},
	{"America/Toronto", "Canada (Toronto)", "CA", "CAD"},
	{"America/Vancouver", "Canada (Vancouver)", "CA", "CAD"},
	{"Europe/Paris", "France", "FR", "EUR"},
	{"Europe/Berlin", "Germany", "DE", "EUR"},
	{"Asia/Kolkata", "India", "IN", "INR"},
	{"Asia/Jakarta", "Indonesia (Jakarta)", "ID", "IDR"},
	{"Europe/Dublin", "Ireland", "IE", "EUR"},
	{"Europe/Rome", "Italy", "IT", "EUR"},
	{"Asia/Kuwait", "Kuwait", "KW", "KWD"},
	{"Asia/Kuala_Lumpur", "Malaysia", "MY", "MYR"},
	{"Indian/Maldives", "Maldives", "MV", "MVR"},
	{"Asia/Kathmandu", "Nepal", "NP", "NPR"},
	{"Asia/Muscat", "Oman", "OM", "OMR"},
	{"Asia/Karachi", "Pakistan", "PK", "PKR"},
	{"Asia/Qatar", "Qatar", "QA", "QAR"},
	{"Asia/Riyadh", "Saudi Arabia", "SA", "SAR"},
	{"Asia/Singapore", "Singapore", "SG", "SGD"},
	{"Europe/Madrid", "Spain", "ES", "EUR"},
	{"Asia/Colombo", "Sri Lanka", "LK", "LKR"},
	{"Asia/Bangkok", "Thailand", "TH", "THB"},
	{"Asia/Dubai", "United Arab Emirates", "AE", "AED"},
	{"Europe/London", "United Kingdom", "GB", "GBP"},
	{"America/New_York", "United States (Eastern)", "US", "USD"},
	{"America/Chicago", "United States (Central)", "US", "USD"},
	{"America/Denver", "United States (Mountain)", "US", "USD"},
	{"America/Los_Angeles", "United States (Pacific)", "US", "USD"},
}

func findPlace(zone string) (Place, bool) {
	for _, p := range Places {
		if p.Zone == zone {
			return p, true
		}
	}
	return Place{}, false
}
