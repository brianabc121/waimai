package app

// The platform's support sends cards (docs/CARD_MESSAGE_DESIGN.md §7.4): any
// store's products, offers and the store itself, a customer's or a store's
// order, and a platform coupon. A platform coupon card follows the existing
// manual giving (IssuePlatform): the coupon is in the customer's account
// before the card is sent, with the same budget and one each; the card only
// says so (§10).

import (
	"context"
	"net/http"
	"strings"
)

// GivePlatformCoupon gives a customer one coupon of a manual platform batch
// from the platform's support, as "手工发" does for a phone number.
func (a *App) GivePlatformCoupon(ctx context.Context, actor AdminActor, customerID, batchID int64) (*CustomerCoupon, error) {
	var source string
	err := a.DB.QueryRow(ctx, `SELECT source FROM coupon_batches WHERE id=$1 AND issuer='platform'`, batchID).Scan(&source)
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	if source != "manual" {
		return nil, ErrValidation("only a batch given by hand can be given from support")
	}
	res, err := a.IssuePlatform(ctx, actor, batchID, IssueInput{customers: []int64{customerID}})
	if err != nil {
		return nil, err
	}
	if res.Given == 0 {
		var had bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_coupons WHERE batch_id=$1 AND customer_id=$2)`,
			batchID, customerID).Scan(&had); err != nil {
			return nil, err
		}
		if had {
			return nil, Err(http.StatusConflict, "COUPON_HAD", "this customer has a coupon of this batch already")
		}
		if len(res.NotFound) > 0 {
			return nil, ErrNotFound
		}
		return nil, Err(http.StatusConflict, "COUPON_BUDGET", "the batch's budget is used up")
	}
	list, err := queryCoupons(ctx, a.DB, `c.batch_id=$1 AND c.customer_id=$2 ORDER BY c.id DESC LIMIT 1`, batchID, customerID)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return &list[0], nil
}

// GiveSupportCoupon is GivePlatformCoupon for the customer of a support
// conversation (c_<id>).
func (a *App) GiveSupportCoupon(ctx context.Context, actor AdminActor, party string, batchID int64) (*CustomerCoupon, error) {
	kind, id, err := a.supportParty(ctx, party)
	if err != nil {
		return nil, err
	}
	if kind != "customer" {
		return nil, ErrValidation("a platform coupon is given to a customer")
	}
	return a.GivePlatformCoupon(ctx, actor, id, batchID)
}

// viewPlatformCoupons shows a platform coupon card: to the customer, the
// coupon of the batch in their account as it is now; to the platform, the batch.
func (a *App) viewPlatformCoupons(ctx context.Context, v CardViewer, cs []*CardView, lang string) error {
	tr := a.offerTrIn(ctx, a.DB, lang)
	for _, c := range cs {
		var bt CouponBatch
		err := a.DB.QueryRow(ctx, `SELECT `+batchCols+` FROM coupon_batches WHERE id=$1 AND issuer='platform' AND source='manual'`,
			c.ID).Scan(bt.scan()...)
		if isNoRows(err) {
			continue
		}
		if err != nil {
			return err
		}
		c.Issuer, c.CouponKind, c.Value, c.Threshold, c.Currency, c.ValidDays = "platform", bt.Kind, bt.Value, bt.Threshold, bt.Currency, bt.ValidDays
		c.Name = bt.Name
		if bt.NameEn != "" && lang != "zh" && lang != "zh-Hant" {
			c.Name = bt.NameEn
		}
		if c.Where, err = a.platformCouponWhere(ctx, bt.Country, bt.Province, bt.Scope, bt.ScopeIDs); err != nil {
			return err
		}
		switch v.Kind {
		case "customer":
			list, err := queryCoupons(ctx, a.DB, `c.batch_id=$1 AND c.customer_id=$2 ORDER BY c.id DESC LIMIT 1`, c.ID, v.CustomerID)
			if err != nil {
				return err
			}
			if len(list) == 0 {
				c.unseen() // not theirs: nothing to show
				continue
			}
			cp := list[0]
			exp := cp.ExpiresAt
			c.Value, c.Threshold, c.Currency, c.ExpiresAt, c.MineID, c.Claimed, c.State = cp.Value, cp.Threshold, cp.Currency, &exp, cp.ID, true, cp.Status
			if c.State == "available" {
				c.State = "ok"
			}
		case "platform":
			c.State = "ok"
			if bt.Status != "active" {
				c.State = "ended"
			}
		default:
			c.unseen()
			continue
		}
		c.Text = offerCouponText(c.CouponKind, c.Value, c.Threshold, c.Currency, tr)
	}
	return nil
}

// platformCouponWhere is where a platform coupon works, in a few words: the
// stores it names, or its country and province.
func (a *App) platformCouponWhere(ctx context.Context, country, province, scope string, ids []int64) (string, error) {
	if scope == "only" && len(ids) > 0 {
		rows, err := a.DB.Query(ctx, `SELECT name FROM branches WHERE id = ANY($1) ORDER BY id LIMIT 4`, ids)
		if err != nil {
			return "", err
		}
		defer rows.Close()
		var names []string
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				return "", err
			}
			names = append(names, n)
		}
		if len(ids) > len(names) && len(names) == 4 {
			names = append(names, "…")
		}
		return strings.Join(names, "、"), rows.Err()
	}
	return strings.TrimSpace(country + " " + province), nil
}

// AdminCardPicks fills the platform's card drawer: stores to choose from
// (by name or address), a chosen store's (brand's) products and offers, and
// the manual platform batches that can be given now.
func (a *App) AdminCardPicks(ctx context.Context, tab string, brandID int64, q, lang string) ([]CardPick, error) {
	out := []CardPick{}
	switch tab {
	case "item", "offer", "job":
		if brandID == 0 {
			return out, nil
		}
		var branchID int64
		var main bool
		err := a.DB.QueryRow(ctx, `SELECT br.branch_id, br.is_main FROM brands br JOIN branches b ON b.id = br.branch_id
			WHERE br.id=$1 AND b.deleted_at IS NULL`, brandID).Scan(&branchID, &main)
		if isNoRows(err) {
			return nil, ErrNotFound
		} else if err != nil {
			return nil, err
		}
		if main {
			brandID = 0
		}
		list, err := a.StoreCardPicks(ctx, branchID, brandID, 0, tab, lang)
		if err != nil {
			return nil, err
		}
		// what the store sent lately is the store's own business
		for i := range list {
			list[i].Group = "all"
		}
		return list, nil
	case "store":
		like := "%" + strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(q), "%", ""), "_", "") + "%"
		rows, err := a.DB.Query(ctx, `SELECT br.id FROM brands br JOIN branches b ON b.id = br.branch_id
			WHERE br.status='active' AND b.deleted_at IS NULL
			  AND ($1 = '%%' OR br.name ILIKE $1 OR br.name_en ILIKE $1 OR b.name ILIKE $1 OR br.slug ILIKE $1 OR b.slug ILIKE $1)
			ORDER BY br.id DESC LIMIT 30`, like)
		if err != nil {
			return nil, err
		}
		refs := []CardRef{}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			refs = append(refs, CardRef{K: "store", ID: id})
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		views, err := a.CardViews(ctx, CardViewer{Kind: "platform"}, refs, lang)
		if err != nil {
			return nil, err
		}
		for i, v := range views {
			if v.State == "invalid" {
				continue
			}
			out = append(out, CardPick{Card: refs[i], View: v})
		}
	case "pcoupon":
		list, err := listBatches(ctx, a.DB, `issuer='platform' AND source='manual' AND status='active'`)
		if err != nil {
			return nil, err
		}
		refs := make([]CardRef, len(list))
		for i := range list {
			refs[i] = CardRef{K: "pcoupon", ID: list[i].ID}
		}
		views, err := a.CardViews(ctx, CardViewer{Kind: "platform"}, refs, lang)
		if err != nil {
			return nil, err
		}
		for i, v := range views {
			p := CardPick{Card: refs[i], View: v}
			// the budget cannot cover one more
			if b := list[i].Budget; b != nil {
				given, err := batchGiven(ctx, a.DB, list[i].ID)
				if err != nil {
					return nil, err
				}
				if given+list[i].Value > *b {
					p.Why = "budget"
				}
			}
			out = append(out, p)
		}
	default:
		return nil, ErrValidation("unknown tab")
	}
	return out, nil
}
