package app

// The platform looking at conversations it is not part of
// (docs/SECURITY_DESIGN.md SEC-8): it says why each time, and who, when,
// which and why are kept for a year on the "查看记录" page. An account that
// opens more than 50 conversations in an hour sets off an alert.

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// viewAgain: the same person opening the same conversation again within
	// this is the same look, noted once
	viewAgain = 30 * time.Minute
	// viewAlertHour: more different conversations than this in an hour alert
	viewAlertHour = 50
	viewNoteMax   = 200
)

// What the platform can open.
const (
	ViewStoreChat  = "store_chat"
	ViewRiderChat  = "rider_chat"
	ViewGroup      = "group"
	ViewAssistCase = "assist_case"
	ViewSupport    = "support"
	// ViewOrder: an order's customer contacts seen whole on the platform's
	// 订单查询 page (docs/ORDER_NO_DESIGN.md §6.3)
	ViewOrder = "order"
)

var viewReasons = map[string]bool{"report": true, "support": true, "dispute": true, "other": true}

var errViewReason = Err(http.StatusBadRequest, "VIEW_REASON", "say why you open this conversation")

// ViewReason is why: handling a report, a support request, a dispute, or
// something else said in a few words.
type ViewReason struct {
	Reason string `json:"reason"`
	Note   string `json:"note"`
}

// ViewRef names the conversation: by its own number, or (a store chat) by
// the store and the customer, or (support) by the other side.
type ViewRef struct {
	Kind       string
	TargetID   int64
	BranchID   int64
	CustomerID int64
	Party      string
}

// LogView notes that the platform opens a conversation, or refuses without
// a reason. A conversation that does not exist is not noted; the page then
// finds nothing to show.
func (a *App) LogView(ctx context.Context, actor AdminActor, r ViewRef, why ViewReason) error {
	why.Note = strings.TrimSpace(why.Note)
	if !viewReasons[why.Reason] || (why.Reason == "other" && why.Note == "") {
		return errViewReason
	}
	if utf8.RuneCountInString(why.Note) > viewNoteMax {
		return ErrValidation(fmt.Sprintf("say it in at most %d characters", viewNoteMax))
	}
	var target int64
	var branch, customer *int64
	var err error
	switch r.Kind {
	case ViewStoreChat:
		if r.TargetID != 0 {
			err = a.DB.QueryRow(ctx, `SELECT id, branch_id, customer_id FROM chat_threads WHERE id=$1`, r.TargetID).Scan(&target, &branch, &customer)
		} else {
			err = a.DB.QueryRow(ctx, `SELECT id, branch_id, customer_id FROM chat_threads WHERE branch_id=$1 AND customer_id=$2 ORDER BY id LIMIT 1`,
				r.BranchID, r.CustomerID).Scan(&target, &branch, &customer)
		}
	case ViewRiderChat:
		err = a.DB.QueryRow(ctx, `SELECT order_id, branch_id, customer_id FROM rider_threads WHERE order_id=$1`, r.TargetID).Scan(&target, &branch, &customer)
	case ViewGroup:
		err = a.DB.QueryRow(ctx, `SELECT id, branch_id, NULL::bigint FROM chat_groups WHERE id=$1`, r.TargetID).Scan(&target, &branch, &customer)
	case ViewAssistCase:
		err = a.DB.QueryRow(ctx, `SELECT id, branch_id, customer_id FROM assist_cases WHERE id=$1`, r.TargetID).Scan(&target, &branch, &customer)
	case ViewSupport:
		err = a.DB.QueryRow(ctx, `SELECT id, branch_id, customer_id FROM support_threads WHERE party=$1`, r.Party).Scan(&target, &branch, &customer)
	case ViewOrder:
		err = a.DB.QueryRow(ctx, `SELECT id, branch_id, customer_id FROM orders WHERE id=$1`, r.TargetID).Scan(&target, &branch, &customer)
	default:
		return fmt.Errorf("view of %q", r.Kind)
	}
	if isNoRows(err) {
		return nil
	} else if err != nil {
		return err
	}
	var again bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM admin_view_logs WHERE user_id=$1 AND kind=$2 AND target_id=$3
		AND at > now() - make_interval(secs => $4))`, actor.ID, r.Kind, target, viewAgain.Seconds()).Scan(&again); err != nil || again {
		return err
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO admin_view_logs (user_id, kind, target_id, branch_id, customer_id, reason, note, ip)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, actor.ID, r.Kind, target, branch, customer, why.Reason, why.Note, actor.IP); err != nil {
		return err
	}
	return a.viewAlert(ctx, actor.ID)
}

// viewAlert: once an hour per account that opened more than 50 different
// conversations in the last hour, to the platform's alert address. The
// platform's own support desk (kind support) is its daily work and is not
// counted; a store's or a customer's conversation opened "for support" is:
// the reason is what the one opening it says, and saying 支持 does not make
// the count stay 0 (review 5b80f72 B12a-2).
func (a *App) viewAlert(ctx context.Context, userID int64) error {
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(DISTINCT (kind, target_id)) FROM admin_view_logs
		WHERE user_id=$1 AND kind <> 'support' AND at > now() - interval '1 hour'`, userID).Scan(&n); err != nil || n <= viewAlertHour {
		return err
	}
	tag, err := a.DB.Exec(ctx, `INSERT INTO admin_view_alerts (user_id, hour, views) VALUES ($1, date_trunc('hour', now()), $2)
		ON CONFLICT DO NOTHING`, userID, n)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	var name string
	_ = a.DB.QueryRow(ctx, `SELECT COALESCE(NULLIF(display_name, ''), username) FROM users WHERE id=$1`, userID).Scan(&name)
	log.Printf("SECURITY: platform account %d (%s) opened %d conversations in an hour", userID, name, n)
	if url := a.walletAlertURL(); url != "" {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			a.postAlert(ctx, url, fmt.Sprintf("河马点餐：平台账号「%s」一小时内打开了 %d 段聊天，请到平台后台“查看记录”核对是不是本人在处理。", name, n),
				map[string]any{"kind": "admin_views", "user_id": userID, "views": n})
		}()
	}
	return nil
}

// ViewLog is a line of the "查看记录" page.
type ViewLog struct {
	ID       int64     `json:"id"`
	At       time.Time `json:"at"`
	UserID   int64     `json:"user_id"`
	Who      string    `json:"who"`
	Kind     string    `json:"kind"`
	TargetID int64     `json:"target_id"`
	Store    string    `json:"store"`
	Customer string    `json:"customer"`
	Reason   string    `json:"reason"`
	Note     string    `json:"note"`
	IP       string    `json:"ip"`
}

// ViewAlert is an hour an account opened too many.
type ViewAlert struct {
	UserID int64     `json:"user_id"`
	Who    string    `json:"who"`
	Hour   time.Time `json:"hour"`
	Views  int       `json:"views"`
}

type ViewLogPage struct {
	Logs   []ViewLog   `json:"logs"`
	Total  int         `json:"total"`
	Alerts []ViewAlert `json:"alerts"`
}

// ViewLogFilter narrows the page: one account, one kind, one conversation.
type ViewLogFilter struct {
	UserID   int64
	Kind     string
	TargetID int64
	Page     int
}

const viewLogPage = 50

// ViewLogs is the "查看记录" page, newest first, with the alerts of the last
// 30 days.
func (a *App) ViewLogs(ctx context.Context, f ViewLogFilter) (*ViewLogPage, error) {
	if f.Page < 1 {
		f.Page = 1
	}
	where := `($1 = 0 OR l.user_id = $1) AND ($2 = '' OR l.kind = $2) AND ($3 = 0 OR l.target_id = $3)`
	out := &ViewLogPage{Logs: []ViewLog{}, Alerts: []ViewAlert{}}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM admin_view_logs l WHERE `+where, f.UserID, f.Kind, f.TargetID).Scan(&out.Total); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT l.id, l.at, l.user_id, COALESCE(NULLIF(u.display_name, ''), u.username), l.kind, l.target_id,
			COALESCE(b.name, ''), COALESCE(c.phone, ''), l.reason, l.note, l.ip
		FROM admin_view_logs l JOIN users u ON u.id = l.user_id
			LEFT JOIN branches b ON b.id = l.branch_id LEFT JOIN customers c ON c.id = l.customer_id
		WHERE `+where+` ORDER BY l.id DESC LIMIT $4 OFFSET $5`, f.UserID, f.Kind, f.TargetID, viewLogPage, (f.Page-1)*viewLogPage)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var l ViewLog
		if err := rows.Scan(&l.ID, &l.At, &l.UserID, &l.Who, &l.Kind, &l.TargetID, &l.Store, &l.Customer, &l.Reason, &l.Note, &l.IP); err != nil {
			return nil, err
		}
		out.Logs = append(out.Logs, l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = a.DB.Query(ctx, `SELECT a.user_id, COALESCE(NULLIF(u.display_name, ''), u.username), a.hour, a.views
		FROM admin_view_alerts a JOIN users u ON u.id = a.user_id WHERE a.hour > now() - interval '30 days' ORDER BY a.hour DESC LIMIT 50`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v ViewAlert
		if err := rows.Scan(&v.UserID, &v.Who, &v.Hour, &v.Views); err != nil {
			return nil, err
		}
		out.Alerts = append(out.Alerts, v)
	}
	return out, rows.Err()
}

// viewLogCleanup goes with the daily clean-up: the notes last a year.
var viewLogCleanup = []string{
	`DELETE FROM admin_view_logs WHERE at < now() - interval '1 year'`,
	`DELETE FROM admin_view_alerts WHERE hour < now() - interval '1 year'`,
}
