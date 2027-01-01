package help

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The tips the helper writes by itself (docs/HELPER_GROW_DESIGN.md 7.5,
// ZS61): an entry among the hardest to find, asked for mostly on one page
// (the button is on another), gets a tip on that page, put together from a
// pattern and the catalog's own words (its title, where it is by the side
// menu), never by a model, in every language there is. The app keeps it as
// a helper_learned row (kind tip: its phrase is the page, its thing the
// entry) and serves it with the catalog while it is in use.

// AutoTipID is the id of the tip of helper_learned row n on a side: t.m.auto.12.
func AutoTipID(side string, n int64) string {
	return "t." + prefix[side] + "auto." + strconv.FormatInt(n, 10)
}

// AutoTipKey is the key of what it says: fh.tip.auto.12.
func AutoTipKey(n int64) string { return "fh.tip.auto." + strconv.FormatInt(n, 10) }

// AutoTipN is the row of a tip the helper wrote, by its id, 0 when it is
// not one.
func AutoTipN(id string) int64 {
	for _, side := range Sides {
		if s, ok := strings.CutPrefix(id, "t."+prefix[side]+"auto."); ok {
			if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
				return n
			}
		}
	}
	return 0
}

// autoTipSay is the pattern by language: {t} the entry's title, {w} where
// it is by the side menu (商品 › 商品管理). autoTipGo is the one for an entry
// with no place in the menu, or when the first is too long: its button
// (带我去, 看看在哪) shows the way.
var (
	autoTipSay = map[string]string{
		"zh":      "找「{t}」？在 {w}。",
		"en":      "Looking for “{t}”? It is under {w}.",
		"zh-Hant": "找「{t}」？在 {w}。",
		"ja":      "「{t}」をお探しですか？{w} にあります。",
		"fr":      "Vous cherchez « {t} » ? C’est dans {w}.",
		"es":      "¿Buscas «{t}»? Está en {w}.",
		"ru":      "Ищете «{t}»? Это в разделе {w}.",
		"vi":      "Bạn tìm “{t}”? Nằm ở {w}.",
		"th":      "หา “{t}” อยู่ใช่ไหม อยู่ที่ {w}",
		"ar":      "تبحث عن «{t}»؟ تجده في {w}.",
		"my":      "“{t}” ကို ရှာနေလား။ {w} မှာ ရှိပါတယ်။",
		"km":      "កំពុងរក “{t}” មែនទេ? នៅក្នុង {w}។",
	}
	autoTipGo = map[string]string{
		"zh":      "找「{t}」？我带你去。",
		"en":      "Looking for “{t}”? I can show you.",
		"zh-Hant": "找「{t}」？我帶你去。",
		"ja":      "「{t}」をお探しですか？ご案内します。",
		"fr":      "Vous cherchez « {t} » ? Je vous montre.",
		"es":      "¿Buscas «{t}»? Te lo muestro.",
		"ru":      "Ищете «{t}»? Я покажу.",
		"vi":      "Bạn tìm “{t}”? Để mình chỉ cho.",
		"th":      "หา “{t}” อยู่ใช่ไหม เดี๋ยวพาไปดู",
		"ar":      "تبحث عن «{t}»؟ سأريك مكانه.",
		"my":      "“{t}” ကို ရှာနေလား။ ပြပေးမယ်။",
		"km":      "កំពុងរក “{t}” មែនទេ? ខ្ញុំនឹងបង្ហាញ។",
	}
)

// AutoTipMax is the most a tip says in Chinese (ZS41: 40 characters).
const AutoTipMax = 40

// AutoTipText is what the tip about an entry says on a page in every
// language, and false when even the short pattern is too long in Chinese. On
// the entry's own page it does not say where that is: who hears it is there
// (review 1184f67 B57d-37).
func AutoTipText(e *Entry, page string) (Text, bool) {
	if e == nil {
		return nil, false
	}
	pat := autoTipSay
	if WhereOf(e, "zh") == "" || e.IsAt(page) || utf8.RuneCountInString(fillTip(autoTipSay["zh"], e, "zh")) > AutoTipMax {
		pat = autoTipGo
	}
	if utf8.RuneCountInString(fillTip(pat["zh"], e, "zh")) > AutoTipMax {
		return nil, false
	}
	out := Text{}
	for _, l := range Langs {
		if pat[l] != "" && TitleOf(e, l) != "" {
			out[l] = fillTip(pat[l], e, l)
		}
	}
	return out, out["zh"] != "" && out["en"] != ""
}

// IsAt: a page, as it is kept (/merchant/orders, /o/:token), is the entry's
// own.
func (e *Entry) IsAt(page string) bool {
	own, _, _ := strings.Cut(e.Page, "?")
	return page != "" && (own == page || e.Route != "" && Short(e.Route) == page)
}

// TipAbout: a tip of the files or of the platform's own says an entry on a
// page already, or on every page of the side; paused by the platform too: it
// did not want it said there (review 1184f67 B57d-38). Not one whose days
// are over on the day.
func TipAbout(o *Overlay, side, page, entry, day string) bool {
	about := func(t Tip) bool {
		return t.Go == entry && (t.Page == "" || t.Page == page || Short(t.Page) == page) && (t.Until == "" || t.Until >= day)
	}
	ts, err := TipsOf(side)
	if err == nil && slices.ContainsFunc(ts, about) {
		return true
	}
	return o != nil && slices.ContainsFunc(o.Tips[side], func(t Tip) bool { return AutoTipN(t.ID) == 0 && about(t) })
}

func fillTip(p string, e *Entry, lang string) string {
	return strings.NewReplacer("{t}", TitleOf(e, lang), "{w}", WhereOf(e, lang)).Replace(p)
}
