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
	"sync"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// L55: jobs changed at the same moment are all told to Google though a run
// tells fewer, and IndexNow is given every address, not the first 10,000
// of a host.
func TestReviewSEOTellsEveryChange(t *testing.T) {
	ctx := context.Background()
	channelRules(t, nil)
	a := seoApp(t)
	defer app.SetSEOBatches(1, 1)()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	noErr(t, err)
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	var mu sync.Mutex
	google, indexNow := map[string]int{}, map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/token":
			_, _ = w.Write([]byte(`{"access_token":"tok","expires_in":3600}`))
		case "/publish":
			var v map[string]string
			_ = json.Unmarshal(b, &v)
			google[v["url"]]++
			_, _ = w.Write([]byte(`{}`))
		default:
			var v struct {
				URLs []string `json:"urlList"`
			}
			_ = json.Unmarshal(b, &v)
			if len(v.URLs) > 1 {
				t.Errorf("%d addresses in a request", len(v.URLs))
			}
			for _, u := range v.URLs {
				indexNow[u]++
			}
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

	s := cityStore(t, newPlace(t), "chinese")
	var ids []int64
	for i, c := range []string{"waiter", "cook", "cashier"} {
		in := waiterJob()
		in.Category, in.Title = c, fmt.Sprintf("岗位%d", i)
		ids = append(ids, postJob(t, s, in).ID)
	}
	// one statement: the same moment
	_, err = a.DB.Exec(ctx, `UPDATE hire_posts SET seo_at = now() - interval '2 minutes' WHERE id = ANY($1)`, ids)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO seo_notify_state (kind, cursor_at) VALUES ('google_jobs', now() - interval '3 minutes'),
		('indexnow', now() - interval '3 minutes')
		ON CONFLICT (kind) DO UPDATE SET cursor_at = EXCLUDED.cursor_at, cursor_id = EXCLUDED.cursor_id`)
	noErr(t, err)
	// a job a run, as long as there are any (other tests' jobs may be there too)
	for i, before := 0, -1; i < 100 && len(google) != before; i++ {
		before = len(google)
		_, err = a.SEONotify(ctx)
		noErr(t, err)
	}
	for _, id := range ids {
		u := fmt.Sprintf("https://order.test/jobs/%d", id)
		if google[u] != 1 || indexNow[u] != 1 {
			t.Fatalf("%s told Google %d times, IndexNow %d times", u, google[u], indexNow[u])
		}
	}
}

// L56: in the mall's sitemap a country's lastmod is the latest of its
// cities', and a city's is not written on the entry before it.
func TestReviewSitemapCountryLastmod(t *testing.T) {
	ctx := context.Background()
	a := seoApp(t)
	t.Cleanup(func() {
		_, _ = testApp.DB.Exec(context.Background(), `DELETE FROM plaza_countries WHERE country_code='YQ'`)
	})
	p1, p2 := newPlace(t), newPlace(t)
	p1.cc, p2.cc = "YQ", "YQ"
	// well apart: two spots drawn within the country's 30 km of each other
	// are one city (docs/PLAZA_RADIUS_DESIGN.md §5.3), and this is about two.
	// It failed so once in CI (PR #613).
	p2.lat, p2.lng = p1.lat+10, p1.lng
	if p2.lat > -25 {
		p2.lat = p1.lat - 10
	}
	var first, second *store
	var old []int64
	for i := 0; i < 4; i++ {
		first = cityStore(t, p1, "chinese")
		old = append(old, first.branchID)
	}
	_, err := a.DB.Exec(ctx, `UPDATE seo_page_changes SET changed_at = '2020-01-01T00:00:00Z' WHERE branch_id = ANY($1)`, old)
	noErr(t, err)
	for i := 0; i < 3; i++ {
		second = cityStore(t, p2, "drinks")
	}
	_, slug1 := citySlug(t, first)
	_, slug2 := citySlug(t, second)
	doc, ok, err := a.Sitemap(ctx, "order.test", "https://order.test", "/sitemap-mall.xml")
	noErr(t, err)
	if !ok {
		t.Fatal("no mall sitemap")
	}
	mods := map[string]string{}
	for _, m := range regexp.MustCompile(`<loc>https://order\.test(/mall/yq[^<]*)</loc><lastmod>([^<]+)</lastmod>`).FindAllStringSubmatch(doc, -1) {
		mods[m[1]] = m[2]
	}
	c1, c2 := "/mall/yq/"+slug1, "/mall/yq/"+slug2
	if mods[c1] != "2020-01-01T00:00:00Z" || mods[c1+"/chinese"] != "2020-01-01T00:00:00Z" || mods[c2] == "" ||
		mods[c2] == mods[c1] || mods["/mall/yq"] != mods[c2] {
		t.Fatalf("lastmod: %v", mods)
	}
}
