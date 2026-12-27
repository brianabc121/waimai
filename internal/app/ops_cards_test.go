package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// 平台运营接口第四批上④ (docs/OPS_API_DESIGN.md YY35, YY38, YY42): a post
// of an account carries an entry's, a store's or a pair of the rates page's
// card; a store or an entry once in 30 days, its page saying it is no ad;
// an address a news or an entry took is not put in again.
func TestOpsPostCards(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	o := newOpsYpCity(t, func(r *app.OpsRules) { r.PostDay, r.CheckDay = 20, 0 })
	k, _ := opsKey(t, app.OpsKeyInput{})
	acct := opsAccount(t, k, o.c.plaza, app.OpsAccountIn{})
	own := ownSource(t)
	post := func(card app.OpsCard, words string) (*app.OpsPostSaved, error) {
		return a.OpsCreatePost(ctx, k, app.OpsPostIn{As: acct.ID, Body: fresh(words), Source: app.OpsSourceRef{ID: own},
			Cards: []app.OpsCard{card}})
	}

	for _, c := range []struct {
		name  string
		card  app.OpsCard
		field string
	}{
		{"a kind it has not", app.OpsCard{Kind: "coupon", ID: 1}, "cards[0].kind"},
		{"an entry of no number", app.OpsCard{Kind: "yp"}, "cards[0].id"},
		{"a brand of an entry", app.OpsCard{Kind: "yp", ID: 1, Brand: 2}, "cards[0].id"},
		{"one currency", app.OpsCard{Kind: "fx", Pair: "CNY"}, "cards[0].pair"},
		{"the same twice", app.OpsCard{Kind: "fx", Pair: "PHP-PHP"}, "cards[0].pair"},
		{"a currency the page has not", app.OpsCard{Kind: "fx", Pair: "CNY-QQQ"}, "cards[0].pair"},
		{"no such store", app.OpsCard{Kind: "store", ID: 1 << 40}, "cards[0].id"},
		{"no such entry", app.OpsCard{Kind: "yp", ID: 1 << 40}, "cards[0].id"},
	} {
		_, err := post(c.card, "卡片")
		if f := errDetailsOf(t, err, "VALIDATION"); f["field"] != c.field {
			t.Fatalf("%s: %v", c.name, f)
		}
	}

	// an entry of the directory: information, no ad
	in := o.item(nil)
	entry, err := a.OpsCreateYp(ctx, o.k, in)
	noErr(t, err)
	if entry.Status != "live" {
		t.Fatalf("the entry: %+v", entry)
	}
	saved, err := post(app.OpsCard{Kind: "yp", ID: entry.ID}, "唐人街这家早茶开到凌晨两点")
	noErr(t, err)
	p, err := a.OpsPostOf(ctx, k, saved.ID, 0, "zh")
	noErr(t, err)
	if len(p.Cards) != 1 || p.Cards[0].K != "yp" || p.Cards[0].State != "ok" || p.Src == nil || !p.Src.NotAd {
		t.Fatalf("the entry's card: %+v %+v", p.Cards, p.Src)
	}
	var kind string
	noErr(t, a.DB.QueryRow(ctx, `SELECT kind FROM ops_posts WHERE post_id=$1`, saved.ID).Scan(&kind))
	if kind != "info" {
		t.Fatalf("a card is information: %s", kind)
	}
	// once in 30 days
	_, err = post(app.OpsCard{Kind: "yp", ID: entry.ID}, "又是这家早茶")
	if f := errDetailsOf(t, err, "CARD_SEEN"); f["post_id"] != float64(saved.ID) {
		t.Fatalf("again: %v", f)
	}

	// a store the mall lists
	saved, err = post(app.OpsCard{Kind: "store", ID: o.c.s.branchID}, "这家店圣诞节照常营业")
	noErr(t, err)
	p, err = a.OpsPostOf(ctx, k, saved.ID, 0, "zh")
	noErr(t, err)
	if len(p.Cards) != 1 || p.Cards[0].K != "store" || p.Cards[0].State == "invalid" || !p.Src.NotAd {
		t.Fatalf("the store's card: %+v %+v", p.Cards, p.Src)
	}
	_, err = post(app.OpsCard{Kind: "store", ID: o.c.s.branchID}, "这家店新年也开门")
	wantCode(t, err, "CARD_SEEN")

	// a pair of the rates page: no ad, and no price on it
	saved, err = post(app.OpsCard{Kind: "fx", Pair: "cny-php"}, "今天人民币换比索")
	noErr(t, err)
	p, err = a.OpsPostOf(ctx, k, saved.ID, 0, "zh")
	noErr(t, err)
	if len(p.Cards) != 1 || p.Cards[0].K != "fx" || p.Cards[0].N != "CNY-PHP" || p.Cards[0].State != "ok" || p.Cards[0].Price != 0 ||
		p.Src.NotAd {
		t.Fatalf("the rates' card: %+v %+v", p.Cards, p.Src)
	}

	// what an entry took (YY42): its address is not put in again
	_, err = a.OpsCreatePost(ctx, k, app.OpsPostIn{As: acct.ID, Body: fresh("这家店的介绍"),
		Source: app.OpsSourceRef{ID: o.src.ID, URL: in.Source.URL + "/"}})
	if f := errDetailsOf(t, err, "DUPLICATE"); f["kind"] != "yp" || f["id"] != float64(entry.ID) {
		t.Fatalf("the entry's address: %v", f)
	}
	// nor one a news out took
	ed, _ := newsEditor(t, false)
	r := newsReport(t, ed, "local", newsCountry(), "运营号查重新闻")
	src := "https://immigration.gov.ph/" + word("n")
	r.Sources[0].URL = src
	id, err := a.SaveNews(ctx, ed, 0, r)
	noErr(t, err)
	_, err = a.PublishNews(ctx, ed, id)
	noErr(t, err)
	lic := licensedSource(t, "")
	_, err = a.OpsCreatePost(ctx, k, app.OpsPostIn{As: acct.ID, Body: fresh("移民局的通知"),
		Source: app.OpsSourceRef{ID: lic.ID, URL: "http://www." + src[len("https://"):] + "/#top"}})
	if f := errDetailsOf(t, err, "DUPLICATE"); f["kind"] != "news" || f["id"] != float64(id) {
		t.Fatalf("the news's address: %v", f)
	}
}
