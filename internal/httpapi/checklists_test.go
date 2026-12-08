package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

// The daily checklists over HTTP (docs/CHECKLIST_DESIGN.md §17.2): the owner
// names an other post and writes a checklist for it; a cleaner with only that
// post does it on the workbench (a tick, photos, a line); who may see what.
func TestChecklistsOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner := login(t, f.owner)
	desk := login(t, f.cashier)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)

	// an other post, and a cleaner with only it
	pn := owner.want(200, "", "POST", base+"/post-names", map[string]any{"name": "保洁"})
	postID := pn["posts"].([]any)[0].(map[string]any)["id"]
	owner.want(409, "POST_NAME_TAKEN", "POST", base+"/post-names", map[string]any{"name": "保洁"})
	desk.want(403, "FORBIDDEN", "POST", base+"/post-names", map[string]any{"name": "前台"})
	cleanerName := uniq("cl")
	owner.want(200, "", "POST", base+"/staff", map[string]any{"username": cleanerName, "password": "password1", "display_name": "Lin",
		"role": "staff", "posts": []map[string]any{{"kind": "custom", "custom_post_id": postID}}})
	cleaner := login(t, cleanerName)
	if d := cleaner.want(200, "", "GET", fmt.Sprintf("/work/checklists?branch=%d", f.branchID), nil); d["any"] != false {
		t.Fatalf("nothing sent yet: %v", d)
	}

	// the order taker has neither permission by default
	desk.want(403, "FORBIDDEN", "GET", base+"/checklists", nil)
	list := map[string]any{"name": "开店检查", "icon": "🌅", "status": "on", "split": "shared", "days_kind": "daily",
		"start_anchor": "fixed", "start_at": "00:00", "due_min": 1439, "close_min": 0, "grace_min": 10, "remind_at": true,
		"branches": []int64{f.branchID}, "targets": []map[string]any{{"kind": "custom", "name": "保洁"}},
		"items": []map[string]any{
			{"name": "拖地", "method": "tick"},
			{"name": "洗手间", "method": "photo", "min_photos": 1, "max_photos": 2},
			{"name": "冷柜温度", "method": "text"},
		}}
	desk.want(403, "FORBIDDEN", "POST", base+"/checklists", list)
	c := owner.want(200, "", "POST", base+"/checklists", list)
	if c["id"] == nil || len(c["items"].([]any)) != 3 {
		t.Fatalf("saved: %v", c)
	}
	page := owner.want(200, "", "GET", base+"/checklists", nil)
	if len(page["lists"].([]any)) != 1 || page["manage"] != true {
		t.Fatalf("the page: %v", page)
	}

	// the cleaner's day: one time, open, three items
	day := cleaner.want(200, "", "GET", fmt.Sprintf("/work/checklists?branch=%d&lang=zh", f.branchID), nil)
	runs := day["runs"].([]any)
	if day["any"] != true || len(runs) != 1 || day["left"] != 3.0 {
		t.Fatalf("the cleaner's day: %v", day)
	}
	runID := runs[0].(map[string]any)["id"]
	run := cleaner.want(200, "", "GET", fmt.Sprintf("/work/checklist-runs/%v", runID), nil)
	marks := map[string]map[string]any{}
	for _, m := range run["marks"].([]any) {
		mm := m.(map[string]any)
		marks[mm["name"].(string)] = mm
	}
	if len(marks) != 3 {
		t.Fatalf("the marks: %v", run["marks"])
	}
	mark := func(name string) string { return fmt.Sprintf("/work/checklist-marks/%v", marks[name]["id"]) }

	// someone it is not sent to cannot do it
	rider := login(t, f.rider)
	rider.want(403, "NOT_YOURS", "POST", mark("拖地"), map[string]any{})

	// a tick, and taking it back within two minutes
	r := cleaner.want(200, "", "POST", mark("拖地"), map[string]any{})
	if r["done"] != 1.0 {
		t.Fatalf("ticked: %v", r)
	}
	r = cleaner.want(200, "", "DELETE", mark("拖地"), nil)
	if r["done"] != 0.0 {
		t.Fatalf("taken back: %v", r)
	}
	cleaner.want(200, "", "POST", mark("拖地"), map[string]any{"pos": []float64{14.55, 121.02}})

	// a line, and photos
	cleaner.want(422, "VALIDATION", "POST", mark("冷柜温度"), map[string]any{"text": " "})
	cleaner.want(200, "", "POST", mark("冷柜温度"), map[string]any{"text": "3℃"})
	out := cleaner.want(422, "NEED_PHOTOS", "POST", mark("洗手间"), map[string]any{})
	if d := out["error"].(map[string]any)["details"].(map[string]any); d["need"] != 1.0 || d["have"] != 0.0 {
		t.Fatalf("how many photos: %v", d)
	}
	send := func(c *client, path string, body []byte) (int, map[string]any) {
		req, _ := http.NewRequest("POST", server.URL+"/api/v1"+path, bytes.NewReader(body))
		req.Header.Set("X-Requested-With", "test")
		req.Header.Set("X-Forwarded-For", c.ip)
		req.Header.Set("Content-Type", "application/octet-stream")
		for k, v := range c.cookies {
			req.AddCookie(&http.Cookie{Name: k, Value: v})
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte{9}, 3000)...)
	if st, o := send(rider, mark("洗手间")+"/photos", jpeg); st != 403 || errCode(o) != "NOT_YOURS" {
		t.Fatalf("someone else's photo: %d %v", st, o)
	}
	if st, o := send(cleaner, mark("洗手间")+"/photos", []byte("GIF89a")); st != 422 {
		t.Fatalf("not a JPEG: %d %v", st, o)
	}
	st, o := send(cleaner, mark("洗手间")+"/photos", jpeg)
	if st != 200 || o["id"] == nil {
		t.Fatalf("the photo: %d %v", st, o)
	}
	photo := fmt.Sprintf("%v", o["id"])
	r = cleaner.want(200, "", "POST", mark("洗手间"), map[string]any{})
	if r["done"] != 3.0 || r["status"] != "done" {
		t.Fatalf("all done: %v", r)
	}
	// a photo of an item done stays
	cleaner.want(404, "NOT_FOUND", "DELETE", "/work/checklist-photos/"+photo, nil)

	// the photo: the cleaner and who sees the checklists, nobody else
	if code, head, b := cleaner.raw("/work/checklist-photos/" + photo); code != 200 || head.Get("Content-Type") != "image/jpeg" || len(b) != len(jpeg) {
		t.Fatalf("the cleaner's photo: %d %s %d", code, head.Get("Content-Type"), len(b))
	}
	if code, _, b := owner.raw(base + "/checklist-photos/" + photo); code != 200 || len(b) != len(jpeg) {
		t.Fatalf("the owner sees it: %d", code)
	}
	if code, _, _ := desk.raw(base + "/checklist-photos/" + photo); code != 403 {
		t.Fatalf("the order taker must not: %d", code)
	}
	if code, _, _ := rider.raw("/work/checklist-photos/" + photo); code != 404 {
		t.Fatalf("someone else must not: %d", code)
	}

	// the back office's today
	b := owner.want(200, "", "GET", base+"/checklists/today", nil)
	counts := b["counts"].(map[string]any)
	if counts["done"] != 3.0 || counts["on_time"] != 3.0 || counts["photos"] != 1.0 || len(b["photos"].([]any)) != 1 {
		t.Fatalf("today: %v", counts)
	}
	got := b["runs"].([]any)[0].(map[string]any)
	if got["state"] != "done" || got["done"] != 3.0 {
		t.Fatalf("today's time: %v", got)
	}

	// done before: it can only be turned off
	cid := fmt.Sprintf("%v", c["id"])
	owner.want(409, "HAS_RECORDS", "DELETE", base+"/checklists/"+cid, nil)
	off := owner.want(200, "", "POST", base+"/checklists/"+cid+"/status", map[string]any{"on": false})
	if off["status"] != "off" {
		t.Fatalf("turned off: %v", off)
	}

	// the store's settings: the order taker reads nothing, the owner sets the photos' days
	desk.want(403, "FORBIDDEN", "GET", base+"/checklist-settings", nil)
	owner.want(422, "VALIDATION", "PUT", base+"/checklist-settings", map[string]any{"photo_days": 45})
	if s := owner.want(200, "", "PUT", base+"/checklist-settings", map[string]any{"photo_days": 180}); s["photo_days"] != 180.0 {
		t.Fatalf("settings: %v", s)
	}
}

// The second batch over HTTP: a number out of range needs what was done; an
// item skipped for a reason; the manager's look, a time not done, a day
// shut, the number on the side menu, the templates and the kitchen's line,
// and who may do which.
func TestChecklistChecksOverHTTP(t *testing.T) {
	f := newFixture(t)
	owner, desk, kitchen := login(t, f.owner), login(t, f.cashier), login(t, f.kitchen)
	base := fmt.Sprintf("/merchant/branches/%d", f.branchID)
	list := map[string]any{"name": "温度检查", "status": "on", "split": "shared", "days_kind": "daily",
		"start_anchor": "fixed", "start_at": "00:00", "due_min": 1439, "close_min": 0, "grace_min": 10,
		"branches": []int64{f.branchID}, "targets": []map[string]any{{"kind": "all"}},
		"items": []map[string]any{
			{"name": "冷藏柜", "method": "number", "unit": "°C", "low": 0, "high": 5, "fixes": []string{"调低温度"}, "tell_boss": true},
			{"name": "烤箱", "method": "tick", "skippable": true, "skip_reasons": []string{"没用"}},
		}}
	c := owner.want(200, "", "POST", base+"/checklists", list)
	item := c["items"].([]any)[0].(map[string]any)
	if item["unit"] != "°C" || item["high"] != 5.0 || len(item["fixes"].([]any)) != 1 {
		t.Fatalf("saved: %v", item)
	}
	day := kitchen.want(200, "", "GET", fmt.Sprintf("/work/checklists?branch=%d", f.branchID), nil)
	runID := day["runs"].([]any)[0].(map[string]any)["id"]
	run := kitchen.want(200, "", "GET", fmt.Sprintf("/work/checklist-runs/%v", runID), nil)
	marks := run["marks"].([]any)
	temp, oven := marks[0].(map[string]any)["id"], marks[1].(map[string]any)["id"]

	kitchen.want(422, "NEED_FIX", "POST", fmt.Sprintf("/work/checklist-marks/%v", temp), map[string]any{"value": 8.5})
	r := kitchen.want(200, "", "POST", fmt.Sprintf("/work/checklist-marks/%v", temp), map[string]any{"value": 8.5, "fix": 0})
	if m := r["marks"].([]any)[0].(map[string]any); m["abnormal"] != true || m["fix"] != "调低温度" || m["state"] != "abnormal" {
		t.Fatalf("abnormal: %v", m)
	}
	kitchen.want(422, "VALIDATION", "POST", fmt.Sprintf("/work/checklist-marks/%v/skip", temp), map[string]any{"text": "x"})
	r = kitchen.want(200, "", "POST", fmt.Sprintf("/work/checklist-marks/%v/skip", oven), map[string]any{"reason": 0})
	if m := r["marks"].([]any)[1].(map[string]any); m["status"] != "skipped" || m["text"] != "没用" || r["status"] != "done" {
		t.Fatalf("skipped: %v", r)
	}

	// the number on the side menu; the manager's look is the owner's, not the order taker's
	if b := owner.want(200, "", "GET", base+"/checklists/badge", nil); b["unseen"] != 1.0 {
		t.Fatalf("badge: %v", b)
	}
	desk.want(403, "FORBIDDEN", "POST", fmt.Sprintf("%s/checklist-marks/%v/review", base, temp), map[string]any{"ok": true})
	owner.want(200, "", "POST", fmt.Sprintf("%s/checklist-marks/%v/review", base, temp), map[string]any{"ok": true})
	if b := owner.want(200, "", "GET", base+"/checklists/badge", nil); b["unseen"] != 0.0 {
		t.Fatalf("looked at: %v", b)
	}
	owner.want(409, "NOT_DONE", "POST", fmt.Sprintf("%s/checklist-marks/%v/review", base, oven), map[string]any{"ok": true})
	owner.want(200, "", "POST", fmt.Sprintf("%s/checklist-marks/%v/review", base, temp), map[string]any{"redo": true, "reason": "再量一次", "minutes": 10})
	run = kitchen.want(200, "", "GET", fmt.Sprintf("/work/checklist-runs/%v", runID), nil)
	if run["status"] != "open" || len(run["marks"].([]any)) != 3 {
		t.Fatalf("sent back: %v", run)
	}

	// this time not done, and back; the kitchen's line lists the item sent back
	desk.want(403, "FORBIDDEN", "POST", fmt.Sprintf("%s/checklist-runs/%v/skip", base, runID), map[string]any{"reason": "x"})
	owner.want(422, "VALIDATION", "POST", fmt.Sprintf("%s/checklist-runs/%v/skip", base, runID), map[string]any{"reason": " "})
	owner.want(204, "", "POST", fmt.Sprintf("%s/checklist-runs/%v/skip", base, runID), map[string]any{"reason": "停电"})
	owner.want(204, "", "DELETE", fmt.Sprintf("%s/checklist-runs/%v/skip", base, runID), nil)
	line := kitchen.want(200, "", "GET", fmt.Sprintf("/kitchen/branches/%d/checklists", f.branchID), nil)
	if _, ok := line["items"].([]any); !ok {
		t.Fatalf("the kitchen's line: %v", line)
	}
	login(t, f.rider).want(403, "FORBIDDEN", "GET", fmt.Sprintf("/kitchen/branches/%d/checklists", f.branchID), nil)

	// a day shut, and open again
	desk.want(403, "FORBIDDEN", "POST", base+"/checklists/day-off", map[string]any{})
	owner.want(204, "", "POST", base+"/checklists/day-off", map[string]any{"reason": "装修"})
	b := owner.want(200, "", "GET", base+"/checklists/today", nil)
	if off, _ := b["day_off"].(map[string]any); off == nil || off["reason"] != "装修" {
		t.Fatalf("day off: %v", b["day_off"])
	}
	owner.want(204, "", "DELETE", fmt.Sprintf("%s/checklists/day-off?day=%v", base, b["day"]), nil)
	owner.want(404, "NOT_FOUND", "DELETE", fmt.Sprintf("%s/checklists/day-off?day=%v", base, b["day"]), nil)

	// the templates are for who writes checklists
	desk.want(403, "FORBIDDEN", "GET", base+"/checklist-templates", nil)
	if tp := owner.want(200, "", "GET", base+"/checklist-templates", nil); len(tp["templates"].([]any)) < 15 {
		t.Fatalf("templates: %v", tp)
	}
	// the store's other settings
	if s := owner.want(200, "", "PUT", base+"/checklist-settings", map[string]any{"kitchen_bar": false}); s["kitchen_bar"] != false || s["summary"] != true {
		t.Fatalf("settings: %v", s)
	}
}
