package app

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// hops answers each URL asked with a redirect to the next, or a page.
type hops map[string]string

func (h hops) RoundTrip(r *http.Request) (*http.Response, error) {
	to, ok := h[r.URL.String()]
	res := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: http.NoBody, Request: r}
	if ok {
		res.StatusCode = http.StatusFound
		res.Header.Set("Location", to)
	}
	return res, nil
}

// §6, Q5: only short Google Maps links are opened, they may only lead to
// Google, in three steps at most; the consent page is looked through.
func TestMapLinkResolve(t *testing.T) {
	keep := mapLinkTransport
	defer func() { mapLinkTransport = keep }()
	place := "https://www.google.com/maps/place/Asten/@14.5640,121.0300,17z/data=!3d14.5641!4d121.0301"
	mapLinkTransport = hops{
		"https://maps.app.goo.gl/AbC123":   place,
		"https://goo.gl/maps/old1":         "https://maps.app.goo.gl/AbC123",
		"https://maps.app.goo.gl/consent1": "https://consent.google.com/ml?continue=" + strings.ReplaceAll(place, "&", "%26") + "&gl=PH",
		"https://maps.app.goo.gl/evil":     "https://evil.example.com/maps",
		"https://maps.app.goo.gl/local":    "https://127.0.0.1/",
		"https://maps.app.goo.gl/loop":     "https://maps.app.goo.gl/loop2",
		"https://maps.app.goo.gl/loop2":    "https://maps.app.goo.gl/loop3",
		"https://maps.app.goo.gl/loop3":    "https://maps.app.goo.gl/loop4",
		"https://maps.app.goo.gl/loop4":    place,
		"https://maps.app.goo.gl/plain":    "http://www.google.com/maps?q=1,2",
	}
	a := &App{}
	ctx := context.Background()
	for _, in := range []string{"https://maps.app.goo.gl/AbC123", "http://maps.app.goo.gl/AbC123", " https://goo.gl/maps/old1 ",
		"https://maps.app.goo.gl/consent1"} {
		got, err := a.ExpandMapLink(ctx, in)
		if err != nil || got != place {
			t.Fatalf("%s: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"https://maps.app.goo.gl/evil", "https://maps.app.goo.gl/local", "https://maps.app.goo.gl/loop",
		"https://maps.app.goo.gl/nowhere", "https://maps.app.goo.gl/plain"} {
		if got, err := a.ExpandMapLink(ctx, in); err == nil {
			t.Fatalf("%s should not open: %q", in, got)
		}
	}
	// nothing but the short links is asked for at all
	for _, in := range []string{"https://evil.example.com/x", "https://goo.gl/other", "https://user@maps.app.goo.gl/x", "ftp://maps.app.goo.gl/x",
		"https://www.google.com/maps/place/x"} {
		if _, err := a.ExpandMapLink(ctx, in); err == nil {
			t.Fatalf("%s was opened", in)
		}
	}
	for h, want := range map[string]bool{"google.com": true, "www.google.com.ph": true, "maps.google.co.uk": true, "consent.google.com": true,
		"google.evil.com": false, "notgoogle.com": false, "google.com.evil.ph": false, "evil.com": false, "google": false} {
		if googleHost(h) != want {
			t.Fatalf("googleHost(%q) = %v", h, !want)
		}
	}
}
