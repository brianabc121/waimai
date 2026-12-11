package app

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// 让员工去买 (docs/INVENTORY_DESIGN.md §9.2, §9.7): what the market has to
// be bought for is sent to one of the staff as a purchase written for them
// to send (what, about how much, where). The purchase stays the person's
// own: they send it from the workbench and it goes the way of every
// purchase (who approves, money first or claimed back); a manager may not
// write one for someone (receipts come from the person, staff request §6.6).

// BuyPerson is someone of the store who may be sent to buy.
type BuyPerson struct {
	UserID int64  `json:"user_id"`
	Name   string `json:"name"`
	Role   string `json:"role"`
}

// BuyAskInput is what to buy, about how much it costs (cents), where.
type BuyAskInput struct {
	UserID int64  `json:"user_id"`
	Title  string `json:"title"`
	Amount int64  `json:"amount"`
	Vendor string `json:"vendor"`
}

var errBuyPerson = Err(http.StatusConflict, "BUY_PERSON", "send someone of the store's staff (not the owner)")

// BuyPeople are the store's staff who may be sent to buy: everyone but the
// owners.
func (a *App) BuyPeople(ctx context.Context, branchID int64) ([]BuyPerson, error) {
	out := []BuyPerson{}
	err := rowsEach(ctx, a.DB, `SELECT u.id, u.display_name, r.role FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id = $1 AND r.role <> 'owner' AND u.active AND u.deleted_at IS NULL ORDER BY r.role, u.display_name, u.id`,
		[]any{branchID}, func(r pgx.Rows) error {
			var p BuyPerson
			if err := r.Scan(&p.UserID, &p.Name, &p.Role); err != nil {
				return err
			}
			out = append(out, p)
			return nil
		})
	return out, err
}

// AskToBuy sends the person a purchase written for them to send: a push
// that opens the workbench's purchase form filled in.
func (a *App) AskToBuy(ctx context.Context, u *User, branchID int64, in BuyAskInput) error {
	in.Title, in.Vendor = strings.TrimSpace(in.Title), strings.TrimSpace(in.Vendor)
	if in.Title == "" || utf8.RuneCountInString(in.Title) > rqTitleMax || utf8.RuneCountInString(in.Vendor) > 60 ||
		in.Amount < 0 || in.Amount > moneyMax {
		return ErrValidation("say what to buy (up to 60 characters) and about how much")
	}
	role, err := roleOf(ctx, a.DB, branchID, in.UserID)
	if err != nil {
		return err
	}
	if role == "" || role == "owner" {
		return errBuyPerson
	}
	q := url.Values{"tab": {"me"}, "buy": {"1"}, "title": {in.Title}, "vendor": {in.Vendor}}
	if in.Amount > 0 {
		q.Set("amount", fmt.Sprint(in.Amount))
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		return enqueue(ctx, tx, "push", pushJob{UserID: in.UserID, Message: PushMessage{TitleKey: "sys.push.kc.buy",
			BodyKey: "sys.push.kc.buy_body", Args: []string{"name", u.DisplayName, "what", in.Title},
			Tag: fmt.Sprintf("stock-buy-%d", branchID), URL: "/work?" + q.Encode()}})
	})
}

// StaffPurchase is an approved staff purchase (CG-) whose goods are not
// taken in yet (一并入库, §9.7): no amount, it is the person's money.
type StaffPurchase struct {
	ID     int64     `json:"id"`
	No     string    `json:"no"`
	Title  string    `json:"title"`
	Vendor string    `json:"vendor"`
	Name   string    `json:"name"`
	At     time.Time `json:"at"`
}

// StaffPurchases lists the store's approved purchases of the last 60 days
// not taken in; on the workbench only one's own.
func (a *App) StaffPurchases(ctx context.Context, u *User, branchID int64) ([]StaffPurchase, error) {
	mine := int64(0)
	if u != nil && u.Entry == EntryWork {
		mine = u.ID
	}
	out := []StaffPurchase{}
	err := rowsEach(ctx, a.DB, `SELECT r.id, r.no, r.title, COALESCE(r.detail->'purchase'->>'vendor', ''), COALESCE(u.display_name, ''), r.submitted_at
		FROM staff_requests r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id = $1 AND r.kind = 'purchase' AND r.status = 'approved' AND r.submitted_at > now() - interval '60 days'
		  AND ($2::bigint = 0 OR r.user_id = $2)
		  AND NOT EXISTS (SELECT 1 FROM stock_docs d WHERE d.staff_request_id = r.id AND d.status = 'posted')
		ORDER BY r.submitted_at DESC LIMIT 50`, []any{branchID, mine}, func(r pgx.Rows) error {
		var p StaffPurchase
		var no int
		if err := r.Scan(&p.ID, &no, &p.Title, &p.Vendor, &p.Name, &p.At); err != nil {
			return err
		}
		p.No = requestNo("purchase", no)
		out = append(out, p)
		return nil
	})
	return out, err
}
