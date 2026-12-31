package business

import (
	"math"
	"strconv"
	"strings"
)

// Pin writes a spot on the map as "23.7806,90.4193"; empty: none was chosen.
func Pin(lat, lng *float64) string {
	if lat == nil || lng == nil {
		return ""
	}
	return coordinate(*lat) + "," + coordinate(*lng)
}

func coordinate(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// readPin reads what the map sends. Six decimals are about 10 centimetres.
func readPin(s string) (lat, lng *float64, ok bool) {
	if s = strings.TrimSpace(s); s == "" {
		return nil, nil, true
	}
	a, b, _ := strings.Cut(s, ",")
	read := func(s string, most float64) *float64 {
		f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil || !(math.Abs(f) <= most) { // also not a number
			return nil
		}
		f = math.Round(f*1e6) / 1e6
		return &f
	}
	lat, lng = read(a, 90), read(b, 180)
	if lat == nil || lng == nil {
		return nil, nil, false
	}
	return lat, lng, true
}

// MapStart is where the map opens for a business without a pin: the main city
// of its timezone, empty when we don't know it.
func MapStart(zone string) string {
	p, ok := findPlace(zone)
	if !ok {
		return ""
	}
	return Pin(&p.Lat, &p.Lng)
}
