package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// 设置下发 (连锁店第五批下①, docs/CHAIN_DESIGN.md §13, §24.20; rule LS14 of
// docs/PRICING_CHECK.md).
//
// The head office keeps one template of store settings. Each setting in it
// is locked (lock: the store cannot change it) or suggested (suggest:
// written into the store at the hand-down, the store may change it); a
// setting not in it is the store's own. Saving the template changes no
// store; "下发" writes it into every store of the head office's currency
// (hqCurrency), as the goods are. A suggestion the store has changed since
// the last hand-down is kept unless the head office overrides it. A new
// store gets the last hand-down when it opens.
//
// The settings are read by the pricing engine (tax, service charge,
// packaging fee, minimum order) and the order desk as before: an order keeps
// its own snapshot, so a hand-down never moves an order already taken (LS7).

// PermHQSettings: the head office's template of store settings and its hand-down.
const PermHQSettings = "hq.settings"

// hqSettingKeys are the settings the head office can hand down, in the
// page's order: the 进阶功能 (f.<feature>, features_hq.go) before the
// message assistant, which is last.
var hqSettingKeys = slices.Concat([]string{"tax", "service", "packaging", "min_order", "accept", "addon", "prep", "cook_target",
	"kitchen_slow", "hours", "pay", "theme_delivery", "theme_qr", "theme_ipad"}, featureHQKeys(), []string{"assist"})

// SettingValue is one setting's value; each key uses its own fields:
// tax rate_bp + inclusive; service rate_bp; packaging, min_order amount (in
// the head office's currency); accept, addon, prep, cook_target,
// kitchen_slow minutes; hours open + close; pay cash + card + off (the online
// methods turned off); assist on + when (the message assistant on or off,
// and when it answers: instant, idle or closed; 第五批下②); f.<feature>
// on (a 进阶功能 on or off, features_hq.go; the ticket checked before a
// delivery leaves is f.handoff_check); theme_delivery, theme_qr, theme_ipad
// look (the store page's look on the way in, its picks left to each store:
// store_themes_hq.go, docs/STORE_THEME_DESIGN.md §17.9).
type SettingValue struct {
	RateBP    *int       `json:"rate_bp,omitempty"`
	Inclusive *bool      `json:"inclusive,omitempty"`
	Amount    *int64     `json:"amount,omitempty"`
	Minutes   *int       `json:"minutes,omitempty"`
	Open      string     `json:"open,omitempty"`
	Close     string     `json:"close,omitempty"`
	Cash      *bool      `json:"cash,omitempty"`
	Card      *bool      `json:"card,omitempty"`
	Off       []int64    `json:"off,omitempty"`
	On        *bool      `json:"on,omitempty"`
	When      string     `json:"when,omitempty"`
	Look      *ThemeLook `json:"look,omitempty"`
}

func (v SettingValue) json() string {
	b, _ := json.Marshal(v)
	return string(b)
}

func sameSetting(a, b SettingValue) bool { return a.json() == b.json() }

// sameSettingOf: the two values of the setting key are the same. A
// channel's look is compared as the template reads it today (lookToday):
// one kept before the template's next version, which adds blocks and
// settings, is otherwise never the same as a store's again, and a locked
// store could save nothing, not even its own picks (review 21f1e0c B39-3).
func sameSettingOf(key string, a, b SettingValue) bool {
	if ch := themeKeyChannel(key); ch != "" && a.Look != nil && b.Look != nil {
		return sameSetting(SettingValue{Look: lookToday(ch, a.Look)}, SettingValue{Look: lookToday(ch, b.Look)})
	}
	return sameSetting(a, b)
}

var minuteRange = map[string][2]int{"accept": {1, 120}, "addon": {1, 60}, "prep": {5, 240}, "cook_target": {5, 90},
	"kitchen_slow": {1, 120}}

// cleanSetting keeps only the key's fields of v and checks them as the
// store's settings page does (SaveSettings, SavePaySettings).
func cleanSetting(key string, v SettingValue) (SettingValue, error) {
	bad := func(msg string) (SettingValue, error) {
		return SettingValue{}, ErrD(http.StatusUnprocessableEntity, "VALIDATION", msg, map[string]any{"key": key})
	}
	if f := hqFeature(key); f != "" {
		if _, ok := featureOf(f); !ok {
			return bad("no such setting")
		}
		return SettingValue{On: ptr(v.On != nil && *v.On)}, nil
	}
	out := SettingValue{}
	switch key {
	case "tax", "service":
		if v.RateBP == nil || *v.RateBP < 0 || *v.RateBP > 5000 {
			return bad("tax and service charge must be between 0% and 50%")
		}
		out.RateBP = ptr(*v.RateBP)
		if key == "tax" {
			out.Inclusive = ptr(v.Inclusive != nil && *v.Inclusive)
		}
	case "packaging", "min_order":
		if v.Amount == nil || *v.Amount < 0 || *v.Amount > 100_000_000 {
			return bad("amounts must not be negative")
		}
		out.Amount = ptr(*v.Amount)
	case "accept", "addon", "prep", "cook_target", "kitchen_slow":
		r := minuteRange[key]
		if v.Minutes == nil || *v.Minutes < r[0] || *v.Minutes > r[1] {
			return bad(fmt.Sprintf("must be %d to %d minutes", r[0], r[1]))
		}
		out.Minutes = ptr(*v.Minutes)
	case "hours":
		if !hhmmRe.MatchString(v.Open) || !hhmmRe.MatchString(v.Close) {
			return bad("opening hours must be HH:MM")
		}
		out.Open, out.Close = v.Open, v.Close
	case "pay":
		out.Cash = ptr(v.Cash == nil || *v.Cash)
		out.Card = ptr(v.Card == nil || *v.Card)
		for _, id := range v.Off {
			if id > 0 && !slices.Contains(out.Off, id) {
				out.Off = append(out.Off, id)
			}
		}
		slices.Sort(out.Off)
	case "assist":
		out.On, out.When = ptr(v.On == nil || *v.On), v.When
		switch out.When {
		case "":
			out.When = "instant"
		case "instant", "idle", "closed":
		default:
			return bad("the assistant answers instant, idle or closed")
		}
	default:
		if ch := themeKeyChannel(key); ch != "" {
			return cleanThemeSetting(ch, v)
		}
		return bad("no such setting")
	}
	return out, nil
}

// storeSettings reads the settings the head office can hand down, as the
// store has them now.
func storeSettingVals(ctx context.Context, q Querier, branchID int64) (map[string]SettingValue, error) {
	var tax, service, accept, addon, prep, cook, slow int
	var incl bool
	var pack, minOrder int64
	var open, close string
	var raw []byte
	var assistOn bool
	var assistWhen string
	// the assistant's switch as its page shows it: on, at once, until the store saves it
	err := q.QueryRow(ctx, `SELECT b.tax_rate_bp, b.tax_inclusive, b.service_charge_bp, b.packaging_fee, b.min_order_amount,
			b.accept_timeout_minutes, b.addon_confirm_minutes, b.prep_minutes, b.cook_target_minutes, b.kitchen_slow_minutes,
			b.open_time, b.close_time, b.pay_settings, COALESCE(a.enabled, true), COALESCE(a.mode, 'instant')
		FROM branches b LEFT JOIN assist_settings a ON a.branch_id = b.id WHERE b.id=$1`, branchID).Scan(&tax, &incl, &service,
		&pack, &minOrder, &accept, &addon, &prep, &cook, &slow, &open, &close, &raw, &assistOn, &assistWhen)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var ps PaySettings
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &ps)
	}
	pay, _ := cleanSetting("pay", SettingValue{Cash: ps.Cash, Card: ps.Card, Off: ps.Off})
	out := map[string]SettingValue{
		"tax":          {RateBP: ptr(tax), Inclusive: ptr(incl)},
		"service":      {RateBP: ptr(service)},
		"packaging":    {Amount: ptr(pack)},
		"min_order":    {Amount: ptr(minOrder)},
		"accept":       {Minutes: ptr(accept)},
		"addon":        {Minutes: ptr(addon)},
		"prep":         {Minutes: ptr(prep)},
		"cook_target":  {Minutes: ptr(cook)},
		"kitchen_slow": {Minutes: ptr(slow)},
		"hours":        {Open: open, Close: close},
		"pay":          pay,
		"assist":       {On: ptr(assistOn), When: assistWhen},
	}
	for _, ch := range ThemeChannels {
		if out[themeHQKey(ch)], err = storeThemeVal(ctx, q, branchID, ch); err != nil {
			return nil, err
		}
	}
	// the features the store has, on or off (a store has no setting of the others)
	if err := featuresOfStore(ctx, q, branchID, out); err != nil {
		return nil, err
	}
	return out, nil
}

// writeStoreSetting writes one handed-down setting into the store (mode:
// lock or suggest).
func (a *App) writeStoreSetting(ctx context.Context, tx pgx.Tx, branchID int64, key, mode string, v SettingValue, actor Actor) error {
	if f := hqFeature(key); f != "" {
		// switched as the store's owner would, what it needs with it (the
		// plan skipped it where that could not be)
		return a.switchFeature(ctx, tx, branchID, f, *v.On, actor.ID, "hq")
	}
	if ch := themeKeyChannel(key); ch != "" {
		if err := writeStoreTheme(ctx, tx, branchID, ch, mode, v, actor); err != nil {
			return err
		}
		return a.hqDecorOn(ctx, tx, branchID, actor)
	}
	var sql string
	var args []any
	switch key {
	case "tax":
		sql, args = `tax_rate_bp=$2, tax_inclusive=$3`, []any{*v.RateBP, *v.Inclusive}
	case "service":
		sql, args = `service_charge_bp=$2`, []any{*v.RateBP}
	case "packaging":
		sql, args = `packaging_fee=$2`, []any{*v.Amount}
	case "min_order":
		sql, args = `min_order_amount=$2`, []any{*v.Amount}
	case "accept":
		sql, args = `accept_timeout_minutes=$2`, []any{*v.Minutes}
	case "addon":
		sql, args = `addon_confirm_minutes=$2`, []any{*v.Minutes}
	case "prep":
		sql, args = `prep_minutes=$2`, []any{*v.Minutes}
	case "cook_target":
		sql, args = `cook_target_minutes=$2`, []any{*v.Minutes}
	case "kitchen_slow":
		sql, args = `kitchen_slow_minutes=$2`, []any{*v.Minutes}
	case "hours":
		sql, args = `open_time=$2, close_time=$3`, []any{v.Open, v.Close}
	case "pay":
		off := v.Off
		if off == nil {
			off = []int64{}
		}
		raw, _ := json.Marshal(PaySettings{Cash: v.Cash, Card: v.Card, Off: off})
		sql, args = `pay_settings=$2`, []any{raw}
	case "assist":
		// the store's own assistant settings keep the rest (name, greeting, ...)
		_, err := tx.Exec(ctx, `INSERT INTO assist_settings (branch_id, enabled, mode) VALUES ($1,$2,$3)
			ON CONFLICT (branch_id) DO UPDATE SET enabled=EXCLUDED.enabled, mode=EXCLUDED.mode, updated_at=now()`,
			branchID, *v.On, v.When)
		return err
	default:
		return fmt.Errorf("no such setting %q", key)
	}
	_, err := tx.Exec(ctx, `UPDATE branches SET `+sql+` WHERE id=$1`, append([]any{branchID}, args...)...)
	return err
}

// hqTmpl is one setting of the template, or of a hand-down's snapshot.
type hqTmpl struct {
	Mode  string       `json:"mode"`
	Value SettingValue `json:"value"`
}

func loadHQTemplate(ctx context.Context, q Querier, merchantID int64) (map[string]hqTmpl, error) {
	out := map[string]hqTmpl{}
	err := rowsEach(ctx, q, `SELECT key, mode, value FROM hq_settings WHERE merchant_id=$1`, []any{merchantID},
		func(r pgx.Rows) error {
			var key string
			var t hqTmpl
			var raw []byte
			if err := r.Scan(&key, &t.Mode, &raw); err != nil {
				return err
			}
			if err := json.Unmarshal(raw, &t.Value); err != nil {
				return err
			}
			out[key] = t
			return nil
		})
	return out, err
}

func sameTemplate(a, b map[string]hqTmpl) bool {
	if len(a) != len(b) {
		return false
	}
	for k, x := range a {
		y, ok := b[k]
		if !ok || x.Mode != y.Mode || !sameSettingOf(k, x.Value, y.Value) {
			return false
		}
	}
	return true
}

// HQSettingSpread is a value the stores of the currency have now, and which.
type HQSettingSpread struct {
	Value    SettingValue `json:"value"`
	Branches []int64      `json:"branches"`
}

// HQSettingRow is one setting on the page: the template's mode and value
// ("" = 不管: the store's own) and what the stores have now.
type HQSettingRow struct {
	Key    string            `json:"key"`
	Mode   string            `json:"mode"`
	Value  SettingValue      `json:"value"`
	Stores []HQSettingSpread `json:"stores"`
	// Group: a feature's group on the 进阶功能 page (f.<feature>)
	Group string `json:"group,omitempty"`
	// Skipped: the stores the last hand-down to every store skipped, and why
	Skipped []HQSettingLine `json:"skipped,omitempty"`
}

// HQSettingStore is a store of the merchant; In: of the head office's
// currency, so handed down to.
type HQSettingStore struct {
	BranchID int64  `json:"branch_id"`
	Name     string `json:"name"`
	Currency string `json:"currency"`
	In       bool   `json:"in"`
}

// HQSettingPublish is one hand-down in the records.
type HQSettingPublish struct {
	ID        int64     `json:"id"`
	At        time.Time `json:"at"`
	By        string    `json:"by"`
	Stores    int       `json:"stores"`
	Changed   int       `json:"changed"`
	Override  bool      `json:"override"`
	ForBranch *int64    `json:"for_branch"`
	ForName   string    `json:"for_name"`
}

// HQSettings is the head office's 设置 → 下发设置 page.
type HQSettings struct {
	Currency string           `json:"currency"`
	Country  string           `json:"country"`
	Rows     []HQSettingRow   `json:"rows"`
	Stores   []HQSettingStore `json:"stores"`
	// Channels: the online payment methods of the head office's country (the pay setting).
	Channels  []PayChannel       `json:"channels"`
	Publishes []HQSettingPublish `json:"publishes"`
	// Unpublished: the template differs from the last hand-down.
	Unpublished bool `json:"unpublished"`
	CanEdit     bool `json:"can_edit"`
}

var errHQSettingsAll = Err(http.StatusForbidden, "FORBIDDEN", "only someone who looks after every store hands settings down")

func hqSettingsWritable(s *HQScope) error {
	if !s.Can(PermHQSettings) || !s.All {
		return errHQSettingsAll
	}
	if s.ReadOnly {
		return Err(http.StatusForbidden, "READ_ONLY", "the platform view of a head office is read-only")
	}
	return nil
}

// hqSettingStores lists the merchant's open stores, those of the head
// office's currency first.
func hqSettingStores(ctx context.Context, q Querier, merchantID int64, currency string) ([]HQSettingStore, error) {
	out := []HQSettingStore{}
	err := rowsEach(ctx, q, `SELECT id, name, currency FROM branches WHERE merchant_id=$1 AND deleted_at IS NULL
		ORDER BY currency <> $2, id`, []any{merchantID, currency}, func(r pgx.Rows) error {
		var st HQSettingStore
		if err := r.Scan(&st.BranchID, &st.Name, &st.Currency); err != nil {
			return err
		}
		st.In = st.Currency == currency
		out = append(out, st)
		return nil
	})
	return out, err
}

// lastHQSettings is the last hand-down to every store (not a new store's).
func lastHQSettings(ctx context.Context, q Querier, merchantID int64) (int64, string, map[string]hqTmpl, error) {
	var id int64
	var cur string
	var raw []byte
	err := q.QueryRow(ctx, `SELECT id, currency, settings FROM hq_setting_publishes WHERE merchant_id=$1 AND for_branch IS NULL
		ORDER BY id DESC LIMIT 1`, merchantID).Scan(&id, &cur, &raw)
	if isNoRows(err) {
		return 0, "", nil, nil
	}
	if err != nil {
		return 0, "", nil, err
	}
	out := map[string]hqTmpl{}
	return id, cur, out, json.Unmarshal(raw, &out)
}

func (a *App) HQSettingsOf(ctx context.Context, s *HQScope) (*HQSettings, error) {
	if !s.Can(PermHQSettings) {
		return nil, errHQForbidden
	}
	cur, err := hqCurrency(ctx, a.DB, s.MerchantID)
	if err != nil {
		return nil, err
	}
	out := &HQSettings{Currency: cur, Rows: []HQSettingRow{}, Channels: []PayChannel{}, Publishes: []HQSettingPublish{},
		CanEdit: hqSettingsWritable(s) == nil}
	if out.Stores, err = hqSettingStores(ctx, a.DB, s.MerchantID, cur); err != nil {
		return nil, err
	}
	tmpl, err := loadHQTemplate(ctx, a.DB, s.MerchantID)
	if err != nil {
		return nil, err
	}
	now := map[int64]map[string]SettingValue{}
	for _, st := range out.Stores {
		if st.In {
			if now[st.BranchID], err = storeSettingVals(ctx, a.DB, st.BranchID); err != nil {
				return nil, err
			}
		}
	}
	lastID, _, last, err := lastHQSettings(ctx, a.DB, s.MerchantID)
	if err != nil {
		return nil, err
	}
	skipped := map[string][]HQSettingLine{}
	if lastID > 0 {
		lines, err := hqSettingLines(ctx, a.DB, lastID, "skipped")
		if err != nil {
			return nil, err
		}
		for _, l := range lines {
			skipped[l.Key] = append(skipped[l.Key], l)
		}
	}
	hidden := a.featureHidden(ctx)
	for _, key := range hqSettingKeys {
		row := HQSettingRow{Key: key, Stores: []HQSettingSpread{}, Skipped: skipped[key]}
		if f := hqFeature(key); f != "" {
			// one the platform has closed to every store is not on the page (F34)
			if slices.Contains(hidden, f) {
				continue
			}
			def, _ := featureOf(f)
			row.Group = def.Group
		}
		for _, st := range out.Stores {
			v, ok := now[st.BranchID][key]
			if !ok {
				continue
			}
			i := slices.IndexFunc(row.Stores, func(x HQSettingSpread) bool { return sameSettingOf(key, x.Value, v) })
			if i < 0 {
				row.Stores = append(row.Stores, HQSettingSpread{Value: v})
				i = len(row.Stores) - 1
			}
			row.Stores[i].Branches = append(row.Stores[i].Branches, st.BranchID)
		}
		if t, ok := tmpl[key]; ok {
			row.Mode, row.Value = t.Mode, t.Value
		} else if len(row.Stores) > 0 {
			// to start from: what the first store has
			row.Value = row.Stores[0].Value
		}
		out.Rows = append(out.Rows, row)
	}
	// the online methods of the head office's country (its first store's)
	if first, err := firstStore(ctx, a.DB, s.MerchantID, cur); err != nil {
		return nil, err
	} else if first != nil {
		po, err := payOptions(ctx, a.DB, first.ID)
		if err != nil {
			return nil, err
		}
		out.Country, out.Channels = po.Country, po.All
	}
	out.Unpublished = !sameTemplate(tmpl, last)
	err = rowsEach(ctx, a.DB, `SELECT p.id, p.created_at, COALESCE(NULLIF(u.display_name, ''), u.username, ''), p.stores, p.changed,
			p.override, p.for_branch, COALESCE(b.name, '')
		FROM hq_setting_publishes p LEFT JOIN users u ON u.id = p.by_user LEFT JOIN branches b ON b.id = p.for_branch
		WHERE p.merchant_id=$1 ORDER BY p.id DESC LIMIT 30`, []any{s.MerchantID}, func(r pgx.Rows) error {
		var p HQSettingPublish
		if err := r.Scan(&p.ID, &p.At, &p.By, &p.Stores, &p.Changed, &p.Override, &p.ForBranch, &p.ForName); err != nil {
			return err
		}
		out.Publishes = append(out.Publishes, p)
		return nil
	})
	return out, err
}

// HQSettingInput is one setting of the template: mode lock, suggest or ""
// (不管: left to the stores).
type HQSettingInput struct {
	Key   string       `json:"key"`
	Mode  string       `json:"mode"`
	Value SettingValue `json:"value"`
}

// HQSaveSettings replaces the template. No store changes until it is handed down.
func (a *App) HQSaveSettings(ctx context.Context, s *HQScope, by *User, in []HQSettingInput) error {
	if err := hqSettingsWritable(s); err != nil {
		return err
	}
	tmpl := map[string]hqTmpl{}
	for _, x := range in {
		if !slices.Contains(hqSettingKeys, x.Key) {
			return ErrValidation("no such setting: " + x.Key)
		}
		if _, dup := tmpl[x.Key]; dup {
			return ErrValidation("a setting twice: " + x.Key)
		}
		switch x.Mode {
		case "":
			continue
		case "lock", "suggest":
		default:
			return ErrValidation("a setting is locked, suggested or left to the stores")
		}
		if x.Key == "hours" && x.Mode == "lock" {
			return ErrD(http.StatusUnprocessableEntity, "VALIDATION", "the opening hours can only be suggested: each store may change them",
				map[string]any{"key": x.Key})
		}
		v, err := cleanSetting(x.Key, x.Value)
		if err != nil {
			return err
		}
		tmpl[x.Key] = hqTmpl{Mode: x.Mode, Value: v}
	}
	if err := checkHQFeatureTemplate(tmpl); err != nil {
		return err
	}
	if t, ok := tmpl["pay"]; ok && len(t.Value.Off) > 0 {
		var n int
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM pay_channels WHERE id = ANY($1)`, t.Value.Off).Scan(&n); err != nil {
			return err
		}
		if n != len(t.Value.Off) {
			return ErrValidation("no such online payment method")
		}
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		old, err := loadHQTemplate(ctx, tx, s.MerchantID)
		if err != nil {
			return err
		}
		if sameTemplate(old, tmpl) {
			return nil
		}
		// a look painted with a colour scheme the platform has put away is not
		// handed down anew; one that is already goes on (as at one store,
		// needPresetOffered; review d70f746 B38…-5)
		for key, t := range tmpl {
			l := t.Value.Look
			if l == nil || !l.presetPutAway() {
				continue
			}
			if was := old[key].Value.Look; was == nil || was.Theme != l.Theme || was.Preset != l.Preset {
				return errPresetGone()
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM hq_settings WHERE merchant_id=$1`, s.MerchantID); err != nil {
			return err
		}
		for _, key := range hqSettingKeys {
			t, ok := tmpl[key]
			if !ok {
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO hq_settings (merchant_id, key, mode, value, updated_by) VALUES ($1,$2,$3,$4,$5)`,
				s.MerchantID, key, t.Mode, t.Value.json(), by.ID); err != nil {
				return err
			}
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, "settings.saved", tmpl)
	})
}

// HQSettingLine is what a hand-down does to one setting of one store.
type HQSettingLine struct {
	BranchID int64         `json:"branch_id"`
	Name     string        `json:"name"`
	Key      string        `json:"key"`
	Mode     string        `json:"mode"`
	Action   string        `json:"action"` // set, same, kept, released, skipped
	Why      string        `json:"why"`
	Before   *SettingValue `json:"before"`
	After    *SettingValue `json:"after"`
	// Check: a feature skipped turning it off, what keeps it on there
	// (why in_use, needed: features_hq.go)
	Check *FeatureCheck `json:"check,omitempty"`
}

// HQSettingsPlan is the preview of a hand-down.
type HQSettingsPlan struct {
	Currency string          `json:"currency"`
	Lines    []HQSettingLine `json:"lines"`
	Stores   int             `json:"stores"`
	Changed  int             `json:"changed"`
	// Kept: suggestions stores have changed, kept unless overridden.
	Kept int `json:"kept"`
	// Away: stores of another currency, not handed down to.
	Away []HQSettingStore `json:"away"`
}

// planSettings works out a hand-down of tmpl to the stores (each with the
// settings it now has and the head office last handed it). A suggestion the
// store changed since is kept unless override; settings no longer in the
// template are released; opening hours a licence does not allow are
// skipped, and so is a look whose template is not made for what the store
// sells; a feature the store cannot switch as said is skipped, one it does
// not have passed over (features_hq.go).
func planSettings(ctx context.Context, q Querier, stores []HQSettingStore, tmpl map[string]hqTmpl, override bool) ([]HQSettingLine, error) {
	lines := []HQSettingLine{}
	for _, st := range stores {
		cur, err := storeSettingVals(ctx, q, st.BranchID)
		if err != nil {
			return nil, err
		}
		last := map[string]hqTmpl{}
		if err := rowsEach(ctx, q, `SELECT key, mode, value FROM branch_hq_settings WHERE branch_id=$1`, []any{st.BranchID},
			func(r pgx.Rows) error {
				var key string
				var t hqTmpl
				var raw []byte
				if err := r.Scan(&key, &t.Mode, &raw); err != nil {
					return err
				}
				if err := json.Unmarshal(raw, &t.Value); err != nil {
					return err
				}
				last[key] = t
				return nil
			}); err != nil {
			return nil, err
		}
		// the features this hand-down turns off at the store, in the order it does
		off := map[string]bool{}
		for _, key := range hqPlanKeys() {
			now, has := cur[key]
			t, in := tmpl[key]
			if !st.In {
				in = false
			}
			l, had := last[key]
			if !has {
				// a feature this kind of store does not have (GJ2): passed
				// over, let go if it had it
				if had {
					lines = append(lines, HQSettingLine{BranchID: st.BranchID, Name: st.Name, Key: key, Action: "released"})
				}
				continue
			}
			ln := HQSettingLine{BranchID: st.BranchID, Name: st.Name, Key: key, Mode: t.Mode, Before: ptr(now)}
			switch {
			case !in && !had:
				continue
			case !in:
				ln.Mode, ln.Action, ln.After = "", "released", ptr(now)
			case t.Mode == "suggest" && had && l.Mode == "suggest" && !override && !sameSettingOf(key, now, l.Value):
				ln.Action, ln.After = "kept", ptr(now)
			case sameSettingOf(key, now, t.Value):
				ln.Action, ln.After = "same", ptr(t.Value)
			default:
				ln.Action, ln.After = "set", ptr(t.Value)
				if f := hqFeature(key); f != "" {
					why, c, err := hqFeatureStops(ctx, q, st.BranchID, f, *t.Value.On, off)
					if err != nil {
						return nil, err
					}
					if why != "" {
						ln.Action, ln.Why, ln.After, ln.Check = "skipped", why, ptr(now), c
					} else if !*t.Value.On {
						off[f] = true
					}
				}
				if key == "hours" {
					if err := checkLicenceHours(ctx, q, st.BranchID, t.Value.Open, t.Value.Close); err != nil {
						ln.Action, ln.Why, ln.After = "skipped", "licence", ptr(now)
					}
				}
				if themeKeyChannel(key) != "" {
					if ok, err := themeFitsStore(ctx, q, st.BranchID, t.Value.Look); err != nil {
						return nil, err
					} else if !ok {
						ln.Action, ln.Why, ln.After = "skipped", "kind", ptr(now)
					} else if open, err := themeOpen(ctx, q, st.BranchID, t.Value.Look.Theme); err != nil {
						return nil, err
					} else if !open {
						ln.Action, ln.Why, ln.After = "skipped", "closed", ptr(now)
					}
				}
			}
			lines = append(lines, ln)
		}
	}
	return lines, nil
}

func countPlan(lines []HQSettingLine) (stores, changed, kept int) {
	seen := map[int64]bool{}
	for _, l := range lines {
		if l.Action == "set" {
			changed++
			if !seen[l.BranchID] {
				seen[l.BranchID] = true
				stores++
			}
		}
		if l.Action == "kept" {
			kept++
		}
	}
	return
}

// hqSettingTargets: the stores a hand-down reaches (of the currency) and
// those that only have settings to release (another currency now).
func hqSettingTargets(ctx context.Context, q Querier, merchantID int64, currency string) ([]HQSettingStore, []HQSettingStore, error) {
	all, err := hqSettingStores(ctx, q, merchantID, currency)
	if err != nil {
		return nil, nil, err
	}
	targets, away := []HQSettingStore{}, []HQSettingStore{}
	for _, st := range all {
		if st.In {
			targets = append(targets, st)
			continue
		}
		away = append(away, st)
		var had bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM branch_hq_settings WHERE branch_id=$1)`, st.BranchID).Scan(&had); err != nil {
			return nil, nil, err
		}
		if had {
			targets = append(targets, st)
		}
	}
	return targets, away, nil
}

// HQSettingsPreview is what handing the template down now would do.
func (a *App) HQSettingsPreview(ctx context.Context, s *HQScope, override bool) (*HQSettingsPlan, error) {
	if !s.Can(PermHQSettings) {
		return nil, errHQForbidden
	}
	cur, err := hqCurrency(ctx, a.DB, s.MerchantID)
	if err != nil {
		return nil, err
	}
	tmpl, err := loadHQTemplate(ctx, a.DB, s.MerchantID)
	if err != nil {
		return nil, err
	}
	targets, away, err := hqSettingTargets(ctx, a.DB, s.MerchantID, cur)
	if err != nil {
		return nil, err
	}
	lines, err := planSettings(ctx, a.DB, targets, tmpl, override)
	if err != nil {
		return nil, err
	}
	sortHQLines(lines)
	p := &HQSettingsPlan{Currency: cur, Lines: lines, Away: away}
	p.Stores, p.Changed, p.Kept = countPlan(lines)
	return p, nil
}

var errHQSettingsEmpty = Err(http.StatusConflict, "HQ_SETTINGS_EMPTY", "the template hands nothing down and nothing was handed down before")

// HQPublishSettings hands the template down to every store of the head
// office's currency.
func (a *App) HQPublishSettings(ctx context.Context, s *HQScope, by *User, override bool) (*HQSettingsPlan, error) {
	if err := hqSettingsWritable(s); err != nil {
		return nil, err
	}
	var out *HQSettingsPlan
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		cur, err := hqCurrency(ctx, tx, s.MerchantID)
		if err != nil {
			return err
		}
		tmpl, err := loadHQTemplate(ctx, tx, s.MerchantID)
		if err != nil {
			return err
		}
		lastID, _, _, err := lastHQSettings(ctx, tx, s.MerchantID)
		if err != nil {
			return err
		}
		if len(tmpl) == 0 && lastID == 0 {
			return errHQSettingsEmpty
		}
		targets, away, err := hqSettingTargets(ctx, tx, s.MerchantID, cur)
		if err != nil {
			return err
		}
		// the stores' rows first: a store saving its settings waits for the hand-down
		for _, st := range targets {
			if _, err := tx.Exec(ctx, `SELECT 1 FROM branches WHERE id=$1 FOR UPDATE`, st.BranchID); err != nil {
				return err
			}
		}
		lines, err := planSettings(ctx, tx, targets, tmpl, override)
		if err != nil {
			return err
		}
		out = &HQSettingsPlan{Currency: cur, Lines: lines, Away: away}
		out.Stores, out.Changed, out.Kept = countPlan(lines)
		id, err := a.writeSettingsHandDown(ctx, tx, s.MerchantID, cur, tmpl, override, nil, by.ID, lines, out.Stores, out.Changed)
		if err != nil {
			return err
		}
		sortHQLines(out.Lines)
		return hqLog(ctx, tx, s.MerchantID, by.ID, "settings.published", map[string]any{"id": id, "stores": out.Stores,
			"changed": out.Changed, "kept": out.Kept, "override": override})
	})
	return out, err
}

// writeSettingsHandDown records a hand-down and writes it into the stores,
// in the order of its lines.
func (a *App) writeSettingsHandDown(ctx context.Context, tx pgx.Tx, merchantID int64, currency string, tmpl map[string]hqTmpl,
	override bool, forBranch *int64, by int64, lines []HQSettingLine, stores, changed int) (int64, error) {
	var byID *int64
	if by > 0 {
		byID = &by
	}
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO hq_setting_publishes (merchant_id, currency, settings, override, for_branch, stores, changed, by_user)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, merchantID, currency, jsonOf(tmpl), override, forBranch, stores, changed, byID).
		Scan(&id); err != nil {
		return 0, err
	}
	actor := Actor{Type: "staff", ID: by}
	if by == 0 {
		actor = Actor{Type: "system"}
	}
	touched := map[int64][]string{}
	for _, l := range lines {
		var before, after *string
		if l.Before != nil {
			before = ptr(l.Before.json())
		}
		if l.After != nil {
			after = ptr(l.After.json())
		}
		var checks []byte
		if l.Check != nil {
			checks = jsonOf(l.Check)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO hq_setting_publish_lines (publish_id, branch_id, key, mode, action, why, before, after, checks)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`, id, l.BranchID, l.Key, l.Mode, l.Action, l.Why, before, after, checks); err != nil {
			return 0, err
		}
		// a locked look already the store's: 店铺装修 on, which it shows with
		if l.Action == "same" && l.Mode == "lock" && themeKeyChannel(l.Key) != "" {
			if err := a.hqDecorOn(ctx, tx, l.BranchID, actor); err != nil {
				return 0, err
			}
		}
		switch l.Action {
		case "set":
			if err := a.writeStoreSetting(ctx, tx, l.BranchID, l.Key, l.Mode, *l.After, actor); err != nil {
				return 0, err
			}
			touched[l.BranchID] = append(touched[l.BranchID], l.Key)
			fallthrough
		case "same", "kept":
			t := tmpl[l.Key]
			if _, err := tx.Exec(ctx, `INSERT INTO branch_hq_settings (branch_id, key, mode, value, publish_id) VALUES ($1,$2,$3,$4,$5)
				ON CONFLICT (branch_id, key) DO UPDATE SET mode=EXCLUDED.mode, value=EXCLUDED.value, publish_id=EXCLUDED.publish_id`,
				l.BranchID, l.Key, t.Mode, t.Value.json(), id); err != nil {
				return 0, err
			}
		case "released":
			if _, err := tx.Exec(ctx, `DELETE FROM branch_hq_settings WHERE branch_id=$1 AND key=$2`, l.BranchID, l.Key); err != nil {
				return 0, err
			}
		}
	}
	for bid, keys := range touched {
		if err := audit(ctx, tx, bid, 0, actor, "settings.hq_published", map[string]any{"publish_id": id, "keys": keys}); err != nil {
			return 0, err
		}
		if err := notify(ctx, tx, Event{BranchID: bid}); err != nil {
			return 0, err
		}
	}
	return id, nil
}

// hqSettingsForNewStore gives a store that opens the last hand-down (as
// the goods: 新店直接拿总部的), its own settings copied from another store
// or not.
func (a *App) hqSettingsForNewStore(ctx context.Context, tx pgx.Tx, merchantID, branchID, by int64) error {
	lastID, cur, snap, err := lastHQSettings(ctx, tx, merchantID)
	if err != nil || lastID == 0 || len(snap) == 0 {
		return err
	}
	var st HQSettingStore
	if err := tx.QueryRow(ctx, `SELECT id, name, currency FROM branches WHERE id=$1`, branchID).
		Scan(&st.BranchID, &st.Name, &st.Currency); err != nil {
		return err
	}
	if st.Currency != cur {
		return nil
	}
	st.In = true
	lines, err := planSettings(ctx, tx, []HQSettingStore{st}, snap, true)
	if err != nil {
		return err
	}
	stores, changed, _ := countPlan(lines)
	_, err = a.writeSettingsHandDown(ctx, tx, merchantID, cur, snap, true, &branchID, by, lines, stores, changed)
	return err
}

// HQSettingRecord is one hand-down with what it did.
type HQSettingRecord struct {
	HQSettingPublish
	Lines []HQSettingLine `json:"lines"`
}

func (a *App) HQSettingsPublished(ctx context.Context, s *HQScope, id int64) (*HQSettingRecord, error) {
	if !s.Can(PermHQSettings) {
		return nil, errHQForbidden
	}
	r := &HQSettingRecord{Lines: []HQSettingLine{}}
	err := a.DB.QueryRow(ctx, `SELECT p.id, p.created_at, COALESCE(NULLIF(u.display_name, ''), u.username, ''), p.stores, p.changed,
			p.override, p.for_branch, COALESCE(b.name, '')
		FROM hq_setting_publishes p LEFT JOIN users u ON u.id = p.by_user LEFT JOIN branches b ON b.id = p.for_branch
		WHERE p.id=$1 AND p.merchant_id=$2`, id, s.MerchantID).
		Scan(&r.ID, &r.At, &r.By, &r.Stores, &r.Changed, &r.Override, &r.ForBranch, &r.ForName)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.Lines, err = hqSettingLines(ctx, a.DB, id, "")
	return r, err
}

// hqSettingLines reads what a hand-down did, store by store in the page's
// order; only what it did so (action) when one is given.
func hqSettingLines(ctx context.Context, q Querier, id int64, action string) ([]HQSettingLine, error) {
	out := []HQSettingLine{}
	err := rowsEach(ctx, q, `SELECT l.branch_id, b.name, l.key, l.mode, l.action, l.why, l.before, l.after, l.checks
		FROM hq_setting_publish_lines l JOIN branches b ON b.id = l.branch_id WHERE l.publish_id=$1 AND ($3 = '' OR l.action = $3)
		ORDER BY l.branch_id, array_position($2::text[], l.key)`, []any{id, hqSettingKeys, action}, func(rw pgx.Rows) error {
		var l HQSettingLine
		var before, after, checks []byte
		if err := rw.Scan(&l.BranchID, &l.Name, &l.Key, &l.Mode, &l.Action, &l.Why, &before, &after, &checks); err != nil {
			return err
		}
		for _, x := range []struct {
			raw []byte
			to  **SettingValue
		}{{before, &l.Before}, {after, &l.After}} {
			if x.raw != nil {
				var v SettingValue
				if err := json.Unmarshal(x.raw, &v); err != nil {
					return err
				}
				*x.to = &v
			}
		}
		if checks != nil {
			l.Check = &FeatureCheck{}
			if err := json.Unmarshal(checks, l.Check); err != nil {
				return err
			}
		}
		out = append(out, l)
		return nil
	})
	return out, err
}

// ---------- the store's side ----------

// StoreHQSettings is what the head office hands a store: the locked
// settings it cannot change and the suggested ones (with whether the store
// has its own now).
type StoreHQSettings struct {
	Locks     map[string]SettingValue `json:"locks"`
	Suggested map[string]SettingValue `json:"suggested"`
}

func (a *App) StoreHQSettingsOf(ctx context.Context, branchID int64) (*StoreHQSettings, error) {
	out := &StoreHQSettings{Locks: map[string]SettingValue{}, Suggested: map[string]SettingValue{}}
	err := rowsEach(ctx, a.DB, `SELECT key, mode, value FROM branch_hq_settings WHERE branch_id=$1`, []any{branchID},
		func(r pgx.Rows) error {
			var key, mode string
			var raw []byte
			if err := r.Scan(&key, &mode, &raw); err != nil {
				return err
			}
			var v SettingValue
			if err := json.Unmarshal(raw, &v); err != nil {
				return err
			}
			if mode == "lock" {
				out.Locks[key] = v
			} else {
				out.Suggested[key] = v
			}
			return nil
		})
	return out, err
}

func errHQSetting(key string) error {
	return ErrD(http.StatusConflict, "HQ_SETTING", "the head office sets this for every store", map[string]any{"key": key})
}

// checkHQLocks refuses a store's save that would change a setting the head
// office locks (want: what the store would have; a key not in want is not
// changed by the save). Call it with the store's row locked.
func checkHQLocks(ctx context.Context, q Querier, branchID int64, want map[string]SettingValue) error {
	return rowsEach(ctx, q, `SELECT key, value FROM branch_hq_settings WHERE branch_id=$1 AND mode='lock'`, []any{branchID},
		func(r pgx.Rows) error {
			var key string
			var raw []byte
			if err := r.Scan(&key, &raw); err != nil {
				return err
			}
			w, ok := want[key]
			if !ok {
				return nil
			}
			var v SettingValue
			if err := json.Unmarshal(raw, &v); err != nil {
				return err
			}
			if !sameSettingOf(key, v, w) {
				return errHQSetting(key)
			}
			return nil
		})
}

// settingsInputVals is what a save of the store's settings page would leave
// of the settings the head office can lock (0 minutes: kept as they are).
func settingsInputVals(in SettingsInput) map[string]SettingValue {
	out := map[string]SettingValue{
		"tax":       {RateBP: ptr(in.TaxRateBP), Inclusive: ptr(in.TaxInclusive)},
		"service":   {RateBP: ptr(in.ServiceChargeBP)},
		"packaging": {Amount: ptr(in.PackagingFee)},
		"min_order": {Amount: ptr(in.MinOrderAmount)},
		"accept":    {Minutes: ptr(in.AcceptTimeoutMinutes)},
		"prep":      {Minutes: ptr(in.PrepMinutes)},
		"hours":     {Open: in.OpenTime, Close: in.CloseTime},
	}
	for key, m := range map[string]int{"addon": in.AddonConfirmMinutes, "cook_target": in.CookTargetMinutes,
		"kitchen_slow": in.KitchenSlowMinutes} {
		if m != 0 {
			out[key] = SettingValue{Minutes: ptr(m)}
		}
	}
	return out
}

// ---------- LS14 ----------

// checkHQSettings: every setting the head office locks at a store is what
// the store has, and what the hand-down that locked it gave (LS14).
func checkHQSettings(ctx context.Context, q Querier, bad *[]string) error {
	type row struct {
		branch  int64
		name    string
		key     string
		value   SettingValue
		publish map[string]hqTmpl
	}
	var rows []row
	if err := rowsEach(ctx, q, `SELECT s.branch_id, b.name, s.key, s.value, p.settings FROM branch_hq_settings s
			JOIN branches b ON b.id = s.branch_id JOIN hq_setting_publishes p ON p.id = s.publish_id
		WHERE s.mode = 'lock' ORDER BY s.branch_id, s.key`, nil, func(r pgx.Rows) error {
		var x row
		var raw, snap []byte
		if err := r.Scan(&x.branch, &x.name, &x.key, &raw, &snap); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &x.value); err != nil {
			return err
		}
		if err := json.Unmarshal(snap, &x.publish); err != nil {
			return err
		}
		rows = append(rows, x)
		return nil
	}); err != nil {
		return err
	}
	// a feature the platform has closed may have been turned off for the
	// store whatever the head office locks (§21.8 of MERCHANT_FEATURES_DESIGN)
	closed, err := readPlatformFeatures(ctx, q)
	if err != nil {
		return err
	}
	for _, x := range rows {
		now, err := storeSettingVals(ctx, q, x.branch)
		if err != nil {
			return err
		}
		if t, ok := x.publish[x.key]; !ok || t.Mode != "lock" || !sameSettingOf(x.key, t.Value, x.value) {
			*bad = append(*bad, fmt.Sprintf("LS14 store %d (%s): %s is locked at %s, the hand-down that locked it gave %s",
				x.branch, x.name, x.key, x.value.json(), t.Value.json()))
		}
		has, ok := now[x.key]
		if f := hqFeature(x.key); f != "" && (!ok || closed[f].closed) {
			// a feature its kind of store no longer has (GJ2): nothing to lock
			continue
		}
		if !sameSettingOf(x.key, has, x.value) {
			*bad = append(*bad, fmt.Sprintf("LS14 store %d (%s): the head office locks %s at %s, the store has %s",
				x.branch, x.name, x.key, x.value.json(), now[x.key].json()))
		}
	}
	return nil
}
