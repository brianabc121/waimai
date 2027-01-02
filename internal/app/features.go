package app

// 商家端普通版和进阶功能 (docs/MERCHANT_FEATURES_DESIGN.md): a store that
// signs up has the basic back office (普通版, GJ1) and turns on what more it
// wants, one feature at a time, on the 进阶功能 page. Whether a store has a
// feature is kept in one place only, branch_features (GJ21), and read with
// the SQL function feature_on(branch, key).

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// The groups of the page, in its order (§4).
var featureGroups = []string{"main", "order", "delivery", "staff", "members", "plaza", "store"}

// FeatureBlock is something in use that keeps a feature from being turned
// off (GJ6): what (Kind), how many, and the first few of them by name or
// number. Notice ones do not keep it: turning it off does them (在招的职位
// 一起下架).
type FeatureBlock struct {
	Kind   string   `json:"kind"`
	Count  int      `json:"count"`
	Items  []string `json:"items,omitempty"`
	Notice bool     `json:"notice,omitempty"`
}

type featureDef struct {
	Key   string
	No    int // F1–F50 of §4 and §22
	Group string
	// Money: turning it off stops only what is new (GJ7, §16)
	Money bool
	// For: which stores have it (GJ2), see featStore.has
	For string
	// Requires: turned on with it, and turned off only after it (GJ23)
	Requires []string
	// blocks are what is in use (GJ6, the 关掉前 of §4)
	blocks func(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error)
	// onCheck refuses to turn it on
	onCheck func(ctx context.Context, q Querier, branchID int64) error
	// on and off run in the switch's transaction
	on, off func(a *App, ctx context.Context, tx pgx.Tx, branchID int64, actor Actor) error
}

// featureCatalog is every feature, in the order of the page (§4).
var featureCatalog = []featureDef{
	// 八块模块 (§22, brian 2027-01-02): each on its own
	// 堂食下单: staff take a table's order. Off, its desk opens, serves, voids
	// and checks out (§22.2), and the guests order by the code
	{Key: "dine_orders", No: 44, Group: "main", For: "goods", blocks: openTablesWithout("scan_orders")},
	// 扫码下单: guests order at the table, by its code or its tablet
	{Key: "scan_orders", No: 46, Group: "main", For: "goods", blocks: openTablesWithout("dine_orders")},
	// 外卖下单: staff enter a delivery or a pickup for a customer, and add to one
	{Key: "delivery_orders", No: 47, Group: "main", For: "goods"},
	// 客户端下单: customers order on the store's page. Off, they look at the
	// goods there and order with the staff (§22.4)
	{Key: "online_orders", No: 48, Group: "main", For: "goods", blocks: groupCartsOpen},
	// 厨房 (F43, brian 2027-01-02): the kitchen screen and the workbench's
	// stations and packing counter. Off, the order page's 做好了 packs an
	// order and a table's dishes count as being made once sent (§22)
	{Key: "kitchen", No: 43, Group: "main", For: "goods"},
	// 配送 (F45, brian 2027-01-02): the store's own riders, the rider bar over
	// the orders, giving them orders and their workbench. Off, a delivery goes
	// by an outside courier (叫跑腿 is basic, §22.3)
	{Key: "own_riders", No: 45, Group: "main", For: "delivery", Requires: []string{"staff"}, blocks: ridersOut},
	{Key: "stock", No: 17, Group: "main", For: "any", blocks: stockOpen, on: stockOn},
	// 员工: people besides the owner who sign in, and the 员工 page. Off, the
	// owner does it all; nobody is added or let in again (§22.5)
	{Key: "staff", No: 49, Group: "main", For: "any", blocks: staffSigningIn},
	// 商家 API (F35, brian 2027-01-02, §22.6): the keys, the webhooks and the
	// 开放接口 page. Off, which it is until the owner turns it on, a key does
	// not reach the store and nothing is sent about it; the keys are kept
	{Key: "open_api", No: 35, Group: "main", For: "any", blocks: openAPIUse},
	// 点单和订单
	{Key: "platform", No: 1, Group: "order", For: "goods", blocks: platformOrdersOpen},
	{Key: "queue", No: 2, Group: "order", For: "goods_services", blocks: queueWaiting},
	{Key: "kitchen_plus", No: 3, Group: "order", For: "goods", Requires: []string{"kitchen"}, blocks: stationsActive},
	{Key: "scheduled", No: 4, Group: "order", For: "goods"},
	{Key: "baskets", No: 5, Group: "order", For: "goods"},
	{Key: "voids_log", No: 36, Group: "order", For: "goods"},
	{Key: "stats", No: 37, Group: "order", For: "any"},
	// 配送
	{Key: "dispatch", No: 6, Group: "delivery", For: "delivery", Requires: []string{"own_riders"}},
	{Key: "handoff_check", No: 7, Group: "delivery", For: "goods_delivery", Requires: []string{"own_riders"}, on: tellCheckRiders, off: tellCheckRiders},
	{Key: "rider_chat", No: 8, Group: "delivery", For: "rider", Requires: []string{"own_riders"}},
	{Key: "delivery_stats", No: 9, Group: "delivery", For: "goods_delivery"},
	{Key: "riders", No: 38, Group: "delivery", For: "delivery", Requires: []string{"own_riders"}},
	// 员工
	{Key: "training", No: 10, Group: "staff", For: "any", Requires: []string{"staff"}, blocks: examsRunning},
	{Key: "checklists", No: 11, Group: "staff", For: "any", Requires: []string{"staff"}},
	{Key: "rota", No: 12, Group: "staff", For: "any", Requires: []string{"staff"}},
	{Key: "requests", No: 13, Group: "staff", For: "any", Money: true, Requires: []string{"staff"}, blocks: staffRequestsOpen},
	{Key: "work_shifts", No: 14, Group: "staff", For: "any", Money: true, blocks: shiftCountsLeft, on: workShiftsOn, off: workShiftsOff},
	{Key: "hiring", No: 15, Group: "staff", For: "any", blocks: jobsHiring, off: closeStoreJobs},
	{Key: "commission", No: 16, Group: "staff", For: "services", Money: true},
	{Key: "attendance", No: 39, Group: "staff", For: "any", Requires: []string{"staff"}},
	{Key: "roles", No: 40, Group: "staff", For: "any", Requires: []string{"staff"}, blocks: rolesChanged},
	// 会员和营销
	{Key: "members", No: 41, Group: "members", For: "members"},
	{Key: "promos", No: 42, Group: "members", For: "any", Money: true, blocks: promosRunning},
	{Key: "stored", No: 18, Group: "members", For: "goods_services", Money: true, Requires: []string{"members"}, blocks: storedGoing},
	{Key: "packs", No: 19, Group: "members", For: "services", Money: true, Requires: []string{"members"}, blocks: packSalesGoing},
	{Key: "store_credit", No: 20, Group: "members", For: "any", Money: true},
	{Key: "item_promos", No: 21, Group: "members", For: "goods", Money: true, blocks: itemPromosRunning},
	{Key: "card_sends", No: 22, Group: "members", For: "any", Requires: []string{"members"}, blocks: cardSendsGoing},
	{Key: "groups", No: 23, Group: "members", For: "any", blocks: groupsActive},
	{Key: "group_runs", No: 24, Group: "members", For: "goods", Money: true, Requires: []string{"online_orders"}, blocks: groupRunsGoing},
	// 让 TA 帮忙付款 (F50, docs/PAY_FOR_ME_DESIGN.md Q11): a friend pays the
	// customer's order. Off, nobody new is asked; what is asked already is
	// paid, or not, as it was (GJ7)
	{Key: "pay_ask", No: 50, Group: "members", For: "goods", Money: true},
	{Key: "tg", No: 25, Group: "members", For: "any", Money: true, blocks: tgPlansLive},
	// 广场
	{Key: "posts", No: 26, Group: "plaza", For: "any"},
	{Key: "meetups", No: 27, Group: "plaza", For: "any", blocks: meetupsGoing},
	{Key: "yp", No: 28, Group: "plaza", For: "any"},
	{Key: "homes", No: 29, Group: "plaza", For: "any", blocks: homesListed},
	{Key: "meet_spot", No: 30, Group: "plaza", For: "any", onCheck: meetSpotPlaced},
	// 店铺和接入
	{Key: "decor", No: 31, Group: "store", For: "any"},
	{Key: "site_link", No: 32, Group: "store", For: "any", blocks: domainsInUse},
	{Key: "brands", No: 33, Group: "store", For: "any", blocks: brandsActive},
	{Key: "assistant", No: 34, Group: "store", For: "any"},
}

func featureOf(key string) (featureDef, bool) {
	i := slices.IndexFunc(featureCatalog, func(d featureDef) bool { return d.Key == key })
	if i < 0 {
		return featureDef{}, false
	}
	return featureCatalog[i], true
}

// SwitchableFeatures are the features a store switches.
func SwitchableFeatures() []string { return switchableKeys() }

// switchableKeys are the features a store switches.
func switchableKeys() []string {
	out := []string{}
	for _, d := range featureCatalog {
		out = append(out, d.Key)
	}
	return out
}

// featStore is what a store is, for which features it has (GJ2).
type featStore struct {
	goods, services, parcel, goodsDelivery, home bool
	// slim: it only hires or lists homes, and has no features (GJ20)
	slim bool
}

func featStoreOf(modes []string) featStore {
	b := Branch{ServiceModes: modes}
	s := featStore{slim: slices.Contains(modes, "hire") || slices.Contains(modes, "homes")}
	if s.slim {
		return s
	}
	s.goods, s.services, s.parcel, s.home = b.SellsGoods(), b.SellsServices(), b.SellsParcel(), b.SellsHome()
	// a store that never said how it sells sells goods, delivered too
	s.goodsDelivery = s.goods && (len(modes) == 0 || slices.Contains(modes, "delivery"))
	return s
}

// has says the store has a feature that is for these stores.
func (s featStore) has(def featureDef) bool {
	if s.slim {
		return false
	}
	switch def.For {
	case "goods":
		return s.goods
	case "services":
		return s.services
	case "goods_services":
		return s.goods || s.services
	case "goods_delivery":
		return s.goodsDelivery
	case "delivery":
		// one that only sends parcels brings boxes to the door with its riders
		return s.goodsDelivery || s.parcel
	case "rider":
		// customers talk to the one on the way to their home as to a rider
		return s.goodsDelivery || s.home
	case "members":
		// a parcel store's members are its customers' marks: always there
		return (s.goods || s.services) && !s.parcel
	}
	return true
}

// RoleFeatures is a store's features for its back office (§14): the pages of
// those in Off are hidden; On and Total count them for the menu's
// "＋ 进阶功能 3/40".
type RoleFeatures struct {
	Off []string `json:"off"`
	// None: switchable features this kind of store does not have at all
	// (GJ2), whose pages are hidden too; a parcel store's members are not
	// among them, they are its basics
	None []string `json:"none"`
	// Fresh: turned on in the last 7 days, the menu marks their pages 新 (§6)
	Fresh []string `json:"fresh"`
	// Kept: features of money that are off, whose pages stay while money
	// is still there, to look at and pay back (GJ7; featureKeptSQL)
	Kept  []string `json:"kept"`
	On    int      `json:"on"`
	Total int      `json:"total"`
	// Tip: today's suggestion to tell its owner on its page once (GJ9);
	// TipDue: none worked out today yet, the back office asks for it
	Tip    *FeatureTip `json:"tip,omitempty"`
	TipDue bool        `json:"tip_due,omitempty"`
}

// roleFeatures makes a role's RoleFeatures from the switchable features that
// are off in the store (off) and how it sells; nil for one that only hires or
// lists homes (GJ20). kept: the features of money off with money still
// there (featureKeptSQL).
// bars: what the platform keeps from stores (featureBars), listed with None
// where the store does not have it on.
func roleFeatures(modes []string, off, fresh, kept []string, bars featureBars) *RoleFeatures {
	st := featStoreOf(modes)
	if st.slim {
		return nil
	}
	out := &RoleFeatures{Off: []string{}, None: []string{}, Fresh: []string{}, Kept: []string{}}
	if kept != nil {
		out.Kept = kept
	}
	for _, d := range featureCatalog {
		if !st.has(d) || bars.hides(d.Key, !slices.Contains(off, d.Key)) {
			if d.For != "members" || !st.parcel {
				out.None = append(out.None, d.Key)
			}
			continue
		}
		if slices.Contains(fresh, d.Key) && !slices.Contains(off, d.Key) {
			out.Fresh = append(out.Fresh, d.Key)
		}
		out.Total++
		if slices.Contains(off, d.Key) {
			out.Off = append(out.Off, d.Key)
		} else {
			out.On++
		}
	}
	return out
}

// FeatureState is one line of the 进阶功能 page.
type FeatureState struct {
	Key      string   `json:"key"`
	No       int      `json:"no"`
	Group    string   `json:"group"`
	Money    bool     `json:"money,omitempty"`
	Requires []string `json:"requires,omitempty"`
	On       bool     `json:"on"`
	// Locked: the head office locks it (GJ16, features_hq.go)
	Locked bool `json:"locked,omitempty"`
	// Closed: the platform no longer offers it (features_platform.go): the
	// store keeps it, and once turned off cannot turn it on again
	Closed bool `json:"closed,omitempty"`
	// Source: who switched it last (owner, hq, platform, combo; system when
	// it came from an old switch); empty when nobody did
	Source    string     `json:"source,omitempty"`
	ChangedAt *time.Time `json:"changed_at,omitempty"`
	ChangedBy string     `json:"changed_by,omitempty"`
}

// FeatureLogRow is one switch (GJ17).
type FeatureLogRow struct {
	Feature string    `json:"feature"`
	On      bool      `json:"on"`
	Source  string    `json:"source"`
	By      string    `json:"by"`
	At      time.Time `json:"at"`
}

// Features is the 进阶功能 page (§5).
type Features struct {
	Groups   []string        `json:"groups"`
	Features []FeatureState  `json:"features"`
	On       int             `json:"on"`
	Total    int             `json:"total"`
	Log      []FeatureLogRow `json:"log"`
	// Combos: the common sets of features turned on at once (§8.2, GJ10)
	Combos []FeatureCombo `json:"combos"`
}

var errFeatureLocked = Err(http.StatusConflict, "FEATURE_LOCKED", "the head office set this feature for its stores")

// ErrFeatureOff answers a write of the pages of a feature the store has off
// (GJ8): its owner turns it on on the 进阶功能 page.
func ErrFeatureOff(key string) *Error {
	return ErrD(http.StatusForbidden, "FEATURE_OFF", "this store has this feature off: its owner turns it on in 进阶功能",
		map[string]any{"feature": key})
}

// FeatureOff says the store has this feature and it is off (GJ8), as the
// sign-in read it; false where the person has no role in the store, and in
// a business that only hires or lists homes, which has no features (GJ20).
func (u *User) FeatureOff(branchID int64, key string) bool {
	for _, r := range u.Roles {
		if r.BranchID == branchID {
			return r.Features != nil && slices.Contains(r.Features.Off, key)
		}
	}
	return false
}

// FeatureAway says nothing of the feature shows in the store: it is off, or
// this kind of store has none (GJ2), as the sign-in read it. The menu's red
// numbers and the like do not count what is away (GJ19).
func (u *User) FeatureAway(branchID int64, key string) bool {
	for _, r := range u.Roles {
		if r.BranchID == branchID {
			return r.Features != nil && (slices.Contains(r.Features.Off, key) || slices.Contains(r.Features.None, key))
		}
	}
	return false
}

// FeatureOn says whether the store has the feature on now (GJ8), for the
// writes that name no store in their address: those of the workbench.
func (a *App) FeatureOn(ctx context.Context, branchID int64, key string) (bool, error) {
	var on bool
	err := a.DB.QueryRow(ctx, `SELECT feature_on($1, $2)`, branchID, key).Scan(&on)
	return on, err
}

// featStoreAt reads how a store sells.
func featStoreAt(ctx context.Context, q Querier, branchID int64) (featStore, error) {
	var modes []string
	err := q.QueryRow(ctx, `SELECT service_modes FROM branches WHERE id=$1 AND deleted_at IS NULL`, branchID).Scan(&modes)
	if isNoRows(err) {
		return featStore{}, ErrNotFound
	}
	return featStoreOf(modes), err
}

// FeaturesOf is the store's 进阶功能 page.
func (a *App) FeaturesOf(ctx context.Context, branchID int64) (*Features, error) {
	st, err := featStoreAt(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := &Features{Groups: []string{}, Features: []FeatureState{}, Log: []FeatureLogRow{}}
	keys, bars := []string{}, a.featureBars(ctx)
	for _, d := range featureCatalog {
		if st.has(d) {
			keys = append(keys, d.Key)
		}
	}
	states := map[string]FeatureState{}
	// the platform's people are not named to the store
	if err := rowsEach(ctx, a.DB, `SELECT k, feature_on($1, k), `+featureLockedSQL("$1", "k")+`, COALESCE(f.source, ''), f.changed_at,
		CASE WHEN f.source = 'platform' THEN '' ELSE COALESCE(u.display_name, '') END
		FROM unnest($2::text[]) k LEFT JOIN branch_features f ON f.branch_id = $1 AND f.feature = k
		LEFT JOIN users u ON u.id = f.changed_by`, []any{branchID, keys}, func(r pgx.Rows) error {
		var s FeatureState
		if err := r.Scan(&s.Key, &s.On, &s.Locked, &s.Source, &s.ChangedAt, &s.ChangedBy); err != nil {
			return err
		}
		states[s.Key] = s
		return nil
	}); err != nil {
		return nil, err
	}
	for _, d := range featureCatalog {
		s, ok := states[d.Key]
		// what the platform keeps from stores, where this one does not have it
		if !ok || bars.hides(d.Key, s.On) {
			continue
		}
		s.No, s.Group, s.Money, s.Closed = d.No, d.Group, d.Money, slices.Contains(bars.closed, d.Key)
		for _, r := range d.Requires {
			if rd, _ := featureOf(r); st.has(rd) {
				s.Requires = append(s.Requires, r)
			}
		}
		out.Features = append(out.Features, s)
		out.Total++
		if s.On {
			out.On++
		}
		if !slices.Contains(out.Groups, d.Group) {
			out.Groups = append(out.Groups, d.Group)
		}
	}
	slices.SortStableFunc(out.Groups, func(x, y string) int {
		return slices.Index(featureGroups, x) - slices.Index(featureGroups, y)
	})
	if err := rowsEach(ctx, a.DB, `SELECT l.feature, l.enabled, l.source,
		CASE WHEN l.source = 'platform' THEN '' ELSE COALESCE(u.display_name, '') END, l.created_at
		FROM branch_feature_log l LEFT JOIN users u ON u.id = l.actor_id
		WHERE l.branch_id = $1 ORDER BY l.id DESC LIMIT 50`, []any{branchID}, func(r pgx.Rows) error {
		var l FeatureLogRow
		if err := r.Scan(&l.Feature, &l.On, &l.Source, &l.By, &l.At); err != nil {
			return err
		}
		out.Log = append(out.Log, l)
		return nil
	}); err != nil {
		return nil, err
	}
	out.Combos = combosOf(out)
	return out, nil
}

// FeatureCheck is what turning a feature off would meet (§7): the features
// on that need it (GJ23) and what is in use (GJ6).
type FeatureCheck struct {
	NeededBy []string       `json:"needed_by"`
	Blocks   []FeatureBlock `json:"blocks"`
}

// Stops says something keeps the feature on.
func (c *FeatureCheck) Stops() bool {
	return len(c.NeededBy) > 0 || slices.ContainsFunc(c.Blocks, func(b FeatureBlock) bool { return !b.Notice })
}

// FeatureOffCheck is what the card of turning a feature off lists (图 04).
func (a *App) FeatureOffCheck(ctx context.Context, branchID int64, key string) (*FeatureCheck, error) {
	def, st, err := switchable(ctx, a.DB, branchID, key)
	if err != nil {
		return nil, err
	}
	return offCheck(ctx, a.DB, branchID, def, st)
}

func switchable(ctx context.Context, q Querier, branchID int64, key string) (featureDef, featStore, error) {
	def, ok := featureOf(key)
	if !ok {
		return def, featStore{}, ErrNotFound
	}
	st, err := featStoreAt(ctx, q, branchID)
	if err != nil {
		return def, st, err
	}
	if !st.has(def) {
		return def, st, ErrNotFound
	}
	return def, st, nil
}

func offCheck(ctx context.Context, q Querier, branchID int64, def featureDef, st featStore) (*FeatureCheck, error) {
	out := &FeatureCheck{NeededBy: []string{}, Blocks: []FeatureBlock{}}
	for _, d := range featureCatalog {
		if !st.has(d) || !slices.Contains(d.Requires, def.Key) {
			continue
		}
		on, err := featureOn(ctx, q, branchID, d.Key)
		if err != nil {
			return nil, err
		}
		if on {
			out.NeededBy = append(out.NeededBy, d.Key)
		}
	}
	if def.blocks != nil {
		bs, err := def.blocks(ctx, q, branchID)
		if err != nil {
			return nil, err
		}
		for _, b := range bs {
			if b.Count > 0 {
				out.Blocks = append(out.Blocks, b)
			}
		}
	}
	return out, nil
}

// featureOn says whether the store has the feature now.
func featureOn(ctx context.Context, q Querier, branchID int64, key string) (bool, error) {
	var on bool
	err := q.QueryRow(ctx, `SELECT feature_on($1, $2)`, branchID, key).Scan(&on)
	return on, err
}

// SetFeature is the owner's switch on the 进阶功能 page (GJ3): turned on,
// what it needs is turned on with it (GJ23); turned off, it waits for what
// needs it and for what is in use (409 FEATURE_NEEDED, FEATURE_IN_USE with
// the FeatureCheck in details).
func (a *App) SetFeature(ctx context.Context, u *User, branchID int64, key string, on bool) (*Features, error) {
	// one no store sees; one the platform has closed is not turned on
	// (FEATURE_CLOSED, switchFeature)
	if slices.Contains(a.featureBars(ctx).gone, key) {
		return nil, ErrNotFound
	}
	if _, _, err := switchable(ctx, a.DB, branchID, key); err != nil {
		return nil, err
	}
	if err := a.inTx(ctx, func(tx pgx.Tx) error {
		return a.switchFeature(ctx, tx, branchID, key, on, u.ID, "owner")
	}); err != nil {
		return nil, err
	}
	return a.FeaturesOf(ctx, branchID)
}

// switchFeature turns a feature of the store on or off in the caller's
// transaction, with what it needs (on) and after what needs it (off).
// Nothing is done when it is so already.
func (a *App) switchFeature(ctx context.Context, tx pgx.Tx, branchID int64, key string, on bool, actorID int64, source string) error {
	// no person behind it (the demo data, a task): the system's, which the
	// menu does not mark 新 (BranchRole.features.fresh)
	if actorID == 0 && source == "owner" {
		source = "system"
	}
	def, st, err := switchable(ctx, tx, branchID, key)
	if err != nil {
		return err
	}
	if on {
		for _, r := range def.Requires {
			if rd, _ := featureOf(r); !st.has(rd) {
				continue
			}
			if err := a.switchFeature(ctx, tx, branchID, r, true, actorID, source); err != nil {
				return err
			}
		}
	}
	// one switch of a store at a time, so that what is checked holds
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('branch_features:' || $1::bigint::text, 0))`, branchID); err != nil {
		return err
	}
	// what the head office locks, only its hand-down switches (GJ16)
	var now, locked bool
	if err := tx.QueryRow(ctx, `SELECT feature_on($1, $2::text), `+featureLockedSQL("$1", "$2::text"),
		branchID, key).Scan(&now, &locked); err != nil {
		return err
	}
	if now == on {
		return nil
	}
	// the platform's 一起关掉 and its opening again go through (§21.8)
	if locked && source != "hq" && source != "platform" {
		return errFeatureLocked
	}
	actor := featureActor(actorID, source)
	if on {
		// the platform keeps no store from what it has, only from turning it on
		if closed, err := featureClosed(ctx, tx, key); err != nil {
			return err
		} else if closed {
			return errFeatureClosed
		}
		if def.onCheck != nil {
			if err := def.onCheck(ctx, tx, branchID); err != nil {
				return err
			}
		}
	} else {
		c, err := offCheck(ctx, tx, branchID, def, st)
		if err != nil {
			return err
		}
		if len(c.NeededBy) > 0 {
			return ErrD(http.StatusConflict, "FEATURE_NEEDED", "turn off first the features that need it", c)
		}
		if c.Stops() {
			return ErrD(http.StatusConflict, "FEATURE_IN_USE", "finish first what is in use", c)
		}
		if def.off != nil {
			if err := def.off(a, ctx, tx, branchID, actor); err != nil {
				return err
			}
		}
	}
	if err := writeFeature(ctx, tx, branchID, key, on, actorID, source); err != nil {
		return err
	}
	if on && def.on != nil {
		return def.on(a, ctx, tx, branchID, actor)
	}
	return nil
}

func featureActor(actorID int64, source string) Actor {
	if actorID == 0 {
		return Actor{Type: "system"}
	}
	if source == "platform" {
		return Actor{Type: "admin", ID: actorID}
	}
	return Actor{Type: "staff", ID: actorID}
}

// writeFeature keeps that the store has the feature on or off, with its
// record (GJ17). It checks nothing: switchFeature does.
func writeFeature(ctx context.Context, tx pgx.Tx, branchID int64, key string, on bool, actorID int64, source string) error {
	if _, err := tx.Exec(ctx, `INSERT INTO branch_features (branch_id, feature, enabled, changed_by, changed_at, source)
		VALUES ($1, $2, $3, NULLIF($4::bigint, 0), now(), $5)
		ON CONFLICT (branch_id, feature) DO UPDATE SET enabled = EXCLUDED.enabled, changed_by = EXCLUDED.changed_by,
			changed_at = now(), source = EXCLUDED.source`, branchID, key, on, actorID, source); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO branch_feature_log (branch_id, feature, enabled, actor_id, source)
		VALUES ($1, $2, $3, NULLIF($4::bigint, 0), $5)`, branchID, key, on, actorID, source); err != nil {
		return err
	}
	action := "feature.off"
	if on {
		action = "feature.on"
	}
	if err := audit(ctx, tx, branchID, 0, featureActor(actorID, source), action, map[string]any{"feature": key, "source": source}); err != nil {
		return err
	}
	// open back offices and workbenches read their menus again (GJ5)
	return notify(ctx, tx, Event{BranchID: branchID, ReauthAll: true})
}

// the riders with orders at the counter show or hide the box of 3 digits
func tellCheckRiders(_ *App, ctx context.Context, tx pgx.Tx, branchID int64, _ Actor) error {
	return tellHandoffRiders(ctx, tx, branchID)
}

// ---- what is in use (GJ6) ----

// countItems reads a count and the first five names of a list.
func countItems(ctx context.Context, q Querier, kind, sql string, args ...any) ([]FeatureBlock, error) {
	b := FeatureBlock{Kind: kind}
	if err := q.QueryRow(ctx, `SELECT count(*), COALESCE((array_agg(x))[1:5], '{}') FROM (`+sql+`) t(x)`, args...).
		Scan(&b.Count, &b.Items); err != nil {
		return nil, err
	}
	return []FeatureBlock{b}, nil
}

// the platform orders entered these two days that are not done
func platformOrdersOpen(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	return countItems(ctx, q, "platform_orders", `SELECT o.public_no FROM orders o WHERE o.branch_id = $1 AND o.platform_id IS NOT NULL
		AND o.deleted_at IS NULL AND o.acceptance_status NOT IN ('rejected', 'cancelled')
		AND o.fulfillment_status NOT IN ('delivered', 'picked_up', 'dined') AND o.created_at > now() - interval '2 days'
		ORDER BY o.id`, branchID)
}

// the numbers waiting or called today
func queueWaiting(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	return countItems(ctx, q, "queue_waiting", `SELECT letter || seq FROM queue_tickets WHERE branch_id = $1
		AND biz_date = branch_biz_day($1, now()) AND status IN ('waiting', 'called') ORDER BY id`, branchID)
}

// the store's riders still out with its orders (given one, on the way, at
// the door) and the change they took along: brought back first (§22.3)
func ridersOut(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	out, err := countItems(ctx, q, "rider_orders", `SELECT o.public_no FROM delivery_tasks d JOIN orders o ON o.id = d.order_id
		WHERE d.branch_id = $1 AND d.status IN ('assigned', 'picked_up', 'arrived') ORDER BY d.id`, branchID)
	if err != nil {
		return nil, err
	}
	floats, err := countItems(ctx, q, "rider_floats", `SELECT u.display_name FROM rider_floats f JOIN users u ON u.id = f.rider_id
		WHERE f.branch_id = $1 AND f.status = 'out' ORDER BY f.id`, branchID)
	return append(out, floats...), err
}

// openTablesWithout: a table open now has nobody to order at it once both
// its ways are off: the last of 堂食下单 and 扫码下单 waits for the open ones
func openTablesWithout(other string) func(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	return func(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
		return countItems(ctx, q, "open_tables", `SELECT t.name FROM dining_sessions s JOIN dining_tables t ON t.id = s.table_id
			WHERE s.branch_id = $1 AND s.status = 'open' AND NOT feature_on($1, '`+other+`') ORDER BY s.id`, branchID)
	}
}

// staffSigningIn: the people of the store who still sign in, besides its
// owners and those the head office puts there (员工, §22.5)
func staffSigningIn(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	return countItems(ctx, q, "staff_active", `SELECT u.display_name FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id = $1 AND r.role <> 'owner' AND r.via IS NULL AND u.active AND u.deleted_at IS NULL ORDER BY u.id`, branchID)
}

// staffOn turns 员工 on for a store that has people, where it is not
func (a *App) staffOn(ctx context.Context, tx pgx.Tx, branchID, by int64, source string) error {
	if on, err := featureLive(ctx, tx, branchID, "staff"); err != nil || on {
		return err
	}
	return a.switchFeature(ctx, tx, branchID, "staff", true, by, source)
}

// the kitchen stations still in use
func stationsActive(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	return countItems(ctx, q, "stations_active", `SELECT name FROM kitchen_stations WHERE branch_id = $1 AND active ORDER BY sort, id`, branchID)
}

// the exams someone is sitting now
func examsRunning(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	return countItems(ctx, q, "exams_running", `SELECT e.title FROM training_exam_tries t JOIN training_exams e ON e.id = t.exam_id
		WHERE e.branch_id = $1 AND t.submitted_at IS NULL AND t.deadline > now() ORDER BY t.id`, branchID)
}

// the store's jobs hiring: turning 招聘 off closes them (a notice)
func jobsHiring(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	bs, err := countItems(ctx, q, "jobs_hiring", `SELECT title FROM hire_posts WHERE branch_id = $1 AND customer_id IS NULL
		AND phase = 'open' AND status IN ('pending', 'published') ORDER BY id`, branchID)
	for i := range bs {
		bs[i].Notice = true
	}
	return bs, err
}

// closeStoreJobs closes the store's jobs hiring, as 停招 on each does.
func closeStoreJobs(a *App, ctx context.Context, tx pgx.Tx, branchID int64, actor Actor) error {
	var ids []int64
	if err := rowsEach(ctx, tx, `SELECT id FROM hire_posts WHERE branch_id = $1 AND customer_id IS NULL AND phase = 'open'
		AND status IN ('pending', 'published') ORDER BY id FOR UPDATE`, []any{branchID}, func(r pgx.Rows) error {
		var id int64
		if err := r.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
		return nil
	}); err != nil || len(ids) == 0 {
		return err
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := tx.Exec(ctx, `UPDATE hire_posts SET phase = 'closed', closed_at = now(), updated_at = now() WHERE id = $1`, id); err != nil {
			return err
		}
		if err := a.closeApplications(ctx, tx, rules, id); err != nil {
			return err
		}
		if err := audit(ctx, tx, branchID, 0, actor, "hire.phase", map[string]any{"job_id": id, "phase": "closed", "why": "feature_off"}); err != nil {
			return err
		}
	}
	return nil
}

// the roles whose permissions the owner changed: turned off, the page is
// hidden, so they go back to the defaults first (F40)
func rolesChanged(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	conf, err := branchPerms(ctx, q, []int64{branchID})
	if err != nil {
		return nil, err
	}
	b := FeatureBlock{Kind: "roles_changed", Items: []string{}}
	for _, role := range []string{"manager", "cashier"} {
		if p, ok := conf[permRow{branchID, role}]; ok && !slices.Equal(p, normalizePerms(role, DefaultPerms(role))) {
			b.Count++
			b.Items = append(b.Items, role)
		}
	}
	return []FeatureBlock{b}, nil
}

// the counts going round and the transfers not taken in (F17)
func stockOpen(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	out := []FeatureBlock{}
	for _, k := range []struct{ kind, doc, where string }{
		{"stock_counts", "count", `branch_id = $1 AND kind = 'count' AND status IN ('counting', 'submitted')`},
		{"stock_transfers", "transfer", `$1 IN (branch_id, other_branch) AND kind = 'transfer' AND status = 'sent'`},
	} {
		b := FeatureBlock{Kind: k.kind, Items: []string{}}
		if err := rowsEach(ctx, q, `SELECT seq FROM stock_docs WHERE `+k.where+` ORDER BY id`, []any{branchID}, func(r pgx.Rows) error {
			var seq int
			if err := r.Scan(&seq); err != nil {
				return err
			}
			b.Count++
			if len(b.Items) < 5 {
				b.Items = append(b.Items, docNo(k.doc, seq))
			}
			return nil
		}); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

// stockOn: inventory from now (the day's report and the to-do count from
// here), with the starter stock items the first time (§19) and the head
// office's recipes (§7.7).
func stockOn(a *App, ctx context.Context, tx pgx.Tx, branchID int64, actor Actor) error {
	if _, err := tx.Exec(ctx, `INSERT INTO inventory_settings (branch_id, enabled_at, updated_by) VALUES ($1, now(), NULLIF($2::bigint, 0))
		ON CONFLICT (branch_id) DO UPDATE SET enabled_at = now(), updated_by = EXCLUDED.updated_by, updated_at = now()`,
		branchID, actor.ID); err != nil {
		return err
	}
	if err := a.stockStarter(ctx, tx, branchID, actor); err != nil {
		return err
	}
	return hqRecipesBack(ctx, tx, branchID)
}

// the card sends still going (F22)
func cardSendsGoing(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	return countItems(ctx, q, "card_sends", `SELECT to_char(created_at, 'MM-DD HH24:MI') FROM card_sends WHERE branch_id = $1
		AND status IN ('sending', 'paused') ORDER BY id`, branchID)
}

// the customer groups not dissolved (F23)
func groupsActive(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	return countItems(ctx, q, "groups_active", `SELECT name FROM chat_groups WHERE branch_id = $1 AND status = 'active' ORDER BY id`, branchID)
}

// the store's meetups not over (F27)
func meetupsGoing(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	return countItems(ctx, q, "meetups_going", `SELECT title FROM meetups WHERE host_kind = 'brand' AND branch_id = $1
		AND status IN ('open', 'on') ORDER BY id`, branchID)
}

// the store's homes listed (F29)
func homesListed(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	return countItems(ctx, q, "homes_listed", `SELECT code FROM house_listings WHERE branch_id = $1 AND customer_id IS NULL
		AND status IN ('pending', 'published') ORDER BY id`, branchID)
}

// the store's own domains and those being bought (F32)
func domainsInUse(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	return countItems(ctx, q, "domains", `SELECT domain FROM branch_domains WHERE branch_id = $1
		AND status NOT IN ('failed', 'rejected') ORDER BY id`, branchID)
}

// the brands besides the main one still in use (F33)
func brandsActive(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	return countItems(ctx, q, "brands_active", `SELECT name FROM brands WHERE branch_id = $1 AND NOT is_main AND status = 'active'
		ORDER BY sort, id`, branchID)
}

// openAPIUse is what connects to the store by 商家 API (F35): turning it off
// waits for nobody, it is said what stops (the keys, the webhooks) and what
// goes on (the delivery platforms' orders, which are 外卖平台录单's)
func openAPIUse(ctx context.Context, q Querier, branchID int64) ([]FeatureBlock, error) {
	out := []FeatureBlock{}
	for _, x := range [][2]string{
		{"keys_live", `SELECT k.name FROM api_keys k JOIN branches b ON b.merchant_id = k.merchant_id
			WHERE b.id = $1 AND open_key_reaches(k.id, b.id) ORDER BY k.id`},
		{"hooks_live", `SELECT w.url FROM webhook_endpoints w JOIN branches b ON b.merchant_id = w.merchant_id
			WHERE b.id = $1 AND w.deleted_at IS NULL AND w.status = 'active' AND (w.all_branches OR b.id = ANY (w.branch_ids))
			AND ` + webhookReachesSQL("b.id") + ` ORDER BY w.id`},
		{"shops_bound", `SELECT p.name FROM branch_platforms bp JOIN delivery_platforms p ON p.id = bp.platform_id
			WHERE bp.branch_id = $1 AND bp.partner_id IS NOT NULL AND bp.enabled ORDER BY p.id`},
	} {
		bs, err := countItems(ctx, q, x[0], x[1], branchID)
		if err != nil {
			return nil, err
		}
		bs[0].Notice = true
		out = append(out, bs...)
	}
	return out, nil
}

// a store is a place to meet only where it is on the map (F30)
func meetSpotPlaced(ctx context.Context, q Querier, branchID int64) error {
	var placed bool
	if err := q.QueryRow(ctx, `SELECT lat IS NOT NULL AND lng IS NOT NULL FROM branches WHERE id=$1`, branchID).Scan(&placed); err != nil {
		return err
	}
	if !placed {
		return errMeetSpotPlace
	}
	return nil
}

// stockStores are the stores that keep stock, for the jobs that go over them
// (GJ19): 库存's old switch was off by default, so only a store that turned
// it on has it (as feature_on says).
const stockStores = `(SELECT f.branch_id FROM branch_features f WHERE f.feature = 'stock' AND f.enabled)`
