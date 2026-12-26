package app

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The owner's side of the store page's templates (docs/STORE_THEME_DESIGN.md
// §7, second batch): what the owner changes on top of a colour scheme, the
// check before a look goes live, the looks published before, links to look
// at a look first, how well a template fits the store and how many stores
// use each.

// ThemeDensities are how loosely a page may be spaced (--hm-density).
var ThemeDensities = []string{"compact", "normal", "airy"}

// themeMaxRadius is the roundest a corner may be, as in a colour scheme
// (docs/STORE_THEME_API.md §6.3).
const themeMaxRadius = 32

var hexColour = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// normalizeTokens checks the owner's changes to the colour scheme: the main
// and accent colours, one of the template's font groups, the corners and
// the spacing. The paper, the ink, the lines and the text on the main colour
// stay the scheme's (Q15).
func (l *ThemeLook) normalizeTokens(d ThemeDef) error {
	out := map[string]any{}
	for k, v := range l.Tokens {
		switch k {
		case "brand", "accent":
			c, ok := v.(string)
			if !ok || !hexColour.MatchString(c) {
				return ErrValidation("the colour " + k + " must be written like #a02c20")
			}
			out[k] = strings.ToLower(c)
		case "font":
			f, _ := v.(string)
			if !slices.Contains(d.Fonts, f) {
				return ErrValidation("the template has no such font group")
			}
			out[k] = f
		case "radius":
			r, ok := wholeNumber(v)
			if !ok || r < 0 || r > themeMaxRadius {
				return ErrValidation("the corners must be 0 to 32")
			}
			out[k] = r
		case "density":
			s, _ := v.(string)
			if !slices.Contains(ThemeDensities, s) {
				return ErrValidation("the spacing must be compact, normal or airy")
			}
			out[k] = s
		default:
			return ErrValidation("the colour scheme's " + k + " is the template's")
		}
	}
	l.Tokens = nil
	if len(out) > 0 {
		l.Tokens = out
	}
	return nil
}

func wholeNumber(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		if n != math.Trunc(n) || math.Abs(n) > 1e6 {
			return 0, false
		}
		return int(n), true
	case json.Number:
		i, err := n.Int64()
		return int(i), err == nil && math.Abs(float64(i)) <= 1e6
	}
	return 0, false
}

// tokens are what the page is painted with: the colour scheme's tokens with
// the owner's changes.
func (l ThemeLook) tokens(d ThemeDef) map[string]any {
	p, _ := d.preset(l.Preset)
	out := maps.Clone(p.Tokens)
	if out == nil {
		out = map[string]any{}
	}
	maps.Copy(out, l.Tokens)
	return out
}

// ---- contrast (MB11) ----

// themePair is a colour read on another and how far apart they must be.
type themePair struct {
	fg, bg string
	min    float64
}

// themePairs are MB11 (web/scripts/theme-check.mjs PAIRS, the same list):
// text on the page and on cards at 4.5:1, the accent colour too (the offers'
// small tags are written in it); the main colour's buttons and the main
// colour on cards (prices, icons, borders: bold or large) at 3:1.
var themePairs = []themePair{
	{"ink", "bg", 4.5}, {"ink", "surface", 4.5}, {"muted", "bg", 4.5}, {"muted", "surface", 4.5},
	{"on_brand", "brand", 3}, {"brand", "surface", 3}, {"accent", "surface", 4.5},
}

// ownerColours are the colours the owner may change; a pair that is too
// close is put down to the one of them in it.
var ownerColours = []string{"brand", "accent"}

func hexRGB(c string) ([3]float64, bool) {
	var rgb [3]float64
	if !hexColour.MatchString(c) {
		return rgb, false
	}
	for i := range rgb {
		var v int
		fmt.Sscanf(c[1+2*i:3+2*i], "%x", &v)
		rgb[i] = float64(v)
	}
	return rgb, true
}

func rgbHex(rgb [3]float64) string {
	return fmt.Sprintf("#%02x%02x%02x", int(math.Round(rgb[0])), int(math.Round(rgb[1])), int(math.Round(rgb[2])))
}

func luminance(rgb [3]float64) float64 {
	var c [3]float64
	for i, v := range rgb {
		x := v / 255
		if x <= 0.03928 {
			c[i] = x / 12.92
		} else {
			c[i] = math.Pow((x+0.055)/1.055, 2.4)
		}
	}
	return 0.2126*c[0] + 0.7152*c[1] + 0.0722*c[2]
}

// contrastRatio is WCAG's contrast of two #rrggbb colours (0 when one is not
// a colour).
func contrastRatio(a, b string) float64 {
	x, ok1 := hexRGB(a)
	y, ok2 := hexRGB(b)
	if !ok1 || !ok2 {
		return 0
	}
	p, q := luminance(x), luminance(y)
	if p < q {
		p, q = q, p
	}
	return (p + 0.05) / (q + 0.05)
}

func tokenColour(t map[string]any, k string) string {
	s, _ := t[k].(string)
	return s
}

// pairsPass says whether the colours a token is in are far enough apart.
func pairsPass(t map[string]any, token string) bool {
	for _, p := range themePairs {
		if (p.fg == token || p.bg == token) && contrastRatio(tokenColour(t, p.fg), tokenColour(t, p.bg)) < p.min {
			return false
		}
	}
	return true
}

// nearestPassing is the colour nearest to the token's that is far enough
// from all it is read with: a little darker or lighter, the hue kept; ""
// when there is none.
func nearestPassing(t map[string]any, token string) string {
	c, ok := hexRGB(tokenColour(t, token))
	if !ok {
		return ""
	}
	try := maps.Clone(t)
	for step := 1; step <= 100; step++ {
		f := float64(step) / 100
		for _, to := range []float64{0, 255} { // darker first
			var m [3]float64
			for i := range c {
				m[i] = c[i] + (to-c[i])*f
			}
			try[token] = rgbHex(m)
			if pairsPass(try, token) {
				return try[token].(string)
			}
		}
	}
	return ""
}

// ThemeFinding is one thing the check before publishing found. Block ones
// stop the look from going live; the rest are hints.
type ThemeFinding struct {
	// Rule: MB11 (colours too close) or needs (the template is made for more)
	Rule  string `json:"rule"`
	Block bool   `json:"block"`
	// MB11: the colour to change (Token) is too close to Against, Ratio
	// against Need; Suggest is the nearest colour that is not.
	Token   string  `json:"token,omitempty"`
	Against string  `json:"against,omitempty"`
	Ratio   float64 `json:"ratio,omitempty"`
	Need    float64 `json:"need,omitempty"`
	Suggest string  `json:"suggest,omitempty"`
	// needs: what (item_photos, items, media, intro), how many the store
	// has and the template is made for
	What string `json:"what,omitempty"`
	Have *int   `json:"have,omitempty"`
	Want *int   `json:"want,omitempty"`
}

// contrastFindings are the pairs of a look's colours that are too close.
func contrastFindings(t map[string]any) []ThemeFinding {
	out := []ThemeFinding{}
	for _, p := range themePairs {
		r := contrastRatio(tokenColour(t, p.fg), tokenColour(t, p.bg))
		if r >= p.min {
			continue
		}
		f := ThemeFinding{Rule: "MB11", Block: true, Token: p.fg, Against: p.bg, Ratio: math.Floor(r*100) / 100, Need: p.min}
		if slices.Contains(ownerColours, p.bg) {
			f.Token, f.Against = p.bg, p.fg
		}
		if slices.Contains(ownerColours, f.Token) {
			f.Suggest = nearestPassing(t, f.Token)
		}
		out = append(out, f)
	}
	return out
}

func themeContrastErr(f []ThemeFinding) error {
	return ErrD(http.StatusUnprocessableEntity, "THEME_CONTRAST", "some colours are too close to be read", f)
}

// ---- how well a template fits the store ----

// ThemeFit is what the store has that templates are made for (§7.2 "适合你吗"):
// the goods guests see, how many of them have a picture, the promotional
// pictures, the introduction, the longest name.
type ThemeFit struct {
	Items        int    `json:"items"`
	ItemPhotos   int    `json:"item_photos"`
	Categories   int    `json:"categories"`
	Media        int    `json:"media"`
	Intro        bool   `json:"intro"`
	LongestName  int    `json:"longest_name"`
	Logo         bool   `json:"logo"`
	Cover        bool   `json:"cover"`
	BusinessType string `json:"business_type"`
	// Kinds are what the store sells (goods, service, parcel): a template
	// is for it when its theme.json kinds have every one of them (Q9).
	Kinds []string `json:"kinds"`
	// Slug is the address of the page (/mall/s/{slug}), for previews.
	Slug string `json:"slug"`
}

// themeKindsOf are what a store sells, as templates name the stores they are
// for (theme.json kinds): goods, services, parcels.
func themeKindsOf(b *Branch) []string {
	out := []string{}
	if b.SellsGoods() {
		out = append(out, "goods")
	}
	if b.SellsServices() {
		out = append(out, "service")
	}
	if b.SellsParcel() {
		out = append(out, "parcel")
	}
	return out
}

// covers says the template is made for every kind of thing the store sells:
// a store that takes bookings keeps its booking block, a parcel agent its
// parcel page (§6.4).
func (d ThemeDef) covers(kinds []string) bool {
	for _, k := range kinds {
		if !slices.Contains(d.Kinds, k) {
			return false
		}
	}
	return true
}

func themeFit(ctx context.Context, q Querier, branchID, brandID int64) (*ThemeFit, error) {
	b, err := readBranch(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	br, err := loadBrand(ctx, q, branchID, brandID) // 0: the main brand
	if err != nil {
		return nil, err
	}
	cats, err := brandMenuCategories(ctx, q, branchID, br, true)
	if err != nil {
		return nil, err
	}
	f := &ThemeFit{BusinessType: b.BusinessType, Kinds: themeKindsOf(b), Slug: br.Slug,
		Logo: b.LogoURL != "", Cover: b.CoverURL != "", Intro: strings.TrimSpace(b.Intro) != ""}
	if !br.IsMain {
		f.Logo = f.Logo || br.LogoURL != ""
		f.Cover = f.Cover || br.CoverURL != ""
		f.Intro = strings.TrimSpace(br.Intro) != ""
	}
	for _, c := range cats {
		if len(c.Items) == 0 {
			continue
		}
		f.Categories++
		for _, it := range c.Items {
			if it.Kind == ItemFee {
				continue
			}
			f.Items++
			if it.ImageURL != "" || len(it.Photos) > 0 {
				f.ItemPhotos++
			}
			f.LongestName = max(f.LongestName, utf8.RuneCountInString(it.Name))
		}
	}
	if br.IsMain {
		// the store's promotional pictures are its main brand's
		media, err := listMedia(ctx, q, branchID, true)
		if err != nil {
			return nil, err
		}
		f.Media = len(media)
	}
	return f, nil
}

// ThemeFitOf is how the store (or one of its brands) fits templates.
func (a *App) ThemeFitOf(ctx context.Context, branchID, brandID int64) (*ThemeFit, error) {
	brandID, err := themeBrand(ctx, a.DB, branchID, brandID)
	if err != nil {
		return nil, err
	}
	return themeFit(ctx, a.DB, branchID, brandID)
}

// needsFindings are what the template is made for and the store has less of.
func needsFindings(n ThemeNeeds, f *ThemeFit) []ThemeFinding {
	out := []ThemeFinding{}
	short := func(what string, have, want int) {
		if have < want {
			out = append(out, ThemeFinding{Rule: "needs", What: what, Have: &have, Want: &want})
		}
	}
	short("item_photos", f.ItemPhotos, n.ItemPhotos)
	short("items", f.Items, n.Items)
	short("media", f.Media, n.Media)
	if n.Intro && !f.Intro {
		short("intro", 0, 1)
	}
	return out
}

// ThemeCheck is the check before publishing (§7.4): OK when nothing stops
// the look from going live.
type ThemeCheck struct {
	OK       bool           `json:"ok"`
	Findings []ThemeFinding `json:"findings"`
	Fit      *ThemeFit      `json:"fit"`
}

// CheckTheme checks a look before it is published: colours too close stop
// it, a template made for more pictures or goods than the store has only
// says so.
func (a *App) CheckTheme(ctx context.Context, branchID, brandID int64, channel string, l ThemeLook) (*ThemeCheck, error) {
	if err := validThemeChannel(channel); err != nil {
		return nil, err
	}
	brandID, err := themeBrand(ctx, a.DB, branchID, brandID)
	if err != nil {
		return nil, err
	}
	if err := l.normalize(channel); err != nil {
		return nil, err
	}
	d, _ := themeDef(l.Theme)
	fit, err := themeFit(ctx, a.DB, branchID, brandID)
	if err != nil {
		return nil, err
	}
	found := append(contrastFindings(l.tokens(d)), needsFindings(d.Needs, fit)...)
	ok := !slices.ContainsFunc(found, func(f ThemeFinding) bool { return f.Block })
	return &ThemeCheck{OK: ok, Findings: found, Fit: fit}, nil
}

// ---- publishing and the looks published before ----

func errThemeKind() error {
	return Err(422, "THEME_KIND", "this template is not made for what the store sells")
}

// needPresetOffered refuses a colour scheme the platform has put away,
// unless the channel's published look is painted with it already (the
// stores that use one keep it; nobody picks it anew: it was only left out
// of the page's list; review 21f1e0c B39-10).
func needPresetOffered(ctx context.Context, q Querier, branchID, brandID int64, channel string, l ThemeLook) error {
	if !l.presetPutAway() {
		return nil
	}
	var theme, preset *string
	err := q.QueryRow(ctx, `SELECT published->>'theme', published->>'preset' FROM store_themes WHERE branch_id=$1 AND brand_id=$2 AND channel=$3`,
		branchID, brandID, channel).Scan(&theme, &preset)
	if err != nil && !isNoRows(err) {
		return err
	}
	if theme != nil && preset != nil && *theme == l.Theme && *preset == l.Preset {
		return nil
	}
	return errPresetGone()
}

// presetPutAway says the look is painted with a colour scheme the platform
// has put away.
func (l ThemeLook) presetPutAway() bool {
	d, ok := themeDef(l.Theme)
	if !ok {
		return false
	}
	p, ok := d.preset(l.Preset)
	return ok && p.Hidden
}

func errPresetGone() error {
	return Err(http.StatusConflict, "THEME_PRESET_GONE", "the platform no longer offers this colour scheme")
}

// themeHistoryKept is how many published looks are kept for each store,
// brand and channel (§7.4).
const themeHistoryKept = 20

// publishLook makes a look live on a channel and keeps it in the history.
// restoredFrom: the look is one published before, gone back to. keepDraft:
// the draft being worked on is left alone (gone back to, or a head office's
// suggestion handed down); else it is the look published and goes.
func publishLook(ctx context.Context, tx pgx.Tx, branchID, brandID int64, channel string, l ThemeLook, actor Actor, restoredFrom int64,
	keepDraft bool) error {
	// the platform may have changed since the look was saved
	if err := l.normalize(channel); err != nil {
		return err
	}
	if err := needThemeOpen(ctx, tx, branchID, l.Theme); err != nil {
		return err
	}
	d, _ := themeDef(l.Theme)
	// what the store sells may have changed since the look was saved, or
	// since the one gone back to was published: a store that now takes
	// bookings does not get a page with nowhere to book (review 21f1e0c
	// B39-4; saving a draft checked it, publishing and going back did not)
	b, err := readBranch(ctx, tx, branchID)
	if err != nil {
		return err
	}
	if !d.covers(themeKindsOf(b)) {
		return errThemeKind()
	}
	if f := contrastFindings(l.tokens(d)); len(f) > 0 {
		return themeContrastErr(f)
	}
	live, _ := json.Marshal(l)
	var by *int64
	if actor.Type == "staff" {
		by = nullID(actor.ID)
	}
	setDraft := "draft = NULL,"
	if keepDraft {
		setDraft = ""
	}
	if _, err := tx.Exec(ctx, `INSERT INTO store_themes (branch_id, brand_id, channel, published, published_at, published_by)
		VALUES ($1,$2,$3,$4,now(),$5)
		ON CONFLICT (branch_id, brand_id, channel) DO UPDATE SET published = EXCLUDED.published, `+setDraft+`
			published_at = now(), published_by = EXCLUDED.published_by, updated_at = now()`,
		branchID, brandID, channel, live, by); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO store_theme_history (branch_id, brand_id, channel, look, published_by, restored_from)
		VALUES ($1,$2,$3,$4,$5,$6)`, branchID, brandID, channel, live, by, nullID(restoredFrom)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM store_theme_history WHERE branch_id=$1 AND brand_id=$2 AND channel=$3
		AND id NOT IN (SELECT id FROM store_theme_history WHERE branch_id=$1 AND brand_id=$2 AND channel=$3
			ORDER BY id DESC LIMIT $4)`, branchID, brandID, channel, themeHistoryKept); err != nil {
		return err
	}
	detail := map[string]any{"channel": channel, "brand_id": brandID, "theme": l.Theme, "preset": l.Preset,
		"settings": l.Settings, "sections": l.Sections, "tokens": l.Tokens}
	if restoredFrom > 0 {
		detail["restored_from"] = restoredFrom
	}
	if err := audit(ctx, tx, branchID, 0, actor, "theme.published", detail); err != nil {
		return err
	}
	return notify(ctx, tx, Event{BranchID: branchID})
}

// ThemeHistoryEntry is a look published before (the first is live).
type ThemeHistoryEntry struct {
	ID           int64     `json:"id"`
	Look         ThemeLook `json:"look"`
	PublishedAt  time.Time `json:"published_at"`
	By           string    `json:"by"`
	RestoredFrom *int64    `json:"restored_from"`
}

// ThemeHistory are the newest looks published on a channel, the live one
// first.
func (a *App) ThemeHistory(ctx context.Context, branchID, brandID int64, channel string) ([]ThemeHistoryEntry, error) {
	if err := validThemeChannel(channel); err != nil {
		return nil, err
	}
	brandID, err := themeBrand(ctx, a.DB, branchID, brandID)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT h.id, h.look, h.published_at, coalesce(u.display_name, ''), h.restored_from
		FROM store_theme_history h LEFT JOIN users u ON u.id = h.published_by
		WHERE h.branch_id=$1 AND h.brand_id=$2 AND h.channel=$3 ORDER BY h.id DESC LIMIT $4`,
		branchID, brandID, channel, themeHistoryKept)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ThemeHistoryEntry{}
	for rows.Next() {
		var e ThemeHistoryEntry
		var raw []byte
		if err := rows.Scan(&e.ID, &raw, &e.PublishedAt, &e.By, &e.RestoredFrom); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &e.Look); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// RestoreTheme goes back to a look published before: it is published again
// (and so becomes the newest in the history). The draft is left alone.
func (a *App) RestoreTheme(ctx context.Context, branchID, brandID int64, channel string, historyID int64, actor Actor) error {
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
		var raw []byte
		err = tx.QueryRow(ctx, `SELECT look FROM store_theme_history WHERE id=$1 AND branch_id=$2 AND brand_id=$3 AND channel=$4`,
			historyID, branchID, brandID, channel).Scan(&raw)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		// one change of look at a time on a channel
		if _, err := tx.Exec(ctx, `SELECT 1 FROM store_themes WHERE branch_id=$1 AND brand_id=$2 AND channel=$3 FOR UPDATE`,
			branchID, brandID, channel); err != nil {
			return err
		}
		var l ThemeLook
		if err := json.Unmarshal(raw, &l); err != nil {
			return err
		}
		if err := l.normalize(channel); err != nil {
			return Err(http.StatusConflict, "THEME_GONE", "the platform no longer has this template, version or colour scheme")
		}
		if err := checkThemeLock(ctx, tx, branchID, brandID, channel, l); err != nil {
			return err
		}
		// gone back to, it is picked anew (review d70f746 B38…-5)
		if err := needPresetOffered(ctx, tx, branchID, brandID, channel, l); err != nil {
			return err
		}
		return publishLook(ctx, tx, branchID, brandID, channel, l, actor, historyID, true)
	})
	if err == nil {
		a.translateLookLater(ctx, branchID)
	}
	return err
}

// ---- previews ----

// ThemePreviewTTL is how long a link to look at a look works.
const ThemePreviewTTL = time.Hour

// ThemePreview is a link to the store's page drawn with a look that is not
// published: ?preview={token} on the page (§7.2).
type ThemePreview struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	Slug      string    `json:"slug"`
	Channel   string    `json:"channel"`
}

// PreviewTheme makes a link to look at a look for an hour. Nothing guests
// see changes.
func (a *App) PreviewTheme(ctx context.Context, branchID, brandID int64, channel string, l ThemeLook, actor Actor) (*ThemePreview, error) {
	if err := validThemeChannel(channel); err != nil {
		return nil, err
	}
	brandID, err := themeBrand(ctx, a.DB, branchID, brandID)
	if err != nil {
		return nil, err
	}
	if err := l.normalize(channel); err != nil {
		return nil, err
	}
	if err := needThemeOpen(ctx, a.DB, branchID, l.Theme); err != nil {
		return nil, err
	}
	br, err := loadBrand(ctx, a.DB, branchID, brandID)
	if err != nil {
		return nil, err
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	p := &ThemePreview{Token: base64.RawURLEncoding.EncodeToString(raw), ExpiresAt: time.Now().Add(ThemePreviewTTL).Truncate(time.Second),
		Slug: br.Slug, Channel: channel}
	look, _ := json.Marshal(l)
	var by *int64
	if actor.Type == "staff" {
		by = nullID(actor.ID)
	}
	return p, a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM store_theme_previews WHERE expires_at < now()`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO store_theme_previews (token, branch_id, brand_id, channel, look, expires_at, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7)`, p.Token, branchID, brandID, channel, look, p.ExpiresAt, by)
		return err
	})
}

// PreviewedTheme is the look a preview link shows on the page of this
// store and brand (BrandRef of the page), for a channel: "expired" when the
// link no longer works (or is not this page's), "" when there is no link.
func (a *App) PreviewedTheme(ctx context.Context, token string, branchID int64, brand *BrandRef, channel string) (*StoreTheme, string, error) {
	if token == "" {
		return nil, "", nil
	}
	if channel == "" {
		channel = "delivery"
	}
	var brandID int64
	if brand != nil && !brand.IsMain {
		brandID = brand.ID
	}
	var raw []byte
	err := a.DB.QueryRow(ctx, `SELECT look FROM store_theme_previews WHERE token=$1 AND branch_id=$2 AND brand_id=$3
		AND channel=$4 AND expires_at > now()`, token, branchID, brandID, channel).Scan(&raw)
	if isNoRows(err) {
		return nil, "expired", nil
	} else if err != nil {
		return nil, "", err
	}
	var l ThemeLook
	if err := json.Unmarshal(raw, &l); err != nil {
		return nil, "", err
	}
	if l, err = openLook(ctx, a.DB, branchID, l, channel); err != nil {
		return nil, "", err
	}
	t := guestTheme(l, channel)
	t.brandID = brandID
	return &t, "on", nil
}

// ---- the market ----

// ThemeMarketEntry is a template in the market with how many stores show it.
type ThemeMarketEntry struct {
	ThemeDef
	Stores int `json:"stores"`
	// Trial: the store is trying it before the platform lists it (§8.6)
	Trial bool `json:"trial,omitempty"`
	// ListedAt: when the platform listed it; New: in the last ThemeNewDays
	// (classic, there from the start, never); Tested: what the platform's
	// checks measured on a phone (§17.14)
	ListedAt *time.Time   `json:"listed_at,omitempty"`
	New      bool         `json:"new,omitempty"`
	Tested   *ThemeTested `json:"tested,omitempty"`
}

// ThemeMarket are the templates the platform has opened to the store, with
// how many open stores show each on their delivery page (§7.1).
func (a *App) ThemeMarket(ctx context.Context, branchID int64) ([]ThemeMarketEntry, error) {
	rows, err := a.DB.Query(ctx, `SELECT coalesce(st.published->>'theme', $1), count(*)
		FROM branches b JOIN merchants m ON m.id = b.merchant_id
		LEFT JOIN store_themes st ON st.branch_id = b.id AND st.brand_id = 0 AND st.channel = 'delivery' AND st.published IS NOT NULL
		WHERE b.deleted_at IS NULL AND m.deleted_at IS NULL AND m.status = 'active' AND b.opened_at IS NOT NULL
		GROUP BY 1`, Themes[0].Key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	used := map[string]int{}
	for rows.Next() {
		var key string
		var n int
		if err := rows.Scan(&key, &n); err != nil {
			return nil, err
		}
		if _, ok := themeDef(key); !ok {
			key = Themes[0].Key // one taken away shows the default
		}
		used[key] += n
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	trials, err := themeTrials(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	facts, err := themeMarketFacts(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := make([]ThemeMarketEntry, 0, len(Themes))
	for _, d := range offeredThemes() {
		open, err := themeOpen(ctx, a.DB, branchID, d.Key)
		if err != nil {
			return nil, err
		}
		if open {
			f := facts[d.Key]
			e := ThemeMarketEntry{ThemeDef: d, Stores: used[d.Key], Trial: trials[d.Key], Tested: f.tested}
			if !trials[d.Key] && f.listedAt != nil {
				e.ListedAt = f.listedAt
				e.New = d.Key != themeFallback() && time.Since(*f.listedAt) <= ThemeNewDays*24*time.Hour
			}
			out = append(out, e)
		}
	}
	return out, nil
}
