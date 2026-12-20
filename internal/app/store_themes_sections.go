package app

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"unicode/utf8"
)

// The blocks a template's page is made of and the owner's words in it
// (docs/STORE_THEME_DESIGN.md §7.3 区块 and 文字, docs/STORE_THEME_API.md
// §6.2): a template says which blocks it has (theme.json sections) and
// which the page starts with (pages.home.sections); the owner turns them on
// and off, puts them in order, puts some in more than once and sets each up.
// The words the owner writes (text and textarea settings) are translated
// like the rest of the store's texts (docs/I18N_SIMPLE_DESIGN.md).

// ThemeSectionDef is one kind of block a template has.
type ThemeSectionDef struct {
	Type string `json:"type"`
	// Required: the owner cannot turn it off (the goods)
	Required bool `json:"required,omitempty"`
	// Max is how many of it the page may have (1 when left out of theme.json)
	Max      int            `json:"max"`
	Settings []ThemeSetting `json:"settings"`
}

func (d ThemeDef) section(kind string) (ThemeSectionDef, bool) {
	for _, s := range d.Sections {
		if s.Type == kind {
			return s, true
		}
	}
	return ThemeSectionDef{}, false
}

// ---- templates still being made ----

// DevThemes are templates still being made (theme.json builtin false): a
// server run with THEME_DEV=true offers them too, so that they can be tried
// on a store on a developer's machine and in the browser tests; any other
// server neither offers nor shows them (a look of one falls back on the
// default). TestThemesMatchTheirFiles holds them to their files as well.
var DevThemes = []ThemeDef{starterTheme}

var themeDev atomic.Bool

// SetThemeDev offers DevThemes (THEME_DEV=true): developers' machines and
// tests only.
func SetThemeDev(on bool) { themeDev.Store(on) }

// offeredThemes are the templates a store may use here.
func offeredThemes() []ThemeDef {
	if !themeDev.Load() {
		return withPlatformPresets(Themes)
	}
	return withPlatformPresets(append(slices.Clip(Themes), DevThemes...))
}

// starterTheme is the template new ones start from (web/src/themes/starter,
// make theme-new): the smallest page, with one block of each kind of
// setting to show how blocks are made.
var starterTheme = ThemeDef{
	Key: "starter", Version: "0.2.0", Name: "起步", Channels: []string{"delivery"}, Kinds: []string{"goods"},
	Fit: []string{}, Fonts: []string{"system"},
	Presets: []ThemePreset{{Key: "default", Tokens: map[string]any{
		"bg": "#f7f5f2", "surface": "#ffffff", "ink": "#22201d", "muted": "#615b55", "line": "#e8e2da",
		"brand": "#b4432a", "on_brand": "#ffffff", "accent": "#a35f12", "radius": 12, "font": "system", "density": "normal",
	}}},
	Settings: []ThemeSetting{{ID: "columns", Type: "select", Options: []string{"1", "2"}, Default: "2"}},
	Home:     []string{"hello", "goods"},
	Sections: []ThemeSectionDef{
		{Type: "hello", Max: 2, Settings: []ThemeSetting{
			{ID: "title", Type: "text", Default: "", Max: 40},
			{ID: "body", Type: "textarea", Default: "", Max: 200},
			{ID: "align", Type: "select", Options: []string{"start", "center"}, Default: "start"},
			{ID: "boxed", Type: "toggle", Default: true},
		}},
		{Type: "picks", Max: 1, Settings: []ThemeSetting{
			{ID: "title", Type: "text", Default: "", Max: 40},
			{ID: "items", Type: "items", Default: []any{}, Max: 8},
			{ID: "category", Type: "category", Default: 0},
			{ID: "count", Type: "number", Default: 4, Min: 2, Max: 8},
		}},
		{Type: "banner", Max: 1, Settings: []ThemeSetting{
			{ID: "picture", Type: "media", Default: 0},
		}},
		{Type: "goods", Required: true, Max: 1, Settings: []ThemeSetting{}},
	},
	Dev: true,
}

// ---- the owner's blocks ----

// themeMaxSections is the most blocks a page may have, all kinds together.
const themeMaxSections = 30

// the longest words a setting may take when its template says nothing, and
// the most it may say; the most goods an items setting may hold
const (
	themeTextLen, themeTextMax         = 60, 200
	themeTextareaLen, themeTextareaMax = 300, 1000
	themeItemsLen, themeItemsMax       = 8, 24
)

var sectionID = regexp.MustCompile(`^[a-z][a-z0-9_]{0,30}(-[1-9][0-9]?)?$`)

func (s ThemeSectionDef) max() int {
	if s.Max < 1 {
		return 1
	}
	return s.Max
}

// startSections are the blocks a look of the template starts with: those of
// its page, on, then the rest, off.
func (d ThemeDef) startSections(channel string) []ThemeSection {
	out := []ThemeSection{}
	for _, kind := range d.Home {
		if sd, ok := d.section(kind); ok {
			out = append(out, ThemeSection{ID: kind, Type: kind, Settings: settingDefaults(sd.Settings, channel)})
		}
	}
	return d.restSections(out, channel)
}

// restSections adds the kinds of block a look does not have (a template's
// newer version brings them): off, as the owner did not choose them (§7.4),
// but on when the page needs them.
func (d ThemeDef) restSections(have []ThemeSection, channel string) []ThemeSection {
	for _, sd := range d.Sections {
		if slices.ContainsFunc(have, func(s ThemeSection) bool { return s.Type == sd.Type }) {
			continue
		}
		have = append(have, ThemeSection{ID: freeSectionID(have, sd.Type), Type: sd.Type, Off: !sd.Required,
			Settings: settingDefaults(sd.Settings, channel)})
	}
	return have
}

// freeSectionID names another block of a kind: the kind, then kind-2, kind-3…
func freeSectionID(have []ThemeSection, kind string) string {
	for n := 1; ; n++ {
		id := kind
		if n > 1 {
			id += "-" + strconv.Itoa(n)
		}
		if !slices.ContainsFunc(have, func(s ThemeSection) bool { return s.ID == id }) {
			return id
		}
	}
}

func settingDefaults(defs []ThemeSetting, channel string) map[string]any {
	out := map[string]any{}
	for _, s := range defs {
		out[s.ID] = s.defaultFor(channel)
	}
	return out
}

// normalizeSections checks the owner's blocks against the template: only
// its kinds, no more of one than it allows, the ones it needs on, their own
// settings with allowed values. None at all are the template's own start;
// kinds left out (a newer version's) are put in at the end, off.
func (l *ThemeLook) normalizeSections(d ThemeDef, channel string) error {
	if len(d.Sections) == 0 {
		if len(l.Sections) > 0 {
			return ErrValidation("the template has no blocks to arrange")
		}
		l.Sections = []ThemeSection{}
		return nil
	}
	if len(l.Sections) == 0 {
		l.Sections = d.startSections(channel)
		return nil
	}
	if len(l.Sections) > themeMaxSections {
		return ErrValidation("a page has at most " + strconv.Itoa(themeMaxSections) + " blocks")
	}
	out := make([]ThemeSection, 0, len(l.Sections))
	ids := map[string]bool{}
	count := map[string]int{}
	for _, s := range l.Sections {
		sd, ok := d.section(s.Type)
		if !ok {
			return ErrValidation("the template has no block " + s.Type)
		}
		if count[s.Type]++; count[s.Type] > sd.max() {
			return ErrValidation("the block " + s.Type + " can be on the page at most " + strconv.Itoa(sd.max()) + " times")
		}
		if s.Off && sd.Required {
			return ErrValidation("the block " + s.Type + " cannot be turned off")
		}
		if s.ID != "" {
			if !sectionID.MatchString(s.ID) || ids[s.ID] {
				return ErrValidation("each block needs a name of its own")
			}
			ids[s.ID] = true
		}
		settings, err := normalizeSettings(sd.Settings, s.Settings, channel, s.Type)
		if err != nil {
			return err
		}
		out = append(out, ThemeSection{ID: s.ID, Type: s.Type, Off: s.Off, Settings: settings})
	}
	// blocks put in without a name get the next free one of their kind
	for i := range out {
		if out[i].ID == "" {
			out[i].ID = freeSectionID(out, out[i].Type)
		}
	}
	l.Sections = d.restSections(out, channel)
	return nil
}

// normalizeSettings checks settings given against the template's: only its
// own, each with a value it allows (checkSetting); those left out get their
// defaults. block names the block they are of ("" the page's).
func normalizeSettings(defs []ThemeSetting, given map[string]any, channel, block string) (map[string]any, error) {
	of := ""
	if block != "" {
		of = " of the block " + block
	}
	out := map[string]any{}
	for _, s := range defs {
		v, ok := given[s.ID]
		if !ok {
			out[s.ID] = s.defaultFor(channel)
			continue
		}
		nv, err := s.check(v)
		if err != nil {
			return nil, ErrValidation("the setting " + s.ID + of + ": " + err.Error())
		}
		out[s.ID] = nv
	}
	for id := range given {
		if _, ok := out[id]; !ok {
			return nil, ErrValidation("the template has no setting " + id + of)
		}
	}
	return out, nil
}

type settingErr string

func (e settingErr) Error() string { return string(e) }

// emptyValue is a setting's value when its template gives none.
func (s ThemeSetting) emptyValue() any {
	switch s.Type {
	case "toggle":
		return false
	case "items":
		return []any{}
	case "number":
		return s.Min
	case "category", "media":
		return 0
	case "select":
		if len(s.Options) > 0 {
			return s.Options[0]
		}
	}
	return ""
}

// textLen is the longest words a text or textarea setting takes.
func (s ThemeSetting) textLen() int {
	short, most := themeTextLen, themeTextMax
	if s.Type == "textarea" {
		short, most = themeTextareaLen, themeTextareaMax
	}
	if s.Max <= 0 {
		return short
	}
	return min(s.Max, most)
}

// check is what the owner gave for the setting, as kept, or why it cannot be.
func (s ThemeSetting) check(v any) (any, error) {
	switch s.Type {
	case "select":
		str, ok := v.(string)
		if !ok || !slices.Contains(s.Options, str) {
			return nil, settingErr("no such choice")
		}
		return str, nil
	case "text", "textarea":
		str, ok := v.(string)
		if !ok {
			return nil, settingErr("words are wanted")
		}
		str = strings.TrimSpace(strings.ReplaceAll(str, "\r\n", "\n"))
		if s.Type == "text" && strings.ContainsAny(str, "\n\r") {
			return nil, settingErr("one line only")
		}
		if utf8.RuneCountInString(str) > s.textLen() {
			return nil, settingErr("at most " + strconv.Itoa(s.textLen()) + " letters")
		}
		return str, nil
	case "toggle":
		b, ok := v.(bool)
		if !ok {
			return nil, settingErr("on or off is wanted")
		}
		return b, nil
	case "number":
		n, ok := wholeNumber(v)
		if !ok || n < s.Min || n > s.Max {
			return nil, settingErr("a whole number from " + strconv.Itoa(s.Min) + " to " + strconv.Itoa(s.Max) + " is wanted")
		}
		return n, nil
	case "category", "media":
		n, ok := wholeNumber(v)
		if !ok || n < 0 {
			return nil, settingErr("one of the store's is wanted")
		}
		return n, nil
	case "items":
		list, ok := v.([]any)
		if !ok {
			return nil, settingErr("a list of the store's goods is wanted")
		}
		most := themeItemsLen
		if s.Max > 0 {
			most = min(s.Max, themeItemsMax)
		}
		if len(list) > most {
			return nil, settingErr("at most " + strconv.Itoa(most) + " goods")
		}
		out := make([]any, 0, len(list))
		seen := map[int]bool{}
		for _, x := range list {
			n, ok := wholeNumber(x)
			if !ok || n <= 0 || seen[n] {
				return nil, settingErr("a list of the store's goods is wanted")
			}
			seen[n] = true
			out = append(out, n)
		}
		return out, nil
	}
	return nil, settingErr("the platform does not take settings of type " + s.Type)
}

// ---- the owner's words, translated ----

// themeWords are the words the owner wrote into a look (its text and
// textarea settings, of the page and of the blocks that are on), by where
// they are: "<setting>" on the page, "<block>.<setting>" in a block.
func themeWords(d ThemeDef, l ThemeLook) map[string]string {
	out := map[string]string{}
	take := func(defs []ThemeSetting, values map[string]any, prefix string) {
		for _, s := range defs {
			if s.Type != "text" && s.Type != "textarea" {
				continue
			}
			if str, _ := values[s.ID].(string); strings.TrimSpace(str) != "" {
				out[prefix+s.ID] = str
			}
		}
	}
	take(d.Settings, l.Settings, "")
	for _, s := range l.Sections {
		if sd, ok := d.section(s.Type); ok && !s.Off {
			take(sd.Settings, s.Settings, s.ID+".")
		}
	}
	return out
}

// themeTextID is the record a look's words are translated as (entity
// theme_text, each word by its place as the field): the store's look on a
// channel by the store's id, a brand's by minus the brand's (a brand is of
// one store), three channels to each. Never more than a page can count to
// exactly (2^53), as the language window reads it.
func themeTextID(branchID, brandID int64, channel string) int64 {
	ch := int64(slices.Index(ThemeChannels, channel))
	if brandID != 0 {
		return -(brandID*int64(len(ThemeChannels)) + ch)
	}
	return branchID*int64(len(ThemeChannels)) + ch
}

// themeOwner is the language window a look's words are in ("theme/delivery",
// "theme/delivery/12" for a brand's).
func themeOwner(brandID int64, channel string) string {
	if brandID == 0 {
		return "theme/" + channel
	}
	return "theme/" + channel + "/" + strconv.FormatInt(brandID, 10)
}

// themeTextFields are the words of the store's published looks, to be
// translated with the rest of its texts (menuFields).
func themeTextFields(ctx context.Context, q Querier, branchID int64) ([]transField, error) {
	rows, err := q.Query(ctx, `SELECT brand_id, channel, published FROM store_themes
		WHERE branch_id=$1 AND published IS NOT NULL ORDER BY brand_id, channel`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []transField
	for rows.Next() {
		var brandID int64
		var channel string
		var raw []byte
		if err := rows.Scan(&brandID, &channel, &raw); err != nil {
			return nil, err
		}
		var l ThemeLook
		if json.Unmarshal(raw, &l) != nil || l.normalize(channel) != nil {
			continue // one the platform no longer has is not shown
		}
		d, _ := themeDef(l.Theme)
		words := themeWords(d, l)
		places := make([]string, 0, len(words))
		for p := range words {
			places = append(places, p)
		}
		slices.Sort(places)
		for _, p := range places {
			out = append(out, transField{Entity: "theme_text", ID: themeTextID(branchID, brandID, channel), Field: p,
				Text: strings.TrimSpace(words[p]), Owner: themeOwner(brandID, channel)})
		}
	}
	return out, rows.Err()
}

// LocalizeTheme puts the owner's words of the page's look into the guest's
// language (StoreTheme.TextsTr); the template shows the words as written
// where there is none, and when the guest asks for the original.
func (a *App) LocalizeTheme(ctx context.Context, b *Branch, th *StoreTheme, lang string) error {
	if th == nil || b == nil {
		return nil
	}
	d, ok := themeDef(th.Key)
	if !ok {
		return nil
	}
	words := themeWords(d, ThemeLook{Settings: th.Settings, Sections: th.Sections})
	if len(words) == 0 {
		return nil
	}
	m, err := localeFor(ctx, a.DB, b, lang)
	if err != nil || m == nil {
		return err
	}
	for place, text := range words {
		if tr := m.text("theme_text", themeTextID(b.ID, th.brandID, th.channel), place, strings.TrimSpace(text), ""); tr != "" {
			if th.TextsTr == nil {
				th.TextsTr = map[string]string{}
			}
			th.TextsTr[place] = tr
		}
	}
	return nil
}
