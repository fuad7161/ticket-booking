package business

// Place is where a business is. One answer gives its timezone, currency and
// the country assumed for phone numbers typed without a country code.
type Place struct {
	Zone     string // IANA timezone
	Name     string
	Region   string // ISO country
	Currency string
	Lat, Lng float64 // of the city in Zone, where the map opens
}

// Places are the choices when setting up a business, the first one being the
// default.
var Places = []Place{
	{"Asia/Dhaka", "Bangladesh", "BD", "BDT", 23.8103, 90.4125},
	{"Australia/Sydney", "Australia (Sydney, Melbourne)", "AU", "AUD", -33.8688, 151.2093},
	{"Australia/Perth", "Australia (Perth)", "AU", "AUD", -31.9523, 115.8613},
	{"Asia/Bahrain", "Bahrain", "BH", "BHD", 26.2235, 50.5876},
	{"Asia/Thimphu", "Bhutan", "BT", "BTN", 27.4728, 89.639},
	{"America/Toronto", "Canada (Toronto)", "CA", "CAD", 43.6532, -79.3832},
	{"America/Vancouver", "Canada (Vancouver)", "CA", "CAD", 49.2827, -123.1207},
	{"Europe/Paris", "France", "FR", "EUR", 48.8566, 2.3522},
	{"Europe/Berlin", "Germany", "DE", "EUR", 52.52, 13.405},
	{"Asia/Kolkata", "India", "IN", "INR", 22.5726, 88.3639},
	{"Asia/Jakarta", "Indonesia (Jakarta)", "ID", "IDR", -6.2088, 106.8456},
	{"Europe/Dublin", "Ireland", "IE", "EUR", 53.3498, -6.2603},
	{"Europe/Rome", "Italy", "IT", "EUR", 41.9028, 12.4964},
	{"Asia/Kuwait", "Kuwait", "KW", "KWD", 29.3759, 47.9774},
	{"Asia/Kuala_Lumpur", "Malaysia", "MY", "MYR", 3.139, 101.6869},
	{"Indian/Maldives", "Maldives", "MV", "MVR", 4.1755, 73.5093},
	{"Asia/Kathmandu", "Nepal", "NP", "NPR", 27.7172, 85.324},
	{"Asia/Muscat", "Oman", "OM", "OMR", 23.588, 58.3829},
	{"Asia/Karachi", "Pakistan", "PK", "PKR", 24.8607, 67.0011},
	{"Asia/Qatar", "Qatar", "QA", "QAR", 25.2854, 51.531},
	{"Asia/Riyadh", "Saudi Arabia", "SA", "SAR", 24.7136, 46.6753},
	{"Asia/Singapore", "Singapore", "SG", "SGD", 1.3521, 103.8198},
	{"Europe/Madrid", "Spain", "ES", "EUR", 40.4168, -3.7038},
	{"Asia/Colombo", "Sri Lanka", "LK", "LKR", 6.9271, 79.8612},
	{"Asia/Bangkok", "Thailand", "TH", "THB", 13.7563, 100.5018},
	{"Asia/Dubai", "United Arab Emirates", "AE", "AED", 25.2048, 55.2708},
	{"Europe/London", "United Kingdom", "GB", "GBP", 51.5072, -0.1276},
	{"America/New_York", "United States (Eastern)", "US", "USD", 40.7128, -74.006},
	{"America/Chicago", "United States (Central)", "US", "USD", 41.8781, -87.6298},
	{"America/Denver", "United States (Mountain)", "US", "USD", 39.7392, -104.9903},
	{"America/Los_Angeles", "United States (Pacific)", "US", "USD", 34.0522, -118.2437},
}

// Country is the ISO country of a business with this timezone; empty: unknown.
func Country(zone string) string {
	p, _ := findPlace(zone)
	return p.Region
}

func findPlace(zone string) (Place, bool) {
	for _, p := range Places {
		if p.Zone == zone {
			return p, true
		}
	}
	return Place{}, false
}
