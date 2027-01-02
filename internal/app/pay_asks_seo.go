package app

// What chat apps show for a payment link sent outside the site
// (docs/PAY_FOR_ME_DESIGN.md §4): who asks, how much, at which store, until
// when; no more than the page behind it says to anybody.

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var payAskPagePath = regexp.MustCompile(`^/pay/([a-z0-9]{16})/?$`)

// payAsk is the head of /pay/<code>. Search engines leave it out; it is
// made each time it is asked for, as the link may be changed at any moment.
func (p *page) payAsk(code string) (*PageHead, error) {
	x, err := p.a.PayAskPageOf(p.ctx, code, 0)
	if err == ErrNotFound {
		h := gonePage(http.StatusNotFound)
		h.now = true
		return h, nil
	}
	if err != nil {
		return nil, err
	}
	lang := p.lang
	if p.unsaid {
		// the chat app fetching it says no language: the asker's own, which
		// is likelier to be their friend's than English
		if err := p.a.DB.QueryRow(p.ctx, `SELECT c.lang FROM pay_asks a JOIN customers c ON c.id = a.customer_id WHERE a.code=$1`, code).Scan(&lang); err != nil {
			return nil, err
		}
		if !IsLang(lang) {
			lang = p.lang
		}
	}
	t := func(key string, args ...string) string { return p.a.sysText(p.ctx, lang, key, args...) }
	h := &PageHead{Status: http.StatusOK, Robots: robotsNoIndex, Lang: lang, SiteName: t("sys.seo.brand"), OGURL: p.self(), now: true}
	if x.Logo != "" {
		h.OGImage = p.abs(x.Logo)
	}
	switch x.Status {
	case "open", "paying", "checking":
		h.Title = t("sys.pay_ask.link", "name", x.Asker.Name, "amount", fmtMoney(x.Amount, x.Currency))
		says := []string{x.Store, payAskGoodsLine(x, lang, t)}
		if x.ExpiresAt != nil {
			says = append(says, t("sys.pay_ask.link_until", "time", p.a.payAskClock(p, x)))
		}
		h.Description = strings.Join(nonEmpty(says...), " · ")
	case "paid":
		h.Title, h.Description = t("sys.pay_ask.link_paid"), x.Store
	default:
		h.Title, h.Description = t("sys.pay_ask.link_over"), x.Store
	}
	h.OGTitle, h.OGDescription = h.Title, h.Description
	return h, nil
}

// payAskGoodsLine is "卤肉饭、牛肉面等 3 件": the first two goods.
func payAskGoodsLine(x *PayAskPage, lang string, t func(string, ...string) string) string {
	names := []string{}
	for _, g := range x.Goods {
		name := g.Name
		if g.NameEn != "" && lang != "zh" && lang != "zh-Hant" {
			name = g.NameEn
		}
		if len(names) < 2 && (len(names) == 0 || names[0] != name) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return ""
	}
	sep := ", "
	if lang == "zh" || lang == "zh-Hant" || lang == "ja" {
		sep = "、"
	}
	return t("sys.pay_ask.link_goods", "names", strings.Join(names, sep), "n", strconv.Itoa(x.Pieces))
}

// payAskClock is when it ends, by the store's clock; with the day when that
// is not today.
func (a *App) payAskClock(p *page, x *PayAskPage) string {
	var tz string
	if err := a.DB.QueryRow(p.ctx, `SELECT timezone FROM branches WHERE id=$1`, x.branch).Scan(&tz); err != nil {
		tz = "UTC"
	}
	loc := meetupLoc(tz)
	at := x.ExpiresAt.In(loc)
	if at.Format(time.DateOnly) != time.Now().In(loc).Format(time.DateOnly) {
		return at.Format("2006-01-02 15:04")
	}
	return at.Format("15:04")
}
