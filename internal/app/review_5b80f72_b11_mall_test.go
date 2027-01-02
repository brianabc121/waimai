package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, batch 11: the mall, home visits, the language page
// (B28b).

// B28b-1: an application turned down says so in the applicant's language,
// not the words of one approved.
func TestReviewB11ApplicationTurnedDown(t *testing.T) {
	a, ctx := need(t), context.Background()
	cust, phone := customer(t)
	var id int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO merchant_applications (source, store_name, contact_name, phone, customer_id)
		VALUES ('app', '小面馆', '王', $1, $2) RETURNING id`, phone, cust).Scan(&id))
	noErr(t, a.AdminDecideApplication(ctx, adminActor(t), id, "rejected", "资料不全"))
	var key, title string
	noErr(t, a.DB.QueryRow(ctx, `SELECT msg_key, title FROM customer_messages WHERE customer_id=$1 ORDER BY id DESC LIMIT 1`, cust).
		Scan(&key, &title))
	if key != "apply_rejected" || !strings.Contains(title, "未通过") {
		t.Fatalf("turned down: key %q, title %q", key, title)
	}
}

// B28b-2: the stores taking bookings in a city, asked for by the city
// alone.
func TestReviewB11ServicesByCity(t *testing.T) {
	ctx := context.Background()
	s := newHomeShop(t)
	city := uniq("City")
	_, err := testApp.DB.Exec(ctx, `UPDATE branches SET city=$2, country_code='PH', mall_listed=true, mall_hidden=false,
		opened_at=now() WHERE id=$1`, s.branchID, city)
	noErr(t, err)
	for _, q := range []app.MallServiceQuery{{City: city, Lang: "zh"}, {CountryCode: "ph", City: city, Lang: "zh"}} {
		list, err := testApp.MallServices(ctx, q)
		noErr(t, err)
		if len(list.Stores) != 1 || list.Stores[0].Slug != s.slug {
			t.Fatalf("%+v: %+v", q, list)
		}
	}
}

// B28b-4: more done at a home frees the way back of who does it, not the
// way there of someone coming later.
func TestReviewB11HomeLaterWayThere(t *testing.T) {
	s := newHomeShop(t)
	ctx, a := context.Background(), testApp
	ann, bea := s.staff["Ann"], s.staff["Bea"]
	o, err := s.bookAt(t, s.at(1, 10, 0), "home", s.at2(ann), s.at2(bea))
	noErr(t, err)
	there := [2]time.Time{s.at(1, 11, 30), s.at(1, 12, 0)}
	back := [2]time.Time{s.at(1, 14, 0), s.at(1, 14, 30)}
	if w := trips(t, o.ID, bea); !sameSpans(w, there, back) {
		t.Fatalf("Bea's way: %v", w)
	}
	near := s.home
	noErr(t, a.HomeDepart(ctx, o.ID, s.users["Ann"], s.staff0()))
	_, err = a.HomeArrive(ctx, o.ID, s.users["Ann"], &near, s.staff0())
	noErr(t, err)
	o = s.order(t, o.ID)
	noErr(t, a.AddToService(ctx, o.ID, app.ServiceAddInput{Services: []app.ServiceLineInput{{Guest: 1, ItemID: s.windows, StaffID: ann}},
		ExpectedVersion: o.Version}, s.staff0()))
	checked(t, "more done at the home", o.ID)
	if w := trips(t, o.ID, bea); !sameSpans(w, there, back) {
		t.Fatalf("Bea's way after Ann did more: %v", w)
	}
}

// B28b-5, B28b-7: a text with no English does not stop the others being
// filled in; what comes back is what was saved, not a translation of a
// text corrected by hand.
func TestReviewB11FillUITexts(t *testing.T) {
	need(t)
	ctx := context.Background()
	a := app.New(testApp.DB, "test-secret")
	a.Translator = b11StrictTranslator{}
	admin := adminActor(t)
	fixed, blank, fresh := uniq("t.k"), uniq("t.k"), uniq("t.k")
	noErr(t, a.SaveUITexts(ctx, admin, "th", []app.UIEdit{{Key: fixed, Text: "ปุ่ม"}}))
	m, err := a.FillUITexts(ctx, admin, "th", []app.UISource{{Key: fixed, En: "Button"}, {Key: blank, En: " ", Zh: "空"},
		{Key: fresh, En: "Pay"}})
	noErr(t, err)
	if len(m) != 1 || m[fresh] != "th:Pay" {
		t.Fatalf("filled %v", m)
	}
	f, err := a.UIFixes(ctx, "th")
	noErr(t, err)
	if f.Texts[fixed] != "ปุ่ม" || f.Texts[fresh] != "th:Pay" {
		t.Fatalf("saved %v %v", f.Texts[fixed], f.Texts[fresh])
	}
	if _, ok := f.Texts[blank]; ok {
		t.Fatal("a text with no English was filled")
	}
}

// b11StrictTranslator answers like the services do: a text with nothing in
// it has no translation, and the whole request fails.
type b11StrictTranslator struct{}

func (b11StrictTranslator) Name() string { return "strict" }

func (b11StrictTranslator) Translate(_ context.Context, _, to string, texts []string) ([]string, error) {
	out := make([]string, len(texts))
	for i, s := range texts {
		if strings.TrimSpace(s) == "" {
			return nil, fmt.Errorf("translation %d is missing", i+1)
		}
		out[i] = to + ":" + s
	}
	return out, nil
}

// B28b-6, B28b-9: a city whose only store shows no brand in the mall is not
// offered; the platform's list says why each store is not in the mall.
func TestReviewB11MallRegionsAndStates(t *testing.T) {
	a, ctx := need(t), context.Background()
	s := newStore(t, true)
	city := uniq("City")
	_, err := a.DB.Exec(ctx, `UPDATE branches SET city=$2, country_code='PH', country='Philippines', lat=14.6, lng=121.0,
		opened_at=now(), mall_listed=true, mall_hidden=false, delivery_enabled=true WHERE id=$1`, s.branchID, city)
	noErr(t, err)
	offered := func() bool {
		t.Helper()
		rs, err := a.MallRegions(ctx)
		noErr(t, err)
		for _, c := range rs {
			for _, x := range c.Cities {
				if x.City == city {
					return true
				}
			}
		}
		return false
	}
	state := func() string {
		t.Helper()
		m, err := a.AdminMall(ctx)
		noErr(t, err)
		for _, x := range m.Stores {
			if x.ID == s.branchID {
				return x.State
			}
		}
		t.Fatal("not in the platform's list")
		return ""
	}
	if !offered() || state() == "no_card" {
		t.Fatalf("listed: offered %v, %s", offered(), state())
	}
	_, err = a.DB.Exec(ctx, `UPDATE brands SET mall_visible=false WHERE branch_id=$1`, s.branchID)
	noErr(t, err)
	if offered() || state() != "no_card" {
		t.Fatalf("no brand in the mall: offered %v, %s", offered(), state())
	}
	_, err = a.DB.Exec(ctx, `UPDATE brands SET mall_visible=true WHERE branch_id=$1`, s.branchID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET delivery_enabled=false, pickup_enabled=false WHERE id=$1`, s.branchID)
	noErr(t, err)
	if offered() || state() != "no_service" {
		t.Fatalf("neither delivery nor pickup: offered %v, %s", offered(), state())
	}
}

// B28b-8: the stores the customer knows are those of the list asked for: a
// kind of store asked for leaves the others out, and they take no place.
func TestReviewB11FrequentOnTheList(t *testing.T) {
	a, ctx := need(t), context.Background()
	p := newPlace(t)
	cust, _ := customer(t)
	var noodles []*store
	for range 8 {
		s := cityStore(t, p, "chinese")
		noodles = append(noodles, s)
		noErr(t, a.SetFavorite(ctx, cust, s.slug, true))
	}
	tea := cityStore(t, p, "drinks")
	noErr(t, a.SetFavorite(ctx, cust, tea.slug, true))
	// the tea shop kept first: the eight noodle shops after it
	_, err := a.DB.Exec(ctx, `UPDATE customer_favorites SET created_at = now() - interval '1 day' WHERE customer_id=$1 AND branch_id=$2`,
		cust, tea.branchID)
	noErr(t, err)
	list, err := a.MallStores(ctx, app.MallQuery{CountryCode: p.cc, City: p.city, CustomerID: cust, Category: "drinks"})
	noErr(t, err)
	if len(list.Frequent) != 1 || list.Frequent[0] != tea.slug {
		t.Fatalf("tea only: %v", list.Frequent)
	}
}

// B28b-10: help is called on a home visit that is on, not one that ended
// long ago.
func TestReviewB11HelpWhileOn(t *testing.T) {
	s := newHomeShop(t)
	ctx, a := context.Background(), testApp
	o, err := s.bookAt(t, s.at(1, 10, 0), "home", s.at2(s.staff["Ann"]))
	noErr(t, err)
	// the checks at the end of the package read every order: put it back
	var status string
	var starts, ends time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT service_status, starts_at, ends_at FROM orders WHERE id=$1`, o.ID).Scan(&status, &starts, &ends))
	t.Cleanup(func() {
		ctx := context.Background()
		_, _ = a.DB.Exec(ctx, `UPDATE orders SET service_status=$2, starts_at=$3, ends_at=$4 WHERE id=$1`, o.ID, status, starts, ends)
		_, _ = a.DB.Exec(ctx, `UPDATE order_items SET finished_at=NULL WHERE order_id=$1`, o.ID)
	})
	_, err = a.DB.Exec(ctx, `UPDATE orders SET service_status='done', starts_at=now() - interval '30 days',
		ends_at=now() - interval '30 days' + interval '2 hours' WHERE id=$1`, o.ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE order_items SET finished_at=now() - interval '30 days' + interval '2 hours' WHERE order_id=$1
		AND line_kind='service'`, o.ID)
	noErr(t, err)
	wantCode(t, a.CustomerHelp(ctx, s.tokens[o.ID], app.HelpInput{Note: "上个月的"}), "INVALID_STATE")
	var calls int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM service_help WHERE order_id=$1`, o.ID).Scan(&calls))
	if calls != 0 {
		t.Fatalf("%d calls for a visit a month ago", calls)
	}
	// done an hour ago: still
	_, err = a.DB.Exec(ctx, `UPDATE order_items SET finished_at=now() - interval '1 hour' WHERE order_id=$1 AND line_kind='service'`, o.ID)
	noErr(t, err)
	noErr(t, a.CustomerHelp(ctx, s.tokens[o.ID], app.HelpInput{Note: "刚走就漏水"}))
}

// B28b-14: home visits are switched by a country's two letters, not any
// two characters.
func TestReviewB11HomeCountryCode(t *testing.T) {
	a, ctx := need(t), context.Background()
	for _, cc := range []string{"P1", "é", "1!"} {
		wantCode(t, a.SaveHomeCountry(ctx, app.HomeCountry{CountryCode: cc, Enabled: false}, adminActor(t)), "VALIDATION")
	}
}
