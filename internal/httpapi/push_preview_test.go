package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// TestPushPreview: a customer's reminder of a store's or the platform's
// answer shows its first 40 characters, with the hippo and the number for
// the home screen icon; a customer who switched previews off gets only who
// wrote; the desk's reminder never shows what a customer wrote
// (docs/IM_UX_DESIGN.md §7.2, §7.3, Q15).
func TestPushPreview(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	cust, admin := verifiedCustomer(t), adminClient(t)
	set := func(v string) {
		admin.want(200, "", "PUT", "/admin/settings", map[string]any{"values": map[string]string{"CHAT_ENGINE": v}})
	}
	keepIntegrations(t)
	set("own")
	// after the settings: saving them sets the push senders up again
	push := &fakePush{}
	oldPush := a.Push
	a.IM, a.Push = nil, map[string]app.PushSender{"web": push}
	t.Cleanup(func() { set(""); a.Push = oldPush })
	owner := login(t, f.owner)
	bid := fmt.Sprint(f.branchID)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cIM, bIM := fmt.Sprintf("c_%d", custID), "b_"+bid
	mine := "/customer/im/" + bIM + "/messages"
	desk := "/merchant/branches/" + bid + "/im/" + cIM + "/messages"
	due := func() {
		t.Helper()
		if _, err := a.DB.Exec(ctx, `UPDATE jobs SET run_at=now() WHERE kind IN ('chat_alert','support_alert') AND status='pending'`); err != nil {
			t.Fatal(err)
		}
		if err := a.RunJobs(ctx); err != nil {
			t.Fatal(err)
		}
	}
	sub := func(name string) string {
		return `{"endpoint":"https://fcm.googleapis.com/fcm/send/` + name + `","keys":{}}`
	}
	owner.want(200, "", "POST", "/rider/devices", map[string]any{"platform": "web", "token": sub("pv-owner"), "app_version": "web"})
	cust.want(200, "", "POST", "/customer/devices", map[string]any{"token": sub("pv-cust")})
	if ms := cust.want(200, "", "GET", "/customer/message-settings", nil); ms["push_preview"] != true {
		t.Fatalf("previews are on at first: %v", ms)
	}
	to := func(token string) []sentPush {
		var out []sentPush
		for _, p := range push.sent {
			if p.token == sub(token) {
				out = append(out, p)
			}
		}
		return out
	}

	// the desk is told that a customer wrote, never what
	cust.want(200, "", "POST", mine, map[string]any{"text": "my secret address is 12 Rose St", "client_id": "pv1"})
	due()
	if d := to("pv-owner"); len(d) != 1 || strings.Contains(d[0].m.Body+d[0].m.Title, "secret") || d[0].m.Icon != "" || d[0].m.Badge != nil {
		t.Fatalf("the desk's reminder: %+v", d)
	}

	// the store answers: the customer sees its first 40 characters
	long := strings.Repeat("好", 45)
	owner.want(200, "", "POST", desk, map[string]any{"text": long, "client_id": "pv2"})
	due()
	c := to("pv-cust")
	if len(c) != 1 || c[0].m.Title != "H" || c[0].m.Body != strings.Repeat("好", 40)+"…" {
		t.Fatalf("the customer's reminder: %+v", c)
	}
	if c[0].m.Icon != "/icons/hippo-192.png" || c[0].m.Badge == nil || *c[0].m.Badge < 1 || c[0].m.URL != "/chat/"+f.slug {
		t.Fatalf("the hippo and the number: %+v", c[0].m)
	}

	// switched off: who wrote, not what (and the offers setting stays as it was)
	cust.want(200, "", "POST", "/customer/chats/"+f.slug+"/read", nil)
	ms := cust.want(200, "", "PUT", "/customer/message-settings", map[string]any{"push_preview": false})
	if ms["push_preview"] != false || ms["promo_on"] != true {
		t.Fatalf("settings: %v", ms)
	}
	push.sent = nil
	owner.want(200, "", "POST", desk, map[string]any{"text": "the code is 4321", "client_id": "pv3"})
	due()
	if c := to("pv-cust"); len(c) != 1 || strings.Contains(c[0].m.Body, "4321") || c[0].m.Body == "" {
		t.Fatalf("without previews: %+v", c)
	}

	// support: the platform's answer, the same way
	cust.want(200, "", "PUT", "/customer/message-settings", map[string]any{"push_preview": true})
	cust.want(200, "", "POST", "/customer/im/p_1/messages", map[string]any{"text": "where is my refund?", "client_id": "pv4"})
	push.sent = nil
	admin.want(200, "", "POST", "/admin/support/"+cIM+"/messages", map[string]any{"text": "On its way, 2 days", "client_id": "pv5"})
	due()
	if c := to("pv-cust"); len(c) != 1 || c[0].m.Body != "On its way, 2 days" || c[0].m.URL != "/me/support/chat" || c[0].m.Icon == "" {
		t.Fatalf("support's reminder: %+v", c)
	}
	// a recalled answer is not shown
	cust.want(200, "", "POST", "/customer/support/read", nil)
	push.sent = nil
	admin.want(200, "", "POST", "/admin/support/"+cIM+"/messages", map[string]any{"text": "wrong customer, sorry", "client_id": "pv6"})
	admin.want(200, "", "POST", "/admin/support/"+cIM+"/messages/pv6/recall", nil)
	due()
	for _, p := range to("pv-cust") {
		if strings.Contains(p.m.Body, "wrong customer") {
			t.Fatalf("a recalled answer in a reminder: %+v", p)
		}
	}
}
