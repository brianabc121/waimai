package httpapi_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"
)

// 活动召集 over HTTP (docs/MEETUP_DESIGN.md §14.3): starting one, its page
// for anyone, signing up, the channel, the host's list, the platform's tab.
// The rules themselves are tested in internal/app/meetups_test.go.
func TestMeetupsOverHTTP(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	// a store somewhere of a country no other test has, in the mall
	cc := fmt.Sprintf("Y%c", 'A'+rand.IntN(26))
	lat, lng := -60+rand.Float64()*30, -170+rand.Float64()*40
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET country_code=$2, province='P', city=$3, lat=$4, lng=$5, opened_at=now(),
		mall_listed=true, mall_hidden=false WHERE id=$1`, f.branchID, cc, uniq("City"), lat, lng); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO plaza_countries (country_code, merge_km) VALUES ($1, 0) ON CONFLICT (country_code) DO NOTHING`, cc); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM plaza_countries WHERE country_code=$1`, cc)
	})

	anon, host, bob, admin := newClient(t), verifiedCustomer(t), verifiedCustomer(t), adminClient(t)
	id := func(c *client) int64 { return int64(c.want(200, "", "GET", "/customer/me", nil)["id"].(float64)) }
	for _, c := range []*client{host, bob} {
		c.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
		if _, err := a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '30 days' WHERE id=$1`, id(c)); err != nil {
			t.Fatal(err)
		}
	}
	q := host.want(200, "", "GET", "/customer/meetups/quota?country="+cc, nil)
	if q["need_notes"] != true || q["max"].(float64) != 3 || q["newbie"] == true {
		t.Fatalf("the quota: %v", q)
	}
	in := map[string]any{"title": "周六一起爬山", "category": "outdoor", "starts_at": time.Now().Add(30 * time.Hour).Format(time.RFC3339),
		"place_kind": "public", "place_name": "山脚停车场", "at": []float64{lat + 0.01, lng}, "max_people": 6, "fee_kind": "free"}
	host.want(409, "MEETUP_NOTES", "POST", "/customer/meetups", in)
	in["notes_ok"] = true
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", "/customer/meetups", in)
	key := uniq("k")
	m := host.want(200, "", "POST", "/customer/meetups", in, "Idempotency-Key", key)
	if again := host.want(200, "", "POST", "/customer/meetups", in, "Idempotency-Key", key); again["id"] != m["id"] || m["status"] != "open" {
		t.Fatalf("started once: %v %v", m, again)
	}
	code, mid := m["code"].(string), int64(m["id"].(float64))
	u := fmt.Sprintf("/customer/meetups/%d", mid)

	// its page for anyone; signing up for a customer signed in
	page := anon.want(200, "", "GET", "/meetups/"+code, nil)
	if page["title"] != "周六一起爬山" || page["phase"] != "signing" || page["going"].(float64) != 1 {
		t.Fatalf("its page: %v", page)
	}
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", u+"/join", map[string]any{})
	if j := bob.want(200, "", "POST", u+"/join", map[string]any{}); j["status"] != "going" {
		t.Fatalf("bob signs up: %v", j)
	}
	var plaza int64
	if err := a.DB.QueryRow(ctx, `SELECT plaza_id FROM meetups WHERE id=$1`, mid).Scan(&plaza); err != nil {
		t.Fatal(err)
	}
	list := anon.want(200, "", "GET", fmt.Sprintf("/meetups?plaza=%d", plaza), nil)["meetups"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["code"] != code || list[0].(map[string]any)["going"].(float64) != 2 {
		t.Fatalf("the channel: %v", list)
	}
	people := host.want(200, "", "GET", u+"/people", nil)["people"].([]any)
	if len(people) != 1 || people[0].(map[string]any)["status"] != "going" || people[0].(map[string]any)["handle"] == "" {
		t.Fatalf("the host's list: %v", people)
	}
	if fmt.Sprint(people[0]) == "" || people[0].(map[string]any)["customer_id"] != nil {
		t.Fatalf("no customer's id: %v", people[0])
	}
	bob.want(403, "MEETUP_NOT_HOST", "GET", u+"/people", nil)
	mine := bob.want(200, "", "GET", "/customer/my-meetups?tab=going", nil)["meetups"].([]any)
	if len(mine) != 1 {
		t.Fatalf("bob's meetups: %v", mine)
	}

	// the platform's tab and numbers
	tab := admin.want(200, "", "GET", "/admin/community/meetups?tab=all&q="+code, nil)["meetups"].([]any)
	if len(tab) != 1 {
		t.Fatalf("the platform's tab: %v", tab)
	}
	rules := admin.want(200, "", "GET", "/admin/community/meetup-rules", nil)
	saved := admin.want(200, "", "PUT", "/admin/community/meetup-rules", map[string]any{"max_open": 4})
	if saved["max_open"].(float64) != 4 || saved["per_day"] != rules["per_day"] {
		t.Fatalf("a number saved, the others kept: %v", saved)
	}
	admin.want(200, "", "PUT", "/admin/community/meetup-rules", map[string]any{"max_open": rules["max_open"]})
	admin.want(200, "", "PUT", "/admin/community/meetup-countries", map[string]any{"country_code": cc, "mode": "stores"})
	host.want(403, "MEETUP_OFF", "POST", "/customer/meetups", in)
	// the plaza's menu asks the country's switch with no city
	if l := anon.want(200, "", "GET", "/meetups?country="+cc, nil); l["mode"] != "stores" {
		t.Fatalf("stores only: %v", l["mode"])
	}
	admin.want(200, "", "PUT", "/admin/community/meetup-countries", map[string]any{"country_code": cc, "mode": "open"})

	// called off with a reason: bob is told, his list is empty
	host.want(422, "VALIDATION", "POST", u+"/cancel", map[string]any{"note": ""})
	host.want(200, "", "POST", u+"/cancel", map[string]any{"note": "下雨了"})
	if mine := bob.want(200, "", "GET", "/customer/my-meetups?tab=going", nil)["meetups"].([]any); len(mine) != 0 {
		t.Fatalf("called off: %v", mine)
	}
	if p := bob.want(200, "", "GET", "/meetups/"+code, nil); p["phase"] != "cancelled" || p["end_note"] != "下雨了" {
		t.Fatalf("its page: %v", p)
	}
}

// The day and after over HTTP (docs/MEETUP_DESIGN.md §20.3): the host's
// code of the minute, scanning it, the host taking one's four digits,
// marking who did not come, them saying why, the platform answering.
func TestMeetupDayOverHTTP(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	cc := fmt.Sprintf("Y%c", 'A'+rand.IntN(26))
	lat, lng := -60+rand.Float64()*30, -170+rand.Float64()*40
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET country_code=$2, province='P', city=$3, lat=$4, lng=$5, opened_at=now(),
		mall_listed=true, mall_hidden=false WHERE id=$1`, f.branchID, cc, uniq("City"), lat, lng); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO plaza_countries (country_code, merge_km) VALUES ($1, 0) ON CONFLICT (country_code) DO NOTHING`, cc); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM plaza_countries WHERE country_code=$1`, cc)
	})
	host, bob, carl, dave, admin := verifiedCustomer(t), verifiedCustomer(t), verifiedCustomer(t), verifiedCustomer(t), adminClient(t)
	id := func(c *client) int64 { return int64(c.want(200, "", "GET", "/customer/me", nil)["id"].(float64)) }
	for _, c := range []*client{host, bob, carl, dave} {
		c.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
		if _, err := a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '30 days' WHERE id=$1`, id(c)); err != nil {
			t.Fatal(err)
		}
	}
	m := host.want(200, "", "POST", "/customer/meetups", map[string]any{"title": "周日公园羽毛球", "category": "sport",
		"starts_at": time.Now().Add(30 * time.Hour).Format(time.RFC3339), "place_kind": "public", "place_name": "公园球场",
		"at": []float64{lat + 0.01, lng}, "max_people": 8, "fee_kind": "free", "notes_ok": true, "checkin": true}, "Idempotency-Key", uniq("k"))
	code, mid := m["code"].(string), int64(m["id"].(float64))
	u := fmt.Sprintf("/customer/meetups/%d", mid)
	for _, c := range []*client{bob, carl, dave} {
		c.want(200, "", "POST", u+"/join", map[string]any{})
	}
	at := func(starts time.Duration) {
		t.Helper()
		if _, err := a.DB.Exec(ctx, `UPDATE meetups SET starts_at = now() + $2::interval, ends_at = now() + $2::interval + interval '2 hours',
			closes_at = now() + $2::interval - interval '1 hour', told = array_append(told, 'closed'),
			status = CASE WHEN status = 'open' THEN 'on' ELSE status END WHERE id=$1`, mid, starts.String()); err != nil {
			t.Fatal(err)
		}
	}

	// a day ahead the code is not out yet; an hour ahead it is
	host.want(409, "MEETUP_CHECKIN_SHUT", "GET", u+"/checkin-code", nil)
	at(30 * time.Minute)
	bob.want(403, "MEETUP_NOT_HOST", "GET", u+"/checkin-code", nil)
	ci := host.want(200, "", "GET", u+"/checkin-code", nil)
	token := ci["token"].(string)
	if ci["path"] != "/events/"+code+"?ci="+token || ci["going"].(float64) != 3 || ci["arrived"].(float64) != 0 {
		t.Fatalf("the host's code: %v", ci)
	}
	bob.want(422, "MEETUP_CHECKIN_CODE", "POST", u+"/checkin", map[string]any{"token": "0000000000000000"})
	bob.want(200, "", "POST", u+"/checkin", map[string]any{"token": token})
	if p := bob.want(200, "", "GET", "/meetups/"+code, nil); p["arrived_at"] == nil || p["checkin_open"] != true {
		t.Fatalf("bob is in: %v", p)
	}
	// carl shows his four digits
	pass, _ := carl.want(200, "", "GET", "/meetups/"+code, nil)["pass"].(string)
	if len(pass) != 4 {
		t.Fatalf("carl's digits: %q", pass)
	}
	host.want(404, "MEETUP_PASS", "POST", u+"/pass", map[string]any{"pass": "12345"})
	if who := host.want(200, "", "POST", u+"/pass", map[string]any{"pass": pass}); who["handle"] == "" {
		t.Fatalf("whose digits: %v", who)
	}

	// it ended: dave did not come
	at(-3 * time.Hour)
	if _, err := a.RunMeetupClock(ctx); err != nil {
		t.Fatal(err)
	}
	var daveHandle string
	if err := a.DB.QueryRow(ctx, `SELECT handle FROM community_profiles WHERE customer_id=$1`, id(dave)).Scan(&daveHandle); err != nil {
		t.Fatal(err)
	}
	host.want(200, "", "POST", u+"/people/"+daveHandle+"/noshow", map[string]any{})
	if p := dave.want(200, "", "GET", "/meetups/"+code, nil); p["noshow"] == nil {
		t.Fatalf("dave sees it: %v", p)
	}
	dave.want(200, "", "POST", u+"/noshow-note", map[string]any{"note": "那天发烧了，早上发过消息"})
	said := admin.want(200, "", "GET", "/admin/community/meetup-noshows?tab=said", nil)["noshows"].([]any)
	var mine map[string]any
	for _, x := range said {
		if x.(map[string]any)["code"] == code {
			mine = x.(map[string]any)
		}
	}
	if mine == nil || mine["note"] != "那天发烧了，早上发过消息" || mine["count"].(float64) != 1 {
		t.Fatalf("the platform's list: %v", said)
	}
	admin.want(200, "", "POST", fmt.Sprintf("/admin/community/meetup-noshows/%d/%d", mid, id(dave)), map[string]any{"lift": true, "note": "病了"})
	if p := dave.want(200, "", "GET", "/meetups/"+code, nil); p["noshow"].(map[string]any)["state"] != "lifted" {
		t.Fatalf("lifted: %v", p["noshow"])
	}
	dave.want(409, "MEETUP_NOSHOW_SAID", "POST", u+"/noshow-note", map[string]any{"note": "再说一次"})
}

// Again and its group over HTTP (HZ38–HZ42): every week with a group, those
// going in it but who said no, its link refused; a week skipped; after it
// its host keeps the group and a member stays; held again, one says no more.
func TestMeetupAgainOverHTTP(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	cc := fmt.Sprintf("Y%c", 'A'+rand.IntN(26))
	lat, lng := -60+rand.Float64()*30, -170+rand.Float64()*40
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET country_code=$2, province='P', city=$3, lat=$4, lng=$5, opened_at=now(),
		mall_listed=true, mall_hidden=false WHERE id=$1`, f.branchID, cc, uniq("City"), lat, lng); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO plaza_countries (country_code, merge_km) VALUES ($1, 0) ON CONFLICT (country_code) DO NOTHING`, cc); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM plaza_countries WHERE country_code=$1`, cc)
	})
	host, bob, carl := verifiedCustomer(t), verifiedCustomer(t), verifiedCustomer(t)
	id := func(c *client) int64 { return int64(c.want(200, "", "GET", "/customer/me", nil)["id"].(float64)) }
	for _, c := range []*client{host, bob, carl} {
		c.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
		if _, err := a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '30 days' WHERE id=$1`, id(c)); err != nil {
			t.Fatal(err)
		}
	}
	start := func(more map[string]any) map[string]any {
		in := map[string]any{"title": "周日公园羽毛球", "category": "sport",
			"starts_at": time.Now().Add(30 * time.Hour).Format(time.RFC3339), "place_kind": "public", "place_name": "公园球场",
			"at": []float64{lat + 0.01, lng}, "max_people": 8, "fee_kind": "free", "notes_ok": true}
		for k, v := range more {
			in[k] = v
		}
		return host.want(200, "", "POST", "/customer/meetups", in, "Idempotency-Key", uniq("k"))
	}
	host.want(422, "VALIDATION", "POST", "/customer/meetups", map[string]any{"title": "周日公园羽毛球", "category": "sport", "weeks": 13,
		"starts_at": time.Now().Add(30 * time.Hour).Format(time.RFC3339), "place_kind": "public", "place_name": "公园球场",
		"at": []float64{lat + 0.01, lng}, "max_people": 8, "fee_kind": "free", "notes_ok": true}, "Idempotency-Key", uniq("k"))
	m := start(map[string]any{"group": true, "weeks": 3})
	code, mid := m["code"].(string), int64(m["id"].(float64))
	u := fmt.Sprintf("/customer/meetups/%d", mid)
	bob.want(200, "", "POST", u+"/join", map[string]any{})
	carl.want(200, "", "POST", u+"/join", map[string]any{"no_group": true})

	p := host.want(200, "", "GET", "/meetups/"+code, nil)
	ser, _ := p["series"].(map[string]any)
	if p["group_on"] != true || p["group_id"] == nil || p["series_no"].(float64) != 1 || p["weeks"].(float64) != 3 || ser == nil || ser["next_no"].(float64) != 2 {
		t.Fatalf("the host's page: group %v %v, series %v %v %v", p["group_on"], p["group_id"], p["series_no"], p["weeks"], ser)
	}
	gid := int64(bob.want(200, "", "GET", "/meetups/"+code, nil)["group_id"].(float64))
	if q := carl.want(200, "", "GET", "/meetups/"+code, nil); q["group_id"] != nil || q["series"] != nil || q["series_no"].(float64) != 1 {
		t.Fatalf("carl said no to the group, and sees no series: %v %v", q["group_id"], q["series"])
	}
	g := fmt.Sprintf("/customer/groups/%d", gid)
	if own := bob.want(200, "", "GET", g, nil)["own"].(map[string]any); own["meetup"].(map[string]any)["code"] != code || own["can_invite"] == true {
		t.Fatalf("bob's group: %v", own)
	}
	host.want(409, "MEETUP_GROUP_LINK", "GET", fmt.Sprintf("/customer/own-groups/%d/link", gid), nil)

	// the next week skipped; not by bob; nor done anyhow
	bob.want(403, "MEETUP_NOT_HOST", "POST", u+"/series", map[string]any{"do": "skip"})
	host.want(422, "VALIDATION", "POST", u+"/series", map[string]any{"do": "later"})
	host.want(200, "", "POST", u+"/series", map[string]any{"do": "skip"}, "Idempotency-Key", uniq("k"))
	if s := host.want(200, "", "GET", "/meetups/"+code, nil)["series"].(map[string]any); s["skipped"] != true {
		t.Fatalf("skipped: %v", s)
	}

	// over: its host keeps the group, bob stays
	if _, err := a.DB.Exec(ctx, `UPDATE meetups SET starts_at = now() - interval '3 hours', ends_at = now() - interval '1 hour',
		closes_at = now() - interval '4 hours', told = array_append(told, 'closed'), status = 'on' WHERE id=$1`, mid); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RunMeetupClock(ctx); err != nil {
		t.Fatal(err)
	}
	bob.want(403, "MEETUP_NOT_HOST", "POST", u+"/group/keep", map[string]any{})
	if own := host.want(200, "", "GET", g, nil)["own"].(map[string]any); own["meetup"].(map[string]any)["may_keep"] != true {
		t.Fatalf("the host may keep it: %v", own["meetup"])
	}
	host.want(200, "", "POST", u+"/group/keep", map[string]any{}, "Idempotency-Key", uniq("k"))
	host.want(409, "MEETUP_GROUP_KEEP", "POST", u+"/group/keep", map[string]any{}, "Idempotency-Key", uniq("k"))
	if mt := bob.want(200, "", "GET", g, nil)["own"].(map[string]any)["meetup"].(map[string]any); mt["state"] != "keep" || mt["stay"] == true || mt["until"] == nil {
		t.Fatalf("bob is asked: %v", mt)
	}
	bob.want(200, "", "POST", fmt.Sprintf("/customer/own-groups/%d/meetup-stay", gid), map[string]any{"stay": true}, "Idempotency-Key", uniq("k"))
	if mt := bob.want(200, "", "GET", g, nil)["own"].(map[string]any)["meetup"].(map[string]any); mt["stay"] != true {
		t.Fatalf("bob stays: %v", mt)
	}

	// held again: bob, who went, may say no more of this host's
	m2 := start(map[string]any{"again_of": mid})
	u2 := fmt.Sprintf("/customer/meetups/%d", int64(m2["id"].(float64)))
	if q := bob.want(200, "", "GET", "/meetups/"+m2["code"].(string), nil); q["again_off"] != false {
		t.Fatalf("bob may say no more: %v", q["again_off"])
	}
	bob.want(200, "", "PUT", u2+"/again-off", map[string]any{"off": true})
	if q := bob.want(200, "", "GET", "/meetups/"+m2["code"].(string), nil); q["again_off"] != true {
		t.Fatalf("no more: %v", q["again_off"])
	}
}

// 活动群先进群聊 over HTTP (docs/MEETUP_GROUP_DESIGN.md HZ76–HZ91): the
// host's switch of asking and hours, coming in before signing up, the
// host's list of those not signed up and of those asking, private chats
// shut until one signs up; check-in turned on after.
func TestMeetupPreGroupOverHTTP(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	cc := fmt.Sprintf("Y%c", 'A'+rand.IntN(26))
	lat, lng := -60+rand.Float64()*30, -170+rand.Float64()*40
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET country_code=$2, province='P', city=$3, lat=$4, lng=$5, opened_at=now(),
		mall_listed=true, mall_hidden=false WHERE id=$1`, f.branchID, cc, uniq("City"), lat, lng); err != nil {
		t.Fatal(err)
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO plaza_countries (country_code, merge_km) VALUES ($1, 0) ON CONFLICT (country_code) DO NOTHING`, cc); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `DELETE FROM plaza_countries WHERE country_code=$1`, cc)
	})
	host, ann, bob, carl := verifiedCustomer(t), verifiedCustomer(t), verifiedCustomer(t), verifiedCustomer(t)
	id := func(c *client) int64 { return int64(c.want(200, "", "GET", "/customer/me", nil)["id"].(float64)) }
	for _, c := range []*client{host, ann, bob, carl} {
		c.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
		if _, err := a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '30 days' WHERE id=$1`, id(c)); err != nil {
			t.Fatal(err)
		}
	}
	var hostHandle string
	if err := a.DB.QueryRow(ctx, `SELECT handle FROM community_profiles WHERE customer_id=$1`, id(host)).Scan(&hostHandle); err != nil {
		t.Fatal(err)
	}
	m := host.want(200, "", "POST", "/customer/meetups", map[string]any{"title": "周日公园羽毛球", "category": "sport",
		"starts_at": time.Now().Add(30 * time.Hour).Format(time.RFC3339), "place_kind": "public", "place_name": "公园球场",
		"at": []float64{lat + 0.01, lng}, "max_people": 8, "fee_kind": "free", "notes_ok": true,
		"group": true, "group_ask": true, "group_hours": 48}, "Idempotency-Key", uniq("k"))
	code, mid := m["code"].(string), int64(m["id"].(float64))
	u := fmt.Sprintf("/customer/meetups/%d", mid)
	if p := host.want(200, "", "GET", "/meetups/"+code, nil); p["group_ask"] != true || p["group_hours"].(float64) != 48 || p["checkin"] != false {
		t.Fatalf("asking, 48 hours, no check-in: %v %v %v", p["group_ask"], p["group_hours"], p["checkin"])
	}
	// straight in, for 6 hours; 5 is none of the choices
	host.want(422, "VALIDATION", "POST", u+"/group", map[string]any{"on": true, "ask": false, "hours": 5})
	ann.want(403, "MEETUP_NOT_HOST", "POST", u+"/group", map[string]any{"on": true, "ask": false, "hours": 6})
	host.want(200, "", "POST", u+"/group", map[string]any{"on": true, "ask": false, "hours": 6})

	j := ann.want(200, "", "POST", u+"/group/join", map[string]any{})
	if j["group_id"] == nil || j["until"] == nil || j["asked"] == true {
		t.Fatalf("ann is in it: %v", j)
	}
	gid := int64(j["group_id"].(float64))
	if p := ann.want(200, "", "GET", "/meetups/"+code, nil); p["my_group"] != "pre" || p["group_until"] == nil || p["group_pre"].(float64) != 1 {
		t.Fatalf("her page: %v %v %v", p["my_group"], p["group_until"], p["group_pre"])
	}
	if mt := ann.want(200, "", "GET", fmt.Sprintf("/customer/groups/%d", gid), nil)["own"].(map[string]any)["meetup"].(map[string]any); mt["pre_until"] == nil || mt["pre"].(float64) != 1 || mt["signed"].(float64) != 1 {
		t.Fatalf("the group says her time: %v", mt)
	}
	ann.want(403, "MEETUP_NOT_HOST", "GET", u+"/group/people", nil)
	if pp := host.want(200, "", "GET", u+"/group/people", nil); len(pp["pre"].([]any)) != 1 || pp["signed"].(float64) != 1 {
		t.Fatalf("the host's list: %v", pp)
	}
	ann.want(403, "DM_MEETUP_PRE", "POST", "/customer/dms", map[string]any{"handle": hostHandle})

	// asking again: bob asks, takes it back, asks; carl is told no
	host.want(200, "", "POST", u+"/group", map[string]any{"on": true, "ask": true, "hours": 6})
	if j := bob.want(200, "", "POST", u+"/group/join", map[string]any{"note": "想先问问"}); j["asked"] != true || j["group_id"] != nil {
		t.Fatalf("bob asks: %v", j)
	}
	bob.want(200, "", "POST", u+"/group/ask/withdraw", map[string]any{})
	if p := bob.want(200, "", "GET", "/meetups/"+code, nil); p["my_group"] != nil {
		t.Fatalf("taken back: %v", p["my_group"])
	}
	bob.want(200, "", "POST", u+"/group/join", map[string]any{"note": "想先问问"})
	carl.want(200, "", "POST", u+"/group/join", map[string]any{})
	if p := host.want(200, "", "GET", "/meetups/"+code, nil); p["group_asks"].(float64) != 2 {
		t.Fatalf("two ask: %v", p["group_asks"])
	}
	bob.want(403, "NOT_MEMBER", "GET", u+"/group/asks", nil)
	asks := host.want(200, "", "GET", u+"/group/asks", nil)["asks"].([]any)
	if len(asks) != 2 {
		t.Fatalf("its host's list: %v", asks)
	}
	for _, x := range asks {
		r := x.(map[string]any)
		what := "decline"
		if r["note"] == "想先问问" {
			what = "approve"
		}
		host.want(422, "VALIDATION", "POST", fmt.Sprintf("%s/group/asks/%d/maybe", u, int64(r["id"].(float64))), map[string]any{})
		host.want(200, "", "POST", fmt.Sprintf("%s/group/asks/%d/%s", u, int64(r["id"].(float64)), what), map[string]any{})
	}
	if p := bob.want(200, "", "GET", "/meetups/"+code, nil); p["my_group"] != "pre" {
		t.Fatalf("bob let in: %v", p["my_group"])
	}
	if p := carl.want(200, "", "GET", "/meetups/"+code, nil); p["my_group"] != nil || p["group_id"] != nil {
		t.Fatalf("carl not let in: %v", p["my_group"])
	}

	// signed up: in it for good, private chats open
	ann.want(200, "", "POST", u+"/join", map[string]any{})
	if p := ann.want(200, "", "GET", "/meetups/"+code, nil); p["my_group"] != "in" || p["group_until"] != nil {
		t.Fatalf("signed up: %v", p["my_group"])
	}
	ann.want(200, "", "POST", "/customer/dms", map[string]any{"handle": hostHandle})

	// check-in turned on by its host
	ann.want(403, "MEETUP_NOT_HOST", "PUT", u+"/checkin-on", map[string]any{"on": true})
	host.want(200, "", "PUT", u+"/checkin-on", map[string]any{"on": true})
	if p := ann.want(200, "", "GET", "/meetups/"+code, nil); p["checkin"] != true || p["pass"] == nil {
		t.Fatalf("check-in on, her code: %v %v", p["checkin"], p["pass"])
	}
}
