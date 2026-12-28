package app

// The platform's tab "黄页" in the community desk (docs/YELLOW_PAGES_DESIGN.md
// §13): entries waiting for a look, reported, folded, all. An entry's own
// case is its post's (approved or taken down there, DecideCase), so here
// are the list, changing what the platform may change of one (its category,
// 平台核实, folding it), keeping one from listing, the categories, the
// rules and the countries' switches (yp.go).

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// AdminYp is one row of the tab: all of an entry, its numbers too.
type AdminYp struct {
	YpCard
	ID         int64             `json:"id"`
	State      string            `json:"state"`
	FoldWhy    string            `json:"fold_why,omitempty"`
	Intro      string            `json:"intro"`
	Price      string            `json:"price_note,omitempty"`
	Address    string            `json:"address,omitempty"`
	Phones     []ypPhone         `json:"phones"`
	Messengers map[string]string `json:"messengers"`
	Website    string            `json:"website,omitempty"`
	Country    string            `json:"country"`
	Verified   bool              `json:"verified"`
	PostID     int64             `json:"post_id"`
	PostStatus string            `json:"post_status"`
	Held       bool              `json:"held"`
	CreatedAt  time.Time         `json:"created_at"`
	ChangedAt  *time.Time        `json:"changed_at,omitempty"`
	// who keeps it (登记人) and who listed it for someone else (推荐一家)
	Keeper *AdminYpWho `json:"keeper,omitempty"`
	Adder  *AdminYpWho `json:"adder,omitempty"`
	// its post's open case, why, and how much it was reported
	CaseID  int64    `json:"case_id,omitempty"`
	Sources []string `json:"sources"`
	Reports float64  `json:"reports"`
	// what people said is wrong, open, by reason, and the yellow bar's end (HY33)
	FlagCounts map[string]int `json:"flag_counts,omitempty"`
	FlagUntil  *time.Time     `json:"flag_until,omitempty"`
	// ByPlatform: the platform's own (HY61), Due when not checked for 90
	// days; ConfirmedAt: last said to be still there
	ByPlatform  bool      `json:"by_platform,omitempty"`
	Due         bool      `json:"due,omitempty"`
	ConfirmedAt time.Time `json:"confirmed_at"`
	// Imported: put in by the platform's key and nobody claimed it (YY63);
	// Due then when not checked yet, or not for 180 days (YY67)
	Imported bool `json:"imported,omitempty"`
}

// AdminYpWho is a customer as the tab names them.
type AdminYpWho struct {
	ID       int64  `json:"id"`
	Handle   string `json:"handle"`
	Nickname string `json:"nickname"`
	// their entries taken down in 90 days; kept from listing until
	Removed      int        `json:"removed"`
	BlockedUntil *time.Time `json:"blocked_until,omitempty"`
}

// AdminYpList is a page of the tab.
type AdminYpList struct {
	Entries []*AdminYp `json:"entries"`
	More    bool       `json:"more"`
	// the tabs' numbers
	Review   int `json:"review"`
	Reported int `json:"reported"`
	Folded   int `json:"folded"`
	// 报错多的 (flags open or the yellow bar), 号码投诉 open, 认领申请 waiting (HY56)
	Flagged int `json:"flagged"`
	Numbers int `json:"numbers"`
	Claims  int `json:"claims"`
	// the platform's own entries and 常用电话 due to be checked again (HY60, HY61)
	Platform int `json:"platform"`
	Hotlines int `json:"hotlines"`
	// 待核实: the ones put in not checked yet or not for 180 days (YY63,
	// YY67); 导入: the ones that may be there already, waiting (YY65)
	Imported int `json:"imported"`
	Imports  int `json:"imports"`
}

// ypImportDueSQL: one the platform put in to be checked (e, YY63, YY67; $n the days).
func ypImportDueSQL(arg string) string {
	return `(e.ops_src IS NOT NULL AND e.customer_id IS NULL AND e.branch_id IS NULL
		AND (NOT e.verified OR e.confirmed_at < now() - make_interval(days => ` + arg + `)))`
}

const ypFlaggedSQL = `(e.flag_until IS NOT NULL OR EXISTS (SELECT 1 FROM yp_flags f WHERE f.entry_id = e.id AND f.status = 'open'))`

const ypReportedSQL = `EXISTS (SELECT 1 FROM moderation_cases c WHERE c.target_kind = 'post' AND c.target_id = e.post_id AND c.status = 'open'
	AND 'report' = ANY(c.sources))`

// AdminYps lists the tab: review (its post waits), reported (an open case
// a report opened), folded, all; Q looks in the name, the code, a number,
// the keeper's handle.
func (a *App) AdminYps(ctx context.Context, tab, q, country string, offset int) (*AdminYpList, error) {
	if offset < 0 || offset > 5000 {
		return nil, ErrValidation("offset out of range")
	}
	args := []any{}
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	where := `e.status <> 'deleted'`
	switch tab {
	case "", "review":
		where += ` AND p.status IN ('pending', 'checking')`
	case "reported":
		where += ` AND ` + ypReportedSQL
	case "folded":
		where += ` AND (e.status = 'folded' OR p.status = 'folded')`
	case "flagged":
		where += ` AND ` + ypFlaggedSQL
	case "platform":
		where += ` AND e.by_admin IS NOT NULL`
	case "imported":
		where += ` AND ` + ypImportDueSQL(arg(opsYpCheckDays))
	case "all":
	default:
		return nil, ErrValidation("review, reported, folded, flagged, platform, imported or all")
	}
	if cc := strings.ToUpper(strings.TrimSpace(country)); cc != "" {
		where += ` AND e.country_code = ` + arg(cc)
	}
	if s := strings.TrimSpace(q); s != "" {
		like := "%" + strings.ReplaceAll(strings.ReplaceAll(s, "%", ""), "_", "") + "%"
		p := arg(like)
		digits := strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, s)
		where += ` AND (e.name ILIKE ` + p + ` OR e.code = upper(` + arg(s) + `) OR EXISTS (SELECT 1 FROM community_profiles cp
			WHERE cp.customer_id IN (e.customer_id, e.added_by) AND cp.handle = ` + arg(s) + `)`
		if len(digits) >= 6 {
			where += ` OR array_to_string(e.phone_keys, ' ') LIKE ` + arg("%"+digits+"%")
		}
		where += `)`
	}
	order := `e.created_at DESC, e.id DESC`
	if tab == "platform" || tab == "imported" {
		// the longest not checked first
		order = `e.confirmed_at, e.id`
	}
	// its post is no longer kept 90 days after it was taken down
	rows, err := a.DB.Query(ctx, `SELECT `+ypCols+`, coalesce(p.held, false)`+ypFrom+` WHERE `+where+` ORDER BY `+order+
		fmt.Sprintf(` LIMIT %d OFFSET %d`, ypPageSize+1, offset), args...)
	if err != nil {
		return nil, err
	}
	type withHeld struct {
		e    *ypRow
		held bool
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (withHeld, error) {
		var w withHeld
		e, err := scanYpWith(r, &w.held)
		w.e = e
		return w, err
	})
	if err != nil {
		return nil, err
	}
	out := &AdminYpList{Entries: []*AdminYp{}}
	if len(list) > ypPageSize {
		list, out.More = list[:ypPageSize], true
	}
	for _, w := range list {
		r, err := a.adminYp(ctx, w.e, w.held)
		if err != nil {
			return nil, err
		}
		out.Entries = append(out.Entries, r)
	}
	if err := a.DB.QueryRow(ctx, `SELECT
			count(*) FILTER (WHERE p.status IN ('pending', 'checking')),
			count(*) FILTER (WHERE `+ypReportedSQL+`),
			count(*) FILTER (WHERE e.status = 'folded' OR p.status = 'folded'),
			count(*) FILTER (WHERE `+ypFlaggedSQL+`),
			(SELECT count(*) FROM yp_number_complaints WHERE status = 'open'),
			(SELECT count(*) FROM yp_claims WHERE status = 'pending'),
			count(*) FILTER (WHERE e.by_admin IS NOT NULL AND e.confirmed_at < now() - make_interval(days => $1)),
			(SELECT count(*) FROM yp_hotlines WHERE checked_at < current_date - $1::int),
			count(*) FILTER (WHERE `+ypImportDueSQL("$2")+`),
			(SELECT count(*) FROM ops_yp_held WHERE status = 'pending')
		`+ypFrom+` WHERE e.status <> 'deleted'`, ypCheckDays, opsYpCheckDays).Scan(&out.Review, &out.Reported, &out.Folded, &out.Flagged, &out.Numbers,
		&out.Claims, &out.Platform, &out.Hotlines, &out.Imported, &out.Imports); err != nil {
		return nil, err
	}
	return out, nil
}

func (a *App) adminYp(ctx context.Context, e *ypRow, held bool) (*AdminYp, error) {
	yr, err := a.ypRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	_, cats, err := ypCategories(ctx, a.DB, true)
	if err != nil {
		return nil, err
	}
	r := &AdminYp{YpCard: *e.card(yr, cats, nil, time.Now()), ID: e.ID, State: e.state(), FoldWhy: e.FoldWhy, Intro: e.Intro, Price: e.PriceNote,
		Address: e.Address, Phones: e.Phones, Messengers: e.Messengers, Website: e.Website, Country: e.Country, Verified: e.Verified,
		PostID: e.PostID, PostStatus: e.PostStatus, Held: held, CreatedAt: e.CreatedAt, ChangedAt: e.ChangedAt, Sources: []string{},
		ByPlatform: e.ByAdmin != 0, Due: e.due(), ConfirmedAt: e.ConfirmedAt, Imported: e.opsKept()}
	if r.Imported {
		r.Due = !e.Verified || time.Since(e.ConfirmedAt) > opsYpCheckDays*24*time.Hour
	}
	if r.Phones == nil {
		r.Phones = []ypPhone{}
	}
	err = a.DB.QueryRow(ctx, `SELECT id, sources, report_score FROM moderation_cases WHERE target_kind = 'post' AND target_id = $1 AND status = 'open'`,
		e.PostID).Scan(&r.CaseID, &r.Sources, &r.Reports)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	if e.FlagUntil != nil {
		r.FlagUntil = e.FlagUntil
	}
	rows, err := a.DB.Query(ctx, `SELECT reason, count(*) FROM yp_flags WHERE entry_id=$1 AND status='open' GROUP BY reason`, e.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			rows.Close()
			return nil, err
		}
		if r.FlagCounts == nil {
			r.FlagCounts = map[string]int{}
		}
		r.FlagCounts[k] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if r.Keeper, err = a.adminYpWho(ctx, e.CustomerID); err != nil {
		return nil, err
	}
	if r.Adder, err = a.adminYpWho(ctx, e.AddedBy); err != nil {
		return nil, err
	}
	return r, nil
}

// AdminYpOf is one entry as the platform sees it, with its post (its talk).
type AdminYpPage struct {
	AdminYp
	Hours YpHours   `json:"hours"`
	Lat   float64   `json:"lat"`
	Lng   float64   `json:"lng"`
	Post  *FeedPost `json:"post,omitempty"`
	// Extra: its other categories' slugs (to change the platform's own with)
	Extra []string `json:"extra"`
}

// AdminYpOf reads one entry for the platform, in any state.
func (a *App) AdminYpOf(ctx context.Context, id int64) (*AdminYpPage, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+ypCols+`, coalesce(p.held, false)`+ypFrom+` WHERE e.id = $1`, id)
	if err != nil {
		return nil, err
	}
	var held bool
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*ypRow, error) { return scanYpWith(r, &held) })
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, errYpNotFound
	}
	e := list[0]
	r, err := a.adminYp(ctx, e, held)
	if err != nil {
		return nil, err
	}
	out := &AdminYpPage{AdminYp: *r, Hours: e.Hours, Lat: e.Lat, Lng: e.Lng, Extra: []string{}}
	if len(e.ExtraCats) > 0 {
		_, cats, err := ypCategories(ctx, a.DB, true)
		if err != nil {
			return nil, err
		}
		for _, id := range e.ExtraCats {
			if c := cats[id]; c != nil {
				out.Extra = append(out.Extra, c.Slug)
			}
		}
	}
	if e.PostID != 0 {
		post, err := a.PostDetail(ctx, PostViewer{Platform: true, Lang: "zh"}, e.PostID)
		if err != nil && err != errPostNotFound {
			return nil, err
		}
		out.Post = post
	}
	return out, nil
}

// AdminYpIn is what the platform changes of an entry: its category (one
// listed in the wrong place), 平台核实 (HY9), folding it (收起来) or
// showing it again; Note says why, for the record.
type AdminYpIn struct {
	Category *string `json:"category"`
	Verified *bool   `json:"verified"`
	Fold     *bool   `json:"fold"`
	Note     string  `json:"note"`
}

// AdminSetYp changes an entry as the platform.
func (a *App) AdminSetYp(ctx context.Context, actor AdminActor, id int64, in AdminYpIn) error {
	in.Note = strings.TrimSpace(in.Note)
	return a.inTx(ctx, func(tx pgx.Tx) error {
		e, err := loadYp(ctx, tx, `e.id = $1`, id, true)
		if err != nil {
			return err
		}
		if e.Status == "deleted" {
			return errYpNotFound
		}
		detail := map[string]any{"note": in.Note}
		if in.Category != nil {
			c, err := ypCategoryBySlug(ctx, tx, *in.Category)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE yp_entries SET category_id=$2, extra_cats=array_remove(extra_cats, $2), updated_at=now() WHERE id=$1`,
				id, c.ID); err != nil {
				return err
			}
			detail["category"] = c.Slug
		}
		if in.Verified != nil {
			if _, err := tx.Exec(ctx, `UPDATE yp_entries SET verified=$2, updated_at=now() WHERE id=$1`, id, *in.Verified); err != nil {
				return err
			}
			detail["verified"] = *in.Verified
		}
		if in.Fold != nil {
			// one folded for another reason too: its keeper brought it back with
			// a tap (review bea0966 B52a-20)
			folds := *in.Fold && (e.Status != "folded" || e.FoldWhy != "platform")
			switch {
			case folds:
				from := map[bool]string{true: e.FoldWhy}[e.Status == "folded"]
				if e.Status == "paused" {
					from = "paused"
				}
				_, err = tx.Exec(ctx, `UPDATE yp_entries SET status='folded', fold_why='platform', fold_from=$2, updated_at=now() WHERE id=$1`, id, from)
			case !*in.Fold && e.Status == "folded" && slices.Contains([]string{"stale", "flags", "unkept"}, e.FoldWhy):
				// the platform says it is there: the yellow bar comes down with it
				err = ypConfirm(ctx, tx, e)
			case !*in.Fold && e.Status == "folded":
				// as it was before the platform folded it: paused, or waiting on its keeper
				_, err = tx.Exec(ctx, `UPDATE yp_entries SET status = CASE fold_from WHEN '' THEN 'live' WHEN 'paused' THEN 'paused' ELSE 'folded' END,
					fold_why = CASE WHEN fold_from IN ('', 'paused') THEN '' ELSE fold_from END, fold_from='', updated_at=now() WHERE id=$1`, id)
			}
			if err != nil {
				return err
			}
			detail["fold"] = *in.Fold
			if folds && e.CustomerID != 0 {
				if err := tell(ctx, tx, e.CustomerID, Message{Kind: "community", Title: "你的黄页暂时收起来了", TitleEn: "Your directory entry is folded for now",
					Body: fmt.Sprintf("「%s」暂时收起来了：%s", e.Name, cutText(in.Note, 200)), BodyEn: fmt.Sprintf("“%s” is folded for now: %s", e.Name, cutText(in.Note, 200)),
					Link: "/me/directory"}); err != nil {
					return err
				}
			}
		}
		return adminAudit(ctx, tx, actor, "yp.set", "yp_entry", id, detail)
	})
}

// ypForever is "for good" of one kept from listing.
var ypForever = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)

// BlockYpKeeper keeps the one who keeps an entry (or listed it for
// someone else) from listing and changing entries for so many days (-1:
// for good, 0: no longer, HY53): ordering goes on as before.
func (a *App) BlockYpKeeper(ctx context.Context, actor AdminActor, id int64, days int, note string) error {
	if days < -1 || days > 365 {
		return ErrValidation("1 to 365 days, -1 for good, 0 to lift it")
	}
	note = strings.TrimSpace(note)
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var keeper, adder int64
		err := tx.QueryRow(ctx, `SELECT coalesce(customer_id, 0), coalesce(added_by, 0) FROM yp_entries WHERE id=$1`, id).Scan(&keeper, &adder)
		if isNoRows(err) {
			return errYpNotFound
		}
		if err != nil {
			return err
		}
		who := keeper
		if who == 0 {
			who = adder
		}
		if who == 0 {
			return Err(http.StatusConflict, "YP_STORE_ENTRY", "a store's entry is the store's business")
		}
		var until any
		switch {
		case days == -1:
			until = ypForever
		case days > 0:
			until = time.Now().Add(time.Duration(days) * 24 * time.Hour)
		}
		if _, err := communityProfile(ctx, tx, who); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE community_profiles SET yp_blocked_until=$2::timestamptz WHERE customer_id=$1`, who, until); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "yp.block", "customer", who, map[string]any{"entry_id": id, "days": days, "note": note})
	})
}

// adminYpWho names a customer for the platform's tabs (nil: none).
func (a *App) adminYpWho(ctx context.Context, id int64) (*AdminYpWho, error) {
	if id == 0 {
		return nil, nil
	}
	w := &AdminYpWho{ID: id}
	err := a.DB.QueryRow(ctx, `SELECT coalesce(p.handle, ''), coalesce(c.nickname, ''),
			(SELECT count(*) FROM yp_entries x JOIN posts xp ON xp.id = x.post_id WHERE (x.customer_id = c.id OR x.added_by = c.id)
				AND xp.status = 'removed' AND xp.gone_at > now() - interval '90 days'),
			p.yp_blocked_until
		FROM customers c LEFT JOIN community_profiles p ON p.customer_id = c.id WHERE c.id=$1`, id).
		Scan(&w.Handle, &w.Nickname, &w.Removed, &w.BlockedUntil)
	if isNoRows(err) {
		return nil, nil
	}
	return w, err
}
