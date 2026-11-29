package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Sending cards to customers (docs/CARD_MESSAGE_DESIGN.md §7, §8).

// loopIM is the chat server for these tests: what this system sends goes
// through OpenIM's two callbacks, as it would for real, and a refusal comes
// back as the error.
type loopIM struct {
	sent []string // from>to:kind
}

func (l *loopIM) EnsureUser(context.Context, string, string) error       { return nil }
func (l *loopIM) UserToken(_ context.Context, id string) (string, error) { return "tok-" + id, nil }
func (l *loopIM) MarkRead(context.Context, string, string) error         { return nil }
func (l *loopIM) Check(context.Context) error                            { return nil }
func (l *loopIM) Logout(context.Context, string) error                   { return nil }
func (l *loopIM) SendText(ctx context.Context, from, to, text, ex string) error {
	content, _ := json.Marshal(map[string]string{"content": text})
	return l.pass(ctx, from, to, 101, string(content), ex, "text")
}
func (l *loopIM) SendCustom(ctx context.Context, from, to, data, ex string) error {
	content, _ := json.Marshal(map[string]string{"data": data})
	return l.pass(ctx, from, to, 110, string(content), ex, "cards")
}
func (l *loopIM) pass(ctx context.Context, from, to string, ct int, content, ex, kind string) error {
	h := app.ChatHook{SendID: from, RecvID: to, ContentType: ct, SessionType: 1, Content: content, Ex: ex,
		ServerMsgID: uniq("srv"), ClientMsgID: uniq("cm"), SendTime: time.Now().UnixMilli()}
	if err := testApp.ChatBeforeSend(ctx, h); err != nil {
		return err
	}
	l.sent = append(l.sent, from+">"+to+":"+kind)
	return testApp.ChatAfterSend(ctx, h)
}

func withLoopIM(t *testing.T) *loopIM {
	t.Helper()
	l := &loopIM{}
	old := testApp.IM
	testApp.IM = l
	t.Cleanup(func() { testApp.IM = old })
	return l
}

// quiet makes the customer's last message in the conversation days old:
// outside the window.
func quiet(t *testing.T, branchID, customerID int64, days int) {
	t.Helper()
	_, err := testApp.DB.Exec(context.Background(), `UPDATE chat_threads SET customer_said_at = now() - make_interval(days => $3)
		WHERE branch_id=$1 AND customer_id=$2`, branchID, customerID, days)
	noErr(t, err)
}

func countOf(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	noErr(t, testApp.DB.QueryRow(context.Background(), sql, args...).Scan(&n))
	return n
}

// lastStoreCards is the customer's last card message from the store: its
// client id and whether it was one of the store's offers.
func lastStoreCards(t *testing.T, branchID, customerID int64) (string, bool) {
	t.Helper()
	var id string
	var promo bool
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT m.client_msg_id, m.promo FROM chat_messages m JOIN chat_threads t ON t.id=m.thread_id
		WHERE t.branch_id=$1 AND t.customer_id=$2 AND m.sender='store' AND m.kind='cards' ORDER BY m.id DESC LIMIT 1`, branchID, customerID).
		Scan(&id, &promo))
	return id, promo
}

// A member of staff sends cards in a conversation: inside the window
// anything goes; outside it a product or an offer is one of the store's
// offers, once a week, never to a customer who said no (§8.1–§8.3).
func TestCardPromoWindow(t *testing.T) {
	s, other, third, fourth := newStore(t, false), newStore(t, false), newStore(t, false), newStore(t, false)
	ctx, a := context.Background(), testApp
	cust, _ := customer(t)
	cIM, bIM := fmt.Sprintf("c_%d", cust), fmt.Sprintf("b_%d", s.branchID)
	staff := fmt.Sprintf(`{"uid":%d}`, ownerID(t, s))
	item := []app.CardRef{{K: "item", ID: s.chicken}}
	chatText(t, cIM, bIM, "有鸡饭吗？", "")

	// within 48 hours of the customer writing: an answer
	_, err := chatCards(t, bIM, cIM, item, staff)
	noErr(t, err)
	if _, promo := lastStoreCards(t, s.branchID, cust); promo {
		t.Fatal("an answer within the window is not an offer")
	}
	if n := countOf(t, `SELECT count(*) FROM card_promos WHERE customer_id=$1`, cust); n != 0 {
		t.Fatalf("offers counted: %d", n)
	}

	// three days later, everything read: one of the store's offers,
	// counted, neither pushed nor texted
	quiet(t, s.branchID, cust, 3)
	_, err = a.DB.Exec(ctx, `UPDATE chat_threads SET customer_unread=0, customer_read_at=now() WHERE branch_id=$1 AND customer_id=$2`,
		s.branchID, cust)
	noErr(t, err)
	alerts := countOf(t, `SELECT count(*) FROM jobs WHERE kind='chat_alert' AND payload->>'to' IN ('customer','sms')`)
	_, err = chatCards(t, bIM, cIM, item, staff)
	noErr(t, err)
	msg, promo := lastStoreCards(t, s.branchID, cust)
	if !promo {
		t.Fatal("outside the window a product is an offer")
	}
	if n := countOf(t, `SELECT count(*) FROM card_promos WHERE customer_id=$1 AND branch_id=$2 AND im_msg_id IS NOT NULL`, cust, s.branchID); n != 1 {
		t.Fatalf("the offer is counted once: %d", n)
	}
	if n := countOf(t, `SELECT count(*) FROM jobs WHERE kind='chat_alert' AND payload->>'to' IN ('customer','sms')`); n != alerts {
		t.Fatalf("an offer is neither pushed nor texted: %d reminders more", n-alerts)
	}
	chats, err := a.CustomerChats(ctx, cust)
	noErr(t, err)
	if len(chats) != 1 || !chats[0].Promo {
		t.Fatalf("the customer's list tags the offer: %+v", chats)
	}
	look, err := a.LookCards(ctx, app.CardViewer{Kind: "customer", CustomerID: cust}, app.CardLook{Cards: item, Msgs: []string{msg}}, "zh")
	noErr(t, err)
	if !look.Msgs[msg].Promo {
		t.Fatalf("the customer sees it is an offer, to say no under it: %+v", look.Msgs)
	}

	// a second offer the same week: refused; the store's card is no offer
	_, err = chatCards(t, bIM, cIM, []app.CardRef{{K: "item", ID: s.tea}}, staff)
	wantCode(t, err, "CARD_PROMO_WEEK")
	_, err = chatCards(t, bIM, cIM, []app.CardRef{{K: "store", ID: mainBrand(t, s.branchID)}}, staff)
	noErr(t, err)
	if _, promo := lastStoreCards(t, s.branchID, cust); promo {
		t.Fatal("the store's own card is never an offer")
	}
	if n := countOf(t, `SELECT count(*) FROM jobs WHERE kind='chat_alert' AND payload->>'to' IN ('customer','sms')`); n != alerts+2 {
		t.Fatalf("the first unread message that is not an offer is pushed and texted: %d more", n-alerts)
	}

	// the customer writes again: answers are free again
	chatText(t, cIM, bIM, "好的，茶呢？", "")
	_, err = chatCards(t, bIM, cIM, []app.CardRef{{K: "item", ID: s.tea}}, staff)
	noErr(t, err)

	// "no more offers" under the offer: refused outside the window, the
	// customer's settings list the store, and taking it back works
	out, err := a.CardOptOut(ctx, cust, s.slug, msg)
	noErr(t, err)
	if out.Store == "" {
		t.Fatal("the answer names the store")
	}
	_, err = a.DB.Exec(ctx, `DELETE FROM card_promos WHERE customer_id=$1`, cust)
	noErr(t, err)
	quiet(t, s.branchID, cust, 3)
	_, err = chatCards(t, bIM, cIM, item, staff)
	wantCode(t, err, "CARD_PROMO_OPTOUT")
	set, err := a.MessageSettings(ctx, cust)
	noErr(t, err)
	if !set.PromoOn || len(set.OptOuts) != 1 || set.OptOuts[0].Slug != s.slug {
		t.Fatalf("message settings: %+v", set)
	}
	noErr(t, a.CardOptIn(ctx, cust, set.OptOuts[0].BrandID))
	_, err = chatCards(t, bIM, cIM, item, staff)
	noErr(t, err)

	// all stores' offers off
	_, err = a.DB.Exec(ctx, `DELETE FROM card_promos WHERE customer_id=$1`, cust)
	noErr(t, err)
	noErr(t, a.SetPromoOn(ctx, cust, false))
	_, err = chatCards(t, bIM, cIM, item, staff)
	wantCode(t, err, "CARD_PROMO_OPTOUT")
	noErr(t, a.SetPromoOn(ctx, cust, true))

	// three offers from other stores today: no fourth
	for _, o := range []*store{other, third, fourth} {
		_, err = a.DB.Exec(ctx, `INSERT INTO card_promos (customer_id, branch_id) VALUES ($1,$2)`, cust, o.branchID)
		noErr(t, err)
	}
	_, err = chatCards(t, bIM, cIM, item, staff)
	wantCode(t, err, "CARD_PROMO_DAY")
	// …an order is never an offer
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}}})
	_, err = a.DB.Exec(ctx, `UPDATE orders SET customer_id=$2 WHERE id=$1`, o.ID, cust)
	noErr(t, err)
	_, err = chatCards(t, bIM, cIM, []app.CardRef{{K: "order", ID: o.ID}}, staff)
	noErr(t, err)

	// reporting the store says no more offers too, by default (§8.3)
	noErr(t, a.ReportChat(ctx, "customer", s.branchID, cust, 0, "spam", "", true))
	if n := countOf(t, `SELECT count(*) FROM card_optouts WHERE customer_id=$1 AND branch_id=$2 AND via='report'`, cust, s.branchID); n != 1 {
		t.Fatalf("the report said no more offers: %d", n)
	}
}

func mainBrand(t *testing.T, branchID int64) int64 {
	t.Helper()
	return int64(countOf(t, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, branchID))
}

// "Send to…" a few customers: each gets a message of their own, sent by
// this system as the store and signed; who cannot get it is said why (§7.1).
func TestCardSendPick(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	im := withLoopIM(t)
	owner := ownerID(t, s)
	bIM := fmt.Sprintf("b_%d", s.branchID)
	near, far, never, said := newCust(t), newCust(t), newCust(t), newCust(t)
	for _, c := range []int64{near, far, said} {
		chatText(t, fmt.Sprintf("c_%d", c), bIM, "你好", "")
	}
	quiet(t, s.branchID, far, 3)
	quiet(t, s.branchID, said, 3)
	_, err := a.DB.Exec(ctx, `INSERT INTO card_optouts (customer_id, branch_id, brand_id, via) VALUES ($1,$2,$3,'settings')`,
		said, s.branchID, mainBrand(t, s.branchID))
	noErr(t, err)
	in := app.CardSendIn{Mode: "pick", Cards: []app.CardRef{{K: "item", ID: s.chicken}}, Note: "今天新上的",
		Customers: []int64{near, far, never, said}, DryRun: true}

	// a dry run says who gets it and who does not
	out, err := a.SendCards(ctx, s.branchID, owner, false, in, "")
	noErr(t, err)
	if out.Send != 2 || out.Skipped["no_chat"] != 1 || out.Skipped["opted_out"] != 1 || len(im.from(bIM)) != 0 {
		t.Fatalf("dry run: %+v, sent %v", out, im.from(bIM))
	}

	// sent: the cards, then the sentence, to each
	in.DryRun = false
	key := uniq("idem")
	out, err = a.SendCards(ctx, s.branchID, owner, false, in, key)
	noErr(t, err)
	if out.ID == 0 || out.Status != "done" || out.Send != 2 || len(out.Results) != 4 || len(im.from(bIM)) != 4 {
		t.Fatalf("pick: %+v, sent %v", out, im.from(bIM))
	}
	nearMsg, nearPromo := lastStoreCards(t, s.branchID, near)
	_, farPromo := lastStoreCards(t, s.branchID, far)
	if nearPromo || !farPromo {
		t.Fatalf("an answer for the one who wrote, an offer for the one who did not: %v %v", nearPromo, farPromo)
	}
	if n := countOf(t, `SELECT count(*) FROM chat_messages m JOIN chat_threads t ON t.id=m.thread_id
		WHERE t.branch_id=$1 AND t.customer_id=$2 AND m.sender='store' AND m.staff_user_id=$3`, s.branchID, near, owner); n != 2 {
		t.Fatalf("the cards and the sentence, under the name of who sent them: %d", n)
	}
	if n := countOf(t, `SELECT count(*) FROM card_promos WHERE customer_id=$1 AND send_id=$2 AND im_msg_id IS NOT NULL`, far, out.ID); n != 1 {
		t.Fatalf("the offer counts, with its message: %d", n)
	}
	if n := countOf(t, `SELECT count(*) FROM card_send_targets WHERE send_id=$1 AND client_msg_id=$2`, out.ID, nearMsg); n != 1 {
		t.Fatal("the customer's line knows the message")
	}

	// the same tap again: the same sending, nothing more sent
	again, err := a.SendCards(ctx, s.branchID, owner, false, in, key)
	noErr(t, err)
	if again.ID != out.ID || len(im.from(bIM)) != 4 {
		t.Fatalf("repeated: %d (first %d), sent %d", again.ID, out.ID, len(im.from(bIM)))
	}
	// the second offer of the week to the far one is left out
	in.Customers = []int64{far}
	out2, err := a.SendCards(ctx, s.branchID, owner, false, in, "")
	noErr(t, err)
	if out2.Send != 0 || out2.Skipped["week"] != 1 {
		t.Fatalf("a second offer this week: %+v", out2)
	}

	// the customer opens the card: the store's page counts it
	noErr(t, a.NoteCardEvent(ctx, near, app.CardEvent{Chat: "chat", Slug: s.slug, Msg: nearMsg, K: "item", ID: s.chicken}, "open"))
	list, err := a.CardSends(ctx, s.branchID)
	noErr(t, err)
	if len(list.Sends) != 2 || list.Sends[1].ID != out.ID || list.Sends[1].Sent != 2 || list.Sends[1].Opened != 1 || list.Sends[1].Preview == "" {
		t.Fatalf("sent page: %+v", list.Sends)
	}
	detail, err := a.CardSendOf(ctx, s.branchID, out.ID)
	noErr(t, err)
	if len(detail.Targets) != 4 {
		t.Fatalf("detail: %+v", detail.Targets)
	}

	// the picker says what ticking each one does
	rs, err := a.CardRecipients(ctx, s.branchID, "", true)
	noErr(t, err)
	would := map[int64]string{}
	for _, r := range rs {
		would[r.CustomerID] = r.Would
	}
	if would[near] != "" || would[far] != "week" || would[said] != "opted_out" {
		t.Fatalf("recipients: %v", would)
	}

	// nobody else sends as a sending: a made-up signature is refused
	ex := fmt.Sprintf(`{"send":%d,"uid":%d,"n":"x","at":%d,"sig":"00"}`, out.ID, owner, time.Now().Unix())
	_, err = chatCards(t, bIM, fmt.Sprintf("c_%d", never), []app.CardRef{{K: "item", ID: s.chicken}}, ex)
	wantCode(t, err, "FORBIDDEN")
	// …and an order taker may pick but not send to conditions
	_, err = a.SendCards(ctx, s.branchID, owner, false, app.CardSendIn{Mode: "target", Cards: in.Cards, DryRun: true}, "")
	wantCode(t, err, "FORBIDDEN")
}

func newCust(t *testing.T) int64 {
	t.Helper()
	id, _ := customer(t)
	return id
}

// Sending to conditions: who the conditions find, who is left out and why,
// the day's number, quiet sending by the worker, the platform's pause and
// the brake (§7.2, §8.2, §8.5).
func TestCardSendTarget(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	im := withLoopIM(t)
	owner := ownerID(t, s)
	bIM := fmt.Sprintf("b_%d", s.branchID)
	var cs []int64
	for i := 0; i < 7; i++ {
		c := newCust(t)
		chatText(t, fmt.Sprintf("c_%d", c), bIM, "你好", "")
		quiet(t, s.branchID, c, 10)
		cs = append(cs, c)
	}
	quiet(t, s.branchID, cs[0], 2)   // wrote 2 days ago
	quiet(t, s.branchID, cs[6], 100) // too long ago: not found
	noErr(t, a.SetPromoOn(ctx, cs[1], false))
	_, err := a.DB.Exec(ctx, `INSERT INTO chat_blocks (customer_id, branch_id) VALUES ($1,$2)`, cs[2], s.branchID)
	noErr(t, err)
	// someone who ordered by phone without an account
	o := s.place(t, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}}})
	_, err = a.DB.Exec(ctx, `UPDATE orders SET customer_id=NULL, customer_phone=$2 WHERE id=$1`, o.ID, fmt.Sprintf("+63%010d", time.Now().UnixNano()%1e10))
	noErr(t, err)

	in := app.CardSendIn{Mode: "target", Cards: []app.CardRef{{K: "coupon", ID: claimBatch(t, s)}}, DryRun: true}
	out, err := a.SendCards(ctx, s.branchID, owner, true, in, "")
	noErr(t, err)
	// 6 who wrote within 90 days, 1 number without an account; 2 left out
	if out.Matched != 7 || out.Send != 4 || out.Skipped["promo_off"] != 1 || out.Skipped["blocked"] != 1 || out.Skipped["no_account"] != 1 ||
		out.Quota == nil || out.Quota.Limit != 200 || out.Quota.Left != 200 || out.Rules == nil || out.Rules.ReachDays != 90 || out.Rules.QuietFrom != 21 {
		t.Fatalf("dry run: %+v %+v", out, out.Quota)
	}
	if len(out.Who["blocked"]) != 1 || out.Who["blocked"][0].CustomerID != cs[2] {
		t.Fatalf("who: %+v", out.Who)
	}
	in.Filters.ChatDays = 7
	out, err = a.SendCards(ctx, s.branchID, owner, true, in, "")
	noErr(t, err)
	if out.Matched != 1 || out.Send != 1 {
		t.Fatalf("wrote within 7 days: %+v", out)
	}
	in.Filters.ChatDays = 0

	// the day's number: 3 today
	_, err = a.DB.Exec(ctx, `UPDATE branches SET card_send_day=3 WHERE id=$1`, s.branchID)
	noErr(t, err)
	in.DryRun = false
	out, err = a.SendCards(ctx, s.branchID, owner, true, in, uniq("idem"))
	noErr(t, err)
	if out.Send != 3 || out.Skipped["quota"] != 1 || out.Status != "sending" || len(im.from(bIM)) != 0 {
		t.Fatalf("to conditions: %+v", out)
	}
	// the worker sends them, outside the quiet hours of the store's day
	_, err = a.DB.Exec(ctx, `UPDATE branches SET timezone='UTC' WHERE id=$1`, s.branchID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO card_send_settings (id, quiet_from, quiet_to) VALUES (true, $1, $1)
		ON CONFLICT (id) DO UPDATE SET quiet_from=EXCLUDED.quiet_from, quiet_to=EXCLUDED.quiet_to`, 0)
	noErr(t, err)
	defer func() { _, _ = a.DB.Exec(ctx, `DELETE FROM card_send_settings`) }()
	noErr(t, a.RunJobs(ctx))
	if len(im.from(bIM)) != 3 {
		t.Fatalf("sent by the worker: %v", im.from(bIM))
	}
	list, err := a.CardSends(ctx, s.branchID)
	noErr(t, err)
	if list.Sends[0].Status != "done" || list.Sends[0].Sent != 3 || list.State.Quota.Left != 0 {
		t.Fatalf("after: %+v %+v", list.Sends[0], list.State.Quota)
	}
	if n := countOf(t, `SELECT count(*) FROM chat_messages m JOIN chat_threads t ON t.id=m.thread_id
		WHERE t.branch_id=$1 AND m.sender='store' AND m.kind='cards' AND m.promo`, s.branchID); n != 3 {
		t.Fatalf("each an offer: %d", n)
	}
	// nobody is left for today
	in.DryRun = true
	out, err = a.SendCards(ctx, s.branchID, owner, true, in, "")
	noErr(t, err)
	if out.Send != 0 {
		t.Fatalf("the day's number is used: %+v", out)
	}

	// the platform pauses the store
	actor := app.AdminActor{ID: owner}
	noErr(t, a.AdminPauseCardSend(ctx, actor, s.branchID, 3, "too many"))
	_, err = a.SendCards(ctx, s.branchID, owner, true, app.CardSendIn{Mode: "target", Cards: in.Cards}, "")
	wantCode(t, err, "CARD_SEND_PAUSED")
	out, err = a.SendCards(ctx, s.branchID, owner, true, in, "")
	noErr(t, err)
	if out.Pause == nil || out.Pause.By != "platform" {
		t.Fatalf("a dry run says the store is paused: %+v", out.Pause)
	}
	noErr(t, a.AdminPauseCardSend(ctx, actor, s.branchID, 0, ""))
	adm, err := a.AdminCardSends(ctx, s.branchID)
	noErr(t, err)
	if len(adm.Stores) != 1 || adm.Stores[0].Reached != 3 || adm.Stores[0].PausedUntil != nil || len(adm.Sends) != 1 {
		t.Fatalf("platform: %+v", adm.Stores)
	}

	// the brake: of the customers who had an offer this week, at least 5 and
	// more than 5% said no more or reported the store
	reached := map[int64]bool{}
	rows, err := a.DB.Query(ctx, `SELECT customer_id FROM card_promos WHERE branch_id=$1`, s.branchID)
	noErr(t, err)
	for rows.Next() {
		var id int64
		noErr(t, rows.Scan(&id))
		reached[id] = true
	}
	rows.Close()
	sayNo := func(c int64) {
		t.Helper()
		var msg string
		noErr(t, a.DB.QueryRow(ctx, `SELECT m.client_msg_id FROM chat_messages m JOIN chat_threads t ON t.id=m.thread_id
			WHERE t.branch_id=$1 AND t.customer_id=$2 AND m.kind='cards' ORDER BY m.id DESC LIMIT 1`, s.branchID, c).Scan(&msg))
		_, err := a.CardOptOut(ctx, c, s.slug, msg)
		noErr(t, err)
	}
	for c := range reached {
		sayNo(c)
		if p, _ := pauseBy(t, s.branchID); p != "" {
			t.Fatalf("paused after fewer than 5 said no: %q", p)
		}
	}
	// reports from customers who never had an offer do not count (§8.5)
	for _, c := range []int64{cs[1], cs[2]} {
		noErr(t, a.ReportChat(ctx, "customer", s.branchID, c, 0, "spam", "", false))
	}
	if p, _ := pauseBy(t, s.branchID); p != "" {
		t.Fatalf("3 of the reached said no, 2 others reported: not the brake, got %q", p)
	}
	// two more get an offer, picked one by one, and report the store
	var more []int64
	for _, c := range []int64{cs[0], cs[3], cs[4], cs[5], cs[6]} {
		if !reached[c] {
			more = append(more, c)
		}
	}
	more = more[:2]
	out, err = a.SendCards(ctx, s.branchID, owner, true, app.CardSendIn{Mode: "pick", Cards: in.Cards, Customers: more}, uniq("idem"))
	noErr(t, err)
	if out.Send != 2 || countOf(t, `SELECT count(DISTINCT customer_id) FROM card_promos WHERE branch_id=$1`, s.branchID) != 5 {
		t.Fatalf("two more offers: %+v", out)
	}
	noErr(t, a.ReportChat(ctx, "customer", s.branchID, more[0], 0, "spam", "", false))
	if p, _ := pauseBy(t, s.branchID); p != "" {
		t.Fatalf("4 of 5 reached: below the brake's 5, got %q", p)
	}
	noErr(t, a.ReportChat(ctx, "customer", s.branchID, more[1], 0, "spam", "", false))
	if by, _ := pauseBy(t, s.branchID); by != "brake" {
		t.Fatalf("5 of the 5 reached said no or reported: paused by the brake, got %q", by)
	}
	adm, err = a.AdminCardSends(ctx, s.branchID)
	noErr(t, err)
	if st := adm.Stores[0]; st.Reached != 5 || st.OptedOut != 3 || st.Reported != 2 || st.PauseBy != "brake" {
		t.Fatalf("platform after the brake: %+v", st)
	}
}

func pauseBy(t *testing.T, branchID int64) (string, *time.Time) {
	t.Helper()
	var by string
	var until *time.Time
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT card_send_pause_by, card_send_paused_until FROM branches WHERE id=$1`, branchID).
		Scan(&by, &until))
	return by, until
}

// claimBatch is a coupon of the store that customers claim.
func claimBatch(t *testing.T, s *store) int64 {
	t.Helper()
	id, err := testApp.SaveStoreBatch(context.Background(), s.branchID, 0, app.CouponBatchInput{Name: "满100减15", Kind: app.CouponStoreThreshold,
		Value: 1500, Threshold: 10000, ValidDays: 7}, s.staff)
	noErr(t, err)
	return id
}

// from is what the chat server sent from an account.
func (l *loopIM) from(who string) []string {
	out := []string{}
	for _, s := range l.sent {
		if strings.HasPrefix(s, who+">") {
			out = append(out, s)
		}
	}
	return out
}
