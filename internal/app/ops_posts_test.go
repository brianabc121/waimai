package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The platform's own API, second batch, first half (docs/OPS_API_DESIGN.md
// §8, §13): the sources, posts written as an account, the same thing not
// twice, the key's first ones looked at, and so many a day for an account
// and a city.

// ownSource is the platform's own, there from the start.
func ownSource(t *testing.T) int64 {
	t.Helper()
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT id FROM ops_sources WHERE kind='own'`).Scan(&id))
	return id
}

// licensedSource registers a source with a licence till the day given.
func licensedSource(t *testing.T, until string) *app.OpsSource {
	t.Helper()
	s, err := testApp.AdminSaveOpsSource(context.Background(), opsAdmin(t), 0, app.OpsSourceInput{Name: uniq("商报"), URL: "https://shangbao.example",
		Kind: "licensed", Uses: "full", Credit: "经 菲华商报 授权", LicenseNote: "授权书 2026-12，存在私有存储", ExpiresOn: until})
	noErr(t, err)
	return s
}

func caseSources(t *testing.T, postID int64) []string {
	t.Helper()
	var l []string
	err := testApp.DB.QueryRow(context.Background(), `SELECT sources FROM moderation_cases WHERE target_kind='post' AND target_id=$1
		ORDER BY id DESC LIMIT 1`, postID).Scan(&l)
	if err != nil {
		return nil
	}
	return l
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// Registered once, with what may be done with it; one taken away or whose
// licence ended is not named; the platform hears 14 days before it ends;
// what came from it is put away when it has.
func TestOpsSources(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	admin := opsAdmin(t)
	_, err := a.AdminSaveOpsSource(ctx, admin, 0, app.OpsSourceInput{Name: "某网站", Kind: "own", Uses: "full"})
	wantCode(t, err, "VALIDATION")
	_, err = a.AdminSaveOpsSource(ctx, admin, 0, app.OpsSourceInput{Name: "某报", Kind: "licensed", Uses: "full"})
	wantCode(t, err, "VALIDATION") // a licence says what it is
	_, err = a.AdminSaveOpsSource(ctx, admin, 0, app.OpsSourceInput{Name: "政府网", Kind: "gov", Uses: "pull"})
	wantCode(t, err, "VALIDATION") // pictures fetched from which sites
	gov, err := a.AdminSaveOpsSource(ctx, admin, 0, app.OpsSourceInput{Name: uniq("移民局官网"), Kind: "gov", Uses: "pull",
		Domains: []string{"https://immigration.gov.ph/", "*.immigration.gov.ph", "immigration.gov.ph"}})
	noErr(t, err)
	if len(gov.Domains) != 1 || gov.Domains[0] != "immigration.gov.ph" {
		t.Fatalf("the sites: %v", gov.Domains)
	}

	day := func(d int) string { return time.Now().AddDate(0, 0, d).Format("2006-01-02") }
	lic := licensedSource(t, day(10))
	names := func() map[int64]bool {
		t.Helper()
		l, err := a.OpsSources(ctx, false)
		noErr(t, err)
		m := map[int64]bool{}
		for _, s := range l {
			m[s.ID] = true
			if s.LicenseNote != "" {
				t.Fatalf("a key does not read the licence: %+v", s)
			}
		}
		return m
	}
	if m := names(); !m[lic.ID] || !m[gov.ID] || !m[ownSource(t)] {
		t.Fatalf("the sources a key may name: %v", m)
	}
	_, err = a.AdminOpsSourceOff(ctx, admin, gov.ID, true)
	noErr(t, err)
	if names()[gov.ID] {
		t.Fatal("a source taken away is not named")
	}
	_, err = a.AdminOpsSourceOff(ctx, admin, ownSource(t), true)
	wantCode(t, err, "SOURCE_NOT_FOUND") // the platform's own stays

	// ending within 14 days: the platform hears of it
	_, err = a.OpenAlertsCheck(ctx)
	noErr(t, err)
	al, err := a.AdminOpenAlerts(ctx)
	noErr(t, err)
	told := false
	for _, x := range al.Open {
		if x.Kind == app.AlertOpsSourceEnding {
			told = true
			if !strings.Contains(x.Text(), lic.Name+"（"+day(10)+"）") {
				t.Fatalf("the alert: %+v", x)
			}
		}
	}
	if !told {
		t.Fatalf("no alert of the licence ending: %+v", al.Open)
	}

	// a post from it, then the licence ends: the post is put away
	opsRules(t, func(r *app.OpsRules) { r.CheckDay = 0 })
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	p, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("中秋晚会今晚在马尼拉举行"),
		Source: app.OpsSourceRef{ID: lic.ID, URL: "https://shangbao.example/" + word("p"), By: "记者 王"}})
	noErr(t, err)
	if p.Status != "published" {
		t.Fatalf("out straight away: %+v", p)
	}
	_, err = a.DB.Exec(ctx, `UPDATE ops_sources SET expires_on = current_date - 2 WHERE id=$1`, lic.ID)
	noErr(t, err)
	_, err = a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("另一条"), Source: app.OpsSourceRef{ID: lic.ID}})
	wantCode(t, err, "SOURCE_ENDED")
	n, err := a.RollOpsSources(ctx)
	noErr(t, err)
	if st := postStatus(t, "post", p.ID); n == 0 || st != "removed" {
		t.Fatalf("put away when the licence ended: %d, %s", n, st)
	}
}

// A post as an account goes through the community's checks, is in the
// middle of its city and says where it is from; the key's first of the day
// waits for a person; so many an account and a city a day; the same
// address or words not twice; a ref once; information only in a busy city.
func TestOpsPosts(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, func(r *app.OpsRules) { r.PostDay, r.CheckDay = 3, 1 })
	s, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	one := opsAccount(t, k, plaza, app.OpsAccountIn{})
	two := opsAccount(t, k, plaza, app.OpsAccountIn{})
	own := ownSource(t)
	lic := licensedSource(t, "")

	// the key's first of the day: a person looks first
	first, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: one.ID, Body: fresh("马卡蒂这周六有夜市"), Source: app.OpsSourceRef{ID: own}})
	noErr(t, err)
	if first.Status != "pending" || !first.Check || !contains(caseSources(t, first.ID), "ops_check") {
		t.Fatalf("the first is checked: %+v %v", first, caseSources(t, first.ID))
	}
	_, err = a.OpsCreatePost(ctx, k, app.OpsPostIn{As: one.ID, Body: fresh("没有来源"), Source: app.OpsSourceRef{}})
	wantCode(t, err, "VALIDATION")
	_, err = a.OpsCreatePost(ctx, k, app.OpsPostIn{As: one.ID, Body: fresh("晒一晒"), Topic: "show", Source: app.OpsSourceRef{ID: own}})
	wantCode(t, err, "VALIDATION") // not 晒单

	night := word("night")
	link := "https://www.shangbao.example/2026/" + night + "/?utm_source=fb"
	body := fresh("菲华商报：唐人街新年灯会下周开幕")
	second, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: one.ID, Body: body, AI: true, Ref: "item-" + word("r"),
		Source: app.OpsSourceRef{ID: lic.ID, URL: link, By: "记者 李", Date: time.Now().Format("2006-01-02")}})
	noErr(t, err)
	if second.Status != "published" {
		t.Fatalf("the second is out: %+v", second)
	}
	post, err := a.OpsPostOf(ctx, k, second.ID, 0, "zh")
	noErr(t, err)
	if post.Src == nil || post.Src.Name != "经 菲华商报 授权" || post.Src.URL != link || !post.Src.AI || post.Src.By != "记者 李" {
		t.Fatalf("where it is from: %+v", post.Src)
	}
	if post.AuthorKind != "ops" {
		t.Fatalf("written by an account: %s", post.AuthorKind)
	}
	feed, err := a.OpsFeed(ctx, k, plaza, 0, "latest", 0, "zh")
	noErr(t, err)
	var lat, lng *float64
	noErr(t, a.DB.QueryRow(ctx, `SELECT lat, lng FROM posts WHERE id=$1`, second.ID).Scan(&lat, &lng))
	if c := feed.City.Center; c == nil || lat == nil || *lat != c[0] || *lng != c[1] {
		t.Fatalf("in the middle of the city: %v %v, %v", lat, lng, c)
	}

	// the same ref again: what was written
	again, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: two.ID, Body: fresh("不同的话"), Ref: refOf(t, second.ID),
		Source: app.OpsSourceRef{ID: own}})
	noErr(t, err)
	if !again.Existing || again.ID != second.ID {
		t.Fatalf("a ref once: %+v", again)
	}
	// the same address, as compared, or the same words: refused with which
	_, err = a.OpsCreatePost(ctx, k, app.OpsPostIn{As: two.ID, Body: fresh("另一种说法"),
		Source: app.OpsSourceRef{ID: lic.ID, URL: "http://shangbao.example/2026/" + night}})
	if d := errDetails(t, err, "DUPLICATE"); d["by"] != "url" || d["id"] != second.ID {
		t.Fatalf("the same address: %v", d)
	}
	_, err = a.OpsCreatePost(ctx, k, app.OpsPostIn{As: two.ID, Body: body, Source: app.OpsSourceRef{ID: own}})
	if d := errDetails(t, err, "DUPLICATE"); d["by"] != "text" {
		t.Fatalf("the same words: %v", d)
	}

	// so many an account a day
	_, err = a.OpsCreatePost(ctx, k, app.OpsPostIn{As: one.ID, Body: fresh("第三条"), Source: app.OpsSourceRef{ID: own}})
	noErr(t, err)
	_, err = a.OpsCreatePost(ctx, k, app.OpsPostIn{As: one.ID, Body: fresh("第四条"), Source: app.OpsSourceRef{ID: own}})
	if d := errDetails(t, err, "OPS_LIMIT"); d["limit"] != "account_post_day" {
		t.Fatalf("an account's day: %v", d)
	}
	// and a city's: the city's number while it has few real posts
	opsRules(t, func(r *app.OpsRules) { r.PostDay, r.CityPostDay, r.CheckDay = 3, 3, 0 })
	_, err = a.OpsCreatePost(ctx, k, app.OpsPostIn{As: two.ID, Body: fresh("城市满了吗"), Source: app.OpsSourceRef{ID: own}})
	if d := errDetails(t, err, "OPS_LIMIT"); d["limit"] != "city_post_day" {
		t.Fatalf("a city's day: %v", d)
	}
	today, err := a.OpsCityToday(ctx, plaza)
	noErr(t, err)
	if today.Posts != 3 || today.Cap != 3 || today.InfoOnly {
		t.Fatalf("the city today: %+v", today)
	}
	// a busy city: a share of its real posts, information only
	opsRules(t, func(r *app.OpsRules) { r.CheckDay = 0 })
	_, err = a.DB.Exec(ctx, `UPDATE ops_caps SET real_avg = 150 WHERE plaza_id=$1`, plaza)
	noErr(t, err)
	_, err = a.OpsCreatePost(ctx, k, app.OpsPostIn{As: two.ID, Body: fresh("生活分享"), Source: app.OpsSourceRef{ID: own}})
	wantCode(t, err, "OPS_INFO_ONLY")
	info, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: two.ID, Body: fresh("提醒：周一移民局放假"), Kind: "info", Source: app.OpsSourceRef{ID: own}})
	noErr(t, err)
	if today, _ = a.OpsCityToday(ctx, plaza); today.Cap != 20 || !today.InfoOnly {
		t.Fatalf("150 real a day: %+v", today)
	}

	// changed within the customer's time, checked again; a key that does not reach it does not find it
	ed, err := a.OpsEditPost(ctx, k, info.ID, app.OpsPostPatch{Body: fresh("提醒：周一移民局放假，周二照常")})
	noErr(t, err)
	if ed.Status != "published" {
		t.Fatalf("changed: %+v", ed)
	}
	other, _ := opsKey(t, app.OpsKeyInput{AccountIDs: []int64{one.ID}})
	_, err = a.OpsEditPost(ctx, other, info.ID, app.OpsPostPatch{Body: fresh("改别人的")})
	wantCode(t, err, "POST_NOT_FOUND")
	// taken down: its address may be put in again
	noErr(t, a.OpsDeletePost(ctx, k, second.ID))
	if st := postStatus(t, "post", second.ID); st != "deleted" {
		t.Fatalf("taken down: %s", st)
	}
	_, err = a.DB.Exec(ctx, `UPDATE ops_caps SET real_avg = 0 WHERE plaza_id=$1`, plaza)
	noErr(t, err)
	opsRules(t, func(r *app.OpsRules) { r.CheckDay = 0 })
	_, err = a.OpsCreatePost(ctx, k, app.OpsPostIn{As: two.ID, Body: fresh("灯会重发"), Source: app.OpsSourceRef{ID: lic.ID, URL: link}})
	noErr(t, err)

	// the account stays in its city; its posts are not in the people's numbers
	o, err := a.OpsAccountOf(ctx, k, one.ID)
	noErr(t, err)
	if o.PlazaID != plaza {
		t.Fatalf("the account's city: %d", o.PlazaID)
	}
	_ = s
}

// refOf is the ref a post was written with.
func refOf(t *testing.T, postID int64) string {
	t.Helper()
	var ref string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT ref FROM ops_posts WHERE post_id=$1`, postID).Scan(&ref))
	return ref
}

// One put off till later waits, counts on its own day, and goes through the
// checks when it goes out: the key's first of that day waits for a person.
func TestOpsPostLater(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, func(r *app.OpsRules) { r.CheckDay = 1 })
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	at := time.Now().Add(26 * time.Hour)
	p, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("明天的天气提醒"), Kind: "info", PublishAt: &at,
		Source: app.OpsSourceRef{ID: ownSource(t)}})
	noErr(t, err)
	if p.Status != "scheduled" {
		t.Fatalf("put off: %+v", p)
	}
	var day string
	noErr(t, a.DB.QueryRow(ctx, `SELECT to_char(day, 'YYYY-MM-DD') FROM ops_posts WHERE post_id=$1`, p.ID).Scan(&day))
	if want := at.In(time.FixedZone("PH", 8*3600)).Format("2006-01-02"); day != want {
		t.Fatalf("counts on its own day: %s, want %s", day, want)
	}
	late := time.Now().Add(40 * 24 * time.Hour)
	_, err = a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("太远了"), PublishAt: &late, Source: app.OpsSourceRef{ID: ownSource(t)}})
	wantCode(t, err, "VALIDATION")

	_, err = a.DB.Exec(ctx, `UPDATE posts SET publish_at = now() - interval '1 minute' WHERE id=$1`, p.ID)
	noErr(t, err)
	_, err = a.PublishDuePosts(ctx)
	noErr(t, err)
	if st := postStatus(t, "post", p.ID); st != "pending" || !contains(caseSources(t, p.ID), "ops_check") {
		t.Fatalf("looked at when it goes out: %s %v", st, caseSources(t, p.ID))
	}
}

// What the back office lists, and the platform's numbers it keeps.
func TestOpsPostsAdmin(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, func(r *app.OpsRules) { r.CheckDay = 0 })
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	p, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("后台看得到"), Source: app.OpsSourceRef{ID: ownSource(t)}})
	noErr(t, err)
	l, _, err := a.AdminOpsPosts(ctx, app.OpsPostFilter{AccountID: o.ID})
	noErr(t, err)
	if len(l) != 1 || l[0].ID != p.ID || l[0].Src.Name != "平台自己拍摄" || l[0].Key != k.Name {
		t.Fatalf("the back office's list: %+v", l)
	}
	acts, _, err := a.AdminOpsActions(ctx, app.OpsActionFilter{AccountID: o.ID, Action: "post.create"})
	noErr(t, err)
	if len(acts) != 1 || acts[0].ObjectID != p.ID {
		t.Fatalf("the record: %+v", acts)
	}
	r, err := a.OpsRulesOf(ctx)
	noErr(t, err)
	r.CapShare = 101
	_, err = a.AdminSaveOpsRules(ctx, opsAdmin(t), r)
	wantCode(t, err, "VALIDATION")
}
