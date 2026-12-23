package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Customer groups, the perks (docs/CUSTOMER_GROUP_DESIGN.md §10, §11.1,
// §13): the joining gift, coupons only the groups can claim, rush coupons
// and polls; the store's offers a group gets a day.
//
// Nothing here works out money. A group coupon is a batch of
// coupon_batches with source 'group', given by issueCoupon (the customer
// and the batch locked, the limits and the budget in one transaction) and
// used at checkout like every store coupon; the group only decides who may
// claim it and from when.

const (
	perkQuestionMax = 100
	perkOptionMax   = 40
	perkOptionsMin  = 2
	perkOptionsMax  = 6
	perkNoteMax     = 200
	perkPollMaxH    = 7 * 24
	perkRushMaxMin  = 24 * 60
	perkTotalMax    = 100000
	// rushRemindBefore: those who asked are told this long before a rush starts (§10.3)
	rushRemindBefore = time.Minute
)

// ---- the offers a day (§11.1) ----

// cardsAreOffer says whether cards are an offer of the store's: a promotion,
// a coupon to claim or a top-up tier. Goods, the store and a group are not.
func cardsAreOffer(refs []CardRef) bool {
	return slices.ContainsFunc(refs, func(r CardRef) bool { return r.K == "promo" || r.K == "coupon" || r.K == "tier" })
}

// OfferRoom is how many offers a group may still get today and, when none
// now, why: paused (by the platform), auto_paused (the brake), quiet (the
// night hours of the store's day) or day_limit.
type OfferRoom struct {
	Day   int        `json:"day"`
	Sent  int        `json:"sent"`
	Left  int        `json:"left"`
	Why   string     `json:"why,omitempty"`
	Until *time.Time `json:"until,omitempty"`
	Note  string     `json:"note,omitempty"`
}

func (g *chatGroup) location() *time.Location {
	loc, err := time.LoadLocation(g.Timezone)
	if err != nil {
		return time.UTC
	}
	return loc
}

// storeDayStart is the start of the store's day at t.
func storeDayStart(t time.Time, loc *time.Location) time.Time {
	l := t.In(loc)
	return time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, loc)
}

// offerRoom counts the offers the group got since the store's midnight,
// those deleted since included (deleting one gives no room back).
func (a *App) offerRoom(ctx context.Context, q Querier, g *chatGroup, rules GroupRules, now time.Time) (OfferRoom, error) {
	return a.offerRoomBut(ctx, q, g, rules, now, 0)
}

// offerRoomBut is the group's room for an offer on the store's day of at,
// post except not counted. A group's own post with a coupon is one of the
// day it goes out (PROFILE_MOMENTS_DESIGN §7.4; review 21f1e0c B38-4: it
// was one of the day it was written, so a week of posts set for one noon
// went past the day's offers), unless taken down before its time; whether
// the offers are paused or it is night is asked of that time too.
func (a *App) offerRoomBut(ctx context.Context, q Querier, g *chatGroup, rules GroupRules, now time.Time, except int64) (OfferRoom, error) {
	lim, err := storeGroupLimits(ctx, q, rules, g.BranchID)
	if err != nil {
		return OfferRoom{}, err
	}
	loc := g.location()
	start := storeDayStart(now, loc)
	end := storeDayStart(start.Add(36*time.Hour), loc)
	r := OfferRoom{Day: lim.OffersDay}
	if err := q.QueryRow(ctx, `SELECT (SELECT count(*) FROM chat_group_messages WHERE group_id=$1 AND offer AND created_at >= $2 AND created_at < $3)
		+ (SELECT count(*) FROM post_groups pg JOIN posts p ON p.id = pg.post_id
			WHERE pg.group_id=$1 AND pg.offer AND pg.post_id <> $4 AND p.publish_at >= $2 AND p.publish_at < $3
				AND NOT (p.status IN ('deleted', 'removed') AND p.gone_at IS NOT NULL AND p.gone_at < p.publish_at))`,
		g.ID, start, end, except).Scan(&r.Sent); err != nil {
		return r, err
	}
	r.Left = max(r.Day-r.Sent, 0)
	switch {
	case g.OffersPausedUntil != nil && g.OffersPausedUntil.After(now):
		var by string
		if err := q.QueryRow(ctx, `SELECT paused_by FROM chat_groups WHERE id=$1`, g.ID).Scan(&by); err != nil {
			return r, err
		}
		r.Why, r.Until, r.Note = "paused", g.OffersPausedUntil, g.PausedNote
		if by == "auto" {
			r.Why = "auto_paused"
		}
	case quietLeft(now, loc, rules.QuietFrom, rules.QuietTo) > 0:
		until := now.Add(quietLeft(now, loc, rules.QuietFrom, rules.QuietTo))
		r.Why, r.Until = "quiet", &until
	case r.Left == 0:
		next := storeDayStart(start.Add(36*time.Hour), loc)
		r.Why, r.Until = "day_limit", &next
	}
	return r, nil
}

func errNoOffers(r OfferRoom) *Error {
	e := Err(http.StatusConflict, "GROUP_NO_OFFERS", "this group can take no offers now")
	d := map[string]any{"why": r.Why, "day": r.Day}
	if r.Until != nil {
		d["until"] = r.Until
	}
	e.Details = d
	return e
}

// lockGroups takes the groups' rows in order, so that two sends count the
// day's offers one after the other.
func lockGroups(ctx context.Context, tx pgx.Tx, ids []int64) error {
	_, err := tx.Exec(ctx, `SELECT 1 FROM chat_groups WHERE id = ANY($1) ORDER BY id FOR UPDATE`, ids)
	return err
}

// ---- the joining gift (§10.1) ----

// GroupGift is a brand's joining gift as the desk sets it, with how it went.
type GroupGift struct {
	BrandID   int64  `json:"brand_id"`
	On        bool   `json:"on"`
	Kind      string `json:"kind"`
	Value     int64  `json:"value"`
	Threshold int64  `json:"threshold"`
	ValidDays int    `json:"valid_days"`
	Total     *int   `json:"total"`
	Currency  string `json:"currency"`
	Given     int    `json:"given"`
	Used      int    `json:"used"`
	Spent     int64  `json:"spent"`
}

// GroupGiftIn is the desk's setting: Total is the most to give, nil none.
type GroupGiftIn struct {
	BrandID   int64  `json:"brand_id"`
	On        bool   `json:"on"`
	Kind      string `json:"kind"`
	Value     int64  `json:"value"`
	Threshold int64  `json:"threshold"`
	ValidDays int    `json:"valid_days"`
	Total     *int   `json:"total"`
}

// GroupGiftOf is the brand's joining gift; one never set is the
// recommended one (a no-minimum coupon, 7 days), off.
func (a *App) GroupGiftOf(ctx context.Context, branchID int64, u *User, brandID int64) (*GroupGift, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	br, err := loadBrand(ctx, a.DB, branchID, brandID)
	if err != nil {
		return nil, err
	}
	if err := groupMayUse(u, branchID, br.ID); err != nil {
		return nil, err
	}
	out := &GroupGift{BrandID: br.ID, Kind: CouponStoreFree, Value: 1000, ValidDays: 7, Currency: b.Currency}
	var bt CouponBatch
	err = a.DB.QueryRow(ctx, `SELECT `+batchCols+` FROM coupon_batches WHERE brand_id=$1 AND join_gift AND status <> 'ended'`, br.ID).
		Scan(bt.scan()...)
	if isNoRows(err) {
		return out, nil
	} else if err != nil {
		return nil, err
	}
	out.On, out.Kind, out.Value, out.Threshold, out.ValidDays, out.Total = bt.Status == "active", bt.Kind, bt.Value, bt.Threshold, bt.ValidDays, bt.TotalQuota
	err = a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE c.status='used'), COALESCE(sum(d.amount) FILTER (WHERE c.status='used'), 0)
		FROM customer_coupons c `+couponUseJoin+` WHERE c.batch_id=$1`, bt.ID).Scan(&out.Given, &out.Used, &out.Spent)
	return out, err
}

func (in *GroupGiftIn) validate() error {
	if in.Total != nil && (*in.Total < 1 || *in.Total > perkTotalMax) {
		return ErrValidation("the number of gifts must be 1 to 100000")
	}
	r := RepurchaseInput{Kind: in.Kind, Value: in.Value, Threshold: in.Threshold, ValidDays: in.ValidDays}
	if err := r.validate(); err != nil {
		return err
	}
	in.Threshold = r.Threshold
	return nil
}

// couponUseJoin joins a coupon to what it took off on the order it is used on
// now: a coupon given back by a cancelled order and used again has a
// discount line on each order, and only the last one counts (review
// 58fcf7d J14).
const couponUseJoin = `LEFT JOIN order_discounts d ON d.coupon_id = c.id AND d.order_id = c.order_id`

// SaveGroupGift sets the brand's joining gift; off pauses it (coupons given stay usable).
func (a *App) SaveGroupGift(ctx context.Context, branchID int64, u *User, in GroupGiftIn) error {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return err
	}
	br, err := loadBrand(ctx, a.DB, branchID, in.BrandID)
	if err != nil {
		return err
	}
	if err := groupMayUse(u, branchID, br.ID); err != nil {
		return err
	}
	if in.On {
		if err := in.validate(); err != nil {
			return err
		}
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		var issued int
		err := tx.QueryRow(ctx, `SELECT id, issued_count FROM coupon_batches WHERE brand_id=$1 AND join_gift AND status <> 'ended' FOR UPDATE`,
			br.ID).Scan(&id, &issued)
		switch {
		case isNoRows(err) && !in.On:
			return nil
		case isNoRows(err):
			if err := tx.QueryRow(ctx, `INSERT INTO coupon_batches (issuer, branch_id, brand_id, kind, source, join_gift, name, name_en, currency,
					value, threshold, valid_days, total_quota, per_customer, order_kinds)
				VALUES ('store',$1,$2,$3,'group',true,'粉丝群进群礼','Fan group welcome gift',$4,$5,$6,$7,$8,1,$9) RETURNING id`,
				branchID, br.ID, in.Kind, b.Currency, in.Value, in.Threshold, in.ValidDays, in.Total, storeKinds(b, in.Kind)).Scan(&id); err != nil {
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
			if _, err := tx.Exec(ctx, `UPDATE coupon_batches SET kind=$2, value=$3, threshold=$4, valid_days=$5, total_quota=$6,
				order_kinds=$7, status='active', updated_at=now() WHERE id=$1`, id, in.Kind, in.Value, in.Threshold, in.ValidDays,
				in.Total, storeKinds(b, in.Kind)); err != nil {
				return err
			}
		}
		return audit(ctx, tx, branchID, 0, staffActor(u), "group.gift_saved", map[string]any{"batch_id": id, "input": in})
	})
}

// staffActor is the audit's actor of a member of staff (nil: the system).
func staffActor(u *User) Actor {
	if u == nil {
		return Actor{Type: "system"}
	}
	return Actor{Type: "staff", ID: u.ID}
}

// GiftOffer is the joining gift a group's page shows before joining.
type GiftOffer struct {
	Kind      string `json:"kind"`
	Value     int64  `json:"value"`
	Threshold int64  `json:"threshold"`
	ValidDays int    `json:"valid_days"`
	Currency  string `json:"currency"`
}

// GiftGot is the joining gift a customer got: its coupon.
type GiftGot struct {
	CouponID  int64     `json:"coupon_id"`
	Kind      string    `json:"kind"`
	Value     int64     `json:"value"`
	Threshold int64     `json:"threshold"`
	Currency  string    `json:"currency"`
	ExpiresAt time.Time `json:"expires_at"`
	Status    string    `json:"status"` // unused, used, expired
}

// giftRunning says a brand's joining gift (coupon_batches b) is given to
// whoever joins now: it is on and there are still some to give. One wording
// for everything that promises it: the group's page before joining, the QR
// cards of a member and of the store, the store's posters.
const giftRunning = `b.join_gift AND b.status='active' AND (b.total_quota IS NULL OR b.issued_count < b.total_quota)`

// giftOffer is the brand's running gift for a customer (0: not signed in)
// who never got one, when there are still some to give.
func giftOffer(ctx context.Context, q Querier, brandID, customerID int64) (*GiftOffer, error) {
	var g GiftOffer
	err := q.QueryRow(ctx, `SELECT kind, value, threshold, valid_days, currency FROM coupon_batches b
		WHERE brand_id=$1 AND `+giftRunning+`
		  AND NOT EXISTS (SELECT 1 FROM chat_group_gifts x WHERE x.brand_id = b.brand_id AND x.customer_id = $2)`, brandID, customerID).
		Scan(&g.Kind, &g.Value, &g.Threshold, &g.ValidDays, &g.Currency)
	if isNoRows(err) {
		return nil, nil
	}
	return &g, err
}

// giftOffers is giftOffer for someone new, of each of the brands that has
// one running: what the store's QR cards and posters may promise. For
// whoever may open the store's groups, also those who only chat there: the
// gift's settings (GroupGiftOf) are the managers', and the card of someone
// who could not read them left the gift out, while the manager's promised it
// from "on" alone, also once the last one was given (review 21f1e0c
// F10b-10, F10b-17).
func giftOffers(ctx context.Context, q Querier, brands []int64) (map[int64]*GiftOffer, error) {
	out := map[int64]*GiftOffer{}
	err := rowsEach(ctx, q, `SELECT b.brand_id, b.kind, b.value, b.threshold, b.valid_days, b.currency FROM coupon_batches b
		WHERE b.brand_id = ANY($1) AND `+giftRunning, []any{brands}, func(r pgx.Rows) error {
		var id int64
		var g GiftOffer
		if err := r.Scan(&id, &g.Kind, &g.Value, &g.Threshold, &g.ValidDays, &g.Currency); err != nil {
			return err
		}
		out[id] = &g
		return nil
	})
	return out, err
}

// giftGot is the joining gift the customer got from the brand, if any.
func giftGot(ctx context.Context, q Querier, brandID, customerID int64) (*GiftGot, error) {
	var g GiftGot
	err := q.QueryRow(ctx, `SELECT c.id, c.kind, c.value, c.threshold, c.currency, c.expires_at,
			CASE WHEN c.status = 'used' THEN 'used' WHEN c.status = 'void' OR c.expires_at <= now() THEN 'expired' ELSE 'unused' END
		FROM chat_group_gifts x JOIN customer_coupons c ON c.id = x.coupon_id WHERE x.brand_id=$1 AND x.customer_id=$2`, brandID, customerID).
		Scan(&g.CouponID, &g.Kind, &g.Value, &g.Threshold, &g.Currency, &g.ExpiresAt, &g.Status)
	if isNoRows(err) {
		return nil, nil
	}
	return &g, err
}

// giveJoinGift gives the brand's joining gift to a customer joining one of
// its groups, once a lifetime (Q6): moving, leaving and coming back, being
// removed and coming back give nothing more. None left, or none running:
// nothing, and the welcome shows none.
func giveJoinGift(ctx context.Context, tx pgx.Tx, brandID, customerID, groupID int64, from giftFrom) (*GiftGot, error) {
	var batch int64
	err := tx.QueryRow(ctx, `SELECT id FROM coupon_batches WHERE brand_id=$1 AND join_gift AND status='active'`, brandID).Scan(&batch)
	if isNoRows(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var had bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_group_gifts WHERE brand_id=$1 AND customer_id=$2)`, brandID, customerID).
		Scan(&had); err != nil || had {
		return nil, err
	}
	id, err := issueCoupon(ctx, tx, batch, customerID)
	if err != nil || id == 0 {
		return nil, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO chat_group_gifts (brand_id, customer_id, group_id, batch_id, coupon_id, net, device)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, brandID, customerID, groupID, batch, id, from.net(), cutText(from.Device, 64)); err != nil {
		return nil, err
	}
	if err := groupLog(ctx, tx, groupLogIn{GroupID: groupID, CustomerID: customerID, Action: "gift", Detail: map[string]any{"coupon_id": id}}); err != nil {
		return nil, err
	}
	return giftGot(ctx, tx, brandID, customerID)
}

// ---- perks ----

// PollOption is one answer of a poll: words, or one of the brand's goods.
type PollOption struct {
	Text   string `json:"text"`
	ItemID int64  `json:"item_id,omitempty"`
}

// PerkCoupon is the coupon of a group coupon or a rush.
type PerkCoupon struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Value       int64  `json:"value"`
	Threshold   int64  `json:"threshold"`
	ValidDays   int    `json:"valid_days"`
	Total       *int   `json:"total"`
	PerCustomer *int   `json:"per_customer"`
}

// PerkPoll is a poll: it ends Hours after it is sent.
type PerkPoll struct {
	Question string       `json:"question"`
	Options  []PollOption `json:"options"`
	Multi    bool         `json:"multi"`
	Hours    int          `json:"hours"`
}

// GroupPerkIn is a perk the store sends to some of a brand's groups.
type GroupPerkIn struct {
	Kind     string      `json:"kind"` // coupon, rush, poll, relay
	BrandID  int64       `json:"brand_id"`
	GroupIDs []int64     `json:"group_ids"`
	Coupon   *PerkCoupon `json:"coupon,omitempty"`
	// StartsIn: a rush starts this many minutes after it is sent (1 to 1440)
	StartsIn int        `json:"starts_in,omitempty"`
	Poll     *PerkPoll  `json:"poll,omitempty"`
	Relay    *PerkRelay `json:"relay,omitempty"`
	Note     string     `json:"note"`
	// DryRun only says which groups may take it now (§17.3)
	DryRun bool   `json:"dry_run"`
	Key    string `json:"-"`
	Lang   string `json:"lang"`

	// a scheduled send goes to the groups that may take it, and says why not the others
	skipBlocked bool
	scheduleID  int64
}

// PerkCheck is whether one group may take the perk now.
type PerkCheck struct {
	GroupID int64      `json:"group_id"`
	Name    string     `json:"name"`
	OK      bool       `json:"ok"`
	Why     string     `json:"why,omitempty"` // dissolved, closed, paused, auto_paused, quiet, day_limit, polls
	Until   *time.Time `json:"until,omitempty"`
	Left    int        `json:"left"`
}

// GroupPerkOut says what was sent where.
type GroupPerkOut struct {
	PerkID int64       `json:"perk_id"`
	Sent   []int64     `json:"sent"`
	Checks []PerkCheck `json:"checks"`
	Again  bool        `json:"again,omitempty"`
}

// offer: coupons, and a relay selling the store's goods, count toward the
// offers a day (§11.1); a poll does not.
func (in *GroupPerkIn) offer() bool {
	return in.Kind == "coupon" || in.Kind == "rush" || in.Kind == "relay"
}

// coupon: the perk gives coupons of a batch of its own
func (in *GroupPerkIn) coupon() bool { return in.Kind == "coupon" || in.Kind == "rush" }

// clean checks a perk as the store wrote it.
func (a *App) cleanPerk(ctx context.Context, q Querier, branchID int64, in *GroupPerkIn) error {
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > perkNoteMax {
		return ErrValidation(fmt.Sprintf("the words with it are at most %d characters", perkNoteMax))
	}
	if err := a.groupTextOK(ctx, in.Note, perkNoteMax); err != nil {
		return err
	}
	switch in.Kind {
	case "coupon", "rush":
		c := in.Coupon
		if c == nil {
			return ErrValidation("set the coupon")
		}
		c.Name = strings.TrimSpace(c.Name)
		if utf8.RuneCountInString(c.Name) > 30 {
			return ErrValidation("the name is at most 30 characters")
		}
		if c.Name != "" {
			if err := a.groupTextOK(ctx, c.Name, 30); err != nil {
				return err
			}
		}
		r := RepurchaseInput{Kind: c.Kind, Value: c.Value, Threshold: c.Threshold, ValidDays: c.ValidDays}
		if err := r.validate(); err != nil {
			return err
		}
		c.Threshold = r.Threshold
		if c.Total != nil && (*c.Total < 1 || *c.Total > perkTotalMax) {
			return ErrValidation("the number of coupons must be 1 to 100000")
		}
		if c.PerCustomer == nil {
			one := 1
			c.PerCustomer = &one
		}
		if *c.PerCustomer < 1 || *c.PerCustomer > 10 {
			return ErrValidation("each customer may claim 1 to 10")
		}
		in.Poll, in.Relay = nil, nil
		if in.Kind == "rush" {
			if c.Total == nil {
				return ErrValidation("a rush needs the number of coupons")
			}
			if in.StartsIn < 1 || in.StartsIn > perkRushMaxMin {
				return ErrValidation("a rush starts 1 minute to 24 hours after it is sent")
			}
		} else {
			in.StartsIn = 0
		}
	case "poll":
		p := in.Poll
		if p == nil {
			return ErrValidation("set the poll")
		}
		in.Coupon, in.StartsIn, in.Relay = nil, 0, nil
		p.Question = strings.TrimSpace(p.Question)
		if p.Question == "" || utf8.RuneCountInString(p.Question) > perkQuestionMax {
			return ErrValidation(fmt.Sprintf("the question is 1 to %d characters", perkQuestionMax))
		}
		if err := a.groupTextOK(ctx, p.Question, perkQuestionMax); err != nil {
			return err
		}
		if len(p.Options) < perkOptionsMin || len(p.Options) > perkOptionsMax {
			return ErrValidation("a poll has 2 to 6 answers")
		}
		if p.Hours < 1 || p.Hours > perkPollMaxH {
			return ErrValidation("a poll runs 1 hour to 7 days")
		}
		seen := map[string]bool{}
		for i := range p.Options {
			o := &p.Options[i]
			o.Text = strings.TrimSpace(o.Text)
			if o.ItemID != 0 {
				var name string
				err := q.QueryRow(ctx, `SELECT i.name FROM menu_items i LEFT JOIN brands br ON br.id=$3
						LEFT JOIN brand_items bi ON bi.item_id=i.id AND bi.brand_id=br.id
					WHERE i.id=$1 AND i.branch_id=$2 AND NOT i.archived AND i.published
					  AND (NOT br.own_menu OR (bi.item_id IS NOT NULL AND bi.published))`, o.ItemID, branchID, in.BrandID).Scan(&name)
				if isNoRows(err) {
					return ErrValidation("an answer names goods the store does not sell")
				} else if err != nil {
					return err
				}
				if o.Text == "" {
					o.Text = cutText(name, perkOptionMax)
				}
			}
			if o.Text == "" || utf8.RuneCountInString(o.Text) > perkOptionMax {
				return ErrValidation(fmt.Sprintf("each answer is 1 to %d characters", perkOptionMax))
			}
			if seen[o.Text] {
				return ErrValidation("two answers are the same")
			}
			seen[o.Text] = true
			if err := a.groupTextOK(ctx, o.Text, perkOptionMax); err != nil {
				return err
			}
		}
	case "relay":
		if err := a.cleanRelay(ctx, q, branchID, in); err != nil {
			return err
		}
	default:
		return ErrValidation("kind must be coupon, rush, poll or relay")
	}
	in.GroupIDs = uniqIDs(in.GroupIDs)
	if len(in.GroupIDs) == 0 {
		return ErrValidation("choose the groups")
	}
	return nil
}

// perkChecks says which of the groups may take the perk now: open, and with
// room for an offer (coupons) or a poll.
func (a *App) perkChecks(ctx context.Context, q Querier, branchID int64, in *GroupPerkIn, rules GroupRules, now time.Time) ([]PerkCheck, error) {
	out := []PerkCheck{}
	for _, id := range in.GroupIDs {
		g, err := storeGroup(ctx, q, branchID, id, false)
		if err == ErrNotFound {
			return nil, ErrValidation("a group is not the store's")
		} else if err != nil {
			return nil, err
		}
		if g.BrandID != in.BrandID {
			return nil, ErrValidation("the groups must be of one brand")
		}
		c := PerkCheck{GroupID: g.ID, Name: g.Name, OK: true}
		country, err := groupCountryOf(ctx, q, g.Country)
		if err != nil {
			return nil, err
		}
		switch {
		case !g.active():
			c.OK, c.Why = false, "dissolved"
		case country.Mode == "closed":
			c.OK, c.Why = false, "closed"
		case in.offer():
			r, err := a.offerRoom(ctx, q, g, rules, now)
			if err != nil {
				return nil, err
			}
			c.Left = r.Left
			if r.Why != "" {
				c.OK, c.Why, c.Until = false, r.Why, r.Until
			}
		default:
			var running int
			if err := q.QueryRow(ctx, `SELECT count(*) FROM group_perks WHERE kind='poll' AND status='active' AND ends_at > now()
				AND $1 = ANY(group_ids)`, g.ID).Scan(&running); err != nil {
				return nil, err
			}
			c.Left = max(rules.MaxPolls-running, 0)
			if c.Left == 0 {
				c.OK, c.Why = false, "polls"
			}
		}
		out = append(out, c)
	}
	return out, nil
}

func errPerkBlocked(checks []PerkCheck) *Error {
	e := Err(http.StatusConflict, "GROUP_PERK_BLOCKED", "some of the groups cannot take this now")
	e.Details = map[string]any{"checks": checks}
	return e
}

// perkLast is what the lists show of a perk's message.
func perkLast(in *GroupPerkIn) string {
	switch in.Kind {
	case "poll":
		return cutText(in.Poll.Question, 80)
	case "relay":
		return cutText(in.Relay.Title, 80)
	default:
		if in.Note != "" {
			return cutText(in.Note, 80)
		}
		if in.Coupon.Name == "" {
			// the name the coupon gets, not an empty line in the lists (B21-20)
			name, _ := perkCouponName(in.Kind)
			return name
		}
		return in.Coupon.Name
	}
}

// perkCouponName is a group coupon's name when the store gave none.
func perkCouponName(kind string) (string, string) {
	if kind == "rush" {
		return "粉丝群限时抢券", "Fan group flash coupon"
	}
	return "粉丝群专享券", "Fan group coupon"
}

// SendGroupPerk sends a perk to the brand's groups it names (§10.2–10.4).
// Coupons are offers: each group's day must have room, and none at night.
// All the groups must be able to take it, or none is sent and the checks
// say why (a scheduled send goes to those that can).
func (a *App) SendGroupPerk(ctx context.Context, branchID int64, u *User, in GroupPerkIn) (*GroupPerkOut, error) {
	if u == nil {
		return nil, ErrNotFound
	}
	br, err := loadBrand(ctx, a.DB, branchID, in.BrandID)
	if err != nil {
		return nil, err
	}
	in.BrandID = br.ID
	if err := groupMayUse(u, branchID, br.ID); err != nil {
		return nil, err
	}
	if err := a.cleanPerk(ctx, a.DB, branchID, &in); err != nil {
		return nil, err
	}
	rules, err := a.groupRules(ctx)
	if err != nil {
		return nil, err
	}
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	out := &GroupPerkOut{Sent: []int64{}}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if in.Key != "" && !in.DryRun {
			// the same key twice at once: the second waits for the first and
			// answers what it sent, instead of failing on the key (review 58fcf7d L44)
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('group_perk:' || $1::bigint::text || ':' || $2, 0))`,
				branchID, in.Key); err != nil {
				return err
			}
			var id int64
			var gs []int64
			err := tx.QueryRow(ctx, `SELECT id, group_ids FROM group_perks WHERE branch_id=$1 AND client_key=$2`, branchID, in.Key).Scan(&id, &gs)
			if err == nil {
				out.PerkID, out.Sent, out.Again = id, gs, true
				return nil
			}
			if !isNoRows(err) {
				return err
			}
		}
		if err := lockGroups(ctx, tx, in.GroupIDs); err != nil {
			return err
		}
		now := time.Now()
		checks, err := a.perkChecks(ctx, tx, branchID, &in, rules, now)
		if err != nil {
			return err
		}
		out.Checks = checks
		if in.DryRun {
			return nil
		}
		var targets []int64
		for _, c := range checks {
			if c.OK {
				targets = append(targets, c.GroupID)
			}
		}
		if len(targets) == 0 || len(targets) < len(checks) && !in.skipBlocked {
			return errPerkBlocked(checks)
		}
		var batch *int64
		var ends, serveAt *time.Time
		var cap *int
		opts := []byte("[]")
		question, multi, service := "", false, ""
		if in.coupon() {
			c := in.Coupon
			name, nameEn := c.Name, ""
			if name == "" {
				name, nameEn = perkCouponName(in.Kind)
			}
			var starts *time.Time
			if in.Kind == "rush" {
				t := now.Add(time.Duration(in.StartsIn) * time.Minute)
				starts = &t
			}
			var id int64
			if err := tx.QueryRow(ctx, `INSERT INTO coupon_batches (issuer, branch_id, brand_id, kind, source, name, name_en, currency, value,
					threshold, valid_days, total_quota, per_customer, starts_at, order_kinds)
				VALUES ('store',$1,$2,$3,'group',$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING id`, branchID, br.ID, c.Kind, name, nameEn,
				b.Currency, c.Value, c.Threshold, c.ValidDays, c.Total, c.PerCustomer, starts, storeKinds(b, c.Kind)).Scan(&id); err != nil {
				return err
			}
			batch = &id
		} else if r := in.Relay; r != nil {
			// the goods by name, for the list; the menu says what they cost when ordered
			items := make([]PollOption, 0, len(r.Items))
			for _, id := range r.Items {
				var name string
				if err := tx.QueryRow(ctx, `SELECT coalesce(nullif(bi.name, ''), i.name) FROM menu_items i
					LEFT JOIN brand_items bi ON bi.item_id = i.id AND bi.brand_id = $2 WHERE i.id=$1`, id, br.ID).Scan(&name); err != nil {
					return err
				}
				items = append(items, PollOption{Text: cutText(name, perkOptionMax), ItemID: id})
			}
			opts, _ = json.Marshal(items)
			ends, serveAt, question, service, cap = &r.EndsAt, &r.ServeAt, r.Title, r.Service, r.Cap
		} else {
			t := now.Add(time.Duration(in.Poll.Hours) * time.Hour)
			ends, question, multi = &t, in.Poll.Question, in.Poll.Multi
			opts, _ = json.Marshal(in.Poll.Options)
		}
		var perk int64
		if err := tx.QueryRow(ctx, `INSERT INTO group_perks (branch_id, brand_id, kind, batch_id, group_ids, question, options, multi, ends_at,
				client_key, schedule_id, created_by, service, serve_at, cap)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,nullif($11,0),$12,$13,$14,$15) RETURNING id`, branchID, br.ID, in.Kind, batch, targets, question, opts,
			multi, ends, in.Key, in.scheduleID, u.ID, service, serveAt, cap).Scan(&perk); err != nil {
			return err
		}
		out.PerkID, out.Sent = perk, targets
		name, owner, err := staffName(ctx, tx, branchID, u)
		if err != nil {
			return err
		}
		for _, gid := range targets {
			g, err := loadGroup(ctx, tx, gid, false)
			if err != nil {
				return err
			}
			if _, err := a.putPerkMsg(ctx, tx, g, u, name, owner, perk, in.Note, in.offer(), perkLast(&in), in.Lang); err != nil {
				return err
			}
			if err := groupLog(ctx, tx, groupLogIn{GroupID: gid, Action: "perk", By: u.ID, Detail: map[string]any{"perk_id": perk, "kind": in.Kind}}); err != nil {
				return err
			}
		}
		return audit(ctx, tx, branchID, 0, staffActor(u), "group.perk_sent", map[string]any{"perk_id": perk, "kind": in.Kind, "groups": targets})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// putPerkMsg is the message of a perk in one group.
func (a *App) putPerkMsg(ctx context.Context, tx pgx.Tx, g *chatGroup, u *User, name string, owner bool, perk int64, note string,
	offer bool, last, lang string) (int64, error) {
	in := &GroupSendIn{Kind: "perk", Body: note, Lang: lang}
	id, seq, err := a.putGroupMsg(ctx, tx, groupMsgRow{GroupID: g.ID, Author: "staff", UserID: u.ID, StaffName: name, StaffOwner: owner,
		In: in, Status: "published", PerkID: perk, Offer: offer, LastKind: "perk", LastText: last})
	if err != nil {
		return 0, err
	}
	if err := groupStaffPut(ctx, tx, g.ID, seq); err != nil {
		return 0, err
	}
	rules, err := a.groupRules(ctx)
	if err != nil {
		return 0, err
	}
	if err := queueNotify(ctx, tx, g.ID, seq, 0, rules.NotifyGapMinutes); err != nil {
		return 0, err
	}
	return id, groupNotify(ctx, tx, g)
}

// ---- how a perk looks ----

// PollOptionView is an answer as it is shown: Count once the viewer may see the results.
type PollOptionView struct {
	Text   string `json:"text"`
	ItemID int64  `json:"item_id,omitempty"`
	Pic    string `json:"pic,omitempty"`
	Count  *int   `json:"count,omitempty"`
	// a relay's goods: the price on the menu now
	Price    int64  `json:"price,omitempty"`
	Currency string `json:"currency,omitempty"`
}

// PerkView is a perk as whoever opens it sees it now. State: ok, early (a
// rush not started), gone (all claimed), ended.
type PerkView struct {
	ID    int64  `json:"id"`
	Kind  string `json:"kind"`
	State string `json:"state"`
	Slug  string `json:"slug"`
	// coupons
	CouponKind string     `json:"coupon_kind,omitempty"`
	Name       string     `json:"name,omitempty"`
	Value      int64      `json:"value,omitempty"`
	Threshold  int64      `json:"threshold,omitempty"`
	ValidDays  int        `json:"valid_days,omitempty"`
	Currency   string     `json:"currency,omitempty"`
	Total      *int       `json:"total,omitempty"`
	Left       *int       `json:"left,omitempty"`
	StartsAt   *time.Time `json:"starts_at,omitempty"`
	Claimed    bool       `json:"claimed,omitempty"`
	MineID     int64      `json:"mine_id,omitempty"`
	Reminded   bool       `json:"reminded,omitempty"`
	// polls
	Question    string           `json:"question,omitempty"`
	Options     []PollOptionView `json:"options,omitempty"`
	Multi       bool             `json:"multi,omitempty"`
	EndsAt      *time.Time       `json:"ends_at,omitempty"`
	Voted       []int            `json:"voted,omitempty"`
	ChangesLeft int              `json:"changes_left,omitempty"`
	Voters      *int             `json:"voters,omitempty"`
	// relays: the goods are Options (with their prices), the title Question
	Service string      `json:"service,omitempty"`
	ServeAt *time.Time  `json:"serve_at,omitempty"`
	Cap     *int        `json:"cap,omitempty"`
	Taken   int         `json:"taken,omitempty"`
	Lines   []RelayLine `json:"lines,omitempty"`
	More    int         `json:"more,omitempty"` // lines not shown
	Joined  bool        `json:"joined,omitempty"`
	// the store's: how it went
	Claims   int        `json:"claims,omitempty"`
	Used     int        `json:"used,omitempty"`
	Spent    int64      `json:"spent,omitempty"`
	GoneSecs int        `json:"gone_secs,omitempty"`
	Groups   []int64    `json:"groups,omitempty"`
	SentAt   *time.Time `json:"sent_at,omitempty"`
	// a poll's results went to its groups (B21-15)
	ResultSent bool  `json:"result_sent,omitempty"`
	BatchID    int64 `json:"batch_id,omitempty"`
}

type perkRow struct {
	id, branchID, brandID int64
	kind, status          string
	batch                 *int64
	groups                []int64
	question              string
	options               []PollOption
	multi                 bool
	endsAt, goneAt        *time.Time
	createdAt             time.Time
	bt                    CouponBatch
	startsAt              *time.Time
	slug                  string
	// a relay
	service string
	serveAt *time.Time
	cap     *int
	// a poll's results were posted (B21-15)
	resultSent bool
}

func loadPerks(ctx context.Context, q Querier, where string, args ...any) ([]*perkRow, error) {
	rows, err := q.Query(ctx, `SELECT p.id, p.branch_id, p.brand_id, p.kind, p.status, p.batch_id, p.group_ids, p.question, p.options, p.multi,
			p.ends_at, p.gone_at, p.created_at, CASE WHEN br.is_main THEN b.slug ELSE br.slug END, p.service, p.serve_at, p.cap,
			p.result_posted_at IS NOT NULL
		FROM group_perks p JOIN brands br ON br.id = p.brand_id JOIN branches b ON b.id = p.branch_id WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	var out []*perkRow
	for rows.Next() {
		var p perkRow
		var opts []byte
		if err := rows.Scan(&p.id, &p.branchID, &p.brandID, &p.kind, &p.status, &p.batch, &p.groups, &p.question, &opts, &p.multi,
			&p.endsAt, &p.goneAt, &p.createdAt, &p.slug, &p.service, &p.serveAt, &p.cap, &p.resultSent); err != nil {
			rows.Close()
			return nil, err
		}
		_ = json.Unmarshal(opts, &p.options)
		out = append(out, &p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, p := range out {
		if p.batch == nil {
			continue
		}
		if err := q.QueryRow(ctx, `SELECT `+batchCols+`, starts_at FROM coupon_batches WHERE id=$1`, *p.batch).
			Scan(append(p.bt.scan(), &p.startsAt)...); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// perkViews shows perks to a member (r.CustomerID), the store or the platform.
func (a *App) perkViews(ctx context.Context, r groupReader, ids []int64) (map[int64]*PerkView, error) {
	out := map[int64]*PerkView{}
	ids = uniqIDs(ids)
	if len(ids) == 0 {
		return out, nil
	}
	ps, err := loadPerks(ctx, a.DB, `p.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	for _, p := range ps {
		v := &PerkView{ID: p.id, Kind: p.kind, State: "ok", Slug: p.slug}
		if r.staffSide() {
			v.Groups, v.SentAt, v.ResultSent = p.groups, &p.createdAt, p.resultSent
		}
		if p.batch != nil {
			bt := &p.bt
			v.CouponKind, v.Name, v.Value, v.Threshold, v.ValidDays, v.Currency = bt.Kind, pickName("", bt.Name), bt.Value, bt.Threshold, bt.ValidDays, bt.Currency
			if r.Lang != "" && r.Lang != "zh" && r.Lang != "zh-Hant" && bt.NameEn != "" {
				v.Name = bt.NameEn
			}
			v.Total, v.StartsAt = bt.TotalQuota, p.startsAt
			if bt.TotalQuota != nil {
				left := max(*bt.TotalQuota-bt.IssuedCount, 0)
				v.Left = &left
			}
			switch {
			case p.status == "ended" || bt.Status != "active":
				v.State = "ended"
			case p.startsAt != nil && p.startsAt.After(now):
				v.State = "early"
			case v.Left != nil && *v.Left == 0:
				v.State = "gone"
			}
			if r.CustomerID != 0 {
				err := a.DB.QueryRow(ctx, `SELECT id FROM customer_coupons WHERE batch_id=$1 AND customer_id=$2 ORDER BY id DESC LIMIT 1`,
					bt.ID, r.CustomerID).Scan(&v.MineID)
				if err != nil && !isNoRows(err) {
					return nil, err
				}
				v.Claimed = v.MineID != 0
				if p.kind == "rush" {
					if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM group_perk_reminders WHERE perk_id=$1 AND customer_id=$2)`,
						p.id, r.CustomerID).Scan(&v.Reminded); err != nil {
						return nil, err
					}
				}
			}
			if r.staffSide() {
				v.Claims, v.BatchID = bt.IssuedCount, bt.ID
				if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE c.status='used'), COALESCE(sum(d.amount) FILTER (WHERE c.status='used'), 0)
					FROM customer_coupons c `+couponUseJoin+` WHERE c.batch_id=$1`, bt.ID).Scan(&v.Used, &v.Spent); err != nil {
					return nil, err
				}
				if p.goneAt != nil {
					from := p.createdAt
					if p.startsAt != nil {
						from = *p.startsAt
					}
					v.GoneSecs = max(int(p.goneAt.Sub(from).Seconds()), 1)
				}
			}
		} else if p.kind == "relay" {
			if err := a.relayView(ctx, r, p, v, now); err != nil {
				return nil, err
			}
		} else {
			v.Question, v.Multi, v.EndsAt = p.question, p.multi, p.endsAt
			if p.status == "ended" || p.endsAt != nil && !p.endsAt.After(now) {
				v.State = "ended"
			}
			var items []CardRef
			for _, o := range p.options {
				v.Options = append(v.Options, PollOptionView{Text: o.Text, ItemID: o.ItemID})
				if o.ItemID != 0 {
					items = append(items, CardRef{K: "item", ID: o.ItemID, B: p.brandID})
				}
			}
			if len(items) > 0 {
				cs, err := a.cardViewsAll(ctx, CardViewer{Kind: "store", BranchID: p.branchID}, items, r.Lang)
				if err != nil {
					return nil, err
				}
				for i := range v.Options {
					for _, c := range cs {
						if c.ID == v.Options[i].ItemID {
							v.Options[i].Pic = c.Pic
						}
					}
				}
			}
			see := r.staffSide() || v.State == "ended"
			if r.CustomerID != 0 {
				var changes int
				err := a.DB.QueryRow(ctx, `SELECT choices, changes FROM group_poll_votes WHERE perk_id=$1 AND customer_id=$2`, p.id, r.CustomerID).
					Scan(&v.Voted, &changes)
				if err != nil && !isNoRows(err) {
					return nil, err
				}
				if v.Voted != nil {
					see = true
					if v.State == "ok" {
						v.ChangesLeft = max(1-changes, 0)
					}
				}
			}
			if see {
				counts := make([]int, len(v.Options))
				rows, err := a.DB.Query(ctx, `SELECT c, count(*) FROM group_poll_votes, unnest(choices) AS c WHERE perk_id=$1 GROUP BY c`, p.id)
				if err != nil {
					return nil, err
				}
				for rows.Next() {
					var c, n int
					if err := rows.Scan(&c, &n); err != nil {
						rows.Close()
						return nil, err
					}
					if c >= 0 && c < len(counts) {
						counts[c] = n
					}
				}
				rows.Close()
				if err := rows.Err(); err != nil {
					return nil, err
				}
				for i := range v.Options {
					n := counts[i]
					v.Options[i].Count = &n
				}
				var voters int
				if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM group_poll_votes WHERE perk_id=$1`, p.id).Scan(&voters); err != nil {
					return nil, err
				}
				v.Voters = &voters
			}
		}
		out[p.id] = v
	}
	return out, nil
}

// ---- a member's side ----

// perkFor reads a perk for a member: one sent to a group they are in now.
func perkFor(ctx context.Context, q Querier, customerID, perkID int64, lock bool) (*perkRow, error) {
	cond := `p.id=$1`
	if lock {
		// Lock before reading (B21-10): a poll closed or ended by another
		// request while this one waited is read as it is now.
		if _, err := q.Exec(ctx, `SELECT 1 FROM group_perks WHERE id=$1 FOR UPDATE`, perkID); err != nil {
			return nil, err
		}
	}
	ps, err := loadPerks(ctx, q, cond, perkID)
	if err != nil {
		return nil, err
	}
	if len(ps) == 0 {
		return nil, ErrNotFound
	}
	var in bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_group_members m JOIN chat_groups g ON g.id = m.group_id
		WHERE m.customer_id=$1 AND m.left_at IS NULL AND g.status='active' AND m.group_id = ANY($2))`, customerID, ps[0].groups).Scan(&in); err != nil {
		return nil, err
	}
	if !in {
		return nil, Err(http.StatusForbidden, "GROUP_PERK_MEMBERS", "only the group's members can take part")
	}
	return ps[0], nil
}

// ClaimGroupPerk gives a member a coupon of a group coupon or a rush (§10.2,
// §10.3): only while they are in one of its groups (Q7), not before a rush
// starts, by issueCoupon like every store coupon.
func (a *App) ClaimGroupPerk(ctx context.Context, customerID, perkID int64) (*CustomerCoupon, error) {
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		p, err := perkFor(ctx, tx, customerID, perkID, false)
		if err != nil {
			return err
		}
		if p.batch == nil {
			return ErrNotFound
		}
		if p.startsAt != nil && p.startsAt.After(time.Now()) {
			e := Err(http.StatusConflict, "RUSH_NOT_STARTED", "the rush has not started")
			e.Details = map[string]any{"starts_at": p.startsAt}
			return e
		}
		if p.status != "active" {
			return Err(http.StatusConflict, "COUPON_UNAVAILABLE", "this coupon is no longer available to you")
		}
		id, err = issueCoupon(ctx, tx, *p.batch, customerID)
		if err != nil {
			return err
		}
		if id == 0 {
			return Err(http.StatusConflict, "COUPON_UNAVAILABLE", "this coupon is no longer available to you")
		}
		_, err = tx.Exec(ctx, `UPDATE group_perks SET gone_at=now() WHERE id=$1 AND gone_at IS NULL
			AND EXISTS (SELECT 1 FROM coupon_batches WHERE id=$2 AND total_quota IS NOT NULL AND issued_count >= total_quota)`, perkID, *p.batch)
		return err
	})
	if err != nil {
		return nil, err
	}
	cs, err := queryCoupons(ctx, a.DB, `c.id=$1`, id)
	if err != nil || len(cs) == 0 {
		return nil, err
	}
	return &cs[0], nil
}

// RemindGroupPerk is "提醒我" on a rush not started yet: on or off.
func (a *App) RemindGroupPerk(ctx context.Context, customerID, perkID int64, on bool) error {
	p, err := perkFor(ctx, a.DB, customerID, perkID, false)
	if err != nil {
		return err
	}
	if p.kind != "rush" || p.startsAt == nil || !p.startsAt.After(time.Now()) {
		return ErrInvalidState("the rush has started")
	}
	if on {
		_, err = a.DB.Exec(ctx, `INSERT INTO group_perk_reminders (perk_id, customer_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, perkID, customerID)
	} else {
		_, err = a.DB.Exec(ctx, `DELETE FROM group_perk_reminders WHERE perk_id=$1 AND customer_id=$2`, perkID, customerID)
	}
	return err
}

// VoteGroupPoll is a member's vote (§10.4): once, and changed once before
// the poll ends. Nobody sees who voted for what (Q10).
func (a *App) VoteGroupPoll(ctx context.Context, customerID, perkID int64, choices []int, lang string) (*PerkView, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		p, err := perkFor(ctx, tx, customerID, perkID, true)
		if err != nil {
			return err
		}
		if p.kind != "poll" {
			return ErrNotFound
		}
		if p.status != "active" || p.endsAt == nil || !p.endsAt.After(time.Now()) {
			return Err(http.StatusConflict, "POLL_ENDED", "the poll has ended")
		}
		choices = slices.Compact(slices.Sorted(slices.Values(choices)))
		if len(choices) == 0 || !p.multi && len(choices) != 1 {
			return ErrValidation("choose one answer")
		}
		for _, c := range choices {
			if c < 0 || c >= len(p.options) {
				return ErrValidation("no such answer")
			}
		}
		var had []int
		var changes int
		err = tx.QueryRow(ctx, `SELECT choices, changes FROM group_poll_votes WHERE perk_id=$1 AND customer_id=$2 FOR UPDATE`, perkID, customerID).
			Scan(&had, &changes)
		switch {
		case isNoRows(err):
			_, err = tx.Exec(ctx, `INSERT INTO group_poll_votes (perk_id, customer_id, choices) VALUES ($1,$2,$3)`, perkID, customerID, choices)
			return err
		case err != nil:
			return err
		case slices.Equal(had, choices):
			return nil
		case changes >= 1:
			return Err(http.StatusConflict, "POLL_CHANGED", "a vote can be changed once")
		}
		_, err = tx.Exec(ctx, `UPDATE group_poll_votes SET choices=$3, changes=changes+1, at=now() WHERE perk_id=$1 AND customer_id=$2`,
			perkID, customerID, choices)
		return err
	})
	if err != nil {
		return nil, err
	}
	vs, err := a.perkViews(ctx, groupReader{CustomerID: customerID, Lang: lang}, []int64{perkID})
	if err != nil {
		return nil, err
	}
	return vs[perkID], nil
}

// GroupPerks are perks as a member sees them now: the page asks again while
// a rush runs, so that what is left counts down (§8.3).
func (a *App) GroupPerks(ctx context.Context, customerID int64, ids []int64, lang string) ([]PerkView, error) {
	if len(ids) > 20 {
		ids = ids[:20]
	}
	rows, err := a.DB.Query(ctx, `SELECT p.id FROM group_perks p WHERE p.id = ANY($1) AND EXISTS (SELECT 1 FROM chat_group_members m
		WHERE m.customer_id=$2 AND m.left_at IS NULL AND m.group_id = ANY(p.group_ids))`, ids, customerID)
	if err != nil {
		return nil, err
	}
	mine, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	vs, err := a.perkViews(ctx, groupReader{CustomerID: customerID, Lang: lang}, mine)
	if err != nil {
		return nil, err
	}
	out := []PerkView{}
	for _, id := range mine {
		if v := vs[id]; v != nil {
			out = append(out, *v)
		}
	}
	return out, nil
}

// TapGroupMsg notes that a member opened a card or a perk of a message
// (§9.6): an order of theirs at the brand within a day is one the group brought.
func (a *App) TapGroupMsg(ctx context.Context, customerID, groupID, seq int64) error {
	_, err := a.DB.Exec(ctx, `INSERT INTO chat_group_taps (msg_id, customer_id, group_id)
		SELECT x.id, $2, $1 FROM chat_group_messages x JOIN chat_group_members m ON m.group_id = x.group_id AND m.customer_id = $2 AND m.left_at IS NULL
		WHERE x.group_id=$1 AND x.seq=$3 AND x.kind IN ('cards', 'perk') AND x.status = 'published'
		ON CONFLICT DO NOTHING`, groupID, customerID, seq)
	return err
}

// ---- the store's side ----

// StoreGroupPerks lists the brand's perks with how they went (§9.3 福利).
func (a *App) StoreGroupPerks(ctx context.Context, branchID int64, u *User, brandID int64, lang string) ([]PerkView, error) {
	br, err := loadBrand(ctx, a.DB, branchID, brandID)
	if err != nil {
		return nil, err
	}
	if err := groupMayUse(u, branchID, br.ID); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT id FROM group_perks WHERE branch_id=$1 AND brand_id=$2 ORDER BY id DESC LIMIT 100`, branchID, br.ID)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	vs, err := a.perkViews(ctx, groupReader{BranchID: branchID, Lang: lang}, ids)
	if err != nil {
		return nil, err
	}
	out := []PerkView{}
	for _, id := range ids {
		if v := vs[id]; v != nil {
			out = append(out, *v)
		}
	}
	return out, nil
}

// storePerk reads one of the store's perks for a member of staff.
func (a *App) storePerk(ctx context.Context, q Querier, branchID int64, u *User, perkID int64) (*perkRow, error) {
	ps, err := loadPerks(ctx, q, `p.id=$1 AND p.branch_id=$2`, perkID, branchID)
	if err != nil {
		return nil, err
	}
	if len(ps) == 0 {
		return nil, ErrNotFound
	}
	if err := groupMayUse(u, branchID, ps[0].brandID); err != nil {
		return nil, err
	}
	return ps[0], nil
}

// EndGroupPerk ends a perk early: a coupon's batch ends (coupons claimed stay
// usable), a poll closes and shows its results.
func (a *App) EndGroupPerk(ctx context.Context, branchID int64, u *User, perkID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		p, err := a.storePerk(ctx, tx, branchID, u, perkID)
		if err != nil {
			return err
		}
		if p.status == "ended" {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE group_perks SET status='ended', ends_at = CASE WHEN kind IN ('poll', 'relay') THEN least(ends_at, now()) ELSE ends_at END
			WHERE id=$1`, perkID); err != nil {
			return err
		}
		if p.batch != nil {
			if _, err := tx.Exec(ctx, `UPDATE coupon_batches SET status='ended', updated_at=now() WHERE id=$1`, *p.batch); err != nil {
				return err
			}
		}
		for _, gid := range p.groups {
			if err := groupLog(ctx, tx, groupLogIn{GroupID: gid, Action: "perk_end", By: u.ID, Detail: map[string]any{"perk_id": perkID}}); err != nil {
				return err
			}
			if err := notify(ctx, tx, Event{GroupID: gid, GroupBranch: branchID}); err != nil {
				return err
			}
		}
		return audit(ctx, tx, branchID, 0, staffActor(u), "group.perk_ended", map[string]any{"perk_id": perkID})
	})
}

// PostPollResult sends the poll's card again once it ended: everyone sees
// the results on it (§10.4). It is no offer.
func (a *App) PostPollResult(ctx context.Context, branchID int64, u *User, perkID int64, lang string) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		p, err := a.storePerk(ctx, tx, branchID, u, perkID)
		if err != nil {
			return err
		}
		if p.kind != "poll" || p.status == "active" && p.endsAt != nil && p.endsAt.After(time.Now()) {
			return ErrInvalidState("the poll has not ended")
		}
		// once (review 5b80f72 B21-15): a double tap or a retry does not post it again
		tag, err := tx.Exec(ctx, `UPDATE group_perks SET result_posted_at=now() WHERE id=$1 AND result_posted_at IS NULL`, perkID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return Err(http.StatusConflict, "POLL_RESULT_SENT", "the results were sent already")
		}
		name, owner, err := staffName(ctx, tx, branchID, u)
		if err != nil {
			return err
		}
		for _, gid := range p.groups {
			g, err := loadGroup(ctx, tx, gid, false)
			if err != nil {
				return err
			}
			if !g.active() {
				continue
			}
			if _, err := a.putPerkMsg(ctx, tx, g, u, name, owner, perkID, a.sysTextIn(ctx, tx, lang, "sys.grp.poll_result"), false, cutText(p.question, 80), lang); err != nil {
				return err
			}
		}
		return nil
	})
}

// ---- the clock (worker): rush reminders and starts, polls ending ----

// RunGroupPerkClock tells those who asked a minute before a rush starts,
// marks the rush started in their lists, and closes polls that ended.
func (a *App) RunGroupPerkClock(ctx context.Context) (int, error) {
	n := 0
	// a minute before: one push to each who asked (Q8)
	rows, err := a.DB.Query(ctx, `UPDATE group_perks p SET reminded_at=now() FROM coupon_batches b
		WHERE b.id = p.batch_id AND p.kind='rush' AND p.reminded_at IS NULL AND p.status='active' AND b.starts_at <= now() + $1::interval
		RETURNING p.id, p.group_ids`, fmt.Sprintf("%d seconds", int(rushRemindBefore.Seconds())))
	if err != nil {
		return n, err
	}
	type due struct {
		id     int64
		groups []int64
	}
	soon, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (due, error) {
		var d due
		return d, r.Scan(&d.id, &d.groups)
	})
	if err != nil {
		return n, err
	}
	for _, d := range soon {
		rows, err := a.DB.Query(ctx, `SELECT r.customer_id, m.group_id FROM group_perk_reminders r
			JOIN chat_group_members m ON m.customer_id = r.customer_id AND m.left_at IS NULL AND m.group_id = ANY($2)
			WHERE r.perk_id=$1`, d.id, d.groups)
		if err != nil {
			return n, err
		}
		type to struct{ customer, group int64 }
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (to, error) {
			var t to
			return t, r.Scan(&t.customer, &t.group)
		})
		if err != nil {
			return n, err
		}
		for _, t := range list {
			if err := a.pushCustomer(ctx, t.customer, PushMessage{BodyKey: "sys.push.grp.rush_soon", TitleKey: "sys.push.grp.new",
				Tag: fmt.Sprintf("grp-rush-%d", d.id), URL: fmt.Sprintf("/groups/%d", t.group)}); err != nil {
				log.Printf("groups: rush reminder to customer %d: %v", t.customer, err)
			}
			n++
		}
	}
	// started: red in the lists of those who asked, and the cards turn on the pages
	rows, err = a.DB.Query(ctx, `UPDATE group_perks p SET started_at=now() FROM coupon_batches b
		WHERE b.id = p.batch_id AND p.kind='rush' AND p.started_at IS NULL AND p.status='active' AND b.starts_at <= now() RETURNING p.id, p.group_ids, p.branch_id`)
	if err != nil {
		return n, err
	}
	type started struct {
		id, branch int64
		groups     []int64
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (started, error) {
		var s started
		return s, r.Scan(&s.id, &s.groups, &s.branch)
	})
	if err != nil {
		return n, err
	}
	for _, s := range list {
		if _, err := a.DB.Exec(ctx, `UPDATE chat_group_members m SET rush_at=now() FROM group_perk_reminders r
			WHERE r.perk_id=$1 AND r.customer_id = m.customer_id AND m.left_at IS NULL AND m.group_id = ANY($2)`, s.id, s.groups); err != nil {
			return n, err
		}
		for _, g := range s.groups {
			if err := notify(ctx, a.DB, Event{GroupID: g, GroupBranch: s.branch}); err != nil {
				return n, err
			}
		}
		n++
	}
	// polls and relays past their end
	rows, err = a.DB.Query(ctx, `UPDATE group_perks SET status='ended' WHERE kind IN ('poll', 'relay') AND status='active' AND ends_at <= now()
		RETURNING group_ids, branch_id`)
	if err != nil {
		return n, err
	}
	ended, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (started, error) {
		var s started
		return s, r.Scan(&s.groups, &s.branch)
	})
	if err != nil {
		return n, err
	}
	for _, s := range ended {
		for _, g := range s.groups {
			if err := notify(ctx, a.DB, Event{GroupID: g, GroupBranch: s.branch}); err != nil {
				return n, err
			}
		}
		n++
	}
	return n, nil
}

// ---- the brake (§11.5) ----

// GroupBrake stops a group's offers for a while when, in the last days,
// more than a share of it (and at least a few people) left it or reported
// it. The share is of the group as it was at the start: its members now
// and those who left since. Only what happened after its last pause counts.
func (a *App) GroupBrake(ctx context.Context) (int, error) {
	rules, err := a.groupRules(ctx)
	if err != nil {
		return 0, err
	}
	rows, err := a.DB.Query(ctx, `WITH g AS (
			SELECT g.id, g.branch_id, g.members, greatest(now() - make_interval(days => $1),
				coalesce((SELECT max(l.at) FROM chat_group_log l WHERE l.group_id = g.id AND l.action IN ('brake', 'pause', 'unpause')), '-infinity')) AS since
			FROM chat_groups g WHERE g.kind = 'fan' AND g.status = 'active' AND (g.offers_paused_until IS NULL OR g.offers_paused_until < now()))
		SELECT g.id, g.branch_id, g.members,
			(SELECT count(DISTINCT l.customer_id) FROM chat_group_log l WHERE l.group_id = g.id AND l.action = 'leave' AND l.at > g.since),
			(SELECT count(DISTINCT x.who) FROM (
				SELECT l.customer_id AS who FROM chat_group_log l WHERE l.group_id = g.id AND l.action = 'leave' AND l.at > g.since
				UNION SELECT r.customer_id FROM content_reports r WHERE r.target_kind = 'group' AND r.target_id = g.id AND r.created_at > g.since
					AND r.customer_id IS NOT NULL) x)
		FROM g`, rules.BrakeDays)
	if err != nil {
		return 0, err
	}
	type cand struct {
		id, branch          int64
		members, left, said int
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (cand, error) {
		var c cand
		return c, r.Scan(&c.id, &c.branch, &c.members, &c.left, &c.said)
	})
	if err != nil {
		return 0, err
	}
	n := 0
	for _, c := range list {
		size := c.members + c.left
		if c.said < rules.BrakeMin || c.said*100 <= rules.BrakePct*size {
			continue
		}
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			note := fmt.Sprintf("%d 天内 %d 人退群或举报（群里原有 %d 人）", rules.BrakeDays, c.said, size)
			tag, err := tx.Exec(ctx, `UPDATE chat_groups SET offers_paused_until = now() + make_interval(days => $2), paused_by='auto', paused_note=$3
				WHERE id=$1 AND (offers_paused_until IS NULL OR offers_paused_until < now())`, c.id, rules.BrakeDays, note)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			if err := groupLog(ctx, tx, groupLogIn{GroupID: c.id, Action: "brake", Detail: map[string]any{"said": c.said, "size": size}}); err != nil {
				return err
			}
			n++
			return notify(ctx, tx, Event{GroupID: c.id, GroupBranch: c.branch})
		})
		if err != nil {
			return n, err
		}
	}
	return n, nil
}
