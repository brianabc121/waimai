package app

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The platform watching its parcel stores (平台集运监控, docs/PARCEL_DESIGN.md
// §6.3, §9, §18): what customers hold at each (the risk of a store that
// runs away with prepaid money), parcels kept long, claims and parcels
// asked for that nobody answers, shipments lost, and lines much slower than
// they promise. A store past a threshold is reminded once a day in its
// platform messages; the platform may take a line off sale.

// Thresholds of the watch (§18).
const (
	watchStaleDays   = 3  // a claim, an ask or a paid return waiting longer
	watchLongDays    = 60 // a parcel in the warehouse longer
	watchLongParcels = 20 // that many such parcels
	watchLostPct     = 3  // lost shipments of the last 90 days, percent
	watchLostMin     = 20 // of at least that many shipments
	watchOnTimePct   = 60 // a line on time less often (with lineStatsMin shipments)
)

// ParcelWatchRow is one parcel store as the platform watches it.
type ParcelWatchRow struct {
	BranchID int64  `json:"branch_id"`
	Name     string `json:"name"`
	Country  string `json:"country"`
	Currency string `json:"currency"`
	Checked  bool   `json:"checked"`
	// Balances is what customers hold at the store: refund balances and
	// stored value (prepaid money).
	Balances int64 `json:"balances"`
	// Stored parcels in the warehouse, LongStored of them kept longer than
	// watchLongDays.
	Stored     int `json:"stored"`
	LongStored int `json:"long_stored"`
	// Problems waiting for their customers; StaleClaims claims open,
	// StaleAsks parcels nobody owns asked for, StaleReturns paid returns
	// not sent, each for longer than watchStaleDays.
	Problems     int `json:"problems"`
	StaleClaims  int `json:"stale_claims"`
	StaleAsks    int `json:"stale_asks"`
	StaleReturns int `json:"stale_returns"`
	// Shipped and Lost: shipments that left the last 90 days, and of them
	// those paid for as lost.
	Shipped int `json:"shipped"`
	Lost    int `json:"lost"`
	// SlowLines are lines on time less than watchOnTimePct of the time.
	SlowLines []WatchLine `json:"slow_lines"`
	// Flags say what is past a threshold: claims, asks, returns, long,
	// lost, slow.
	Flags []string `json:"flags"`
	// Noted is the last day the store was reminded.
	Noted *time.Time `json:"noted"`
}

// WatchLine is a line too often later than it promises.
type WatchLine struct {
	ID      int64   `json:"id"`
	Name    string  `json:"name"`
	DaysMax int     `json:"days_max"`
	Count   int     `json:"count"`
	Median  float64 `json:"median"`
	OnTime  int     `json:"on_time"`
	Active  bool    `json:"active"`
}

// ParcelWatch is the platform's view of every parcel store, those with
// something past a threshold first.
func (a *App) ParcelWatch(ctx context.Context) ([]*ParcelWatchRow, error) {
	rows, err := a.DB.Query(ctx, `SELECT b.id, b.name, b.country_code, b.currency,
		EXISTS (SELECT 1 FROM branch_licences bl JOIN licence_rules lr ON lr.id = bl.rule_id
			WHERE bl.branch_id = b.id AND bl.status = 'verified' AND lr.industry = 'parcel' AND lr.active),
		-- what customers hold at the store, as the check on closing one counts it (W45): cards
		-- of uses too, and in the store's own money only (review 5b80f72 B15b-11)
		COALESCE((SELECT sum(w.balance) FROM wallet_accounts w WHERE w.branch_id = b.id AND w.currency = b.currency
			AND w.kind IN ('store_credit', 'stored_principal', 'stored_bonus', 'pack_principal')), 0),
		(SELECT count(*) FROM parcels p WHERE p.branch_id = b.id AND p.status IN ('stored', 'problem'))::int,
		(SELECT count(*) FROM parcels p WHERE p.branch_id = b.id AND p.status IN ('stored', 'problem')
			AND p.stored_at < now() - make_interval(days => $1))::int,
		(SELECT count(*) FROM parcels p WHERE p.branch_id = b.id AND p.status = 'problem')::int,
		(SELECT count(*) FROM parcel_claims c WHERE c.branch_id = b.id AND c.status = 'open'
			AND c.created_at < now() - make_interval(days => $2))::int,
		(SELECT count(*) FROM parcels p WHERE p.branch_id = b.id AND p.member_id IS NULL AND p.claim_member_id IS NOT NULL
			AND p.claim_at < now() - make_interval(days => $2))::int,
		(SELECT count(*) FROM parcel_shipments s JOIN orders o ON o.id = s.order_id WHERE s.branch_id = b.id AND s.kind = 'return'
			AND s.status = 'ready' AND o.acceptance_status = 'accepted' AND o.paid_at < now() - make_interval(days => $2))::int,
		(SELECT count(*) FROM parcel_shipments s WHERE s.branch_id = b.id AND s.departed_at > now() - interval '90 days')::int,
		(SELECT count(DISTINCT c.order_id) FROM parcel_claims c JOIN parcel_shipments s ON s.order_id = c.order_id
			WHERE c.branch_id = b.id AND c.kind = 'lost' AND c.status = 'paid' AND s.departed_at > now() - interval '90 days')::int,
		(SELECT max(n.day) FROM parcel_watch_notes n WHERE n.branch_id = b.id)
		FROM branches b WHERE 'parcel' = ANY(b.service_modes) AND b.deleted_at IS NULL ORDER BY b.id`, watchLongDays, watchStaleDays)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*ParcelWatchRow, error) {
		w := &ParcelWatchRow{SlowLines: []WatchLine{}, Flags: []string{}}
		return w, r.Scan(&w.BranchID, &w.Name, &w.Country, &w.Currency, &w.Checked, &w.Balances, &w.Stored, &w.LongStored,
			&w.Problems, &w.StaleClaims, &w.StaleAsks, &w.StaleReturns, &w.Shipped, &w.Lost, &w.Noted)
	})
	if err != nil {
		return nil, err
	}
	for _, w := range out {
		if err := slowLines(ctx, a.DB, w); err != nil {
			return nil, err
		}
		w.Flags = watchFlags(w)
	}
	slices.SortStableFunc(out, func(x, y *ParcelWatchRow) int { return len(y.Flags) - len(x.Flags) })
	return out, nil
}

// slowLines fills the store's lines on time too seldom.
func slowLines(ctx context.Context, q Querier, w *ParcelWatchRow) error {
	lines, err := linesOf(ctx, q, w.BranchID, false)
	if err != nil {
		return err
	}
	ids := make([]int64, 0, len(lines))
	for _, l := range lines {
		ids = append(ids, l.ID)
	}
	stats, err := lineStats(ctx, q, ids)
	if err != nil {
		return err
	}
	for _, l := range lines {
		st := stats[l.ID]
		if st == nil || st.OnTime == nil || *st.OnTime >= watchOnTimePct {
			continue
		}
		w.SlowLines = append(w.SlowLines, WatchLine{ID: l.ID, Name: l.Name, DaysMax: l.DaysMax, Count: st.Count, Median: *st.Median,
			OnTime: *st.OnTime, Active: l.Active})
	}
	return nil
}

// watchFlags is what of a store is past a threshold.
func watchFlags(w *ParcelWatchRow) []string {
	f := []string{}
	if w.StaleClaims > 0 {
		f = append(f, "claims")
	}
	if w.StaleAsks > 0 {
		f = append(f, "asks")
	}
	if w.StaleReturns > 0 {
		f = append(f, "returns")
	}
	if w.LongStored >= watchLongParcels {
		f = append(f, "long")
	}
	if w.Shipped >= watchLostMin && w.Lost*100 > w.Shipped*watchLostPct {
		f = append(f, "lost")
	}
	if slices.ContainsFunc(w.SlowLines, func(l WatchLine) bool { return l.Active }) {
		f = append(f, "slow")
	}
	return f
}

// watchTexts are the reminders' lines, one for each flag.
var watchTexts = map[string]string{
	"claims":  "有理赔超过 %d 天没处理，请在“集运 → 理赔”处理",
	"asks":    "有无主包裹的认领超过 %d 天没处理，请在入库台“认领申请”处理",
	"returns": "有顾客付了“退回卖家”超过 %d 天还没寄出",
	"long":    "仓库里有很多包裹放了 60 天以上，请提醒顾客打包或处理",
	"lost":    "最近 90 天丢件偏多，请检查线路和合作方",
	"slow":    "有线路的真实时效经常超过承诺的天数，请改承诺天数或换线路",
}

// NoteParcelStores reminds each parcel store past a threshold, once a day
// (the worker runs it; a day already noted is skipped).
func (a *App) NoteParcelStores(ctx context.Context) (int, error) {
	list, err := a.ParcelWatch(ctx)
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, w := range list {
		if len(w.Flags) == 0 {
			continue
		}
		b, err := a.BranchByID(ctx, w.BranchID)
		if err != nil {
			return sent, err
		}
		day := time.Now().In(b.location()).Format("2006-01-02")
		tag, err := a.DB.Exec(ctx, `INSERT INTO parcel_watch_notes (branch_id, day, flags) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
			w.BranchID, day, w.Flags)
		if err != nil {
			return sent, err
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		lines := []string{"平台集运监控提醒："}
		for _, f := range w.Flags {
			t := watchTexts[f]
			if strings.Contains(t, "%d") {
				t = fmt.Sprintf(t, watchStaleDays)
			}
			lines = append(lines, "· "+t)
		}
		if err := a.sendPlatformNote(ctx, w.BranchID, strings.Join(lines, "\n")); err != nil {
			// not sent: not marked either, tried again on the next round
			// (review 58fcf7d L45); the other stores are still reminded
			log.Printf("parcel watch: note to store %d: %v", w.BranchID, err)
			if _, err := a.DB.Exec(ctx, `DELETE FROM parcel_watch_notes WHERE branch_id=$1 AND day=$2`, w.BranchID, day); err != nil {
				return sent, err
			}
			continue
		}
		sent++
	}
	return sent, nil
}

// StopParcelLine is the platform taking a line off sale (§6.3): the store
// is told why and may put it on again after fixing it.
func (a *App) StopParcelLine(ctx context.Context, lineID int64, reason string, actor AdminActor) error {
	reason = strings.TrimSpace(reason)
	if reason == "" || len([]rune(reason)) > 200 {
		return ErrValidation("say why the line is taken off sale")
	}
	var branchID int64
	var name string
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `UPDATE parcel_lines SET active=false, updated_at=now() WHERE id=$1 RETURNING branch_id, name`, lineID).
			Scan(&branchID, &name)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "parcel.line_stopped", "parcel_line", lineID, map[string]any{"reason": reason})
	})
	if err != nil {
		return err
	}
	if err := a.sendPlatformNote(ctx, branchID, "平台已暂停你的集运线路“"+name+"”："+reason+
		"。改好以后可以在“设置 → 线路和价格”重新开启。"); err != nil {
		return Err(http.StatusAccepted, "NOTE_NOT_SENT", "the line is off sale; the store could not be told: "+err.Error())
	}
	return nil
}
