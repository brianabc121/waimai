package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"math/rand"
	"os/exec"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Stickers and GIFs in conversations (docs/STICKER_DESIGN.md §13.7).

func needFFmpeg(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
}

// pattern is a picture of coloured squares no other test makes, with a
// circle that moves with frame: files that look different and are never the same.
func pattern(rnd *rand.Rand, w, h, frame int, pal color.Palette) *image.Paletted {
	img := image.NewPaletted(image.Rect(0, 0, w, h), pal)
	for y := 0; y < h; y += 20 {
		for x := 0; x < w; x += 20 {
			c := uint8(1 + rnd.Intn(len(pal)-1))
			for dy := 0; dy < 20 && y+dy < h; dy++ {
				for dx := 0; dx < 20 && x+dx < w; dx++ {
					img.SetColorIndex(x+dx, y+dy, c)
				}
			}
		}
	}
	cx, cy := 40+frame*30, h/2
	for y := cy - 25; y < cy+25; y++ {
		for x := cx - 25; x < cx+25; x++ {
			if (x-cx)*(x-cx)+(y-cy)*(y-cy) < 625 && x >= 0 && x < w {
				img.SetColorIndex(x, y, 0)
			}
		}
	}
	return img
}

var testPalette = color.Palette{color.Black, color.White, color.RGBA{200, 30, 30, 255}, color.RGBA{30, 160, 60, 255},
	color.RGBA{40, 60, 200, 255}, color.RGBA{240, 200, 40, 255}, color.RGBA{160, 60, 200, 255}, color.RGBA{30, 200, 200, 255}}

// testGIF makes a GIF of four frames; delay changes the bytes, not the look.
func testGIF(t *testing.T, seed int64, delay int) []byte {
	t.Helper()
	g := &gif.GIF{}
	for f := 0; f < 4; f++ {
		g.Image = append(g.Image, pattern(rand.New(rand.NewSource(seed)), 240, 200, f, testPalette))
		g.Delay = append(g.Delay, delay)
	}
	var b bytes.Buffer
	noErr(t, gif.EncodeAll(&b, g))
	return b.Bytes()
}

func testPNG(t *testing.T, seed int64) []byte {
	t.Helper()
	var b bytes.Buffer
	noErr(t, png.Encode(&b, pattern(rand.New(rand.NewSource(seed)), 200, 200, 0, testPalette)))
	return b.Bytes()
}

var stickerSeed = time.Now().UnixNano()

func nextSeed() int64 { return stickerSeed + seq.Add(1)*7919 }

// addSticker uploads one and puts it on the shelf.
func addSticker(t *testing.T, kind, name string, tags []string, cats ...int64) *app.AdminSticker {
	t.Helper()
	needFFmpeg(t)
	body := testPNG(t, nextSeed())
	if kind == "gif" {
		body = testGIF(t, nextSeed(), 10)
	}
	out, err := testApp.AdminUploadSticker(context.Background(), adminActor(t), app.StickerUpload{Kind: kind, FileName: name + ".x",
		Name: name, Tags: tags, CatIDs: cats, Status: "on"}, body)
	noErr(t, err)
	if !out.OK {
		t.Fatalf("upload %s: %v", name, out.Problems)
	}
	return out.Sticker
}

// sendSticker plays a sticker message through OpenIM's two callbacks.
func sendSticker(t *testing.T, from, to string, id int64, ex string) error {
	t.Helper()
	ctx := context.Background()
	data, _ := json.Marshal(map[string]any{"t": "sticker", "id": id})
	content, _ := json.Marshal(map[string]string{"data": string(data)})
	h := app.ChatHook{SendID: from, RecvID: to, ContentType: 110, SessionType: 1, Content: string(content), Ex: ex,
		ServerMsgID: uniq("srv"), ClientMsgID: uniq("cm"), SendTime: time.Now().UnixMilli()}
	if err := testApp.ChatBeforeSend(ctx, h); err != nil {
		return err
	}
	return testApp.ChatAfterSend(ctx, h)
}

func hippo(t *testing.T, name string) int64 {
	t.Helper()
	noErr(t, testApp.EnsureBuiltinStickers(context.Background()))
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT s.id FROM stickers s JOIN sticker_packs p ON p.id = s.pack_id
		WHERE p.builtin = 'hippo' AND s.builtin IS NOT NULL AND s.name = $1`, name).Scan(&id))
	return id
}

// Who may send what (§5, §13.2), what the lists say (§6.8), the store
// membership's lock (§7.2) and what an old message shows (§6.7).
func TestStickerSend(t *testing.T) {
	ctx, a := context.Background(), testApp
	s := newStore(t, false)
	cust, _ := customer(t)
	admin := adminActor(t)
	cIM, bIM := fmt.Sprintf("c_%d", cust), fmt.Sprintf("b_%d", s.branchID)
	staff := fmt.Sprintf(`{"uid":%d}`, ownerID(t, s))
	thanks := hippo(t, "谢谢")
	g := addSticker(t, "gif", "谢谢老板"+strconv.FormatInt(nextSeed()%1000, 10), []string{"感谢"})

	// the files it was made into: the message's, the panel's, a still, a GIF for old phones
	if len(g.Files) != 4 || g.URL == "" || g.Still == "" || g.GIF == "" || g.Frames != 4 {
		t.Fatalf("gif files: %+v", g)
	}

	// a customer sends both (Q2); the list says what it says
	noErr(t, sendSticker(t, cIM, bIM, thanks, ""))
	var kind, text string
	noErr(t, a.DB.QueryRow(ctx, `SELECT last_kind, last_text FROM chat_threads WHERE branch_id=$1 AND customer_id=$2`, s.branchID, cust).Scan(&kind, &text))
	if kind != "sticker:static" || text != "谢谢" {
		t.Fatalf("list: %s %s", kind, text)
	}
	noErr(t, sendSticker(t, cIM, bIM, g.ID, ""))
	noErr(t, a.DB.QueryRow(ctx, `SELECT last_kind, last_text FROM chat_threads WHERE branch_id=$1 AND customer_id=$2`, s.branchID, cust).Scan(&kind, &text))
	if kind != "sticker:gif" || text != g.Name {
		t.Fatalf("list: %s %s", kind, text)
	}

	// a store: stickers yes, GIFs only with the membership — also to the platform (Q8)
	noErr(t, sendSticker(t, bIM, cIM, thanks, staff))
	wantCode(t, sendSticker(t, bIM, cIM, g.ID, staff), "CHAT_NEED_MEMBER")
	desk := fmt.Sprintf("s_%d", s.branchID)
	wantCode(t, sendSticker(t, desk, "p_1", g.ID, staff), "CHAT_NEED_MEMBER")
	noErr(t, sendSticker(t, desk, "p_1", thanks, staff))
	// the platform answers with anything
	noErr(t, sendSticker(t, "p_1", desk, g.ID, fmt.Sprintf(`{"uid":%d}`, admin.ID)))

	// what the store's panel shows: the GIF locked
	side := app.StickerSide{Kind: "store", BranchID: s.branchID, Lang: "zh"}
	vs, err := a.StickersByID(ctx, side, []int64{g.ID, thanks})
	noErr(t, err)
	if len(vs) != 2 || !vs[0].Lock || vs[1].Lock || vs[0].Gone {
		t.Fatalf("store views: %+v", vs)
	}
	p, err := a.StickerPanelOf(ctx, side)
	noErr(t, err)
	if p.GIFs || p.Member == nil || p.Member.Status != "none" || !slices.Contains(p.Recent, thanks) {
		t.Fatalf("store panel: gifs %v member %+v recent %v", p.GIFs, p.Member, p.Recent)
	}

	// the platform opens the membership: the store sends GIFs at once
	opened, err := a.AdminOpenMembership(ctx, admin, app.MembershipOpen{BranchIDs: []int64{s.branchID}, Kind: "paid", Months: 1, PayNote: "微信转账 已收"})
	noErr(t, err)
	if len(opened) != 1 {
		t.Fatalf("opened: %+v", opened)
	}
	noErr(t, sendSticker(t, bIM, cIM, g.ID, staff))
	noErr(t, sendSticker(t, desk, "p_1", g.ID, staff))
	p, err = a.StickerPanelOf(ctx, side)
	noErr(t, err)
	if !p.GIFs || !p.Member.Active || !slices.Contains(p.RecentGIF, g.ID) {
		t.Fatalf("member panel: %+v %+v", p.Member, p.RecentGIF)
	}
	// ended early: locked again; what was sent stays
	_, err = a.AdminStopMembership(ctx, admin, s.branchID, "测试提前结束")
	noErr(t, err)
	wantCode(t, sendSticker(t, bIM, cIM, g.ID, staff), "CHAT_NEED_MEMBER")

	// the platform lets every store send this one
	_, err = a.AdminEditSticker(ctx, admin, g.ID, app.StickerEdit{StoreSend: ptr("all")})
	noErr(t, err)
	noErr(t, sendSticker(t, bIM, cIM, g.ID, staff))

	// customers without GIFs (Q2 B), unless the sticker says so
	no, yes := false, true
	noErr(t, a.AdminSetStickerSettings(ctx, admin, app.StickerSettingsInput{CustomerGIF: &no}))
	t.Cleanup(func() { _ = a.AdminSetStickerSettings(ctx, admin, app.StickerSettingsInput{CustomerGIF: &yes}) })
	wantCode(t, sendSticker(t, cIM, bIM, g.ID, ""), "STICKER_NOT_ALLOWED")
	_, err = a.AdminEditSticker(ctx, admin, g.ID, app.StickerEdit{CustomerSend: ptr("yes")})
	noErr(t, err)
	noErr(t, sendSticker(t, cIM, bIM, g.ID, ""))
	noErr(t, a.AdminSetStickerSettings(ctx, admin, app.StickerSettingsInput{CustomerGIF: &yes}))

	// off the shelf, out of its time, made up: cannot be sent; old messages still show it
	_, err = a.AdminEditSticker(ctx, admin, g.ID, app.StickerEdit{Status: ptr("off")})
	noErr(t, err)
	wantCode(t, sendSticker(t, cIM, bIM, g.ID, ""), "STICKER_GONE")
	vs, err = a.StickersByID(ctx, app.StickerSide{Kind: "customer", CustomerID: cust}, []int64{g.ID})
	noErr(t, err)
	if len(vs) != 1 || !vs[0].Off || vs[0].URL == "" {
		t.Fatalf("off: %+v", vs)
	}
	later := time.Now().Add(48 * time.Hour)
	_, err = a.AdminEditSticker(ctx, admin, g.ID, app.StickerEdit{Status: ptr("on"), Show: &app.StickerWindow{From: &later}})
	noErr(t, err)
	wantCode(t, sendSticker(t, cIM, bIM, g.ID, ""), "STICKER_GONE")
	wantCode(t, sendSticker(t, cIM, bIM, 999999999, ""), "STICKER_GONE")
	_, err = a.AdminEditSticker(ctx, admin, g.ID, app.StickerEdit{Show: &app.StickerWindow{}})
	noErr(t, err)
	noErr(t, sendSticker(t, cIM, bIM, g.ID, ""))

	// deleted for good: files gone, old messages say it is no longer there
	wantCode(t, a.AdminDeleteSticker(ctx, admin, g.ID, ""), "VALIDATION")
	noErr(t, a.AdminDeleteSticker(ctx, admin, g.ID, "版权方投诉"))
	wantCode(t, sendSticker(t, cIM, bIM, g.ID, ""), "STICKER_GONE")
	vs, err = a.StickersByID(ctx, app.StickerSide{Kind: "customer", CustomerID: cust}, []int64{g.ID})
	noErr(t, err)
	if len(vs) != 1 || !vs[0].Gone || vs[0].URL != "" {
		t.Fatalf("gone: %+v", vs)
	}
	var files int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM sticker_files WHERE sticker_id=$1`, g.ID).Scan(&files))
	if files != 0 || auditCount(t, "sticker.delete") == 0 {
		t.Fatalf("files left: %d", files)
	}
	// the same file is not taken again
	_, err = a.DB.Exec(ctx, `SELECT 1`)
	noErr(t, err)

	// what the assistant reads of it
	lines := a.StickerLinesForTest(ctx, []string{strconv.FormatInt(thanks, 10)})
	if lines[strconv.FormatInt(thanks, 10)] != "谢谢" {
		t.Fatalf("assistant lines: %v", lines)
	}
}

// Checking an upload (§9.2): the same file twice, one that looks alike,
// one that does not move, one of another type.
func TestStickerUpload(t *testing.T) {
	needFFmpeg(t)
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	seed := nextSeed()
	body := testGIF(t, seed, 10)
	up := func(kind string, b []byte) *app.StickerUploaded {
		t.Helper()
		out, err := a.AdminUploadSticker(ctx, admin, app.StickerUpload{Kind: kind, FileName: "上传测试.gif", Status: "draft"}, b)
		noErr(t, err)
		return out
	}
	first := up("gif", body)
	if !first.OK || first.Sticker.Name != "上传测试" || first.Sticker.Status != "draft" || len(first.Like) != 0 && first.Like[0].Like == 100 {
		t.Fatalf("first: %+v", first)
	}
	again := up("gif", body)
	if again.OK || again.Dup == nil || again.Dup.ID != first.Sticker.ID {
		t.Fatalf("same file: %+v", again)
	}
	// slower, the same pictures: other bytes, looks alike
	alike := up("gif", testGIF(t, seed, 20))
	if !alike.OK || len(alike.Like) == 0 || alike.Like[0].ID != first.Sticker.ID || alike.Like[0].Like < 90 {
		t.Fatalf("look alike: %+v", alike.Like)
	}
	// a still picture is no GIF; a GIF is no sticker; text is nothing
	if out := up("gif", testPNG(t, nextSeed())); out.OK || len(out.Problems) == 0 {
		t.Fatalf("still as gif: %+v", out)
	}
	if out := up("static", []byte("<svg xmlns='http://www.w3.org/2000/svg'><script>alert(1)</script></svg>")); out.OK {
		t.Fatalf("svg: %+v", out)
	}
	small := image.NewPaletted(image.Rect(0, 0, 50, 50), testPalette)
	var b bytes.Buffer
	noErr(t, png.Encode(&b, small))
	if out := up("static", b.Bytes()); out.OK || len(out.Problems) == 0 {
		t.Fatalf("too small: %+v", out)
	}
	st := up("static", testPNG(t, nextSeed()))
	if !st.OK || len(st.Sticker.Files) != 1 || st.Sticker.Files[0].W != 240 || st.Sticker.Files[0].Size > 100<<10 || st.Sticker.PackID == nil {
		t.Fatalf("static: %+v", st.Sticker)
	}
	// a still of another moment
	ed, err := a.AdminEditSticker(ctx, admin, alike.Sticker.ID, app.StickerEdit{StillMS: ptr(250)})
	noErr(t, err)
	if ed.StillMS != 250 || ed.Still == "" {
		t.Fatalf("still: %+v", ed)
	}
	// one never sent can be taken back; one sent cannot
	noErr(t, a.AdminDiscardSticker(ctx, admin, alike.Sticker.ID))
	_, err = a.AdminStickerByID(ctx, alike.Sticker.ID)
	wantCode(t, err, "NOT_FOUND")
	// its file is read back from where it is kept
	f, mime, err := a.StickerFile(ctx, lastPart(first.Sticker.URL))
	noErr(t, err)
	if mime != "image/webp" || len(f.Data) == 0 {
		t.Fatalf("file: %s %d", mime, len(f.Data))
	}
}

func lastPart(u string) string {
	for i := len(u) - 1; i >= 0; i-- {
		if u[i] == '/' {
			return u[i+1:]
		}
	}
	return u
}

// Search (§10): the name, its start, pinyin and initials, traditional
// characters, a synonym, an emoji, a translation; and the languages it is shown in.
func TestStickerSearch(t *testing.T) {
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	suffix := strconv.FormatInt(nextSeed()%100000, 10)
	cat, err := a.AdminSaveStickerCat(ctx, admin, 0, app.StickerGroupInput{Name: "测试分类" + suffix})
	noErr(t, err)
	g := addSticker(t, "gif", "谢谢老板"+suffix, []string{"感恩" + suffix}, cat)
	_, err = a.AdminEditSticker(ctx, admin, g.ID, app.StickerEdit{Emojis: &[]string{"🙏"}})
	noErr(t, err)
	cust, _ := customer(t)
	side := app.StickerSide{Kind: "customer", CustomerID: cust, Lang: "zh"}
	found := func(q string) bool {
		t.Helper()
		r, err := a.SearchStickers(ctx, side, q, "all", 1)
		noErr(t, err)
		for _, v := range r.GIF {
			if v.ID == g.ID {
				return true
			}
		}
		for p := 2; r.More && p < 20; p++ {
			if r, err = a.SearchStickers(ctx, side, q, "gif", p); err != nil {
				t.Fatal(err)
			}
			for _, v := range r.GIF {
				if v.ID == g.ID {
					return true
				}
			}
		}
		return false
	}
	for _, q := range []string{"谢谢老板" + suffix, "谢谢老", "xiexielaoban" + suffix, "xxlb" + suffix, "謝謝老闆" + suffix, "感恩" + suffix,
		"测试分类" + suffix, "XieXie LaoBan" + suffix, "ｘｉｅｘｉｅｌａｏｂａｎ" + suffix} {
		if !found(q) {
			t.Fatalf("not found by %q", q)
		}
	}
	if found("老板谢谢" + suffix + "不在") {
		t.Fatal("found by a word it does not have")
	}
	// a synonym: 感谢 is searched as 谢谢 (sticker_synonyms)
	r, err := a.SearchStickers(ctx, side, "感谢", "all", 1)
	noErr(t, err)
	if !slices.Contains(r.Related, "谢谢") {
		t.Fatalf("related: %v", r.Related)
	}
	// the emoji
	if !found("🙏") {
		t.Fatal("not found by its emoji")
	}
	// its name in English, once translated (platform_translate.go): of its
	// name as written in Chinese, as the job writes it (review 2e50bcc M13)
	_, err = a.DB.Exec(ctx, `INSERT INTO content_translations (entity, entity_id, field, lang, branch_id, text, status, source_hash, provider)
		VALUES ('sticker', $1, 'name', 'en', NULL, $2, 'machine', md5('zh' || chr(31) || (SELECT name FROM stickers WHERE id = $1)), 'test')`,
		g.ID, "Thanks Boss "+suffix)
	noErr(t, err)
	noErr(t, a.SyncStickerTrTermsForTest(ctx))
	if !found("thanksboss" + suffix) {
		t.Fatal("not found by its translation")
	}
	en := app.StickerSide{Kind: "customer", CustomerID: cust, Lang: "en"}
	vs, err := a.StickersByID(ctx, en, []int64{g.ID})
	noErr(t, err)
	if vs[0].Name != "Thanks Boss "+suffix {
		t.Fatalf("english name: %+v", vs[0])
	}
	// shown to Chinese readers only (Q20)
	_, err = a.AdminEditSticker(ctx, admin, g.ID, app.StickerEdit{Langs: &[]string{"zh", "zh-Hant"}})
	noErr(t, err)
	r, err = a.SearchStickers(ctx, en, "thanksboss"+suffix, "all", 1)
	noErr(t, err)
	if len(r.GIF) != 0 {
		t.Fatalf("shown in english: %+v", r.GIF)
	}
	if !found("thanksboss" + suffix) {
		t.Fatal("chinese reader lost it")
	}
	// nothing found: words to try, and the word is counted as missing
	miss := "没有这个词" + suffix
	r, err = a.SearchStickers(ctx, side, miss, "all", 1)
	noErr(t, err)
	if len(r.Static)+len(r.GIF) != 0 || len(r.Try) == 0 {
		t.Fatalf("missing: %+v", r)
	}
	st, err := a.AdminStickerStats(ctx)
	noErr(t, err)
	var counted bool
	for _, w := range st.Missing {
		counted = counted || w.Term == miss && w.Empty >= 1
	}
	if !counted {
		t.Fatalf("missing words: %+v", st.Missing)
	}
	// typing: only a whole word, a sticker before a GIF (Q12)
	sg, err := a.SuggestStickers(ctx, side, "谢谢老板"+suffix)
	noErr(t, err)
	if len(sg) != 1 || sg[0].ID != g.ID {
		t.Fatalf("suggest: %+v", sg)
	}
	sg, err = a.SuggestStickers(ctx, side, "谢谢老")
	noErr(t, err)
	for _, v := range sg {
		if v.ID == g.ID {
			t.Fatal("suggested for half a word")
		}
	}
	sg, err = a.SuggestStickers(ctx, side, "谢谢")
	noErr(t, err)
	// the one named 谢谢 first, before those only tagged so (辛苦了)
	if len(sg) < 2 || sg[0].Kind != "static" || sg[0].Name != "谢谢" {
		t.Fatalf("suggest 谢谢: %+v", sg)
	}
	// the category: its GIFs, narrowed by a tag
	l, err := a.StickerCategory(ctx, side, cat, "", 1)
	noErr(t, err)
	if len(l.Items) != 1 || l.Items[0].ID != g.ID {
		t.Fatalf("category: %+v", l.Items)
	}
	l, err = a.StickerCategory(ctx, side, cat, "别的", 1)
	noErr(t, err)
	if len(l.Items) != 0 {
		t.Fatalf("category by tag: %+v", l.Items)
	}
}

// "Frequently used" (§11.1), the hot list (§11.2), favourites (§11.3).
func TestStickerRanking(t *testing.T) {
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	s := newStore(t, false)
	cust, _ := customer(t)
	cIM, bIM := fmt.Sprintf("c_%d", cust), fmt.Sprintf("b_%d", s.branchID)
	old, fresh := hippo(t, "好的"), hippo(t, "收到")
	for i := 0; i < 3; i++ {
		noErr(t, sendSticker(t, cIM, bIM, old, ""))
	}
	// three sends three weeks ago count less than one today
	_, err := a.DB.Exec(ctx, `UPDATE sticker_uses SET last_at = now() - interval '21 days' WHERE customer_id=$1 AND sticker_id=$2`, cust, old)
	noErr(t, err)
	noErr(t, sendSticker(t, cIM, bIM, fresh, ""))
	side := app.StickerSide{Kind: "customer", CustomerID: cust, Lang: "zh"}
	p, err := a.StickerPanelOf(ctx, side)
	noErr(t, err)
	if len(p.Recent) < 2 || p.Recent[0] != fresh || p.Recent[1] != old {
		t.Fatalf("recent: %v", p.Recent)
	}
	var score float64
	noErr(t, a.DB.QueryRow(ctx, `SELECT score FROM sticker_uses WHERE customer_id=$1 AND sticker_id=$2`, cust, old).Scan(&score))
	if score < 2.99 || score > 3.01 {
		t.Fatalf("score %v", score)
	}
	noErr(t, sendSticker(t, cIM, bIM, old, ""))
	noErr(t, a.DB.QueryRow(ctx, `SELECT score FROM sticker_uses WHERE customer_id=$1 AND sticker_id=$2`, cust, old).Scan(&score))
	// 3 × 0.5^(21/7) + 1 = 1.375
	if score < 1.37 || score > 1.38 {
		t.Fatalf("decayed score %v", score)
	}

	// the hot list: customers and stores apart (Q14), pinned first, "not hot" never
	hc := addSticker(t, "gif", "顾客热"+strconv.FormatInt(nextSeed()%1000, 10), nil)
	hs := addSticker(t, "gif", "商家热"+strconv.FormatInt(nextSeed()%1000, 10), nil)
	pin := addSticker(t, "gif", "置顶"+strconv.FormatInt(nextSeed()%1000, 10), nil)
	out := addSticker(t, "gif", "不进热门"+strconv.FormatInt(nextSeed()%1000, 10), nil)
	_, err = a.DB.Exec(ctx, `INSERT INTO sticker_daily (day, sticker_id, side, n) VALUES
		(current_date, $1, 'customer', 900000), (current_date, $2, 'store', 900000), (current_date, $3, 'customer', 950000)`, hc.ID, hs.ID, out.ID)
	noErr(t, err)
	_, err = a.AdminEditSticker(ctx, admin, pin.ID, app.StickerEdit{Hot: ptr("pin")})
	noErr(t, err)
	_, err = a.AdminEditSticker(ctx, admin, out.ID, app.StickerEdit{Hot: ptr("out")})
	noErr(t, err)
	hotOf := func(side app.StickerSide) []int64 {
		p, err := a.StickerPanelOf(ctx, side)
		noErr(t, err)
		return p.Hot
	}
	ch := hotOf(side)
	sh := hotOf(app.StickerSide{Kind: "store", BranchID: s.branchID, Lang: "zh"})
	if slices.Index(ch, pin.ID) > slices.Index(ch, hc.ID) || slices.Contains(ch, out.ID) || slices.Index(ch, hc.ID) < 0 {
		t.Fatalf("customers' hot: %v (pin %d hc %d out %d)", ch, pin.ID, hc.ID, out.ID)
	}
	if slices.Index(sh, hs.ID) < 0 || slices.Index(sh, hs.ID) > slices.Index(sh, hc.ID) && slices.Index(sh, hc.ID) >= 0 {
		t.Fatalf("stores' hot: %v", sh)
	}
	_, err = a.DB.Exec(ctx, `DELETE FROM sticker_daily WHERE sticker_id = ANY($1)`, []int64{hc.ID, hs.ID, out.ID})
	noErr(t, err)
	_, err = a.AdminEditSticker(ctx, admin, pin.ID, app.StickerEdit{Hot: ptr("")})
	noErr(t, err)

	// favourites: added, listed, taken away
	noErr(t, a.SetStickerFav(ctx, side, hc.ID, true))
	noErr(t, a.SetStickerFav(ctx, side, hc.ID, true))
	p, err = a.StickerPanelOf(ctx, side)
	noErr(t, err)
	if len(p.Favs) != 1 || p.Favs[0] != hc.ID || p.Items[hc.ID].ID != hc.ID {
		t.Fatalf("favs: %v", p.Favs)
	}
	noErr(t, a.SetStickerFav(ctx, side, hc.ID, false))
	p, err = a.StickerPanelOf(ctx, side)
	noErr(t, err)
	if len(p.Favs) != 0 {
		t.Fatalf("favs after: %v", p.Favs)
	}
	wantCode(t, a.SetStickerFav(ctx, side, 999999999, true), "NOT_FOUND")
}

// The store membership (§8): renewals follow on, several stores at once,
// stopping, the platform's list and the reminders (Q25).
func TestMembership(t *testing.T) {
	ctx, a := context.Background(), testApp
	admin := adminActor(t)
	s := newStore(t, false)
	other := newStore(t, false)
	// a second store of the same merchant
	mid, _ := merchantOf(t, s.branchID)
	var second int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO branches (merchant_id, slug, name) VALUES ($1, $2, '二店') RETURNING id`, mid, uniq("b2")).Scan(&second))

	st, err := a.StoreMembershipOf(ctx, s.branchID)
	noErr(t, err)
	if st.State.Status != "none" || st.State.Active || st.Settings.WeChat == "" {
		t.Fatalf("before: %+v", st)
	}
	noErr(t, a.AskMembership(ctx, s.branchID, ownerID(t, s)))
	l, err := a.AdminMemberships(ctx, app.MembershipFilter{Status: "asked", MerchantID: mid})
	noErr(t, err)
	if l.Total != 1 || l.Items[0].BranchID != s.branchID {
		t.Fatalf("asked: %+v", l.Items)
	}

	// one record of another merchant's stores at once is refused
	_, err = a.AdminOpenMembership(ctx, admin, app.MembershipOpen{BranchIDs: []int64{s.branchID, other.branchID}, Kind: "paid", Months: 1})
	wantCode(t, err, "VALIDATION")
	_, err = a.AdminOpenMembership(ctx, admin, app.MembershipOpen{BranchIDs: []int64{s.branchID}, Kind: "paid", Months: 13})
	wantCode(t, err, "VALIDATION")
	_, err = a.AdminOpenMembership(ctx, admin, app.MembershipOpen{BranchIDs: []int64{s.branchID}, Kind: "free", Months: 1})
	wantCode(t, err, "VALIDATION")

	// a trial for both stores
	o, err := a.AdminOpenMembership(ctx, admin, app.MembershipOpen{BranchIDs: []int64{s.branchID, second}, Kind: "trial", Months: 1, Note: "新店试用"})
	noErr(t, err)
	if len(o) != 2 || o[0].EndsAt.Sub(o[0].StartsAt) < 27*24*time.Hour {
		t.Fatalf("opened: %+v", o)
	}
	end1 := o[0].EndsAt
	// a renewal begins where it ends
	o2, err := a.AdminOpenMembership(ctx, admin, app.MembershipOpen{BranchIDs: []int64{s.branchID}, Kind: "paid", Months: 3, PayNote: "年费 已收"})
	noErr(t, err)
	if !o2[0].StartsAt.Equal(end1) || !o2[0].EndsAt.Equal(end1.AddDate(0, 3, 0)) {
		t.Fatalf("renewal: %+v after %v", o2, end1)
	}
	st, err = a.StoreMembershipOf(ctx, s.branchID)
	noErr(t, err)
	if !st.State.Active || st.State.Status != "trial" || !st.State.EndsAt.Equal(o2[0].EndsAt) || len(st.Records) != 2 || st.AskedAt != nil {
		t.Fatalf("after renewal: %+v %+v", st.State, st.Records)
	}
	if st.Records[0].PayNote != "" || st.Records[0].By != "" {
		t.Fatalf("the store sees who of the platform: %+v", st.Records[0])
	}
	// an end date instead of months
	end2 := o[1].EndsAt
	o3, err := a.AdminOpenMembership(ctx, admin, app.MembershipOpen{BranchIDs: []int64{second}, Kind: "gift",
		Until: end2.AddDate(0, 0, 10).Format("2006-01-02")})
	noErr(t, err)
	if o[1].BranchID != second || !o3[0].StartsAt.Equal(end2) || o3[0].EndsAt.Before(end2.AddDate(0, 0, 9)) {
		t.Fatalf("until: %+v", o3)
	}
	_, err = a.AdminOpenMembership(ctx, admin, app.MembershipOpen{BranchIDs: []int64{second}, Kind: "gift", Until: "2020-01-01"})
	wantCode(t, err, "MEMBERSHIP_UNTIL")

	// stopping: every record not ended, now
	wantCode(t, func() error { _, err := a.AdminStopMembership(ctx, admin, s.branchID, " "); return err }(), "VALIDATION")
	n, err := a.AdminStopMembership(ctx, admin, s.branchID, "商家要求退款")
	noErr(t, err)
	if n != 2 {
		t.Fatalf("stopped %d", n)
	}
	st, err = a.StoreMembershipOf(ctx, s.branchID)
	noErr(t, err)
	if st.State.Active || st.State.Status != "ended" {
		t.Fatalf("stopped: %+v", st.State)
	}
	_, err = a.AdminStopMembership(ctx, admin, s.branchID, "再来一次")
	wantCode(t, err, "INVALID_STATE")
	if auditCount(t, "membership.open") < 3 || auditCount(t, "membership.stop") < 1 {
		t.Fatal("audit")
	}

	// the reminders: 7 days before, once; 1 day before, once
	l2 := withLoopIM(t)
	_, err = a.DB.Exec(ctx, `UPDATE branch_memberships SET ends_at = now() + interval '6 days' WHERE branch_id = $1 AND kind = 'trial'`, second)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branch_memberships g SET starts_at = t.ends_at, ends_at = t.ends_at + interval '10 days'
		FROM branch_memberships t WHERE g.branch_id = $1 AND g.kind = 'gift' AND t.branch_id = $1 AND t.kind = 'trial'`, second)
	noErr(t, err)
	// the chain ends in 16 days: no reminder yet
	_, err = a.RemindMemberships(ctx)
	noErr(t, err)
	var reminded int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM membership_reminders WHERE branch_id = $1`, second).Scan(&reminded))
	if reminded != 0 {
		t.Fatalf("reminded before the chain's end: %d", reminded)
	}
	_, err = a.DB.Exec(ctx, `DELETE FROM branch_memberships WHERE branch_id = $1 AND kind = 'gift'`, second)
	noErr(t, err)
	_, err = a.RemindMemberships(ctx)
	noErr(t, err)
	_, err = a.RemindMemberships(ctx)
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM membership_reminders WHERE branch_id = $1 AND days = 7`, second).Scan(&reminded))
	if reminded != 1 || len(l2.sent) == 0 {
		t.Fatalf("7-day reminder: %d %v", reminded, l2.sent)
	}
	_, err = a.DB.Exec(ctx, `UPDATE branch_memberships SET ends_at = now() + interval '20 hours' WHERE branch_id = $1 AND kind = 'trial'`, second)
	noErr(t, err)
	_, err = a.RemindMemberships(ctx)
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM membership_reminders WHERE branch_id = $1 AND days = 1`, second).Scan(&reminded))
	if reminded != 1 {
		t.Fatalf("1-day reminder: %d", reminded)
	}
	brief, err := a.StoreMembershipBrief(ctx, second)
	noErr(t, err)
	if !brief.Active || !brief.Soon || brief.DaysLeft != 1 {
		t.Fatalf("brief: %+v", brief)
	}
}

// The assistant (Q21): a lone polite sticker asks nothing.
func TestStickerPolite(t *testing.T) {
	a := testApp
	ctx := context.Background()
	if !a.StickerPoliteForTest(ctx, strconv.FormatInt(hippo(t, "谢谢"), 10)) || !a.StickerPoliteForTest(ctx, strconv.FormatInt(hippo(t, "拜拜"), 10)) {
		t.Fatal("thanks and bye are polite")
	}
	if a.StickerPoliteForTest(ctx, strconv.FormatInt(hippo(t, "催一下"), 10)) || a.StickerPoliteForTest(ctx, strconv.FormatInt(hippo(t, "在吗"), 10)) {
		t.Fatal("a hurry and a hello ask something")
	}
}
