package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// A 商家拼单 paid first (docs/MERCHANT_GROUP_ORDER_DESIGN.md §20.4,
// SJ42–SJ47). The amounts of SJ-S5 and B-S81 are in balance_check_test.go,
// worked out by hand in docs/PRICING_CHECK.md §4 and docs/BALANCE_CHECK.md §4.

// payWord is the store's word on the order's latest transfer.
func payWord(t *testing.T, orderID int64, ok bool) app.RunPayDecision {
	t.Helper()
	d := app.RunPayDecision{OK: &ok, Claim: -1}
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT coalesce(max(id), -1) FROM order_pay_claims WHERE order_id=$1`, orderID).Scan(&d.Claim))
	return d
}

// payCode makes the store one of the Philippines (its online ways are the
// country's) and puts up its GCash code, holder 河马小馆. It answers GCash.
func (r *runShop) payCode(t *testing.T) int64 {
	t.Helper()
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH' WHERE id=$1`, r.branchID)
	noErr(t, err)
	file, err := a.AddStorePayFile(ctx, r.branchID, r.owner.ID, 0, app.Upload{Data: smallJPEG(t)})
	noErr(t, err)
	_, err = a.SaveStorePayCode(ctx, r.branchID, gcash(t), r.owner, app.StorePayCodeIn{FileID: file, Holder: "河马小馆", Account: "0917 000 0000"})
	noErr(t, err)
	return gcash(t)
}

// proof is a customer's screenshot of a transfer for the order behind token.
func proof(t *testing.T, token string, customerID int64) int64 {
	t.Helper()
	id, err := testApp.AddRunPayProof(context.Background(), token, customerID, app.Upload{Data: smallJPEG(t)})
	noErr(t, err)
	return id
}

// SJ42, SJ43, SJ45, SJ46: the store's codes, what a customer sends, what the
// store says of it, and what an order paid takes no more of.
func TestGroupRunPayFirst(t *testing.T) {
	r := newRunShop(t)
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE branches SET country_code='PH' WHERE id=$1`, r.branchID)
	noErr(t, err)
	lat, lng := r.lat, r.lng
	first := app.GroupRunIn{Mode: "drop", PlaceName: "Tower", PlaceLat: &lat, PlaceLng: &lng, ServeAt: r.serve, Fee: 1000, Pay: "first"}

	// paid first needs a code to transfer to (SJ42)
	_, err = a.StartGroupRun(ctx, r.branchID, r.owner, first)
	wantCode(t, err, "RUN_NO_CODE")
	bad := first
	bad.Pay = "later"
	_, err = a.StartGroupRun(ctx, r.branchID, r.owner, bad)
	wantCode(t, err, "VALIDATION")

	// the codes (SJ43): of the ways the store takes, a picture each
	codes, err := a.StorePayCodes(ctx, r.branchID)
	noErr(t, err)
	if len(codes) == 0 || codes[0].FileID != 0 {
		t.Fatalf("the store's ways before any code: %s", toJSON(t, codes))
	}
	_, err = a.AddStorePayFile(ctx, r.branchID, r.owner.ID, 0, app.Upload{Data: []byte("not a picture")})
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveStorePayCode(ctx, r.branchID, gcash(t), r.owner, app.StorePayCodeIn{FileID: 0})
	wantCode(t, err, "VALIDATION")
	other := newRunShop(t)
	theirs, err := a.AddStorePayFile(ctx, other.branchID, other.owner.ID, 0, app.Upload{Data: smallJPEG(t)})
	noErr(t, err)
	_, err = a.SaveStorePayCode(ctx, r.branchID, gcash(t), r.owner, app.StorePayCodeIn{FileID: theirs})
	wantCode(t, err, "VALIDATION")
	file, err := a.AddStorePayFile(ctx, r.branchID, r.owner.ID, 0, app.Upload{Data: smallJPEG(t)})
	noErr(t, err)
	_, err = a.SaveStorePayCode(ctx, r.branchID, gcash(t), r.owner, app.StorePayCodeIn{FileID: file, Holder: strings.Repeat("河", 31)})
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveStorePayCode(ctx, r.branchID, 1_000_000, r.owner, app.StorePayCodeIn{FileID: file})
	wantCode(t, err, "VALIDATION")
	gc := r.payCode(t)
	if _, err := a.StorePayFile(ctx, r.owner, r.branchID, theirs); err == nil {
		t.Fatal("a store reads another's code")
	}

	run, err := a.StartGroupRun(ctx, r.branchID, r.owner, first)
	noErr(t, err)
	if run.Pay != "first" {
		t.Fatalf("the run: %s", toJSON(t, run))
	}
	annID, ann := customer(t)
	bobID, bob := customer(t)

	// Ann orders: 150.00 + 10.00, nothing from a balance, nothing at the door
	q, err := r.runQuote(t, run, ann, nil, runLine(r.rice, 1))
	noErr(t, err)
	if q.Run == nil || q.Run.Pay != "first" || q.Totals.Total != 16000 {
		t.Fatalf("the quote: %s", toJSON(t, q.Run))
	}
	p, err := a.PlaceOrder(ctx, r.slug, ann, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann", CashTender: i64(100000)})
	noErr(t, err)
	tok := p.AccessToken
	o, err := a.OrderByToken(ctx, tok)
	noErr(t, err)
	checked(t, "placed, paid first", o.ID)
	noErr(t, a.CustomerOrderView(ctx, o))
	if o.CashTender != nil || o.RunPay == nil || o.RunPay.Due != 16000 || o.RunPay.Paid || len(o.RunPay.Ways) != 1 ||
		o.RunPay.Ways[0].ChannelID != gc || o.RunPay.Ways[0].Holder != "河马小馆" || o.RunPay.Claim != nil {
		t.Fatalf("Ann's order: tender %v, %s", o.CashTender, toJSON(t, o.RunPay))
	}
	if _, err := a.RunPayCode(ctx, tok, annID, gc); err != nil {
		t.Fatalf("Ann reads the code: %v", err)
	}
	_, err = a.RunPayCode(ctx, tok, bobID, gc)
	wantCode(t, err, "NOT_YOURS")

	// what she sends (SJ45): a screenshot of hers, to one of the ways, of what is due
	pic := proof(t, tok, annID)
	_, err = a.ClaimRunPay(ctx, tok, annID, app.RunPayIn{ChannelID: gc + 1_000_000, ProofID: pic})
	wantCode(t, err, "VALIDATION")
	_, err = a.ClaimRunPay(ctx, tok, annID, app.RunPayIn{ChannelID: gc})
	wantCode(t, err, "VALIDATION")
	_, err = a.ClaimRunPay(ctx, tok, annID, app.RunPayIn{ChannelID: gc, ProofID: pic, Amount: i64(15000)})
	wantCode(t, err, "PAY_CHANGED")
	_, err = a.ClaimRunPay(ctx, tok, annID, app.RunPayIn{ChannelID: gc, ProofID: pic, Ref: strings.Repeat("1", 41)})
	wantCode(t, err, "VALIDATION")
	_, err = a.ClaimRunPay(ctx, tok, bobID, app.RunPayIn{ChannelID: gc, ProofID: pic})
	wantCode(t, err, "NOT_YOURS")
	o, err = a.ClaimRunPay(ctx, tok, annID, app.RunPayIn{ChannelID: gc, ProofID: pic, Ref: "GC-778", Amount: i64(16000)})
	noErr(t, err)
	checked(t, "transfer sent", o.ID)
	_, err = a.ClaimRunPay(ctx, tok, annID, app.RunPayIn{ChannelID: gc, ProofID: pic})
	wantCode(t, err, "RUN_PAY_WAITING")
	_, err = a.AddRunPayProof(ctx, tok, annID, app.Upload{Data: smallJPEG(t)})
	wantCode(t, err, "RUN_PAY_WAITING")
	// sent, it takes nothing more (SJ46)
	_, err = a.CustomerAddon(ctx, tok, uniq("k"), app.AddonInput{Items: []app.QuoteLineInput{runLine(r.tea, 1)}})
	wantCode(t, err, "RUN_PAID")
	rows, err := a.GroupRunOrders(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	if len(rows) != 1 || rows[0].Due != 16000 || rows[0].Paid || rows[0].Claim == nil || rows[0].Claim.Status != "submitted" ||
		rows[0].Claim.Amount != 16000 || rows[0].Claim.Method != "GCash" || rows[0].Claim.Ref != "GC-778" {
		t.Fatalf("the store's list: %s", toJSON(t, rows))
	}
	if _, err := a.StorePayFile(ctx, r.owner, r.branchID, rows[0].Claim.FileID); err != nil {
		t.Fatalf("the store reads the screenshot: %v", err)
	}
	// not seen: she may send again; the order is as it was
	_, err = a.DecideRunPay(ctx, r.branchID, run.ID+1, o.ID, payWord(t, o.ID, false), r.owner)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.DecideRunPay(ctx, r.branchID, run.ID, o.ID, payWord(t, o.ID, false), r.owner)
	noErr(t, err)
	checked(t, "transfer not seen, before the deadline", o.ID)
	if st, _ := orderState(t, o.ID); st != "pending" {
		t.Fatalf("a transfer not seen before the deadline: %s", st)
	}
	_, err = a.DecideRunPay(ctx, r.branchID, run.ID, o.ID, payWord(t, o.ID, true), r.owner)
	wantCode(t, err, "INVALID_STATE")
	o, err = a.ClaimRunPay(ctx, tok, annID, app.RunPayIn{ChannelID: gc, ProofID: proof(t, tok, annID), Ref: "GC-779"})
	noErr(t, err)
	_, err = a.DecideRunPay(ctx, r.branchID, run.ID, o.ID, payWord(t, o.ID, true), r.owner)
	noErr(t, err)
	o, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	checked(t, "transfer seen", o.ID)
	var method, payMethod string
	var received int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT payment_method, pay_method, amount_received FROM orders WHERE id=$1`, o.ID).Scan(&method, &payMethod, &received))
	if o.PaymentStatus != "paid" || method != "prepaid" || payMethod != "GCash" || received != 16000 {
		t.Fatalf("paid by transfer: %s, %s, %s, %d", o.PaymentStatus, method, payMethod, received)
	}
	if st, _ := orderState(t, o.ID); st != "pending" {
		t.Fatalf("paid before the deadline: %s", st)
	}
	// paid, the code is no longer shown
	_, err = a.RunPayCode(ctx, tok, annID, gc)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.CustomerAddon(ctx, tok, uniq("k"), app.AddonInput{Items: []app.QuoteLineInput{runLine(r.tea, 1)}})
	wantCode(t, err, "RUN_PAID")
	// and her order's page has no 加单 (as it is read with others, loadBatches)
	if v, err := a.OrderByToken(ctx, tok); err != nil || v.Addon == nil || v.Addon.Open || v.Addon.Why != "run_paid" {
		t.Fatalf("her page after paying: %v %s", err, toJSON(t, v.Addon))
	}

	// Bob sends a screenshot the store does not look at before the deadline
	b := r.place(t, run, bob, runLine(r.tea, 1))
	btok := r.token
	bobPic := proof(t, btok, bobID)
	_, err = a.ClaimRunPay(ctx, btok, bobID, app.RunPayIn{ChannelID: gc, ProofID: bobPic})
	noErr(t, err)
	// the way of being paid stays once people ordered (SJ42)
	edit := first
	edit.Pay = "any"
	_, err = a.EditGroupRun(ctx, r.branchID, run.ID, r.owner, edit)
	wantCode(t, err, "RUN_LOCKED")

	_, err = a.CloseGroupRunNow(ctx, r.branchID, run.ID, r.owner)
	noErr(t, err)
	if st, _ := orderState(t, o.ID); st != "accepted" {
		t.Fatalf("Ann's paid order at the deadline: %s", st)
	}
	checked(t, "accepted at the deadline", o.ID)
	if st, _ := orderState(t, b.ID); st != "pending" {
		t.Fatalf("Bob's order, its transfer not looked at: %s", st)
	}
	// it is not sent again by the clock, nor accepted by hand unpaid (SJ47)
	n, err := a.RunGroupRunClock(ctx)
	noErr(t, err)
	if n != 0 {
		t.Fatalf("the clock answered %d orders again", n)
	}
	_, err = a.Accept(ctx, b.ID, 0, r.staff)
	wantCode(t, err, "RUN_UNPAID")
	// after the deadline it cannot be sent again: one not seen is cancelled
	_, err = a.ClaimRunPay(ctx, btok, bobID, app.RunPayIn{ChannelID: gc, ProofID: bobPic})
	wantCode(t, err, "RUN_CLOSED")
	_, err = a.DecideRunPay(ctx, r.branchID, run.ID, b.ID, payWord(t, b.ID, false), r.owner)
	noErr(t, err)
	if st, why := orderState(t, b.ID); st != "cancelled" || why != "拼单要先付款：商家没收到转账" {
		t.Fatalf("Bob's order, the transfer not seen after the deadline: %s %q", st, why)
	}
	checked(t, "cancelled, transfer not seen", b.ID)

	// taken down, a code is offered no more
	_, err = a.RemoveStorePayCode(ctx, r.branchID, gc, r.owner)
	noErr(t, err)
	_, err = a.StartGroupRun(ctx, r.branchID, r.owner, func() app.GroupRunIn {
		in := first
		in.ServeAt = r.serve.Add(time.Hour)
		return in
	}())
	wantCode(t, err, "RUN_NO_CODE")
}
