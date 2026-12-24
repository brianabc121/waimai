package app

// Running the groups (docs/CUSTOMER_GROUP_DESIGN.md §12.5, §16): the group
// code under the receipt, and the platform's look at joining gifts taken by
// many new accounts from one network or one browser.

import (
	"context"
	"net"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// giftFrom is where a joining gift was asked from.
type giftFrom struct {
	IP     string
	Device string
}

// net is the network of the address: an IPv4 /24 or an IPv6 /48, never the
// address itself.
func (f giftFrom) net() string {
	ip := net.ParseIP(strings.TrimSpace(f.IP))
	if ip == nil {
		return ""
	}
	if v4 := ip.To4(); v4 != nil {
		return v4.Mask(net.CIDRMask(24, 32)).String() + "/24"
	}
	return ip.Mask(net.CIDRMask(48, 128)).String() + "/48"
}

// ---- the receipt's group code (§16) ----

// SetGroupReceipt turns the brand's group code under its receipts on or off.
func (a *App) SetGroupReceipt(ctx context.Context, branchID int64, u *User, brandID int64, on bool) error {
	br, err := loadBrand(ctx, a.DB, branchID, brandID)
	if err != nil {
		return err
	}
	if err := groupMayUse(u, branchID, br.ID); err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE brands SET group_receipt_qr=$2 WHERE id=$1`, br.ID, on); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, staffActor(u), "group.receipt_qr", map[string]any{"brand_id": br.ID, "on": on})
	})
}

// GroupReceiptCode is what a receipt prints under the order: the brand's
// code and its joining gift.
type GroupReceiptCode struct {
	Code  string     `json:"code,omitempty"`
	Brand string     `json:"brand,omitempty"`
	Gift  *GiftOffer `json:"gift,omitempty"`
}

// GroupReceipt is the brand's group code for its receipts: nothing when the
// store turned it off, or the brand has no open group or no code.
func (a *App) GroupReceipt(ctx context.Context, branchID, brandID int64) (*GroupReceiptCode, error) {
	out := &GroupReceiptCode{}
	br, err := loadBrand(ctx, a.DB, branchID, brandID)
	if err != nil {
		return nil, err
	}
	var on, open bool
	if err := a.DB.QueryRow(ctx, `SELECT group_receipt_qr, EXISTS (SELECT 1 FROM chat_groups g WHERE g.brand_id = $1 AND g.status = 'active' AND g.meetup_id IS NULL),
			coalesce((SELECT code FROM group_codes WHERE brand_id = $1 AND group_id IS NULL), '')
		FROM brands WHERE id=$1`, br.ID).Scan(&on, &open, &out.Code); err != nil {
		return nil, err
	}
	if !on || !open || out.Code == "" {
		return &GroupReceiptCode{}, nil
	}
	out.Brand = br.Name
	if out.Gift, err = giftOffer(ctx, a.DB, br.ID, 0); err != nil {
		return nil, err
	}
	return out, nil
}

// ---- joining gifts taken by many new accounts at once (§12.5) ----

const (
	// giftAlertNet: this many gifts to new accounts from one network in an hour
	giftAlertNet = 5
	// giftAlertDevice: this many from one browser in a day
	giftAlertDevice = 3
	// giftAlertNewDays: an account this young is new
	giftAlertNewDays = 7
)

// GiftAlert is a burst of joining gifts to new accounts from one network or
// one browser. Nothing is done by itself: the platform looks and decides.
type GiftAlert struct {
	Kind   string    `json:"kind"` // net, device
	Key    string    `json:"key"`
	From   time.Time `json:"from"`
	To     time.Time `json:"to"`
	Gifts  int       `json:"gifts"`
	Stores []string  `json:"stores"`
	// the accounts: the last four digits of the phone, when each was made
	Accounts []GiftAlertAccount `json:"accounts"`
	Groups   []int64            `json:"groups"`
}

// GiftAlertAccount is one of the accounts of an alert.
type GiftAlertAccount struct {
	ID      int64     `json:"id"`
	Phone   string    `json:"phone"`
	Created time.Time `json:"created"`
	GiftAt  time.Time `json:"gift_at"`
}

// GroupGiftAlerts lists the bursts of the last days, the newest first.
func (a *App) GroupGiftAlerts(ctx context.Context, days int) ([]GiftAlert, error) {
	if days < 1 || days > 30 {
		days = 7
	}
	out := []GiftAlert{}
	for _, k := range []struct {
		kind, col, bucket string
		min               int
	}{{"net", "net", "hour", giftAlertNet}, {"device", "device", "day", giftAlertDevice}} {
		rows, err := a.DB.Query(ctx, `WITH fresh AS (
				SELECT g.*, c.phone, c.created_at AS made FROM chat_group_gifts g JOIN customers c ON c.id = g.customer_id
				WHERE g.at > now() - make_interval(days => $1) AND g.`+k.col+` <> ''
				  AND c.created_at > g.at - make_interval(days => $3)),
			bursts AS (
				SELECT `+k.col+` AS key, date_trunc('`+k.bucket+`', at) AS slot FROM fresh
				GROUP BY 1, 2 HAVING count(*) >= $2)
			SELECT x.key, x.slot, f.customer_id, right(f.phone, 4), f.made, f.at, coalesce(f.group_id, 0),
				coalesce((SELECT b.name || CASE WHEN br.is_main THEN '' ELSE ' · ' || br.name END
					FROM brands br JOIN branches b ON b.id = br.branch_id WHERE br.id = f.brand_id), '')
			FROM bursts x JOIN fresh f ON f.`+k.col+` = x.key AND date_trunc('`+k.bucket+`', f.at) = x.slot
			ORDER BY x.slot DESC, x.key, f.at`, days, k.min, giftAlertNewDays)
		if err != nil {
			return nil, err
		}
		var cur *GiftAlert
		curKey := ""
		for rows.Next() {
			var key, phone, store string
			var slot, made, at time.Time
			var cust, group int64
			if err := rows.Scan(&key, &slot, &cust, &phone, &made, &at, &group, &store); err != nil {
				rows.Close()
				return nil, err
			}
			if cur == nil || curKey != key || !cur.From.Equal(slot) {
				out = append(out, GiftAlert{Kind: k.kind, Key: key, From: slot, To: at})
				cur, curKey = &out[len(out)-1], key
				if k.kind == "device" {
					// the browser's mark is shown shortened: enough to tell two apart
					cur.Key = firstRunes(key, 8) + "…"
				}
			}
			cur.Gifts++
			if at.After(cur.To) {
				cur.To = at
			}
			cur.Accounts = append(cur.Accounts, GiftAlertAccount{ID: cust, Phone: "*" + phone, Created: made, GiftAt: at})
			if store != "" && !slices.Contains(cur.Stores, store) {
				cur.Stores = append(cur.Stores, store)
			}
			if group != 0 && !slices.Contains(cur.Groups, group) {
				cur.Groups = append(cur.Groups, group)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].To.After(out[j].To) })
	return out, nil
}
