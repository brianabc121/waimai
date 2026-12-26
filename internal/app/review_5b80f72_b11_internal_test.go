package app

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Review 5b80f72, batch 11 (the plaza, second-hand, jobs, news, the mall,
// SEO and addresses): what needs no database.

// B24-1: a city of stores' posts only does not stop at three: the waiting
// go on, and a longer window starts as the shorter one did.
func TestReviewB11PlazaStoresOnly(t *testing.T) {
	var ps []*postRow
	for i := range 61 {
		p := &postRow{brandID: 1}
		p.ID = int64(1000 - i)
		ps = append(ps, p)
	}
	short := plazaAssemble(ps[:40], false, 2, nil, 0)
	long := plazaAssemble(ps, false, 2, nil, 0)
	if len(long) < 40 {
		t.Fatalf("61 stores' posts, the window not all read: %d shown", len(long))
	}
	if len(short) > len(long) {
		t.Fatalf("a longer window shows less: %d, %d", len(short), len(long))
	}
	for i, p := range short {
		if long[i].ID != p.ID {
			t.Fatalf("place %d: %d in the short window, %d in the long one", i, p.ID, long[i].ID)
		}
	}
	// with customers' in between, no more than three stores' of six
	var mixed []*postRow
	for i := range 30 {
		p := &postRow{brandID: 1}
		if i%4 == 3 {
			p.brandID = 0
		}
		p.ID = int64(i + 1)
		mixed = append(mixed, p)
	}
	out := plazaAssemble(mixed, true, 2, nil, 0)
	if len(out) != 30 {
		t.Fatalf("all of a complete window: %d", len(out))
	}
	run := 0
	for i := range out[:12] {
		if out[i].brandID != 0 {
			run++
		}
		if i >= plazaStoreRun && out[i-plazaStoreRun].brandID != 0 {
			run--
		}
		if run > plazaStoreMax {
			t.Fatalf("more than %d stores' in six at %d", plazaStoreMax, i)
		}
	}
}

// B24-10: the letters of a messaging app's short name inside a word are no
// contact; standing on their own with an account they are.
func TestReviewB11ContactWords(t *testing.T) {
	for _, s := range []string{"Postgraduate students get 10% off", "outgrowing this place", "Lineup of the week: Tiramisu", "a skyline id photo"} {
		if got := contactIn(s, true); got != "" {
			t.Errorf("%q: %q taken for a contact", s, got)
		}
	}
	for _, s := range []string{"加我 tg: hippo_cafe", "wx abc12345", "微信 abc12345", "my line id: hippocafe", "加我wx：abc12345"} {
		if got := contactIn(s, true); got == "" {
			t.Errorf("%q: the contact missed", s)
		}
	}
}

// B25-1: words of the list in Latin letters are whole words: a hammock,
// an accounting book, a shabu-shabu pot are sold; what the list is about
// is not, written apart, together or with a hyphen.
func TestReviewB11MarketWords(t *testing.T) {
	for _, ok := range []string{"Hammock, selling something for exercise", "Accounting textbook", "shabu shabu pot", "Carpet for sale",
		"Methodology notes, ammonia-free cleaner", "二手书架"} {
		if k, w := marketBannedIn(ok); k != 0 {
			t.Errorf("%q: kind %d %v", ok, k, w)
		}
	}
	for text, want := range map[string]int{"selling shabu": 1, "Sleeping pills": 2, "sleepingpills cheap": 2, "e-cig kit": 2, "pet for sale": 3,
		"puppies": 3, "netflix account": 4, "Gift-card 500": 5, "卖大麻": 1, "Bullets, 9mm": 1} {
		if k, w := marketBannedIn(text); k != want {
			t.Errorf("%q: kind %d %v, want %d", text, k, w, want)
		}
	}
}

// B25-8: a job's words: "a broad menu" is not work abroad, years of
// experience are not an age; an age and work abroad still are.
func TestReviewB11JobWords(t *testing.T) {
	c := checkJobText("We serve a broad menu; experience over 10 years preferred. Live in Makati is fine.")
	if len(c.Abroad) > 0 || len(c.Discrim) > 0 || len(c.LiveIn) > 0 || c.blocked() {
		t.Fatalf("fine words: %+v", c)
	}
	for text, what := range map[string]string{"Work abroad, free flight": "abroad", "Applicants under 30 years old": "age", "aged 18-35 only": "age",
		"Female only": "discrim", "Training fee 500 first": "fee", "live-in helper": "livein", "限女性": "discrim", "18-35岁": "age"} {
		c := checkJobText(text)
		got := map[string]bool{"abroad": len(c.Abroad) > 0, "age": len(c.Discrim) > 0, "discrim": len(c.Discrim) > 0, "fee": len(c.Fee) > 0,
			"livein": len(c.LiveIn) > 0}
		if !got[what] {
			t.Errorf("%q: %+v", text, c)
		}
	}
	// "any age" says the opposite
	if c := checkJobText("Any age, any gender welcome"); len(c.Discrim) > 0 {
		t.Fatalf("any age: %+v", c.Discrim)
	}
}

// B26-3: an item with no link is left, not taken for the feed's own address.
func TestReviewB11FeedNoLink(t *testing.T) {
	base, _ := url.Parse("https://news.example.com/feed.xml")
	items, err := parseNewsFeed([]byte(`<?xml version="1.0"?><rss version="2.0"><channel><title>t</title>
		<item><title>No link here</title><description>a summary</description></item>
		<item><title>One with a link</title><link>https://news.example.com/a1</link></item>
	</channel></rss>`), base)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].URL != "https://news.example.com/a1" {
		t.Fatalf("items %+v", items)
	}
}

// B26-17: robots.txt rules with "*" and "$" are kept to.
func TestReviewB11RobotsWildcards(t *testing.T) {
	r := parseNewsRobots("User-agent: *\nDisallow: /*.pdf$\nDisallow: /search*q=\nAllow: /news/*/open$\nDisallow: /news/\n")
	for path, want := range map[string]bool{
		"/files/a.pdf":      false,
		"/files/a.pdf?x=1":  true,
		"/search/all?q=x":   false,
		"/search/all":       true,
		"/news/2026/open":   true,
		"/news/2026/open/2": false,
		"/news/2026/closed": false,
		"/about":            true,
	} {
		if got := r.may(path); got != want {
			t.Errorf("%s: may %v, want %v", path, got, want)
		}
	}
}

// B27-1, B27-9: a store whose name starts with a list's mark, or is kept
// with a space at its end, is quoted, not a panic.
func TestReviewB11GeoQuotes(t *testing.T) {
	md := "Good burgers:\n- #1 Burger is popular with students.\n- Others"
	at := strings.Index(md, "#1 Burger")
	if q := geoSentence(md, at, len("#1 Burger")); q != "#1 Burger is popular with students." {
		t.Fatalf("#1 Burger: %q", q)
	}
	an := geoAnalyze("For fried chicken try Jollibee", nil, testGeoSite(), []geoBrand{{ID: 7, Name: "Jollibee "}})
	if q := an.Quotes["7"]; q != "For fried chicken try Jollibee" {
		t.Fatalf("a name kept with a space: %q", q)
	}
}

// B27-2: a name or a street that starts like a word to the rider is not a note.
func TestReviewB11PasteNoteWords(t *testing.T) {
	r := parsePaste(pasteIn{Text: "Justin Cruz\n09175550123\nCalle Luna 45, Makati", Country: "PH", Near: storeNear("PH")})
	if fv(r.Fields.Name) != "Justin Cruz" || !strings.Contains(fv(r.Fields.Address), "Calle Luna 45") || r.Fields.Note != nil {
		t.Fatalf("name %q, address %q, note %+v", fv(r.Fields.Name), fv(r.Fields.Address), r.Fields.Note)
	}
	for s, want := range map[string]bool{"hi": true, "Hi!": true, "po": true, "Hillcrest": false, "Poblacion": false, "thanks": true, "Thankful St": false} {
		if pasteGreetRe.MatchString(s) != want {
			t.Errorf("%q a greeting: %v", s, !want)
		}
	}
}

// B27-4: a floor or a lot with a "+" is not a Plus Code.
func TestReviewB11NotPlusCodes(t *testing.T) {
	near := &LatLng{14.5547, 121.0244}
	for _, s := range []string{"Unit GF+2F, Rada St", "Lot 88+89 Phase 2", "Bldg 2C+3F"} {
		if r, _ := FindMapLink(s, near); r != nil {
			t.Errorf("%q: %+v", s, r.At)
		}
	}
	if r, _ := FindMapLink("here: 9G8F+6X Zurich", &LatLng{47.4, 8.6}); r == nil || !r.Plus {
		t.Fatalf("a short Plus Code: %+v", r)
	}
}

// B27-7: an address part with no place in the text is joined, not read at
// a place it has not.
func TestReviewB11AddressNoSpans(t *testing.T) {
	p := &paster{}
	p.address = []field{{v: "Trump Tower", by: "rule", sure: true}}
	p.finishAddress("Century City", nil, true)
	if len(p.address) != 1 || !strings.Contains(p.address[0].v, "Trump Tower") || !strings.Contains(p.address[0].v, "Century City") {
		t.Fatalf("address %+v", p.address)
	}
}

// B27-13: the time zones the longitude lines got wrong.
func TestReviewB11TimeZones(t *testing.T) {
	for _, c := range []struct {
		cc       string
		lat, lng float64
		want     string
	}{
		{"CA", 44.65, -63.57, "America/Halifax"},
		{"CA", 45.96, -66.64, "America/Halifax"},
		{"CA", 47.56, -52.71, "America/St_Johns"},
		{"CA", 46.81, -71.21, "America/Toronto"},
		{"CA", 50.45, -104.61, "America/Regina"},
		{"CA", 51.05, -114.07, "America/Edmonton"},
		{"CA", 49.89, -119.5, "America/Vancouver"},
		{"US", 36.16, -86.78, "America/Chicago"},
		{"US", 33.52, -86.8, "America/Chicago"},
		{"US", 35.96, -83.92, "America/New_York"},
		{"US", 33.45, -112.07, "America/Phoenix"},
		{"US", 43.6, -116.2, "America/Boise"},
		{"US", 35.2, -101.83, "America/Chicago"},
		{"US", 31.76, -106.49, "America/Denver"},
		{"US", 36.17, -115.14, "America/Los_Angeles"},
		{"US", 35.08, -106.65, "America/Denver"},
	} {
		got := TimezoneOf(c.cc, c.lat, c.lng)
		if got != c.want {
			t.Errorf("%s %v,%v: %s, want %s", c.cc, c.lat, c.lng, got, c.want)
		}
		if _, err := time.LoadLocation(got); err != nil {
			t.Errorf("%s: %v", got, err)
		}
	}
}

// B28b-12: a system text is filled in one pass: a store's name with
// "{no}" in it is not filled again.
func TestReviewB11SysTextOnePass(t *testing.T) {
	a := &App{}
	got := a.sysText(context.Background(), "en", "sys.sms.order", "store", "Tea {no}", "no", "12", "status", "ready")
	if got != "[Tea {no}] 12: ready." {
		t.Fatalf("%q", got)
	}
}

// b11FailQ is a database that does not answer.
type b11FailQ struct{}

func (b11FailQ) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errors.New("down")
}
func (b11FailQ) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, errors.New("down")
}
func (b11FailQ) QueryRow(context.Context, string, ...any) pgx.Row { return nil }

// B28b-13: corrections that could not be read are not kept as "none" for a
// minute: the ones read last go on, and the next text reads them again.
func TestReviewB11SysFixNotKeptOnError(t *testing.T) {
	ctx := context.Background()
	a := &App{fixed: &sysFixCache{m: map[string]sysFixes{
		"th": {at: time.Now().Add(-2 * time.Minute), texts: map[string]string{"sys.sms.order": "ร้าน {store} {no} {status}"}}}}}
	if got := a.sysTextIn(ctx, b11FailQ{}, "th", "sys.sms.order", "store", "A", "no", "1", "status", "x"); got != "ร้าน A 1 x" {
		t.Fatalf("the corrections read last: %q", got)
	}
	if f := a.fixed.m["th"]; time.Since(f.at) < time.Minute {
		t.Fatal("a failed read was kept")
	}
	a.sysTextIn(ctx, b11FailQ{}, "vi", "sys.sms.order", "store", "A", "no", "1", "status", "x")
	if _, ok := a.fixed.m["vi"]; ok {
		t.Fatal("no corrections kept for a minute after a failed read")
	}
}
