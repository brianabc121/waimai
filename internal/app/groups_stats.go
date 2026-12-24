package app

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Customer groups, the numbers (docs/CUSTOMER_GROUP_DESIGN.md §9.6): who
// came and went, who spoke, the offers and what was tapped, the coupons,
// and the orders of the members and those the group brought. The amounts
// are the orders' own, added up: nothing is priced again, and none of it
// goes into the reconciliation or the bills.

// GroupStatsIn picks the brand (and one of its groups, 0 for all) and the
// days, From to To of the store's calendar, both included.
type GroupStatsIn struct {
	BrandID int64  `json:"brand_id"`
	GroupID int64  `json:"group_id"`
	From    string `json:"from"`
	To      string `json:"to"`
}

// GroupCouponStats is how one kind of group coupon went in the days.
type GroupCouponStats struct {
	Given int   `json:"given"`
	Used  int   `json:"used"`
	Off   int64 `json:"off"`   // what the used ones took off
	Sales int64 `json:"sales"` // the totals of the orders they were used on
}

// GroupOfferTap is one offer message and how many members opened it.
type GroupOfferTap struct {
	GroupID int64     `json:"group_id"`
	Seq     int64     `json:"seq"`
	Kind    string    `json:"kind"`
	Text    string    `json:"text"`
	At      time.Time `json:"at"`
	Taps    int       `json:"taps"`
}

// GroupStatDay is one day of the numbers.
type GroupStatDay struct {
	Day      string `json:"day"`
	Joins    int    `json:"joins"`
	Leaves   int    `json:"leaves"`
	Messages int    `json:"messages"`
	Orders   int    `json:"orders"`
}

// GroupStats are a brand's group numbers over some days.
type GroupStats struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Currency string `json:"currency"`
	// Members now and at the start; Joins and Leaves (by themselves) in the
	// days, Removed (by the store); LeaveRate = Leaves / Start, in percent
	Members   int     `json:"members"`
	Start     int     `json:"start"`
	Joins     int     `json:"joins"`
	Leaves    int     `json:"leaves"`
	Removed   int     `json:"removed"`
	LeaveRate float64 `json:"leave_rate"`
	Speakers  int     `json:"speakers"`
	Messages  int     `json:"messages"`
	Offers    int     `json:"offers"`
	// the offers of the days with how many opened them, the newest first
	OfferTaps []GroupOfferTap  `json:"offer_taps"`
	Gift      GroupCouponStats `json:"gift"`
	Coupons   GroupCouponStats `json:"coupons"`
	Rush      GroupCouponStats `json:"rush"`
	// the orders of the members at the brand (wherever they ordered), and
	// the first order within a day after a member opened a card or a perk
	MemberOrders int            `json:"member_orders"`
	MemberSales  int64          `json:"member_sales"`
	GroupOrders  int            `json:"group_orders"`
	GroupSales   int64          `json:"group_sales"`
	Days         []GroupStatDay `json:"days"`
	// Repurchase compares the members with the others (§9.6)
	Repurchase GroupRepurchase `json:"repurchase"`
}

// GroupRepurchase: of the customers who ordered at the brand in the days,
// how many ordered again within 30 days of their first order in them; a
// member is one who was in the groups when placing that first order.
type GroupRepurchase struct {
	Members      int `json:"members"`
	MembersAgain int `json:"members_again"`
	Others       int `json:"others"`
	OthersAgain  int `json:"others_again"`
}

// GroupStatsOf works the numbers out.
func (a *App) GroupStatsOf(ctx context.Context, branchID int64, u *User, in GroupStatsIn) (*GroupStats, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	br, err := loadBrand(ctx, a.DB, branchID, in.BrandID)
	if err != nil {
		return nil, err
	}
	if err := groupMayUse(u, branchID, br.ID); err != nil {
		return nil, err
	}
	loc := b.location()
	today := storeDayStart(time.Now(), loc)
	from, err := time.ParseInLocation("2006-01-02", in.From, loc)
	if err != nil {
		from = today.AddDate(0, 0, -6)
	}
	to, err := time.ParseInLocation("2006-01-02", in.To, loc)
	if err != nil || to.Before(from) {
		to = today
	}
	if to.Sub(from) > 92*24*time.Hour {
		from = to.AddDate(0, 0, -92)
	}
	end := to.AddDate(0, 0, 1)
	// the groups: one, or all the brand's
	var groups []int64
	if in.GroupID != 0 {
		g, err := storeGroup(ctx, a.DB, branchID, in.GroupID, false)
		if err != nil {
			return nil, err
		}
		if g.BrandID != br.ID {
			return nil, ErrNotFound
		}
		groups = []int64{g.ID}
	} else {
		// the brand's groups: not its meetups' (HZ89)
		rows, err := a.DB.Query(ctx, `SELECT id FROM chat_groups WHERE branch_id=$1 AND brand_id=$2 AND meetup_id IS NULL`, branchID, br.ID)
		if err != nil {
			return nil, err
		}
		if groups, err = pgx.CollectRows(rows, pgx.RowTo[int64]); err != nil {
			return nil, err
		}
	}
	out := &GroupStats{From: from.Format("2006-01-02"), To: to.Format("2006-01-02"), Currency: b.Currency, OfferTaps: []GroupOfferTap{},
		Days: []GroupStatDay{}}
	if len(groups) == 0 {
		return out, nil
	}
	var joinsAfter, exitsAfter int
	if err := a.DB.QueryRow(ctx, `SELECT
			(SELECT coalesce(sum(members), 0) FROM chat_groups WHERE id = ANY($1) AND status = 'active'),
			count(*) FILTER (WHERE action = 'join' AND at >= $2 AND at < $3),
			count(DISTINCT customer_id) FILTER (WHERE action = 'leave' AND at >= $2 AND at < $3),
			count(*) FILTER (WHERE action IN ('remove', 'ban') AND at >= $2 AND at < $3),
			count(*) FILTER (WHERE action = 'join' AND at >= $2),
			count(*) FILTER (WHERE action IN ('leave', 'move', 'remove', 'ban') AND at >= $2)
		FROM chat_group_log WHERE group_id = ANY($1)`, groups, from, end).
		Scan(&out.Members, &out.Joins, &out.Leaves, &out.Removed, &joinsAfter, &exitsAfter); err != nil {
		return nil, err
	}
	out.Start = max(out.Members-joinsAfter+exitsAfter, 0)
	if out.Start > 0 {
		out.LeaveRate = float64(out.Leaves*1000/out.Start) / 10
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(DISTINCT customer_id) FILTER (WHERE author = 'customer'), count(*) FILTER (WHERE author = 'customer'),
			count(*) FILTER (WHERE offer)
		FROM chat_group_messages WHERE group_id = ANY($1) AND created_at >= $2 AND created_at < $3`, groups, from, end).
		Scan(&out.Speakers, &out.Messages, &out.Offers); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT m.group_id, m.seq, m.kind, CASE WHEN m.kind = 'perk' THEN coalesce(p.kind, '') ELSE '' END,
			coalesce(nullif(m.body, ''), p.question, ''), m.created_at,
			(SELECT count(*) FROM chat_group_taps t WHERE t.msg_id = m.id), m.id, m.sealed
		FROM chat_group_messages m LEFT JOIN group_perks p ON p.id = m.perk_id
		WHERE m.group_id = ANY($1) AND m.offer AND m.created_at >= $2 AND m.created_at < $3 ORDER BY m.created_at DESC LIMIT 50`, groups, from, end)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var t GroupOfferTap
		var kind, perk string
		var msgID int64
		var sealed []byte
		if err := rows.Scan(&t.GroupID, &t.Seq, &kind, &perk, &t.Text, &t.At, &t.Taps, &msgID, &sealed); err != nil {
			rows.Close()
			return nil, err
		}
		if len(sealed) > 0 {
			t.Text = a.words(ctx, "chat_group_messages", msgID, "", sealed)
		}
		t.Kind = kind
		if perk != "" {
			t.Kind = perk
		}
		out.OfferTaps = append(out.OfferTaps, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// the coupons: given in the days, and used (on orders not turned down or cancelled)
	crow := func(where string, s *GroupCouponStats) error {
		return a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE c.status = 'used'),
				COALESCE(sum(d.amount) FILTER (WHERE c.status = 'used'), 0),
				COALESCE(sum(o.total) FILTER (WHERE c.status = 'used' AND o.acceptance_status NOT IN ('rejected', 'cancelled')), 0)
			FROM customer_coupons c JOIN coupon_batches bt ON bt.id = c.batch_id
			LEFT JOIN order_discounts d ON d.coupon_id = c.id AND d.order_id = c.order_id LEFT JOIN orders o ON o.id = c.order_id
			WHERE bt.brand_id = $1 AND bt.source = 'group' AND c.issued_at >= $2 AND c.issued_at < $3 AND `+where, br.ID, from, end, groups).
			Scan(&s.Given, &s.Used, &s.Off, &s.Sales)
	}
	giftWhere := `bt.join_gift AND EXISTS (SELECT 1 FROM chat_group_gifts x WHERE x.coupon_id = c.id AND x.group_id = ANY($4))`
	perkWhere := func(kind string) string {
		return `EXISTS (SELECT 1 FROM group_perks p WHERE p.batch_id = bt.id AND p.kind = '` + kind + `' AND p.group_ids && $4)`
	}
	if err := crow(giftWhere, &out.Gift); err != nil {
		return nil, err
	}
	if err := crow(perkWhere("coupon"), &out.Coupons); err != nil {
		return nil, err
	}
	if err := crow(perkWhere("rush"), &out.Rush); err != nil {
		return nil, err
	}
	// the members' orders: placed while they were in one of the groups
	member := `EXISTS (SELECT 1 FROM chat_group_members m WHERE m.group_id = ANY($1) AND m.customer_id = o.customer_id
		AND m.joined_at <= o.created_at AND (m.left_at IS NULL OR m.left_at > o.created_at))`
	if err := a.DB.QueryRow(ctx, `SELECT count(*), COALESCE(sum(o.total), 0) FROM orders o
		WHERE o.branch_id = $4 AND o.brand_id = $5 AND o.created_at >= $2 AND o.created_at < $3
		  AND o.acceptance_status NOT IN ('rejected', 'cancelled') AND `+member, groups, from, end, branchID, br.ID).
		Scan(&out.MemberOrders, &out.MemberSales); err != nil {
		return nil, err
	}
	// brought by the group: the first order within a day after a tap (as the card messages count it)
	if err := a.DB.QueryRow(ctx, `SELECT count(*), COALESCE(sum(total), 0) FROM orders WHERE id IN (
			SELECT (SELECT o.id FROM orders o WHERE o.customer_id = t.customer_id AND o.branch_id = $4 AND o.brand_id = $5
				AND o.created_at >= t.at AND o.created_at < t.at + interval '24 hours' AND o.acceptance_status NOT IN ('rejected', 'cancelled')
				ORDER BY o.created_at LIMIT 1)
			FROM chat_group_taps t WHERE t.group_id = ANY($1) AND t.at >= $2 AND t.at < $3)`, groups, from, end, branchID, br.ID).
		Scan(&out.GroupOrders, &out.GroupSales); err != nil {
		return nil, err
	}
	// members and the others: ordered again within 30 days of their first order in the days
	live := `acceptance_status NOT IN ('rejected', 'cancelled')`
	if err := a.DB.QueryRow(ctx, `WITH firsts AS (
			SELECT DISTINCT ON (o.customer_id) o.customer_id, o.created_at FROM orders o
			WHERE o.branch_id = $4 AND o.brand_id = $5 AND o.customer_id IS NOT NULL AND o.created_at >= $2 AND o.created_at < $3 AND o.`+live+`
			ORDER BY o.customer_id, o.created_at),
		z AS (SELECT EXISTS (SELECT 1 FROM chat_group_members m WHERE m.group_id = ANY($1) AND m.customer_id = f.customer_id
				AND m.joined_at <= f.created_at AND (m.left_at IS NULL OR m.left_at > f.created_at)) AS member,
			EXISTS (SELECT 1 FROM orders x WHERE x.customer_id = f.customer_id AND x.branch_id = $4 AND x.brand_id = $5
				AND x.created_at > f.created_at AND x.created_at <= f.created_at + interval '30 days' AND x.`+live+`) AS again
			FROM firsts f)
		SELECT count(*) FILTER (WHERE member), count(*) FILTER (WHERE member AND again),
			count(*) FILTER (WHERE NOT member), count(*) FILTER (WHERE NOT member AND again) FROM z`, groups, from, end, branchID, br.ID).
		Scan(&out.Repurchase.Members, &out.Repurchase.MembersAgain, &out.Repurchase.Others, &out.Repurchase.OthersAgain); err != nil {
		return nil, err
	}
	// by day, on the store's calendar
	// each day of the store's calendar from its own midnight to the next, a
	// day of 23 or 25 hours too (review 5b80f72 B21-7)
	rows, err = a.DB.Query(ctx, `WITH days AS (SELECT dd::date AS day, (dd::date)::timestamp AT TIME ZONE $6 AS s, (dd::date + 1)::timestamp AT TIME ZONE $6 AS e
			FROM generate_series(($2::timestamptz AT TIME ZONE $6)::date, ($3::timestamptz AT TIME ZONE $6)::date - 1, interval '1 day') dd)
		SELECT to_char(day, 'YYYY-MM-DD'),
			(SELECT count(*) FROM chat_group_log l WHERE l.group_id = ANY($1) AND l.action = 'join' AND l.at >= s AND l.at < e),
			(SELECT count(*) FROM chat_group_log l WHERE l.group_id = ANY($1) AND l.action = 'leave' AND l.at >= s AND l.at < e),
			(SELECT count(*) FROM chat_group_messages m WHERE m.group_id = ANY($1) AND m.author = 'customer' AND m.created_at >= s AND m.created_at < e),
			(SELECT count(*) FROM orders o WHERE o.branch_id = $4 AND o.brand_id = $5 AND o.created_at >= s AND o.created_at < e
				AND o.acceptance_status NOT IN ('rejected', 'cancelled') AND `+member+`)
		FROM days ORDER BY day`, groups, from, end, branchID, br.ID, loc.String())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d GroupStatDay
		if err := rows.Scan(&d.Day, &d.Joins, &d.Leaves, &d.Messages, &d.Orders); err != nil {
			return nil, err
		}
		out.Days = append(out.Days, d)
	}
	return out, rows.Err()
}
