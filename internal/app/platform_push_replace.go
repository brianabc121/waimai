package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/pricing"
)

// The platform changes an order it pushed (docs/PLATFORM_ORDER_CHANGES_DESIGN.md
// §7.1, §7.2): PUT /platform/v1/orders/{no} with the whole order as it is
// now. We work out what is different by the platform's own number of each
// line (line_ref) and do it with what the order desk already has: more of a
// line, or a new one, is an add-on batch the kitchen gets a ticket for; less
// of one, or a line gone, is a return (made already: the store's loss, as
// any return); a new price alone moves no line. Then the order is priced
// once, whole, as the platform gives it now: what it comes to is what the
// same content pushed as a new order would (rule KF10). It can be changed
// until it is handed over; after that only deductions and credits move what
// the platform owes (rule KF13).

// PushReplaceInput is an order as its platform changed it: the pushed
// order's fields, the platform's version number of it (2 or more, each
// change a greater one: an older or the same one changes nothing, so a
// resend or two that cross do no harm) and why.
type PushReplaceInput struct {
	PushInput
	Revision int    `json:"revision"`
	Reason   string `json:"reason"`
}

// PushChangesAMinute is how many times a platform changes one order in a
// minute (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §11).
const PushChangesAMinute = 6

// PushReasonChanged is why a line a platform's change took off was returned,
// as the return's record says it, the platform's own words after it.
const PushReasonChanged = "平台改单"

// PushChangedLine is a line a platform's change added, took off or
// repriced, as the order desk is told: pieces, and one's price (From: the
// price before, of a repriced line).
type PushChangedLine struct {
	Name      string `json:"name"`
	Qty       int    `json:"qty"`
	UnitPrice int64  `json:"unit_price"`
	From      int64  `json:"from,omitempty"`
	// Made: the kitchen had started or finished it (a line taken off): the
	// store's loss
	Made bool `json:"made,omitempty"`
}

// PushRevision is one change a platform made to its order, for the order
// desk and the order's page.
type PushRevision struct {
	Revision  int               `json:"revision"`
	Reason    string            `json:"reason"`
	Added     []PushChangedLine `json:"added"`
	Removed   []PushChangedLine `json:"removed"`
	Repriced  []PushChangedLine `json:"repriced"`
	TotalFrom int64             `json:"total_from"`
	TotalTo   int64             `json:"total_to"`
	FeeFrom   int64             `json:"fee_from"`
	FeeTo     int64             `json:"fee_to"`
	At        time.Time         `json:"at"`
}

func (in *PushReplaceInput) check(no string) error {
	in.change = true
	if strings.TrimSpace(in.PlatformOrderNo) == "" {
		in.PlatformOrderNo = no
	}
	if err := in.PushInput.check(); err != nil {
		return err
	}
	if in.PlatformOrderNo != strings.TrimSpace(no) {
		return OpenFieldError("platform_order_no", "the order's number is the one in the address")
	}
	if in.Revision < 2 || in.Revision > 1_000_000_000 {
		return OpenFieldError("revision", "your version number of the order: 2 or more, greater with each change")
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if n := utf8.RuneCountInString(in.Reason); n < 1 || n > 200 {
		return OpenFieldError("reason", "why, in 1 to 200 characters")
	}
	for i, l := range in.Items {
		if l.LineRef == "" {
			return ErrD(http.StatusUnprocessableEntity, "LINE_REF_NEEDED",
				"a changed order names each line by your number of it (line_ref)",
				map[string]any{"field": fmt.Sprintf("items[%d].line_ref", i)})
		}
	}
	return nil
}

// pushStands is a line of a pushed order as it stands: the platform's line
// (its number, how many it last said, the price) on one of our lines (how
// many of it are still on the order, what it is).
type pushStands struct {
	itemID        int64 // order_items.id
	seq           int
	ref, code     string
	name, matched string
	given         int // pieces the platform last said, on this line of ours
	unit          int64
	menuItem      int64
	live          int // pieces still on the order (0: taken off)
	options, note string
}

// sameOptions says a line's options as the order keeps them are the ones
// the platform gives now.
func sameOptions(kept string, now []LineOption) bool {
	var was []LineOption
	if err := json.Unmarshal([]byte(kept), &was); err != nil {
		return false
	}
	a, _ := json.Marshal(was)
	if now == nil {
		now = []LineOption{}
	}
	if was == nil {
		a = []byte("[]")
	}
	b, _ := json.Marshal(now)
	return string(a) == string(b)
}

// PushReplace changes a pushed order to what its platform says it is now.
// raw is what came, kept sealed for 30 days as the push itself.
func (a *App) PushReplace(ctx context.Context, p *OpenPartner, no PushRef, in PushReplaceInput, raw []byte) (*PushResult, error) {
	if err := in.check(no.No); err != nil {
		return nil, err
	}
	id, err := pushOrderOf(ctx, a.DB, p, no)
	if err != nil {
		return nil, err
	}
	if raw == nil {
		raw, _ = json.Marshal(in)
	}
	actor := partnerActor(p)
	replayed := false
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, id)
		if err != nil {
			return err
		}
		var (
			pickup, shopRef, riderSt, currency string
			platformID, brandID                int64
			typed                              bool
			revision                           int
			paid, ours, fee, packaging, subWas int64
		)
		if err := tx.QueryRow(ctx, `SELECT o.platform_pickup, pp.shop_ref, pp.rider_status, o.currency, pp.platform_id, o.brand_id,
				pp.typed_first, pp.revision, pp.platform_paid, pp.our_total, o.delivery_fee, o.packaging_fee, o.subtotal
			FROM orders o JOIN platform_pushes pp ON pp.order_id = o.id WHERE o.id=$1 FOR UPDATE OF pp`, id).
			Scan(&pickup, &shopRef, &riderSt, &currency, &platformID, &brandID, &typed, &revision, &paid, &ours, &fee, &packaging, &subWas); err != nil {
			return err
		}
		// an older change, or this one again: the order stays as it is
		if in.Revision <= revision {
			replayed = true
			return nil
		}
		// a platform whose code loops does not rewrite one order all minute
		// (§11): six changes of an order a minute
		var recent int
		var wait float64
		if err := tx.QueryRow(ctx, `SELECT count(*), COALESCE(60 - extract(epoch FROM now() - min(created_at)), 0)
			FROM platform_push_revisions WHERE order_id=$1 AND created_at > now() - interval '1 minute'`, id).Scan(&recent, &wait); err != nil {
			return err
		}
		if recent >= PushChangesAMinute {
			return ErrD(http.StatusTooManyRequests, "RATE_LIMITED", "this order was changed too many times in a minute",
				map[string]any{"limit": "order", "retry_after": max(1, int(wait+0.999))})
		}
		switch {
		case o.Acceptance != "pending" && o.Acceptance != "accepted":
			return ErrD(http.StatusConflict, "EDIT_CLOSED", "this order can no longer be changed", map[string]any{"why": "closed"})
		case !voidOpen(o), riderSt == "picked_up", riderSt == "delivered":
			// handed over (KF13): the platform's rider or its customer took
			// it, or the store's rider left with it
			return Err(http.StatusConflict, "ALREADY_DELIVERED",
				"the order was handed over already; take money back with an adjustment, or add some with a credit")
		case typed:
			// staff typed it in from the platform's tablet before it came:
			// its lines are theirs, never matched to the platform's
			return ErrD(http.StatusConflict, "EDIT_CLOSED", "the store typed this order in itself; it changes it at its desk",
				map[string]any{"why": "typed_first"})
		}
		if in.ShopRef != "" && in.ShopRef != shopRef {
			return OpenFieldError("shop_ref", "an order stays in the shop it was pushed to")
		}
		if in.Currency != "" && !strings.EqualFold(in.Currency, currency) {
			return ErrD(http.StatusUnprocessableEntity, "CURRENCY_MISMATCH", "the store sells in "+currency,
				map[string]any{"field": "currency", "currency": currency})
		}
		// who delivers an order is decided when it is pushed (Q14)
		if (in.Delivery != nil || in.Pickup != PickupRider) && in.Pickup != pickup {
			return ErrD(http.StatusUnprocessableEntity, "DELIVERY_BY_FIXED",
				"who delivers an order does not change: cancel it and push it again",
				map[string]any{"field": "delivery.by", "delivery_by": PushDeliveryBy(pickup)})
		}
		if pickup == PickupStore && in.Delivery == nil {
			return OpenFieldError("delivery.fee", "what the customer paid for the delivery, in cents: 0 for none")
		}
		b, err := scanBranch(tx.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, o.BranchID))
		if err != nil {
			return err
		}
		brand, err := loadBrand(ctx, tx, b.ID, brandID)
		if err != nil {
			return err
		}
		list, err := branchPlatforms(ctx, tx, b.ID, brand.ID, false)
		if err != nil {
			return err
		}
		var bp *BranchPlatform
		for i := range list {
			if list[i].ID == platformID {
				bp = &list[i]
			}
		}
		if bp == nil {
			return ErrStoreNotBound
		}

		// the order as the platform has it now, priced as a new push of it
		// would be (KF10): the same checks, the same refusals
		pushed, err := matchPushLines(ctx, tx, b.ID, brand, bp.ID, bp.Name, in.Items)
		if err != nil {
			return err
		}
		fresh := make([]QuoteLine, len(pushed))
		for i, l := range pushed {
			fresh[i] = l.line
		}
		po := PlatformOrderInput{PlatformID: bp.ID, BrandID: brand.ID, PlatformNo: in.PlatformOrderNo, Pickup: pickup,
			PackagingFee: in.PackagingFee, MerchantPromo: in.MerchantPromo, PlatformPromo: in.PlatformPromo, Commission: in.Commission}
		feeTo := int64(0)
		if pickup == PickupStore {
			feeTo = *in.Delivery.Fee
			po.Delivery = &platformDelivery{Fee: feeTo}
		}
		cur, err := platformMoney(b, bp, brand, nil, po, fresh)
		if err != nil {
			if ae, ok := err.(*Error); ok && ae.Code == "VALIDATION" {
				if strings.Contains(ae.Message, "platform's discount") {
					return OpenFieldError("platform_promo", "the platform's discount is more than the order")
				}
				if strings.Contains(ae.Message, "store's offer") {
					return OpenFieldError("merchant_promo", "the store's offer is more than the lines")
				}
			}
			return err
		}
		if cur.Payout < 0 {
			return OpenFieldError("commission", "the commission is more than the store receives for this order")
		}

		// what stands on the order now, by the platform's number of the line
		stands := map[string][]*pushStands{}
		var refsNow []string
		lastSeq := 0
		rows, err := tx.Query(ctx, `SELECT l.order_item_id, l.seq, l.line_ref, l.ref, l.code, l.name, l.matched, l.qty, l.unit_price,
				i.item_id, CASE WHEN i.prep_status = 'cancelled' THEN 0 ELSE i.qty END, i.options::text, i.note
			FROM platform_push_lines l JOIN order_items i ON i.id = l.order_item_id
			WHERE l.order_id=$1 ORDER BY l.seq FOR UPDATE OF l`, id)
		if err != nil {
			return err
		}
		for rows.Next() {
			var s pushStands
			var lineRef string
			if err := rows.Scan(&s.itemID, &s.seq, &lineRef, &s.ref, &s.code, &s.name, &s.matched, &s.given, &s.unit,
				&s.menuItem, &s.live, &s.options, &s.note); err != nil {
				rows.Close()
				return err
			}
			if lineRef == "" {
				rows.Close()
				return ErrD(http.StatusUnprocessableEntity, "LINE_REF_NEEDED",
					"this order was pushed without line_ref on its lines: it cannot be changed, cancel it and push it again",
					map[string]any{"field": "items[0].line_ref"})
			}
			if stands[lineRef] == nil {
				refsNow = append(refsNow, lineRef)
			}
			stands[lineRef] = append(stands[lineRef], &s)
			lastSeq = max(lastSeq, s.seq)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		type takeOff struct {
			itemID int64
			qty    int
		}
		var (
			adds    []pushedLine // lines of the add-on batch
			offs    []takeOff
			drop    []int64           // platform lines that are no more
			less    = map[int64]int{} // platform line → pieces fewer
			rev     = PushRevision{Revision: in.Revision, Reason: in.Reason, Added: []PushChangedLine{}, Removed: []PushChangedLine{}, Repriced: []PushChangedLine{}}
			reprice = map[int64]int64{} // order_items.id → the new price of one
		)
		// gone takes every piece of a platform's line off the order
		gone := func(ss []*pushStands) {
			for _, s := range ss {
				drop = append(drop, s.itemID)
				if s.live > 0 {
					offs = append(offs, takeOff{s.itemID, s.live})
				}
			}
		}
		add := func(l pushedLine, qty int) {
			l.in.Qty, l.line.Qty = qty, qty
			l.line.LineTotal = l.line.UnitPrice * int64(qty)
			adds = append(adds, l)
		}
		named := map[string]bool{}
		for _, l := range pushed {
			named[l.in.LineRef] = true
			ss := stands[l.in.LineRef]
			if len(ss) == 0 {
				add(l, l.in.Qty)
				continue
			}
			first := ss[0]
			// still that line: the platform's own number, code and name of
			// what it is, and made the same way (an item matched since it
			// came keeps the line it hangs on)
			same := first.ref == l.in.Ref && first.code == l.in.Code && first.name == l.in.Name &&
				(first.menuItem != l.line.ItemID || (sameOptions(first.options, l.line.Options) && first.note == l.line.Note))
			if !same {
				gone(ss)
				add(l, l.in.Qty)
				continue
			}
			given := 0
			for _, s := range ss {
				given += s.given
				if s.unit != l.line.UnitPrice {
					reprice[s.itemID] = l.line.UnitPrice
				}
			}
			if first.unit != l.line.UnitPrice {
				rev.Repriced = append(rev.Repriced, PushChangedLine{Name: l.in.Name, Qty: min(given, l.in.Qty), UnitPrice: l.line.UnitPrice, From: first.unit})
			}
			switch d := l.in.Qty - given; {
			case d > 0:
				add(l, d)
			case d < 0:
				// the pieces added last go first: the least likely made.
				// What the store took off itself since counts first: the
				// platform says less because the store had less
				for i := len(ss) - 1; i >= 0 && d < 0; i-- {
					s := ss[i]
					k := min(-d, s.given)
					d += k
					if v := k - (s.given - s.live); v > 0 {
						offs = append(offs, takeOff{s.itemID, v})
					}
					if k == s.given {
						drop = append(drop, s.itemID)
					} else {
						less[s.itemID] = k
					}
				}
			}
		}
		for _, ref := range refsNow {
			if !named[ref] {
				gone(stands[ref])
			}
		}

		// the commission as the platform gives it now, or by the rate
		var feeID int64
		if err := tx.QueryRow(ctx, `SELECT id FROM order_platform_fees WHERE order_id=$1 AND kind='commission' FOR UPDATE`, id).Scan(&feeID); err != nil {
			return err
		}
		if in.Commission != nil {
			_, err = tx.Exec(ctx, `UPDATE order_platform_fees SET amount=$2, manual=true, reason=$3, updated_at=now() WHERE id=$1`,
				feeID, *in.Commission, PushCommissionReason)
		} else {
			_, err = tx.Exec(ctx, `UPDATE order_platform_fees SET manual=false, reason='', updated_at=now() WHERE id=$1`, feeID)
		}
		if err != nil {
			return err
		}

		// 1. the new lines and the pieces more: one add-on batch, the
		// kitchen's ticket for it as for any add-on
		accepted := o.Acceptance == "accepted"
		var batchID *int64
		if len(adds) > 0 {
			var bid int64
			if err := tx.QueryRow(ctx, `INSERT INTO order_batches (order_id, seq, source, status, total_before)
				VALUES ($1, (SELECT COALESCE(max(seq), 0) + 1 FROM order_batches WHERE order_id=$1), 'platform', 'accepted', $2)
				RETURNING id`, id, o.Total).Scan(&bid); err != nil {
				return err
			}
			batchID = &bid
			for _, l := range adds {
				opts, _ := json.Marshal(l.line.Options)
				status := "pending"
				if accepted && !l.line.NeedsPrep {
					status = "ready"
				}
				var lineID int64
				if err := tx.QueryRow(ctx, `INSERT INTO order_items (order_id, branch_id, batch_id, item_id, name, name_en,
					unit_price, qty, line_total, options, note, needs_prep, prep_status, basket_no, name_customer, note_tags, base_name,
					price_source)
					VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,1,'',$14,$15,'platform_push') RETURNING id`, id, b.ID, bid,
					l.line.ItemID, l.line.Name, l.line.NameEn, l.line.UnitPrice, l.line.Qty, l.line.LineTotal, opts, l.line.Note,
					l.line.NeedsPrep, status, noteTagsJSON(l.line.NoteTags), l.line.BaseName).Scan(&lineID); err != nil {
					return wrap("insert the platform's added line", err)
				}
				lastSeq++
				if _, err := tx.Exec(ctx, `INSERT INTO platform_push_lines (order_item_id, order_id, seq, ref, code, name, qty,
					unit_price, matched, line_ref) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, lineID, id, lastSeq, l.in.Ref, l.in.Code,
					l.in.Name, l.line.Qty, l.line.UnitPrice, l.matched, l.in.LineRef); err != nil {
					return err
				}
				rev.Added = append(rev.Added, PushChangedLine{Name: l.in.Name, Qty: l.line.Qty, UnitPrice: l.line.UnitPrice})
			}
			// sold on the platform already: taken even past an empty book
			if err := stockSell(ctx, tx, bid, actor, true); err != nil {
				return err
			}
			if accepted {
				if _, err := tx.Exec(ctx, `UPDATE order_items oi SET station_id = st.id, station_name = st.name
					FROM menu_items m JOIN kitchen_stations st ON st.id = m.station_id AND st.active
					WHERE oi.batch_id=$1 AND oi.needs_prep AND m.id = oi.item_id`, bid); err != nil {
					return err
				}
			}
		}
		// 2. the lines gone and the pieces fewer: returned (退货), the made
		// ones the store's loss as any return's; the amounts are left for
		// the one pricing below
		sort.SliceStable(offs, func(i, j int) bool { return offs[i].itemID < offs[j].itemID })
		voidIDs := []int64{}
		for _, t := range offs {
			var vid int64
			q, err := a.voidLine(ctx, tx, t.itemID, VoidInput{Qty: t.qty, Reason: truncateRunes(PushReasonChanged+"："+in.Reason, 200),
				ReasonKind: "customer", noPrice: true, voidID: &vid}, actor, true, false)
			if err != nil {
				return err
			}
			if vid != 0 {
				voidIDs = append(voidIDs, vid)
				rev.Removed = append(rev.Removed, PushChangedLine{Name: q.Name, Qty: q.Qty, UnitPrice: q.Amount / int64(max(q.Qty, 1)), Made: q.Wasted})
			}
		}
		if len(drop) > 0 {
			if _, err := tx.Exec(ctx, `DELETE FROM platform_push_lines WHERE order_id=$1 AND order_item_id = ANY($2)`, id, drop); err != nil {
				return err
			}
		}
		for itemID, k := range less {
			if _, err := tx.Exec(ctx, `UPDATE platform_push_lines SET qty = qty - $3 WHERE order_id=$1 AND order_item_id=$2`, id, itemID, k); err != nil {
				return err
			}
		}
		// 3. a new price of a line that stays: no line moves, the kitchen
		// hears nothing
		for itemID, unit := range reprice {
			if _, err := tx.Exec(ctx, `UPDATE order_items SET unit_price=$3::bigint, line_total=$3::bigint * qty
				WHERE order_id=$1 AND id=$2 AND prep_status <> 'cancelled'`, id, itemID, unit); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE platform_push_lines SET unit_price=$3 WHERE order_id=$1 AND order_item_id=$2`, id, itemID, unit); err != nil {
				return err
			}
		}

		// 4. the money, once, whole (KF10): the lines as they stand now with
		// the offers, the fees and the delivery fee the platform gives now,
		// through the one engine; never an amount added to or taken from
		// the old one
		var revID int64
		if err := tx.QueryRow(ctx, `INSERT INTO platform_push_revisions (order_id, partner_id, branch_id, revision, reason, batch_id,
				void_ids, total_from, total_to, fee_from, fee_to, our_total, platform_paid)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$8,$9,$10,$11,$12) RETURNING id`, id, p.ID, b.ID, in.Revision, in.Reason, batchID, voidIDs,
			o.Total, fee, feeTo, cur.Totals.Total, *in.CustomerPaid).Scan(&revID); err != nil {
			return wrap("write the platform's change", err)
		}
		if err := moneyEvent(ctx, tx, "platform_change", revID, actor); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET packaging_fee=$2 WHERE id=$1`, id, in.PackagingFee); err != nil {
			return err
		}
		m, err := loadMoney(ctx, tx, id)
		if err != nil {
			return err
		}
		mi := platformMoneyIn(b, bp, po)
		var liveSub int64
		for _, l := range m.Lines {
			mi.Lines = append(mi.Lines, pricing.Line{Key: strconv.FormatInt(l.ID, 10), Amount: l.Amount})
			liveSub += l.Amount
		}
		if in.MerchantPromo > liveSub {
			// lines the store took off itself left less than its offer
			return OpenFieldError("merchant_promo", "the store's offer is more than the lines the store still has on the order")
		}
		pr, err := priceMoney(mi)
		if err != nil {
			return err
		}
		if pr.Totals.PlatformSubsidy != in.PlatformPromo {
			return OpenFieldError("platform_promo", "the platform's discount is more than the lines the store still has on the order")
		}
		// KF10, held here too: with every line the platform names on the
		// order (the store took none off itself), the order now comes to
		// what the same content pushed anew comes to, to the cent
		if liveSub == cur.Totals.Subtotal && (pr.Totals.Total != cur.Totals.Total || pr.Totals.TaxAmount != cur.Totals.TaxAmount ||
			pr.Totals.MerchantDiscount != cur.Totals.MerchantDiscount || pr.Totals.PlatformSubsidy != cur.Totals.PlatformSubsidy) {
			return fmt.Errorf("platform change of order %d: priced %d, the same content pushed anew %d (KF10)", id, pr.Totals.Total, cur.Totals.Total)
		}
		if err := saveMoney(ctx, tx, b, id, pr, true); err != nil {
			if ae, ok := err.(*Error); ok && ae.Code == "VALIDATION" && strings.Contains(ae.Message, "charges are more") {
				return OpenFieldError("commission", "the commission is more than the store receives for this order")
			}
			return err
		}
		t := pr.Totals
		if batchID != nil {
			if _, err := tx.Exec(ctx, `UPDATE order_batches SET total_after=$2 WHERE id=$1`, *batchID, t.Total); err != nil {
				return err
			}
		}
		if len(voidIDs) > 0 {
			if _, err := tx.Exec(ctx, `UPDATE order_voids SET total_before=$2, total_after=$3 WHERE id = ANY($1)`, voidIDs, o.Total, t.Total); err != nil {
				return err
			}
		}
		if accepted && len(adds) > 0 {
			// a packed order waits for the added lines and is packed again
			if o.Packing == "packed" {
				if _, err := tx.Exec(ctx, `UPDATE orders SET packing_status='waiting_items', fulfillment_status='none' WHERE id=$1`, id); err != nil {
					return err
				}
			}
			if err := recomputePacking(ctx, tx, id); err != nil {
				return err
			}
		}

		// what the platform says its customer paid now against what the
		// order as it gives it comes to (KF3)
		check := "ok"
		if cur.Totals.Total != *in.CustomerPaid {
			check = "mismatch"
		}
		if _, err := tx.Exec(ctx, `UPDATE platform_pushes SET revision=$2, platform_paid=$3, our_total=$4, amount_check=$5,
				delivery_fee=$6, commission_given=$7,
				unmatched_lines=(SELECT count(*) FROM platform_push_lines l WHERE l.order_id=$1 AND l.matched = 'none')
			WHERE order_id=$1`, id, in.Revision, *in.CustomerPaid, cur.Totals.Total, check, feeTo, in.Commission); err != nil {
			return wrap("keep the platform's change", err)
		}
		added, _ := json.Marshal(rev.Added)
		removed, _ := json.Marshal(rev.Removed)
		repriced, _ := json.Marshal(rev.Repriced)
		body, err := a.seal(ctx, "platform_push", pushRevisionWhat(revID), raw)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE platform_push_revisions SET added=$2, removed=$3, repriced=$4, total_to=$5, body=$6 WHERE id=$1`,
			revID, added, removed, repriced, t.Total, body); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE orders SET version=version+1, updated_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
		if err := audit(ctx, tx, b.ID, id, actor, "order.platform_changed", map[string]any{"partner_id": p.ID, "partner": p.Name,
			"platform": bp.Name, "revision": in.Revision, "reason": in.Reason, "added": len(rev.Added), "removed": len(rev.Removed),
			"repriced": len(rev.Repriced), "total_before": o.Total, "total": t.Total, "fee_from": fee, "fee_to": feeTo,
			"platform_paid": *in.CustomerPaid, "our_total": cur.Totals.Total, "amount_check": check}); err != nil {
			return err
		}
		// the store's own systems hear of it with the events they know
		// (§11): order.items_changed when the lines' sum moved (the orders
		// trigger), order.amount_changed when only the amount did
		if t.Total != o.Total && t.Subtotal == subWas {
			if _, err := tx.Exec(ctx, `SELECT open_event($1, 'order.amount_changed', 'order', $2, jsonb_build_object('total', $3::bigint))`,
				b.ID, id, o.Total); err != nil {
				return err
			}
		}
		// the store's rider who has the order assigned hears of new lines
		// (the returns told them, voidLine)
		riders := []int64{}
		if len(adds) > 0 {
			var riderID int64
			err := tx.QueryRow(ctx, `SELECT rider_id FROM delivery_tasks WHERE order_id=$1 AND status='assigned'`, id).Scan(&riderID)
			if err == nil {
				riders = append(riders, riderID)
				if err := a.pushRider(ctx, tx, riderID, id, "appended"); err != nil {
					return err
				}
			} else if !isNoRows(err) {
				return err
			}
		}
		return notify(ctx, tx, Event{BranchID: b.ID, OrderID: id, RiderIDs: riders})
	})
	if err != nil {
		return nil, err
	}
	r, err := a.pushResult(ctx, a.DB, p, id)
	if err != nil {
		return nil, err
	}
	r.Replayed = replayed
	return r, nil
}

func pushRevisionWhat(id int64) string {
	return "platform_push_revisions.body:" + strconv.FormatInt(id, 10)
}

// PlatformRevisionSeen is the order desk saying it saw what the platform
// changed on the order (知道了): the red mark goes. Said twice it is said.
func (a *App) PlatformRevisionSeen(ctx context.Context, orderID int64, actor Actor) (*Order, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		o, err := lockOrder(ctx, tx, orderID)
		if err != nil {
			return err
		}
		var by *int64
		if actor.ID != 0 {
			by = &actor.ID
		}
		tag, err := tx.Exec(ctx, `UPDATE platform_pushes SET revision_seen=revision, revision_seen_at=now(), revision_seen_by=$2
			WHERE order_id=$1 AND revision_seen < revision`, orderID, by)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var pushed bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM platform_pushes WHERE order_id=$1)`, orderID).Scan(&pushed); err != nil {
				return err
			}
			if !pushed {
				return ErrInvalidState("not an order a platform pushed")
			}
			return nil
		}
		if err := bump(ctx, tx, orderID); err != nil {
			return err
		}
		if err := audit(ctx, tx, o.BranchID, orderID, actor, "order.platform_change_seen", map[string]any{}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: o.BranchID, OrderID: orderID})
	})
	if err != nil {
		return nil, err
	}
	return loadOrder(ctx, a.DB, orderID)
}

// pushRevisionsShown is how many of an order's changes its page lists.
const pushRevisionsShown = 20

// loadPushRevisions puts the platform's changes on the pushed orders of
// out, oldest first.
func loadPushRevisions(ctx context.Context, q Querier, ids []int64, out map[int64]*PlatformInfo) error {
	return rowsEach(ctx, q, `SELECT order_id, revision, reason, added, removed, repriced, total_from, total_to, fee_from, fee_to, created_at
		FROM (SELECT r.*, row_number() OVER (PARTITION BY r.order_id ORDER BY r.id DESC) AS n
			FROM platform_push_revisions r WHERE r.order_id = ANY($1)) x
		WHERE n <= $2 ORDER BY order_id, id`, []any{ids, pushRevisionsShown}, func(r pgx.Rows) error {
		var oid int64
		var v PushRevision
		var added, removed, repriced []byte
		if err := r.Scan(&oid, &v.Revision, &v.Reason, &added, &removed, &repriced, &v.TotalFrom, &v.TotalTo, &v.FeeFrom, &v.FeeTo, &v.At); err != nil {
			return err
		}
		_ = json.Unmarshal(added, &v.Added)
		_ = json.Unmarshal(removed, &v.Removed)
		_ = json.Unmarshal(repriced, &v.Repriced)
		if info := out[oid]; info != nil && info.Push != nil {
			info.Push.Revisions = append(info.Push.Revisions, v)
		}
		return nil
	})
}
