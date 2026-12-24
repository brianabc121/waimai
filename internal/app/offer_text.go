package app

import (
	"context"
	_ "embed"
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// The words for a store's offers, as the ordering pages say them
// (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §5.2): this mirrors web/src/offerText.ts
// and web/src/moneyFmt.ts line by line, with the same texts
// (systexts/offer_texts.json, written by `cd web && node scripts/i18n.mjs
// offers`, which also says how each currency is shown). offer_text_test.go and
// web/tests/offertext.test.mjs check both against the same hand-written
// samples. Nothing is worked out here: the amounts are the store's settings.

//go:embed systexts/offer_texts.json
var offerTextsJSON []byte

var offerTexts = func() (o struct {
	Texts map[string]map[string]string `json:"texts"`
	Money map[string][2]any            `json:"money"`
}) {
	if err := json.Unmarshal(offerTextsJSON, &o); err != nil {
		panic("offer texts: " + err.Error())
	}
	return o
}()

// offerTr says the offer texts in one language, with the platform's
// corrections (the language page) over the shipped ones, as the pages do.
type offerTr struct {
	lang  string
	fixes map[string]string
}

func (a *App) offerTrIn(ctx context.Context, q Querier, lang string) offerTr {
	if !IsLang(lang) {
		lang = "en"
	}
	return offerTr{lang: lang, fixes: a.sysFix(ctx, q, lang)}
}

// offerKeys are the texts the platform's language page may correct for them.
func offerKeys() []string {
	out := make([]string, 0, len(offerTexts.Texts))
	for k := range offerTexts.Texts {
		out = append(out, k)
	}
	return out
}

func (t offerTr) text(key string, vars ...any) string {
	s, ok := t.fixes[key]
	if !ok {
		e := offerTexts.Texts[key]
		switch {
		case e[t.lang] != "":
			s = e[t.lang]
		case e["en"] != "":
			s = e["en"]
		default:
			s = key
		}
	}
	if strings.Contains(s, ", plural,") {
		s = offerPlural(s, vars)
	}
	for i := 0; i+1 < len(vars); i += 2 {
		s = strings.ReplaceAll(s, "{"+vars[i].(string)+"}", jsString(vars[i+1]))
	}
	return s
}

var pluralRe = regexp.MustCompile(`\{(\w+), plural,((?:\s*[=\w]+\s*\{[^{}]*\})+)\s*\}`)
var pluralForm = regexp.MustCompile(`([=\w]+)\s*\{([^{}]*)\}`)

// offerPlural picks "=n", then "one" for 1, then "other": what the pages'
// plural rules give for the languages the offer texts have plurals in.
func offerPlural(s string, vars []any) string {
	return pluralRe.ReplaceAllStringFunc(s, func(m string) string {
		p := pluralRe.FindStringSubmatch(m)
		n := ""
		for i := 0; i+1 < len(vars); i += 2 {
			if vars[i] == p[1] {
				n = jsString(vars[i+1])
			}
		}
		forms := map[string]string{}
		for _, f := range pluralForm.FindAllStringSubmatch(p[2], -1) {
			forms[f[1]] = f[2]
		}
		out, ok := forms["="+n]
		if !ok && n == "1" {
			out, ok = forms["one"]
		}
		if !ok {
			out = forms["other"]
		}
		return strings.ReplaceAll(out, "#", n)
	})
}

// jsString writes a value as JavaScript's String() does for the numbers here.
func jsString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

// offerMoney is moneyFmt.ts's money(): "₱1,250.50", "¥3,000".
func offerMoney(minor int64, currency string) string {
	if currency == "" {
		currency = "PHP"
	}
	symbol, digits := currency+" ", 2
	if s, ok := offerTexts.Money[currency]; ok {
		symbol, _ = s[0].(string)
		if d, ok := s[1].(float64); ok {
			digits = int(d)
		}
	}
	abs := minor
	if abs < 0 {
		abs = -abs
	}
	v := float64(abs) / 100
	var s string
	switch {
	case digits == 0:
		s = strconv.FormatFloat(math.Floor(v+0.5), 'f', -1, 64)
	case v == math.Trunc(v):
		s = strconv.FormatFloat(v, 'f', -1, 64)
	default:
		s = strconv.FormatFloat(v, 'f', 2, 64)
	}
	whole, frac, _ := strings.Cut(s, ".")
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if frac != "" {
		b.WriteString("." + frac)
	}
	sign := ""
	if minor < 0 {
		sign = "-"
	}
	return sign + symbol + b.String()
}

// offerPromoText is offerText.ts's promoText(): "满₱300减₱30".
func offerPromoText(kind string, threshold, value int64, maxDiscount *int64, cur string, tr offerTr) string {
	switch kind {
	case "dish_limit_order":
		return tr.text("pr.limit_order", "n", value)
	case "dish_limit_day":
		return tr.text("pr.limit_day", "n", value)
	}
	th := ""
	if threshold > 0 {
		th = offerMoney(threshold, cur)
	}
	pct := float64(value) / 100
	zhe := (100 - pct) / 10
	var what string
	switch kind {
	case "amount_off":
		what = tr.text("pr.amount_off", "amt", offerMoney(value, cur))
	case "percent_off":
		what = tr.text("pr.percent_off", "pct", pct, "zhe", zhe)
		if maxDiscount != nil && *maxDiscount != 0 {
			what += tr.text("pr.cap", "amt", offerMoney(*maxDiscount, cur))
		}
	case "dish_percent":
		what = tr.text("pr.dish_percent", "pct", pct, "zhe", zhe)
	case "dish_second":
		switch value {
		case 5000:
			what = tr.text("pr.dish_half")
		case 10000:
			what = tr.text("pr.dish_free")
		default:
			what = tr.text("pr.dish_second", "pct", pct, "zhe", zhe)
		}
	default:
		what = tr.text("pr.free_delivery")
	}
	if th == "" {
		return what
	}
	return tr.text("pr.over", "th", th, "what", what)
}

// offerDishTag is offerText.ts's dishTag(): the promotion on the product itself.
func offerDishTag(kind string, value int64, maxDiscount *int64, cur string, tr offerTr) string {
	if kind == "dish_percent" {
		pct := float64(value) / 100
		return tr.text("pr.percent_off", "pct", pct, "zhe", (100-pct)/10)
	}
	return offerPromoText(kind, 0, value, maxDiscount, cur, tr)
}

// offerHours is offerText.ts's promoHours(): "每天 11:00–14:00", or "".
func offerHours(from, to string, tr offerTr) string {
	if from == "" || to == "" || from == to {
		return ""
	}
	return tr.text("sf.promo_hours", "from", cut5(from), "to", cut5(to))
}

func cut5(s string) string {
	if len(s) > 5 {
		return s[:5]
	}
	return s
}

// offerLimits is offerText.ts's limitTexts().
func offerLimits(perOrder, perDay int, tr offerTr) []string {
	out := []string{}
	if perOrder > 0 {
		out = append(out, tr.text("pr.limit_order", "n", perOrder))
	}
	if perDay > 0 {
		out = append(out, tr.text("pr.limit_day", "n", perDay))
	}
	return out
}

// offerCouponText is offerText.ts's couponText(): "满₱200减₱20".
func offerCouponText(kind string, value, threshold int64, cur string, tr offerTr) string {
	amt, th := offerMoney(value, cur), offerMoney(threshold, cur)
	switch kind {
	case "store_threshold":
		return tr.text("cp.over_off", "th", th, "amt", amt)
	case "platform_free":
		if threshold > 0 {
			return tr.text("cp.over_off", "th", th, "amt", amt)
		}
	case "store_delivery":
		if value == 0 {
			if threshold > 0 {
				return tr.text("cp.fee_over_free", "th", th)
			}
			return tr.text("cp.fee_free")
		}
		if threshold > 0 {
			return tr.text("cp.fee_over_off", "th", th, "amt", amt)
		}
		return tr.text("cp.fee_off", "amt", amt)
	}
	return tr.text("cp.free_off", "amt", amt)
}

// offerTierCoupon is offerText.ts's tierCouponText().
func offerTierCoupon(kind string, value, min int64, qty int, cur string, tr offerTr) string {
	if qty == 0 {
		return ""
	}
	v := offerMoney(value, cur)
	if kind == "store_threshold" {
		return tr.text("sv.t.coupon_th", "n", qty, "min", offerMoney(min, cur), "v", v)
	}
	return tr.text("sv.t.coupon", "n", qty, "v", v)
}

// offerTierText is offerText.ts's tierText(): "充 ₱500 · 送 ₱50".
func offerTierText(pay, bonus int64, couponKind string, couponValue, couponMin int64, couponQty int, cur string, tr offerTr) string {
	parts := []string{tr.text("sv.t.pay", "amt", offerMoney(pay, cur))}
	if bonus > 0 {
		parts = append(parts, tr.text("sv.t.give", "amt", offerMoney(bonus, cur)))
	}
	if c := offerTierCoupon(couponKind, couponValue, couponMin, couponQty, cur, tr); c != "" {
		parts = append(parts, c)
	}
	return strings.Join(parts, " · ")
}

// offerGiftText is offerText.ts's giftText(): "买就送 白米饭 ×1".
func offerGiftText(name string, n int, tr offerTr) string {
	return tr.text("gf.with", "name", name, "n", n)
}
