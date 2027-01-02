package app

// The platform's part of 进阶功能 (docs/MERCHANT_FEATURES_DESIGN.md §11, GJ18,
// §21.8), a block of the platform's 自助开店设置: which features a new store
// of each kind opens with, which ones no store may turn on (不开放) and, for
// those, whether the stores that have one keep it or the platform turns it
// off for them as their owner would (GJ6: one with something in use is
// skipped); and how many stores use each. What a store has is still kept in
// branch_features only (GJ21).

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// featureKinds are the kinds of store a new store's features are set for.
var featureKinds = []string{"goods", "services", "parcel"}

// kindStore is a store of only that kind, for which features it has (GJ2).
func kindStore(kind string) featStore {
	switch kind {
	case "goods":
		return featStore{goods: true, goodsDelivery: true}
	case "services":
		return featStore{services: true}
	case "parcel":
		return featStore{parcel: true}
	}
	return featStore{slim: true}
}

// kindsOf are the kinds a store is, for its new features.
func kindsOf(st featStore) []string {
	out := []string{}
	if st.goods {
		out = append(out, "goods")
	}
	if st.services {
		out = append(out, "services")
	}
	if st.parcel {
		out = append(out, "parcel")
	}
	return out
}

type platformFeature struct {
	newFor            []string
	closed, closedOff bool
}

// platformFeatureCache keeps platform_features for the pages, read again
// every platformFeatureLook; a switch reads the table itself.
type platformFeatureCache struct {
	mu     sync.Mutex
	rows   map[string]platformFeature
	at     time.Time
	failed time.Time
}

const platformFeatureLook = 10 * time.Second

func readPlatformFeatures(ctx context.Context, q Querier) (map[string]platformFeature, error) {
	out := map[string]platformFeature{}
	err := rowsEach(ctx, q, `SELECT feature, new_for, closed, closed_off FROM platform_features`, nil, func(r pgx.Rows) error {
		var k string
		var p platformFeature
		if err := r.Scan(&k, &p.newFor, &p.closed, &p.closedOff); err != nil {
			return err
		}
		out[k] = p
		return nil
	})
	return out, err
}

// platformFeatures is platform_features as it was a few seconds ago.
func (a *App) platformFeatures(ctx context.Context) map[string]platformFeature {
	c := a.platformFeats
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.rows != nil && time.Since(c.at) < platformFeatureLook || time.Since(c.failed) < platformFeatureLook {
		return c.rows
	}
	// read for everybody, not for the request that happens to come first
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	rows, err := readPlatformFeatures(ctx, a.DB)
	if err != nil {
		c.failed = time.Now()
		return c.rows
	}
	c.rows, c.at = rows, time.Now()
	return rows
}

func (a *App) platformFeaturesSaved() {
	c := a.platformFeats
	c.mu.Lock()
	c.rows, c.at, c.failed = nil, time.Time{}, time.Time{}
	c.mu.Unlock()
}

// featureBars are the features the platform keeps from stores: gone ones no
// store sees (消息助手 while the platform's assistant is off, F34), closed
// ones (不开放) a store sees only while it has it on.
type featureBars struct {
	gone, closed []string
}

func (b featureBars) hides(key string, on bool) bool {
	return slices.Contains(b.gone, key) || !on && slices.Contains(b.closed, key)
}

// all are the features no store may turn on now.
func (b featureBars) all() []string {
	out := slices.Concat(b.gone, b.closed)
	sort.Strings(out)
	return slices.Compact(out)
}

func (a *App) featureBars(ctx context.Context) featureBars {
	out := featureBars{gone: []string{}, closed: []string{}}
	if !a.assistCfg().On {
		out.gone = append(out.gone, "assistant")
	}
	if !PayAskOn {
		out.gone = append(out.gone, "pay_ask")
	}
	for k, p := range a.platformFeatures(ctx) {
		if p.closed {
			out.closed = append(out.closed, k)
		}
	}
	sort.Strings(out.closed)
	return out
}

// featureHidden are the features no store may turn on now (featureBars.all).
func (a *App) featureHidden(ctx context.Context) []string { return a.featureBars(ctx).all() }

var errFeatureClosed = Err(http.StatusConflict, "FEATURE_CLOSED", "the platform does not offer this feature now")

// featureClosed reads whether the platform has closed the feature, in the
// switch's transaction.
func featureClosed(ctx context.Context, q Querier, key string) (bool, error) {
	var closed bool
	err := q.QueryRow(ctx, `SELECT COALESCE((SELECT closed FROM platform_features WHERE feature = $1), false)`, key).Scan(&closed)
	return closed, err
}

// newStoreFeatures turns on what the platform has a new store of its kinds
// open with (GJ18), with what those need (GJ23); the store begins basic
// (features_basic). Features the platform keeps from stores are left off.
func (a *App) newStoreFeatures(ctx context.Context, tx pgx.Tx, branchID int64) error {
	return a.defaultFeatures(ctx, tx, branchID, func(featureDef) bool { return true })
}

// newModeFeatures does the same for a store that begins to sell in a way it
// did not (a salon that takes deliveries on, §22.4): what applied to it
// before stays as it is, and so does what it was switched once.
func (a *App) newModeFeatures(ctx context.Context, tx pgx.Tx, branchID int64, was featStore) error {
	var basic bool
	if err := tx.QueryRow(ctx, `SELECT features_basic FROM branches WHERE id=$1`, branchID).Scan(&basic); err != nil || !basic {
		return err // the others have them on anyway
	}
	set := map[string]bool{}
	if err := rowsEach(ctx, tx, `SELECT feature FROM branch_features WHERE branch_id=$1`, []any{branchID}, func(r pgx.Rows) error {
		var k string
		err := r.Scan(&k)
		set[k] = true
		return err
	}); err != nil {
		return err
	}
	return a.defaultFeatures(ctx, tx, branchID, func(d featureDef) bool { return !was.has(d) && !set[d.Key] })
}

func (a *App) defaultFeatures(ctx context.Context, tx pgx.Tx, branchID int64, which func(featureDef) bool) error {
	st, err := featStoreAt(ctx, tx, branchID)
	if err != nil || st.slim {
		return err
	}
	rows, err := readPlatformFeatures(ctx, tx)
	if err != nil {
		return err
	}
	bars := a.featureBars(ctx)
	kinds := kindsOf(st)
	for _, d := range featureCatalog {
		p, ok := rows[d.Key]
		if !ok || p.closed || slices.Contains(bars.gone, d.Key) || !st.has(d) || !which(d) ||
			!slices.ContainsFunc(p.newFor, func(k string) bool { return slices.Contains(kinds, k) }) {
			continue
		}
		// one that is not ready to be on (见面点 with no place yet) stays off
		sp, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		if err := a.switchFeature(ctx, sp, branchID, d.Key, true, 0, "platform"); err != nil {
			_ = sp.Rollback(ctx)
			var refused *Error
			if errors.As(err, &refused) {
				continue
			}
			return err
		}
		if err := sp.Commit(ctx); err != nil {
			return err
		}
	}
	return nil
}

// PlatformFeature is one line of the platform's block (图 08).
type PlatformFeature struct {
	Key   string `json:"key"`
	No    int    `json:"no"`
	Group string `json:"group"`
	Money bool   `json:"money,omitempty"`
	// Kinds: the kinds of store that have it at all (GJ2)
	Kinds     []string `json:"kinds"`
	NewFor    []string `json:"new_for"`
	Closed    bool     `json:"closed"`
	ClosedOff bool     `json:"closed_off"`
	// Gone: the platform's own switch keeps it from every store (消息助手)
	Gone bool `json:"gone,omitempty"`
	// Stores that have it at all, On of them have it on
	Stores int `json:"stores"`
	On     int `json:"on"`
	// turned on and off by owners and head offices in the last 30 days
	Opened30 int `json:"opened_30"`
	Closed30 int `json:"closed_30"`
	// the system's suggestions of it in the last 30 days, and how many
	// owners looked (看看) or said 不用了 (§8.1, §11)
	Tips30  int `json:"tips_30"`
	Looks30 int `json:"looks_30"`
	Nos30   int `json:"nos_30"`
}

// PlatformSkip is a store the platform could not turn a closed feature off
// for (GJ6), or back on.
type PlatformSkip struct {
	Key          string        `json:"key"`
	BranchID     int64         `json:"branch_id"`
	BranchName   string        `json:"branch_name"`
	MerchantName string        `json:"merchant_name"`
	Why          string        `json:"why"`
	Check        *FeatureCheck `json:"check,omitempty"`
}

// PlatformFeatures is the platform's block.
type PlatformFeatures struct {
	Groups    []string          `json:"groups"`
	Kinds     []string          `json:"kinds"`
	Features  []PlatformFeature `json:"features"`
	UpdatedAt *time.Time        `json:"updated_at"`
	UpdatedBy string            `json:"updated_by"`
	// what the last save did to the stores: turned off for them, back on,
	// and those skipped
	TurnedOff int            `json:"turned_off"`
	TurnedOn  int            `json:"turned_on"`
	Skipped   []PlatformSkip `json:"skipped"`
	// Touched: the stores switched, whose open-API reads are forgotten
	Touched []int64 `json:"-"`
}

// PlatformFeaturesOf is the platform's block with how many stores use each.
func (a *App) PlatformFeaturesOf(ctx context.Context) (*PlatformFeatures, error) {
	rows, err := readPlatformFeatures(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &PlatformFeatures{Groups: featureGroups, Kinds: featureKinds, Features: []PlatformFeature{}, Skipped: []PlatformSkip{}}
	if err := a.DB.QueryRow(ctx, `SELECT p.updated_at, COALESCE(nullif(u.display_name, ''), u.username, '')
		FROM platform_features p LEFT JOIN users u ON u.id = p.updated_by ORDER BY p.updated_at DESC LIMIT 1`).
		Scan(&out.UpdatedAt, &out.UpdatedBy); err != nil && !isNoRows(err) {
		return nil, err
	}
	stores, on := map[string]int{}, map[string]int{}
	if err := rowsEach(ctx, a.DB, `SELECT b.service_modes, ARRAY(SELECT k FROM unnest($1::text[]) k WHERE feature_on(b.id, k))
		FROM branches b JOIN merchants m ON m.id = b.merchant_id WHERE b.deleted_at IS NULL AND m.deleted_at IS NULL`,
		[]any{switchableKeys()}, func(r pgx.Rows) error {
			var modes, have []string
			if err := r.Scan(&modes, &have); err != nil {
				return err
			}
			st := featStoreOf(modes)
			for _, d := range featureCatalog {
				if st.has(d) {
					stores[d.Key]++
					if slices.Contains(have, d.Key) {
						on[d.Key]++
					}
				}
			}
			return nil
		}); err != nil {
		return nil, err
	}
	opened, closed := map[string]int{}, map[string]int{}
	if err := rowsEach(ctx, a.DB, `SELECT feature, count(*) FILTER (WHERE enabled), count(*) FILTER (WHERE NOT enabled)
		FROM branch_feature_log WHERE created_at > now() - interval '30 days' AND source NOT IN ('system', 'platform')
		GROUP BY 1`, nil, func(r pgx.Rows) error {
		var k string
		var o, c int
		if err := r.Scan(&k, &o, &c); err != nil {
			return err
		}
		opened[k], closed[k] = o, c
		return nil
	}); err != nil {
		return nil, err
	}
	tips := map[string][3]int{}
	if err := rowsEach(ctx, a.DB, `SELECT feature, count(*) FILTER (WHERE act = 'tip'), count(*) FILTER (WHERE act = 'look'),
		count(*) FILTER (WHERE act = 'no') FROM branch_feature_tip_log WHERE at > now() - interval '30 days' GROUP BY 1`, nil, func(r pgx.Rows) error {
		var k string
		var n [3]int
		if err := r.Scan(&k, &n[0], &n[1], &n[2]); err != nil {
			return err
		}
		tips[k] = n
		return nil
	}); err != nil {
		return nil, err
	}
	gone := a.featureBars(ctx).gone
	for _, d := range featureCatalog {
		p := rows[d.Key]
		f := PlatformFeature{Key: d.Key, No: d.No, Group: d.Group, Money: d.Money, Kinds: []string{}, NewFor: []string{},
			Closed: p.closed, ClosedOff: p.closedOff, Gone: slices.Contains(gone, d.Key),
			Stores: stores[d.Key], On: on[d.Key], Opened30: opened[d.Key], Closed30: closed[d.Key],
			Tips30: tips[d.Key][0], Looks30: tips[d.Key][1], Nos30: tips[d.Key][2]}
		for _, k := range featureKinds {
			if kindStore(k).has(d) {
				f.Kinds = append(f.Kinds, k)
			}
		}
		for _, k := range p.newFor {
			if slices.Contains(f.Kinds, k) {
				f.NewFor = append(f.NewFor, k)
			}
		}
		out.Features = append(out.Features, f)
	}
	return out, nil
}

// PlatformFeatureInput is one line the platform saves.
type PlatformFeatureInput struct {
	Key       string   `json:"key"`
	NewFor    []string `json:"new_for"`
	Closed    bool     `json:"closed"`
	ClosedOff bool     `json:"closed_off"`
}

// SavePlatformFeatures saves the lines given (the others stay as they are).
// A feature closed with 一起关掉 is turned off for the stores that have it,
// as their owner's switch would (GJ6, skipped where something is in use);
// one opened again is turned back on where the platform turned it off.
func (a *App) SavePlatformFeatures(ctx context.Context, actor AdminActor, in []PlatformFeatureInput) (*PlatformFeatures, error) {
	cur, err := readPlatformFeatures(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	next := map[string]platformFeature{}
	for k, p := range cur {
		next[k] = p
	}
	seen := map[string]bool{}
	for _, l := range in {
		def, ok := featureOf(l.Key)
		if !ok || seen[l.Key] {
			return nil, ErrValidation("unknown or repeated feature " + l.Key)
		}
		seen[l.Key] = true
		p := platformFeature{newFor: []string{}, closed: l.Closed, closedOff: l.Closed && l.ClosedOff}
		for _, k := range featureKinds {
			if !slices.Contains(l.NewFor, k) {
				continue
			}
			if !kindStore(k).has(def) {
				return nil, ErrD(http.StatusUnprocessableEntity, "VALIDATION", "this kind of store does not have this feature",
					map[string]any{"key": l.Key, "kind": k})
			}
			p.newFor = append(p.newFor, k)
		}
		if p.closed && len(p.newFor) > 0 {
			return nil, ErrD(http.StatusUnprocessableEntity, "VALIDATION", "a closed feature is not on for new stores",
				map[string]any{"key": l.Key})
		}
		next[l.Key] = p
	}
	// what a new store opens with, it opens with what that needs (GJ23):
	// the platform does not close that
	for _, d := range featureCatalog {
		p := next[d.Key]
		for _, k := range p.newFor {
			for _, r := range d.Requires {
				if rd, _ := featureOf(r); kindStore(k).has(rd) && next[r].closed {
					return nil, ErrD(http.StatusUnprocessableEntity, "VALIDATION", "a feature new stores open with needs this one",
						map[string]any{"key": r, "needed_by": d.Key})
				}
			}
		}
	}
	if err := a.inTx(ctx, func(tx pgx.Tx) error {
		for _, l := range in {
			p := next[l.Key]
			if _, err := tx.Exec(ctx, `INSERT INTO platform_features (feature, new_for, closed, closed_off, updated_by, updated_at)
				VALUES ($1, $2, $3, $4, NULLIF($5::bigint, 0), now())
				ON CONFLICT (feature) DO UPDATE SET new_for = EXCLUDED.new_for, closed = EXCLUDED.closed,
					closed_off = EXCLUDED.closed_off, updated_by = EXCLUDED.updated_by, updated_at = now()`,
				l.Key, p.newFor, p.closed, p.closedOff, actor.ID); err != nil {
				return err
			}
		}
		return adminAudit(ctx, tx, actor, "features.platform", "platform", 0, in)
	}); err != nil {
		return nil, err
	}
	a.platformFeaturesSaved()
	done := &PlatformFeatures{Skipped: []PlatformSkip{}}
	for _, l := range in {
		was, now := cur[l.Key], next[l.Key]
		switch {
		case now.closedOff:
			// every time it is saved so: the stores skipped before are tried again
			if err := a.platformSwitch(ctx, actor, l.Key, false, done); err != nil {
				return nil, err
			}
		case was.closed && !now.closed:
			if err := a.platformSwitch(ctx, actor, l.Key, true, done); err != nil {
				return nil, err
			}
		}
	}
	out, err := a.PlatformFeaturesOf(ctx)
	if err != nil {
		return nil, err
	}
	out.TurnedOff, out.TurnedOn, out.Skipped, out.Touched = done.TurnedOff, done.TurnedOn, done.Skipped, done.Touched
	return out, nil
}

// platformSwitch turns a feature off for every store that has it on (off),
// or back on for the stores whose last switch of it was the platform's off,
// each store in a transaction of its own; a store whose switch is refused
// (in use, needed, not ready) is listed in done.Skipped.
func (a *App) platformSwitch(ctx context.Context, actor AdminActor, key string, on bool, done *PlatformFeatures) error {
	type store struct {
		id             int64
		name, merchant string
	}
	stores := []store{}
	sql := `SELECT b.id, b.name, m.name FROM branches b JOIN merchants m ON m.id = b.merchant_id
		WHERE b.deleted_at IS NULL AND m.deleted_at IS NULL AND feature_on(b.id, $1)
		AND NOT ('hire' = ANY (b.service_modes) OR 'homes' = ANY (b.service_modes)) ORDER BY b.id`
	if on {
		sql = `SELECT b.id, b.name, m.name FROM branches b JOIN merchants m ON m.id = b.merchant_id
			WHERE b.deleted_at IS NULL AND m.deleted_at IS NULL AND NOT feature_on(b.id, $1)
			AND (SELECT l.source = 'platform' AND NOT l.enabled FROM branch_feature_log l
				WHERE l.branch_id = b.id AND l.feature = $1 ORDER BY l.id DESC LIMIT 1) ORDER BY b.id`
	}
	if err := rowsEach(ctx, a.DB, sql, []any{key}, func(r pgx.Rows) error {
		var s store
		if err := r.Scan(&s.id, &s.name, &s.merchant); err != nil {
			return err
		}
		stores = append(stores, s)
		return nil
	}); err != nil {
		return err
	}
	for _, s := range stores {
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			return a.switchFeature(ctx, tx, s.id, key, on, actor.ID, "platform")
		})
		if err == nil {
			if on {
				done.TurnedOn++
			} else {
				done.TurnedOff++
			}
			done.Touched = append(done.Touched, s.id)
			continue
		}
		// a store of another kind now (GJ2): nothing to do there
		if errors.Is(err, ErrNotFound) {
			continue
		}
		skip := PlatformSkip{Key: key, BranchID: s.id, BranchName: s.name, MerchantName: s.merchant}
		var e *Error
		if !errors.As(err, &e) {
			return err
		}
		switch e.Code {
		case "FEATURE_NEEDED":
			skip.Why = "needed"
		case "FEATURE_IN_USE":
			skip.Why = "in_use"
		default:
			skip.Why = "not_ready"
		}
		if c, ok := e.Details.(*FeatureCheck); ok {
			skip.Check = c
		}
		done.Skipped = append(done.Skipped, skip)
	}
	return nil
}

// adminBranchFeatures fills in the stores' 进阶功能 for the merchant's page
// of the platform (图 08): the same as their owners' back offices.
func (a *App) adminBranchFeatures(ctx context.Context, branches []AdminBranch) error {
	if len(branches) == 0 {
		return nil
	}
	ids := make([]int64, len(branches))
	for i, b := range branches {
		ids[i] = b.ID
	}
	type feats struct {
		modes, off, kept []string
	}
	got := map[int64]feats{}
	if err := rowsEach(ctx, a.DB, `SELECT b.id, b.service_modes, ARRAY(SELECT k FROM unnest($2::text[]) k WHERE NOT feature_on(b.id, k)),
		`+featureKeptSQL("b")+` FROM branches b WHERE b.id = ANY($1)`, []any{ids, switchableKeys()}, func(r pgx.Rows) error {
		var id int64
		var f feats
		if err := r.Scan(&id, &f.modes, &f.off, &f.kept); err != nil {
			return err
		}
		got[id] = f
		return nil
	}); err != nil {
		return err
	}
	bars := a.featureBars(ctx)
	for i := range branches {
		f := got[branches[i].ID]
		rf := roleFeatures(f.modes, f.off, nil, f.kept, bars)
		branches[i].Features = rf
		if rf == nil {
			continue
		}
		branches[i].FeaturesOn = []string{}
		st := featStoreOf(f.modes)
		for _, d := range featureCatalog {
			if st.has(d) && !slices.Contains(rf.Off, d.Key) && !slices.Contains(rf.None, d.Key) {
				branches[i].FeaturesOn = append(branches[i].FeaturesOn, d.Key)
			}
		}
	}
	return nil
}
