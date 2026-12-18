package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// keyActor is an open API key's hidden account as the door makes its actor
// (docs/OPEN_API_DESIGN.md §5.2, httpapi staffActor): a staff actor that is
// never at a station.
func keyActor(t *testing.T) app.Actor {
	t.Helper()
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `INSERT INTO users (username, password_hash, display_name, kind)
		VALUES ($1, '!', '接口：ERP', 'api') RETURNING id`, uniq("api-")).Scan(&id))
	return app.Actor{Type: "staff", ID: id, Via: "api"}
}

// The open API's order writes, batch 2 (docs/OPEN_API_DESIGN.md §6.2, §11
// 第二批): accept, ready, hand over and cancel through the functions the desk
// calls, with the key as the actor; the money of every order is checked
// after every step (docs/PRICING_CHECK.md §5), the balances at the end
// (docs/BALANCE_CHECK.md §6).
func TestOpenOrderWrites(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	key := keyActor(t)
	cust, phone := customer(t)

	// A: paid at the counter; the kitchen started one dish, the key says
	// the whole order is ready, in two bags, and that it was picked up
	o, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.chicken, Qty: 2, OptionIDs: []int64{s.spiceMild}},
		{ItemID: s.tea, Qty: 1}, {ItemID: s.water, Qty: 1}}, false, nil)
	noErr(t, err)
	checked(t, "A placed", o.ID)
	_, err = a.ReadyAll(ctx, o.ID, 1, key)
	wantCode(t, err, "INVALID_STATE")
	o, err = a.Accept(ctx, o.ID, 0, key)
	noErr(t, err)
	checked(t, "A accepted by the key", o.ID)
	o, err = a.SetItemStatus(ctx, o.ID, itemByName(o, "tea").ID, "start", s.staff)
	noErr(t, err)
	_, err = a.ReadyAll(ctx, o.ID, 0, key)
	wantCode(t, err, "VALIDATION")
	before := o.Totals.Total
	o, err = a.ReadyAll(ctx, o.ID, 2, key)
	noErr(t, err)
	for _, it := range o.Items {
		if it.PrepStatus != "ready" {
			t.Fatalf("not ready: %+v", it)
		}
	}
	if o.PackingStatus != "packed" || o.Bags == nil || *o.Bags != 2 || o.FulfillmentStatus != "awaiting_pickup" || o.Totals.Total != before {
		t.Fatalf("ready: packing %s bags %v fulfilment %s total %d (was %d)", o.PackingStatus, o.Bags, o.FulfillmentStatus, o.Totals.Total, before)
	}
	checked(t, "A ready by the key", o.ID)
	ver := o.Version
	o, err = a.ReadyAll(ctx, o.ID, 2, key)
	noErr(t, err)
	if o.Version != ver {
		t.Fatalf("ready again changed the order: %d → %d", ver, o.Version)
	}
	var via []string
	noErr(t, a.DB.QueryRow(ctx, `SELECT array_agg(DISTINCT ready_via) FROM order_items WHERE order_id=$1 AND ready_by=$2`,
		o.ID, key.ID).Scan(&via))
	if len(via) != 1 || via[0] != "api" {
		t.Fatalf("ready via: %v", via)
	}
	var clocked bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_shifts WHERE user_id=$1)`, key.ID).Scan(&clocked))
	if clocked {
		t.Fatal("the key was clocked on")
	}
	o, err = checkedHandoff(a, ctx, o.ID, key)
	noErr(t, err)
	if o.FulfillmentStatus != "picked_up" || o.PaymentStatus != "paid" {
		t.Fatalf("picked up: %s %s", o.FulfillmentStatus, o.PaymentStatus)
	}
	checked(t, "A picked up, by the key", o.ID)

	// the kitchen report shows the key's dishes under its name, not as
	// someone who left
	day := time.Now()
	rep, err := a.KitchenReport(ctx, s.branchID, day.AddDate(0, 0, -1).Format("2006-01-02"), day.AddDate(0, 0, 1).Format("2006-01-02"), "")
	noErr(t, err)
	found := false
	for _, p := range rep.People {
		if p.ID == key.ID {
			found = true
			if p.Gone || p.DisplayName != "接口：ERP" || p.Qty != 3 {
				t.Fatalf("the key in the kitchen report: %+v", p)
			}
		}
	}
	if !found {
		t.Fatalf("the key is not in the kitchen report: %+v", rep.People)
	}

	// B: part of A goes into the customer's balance, B spends it; the key
	// accepts B and cancels it: everything paid from the balance comes back
	in := app.RefundInput{Lines: refundLines(itemByName(o, "chicken").ID, 1), Reason: "凉了", ToCredit: true, Amount: i64(5000),
		Consent: "in_person", IdemKey: uniq("idem")}
	_, _, err = a.Refund(ctx, o.ID, in, s.staff)
	noErr(t, err)
	checked(t, "A refunded into the balance", o.ID)
	if creditAt(t, cust, s.branchID) != 5000 {
		t.Fatalf("balance %d", creditAt(t, cust, s.branchID))
	}
	b, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.tea, Qty: 2}}, true, i64(5000))
	noErr(t, err)
	if b.CreditPaid != 5000 || creditAt(t, cust, s.branchID) != 0 {
		t.Fatalf("B paid %d from the balance, %d left", b.CreditPaid, creditAt(t, cust, s.branchID))
	}
	checked(t, "B placed with the balance", b.ID)
	b, err = a.Accept(ctx, b.ID, 0, key)
	noErr(t, err)
	checked(t, "B accepted by the key", b.ID)
	_, err = a.StaffCancel(ctx, b.ID, b.Version+1, "没货了", key)
	wantCode(t, err, "VERSION_CONFLICT")
	b, err = a.StaffCancel(ctx, b.ID, b.Version, "没货了", key)
	noErr(t, err)
	if b.AcceptanceStatus != "cancelled" || creditAt(t, cust, s.branchID) != 5000 {
		t.Fatalf("B cancelled: %s, balance %d", b.AcceptanceStatus, creditAt(t, cust, s.branchID))
	}
	checked(t, "B cancelled by the key", b.ID)

	// C: the key rejects a pending order paid from the balance
	c, err := s.placeAs(t, phone, "pickup", []app.QuoteLineInput{{ItemID: s.water, Qty: 1}}, true, nil)
	noErr(t, err)
	checked(t, "C placed with the balance", c.ID)
	paid := c.CreditPaid
	if paid == 0 {
		t.Fatal("C paid nothing from the balance")
	}
	_, err = a.Reject(ctx, c.ID, 0, " ", key)
	wantCode(t, err, "VALIDATION")
	c, err = a.Reject(ctx, c.ID, 0, "太忙", key)
	noErr(t, err)
	if c.AcceptanceStatus != "rejected" || creditAt(t, cust, s.branchID) != 5000 {
		t.Fatalf("C rejected: %s, balance %d", c.AcceptanceStatus, creditAt(t, cust, s.branchID))
	}
	checked(t, "C rejected by the key", c.ID)
	walletClean(t)
}

// The open API's catalogue and promotion writes, batch 2 中 (docs/OPEN_API_DESIGN.md
// §6.2): the key pauses the store, sells a good out, makes and starts a
// promotion, through the functions the back office's pages call; the order
// it prices is checked after every step (docs/PRICING_CHECK.md §5).
func TestOpenCatalogWrites(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	key := keyActor(t)
	_, phone := customer(t)
	teas := []app.QuoteLineInput{{ItemID: s.tea, Qty: 2}}
	paused, open := true, false

	// paused: no quote; back: one
	noErr(t, a.PatchStoreOpen(ctx, s.branchID, app.StoreOpenPatch{Paused: &paused}))
	_, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: teas}, phone)
	wantCode(t, err, "STORE_CLOSED")
	bad := "25:00"
	wantCode(t, a.PatchStoreOpen(ctx, s.branchID, app.StoreOpenPatch{OpenTime: &bad}), "VALIDATION")
	noErr(t, a.PatchStoreOpen(ctx, s.branchID, app.StoreOpenPatch{Paused: &open}))

	// sold out by the key, the list of on and off sale says so; back
	yes, no := true, false
	noErr(t, a.PatchItem(ctx, s.branchID, s.tea, app.ItemPatch{SoldOut: &yes}, key))
	_, err = a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: teas}, phone)
	wantCode(t, err, "ITEM_UNAVAILABLE")
	noErr(t, a.PatchItem(ctx, s.branchID, s.tea, app.ItemPatch{SoldOut: &no}, key))
	var by []int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT array_agg(by_user ORDER BY id) FROM item_sale_log WHERE item_id=$1 AND change IN ('sold_out', 'in_stock')`,
		s.tea).Scan(&by))
	if len(by) != 2 || by[0] != key.ID || by[1] != key.ID {
		t.Fatalf("sale log: %v, want the key %d twice", by, key.ID)
	}

	// 满100减15 made and started by the key: two teas, 138.00 ≥ 100.00, 15.00 off
	pid, err := a.SavePromotion(ctx, s.branchID, 0, app.PromotionInput{Name: "满100减15", Kind: "amount_off", Threshold: 10000,
		Value: 1500, AppliesDelivery: true, AppliesPickup: true}, key)
	noErr(t, err)
	noErr(t, a.SetPromotionStatus(ctx, s.branchID, pid, "active", key))
	o, err := s.placeAs(t, phone, "pickup", teas, false, nil)
	noErr(t, err)
	if o.Totals.Subtotal != 13800 || o.Totals.Discount != 1500 || o.Totals.PromotionID != pid {
		t.Fatalf("the key's promotion: subtotal %d discount %d promotion %d", o.Totals.Subtotal, o.Totals.Discount, o.Totals.PromotionID)
	}
	checked(t, "priced with the key's promotion", o.ID)
	// changed and paused by the key afterwards: the order keeps its price
	_, err = a.SavePromotion(ctx, s.branchID, pid, app.PromotionInput{Name: "满100减20", Kind: "amount_off", Threshold: 10000,
		Value: 2000, AppliesDelivery: true, AppliesPickup: true}, key)
	noErr(t, err)
	noErr(t, a.SetPromotionStatus(ctx, s.branchID, pid, "paused", key))
	o, err = a.Accept(ctx, o.ID, 0, key)
	noErr(t, err)
	if o.Totals.Discount != 1500 {
		t.Fatalf("the order's price moved: discount %d", o.Totals.Discount)
	}
	checked(t, "promotion changed and paused after", o.ID)
	// one placed now pays full price
	o2, err := s.placeAs(t, phone, "pickup", teas, false, nil)
	noErr(t, err)
	if o2.Totals.Discount != 0 {
		t.Fatalf("paused promotion still priced: %d", o2.Totals.Discount)
	}
	checked(t, "promotion paused", o2.ID)
	var who int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM audit_logs WHERE actor_id=$1 AND action LIKE 'promotion.%'`, key.ID).Scan(&who))
	if who == 0 {
		t.Fatal("the promotion's changes are not on the key's name")
	}
}

// The open API's desk writes, batch 2 下 (docs/OPEN_API_DESIGN.md §6.2): an
// order the key takes for a customer, goods it adds to it, a table it seats
// and sends a round for, through the order desk's own functions; checked
// after every step (docs/PRICING_CHECK.md §5).
func TestOpenDeskWrites(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	key := keyActor(t)
	_, phone := customer(t)

	// a pickup order for a member, accepted at once: 1 tea, 69.00
	p, err := a.PlaceStaffOrder(ctx, s.branchID, key, "open:1:"+uniq("k"), app.StaffOrderInput{ServiceType: "pickup", Accept: true,
		Member: app.MemberInput{Name: "Ben", Phone: phone, Source: "wechat"}, Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}}})
	noErr(t, err)
	o := p.Order
	if o.Totals.Subtotal != 6900 || o.AcceptanceStatus != "accepted" {
		t.Fatalf("placed: subtotal %d %s", o.Totals.Subtotal, o.AcceptanceStatus)
	}
	checked(t, "placed by the key", o.ID)
	var placedBy int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT placed_by FROM orders WHERE id=$1`, o.ID).Scan(&placedBy))
	if placedBy != key.ID {
		t.Fatalf("placed by %d, want the key %d", placedBy, key.ID)
	}
	// one more tea: 138.00 of goods, one packaging fee as before
	before := o.Totals
	r, err := a.StaffAddon(ctx, o.ID, "open:1:"+uniq("k"), app.StaffAddonInput{Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}}}, key)
	noErr(t, err)
	if r.Order.Totals.Subtotal != 13800 || r.Order.Totals.PackagingFee != before.PackagingFee {
		t.Fatalf("added: subtotal %d packaging %d (was %d)", r.Order.Totals.Subtotal, r.Order.Totals.PackagingFee, before.PackagingFee)
	}
	checked(t, "goods added by the key", o.ID)

	// a table seated by the key and a round: two teas
	tid, err := a.SaveTable(ctx, s.branchID, 0, app.TableInput{Name: "08", Active: true})
	noErr(t, err)
	bill, err := a.OpenTable(ctx, tid, 2, nil, key)
	noErr(t, err)
	exp := int64(13800)
	bill, err = a.AddBatch(ctx, bill.SessionID, "staff", "open:1:"+uniq("k"), app.BatchInput{
		Items: []app.QuoteLineInput{{ItemID: s.tea, Qty: 2}}, ExpectedTotal: &exp}, key)
	noErr(t, err)
	if bill.Order == nil || bill.Order.Totals.Subtotal != 13800 {
		t.Fatalf("round: %+v", bill.Order)
	}
	checked(t, "a round by the key", bill.Order.ID)
}

// keyUser is the key's caller as the door makes it (OpenCallerByKey): its
// hidden account, one api role at the store with the key's permissions.
func keyUser(t *testing.T, key app.Actor, branchID int64, perms ...string) *app.User {
	t.Helper()
	var mid int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT merchant_id FROM branches WHERE id=$1`, branchID).Scan(&mid))
	return &app.User{ID: key.ID, DisplayName: "接口：ERP", Entry: app.EntryAPI, Roles: []app.BranchRole{{BranchID: branchID,
		MerchantID: mid, Role: app.RoleAPI, Perms: perms, Posts: []app.Post{}, Brands: []app.BrandRef{}, StockActs: []string{}}}}
}

// The open API's stock documents, batch 2 下 (docs/OPEN_API_DESIGN.md §6.2
// 库存), and the books (docs/BALANCE_CHECK.md §6): goods a key takes in from
// a supplier paid by the month owe the supplier through the stock page's
// own function, nothing more. Worked by hand: 24 盒 milk × ₱95 = 2,280.00
// owed (supplier_bill), the store's purchases −2,280.00; 2 盒 of it written
// off by the key, which moves no money.
func TestOpenStockBooks(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	key := keyActor(t)
	ku := keyUser(t, key, b.branchID, app.PermInventoryDaily, app.PermInventoryManage, app.PermInventoryCost)
	dairy := b.supplier(t, app.SupplierInput{Name: "马尼拉乳业", Terms: "month", TermsDays: 30})
	before := b.purchases(t)
	rk, err := a.PostReceipt(ctx, ku, b.branchID, app.ReceiptInput{SupplierID: &dairy,
		Lines: []app.ReceiptLineInput{{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 24 * milli, Price: 9500}}}, "open:1:"+uniq("r"), key)
	noErr(t, err)
	if *rk.Total != 228000 || !strings.HasPrefix(rk.By, "接口：") {
		t.Fatalf("the receipt: total %d by %q", *rk.Total, rk.By)
	}
	if d := b.dues(t)[dairy]; d != 228000 {
		t.Fatalf("owed %d, want 228000", d)
	}
	if p := b.purchases(t) - before; p != -228000 {
		t.Fatalf("the store's purchases moved %d, want -228000", p)
	}
	b.books(t, "goods in by the key")

	rs, err := a.WasteReasons(ctx, b.branchID, false)
	noErr(t, err)
	var spilled int64
	for _, r := range rs {
		if r.Code == "spilled" {
			spilled = r.ID
		}
	}
	_, err = a.CreateWaste(ctx, ku, b.branchID, app.WasteInput{ReasonID: spilled,
		Lines: []app.WasteLineInput{{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 2 * milli}}}, "open:1:"+uniq("w"), key)
	noErr(t, err)
	if d := b.dues(t)[dairy]; d != 228000 {
		t.Fatalf("a write-off moved what is owed: %d", d)
	}
	b.books(t, "written off by the key")
}
