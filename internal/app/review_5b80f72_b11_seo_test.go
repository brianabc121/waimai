package app_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, batch 11: search engines and the stores' own domains
// (B28a).

var crumbItem = regexp.MustCompile(`"item":"([^"]*)"`)

// crumbsOK: every step of the page's breadcrumbs is a whole address.
func crumbsOK(t *testing.T, h *app.PageHead) {
	t.Helper()
	items := crumbItem.FindAllStringSubmatch(h.Tags(), -1)
	if len(items) == 0 {
		t.Fatalf("no breadcrumbs in %s", h.Tags())
	}
	for _, m := range items {
		if !strings.HasPrefix(m[1], "https://order.test/") {
			t.Fatalf("breadcrumb %q in %s", m[1], h.Tags())
		}
	}
}

// B28a-1: on a page addressed without a language (the canonical one), the
// breadcrumbs of a listing and of a city's plaza keep the "/" after the
// mall's address.
func TestReviewB11BreadcrumbsNoLang(t *testing.T) {
	a := seoApp(t)
	m := newMarket(t)
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.New.Posts = 0, 0, 20 })
	l := m.list(t, m.seller(t), "旧沙发")
	crumbsOK(t, pageAt(t, a, fmt.Sprintf("/market/%d", l.ID)))
	crumbsOK(t, pageAt(t, a, fmt.Sprintf("/en/market/%d", l.ID)))
	for range 2 {
		m.p.in(t, newStore(t, false), 0.01)
	}
	m.p.mode(t, "open", "")
	_, slug := citySlug(t, m.s)
	crumbsOK(t, pageAt(t, a, "/plaza/"+strings.ToLower(m.p.cc)+"/"+slug))
}

// B28a-2: a host that refuses IndexNow for good (a store's own address
// without the key's file) does not keep the mall's addresses waiting: the
// cursor moves past, the refusal is on the platform's page, and nothing is
// told twice.
func TestReviewB11IndexNowOneHostRefuses(t *testing.T) {
	ctx := context.Background()
	channelRules(t, nil)
	a := seoApp(t)
	var mu sync.Mutex
	told := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var v struct {
			Host string   `json:"host"`
			URLs []string `json:"urlList"`
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &v)
		if v.Host != "order.test" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("key not found"))
			return
		}
		mu.Lock()
		for _, u := range v.URLs {
			told[u]++
		}
		mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	old := app.IndexNowURL
	app.IndexNowURL = srv.URL
	t.Cleanup(func() { app.IndexNowURL = old })

	s := cityStore(t, newPlace(t), "chinese")
	job := postJob(t, s, waiterJob())
	_, err := a.DB.Exec(ctx, `UPDATE branches SET intro='新的介绍' WHERE id=$1`, s.branchID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE seo_page_changes SET changed_at = now() - interval '2 minutes' WHERE branch_id=$1`, s.branchID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE hire_posts SET seo_at = now() - interval '2 minutes' WHERE id=$1`, job.ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO seo_notify_state (kind, cursor_at) VALUES ('indexnow', now() - interval '3 minutes')
		ON CONFLICT (kind) DO UPDATE SET cursor_at = EXCLUDED.cursor_at, cursor_id = EXCLUDED.cursor_id`)
	noErr(t, err)
	_, err = a.SEONotify(ctx)
	noErr(t, err)
	var moved bool
	var lastErr string
	noErr(t, a.DB.QueryRow(ctx, `SELECT cursor_at > now() - interval '2 minutes', last_error FROM seo_notify_state WHERE kind='indexnow'`).
		Scan(&moved, &lastErr))
	if !moved || !strings.Contains(lastErr, "403") {
		t.Fatalf("after a refusal: cursor moved %v, last error %q", moved, lastErr)
	}
	_, err = a.SEONotify(ctx)
	noErr(t, err)
	if u := fmt.Sprintf("https://order.test/jobs/%d", job.ID); told[u] != 1 {
		t.Fatalf("%s told %d times", u, told[u])
	}
}

// B28a-3: a job Google refuses for good does not stop the ones after it.
func TestReviewB11GoogleJobsRefusedGoOn(t *testing.T) {
	ctx := context.Background()
	channelRules(t, nil)
	a := seoApp(t)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	noErr(t, err)
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	s := cityStore(t, newPlace(t), "chinese")
	bad, good := postJob(t, s, waiterJob()), func() *app.SavedJob {
		in := waiterJob()
		in.Category, in.Title = "cook", "厨师"
		return postJob(t, s, in)
	}()
	badURL, goodURL := fmt.Sprintf("https://order.test/jobs/%d", bad.ID), fmt.Sprintf("https://order.test/jobs/%d", good.ID)
	var mu sync.Mutex
	google := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":3600}`))
		case "/publish":
			var v map[string]string
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &v)
			if v["url"] == badURL {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"Permission denied. Failed to verify the URL ownership."}`))
				return
			}
			mu.Lock()
			google[v["url"]]++
			mu.Unlock()
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusAccepted)
		}
	}))
	defer srv.Close()
	oldNow, oldIdx := app.IndexNowURL, app.IndexingURL
	app.IndexNowURL, app.IndexingURL = srv.URL+"/indexnow", srv.URL+"/publish"
	t.Cleanup(func() { app.IndexNowURL, app.IndexingURL = oldNow, oldIdx })
	acct, _ := json.Marshal(map[string]string{"type": "service_account", "client_email": "seo@test.iam.gserviceaccount.com",
		"private_key": pemKey, "token_uri": srv.URL + "/token"})
	_, err = a.AdminSaveSettings(ctx, adminActor(t), map[string]string{"GOOGLE_INDEXING_ACCOUNT": string(acct)})
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = a.AdminSaveSettings(context.Background(), adminActor(t), map[string]string{"GOOGLE_INDEXING_ACCOUNT": ""})
	})
	// the refused one first
	_, err = a.DB.Exec(ctx, `UPDATE hire_posts SET seo_at = now() - interval '2 minutes' - CASE WHEN id=$1 THEN interval '1 second' ELSE interval '0' END
		WHERE id = ANY($2)`, bad.ID, []int64{bad.ID, good.ID})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO seo_notify_state (kind, cursor_at) VALUES ('google_jobs', now() - interval '3 minutes')
		ON CONFLICT (kind) DO UPDATE SET cursor_at = EXCLUDED.cursor_at, cursor_id = EXCLUDED.cursor_id`)
	noErr(t, err)
	_, err = a.SEONotify(ctx)
	noErr(t, err)
	if google[goodURL] != 1 {
		t.Fatalf("the job after the refused one told %d times: %v", google[goodURL], google)
	}
	var lastErr string
	noErr(t, a.DB.QueryRow(ctx, `SELECT last_error FROM seo_notify_state WHERE kind='google_jobs'`).Scan(&lastErr))
	if !strings.Contains(lastErr, "400") {
		t.Fatalf("the refusal is not on the page: %q", lastErr)
	}
}

// B28a-4, B28a-6, B28a-8: a store's own domain the platform put to use by
// hand (a bare domain, which can have no CNAME) stays in use; a request
// withdrawn while the platform saves it is not found (and no audit says it
// was changed); with its main brand switched off, the store's own site is
// gone, as its page in the mall is.
func TestReviewB11OwnDomainByHand(t *testing.T) {
	ctx := context.Background()
	a := seoApp(t)
	s := newStore(t, true)
	admin := adminActor(t)
	own := word("shop") + ".example.test"
	d, err := a.AddDomain(ctx, s.branchID, app.DomainInput{Kind: "own", Domain: own})
	noErr(t, err)
	up, err := a.AdminUpdateDomain(ctx, admin, d.ID, app.AdminDomainInput{Status: "active"})
	noErr(t, err)
	if up.Status != "active" {
		t.Fatalf("put to use: %+v", up)
	}
	a.LookupCNAME = func(_ context.Context, host string) (string, error) { return host + ".", nil }
	_, err = a.DB.Exec(ctx, `UPDATE branch_domains SET checked_at = now() - interval '2 hours' WHERE id=$1`, d.ID)
	noErr(t, err)
	_, err = a.CheckDomains(ctx)
	noErr(t, err)
	site, err := a.SiteFor(ctx, own)
	noErr(t, err)
	if site.Mode != app.SiteWeb || site.Store == nil || site.Store.Slug != s.slug {
		t.Fatalf("the domain put to use by hand was taken out: %+v", site)
	}
	if ok, _ := a.TLSAllowed(ctx, own); !ok {
		t.Fatal("no certificate for the domain put to use by hand")
	}

	// the main brand switched off: gone on its own site too
	if h, err := a.PageHead(ctx, "https://"+own, own, "/", "zh"); err != nil || h.Status != 200 {
		t.Fatalf("the own site: %+v %v", h, err)
	}
	_, err = a.DB.Exec(ctx, `UPDATE brands SET status='disabled' WHERE branch_id=$1 AND is_main`, s.branchID)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE brands SET status='active' WHERE branch_id=$1 AND is_main`, s.branchID)
	})
	h, err := a.PageHead(ctx, "https://"+own, own, "/", "zh")
	noErr(t, err)
	if h.Status != http.StatusGone {
		t.Fatalf("the own site of a brand switched off: %d", h.Status)
	}

	// withdrawn while the platform saves it: the save finds nothing
	req, err := a.AddDomain(ctx, s.branchID, app.DomainInput{Kind: "buy", Candidates: word("ypx") + ".test"})
	noErr(t, err)
	fn := fmt.Sprintf("b11_gone_%d", req.ID)
	_, err = a.DB.Exec(ctx, `CREATE FUNCTION `+fn+`() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NULL; END $$`)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, fmt.Sprintf(`CREATE TRIGGER %s BEFORE UPDATE ON branch_domains FOR EACH ROW WHEN (OLD.id = %d) EXECUTE FUNCTION %s()`,
		fn, req.ID, fn))
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `DROP TRIGGER IF EXISTS `+fn+` ON branch_domains`)
		_, _ = a.DB.Exec(context.Background(), `DROP FUNCTION IF EXISTS `+fn+`()`)
	})
	_, err = a.AdminUpdateDomain(ctx, admin, req.ID, app.AdminDomainInput{Status: "quoted", AdminNote: "30 a year"})
	wantCode(t, err, "NOT_FOUND")
	var audits int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM admin_audit_logs WHERE action='domain.update' AND target_id=$1`, req.ID).Scan(&audits))
	if audits != 0 {
		t.Fatalf("%d audits of a change that did not happen", audits)
	}
}

// B28a-6: a domain gone between its adding and its reading back is not
// found, not a crash.
func TestReviewB11DomainGoneOnAdd(t *testing.T) {
	ctx := context.Background()
	a := seoApp(t)
	s := newStore(t, false)
	own := word("gone") + ".example.test"
	fn := "b11_add_" + strings.ReplaceAll(strings.TrimSuffix(own, ".example.test"), "-", "_")
	_, err := a.DB.Exec(ctx, `CREATE FUNCTION `+fn+`() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN DELETE FROM branch_domains WHERE id = NEW.id; RETURN NULL; END $$`)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, fmt.Sprintf(`CREATE TRIGGER %s AFTER INSERT ON branch_domains FOR EACH ROW WHEN (NEW.domain = '%s') EXECUTE FUNCTION %s()`,
		fn, own, fn))
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `DROP TRIGGER IF EXISTS `+fn+` ON branch_domains`)
		_, _ = a.DB.Exec(context.Background(), `DROP FUNCTION IF EXISTS `+fn+`()`)
	})
	_, err = a.AddDomain(ctx, s.branchID, app.DomainInput{Kind: "own", Domain: own})
	wantCode(t, err, "NOT_FOUND")
}

// B28a-5: a store's posts are given to search engines while its page is:
// the merchant suspended or the brand switched off, its posts are noindex
// and out of the plaza's sitemap.
func TestReviewB11StorePostsFollowTheStore(t *testing.T) {
	ctx := context.Background()
	a := seoApp(t)
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.New.Posts = 0, 0, 20 })
	s := cityStore(t, newPlace(t), "chinese")
	id := storePost(t, s, "本店新品上市，欢迎大家来尝尝 "+word("#"))
	pp := fmt.Sprintf("/p/%d", id)
	in := func() bool {
		t.Helper()
		return strings.Contains(sitemapDoc(t, a, "/sitemap-plaza.xml"), pp+"</loc>")
	}
	if h := pageAt(t, a, pp); h.Status != 200 || h.Robots != "" || !in() {
		t.Fatalf("a store's post: %d %q, in the sitemap %v", h.Status, h.Robots, in())
	}
	_, err := a.DB.Exec(ctx, `UPDATE merchants SET status='suspended' WHERE id=(SELECT merchant_id FROM branches WHERE id=$1)`, s.branchID)
	noErr(t, err)
	if h := pageAt(t, a, pp); h.Robots != "noindex" || in() {
		t.Fatalf("the merchant suspended: %q, in the sitemap %v", h.Robots, in())
	}
	_, err = a.DB.Exec(ctx, `UPDATE merchants SET status='active' WHERE id=(SELECT merchant_id FROM branches WHERE id=$1)`, s.branchID)
	noErr(t, err)
	if h := pageAt(t, a, pp); h.Robots != "" || !in() {
		t.Fatalf("the merchant back: %q, in the sitemap %v", h.Robots, in())
	}
	_, err = a.DB.Exec(ctx, `UPDATE brands SET status='disabled' WHERE branch_id=$1 AND is_main`, s.branchID)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = a.DB.Exec(context.Background(), `UPDATE brands SET status='active' WHERE branch_id=$1 AND is_main`, s.branchID)
	})
	if h := pageAt(t, a, pp); h.Robots != "noindex" || in() {
		t.Fatalf("the brand switched off: %q, in the sitemap %v", h.Robots, in())
	}
}

var sitemapLoc = regexp.MustCompile(`<loc>([^<]*)</loc>`)

// B28a-9: a sitemap of more addresses than it may hold goes on in ?p=2
// and on, each language counted; the index lists the pages; together they
// are the whole.
func TestReviewB11SitemapPages(t *testing.T) {
	ctx := context.Background()
	a := seoApp(t)
	p := newPlace(t)
	for range 3 {
		cityStore(t, p, "chinese")
	}
	whole := sitemapDoc(t, a, "/sitemap-stores.xml")
	total := strings.Count(whole, "<url>")
	if total < 6 {
		t.Fatalf("%d addresses", total)
	}
	max := total / 3
	defer app.SetSitemapMax(max)()
	index := sitemapDoc(t, a, "/sitemap.xml")
	got, urls, pages := map[string]bool{}, 0, 0
	for n := 1; ; n++ {
		path := "/sitemap-stores.xml"
		if n > 1 {
			path += fmt.Sprintf("?p=%d", n)
		}
		if !strings.Contains(index, "<loc>https://order.test"+path+"</loc>") {
			if n == 1 {
				t.Fatalf("the index lacks %s: %s", path, index)
			}
			// the page after the last is not there
			if _, ok, err := a.Sitemap(ctx, "order.test", "https://order.test", path); err != nil || ok {
				t.Fatalf("%s: %v %v", path, ok, err)
			}
			break
		}
		doc := sitemapDoc(t, a, path)
		k := strings.Count(doc, "<url>")
		// one address in all its languages may be more than max on its own
		if k > max+13 {
			t.Fatalf("%s has %d addresses, at most %d", path, k, max)
		}
		urls += k
		pages++
		for _, m := range sitemapLoc.FindAllStringSubmatch(doc, -1) {
			got[m[1]] = true
		}
	}
	want := map[string]bool{}
	for _, m := range sitemapLoc.FindAllStringSubmatch(whole, -1) {
		want[m[1]] = true
	}
	if pages < 2 || urls != total || len(got) != len(want) {
		t.Fatalf("%d pages, %d addresses of %d, %d distinct of %d", pages, urls, total, len(got), len(want))
	}
	for u := range want {
		if !got[u] {
			t.Fatalf("%s on no page", u)
		}
	}
}

// b11Chain is 一品湘 with two outlets in one city, 马卡蒂 (its main brand
// mainT) and BGC (sID), as in TestChainBrandKeptAndFound.
func b11Chain(t *testing.T, a *app.App) (slug string, mainT, sID int64) {
	t.Helper()
	need(t)
	ctx := context.Background()
	c := newChain(t)
	tID, sID := c.branchID, c.b2
	boss := c.scope(t, c.boss)
	p := newPlace(t)
	_, err := a.SaveSettings(ctx, sID, app.SettingsInput{Name: uniq("store"), AcceptTimeoutMinutes: 10, PickupEnabled: true,
		DeliveryEnabled: true, OpenTime: "00:00", CloseTime: "00:00"})
	noErr(t, err)
	for i, id := range []int64{tID, sID} {
		_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code=$2, province='P', city=$3, district=$6, lat=$4, lng=$5,
			opened_at=coalesce(opened_at, now()), mall_listed=true, mall_hidden=false WHERE id=$1`,
			id, p.cc, p.city, p.lat+float64(i)/100, p.lng, []string{"马卡蒂", "BGC"}[i])
		noErr(t, err)
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, tID).Scan(&mainT))
	chainID, err := a.SaveChainBrand(ctx, boss, 0, app.ChainBrandInput{Name: "一品湘", NameEn: "Yi Pin Xiang " + uniq(""), Code: brandCode("K"),
		FromBrandID: mainT, Intro: "湘菜连锁"})
	noErr(t, err)
	_, err = a.OpenChainOutlet(ctx, boss, chainID, app.OutletInput{BranchID: sID, How: "main", Name: "一品湘", Delivery: true, DineIn: true})
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT slug FROM chain_brands WHERE id=$1`, chainID).Scan(&slug))
	return slug, mainT, sID
}

// B28a-10: a head office brand's page in English names its Chinese name too.
func TestReviewB11ChainBrandOtherName(t *testing.T) {
	a := seoApp(t)
	ctx := context.Background()
	slug, _, _ := b11Chain(t, a)
	h, err := a.PageHead(ctx, "https://order.test", "order.test", "/en/mall/b/"+slug, "en")
	noErr(t, err)
	var org map[string]any
	for _, x := range pageLD(t, h)["@graph"].([]any) {
		if m := x.(map[string]any); m["@type"] == "Organization" {
			org = m
		}
	}
	if org == nil || !strings.HasPrefix(fmt.Sprint(org["name"]), "Yi Pin Xiang") || org["alternateName"] != "一品湘" {
		t.Fatalf("the brand in English: %v", org)
	}
}

// B28a-12: an outlet's page points at the brand's page only while that page
// is listed (enough outlets that search engines are given).
func TestReviewB11ChainBrandParent(t *testing.T) {
	a := seoApp(t)
	ctx := context.Background()
	slug, mainT, sID := b11Chain(t, a)
	tHome, err := a.StoreHome(ctx, mainT, "https://order.test")
	noErr(t, err)
	own := strings.TrimSuffix(strings.TrimPrefix(tHome, "https://"), "/")
	ownPage := func() *app.PageHead {
		t.Helper()
		h, err := a.PageHead(ctx, "https://"+own, own, "/", "zh")
		noErr(t, err)
		return h
	}
	if h := ownPage(); !strings.Contains(h.Body, "所属品牌") {
		t.Fatalf("two outlets: no brand on 马卡蒂's page: %s", h.Body)
	}
	// BGC still being got ready: it sells, but the brand's page lists one
	// outlet and is not listed; 马卡蒂's page does not point at it
	_, err = a.DB.Exec(ctx, `UPDATE branches SET opened_at=NULL WHERE id=$1`, sID)
	noErr(t, err)
	if h, err := a.PageHead(ctx, "https://order.test", "order.test", "/mall/b/"+slug, "zh"); err != nil || h.Robots != "noindex, follow" {
		t.Fatalf("one outlet open: %+v %v", h, err)
	}
	h := ownPage()
	if strings.Contains(h.Body, "所属品牌") || strings.Contains(h.Tags(), "parentOrganization") {
		t.Fatalf("one outlet open: 马卡蒂's page still points at the brand: %s", h.Body)
	}
}

// B28a-11: a store whose first promotional item is a video shows the first
// picture after it at the top of its page (and has the browser load it
// first).
func TestReviewB11HeroAfterVideo(t *testing.T) {
	ctx := context.Background()
	a := seoApp(t)
	s := newStore(t, true)
	vid, err := a.AddMedia(ctx, s.branchID, app.Upload{Data: fakeMP4(4000)}, app.MediaInput{})
	noErr(t, err)
	img, err := a.AddMedia(ctx, s.branchID, app.Upload{Data: tinyJPEG}, app.MediaInput{})
	noErr(t, err)
	h := pageAt(t, a, "/mall/s/"+s.slug)
	if h.Preload == "" || !strings.HasSuffix(h.Preload, img.URL) {
		t.Fatalf("the picture at the top: %q, want %s", h.Preload, img.URL)
	}
	// with a cover the slides open with that, and fetch no other picture
	// (docs/PERFORMANCE_DESIGN.md P11)
	vid, err = a.SetMediaPoster(ctx, s.branchID, vid.ID, app.Upload{Data: tinyJPEG})
	noErr(t, err)
	if h = pageAt(t, a, "/mall/s/"+s.slug); !strings.HasSuffix(h.Preload, vid.PosterURL) || strings.Contains(h.Body, img.URL) {
		t.Fatalf("the picture at the top: %q, want %s", h.Preload, vid.PosterURL)
	}
}

// B28a-13: robots.txt keeps out every page PrivatePage calls private, with
// and without the "/" after it, in each language.
func TestReviewB11RobotsPrivate(t *testing.T) {
	ctx := context.Background()
	a := seoApp(t)
	txt, err := a.Robots(ctx, "order.test", "https://order.test")
	noErr(t, err)
	lines := map[string]bool{}
	for _, l := range strings.Split(txt, "\n") {
		lines[l] = true
	}
	for _, x := range []string{"/account", "/chat", "/o", "/t", "/q", "/g", "/groups", "/ticket", "/me", "/plaza/edit"} {
		if !app.PrivatePage(x) || !app.PrivatePage(x+"/1") {
			t.Fatalf("%s is not private", x)
		}
		for _, l := range []string{"", "/th", "/en"} {
			if !lines["Disallow: "+l+x+"$"] || !lines["Disallow: "+l+x+"/"] {
				t.Fatalf("robots.txt lets in %s%s or what is under it: %s", l, x, txt)
			}
		}
	}
	// a public page that starts the same is let in
	for _, x := range []string{"/o", "/t", "/g", "/me"} {
		if lines["Disallow: "+x] {
			t.Fatalf("robots.txt keeps out all of %s*", x)
		}
	}
}

// B28a-14: the platform's page says the server's settings keep the site
// out whether or not the platform's switch is on too.
func TestReviewB11NoIndexEnv(t *testing.T) {
	ctx := context.Background()
	a := seoApp(t)
	seoRulesFor(t, a, func(r *app.SEORules) { r.NoIndex = true })
	for _, x := range []struct {
		env, base string
		want      bool
	}{
		{"true", "https://order.test", true},
		{"", "", true},
		{"", "https://order.test", false},
		{"false", "", false},
	} {
		a.SEONoIndex, a.PublicBaseURL = x.env, x.base
		st, err := a.SEOStatus(ctx, "https://order.test")
		noErr(t, err)
		if !st.NoIndex || st.NoIndexEnv != x.want {
			t.Fatalf("SEO_NOINDEX=%q PUBLIC_BASE_URL=%q with the switch on: noindex %v, by the server %v", x.env, x.base, st.NoIndex, st.NoIndexEnv)
		}
	}
}
