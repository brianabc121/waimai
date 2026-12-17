package app_test

import (
	"context"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 5b80f72, batch 10: cards and their sendings, stickers (B20).
// docs/DESIGN.md §27.

// B20-1: a person's job is not sent as a card once its poster stopped hiring
// or closed their account.
func TestReviewB10PersonJobCard(t *testing.T) {
	ctx, a := context.Background(), testApp
	m := personHiring(t, nil, false)
	who := poster(t)
	job := postHome(t, m, who, m.homeJob("钟点工"))
	if job.Status != "published" {
		t.Fatalf("the job: %+v", job)
	}
	cust, _ := customer(t)
	cIM := fmt.Sprintf("c_%d", cust)
	as := fmt.Sprintf(`{"uid":%d}`, adminActor(t).ID)
	card := []app.CardRef{{K: "job", ID: job.ID}}
	_, err := chatCards(t, "p_1", cIM, card, as)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE customers SET hire_off_until = now() + interval '3 days' WHERE id=$1`, who)
	noErr(t, err)
	_, err = chatCards(t, "p_1", cIM, card, as)
	wantCode(t, err, "CARD_NOT_HERE")
	_, err = a.DB.Exec(ctx, `UPDATE customers SET hire_off_until = NULL, closed_at = now() WHERE id=$1`, who)
	noErr(t, err)
	_, err = chatCards(t, "p_1", cIM, card, as)
	wantCode(t, err, "CARD_NOT_HERE")
}

// cardTarget is a store with customers who wrote lately, sending to
// conditions at any hour.
func cardTarget(t *testing.T, n int) (*store, int64, []int64) {
	t.Helper()
	ctx, a := context.Background(), testApp
	s := newStore(t, false)
	bIM := fmt.Sprintf("b_%d", s.branchID)
	var cs []int64
	for i := 0; i < n; i++ {
		c := newCust(t)
		chatText(t, fmt.Sprintf("c_%d", c), bIM, "你好", "")
		quiet(t, s.branchID, c, 10)
		cs = append(cs, c)
	}
	_, err := a.DB.Exec(ctx, `UPDATE branches SET timezone='UTC' WHERE id=$1`, s.branchID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO card_send_settings (id, quiet_from, quiet_to) VALUES (true, 0, 0)
		ON CONFLICT (id) DO UPDATE SET quiet_from=EXCLUDED.quiet_from, quiet_to=EXCLUDED.quiet_to`)
	noErr(t, err)
	t.Cleanup(func() { _, _ = a.DB.Exec(ctx, `DELETE FROM card_send_settings`) })
	return s, ownerID(t, s), cs
}

// B20-2: the database failing once while the cards are checked again does
// not leave the customers out of the sending for good.
func TestReviewB10CardSendDatabaseHiccup(t *testing.T) {
	ctx := context.Background()
	s, owner, _ := cardTarget(t, 3)
	out, err := testApp.SendCards(ctx, s.branchID, owner, true, app.CardSendIn{Mode: "target", Cards: []app.CardRef{{K: "item", ID: s.chicken}}},
		uniq("idem"))
	noErr(t, err)
	if out.Send != 3 {
		t.Fatalf("to conditions: %+v", out)
	}
	// a worker whose queries give up waiting for a lock at once
	pool, err := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL")+"&options=-c%20lock_timeout%3D200")
	noErr(t, err)
	defer pool.Close()
	w := app.New(pool, "test-secret")
	lock, err := testApp.DB.Begin(ctx)
	noErr(t, err)
	_, err = lock.Exec(ctx, `LOCK TABLE menu_items IN ACCESS EXCLUSIVE MODE`)
	noErr(t, err)
	_ = w.RunJobs(ctx)
	noErr(t, lock.Rollback(ctx))
	if n := countOf(t, `SELECT count(*) FROM card_send_targets WHERE send_id=$1 AND status='skipped'`, out.ID); n != 0 {
		t.Fatalf("left out for a database hiccup: %d", n)
	}
	_, err = testApp.DB.Exec(ctx, `UPDATE jobs SET run_at=now() WHERE kind='card_send' AND status='pending' AND (payload->>'send')::bigint=$1`, out.ID)
	noErr(t, err)
	noErr(t, testApp.RunJobs(ctx))
	if n := countOf(t, `SELECT count(*) FROM card_send_targets WHERE send_id=$1 AND status='sent'`, out.ID); n != 3 {
		t.Fatalf("sent when tried again: %d", n)
	}
}

// B20-3: a sending paused and resumed has one step waiting, not one more
// for each resume.
func TestReviewB10CardSendResumeOnce(t *testing.T) {
	ctx, a := context.Background(), testApp
	s, owner, _ := cardTarget(t, 2)
	// the quiet hours now: the step waits for the morning
	h := time.Now().UTC().Hour()
	_, err := a.DB.Exec(ctx, `UPDATE card_send_settings SET quiet_from=$1, quiet_to=$2`, h, (h+2)%24)
	noErr(t, err)
	out, err := a.SendCards(ctx, s.branchID, owner, true, app.CardSendIn{Mode: "target", Cards: []app.CardRef{{K: "item", ID: s.chicken}}},
		uniq("idem"))
	noErr(t, err)
	waiting := func() int {
		return countOf(t, `SELECT count(*) FROM jobs WHERE kind='card_send' AND status='pending' AND (payload->>'send')::bigint=$1`, out.ID)
	}
	for i := 0; i < 3; i++ {
		noErr(t, a.SetCardSend(ctx, s.branchID, out.ID, "pause"))
		noErr(t, a.SetCardSend(ctx, s.branchID, out.ID, "resume"))
	}
	if n := waiting(); n != 1 {
		t.Fatalf("steps waiting after three resumes: %d", n)
	}
	// the step runs in the quiet hours and waits for the morning: still one
	_, err = a.DB.Exec(ctx, `UPDATE jobs SET run_at=now() WHERE kind='card_send' AND status='pending' AND (payload->>'send')::bigint=$1`, out.ID)
	noErr(t, err)
	noErr(t, a.SetCardSend(ctx, s.branchID, out.ID, "pause"))
	noErr(t, a.SetCardSend(ctx, s.branchID, out.ID, "resume"))
	noErr(t, a.RunJobs(ctx))
	if n := waiting(); n != 1 {
		t.Fatalf("steps waiting for the morning: %d", n)
	}
}

// B20-6: an order's card goes to the customer whose order it is only.
func TestReviewB10OrderCardToItsCustomer(t *testing.T) {
	ctx, a := context.Background(), testApp
	s, owner, cs := cardTarget(t, 2)
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}})
	_, err := a.DB.Exec(ctx, `UPDATE orders SET customer_id=$2 WHERE id=$1`, o.ID, cs[0])
	noErr(t, err)
	card := []app.CardRef{{K: "order", N: o.OrderNo}} // an order's card names it by its number
	_, err = a.SendCards(ctx, s.branchID, owner, true, app.CardSendIn{Mode: "pick", Cards: card, Customers: cs}, "")
	wantCode(t, err, "CARD_NOT_HERE")
	_, err = a.SendCards(ctx, s.branchID, owner, true, app.CardSendIn{Mode: "target", Cards: card, DryRun: true}, "")
	wantCode(t, err, "CARD_NOT_HERE")
	out, err := a.SendCards(ctx, s.branchID, owner, true, app.CardSendIn{Mode: "pick", Cards: card, Customers: cs[:1]}, "")
	noErr(t, err)
	if out.Send != 1 {
		t.Fatalf("to its own customer: %+v", out)
	}
}

// B20-13: the numbers without an account count their orders over the
// reach, as the customers do; an order lately is a condition of its own.
func TestReviewB10NoAccountMinOrders(t *testing.T) {
	ctx, a := context.Background(), testApp
	s, owner, _ := cardTarget(t, 1)
	phone := fmt.Sprintf("+63%010d", time.Now().UnixNano()%1e10)
	for i, daysAgo := range []int{40, 20, 2} {
		o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 1}})
		_, err := a.DB.Exec(ctx, `UPDATE orders SET customer_id=NULL, customer_phone=$2, created_at = now() - make_interval(days => $3) WHERE id=$1`,
			o.ID, phone, daysAgo)
		noErr(t, err)
		_ = i
	}
	in := app.CardSendIn{Mode: "target", Cards: []app.CardRef{{K: "item", ID: s.chicken}}, DryRun: true,
		Filters: app.CardFilters{OrderDays: 7, MinOrders: 3}}
	out, err := a.SendCards(ctx, s.branchID, owner, true, in, "")
	noErr(t, err)
	if out.Skipped["no_account"] != 1 {
		t.Fatalf("3 orders in 90 days, one of them this week: %+v", out)
	}
	in.Filters.OrderDays = 1
	out, err = a.SendCards(ctx, s.branchID, owner, true, in, "")
	noErr(t, err)
	if out.Skipped["no_account"] != 0 {
		t.Fatalf("no order today: %+v", out)
	}
}

// B20-14: the same key again is the sending made, though its cards cannot
// be sent any more.
func TestReviewB10CardSendKeyFirst(t *testing.T) {
	ctx, a := context.Background(), testApp
	s, owner, cs := cardTarget(t, 1)
	key := uniq("idem")
	in := app.CardSendIn{Mode: "pick", Cards: []app.CardRef{{K: "item", ID: s.chicken}}, Customers: cs}
	out, err := a.SendCards(ctx, s.branchID, owner, true, in, key)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE menu_items SET published=false WHERE id=$1`, s.chicken)
	noErr(t, err)
	again, err := a.SendCards(ctx, s.branchID, owner, true, in, key)
	noErr(t, err)
	if again.ID != out.ID {
		t.Fatalf("the same key: %d, first %d", again.ID, out.ID)
	}
}

// B20-17: a store that closed its chat is no place to paste a card to.
func TestReviewB10PasteNotToClosedChat(t *testing.T) {
	ctx, a := context.Background(), testApp
	s := newStore(t, false)
	cust := newCust(t)
	chatText(t, fmt.Sprintf("c_%d", cust), fmt.Sprintf("b_%d", s.branchID), "你好", "")
	card := app.CardRef{K: "item", ID: s.chicken}
	has := func() bool {
		t.Helper()
		ts, err := a.PasteTargets(ctx, cust, card)
		noErr(t, err)
		return slices.ContainsFunc(ts, func(p app.PasteTarget) bool { return p.Kind == "store" && p.Slug == s.slug })
	}
	if !has() {
		t.Fatal("the store talked to is a place to paste")
	}
	_, err := a.DB.Exec(ctx, `UPDATE branches SET chat_enabled=false WHERE id=$1`, s.branchID)
	noErr(t, err)
	if has() {
		t.Fatal("a store whose chat is closed")
	}
}

// stickerSettingsBack puts the platform's sticker settings back after a test.
func stickerSettingsBack(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	var gif bool
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT COALESCE((SELECT customer_gif FROM sticker_settings WHERE id=1), true)`).Scan(&gif))
	t.Cleanup(func() { _, _ = testApp.DB.Exec(ctx, `UPDATE sticker_settings SET customer_gif=$1 WHERE id=1`, gif) })
}

// B20-4: the platform's list says "customers may send it" as the rule is:
// a GIF left to the default goes by the GIF setting, a sticker by its pack.
func TestReviewB10StickerCustomerFilter(t *testing.T) {
	ctx, a := context.Background(), testApp
	stickerSettingsBack(t)
	_, err := a.DB.Exec(ctx, `UPDATE sticker_settings SET customer_gif=true WHERE id=1`)
	noErr(t, err)
	name := "rv" + word("g")
	g := addSticker(t, "gif", name, nil)
	pack, err := a.AdminSaveStickerPack(ctx, adminActor(t), 0, app.StickerGroupInput{Name: "p" + wordOf("p", 6), Status: "on", CustomerOK: new(bool)})
	noErr(t, err)
	up, err := a.AdminUploadSticker(ctx, adminActor(t), app.StickerUpload{Kind: "static", FileName: name + "s.png", Name: name + "s",
		PackID: pack, Status: "on"}, testPNG(t, nextSeed()))
	noErr(t, err)
	if !up.OK {
		t.Fatalf("upload: %v", up.Problems)
	}
	st := up.Sticker
	_, err = a.DB.Exec(ctx, `UPDATE stickers SET customer_send='default' WHERE id=$1`, st.ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE stickers SET customer_send='default' WHERE id=$1`, g.ID)
	noErr(t, err)
	listed := func(kind, customer string, id int64) bool {
		t.Helper()
		p, err := a.AdminStickers(ctx, app.StickerAdminFilter{Kind: kind, Q: name, Customer: customer})
		noErr(t, err)
		return slices.ContainsFunc(p.Items, func(s *app.AdminSticker) bool { return s.ID == id })
	}
	if !listed("gif", "yes", g.ID) || listed("gif", "no", g.ID) {
		t.Fatal("a default GIF with GIFs on for customers is theirs to send")
	}
	if listed("static", "yes", st.ID) || !listed("static", "no", st.ID) {
		t.Fatal("a default sticker of a pack customers may not send is not theirs")
	}
}

// B20-5: a sticker kept for other languages since it was starred stays out
// of the side's favourites.
func TestReviewB10StickerFavLanguage(t *testing.T) {
	ctx, a := context.Background(), testApp
	stickerSettingsBack(t)
	_, err := a.DB.Exec(ctx, `UPDATE sticker_settings SET customer_gif=true WHERE id=1`)
	noErr(t, err)
	g := addSticker(t, "gif", "rv"+word("l"), nil)
	cust := newCust(t)
	side := app.StickerSide{Kind: "customer", CustomerID: cust, Lang: "en"}
	noErr(t, a.SetStickerFav(ctx, side, g.ID, true))
	p, err := a.StickerPanelOf(ctx, side)
	noErr(t, err)
	if !slices.Contains(p.Favs, g.ID) {
		t.Fatalf("starred: %v", p.Favs)
	}
	_, err = a.DB.Exec(ctx, `UPDATE stickers SET langs='{zh}' WHERE id=$1`, g.ID)
	noErr(t, err)
	p, err = a.StickerPanelOf(ctx, side)
	noErr(t, err)
	if slices.Contains(p.Favs, g.ID) {
		t.Fatalf("for Chinese only now: %v", p.Favs)
	}
}

// B20-9: a sticker sent once is never thrown away as if it had not been
// uploaded, though its days counted are gone.
func TestReviewB10StickerSentNotDiscarded(t *testing.T) {
	ctx, a := context.Background(), testApp
	stickerSettingsBack(t)
	_, err := a.DB.Exec(ctx, `UPDATE sticker_settings SET customer_gif=true WHERE id=1`)
	noErr(t, err)
	g := addSticker(t, "gif", "rv"+word("d"), nil)
	s := newStore(t, false)
	cust := newCust(t)
	noErr(t, sendSticker(t, fmt.Sprintf("c_%d", cust), fmt.Sprintf("b_%d", s.branchID), g.ID, ""))
	// 400 days on
	_, err = a.DB.Exec(ctx, `DELETE FROM sticker_daily WHERE sticker_id=$1`, g.ID)
	noErr(t, err)
	wantCode(t, a.AdminDiscardSticker(ctx, adminActor(t), g.ID), "INVALID_STATE")
}

// B20-10: starring again one of 100 starred moves it up.
func TestReviewB10StickerFavAgainWhenFull(t *testing.T) {
	ctx, a := context.Background(), testApp
	cust := newCust(t)
	one := hippo(t, "好的")
	noErr(t, a.SetStickerFav(ctx, app.StickerSide{Kind: "customer", CustomerID: cust}, one, true))
	// 99 more, of stickers taken away since
	_, err := a.DB.Exec(ctx, `WITH s AS (INSERT INTO stickers (kind, name, status) SELECT 'gif', 'rvfav' || n, 'deleted' FROM generate_series(1, 99) n RETURNING id)
		INSERT INTO sticker_favs (customer_id, sticker_id) SELECT $1, id FROM s`, cust)
	noErr(t, err)
	if n := countOf(t, `SELECT count(*) FROM sticker_favs WHERE customer_id=$1`, cust); n != 100 {
		t.Fatalf("starred: %d", n)
	}
	noErr(t, a.SetStickerFav(ctx, app.StickerSide{Kind: "customer", CustomerID: cust}, one, true))
}

// B20-15: a pack renamed keeps whether customers may send it, and whether
// it is on.
func TestReviewB10StickerPackRenameKeeps(t *testing.T) {
	ctx, a := context.Background(), testApp
	no := false
	id, err := a.AdminSaveStickerPack(ctx, adminActor(t), 0, app.StickerGroupInput{Name: "p" + wordOf("k", 6), Status: "off", CustomerOK: &no})
	noErr(t, err)
	_, err = a.AdminSaveStickerPack(ctx, adminActor(t), id, app.StickerGroupInput{Name: "q" + wordOf("k", 6)})
	noErr(t, err)
	var status string
	var ok bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT status, customer_ok FROM sticker_packs WHERE id=$1`, id).Scan(&status, &ok))
	if status != "off" || ok {
		t.Fatalf("renamed: %s, customers %v", status, ok)
	}
}
