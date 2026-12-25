package app

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// 关注礼 (docs/FOLLOW_DESIGN.md GS77, GS79, §23.7): a store's coupon for
// whoever follows it for the first time.
//
// Nothing here works out money. The gift is a batch of coupon_batches with
// source 'follow', given by issueCoupon (the customer and the batch locked,
// the most to give in one transaction) and used at checkout like every
// store coupon; following only decides who gets one, and when. Each
// customer gets a brand's gift once a lifetime: letting the store go and
// following it again gives nothing more, and an outlet of a head office
// brand is the same brand at every outlet, as following it is.

const followGiftDayMax = 10000

// FollowGift is a brand's gift to new followers as the store sets it, with
// how it went.
type FollowGift struct {
	BrandID   int64  `json:"brand_id"`
	On        bool   `json:"on"`
	Kind      string `json:"kind"`
	Value     int64  `json:"value"`
	Threshold int64  `json:"threshold"`
	ValidDays int    `json:"valid_days"`
	// Total is the most to give in all, Day the most a day of the store's; nil: no limit
	Total    *int   `json:"total"`
	Day      *int   `json:"day"`
	Currency string `json:"currency"`
	// Sells: the store takes orders, so a coupon of its has a use
	Sells bool `json:"sells"`
	// of the gift as it is set now
	Given int   `json:"given"`
	Today int   `json:"today"`
	Used  int   `json:"used"`
	Spent int64 `json:"spent"`
}

// FollowGiftIn is the store's setting.
type FollowGiftIn struct {
	BrandID   int64  `json:"brand_id"`
	On        bool   `json:"on"`
	Kind      string `json:"kind"`
	Value     int64  `json:"value"`
	Threshold int64  `json:"threshold"`
	ValidDays int    `json:"valid_days"`
	Total     *int   `json:"total"`
	Day       *int   `json:"day"`
}

func (in *FollowGiftIn) validate() error {
	if in.Total != nil && (*in.Total < 1 || *in.Total > perkTotalMax) {
		return ErrValidation("the number of gifts must be 1 to 100000")
	}
	if in.Day != nil && (*in.Day < 1 || *in.Day > followGiftDayMax) {
		return ErrValidation("the number of gifts a day must be 1 to 10000")
	}
	r := RepurchaseInput{Kind: in.Kind, Value: in.Value, Threshold: in.Threshold, ValidDays: in.ValidDays}
	if err := r.validate(); err != nil {
		return err
	}
	in.Threshold = r.Threshold
	return nil
}

// storeSells says the store takes orders of some kind: one that only hires
// or only lists homes has nothing a coupon could be used on.
func storeSells(b *Branch) bool {
	return b.SellsGoods() || b.SellsServices() || b.SellsParcel()
}

// followGiftToday counts the gifts a brand gave since the midnight of its store.
func followGiftToday(ctx context.Context, q Querier, b *Branch, brandID int64) (n int, err error) {
	err = q.QueryRow(ctx, `SELECT count(*) FROM follow_gift_claims WHERE brand_id=$1 AND at >= $2`,
		brandID, storeDayStart(time.Now(), b.location())).Scan(&n)
	return
}

// FollowGiftOf is the brand's gift to new followers (0: the main brand's);
// one never set is the recommended one (a no-minimum coupon, 7 days, 50 a
// day), off.
func (a *App) FollowGiftOf(ctx context.Context, branchID, brandID int64) (*FollowGift, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	br, err := loadBrand(ctx, a.DB, branchID, brandID)
	if err != nil {
		return nil, err
	}
	day := 50
	out := &FollowGift{BrandID: br.ID, Kind: CouponStoreFree, Value: 1000, ValidDays: 7, Day: &day, Currency: b.Currency, Sells: storeSells(b)}
	var bt CouponBatch
	var perDay *int
	err = a.DB.QueryRow(ctx, `SELECT day_quota, `+batchCols+` FROM coupon_batches WHERE brand_id=$1 AND source='follow' AND status <> 'ended'`, br.ID).
		Scan(append([]any{&perDay}, bt.scan()...)...)
	if isNoRows(err) {
		return out, nil
	} else if err != nil {
		return nil, err
	}
	out.On, out.Kind, out.Value, out.Threshold, out.ValidDays = bt.Status == "active", bt.Kind, bt.Value, bt.Threshold, bt.ValidDays
	out.Total, out.Day = bt.TotalQuota, perDay
	if err := a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE c.status='used'), COALESCE(sum(d.amount) FILTER (WHERE c.status='used'), 0)
		FROM customer_coupons c `+couponUseJoin+` WHERE c.batch_id=$1`, bt.ID).Scan(&out.Given, &out.Used, &out.Spent); err != nil {
		return nil, err
	}
	out.Today, err = followGiftToday(ctx, a.DB, b, br.ID)
	return out, err
}

// SaveFollowGift sets the brand's gift to new followers; off pauses it
// (coupons given stay usable). Setting it is for whoever may set the store's
// promotions (GS79).
func (a *App) SaveFollowGift(ctx context.Context, branchID int64, in FollowGiftIn, actor Actor) error {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return err
	}
	br, err := loadBrand(ctx, a.DB, branchID, in.BrandID)
	if err != nil {
		return err
	}
	in.BrandID = br.ID
	if in.On {
		if !storeSells(b) {
			return ErrInvalidState("the store takes no orders a coupon could be used on")
		}
		if err := in.validate(); err != nil {
			return err
		}
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		var issued int
		err := tx.QueryRow(ctx, `SELECT id, issued_count FROM coupon_batches WHERE brand_id=$1 AND source='follow' AND status <> 'ended' FOR UPDATE`,
			br.ID).Scan(&id, &issued)
		switch {
		case isNoRows(err) && !in.On:
			return nil
		case isNoRows(err):
			if err := tx.QueryRow(ctx, `INSERT INTO coupon_batches (issuer, branch_id, brand_id, kind, source, name, name_en, currency,
					value, threshold, valid_days, total_quota, day_quota, per_customer, order_kinds)
				VALUES ('store',$1,$2,$3,'follow','关注礼','Follower gift',$4,$5,$6,$7,$8,$9,1,$10) RETURNING id`,
				branchID, br.ID, in.Kind, b.Currency, in.Value, in.Threshold, in.ValidDays, in.Total, in.Day, storeKinds(b, in.Kind)).Scan(&id); err != nil {
				return err
			}
		case err != nil:
			return err
		case !in.On:
			if _, err := tx.Exec(ctx, `UPDATE coupon_batches SET status='paused', updated_at=now() WHERE id=$1`, id); err != nil {
				return err
			}
		default:
			if in.Total != nil && *in.Total < issued {
				return ErrValidation("the number cannot be lower than what was already given out")
			}
			if _, err := tx.Exec(ctx, `UPDATE coupon_batches SET kind=$2, value=$3, threshold=$4, valid_days=$5, total_quota=$6, day_quota=$7,
				order_kinds=$8, status='active', updated_at=now() WHERE id=$1`, id, in.Kind, in.Value, in.Threshold, in.ValidDays,
				in.Total, in.Day, storeKinds(b, in.Kind)); err != nil {
				return err
			}
		}
		if err := audit(ctx, tx, branchID, 0, actor, "follow.gift_saved", map[string]any{"batch_id": id, "input": in}); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
}

// followGiftHad says the customer ($1) got the gift of the brand br before:
// of that brand, or at any outlet of the head office brand it is an outlet
// of (as favKept says of following it).
const followGiftHad = `EXISTS (SELECT 1 FROM follow_gift_claims x JOIN brands xb ON xb.id = x.brand_id
	WHERE x.customer_id = $1 AND (x.brand_id = br.id OR (br.chain_brand_id IS NOT NULL AND xb.chain_brand_id = br.chain_brand_id)))`

// followGiftRunning says a brand's gift (coupon_batches b) is given to a new
// follower now, the day's number apart: it is on and there are some left.
const followGiftRunning = `b.source='follow' AND b.status='active' AND (b.total_quota IS NULL OR b.issued_count < b.total_quota)`

// followGiftOffer is what following the brand now would give the customer
// (0: not signed in): its running gift, unless they got one before, follow
// the brand already (the gift is for a new follower), or today's are gone.
func followGiftOffer(ctx context.Context, q Querier, b *Branch, brandID, customerID int64) (*GiftOffer, error) {
	var g GiftOffer
	var perDay *int
	err := q.QueryRow(ctx, `SELECT b.kind, b.value, b.threshold, b.valid_days, b.currency, b.day_quota FROM coupon_batches b
		JOIN brands br ON br.id = b.brand_id
		WHERE b.brand_id=$2 AND `+followGiftRunning+` AND NOT `+followGiftHad+` AND NOT ($1::bigint <> 0 AND `+favKept+`)`,
		customerID, brandID).Scan(&g.Kind, &g.Value, &g.Threshold, &g.ValidDays, &g.Currency, &perDay)
	if isNoRows(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if perDay != nil {
		today, err := followGiftToday(ctx, q, b, brandID)
		if err != nil || today >= *perDay {
			return nil, err
		}
	}
	return &g, nil
}

// FollowGiftOffer is followGiftOffer for the store a page names by its
// address: what its strip of coupons promises for following.
func (a *App) FollowGiftOffer(ctx context.Context, slug string, customerID int64) (*GiftOffer, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return nil, err
	}
	br, err := brandBySlug(ctx, a.DB, b.ID, slug)
	if err != nil {
		return nil, err
	}
	return followGiftOffer(ctx, a.DB, b, br.ID, customerID)
}

// giveFollowGift gives the brand's gift to a customer who just followed it,
// once a lifetime (GS77). None running, none left, today's all given, or one
// given before: nothing, and the follow is a follow all the same. The
// customer is locked first and the batch after, as issueCoupon does, so the
// day's number is counted by one follower at a time.
func giveFollowGift(ctx context.Context, tx pgx.Tx, b *Branch, brandID, customerID int64) (*GiftGot, error) {
	if _, err := tx.Exec(ctx, `SELECT 1 FROM customers WHERE id=$1 FOR UPDATE`, customerID); err != nil {
		return nil, err
	}
	var batch int64
	var perDay *int
	err := tx.QueryRow(ctx, `SELECT id, day_quota FROM coupon_batches WHERE brand_id=$1 AND source='follow' AND status='active' FOR UPDATE`,
		brandID).Scan(&batch, &perDay)
	if isNoRows(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var had bool
	if err := tx.QueryRow(ctx, `SELECT `+followGiftHad+` FROM brands br WHERE br.id = $2`, customerID, brandID).Scan(&had); err != nil || had {
		return nil, err
	}
	if perDay != nil {
		today, err := followGiftToday(ctx, tx, b, brandID)
		if err != nil || today >= *perDay {
			return nil, err
		}
	}
	id, err := issueCoupon(ctx, tx, batch, customerID)
	if err != nil || id == 0 {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO follow_gift_claims (brand_id, customer_id, batch_id, coupon_id) VALUES ($1,$2,$3,$4)`,
		brandID, customerID, batch, id); err != nil {
		return nil, err
	}
	var g GiftGot
	err = tx.QueryRow(ctx, `SELECT id, kind, value, threshold, currency, expires_at, 'unused' FROM customer_coupons WHERE id=$1`, id).
		Scan(&g.CouponID, &g.Kind, &g.Value, &g.Threshold, &g.Currency, &g.ExpiresAt, &g.Status)
	return &g, err
}
