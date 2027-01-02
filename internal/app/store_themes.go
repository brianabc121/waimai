package app

import (
	"context"
	"encoding/json"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The store page's templates (docs/STORE_THEME_DESIGN.md). A template only
// decides how the store's page looks: the platform's shell around it shows
// the cart, takes the order and does the money (§3). A store picks, for each
// way in (channel) and for each of its brands that it sets apart (Q6), a
// template, one of the template's colour schemes (presets) and the
// template's settings; the owner changes settings, never code (Q1).
//
// The first batch has one template, classic: the page as it was, its three
// ways of listing the goods a setting and its colours presets (§7). A
// template may also be made of blocks (sections) the owner turns on and off,
// puts in order and sets up (store_themes_sections.go).

// ThemeChannels are the ways in that are themed separately: delivery (the
// store's page, in the marketplace or on its own site), the table's QR menu
// and the table tablet.
var ThemeChannels = []string{"delivery", "qr", "ipad"}

// ThemeDef is a template the platform has, as far as the owner chooses: its
// colour schemes and its settings. It follows the template's theme.json
// (docs/STORE_THEME_API.md §6.2).
type ThemeDef struct {
	Key     string `json:"key"`
	Version string `json:"version"`
	// Name is its Chinese name (theme.json name.zh), for the platform's
	// messages to store owners; the pages have every language.
	Name     string   `json:"name"`
	Channels []string `json:"channels"`
	// Kinds are the stores it is for: goods, service, parcel (Q9).
	Kinds []string `json:"kinds"`
	// Fit are the kinds of business (branches.business_type) the market
	// suggests it to; Needs what its first screen is made for (a hint).
	Fit   []string   `json:"fit"`
	Needs ThemeNeeds `json:"needs"`
	// Fonts are the font groups the owner may pick.
	Fonts    []string       `json:"fonts"`
	Presets  []ThemePreset  `json:"presets"` // the first is the default
	Settings []ThemeSetting `json:"settings"`
	// Home is the blocks the page starts with, in order (theme.json
	// pages.home.sections); Sections every block the template has, the
	// owner's to turn on and off, put in order and set up (theme.json
	// sections). Classic has none.
	Home     []string          `json:"home"`
	Sections []ThemeSectionDef `json:"sections"`
	// Dev: a template still being made (theme.json builtin false), offered
	// only by a server run with THEME_DEV=true (DevThemes)
	Dev bool `json:"dev,omitempty"`
}

// ThemeNeeds are what a template's page looks its best with: so many
// goods, goods with pictures, promotional pictures, an introduction. They
// never stop a store from using it (docs/STORE_THEME_API.md §6.2 needs).
type ThemeNeeds struct {
	ItemPhotos int  `json:"item_photos,omitempty"`
	Items      int  `json:"items,omitempty"`
	Media      int  `json:"media,omitempty"`
	Intro      bool `json:"intro,omitempty"`
}

// ThemePreset is one colour scheme: the design tokens the page is painted
// with (§6.3).
type ThemePreset struct {
	Key    string         `json:"key"`
	Tokens map[string]any `json:"tokens"`
	// the platform's (§17.15): its name (a template's own are in its
	// presets/*.json); Hidden: put away, no longer offered, the stores that
	// use it keep it
	Name     map[string]string `json:"name,omitempty"`
	Platform bool              `json:"platform,omitempty"`
	Hidden   bool              `json:"hidden,omitempty"`
}

// ThemeSetting is a choice the owner makes, for the whole page or for one
// block (docs/STORE_THEME_API.md §6.2): a pick from a list (select), words
// (text, one line; textarea, a few), on or off (toggle), a whole number
// (number, Min to Max), some of the store's goods (items, at most Max), one
// of its categories (category) or one of its promotional pictures (media).
// What a value may be is checkSetting's (store_themes_sections.go).
type ThemeSetting struct {
	ID      string   `json:"id"`
	Type    string   `json:"type"`
	Options []string `json:"options,omitempty"`
	// Default is the value the template starts with; empty words leave the
	// template's own (strings.json).
	Default any `json:"default"`
	// ChannelDefault: a channel whose default is another
	ChannelDefault map[string]any `json:"channel_default,omitempty"`
	// Min and Max: a number's; Max is also the longest words (in letters)
	// and the most goods
	Min int `json:"min,omitempty"`
	Max int `json:"max,omitempty"`
}

func (s ThemeSetting) defaultFor(channel string) any {
	if v, ok := s.ChannelDefault[channel]; ok {
		return v
	}
	if s.Default != nil {
		return s.Default
	}
	return s.emptyValue()
}

// classicTheme is today's page: the goods listed with the categories on the
// left (list), a strip of signature goods first (featured) or in a grid
// (grid, the tablet's).
var classicTheme = ThemeDef{
	Key: "classic", Version: "1.0.7", Name: "经典", Channels: ThemeChannels, Kinds: []string{"goods", "service", "parcel"},
	Fit: []string{}, Fonts: []string{"system"},
	Presets: []ThemePreset{
		{Key: "orange", Tokens: classicTokens("#d9480f")},
		{Key: "red", Tokens: classicTokens("#a02c20")},
		{Key: "teal", Tokens: classicTokens("#0b7285")},
		{Key: "violet", Tokens: classicTokens("#5f3dc4")},
	},
	Settings: []ThemeSetting{
		{ID: "layout", Type: "select", Options: []string{"list", "featured", "grid"}, Default: "list",
			ChannelDefault: map[string]any{"ipad": "grid"}},
	},
	Home: []string{}, Sections: []ThemeSectionDef{},
}

// classicTokens is one of classic's colour schemes: the same paper, ink and
// lines with another main colour. They mirror its presets/*.json, which
// TestThemesMatchTheirFiles holds them to.
func classicTokens(brand string) map[string]any {
	return map[string]any{
		"bg": "#f6f6f4", "surface": "#ffffff", "ink": "#1f2328", "muted": "#636b78", "line": "#e5e7eb",
		"brand": brand, "on_brand": "#ffffff", "accent": "#c2410c",
		"radius": 12, "font": "system", "density": "normal",
	}
}

// Themes are the templates there are (the first is what a store shows
// until its owner picks one, and what a page falls back on).
var Themes = []ThemeDef{classicTheme, galleryTheme, quickTheme, storyTheme, martTheme, nightTheme, tabletTheme}

// themeDef is a template the platform offers: one of Themes, or of
// DevThemes on a server run with THEME_DEV=true.
func themeDef(key string) (ThemeDef, bool) {
	for _, d := range offeredThemes() {
		if d.Key == key {
			return d, true
		}
	}
	return ThemeDef{}, false
}

func (d ThemeDef) preset(key string) (ThemePreset, bool) {
	for _, p := range d.Presets {
		if p.Key == key {
			return p, true
		}
	}
	return ThemePreset{}, false
}

// ThemeLook is how the owner set up a template for one channel: what is
// saved, as a draft and as published.
type ThemeLook struct {
	Theme string `json:"theme"`
	// Version "" follows the version the platform lists; minor versions
	// come by themselves, a major one when the owner takes it (§8.6).
	Version  string         `json:"version"`
	Preset   string         `json:"preset"`
	Settings map[string]any `json:"settings"`
	Sections []ThemeSection `json:"sections"`
	// Tokens are the owner's changes to the colour scheme: its main and
	// accent colours, the font group, the corners and the spacing
	// (docs/STORE_THEME_DESIGN.md §7.3); the rest is the scheme's.
	Tokens map[string]any `json:"tokens,omitempty"`
}

// ThemeSection is one block of the page, in the order the owner put them
// (§6.2 sections; classic has none to arrange). ID tells two blocks of one
// kind apart ("hello", "hello-2"): their words are translated by it.
type ThemeSection struct {
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Off      bool           `json:"off,omitempty"`
	Settings map[string]any `json:"settings,omitempty"`
}

// DefaultLook is what a channel shows until the owner publishes a look.
func DefaultLook(channel string) ThemeLook {
	d := Themes[0]
	l := ThemeLook{Theme: d.Key, Preset: d.Presets[0].Key, Settings: map[string]any{}, Sections: d.startSections(channel)}
	for _, s := range d.Settings {
		l.Settings[s.ID] = s.defaultFor(channel)
	}
	return l
}

// normalize checks a look against its template: a template there is for
// this channel, a version of it, one of its presets, its own settings with
// allowed values (the ones left out get their defaults) and its own blocks
// (normalizeSections).
func (l *ThemeLook) normalize(channel string) error {
	d, ok := themeDef(l.Theme)
	if !ok {
		return ErrValidation("there is no such template")
	}
	if !slices.Contains(d.Channels, channel) {
		return ErrValidation("this template is not made for this channel")
	}
	if l.Version != "" && l.Version != d.Version {
		// minor versions come by themselves (§8.6): a look kept with the
		// version of its day is drawn with today's of the same major one.
		// Asked to be the very same, a look saved with "1.2.0" was thrown
		// away for the default one, on the guests' page, the day the
		// template became 1.3.0 (review 21f1e0c B09…B12a-7)
		if !themeVersionFollows(l.Version, d.Version) {
			return ErrValidation("there is no such version of the template")
		}
		l.Version = d.Version
	}
	if l.Preset == "" {
		l.Preset = d.Presets[0].Key
	}
	if _, ok := d.preset(l.Preset); !ok {
		// one the platform added through another server since this one
		// last read them?
		if schemeAddedElsewhere(l.Theme, l.Preset) {
			d, _ = themeDef(l.Theme)
		}
		if _, ok := d.preset(l.Preset); !ok {
			return ErrValidation("the template has no such colour scheme")
		}
	}
	settings, err := normalizeSettings(d.Settings, l.Settings, channel, "")
	if err != nil {
		return err
	}
	l.Settings = settings
	if err := l.normalizeSections(d, channel); err != nil {
		return err
	}
	return l.normalizeTokens(d)
}

// themeVersionFollows tells whether a look kept with version v is drawn
// with the template as it is now: the same major version, and not one
// after it (a version the platform does not have).
func themeVersionFollows(v, now string) bool {
	a, ok := themeVersionParts(v)
	b, ok2 := themeVersionParts(now)
	if !ok || !ok2 || a[0] != b[0] {
		return false
	}
	for i := 1; i < 3; i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return true
}

// themeVersionParts reads "1.2.3".
func themeVersionParts(v string) ([3]int, bool) {
	var out [3]int
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 || len(p) > 6 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// StoreTheme is what a guest's page is drawn with: the template, the
// version to load, the colour scheme's tokens and the owner's settings
// (docs/STORE_THEME_API.md §8.1, `theme` of GET /stores/{slug}).
type StoreTheme struct {
	Key      string         `json:"key"`
	Version  string         `json:"version"`
	Preset   string         `json:"preset"`
	Tokens   map[string]any `json:"tokens"`
	Settings map[string]any `json:"settings"`
	Sections []ThemeSection `json:"sections"`
	// TextsTr are the owner's words (text and textarea settings) in the
	// guest's language, by "<setting>" for the page's and "<block>.<setting>"
	// for a block's; those not translated are left out (LocalizeTheme).
	TextsTr map[string]string `json:"texts_tr,omitempty"`
	// whose look it is: the store's (brand 0) or a brand's, on which channel
	// (its words are translated as theirs)
	brandID int64
	channel string
}

// guestTheme draws a published look; one the platform no longer has (a
// template taken away, a scheme dropped) falls back on the default.
func guestTheme(l ThemeLook, channel string) StoreTheme {
	if l.normalize(channel) != nil {
		l = DefaultLook(channel)
	}
	d, _ := themeDef(l.Theme)
	v := l.Version
	if v == "" {
		v = d.Version
	}
	return StoreTheme{Key: d.Key, Version: v, Preset: l.Preset, Tokens: l.tokens(d), Settings: l.Settings, Sections: l.Sections, channel: channel}
}

func validThemeChannel(channel string) error {
	if !slices.Contains(ThemeChannels, channel) {
		return ErrValidation("the channel must be delivery, qr or ipad")
	}
	return nil
}

// themeBrand is the brand a store's look is set for: 0 for the store
// itself, which its main brand is; another brand of the store by its id.
func themeBrand(ctx context.Context, q Querier, branchID, brandID int64) (int64, error) {
	if brandID == 0 {
		return 0, nil
	}
	b, err := loadBrand(ctx, q, branchID, brandID)
	if err != nil {
		return 0, err
	}
	if b.IsMain {
		return 0, nil
	}
	return b.ID, nil
}

// themeBrandOn is themeBrand for a look of one channel to be written: a
// brand of its own has the takeout page only, the dine-in ways in are the
// store's (docs/STORE_THEME_DESIGN.md §17.5). Kept through the API, a
// brand's look of the QR page was drawn over the one the owner set for the
// store's (review 21f1e0c B09…B12a-9).
func themeBrandOn(ctx context.Context, q Querier, branchID, brandID int64, channel string) (int64, error) {
	id, err := themeBrand(ctx, q, branchID, brandID)
	if err != nil {
		return 0, err
	}
	if id != 0 && channel != "delivery" {
		return 0, ErrValidation("a brand has the takeout page only: the dine-in pages are the store's")
	}
	return id, nil
}

// storeLook is the published look of one channel: the brand's own, else
// the store's, else the default; and whose it is (0: the store's). The
// dine-in pages are the store's whichever brand the guest came by.
func storeLook(ctx context.Context, q Querier, branchID, brandID int64, channel string) (ThemeLook, int64, error) {
	if channel != "delivery" {
		brandID = 0
	}
	var raw []byte
	var whose int64
	err := q.QueryRow(ctx, `SELECT published, brand_id FROM store_themes
		WHERE branch_id=$1 AND brand_id = ANY($2) AND channel=$3 AND published IS NOT NULL
		ORDER BY brand_id DESC LIMIT 1`, branchID, []int64{0, brandID}, channel).Scan(&raw, &whose)
	if isNoRows(err) {
		return DefaultLook(channel), 0, nil
	}
	if err != nil {
		return ThemeLook{}, 0, err
	}
	var l ThemeLook
	if err := json.Unmarshal(raw, &l); err != nil {
		return ThemeLook{}, 0, err
	}
	return l, whose, nil
}

// StoreThemeAt is StoreThemeFor the store as its guests see it: one with
// 店铺装修 off shows the default template (F31 of
// docs/MERCHANT_FEATURES_DESIGN.md), what it set up kept for when it is
// turned on again.
func (a *App) StoreThemeAt(ctx context.Context, b *Branch, brand *BrandRef, channel string) (*StoreTheme, error) {
	if b.decor {
		return a.StoreThemeFor(ctx, b.ID, brand, channel)
	}
	if err := validThemeChannel(channel); err != nil {
		return nil, err
	}
	t := guestTheme(DefaultLook(channel), channel)
	return &t, nil
}

// StoreThemeFor is what a guest's page on a channel is drawn with: the
// store's, or a brand's of it (BrandRef.ID of a brand that is not the main one).
func (a *App) StoreThemeFor(ctx context.Context, branchID int64, brand *BrandRef, channel string) (*StoreTheme, error) {
	if err := validThemeChannel(channel); err != nil {
		return nil, err
	}
	var brandID int64
	if brand != nil && !brand.IsMain {
		brandID = brand.ID
	}
	l, whose, err := storeLook(ctx, a.DB, branchID, brandID, channel)
	if err != nil {
		return nil, err
	}
	// a template the platform has closed to the store shows the default
	if l, err = openLook(ctx, a.DB, branchID, l, channel); err != nil {
		return nil, err
	}
	t := guestTheme(l, channel)
	t.brandID = whose
	return &t, nil
}

// ChannelTheme is the owner's view of one channel: what guests see now and
// the draft being worked on.
type ChannelTheme struct {
	Channel string `json:"channel"`
	// BrandID: 0 is the store; Own says a brand has a look of its own
	// published, else it shows the store's.
	BrandID int64 `json:"brand_id"`
	Own     bool  `json:"own"`
	// HQ: the chain's head office hands the store's look down, locked
	// (lock: only the store's picks are its own) or suggested (suggest);
	// "" the store's own (store_themes_hq.go)
	HQ string `json:"hq,omitempty"`
	// Closed: the platform has closed the published template to the store
	// (blocked, or its trial ended): guests see the default meanwhile
	Closed      bool       `json:"closed,omitempty"`
	Published   ThemeLook  `json:"published"`
	Draft       *ThemeLook `json:"draft"`
	PublishedAt *time.Time `json:"published_at"`
}

// StoreThemes are the store's (or one of its brands') looks, one a channel.
func (a *App) StoreThemes(ctx context.Context, branchID, brandID int64) ([]ChannelTheme, error) {
	brandID, err := themeBrand(ctx, a.DB, branchID, brandID)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT brand_id, channel, published, draft, published_at FROM store_themes
		WHERE branch_id=$1 AND brand_id = ANY($2)`, branchID, []int64{0, brandID})
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type saved struct {
		pub, draft []byte
		at         *time.Time
	}
	store, own := map[string]saved{}, map[string]saved{}
	for rows.Next() {
		var s saved
		var brand int64
		var ch string
		if err := rows.Scan(&brand, &ch, &s.pub, &s.draft, &s.at); err != nil {
			return nil, err
		}
		if brand == brandID {
			own[ch] = s
		}
		if brand == 0 {
			store[ch] = s
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	hq := map[string]string{}
	if brandID == 0 {
		if hq, err = themeHQModes(ctx, a.DB, branchID); err != nil {
			return nil, err
		}
	}
	out := make([]ChannelTheme, 0, len(ThemeChannels))
	for _, ch := range ThemeChannels {
		ct := ChannelTheme{Channel: ch, BrandID: brandID, Published: DefaultLook(ch), HQ: hq[ch]}
		s, ok := own[ch]
		ct.Own = ok && s.pub != nil
		if !ct.Own {
			// a brand shows the store's until it publishes its own
			if st, ok := store[ch]; ok && st.pub != nil {
				s.pub, s.at = st.pub, st.at
			}
		}
		if s.pub != nil {
			// a look of its own, not laid over the default (its settings would be mixed in)
			var l ThemeLook
			if err := json.Unmarshal(s.pub, &l); err != nil {
				return nil, err
			}
			ct.Published = l
		}
		ct.PublishedAt = s.at
		open, err := themeOpen(ctx, a.DB, branchID, ct.Published.Theme)
		if err != nil {
			return nil, err
		}
		ct.Closed = !open
		if s.draft != nil {
			ct.Draft = &ThemeLook{}
			if err := json.Unmarshal(s.draft, ct.Draft); err != nil {
				return nil, err
			}
		}
		out = append(out, ct)
	}
	return out, nil
}

// SaveThemeDraft keeps a draft of one channel's look. Guests keep seeing the
// published look until PublishTheme. A template not made for all the store
// sells (a goods-only one for a store that takes bookings) is refused, and
// so is a look the head office locks, but for the store's picks
// (checkThemeLock).
func (a *App) SaveThemeDraft(ctx context.Context, branchID, brandID int64, channel string, l ThemeLook) error {
	if err := validThemeChannel(channel); err != nil {
		return err
	}
	brandID, err := themeBrandOn(ctx, a.DB, branchID, brandID, channel)
	if err != nil {
		return err
	}
	if err := l.normalize(channel); err != nil {
		return err
	}
	b, err := readBranch(ctx, a.DB, branchID)
	if err != nil {
		return err
	}
	if d, _ := themeDef(l.Theme); !d.covers(themeKindsOf(b)) {
		return errThemeKind()
	}
	if err := needThemeOpen(ctx, a.DB, branchID, l.Theme); err != nil {
		return err
	}
	if err := needPresetOffered(ctx, a.DB, branchID, brandID, channel, l); err != nil {
		return err
	}
	if err := checkThemeLock(ctx, a.DB, branchID, brandID, channel, l); err != nil {
		return err
	}
	draft, _ := json.Marshal(l)
	_, err = a.DB.Exec(ctx, `INSERT INTO store_themes (branch_id, brand_id, channel, draft) VALUES ($1,$2,$3,$4)
		ON CONFLICT (branch_id, brand_id, channel) DO UPDATE SET draft = EXCLUDED.draft, updated_at = now()`,
		branchID, brandID, channel, draft)
	return err
}

// DiscardThemeDraft drops the draft and leaves the published look alone.
func (a *App) DiscardThemeDraft(ctx context.Context, branchID, brandID int64, channel string) error {
	if err := validThemeChannel(channel); err != nil {
		return err
	}
	brandID, err := themeBrand(ctx, a.DB, branchID, brandID)
	if err != nil {
		return err
	}
	_, err = a.DB.Exec(ctx, `UPDATE store_themes SET draft = NULL, updated_at = now()
		WHERE branch_id=$1 AND brand_id=$2 AND channel=$3`, branchID, brandID, channel)
	return err
}

// PublishTheme makes one channel's draft live (publishLook: not with
// colours too close to be read). The other channels are not touched. Open
// pages get a refresh hint and read the store again.
func (a *App) PublishTheme(ctx context.Context, branchID, brandID int64, channel string, actor Actor) error {
	if err := validThemeChannel(channel); err != nil {
		return err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		brandID, err := themeBrandOn(ctx, tx, branchID, brandID, channel)
		if err != nil {
			return err
		}
		if err := lockThemeHQ(ctx, tx, branchID, brandID); err != nil {
			return err
		}
		var draft []byte
		err = tx.QueryRow(ctx, `SELECT draft FROM store_themes WHERE branch_id=$1 AND brand_id=$2 AND channel=$3 FOR UPDATE`,
			branchID, brandID, channel).Scan(&draft)
		if isNoRows(err) || (err == nil && draft == nil) {
			return Err(409, "NO_DRAFT", "there is no draft to publish")
		} else if err != nil {
			return err
		}
		var l ThemeLook
		if err := json.Unmarshal(draft, &l); err != nil {
			return err
		}
		if err := l.normalize(channel); err != nil {
			return err
		}
		if err := checkThemeLock(ctx, tx, branchID, brandID, channel, l); err != nil {
			return err
		}
		// a draft kept from before the platform put its scheme away
		if err := needPresetOffered(ctx, tx, branchID, brandID, channel, l); err != nil {
			return err
		}
		return publishLook(ctx, tx, branchID, brandID, channel, l, actor, 0, false)
	})
	if err == nil {
		a.translateLookLater(ctx, branchID)
	}
	return err
}

// translateLook has the owner's words of a look just published translated
// with the rest of the store's texts (themeTextFields), when it has any.
func (a *App) translateLook(ctx context.Context, branchID int64) error {
	fields, err := themeTextFields(ctx, a.DB, branchID)
	if err != nil || len(fields) == 0 {
		return err
	}
	return a.QueueTranslate(ctx, branchID, false)
}

// translateLookLater is translateLook after a look was published: the look
// is live whatever becomes of this, so a fault here is not the owner's to
// see (told "failed", the owner published again and got "no draft", with
// guests on the new look already; review 21f1e0c B39-8). The words not
// queued now go with the store's next translation.
func (a *App) translateLookLater(ctx context.Context, branchID int64) {
	if err := a.translateLook(ctx, branchID); err != nil {
		log.Printf("store %d: the words of the look just published were not queued for translation: %v", branchID, err)
	}
}
