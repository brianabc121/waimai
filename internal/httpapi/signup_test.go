package httpapi_test

import (
	"fmt"
	"testing"
	"time"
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

	// adding a number to an account, from the back office
	add := freshMobile()
	bcode := other.want(200, "", "POST", "/auth/phone/otp", map[string]any{"phone": add})["dev_code"].(string)
	if out := other.want(200, "", "POST", "/auth/phone/bind", map[string]any{"phone": add, "code": bcode}); out["phone"] != add {
		t.Fatalf("bound %v", out)
	}
}
