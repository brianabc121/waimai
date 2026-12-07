package app

import (
	"math"
	"testing"
)

// The customer's location in what is pasted (docs/MANUAL_ADDRESS_DESIGN.md §6),
// the cases of the browser's old tests (web/tests/maplinks.test.mjs).

func near(t *testing.T, what string, got *LatLng, lat, lng, d float64) {
	t.Helper()
	if got == nil || math.Abs(got[0]-lat) > d || math.Abs(got[1]-lng) > d {
		t.Errorf("%s: %v, want %v,%v", what, got, lat, lng)
	}
}

func TestReadMapURL(t *testing.T) {
	// a Google Maps place link: the place itself, not the middle of the map
	r := ReadMapURL("https://www.google.com/maps/place/Asten+Residences+Tower+2/@14.5639,121.0297,17z/data=!3m1!4b1!4m6!3m5!1s0x0:0x1!8m2!3d14.5641!4d121.0301!16s")
	near(t, "place", r.At, 14.5641, 121.0301, 1e-4)
	if r.Name != "Asten Residences Tower 2" {
		t.Errorf("name %q", r.Name)
	}
	near(t, "middle", ReadMapURL("https://www.google.com.ph/maps/@14.5547,121.0244,17z").At, 14.5547, 121.0244, 1e-4)
	near(t, "search", ReadMapURL("https://www.google.com/maps/search/14.5547,+121.0244?entry=tts").At, 14.5547, 121.0244, 1e-4)
	// the links WhatsApp, Apple Maps and Waze make
	for _, u := range []string{"https://maps.google.com/?q=14.5547,121.0244", "https://maps.google.com/maps?q=14.5547%2C121.0244&z=17&hl=en",
		"https://www.google.com/maps/search/?api=1&query=14.5547,121.0244", "https://maps.apple.com/place?coordinate=14.5547,121.0244&name=Home",
		"https://waze.com/ul?ll=14.5547%2C121.0244&navigate=yes", "https://www.waze.com/live-map/directions?to=ll.14.5547%2C121.0244"} {
		r := ReadMapURL(u)
		if r == nil {
			t.Errorf("%s: nothing", u)
			continue
		}
		near(t, u, r.At, 14.5547, 121.0244, 1e-4)
	}
	a := ReadMapURL("https://maps.apple.com/?ll=14.5547,121.0244&q=Greenbelt%205")
	near(t, "apple", a.At, 14.5547, 121.0244, 1e-4)
	if a.Name != "Greenbelt 5" {
		t.Errorf("apple name %q", a.Name)
	}
	// a short link is opened by the server; a link with only a name says the name
	if r := ReadMapURL("https://maps.app.goo.gl/AbC123xyz"); r == nil || r.Short != "https://maps.app.goo.gl/AbC123xyz" || r.At != nil {
		t.Errorf("short %+v", r)
	}
	if r := ReadMapURL("goo.gl/maps/Xy12"); r == nil || r.Short != "https://goo.gl/maps/Xy12" {
		t.Errorf("short %+v", r)
	}
	if r := ReadMapURL("https://www.google.com/maps/search/?api=1&query=Asten%20Residences"); r == nil || r.At != nil || r.Name != "Asten Residences" {
		t.Errorf("name only %+v", r)
	}
	// not a map: nothing
	for _, u := range []string{"https://example.com/?q=14.5547,121.0244", "https://www.google.com/search?q=14.5547,121.0244",
		"https://evilgoogle.com/maps/@14.5,121.0", "https://google.com.evil.example/maps/@14.5,121.0", "https://goo.gl/abc", "not a url",
		"https://www.google.com/maps/@0,0,3z"} {
		if r := ReadMapURL(u); r != nil {
			t.Errorf("%s: %+v", u, r)
		}
	}
}

func TestPlusCode(t *testing.T) {
	// the example of the Open Location Code project: Google's office in Zurich
	near(t, "full", PlusCode("8FVC9G8F+6X", nil), 47.365562, 8.524813, 2e-4)
	near(t, "short", PlusCode("9G8F+6X", &LatLng{47.4, 8.6}), 47.365562, 8.524813, 2e-4)
	// a short one far from the store, or without one, means nothing
	if PlusCode("9G8F+6X", &LatLng{14.5547, 121.0244}) != nil || PlusCode("9G8F+6X", nil) != nil || PlusCode("ZZZZ+ZZ", &LatLng{47.4, 8.6}) != nil {
		t.Error("a short code far away")
	}
}

func TestFindMapLink(t *testing.T) {
	s := "陈志明 0917 555 0123\nAsten Residences Tower 2, 12楼1203室\nhttps://maps.app.goo.gl/AbC123xyz"
	r, at := FindMapLink(s, nil)
	if r == nil || r.Short != "https://maps.app.goo.gl/AbC123xyz" || s[at[0]:at[1]] != "https://maps.app.goo.gl/AbC123xyz" {
		t.Errorf("short %+v %v", r, at)
	}
	// WhatsApp's "location" pasted with its words; the full stop is not the link's
	s = "I am here: https://maps.google.com/?q=14.5547,121.0244."
	r, at = FindMapLink(s, nil)
	near(t, "whatsapp", r.At, 14.5547, 121.0244, 1e-4)
	if s[:at[0]] != "I am here: " || s[at[1]:] != "." {
		t.Errorf("where %v", at)
	}
	// coordinates written out, never a phone number
	r, _ = FindMapLink("14.55470, 121.02440", nil)
	near(t, "coords", r.At, 14.5547, 121.0244, 1e-4)
	r, _ = FindMapLink("pin: 14.5547 121.0244 blue gate", nil)
	near(t, "coords", r.At, 14.5547, 121.0244, 1e-4)
	// degrees, minutes and seconds as Google Maps shows them, and degrees with N S E W
	r, _ = FindMapLink(`陈女士\n31°13'39.7"N 121°28'38.6"E`, nil)
	near(t, "dms", r.At, 31.227694, 121.477389, 1e-5)
	r, _ = FindMapLink(`37°46'19.9"N 122°24'56.5"W`, nil)
	near(t, "dms west", r.At, 37.772194, -122.415694, 1e-5)
	r, _ = FindMapLink("33.8688° S, 151.2093° E", nil)
	near(t, "degrees", r.At, -33.8688, 151.2093, 1e-5)
	for _, s := range []string{"0917 555 0123", "Asten Residences Tower 2, 12楼1203室", "12° N"} {
		if r, _ := FindMapLink(s, nil); r != nil {
			t.Errorf("%s: %+v", s, r)
		}
	}
	// a Plus Code with its town
	r, at = FindMapLink("9G8F+6X Zürich", &LatLng{47.4, 8.6})
	near(t, "plus", r.At, 47.365562, 8.524813, 2e-4)
	if !r.Plus || at != [2]int{0, 7} {
		t.Errorf("plus %+v %v", r, at)
	}
}
