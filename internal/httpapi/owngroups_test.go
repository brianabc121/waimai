package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// Groups customers make themselves over HTTP (docs/USER_GROUP_DESIGN.md
// §14.3): the routes of own groups, and the fan groups' message routes
// going an own group's way. The rules themselves are tested in
// internal/app/owngroups_test.go.
func TestOwnGroupsOverHTTP(t *testing.T) {
	ctx := context.Background()
	anon, ann, bob, cat, admin := newClient(t), verifiedCustomer(t), verifiedCustomer(t), verifiedCustomer(t), adminClient(t)
	id := func(c *client) int64 { return int64(c.want(200, "", "GET", "/customer/me", nil)["id"].(float64)) }
	handle := func(c *client) string {
		var h string
		if err := a.DB.QueryRow(ctx, `SELECT handle FROM community_profiles WHERE customer_id=$1`, id(c)).Scan(&h); err != nil {
			t.Fatal(err)
		}
		return h
	}
	// accounts of a month, so that the numbers of new accounts are not in the way
	for _, c := range []*client{ann, bob, cat} {
		if _, err := a.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '30 days' WHERE id=$1`, id(c)); err != nil {
			t.Fatal(err)
		}
	}
	name := "qun " + strings.ReplaceAll(uniq("g"), "-", " ")

	// nobody makes a group without signing in, or before the community's rules
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", "/customer/own-groups", map[string]any{"name": name})
	ann.want(403, "COMMUNITY_GATE", "POST", "/customer/own-groups", map[string]any{"name": name, "notes_ok": true, "anyway": true})
	for _, c := range []*client{ann, bob} {
		c.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
	}
	q := ann.want(200, "", "GET", "/customer/own-groups/quota", nil)
	if q["need_notes"] != true || q["max"].(float64) != 10 || q["newbie"] == true {
		t.Fatalf("the quota: %v", q)
	}
	ann.want(403, "OWNER_NOTES", "POST", "/customer/own-groups", map[string]any{"name": name, "anyway": true})
	gid := int64(ann.want(200, "", "POST", "/customer/own-groups", map[string]any{"name": name, "notes_ok": true, "anyway": true})["id"].(float64))
	g := fmt.Sprintf("/customer/own-groups/%d", gid)
	msgs := fmt.Sprintf("/customer/groups/%d", gid)

	// its page is the fan groups' route, going an own group's way
	page := ann.want(200, "", "GET", msgs, nil)
	if page["group"].(map[string]any)["kind"] != "own" || page["own"].(map[string]any)["role"] != "owner" {
		t.Fatalf("the owner's page: %v", page)
	}
	bob.want(403, "NOT_MEMBER", "GET", msgs, nil)

	// a link, its page for anyone, and coming in
	code := ann.want(200, "", "GET", g+"/link", nil)["code"].(string)
	info := anon.want(200, "", "GET", "/own-groups/join-info?code="+code, nil)
	if info["state"] != "ok" || info["signed_in"] != false || info["group"].(map[string]any)["name"] != name {
		t.Fatalf("the link's page: %v", info)
	}
	if s := fmt.Sprint(info); strings.Contains(s, "customer_id") || strings.Contains(s, "owner_id") {
		t.Fatalf("the link's page gives ids: %s", s)
	}
	anon.want(404, "NOT_FOUND", "GET", "/own-groups/join-info?code=nosuchcode12", nil)
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", "/customer/own-groups/join", map[string]any{"code": code})
	joined := bob.want(200, "", "POST", "/customer/own-groups/join", map[string]any{"code": code})
	if int64(joined["group_id"].(float64)) != gid {
		t.Fatalf("joined: %v", joined)
	}
	if info := bob.want(200, "", "GET", "/own-groups/join-info?code="+code, nil); info["state"] != "member" {
		t.Fatalf("a member's page of the link: %v", info)
	}

	// said in the group: a number and a link go out; the owner @s everyone
	sent := bob.want(200, "", "POST", msgs+"/messages", map[string]any{"kind": "text", "body": "加我微信 abc12345 https://example.com"})
	// what is new, and how far they read told along with it (docs/IM_PERF_DESIGN.md LT10)
	news, seq := msgs+"/news?news=1&after=1", int64(sent["seq"].(float64))
	got := ann.want(200, "", "POST", news, map[string]any{"seq": seq})
	if ms := list(got, "messages"); len(ms) == 0 || ms[len(ms)-1].(map[string]any)["seq"] != sent["seq"] || got["state"] == "" {
		t.Fatalf("the news: %v", got)
	}
	if me := ann.want(200, "", "GET", msgs, nil)["me"].(map[string]any); int64(me["read_seq"].(float64)) != seq {
		t.Fatalf("how far they read: %v, want %d", me["read_seq"], seq)
	}
	ann.want(422, "VALIDATION", "POST", msgs+"/news", map[string]any{"seq": seq})
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", news, map[string]any{"seq": seq})
	if sent["status"] != "published" {
		t.Fatalf("sent: %v", sent)
	}
	bob.want(403, "ADMIN_ONLY", "POST", msgs+"/messages", map[string]any{"kind": "text", "body": "大家好", "at_all": true})
	all := ann.want(200, "", "POST", msgs+"/messages", map[string]any{"kind": "text", "body": "@所有人 开饭", "at_all": true, "at": []string{handle(bob)}})
	if all["at_all"] != true {
		t.Fatalf("@ everyone: %v", all)
	}
	if page := bob.want(200, "", "GET", msgs, nil); len(list(page, "messages")) != 3 {
		t.Fatalf("the member's page: %v", page["messages"])
	}
	mine := list(bob.want(200, "", "GET", "/customer/groups", nil), "groups")
	if len(mine) != 1 || mine[0].(map[string]any)["kind"] != "own" || mine[0].(map[string]any)["alert"] != "at" {
		t.Fatalf("the member's list: %v", mine)
	}

	// reported by a member, and by one who only looks at the link's page; the
	// platform's pages of own groups, and what is around the message with a reason that is kept
	bob.want(200, "", "POST", msgs+"/report", map[string]any{"seq": all["seq"], "reason": "spam"})
	ann.want(422, "VALIDATION", "POST", msgs+"/report", map[string]any{"seq": all["seq"], "reason": "spam"})
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", "/customer/own-groups/report", map[string]any{"code": code, "reason": "scam"})
	cat.want(200, "", "POST", "/customer/own-groups/report", map[string]any{"code": code, "reason": "scam", "note": "群名像骗子"})
	cat.want(404, "NOT_FOUND", "POST", "/customer/own-groups/report", map[string]any{"code": "nosuchcode12", "reason": "scam"})
	if info := anon.want(200, "", "GET", "/own-groups/join-info?code="+code, nil); info["group"].(map[string]any)["reported"] != true {
		t.Fatalf("the link's page of a reported group: %v", info)
	}
	ag := fmt.Sprintf("/admin/community/own-groups/%d", gid)
	ann.want(401, "UNAUTHENTICATED", "GET", "/admin/community/own-groups", nil)
	ann.want(401, "UNAUTHENTICATED", "POST", ag+"/action", map[string]any{"action": "resume"})
	listed := admin.want(200, "", "GET", "/admin/community/own-groups?pick=reported", nil)
	found := false
	for _, x := range list(listed, "groups") {
		if row := x.(map[string]any); int64(row["id"].(float64)) == gid {
			found = row["reports"].(float64) == 2 && row["name"] == name
		}
	}
	if !found || listed["stats"].(map[string]any)["reports"].(float64) < 2 {
		t.Fatalf("the platform's list: %v", listed)
	}
	// two people reported a group of two: it takes nobody in until the platform has looked
	view := admin.want(200, "", "GET", ag, nil)
	if len(list(view, "report_list")) != 2 || len(list(view, "keepers")) != 1 || view["state"] != "nojoin" || view["how"] != "reports" {
		t.Fatalf("the platform's page of the group: %v", view)
	}
	cat.want(409, "GROUP_NO_JOIN", "POST", "/customer/own-groups/join", map[string]any{"code": code})
	admin.want(200, "", "POST", ag+"/action", map[string]any{"action": "joins_on"})
	if info := anon.want(200, "", "GET", "/own-groups/join-info?code="+code, nil); info["state"] != "ok" {
		t.Fatalf("open again: %v", info)
	}
	around := fmt.Sprintf("%s/context?seq=%v", ag, all["seq"])
	admin.want(400, "VIEW_REASON", "GET", around, nil)
	if got := list(admin.want(200, "", "GET", around+"&reason=report", nil), "messages"); len(got) != 2 {
		t.Fatalf("around the reported message: %v", got)
	}
	var looks int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM admin_view_logs WHERE kind='group' AND target_id=$1 AND reason='report'`, gid).Scan(&looks); err != nil || looks != 1 {
		t.Fatalf("the look is kept: %d %v", looks, err)
	}
	admin.want(403, "NOT_REPORTED", "GET", fmt.Sprintf("%s/context?seq=%v&reason=report", ag, sent["seq"]), nil)
	admin.want(422, "VALIDATION", "POST", ag+"/action", map[string]any{"action": "pause"})
	admin.want(422, "VALIDATION", "POST", ag+"/action", map[string]any{"action": "explode", "note": "x"})
	admin.want(200, "", "POST", ag+"/action", map[string]any{"action": "pause", "note": "核实举报"})
	bob.want(403, "GROUP_CANT_SPEAK", "POST", msgs+"/messages", map[string]any{"kind": "text", "body": "还能说吗"})
	admin.want(200, "", "POST", ag+"/action", map[string]any{"action": "resume"})
	bob.want(200, "", "POST", msgs+"/messages", map[string]any{"kind": "text", "body": "又能说了"})

	// what one hears of it, and one's name in it
	bob.want(200, "", "POST", msgs+"/notify", map[string]any{"mode": "mention"})
	bob.want(422, "VALIDATION", "POST", msgs+"/notify", map[string]any{"mode": "loud"})
	bob.want(200, "", "POST", g+"/nick", map[string]any{"nick": "二楼小明"})
	if page := bob.want(200, "", "GET", msgs, nil); page["own"].(map[string]any)["notify_mode"] != "mention" || page["own"].(map[string]any)["nick"] != "二楼小明" {
		t.Fatalf("after choosing: %v", page["own"])
	}
	bob.want(200, "", "POST", msgs+"/notify", map[string]any{"mode": "auto"})

	// the owner's and the admins' pages are not a member's
	members := ann.want(200, "", "GET", g+"/members", nil)
	if len(list(members, "members")) != 2 || members["role"] != "owner" {
		t.Fatalf("the members: %v", members)
	}
	hb := handle(bob)
	for _, x := range [][2]string{{"POST", g + "/links/reset"}, {"GET", g + "/requests"}, {"GET", g + "/bans"}, {"GET", g + "/log"}, {"POST", g + "/mute-all"}} {
		var body any
		if x[0] == "POST" {
			body = map[string]any{"minutes": 60}
		}
		bob.want(403, "ADMIN_ONLY", x[0], x[1], body)
	}
	bob.want(403, "OWNER_ONLY", "POST", g+"/dissolve", map[string]any{})
	bob.want(403, "OWNER_ONLY", "POST", g+"/transfer", map[string]any{"handle": hb})
	bob.want(403, "ADMIN_ONLY", "PATCH", g, map[string]any{"notice": "我来写"})
	ann.want(200, "", "PATCH", g, map[string]any{"notice": "周六聚餐", "join_approval": true, "slow_secs": 10})
	ann.want(200, "", "POST", g+"/members/"+hb+"/role", map[string]any{"role": "admin"})
	ann.want(200, "", "POST", g+"/members/"+hb+"/mute", map[string]any{"minutes": 60})
	ann.want(200, "", "POST", g+"/members/"+hb+"/mute", map[string]any{"minutes": 0})
	ann.want(200, "", "POST", g+"/mute-all", map[string]any{"minutes": 60})
	ann.want(200, "", "POST", g+"/mute-all", map[string]any{"minutes": 0})
	ann.want(200, "", "POST", fmt.Sprintf("%s/messages/%v/delete", g, sent["seq"]), map[string]any{})

	// one who asks to come in, and the admin's yes
	cat.want(200, "", "POST", "/customer/community/join", map[string]any{"age_ok": true, "rules_ok": true})
	asked := cat.want(200, "", "POST", "/customer/own-groups/join", map[string]any{"code": code, "note": "邻居"})
	if asked["pending"] != true {
		t.Fatalf("asked: %v", asked)
	}
	reqs := list(bob.want(200, "", "GET", g+"/requests", nil), "requests")
	if len(reqs) != 1 || reqs[0].(map[string]any)["note"] != "邻居" {
		t.Fatalf("who waits: %v", reqs)
	}
	bob.want(200, "", "POST", fmt.Sprintf("%s/requests/%v", g, reqs[0].(map[string]any)["id"]), map[string]any{"approve": true})
	cat.want(200, "", "GET", msgs, nil)

	// put out and banned, and let back
	hc := handle(cat)
	bob.want(200, "", "POST", g+"/members/"+hc+"/remove", map[string]any{"ban": true})
	cat.want(403, "GROUP_BANNED", "POST", "/customer/own-groups/join", map[string]any{"code": code})
	if bans := list(ann.want(200, "", "GET", g+"/bans", nil), "bans"); len(bans) != 1 {
		t.Fatalf("the banned: %v", bans)
	}
	ann.want(200, "", "POST", g+"/bans/"+hc+"/unban", map[string]any{})
	// the record of the last 30 days, the newest first: for the owner and admins
	rec := bob.want(200, "", "GET", g+"/log", nil)
	lines := list(rec, "log")
	if rec["days"] != float64(30) || len(lines) < 8 {
		t.Fatalf("the record: %v", rec)
	}
	if first := lines[0].(map[string]any); first["action"] != "unban" || first["customer"] == "" || first["by"] == "" {
		t.Fatalf("the record's newest line: %v", first)
	}
	cat.want(403, "NOT_MEMBER", "GET", g+"/log", nil)
	ann.want(200, "", "POST", g+"/links/revoke", map[string]any{"handle": handle(ann)})
	ann.want(200, "", "POST", g+"/links/reset", map[string]any{})
	cat.want(410, "LINK_GONE", "POST", "/customer/own-groups/join", map[string]any{"code": code})

	// the group's picture
	tinyJPEG := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, make([]byte, 400)...)
	if st, out := ann.postFile(g+"/avatar", tinyJPEG); st != 200 || !strings.HasPrefix(fmt.Sprint(out["avatar"]), "/api/v1/group-images/") {
		t.Fatalf("the group's picture: %d %v", st, out)
	}
	if st, out := bob.postFile(msgs+"/images", tinyJPEG); st != 200 || out["token"] == "" {
		t.Fatalf("a member's picture: %d %v", st, out)
	} else {
		keptBy(t, bob, fmt.Sprintf("/group-images/%s", out["token"]), "private, max-age=300")
		keptBy(t, bob, fmt.Sprintf("/group-images/%s?small=1", out["token"]), "private, max-age=86400")
	}

	// handed over, and closed by the one it went to
	ann.want(409, "OWNER_LEAVE", "POST", msgs+"/leave", map[string]any{})
	ann.want(200, "", "POST", g+"/transfer", map[string]any{"handle": hb})
	bob.want(200, "", "POST", g+"/transfer/answer", map[string]any{"accept": true})
	ann.want(403, "OWNER_ONLY", "POST", g+"/dissolve", map[string]any{})
	ann.want(200, "", "POST", msgs+"/leave", map[string]any{})
	bob.want(200, "", "POST", g+"/dissolve", map[string]any{})
	if page := bob.want(200, "", "GET", msgs, nil); page["group"].(map[string]any)["status"] != "dissolved" {
		t.Fatalf("a closed group's page: %v", page["group"])
	}

	// the platform's numbers and its switch of a country: administrators only
	ann.want(401, "UNAUTHENTICATED", "GET", "/admin/community/own-group-rules", nil)
	rules := admin.want(200, "", "GET", "/admin/community/own-group-rules", nil)
	if rules["max_members"].(float64) != 200 || rules["admins"].(float64) != 5 {
		t.Fatalf("the rules: %v", rules)
	}
	rules["max_members"] = 300
	if saved := admin.want(200, "", "PUT", "/admin/community/own-group-rules", rules); saved["max_members"].(float64) != 300 {
		t.Fatalf("saved: %v", saved)
	}
	rules["max_members"] = 200
	admin.want(200, "", "PUT", "/admin/community/own-group-rules", rules)
	rules["max_members"] = 5000
	admin.want(422, "VALIDATION", "PUT", "/admin/community/own-group-rules", rules)
	admin.want(422, "VALIDATION", "PUT", "/admin/community/own-group-countries", map[string]any{"country_code": "PH", "own_mode": "half"})
	admin.want(200, "", "PUT", "/admin/community/own-group-countries", map[string]any{"country_code": "PH", "own_mode": "open"})
	if rows := list(admin.want(200, "", "GET", "/admin/community/own-group-countries", nil), "countries"); len(rows) == 0 {
		t.Fatalf("the countries: %v", rows)
	}

	// closed by its owner, the platform gives nothing back; a group it closed itself it does
	admin.want(409, "GROUP_STATE", "POST", ag+"/action", map[string]any{"action": "restore"})
}
