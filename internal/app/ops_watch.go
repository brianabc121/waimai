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

// Watching the platform's accounts (docs/OPS_API_DESIGN.md YY9, YY24,
// YY92): one reported by three people in seven days, or blocked by more
// than one in fifty who saw what it wrote, is paused by itself and only the
// back office lets it write again; the platform hears of it, of a batch
// mostly refused, of a city with more of the accounts' posts than it may
// have, and of a revoked key still tried. Anyone may ask for what an
// account wrote to be taken down: their information, their work.

const (
	opsWatchDays      = 7
	opsWatchReporters = 3
	// more than opsWatchBlockShare per cent of those who saw its posts, and
	// at least opsWatchBlocksLeast of them: one block of ten people is not it
	opsWatchBlockShare  = 2
	opsWatchBlocksLeast = 3
	// a batch with more than opsJobRefusedShare per cent refused, and at
	// least opsJobRefusedLeast, the day it finished
	opsJobRefusedShare = 20
	opsJobRefusedLeast = 5
	// takedowns of one address an hour
	opsTakedownsPerHour = 5
)

var (
	errOpsAccountWatched = Err(http.StatusConflict, "ACCOUNT_WATCHED",
		"the platform paused this account because people reported or blocked it; the back office lets it write again")
	errOpsAccountStopped = Err(http.StatusConflict, "ACCOUNT_STOPPED",
		"the back office paused this account; only the back office lets it write again")
	errOpsTakedownLimit = Err(http.StatusTooManyRequests, "TOO_MANY", "too many requests from here; try again in an hour")
)

// OpsWatchRow is an account's last seven days, as the watch reads them.
type OpsWatchRow struct {
	AccountID int64  `json:"account_id"`
	Name      string `json:"name"`
	PlazaID   int64  `json:"plaza_id"`
	Reporters int    `json:"reporters"`
	Blocks    int    `json:"blocks"`
	// Views: the people who saw what it wrote
	Views int `json:"views"`
	// BlockRate: blocks a thousand people who saw it
	BlockRate float64 `json:"block_rate"`
	Posts     int     `json:"posts"`
	Comments  int     `json:"comments"`
	Watched   bool    `json:"watched"`
}

// over says the account is past what it may be.
func (r OpsWatchRow) over() bool {
	return r.Reporters >= opsWatchReporters || r.Blocks >= opsWatchBlocksLeast && r.Blocks*100 > opsWatchBlockShare*r.Views
}

// why is the pause's reason, in the words the back office reads.
func (r OpsWatchRow) why() string {
	if r.Reporters >= opsWatchReporters {
		return fmt.Sprintf("自动暂停：%d 天内 %d 个人举报", opsWatchDays, r.Reporters)
	}
	return fmt.Sprintf("自动暂停：%d 天内 %d 个人拉黑（看过的 %d 人）", opsWatchDays, r.Blocks, r.Views)
}

// opsWatchRows reads every open account's week: since the week began, or
// since the back office let it write again.
func opsWatchRows(ctx context.Context, q Querier, accountID int64) ([]OpsWatchRow, error) {
	out := []OpsWatchRow{}
	err := rowsEach(ctx, q, `WITH acc AS (
			SELECT c.id, c.nickname, coalesce(p.plaza_id, 0) AS plaza_id, c.ops_watch_at IS NOT NULL AS watched,
				greatest(now() - make_interval(days => $1), coalesce(c.ops_watch_from, '-infinity')) AS since
			FROM customers c LEFT JOIN community_profiles p ON p.customer_id = c.id
			WHERE c.ops_at IS NOT NULL AND c.closed_at IS NULL AND ($2::bigint = 0 OR c.id = $2))
		SELECT a.id, a.nickname, a.plaza_id, a.watched,
			(SELECT count(DISTINCT coalesce(r.customer_id, -r.branch_id)) FROM content_reports r WHERE r.created_at > a.since AND (
				(r.target_kind = 'person' AND r.target_id = a.id)
				OR (r.target_kind = 'post' AND r.target_id IN (SELECT id FROM posts WHERE customer_id = a.id))
				OR (r.target_kind = 'comment' AND r.target_id IN (SELECT id FROM post_comments WHERE customer_id = a.id))
				-- its messages in private chats (ops_chat.go, YY59)
				OR (r.target_kind = 'deal' AND r.target_id IN (SELECT m.id FROM deal_messages m JOIN ops_chats o ON o.thread_id = m.thread_id
					WHERE o.account_id = a.id AND m.sender = 'other')))),
			(SELECT count(*) FROM customer_blocks b WHERE b.blocked_id = a.id AND b.created_at > a.since),
			-- the people who saw what it wrote: post_seen keeps them a week, once a person a day;
			-- and the people it wrote to first in private (YY56)
			(SELECT count(DISTINCT s.who) FROM post_seen s JOIN posts p ON p.id = s.post_id
				WHERE p.customer_id = a.id AND s.kind = 'view' AND s.day >= (a.since AT TIME ZONE '`+opsZone+`')::date)
			+ (SELECT count(*) FROM ops_chats o WHERE o.account_id = a.id AND o.first_by = 'ops' AND o.created_at > a.since),
			(SELECT count(*) FROM posts WHERE customer_id = a.id AND created_at > now() - make_interval(days => $1) AND status <> 'deleted'),
			(SELECT count(*) FROM post_comments WHERE customer_id = a.id AND created_at > now() - make_interval(days => $1))
		FROM acc a ORDER BY a.id`, []any{opsWatchDays, accountID}, func(r pgx.Rows) error {
		var x OpsWatchRow
		if err := r.Scan(&x.AccountID, &x.Name, &x.PlazaID, &x.Watched, &x.Reporters, &x.Blocks, &x.Views, &x.Posts, &x.Comments); err != nil {
			return err
		}
		if x.Views > 0 {
			x.BlockRate = float64(x.Blocks*1000) / float64(x.Views)
		}
		out = append(out, x)
		return nil
	})
	return out, err
}

// RunOpsWatch pauses the accounts past what they may be (the worker's
// ops_watch, every ten minutes). It answers how many it paused.
func (a *App) RunOpsWatch(ctx context.Context) (int, error) {
	rows, err := opsWatchRows(ctx, a.DB, 0)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range rows {
		if r.Watched || !r.over() {
			continue
		}
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE customers SET ops_paused_at = coalesce(ops_paused_at, now()), ops_watch_at = now(), ops_pause_why = $2
				WHERE id = $1 AND ops_watch_at IS NULL AND closed_at IS NULL`, r.AccountID, r.why())
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			n++
			return opsLog(ctx, tx, opsAct{AccountID: r.AccountID, Action: "account.watch_pause", Kind: "account", ObjectID: r.AccountID,
				PlazaID: r.PlazaID, Detail: map[string]any{"reporters": r.Reporters, "blocks": r.Blocks, "views": r.Views}})
		})
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// AdminOpsWatch is every account's week, for the back office's list.
func (a *App) AdminOpsWatch(ctx context.Context) ([]OpsWatchRow, error) {
	return opsWatchRows(ctx, a.DB, 0)
}

// ---- the platform's alerts of the accounts (YY9) ----

// opsAlertHits are the four alerts of the accounts that hold now, each a
// list: the platform reads them all in one line a kind.
func (a *App) opsAlertHits(ctx context.Context) ([]alertHit, error) {
	var hits []alertHit
	// paused by the watch, waiting for the back office
	var watched []string
	if err := rowsEach(ctx, a.DB, `SELECT c.nickname || '（' || c.ops_pause_why || coalesce('，负责人 ' || nullif(u.display_name, ''), '') || '）'
		FROM customers c LEFT JOIN users u ON u.id = c.ops_owner
		WHERE c.ops_at IS NOT NULL AND c.ops_watch_at IS NOT NULL AND c.closed_at IS NULL ORDER BY c.ops_watch_at`, nil, func(r pgx.Rows) error {
		var s string
		err := r.Scan(&s)
		watched = append(watched, s)
		return err
	}); err != nil {
		return nil, err
	}
	if len(watched) > 0 {
		hits = append(hits, alertHit{kind: AlertOpsAccountWatch, facts: map[string]any{"accounts": watched}})
	}
	// a batch mostly refused, the day it finished
	var jobs []string
	if err := rowsEach(ctx, a.DB, `SELECT j.id, k.name, j.total, coalesce((j.counts->>'refused')::int, 0) + coalesce((j.counts->>'duplicate')::int, 0)
		FROM ops_jobs j JOIN ops_keys k ON k.id = j.key_id
		WHERE j.status = 'done' AND NOT j.validate_only AND j.finished_at > now() - interval '1 day' ORDER BY j.id`, nil, func(r pgx.Rows) error {
		var id int64
		var name string
		var total, refused int
		if err := r.Scan(&id, &name, &total, &refused); err != nil {
			return err
		}
		if refused >= opsJobRefusedLeast && refused*100 > opsJobRefusedShare*total {
			jobs = append(jobs, fmt.Sprintf("#%d（密钥「%s」，%d 条拦了 %d 条）", id, name, total, refused))
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if len(jobs) > 0 {
		hits = append(hits, alertHit{kind: AlertOpsJobRefused, facts: map[string]any{"jobs": jobs}})
	}
	// a city with more of the accounts' posts today than it may have
	rules, err := readOpsRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	var over []string
	if err := rowsEach(ctx, a.DB, `SELECT z.name, count(*), coalesce(max(c.real_avg), 0)::float8
		FROM ops_posts o JOIN plazas z ON z.id = o.plaza_id LEFT JOIN ops_caps c ON c.plaza_id = o.plaza_id AND c.day = o.day
		WHERE o.day = $1::date GROUP BY z.id, z.name ORDER BY z.name`, []any{opsDay(time.Now())}, func(r pgx.Rows) error {
		var name string
		var n int
		var avg float64
		if err := r.Scan(&name, &n, &avg); err != nil {
			return err
		}
		if c := rules.cityCap(avg); n > c.Cap {
			over = append(over, fmt.Sprintf("%s（%d 条，上限 %d）", name, n, c.Cap))
		}
		return nil
	}); err != nil {
		return nil, err
	}
	if len(over) > 0 {
		hits = append(hits, alertHit{kind: AlertOpsCityOver, facts: map[string]any{"cities": over}})
	}
	// a revoked key of the platform still tried, or a working one from an
	// address it may not be used from
	var tried []string
	if err := rowsEach(ctx, a.DB, `SELECT k.name, r.code = 'IP_NOT_ALLOWED', count(*), (array_agg(r.ip ORDER BY r.at DESC))[1]
		FROM open_api_requests r JOIN ops_keys k ON k.id = r.ops_key_id
		WHERE r.at > $1 AND r.ops_key_id <> 0 AND r.code IN ('KEY_REVOKED', 'IP_NOT_ALLOWED') GROUP BY k.id, k.name, 2 ORDER BY k.name, 2`,
		[]any{time.Now().Add(-alertKeyWindow)}, func(r pgx.Rows) error {
			var name, ip string
			var from bool
			var n int
			if err := r.Scan(&name, &from, &n, &ip); err != nil {
				return err
			}
			how := "作废以后还在用"
			if from {
				how = "从没登记的地址用"
			}
			tried = append(tried, fmt.Sprintf("「%s」%s %d 次，最近一次来自 %s", name, how, n, ip))
			return nil
		}); err != nil {
		return nil, err
	}
	if len(tried) > 0 {
		hits = append(hits, alertHit{kind: AlertOpsKeyTried, facts: map[string]any{"keys": tried}})
	}
	return hits, nil
}

// ---- 删除请求 (YY92) ----

// OpsTakedownIn is someone asking for what an account wrote to come down:
// a post or a comment by its number, or the account by its page's handle.
type OpsTakedownIn struct {
	Kind   string `json:"kind"` // post, comment, account
	ID     int64  `json:"id"`
	Handle string `json:"handle"`
	// Reason: mine (my information), work (my work)
	Reason string `json:"reason"`
	Body   string `json:"body"`
	Email  string `json:"email"`
	// Website: a field people never see, robots fill in
	Website string `json:"website"`
}

// AddOpsTakedown takes the request, from anyone, signed in or not, and
// puts it at the top of the community's queue.
func (a *App) AddOpsTakedown(ctx context.Context, customerID int64, ip string, in OpsTakedownIn) (int64, error) {
	in.Body, in.Email, in.Handle = strings.TrimSpace(in.Body), strings.TrimSpace(in.Email), strings.TrimSpace(in.Handle)
	switch {
	case !slices.Contains([]string{"post", "comment", "account"}, in.Kind):
		return 0, ErrValidation("a post, a comment or an account")
	case in.Reason != "mine" && in.Reason != "work":
		return 0, ErrValidation("your information, or your work")
	case in.Body == "" || runes(in.Body) > 2000:
		return 0, ErrValidation("say what is yours and where, in at most 2000 characters")
	case runes(in.Email) > 200 || !validEmail(in.Email):
		return 0, ErrValidation("enter a valid email address")
	}
	if in.Website != "" {
		return 0, nil // a robot: told all went well, nothing kept
	}
	ipHash := a.derive("ops-takedown", []byte(ip))
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('ops_takedown:' || $1))`, ipHash); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM ops_takedowns WHERE ip_hash=$1 AND created_at > now() - interval '1 hour'`, ipHash).Scan(&n); err != nil {
			return err
		}
		if n >= opsTakedownsPerHour {
			return errOpsTakedownLimit
		}
		var account, target int64
		var err error
		kind := in.Kind
		switch in.Kind {
		case "post":
			err = tx.QueryRow(ctx, `SELECT p.customer_id, p.id FROM posts p JOIN customers c ON c.id = p.customer_id AND c.ops_at IS NOT NULL
				WHERE p.id = $1 AND p.status NOT IN ('deleted', 'removed')`, in.ID).Scan(&account, &target)
		case "comment":
			err = tx.QueryRow(ctx, `SELECT m.customer_id, m.id FROM post_comments m JOIN customers c ON c.id = m.customer_id AND c.ops_at IS NOT NULL
				WHERE m.id = $1 AND m.status NOT IN ('deleted', 'removed')`, in.ID).Scan(&account, &target)
		default:
			kind = "person"
			err = tx.QueryRow(ctx, `SELECT c.id, c.id FROM community_profiles p JOIN customers c ON c.id = p.customer_id AND c.ops_at IS NOT NULL
				WHERE p.handle = $1 AND c.closed_at IS NULL`, in.Handle).Scan(&account, &target)
		}
		if isNoRows(err) {
			return ErrNotFound // only what an account of the platform wrote
		}
		if err != nil {
			return err
		}
		caseID, err := openCase(ctx, tx, caseIn{Kind: kind, ID: target, CustomerID: account, Source: "ops_takedown", Priority: 1})
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO ops_takedowns (target_kind, target_id, account_id, reason, body, email, customer_id, ip_hash, case_id)
			VALUES ($1, $2, $3, $4, $5, $6, nullif($7, 0), $8, $9) RETURNING id`, in.Kind, target, account, in.Reason, in.Body, in.Email,
			customerID, ipHash, caseID).Scan(&id); err != nil {
			return err
		}
		return opsLog(ctx, tx, opsAct{AccountID: account, Action: "takedown.asked", Kind: in.Kind, ObjectID: target,
			Detail: map[string]any{"takedown": id, "reason": in.Reason}})
	})
	return id, err
}

// OpsTakedown is a request as the back office reads it beside the case.
type OpsTakedown struct {
	ID        int64      `json:"id"`
	Kind      string     `json:"kind"`
	TargetID  int64      `json:"target_id"`
	AccountID int64      `json:"account_id"`
	Account   string     `json:"account"`
	Reason    string     `json:"reason"`
	Body      string     `json:"body"`
	Email     string     `json:"email"`
	CaseID    int64      `json:"case_id"`
	Status    string     `json:"status"`
	Result    string     `json:"result"`
	Overdue   bool       `json:"overdue"`
	HandledAt *time.Time `json:"handled_at"`
	CreatedAt time.Time  `json:"created_at"`
}

// AdminOpsTakedowns lists the requests, those waiting first.
func (a *App) AdminOpsTakedowns(ctx context.Context, status string) ([]OpsTakedown, error) {
	if status != "" && status != "open" && status != "done" {
		return nil, ErrValidation("unknown status")
	}
	out := []OpsTakedown{}
	now := time.Now()
	err := rowsEach(ctx, a.DB, `SELECT t.id, t.target_kind, t.target_id, t.account_id, c.nickname, t.reason, t.body, t.email, coalesce(t.case_id, 0),
			t.status, t.result, t.handled_at, t.created_at
		FROM ops_takedowns t JOIN customers c ON c.id = t.account_id
		WHERE $1 = '' OR ($1 = 'open') = (t.status = 'open')
		ORDER BY t.status = 'open' DESC, t.created_at DESC LIMIT 200`, []any{status}, func(r pgx.Rows) error {
		var x OpsTakedown
		if err := r.Scan(&x.ID, &x.Kind, &x.TargetID, &x.AccountID, &x.Account, &x.Reason, &x.Body, &x.Email, &x.CaseID, &x.Status, &x.Result,
			&x.HandledAt, &x.CreatedAt); err != nil {
			return err
		}
		x.Overdue = x.Status == "open" && workDaysSince(x.CreatedAt, now) >= newsComplaintDays
		out = append(out, x)
		return nil
	})
	return out, err
}

// opsTakedownsDecided answers the requests of a case a person closed: by
// email, what came of it.
func opsTakedownsDecided(ctx context.Context, tx pgx.Tx, actor AdminActor, caseID int64, outcome string) error {
	if outcome == "removed" {
		return opsTakedownsAnswer(ctx, tx, actor.ID, "removed", opsTakenDown, `case_id = $4`, caseID)
	}
	return opsTakedownsAnswer(ctx, tx, actor.ID, "rejected",
		"核实后没有删除：内容不是你的信息或作品，或者已经得到授权。\nNot taken down: it is not your information or work, or it was used with permission.",
		`case_id = $4`, caseID)
}

const opsTakenDown = "已经删除。\nIt was taken down."

// opsTakedownsGone answers the requests about what is gone without anyone
// deciding: the key or the platform took it down, or closed its account.
// where numbers its arguments from $4.
func opsTakedownsGone(ctx context.Context, tx pgx.Tx, where string, args ...any) error {
	return opsTakedownsAnswer(ctx, tx, 0, "removed", opsTakenDown, where, args...)
}

// opsTakedownsAnswer closes the open requests where says (its arguments
// from $4) and answers each by email.
func opsTakedownsAnswer(ctx context.Context, tx pgx.Tx, by int64, status, result, where string, args ...any) error {
	var emails []string
	if err := rowsEach(ctx, tx, `UPDATE ops_takedowns SET status = $1, result = $2, handled_by = nullif($3::bigint, 0), handled_at = now()
		WHERE status = 'open' AND `+where+` RETURNING email`, append([]any{status, result, by}, args...), func(r pgx.Rows) error {
		var e string
		err := r.Scan(&e)
		emails = append(emails, e)
		return err
	}); err != nil {
		return err
	}
	for _, e := range emails {
		body := "你请河马平台删除运营号发布的内容，处理结果：\n" + result + "\n\nYou asked the Hippo platform to take down what one of its accounts wrote. The result is above.\n"
		if err := enqueueMail(ctx, tx, e, "删除请求的处理结果 / The result of your request", body); err != nil {
			return err
		}
	}
	return nil
}
