package business

import "testing"

func TestPin(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "  ": "", "23.7806,90.4193": "23.7806,90.4193", " -33.86881234 , 151.2 ": "-33.868812,151.2", "0,0": "0,0", "90,-180": "90,-180",
		"23.7": "-", ",": "-", "1,2,3": "-", "91,0": "-", "0,180.1": "-", "NaN,1": "-", "1,Inf": "-", "a,b": "-", "1,2&x=3": "-",
	} {
		lat, lng, ok := readPin(in)
		if (want == "-") == ok || (ok && Pin(lat, lng) != want) {
			t.Errorf("readPin(%q) = %q, %v; want %q", in, Pin(lat, lng), ok, want)
		}
	}
	for _, p := range Places {
		if at := MapStart(p.Zone); at == "" || p.Lat == 0 || p.Lng == 0 {
			t.Errorf("%s: the map has nowhere to open", p.Zone)
		}
	}
	if MapStart("Mars/Base") != "" {
		t.Error("an unknown place has a start")
	}
}

// A pin and a link would lead to two places, so the new one replaces the old.
func TestPinOrLink(t *testing.T) {
	e := newEnv(t)
	p := e.business("pin@example.com", "Karim")
	for i, c := range []struct{ pin, link, wantPin, wantLink string }{
		{"", "https://maps.example/a", "", "https://maps.example/a"},
		{"23.78,90.41", "https://maps.example/a", "23.78,90.41", ""}, // the pin is new
		{"23.78,90.41", "", "23.78,90.41", ""},
		{"23.78,90.41", "https://maps.example/b", "", "https://maps.example/b"}, // the link is new
		{"", "", "", ""},
	} {
		if err := e.svc.Update(e.ctx, p.ID, Details{Name: "Karim", Phone: "01711-000001", MapPin: c.pin, MapLink: c.link}); err != nil {
			t.Fatal(err)
		}
		got, _ := e.q.GetProvider(e.ctx, p.ID)
		if pin := Pin(got.MapLat, got.MapLng); pin != c.wantPin || got.MapLink != c.wantLink {
			t.Errorf("%d: got %q %q, want %q %q", i, pin, got.MapLink, c.wantPin, c.wantLink)
		}
	}
}
