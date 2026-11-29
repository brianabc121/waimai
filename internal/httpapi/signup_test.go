package httpapi_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Opening a store over HTTP (docs/MERCHANT_SIGNUP_DESIGN.md §5, §6, §10.1).

func freshMobile() string {
	n++
	return fmt.Sprintf("+639%09d", (time.Now().UnixNano()/1000+int64(n)*7919)%1_000_000_000)
}

func signupBody(phone, code string) map[string]any {
	return map[string]any{"phone": phone, "code": code, "password": "password1", "display_name": "Ann",
		"store_name": "Sunny Bakery", "business_type": "bakery", "modes": []string{"pickup"}, "agree": true,
		"from": "login", "device": "d1", "lang": "en", "elapsed_ms": 40000,
		"place": map[string]any{"country_code": "PH", "city": "Makati", "address": "1 Ayala Ave", "lat": 14.55, "lng": 121.02}}
}

func TestSignupOverHTTP(t *testing.T) {
	c := newClient(t)
	phone := freshMobile()
	code := c.want(200, "", "POST", "/signup/otp", map[string]any{"phone": phone})["dev_code"].(string)
	// a robot: the hidden field, or too quick
	body := signupBody(phone, code)
	body["website"] = "x"
	c.want(422, "VALIDATION", "POST", "/signup", body)
	body = signupBody(phone, code)
	body["elapsed_ms"] = 500
	c.want(422, "VALIDATION", "POST", "/signup", body)

	out := c.want(200, "", "POST", "/signup", signupBody(phone, code))
	bid := int64(out["branch_id"].(float64))
	slug := out["slug"].(string)
	// signed in to the back office straight away
	me := c.want(200, "", "GET", "/auth/me", nil)
	if me["entry"] != "office" || me["phone"] != phone {
		t.Fatalf("me %v", me)
	}
	prepURL := fmt.Sprintf("/merchant/branches/%d/prep", bid)
	prep := c.want(200, "", "GET", prepURL, nil)
	if prep["preparing"] != true || prep["try_token"] == "" || prep["sells"] != true {
		t.Fatalf("prep %v", prep)
	}
	try := prep["try_token"].(string)

	// customers see "opening soon"; the owner's link says it is a try
	guest := newClient(t)
	sf := guest.want(200, "", "GET", "/stores/"+slug, nil)
	if br := sf["branch"].(map[string]any); br["preparing"] != true || sf["try_mode"] != false {
		t.Fatalf("storefront %v %v", br["preparing"], sf["try_mode"])
	}
	if sf := guest.want(200, "", "GET", "/stores/"+slug+"?try="+try, nil); sf["try_mode"] != true {
		t.Fatal("the link to try is not recognised")
	}

	// a manager sees the store getting ready but neither the link nor the button
	mgrName := uniq("mgr")
	c.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/staff", bid),
		map[string]any{"username": mgrName, "password": "password1", "display_name": "M", "role": "manager"})
	mgr := newClient(t)
	mgr.want(200, "", "POST", "/auth/login", map[string]any{"username": mgrName, "password": "password1"})
	if p := mgr.want(200, "", "GET", prepURL, nil); p["try_token"] != nil {
		t.Fatalf("manager sees the link: %v", p)
	}
	mgr.want(403, "OWNER_ONLY", "POST", fmt.Sprintf("/merchant/branches/%d/open", bid), map[string]any{"mall": true})
	mgr.want(403, "OWNER_ONLY", "POST", fmt.Sprintf("/merchant/branches/%d/prep/try-link", bid), nil)

	newLink := c.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/prep/try-link", bid), nil)
	if newLink["try_token"] == try {
		t.Fatal("same link")
	}
	// the opening guide (§7): only the owner's; it opens once the required steps are done
	guideURL := fmt.Sprintf("/merchant/branches/%d/onboarding", bid)
	mgr.want(403, "OWNER_ONLY", "GET", guideURL, nil)
	mgr.want(403, "OWNER_ONLY", "POST", guideURL+"/skip", map[string]any{"step": "goods", "skip": true})
	g := c.want(200, "", "GET", guideURL, nil)
	// a pickup store: the place is where it is, chosen when signing up
	if g["done"] != 2.0 || g["total"] != 8.0 || g["next"] != "profile" || g["pinned"] != true || fmt.Sprint(g["missing"]) != "[profile goods images payments]" {
		t.Fatalf("guide %v", g)
	}
	c.want(409, "STEPS_LEFT", "POST", fmt.Sprintf("/merchant/branches/%d/open", bid), map[string]any{"mall": true})
	// saving the store's details and the payment methods confirms those steps
	c.want(200, "", "PUT", fmt.Sprintf("/merchant/branches/%d/settings", bid), map[string]any{"name": "Sunny Bakery",
		"phone": "+63 2 8123 4567", "open_time": "10:00", "close_time": "22:00", "accept_timeout_minutes": 10, "pickup_enabled": true})
	c.want(200, "", "PUT", fmt.Sprintf("/merchant/branches/%d/pay-settings", bid), map[string]any{"cash": true, "card": true, "off": []int64{}})
	g = c.want(200, "", "POST", guideURL+"/skip", map[string]any{"step": "goods", "skip": true})
	if g["next"] != "images" || fmt.Sprint(g["missing"]) != "[goods images]" {
		t.Fatalf("after saving %v", g)
	}
	c.want(422, "VALIDATION", "POST", guideURL+"/ack", map[string]any{"step": "open"})
	if g = c.want(200, "", "POST", guideURL+"/ack", map[string]any{"step": "kitchen"}); g["more"] == nil {
		t.Fatalf("ack %v", g)
	}
	ctx := context.Background()
	cat, err := a.SaveCategory(ctx, bid, 0, app.CategoryInput{Name: "Bread"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < app.GuideGoodsNeeded; i++ {
		if _, err := a.SaveItem(ctx, bid, 0, app.ItemInput{CategoryID: cat, Name: fmt.Sprintf("bun %d", i), Price: 4500, Published: true, PickupAvailable: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.SaveTemplateDraft(ctx, bid, "delivery", app.Template{Layout: "list", ThemeColor: "#d9480f", LogoURL: "/demo/logo.jpg", CoverURL: "/demo/cover.jpg"}); err != nil {
		t.Fatal(err)
	}
	if err := a.PublishTemplate(ctx, bid, "delivery", app.Actor{Type: "staff"}); err != nil {
		t.Fatal(err)
	}
	if g = c.want(200, "", "GET", guideURL, nil); fmt.Sprint(g["missing"]) != "[]" || g["next"] != "try" {
		t.Fatalf("ready %v", g)
	}
	// the tips: once per account
	c.want(200, "", "POST", "/auth/guide-seen", map[string]any{"page": "settings"})
	c.want(422, "VALIDATION", "POST", "/auth/guide-seen", map[string]any{"page": "../x"})
	if g = c.want(200, "", "GET", guideURL, nil); fmt.Sprint(g["seen"]) != "[settings]" {
		t.Fatalf("seen %v", g["seen"])
	}
	opened := c.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/open", bid), map[string]any{"mall": true})
	if opened["preparing"] != false {
		t.Fatalf("opened %v", opened)
	}
	if br := guest.want(200, "", "GET", "/stores/"+slug, nil)["branch"].(map[string]any); br["preparing"] != false {
		t.Fatal("still getting ready")
	}

	// the same number again: sign in instead
	c2 := newClient(t)
	c2.want(409, "PHONE_REGISTERED", "POST", "/signup/otp", map[string]any{"phone": phone})
	// signing in with the number
	c2.want(200, "", "POST", "/auth/login", map[string]any{"username": phone, "password": "password1"})
}

func TestSignupFromMyPage(t *testing.T) {
	c := newClient(t)
	if out := c.want(200, "", "GET", "/signup/me", nil); out["verified"] != false {
		t.Fatalf("anonymous %v", out)
	}
	phone := freshMobile()
	code := c.want(200, "", "POST", "/otp/request", map[string]any{"phone": phone})["dev_code"].(string)
	c.want(200, "", "POST", "/otp/verify", map[string]any{"phone": phone, "code": code})
	if out := c.want(200, "", "GET", "/signup/me", nil); out["verified"] != true || out["has_account"] != false || out["phone"] != phone {
		t.Fatalf("customer %v", out)
	}
	body := signupBody("", "")
	body["as_customer"] = true
	body["from"] = "me"
	c.want(200, "", "POST", "/signup", body)
	if out := c.want(200, "", "GET", "/signup/me", nil); out["has_account"] != true {
		t.Fatalf("after %v", out)
	}
	// without a customer sign-in there is no number to use
	newClient(t).want(403, "PHONE_NOT_VERIFIED", "POST", "/signup", body)
}

func TestForgotPasswordOverHTTP(t *testing.T) {
	c := newClient(t)
	phone := freshMobile()
	code := c.want(200, "", "POST", "/signup/otp", map[string]any{"phone": phone})["dev_code"].(string)
	c.want(200, "", "POST", "/signup", signupBody(phone, code))

	other := newClient(t)
	other.want(404, "PHONE_UNKNOWN", "POST", "/auth/password/otp", map[string]any{"phone": freshMobile()})
	if _, err := a.DB.Exec(t.Context(), `UPDATE phone_verifications SET created_at = created_at - interval '2 minutes' WHERE phone=$1`, phone); err != nil {
		t.Fatal(err)
	}
	rcode := other.want(200, "", "POST", "/auth/password/otp", map[string]any{"phone": phone})["dev_code"].(string)
	other.want(200, "", "POST", "/auth/password/reset", map[string]any{"phone": phone, "code": rcode, "password": "password9"})
	// the old sign-in is over
	c.want(401, "UNAUTHENTICATED", "GET", "/auth/me", nil)
	other.want(200, "", "POST", "/auth/login", map[string]any{"username": phone, "password": "password9"})

	// changing the account's number, from the back office: with the password (H1)
	add := freshMobile()
	bcode := other.want(200, "", "POST", "/auth/phone/otp", map[string]any{"phone": add})["dev_code"].(string)
	other.want(401, "BAD_PASSWORD", "POST", "/auth/phone/bind", map[string]any{"phone": add, "code": bcode})
	other.want(401, "BAD_PASSWORD", "POST", "/auth/phone/bind", map[string]any{"phone": add, "code": bcode, "password": "password1"})
	if out := other.want(200, "", "POST", "/auth/phone/bind", map[string]any{"phone": add, "code": bcode,
		"password": "password9"}); out["phone"] != add {
		t.Fatalf("bound %v", out)
	}
	// a workbench sign-in (often a shared tablet) cannot do it at all
	work := newClient(t)
	work.want(200, "", "POST", "/auth/login", map[string]any{"username": add, "password": "password9", "entry": "work"})
	work.want(403, "WORK_SESSION", "POST", "/auth/phone/otp", map[string]any{"phone": freshMobile()})
	work.want(403, "WORK_SESSION", "POST", "/auth/phone/bind", map[string]any{"phone": freshMobile(), "code": "123456",
		"password": "password9"})
}

// The opening guide's reminders go to the store's platform messages as the
// platform itself (§7.7), and the chat server's callbacks let them through.
func TestOpeningReminderInPlatformMessages(t *testing.T) {
	im := &fakeIM{users: map[string]string{}}
	a.IM = im
	t.Cleanup(func() { a.IM = nil })
	ctx := context.Background()
	c := newClient(t)
	phone := freshMobile()
	code := c.want(200, "", "POST", "/signup/otp", map[string]any{"phone": phone})["dev_code"].(string)
	bid := int64(c.want(200, "", "POST", "/signup", signupBody(phone, code))["branch_id"].(float64))
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET created_at = now() - interval '2 days' WHERE id=$1`, bid); err != nil {
		t.Fatal(err)
	}
	if n, err := a.RemindPreparing(ctx); err != nil || n < 1 {
		t.Fatalf("sent %d: %v", n, err)
	}
	bIM := fmt.Sprintf("s_%d", bid) // the store's account for its platform messages
	want := "p_1>" + bIM + `:{"auto":true}`
	found := 0
	for _, s := range im.sent {
		if s == want {
			found++
		}
	}
	if found != 1 {
		t.Fatalf("sent %v", im.sent)
	}
	if _, ok := im.users[bIM]; !ok {
		t.Fatal("the store has no chat account")
	}
	// the callbacks: the platform's own note goes out and is kept; one
	// without an administrator that is not automatic does not
	if why := sayEx(t, "p_1", bIM, "开店引导：还差 3 步", `{"auto":true}`); why != "" {
		t.Fatalf("refused: %s", why)
	}
	if why := sayEx(t, "p_1", bIM, "hello", ""); why == "" {
		t.Fatal("a platform message without an administrator went out")
	}
	var kept int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM support_messages m JOIN support_threads t ON t.id = m.thread_id
		WHERE t.party=$1 AND m.sender='platform' AND m.staff_user_id IS NULL`, bIM).Scan(&kept); err != nil || kept != 1 {
		t.Fatalf("kept %d: %v", kept, err)
	}
	// the next run sends nothing more
	im.sent = nil
	if _, err := a.RemindPreparing(ctx); err != nil {
		t.Fatal(err)
	}
	for _, s := range im.sent {
		if s == want {
			t.Fatal("reminded twice")
		}
	}
}

// The platform's look at new stores and the self sign-up settings
// (docs/MERCHANT_SIGNUP_DESIGN.md §8.6, §9.2–§9.4).
func TestNewStoresOverHTTP(t *testing.T) {
	c := newClient(t)
	phone := freshMobile()
	code := c.want(200, "", "POST", "/signup/otp", map[string]any{"phone": phone})["dev_code"].(string)
	out := c.want(200, "", "POST", "/signup", signupBody(phone, code))
	slug := out["slug"].(string)
	admin := adminClient(t)

	// only the platform
	for _, r := range [][2]string{{"GET", "/admin/new-stores"}, {"GET", "/admin/signup-settings"}, {"GET", "/admin/signup-funnel"},
		{"PUT", "/admin/signup-settings"}, {"POST", "/admin/merchants/1/reviewed"}} {
		c.want(401, "UNAUTHENTICATED", r[0], r[1], map[string]any{})
	}
	l := admin.want(200, "", "GET", "/admin/new-stores?q="+slug, nil)
	items := l["items"].([]any)
	if len(items) != 1 || l["today"] == nil {
		t.Fatalf("new stores %v", l)
	}
	row := items[0].(map[string]any)
	mid := fmt.Sprint(row["merchant_id"])
	if row["slug"] != slug || row["business_type"] != "bakery" || row["signup_from"] != "login" || row["done"] == 0.0 {
		t.Fatalf("row %v", row)
	}
	admin.want(422, "VALIDATION", "GET", "/admin/new-stores?show=nope", nil)
	d := admin.want(200, "", "GET", "/admin/new-stores/"+mid, nil)
	if lim, _ := d["limits"].(map[string]any); lim == nil || lim["sms_day"] != 50.0 {
		t.Fatalf("detail %v", d)
	}
	admin.want(409, "NOT_REQUESTED", "POST", "/admin/merchants/"+mid+"/approve-open", nil)
	admin.want(404, "NOT_FOUND", "POST", "/admin/merchant-flags/999999999/clear", nil)

	// pausing the sign-up shows the contact on the page and stops the codes
	set := admin.want(200, "", "GET", "/admin/signup-settings", nil)
	t.Cleanup(func() { admin.want(200, "", "PUT", "/admin/signup-settings", set) })
	paused := map[string]any{}
	for k, v := range set {
		paused[k] = v
	}
	paused["enabled"], paused["contact"] = false, "WeChat abcfood"
	if s := admin.want(200, "", "PUT", "/admin/signup-settings", paused); s["enabled"] != false {
		t.Fatalf("saved %v", s)
	}
	if cfg := newClient(t).want(200, "", "GET", "/signup/config", nil); cfg["open"] != false || cfg["contact"] != "WeChat abcfood" {
		t.Fatalf("config %v", cfg)
	}
	newClient(t).want(403, "SIGNUP_CLOSED", "POST", "/signup/otp", map[string]any{"phone": freshMobile()})
	paused["archive_days"] = 3
	admin.want(422, "VALIDATION", "PUT", "/admin/signup-settings", paused)
	admin.want(200, "", "PUT", "/admin/signup-settings", set)

	// looked at: it leaves the list and shows under "looked at"
	admin.want(200, "", "POST", "/admin/merchants/"+mid+"/reviewed", nil)
	if l := admin.want(200, "", "GET", "/admin/new-stores?q="+slug, nil); len(l["items"].([]any)) != 0 {
		t.Fatalf("still new %v", l)
	}
	if l := admin.want(200, "", "GET", "/admin/new-stores?show=reviewed&q="+slug, nil); len(l["items"].([]any)) != 1 {
		t.Fatalf("reviewed %v", l)
	}
	f := admin.want(200, "", "GET", "/admin/signup-funnel", nil)
	if steps := f["steps"].([]any); len(steps) != 7 || steps[0].(map[string]any)["count"].(float64) < 1 {
		t.Fatalf("funnel %v", f)
	}
	if ov := admin.want(200, "", "GET", "/admin/overview", nil); ov["opening"] == nil {
		t.Fatalf("overview %v", ov)
	}
}
