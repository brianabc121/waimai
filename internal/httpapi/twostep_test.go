package httpapi_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Two-step sign-in over HTTP (docs/SECURITY_DESIGN.md SEC-6): an owner turns
// it on; the browser's and the app's sign-ins then take a second step; the
// platform resets it for someone who lost their phone.
func TestTwoStepRoutes(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	if st := owner.want(200, "", "GET", "/auth/two-step", nil); st["on"] != false || st["required"] != false {
		t.Fatalf("off at first: %v", st)
	}
	setup := owner.want(200, "", "POST", "/auth/two-step/new", nil)
	secret, err := app.ParseTOTPSecret(setup["secret"].(string))
	if err != nil {
		t.Fatal(err)
	}
	code := app.TOTPCode(secret, time.Now())
	owner.want(401, "BAD_PASSWORD", "POST", "/auth/two-step/on", map[string]any{"secret": setup["secret"], "code": code, "password": "nope-nope"})
	on := owner.want(200, "", "POST", "/auth/two-step/on", map[string]any{"secret": setup["secret"], "code": code, "password": "password1"})
	codes := on["backup_codes"].([]any)
	if len(codes) != 10 {
		t.Fatalf("backup codes: %v", on)
	}
	me := owner.want(200, "", "GET", "/auth/me", nil)
	if me["two_step"] != true {
		t.Fatalf("on: %v", me)
	}

	// the browser: the password, then the code; no cookie before
	c := newClient(t)
	step := c.want(200, "", "POST", "/auth/login", map[string]string{"username": f.owner, "password": "password1"})
	if step["step"] != "code" || step["ticket"] == nil || step["id"] != nil {
		t.Fatalf("asks for the code: %v", step)
	}
	c.want(401, "UNAUTHENTICATED", "GET", "/auth/me", nil)
	c.want(401, "TWO_STEP_INVALID", "POST", "/auth/login/code", map[string]any{"ticket": step["ticket"], "code": "abcd-efgh"})
	c.want(200, "", "POST", "/auth/login/code", map[string]any{"ticket": step["ticket"], "code": codes[0]})
	c.want(200, "", "GET", "/auth/me", nil)
	// the app
	step = newClient(t).want(200, "", "POST", "/auth/token", map[string]string{"username": f.owner, "password": "password1"})
	if step["step"] != "code" || step["token"] != nil {
		t.Fatalf("the app asks for the code: %v", step)
	}
	tok := newClient(t).want(200, "", "POST", "/auth/token/code", map[string]any{"ticket": step["ticket"], "code": codes[1]})
	if tok["token"] == nil || tok["token"] == "" {
		t.Fatalf("the app's token: %v", tok)
	}

	// the platform resets it: the sessions end, the password alone works again
	admin := adminClient(t)
	ownerID := int64(me["id"].(float64))
	owner.want(401, "UNAUTHENTICATED", "POST", fmt.Sprintf("/admin/users/%d/two-step/reset", ownerID), nil)
	admin.want(200, "", "POST", fmt.Sprintf("/admin/users/%d/two-step/reset", ownerID), nil)
	admin.want(409, "TWO_STEP_OFF", "POST", fmt.Sprintf("/admin/users/%d/two-step/reset", ownerID), nil)
	c.want(401, "UNAUTHENTICATED", "GET", "/auth/me", nil)
	login(t, f.owner)

	// a platform account cannot turn it off
	if st := admin.want(200, "", "GET", "/auth/two-step", nil); st["on"] != true || st["required"] != true {
		t.Fatalf("the platform's state: %v", st)
	}
	admin.want(403, "TWO_STEP_REQUIRED", "POST", "/auth/two-step/off", map[string]any{"code": "abcd-efgh", "password": "password1"})
}
