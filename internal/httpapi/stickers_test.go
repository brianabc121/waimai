package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"math/rand"
	"net/url"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/xlsx"
)

// stickerMsg plays a sticker message through both callbacks and returns the
// reason it was refused ("" when it went out).
func stickerMsg(t *testing.T, from, to string, id int64, uid int64) string {
	t.Helper()
	msgSeq++
	data, _ := json.Marshal(map[string]any{"t": "sticker", "id": id})
	content, _ := json.Marshal(map[string]string{"data": string(data)})
	mid := fmt.Sprintf("sm-%d-%d", time.Now().UnixNano(), msgSeq)
	body := map[string]any{"sendID": from, "recvID": to, "contentType": 110, "sessionType": 1, "content": string(content),
		"serverMsgID": "s" + mid, "clientMsgID": mid, "sendTime": time.Now().UnixMilli()}
	if uid != 0 {
		body["ex"] = fmt.Sprintf(`{"uid":%d}`, uid)
	}
	st, out := hook(t, "hook-key", "callbackBeforeSendSingleMsgCommand", body)
	if st != 200 {
		t.Fatalf("before hook: %d %v", st, out)
	}
	if out["nextCode"].(float64) != 0 {
		return out["errMsg"].(string)
	}
	if st, out := hook(t, "hook-key", "callbackAfterSendSingleMsgCommand", body); st != 200 {
		t.Fatalf("after hook: %d %v", st, out)
	}
	return ""
}

// routeGIF is a GIF of four frames no other test makes.
func routeGIF(t *testing.T) []byte {
	t.Helper()
	pal := color.Palette{color.Black, color.White, color.RGBA{200, 30, 30, 255}, color.RGBA{30, 160, 60, 255},
		color.RGBA{40, 60, 200, 255}, color.RGBA{240, 200, 40, 255}}
	rnd := rand.New(rand.NewSource(time.Now().UnixNano()))
	g := &gif.GIF{}
	for f := 0; f < 4; f++ {
		img := image.NewPaletted(image.Rect(0, 0, 200, 200), pal)
		for y := 0; y < 200; y += 20 {
			for x := 0; x < 200; x += 20 {
				c := uint8(1 + rnd.Intn(len(pal)-1))
				for dy := 0; dy < 20; dy++ {
					for dx := 0; dx < 20; dx++ {
						img.SetColorIndex(x+dx, y+dy, c)
					}
				}
			}
		}
		for y := 80; y < 120; y++ {
			for x := 20 + f*40; x < 60+f*40; x++ {
				img.SetColorIndex(x, y, 0)
			}
		}
		g.Image = append(g.Image, img)
		g.Delay = append(g.Delay, 10)
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, g); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// The routes of stickers, GIFs and the store membership
// (docs/STICKER_DESIGN.md §13.2): who reaches which, and what each answers.
func TestStickerRoutes(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	f := newFixture(t)
	im := &fakeIM{users: map[string]string{}}
	a.IM = im
	t.Cleanup(func() { a.IM = nil })
	anon, cust, admin := newClient(t), verifiedCustomer(t), adminClient(t)
	owner, cashier, kitchen := login(t, f.owner), login(t, f.cashier), login(t, f.kitchen)
	bid := fmt.Sprint(f.branchID)
	store := "/merchant/branches/" + bid
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	ownerID := int64(owner.want(200, "", "GET", "/auth/me", nil)["id"].(float64))
	cIM, bIM := fmt.Sprintf("c_%d", custID), "b_"+bid

	// the platform adds a category and a GIF in it, uploaded as it is
	word := uniq("催单")
	cat := int64(admin.want(200, "", "POST", "/admin/sticker-cats", map[string]any{"name": fmt.Sprintf("催单%d", time.Now().UnixNano()%1e8)})["id"].(float64))
	q := url.Values{"kind": {"gif"}, "file": {"a.gif"}, "name": {word}, "tags": {word + "x,快点"}, "cats": {fmt.Sprint(cat)}, "status": {"on"}}
	st, up := raw(t, admin, "/admin/stickers/upload?"+q.Encode(), routeGIF(t))
	if st != 200 || up["ok"] != true {
		t.Fatalf("upload: %d %v", st, up)
	}
	gid := int64(up["sticker"].(map[string]any)["id"].(float64))
	if st, out := raw(t, owner, "/admin/stickers/upload?"+q.Encode(), routeGIF(t)); st != 403 && st != 401 {
		t.Fatalf("a store uploads: %d %v", st, out)
	}
	if got := admin.want(200, "", "GET", "/admin/stickers?kind=gif&q="+url.QueryEscape(word), nil); len(list(got, "items")) != 1 {
		t.Fatalf("admin list: %v", got)
	}
	admin.want(200, "", "GET", fmt.Sprintf("/admin/stickers/%d", gid), nil)
	groups := admin.want(200, "", "GET", "/admin/sticker-groups", nil)
	if len(list(groups, "packs")) == 0 || len(list(groups, "cats")) == 0 {
		t.Fatalf("groups: %v", groups)
	}

	// who reaches a store's panel: those who answer customers, not the kitchen
	anon.want(401, "UNAUTHENTICATED", "GET", store+"/stickers/panel", nil)
	kitchen.want(403, "FORBIDDEN", "GET", store+"/stickers/panel", nil)
	p := cashier.want(200, "", "GET", store+"/stickers/panel", nil)
	if p["gifs"] != false || p["member"].(map[string]any)["status"] != "none" {
		t.Fatalf("store panel: %v", p)
	}
	if got := cashier.want(200, "", "GET", fmt.Sprintf("%s/stickers?ids=%d", store, gid), nil); list(got, "items")[0].(map[string]any)["lock"] != true {
		t.Fatalf("locked for the store: %v", got)
	}
	newClient(t).want(403, "PHONE_NOT_VERIFIED", "GET", "/customer/stickers/panel", nil)
	if got := cust.want(200, "", "GET", "/customer/stickers/search?q="+url.QueryEscape(word), nil); len(list(got, "gif")) != 1 {
		t.Fatalf("customer search: %v", got)
	}
	if got := cust.want(200, "", "GET", fmt.Sprintf("/customer/stickers/categories/%d", cat), nil); len(list(got, "items")) != 1 {
		t.Fatalf("category: %v", got)
	}
	cust.want(200, "", "GET", "/customer/stickers/browse", nil)
	cust.want(200, "", "GET", "/customer/stickers/suggest?q="+url.QueryEscape("谢谢"), nil)
	cust.want(200, "", "POST", fmt.Sprintf("/customer/stickers/%d/fav", gid), nil)
	if p := cust.want(200, "", "GET", "/customer/stickers/panel", nil); len(list(p, "favs")) != 1 {
		t.Fatalf("customer favourites: %v", p)
	}
	cust.want(200, "", "DELETE", fmt.Sprintf("/customer/stickers/%d/fav", gid), nil)
	cust.want(200, "", "POST", "/customer/stickers/picked", map[string]any{"q": word})
	admin.want(200, "", "GET", "/admin/chat-stickers/panel", nil)

	// the customer sends it; the store may not until it is a member
	if why := stickerMsg(t, cIM, bIM, gid, 0); why != "" {
		t.Fatal(why)
	}
	if why := stickerMsg(t, bIM, cIM, gid, ownerID); why != "CHAT_NEED_MEMBER" {
		t.Fatalf("a store without the membership: %q", why)
	}

	// the membership: the owner sees the page and asks; staff see the state only
	cashier.want(403, "OWNER_ONLY", "GET", store+"/membership", nil)
	cashier.want(403, "OWNER_ONLY", "POST", store+"/membership/ask", nil)
	if b := kitchen.want(200, "", "GET", store+"/membership/brief", nil); b["status"] != "none" {
		t.Fatalf("brief: %v", b)
	}
	owner.want(200, "", "POST", store+"/membership/ask", nil)
	if m := owner.want(200, "", "GET", store+"/membership", nil); m["asked_at"] == nil || m["settings"].(map[string]any)["wechat"] == "" {
		t.Fatalf("owner's page: %v", m)
	}
	asked := admin.want(200, "", "GET", fmt.Sprintf("/admin/memberships?status=asked&merchant=%d", merchantOf(t, f.branchID)), nil)
	if len(list(asked, "items")) != 1 {
		t.Fatalf("asked: %v", asked)
	}
	owner.want(401, "UNAUTHENTICATED", "POST", "/admin/memberships/open", map[string]any{"branch_ids": []int64{f.branchID}, "kind": "paid", "months": 1})
	admin.want(422, "VALIDATION", "POST", "/admin/memberships/open", map[string]any{"branch_ids": []int64{f.branchID}, "kind": "free", "months": 1})
	op := admin.want(200, "", "POST", "/admin/memberships/open", map[string]any{"branch_ids": []int64{f.branchID}, "kind": "paid", "months": 1, "pay_note": "微信转账"})
	if len(list(op, "items")) != 1 {
		t.Fatalf("opened: %v", op)
	}
	if b := cashier.want(200, "", "GET", store+"/membership/brief", nil); b["active"] != true {
		t.Fatalf("brief after opening: %v", b)
	}
	if why := stickerMsg(t, bIM, cIM, gid, ownerID); why != "" {
		t.Fatalf("a member store: %q", why)
	}
	if recs := admin.want(200, "", "GET", "/admin/memberships/"+bid+"/records", nil); len(list(recs, "items")) != 1 {
		t.Fatalf("records: %v", recs)
	}
	admin.want(422, "VALIDATION", "POST", "/admin/memberships/"+bid+"/stop", map[string]any{"reason": ""})
	admin.want(200, "", "POST", "/admin/memberships/"+bid+"/stop", map[string]any{"reason": "测试"})
	if why := stickerMsg(t, bIM, cIM, gid, ownerID); why != "CHAT_NEED_MEMBER" {
		t.Fatalf("after stopping: %q", why)
	}

	// edited, then deleted with a reason: gone for everyone
	admin.want(200, "", "PATCH", fmt.Sprintf("/admin/stickers/%d", gid), map[string]any{"status": "off"})
	if why := stickerMsg(t, cIM, bIM, gid, 0); why != "STICKER_GONE" {
		t.Fatalf("off the shelf: %q", why)
	}
	admin.want(422, "VALIDATION", "POST", fmt.Sprintf("/admin/stickers/%d/delete", gid), map[string]any{"reason": ""})
	admin.want(200, "", "POST", fmt.Sprintf("/admin/stickers/%d/delete", gid), map[string]any{"reason": "测试删除"})
	if got := cust.want(200, "", "GET", fmt.Sprintf("/customer/stickers?ids=%d", gid), nil); list(got, "items")[0].(map[string]any)["gone"] != true {
		t.Fatalf("deleted: %v", got)
	}
	admin.want(200, "", "DELETE", fmt.Sprintf("/admin/sticker-cats/%d", cat), nil)
	admin.want(200, "", "GET", "/admin/sticker-stats", nil)
}

// merchantOf is the merchant a branch belongs to.
func merchantOf(t *testing.T, branchID int64) int64 {
	t.Helper()
	var id int64
	if err := a.DB.QueryRow(t.Context(), `SELECT merchant_id FROM branches WHERE id=$1`, branchID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// A rider's panel (Q9), the sheet that comes with an upload, its template,
// the list as a sheet (§9.1, §9.2) and the suggestions' switch (Q18).
func TestStickerSheetRoutes(t *testing.T) {
	f := newFixture(t)
	anon, admin, rider, owner := newClient(t), adminClient(t), login(t, f.rider), login(t, f.owner)

	anon.want(401, "UNAUTHENTICATED", "GET", "/rider/stickers/panel", nil)
	if p := rider.want(200, "", "GET", "/rider/stickers/panel", nil); p["gifs"] != false || len(list(p, "packs")) == 0 {
		t.Fatalf("rider panel: %v", p)
	}
	rider.want(200, "", "GET", "/rider/stickers/suggest?q="+url.QueryEscape("谢谢"), nil)

	// the template: two examples, or a row for each file
	st, h, body := admin.raw("/admin/stickers/sheet-template?kind=gif")
	if st != 200 || h.Get("Content-Type") != xlsx.ContentType || len(body) == 0 {
		t.Fatalf("template: %d %s", st, h.Get("Content-Type"))
	}
	if st, _ := admin.do("POST", "/admin/stickers/sheet-template", map[string]any{"kind": "static", "files": []string{"a.png", "b.png"}}); st != 200 {
		t.Fatalf("template with files: %d", st)
	}
	admin.want(422, "VALIDATION", "POST", "/admin/stickers/sheet-template", map[string]any{"kind": "video"})
	if st, _, _ := owner.raw("/admin/stickers/sheet-template?kind=gif"); st != 401 {
		t.Fatalf("a store's template: %d", st)
	}

	// the sheet, read
	var sheet bytes.Buffer
	if err := xlsx.Write(&sheet, xlsx.Sheet{Name: "素材", Rows: [][]any{{"文件名", "名字", "标签"}, {"a.png", "好的", "收到、OK"}}}); err != nil {
		t.Fatal(err)
	}
	st, out := raw(t, admin, "/admin/stickers/sheet?kind=static", sheet.Bytes())
	if st != 200 || len(list(out, "rows")) != 1 || list(out, "rows")[0].(map[string]any)["name"] != "好的" {
		t.Fatalf("sheet: %d %v", st, out)
	}
	if st, out := raw(t, admin, "/admin/stickers/sheet?kind=static", []byte("not a sheet")); st != 422 || errCode(out) != "VALIDATION" {
		t.Fatalf("not a sheet: %d %v", st, out)
	}
	if st, _ := raw(t, owner, "/admin/stickers/sheet?kind=static", sheet.Bytes()); st != 401 {
		t.Fatalf("a store's sheet: %d", st)
	}

	// the list as a sheet
	if st, h, _ := admin.raw("/admin/stickers/export?kind=static&lang=en"); st != 200 || h.Get("Content-Type") != xlsx.ContentType ||
		!strings.Contains(h.Get("Content-Disposition"), "stickers-static-") {
		t.Fatalf("export: %d %v", st, h)
	}

	// suggestions are off until the platform turns them on
	items := list(admin.want(200, "", "GET", "/admin/stickers?kind=static", nil), "items")
	if len(items) == 0 {
		t.Fatal("no stickers")
	}
	id := int64(items[0].(map[string]any)["id"].(float64))
	admin.want(409, "STICKER_AI_OFF", "POST", fmt.Sprintf("/admin/stickers/%d/suggest", id), nil)
	if g := admin.want(200, "", "GET", "/admin/sticker-groups", nil); g["ai"].(map[string]any)["on"] != false {
		t.Fatalf("ai state: %v", g["ai"])
	}
	admin.want(422, "VALIDATION", "PUT", "/admin/sticker-settings", map[string]any{})
	admin.want(200, "", "PUT", "/admin/sticker-settings", map[string]any{"ai_suggest": true})
	t.Cleanup(func() { admin.want(200, "", "PUT", "/admin/sticker-settings", map[string]any{"ai_suggest": false}) })
	if s := admin.want(200, "", "GET", "/admin/sticker-stats", nil); s["ai_suggest"] != true || s["customer_gif"] != true {
		t.Fatalf("settings: %v", s)
	}
	// no model reads pictures in the tests
	admin.want(503, "STICKER_AI_NONE", "POST", fmt.Sprintf("/admin/stickers/%d/suggest", id), nil)
}
