package app

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/brianabc121/waimai/internal/pricing"
)

// CheckOrderMoney checks one stored order against the rules of
// docs/PRICING_CHECK.md §2 and returns one line per broken rule (nil when
// all hold). It only reads.
//
// Besides the sums on the order (D1–D9, D12–D15), it replays the order (R1–R3): it
// prices the order again from nothing but what the order itself holds — its
// fee rates, its live dishes, the rules of its dish promotions, what its
// promotion and coupons took off, the discount at checkout — and the result
// must be what is stored, to the cent, line by line. A change that writes
// an amount the engine would not give back breaks it.
//
// What the order took from stock is checked with it (KC6,
// docs/PRICING_CHECK.md §2.2g): the stock code is on the list of §0.
func (a *App) CheckOrderMoney(ctx context.Context, orderID int64) ([]string, error) {
	bad, err := a.checkOrderAmounts(ctx, orderID)
	if err != nil {
		return nil, err
	}
	more, err := checkOrderStock(ctx, a.DB, orderID)
	if err != nil {
		return nil, err
	}
	bad = append(bad, more...)
	more, err = a.checkGroupOrder(ctx, orderID)
	if err != nil {
		return nil, err
	}
	bad = append(bad, more...)
	more, err = a.checkGroupRun(ctx, orderID)
	if err != nil {
		return nil, err
	}
	bad = append(bad, more...)
	more, err = a.checkPayAsk(ctx, orderID)
	return append(bad, more...), err
}

// checkGroupRun checks an order of a 商家拼单 against SJ34–SJ41 of
// docs/PRICING_CHECK.md §2: it is the run's store's and brand's, served
// the run's way at the run's time, one of the store's own link; an order to
// the run's place has the run's delivery fee, at the counter none; it has a
// number in the run, and its customer no other live order there. The
// amounts themselves are checked as any order's (checkOrderAmounts).
func (a *App) checkGroupRun(ctx context.Context, orderID int64) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	var run *int64
	var no *int
	var branch, brand, ship int64
	var service, typ, status, phone string
	var at *time.Time
	if err := a.DB.QueryRow(ctx, `SELECT group_run_id, run_no, branch_id, brand_id, delivery_fee, service_type, order_type,
			acceptance_status, customer_phone, scheduled_for FROM orders WHERE id=$1`, orderID).
		Scan(&run, &no, &branch, &brand, &ship, &service, &typ, &status, &phone, &at); err != nil {
		return nil, err
	}
	if run == nil {
		return nil, nil
	}
	r, err := loadRun(ctx, a.DB, *run, false)
	if err != nil {
		return nil, err
	}
	if r.branchID != branch || r.brandID != brand {
		fail("SJ34: the order is of store %d brand %d, its run of store %d brand %d", branch, brand, r.branchID, r.brandID)
	}
	if service != r.service() {
		fail("SJ19: the order is a %s, its run's way is %s", service, r.mode)
	}
	if at == nil || !at.Equal(r.serveAt) {
		fail("SJ38: the order is for %v, its run for %v", at, r.serveAt)
	}
	switch r.mode {
	case "drop":
		if ship != r.fee {
			fail("SJ35: the order's delivery fee is %d, the run's %d", ship, r.fee)
		}
	case "pickup":
		if ship != 0 {
			fail("SJ35: an order at the counter has a delivery fee of %d", ship)
		}
	}
	if typ != TypeWeb {
		fail("SJ41: an order of a run is of the store's own link, this one is %q", typ)
	}
	if no == nil || *no < 1 {
		fail("SJ21: the order has no number in its run")
	}
	if status == "pending" || status == "accepted" {
		var mine int
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM orders o WHERE o.group_run_id=$1 AND o.customer_phone=$2 AND `+runLive,
			*run, phone).Scan(&mine); err != nil {
			return nil, err
		}
		if mine != 1 {
			fail("SJ39: its customer has %d live orders on the run", mine)
		}
	}
	more, err := a.checkRunPay(ctx, orderID, r, status)
	return append(bad, more...), err
}

// checkRunPay checks the payment of an order of a run against SJ44–SJ47 of
// docs/PRICING_CHECK.md §2: only a run paid first has transfers said of it;
// nothing of it is paid at the door; one accepted with nothing added to it
// was paid before (a transfer the store saw, or balances paid it all); a
// transfer the store saw is what the order took in that way, of its way.
func (a *App) checkRunPay(ctx context.Context, orderID int64, r *runRow, status string) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	var claims, confirmed int
	var amount, channel int64
	if err := a.DB.QueryRow(ctx, `SELECT count(*)::int, count(*) FILTER (WHERE status = 'confirmed')::int,
			coalesce(max(amount) FILTER (WHERE status = 'confirmed'), 0), coalesce(max(channel_id) FILTER (WHERE status = 'confirmed'), 0)
		FROM order_pay_claims WHERE order_id=$1`, orderID).Scan(&claims, &confirmed, &amount, &channel); err != nil {
		return nil, err
	}
	if r.pay != "first" {
		if claims > 0 {
			fail("SJ45: a run paid at the door has %d transfers said of its order", claims)
		}
		return bad, nil
	}
	var total, credit int64
	var received *int64
	var method string
	var payChannel *int64
	var tender *int64
	var changeTo *string
	var added int
	if err := a.DB.QueryRow(ctx, `SELECT o.total, o.credit_paid, o.amount_received, o.payment_method, o.pay_channel_id, o.cash_tender,
			o.change_to, (SELECT count(*)::int FROM order_batches b WHERE b.order_id = o.id AND b.seq > 1)
		FROM orders o WHERE o.id=$1`, orderID).Scan(&total, &credit, &received, &method, &payChannel, &tender, &changeTo, &added); err != nil {
		return nil, err
	}
	if tender != nil || (changeTo != nil && *changeTo != "") {
		fail("SJ44: an order of a run paid first says how it pays at the door")
	}
	if confirmed > 1 {
		fail("SJ45: %d transfers of the order were seen", confirmed)
	}
	if confirmed == 1 {
		if method != "prepaid" || received == nil || *received != amount || payChannel == nil || *payChannel != channel {
			fail("SJ45: the transfer seen was %d by way %d, the order took in %v by way %v (%s)", amount, channel, received, payChannel, method)
		}
	}
	if status == "accepted" && added == 0 && method != "prepaid" && credit < total {
		// what balances paid as it was placed, before anything was given
		// back of it (a refund after it was delivered)
		var spent int64
		if err := a.DB.QueryRow(ctx, `SELECT coalesce(-sum(p.amount) FILTER (WHERE p.amount < 0), 0)::bigint
			FROM wallet_journals j JOIN wallet_postings p ON p.journal_id = j.id
			WHERE j.order_id=$1 AND j.kind IN ('spend', 'stored_spend')`, orderID).Scan(&spent); err != nil {
			return nil, err
		}
		if spent < total {
			fail("SJ47: accepted unpaid: it came to %d, balances paid %d and no transfer was seen", total, spent)
		}
	}
	return bad, nil
}

// checkPayAsk checks an order a friend pays (让 TA 帮忙付款) against DF3,
// DF6–DF8, DF10, DF12 and DF13 of docs/PRICING_CHECK.md §2.2u: it waits for
// one exactly while its asking is open with nothing to look at; the one it
// names as its payer is who paid its asking, never who placed it; it never
// comes to more than they paid; what they paid is what it took in, the way
// they paid it, and nothing else was paid of it.
func (a *App) checkPayAsk(ctx context.Context, orderID int64) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	var customer, payer, creditOf, total, credit, pack, received, topup, kept int64
	var waiting, closed bool
	var status, payment, method, payType, changeTo string
	var tender *int64
	var asks, first, unseen, paid int
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(o.customer_id, 0), COALESCE(o.payer_customer_id, 0), COALESCE(o.credit_customer_id, 0),
			o.total, o.credit_paid, o.pack_paid, COALESCE(o.amount_received, 0), o.topup_cash, o.fail_kept, o.awaiting_payer,
			o.acceptance_status IN ('cancelled', 'rejected'), o.acceptance_status, o.payment_status, o.payment_method, o.pay_type,
			o.cash_tender, COALESCE(o.change_to, ''),
			(SELECT count(*) FROM pay_asks p WHERE p.order_id = o.id)::int,
			(SELECT count(*) FROM pay_asks p WHERE p.order_id = o.id AND p.status = 'open' AND p.timing = 'first')::int,
			(SELECT count(*) FROM order_pay_claims c WHERE c.order_id = o.id AND c.status = 'submitted')::int,
			(SELECT count(*) FROM pay_asks p WHERE p.order_id = o.id AND p.paid_by IS NOT NULL)::int
		FROM orders o WHERE o.id=$1`, orderID).Scan(&customer, &payer, &creditOf, &total, &credit, &pack, &received, &topup, &kept, &waiting,
		&closed, &status, &payment, &method, &payType, &tender, &changeTo, &asks, &first, &unseen, &paid); err != nil {
		return nil, err
	}
	if want := first == 1 && unseen == 0; waiting != want {
		fail("DF3: waits for a friend to pay it: %v, with %d open askings to pay first and %d transfers to look at", waiting, first, unseen)
	}
	if first > 0 && status != "pending" {
		fail("DF3: %s with an asking to pay first still open", status)
	}
	if asks == 0 && payer == 0 {
		return bad, nil
	}
	if (payer != 0) != (paid == 1) || paid > 1 {
		fail("DF12: the order names customer %d as its payer, %d of its askings are paid", payer, paid)
	}
	if payer == 0 || paid != 1 {
		return bad, nil
	}
	var by, amount, seen, sender int64
	var how string
	var confirmed int
	if err := a.DB.QueryRow(ctx, `SELECT p.paid_by, p.paid_how, p.paid_amount, COALESCE(c.amount, 0), COALESCE(c.customer_id, 0),
			(SELECT count(*) FROM order_pay_claims x WHERE x.order_id = p.order_id AND x.status = 'confirmed')::int
		FROM pay_asks p LEFT JOIN order_pay_claims c ON c.id = p.claim_id AND c.order_id = p.order_id AND c.status = 'confirmed'
		WHERE p.order_id=$1 AND p.paid_by IS NOT NULL`, orderID).Scan(&by, &how, &amount, &seen, &sender, &confirmed); err != nil {
		return nil, err
	}
	if by != payer || payer == customer {
		fail("DF12: customer %d paid the asking, the order of customer %d names %d", by, customer, payer)
	}
	if !closed && total > amount {
		fail("DF10: the order comes to %d, its friend paid %d", total, amount)
	}
	if creditOf != 0 && creditOf != payer {
		fail("DF12: customer %d's balance pays an order customer %d paid", creditOf, payer)
	}
	switch how {
	case "credit":
		if confirmed != 0 || method == "prepaid" {
			fail("DF6: paid from a balance, and %d transfers seen (%s)", confirmed, method)
		}
		if !closed && credit != total {
			fail("DF7: the friend's balance pays %d of %d", credit, total)
		}
		if received != 0 {
			fail("DF13: paid from a friend's balance, and %d taken besides", received)
		}
	case "transfer":
		if confirmed != 1 || seen != amount || sender != payer {
			fail("DF8: %d transfers seen, that of customer %d of %d; the asking says %d by customer %d", confirmed, sender, seen, amount, payer)
		}
		if method != "prepaid" || payType != "online" || payment != "paid" || received != amount {
			fail("DF8: a transfer of %d was seen, the order took in %d (%s, %s, %s)", amount, received, method, payType, payment)
		}
		if credit != 0 {
			fail("DF6: paid by a transfer, and %d from a balance besides", credit)
		}
	}
	if pack != 0 || topup != 0 {
		fail("DF13: a friend paid it, and %d was taken in cash, %d from cards", topup, pack)
	}
	if !closed && (tender != nil || changeTo != "") {
		fail("DF13: a friend paid it, and it says how it pays at the door")
	}
	if kept > amount {
		fail("DF10: %d kept of what the friend paid, %d", kept, amount)
	}
	return bad, nil
}

// checkGroupOrder checks the order of a group order (拼单,
// docs/USER_GROUP_DESIGN.md §12) against HD1–HD8 of docs/PRICING_CHECK.md
// §2: who added each line is one of its people, and what each of them owes
// the one who paid — as the pages read it (gorderSplitOf) — is their own
// lines plus their part of the rest, adding up to what the order comes to,
// to the cent. The sums are made again here from the stored lines, in SQL,
// and by pricing.CheckGroupSplit on its own arithmetic. Any other order
// names nobody on its lines.
func (a *App) checkGroupOrder(ctx context.Context, orderID int64) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	var cart, customer, starter, cartOrder int64
	var cartStatus, status string
	var named, strangers int
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(o.group_cart_id, 0), coalesce(o.customer_id, 0), coalesce(c.customer_id, 0),
			coalesce(c.order_id, 0), coalesce(c.status, ''), o.acceptance_status,
			(SELECT count(*) FROM order_items i WHERE i.order_id = o.id AND i.added_by IS NOT NULL),
			(SELECT count(*) FROM order_items i WHERE i.order_id = o.id AND i.added_by IS NOT NULL AND NOT EXISTS (
				SELECT 1 FROM group_cart_payers p WHERE p.cart_id = o.group_cart_id AND p.customer_id = i.added_by))
		FROM orders o LEFT JOIN group_carts c ON c.id = o.group_cart_id WHERE o.id = $1`, orderID).
		Scan(&cart, &customer, &starter, &cartOrder, &cartStatus, &status, &named, &strangers); err != nil {
		return nil, err
	}
	if cart == 0 {
		// HD2 only a group order says who added a line
		if named != 0 {
			fail("HD2 %d lines name who added them, and the order is no group order", named)
		}
		return bad, nil
	}
	// HD1 it is the starter's own order, and the cart's one order
	if customer != starter || cartOrder != orderID || cartStatus != "ordered" {
		fail("HD1 the order is customer %d's, its group order is %d's with order %d (%s)", customer, starter, cartOrder, cartStatus)
	}
	// HD2 whoever added a line is one of the group order's people
	if strangers != 0 {
		fail("HD2 %d lines were added by someone who is not of the group order", strangers)
	}
	// HD3, HD7 what each one's portions still on the order come to, and
	// whether they still count, from the stored lines: a line's amount less
	// its discount share plus its service share (and its tax where tax is on
	// top), for the portions not refunded
	const lineCTE = `WITH l AS (
			SELECT i.id, coalesce(i.added_by, c.customer_id) AS who, i.qty, i.is_gift,
				i.line_total - i.discount_share + i.service_share + CASE WHEN o.tax_inclusive THEN 0 ELSE i.tax_share END AS share
			FROM order_items i JOIN orders o ON o.id = i.order_id JOIN group_carts c ON c.id = o.group_cart_id
			WHERE i.order_id = $1 AND i.prep_status <> 'cancelled'),
		b AS (
			SELECT r.id AS refund, r.amount, (x->>'item_id')::bigint AS line, (x->>'qty')::int AS n,
				sum((x->>'qty')::int) OVER (PARTITION BY (x->>'item_id')::bigint ORDER BY r.id) AS upto
			FROM order_refunds r, jsonb_array_elements(r.lines) x WHERE r.order_id = $1)`
	// what kept of a line's qty portions come to: all, nothing, or the part rounded down
	const part = `CASE WHEN l.share <= 0 OR %[1]s <= 0 THEN 0 WHEN %[1]s >= l.qty THEN l.share ELSE floor(l.share::numeric * (%[1]s) / l.qty) END`
	rows, err := a.DB.Query(ctx, lineCTE+`
		SELECT p.customer_id, coalesce(p.owed, -1),
			coalesce((SELECT sum(`+fmt.Sprintf(part, "k.kept")+`) FROM l, LATERAL (SELECT greatest(0, l.qty
				- coalesce((SELECT max(b.upto) FROM b WHERE b.line = l.id), 0)) AS kept) k WHERE l.who = p.customer_id), 0)::bigint,
			EXISTS (SELECT 1 FROM l WHERE l.who = p.customer_id AND NOT l.is_gift
				AND l.qty > coalesce((SELECT max(b.upto) FROM b WHERE b.line = l.id), 0))
		FROM group_cart_payers p WHERE p.cart_id = $2 ORDER BY p.pos`, orderID, cart)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var who, owed []int64
	var people []pricing.GroupPerson
	at := map[int64]int{}
	for rows.Next() {
		var id, was int64
		var p pricing.GroupPerson
		if err := rows.Scan(&id, &was, &p.Goods, &p.Head); err != nil {
			return nil, err
		}
		at[id] = len(who)
		who, owed, people = append(who, id), append(owed, was), append(people, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if len(who) == 0 || who[0] != starter {
		fail("HD4 the group order's first person is not its starter (%d people)", len(who))
		return bad, nil
	}
	s, err := gorderSplitOf(ctx, a.DB, cart, orderID)
	if err != nil {
		return nil, err
	}
	if len(s.who) != len(who) {
		fail("HD5 the pages read %d people, the group order has %d", len(s.who), len(who))
		return bad, nil
	}
	dead := status == "rejected" || status == "cancelled"
	var total int64
	if err := a.DB.QueryRow(ctx, `SELECT o.total - coalesce((SELECT sum(r.amount) FROM order_refunds r WHERE r.order_id = o.id), 0)
		FROM orders o WHERE o.id = $1`, orderID).Scan(&total); err != nil {
		return nil, err
	}
	if dead {
		// an order refused or cancelled: nobody owes anything
		for i := range s.due {
			if s.due[i] != 0 || !s.dead {
				fail("HD5 person %d owes %d for an order that was %s", i, s.due[i], status)
			}
		}
	} else {
		// HD6 each refund: what the portions it gave back came to (from the
		// stored lines, portion by portion in the order of the refunds), and
		// what of it came off each as the pages read it
		rrows, err := a.DB.Query(ctx, lineCTE+`
			SELECT b.refund, b.amount, l.id, l.who,
				(`+fmt.Sprintf(part, "greatest(0, l.qty - (b.upto - b.n))")+` - `+fmt.Sprintf(part, "greatest(0, l.qty - b.upto)")+`)::bigint
			FROM b JOIN l ON l.id = b.line WHERE b.n > 0 ORDER BY b.refund, l.id`, orderID)
		if err != nil {
			return nil, err
		}
		defer rrows.Close()
		type back struct {
			amount             int64
			lines, by, portion []int64
		}
		var order []int64
		refunds := map[int64]*back{}
		for rrows.Next() {
			var id, amount, line, by, portion int64
			if err := rrows.Scan(&id, &amount, &line, &by, &portion); err != nil {
				return nil, err
			}
			r := refunds[id]
			if r == nil {
				r = &back{amount: amount}
				refunds[id], order = r, append(order, id)
			}
			r.lines, r.by, r.portion = append(r.lines, line), append(r.by, by), append(r.portion, portion)
		}
		if err := rrows.Err(); err != nil {
			return nil, err
		}
		rrows.Close()
		read := map[int64]gorderRefund{}
		for _, r := range s.refunds {
			if len(r.lines) > 0 {
				read[r.id] = r
			}
		}
		if len(read) != len(order) {
			fail("HD6 the pages read %d refunds of its lines, the order has %d", len(read), len(order))
		}
		for _, id := range order {
			r, got := refunds[id], read[id]
			if !slices.Equal(got.lines, r.lines) || !slices.Equal(got.portions, r.portion) {
				fail("HD6 refund %d: the pages read lines %v coming to %v, the lines give %v coming to %v", id,
					got.lines, got.portions, r.lines, r.portion)
				continue
			}
			for _, m := range pricing.CheckGroupRefund(r.amount, r.portion, got.off) {
				fail("%s (refund %d)", m, id)
			}
			// what the refund did not give back for the portions stays with whoever added them
			for i := range r.lines {
				if k, ok := at[r.by[i]]; ok {
					people[k].Goods += r.portion[i] - got.off[i]
				}
			}
		}
		if s.total != total {
			fail("HD5 the pages share %d, the order comes to %d", s.total, total)
		}
		for i := range who {
			if s.who[i] != who[i] || s.people[i] != people[i] {
				fail("HD3 person %d: the pages read goods %d (head %v), the lines give %d (head %v)", i,
					s.people[i].Goods, s.people[i].Head, people[i].Goods, people[i].Head)
			}
		}
		bad = append(bad, pricing.CheckGroupSplit(total, people, s.due)...)
		// HD8 on a treat the starter owes the whole order and nobody else anything
		if s.treat {
			bad = append(bad, pricing.CheckGroupTreat(total, s.owes())...)
		}
	}
	// HD5 what was written down when the order was placed: everyone has an
	// amount, and they add up to what the order was then
	var placed, sum int64
	if err := a.DB.QueryRow(ctx, `SELECT coalesce((SELECT e.total FROM order_money_events e WHERE e.order_id = $1 AND e.kind = 'placed'
		ORDER BY e.id DESC LIMIT 1), -1)`, orderID).Scan(&placed); err != nil {
		return nil, err
	}
	for i, v := range owed {
		if v < 0 {
			fail("HD5 person %d has no amount from when the order was placed", i)
		}
		sum += max(0, v)
	}
	if sum != placed {
		fail("HD5 when it was placed the people owed %d together, the order was %d", sum, placed)
	}
	if s.treat && placed >= 0 {
		for _, m := range pricing.CheckGroupTreat(placed, owed) {
			fail("%s (when it was placed)", m)
		}
	}
	return bad, nil
}

func (a *App) checkOrderAmounts(ctx context.Context, orderID int64) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }

	var o struct {
		status                                                  string
		sub, pack, ship, svc, tax, disc, merch, platf, staff    int64
		round, total, rows, perLine, ledger, refunded, negative int64
		incl, hasRows                                           bool
		otype                                                   string
		platfRows                                               int64
		cashRound                                               int64
	}
	if err := a.DB.QueryRow(ctx, `SELECT o.acceptance_status, o.subtotal, o.packaging_fee, o.delivery_fee,
		o.service_charge, o.tax_amount, o.discount, o.merchant_discount, o.platform_subsidy, o.staff_discount,
		o.round_off, o.total, o.tax_inclusive,
		EXISTS (SELECT 1 FROM order_discounts d WHERE d.order_id = o.id),
		COALESCE((SELECT sum(amount) FROM order_discounts d WHERE d.order_id = o.id), 0),
		COALESCE((SELECT sum(v.value::bigint) FROM order_discounts d, jsonb_each_text(d.per_line) v
			WHERE d.order_id = o.id), 0),
		COALESCE((SELECT sum(e.delta_total) FROM order_money_events e WHERE e.order_id = o.id), 0),
		COALESCE((SELECT sum(r.amount) FROM order_refunds r WHERE r.order_id = o.id), 0),
		(SELECT count(*) FROM order_discounts d WHERE d.order_id = o.id AND d.amount < 0),
		o.order_type, (SELECT count(*) FROM order_discounts d WHERE d.order_id = o.id AND d.funded_by = 'platform'),
		o.cash_round
		FROM orders o WHERE o.id = $1`, orderID).Scan(&o.status, &o.sub, &o.pack, &o.ship, &o.svc, &o.tax, &o.disc,
		&o.merch, &o.platf, &o.staff, &o.round, &o.total, &o.incl, &o.hasRows, &o.rows, &o.perLine, &o.ledger,
		&o.refunded, &o.negative, &o.otype, &o.platfRows, &o.cashRound); err != nil {
		return nil, err
	}
	// D1 no amount below 0
	for name, v := range map[string]int64{"subtotal": o.sub, "packaging": o.pack, "delivery": o.ship,
		"service": o.svc, "tax": o.tax, "discount": o.disc, "merchant": o.merch, "platform": o.platf,
		"staff": o.staff, "round_off": o.round, "total": o.total, "discount rows below 0": o.negative} {
		if v < 0 || (name == "discount rows below 0" && v > 0) {
			fail("D1 %s is %d", name, v)
		}
	}
	// D6 the ledger adds up to the total (it records rejected orders too)
	if o.ledger != o.total {
		fail("D6 money ledger adds up to %d, total %d", o.ledger, o.total)
	}
	// GZ6 a new address that moved the money (docs/ORDER_EDIT_DESIGN.md
	// §12) has its own line in the ledger, of the amounts its change wrote
	// down; the fee moved, and no such line is anyone else's
	var gzChanges, gzLedgered, gzSameFee, gzEvents int
	if err := a.DB.QueryRow(ctx, `SELECT count(*),
			count(*) FILTER (WHERE (SELECT count(*) FROM order_money_events e WHERE e.order_id = c.order_id
				AND e.kind = 'address' AND e.ref_id = c.id AND e.total = c.total_to AND e.total - e.delta_total = c.total_from) = 1),
			count(*) FILTER (WHERE c.fee_from = c.fee_to),
			(SELECT count(*) FROM order_money_events e WHERE e.order_id = $1 AND e.kind = 'address')
		FROM order_changes c WHERE c.order_id = $1 AND c.fee_to IS NOT NULL`, orderID).
		Scan(&gzChanges, &gzLedgered, &gzSameFee, &gzEvents); err != nil {
		return nil, err
	}
	if gzLedgered != gzChanges || gzEvents != gzChanges || gzSameFee != 0 {
		fail("GZ6 %d address changes moved money, %d of them in the ledger as written down, %d address lines, %d kept the fee",
			gzChanges, gzLedgered, gzEvents, gzSameFee)
	}
	// LQ2 a discount after the rider set off (docs/CASH_CHANGE_DESIGN.md §4)
	// is written down as a change of its own with the amount to pay before
	// and after, and its line in the ledger points at it with those amounts;
	// no other line of the ledger points at a change of the discount. LQ1 no
	// discount changes once the rider took money at the door.
	var lqChanges, lqLedgered, lqEvents, lqAfterCash int
	if err := a.DB.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM order_changes c WHERE c.order_id = $1 AND c.reason = 'discount'),
			(SELECT count(*) FROM order_changes c WHERE c.order_id = $1 AND c.reason = 'discount'
				AND (SELECT count(*) FROM order_money_events e WHERE e.order_id = c.order_id AND e.kind = 'adjust'
					AND e.ref_id = c.id AND e.total = c.total_to AND e.total - e.delta_total = c.total_from) = 1),
			(SELECT count(*) FROM order_money_events e WHERE e.order_id = $1 AND e.kind = 'adjust' AND e.ref_id IS NOT NULL),
			(SELECT count(*) FROM order_money_events e JOIN cash_collections k ON k.order_id = e.order_id
				WHERE e.order_id = $1 AND e.kind = 'adjust' AND e.created_at > k.created_at)`, orderID).
		Scan(&lqChanges, &lqLedgered, &lqEvents, &lqAfterCash); err != nil {
		return nil, err
	}
	if lqLedgered != lqChanges || lqEvents != lqChanges {
		fail("LQ2 %d discounts after the rider set off, %d of them in the ledger as written down, %d ledger lines point at one",
			lqChanges, lqLedgered, lqEvents)
	}
	if lqAfterCash != 0 {
		fail("LQ1 %d discounts after the rider took money at the door", lqAfterCash)
	}
	// LQ5 cash rounded when it was taken (docs/CASH_CHANGE_DESIGN.md §5.2):
	// only an order cash was taken for, its lines in the ledger adding up
	// to exactly that much (taken back when paid another way after all: 0)
	var cashRound, crDelta int64
	var crEvents int
	var tookCash bool
	if err := a.DB.QueryRow(ctx, `SELECT o.cash_round,
			(SELECT count(*) FROM order_money_events e WHERE e.order_id = o.id AND e.kind = 'cash_round'),
			COALESCE((SELECT sum(e.delta_total) FROM order_money_events e WHERE e.order_id = o.id AND e.kind = 'cash_round'), 0),
			o.pay_type = 'cash' OR o.topup_cash > 0 OR EXISTS (SELECT 1 FROM cash_collections k WHERE k.order_id = o.id)
		FROM orders o WHERE o.id = $1`, orderID).Scan(&cashRound, &crEvents, &crDelta, &tookCash); err != nil {
		return nil, err
	}
	if crDelta != -cashRound || (cashRound != 0 && !tookCash) {
		fail("LQ5 cash rounded by %d (cash taken %v), %d ledger lines of %d", cashRound, tookCash, crEvents, crDelta)
	}
	// W4–W7 the order's store balance (docs/REFUND_BALANCE_DESIGN.md §11)
	for _, b := range checkOrderCredit(ctx, a.DB, orderID) {
		fail("%s", b)
	}
	// LQ13, LQ14, W59, W60 the change of the order's cash kept as a balance
	// (docs/CHANGE_TO_BALANCE_DESIGN.md §10)
	for _, b := range checkOrderChange(ctx, a.DB, orderID) {
		fail("%s", b)
	}
	// FW3–FW7, W64 the platform's fee on the order and its lines in the
	// merchant's fee book (docs/PLATFORM_FEE_DESIGN.md §9)
	fees, err := checkOrderFee(ctx, a.DB, orderID)
	if err != nil {
		return nil, err
	}
	bad = append(bad, fees...)
	// W70 what the platform's coupons took off the order is in its
	// merchant's balance once it is completed, not before (PLATFORM_FEE_DESIGN.md §13.7)
	subs, err := checkOrderSubsidy(ctx, a.DB, orderID)
	if err != nil {
		return nil, err
	}
	bad = append(bad, subs...)
	// D12 platform coupons are for the mall: an order on the store's own page
	// has no platform-funded discount (docs/ORDER_TYPES_DESIGN.md §9.4)
	if o.otype == "web" && (o.platf != 0 || o.platfRows != 0) {
		fail("D12 order on the store's own page has platform discount %d (%d rows)", o.platf, o.platfRows)
	}
	// D17 a level coupon (docs/USER_LEVEL_DESIGN.md §8.2, DJ35) is a platform
	// coupon like any other, which the platform pays for: on an order of
	// goods by the customer it was given to, at a store of the coupon's
	// country and money, and it takes off no more than it is worth. The
	// row stays with a cancelled order whose coupon went back, so nothing
	// is asked of the coupon's state.
	var levelOdd int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM order_discounts d
		JOIN customer_coupons c ON c.id = d.coupon_id AND c.`+levelCouponSQL+`
		JOIN orders o ON o.id = d.order_id JOIN branches b ON b.id = o.branch_id
		WHERE d.order_id = $1 AND NOT (c.issuer = 'platform' AND c.kind = 'platform_free' AND d.kind = 'platform_free' AND d.funded_by = 'platform'
			AND o.kind = 'goods' AND o.customer_id IS NOT DISTINCT FROM c.customer_id AND c.currency = o.currency
			AND upper(c.country_code) = upper(b.country_code) AND d.amount BETWEEN 0 AND c.value)`, orderID).Scan(&levelOdd); err != nil {
		return nil, err
	}
	if levelOdd > 0 {
		fail("D17 %d level coupons that are not the customer's platform coupon for an order of goods in their country, or take off more than they are worth", levelOdd)
	}
	// D15 a staff order and its member are of one brand, and its number ends
	// with the member's number (docs/MULTI_BRAND_DESIGN.md §11.2). Orders
	// numbered before store codes (docs/ORDER_TYPES_DESIGN.md) keep their old
	// numbers and are only held to the brand. LS5: at an outlet of a head
	// office brand the member is the brand's (kept under its first outlet),
	// and a member who joined the brand's list with a new number, or was
	// merged into another, still has the orders numbered with the old one
	// (store_members.former_nos, docs/CHAIN_DESIGN.md §24.11).
	if o.otype == TypeStaff {
		var sameBrand, numbered bool
		err := a.DB.QueryRow(ctx, `SELECT m.brand_id = `+memberBrandSQL("o.brand_id")+`,
			o.public_no !~ '^[A-Z0-9]{2,8}[0-9]{6}' OR EXISTS (SELECT 1 FROM unnest(m.member_no || m.former_nos) n
				WHERE o.public_no ~ ('^[A-Z0-9]{2,8}' || CASE WHEN n < 1000000 THEN lpad(n::text, 6, '0') ELSE n::text END
					|| '(-[0-9]+)?$'))
			FROM orders o JOIN store_members m ON m.id = o.member_id WHERE o.id = $1`, orderID).Scan(&sameBrand, &numbered)
		switch {
		case isNoRows(err): // no member on it
		case err != nil:
			return nil, err
		case !sameBrand:
			fail("D15 staff order's member is of another brand")
		case !numbered:
			fail("D15 staff order's number does not end with its member's number")
		}
	}
	// D13 every promotion the order took applied to its brand then, and
	// every store coupon is the brand's own (docs/MULTI_BRAND_DESIGN.md §11.2);
	// platform coupons and the platform's offers on platform orders are not
	// a brand's. Rows from before brands carry no brands and are left alone.
	var otherPromos, otherCoupons int
	if err := a.DB.QueryRow(ctx, `SELECT
		count(*) FILTER (WHERE cardinality(d.brand_ids) > 0 AND NOT o.brand_id = ANY(d.brand_ids)),
		count(*) FILTER (WHERE c.issuer = 'store' AND c.brand_id IS DISTINCT FROM o.brand_id)
		FROM order_discounts d JOIN orders o ON o.id = d.order_id
		LEFT JOIN customer_coupons c ON c.id = d.coupon_id
		WHERE d.order_id = $1`, orderID).Scan(&otherPromos, &otherCoupons); err != nil {
		return nil, err
	}
	if otherPromos > 0 || otherCoupons > 0 {
		fail("D13 %d promotions and %d store coupons of another brand", otherPromos, otherCoupons)
	}
	// LS2 a promotion the order took is its store's: the store's own, or the
	// store's copy of a head office promotion, made only while the store
	// was one of its stores (hq_promos.go); the head office's and the
	// store's are chosen from together, so one on the whole order at most.
	// LS4 who pays: only a discount the store gives may be the head
	// office's; a store's own promotion is the store's, and so is any
	// coupon but a head office's (docs/CHAIN_DESIGN.md §10).
	var otherStore, wholeOrder, hqNotStore, hqOwn int
	if err := a.DB.QueryRow(ctx, `SELECT
		count(*) FILTER (WHERE d.promotion_id IS NOT NULL AND p.branch_id IS DISTINCT FROM o.branch_id),
		count(*) FILTER (WHERE d.kind = 'promotion'),
		count(*) FILTER (WHERE d.hq_funded AND d.funded_by <> 'store'),
		count(*) FILTER (WHERE d.hq_funded AND ((d.kind IN ('promotion','dish_promotion') AND p.hq_promotion_id IS NULL)
			OR (d.coupon_id IS NOT NULL AND c.issuer IS DISTINCT FROM 'hq')
			OR (d.coupon_id IS NULL AND d.kind NOT IN ('promotion','dish_promotion'))))
		FROM order_discounts d JOIN orders o ON o.id = d.order_id
		LEFT JOIN promotions p ON p.id = d.promotion_id
		LEFT JOIN customer_coupons c ON c.id = d.coupon_id
		WHERE d.order_id = $1`, orderID).Scan(&otherStore, &wholeOrder, &hqNotStore, &hqOwn); err != nil {
		return nil, err
	}
	if otherStore > 0 {
		fail("LS2 %d promotions of another store", otherStore)
	}
	if wholeOrder > 1 {
		fail("LS2 %d promotions on the whole order", wholeOrder)
	}
	if hqNotStore > 0 || hqOwn > 0 {
		fail("LS4 %d discounts the head office pays for are not the store's, %d are the store's own", hqNotStore, hqOwn)
	}
	// LS3 a head office coupon works at the order's store: a store of its
	// merchant, in its currency, one of the stores it was for when claimed,
	// and the order's brand is one it is for (docs/CHAIN_DESIGN.md §10.2);
	// who pays is the coupon's (LS4).
	var hqElsewhere, hqPayer int
	if err := a.DB.QueryRow(ctx, `SELECT
		count(*) FILTER (WHERE NOT (c.currency = o.currency AND `+hqCouponAt("c", "o.branch_id")+`
			AND ((c.main_brand AND COALESCE(ob.is_main, o.brand_id IS NULL)) OR COALESCE(ob.chain_brand_id = ANY(c.chain_brand_ids), false)))),
		count(*) FILTER (WHERE d.hq_funded <> c.hq_funded)
		FROM order_discounts d JOIN orders o ON o.id = d.order_id
		JOIN customer_coupons c ON c.id = d.coupon_id AND c.issuer = 'hq'
		LEFT JOIN brands ob ON ob.id = o.brand_id
		WHERE d.order_id = $1`, orderID).Scan(&hqElsewhere, &hqPayer); err != nil {
		return nil, err
	}
	if hqElsewhere > 0 {
		fail("LS3 %d head office coupons that do not work at the order's store or brand", hqElsewhere)
	}
	if hqPayer > 0 {
		fail("LS4 %d head office coupons whose payer is not the coupon's", hqPayer)
	}
	// KF6 what a key moved on the order is the order's own refund, platform
	// deduction, void or change of its place (GZ13), for the same amount, in
	// the order's store and currency: the key went through the back
	// office's function, which wrote both in one transaction
	// (docs/OPEN_API_DESIGN.md §13.2)
	var keyMoves int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM api_money_moves m JOIN orders o ON o.id = m.order_id
		WHERE m.order_id = $1 AND (m.branch_id <> o.branch_id OR m.currency <> o.currency
			OR (m.kind IN ('refund','platform_deduction') AND NOT EXISTS (SELECT 1 FROM order_refunds r
				WHERE r.id = m.ref_id AND r.order_id = o.id AND r.amount = m.amount))
			OR (m.kind = 'void' AND NOT EXISTS (SELECT 1 FROM order_voids v
				WHERE v.id = m.ref_id AND v.order_id = o.id AND greatest(v.total_before - v.total_after, 0) = m.amount))
			OR (m.kind = 'address' AND NOT EXISTS (SELECT 1 FROM order_changes c
				WHERE c.id = m.ref_id AND c.order_id = o.id AND greatest(c.total_from - c.total_to, 0) = m.amount))
			OR m.kind NOT IN ('refund','platform_deduction','void','discount','platform_fee','address'))`, orderID).Scan(&keyMoves); err != nil {
		return nil, err
	}
	if keyMoves > 0 {
		fail("KF6 %d key money moves that are not the order's own refund or void for the same amount", keyMoves)
	}
	// KF1–KF5 a pushed platform order (docs/OPEN_API_DESIGN.md §13.2)
	var pushed bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM platform_pushes WHERE order_id=$1)`, orderID).Scan(&pushed); err != nil {
		return nil, err
	}
	if pushed {
		bad = append(bad, a.checkPushedOrder(ctx, orderID)...)
	}
	// KF12 a credit of a platform (平台补款) is of the partner that pushed
	// the order, in the order's store, and its number is no deduction's of
	// the order: one number is one adjustment. That a number is kept once
	// and a credit never changes are the table's own (its key, its trigger);
	// that the order's amounts did not move with it is R2 and KF13.
	var badCredits int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM platform_credits c JOIN orders o ON o.id = c.order_id
		WHERE c.order_id = $1 AND (c.branch_id <> o.branch_id
			OR NOT EXISTS (SELECT 1 FROM platform_pushes pp WHERE pp.order_id = c.order_id AND pp.partner_id = c.partner_id)
			OR EXISTS (SELECT 1 FROM platform_adjust_refs r WHERE r.order_id = c.order_id AND r.ref = c.ref))`, orderID).Scan(&badCredits); err != nil {
		return nil, err
	}
	if badCredits > 0 {
		fail("KF12 %d credits of a platform that are not the pushing partner's, in the order's store, under a number of their own", badCredits)
	}
	// D14 a platform order was taken by a shop its brand has on the platform,
	// and its commission is that platform's (the rate on the row is the
	// brand's shop's when placed, docs/MULTI_BRAND_DESIGN.md §11.2).
	var noShop bool
	var badRate int
	if err := a.DB.QueryRow(ctx, `SELECT o.platform_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM branch_platforms bp
			WHERE bp.brand_id = o.brand_id AND bp.platform_id = o.platform_id),
		(SELECT count(*) FROM order_platform_fees f WHERE f.order_id = o.id AND f.kind = 'commission'
			AND f.platform_id IS DISTINCT FROM o.platform_id)
		FROM orders o WHERE o.id = $1`, orderID).Scan(&noShop, &badRate); err != nil {
		return nil, err
	}
	if noShop {
		fail("D14 platform order of a brand without a shop on the platform")
	}
	if badRate > 0 {
		fail("D14 commission of another platform")
	}
	// JY1–JY12 a parcel order's fee lines (docs/PRICING_CHECK.md §2)
	ps, err := checkParcelOrder(ctx, a.DB, orderID)
	if err != nil {
		return nil, err
	}
	bad = append(bad, ps...)
	// D16 a gift is free and follows the line that earned it (gifts.go): its
	// price, amount and shares are 0, and no more of it is on the order
	// than the portions left of that line earn.
	var giftPaid, giftOver int
	if err := a.DB.QueryRow(ctx, `SELECT
		count(*) FILTER (WHERE g.unit_price <> 0 OR g.line_total <> 0 OR g.discount_share <> 0 OR g.service_share <> 0
			OR g.tax_share <> 0 OR o.order_type = 'platform'),
		count(*) FILTER (WHERE g.prep_status <> 'cancelled' AND g.gift_for IS NOT NULL
			AND g.qty > g.gift_per * COALESCE((SELECT t.qty FROM order_items t WHERE t.id = g.gift_for
				AND t.order_id = g.order_id AND t.prep_status <> 'cancelled' AND NOT t.is_gift), 0))
		FROM order_items g JOIN orders o ON o.id = g.order_id WHERE g.order_id = $1 AND g.is_gift`, orderID).
		Scan(&giftPaid, &giftOver); err != nil {
		return nil, err
	}
	if giftPaid > 0 {
		fail("D16 %d gift lines carry a price or a share of the order's money", giftPaid)
	}
	if giftOver > 0 {
		fail("D16 %d gift lines hold more than the line that earned them still gives", giftOver)
	}
	// P1–P3 money that reached the order after its first payment
	// (docs/PRICING_CHECK.md §2.2a): the cash part of an order paid another
	// way, the cash taken later and what was let go are parts of what was
	// due in money; only a paid order has them; what was let go was never
	// received, so it is never given back.
	var topUp, late, waived, credit, packPaid, kept int64
	var pay, payType, fault string
	var received *int64
	var dineIn bool
	if err := a.DB.QueryRow(ctx, `SELECT topup_cash, late_cash, short_waived, credit_paid, payment_status, pay_type,
		amount_received, service_type IN ('dine_in', 'visit', 'home'), pack_paid, fail_kept, fail_fault FROM orders WHERE id=$1`,
		orderID).Scan(&topUp, &late, &waived, &credit, &pay, &payType, &received, &dineIn, &packPaid, &kept, &fault); err != nil {
		return nil, err
	}
	// SB3, SB4 a failed delivery closed for the customer's fault may keep
	// some of what was paid (docs/DELIVERY_FAIL_DESIGN.md §8): only such an
	// order, never more than the order, and it is paid then (its takings)
	cameTo := o.total
	if kept != 0 {
		cameTo = kept
		if o.status != "cancelled" || fault != "customer" {
			fail("SB3 %s order, the %q fault, keeps %d", o.status, fault, kept)
		}
		if kept < 0 || kept > o.total {
			fail("SB3 kept %d of %d", kept, o.total)
		}
		if pay != "paid" {
			fail("SB4 kept %d, but the order is %s", kept, pay)
		}
	}
	// P4 a store balance pays only what was not taken in another way: what
	// it paid and what came in otherwise (paid in advance, at the door or
	// at the counter) never add up to more than the order. A bill paid at
	// the store (a table, a service order) records the cash handed over,
	// change included, so it is left out.
	if credit > 0 && received != nil && !dineIn && credit+*received > o.total {
		fail("P4 balance paid %d and %d came in otherwise, total %d", credit, *received, o.total)
	}
	// P5 an order shown as paid from a balance was paid in full by it and
	// session cards (BK6); a failed delivery closed, what the store kept
	// (SB4)
	if payType == "credit" && credit+packPaid != cameTo {
		fail("P5 paid from a balance, which paid %d and cards %d of %d", credit, packPaid, cameTo)
	}
	// BK6 session cards pay within the order and are not money given back
	if packPaid < 0 || credit+packPaid > o.total {
		fail("BK6 cards paid %d and a balance %d of %d", packPaid, credit, o.total)
	}
	if o.refunded > o.total-packPaid {
		fail("BK6 refunded %d in money, %d of %d was paid with cards", o.refunded, packPaid, o.total)
	}
	// P6 what an order paid in advance took in beyond what it came to
	// (dishes taken off, or cancelled) goes back, never more; no other order
	// gives any back this way (overpaid.go)
	var over, back int64
	if err := a.DB.QueryRow(ctx, `SELECT `+overpaidSQL+`, `+overpaidBackSQL+` FROM orders o WHERE o.id=$1`, orderID).
		Scan(&over, &back); err != nil {
		return nil, err
	}
	if back > over {
		fail("P6 gave back %d of %d taken in beyond the amount", back, over)
	}
	// PS12 what an outside courier handed over beyond what the order came
	// to afterwards goes back to the courier, never more, and only once it
	// delivered; it is no part of the order's top-up in cash (P1, P2)
	var courierOver, courierBack int64
	var acceptance, fulfillment string
	if err := a.DB.QueryRow(ctx, `SELECT `+courierOverSQL+`, `+courierBackSQL+`, o.acceptance_status, o.fulfillment_status
		FROM orders o WHERE o.id=$1`, orderID).Scan(&courierOver, &courierBack, &acceptance, &fulfillment); err != nil {
		return nil, err
	}
	if courierBack > courierOver {
		fail("PS12 gave back %d of %d a courier handed over beyond the amount", courierBack, courierOver)
	}
	if courierBack > 0 && !courierOverFinal(acceptance, fulfillment) {
		fail("PS12 gave %d back to a courier of an order %s, %s", courierBack, acceptance, fulfillment)
	}
	// PS13 what the store paid a courier in cash at the counter as it left
	// (docs/COURIER_PICKUP_DESIGN.md §14.2–14.4): its fee, when the store pays
	// it in cash, until it comes back; then what it gave back is what the fee
	// said then is less, what the store paid it besides what the fee said then
	// is more, and only a fee paid in cash moves so
	jobs, err := a.DB.Query(ctx, `SELECT id, status, fee_by, fee, fee_cash, fee_back, fee_more FROM courier_jobs
		WHERE order_id=$1 AND (fee_cash > 0 OR fee_back > 0 OR fee_more > 0) ORDER BY id`, orderID)
	if err != nil {
		return nil, err
	}
	for jobs.Next() {
		var id, fee, paid, back, more int64
		var status, by string
		if err := jobs.Scan(&id, &status, &by, &fee, &paid, &back, &more); err != nil {
			jobs.Close()
			return nil, err
		}
		ended := status == "failed" || status == "cancelled"
		switch {
		case status == "booked" || back > paid:
			fail("PS13 courier %d %s paid %d at the counter, %d back", id, status, paid, back)
		// (handed over by the open API not saying what was paid, the fee says more than that: what was paid besides
		// is what it went up by, no more than the fee)
		case more != 0 && (!ended || by != "store_cash" || paid+more > fee || (paid > 0 && paid+more != fee)):
			fail("PS13 courier %d %s paid %s was paid %d at the counter and %d more when it came back, its fee says %d", id, status, by, paid, more, fee)
		case by == "store_cash" && ended && paid > 0 && more != max(0, fee-paid):
			fail("PS13 courier %d %s paid %d in cash, its fee says %d, %d more paid when it came back", id, status, paid, fee, more)
		case by != "store_cash" && back != 0:
			fail("PS13 courier %d paid %s gave back %d of what it kept at the counter", id, by, back)
		case by == "store_cash" && !ended && fee != paid:
			fail("PS13 courier %d %s paid %d in cash at the counter, its fee says %d", id, status, paid, fee)
		case by == "store_cash" && ended && back != max(0, paid-fee):
			fail("PS13 courier %d %s paid %d in cash, kept %d of it, gave back %d", id, status, paid, fee, back)
		case !ended && back != 0:
			fail("PS13 courier %d %s gave back %d", id, status, back)
		}
	}
	jobs.Close()
	if err := jobs.Err(); err != nil {
		return nil, err
	}
	if topUp > 0 {
		topUp = max(0, topUp-courierOver)
	}
	if topUp+late+waived > 0 {
		// an order out with a courier that handed over the difference of an
		// order paid in advance as it left, and more came to be due on the
		// way (GZ9), is unpaid for that only: its top-up stays (PS6)
		var onWay bool
		if pay != "paid" && late+waived == 0 {
			if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM courier_jobs WHERE order_id=$1 AND status='active' AND paid_in)`,
				orderID).Scan(&onWay); err != nil {
				return nil, err
			}
		}
		if pay != "paid" && !onWay {
			fail("P1 order is %s with top-up %d, late cash %d, let go %d", pay, topUp, late, waived)
		}
		if due := o.total - credit; topUp > due || late > due || waived > due || late > 0 && waived > 0 {
			fail("P2 top-up %d, late cash %d, let go %d of %d due in money", topUp, late, waived, o.total-credit)
		}
		if o.refunded > o.total-waived {
			fail("P2 refunded %d of %d received (%d let go)", o.refunded, o.total-waived, waived)
		}
	}
	// D7 never more given back than was paid
	if o.refunded > o.total {
		fail("D7 refunded %d of %d", o.refunded, o.total)
	}
	if o.status == "rejected" || o.status == "cancelled" {
		return bad, nil // nothing is owed; their amounts are what they were
	}
	// D2 what is paid adds up from its parts (the cash rounded off last, LQ5)
	parts := o.sub + o.pack + o.ship + o.svc - o.disc - o.staff - o.round - o.cashRound
	if !o.incl {
		parts += o.tax
	}
	if parts != o.total {
		fail("D2 parts give %d, total %d", parts, o.total)
	}
	// D3 store + platform = discount; D4 the discount rows add up to it
	if o.merch+o.platf != o.disc {
		fail("D3 merchant %d + platform %d, discount %d", o.merch, o.platf, o.disc)
	}
	if o.hasRows && o.rows != o.disc {
		fail("D4 discount rows add up to %d, discount %d", o.rows, o.disc)
	}

	// D5, D8, D9 the dish lines' shares
	type line struct{ disc, svc, tax int64 }
	stored := map[int64]line{}
	var ldisc, lsvc, ltax, voided int64
	rows, err := a.DB.Query(ctx, `SELECT id, discount_share, service_share, tax_share, prep_status = 'cancelled'
		FROM order_items WHERE order_id = $1`, orderID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var l line
		var gone bool
		if err := rows.Scan(&id, &l.disc, &l.svc, &l.tax, &gone); err != nil {
			rows.Close()
			return nil, err
		}
		if gone {
			voided += l.disc + l.svc + l.tax
			continue
		}
		stored[id] = l
		ldisc, lsvc, ltax = ldisc+l.disc, lsvc+l.svc, ltax+l.tax
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if voided != 0 {
		fail("D5 voided dishes still carry %d of discount, service and tax", voided)
	}
	if lsvc != o.svc {
		fail("D8 dishes' service %d, service charge %d", lsvc, o.svc)
	}
	if ltax > o.tax || (o.pack == 0 && ltax != o.tax) {
		fail("D8 dishes' tax %d, tax %d (packaging %d)", ltax, o.tax, o.pack)
	}
	if ldisc != o.perLine+o.staff {
		fail("D9 dishes' discount %d, discount rows' shares %d + checkout discount %d", ldisc, o.perLine, o.staff)
	}

	if o.otype == TypePlatform {
		bad = append(bad, a.checkPlatformOrder(ctx, orderID, o.sub, o.svc, o.ship, o.staff, o.round, o.merch, o.platf, o.total)...)
	}

	// R1–R3 replay. An order without a single dish line (the demo sales
	// figures cmd/seed writes) has nothing to replay.
	if len(stored) == 0 && voided == 0 {
		var any bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM order_items WHERE order_id = $1)`, orderID).Scan(&any); err != nil {
			return nil, err
		}
		if !any {
			return bad, nil
		}
	}
	m, err := loadMoney(ctx, a.DB, orderID)
	if err != nil {
		return nil, err
	}
	in := m.storedInput()
	p, err := priceMoney(in)
	if err != nil {
		fail("R1 the order does not price again: %v", err)
		return bad, nil
	}
	// R1 the engine's own rules hold on the replay
	for _, s := range pricing.Check(engineInput(in), p.Result) {
		fail("R1 %s", s)
	}
	// R2 the replay gives the stored amounts
	t := p.Totals
	if t.Subtotal != o.sub || t.ServiceCharge != o.svc || t.TaxAmount != o.tax || t.Discount != o.disc ||
		t.MerchantDiscount != o.merch || t.PlatformSubsidy != o.platf || t.StaffDiscount != o.staff ||
		t.RoundOff != o.round || t.CashRound != o.cashRound || t.Total != o.total {
		fail("R2 replayed subtotal %d service %d tax %d discount %d (store %d platform %d) staff %d round %d cash %d total %d; "+
			"stored %d %d %d %d (%d %d) %d %d %d %d", t.Subtotal, t.ServiceCharge, t.TaxAmount, t.Discount,
			t.MerchantDiscount, t.PlatformSubsidy, t.StaffDiscount, t.RoundOff, t.CashRound, t.Total, o.sub, o.svc, o.tax, o.disc,
			o.merch, o.platf, o.staff, o.round, o.cashRound, o.total)
	}
	// R3 and gives every dish the share it has stored
	for _, l := range p.Result.Lines {
		id, _ := strconv.ParseInt(l.Key, 10, 64)
		if s := stored[id]; s.disc != l.Discount || s.svc != l.Service || s.tax != l.Tax {
			fail("R3 dish line %d replayed discount %d service %d tax %d; stored %d %d %d", id,
				l.Discount, l.Service, l.Tax, s.disc, s.svc, s.tax)
		}
	}
	return bad, nil
}

// checkPlatformOrder is D10 and D11 (docs/ORDER_TYPES_DESIGN.md §10.2): a
// platform order has no service charge, delivery fee or discount at checkout,
// and no discount but the platform's two; its commission is rate × base
// unless typed, and what the store is paid is not below 0.
func (a *App) checkPlatformOrder(ctx context.Context, orderID, sub, svc, ship, staff, round, merch, platf, total int64) []string {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	// a delivery fee only on an order the store delivers itself: what the
	// customer paid the platform for the delivery (rule KF8)
	var pickup string
	if err := a.DB.QueryRow(ctx, `SELECT platform_pickup FROM orders WHERE id=$1`, orderID).Scan(&pickup); err != nil {
		return append(bad, err.Error())
	}
	if svc != 0 || staff != 0 || round != 0 || (ship != 0 && pickup != PickupStore) {
		fail("D10 platform order (%s) has service %d, delivery %d, checkout discount %d, round-off %d", pickup, svc, ship, staff, round)
	}
	var others int64
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM order_discounts WHERE order_id=$1 AND kind NOT IN ($2, $3)`,
		orderID, KindPlatformMerchantPromo, KindPlatformPromo).Scan(&others); err != nil {
		return append(bad, err.Error())
	}
	if others != 0 {
		fail("D10 platform order has %d discount rows of the store's own offers or coupons", others)
	}
	rows, err := a.DB.Query(ctx, `SELECT kind, rate_bp, base_kind, base, amount, manual FROM order_platform_fees WHERE order_id=$1`, orderID)
	if err != nil {
		return append(bad, err.Error())
	}
	defer rows.Close()
	var charges int64
	commissions := 0
	for rows.Next() {
		var kind, baseKind string
		var rate int
		var base, amount int64
		var manual bool
		if err := rows.Scan(&kind, &rate, &baseKind, &base, &amount, &manual); err != nil {
			return append(bad, err.Error())
		}
		charges += amount
		if kind != "commission" {
			continue
		}
		commissions++
		want := commissionBase(baseKind, sub, merch)
		if base != want {
			fail("D11 commission base %d, the order gives %d", base, want)
		}
		if !manual && amount != pricing.Commission(want, rate) {
			fail("D11 commission %d, %d bp of %d is %d", amount, rate, want, pricing.Commission(want, rate))
		}
	}
	if commissions != 1 {
		fail("D11 platform order has %d commission rows", commissions)
	}
	if payout := total + platf - charges; payout < 0 {
		fail("D11 the store is paid %d (total %d + platform %d - charges %d)", payout, total, platf, charges)
	}
	return bad
}

// CheckAllOrderMoney runs CheckOrderMoney over the orders created since
// since (all orders for the zero time), and returns the broken ones by id.
func (a *App) CheckAllOrderMoney(ctx context.Context, since time.Time) (int, map[int64][]string, error) {
	rows, err := a.DB.Query(ctx, `SELECT id FROM orders WHERE created_at >= $1 ORDER BY id`, since)
	if err != nil {
		return 0, nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, nil, err
	}
	out := map[int64][]string{}
	for _, id := range ids {
		bad, err := a.CheckOrderMoney(ctx, id)
		if err != nil {
			return 0, nil, fmt.Errorf("order %d: %w", id, err)
		}
		if len(bad) > 0 {
			out[id] = bad
		}
	}
	return len(ids), out, nil
}

// CheckBrandViews checks rule R of docs/PRICING_CHECK.md §2 for one store
// and period: read brand by brand, the reconciliation and the bill add up to
// the whole store's; every brand together, named one by one, is the whole
// store; and the by-brand block of the whole store adds up to its totals.
// It returns one line per broken sum (nil when all hold) and only reads.
func (a *App) CheckBrandViews(ctx context.Context, branchID int64, from, to string) ([]string, error) {
	var bad []string
	fail := func(f string, v ...any) { bad = append(bad, fmt.Sprintf(f, v...)) }
	whole, err := a.Reconciliation(ctx, branchID, nil, from, to)
	if err != nil {
		return nil, err
	}
	wholeBill, err := a.BillSummary(ctx, branchID, nil, from, to)
	if err != nil {
		return nil, err
	}
	var ids []int64
	if err := pgxCollectInt64(ctx, a.DB, &ids, `SELECT id FROM brands WHERE branch_id=$1 ORDER BY id`, branchID); err != nil {
		return nil, err
	}
	type sums struct{ count, total, refunds, platform, commission, payout int64 }
	recon := func(r *Reconcile) sums {
		s := sums{count: int64(r.Count), total: r.Total, refunds: r.Refunds.Total}
		for _, p := range r.Platforms {
			s.platform += p.Receivable
			s.commission += p.Commission
			s.payout += p.Payout
		}
		return s
	}
	type bill struct{ orders, food, paid, takings, refunded, merchant, platform int64 }
	bills := func(b *BillSummary) bill {
		return bill{int64(b.Orders), b.Food, b.Paid, b.Takings, b.Refunded, b.MerchantDiscount, b.PlatformDiscount}
	}
	var each sums
	var eachBill bill
	for _, id := range ids {
		r, err := a.Reconciliation(ctx, branchID, []int64{id}, from, to)
		if err != nil {
			return nil, err
		}
		if r.Cash != (ReconCash{}) || r.CashCount != nil {
			fail("R brand %d's reconciliation shows the cash drawer", id)
		}
		x := recon(r)
		each.count += x.count
		each.total += x.total
		each.refunds += x.refunds
		each.platform += x.platform
		each.commission += x.commission
		each.payout += x.payout
		b, err := a.BillSummary(ctx, branchID, []int64{id}, from, to)
		if err != nil {
			return nil, err
		}
		y := bills(b)
		eachBill.orders += y.orders
		eachBill.food += y.food
		eachBill.paid += y.paid
		eachBill.takings += y.takings
		eachBill.refunded += y.refunded
		eachBill.merchant += y.merchant
		eachBill.platform += y.platform
	}
	if w := recon(whole); each != w {
		fail("R reconciliation by brand %+v, whole store %+v", each, w)
	}
	if w := bills(wholeBill); eachBill != w {
		fail("R bill by brand %+v, whole store %+v", eachBill, w)
	}
	all, err := a.Reconciliation(ctx, branchID, ids, from, to)
	if err != nil {
		return nil, err
	}
	if recon(all) != recon(whole) {
		fail("R every brand together %+v, whole store %+v", recon(all), recon(whole))
	}
	var blk sums
	for _, b := range whole.Brands {
		blk.count += int64(b.Count)
		blk.total += b.Amount
		blk.refunds += b.Refunds
		blk.platform += b.Platform
		blk.commission += b.Commission
	}
	w := recon(whole)
	if blk.count != w.count || blk.total != w.total || blk.refunds != w.refunds || blk.platform != w.platform || blk.commission != w.commission {
		fail("R by-brand block %+v, whole store %+v", blk, w)
	}
	return bad, nil
}

func pgxCollectInt64(ctx context.Context, q Querier, out *[]int64, sql string, args ...any) error {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var v int64
		if err := rows.Scan(&v); err != nil {
			return err
		}
		*out = append(*out, v)
	}
	return rows.Err()
}

// CheckAllBrandViews checks rule R for every store with more than one brand
// over its last days (by its own clock, today included).
func (a *App) CheckAllBrandViews(ctx context.Context, days int) (int, map[int64][]string, error) {
	rows, err := a.DB.Query(ctx, `SELECT b.id, to_char((now() AT TIME ZONE b.timezone)::date - $1::int, 'YYYY-MM-DD'),
			to_char((now() AT TIME ZONE b.timezone)::date, 'YYYY-MM-DD')
		FROM branches b WHERE b.deleted_at IS NULL AND (SELECT count(*) FROM brands br WHERE br.branch_id = b.id) > 1 ORDER BY b.id`, days-1)
	if err != nil {
		return 0, nil, err
	}
	type span struct {
		id       int64
		from, to string
	}
	var list []span
	for rows.Next() {
		var s span
		if err := rows.Scan(&s.id, &s.from, &s.to); err != nil {
			rows.Close()
			return 0, nil, err
		}
		list = append(list, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, nil, err
	}
	bad := map[int64][]string{}
	for _, s := range list {
		lines, err := a.CheckBrandViews(ctx, s.id, s.from, s.to)
		if err != nil {
			return 0, nil, err
		}
		if len(lines) > 0 {
			bad[s.id] = lines
		}
	}
	return len(list), bad, nil
}

// checkPushedOrder checks the rules of an order a partner pushed (KF1–KF5).
// A push that hung on an order staff had typed in already (typed_first,
// review a8647ba E-3) made nothing: its lines, amounts and commission are
// the staff's (P/D rules), only KF2 and KF3 look at it.
func (a *App) checkPushedOrder(ctx context.Context, orderID int64) []string {
	var bad []string
	fail := func(f string, args ...any) { bad = append(bad, fmt.Sprintf(f, args...)) }
	var typed bool
	if err := a.DB.QueryRow(ctx, `SELECT typed_first FROM platform_pushes WHERE order_id=$1`, orderID).Scan(&typed); err != nil {
		return append(bad, "KF1 "+err.Error())
	}
	if typed {
		return append(bad, a.checkPushKF23(ctx, orderID)...)
	}
	// KF1 each line at the platform's unit price as pushed, nothing else:
	// every line of the order came from the push (a partial void splits a
	// line, the voided part keeps its price), the quantities add up to
	// what was pushed, no line is at a price or of an item not pushed.
	// An order its platform changed since (KF10) is held to it as it stands
	// now: the lines never returned (by the change or by the store) are
	// the platform's at the platform's price; with no line the store took
	// off itself they add up to what the platform gives now, never to more.
	var revision int
	var storeVoids int
	if err := a.DB.QueryRow(ctx, `SELECT pp.revision, (SELECT count(*) FROM order_voids v WHERE v.order_id = pp.order_id
			AND NOT EXISTS (SELECT 1 FROM platform_push_revisions r WHERE r.order_id = v.order_id AND v.id = ANY(r.void_ids)))
		FROM platform_pushes pp WHERE pp.order_id=$1`, orderID).Scan(&revision, &storeVoids); err != nil {
		return append(bad, "KF1 "+err.Error())
	}
	var lines, badLines int
	if err := a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE i.price_source <> 'platform_push'
			OR i.line_total <> i.unit_price * i.qty
			OR (NOT ($2 AND i.void_id IS NOT NULL)
				AND NOT EXISTS (SELECT 1 FROM platform_push_lines l JOIN order_items p ON p.id = l.order_item_id
					WHERE l.order_id = i.order_id AND p.item_id = i.item_id AND l.unit_price = i.unit_price)))
		FROM order_items i WHERE i.order_id=$1`, orderID, revision > 1).Scan(&lines, &badLines); err != nil {
		return append(bad, "KF1 "+err.Error())
	}
	if badLines > 0 {
		fail("KF1 %d of %d lines are not at the platform's pushed price", badLines, lines)
	}
	var pushedQty, orderQty, pushedPrice int64
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(qty), 0), COALESCE(sum(l.unit_price * l.qty), 0) FROM platform_push_lines l WHERE l.order_id=$1`,
		orderID).Scan(&pushedQty, &pushedPrice); err != nil {
		return append(bad, "KF1 "+err.Error())
	}
	var orderPrice int64
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(qty), 0), COALESCE(sum(line_total), 0) FROM order_items WHERE order_id=$1
		AND NOT ($2 AND void_id IS NOT NULL)`, orderID, revision > 1).Scan(&orderQty, &orderPrice); err != nil {
		return append(bad, "KF1 "+err.Error())
	}
	switch {
	case revision > 1 && storeVoids > 0:
		if orderQty > pushedQty || orderPrice > pushedPrice {
			fail("KF1 the order has %d pieces for %d, more than the %d pieces for %d its platform gives now", orderQty, orderPrice, pushedQty, pushedPrice)
		}
	case pushedQty != orderQty || pushedPrice != orderPrice:
		fail("KF1 lines add up to %d pieces for %d, pushed %d pieces for %d", orderQty, orderPrice, pushedQty, pushedPrice)
	}
	bad = append(bad, a.checkPushKF10(ctx, orderID)...)
	bad = append(bad, a.checkPushKF23(ctx, orderID)...)
	// KF8 the delivery fee of an order the store delivers itself is the one
	// the platform gave, never one worked out from the store's delivery
	// areas; an order the platform's rider or the customer comes for has none
	var shipFee, shipGiven int64
	var pickup string
	if err := a.DB.QueryRow(ctx, `SELECT o.delivery_fee, pp.delivery_fee, o.platform_pickup FROM orders o
		JOIN platform_pushes pp ON pp.order_id = o.id WHERE o.id=$1`, orderID).Scan(&shipFee, &shipGiven, &pickup); err != nil {
		return append(bad, "KF8 "+err.Error())
	}
	if shipFee != shipGiven || (pickup != PickupStore && shipGiven != 0) {
		fail("KF8 delivery fee %d, the platform gave %d (delivered by: %s)", shipFee, shipGiven, PushDeliveryBy(pickup))
	}
	// KF11 only the platform moves the delivery fee of its order, and a
	// change of it moves the amount to pay by the fee and nothing else; the
	// order's fee is the one its latest change left (a change of where it
	// goes, or of the whole order: KF10)
	var others, uneven int
	var lastFee *int64
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE c.actor_type <> 'platform'),
			count(*) FILTER (WHERE c.total_to - c.total_from <> c.fee_to - c.fee_from),
			(SELECT z.fee_to FROM (SELECT x.fee_to, x.created_at FROM order_changes x WHERE x.order_id = $1 AND x.fee_to IS NOT NULL
				UNION ALL SELECT r.fee_to, r.created_at FROM platform_push_revisions r WHERE r.order_id = $1) z
				ORDER BY z.created_at DESC LIMIT 1)
		FROM order_changes c WHERE c.order_id = $1 AND c.fee_to IS NOT NULL`, orderID).Scan(&others, &uneven, &lastFee); err != nil {
		return append(bad, "KF11 "+err.Error())
	}
	if others > 0 || uneven > 0 || (lastFee != nil && *lastFee != shipFee) {
		fail("KF11 %d changes of the fee are not the platform's, %d moved the amount by more than the fee; the fee is %d", others, uneven, shipFee)
	}
	// KF4 a line not matched hangs on the store's 未对应商品, a matched one
	// on an item of ours; the count on the order is theirs
	var wrongHang, none, counted int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE (l.matched = 'none') <> m.placeholder OR m.branch_id <> i.branch_id),
			count(*) FILTER (WHERE l.matched = 'none'), (SELECT unmatched_lines FROM platform_pushes WHERE order_id=$1)
		FROM platform_push_lines l JOIN order_items i ON i.id = l.order_item_id JOIN menu_items m ON m.id = i.item_id
		WHERE l.order_id=$1`, orderID).Scan(&wrongHang, &none, &counted); err != nil {
		return append(bad, "KF4 "+err.Error())
	}
	if wrongHang > 0 || none != counted {
		fail("KF4 %d lines on the wrong item; %d not matched, the order says %d", wrongHang, none, counted)
	}
	// KF5 the commission the platform gave is the order's, typed in as
	// 平台推送, unless staff changed it since
	var given *int64
	var amount int64
	var manual bool
	var reason string
	var changed bool
	if err := a.DB.QueryRow(ctx, `SELECT pp.commission_given, f.amount, f.manual, f.reason,
			EXISTS (SELECT 1 FROM audit_logs g WHERE g.order_id = pp.order_id AND g.action = 'order.platform_commission')
		FROM platform_pushes pp JOIN order_platform_fees f ON f.order_id = pp.order_id AND f.kind = 'commission'
		WHERE pp.order_id=$1`, orderID).Scan(&given, &amount, &manual, &reason, &changed); err != nil {
		return append(bad, "KF5 "+err.Error())
	}
	if given != nil && !changed && (amount != *given || !manual || reason != PushCommissionReason) {
		fail("KF5 the platform gave a commission of %d, the order has %d (typed %v, %q)", *given, amount, manual, reason)
	}
	return bad
}

// checkPushKF10 is KF10 and KF13 of a pushed order: the changes its
// platform made to it (PushReplace). Their numbers only grow and the order
// stands at the latest; each one that moved the amount has its own line in
// the order's ledger, at the amount it left, and no other line there says
// it is a platform's change; none was made after the order was handed over.
// That the amount is what the changed order comes to pushed anew is held
// when the change is made (the same engine prices both, and they are
// compared) and by R2 on the order as it is kept.
func (a *App) checkPushKF10(ctx context.Context, orderID int64) []string {
	var bad []string
	fail := func(f string, args ...any) { bad = append(bad, fmt.Sprintf(f, args...)) }
	var stands, latest, unordered, unbooked, strays, late int
	if err := a.DB.QueryRow(ctx, `SELECT pp.revision,
			COALESCE((SELECT r.revision FROM platform_push_revisions r WHERE r.order_id = pp.order_id ORDER BY r.id DESC LIMIT 1), 1),
			(SELECT count(*) FROM platform_push_revisions r JOIN platform_push_revisions s ON s.order_id = r.order_id AND s.id < r.id
				AND s.revision >= r.revision WHERE r.order_id = pp.order_id),
			(SELECT count(*) FROM platform_push_revisions r WHERE r.order_id = pp.order_id AND r.total_to <> r.total_from
				AND r.total_to IS DISTINCT FROM (SELECT e.total FROM order_money_events e WHERE e.order_id = r.order_id
					AND e.kind = 'platform_change' AND e.ref_id = r.id ORDER BY e.id DESC LIMIT 1)),
			(SELECT count(*) FROM order_money_events e WHERE e.order_id = pp.order_id AND e.kind = 'platform_change'
				AND NOT EXISTS (SELECT 1 FROM platform_push_revisions r WHERE r.order_id = e.order_id AND r.id = e.ref_id)),
			(SELECT count(*) FROM platform_push_revisions r JOIN orders o ON o.id = r.order_id
				WHERE r.order_id = pp.order_id AND o.handed_off_at IS NOT NULL AND r.created_at > o.handed_off_at)
		FROM platform_pushes pp WHERE pp.order_id=$1`, orderID).Scan(&stands, &latest, &unordered, &unbooked, &strays, &late); err != nil {
		return append(bad, "KF10 "+err.Error())
	}
	if stands != latest || unordered > 0 {
		fail("KF10 the order stands at version %d, its platform's latest change is %d (%d changes out of order)", stands, latest, unordered)
	}
	if unbooked > 0 || strays > 0 {
		fail("KF10 %d changes of the platform moved the amount without their line in the ledger at that amount, %d ledger lines name a change that is not", unbooked, strays)
	}
	if late > 0 {
		fail("KF13 %d changes of the platform were made after the order was handed over", late)
	}
	return bad
}

// checkPushKF23 is KF2 and KF3 of a pushed order.
func (a *App) checkPushKF23(ctx context.Context, orderID int64) []string {
	var bad []string
	fail := func(f string, args ...any) { bad = append(bad, fmt.Sprintf(f, args...)) }
	// KF2 one order a number of a partner on a platform (the table's key
	// holds it), and one order a platform's number in the store the same
	// business day, typed in or pushed (review a8647ba E-3)
	var twins, typedTwins int
	if err := a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM platform_pushes y WHERE y.partner_id = x.partner_id
			AND y.platform_id = x.platform_id AND y.platform_order_no = x.platform_order_no AND y.order_id <> x.order_id),
			(SELECT count(*) FROM orders o JOIN orders z ON z.branch_id = o.branch_id AND z.platform_id = o.platform_id
				AND lower(z.platform_order_no) = lower(o.platform_order_no) AND z.biz_date = o.biz_date AND z.id <> o.id
				AND z.acceptance_status NOT IN ('rejected', 'cancelled')
			WHERE o.id = x.order_id AND o.acceptance_status NOT IN ('rejected', 'cancelled'))
		FROM platform_pushes x WHERE x.order_id=$1`, orderID).Scan(&twins, &typedTwins); err != nil {
		return append(bad, "KF2 "+err.Error())
	}
	if twins > 0 {
		fail("KF2 %d other orders have the same number of the partner on the platform", twins)
	}
	if typedTwins > 0 {
		fail("KF2 %d other live orders of the store have the platform's number the same day", typedTwins)
	}
	// KF3 our total is what the order came to when it was made, or what the
	// order as its platform last changed it comes to pushed anew (KF10),
	// and since with the delivery fee as the platform changed it (KF11);
	// 金额不符 when and only when it is not what the platform said
	var ours, paid, placed, feeMoved int64
	var check string
	if err := a.DB.QueryRow(ctx, `SELECT pp.our_total, pp.platform_paid, pp.amount_check,
			COALESCE(r.our_total, (SELECT e.total FROM order_money_events e WHERE e.order_id = pp.order_id AND e.tx = (SELECT f.tx
				FROM order_money_events f WHERE f.order_id = pp.order_id ORDER BY f.id LIMIT 1) ORDER BY e.id DESC LIMIT 1)),
			COALESCE((SELECT sum(c.fee_to - c.fee_from) FROM order_changes c WHERE c.order_id = pp.order_id
				AND c.actor_type = 'platform' AND c.fee_to IS NOT NULL AND (r.id IS NULL OR c.created_at > r.created_at)), 0)
		FROM platform_pushes pp
		LEFT JOIN LATERAL (SELECT x.id, x.our_total, x.created_at FROM platform_push_revisions x WHERE x.order_id = pp.order_id
			ORDER BY x.id DESC LIMIT 1) r ON true
		WHERE pp.order_id=$1`, orderID).Scan(&ours, &paid, &check, &placed, &feeMoved); err != nil {
		return append(bad, "KF3 "+err.Error())
	}
	if ours != placed+feeMoved {
		fail("KF3 our total %d is not what the order came to when it was made or last changed by its platform, %d, with the fee the platform moved by %d", ours, placed, feeMoved)
	}
	if (check == "mismatch") != (ours != paid) {
		fail("KF3 marked %s with ours %d and the platform's %d", check, ours, paid)
	}
	return bad
}
