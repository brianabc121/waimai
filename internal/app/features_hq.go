package app

// 总部设置下发“进阶功能” (商家端普通版和进阶功能第二批④,
// docs/MERCHANT_FEATURES_DESIGN.md §10, GJ16; docs/CHAIN_DESIGN.md §24.20).
//
// The head office's template of store settings has every feature as a
// setting of its own, f.<feature>: {on}, turned on or off, locked or
// suggested, or left to the stores (不在模板里). A hand-down switches a
// store's feature as its owner would (switchFeature, source hq): what it
// needs is turned on with it (GJ23); it is turned off only when nothing is
// in use there and no feature on there needs it, else that store is skipped
// and the record says why (GJ6: 不硬关). A store that has no such feature
// (GJ2) is passed over. A feature the head office locks its store cannot
// switch (FEATURE_LOCKED); a store handed a locked look of its pages
// (theme_*) has 店铺装修 locked on, as the look shows only with it.

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

const hqFeaturePrefix = "f."

// hqFeature is the feature of a setting key; "" for the other settings.
func hqFeature(key string) string {
	if k, ok := strings.CutPrefix(key, hqFeaturePrefix); ok {
		return k
	}
	return ""
}

// featureHQKeys are the settings of the features, in the 进阶功能 page's order.
func featureHQKeys() []string {
	out := make([]string, 0, len(featureCatalog))
	for _, d := range featureCatalog {
		out = append(out, hqFeaturePrefix+d.Key)
	}
	return out
}

// hqPlanKeys are the settings in the order a hand-down goes through them: a
// feature others need comes after them, so that turned off with them it is
// turned off after them (GJ23). Turned on, what it needs comes on with it.
func hqPlanKeys() []string {
	needed := map[string]bool{}
	for _, d := range featureCatalog {
		for _, r := range d.Requires {
			needed[hqFeaturePrefix+r] = true
		}
	}
	out, later := []string{}, []string{}
	for _, k := range hqSettingKeys {
		if needed[k] {
			later = append(later, k)
		} else {
			out = append(out, k)
		}
	}
	return append(out, later...)
}

// sortHQLines puts a plan's lines store by store in the page's order.
func sortHQLines(lines []HQSettingLine) {
	store := map[int64]int{}
	for _, l := range lines {
		if _, ok := store[l.BranchID]; !ok {
			store[l.BranchID] = len(store)
		}
	}
	slices.SortStableFunc(lines, func(x, y HQSettingLine) int {
		if d := store[x.BranchID] - store[y.BranchID]; d != 0 {
			return d
		}
		return slices.Index(hqSettingKeys, x.Key) - slices.Index(hqSettingKeys, y.Key)
	})
}

// featuresOfStore are the features the store has (GJ2) and whether each is
// on now, as settings (f.<feature>: {on}).
func featuresOfStore(ctx context.Context, q Querier, branchID int64, out map[string]SettingValue) error {
	var modes []string
	if err := q.QueryRow(ctx, `SELECT service_modes FROM branches WHERE id=$1`, branchID).Scan(&modes); err != nil {
		return err
	}
	st := featStoreOf(modes)
	keys := []string{}
	for _, d := range featureCatalog {
		if st.has(d) {
			keys = append(keys, d.Key)
		}
	}
	return rowsEach(ctx, q, `SELECT k, feature_on($1, k) FROM unnest($2::text[]) k`, []any{branchID, keys}, func(r pgx.Rows) error {
		var k string
		var on bool
		if err := r.Scan(&k, &on); err != nil {
			return err
		}
		out[hqFeaturePrefix+k] = SettingValue{On: ptr(on)}
		return nil
	})
}

// hqFeatureStops says why a hand-down cannot switch a store's feature, as
// the store's owner could not (§7): turning it off, "needed" while a
// feature on there needs it (GJ23) and "in_use" while something is in use
// (GJ6), with the check; turning it on, "not_ready" while the store has
// to set something up first (见面点 placed on the map). off: the features
// the same hand-down turns off there before, which need it no longer.
func hqFeatureStops(ctx context.Context, q Querier, branchID int64, key string, on bool, off map[string]bool) (string, *FeatureCheck, error) {
	def, st, err := switchable(ctx, q, branchID, key)
	if err != nil {
		return "", nil, err
	}
	if on {
		// the platform keeps every store from turning it on (§21.8)
		if closed, err := featureClosed(ctx, q, key); err != nil {
			return "", nil, err
		} else if closed {
			return "closed", nil, nil
		}
		if def.onCheck == nil {
			return "", nil, nil
		}
		var refused *Error
		if err := def.onCheck(ctx, q, branchID); errors.As(err, &refused) {
			return "not_ready", nil, nil
		} else if err != nil {
			return "", nil, err
		}
		return "", nil, nil
	}
	c, err := offCheck(ctx, q, branchID, def, st)
	if err != nil {
		return "", nil, err
	}
	c.NeededBy = slices.DeleteFunc(c.NeededBy, func(k string) bool { return off[k] })
	if len(c.NeededBy) > 0 {
		return "needed", c, nil
	}
	if c.Stops() {
		return "in_use", c, nil
	}
	return "", nil, nil
}

// checkHQFeatureTemplate refuses a template that turns a feature on and
// what it needs off (GJ23), or 店铺装修 off while it hands a look of the
// store's pages down, which shows only with 店铺装修 on.
func checkHQFeatureTemplate(tmpl map[string]hqTmpl) error {
	off := func(k string) bool {
		t, ok := tmpl[hqFeaturePrefix+k]
		return ok && !*t.Value.On
	}
	for _, key := range hqSettingKeys {
		t, ok := tmpl[key]
		f := hqFeature(key)
		if !ok || f == "" || !*t.Value.On {
			continue
		}
		def, _ := featureOf(f)
		for _, r := range def.Requires {
			if off(r) {
				return ErrD(http.StatusUnprocessableEntity, "VALIDATION", "a feature turned on needs one the template turns off",
					map[string]any{"key": key, "needs": hqFeaturePrefix + r})
			}
		}
	}
	if off("decor") {
		for _, ch := range ThemeChannels {
			if _, ok := tmpl[themeHQKey(ch)]; ok {
				return ErrD(http.StatusUnprocessableEntity, "VALIDATION", "the look of the store's pages shows only with 店铺装修 on",
					map[string]any{"key": hqFeaturePrefix + "decor", "needs": themeHQKey(ch)})
			}
		}
	}
	return nil
}

// featureLockedSQL says the head office locks the feature k of the store b
// (GJ16): the hand-down the store last had locks it, or, for 店铺装修, a
// look of the store's pages.
func featureLockedSQL(b, k string) string {
	return `EXISTS (SELECT 1 FROM branch_hq_settings h WHERE h.branch_id = ` + b + ` AND h.mode = 'lock'
		AND (h.key = 'f.' || ` + k + ` OR (` + k + ` = 'decor' AND h.key IN ('theme_delivery', 'theme_qr', 'theme_ipad'))))`
}

// hqDecorOn turns 店铺装修 on at a store handed a look of its pages, which
// shows only with it on; a store without it (GJ20) has none.
func (a *App) hqDecorOn(ctx context.Context, tx pgx.Tx, branchID int64, actor Actor) error {
	if _, _, err := switchable(ctx, tx, branchID, "decor"); errors.Is(err, ErrNotFound) {
		return nil
	} else if err != nil {
		return err
	}
	return a.switchFeature(ctx, tx, branchID, "decor", true, actor.ID, "hq")
}
