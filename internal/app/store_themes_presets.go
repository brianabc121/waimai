package app

// Colour schemes the platform adds to its own templates
// (docs/STORE_THEME_DESIGN.md §10 "配色方案"; third batch, §17.15): data,
// not code. A scheme is the template's tokens with other colours, held to
// the same contrast (MB11, themePairs) as the template's own, with a name in
// Chinese and English; once added every store may pick it. Its colours never
// change (stores may be painted with it): the platform adds another and
// puts the old one away (hidden), which is no longer offered while the
// stores that use it keep it.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// themePresetMax is the most schemes the platform adds to one template
// (put away ones too).
const themePresetMax = 12

// themePresetNameMax is the longest a scheme's name may be, in letters.
const themePresetNameMax = 20

// themePresets are the platform's schemes by template, as this server last
// read them (LoadThemePresets: at start, after the platform changes one,
// every few seconds in every process (WatchSettings), and at once when a
// look names a scheme this process has not heard of, schemeAddedElsewhere).
var themePresets atomic.Pointer[map[string][]ThemePreset]

// themePresetsFrom is the server whose database the schemes are read from
// again; themePresetsNow the reading under way for a scheme not known, one
// at a time, and themePresetsLast the one that ended last.
var (
	themePresetsFrom atomic.Pointer[App]
	themePresetsMu   sync.Mutex
	themePresetsNow,
	themePresetsLast *presetsRead
)

type presetsRead struct {
	began, ended time.Time
	ok           bool
	done         chan struct{}
}

// themePresetsUnknown are the schemes asked for that were not among those
// read (under themePresetsMu), each for themePresetsAfterBad: a store's look
// may name one a later version of its template no longer has, and each guest
// who opened its page had them all read again (review 1184f67 B38-6).
var themePresetsUnknown = map[string]time.Time{}

// themePresetsUnknownMax: how many are kept in mind.
const themePresetsUnknownMax = 500

// themePresetsAfterBad is how long this process does not go to the database
// for a scheme not known after it could not read them, and for the very one
// that was not among them.
const themePresetsAfterBad = 2 * time.Second

// schemeAddedElsewhere reads the platform's schemes again for a look that
// names one this process does not know: the platform may have added it
// through another server since the last read (the worker read them only
// at its start, and a second API server up to a minute late: the store's
// own words were then never translated, and its guests saw classic;
// review 21f1e0c B39-2). One asking while another reads waits for it
// (review d70f746 B38…-10), and those who came after it began then share a
// new reading: the scheme may have been added in between (review bea0966
// B38…B36-8). When the database does not answer, all who wait are done with
// the one reading that failed; they had queued, three seconds each, one after
// the other (B38…B36-1). It says whether they were read.
func schemeAddedElsewhere(theme, key string) bool {
	a, name := themePresetsFrom.Load(), theme+"/"+key
	if a == nil {
		return false
	}
	themePresetsMu.Lock()
	none := time.Since(themePresetsUnknown[name]) < themePresetsAfterBad
	themePresetsMu.Unlock()
	if none || !readPresetsSince(a) {
		return false
	}
	if d, ok := themeDef(theme); ok {
		if _, ok := d.preset(key); !ok {
			themePresetsMu.Lock()
			if len(themePresetsUnknown) >= themePresetsUnknownMax {
				clear(themePresetsUnknown)
			}
			themePresetsUnknown[name] = time.Now()
			themePresetsMu.Unlock()
		}
	}
	return true
}

// readPresetsSince reads them in a reading that began after this was asked.
func readPresetsSince(a *App) bool {
	asked := time.Now()
	for {
		themePresetsMu.Lock()
		r, last := themePresetsNow, themePresetsLast
		if r == nil {
			if last != nil && !last.ok && time.Since(last.ended) < themePresetsAfterBad {
				themePresetsMu.Unlock()
				return false
			}
			r = &presetsRead{began: time.Now(), done: make(chan struct{})}
			themePresetsNow = r
			themePresetsMu.Unlock()
			return a.readPresets(r)
		}
		themePresetsMu.Unlock()
		<-r.done
		if !r.ok || !r.began.Before(asked) {
			return r.ok
		}
	}
}

// readPresets is one reading; those waiting for it go on as it ends.
func (a *App) readPresets(r *presetsRead) bool {
	defer func() {
		themePresetsMu.Lock()
		r.ended, themePresetsNow, themePresetsLast = time.Now(), nil, r
		themePresetsMu.Unlock()
		close(r.done)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := a.LoadThemePresets(ctx); err != nil {
		log.Printf("theme presets: %v", err)
		return false
	}
	r.ok = true
	return true
}

// withPlatformPresets are the templates with the platform's schemes after
// their own (one with a key of the template's own left out).
func withPlatformPresets(list []ThemeDef) []ThemeDef {
	m := themePresets.Load()
	if m == nil || len(*m) == 0 {
		return list
	}
	out := slices.Clone(list)
	for i, d := range out {
		for _, p := range (*m)[d.Key] {
			if _, own := d.preset(p.Key); !own {
				out[i].Presets = append(slices.Clip(out[i].Presets), p)
			}
		}
	}
	return out
}

// LoadThemePresets reads the platform's schemes.
func (a *App) LoadThemePresets(ctx context.Context) error {
	rows, err := a.DB.Query(ctx, `SELECT theme, key, name, tokens, hidden FROM theme_presets ORDER BY created_at, key`)
	if err != nil {
		return err
	}
	defer rows.Close()
	m := map[string][]ThemePreset{}
	for rows.Next() {
		var theme string
		var p ThemePreset
		var name, tokens []byte
		if err := rows.Scan(&theme, &p.Key, &name, &tokens, &p.Hidden); err != nil {
			return err
		}
		if err := json.Unmarshal(name, &p.Name); err != nil {
			return err
		}
		if err := json.Unmarshal(tokens, &p.Tokens); err != nil {
			return err
		}
		p.Platform = true
		m[theme] = append(m[theme], p)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	themePresets.Store(&m)
	themePresetsFrom.Store(a)
	return nil
}

func (a *App) reloadThemePresets(ctx context.Context) {
	if err := a.LoadThemePresets(ctx); err != nil {
		log.Printf("store templates: the platform's colour schemes were not read again: %v", err)
	}
}

// ThemePresetName is a scheme of the platform's by its name, for the pages
// that show a look's scheme without the template's list (the history, the
// head office's settings).
type ThemePresetName struct {
	Theme string            `json:"theme"`
	Key   string            `json:"key"`
	Name  map[string]string `json:"name"`
}

// ThemePresetNames are the platform's schemes' names, put away ones too.
func ThemePresetNames() []ThemePresetName {
	out := []ThemePresetName{}
	m := themePresets.Load()
	if m == nil {
		return out
	}
	for _, theme := range slices.Sorted(maps.Keys(*m)) {
		for _, p := range (*m)[theme] {
			out = append(out, ThemePresetName{Theme: theme, Key: p.Key, Name: p.Name})
		}
	}
	return out
}

// ThemeContrast is one pair of MB11 on a scheme: the colours read one on
// the other, how far apart they must be and are.
type ThemeContrast struct {
	FG    string  `json:"fg"`
	BG    string  `json:"bg"`
	Min   float64 `json:"min"`
	Ratio float64 `json:"ratio"`
	OK    bool    `json:"ok"`
}

func themeContrast(t map[string]any) []ThemeContrast {
	out := make([]ThemeContrast, 0, len(themePairs))
	for _, p := range themePairs {
		r := contrastRatio(tokenColour(t, p.fg), tokenColour(t, p.bg))
		out = append(out, ThemeContrast{FG: p.fg, BG: p.bg, Min: p.min, Ratio: float64(int(r*100)) / 100, OK: r >= p.min})
	}
	return out
}

// presetTokens checks a scheme's tokens against the template's first scheme:
// the same tokens, colours as #rrggbb, the corners 0 to 32, one of the
// template's font groups, one of the spacings; and what MB11 says of it.
func presetTokens(d ThemeDef, in map[string]any) (map[string]any, []ThemeContrast, error) {
	if len(d.Presets) == 0 {
		return nil, nil, ErrValidation("the template has no colour scheme to start from")
	}
	base := d.Presets[0].Tokens
	out := map[string]any{}
	for k := range in {
		if _, ok := base[k]; !ok {
			return nil, nil, ErrValidation("the template's colour schemes have no " + k)
		}
	}
	for k, was := range base {
		v, ok := in[k]
		if !ok {
			return nil, nil, ErrValidation("the colour scheme needs " + k)
		}
		switch {
		case k == "radius":
			r, ok := wholeNumber(v)
			if !ok || r < 0 || r > themeMaxRadius {
				return nil, nil, ErrValidation(fmt.Sprintf("the corners must be 0 to %d", themeMaxRadius))
			}
			out[k] = r
		case k == "font":
			f, _ := v.(string)
			if !slices.Contains(d.Fonts, f) {
				return nil, nil, ErrValidation("the template has no such font group")
			}
			out[k] = f
		case k == "density":
			s, _ := v.(string)
			if !slices.Contains(ThemeDensities, s) {
				return nil, nil, ErrValidation("the spacing must be compact, normal or airy")
			}
			out[k] = s
		default:
			if s, _ := was.(string); hexColour.MatchString(s) {
				c, _ := v.(string)
				if !hexColour.MatchString(c) {
					return nil, nil, ErrValidation("the colour " + k + " must be written like #a02c20")
				}
				out[k] = strings.ToLower(c)
			} else if fmt.Sprint(v) != fmt.Sprint(was) {
				return nil, nil, ErrValidation("the colour scheme's " + k + " is the template's")
			} else {
				out[k] = was
			}
		}
	}
	return out, themeContrast(out), nil
}

// presetName checks a scheme's name: Chinese and English, 1 to 20 letters.
func presetName(in map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for _, l := range []string{"zh", "en"} {
		s := strings.TrimSpace(in[l])
		if s == "" || utf8.RuneCountInString(s) > themePresetNameMax {
			return nil, ErrValidation(fmt.Sprintf("the colour scheme's name needs Chinese and English, %d letters at most", themePresetNameMax))
		}
		out[l] = s
	}
	return out, nil
}

// AdminThemePreset is a scheme the platform added: who added it, when, and
// how many stores' published looks are painted with it.
type AdminThemePreset struct {
	Key    string            `json:"key"`
	Name   map[string]string `json:"name"`
	Tokens map[string]any    `json:"tokens"`
	Hidden bool              `json:"hidden"`
	Stores int               `json:"stores"`
	By     string            `json:"by"`
	At     time.Time         `json:"at"`
}

func adminThemePresets(ctx context.Context, q Querier, key string) ([]AdminThemePreset, error) {
	rows, err := q.Query(ctx, `SELECT p.key, p.name, p.tokens, p.hidden, coalesce(u.display_name, u.username, ''), p.created_at,
			(SELECT count(*) FROM store_themes st WHERE st.published->>'theme' = p.theme AND st.published->>'preset' = p.key)
		FROM theme_presets p LEFT JOIN users u ON u.id = p.created_by WHERE p.theme = $1 ORDER BY p.created_at, p.key`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminThemePreset{}
	for rows.Next() {
		var p AdminThemePreset
		var name, tokens []byte
		if err := rows.Scan(&p.Key, &name, &tokens, &p.Hidden, &p.By, &p.At, &p.Stores); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(name, &p.Name); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(tokens, &p.Tokens); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ThemePresetInput is a scheme the platform adds, or what it changes of one
// (the name; put away or not).
type ThemePresetInput struct {
	Name   map[string]string `json:"name"`
	Tokens map[string]any    `json:"tokens"`
	Hidden bool              `json:"hidden"`
}

// AdminCheckThemePreset is MB11 on a scheme being made, pair by pair.
func AdminCheckThemePreset(key string, tokens map[string]any) ([]ThemeContrast, error) {
	d, ok := builtTheme(key)
	if !ok {
		return nil, ErrNotFound
	}
	_, pairs, err := presetTokens(d, tokens)
	return pairs, err
}

// AdminAddThemePreset adds a scheme to a template of the build; refused
// while a pair is too close.
func (a *App) AdminAddThemePreset(ctx context.Context, actor AdminActor, key string, in ThemePresetInput) (*AdminThemePreset, error) {
	d, ok := builtTheme(key)
	if !ok {
		return nil, ErrNotFound
	}
	name, err := presetName(in.Name)
	if err != nil {
		return nil, err
	}
	tokens, pairs, err := presetTokens(d, in.Tokens)
	if err != nil {
		return nil, err
	}
	var bad []ThemeContrast
	for _, p := range pairs {
		if !p.OK {
			bad = append(bad, p)
		}
	}
	if len(bad) > 0 {
		return nil, ErrD(422, "THEME_CONTRAST", "some colours of the scheme are too close to be read", map[string]any{"pairs": bad})
	}
	var pkey string
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// one platform change to a template's schemes at a time
		if _, err := tx.Exec(ctx, `SELECT 1 FROM themes WHERE key = $1 FOR UPDATE`, key); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM theme_presets WHERE theme = $1`, key).Scan(&n); err != nil {
			return err
		}
		if n >= themePresetMax {
			return Err(http.StatusConflict, "THEME_PRESETS_FULL", fmt.Sprintf("a template takes %d colour schemes of the platform's at most", themePresetMax))
		}
		nameJSON, _ := json.Marshal(name)
		tokensJSON, _ := json.Marshal(tokens)
		if err := tx.QueryRow(ctx, `INSERT INTO theme_presets (theme, name, tokens, created_by) VALUES ($1,$2,$3,$4) RETURNING key`,
			key, nameJSON, tokensJSON, nullID(actor.ID)).Scan(&pkey); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "theme.preset", "theme", 0, map[string]any{"theme": key, "preset": pkey, "name": name, "tokens": tokens})
	})
	if err != nil {
		return nil, err
	}
	a.reloadThemePresets(ctx)
	list, err := adminThemePresets(ctx, a.DB, key)
	if err != nil {
		return nil, err
	}
	for i := range list {
		if list[i].Key == pkey {
			return &list[i], nil
		}
	}
	return nil, ErrNotFound
}

// AdminSetThemePreset renames a scheme of the platform's, or puts it away
// (or back); its colours stay.
func (a *App) AdminSetThemePreset(ctx context.Context, actor AdminActor, key, pkey string, in ThemePresetInput) error {
	name, err := presetName(in.Name)
	if err != nil {
		return err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		nameJSON, _ := json.Marshal(name)
		tag, err := tx.Exec(ctx, `UPDATE theme_presets SET name = $3, hidden = $4, updated_at = now() WHERE theme = $1 AND key = $2`,
			key, pkey, nameJSON, in.Hidden)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return adminAudit(ctx, tx, actor, "theme.preset_set", "theme", 0, map[string]any{"theme": key, "preset": pkey, "name": name, "hidden": in.Hidden})
	})
	if err != nil {
		return err
	}
	a.reloadThemePresets(ctx)
	return nil
}
