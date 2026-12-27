package httpapi_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The news a key pushes and writes, over HTTP (docs/OPS_API_DESIGN.md §11):
// what it names (sources, sections, editors), leads, a picture, a draft for
// an editor and what happens once the editor saved it, the back office's
// list.
func TestOpsNewsAPI(t *testing.T) {
	ctx := context.Background()
	opsFastWrites(t) // the other limits as they are by default
	admin := opsAdminClient(t)
	var adminID int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username='admin-opshttp'`).Scan(&adminID); err != nil {
		t.Fatal(err)
	}
	me := newClient(t)
	key := func(perms ...string) *opsCall {
		out := admin.want(201, "", "POST", "/admin/ops/keys", map[string]any{"name": uniq("新闻"), "perms": perms,
			"allowed_ips": []string{me.ip}, "password": "password1"})
		kid := int64(out["key"].(map[string]any)["id"].(float64))
		t.Cleanup(func() {
			_, _ = a.DB.Exec(context.Background(), `UPDATE ops_keys SET revoked_at = coalesce(revoked_at, now()) WHERE id=$1`, kid)
		})
		return &opsCall{t: t, ip: me.ip, token: out["token"].(string)}
	}
	oc, posts := key("news"), key("post")

	slug := uniq("ed")
	if _, _, err := a.CreateNewsEditor(ctx, app.AdminActor{ID: adminID, IP: me.ip}, app.NewsEditorIn{Username: slug,
		Name: "编辑" + slug[len(slug)-4:], Slug: slug, Bio: "测试编辑"}); err != nil {
		t.Fatal(err)
	}
	cc := fmt.Sprintf("Q%c", 'A'+rand.IntN(26))
	srcName := uniq("移民局")
	src, err := a.SaveNewsSource(ctx, app.NewsDesk{UserID: adminID, Admin: true}, 0, app.NewsSourceRow{Name: srcName,
		URL: "https://example.com/" + srcName, Kind: "local", Country: cc, Lang: "en", Use: "link", Trust: "normal", EveryMin: 15})
	if err != nil {
		t.Fatal(err)
	}

	has := func(list []any, field string, want any) bool {
		for _, x := range list {
			if fmt.Sprint(x.(map[string]any)[field]) == fmt.Sprint(want) {
				return true
			}
		}
		return false
	}
	_, got := oc.want(200, "", "GET", "/news/sources", nil)
	if !has(got["sources"].([]any), "id", src) {
		t.Fatalf("the sources: %v", got)
	}
	_, got = oc.want(200, "", "GET", "/news/sections", nil)
	if !has(got["sections"].([]any), "code", "local") {
		t.Fatalf("the sections: %v", got)
	}
	_, got = oc.want(200, "", "GET", "/news/editors", nil)
	if !has(got["editors"].([]any), "slug", slug) {
		t.Fatalf("the editors: %v", got)
	}

	// leads: the key's perm, one put in, one refused
	w := uniq("x")
	lead := map[string]any{"source_id": src, "title": "Bureau of Immigration extends annual report " + w,
		"url": "https://immigration.example/news/" + w, "lang": "en"}
	posts.want(403, "KEY_NOT_ALLOWED", "POST", "/news/leads", map[string]any{"leads": []any{lead}}, "Idempotency-Key", uniq("i"))
	_, got = oc.want(200, "", "POST", "/news/leads", map[string]any{"leads": []any{lead, map[string]any{"title": "no source " + w,
		"url": "https://immigration.example/news/" + w + "-2"}}}, "Idempotency-Key", uniq("i"))
	leads := got["leads"].([]any)
	// new, or joined to an event of another run's lead alike
	if st := leads[0].(map[string]any)["status"]; len(leads) != 2 || st != "new" && st != "joined" || leads[1].(map[string]any)["status"] != "refused" {
		t.Fatalf("the leads: %v", got)
	}
	oc.want(422, "VALIDATION", "POST", "/news/leads", map[string]any{"leads": make([]any, app.OpsNewsLeadsMax+1)}, "Idempotency-Key", uniq("i"))

	// a picture, then a draft for the editor
	img := image.NewNRGBA(image.Rect(0, 0, 200, 150))
	r := rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), 3))
	for y := 0; y < 150; y++ {
		for x := 0; x < 200; x++ {
			g := uint8(r.IntN(256))
			img.Set(x, y, color.NRGBA{R: g, G: g, B: g, A: 255})
		}
	}
	var pic bytes.Buffer
	if err := png.Encode(&pic, img); err != nil {
		t.Fatal(err)
	}
	_, got = oc.want(201, "", "POST", "/news/images", pic.Bytes(), "Idempotency-Key", uniq("i"), "Content-Type", "image/png")
	im := got["image"].(map[string]any)
	para := "菲律宾移民局今天宣布，在菲律宾工作的外国人年度报到的截止日期是三月一日，逾期每人罚款五百比索。"
	draft := map[string]any{"kind": "report", "title": "移民局延长年度报到 " + w, "dek": "外国人年度报到三月一日截止，逾期要罚款",
		"body": []any{map[string]any{"t": "p", "x": para}, map[string]any{"t": "h", "x": "要带什么"},
			map[string]any{"t": "p", "x": "移民局说，今年可以在网上预约，也可以直接去各地办公室办理。" + para}},
		"impact":  []string{"三月一日前去移民局报到"},
		"cover":   map[string]any{"url": im["url"], "w": im["w"], "h": im["h"], "credit_kind": "title"},
		"sources": []any{map[string]any{"name": "菲律宾移民局", "url": "https://immigration.gov.ph/annual-report", "use": "ref"}},
		"section": "local", "scope": "country", "country": cc, "editor": slug, "ref": uniq("news")}
	_, got = oc.want(201, "", "POST", "/news/articles", draft, "Idempotency-Key", uniq("i"))
	art := got["article"].(map[string]any)
	id := int64(art["id"].(float64))
	if art["status"] != "draft" || art["editor"] != slug || art["taken"] != false {
		t.Fatalf("the draft: %v", art)
	}
	// its ref again: the same draft
	_, got = oc.want(200, "", "POST", "/news/articles", draft, "Idempotency-Key", uniq("i"))
	if int64(got["article"].(map[string]any)["id"].(float64)) != id || got["article"].(map[string]any)["existing"] != true {
		t.Fatalf("its ref: %v", got)
	}
	_, got = oc.want(200, "", "GET", "/news/articles", nil)
	if !has(got["articles"].([]any), "id", id) {
		t.Fatalf("the key's news: %v", got)
	}
	_, got = oc.want(200, "", "GET", fmt.Sprintf("/news/articles/%d", id), nil)
	if missing, _ := got["article"].(map[string]any)["missing"].([]any); len(missing) == 0 {
		t.Fatalf("what it lacks: %v", got)
	}
	posts.want(403, "KEY_NOT_ALLOWED", "GET", fmt.Sprintf("/news/articles/%d", id), nil)

	// the key changes it while nobody on the desk saved it
	rev := got["article"].(map[string]any)["rev"]
	draft["title"], draft["rev"] = "移民局把年度报到延到三月十五日 "+w, rev
	_, got = oc.want(200, "", "PUT", fmt.Sprintf("/news/articles/%d", id), draft, "Idempotency-Key", uniq("i"))
	if got["article"].(map[string]any)["title"] != draft["title"] {
		t.Fatalf("changed: %v", got)
	}
	draft["rev"] = got["article"].(map[string]any)["rev"]
	oc.want(409, "NEWS_DRAFT", "POST", fmt.Sprintf("/news/articles/%d/update", id), draft, "Idempotency-Key", uniq("i"))
	// an editor saved it: theirs now
	if _, err := a.DB.Exec(ctx, `UPDATE news_articles SET rev = rev + 1 WHERE id=$1`, id); err != nil {
		t.Fatal(err)
	}
	oc.want(409, "NEWS_TAKEN", "PUT", fmt.Sprintf("/news/articles/%d", id), draft, "Idempotency-Key", uniq("i"))
	_, got = oc.want(200, "", "GET", fmt.Sprintf("/news/articles/%d", id), nil)
	if got["article"].(map[string]any)["taken"] != true {
		t.Fatalf("taken: %v", got)
	}
	oc.want(404, "NEWS_NOT_FOUND", "GET", "/news/articles/999999999999", nil)

	// 冷启动's list of what the keys wrote
	list := admin.want(200, "", "GET", "/admin/ops/news", nil)
	if !has(list["articles"].([]any), "id", id) {
		t.Fatalf("the back office's list: %v", list)
	}
	// comments need the comment perm
	oc.want(403, "KEY_NOT_ALLOWED", "POST", "/news/comments", map[string]any{"news_id": id, "account_id": 1, "body": "好"},
		"Idempotency-Key", uniq("i"))
}
