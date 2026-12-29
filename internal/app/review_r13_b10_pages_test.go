package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/storage"
)

// Review bea0966 (docs/reviews/R13-bea0966.md §7.10), 第 10 批: pictures, the
// news, the stores' looks, the groups' posts and the mall.

// B38…B36-2: with no object store set up a picture in it waits for its small
// copy; it was marked as having none for good.
func TestR13B10SmallWaitsForTheStore(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	staff := app.UploadActor{Type: "staff", ID: ownerOf(t, s.branchID).ID}
	allSmalls(t)
	m := useMem(t)
	url, err := a.AddImage(ctx, staff, s.branchID, noisyJPEG(t, 800, 600))
	noErr(t, err)
	tamper(t, `DELETE FROM image_smalls WHERE token = $1`, token(url))
	a.UseObjects(nil)
	allSmalls(t)
	if n := countOf(t, `SELECT count(*) FROM image_smalls WHERE token = $1`, token(url)); n != 0 {
		t.Fatal("marked as done with no store there")
	}
	a.UseObjects(m)
	if n := allSmalls(t); n != 1 || !m.Has(storage.Public, "p/"+token(url)+"-s.jpg") {
		t.Fatalf("the store is back: %d made", n)
	}
}

// B38…B36-3: new pictures go to the database now; the small copy of one that
// is in the object store still lies beside it, where the page asks for it.
func TestR13B10SmallLiesBesideItsPicture(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	staff := app.UploadActor{Type: "staff", ID: ownerOf(t, s.branchID).ID}
	allSmalls(t)
	m := useMem(t)
	url, err := a.AddImage(ctx, staff, s.branchID, noisyJPEG(t, 800, 600))
	noErr(t, err)
	small := "p/" + token(url) + "-s.jpg"
	tamper(t, `DELETE FROM image_smalls WHERE token = $1`, token(url))
	noErr(t, m.Delete(ctx, storage.Public, small))
	a.ObjectsOffForNew(m)
	if n := allSmalls(t); n != 1 || !m.Has(storage.Public, small) {
		t.Fatalf("made %d; beside its picture: %v", n, m.Has(storage.Public, small))
	}
}

// badGet is an object store that cannot read or delete some keys.
type badGet struct {
	*storage.Mem
	bad func(key string) bool
}

func (b *badGet) Get(ctx context.Context, bucket storage.Bucket, key string, max int64, ver string) ([]byte, error) {
	if b.bad(key) {
		return nil, errors.New("access denied")
	}
	return b.Mem.Get(ctx, bucket, key, max, ver)
}

func (b *badGet) Delete(ctx context.Context, bucket storage.Bucket, key string) error {
	if b.bad(key) {
		return errors.New("access denied")
	}
	return b.Mem.Delete(ctx, bucket, key)
}

// B38…B36-9, -10: one picture the store does not give is tried again later,
// longer each time, not first in every round; and one it does not let go
// keeps no other from going.
func TestR13B10OneBadPictureKeepsNoOther(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	staff := app.UploadActor{Type: "staff", ID: ownerOf(t, s.branchID).ID}
	allSmalls(t)
	m := useMem(t)
	big := noisyJPEG(t, 800, 600)
	var tokens []string
	for range 3 {
		url, err := a.AddImage(ctx, staff, s.branchID, big)
		noErr(t, err)
		tokens = append(tokens, token(url))
	}
	bad := func(key string) bool { return strings.Contains(key, tokens[0]) }
	a.UseObjects(&badGet{m, bad})
	tamper(t, `DELETE FROM image_smalls WHERE token = ANY($1)`, tokens)
	round := func(want int) {
		t.Helper()
		n, err := a.MakeSmallImages(ctx)
		if err == nil || n != want {
			t.Fatalf("made %d of the %d others, and said %v", n, want, err)
		}
	}
	round(2)
	failure := func() (n int, wait float64) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT attempts, extract(epoch FROM next_at - now()) / 60 FROM image_small_failures WHERE token = $1`, tokens[0]).Scan(&n, &wait))
		return
	}
	if n, wait := failure(); n != 1 || wait < 9 || wait > 10.1 {
		t.Fatalf("failed %d times, next in %.0f minutes", n, wait)
	}
	tamper(t, `UPDATE image_small_failures SET next_at = now() - interval '1 minute' WHERE token = $1`, tokens[0])
	round(0)
	if n := allSmalls(t); n != 0 { // it waits: nothing is wrong
		t.Fatalf("made %d", n)
	}
	if n, wait := failure(); n != 2 || wait < 39 || wait > 40.1 {
		t.Fatalf("failed %d times, next in %.0f minutes", n, wait)
	}
	// the store gives it again
	a.UseObjects(m)
	tamper(t, `UPDATE image_small_failures SET next_at = now() - interval '1 minute' WHERE token = $1`, tokens[0])
	if n := allSmalls(t); n != 1 {
		t.Fatalf("given again: %d made", n)
	}
	noErr(t, a.DropSmalls(ctx))
	if n := countOf(t, `SELECT count(*) FROM image_small_failures WHERE token = $1`, tokens[0]); n != 0 {
		t.Fatal("made since, and still down as failing")
	}

	// all three pictures are gone; the first one's small copy does not go
	a.UseObjects(&badGet{m, bad})
	tamper(t, `DELETE FROM store_images WHERE token = ANY($1)`, tokens)
	tamper(t, `UPDATE uploads SET state = 'deleted' WHERE token = ANY($1)`, tokens)
	if err := a.DropSmalls(ctx); err == nil {
		t.Fatal("said nothing of the one that stays")
	}
	for i, tok := range tokens {
		if has := m.Has(storage.Public, "p/"+tok+"-s.jpg"); has != (i == 0) {
			t.Fatalf("picture %d's small copy there: %v", i+1, has)
		}
	}
	a.UseObjects(m)
	noErr(t, a.DropSmalls(ctx))
	if m.Has(storage.Public, "p/"+tokens[0]+"-s.jpg") {
		t.Fatal("still there")
	}
}

// B25…B32-6: a page's first screen names no small copy in the object store
// that is not made yet.
func TestR13B10FirstScreenNamesMadeSmallsOnly(t *testing.T) {
	a := seoApp(t)
	s := newStore(t, true)
	ctx := context.Background()
	m := storage.NewMem()
	a.UseObjects(m)
	url, err := a.AddImage(ctx, app.UploadActor{Type: "staff", ID: ownerOf(t, s.branchID).ID}, s.branchID, noisyJPEG(t, 800, 600))
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE menu_items SET image_url=$2 WHERE branch_id=$1`, s.branchID, "https://cdn.test/p/"+token(url)+".jpg")
	noErr(t, err)
	small := "p/" + token(url) + "-s.jpg 320w"
	if body := pageAt(t, a, "/mall/s/"+s.slug).Body; !strings.Contains(body, small) {
		t.Fatalf("made, and not asked for: no %s in %s", small, body[strings.Index(body, "<img"):])
	}
	tamper(t, `DELETE FROM image_smalls WHERE token = $1`, token(url))
	if body := pageAt(t, a, "/mall/s/"+s.slug).Body; strings.Contains(body, small) || !strings.Contains(body, token(url)) {
		t.Fatalf("not made yet, and asked for: %s", body)
	}
}

// B25…B32-9: a story made on the phone (the answer was lost), written on at a
// computer, then saved again by the phone's page still open: what the
// computer wrote is not written over.
func TestR13B10NewStoryFromTwoDevices(t *testing.T) {
	need(t)
	ctx, a := context.Background(), testApp
	cc := newsCountry()
	d, _ := newsEditor(t, false)
	key := uniq("key")
	in := newsReport(t, d, "local", cc, uniq("手机上写的"))
	id, err := a.SaveNewsKeyed(ctx, d, 0, in, key)
	noErr(t, err)
	// nobody else wrote on it: sent again it is saved over
	in.Dek = "手机上又写了一句"
	again, err := a.SaveNewsKeyed(ctx, d, 0, in, key)
	noErr(t, err)
	art, err := a.NewsDeskArticleOf(ctx, d, id)
	noErr(t, err)
	if again != id || art.Dek != in.Dek {
		t.Fatalf("%d → %d, says %q", id, again, art.Dek)
	}
	there := in
	there.Dek, there.Rev = "电脑上接着写的", art.Rev
	_, err = a.SaveNews(ctx, d, id, there)
	noErr(t, err)
	in.Dek = "手机上的旧稿"
	_, err = a.SaveNewsKeyed(ctx, d, 0, in, key)
	if m := errDetails(t, err, "NEWS_CHANGED"); fmt.Sprint(m["id"]) != fmt.Sprint(id) {
		t.Fatalf("which story: %v", m)
	}
	if art, err = a.NewsDeskArticleOf(ctx, d, id); err != nil || art.Dek != there.Dek {
		t.Fatalf("the computer's words: %q %v", art.Dek, err)
	}
}

// B38…B36-11: two posts for one day, both ticked; the one that holds the
// day's reminder is taken down: the other has it.
func TestR13B10ReminderPassesOn(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	groupRules(t, func(r *app.GroupRules) { noQuiet(r) })
	s := newStore(t, false)
	g, _, _ := newGroup(t, s, userByLogin(t, s.ownerName), app.GroupIn{})
	at := time.Now().Add(48 * time.Hour)
	post := func() int64 {
		t.Helper()
		id, err := groupPost(t, s, "排在同一天 "+word("p"), app.PostIn{PublishAt: &at}, g)
		noErr(t, err)
		return id
	}
	first, second, third := post(), post(), post()
	noErr(t, a.DeletePost(ctx, s.branchID, first))
	out := func(id int64) bool {
		t.Helper()
		tamper(t, `UPDATE posts SET publish_at = now() - interval '1 second' WHERE id = $1`, id)
		_, err := a.PublishDuePosts(ctx)
		noErr(t, err)
		var pinged bool
		noErr(t, a.DB.QueryRow(ctx, `SELECT pinged_at IS NOT NULL FROM post_groups WHERE post_id=$1`, id).Scan(&pinged))
		return pinged
	}
	if !out(second) {
		t.Fatal("the day's reminder went to nobody")
	}
	if out(third) {
		t.Fatal("two reminders in one day")
	}
}

// B25…B32-8: the mall's search, which looks at the stores in reach alone,
// finds one by its goods' translated name (by a brand's own: TestBrandSites).
func TestR13B10MallSearchByGoodsNames(t *testing.T) {
	ctx, a := context.Background(), need(t)
	s := newStore(t, true)
	city := uniq("City")
	tamper(t, `UPDATE branches SET mall_listed = true, city = $2, country_code = 'PH', lat = 14.55, lng = 121.02 WHERE id = $1`, s.branchID, city)
	inThai := uniq("ก๋วยเตี๋ยว")
	tamper(t, `INSERT INTO content_translations (branch_id, entity, entity_id, field, lang, text, status)
		VALUES ($1, 'item', $2, 'name', 'th', $3, 'human')`, s.branchID, s.tea, inThai)
	for q, want := range map[string]int{inThai: 1, uniq("没有的"): 0} {
		l, err := a.MallStores(ctx, app.MallQuery{CountryCode: "PH", City: city, Q: q, Lang: "th"})
		noErr(t, err)
		if len(l.Stores) != want {
			t.Fatalf("%s: %d stores, want %d", q, len(l.Stores), want)
		}
	}
}

// B38…B36-8: a page asking for a colour scheme while others are being read
// waits for a reading of its own: the scheme may be newer than the one under
// way. B38…B36-1: when the database does not answer, all who wait are done
// with one reading that failed.
func TestR13B10SchemesReadAgain(t *testing.T) {
	ctx, a := context.Background(), need(t)
	noErr(t, a.LoadThemePresets(ctx))
	app.ForgetThemePresetAsk()
	t.Cleanup(app.ForgetThemePresetAsk)
	lock := func() func() {
		t.Helper()
		tx, err := a.DB.Begin(ctx)
		noErr(t, err)
		_, err = tx.Exec(ctx, `LOCK TABLE theme_presets IN ACCESS EXCLUSIVE MODE`)
		noErr(t, err)
		return func() { _ = tx.Rollback(ctx) }
	}
	ask := func(n int) (*sync.WaitGroup, []bool) {
		var wg sync.WaitGroup
		read := make([]bool, n)
		for i := range n {
			wg.Add(1)
			go func() { defer wg.Done(); read[i] = app.AskThemePresets() }()
		}
		time.Sleep(200 * time.Millisecond) // all of them are asking by now
		return &wg, read
	}
	open := lock()
	one, r1 := ask(1)
	later := time.Now()
	more, r2 := ask(5) // they came after it began
	open()
	one.Wait()
	more.Wait()
	if at := app.ThemePresetsReadAt(); at.Before(later) || !r1[0] || !r2[0] || !r2[4] {
		t.Fatalf("read again since the five asked: %v (%v %v)", !at.Before(later), r1, r2)
	}

	app.ForgetThemePresetAsk()
	open = lock()
	defer open()
	start := time.Now()
	wg, read := ask(6)
	wg.Wait()
	if took := time.Since(start); took > 8*time.Second || read[0] || read[5] {
		t.Fatalf("a database that does not answer: %s, %v", took, read)
	}
}

// B38…B36-7: a template on trial told broken from enough addresses, nearly
// all of it by one of them: said to be likely made up, with what counts.
func TestR13B10TrialAlertOfOneSource(t *testing.T) {
	al := app.ThemeAlert{Theme: "tryme", Version: "0.1.0", Kind: "few_sources", Facts: map[string]any{"opens": 2000.0, "bad": 900.0,
		"stores": 2.0, "sources": 12.0, "need": 5.0, "counted": 14.0, "each": 10.0, "trial_stores": 2.0}}
	if text := al.Text(); !strings.Contains(text, "可能是伪造的上报") || !strings.Contains(text, "只算 14 次") || strings.Contains(text, "可能真的坏了") {
		t.Fatalf("the platform is told: %s", text)
	}
}

// F06…F11a-13: two long queries that read the same in what is shown of them are two.
func TestR13B10SlowQueriesHaveNames(t *testing.T) {
	q, err := need(t).SlowQueries(context.Background(), "")
	noErr(t, err)
	b, err := json.Marshal(app.SlowQuery{ID: "42"})
	noErr(t, err)
	if !bytes.Contains(b, []byte(`"id":"42"`)) {
		t.Fatalf("%s", b)
	}
	seen := map[string]bool{}
	for _, x := range q.Items {
		if x.ID == "" || seen[x.ID] {
			t.Fatalf("named %q twice or not at all", x.ID)
		}
		seen[x.ID] = true
	}
}

// M3-18: an entry of the directory that is really deleted takes the posts
// about it along; one of the platform's may not be of no entry, and kept it.
func TestR13B10EntryGoesWithItsPosts(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	o := newOpsYpCity(t, func(r *app.OpsRules) { opsNoChecks(r) })
	e, err := a.OpsCreateYp(ctx, o.k, o.item(nil))
	noErr(t, err)
	if n := countOf(t, `SELECT count(*) FROM posts WHERE yp_id = $1 AND author = 'platform'`, e.ID); n == 0 {
		t.Fatal("nothing of the platform's about it")
	}
	_, err = a.DB.Exec(ctx, `DELETE FROM yp_entries WHERE id = $1`, e.ID)
	noErr(t, err)
	if n := countOf(t, `SELECT count(*) FROM posts WHERE yp_id = $1`, e.ID); n != 0 {
		t.Fatalf("%d of its posts left", n)
	}
}
