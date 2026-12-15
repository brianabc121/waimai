package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/pricing"
)

// The parcels' third batch (售后风控, docs/PARCEL_DESIGN.md §4.9, §5.7, §6.3,
// §8.4, §18): problem parcels decided, sent back to their sellers, kept too
// long; claims; the receiver's ID; the merged reminders; the platform's watch.

// lastNews is the customer's latest message about parcels: its key and words.
func lastNews(t *testing.T, customerID int64) (string, map[string]string) {
	t.Helper()
	var key string
	var args map[string]string
	err := testApp.DB.QueryRow(context.Background(), `SELECT msg_key, msg_args FROM customer_messages
		WHERE customer_id=$1 AND msg_key LIKE 'order.parcel%' ORDER BY id DESC LIMIT 1`, customerID).Scan(&key, &args)
	if err != nil {
		return "", nil
	}
	return key, args
}

func parcelStatusOf(t *testing.T, id int64) string {
	t.Helper()
	var st string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT status FROM parcels WHERE id=$1`, id).Scan(&st))
	return st
}

// A problem parcel: the customer decides; nobody does and the store's
// default comes; a banned one is never sent.
func TestParcelProblems(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	c := s.join(t, "Pia")
	banned := s.stored(t, c, 800, 0, 0)
	_, err := a.SetParcelProblem(ctx, s.branchID, banned, "banned", "锂电池", s.staff)
	noErr(t, err)
	if k, _ := lastNews(t, c.id); k != "order.parcel_problem" {
		t.Fatalf("told %q", k)
	}
	_, err = a.DecideProblem(ctx, s.slug, "", c.phone, banned, "ship")
	wantCode(t, err, "BANNED_PARCEL")
	v, err := a.DecideProblem(ctx, s.slug, "", c.phone, banned, "dispose")
	noErr(t, err)
	if v.Status != "disposed" {
		t.Fatalf("disposed: %+v", v)
	}
	_, err = a.DecideProblem(ctx, s.slug, "", c.phone, banned, "dispose")
	wantCode(t, err, "INVALID_STATE")

	damaged := s.stored(t, c, 800, 0, 0)
	_, err = a.SetParcelProblem(ctx, s.branchID, damaged, "damaged", "外箱破", s.staff)
	noErr(t, err)
	// someone else's parcel is not theirs to decide
	other := s.join(t, "Oz")
	_, err = a.DecideProblem(ctx, s.slug, "", other.phone, damaged, "ship")
	wantCode(t, err, "INVALID_STATE")
	v, err = a.DecideProblem(ctx, s.slug, "", c.phone, damaged, "ship")
	noErr(t, err)
	if v.Status != "stored" || v.Problem != "" {
		t.Fatalf("shipped as is: %+v", v)
	}

	// nobody decides: reminded on day 5, the store's default on day 8
	aged := func(id int64, days int) {
		_, err := a.DB.Exec(ctx, `UPDATE parcels SET problem_at = now() - make_interval(days => $2) WHERE id=$1`, id, days)
		noErr(t, err)
	}
	quiet := s.stored(t, c, 800, 0, 0)
	_, err = a.SetParcelProblem(ctx, s.branchID, quiet, "mismatch", "和预报不一样", s.staff)
	noErr(t, err)
	aged(quiet, 6)
	noErr(t, a.ParcelClock(ctx))
	if k, args := lastNews(t, c.id); k != "order.parcel_problem_remind" || args["days"] != "2" {
		t.Fatalf("reminded %q %v", k, args)
	}
	noErr(t, a.ParcelClock(ctx)) // once only
	var reminders int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND msg_key='order.parcel_problem_remind'`,
		c.id).Scan(&reminders))
	if reminders != 1 {
		t.Fatalf("%d reminders", reminders)
	}
	aged(quiet, 8)
	noErr(t, a.ParcelClock(ctx))
	if st := parcelStatusOf(t, quiet); st != "disposed" {
		t.Fatalf("the default (dispose): %s", st)
	}
	if k, _ := lastNews(t, c.id); k != "order.parcel_disposed" {
		t.Fatalf("told %q", k)
	}

	// a store that ships by default: still never a banned parcel
	set, err := a.ParcelSettingsOf(ctx, s.branchID)
	noErr(t, err)
	set.ProblemDefault = "ship"
	_, err = a.SaveParcelSettings(ctx, s.branchID, set, s.owner)
	noErr(t, err)
	ok := s.stored(t, c, 800, 0, 0)
	_, err = a.SetParcelProblem(ctx, s.branchID, ok, "confirm", "请确认是不是你的", s.staff)
	noErr(t, err)
	bad := s.stored(t, c, 800, 0, 0)
	_, err = a.SetParcelProblem(ctx, s.branchID, bad, "banned", "刀具", s.staff)
	noErr(t, err)
	aged(ok, 8)
	aged(bad, 8)
	noErr(t, a.ParcelClock(ctx))
	if parcelStatusOf(t, ok) != "stored" || parcelStatusOf(t, bad) != "disposed" {
		t.Fatalf("ship by default: %s, banned %s", parcelStatusOf(t, ok), parcelStatusOf(t, bad))
	}
}

// Kept nearly as long as the store keeps parcels: told 7 and 2 days before,
// then let go; a parcel somebody asks for is kept.
func TestParcelKeptTooLong(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	c := s.join(t, "Kai")
	p := s.stored(t, c, 800, 0, 84)
	noErr(t, a.ParcelClock(ctx))
	if k, args := lastNews(t, c.id); k != "order.parcel_expiry" || args["days"] != "6" {
		t.Fatalf("7 days before: %q %v", k, args)
	}
	_, err := a.DB.Exec(ctx, `UPDATE parcels SET stored_at = now() - interval '89 days' WHERE id=$1`, p)
	noErr(t, err)
	noErr(t, a.ParcelClock(ctx))
	// told a day before the last: it is let go no sooner than 2 days after
	// this word, and told so (review 5b80f72 B15a-9)
	if k, args := lastNews(t, c.id); k != "order.parcel_expiry" || args["days"] != "2" {
		t.Fatalf("2 days before: %q %v", k, args)
	}
	var marks int
	noErr(t, a.DB.QueryRow(ctx, `SELECT expiry_reminded FROM parcels WHERE id=$1`, p).Scan(&marks))
	if marks != 2 {
		t.Fatalf("reminded mark %d", marks)
	}
	// past the days, but told only just now: kept two days from the last
	// word (review 5b80f72 B15a-9)
	_, err = a.DB.Exec(ctx, `UPDATE parcels SET stored_at = now() - interval '91 days' WHERE id=$1`, p)
	noErr(t, err)
	noErr(t, a.ParcelClock(ctx))
	if st := parcelStatusOf(t, p); st != "stored" {
		t.Fatalf("let go the moment it was told: %s", st)
	}
	_, err = a.DB.Exec(ctx, `UPDATE parcels SET expiry_reminded_at = now() - interval '2 days' WHERE id=$1`, p)
	noErr(t, err)
	noErr(t, a.ParcelClock(ctx))
	if st := parcelStatusOf(t, p); st != "disposed" {
		t.Fatalf("past the days: %s", st)
	}
	if k, _ := lastNews(t, c.id); k != "order.parcel_disposed" {
		t.Fatalf("told %q", k)
	}
}

// 退回卖家: a shipment of its own with the store's fee and the storage past
// the free days (S58 e), no coupon, paid before it goes; sent; and one left
// unpaid lapses back to the warehouse.
func TestParcelReturn(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	set, err := a.ParcelSettingsOf(ctx, s.branchID)
	noErr(t, err)
	set.ReturnFee = 8000
	_, err = a.SaveParcelSettings(ctx, s.branchID, set, s.owner)
	noErr(t, err)
	c := s.join(t, "Rae")
	p := s.stored(t, c, 900, 0, 40)
	_, err = a.SetParcelProblem(ctx, s.branchID, p, "mismatch", "颜色不对", s.staff)
	noErr(t, err)
	to := app.ReturnTo{Name: "淘宝卖家", Phone: "13900000000", Address: "浙江省杭州市余杭区 1 号"}
	_, err = a.RequestReturn(ctx, s.slug, "", c.phone, uniq("k"), app.ReturnRequest{ParcelID: p})
	wantCode(t, err, "VALIDATION")
	key := uniq("k")
	placed, err := a.RequestReturn(ctx, s.slug, "", c.phone, key, app.ReturnRequest{ParcelID: p, To: to, Note: "退货单号见备注"})
	noErr(t, err)
	again, err := a.RequestReturn(ctx, s.slug, "", c.phone, key, app.ReturnRequest{ParcelID: p, To: to, Note: "退货单号见备注"})
	noErr(t, err)
	if again.OrderID != placed.OrderID {
		t.Fatalf("a retry placed another: %d %d", again.OrderID, placed.OrderID)
	}
	o := s.shipment(t, placed.AccessToken)
	// JY6 80.00 a parcel; JY7 40 days, 30 free: 10 × 5.00 = 50.00
	wantTotal(t, "return quoted", o, 13000)
	if o.Parcel.Kind != "return" || o.Parcel.Status != "quoted" || o.Parcel.ReturnTo == nil || len(o.Parcel.Boxes) != 0 ||
		parcelStatusOf(t, p) != "returning" {
		t.Fatalf("return %+v, parcel %s", o.Parcel, parcelStatusOf(t, p))
	}
	checked(t, "return quoted", o.ID)
	_, err = a.PackShipment(ctx, s.branchID, o.ID, app.PackInput{Boxes: []pricing.Box{{WeightG: 900, L: 10, W: 10, H: 10}}}, s.staff)
	wantCode(t, err, "RETURN_SHIPMENT")
	_, err = a.ChangeLine(ctx, o.ID, s.air, s.staff)
	wantCode(t, err, "RETURN_SHIPMENT")
	cp := s.parcelCoupon(t, c.id, 1000, 0)
	_, err = a.PayParcel(ctx, placed.AccessToken, c.phone, app.ParcelPayInput{CouponIDs: []int64{cp}, Way: "transfer", ChannelID: gcash(t), Ref: "x"})
	wantCode(t, err, "VALIDATION")
	_, err = a.MarkReturned(ctx, s.branchID, o.ID, app.ReturnSent{Courier: "中通", Tracking: "ZT1"}, s.staff)
	wantCode(t, err, "INVALID_STATE")
	o, err = a.RecordParcelPay(ctx, s.branchID, o.ID, app.ParcelStaffPay{Type: "cash"}, s.staff)
	noErr(t, err)
	checked(t, "return paid", o.ID)
	list, err := a.ParcelOrders(ctx, s.branchID, "returns", "")
	noErr(t, err)
	if len(list) != 1 || list[0].ID != o.ID {
		t.Fatalf("returns to send: %d", len(list))
	}
	_, err = a.MarkReturned(ctx, s.branchID, o.ID, app.ReturnSent{Courier: "中通"}, s.staff)
	wantCode(t, err, "VALIDATION")
	o, err = a.MarkReturned(ctx, s.branchID, o.ID, app.ReturnSent{Courier: "中通", Tracking: "ZT1234567890"}, s.staff)
	noErr(t, err)
	if o.Parcel.Status != "returned" || o.FulfillmentStatus != "picked_up" || o.DisplayStatus != "parcel_returned" ||
		o.Parcel.ReturnTracking != "ZT1234567890" || parcelStatusOf(t, p) != "returned" {
		t.Fatalf("sent back: %s %s %s, parcel %s", o.Parcel.Status, o.FulfillmentStatus, o.DisplayStatus, parcelStatusOf(t, p))
	}
	checked(t, "returned", o.ID)
	if k, _ := lastNews(t, c.id); k != "order.parcel_returned" {
		t.Fatalf("told %q", k)
	}
	// a returned shipment is no claim's
	_, err = a.FileClaim(ctx, placed.AccessToken, c.phone, app.ClaimInput{Kind: "damaged", ParcelIDs: []int64{p}})
	wantCode(t, err, "CLAIM_NOT_OPEN")

	// asked to send back and never paid: lapses with its quote, the problem waits again
	q := s.stored(t, c, 900, 0, 0)
	_, err = a.SetParcelProblem(ctx, s.branchID, q, "damaged", "破损", s.staff)
	noErr(t, err)
	placed, err = a.RequestReturn(ctx, s.slug, "", c.phone, uniq("k"), app.ReturnRequest{ParcelID: q, To: to})
	noErr(t, err)
	wantTotal(t, "second return", s.shipment(t, placed.AccessToken), 8000)
	_, err = a.DB.Exec(ctx, `UPDATE parcel_shipments SET quote_until = now() - interval '1 minute' WHERE order_id=$1`, placed.OrderID)
	noErr(t, err)
	noErr(t, a.ParcelClock(ctx))
	o = s.shipment(t, placed.AccessToken)
	if o.Parcel.Status != "cancelled" || parcelStatusOf(t, q) != "problem" {
		t.Fatalf("lapsed: %s, parcel %s", o.Parcel.Status, parcelStatusOf(t, q))
	}
	checked(t, "return lapsed", o.ID)
}

// Claims: lost while on its way, damaged or short within the claim days;
// paid outside the system, refused with a reason, one at a time; the
// customer's photos; the store files for a customer after the days.
func TestParcelClaims(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	owner := ownerOf(t, s.branchID)
	c := s.join(t, "Cleo")
	pa := s.stored(t, c, 1500, 40000, 0)
	pb := s.stored(t, c, 1500, 0, 0)
	placed, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{pa, pb}, LineID: s.air,
		How: "pickup", PointID: s.point, Declared: []app.DeclaredInput{{ParcelID: pa, ValueCny: 40000}}, Insure: true})
	noErr(t, err)
	_, err = a.FileClaim(ctx, placed.AccessToken, c.phone, app.ClaimInput{Kind: "lost"})
	wantCode(t, err, "CLAIM_NOT_OPEN") // not on its way yet
	o, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 3000, L: 30, W: 20, H: 20}}},
		s.staff)
	noErr(t, err)
	o, err = a.RecordParcelPay(ctx, s.branchID, o.ID, app.ParcelStaffPay{Type: "cash"}, s.staff)
	noErr(t, err)
	o = s.ship(t, o, s.air)
	o, err = a.HandOver(ctx, s.branchID, o.ID, app.HandOverInput{Code: o.Parcel.PickupCode}, s.staff)
	noErr(t, err)
	if !s.shipment(t, placed.AccessToken).Parcel.ClaimOpen {
		t.Fatal("a claim may be asked for after getting the boxes")
	}
	_, err = a.FileClaim(ctx, placed.AccessToken, c.phone, app.ClaimInput{Kind: "lost"})
	wantCode(t, err, "CLAIM_NOT_OPEN") // taken: damaged or short only
	_, err = a.FileClaim(ctx, placed.AccessToken, c.phone, app.ClaimInput{Kind: "damaged", ParcelIDs: []int64{pa, 1 << 40}})
	wantCode(t, err, "VALIDATION") // parcels of this shipment only
	cl, err := a.FileClaim(ctx, placed.AccessToken, c.phone, app.ClaimInput{Kind: "damaged", ParcelIDs: []int64{pa}, Note: "屏幕碎了",
		Asked: 300000})
	noErr(t, err)
	// insured: what it was declared at, ¥400.00 × 7.5 = 3,000.00 (JY12)
	if cl.Suggested != 300000 || cl.SuggestCalc["insured"] != true {
		t.Fatalf("suggested %d %v", cl.Suggested, cl.SuggestCalc)
	}
	checked(t, "claimed", o.ID)
	_, err = a.FileClaim(ctx, placed.AccessToken, c.phone, app.ClaimInput{Kind: "missing", ParcelIDs: []int64{pb}})
	wantCode(t, err, "CLAIM_EXISTS")
	noErr(t, a.CustomerClaimPhoto(ctx, placed.AccessToken, c.phone, cl.ID, app.Upload{Data: slices.Clone(tinyJPEG),
		By: app.UploadActor{Type: "customer", ID: c.id}}))
	list, err := a.ParcelClaims(ctx, s.branchID, "open")
	noErr(t, err)
	if len(list) != 1 || list[0].ID != cl.ID || len(list[0].Photos) != 1 || !list[0].CanBalance {
		t.Fatalf("the store's open claims: %+v", list)
	}
	// R17: the photo is known as a claim's, for who handles claims
	isClaim, err := a.ParcelPhotoOfClaim(ctx, s.branchID, list[0].Photos[0].ID)
	noErr(t, err)
	if !isClaim {
		t.Fatal("a claim's photo not known as one")
	}
	isClaim, err = a.ParcelPhotoOfClaim(ctx, s.branchID+1000000, list[0].Photos[0].ID)
	noErr(t, err)
	if isClaim {
		t.Fatal("another store's claim photo")
	}
	_, err = a.DecideClaim(ctx, s.branchID, cl.ID, app.ClaimDecision{Pay: true, Amount: 200000, Method: "offline", OfflineWay: "cash",
		IdemKey: uniq("d")}, owner)
	wantCode(t, err, "VALIDATION") // less than suggested: say why
	cl, err = a.DecideClaim(ctx, s.branchID, cl.ID, app.ClaimDecision{Pay: true, Amount: 200000, Method: "offline", OfflineWay: "cash",
		Reason: "屏幕可修，按维修费赔", IdemKey: uniq("d")}, owner)
	noErr(t, err)
	if cl.Status != "paid" || cl.Method != "offline" {
		t.Fatalf("paid in cash: %+v", cl)
	}
	checked(t, "claim paid in cash", o.ID)
	if k, _ := lastNews(t, c.id); k != "order.parcel_claim_paid" {
		t.Fatalf("told %q", k)
	}
	_, err = a.RevokeClaim(ctx, s.branchID, cl.ID, app.ClaimRevoke{Amount: 100, Way: "cash", IdemKey: uniq("r")}, owner)
	wantCode(t, err, "INVALID_STATE") // nothing went into the balance
	rc := reconToday(t, s.store)
	if rc.Claims.Offline != 200000 || rc.Claims.OfflineCash != 200000 || rc.Cash.ClaimsOut != 200000 {
		t.Fatalf("the day's claims %+v", rc.Claims)
	}
	// money paid is not taken back: the claim is decided, and one paid stays the shipment's
	_, err = a.FileClaim(ctx, placed.AccessToken, c.phone, app.ClaimInput{Kind: "missing", ParcelIDs: []int64{pb}})
	wantCode(t, err, "CLAIM_EXISTS")

	// past the claim days the customer cannot ask; the store still may, for them
	_, err = a.DB.Exec(ctx, `UPDATE orders SET completed_at = now() - interval '8 days' WHERE id=$1`, o.ID)
	noErr(t, err)
	if s.shipment(t, placed.AccessToken).Parcel.ClaimOpen {
		t.Fatal("past the claim days")
	}

	// a second shipment: refused, with a reason; then asked again
	pc := s.stored(t, c, 1000, 0, 0)
	placed, err = a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{pc}, LineID: s.air,
		How: "pickup", PointID: s.point})
	noErr(t, err)
	o, err = a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 1000, L: 10, W: 10, H: 10}}},
		s.staff)
	noErr(t, err)
	o, err = a.RecordParcelPay(ctx, s.branchID, o.ID, app.ParcelStaffPay{Type: "cash"}, s.staff)
	noErr(t, err)
	o = s.ship(t, o, s.air)
	o, err = a.HandOver(ctx, s.branchID, o.ID, app.HandOverInput{Code: o.Parcel.PickupCode}, s.staff)
	noErr(t, err)
	cl, err = a.StaffFileClaim(ctx, s.branchID, o.ID, app.ClaimInput{Kind: "missing", ParcelIDs: []int64{pc}, Note: "少了一件"}, s.staff)
	noErr(t, err)
	// not insured, nothing declared: 300.00 × 3 = 900.00, nothing caps it
	if cl.Suggested != 90000 {
		t.Fatalf("suggested %d, want 900.00", cl.Suggested)
	}
	_, err = a.DecideClaim(ctx, s.branchID, cl.ID, app.ClaimDecision{Pay: false, IdemKey: uniq("d")}, owner)
	wantCode(t, err, "VALIDATION")
	cl, err = a.DecideClaim(ctx, s.branchID, cl.ID, app.ClaimDecision{Pay: false, Reason: "出库照片里是齐的", IdemKey: uniq("d")}, owner)
	noErr(t, err)
	if cl.Status != "refused" {
		t.Fatalf("refused: %+v", cl)
	}
	if k, _ := lastNews(t, c.id); k != "order.parcel_claim_declined" {
		t.Fatalf("told %q", k)
	}
	cl, err = a.StaffFileClaim(ctx, s.branchID, o.ID, app.ClaimInput{Kind: "missing", ParcelIDs: []int64{pc}}, s.staff)
	noErr(t, err)
	noErr(t, a.WithdrawClaim(ctx, placed.AccessToken, c.phone, cl.ID))
	checked(t, "claim withdrawn", o.ID)
	walletClean(t)
}

// A shipment lost before it was paid for (到付): paying the claim ends the
// order, there is nothing to collect.
func TestParcelLostUnpaid(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	owner := ownerOf(t, s.branchID)
	set, err := a.ParcelSettingsOf(ctx, s.branchID)
	noErr(t, err)
	set.COD = true
	_, err = a.SaveParcelSettings(ctx, s.branchID, set, s.owner)
	noErr(t, err)
	c := s.join(t, "Dee")
	noErr(t, a.SetParcelCOD(ctx, s.branchID, c.memberID, true, s.owner))
	p := s.stored(t, c, 1000, 0, 0)
	placed, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
		How: "pickup", PointID: s.point})
	noErr(t, err)
	o, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 1000, L: 10, W: 10, H: 10}}},
		s.staff)
	noErr(t, err)
	o, err = a.PayParcel(ctx, placed.AccessToken, c.phone, app.ParcelPayInput{Way: "cod"})
	noErr(t, err)
	if o.PaymentStatus == "paid" || o.Parcel.Status != "ready" {
		t.Fatalf("to pay when it comes: %s %s", o.PaymentStatus, o.Parcel.Status)
	}
	bt, err := a.CreateBatch(ctx, s.branchID, app.ShipBatchInput{LineID: s.air, DepartOn: time.Now().Format("2006-01-02"),
		Carrier: "CX 912"}, s.staff)
	noErr(t, err)
	_, err = a.LoadBox(ctx, s.branchID, bt.ID, o.Parcel.Boxes[0].Code, s.staff)
	noErr(t, err)
	_, err = a.DepartBatch(ctx, s.branchID, bt.ID, s.staff)
	noErr(t, err)
	cl, err := a.FileClaim(ctx, placed.AccessToken, c.phone, app.ClaimInput{Kind: "lost"})
	noErr(t, err)
	_, err = a.DecideClaim(ctx, s.branchID, cl.ID, app.ClaimDecision{Pay: true, Amount: cl.Suggested, Method: "balance", IdemKey: uniq("d")},
		owner)
	noErr(t, err)
	o = s.shipment(t, placed.AccessToken)
	if o.AcceptanceStatus != "cancelled" || o.DisplayStatus != "cancelled" && o.DisplayStatus != "parcel_lost" {
		t.Fatalf("lost before paying: %s %s", o.AcceptanceStatus, o.DisplayStatus)
	}
	checked(t, "lost unpaid", o.ID)
	walletClean(t)
}

// A line that needs the receiver's ID: given when asking, read by the
// staff (written down), deleted 90 days after.
func TestParcelReceiverID(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	_, err := a.DB.Exec(ctx, `UPDATE parcel_lines SET needs_id = true WHERE id=$1`, s.sea)
	noErr(t, err)
	c := s.join(t, "Ida")
	p := s.stored(t, c, 1000, 0, 0)
	req := app.PackRequest{ParcelIDs: []int64{p}, LineID: s.sea, How: "pickup", PointID: s.point}
	_, err = a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), req)
	wantCode(t, err, "ID_NEEDED")
	req.Receiver = &app.ReceiverID{Name: "Ida Cruz", No: "!!"}
	_, err = a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), req)
	wantCode(t, err, "ID_NEEDED")
	req.Receiver = &app.ReceiverID{Name: "Ida Cruz", No: "P1234567A"}
	placed, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), req)
	noErr(t, err)
	var sealed []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT id_sealed FROM parcel_shipments WHERE order_id=$1`, placed.OrderID).Scan(&sealed))
	if len(sealed) == 0 || strings.Contains(string(sealed), "P1234567A") {
		t.Fatal("the ID is kept sealed")
	}
	o := s.shipment(t, placed.AccessToken)
	if !o.Parcel.HasID {
		t.Fatal("has an ID")
	}
	id, err := a.ReceiverIDOf(ctx, s.branchID, placed.OrderID, app.ParcelScope{}, s.staff)
	noErr(t, err)
	if id.Name != "Ida Cruz" || id.No != "P1234567A" {
		t.Fatalf("read %+v", id)
	}
	// a partner's people, and someone kept to another pickup point, read none (review 5b80f72 B15b-2)
	_, err = a.ReceiverIDOf(ctx, s.branchID, placed.OrderID, app.ParcelScope{Warehouse: true, Partner: true}, s.staff)
	wantCode(t, err, "NOT_YOURS")
	_, err = a.ReceiverIDOf(ctx, s.branchID, placed.OrderID, app.ParcelScope{Point: true, PointIDs: []int64{999999999}}, s.staff)
	wantCode(t, err, "NOT_YOURS")
	var seen int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE order_id=$1 AND action='parcel.id_viewed'`, placed.OrderID).Scan(&seen))
	if seen != 1 {
		t.Fatalf("%d readings written down", seen)
	}
	// another line that does not need it may be chosen; back to one that does only with an ID
	o, err = a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 1000, L: 10, W: 10, H: 10}}},
		s.staff)
	noErr(t, err)
	o, err = a.RecordParcelPay(ctx, s.branchID, o.ID, app.ParcelStaffPay{Type: "cash"}, s.staff)
	noErr(t, err)
	o = s.ship(t, o, s.sea)
	_, err = a.HandOver(ctx, s.branchID, o.ID, app.HandOverInput{Code: o.Parcel.PickupCode}, s.staff)
	noErr(t, err)
	noErr(t, a.ForgetReceivers(ctx))
	_, err = a.ReceiverIDOf(ctx, s.branchID, o.ID, app.ParcelScope{}, s.staff)
	noErr(t, err) // kept 90 days after
	_, err = a.DB.Exec(ctx, `UPDATE orders SET completed_at = now() - interval '91 days' WHERE id=$1`, o.ID)
	noErr(t, err)
	noErr(t, a.ForgetReceivers(ctx))
	_, err = a.ReceiverIDOf(ctx, s.branchID, o.ID, app.ParcelScope{}, s.staff)
	wantCode(t, err, "ID_DELETED")
	if o := s.shipment(t, placed.AccessToken); o.Parcel.HasID || !o.Parcel.IDDeleted {
		t.Fatalf("deleted: has %v deleted %v", o.Parcel.HasID, o.Parcel.IDDeleted)
	}
}

// Parcels taken in one after another make one message ("3 parcels are
// in") and one reminder on the phone.
func TestParcelMergedNews(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	c := s.join(t, "Mo")
	_, err := a.DB.Exec(ctx, `INSERT INTO customer_devices (customer_id, token, lang) VALUES ($1, $2, 'zh')`, c.id, uniq("push-token"))
	noErr(t, err)
	since := time.Now().Add(-time.Second)
	for range 3 {
		s.stored(t, c, 500, 0, 0)
	}
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM customer_messages WHERE customer_id=$1 AND msg_key LIKE 'order.parcel_stored%'`,
		c.id).Scan(&n))
	if k, args := lastNews(t, c.id); n != 1 || k != "order.parcel_stored_n" || args["n"] != "3" {
		t.Fatalf("%d messages, the last %q %v", n, k, args)
	}
	var jobs int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind='parcel_push' AND status='pending'
		AND (payload->>'customer_id')::bigint = $1`, c.id).Scan(&jobs))
	if jobs != 1 {
		t.Fatalf("%d reminders waiting", jobs)
	}
	push := &fakePush{}
	a.Push = map[string]app.PushSender{"web": push}
	defer func() { a.Push = nil }()
	noErr(t, a.RunParcelPush(ctx, c.id, since))
	sent := push.take()
	if len(sent) != 1 || !strings.Contains(sent[0].Title, "3") || sent[0].Tag != "parcel" {
		t.Fatalf("pushed %+v", sent)
	}
	// read in the meantime: nothing to remind of
	_, err = a.DB.Exec(ctx, `UPDATE customer_messages SET read_at = now() WHERE customer_id=$1`, c.id)
	noErr(t, err)
	noErr(t, a.RunParcelPush(ctx, c.id, since))
	if sent := push.take(); len(sent) != 0 {
		t.Fatalf("pushed what was read: %+v", sent)
	}
}

// The platform's watch: a claim left open, many parcels kept long, a line
// slower than it promises; reminded once a day; a line taken off sale.
func TestParcelWatch(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	c := s.join(t, "Wu")
	p := s.stored(t, c, 1000, 0, 0)
	placed, err := a.RequestPacking(ctx, s.slug, "", c.phone, uniq("k"), app.PackRequest{ParcelIDs: []int64{p}, LineID: s.air,
		How: "pickup", PointID: s.point})
	noErr(t, err)
	o, err := a.PackShipment(ctx, s.branchID, placed.OrderID, app.PackInput{Boxes: []pricing.Box{{WeightG: 1000, L: 10, W: 10, H: 10}}},
		s.staff)
	noErr(t, err)
	o, err = a.RecordParcelPay(ctx, s.branchID, o.ID, app.ParcelStaffPay{Type: "cash"}, s.staff)
	noErr(t, err)
	o = s.ship(t, o, s.air)
	_, err = a.HandOver(ctx, s.branchID, o.ID, app.HandOverInput{Code: o.Parcel.PickupCode}, s.staff)
	noErr(t, err)
	cl, err := a.FileClaim(ctx, placed.AccessToken, c.phone, app.ClaimInput{Kind: "missing", ParcelIDs: []int64{p}})
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE parcel_claims SET created_at = now() - interval '4 days' WHERE id=$1`, cl.ID)
	noErr(t, err)
	row := func() *app.ParcelWatchRow {
		list, err := a.ParcelWatch(ctx)
		noErr(t, err)
		for _, w := range list {
			if w.BranchID == s.branchID {
				return w
			}
		}
		t.Fatal("the store is not watched")
		return nil
	}
	w := row()
	if w.StaleClaims != 1 || !w.Checked || len(w.Flags) != 1 || w.Flags[0] != "claims" {
		t.Fatalf("watched %+v", w)
	}
	// not sent: not marked, tried on the next round
	undo := sendsFail()
	_, err = a.NoteParcelStores(ctx)
	undo()
	noErr(t, err)
	var notes int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM parcel_watch_notes WHERE branch_id=$1`, s.branchID).Scan(&notes))
	if notes != 0 {
		t.Fatalf("a note not sent is marked: %d", notes)
	}
	l := watchSends(t)
	sent, err := a.NoteParcelStores(ctx)
	noErr(t, err)
	if sent < 1 || !slices.ContainsFunc(l.sent, func(x string) bool { return strings.HasSuffix(x, ":text") }) {
		t.Fatalf("reminded %d stores: %v", sent, l.sent)
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM parcel_watch_notes WHERE branch_id=$1`, s.branchID).Scan(&notes))
	if notes != 1 {
		t.Fatalf("%d notes", notes)
	}
	_, err = a.NoteParcelStores(ctx)
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM parcel_watch_notes WHERE branch_id=$1`, s.branchID).Scan(&notes))
	if notes != 1 || row().Noted == nil {
		t.Fatalf("reminded twice a day: %d", notes)
	}
	admin := adminActor(t)
	noErr(t, a.StopParcelLine(ctx, s.air, "最近 90 天准时率不到 60%", admin))
	var active bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT active FROM parcel_lines WHERE id=$1`, s.air).Scan(&active))
	if active {
		t.Fatal("the line is still on sale")
	}
	wantCode(t, a.StopParcelLine(ctx, s.air, "", admin), "VALIDATION")
}
