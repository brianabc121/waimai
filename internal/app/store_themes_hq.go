package app

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// A chain's head office and the store page's look (docs/STORE_THEME_DESIGN.md
// §6.4, §17.9; docs/CHAIN_DESIGN.md §13): the look of each way in is one more
// setting the head office hands down (hq_settings.go), theme_delivery,
// theme_qr and theme_ipad, locked (the store cannot change it) or suggested
// (written in, the store may change it). It is the store's own look that is
// handed down (brand 0, its main brand's page); a brand of the store set
// apart keeps its own (Q6).
//
// What a block shows of the store's own (its goods, a category, a
// promotional picture: themePick) is not the head office's: ids of one
// store mean nothing at another. The head office's look has them empty;
// handing it down keeps each store's own where the block is still there,
// and a locked store may still pick them (§6.4 "分店只能换物料").

// themeHQKey is the hand-down's key of a channel's look.
func themeHQKey(channel string) string { return "theme_" + channel }

// themeKeyChannel is the channel a hand-down key is the look of ("" when it
// is not one).
func themeKeyChannel(key string) string {
	ch, ok := strings.CutPrefix(key, "theme_")
	if !ok || validThemeChannel(ch) != nil {
		return ""
	}
	return ch
}

// themePick: a setting holding the store's own things, the store's to pick
// under a head office's look.
func themePick(s ThemeSetting) bool {
	return s.Type == "items" || s.Type == "category" || s.Type == "media"
}

func (l ThemeLook) clone() ThemeLook {
	b, _ := json.Marshal(l)
	var c ThemeLook
	_ = json.Unmarshal(b, &c)
	return c
}

// withoutPicks is the look with the store's own picks at the template's
// defaults, and without changes to the colour scheme that change nothing
// (as the editor keeps it): what a head office hands down, and what a lock
// compares.
func (l ThemeLook) withoutPicks(d ThemeDef, channel string) ThemeLook {
	c := l.clone()
	if p, ok := d.preset(c.Preset); ok {
		for k, v := range c.Tokens {
			if strings.EqualFold(fmtToken(v), fmtToken(p.Tokens[k])) {
				delete(c.Tokens, k)
			}
		}
		if len(c.Tokens) == 0 {
			c.Tokens = nil
		}
	}
	blank := func(defs []ThemeSetting, values map[string]any) {
		for _, s := range defs {
			if themePick(s) {
				if _, ok := values[s.ID]; ok {
					values[s.ID] = s.defaultFor(channel)
				}
			}
		}
	}
	blank(d.Settings, c.Settings)
	for _, s := range c.Sections {
		if sd, ok := d.section(s.Type); ok {
			blank(sd.Settings, s.Settings)
		}
	}
	return c
}

// lookToday is a kept look as its template reads it today, without a
// store's picks: the blocks and settings a later version added are there
// at their defaults. One the platform no longer has is left as kept.
func lookToday(channel string, l *ThemeLook) *ThemeLook {
	c := l.clone()
	if c.normalize(channel) != nil {
		return l
	}
	d, _ := themeDef(c.Theme)
	c = c.withoutPicks(d, channel)
	return &c
}

func fmtToken(v any) string {
	if n, ok := wholeNumber(v); ok {
		return strconv.Itoa(n)
	}
	s, _ := v.(string)
	return s
}

// withPicksOf is the look with the store's own picks of from (the store's
// look now) where from is of the same template and has the setting: the
// page's, or the block of the same name and kind.
func (l ThemeLook) withPicksOf(d ThemeDef, from ThemeLook) ThemeLook {
	c := l.clone()
	if from.Theme != c.Theme {
		return c
	}
	take := func(defs []ThemeSetting, to, of map[string]any) {
		for _, s := range defs {
			if v, ok := of[s.ID]; ok && themePick(s) && to != nil {
				to[s.ID] = v
			}
		}
	}
	take(d.Settings, c.Settings, from.Settings)
	for _, s := range c.Sections {
		sd, ok := d.section(s.Type)
		if !ok {
			continue
		}
		for _, f := range from.Sections {
			if f.ID == s.ID && f.Type == s.Type {
				take(sd.Settings, s.Settings, f.Settings)
			}
		}
	}
	return c
}

// cleanThemeSetting is a head office's look for a channel as kept: a
// template the platform has for the channel, colours that can be read, and
// none of a store's own picks (they are each store's).
func cleanThemeSetting(channel string, v SettingValue) (SettingValue, error) {
	if v.Look == nil {
		return SettingValue{}, ErrD(422, "VALIDATION", "pick the look to hand down", map[string]any{"key": themeHQKey(channel)})
	}
	l := v.Look.clone()
	if err := l.normalize(channel); err != nil {
		return SettingValue{}, err
	}
	d, _ := themeDef(l.Theme)
	if f := contrastFindings(l.tokens(d)); len(f) > 0 {
		return SettingValue{}, themeContrastErr(f)
	}
	l = l.withoutPicks(d, channel)
	return SettingValue{Look: &l}, nil
}

// storeThemeVal is the store's own look on a channel as the head office
// compares it: what guests see (the default until one is published, the
// default too for one the platform no longer has), its picks left out.
func storeThemeVal(ctx context.Context, q Querier, branchID int64, channel string) (SettingValue, error) {
	l, _, err := storeLook(ctx, q, branchID, 0, channel)
	if err != nil {
		return SettingValue{}, err
	}
	if l.normalize(channel) != nil {
		l = DefaultLook(channel)
		_ = l.normalize(channel)
	}
	d, _ := themeDef(l.Theme)
	l = l.withoutPicks(d, channel)
	return SettingValue{Look: &l}, nil
}

// themeFitsStore: the template is made for what the store sells (a
// hand-down skips a store it is not, why "kind").
func themeFitsStore(ctx context.Context, q Querier, branchID int64, l *ThemeLook) (bool, error) {
	if l == nil {
		return false, nil
	}
	d, ok := themeDef(l.Theme)
	if !ok {
		return false, nil
	}
	b, err := readBranch(ctx, q, branchID)
	if err != nil {
		return false, err
	}
	return d.covers(themeKindsOf(b)), nil
}

// writeStoreTheme publishes the head office's look as the store's own on
// the channel, with the store's picks kept. A lock drops the store's draft
// (it could not be published); a suggestion leaves it. The owner's words in
// it are translated with the store's texts.
func writeStoreTheme(ctx context.Context, tx pgx.Tx, branchID int64, channel, mode string, v SettingValue, actor Actor) error {
	if v.Look == nil {
		return ErrValidation("no look to hand down")
	}
	d, ok := themeDef(v.Look.Theme)
	if !ok {
		return ErrValidation("there is no such template")
	}
	now, _, err := storeLook(ctx, tx, branchID, 0, channel)
	if err != nil {
		return err
	}
	l := v.Look.withPicksOf(d, now)
	if err := publishLook(ctx, tx, branchID, 0, channel, l, actor, 0, mode != "lock"); err != nil {
		return err
	}
	if len(themeWords(d, l)) > 0 {
		return queueTranslate(ctx, tx, branchID, false)
	}
	return nil
}

// themeHQModes are the channels whose look the head office hands the store,
// and how (lock or suggest).
func themeHQModes(ctx context.Context, q Querier, branchID int64) (map[string]string, error) {
	out := map[string]string{}
	err := rowsEach(ctx, q, `SELECT key, mode FROM branch_hq_settings WHERE branch_id=$1 AND key LIKE 'theme\_%'`,
		[]any{branchID}, func(r pgx.Rows) error {
			var key, mode string
			if err := r.Scan(&key, &mode); err != nil {
				return err
			}
			if ch := themeKeyChannel(key); ch != "" {
				out[ch] = mode
			}
			return nil
		})
	return out, err
}

// checkThemeLock refuses a look of the store's own (brand 0) on a channel
// whose look the head office locks, unless only the store's picks differ
// (l normalized).
func checkThemeLock(ctx context.Context, q Querier, branchID, brandID int64, channel string, l ThemeLook) error {
	if brandID != 0 {
		return nil
	}
	d, ok := themeDef(l.Theme)
	if !ok {
		return ErrValidation("there is no such template")
	}
	bare := l.withoutPicks(d, channel)
	return checkHQLocks(ctx, q, branchID, map[string]SettingValue{themeHQKey(channel): {Look: &bare}})
}

// lockThemeHQ waits for a hand-down to the store before its own look is
// published (the hand-down holds the store's row first, as it does for the
// other settings).
func lockThemeHQ(ctx context.Context, tx pgx.Tx, branchID, brandID int64) error {
	if brandID != 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `SELECT 1 FROM branches WHERE id=$1 FOR SHARE`, branchID)
	return err
}
