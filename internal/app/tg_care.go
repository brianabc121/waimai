package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// 竞价推广's third batch, its last part (docs/MALL_ADS_DESIGN.md §8.2,
// §11, §12, §18.6): a merchant appeals a click it should not have paid
// for, a customer reports an ad, the platform keeps a merchant off the
// ads. An appeal let through gives the click back as the platform's own
// giving back does (backTgClick: tg_click_back, W74, W78); nothing else
// here moves money.

// tgAppealDays is how long after a click its merchant may appeal it (TG38).
const tgAppealDays = 30

// ---- appeals (TG38) ----

// TgAppeal is an appeal with its click, for the platform.
type TgAppeal struct {
	ID         int64      `json:"id"`
	MerchantID int64      `json:"merchant_id"`
	Status     string     `json:"status"`
	Note       string     `json:"note"`
	Answer     string     `json:"answer"`
	AskedBy    string     `json:"asked_by"`
	At         time.Time  `json:"at"`
	DecidedBy  string     `json:"decided_by"`
	DecidedAt  *time.Time `json:"decided_at,omitempty"`
	Click      TgClick    `json:"click"`
	// Others: the person's other clicks on ads in the 24 hours around it
	// (of any store), and of the merchant's
	Others     int `json:"others"`
	OthersHere int `json:"others_here"`
}

// TgAppealList is a page of appeals.
type TgAppealList struct {
	Appeals []TgAppeal `json:"appeals"`
	More    bool       `json:"more"`
}

// AppealTgClick is a merchant's appeal of a paid click of one of its
// stores (TG38): within 30 days, once a click, with why.
func (a *App) AppealTgClick(ctx context.Context, user *User, branchID, clickID int64, note, idemKey string) (*TgClick, error) {
	return a.appealTgClick(ctx, user, tgScope{branch: branchID}, clickID, note, idemKey)
}

// appealTgClick is a store's appeal of a click of a brand of its own, or a
// head office's of a click of one of its head office brands (§18.7).
func (a *App) appealTgClick(ctx context.Context, user *User, sc tgScope, clickID int64, note, idemKey string) (*TgClick, error) {
	note = strings.TrimSpace(note)
	if n := len([]rune(note)); n < 2 || n > 200 {
		return nil, ErrValidation("write why (2 to 200 characters)")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		return idemOnce(ctx, tx, fmt.Sprintf("tg-click-appeal:%d:%d", sc.id(), clickID), idemKey, note, func() error {
			var merchant int64
			var charged, old bool
			var backed *time.Time
			var appealed bool
			err := tx.QueryRow(ctx, `SELECT c.merchant_id, c.charged, c.backed_at, c.created_at <= now() - $3::interval,
					EXISTS (SELECT 1 FROM tg_appeals ap WHERE ap.click_id = c.id)
				FROM tg_clicks c JOIN tg_plans p ON p.id = c.plan_id
				WHERE c.id = $1 AND `+sc.clicks(2)+` FOR UPDATE OF c`, clickID, sc.id(), fmt.Sprintf("%d days", tgAppealDays)).
				Scan(&merchant, &charged, &backed, &old, &appealed)
			if isNoRows(err) {
				return ErrNotFound
			} else if err != nil {
				return err
			}
			switch {
			case !charged || backed != nil:
				return Err(http.StatusConflict, "TG_NOT_PAID", "this click was not paid for, or was given back already")
			case appealed:
				return Err(http.StatusConflict, "TG_APPEALED", "this click was appealed already")
			case old:
				return Err(http.StatusConflict, "TG_APPEAL_LATE", fmt.Sprintf("a click is appealed within %d days", tgAppealDays))
			}
			var by *int64
			if user != nil {
				by = &user.ID
			}
			_, err = tx.Exec(ctx, `INSERT INTO tg_appeals (click_id, merchant_id, note, asked_by) VALUES ($1, $2, $3, $4)`, clickID, merchant, note, by)
			return err
		})
	})
	if err != nil {
		return nil, err
	}
	l, err := a.tgClicks(ctx, false, "c.id = $1", []any{clickID})
	if err != nil {
		return nil, err
	}
	if len(l.Clicks) == 0 {
		return nil, ErrNotFound
	}
	return &l.Clicks[0], nil
}

// AdminTgAppeals is the platform's appeals: waiting (asked, the oldest
// first), or decided (the newest first).
func (a *App) AdminTgAppeals(ctx context.Context, status string, merchantID, before int64) (*TgAppealList, error) {
	if status == "" {
		status = "asked"
	}
	if status != "asked" && status != "backed" && status != "refused" {
		return nil, ErrValidation("status is asked, backed or refused")
	}
	where, args := "ap.status = $1", []any{status}
	order := "ap.id"
	if status != "asked" {
		order = "ap.id DESC"
	}
	if merchantID > 0 {
		args = append(args, merchantID)
		where += fmt.Sprintf(" AND ap.merchant_id = $%d", len(args))
	}
	if before > 0 {
		args = append(args, before)
		if status == "asked" {
			where += fmt.Sprintf(" AND ap.id > $%d", len(args))
		} else {
			where += fmt.Sprintf(" AND ap.id < $%d", len(args))
		}
	}
	return a.tgAppeals(ctx, where, order, args)
}

func (a *App) tgAppeals(ctx context.Context, where, order string, args []any) (*TgAppealList, error) {
	out := &TgAppealList{Appeals: []TgAppeal{}}
	var ids []int64
	err := rowsEach(ctx, a.DB, `SELECT ap.id, ap.merchant_id, ap.status, ap.note, ap.answer, COALESCE(ua.display_name, ''),
			ap.created_at, COALESCE(ud.display_name, ''), ap.decided_at, ap.click_id,
			(SELECT count(*) FROM tg_clicks o WHERE c.viewer <> '' AND o.viewer = c.viewer AND o.id <> c.id
				AND o.created_at BETWEEN c.created_at - interval '24 hours' AND c.created_at + interval '24 hours'),
			(SELECT count(*) FROM tg_clicks o WHERE c.viewer <> '' AND o.viewer = c.viewer AND o.id <> c.id AND o.merchant_id = c.merchant_id
				AND o.created_at BETWEEN c.created_at - interval '24 hours' AND c.created_at + interval '24 hours')
		FROM tg_appeals ap JOIN tg_clicks c ON c.id = ap.click_id
			LEFT JOIN users ua ON ua.id = ap.asked_by LEFT JOIN users ud ON ud.id = ap.decided_by
		WHERE `+where+` ORDER BY `+order+` LIMIT 51`, args, func(r pgx.Rows) error {
		var x TgAppeal
		var click int64
		if err := r.Scan(&x.ID, &x.MerchantID, &x.Status, &x.Note, &x.Answer, &x.AskedBy, &x.At, &x.DecidedBy, &x.DecidedAt, &click,
			&x.Others, &x.OthersHere); err != nil {
			return err
		}
		x.Click.ID = click
		out.Appeals = append(out.Appeals, x)
		ids = append(ids, click)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(out.Appeals) > 50 {
		out.Appeals, out.More, ids = out.Appeals[:50], true, ids[:50]
	}
	if len(ids) == 0 {
		return out, nil
	}
	l, err := a.tgClicks(ctx, true, "c.id = ANY($1)", []any{ids})
	if err != nil {
		return nil, err
	}
	byID := map[int64]TgClick{}
	for _, c := range l.Clicks {
		byID[c.ID] = c
	}
	for i := range out.Appeals {
		out.Appeals[i].Click = byID[out.Appeals[i].Click.ID]
	}
	return out, nil
}

// DecideTgAppeal answers an appeal (TG38): let through, the click is given
// back (backTgClick, with the platform's why, or the merchant's when it
// wrote none); refused, with why the merchant reads.
func (a *App) DecideTgAppeal(ctx context.Context, actor AdminActor, id int64, ok bool, note, idemKey string) (*TgAppeal, error) {
	note = strings.TrimSpace(note)
	// let through with no why, the merchant reads its own; one written is as
	// long as any other
	if n := len([]rune(note)); n < 2 && !(ok && n == 0) || n > 200 {
		return nil, ErrValidation("write why (2 to 200 characters)")
	}
	if ok {
		if err := needIdem(idemKey); err != nil {
			return nil, err
		}
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		return idemOnce(ctx, tx, fmt.Sprintf("tg-appeal:%d", id), idemKey, []any{ok, note}, func() error {
			var click int64
			var status, asked string
			err := tx.QueryRow(ctx, `SELECT click_id, status, note FROM tg_appeals WHERE id = $1 FOR UPDATE`, id).Scan(&click, &status, &asked)
			if isNoRows(err) {
				return ErrNotFound
			} else if err != nil {
				return err
			}
			if status != "asked" {
				return Err(http.StatusConflict, "TG_DECIDED", "this appeal was answered already")
			}
			if !ok {
				if _, err := tx.Exec(ctx, `UPDATE tg_appeals SET status = 'refused', answer = $2, decided_by = $3, decided_at = now() WHERE id = $1`,
					id, note, actor.ID); err != nil {
					return err
				}
				return adminAudit(ctx, tx, actor, "tg.appeal_refused", "tg_appeal", id, map[string]any{"click": click, "note": note})
			}
			why := note
			if why == "" {
				why = "申诉通过 / appeal let through: " + asked
				if r := []rune(why); len(r) > 200 {
					why = string(r[:200])
				}
			}
			return backTgClick(ctx, tx, actor, click, why)
		})
	})
	if err != nil {
		return nil, err
	}
	return a.adminTgAppeal(ctx, id)
}

func (a *App) adminTgAppeal(ctx context.Context, id int64) (*TgAppeal, error) {
	l, err := a.tgAppeals(ctx, "ap.id = $1", "ap.id", []any{id})
	if err != nil {
		return nil, err
	}
	if len(l.Appeals) == 0 {
		return nil, ErrNotFound
	}
	return &l.Appeals[0], nil
}

// ---- reports of ads (§11) ----

// TgReportReasons are why a customer reports an ad: the store is not what
// the card says, the ad misleads, it offends, something else.
var TgReportReasons = []string{"wrong", "misleading", "offensive", "other"}

// TgReportInput is a customer's report of an ad's card.
type TgReportInput struct {
	Token      string `json:"token"`
	Device     string `json:"device"`
	Reason     string `json:"reason"`
	Detail     string `json:"detail"`
	CustomerID int64  `json:"-"`
	IP         string `json:"-"`
}

// tgReportsNet is how many reports of a plan one network sends in a day: a
// browser says itself which it is (review bea0966 B50b-4).
const tgReportsNet = 5

// ReportTgAd keeps a customer's report of an ad, from the card's token (a
// day old at most): once a person a plan a day (TG_REPORTED), and so many
// a network.
func (a *App) ReportTgAd(ctx context.Context, in TgReportInput) error {
	c, ok := a.tgRead(in.Token)
	if !ok || time.Since(time.Unix(c.Shown, 0)) > 24*time.Hour {
		return ErrValidation("this ad's card is too old to report: open the page again")
	}
	if c.Boost > 0 {
		// a person's 推一推 is their own listing: it is reported as the
		// listing is, by the channel's own 举报 (docs/LISTING_ADS_DESIGN.md §20.4)
		return Err(http.StatusConflict, "TG_REPORT_LISTING", "report the listing itself: its page has 举报")
	}
	if !slices.Contains(TgReportReasons, in.Reason) {
		return ErrValidation("reason is wrong, misleading, offensive or other")
	}
	detail := strings.TrimSpace(in.Detail)
	if len([]rune(detail)) > 500 {
		return ErrValidation("at most 500 characters")
	}
	var viewer string
	switch {
	case in.CustomerID > 0:
		viewer = a.tgHash("viewer", fmt.Sprintf("c%d", in.CustomerID))
	case tgDeviceRe.MatchString(in.Device):
		viewer = a.tgHash("viewer", "d"+in.Device)
	default:
		return ErrValidation("which browser it is (device) is needed")
	}
	kind := c.Kind
	if kind == "" {
		kind = "nearby"
	}
	net := a.tgNet(in.IP)
	return a.inTx(ctx, func(tx pgx.Tx) error {
		// one at a time of a plan: two sent at once are two
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('tg-report:' || $1::bigint, 0))`, c.Plan); err != nil {
			return err
		}
		var seen, enough bool
		if err := tx.QueryRow(ctx, `SELECT COALESCE(bool_or(viewer = $1), false), count(*) FILTER (WHERE $3 <> '' AND net = $3) >= $4 FROM tg_reports
				WHERE plan_id = $2 AND created_at > now() - interval '24 hours'`, viewer, c.Plan, net, tgReportsNet).Scan(&seen, &enough); err != nil {
			return err
		}
		if seen {
			return Err(http.StatusConflict, "TG_REPORTED", "you reported this ad today already")
		}
		// one more from a network that reported it enough does not count, and
		// its sender, who never did, is not told so (review 1184f67 B50a-6)
		if enough {
			return nil
		}
		// the card's store and brand: an outlet's, of a head office brand's plan
		// and its listing's, of a channel of the plaza (docs/LISTING_ADS_DESIGN.md §9.1)
		ch := c.Ch
		if ch == "" {
			ch = "mall"
		}
		var ti *int64
		if c.Tk != "" {
			ti = &c.Ti
		}
		_, err := tx.Exec(ctx, `INSERT INTO tg_reports (plan_id, merchant_id, branch_id, brand_id, kind, term, reason, detail, viewer, channel, target_kind, target_id, net)
			SELECT p.id, p.merchant_id, $7, $8, $2, $3, $4, $5, $6, $10, $11, $12, $13 FROM tg_plans p WHERE p.id = $1 AND p.merchant_id = $9`,
			c.Plan, kind, c.Term, in.Reason, detail, viewer, c.Branch, c.Brand, c.Merchant, ch, c.Tk, ti, net)
		return err
	})
}

// TgReport is a report of an ad, for the platform.
type TgReport struct {
	ID           int64  `json:"id"`
	PlanID       int64  `json:"plan_id"`
	MerchantID   int64  `json:"merchant_id"`
	MerchantName string `json:"merchant_name"`
	BranchName   string `json:"branch_name"`
	BrandName    string `json:"brand_name"`
	Kind         string `json:"kind"`
	Term         string `json:"term"`
	// Channel: mall, homes, yp or jobs; a listing's ad, which listing, its
	// number and title (none when gone)
	Channel    string     `json:"channel"`
	TargetKind string     `json:"target_kind,omitempty"`
	TargetID   int64      `json:"target_id,omitempty"`
	Ref        string     `json:"ref,omitempty"`
	Item       string     `json:"item,omitempty"`
	Reason     string     `json:"reason"`
	Detail     string     `json:"detail"`
	At         time.Time  `json:"at"`
	DoneAt     *time.Time `json:"done_at,omitempty"`
	DoneBy     string     `json:"done_by"`
	Answer     string     `json:"answer"`
	// Reports: how many reports the plan has had in 30 days; Paused: the
	// plan is paused now
	Reports int  `json:"reports"`
	Paused  bool `json:"paused"`
}

// TgReportList is a page of reports.
type TgReportList struct {
	Reports []TgReport `json:"reports"`
	More    bool       `json:"more"`
}

// AdminTgReports is the reports not looked at (the oldest first), or done
// (the newest first).
func (a *App) AdminTgReports(ctx context.Context, done bool, before int64) (*TgReportList, error) {
	where, order := "r.done_at IS NULL", "r.id"
	var args []any
	if done {
		where, order = "r.done_at IS NOT NULL", "r.id DESC"
	}
	if before > 0 {
		args = append(args, before)
		if done {
			where += " AND r.id < $1"
		} else {
			where += " AND r.id > $1"
		}
	}
	out := &TgReportList{Reports: []TgReport{}}
	err := rowsEach(ctx, a.DB, `SELECT r.id, r.plan_id, r.merchant_id, m.name, b.name, br.name, r.kind, r.term, r.channel, r.target_kind,
			COALESCE(r.target_id, 0), r.reason, r.detail, r.created_at,
			r.done_at, COALESCE(u.display_name, ''), r.answer,
			(SELECT count(*) FROM tg_reports o WHERE o.plan_id = r.plan_id AND o.created_at > now() - interval '30 days'), p.paused_at IS NOT NULL
		FROM tg_reports r JOIN tg_plans p ON p.id = r.plan_id JOIN merchants m ON m.id = r.merchant_id JOIN branches b ON b.id = r.branch_id
			JOIN brands br ON br.id = r.brand_id LEFT JOIN users u ON u.id = r.done_by
		WHERE `+where+` ORDER BY `+order+` LIMIT 51`, args, func(r pgx.Rows) error {
		var x TgReport
		if err := r.Scan(&x.ID, &x.PlanID, &x.MerchantID, &x.MerchantName, &x.BranchName, &x.BrandName, &x.Kind, &x.Term, &x.Channel, &x.TargetKind,
			&x.TargetID, &x.Reason, &x.Detail, &x.At, &x.DoneAt, &x.DoneBy, &x.Answer, &x.Reports, &x.Paused); err != nil {
			return err
		}
		out.Reports = append(out.Reports, x)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(out.Reports) > 50 {
		out.Reports, out.More = out.Reports[:50], true
	}
	var items []tgItemRef
	for _, x := range out.Reports {
		if x.TargetKind != "" {
			items = append(items, tgItemRef{x.TargetKind, x.TargetID})
		}
	}
	names, err := tgItemNames(ctx, a.DB, items)
	for i := range out.Reports {
		x := &out.Reports[i]
		if n, ok := names[tgItemRef{x.TargetKind, x.TargetID}]; ok {
			x.Ref, x.Item = n.ref, n.title
		}
	}
	return out, err
}

// DoneTgReport marks a report looked at, with what the platform did (to
// pause the plan is PauseTgPlan's).
func (a *App) DoneTgReport(ctx context.Context, actor AdminActor, id int64, note, idemKey string) error {
	note = strings.TrimSpace(note)
	if n := len([]rune(note)); n < 2 || n > 200 {
		return ErrValidation("write what was done (2 to 200 characters)")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		return idemOnce(ctx, tx, fmt.Sprintf("tg-report-done:%d", id), idemKey, note, func() error {
			tag, err := tx.Exec(ctx, `UPDATE tg_reports SET done_at = now(), done_by = $2, answer = $3 WHERE id = $1 AND done_at IS NULL`, id, actor.ID, note)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				var n int
				if err := tx.QueryRow(ctx, `SELECT count(*) FROM tg_reports WHERE id = $1`, id).Scan(&n); err != nil {
					return err
				}
				if n == 0 {
					return ErrNotFound
				}
				return Err(http.StatusConflict, "TG_DONE", "this report was looked at already")
			}
			return adminAudit(ctx, tx, actor, "tg.report_done", "tg_report", id, map[string]any{"note": note})
		})
	})
}

// ---- keeping a merchant off the ads (TG52) ----

// TgBlock is a merchant kept off the ads: why, until when (none: until
// lifted), who and when; the merchant reads why and until, not who.
type TgBlock struct {
	ID           int64      `json:"id"`
	MerchantID   int64      `json:"merchant_id"`
	MerchantName string     `json:"merchant_name,omitempty"`
	Note         string     `json:"note"`
	Until        *time.Time `json:"until,omitempty"`
	By           string     `json:"by,omitempty"`
	At           time.Time  `json:"at"`
	LiftedAt     *time.Time `json:"lifted_at,omitempty"`
	LiftedBy     string     `json:"lifted_by,omitempty"`
	LiftNote     string     `json:"lift_note,omitempty"`
	// Standing: it keeps the merchant off now (not lifted, not run out)
	Standing bool `json:"standing"`
}

const tgBlockCols = `k.id, k.merchant_id, m.name, k.note, k.until, COALESCE(uc.display_name, ''), k.created_at, k.lifted_at,
	COALESCE(ul.display_name, ''), k.lift_note, k.lifted_at IS NULL AND (k.until IS NULL OR k.until > now())`

const tgBlockFrom = ` FROM tg_blocks k JOIN merchants m ON m.id = k.merchant_id LEFT JOIN users uc ON uc.id = k.created_by
	LEFT JOIN users ul ON ul.id = k.lifted_by`

func scanTgBlock(r pgx.Row, platform bool) (*TgBlock, error) {
	var k TgBlock
	if err := r.Scan(&k.ID, &k.MerchantID, &k.MerchantName, &k.Note, &k.Until, &k.By, &k.At, &k.LiftedAt, &k.LiftedBy, &k.LiftNote, &k.Standing); err != nil {
		return nil, err
	}
	if !platform {
		k.MerchantName, k.By, k.LiftedBy = "", "", ""
	}
	return &k, nil
}

// tgBlockOf is the merchant's block standing now, or nil.
func tgBlockOf(ctx context.Context, q Querier, merchantID int64) (*TgBlock, error) {
	k, err := scanTgBlock(q.QueryRow(ctx, `SELECT `+tgBlockCols+tgBlockFrom+` WHERE k.merchant_id = $1 AND k.lifted_at IS NULL
		AND (k.until IS NULL OR k.until > now())`, merchantID), false)
	if isNoRows(err) {
		return nil, nil
	}
	return k, err
}

// TgBlockInput keeps a merchant off: why, and until when (none: until
// lifted).
type TgBlockInput struct {
	Note  string     `json:"note"`
	Until *time.Time `json:"until"`
}

// BlockTgMerchant keeps a merchant off the ads (TG52): its plans stay as
// the owner set them, none bids, and a card shown before is not paid for
// when clicked (off). One standing block a merchant; one run out is lifted
// by the new one.
func (a *App) BlockTgMerchant(ctx context.Context, actor AdminActor, merchantID int64, in TgBlockInput) (*TgBlock, error) {
	note := strings.TrimSpace(in.Note)
	if n := len([]rune(note)); n < 2 || n > 200 {
		return nil, ErrValidation("write why (2 to 200 characters)")
	}
	if in.Until != nil && !in.Until.After(time.Now().Add(time.Minute)) {
		return nil, ErrValidation("until is later than now")
	}
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM merchants WHERE id = $1 AND deleted_at IS NULL`, merchantID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		// one run out still stands in the table: lift it first
		if _, err := tx.Exec(ctx, `UPDATE tg_blocks SET lifted_at = now(), lifted_by = $2, lift_note = 'ran out'
				WHERE merchant_id = $1 AND lifted_at IS NULL AND until IS NOT NULL AND until <= now()`, merchantID, actor.ID); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `INSERT INTO tg_blocks (merchant_id, note, until, created_by) VALUES ($1, $2, $3, $4)
			ON CONFLICT (merchant_id) WHERE lifted_at IS NULL DO NOTHING RETURNING id`, merchantID, note, in.Until, actor.ID).Scan(&id)
		if isNoRows(err) {
			return Err(http.StatusConflict, "TG_BLOCKED", "this merchant is kept off the ads already: lift that first")
		} else if err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "tg.blocked", "merchant", merchantID, map[string]any{"note": note, "until": in.Until})
	})
	if err != nil {
		return nil, err
	}
	return scanTgBlock(a.DB.QueryRow(ctx, `SELECT `+tgBlockCols+tgBlockFrom+` WHERE k.id = $1`, id), true)
}

// LiftTgBlock lets a merchant back to the ads, with why.
func (a *App) LiftTgBlock(ctx context.Context, actor AdminActor, id int64, note, idemKey string) (*TgBlock, error) {
	note = strings.TrimSpace(note)
	if n := len([]rune(note)); n < 2 || n > 200 {
		return nil, ErrValidation("write why (2 to 200 characters)")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		return idemOnce(ctx, tx, fmt.Sprintf("tg-block-lift:%d", id), idemKey, note, func() error {
			var merchant int64
			err := tx.QueryRow(ctx, `UPDATE tg_blocks SET lifted_at = now(), lifted_by = $2, lift_note = $3 WHERE id = $1 AND lifted_at IS NULL
				RETURNING merchant_id`, id, actor.ID, note).Scan(&merchant)
			if isNoRows(err) {
				var n int
				if err := tx.QueryRow(ctx, `SELECT count(*) FROM tg_blocks WHERE id = $1`, id).Scan(&n); err != nil {
					return err
				}
				if n == 0 {
					return ErrNotFound
				}
				return Err(http.StatusConflict, "TG_LIFTED", "this was lifted already")
			} else if err != nil {
				return err
			}
			return adminAudit(ctx, tx, actor, "tg.block_lifted", "merchant", merchant, map[string]any{"block": id, "note": note})
		})
	})
	if err != nil {
		return nil, err
	}
	return scanTgBlock(a.DB.QueryRow(ctx, `SELECT `+tgBlockCols+tgBlockFrom+` WHERE k.id = $1`, id), true)
}

// AdminTgBlocks is the blocks: standing first, then the last 50 lifted or
// run out; of a merchant when one is given.
func (a *App) AdminTgBlocks(ctx context.Context, merchantID int64) ([]TgBlock, error) {
	where, args := "true", []any{}
	if merchantID > 0 {
		where, args = "k.merchant_id = $1", []any{merchantID}
	}
	out := []TgBlock{}
	err := rowsEach(ctx, a.DB, `SELECT `+tgBlockCols+tgBlockFrom+` WHERE `+where+`
		ORDER BY (k.lifted_at IS NULL AND (k.until IS NULL OR k.until > now())) DESC, k.id DESC LIMIT 100`, args, func(r pgx.Rows) error {
		k, err := scanTgBlock(r, true)
		if err != nil {
			return err
		}
		out = append(out, *k)
		return nil
	})
	return out, err
}
