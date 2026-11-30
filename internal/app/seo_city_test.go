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
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// cityStore puts a store in the place, open and listed, of a kind of store.
func cityStore(t *testing.T, p plazaPlace, kind string) *store {
	t.Helper()
	s := newStore(t, true)
	p.in(t, s, 0)
	ctx := context.Background()
	_, err := testApp.DB.Exec(ctx, `UPDATE branches SET district='Poblacion', address='1 Rizal St', opened_at=now() - interval '90 days',
		created_at=now() - interval '90 days' WHERE id=$1`, s.branchID)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `INSERT INTO branch_categories (branch_id, category_id) SELECT $1, id FROM store_categories WHERE code=$2`, s.branchID, kind)
	noErr(t, err)
	return s
}

func citySlug(t *testing.T, s *store) (int64, string) {
	t.Helper()
	id := plazaOf(t, s)
	var slug string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT slug FROM plazas WHERE id=$1`, id).Scan(&slug))
	return id, slug
}

func pageAt(t *testing.T, a *app.App, uri string) *app.PageHead {
	t.Helper()
	h, err := a.PageHead(context.Background(), "https://order.test", "order.test", uri, "zh")
	noErr(t, err)
	if h == nil {
		t.Fatalf("%s: not a public page", uri)
	}
	return h
}

// A city's pages (docs/SEO_DESIGN.md §8): listed once it has three open
// stores, a kind of store once it has three; old addresses lead to new
// ones; the store's page and the mall's home link to the city.
func TestSEOCityPages(t *testing.T) {
	ctx := context.Background()
	a := seoApp(t)
	p := newPlace(t)
	cc := strings.ToLower(p.cc)
	s1 := cityStore(t, p, "chinese")
	cityStore(t, p, "chinese")
	id, slug := citySlug(t, s1)
	if want := strings.ToLower(p.city); slug != want {
		t.Fatalf("slug %q, want %q", slug, want)
	}
	base := "/mall/" + cc + "/" + slug

	// two stores: shown, not listed
	c, err := a.MallCityPage(ctx, cc, slug, "", 1, "zh")
	noErr(t, err)
	if c.Total != 2 || c.Listed || len(c.Stores) != 2 || c.City == nil || c.City.Name != p.city {
		t.Fatalf("two stores: %+v", c)
	}
	if h := pageAt(t, a, base); h.Status != 200 || h.Robots != "noindex, follow" {
		t.Fatalf("two stores: %d %q", h.Status, h.Robots)
	}
	map3 := func() string {
		doc, ok, err := a.Sitemap(ctx, "order.test", "https://order.test", "/sitemap-mall.xml")
		noErr(t, err)
		if !ok {
			t.Fatal("no mall sitemap")
		}
		return doc
	}
	if strings.Contains(map3(), base) {
		t.Fatal("a city not listed is in the sitemap")
	}

	s3 := cityStore(t, p, "drinks")
	c, err = a.MallCityPage(ctx, cc, slug, "", 1, "zh")
	noErr(t, err)
	if c.Total != 3 || !c.Listed || c.Path != base {
		t.Fatalf("three stores: %+v", c)
	}
	kinds := map[string]app.CityCat{}
	for _, k := range c.Cats {
		kinds[k.Code] = k
	}
	if kinds["chinese"].N != 2 || kinds["chinese"].Listed || kinds["drinks"].N != 1 || kinds["chinese"].Path != base+"/chinese" {
		t.Fatalf("kinds: %+v", c.Cats)
	}
	if !strings.Contains(c.Intro, "3 家店") || !strings.Contains(c.Intro, "Poblacion") || c.H1 != p.city+"外卖和自取" {
		t.Fatalf("words: %q %q", c.H1, c.Intro)
	}
	h := pageAt(t, a, base)
	if h.Status != 200 || h.Robots != "" || h.Canonical != "https://order.test"+base || h.Title != p.city+"外卖和自取 - 河马点餐" {
		t.Fatalf("city page: %d %q %q %q", h.Status, h.Robots, h.Canonical, h.Title)
	}
	if len(h.Alternates) == 0 || h.Alternates[len(h.Alternates)-1].URL != "https://order.test"+base {
		t.Fatalf("alternates: %+v", h.Alternates)
	}
	ld := pageLD(t, h)
	graph := ld["@graph"].([]any)
	page := graph[0].(map[string]any)
	list := page["mainEntity"].(map[string]any)
	if page["@type"] != "CollectionPage" || list["numberOfItems"] != float64(3) || len(list["itemListElement"].([]any)) != 3 {
		t.Fatalf("structured data: %v", page)
	}
	if graph[1].(map[string]any)["@type"] != "BreadcrumbList" {
		t.Fatalf("breadcrumbs: %v", graph[1])
	}
	for _, want := range []string{`href="/mall/` + cc + `/` + slug + `/chinese"`, "能不能送到你家", `href="/mall/` + cc + `"`} {
		if !strings.Contains(h.Body, want) {
			t.Fatalf("first screen lacks %s: %s", want, h.Body)
		}
	}
	if !strings.Contains(map3(), "<loc>https://order.test"+base+"</loc>") || strings.Contains(map3(), base+"/chinese<") {
		t.Fatalf("sitemap: %s", map3())
	}

	// a kind with two stores is shown, not listed; with three, listed
	if h := pageAt(t, a, base+"/chinese"); h.Status != 200 || h.Robots != "noindex, follow" {
		t.Fatalf("two of a kind: %d %q", h.Status, h.Robots)
	}
	cityStore(t, p, "chinese")
	if h := pageAt(t, a, base+"/chinese"); h.Status != 200 || h.Robots != "" || !strings.Contains(h.Title, "中餐") {
		t.Fatalf("three of a kind: %d %q %q", h.Status, h.Robots, h.Title)
	}
	if !strings.Contains(map3(), "<loc>https://order.test"+base+"/chinese</loc>") {
		t.Fatal("a listed kind is not in the sitemap")
	}
	// no such kind, city or page
	for _, u := range []string{base + "/nosuch", "/mall/" + cc + "/nosuch", base + "?page=2", base + "?page=x"} {
		if h := pageAt(t, a, u); h.Status != 404 {
			t.Fatalf("%s: %d", u, h.Status)
		}
	}
	// a kind none of its stores are: shown empty, not listed
	if h := pageAt(t, a, base+"/dessert"); h.Status != 200 || h.Robots != "noindex, follow" || !strings.Contains(h.Body, "这里暂时还没有店") {
		t.Fatalf("empty kind: %d %q", h.Status, h.Robots)
	}
	// the country lists its cities
	if h := pageAt(t, a, "/mall/"+cc); h.Status != 200 || h.Robots != "" || !strings.Contains(h.Body, `href="`+base+`"`) {
		t.Fatalf("country: %d %q %s", h.Status, h.Robots, h.Body)
	}
	// in Thai: the city's own address, its links in Thai
	if h := pageAt(t, a, "/th"+base); h.Status != 200 || h.Canonical != "https://order.test/th"+base || !strings.Contains(h.Body, `href="/th`+base+`/chinese"`) {
		t.Fatalf("th: %d %q", h.Status, h.Canonical)
	}

	// the store's page sits in its city; the mall's home links to it
	if h := pageAt(t, a, "/mall/s/"+s3.slug); !strings.Contains(h.Body, `href="`+base+`"`) {
		t.Fatalf("store page has no city: %s", h.Body)
	}
	if h := pageAt(t, a, "/"); !strings.Contains(h.Body, `href="`+base+`"`) {
		t.Fatalf("mall home has no city: %s", h.Body)
	}
	// the same for the app
	if c.Texts["region_note"] == "" || c.Texts["mall"] != "商城" {
		t.Fatalf("texts: %v", c.Texts)
	}

	// a new address: the old one leads there, with its kind and language
	noErr(t, a.SavePlaza(ctx, adminActor(t), id, app.PlazaIn{Name: p.city, Open: "auto", Slug: "new-" + slug}))
	for from, to := range map[string]string{base: "/mall/" + cc + "/new-" + slug, "/th" + base + "/chinese": "/th/mall/" + cc + "/new-" + slug + "/chinese"} {
		if h := pageAt(t, a, from); h.Status != 301 || h.Location != to {
			t.Fatalf("%s: %d %q, want %s", from, h.Status, h.Location, to)
		}
	}
	c, err = a.MallCityPage(ctx, cc, slug, "", 1, "zh")
	noErr(t, err)
	if c.Moved != "/mall/"+cc+"/new-"+slug {
		t.Fatalf("moved: %+v", c)
	}
	// taken back, it is the city's own again
	noErr(t, a.SavePlaza(ctx, adminActor(t), id, app.PlazaIn{Name: p.city, Open: "auto", Slug: slug}))
	if h := pageAt(t, a, base); h.Status != 200 {
		t.Fatalf("taken back: %d", h.Status)
	}
	if err := a.SavePlaza(ctx, adminActor(t), id, app.PlazaIn{Name: p.city, Open: "auto", Slug: "Not A Slug"}); err == nil {
		t.Fatal("a bad address was saved")
	}

	// another city merged into this one: its address leads here
	q := plazaPlace{cc: p.cc, city: uniq("Other"), lat: p.lat + 3, lng: p.lng}
	o := cityStore(t, q, "drinks")
	oid, oslug := citySlug(t, o)
	noErr(t, a.MergePlazas(ctx, adminActor(t), id, []int64{oid}))
	if h := pageAt(t, a, "/mall/"+cc+"/"+oslug); h.Status != 301 || h.Location != base {
		t.Fatalf("merged: %d %q", h.Status, h.Location)
	}
	if err := a.SavePlaza(ctx, adminActor(t), id, app.PlazaIn{Name: p.city, Open: "auto", Slug: oslug}); err == nil {
		// it was another city's: taking it is fine only for the city it leads to
		if h := pageAt(t, a, "/mall/"+cc+"/"+oslug); h.Status != 200 {
			t.Fatalf("own merged address: %d", h.Status)
		}
		noErr(t, a.SavePlaza(ctx, adminActor(t), id, app.PlazaIn{Name: p.city, Open: "auto", Slug: slug}))
	}

	// closed by the platform: shown, not listed
	noErr(t, a.SavePlaza(ctx, adminActor(t), id, app.PlazaIn{Name: p.city, Open: "off"}))
	if h := pageAt(t, a, base); h.Status != 200 || h.Robots != "noindex, follow" {
		t.Fatalf("closed: %d %q", h.Status, h.Robots)
	}
	if strings.Contains(map3(), base) {
		t.Fatal("a closed city is in the sitemap")
	}
	noErr(t, a.SavePlaza(ctx, adminActor(t), id, app.PlazaIn{Name: p.city, Open: "auto"}))

	// the threshold is the platform's
	r, err := a.SEOStatus(ctx, "https://order.test")
	noErr(t, err)
	rules := r.Rules
	t.Cleanup(func() {
		rules.CityStores = 3
		_, _ = a.SaveSEORules(context.Background(), adminActor(t), rules)
	})
	rules.CityStores = 6
	_, err = a.SaveSEORules(ctx, adminActor(t), rules)
	noErr(t, err)
	if h := pageAt(t, a, base); h.Robots != "noindex, follow" {
		t.Fatalf("six needed: %q", h.Robots)
	}
	rules.CityStores = 0
	if _, err := a.SaveSEORules(ctx, adminActor(t), rules); err == nil {
		t.Fatal("a threshold of 0 was saved")
	}
}

// A city's jobs (§8.9): listed with three open jobs; a job's page sits in
// its city and kind and links to the others like it.
func TestSEOCityJobs(t *testing.T) {
	ctx := context.Background()
	channelRules(t, nil)
	a := seoApp(t)
	p := newPlace(t)
	cc := strings.ToLower(p.cc)
	var stores []*store
	for _, k := range []string{"chinese", "chinese", "drinks"} {
		stores = append(stores, cityStore(t, p, k))
	}
	_, slug := citySlug(t, stores[0])
	base := "/jobs/" + cc + "/" + slug
	j1 := postJob(t, stores[0], waiterJob())
	j2 := postJob(t, stores[1], waiterJob())
	cook := waiterJob()
	cook.Category, cook.Title = "cook", "厨师"
	postJob(t, stores[2], cook)

	c, err := a.JobsCityPage(ctx, cc, slug, "", 1, "zh")
	noErr(t, err)
	if c.Total != 3 || !c.Listed || len(c.Jobs) != 3 || c.H1 != p.city+"餐厅招聘" {
		t.Fatalf("jobs: %+v", c)
	}
	h := pageAt(t, a, base)
	if h.Status != 200 || h.Robots != "" || !strings.Contains(h.Body, fmt.Sprintf(`href="/jobs/%d"`, j1.ID)) {
		t.Fatalf("jobs page: %d %q", h.Status, h.Robots)
	}
	// two waiters: shown, not listed
	if h := pageAt(t, a, base+"/waiter"); h.Status != 200 || h.Robots != "noindex, follow" || !strings.Contains(h.Title, "服务员") {
		t.Fatalf("waiters: %d %q %q", h.Status, h.Robots, h.Title)
	}
	if h := pageAt(t, a, base+"/pilot"); h.Status != 404 {
		t.Fatalf("no such kind: %d", h.Status)
	}
	// the job: in the city, with the other waiter
	h = pageAt(t, a, fmt.Sprintf("/jobs/%d", j1.ID))
	for _, want := range []string{`href="` + base + `"`, fmt.Sprintf(`href="/jobs/%d"`, j2.ID), p.city + "的其他服务员职位"} {
		if !strings.Contains(h.Body, want) {
			t.Fatalf("job page lacks %s: %s", want, h.Body)
		}
	}
	// the channel links to the city
	if h := pageAt(t, a, "/jobs"); !strings.Contains(h.Body, `href="`+base+`"`) {
		t.Fatalf("channel: %s", h.Body)
	}
	doc, ok, err := a.Sitemap(ctx, "order.test", "https://order.test", "/sitemap-jobs.xml")
	noErr(t, err)
	if !ok || !strings.Contains(doc, "<loc>https://order.test"+base+"</loc>") || !strings.Contains(doc, fmt.Sprintf("/jobs/%d</loc><lastmod>", j1.ID)) {
		t.Fatalf("jobs sitemap: %s", doc)
	}
	if strings.Contains(doc, base+"/waiter<") {
		t.Fatal("a kind with two jobs is in the sitemap")
	}
	// closed: gone from the city
	_, err = a.DB.Exec(ctx, `UPDATE hire_posts SET phase='closed' WHERE id=$1`, j2.ID)
	noErr(t, err)
	c, err = a.JobsCityPage(ctx, cc, slug, "", 1, "zh")
	noErr(t, err)
	if c.Total != 2 || c.Listed {
		t.Fatalf("after closing: %d %v", c.Total, c.Listed)
	}
}

// What changed is told to search engines (§9.3, §9.4): store pages and
// jobs to IndexNow, a request per host with the key; jobs to Google.
func TestSEONotify(t *testing.T) {
	ctx := context.Background()
	channelRules(t, nil)
	a := seoApp(t)
	var mu sync.Mutex
	var got []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var v map[string]any
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &v)
		mu.Lock()
		got = append(got, v)
		mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	old := app.IndexNowURL
	app.IndexNowURL = srv.URL
	t.Cleanup(func() { app.IndexNowURL = old })

	// the first run only starts the count
	_, err := a.DB.Exec(ctx, `DELETE FROM seo_notify_state`)
	noErr(t, err)
	_, err = a.SEONotify(ctx)
	noErr(t, err)
	if len(got) != 0 {
		t.Fatalf("first run told: %v", got)
	}
	p := newPlace(t)
	s := cityStore(t, p, "chinese")
	job := postJob(t, s, waiterJob())
	_, err = a.DB.Exec(ctx, `UPDATE branches SET intro='新的介绍' WHERE id=$1`, s.branchID)
	noErr(t, err)
	// a minute ago, after the cursor
	_, err = a.DB.Exec(ctx, `UPDATE seo_page_changes SET changed_at = now() - interval '2 minutes' WHERE branch_id=$1`, s.branchID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE hire_posts SET seo_at = now() - interval '2 minutes' WHERE id=$1`, job.ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE seo_notify_state SET cursor_at = now() - interval '3 minutes'`)
	noErr(t, err)
	n, err := a.SEONotify(ctx)
	noErr(t, err)
	if n == 0 {
		t.Fatal("nothing told")
	}
	key := a.IndexNowKey(ctx)
	home, err := a.StoreHome(ctx, mainBrand(t, s.branchID), "https://order.test")
	noErr(t, err)
	seen := map[string]bool{}
	for _, v := range got {
		if v["key"] != key || !strings.HasSuffix(v["keyLocation"].(string), "/"+key+".txt") {
			t.Fatalf("request: %v", v)
		}
		for _, u := range v["urlList"].([]any) {
			if !strings.Contains(u.(string), v["host"].(string)) {
				t.Fatalf("%s told under %s", u, v["host"])
			}
			seen[u.(string)] = true
		}
	}
	if !seen[home] || !seen[fmt.Sprintf("https://order.test/jobs/%d", job.ID)] {
		t.Fatalf("told %v, want %s and the job", seen, home)
	}
	// the same stretch is not told twice
	got = nil
	_, err = a.SEONotify(ctx)
	noErr(t, err)
	for _, v := range got {
		for _, u := range v["urlList"].([]any) {
			if u == home {
				t.Fatal("told twice")
			}
		}
	}
	st, err := a.SEOStatus(ctx, "https://order.test")
	noErr(t, err)
	found := false
	for _, x := range st.Notify {
		if x.Kind == "indexnow" && x.LastAt != nil && time.Since(*x.LastAt) < time.Minute {
			found = true
		}
	}
	if !found || len(st.Log) == 0 {
		t.Fatalf("status: %+v", st.Notify)
	}
}

// Jobs are told to Google's Indexing API as the service account the
// platform saved (§9.4): open ones URL_UPDATED, closed ones URL_DELETED.
func TestSEOGoogleJobs(t *testing.T) {
	ctx := context.Background()
	channelRules(t, nil)
	a := seoApp(t)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	noErr(t, err)
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	var mu sync.Mutex
	var told []map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":3600}`))
		case "/publish":
			var v map[string]string
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &v)
			v["auth"] = r.Header.Get("Authorization")
			mu.Lock()
			told = append(told, v)
			mu.Unlock()
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusAccepted) // IndexNow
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
	if _, err := a.AdminSaveSettings(ctx, adminActor(t), map[string]string{"GOOGLE_INDEXING_ACCOUNT": `{"client_email":"x"}`}); err == nil {
		t.Fatal("a service account without its key was saved")
	}

	p := newPlace(t)
	s := cityStore(t, p, "chinese")
	other := waiterJob()
	other.Category, other.Title = "cook", "厨师"
	open, closed := postJob(t, s, waiterJob()), postJob(t, s, other)
	_, err = a.DB.Exec(ctx, `UPDATE hire_posts SET phase='closed' WHERE id=$1`, closed.ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE hire_posts SET seo_at = now() - interval '2 minutes' WHERE id = ANY($1)`, []int64{open.ID, closed.ID})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO seo_notify_state (kind, cursor_at) VALUES ('google_jobs', now() - interval '3 minutes')
		ON CONFLICT (kind) DO UPDATE SET cursor_at = EXCLUDED.cursor_at`)
	noErr(t, err)
	_, err = a.SEONotify(ctx)
	noErr(t, err)
	want := map[string]string{fmt.Sprintf("https://order.test/jobs/%d", open.ID): "URL_UPDATED", fmt.Sprintf("https://order.test/jobs/%d", closed.ID): "URL_DELETED"}
	for u, action := range want {
		ok := false
		for _, v := range told {
			if v["url"] == u && v["type"] == action && v["auth"] == "Bearer tok" {
				ok = true
			}
		}
		if !ok {
			t.Fatalf("%s %s not told: %v", u, action, told)
		}
	}
}
