package app

import (
	"context"
	"fmt"
	"log"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The store membership (商家会员, docs/STICKER_DESIGN.md §8): a store sends
// GIFs while it is one. Nothing here takes money: the platform opens it in
// its back office once it has been paid outside this system, or gives a
// trial or a gift, and writes down how it was paid in words (Q23). A record
// is never changed but to stop it early; a renewal is a new record from the
// end of the last one (§8.4).

const (
	// membershipSoon: "7 天内到期" of the platform's list and the store's banner
	membershipSoon = 7 * 24 * time.Hour
	// membershipNoteMax: the words of a pay note, a note, a reason
	membershipNoteMax = 300
	// membershipMaxMonths: one record is a year at most
	membershipMaxMonths = 12
)

// membershipRemindDays are the days before its end a store is reminded (Q25).
var membershipRemindDays = []int{7, 1}

// MembershipState is a store's membership now.
type MembershipState struct {
	// Status: none (never one), active, trial (a trial now), ended
	Status string `json:"status"`
	Active bool   `json:"active"`
	// Kind of the record that holds now: paid, trial or gift
	Kind string `json:"kind,omitempty"`
	// EndsAt: the end of the chain of records it is in now, or of the last one
	EndsAt   *time.Time `json:"ends_at,omitempty"`
	DaysLeft int        `json:"days_left,omitempty"`
	// Soon: it ends within 7 days (the banner of the store's back office)
	Soon bool `json:"soon,omitempty"`
}

// membershipRecord is one record as it is shown.
type MembershipRecord struct {
	ID         int64      `json:"id"`
	BranchID   int64      `json:"branch_id"`
	Kind       string     `json:"kind"`
	StartsAt   time.Time  `json:"starts_at"`
	EndsAt     time.Time  `json:"ends_at"`
	PayNote    string     `json:"pay_note"`
	Note       string     `json:"note"`
	By         string     `json:"by"`
	CreatedAt  time.Time  `json:"created_at"`
	StoppedAt  *time.Time `json:"stopped_at,omitempty"`
	StopReason string     `json:"stop_reason,omitempty"`
	StoppedBy  string     `json:"stopped_by,omitempty"`
}

type memberSpan struct {
	kind     string
	from, to time.Time
}

// memberSpans are a store's records that count: not stopped, or stopped
// after they began (they count up to then).
func memberSpans(ctx context.Context, q Querier, branchID int64) ([]memberSpan, error) {
	rows, err := q.Query(ctx, `SELECT kind, starts_at, CASE WHEN stopped_at IS NOT NULL AND stopped_at < ends_at THEN stopped_at ELSE ends_at END
		FROM branch_memberships WHERE branch_id = $1 ORDER BY starts_at, id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []memberSpan
	for rows.Next() {
		var s memberSpan
		if err := rows.Scan(&s.kind, &s.from, &s.to); err != nil {
			return nil, err
		}
		if s.to.After(s.from) {
			out = append(out, s)
		}
	}
	return out, rows.Err()
}

// memberSpansOf are the spans of several stores at once.
func memberSpansOf(ctx context.Context, q Querier, branchIDs []int64) (map[int64][]memberSpan, error) {
	rows, err := q.Query(ctx, `SELECT branch_id, kind, starts_at, CASE WHEN stopped_at IS NOT NULL AND stopped_at < ends_at THEN stopped_at ELSE ends_at END
		FROM branch_memberships WHERE branch_id = ANY($1) ORDER BY branch_id, starts_at, id`, branchIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]memberSpan{}
	for rows.Next() {
		var id int64
		var s memberSpan
		if err := rows.Scan(&id, &s.kind, &s.from, &s.to); err != nil {
			return nil, err
		}
		if s.to.After(s.from) {
			out[id] = append(out[id], s)
		}
	}
	return out, rows.Err()
}

// stateOfSpans works the state out of the spans: a member when one holds
// now; its end is that of the records that follow on without a gap.
func stateOfSpans(spans []memberSpan, now time.Time) *MembershipState {
	st := &MembershipState{Status: "none"}
	if len(spans) == 0 {
		return st
	}
	var cur *memberSpan
	for i := range spans {
		if !spans[i].from.After(now) && spans[i].to.After(now) {
			cur = &spans[i]
			break
		}
	}
	if cur == nil {
		// a record that begins later is not a membership now
		var last time.Time
		for _, s := range spans {
			if !s.from.After(now) && s.to.After(last) {
				last = s.to
			}
		}
		if last.IsZero() {
			return st
		}
		st.Status = "ended"
		st.EndsAt = &last
		return st
	}
	end := chainEnd(spans, now)
	st.Active, st.Kind, st.EndsAt = true, cur.kind, &end
	st.Status = "active"
	if cur.kind == "trial" {
		st.Status = "trial"
	}
	left := end.Sub(now)
	st.DaysLeft = int((left + 24*time.Hour - time.Nanosecond) / (24 * time.Hour))
	st.Soon = left <= membershipSoon
	return st
}

// chainEnd is when the membership that holds at t ends: the latest end of
// the records that follow on from it without a gap. Zero when none holds.
func chainEnd(spans []memberSpan, t time.Time) time.Time {
	var end time.Time
	for _, s := range spans {
		if !s.from.After(t) && s.to.After(t) && s.to.After(end) {
			end = s.to
		}
	}
	if end.IsZero() {
		return end
	}
	for grew := true; grew; {
		grew = false
		for _, s := range spans {
			if !s.from.After(end) && s.to.After(end) {
				end, grew = s.to, true
			}
		}
	}
	return end
}

// membershipState answers a store's membership at now.
func (a *App) membershipState(ctx context.Context, q Querier, branchID int64, now time.Time) (*MembershipState, error) {
	spans, err := memberSpans(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	return stateOfSpans(spans, now), nil
}

// branchIsMember: the store is a member at the time (§8.4: a record not
// stopped with starts_at ≤ t < ends_at).
func branchIsMember(ctx context.Context, q Querier, branchID int64, at time.Time) (bool, error) {
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM branch_memberships WHERE branch_id = $1 AND starts_at <= $2 AND ends_at > $2
		AND (stopped_at IS NULL OR stopped_at > $2))`, branchID, at).Scan(&ok)
	return ok, err
}

func membershipRecords(ctx context.Context, q Querier, branchIDs []int64) ([]MembershipRecord, error) {
	rows, err := q.Query(ctx, `SELECT m.id, m.branch_id, m.kind, m.starts_at, m.ends_at, m.pay_note, m.note, COALESCE(u.display_name, ''),
			m.created_at, m.stopped_at, m.stop_reason, COALESCE(s.display_name, '')
		FROM branch_memberships m LEFT JOIN users u ON u.id = m.created_by LEFT JOIN users s ON s.id = m.stopped_by
		WHERE m.branch_id = ANY($1) ORDER BY m.created_at DESC, m.id DESC LIMIT 200`, branchIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MembershipRecord{}
	for rows.Next() {
		var r MembershipRecord
		if err := rows.Scan(&r.ID, &r.BranchID, &r.Kind, &r.StartsAt, &r.EndsAt, &r.PayNote, &r.Note, &r.By, &r.CreatedAt,
			&r.StoppedAt, &r.StopReason, &r.StoppedBy); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// MembershipSettings are the words the store's pages show about the price
// and how to reach the platform (Q3): no price is in the code.
type MembershipSettings struct {
	PriceNote string `json:"price_note"`
	WeChat    string `json:"wechat"`
}

func readMembershipSettings(ctx context.Context, q Querier) (MembershipSettings, error) {
	s := MembershipSettings{WeChat: "abcfood123"}
	err := q.QueryRow(ctx, `SELECT price_note, wechat FROM membership_settings WHERE id = 1`).Scan(&s.PriceNote, &s.WeChat)
	if isNoRows(err) {
		return s, nil
	}
	return s, err
}

// StoreMembership is the store's "商家会员" page (§7.4).
type StoreMembership struct {
	BranchID   int64              `json:"branch_id"`
	BranchName string             `json:"branch_name"`
	State      *MembershipState   `json:"state"`
	Records    []MembershipRecord `json:"records"`
	Settings   MembershipSettings `json:"settings"`
	// Asked: the owner asked the platform to open it, and when
	AskedAt *time.Time `json:"asked_at,omitempty"`
}

// StoreMembershipOf answers the store's membership page.
func (a *App) StoreMembershipOf(ctx context.Context, branchID int64) (*StoreMembership, error) {
	out := &StoreMembership{BranchID: branchID}
	if err := a.DB.QueryRow(ctx, `SELECT name FROM branches WHERE id = $1`, branchID).Scan(&out.BranchName); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	var err error
	if out.State, err = a.membershipState(ctx, a.DB, branchID, time.Now()); err != nil {
		return nil, err
	}
	if out.Records, err = membershipRecords(ctx, a.DB, []int64{branchID}); err != nil {
		return nil, err
	}
	// the store sees who of the platform did it as "平台"
	for i := range out.Records {
		out.Records[i].By, out.Records[i].StoppedBy, out.Records[i].PayNote = "", "", ""
	}
	if out.Settings, err = readMembershipSettings(ctx, a.DB); err != nil {
		return nil, err
	}
	var at time.Time
	err = a.DB.QueryRow(ctx, `SELECT asked_at FROM membership_asks WHERE branch_id = $1`, branchID).Scan(&at)
	if err == nil {
		out.AskedAt = &at
	} else if !isNoRows(err) {
		return nil, err
	}
	return out, nil
}

// StoreMembershipBrief is what the store's chat and banner need: the
// state only (§7.1, Q25).
func (a *App) StoreMembershipBrief(ctx context.Context, branchID int64) (*MembershipState, error) {
	return a.membershipState(ctx, a.DB, branchID, time.Now())
}

// AskMembership writes down that an owner wants the membership: the
// platform's list shows "想开通" (§9.6).
func (a *App) AskMembership(ctx context.Context, branchID, userID int64) error {
	_, err := a.DB.Exec(ctx, `INSERT INTO membership_asks (branch_id, asked_by) VALUES ($1, NULLIF($2, 0))
		ON CONFLICT (branch_id) DO UPDATE SET asked_by = EXCLUDED.asked_by, asked_at = now()`, branchID, userID)
	return err
}

// ---- the platform's page (§9.6) ----

// AdminMembershipRow is a store in the platform's list.
type AdminMembershipRow struct {
	BranchID     int64            `json:"branch_id"`
	BranchName   string           `json:"branch_name"`
	MerchantID   int64            `json:"merchant_id"`
	MerchantName string           `json:"merchant_name"`
	State        *MembershipState `json:"state"`
	// GIFs30: GIFs it sent in 30 days
	GIFs30  int        `json:"gifs_30"`
	AskedAt *time.Time `json:"asked_at,omitempty"`
}

// AdminMembershipNumbers are the numbers over the list.
type AdminMembershipNumbers struct {
	Active int `json:"active"`
	Trial  int `json:"trial"`
	Soon   int `json:"soon"`
	Ended  int `json:"ended"`
	GIFs30 int `json:"gifs_30"`
	Asked  int `json:"asked"`
}

// AdminMembershipList is the platform's page.
type AdminMembershipList struct {
	Numbers  AdminMembershipNumbers `json:"numbers"`
	Items    []AdminMembershipRow   `json:"items"`
	Total    int                    `json:"total"`
	Settings MembershipSettings     `json:"settings"`
}

// MembershipFilter narrows the platform's list. Status: all, active (and
// trial), trial, soon, ended, none, asked.
type MembershipFilter struct {
	Q          string
	Status     string
	MerchantID int64
	Page       int
}

const membershipPage = 50

// AdminMemberships answers the platform's list of stores and their membership.
func (a *App) AdminMemberships(ctx context.Context, f MembershipFilter) (*AdminMembershipList, error) {
	now := time.Now()
	rows, err := a.DB.Query(ctx, `WITH g AS (SELECT u.branch_id, sum(u.n) AS n FROM (
			SELECT t.branch_id, count(*) AS n FROM chat_messages c JOIN chat_threads t ON t.id = c.thread_id
				JOIN stickers s ON s.id = CASE WHEN c.body ~ '^[0-9]{1,18}$' THEN c.body::bigint END AND s.kind = 'gif'
			WHERE c.kind = 'sticker' AND c.sender = 'store' AND c.sent_at > now() - interval '30 days' GROUP BY t.branch_id
			UNION ALL
			SELECT t.branch_id, count(*) FROM support_messages c JOIN support_threads t ON t.id = c.thread_id
				JOIN stickers s ON s.id = CASE WHEN c.body ~ '^[0-9]{1,18}$' THEN c.body::bigint END AND s.kind = 'gif'
			WHERE c.kind = 'sticker' AND c.sender = 'store' AND t.branch_id IS NOT NULL AND c.sent_at > now() - interval '30 days' GROUP BY t.branch_id) u GROUP BY u.branch_id)
		SELECT b.id, b.name, m.id, m.name, k.asked_at, COALESCE(g.n, 0)::int
		FROM branches b JOIN merchants m ON m.id = b.merchant_id LEFT JOIN membership_asks k ON k.branch_id = b.id
			LEFT JOIN g ON g.branch_id = b.id
		WHERE b.deleted_at IS NULL AND ($1 = '' OR b.name ILIKE '%' || $1 || '%' OR m.name ILIKE '%' || $1 || '%' OR b.id::text = $1)
			AND ($2 = 0 OR m.id = $2)
		ORDER BY b.id`, strings.TrimSpace(f.Q), f.MerchantID)
	if err != nil {
		return nil, err
	}
	var all []AdminMembershipRow
	for rows.Next() {
		var r AdminMembershipRow
		if err := rows.Scan(&r.BranchID, &r.BranchName, &r.MerchantID, &r.MerchantName, &r.AskedAt, &r.GIFs30); err != nil {
			rows.Close()
			return nil, err
		}
		all = append(all, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := &AdminMembershipList{Items: []AdminMembershipRow{}}
	if out.Settings, err = readMembershipSettings(ctx, a.DB); err != nil {
		return nil, err
	}
	ids := make([]int64, len(all))
	for i, r := range all {
		ids[i] = r.BranchID
	}
	spans, err := memberSpansOf(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	var keep []AdminMembershipRow
	for _, r := range all {
		r.State = stateOfSpans(spans[r.BranchID], now)
		st := r.State
		switch {
		case st.Status == "trial":
			out.Numbers.Trial++
		case st.Active:
			out.Numbers.Active++
		case st.Status == "ended":
			out.Numbers.Ended++
		}
		if st.Active && st.Soon {
			out.Numbers.Soon++
		}
		out.Numbers.GIFs30 += r.GIFs30
		asked := r.AskedAt != nil && !st.Active
		if asked {
			out.Numbers.Asked++
		}
		ok := true
		switch f.Status {
		case "active":
			ok = st.Active
		case "trial":
			ok = st.Status == "trial"
		case "soon":
			ok = st.Active && st.Soon
		case "ended":
			ok = st.Status == "ended"
		case "none":
			ok = st.Status == "none"
		case "asked":
			ok = asked
		}
		if ok {
			keep = append(keep, r)
		}
	}
	// the ones that end first first, then the ones that asked, then the rest
	rank := func(r AdminMembershipRow) int {
		switch {
		case r.State.Active:
			return 0
		case r.AskedAt != nil:
			return 1
		case r.State.Status == "ended":
			return 2
		}
		return 3
	}
	sort.SliceStable(keep, func(i, j int) bool {
		x, y := keep[i], keep[j]
		if rank(x) != rank(y) {
			return rank(x) < rank(y)
		}
		if x.State.Active && y.State.Active {
			return x.State.EndsAt.Before(*y.State.EndsAt)
		}
		return x.BranchID > y.BranchID
	})
	out.Total = len(keep)
	page := max(f.Page, 1)
	from := min((page-1)*membershipPage, len(keep))
	out.Items = append(out.Items, keep[from:min(from+membershipPage, len(keep))]...)
	return out, nil
}

// AdminMembershipRecords answers a store's records for the platform.
func (a *App) AdminMembershipRecords(ctx context.Context, branchID int64) ([]MembershipRecord, error) {
	return membershipRecords(ctx, a.DB, []int64{branchID})
}

// MembershipOpen is "开通 / 续期" (§9.6): for one store or several of a
// merchant at once; a length in months or an end date.
type MembershipOpen struct {
	BranchIDs []int64 `json:"branch_ids"`
	Kind      string  `json:"kind"`
	Months    int     `json:"months"`
	// Until: an end date (YYYY-MM-DD, the end of that day in the store's time) instead of months
	Until   string `json:"until"`
	PayNote string `json:"pay_note"`
	Note    string `json:"note"`
}

// MembershipOpened is what opening did to each store.
type MembershipOpened struct {
	BranchID int64     `json:"branch_id"`
	StartsAt time.Time `json:"starts_at"`
	EndsAt   time.Time `json:"ends_at"`
}

// AdminOpenMembership opens or renews the membership of stores. A renewal
// begins where the one now ends; one that ended begins now (§8.4).
func (a *App) AdminOpenMembership(ctx context.Context, actor AdminActor, in MembershipOpen) ([]MembershipOpened, error) {
	if in.Kind != "paid" && in.Kind != "trial" && in.Kind != "gift" {
		return nil, ErrValidation("kind must be paid, trial or gift")
	}
	in.PayNote, in.Note = strings.TrimSpace(in.PayNote), strings.TrimSpace(in.Note)
	if len([]rune(in.PayNote)) > membershipNoteMax || len([]rune(in.Note)) > membershipNoteMax {
		return nil, ErrValidation("a note is 300 characters at most")
	}
	ids := uniqIDs(in.BranchIDs)
	if len(ids) == 0 || len(ids) > 100 {
		return nil, ErrValidation("choose the stores")
	}
	var until time.Time
	if in.Until != "" {
		d, err := time.Parse("2006-01-02", in.Until)
		if err != nil {
			return nil, ErrValidation("until is a date")
		}
		until = d
	} else if in.Months < 1 || in.Months > membershipMaxMonths {
		return nil, ErrValidation("months must be 1 to 12")
	}
	var out []MembershipOpened
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		out = out[:0]
		var merchant int64
		for _, id := range ids {
			var mid int64
			var tz string
			// one at a time per store: two renewals do not both begin at the same end
			err := tx.QueryRow(ctx, `SELECT merchant_id, timezone FROM branches WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&mid, &tz)
			if isNoRows(err) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
			if merchant != 0 && mid != merchant {
				return ErrValidation("the stores must be of one merchant")
			}
			merchant = mid
			spans, err := memberSpans(ctx, tx, id)
			if err != nil {
				return err
			}
			// as the database keeps it, so that the next one begins exactly at its end
			now := time.Now().Truncate(time.Microsecond)
			start := now
			if end := chainEnd(spans, now); !end.IsZero() {
				start = end
			}
			var end time.Time
			if !until.IsZero() {
				loc, err := time.LoadLocation(tz)
				if err != nil {
					loc = time.UTC
				}
				end = time.Date(until.Year(), until.Month(), until.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
				if !end.After(start) {
					return Err(http.StatusUnprocessableEntity, "MEMBERSHIP_UNTIL", "the end date is before the membership would begin")
				}
				if end.After(start.AddDate(0, membershipMaxMonths, 1)) {
					return ErrValidation("one record is a year at most")
				}
			} else {
				end = start.AddDate(0, in.Months, 0)
			}
			var rid int64
			if err := tx.QueryRow(ctx, `INSERT INTO branch_memberships (branch_id, kind, starts_at, ends_at, pay_note, note, created_by)
				VALUES ($1,$2,$3,$4,$5,$6,NULLIF($7,0)) RETURNING id`, id, in.Kind, start, end, in.PayNote, in.Note, actor.ID).Scan(&rid); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `DELETE FROM membership_asks WHERE branch_id = $1`, id); err != nil {
				return err
			}
			if err := adminAudit(ctx, tx, actor, "membership.open", "branch", id, map[string]any{
				"record": rid, "kind": in.Kind, "starts_at": start, "ends_at": end, "months": in.Months, "until": in.Until,
				"pay_note": in.PayNote, "note": in.Note}); err != nil {
				return err
			}
			out = append(out, MembershipOpened{id, start, end})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	// the store's panels see it at once (no new sign-in, §7.4)
	stickerCache.clear()
	return out, nil
}

// AdminStopMembership ends a store's membership now: every record that has
// not ended yet is stopped, with the reason (§8.4).
func (a *App) AdminStopMembership(ctx context.Context, actor AdminActor, branchID int64, reason string) (int, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return 0, ErrValidation("write the reason")
	}
	if len([]rune(reason)) > membershipNoteMax {
		return 0, ErrValidation("the reason is 300 characters at most")
	}
	var n int
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM branches WHERE id = $1 FOR UPDATE`, branchID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `UPDATE branch_memberships SET stopped_at = now(), stop_reason = $2, stopped_by = NULLIF($3, 0)
			WHERE branch_id = $1 AND stopped_at IS NULL AND ends_at > now() RETURNING id`, branchID, reason, actor.ID)
		if err != nil {
			return err
		}
		ids, err := scanIDs(rows)
		if err != nil {
			return err
		}
		n = len(ids)
		if n == 0 {
			return ErrInvalidState("the store has no membership to stop")
		}
		return adminAudit(ctx, tx, actor, "membership.stop", "branch", branchID, map[string]any{"records": ids, "reason": reason})
	})
	if err == nil {
		stickerCache.clear()
	}
	return n, err
}

// AdminSetMembershipSettings changes the words about the price and the WeChat.
func (a *App) AdminSetMembershipSettings(ctx context.Context, actor AdminActor, in MembershipSettings) error {
	in.PriceNote, in.WeChat = strings.TrimSpace(in.PriceNote), strings.TrimSpace(in.WeChat)
	if len([]rune(in.PriceNote)) > 500 || len([]rune(in.WeChat)) > 60 {
		return ErrValidation("too long")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO membership_settings (id, price_note, wechat, updated_by, updated_at) VALUES (1, $1, $2, NULLIF($3, 0), now())
			ON CONFLICT (id) DO UPDATE SET price_note = $1, wechat = $2, updated_by = NULLIF($3, 0), updated_at = now()`,
			in.PriceNote, in.WeChat, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "membership.settings", "membership", 1, in)
	})
}

// MerchantMemberships is the membership of a merchant's stores (the
// merchant's page in the platform's back office).
func (a *App) MerchantMemberships(ctx context.Context, merchantID int64) ([]AdminMembershipRow, error) {
	l, err := a.AdminMemberships(ctx, MembershipFilter{MerchantID: merchantID})
	if err != nil {
		return nil, err
	}
	return l.Items, nil
}

// ---- the reminders (Q25) ----

// RemindMemberships writes to the stores whose membership ends in 7 days
// and in 1 day, in their platform messages, once each.
func (a *App) RemindMemberships(ctx context.Context) (int, error) {
	now := time.Now()
	rows, err := a.DB.Query(ctx, `SELECT DISTINCT b.id, b.name, b.timezone FROM branch_memberships m JOIN branches b ON b.id = m.branch_id
		WHERE b.deleted_at IS NULL AND m.stopped_at IS NULL AND m.starts_at <= now() AND m.ends_at > now()
			AND m.ends_at <= now() + interval '8 days'`)
	if err != nil {
		return 0, err
	}
	type due struct {
		id       int64
		name, tz string
	}
	var list []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.id, &d.name, &d.tz); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	sent := 0
	for _, d := range list {
		spans, err := memberSpans(ctx, a.DB, d.id)
		if err != nil {
			return sent, err
		}
		end := chainEnd(spans, now)
		if end.IsZero() {
			continue
		}
		left := end.Sub(now)
		days := 0
		for _, n := range membershipRemindDays {
			if left <= time.Duration(n)*24*time.Hour {
				days = n
			}
		}
		if days == 0 {
			continue
		}
		// mark first: two workers do not both send it
		tag, err := a.DB.Exec(ctx, `INSERT INTO membership_reminders (branch_id, ends_at, days) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
			d.id, end, days)
		if err != nil {
			return sent, err
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		if err := a.sendPlatformNote(ctx, d.id, membershipReminderText(end, now, d.tz)); err != nil {
			// not sent: the mark goes, so the next round tries again
			// (review 58fcf7d L45)
			log.Printf("membership: reminder to store %d: %v", d.id, err)
			if _, err := a.DB.Exec(ctx, `DELETE FROM membership_reminders WHERE branch_id=$1 AND ends_at=$2 AND days=$3`,
				d.id, end, days); err != nil {
				return sent, err
			}
			continue
		}
		sent++
	}
	return sent, nil
}

// membershipReminderText says when the membership ends by the store's
// calendar: today, tomorrow, or in so many days (the reminder goes out up to
// 7 days before, not just on the 7th).
func membershipReminderText(end, now time.Time, tz string) string {
	if loc, err := time.LoadLocation(tz); err == nil {
		end, now = end.In(loc), now.In(loc)
	}
	ey, em, ed := end.Date()
	ny, nm, nd := now.Date()
	n := int(math.Round(time.Date(ey, em, ed, 0, 0, 0, 0, time.UTC).Sub(time.Date(ny, nm, nd, 0, 0, 0, 0, time.UTC)).Hours() / 24))
	when, en := fmt.Sprintf("%d 天后", n), fmt.Sprintf("in %d days", n)
	switch {
	case n <= 0:
		when, en = "今天", "today"
	case n == 1:
		when, en = "明天", "tomorrow"
	}
	return fmt.Sprintf("【商家会员】本店的商家会员%s（%s）到期，到期后不能再发动图，已经发出去的照常显示。续期请在“设置 → 商家会员”联系平台。\n"+
		"[Store membership] Your store membership ends %s (%s). After that you can no longer send GIFs; those already sent stay. To renew, contact the platform in Settings → Store membership.",
		when, end.Format("2006-01-02 15:04"), en, end.Format("2006-01-02 15:04"))
}
