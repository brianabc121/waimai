package app

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
)

// 商家端普通版和进阶功能第三批① (docs/MERCHANT_FEATURES_DESIGN.md §8, GJ9,
// GJ10, §21.9): the system's suggestion of one feature to turn on, worked
// out from the store's last days at most once a day, and the common sets
// of features turned on at once.

// FeatureTip is the one feature suggested to a store's owner today (GJ9):
// Why is which of its reasons it says and Nums the numbers of it (deliveries
// [42]: 每天约 42 张外卖单), Page the page it is told on once besides 进阶功能.
type FeatureTip struct {
	Feature  string `json:"feature"`
	Why      string `json:"why"`
	Nums     []int  `json:"nums"`
	Page     string `json:"page"`
	PageSeen bool   `json:"page_seen"`
}

// tipRule suggests a feature when its query says so (§8.1). The query has
// the store as $1 and answers whether, which reason (the words of it,
// gjt.w.<why>) and its numbers. The numbers are the ones of §8.1; the rules
// go in its order.
type tipRule struct {
	key, page string
	sql       string
}

const (
	tipLive = `o.branch_id = $1 AND o.deleted_at IS NULL AND o.acceptance_status NOT IN ('rejected', 'cancelled')`
	// the most riders out with orders on one day of the last 7
	tipRiders = `(SELECT COALESCE(max(n), 0)::int FROM (SELECT count(DISTINCT t.rider_id) n FROM delivery_tasks t
		WHERE t.branch_id = $1 AND t.assigned_at > now() - interval '7 days' GROUP BY date_trunc('day', t.assigned_at)) x)`
	// the people working in the store, its owners not counted
	tipStaff = `(SELECT count(*)::int FROM user_branch_roles r JOIN users u ON u.id = r.user_id AND u.active
		WHERE r.branch_id = $1 AND r.role <> 'owner')`
	// the customers with at least %d orders in the last 30 days
	tipRegulars = `(SELECT count(*)::int FROM (SELECT 1 FROM orders o WHERE ` + tipLive + `
		AND o.created_at > now() - interval '30 days' AND COALESCE(o.customer_id::text, NULLIF(o.customer_phone, '')) IS NOT NULL
		GROUP BY COALESCE(o.customer_id::text, NULLIF(o.customer_phone, '')) HAVING count(*) >= `
)

var tipRules = []tipRule{
	// 配送调度: about 30 deliveries a day, or 3 riders out on one day
	{"dispatch", "orders", `SELECT d >= 30 OR r >= 3, CASE WHEN d >= 30 THEN 'deliveries' ELSE 'riders' END,
		CASE WHEN d >= 30 THEN ARRAY[d] ELSE ARRAY[r] END FROM (SELECT (SELECT count(*)::int / 7 FROM orders o WHERE ` + tipLive + `
		AND o.service_type = 'delivery' AND o.created_at > now() - interval '7 days') d, ` + tipRiders + ` r) x`},
	// 骑手核对后 3 位: 2 riders out on one day
	{"handoff_check", "orders", `SELECT r >= 2, 'riders', ARRAY[r] FROM (SELECT ` + tipRiders + ` r) x`},
	// 排队叫号: 10 pickups in the busiest half hour, or a tea or coffee shop
	{"queue", "orders", `SELECT p >= 10 OR tea, CASE WHEN p >= 10 THEN 'pickups' ELSE 'tea' END, ARRAY[p]
		FROM (SELECT (SELECT COALESCE(max(n), 0)::int FROM (SELECT count(*) n FROM orders o
		WHERE ` + tipLive + ` AND o.service_type = 'pickup' AND o.created_at > now() - interval '7 days'
		GROUP BY floor(extract(epoch FROM o.created_at) / 1800)) y) p,
		(SELECT business_type = 'tea' FROM branches WHERE id = $1) tea) x`},
	// 后厨分工: 50 goods and 2 people in the kitchen
	{"kitchen_plus", "menu", `SELECT i >= 50 AND k >= 2, 'kitchen', ARRAY[i, k] FROM (SELECT (SELECT count(*)::int FROM menu_items
		WHERE branch_id = $1 AND NOT archived) i, (SELECT count(*)::int FROM user_branch_roles WHERE branch_id = $1 AND role = 'kitchen') k) x`},
	// 库存: sold out by hand 10 times in a week
	{"stock", "menu", `SELECT n >= 10, 'sold_out', ARRAY[n] FROM (SELECT count(*)::int n FROM item_sale_log WHERE branch_id = $1
		AND change = 'sold_out' AND by_user IS NOT NULL AND at > now() - interval '7 days') x`},
	// 培训手册、每日清单: 5 people; 员工排班、申请审批: 8
	{"training", "staff", `SELECT n >= 5, 'staff', ARRAY[n] FROM (SELECT ` + tipStaff + ` n) x`},
	{"checklists", "staff", `SELECT n >= 5, 'staff', ARRAY[n] FROM (SELECT ` + tipStaff + ` n) x`},
	{"rota", "staff", `SELECT n >= 8, 'staff', ARRAY[n] FROM (SELECT ` + tipStaff + ` n) x`},
	{"requests", "staff", `SELECT n >= 8, 'staff', ARRAY[n] FROM (SELECT ` + tipStaff + ` n) x`},
	// 充值送: 20 customers with 3 orders in 30 days
	{"stored", "orders", `SELECT n >= 20, 'regulars3', ARRAY[n] FROM (SELECT ` + tipRegulars + `3) y) n) x`},
	// 外卖平台录单: orders from a platform, or a platform's name in the settings
	{"platform", "orders", `SELECT n > 0 OR p, CASE WHEN n > 0 THEN 'platform_orders' ELSE 'platform_names' END, ARRAY[n]
		FROM (SELECT count(*)::int n, EXISTS (SELECT 1 FROM branch_platforms WHERE branch_id = $1) p FROM orders o WHERE ` + tipLive + `
		AND o.platform_id IS NOT NULL AND o.created_at > now() - interval '30 days') x`},
	// 优惠活动和券: once it takes orders (the opening guide's 接下来可以做 first)
	{"promos", "orders", `SELECT opened_at IS NOT NULL, 'opened', '{}'::int[] FROM branches WHERE id = $1`},
	// 会员管理: 20 customers with 2 orders in 30 days
	{"members", "orders", `SELECT n >= 20, 'regulars2', ARRAY[n] FROM (SELECT ` + tipRegulars + `2) y) n) x`},
	// 骑手位置: 3 riders out on one day
	{"riders", "orders", `SELECT r >= 3, 'riders', ARRAY[r] FROM (SELECT ` + tipRiders + ` r) x`},
}

func featureTipPage(key string) string {
	for _, r := range tipRules {
		if r.key == key {
			return r.page
		}
	}
	return ""
}

// tipToday is the store's day in its own time zone.
const tipToday = `(now() AT TIME ZONE b.timezone)::date`

// WorkFeatureTip is today's suggestion of the store (GJ9), worked out when
// the owner first comes today; nil when there is none.
func (a *App) WorkFeatureTip(ctx context.Context, branchID int64) (*FeatureTip, error) {
	var tip *FeatureTip
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// one at a time for a store: two tabs opening at once work it out once
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('feature_tip:' || $1::bigint::text, 0))`, branchID); err != nil {
			return err
		}
		var today bool
		var feature *string
		t := FeatureTip{Nums: []int{}}
		err := tx.QueryRow(ctx, `SELECT t.day = `+tipToday+`, t.feature, t.why, t.nums, t.page_seen
			FROM branches b JOIN branch_feature_tips t ON t.branch_id = b.id WHERE b.id = $1`, branchID).
			Scan(&today, &feature, &t.Why, &t.Nums, &t.PageSeen)
		if err != nil && !isNoRows(err) {
			return err
		}
		if today {
			if feature != nil && a.tipStill(ctx, tx, branchID, *feature) {
				t.Feature, t.Page = *feature, featureTipPage(*feature)
				tip = &t
			}
			return nil
		}
		if tip, err = a.workTip(ctx, tx, branchID); err != nil {
			return err
		}
		var f *string
		why, nums := "", []int{}
		if tip != nil {
			f, why, nums = &tip.Feature, tip.Why, tip.Nums
			if _, err := tx.Exec(ctx, `INSERT INTO branch_feature_tip_log (branch_id, feature, act) VALUES ($1, $2, 'tip')`,
				branchID, tip.Feature); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO branch_feature_tips (branch_id, day, feature, why, nums)
			SELECT $1, `+tipToday+`, $2, $3, $4 FROM branches b WHERE b.id = $1
			ON CONFLICT (branch_id) DO UPDATE SET day = excluded.day, feature = excluded.feature, why = excluded.why,
				nums = excluded.nums, page_seen = false, worked_at = now()`, branchID, f, why, nums)
		return err
	})
	return tip, err
}

// tipStill says a feature can still be suggested: the store has it, it is
// off, the platform offers it, the head office has not locked it, and the
// owner has not said 不用了 to it in the last 30 days.
func (a *App) tipStill(ctx context.Context, q Querier, branchID int64, key string) bool {
	def, ok := featureOf(key)
	if !ok {
		return false
	}
	st, err := featStoreAt(ctx, q, branchID)
	if err != nil || !st.has(def) || a.featureBars(ctx).hides(key, false) {
		return false
	}
	var fine bool
	err = q.QueryRow(ctx, `SELECT NOT feature_on($1, $2) AND NOT `+featureLockedSQL("$1", "$2")+`
		AND NOT EXISTS (SELECT 1 FROM branch_feature_tip_log l WHERE l.branch_id = $1 AND l.feature = $2 AND l.act = 'no'
			AND l.at > now() - interval '30 days')`, branchID, key).Scan(&fine)
	return err == nil && fine
}

// workTip goes through the rules in their order and stops at the first
// that holds for a feature still to suggest.
func (a *App) workTip(ctx context.Context, q Querier, branchID int64) (*FeatureTip, error) {
	for _, r := range tipRules {
		if !a.tipStill(ctx, q, branchID, r.key) {
			continue
		}
		var yes bool
		var why string
		nums := []int{}
		if err := q.QueryRow(ctx, r.sql, branchID).Scan(&yes, &why, &nums); err != nil {
			return nil, err
		}
		if yes {
			return &FeatureTip{Feature: r.key, Why: why, Nums: nums, Page: r.page}, nil
		}
	}
	return nil, nil
}

// FeatureTipAct is what the owner does with today's suggestion: seen (told
// on its page, not again there), look (看看: to its card on 进阶功能) or no
// (不用了: not for 30 days, and nothing else today).
func (a *App) FeatureTipAct(ctx context.Context, u *User, branchID int64, act string) error {
	if !slices.Contains([]string{"seen", "look", "no"}, act) {
		return ErrNotFound
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var feature *string
		err := tx.QueryRow(ctx, `SELECT feature FROM branch_feature_tips WHERE branch_id = $1 FOR UPDATE`, branchID).Scan(&feature)
		if isNoRows(err) || (err == nil && feature == nil) {
			return Err(http.StatusConflict, "NO_TIP", "nothing is suggested today")
		} else if err != nil {
			return err
		}
		switch act {
		case "seen":
			_, err = tx.Exec(ctx, `UPDATE branch_feature_tips SET page_seen = true WHERE branch_id = $1`, branchID)
			return err
		case "look":
			_, err = tx.Exec(ctx, `UPDATE branch_feature_tips SET page_seen = true WHERE branch_id = $1`, branchID)
		default:
			_, err = tx.Exec(ctx, `UPDATE branch_feature_tips SET feature = NULL, why = '', nums = '{}' WHERE branch_id = $1`, branchID)
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO branch_feature_tip_log (branch_id, feature, act, by_user) VALUES ($1, $2, $3, $4)`,
			branchID, *feature, act, u.ID)
		return err
	})
}

// roleTipSQL reads, for the sign-in, today's suggestion of a store its
// owner has not been told on its page yet, or that none is worked out
// today (due): the back office works it out then (POST features/tip).
func roleTipSQL(b, role string) string {
	return `CASE WHEN ` + role + ` = 'owner' THEN (SELECT jsonb_build_object('due', t.day IS DISTINCT FROM (now() AT TIME ZONE ` + b + `.timezone)::date,
		'feature', CASE WHEN NOT t.page_seen AND NOT feature_on(` + b + `.id, t.feature) THEN t.feature END, 'why', COALESCE(t.why, ''),
		'nums', COALESCE(t.nums, '{}'))
		FROM (SELECT 1) one LEFT JOIN branch_feature_tips t ON t.branch_id = ` + b + `.id) END`
}

// roleTip is what roleTipSQL read.
type roleTip struct {
	Due     bool    `json:"due"`
	Feature *string `json:"feature"`
	Why     string  `json:"why"`
	Nums    []int   `json:"nums"`
}

// put sets the sign-in's suggestion: due, or the one to tell on its page.
func (t *roleTip) put(f *RoleFeatures) {
	if t == nil || f == nil {
		return
	}
	f.TipDue = t.Due
	if !t.Due && t.Feature != nil && !slices.Contains(f.None, *t.Feature) {
		f.Tip = &FeatureTip{Feature: *t.Feature, Why: t.Why, Nums: t.Nums, Page: featureTipPage(*t.Feature)}
		if f.Tip.Nums == nil {
			f.Tip.Nums = []int{}
		}
	}
}

// FeatureCombo is one of the common sets (§8.2, GJ10): the features of it
// this store has, and whether they are all on.
type FeatureCombo struct {
	Key      string   `json:"key"`
	Features []string `json:"features"`
	On       bool     `json:"on"`
}

// featureCombos are the common sets, in the page's order. A store has the
// features of a set it has; a set with none of them is not shown (a salon
// has no riders, a shop sells no packs).
var featureCombos = []struct {
	key  string
	keys []string
}{
	{"riders", []string{"dispatch", "riders", "handoff_check", "rider_chat"}},
	{"staff", []string{"training", "checklists", "rota", "requests", "attendance", "roles"}},
	{"stock", []string{"stock"}},
	{"regulars", []string{"members", "promos", "stored", "card_sends", "groups"}},
	{"packs", []string{"packs", "commission"}},
}

// combosOf makes the sets from the store's page.
func combosOf(f *Features) []FeatureCombo {
	out := []FeatureCombo{}
	for _, c := range featureCombos {
		fc := FeatureCombo{Key: c.key, Features: []string{}, On: true}
		for _, k := range c.keys {
			i := slices.IndexFunc(f.Features, func(s FeatureState) bool { return s.Key == k })
			// one the platform does not offer any more, and off here, is not listed
			if i < 0 {
				continue
			}
			fc.Features = append(fc.Features, k)
			fc.On = fc.On && f.Features[i].On
		}
		if len(fc.Features) > 0 {
			out = append(out, fc)
		}
	}
	return out
}

// ComboSkip is a feature of a set that was not turned on, and why: locked
// by the head office, not offered by the platform, or not ready (见面点
// with no place on the map).
type ComboSkip struct {
	Key  string `json:"key"`
	Code string `json:"code"`
}

// ComboResult is the page after a set was turned on, with what was not.
type ComboResult struct {
	*Features
	Skipped []ComboSkip `json:"skipped"`
}

// TurnOnCombo turns on the features of a set that are off (GJ10), each as
// the owner's own switch would with what it needs (GJ23), the source 常用
// 组合; one that cannot be turned on is skipped and said.
func (a *App) TurnOnCombo(ctx context.Context, u *User, branchID int64, key string) (*ComboResult, error) {
	i := slices.IndexFunc(featureCombos, func(c struct {
		key  string
		keys []string
	}) bool {
		return c.key == key
	})
	if i < 0 {
		return nil, ErrNotFound
	}
	page, err := a.FeaturesOf(ctx, branchID)
	if err != nil {
		return nil, err
	}
	out := &ComboResult{Skipped: []ComboSkip{}}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		for _, k := range featureCombos[i].keys {
			j := slices.IndexFunc(page.Features, func(s FeatureState) bool { return s.Key == k })
			if j < 0 || page.Features[j].On {
				continue
			}
			sp, err := tx.Begin(ctx)
			if err != nil {
				return err
			}
			if err := a.switchFeature(ctx, sp, branchID, k, true, u.ID, "combo"); err != nil {
				_ = sp.Rollback(ctx)
				var refused *Error
				if errors.As(err, &refused) {
					out.Skipped = append(out.Skipped, ComboSkip{Key: k, Code: refused.Code})
					continue
				}
				return err
			}
			if err := sp.Commit(ctx); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if out.Features, err = a.FeaturesOf(ctx, branchID); err != nil {
		return nil, err
	}
	return out, nil
}
