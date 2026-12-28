package app

// The rates pages for search engines (docs/EXCHANGE_RATE_DESIGN.md §14):
// /rates, /rates/cny-php and /rates/about answered by the server with their
// head and a first screen in plain HTML, like the other public pages
// (docs/SEO_DESIGN.md §6.2). Each mall country's money against the yuan and
// the seven majors, both ways, is given to search engines (HL46); every
// other pair opens but says noindex. Only shown: nothing here is used to
// work out any amount (HL45).

import (
	"context"
	_ "embed"
	"encoding/json"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/brianabc121/waimai/internal/fx"
)

// fxNamesJSON are the currencies' names in the 12 languages, from the
// browsers' Intl.DisplayNames (web/scripts/currency-names.mjs): the names
// the page itself shows.
//
//go:embed systexts/currency_names.json
var fxNamesJSON []byte

var fxNames = func() map[string]map[string]string {
	m := map[string]map[string]string{}
	if err := json.Unmarshal(fxNamesJSON, &m); err != nil {
		panic("currency names: " + err.Error())
	}
	return m
}()

// fxName is a currency's name in a language: 菲律宾比索, Philippine Peso.
func fxName(code, lang string) string {
	n := fxNames[code]
	if s := n[lang]; s != "" {
		return s
	}
	if s := n["en"]; s != "" {
		return s
	}
	return code
}

// fxPagePath is /rates, /rates/about and a pair, /rates/cny-php.
var fxPagePath = regexp.MustCompile(`^/rates(?:/(about)|/([a-zA-Z]{3})-([a-zA-Z]{3}))?/?$`)

// fxTablePoints is how many trading days the pair's first screen lists (§14).
const fxTablePoints = 30

// fxIndexedPairs are the pairs search engines are given (HL46): each mall
// country's money against the majors, both ways, "CNY-PHP" → the countries
// whose money is in it.
func (a *App) fxIndexedPairs(ctx context.Context) (map[string][]string, error) {
	return fxCached(a, ctx, "indexed", func(ctx context.Context) (map[string][]string, error) {
		curs, err := a.fxCurrencies(ctx)
		if err != nil {
			return nil, err
		}
		mall, err := a.fxMallCountries(ctx)
		if err != nil {
			return nil, err
		}
		out := map[string][]string{}
		for _, cc := range mall {
			// a country whose money the table does not know is left out:
			// its page would only be the dollar's
			local := CurrencyOf(cc)
			if local == "" || !fxShownCode(curs, local) {
				continue
			}
			for _, m := range fx.Majors {
				if m == local || !fxShownCode(curs, m) {
					continue
				}
				for _, k := range []string{m + "-" + local, local + "-" + m} {
					if l := out[k]; len(l) == 0 || l[len(l)-1] != cc {
						out[k] = append(l, cc)
					}
				}
			}
		}
		return out, nil
	})
}

// fxPageLangs are the languages search engines are given for the rates'
// own pages: Chinese, English and the mall countries' languages.
func (a *App) fxPageLangs(ctx context.Context) ([]string, error) {
	mall, err := a.fxMallCountries(ctx)
	if err != nil {
		return nil, err
	}
	return indexLangs(mall, nil), nil
}

// ---- writing numbers and days the way the page does (rates.ts) ----

// fxSeps are the thousands and decimal marks of the languages (Intl's);
// the digits are always 0–9 (§15).
var fxSeps = map[string][2]string{"vi": {".", ","}, "es": {".", ","}, "fr": {"\u202f", ","}, "ru": {"\u00a0", ","}}

// fxNum writes v with d decimals: 12,345.68; 12 345,68 in French.
func fxNum(v float64, d int, lang string) string {
	seps, ok := fxSeps[lang]
	if !ok {
		seps = [2]string{",", "."}
	}
	s := strconv.FormatFloat(math.Abs(v), 'f', d, 64)
	whole, frac, _ := strings.Cut(s, ".")
	// Spanish groups from five digits on (1234, 12.345)
	if len(whole) > 3 && !(lang == "es" && len(whole) == 4) {
		var b strings.Builder
		for i, r := range whole {
			if i > 0 && (len(whole)-i)%3 == 0 {
				b.WriteString(seps[0])
			}
			b.WriteRune(r)
		}
		whole = b.String()
	}
	if v < 0 {
		whole = "-" + whole
	}
	if frac != "" {
		return whole + seps[1] + frac
	}
	return whole
}

// fxSig writes n significant figures, never cutting the whole part (HL16).
func fxSig(v float64, n int, lang string) string {
	if v == 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return fxNum(0, 0, lang)
	}
	// rounded first: 9.99996 is 10.000, not 10.0000 (rates.ts sig)
	r, _ := strconv.ParseFloat(strconv.FormatFloat(math.Abs(v), 'e', n-1, 64), 64)
	whole := int(math.Floor(math.Log10(r))) + 1
	return fxNum(v, min(10, max(0, n-whole)), lang)
}

// fxUnitText is a unit: 1, 100, "1 万" in Chinese and Japanese (HL15).
func fxUnitText(u int, lang string) string {
	if (lang == "zh" || lang == "zh-Hant" || lang == "ja") && u >= 10000 {
		wan := "万"
		if lang == "zh-Hant" {
			wan = "萬"
		}
		sp := " "
		if lang == "ja" {
			sp = ""
		}
		return strconv.Itoa(u/10000) + sp + wan
	}
	return fxNum(float64(u), 0, lang)
}

// fxLine is "1 人民币 = 9.5886 菲律宾比索".
func fxLine(r *FxRow, lang string) string {
	u := max(r.Unit, 1)
	return fxUnitText(u, lang) + " " + fxName(r.Base, lang) + " = " + fxSig(r.V*float64(u), 5, lang) + " " + fxName(r.Quote, lang)
}

// fxColon is "：" in Chinese and Japanese, ": " in the others (rates.ts colon).
func fxColon(lang string) string {
	if lang == "zh" || lang == "zh-Hant" || lang == "ja" {
		return "："
	}
	return ": "
}

// ---- the first screen ----

type fxFsTable struct {
	Caption string
	Head    []string
	Rows    [][]string
}

type fxFsGroup struct {
	Title string
	Links []fsLink
}

type fxFsPart struct{ Title, Text string }

type fxFsView struct {
	Crumbs     []fsLink
	H1         string
	Big        string
	Lines      []string
	Tables     []fxFsTable
	Groups     []fxFsGroup
	Parts      []fxFsPart
	SourceT    string
	Source     string
	Pushed     []string // where a money's price is from when the platform gives it (YY81)
	Disclaimer string
	Foot       []fsLink
}

var fxFsTpl = fsTemplate("rates", fsCrumbs+`
<main class="fs">
{{template "crumbs" .Crumbs}}
<h1>{{.H1}}</h1>
{{if .Big}}<p class="fs-text"><strong>{{.Big}}</strong></p>{{end}}
{{range .Lines}}<p class="fs-text">{{.}}</p>{{end}}
{{range .Tables}}<table class="fs-table"><caption>{{.Caption}}</caption><thead><tr>{{range .Head}}<th>{{.}}</th>{{end}}</tr></thead><tbody>{{range .Rows}}<tr>{{range .}}<td>{{.}}</td>{{end}}</tr>{{end}}</tbody></table>{{end}}
{{range .Parts}}<section><h2>{{.Title}}</h2><p class="fs-text">{{.Text}}</p></section>{{end}}
{{range .Groups}}<section><h2>{{.Title}}</h2><ul class="fs-links">{{range .Links}}<li><a href="{{.Href}}">{{.Text}}</a></li>{{end}}</ul></section>{{end}}
<section><h2>{{.SourceT}}</h2>{{if .Source}}<p class="fs-sub">{{.Source}} · <a href="https://frankfurter.dev" target="_blank" rel="noopener">frankfurter.dev</a></p>{{end}}{{range .Pushed}}<p class="fs-sub">{{.}}</p>{{end}}<p class="fs-sub">{{.Disclaimer}}</p></section>
<p class="fs-sub">{{range $i, $l := .Foot}}{{if $i}} · {{end}}<a href="{{$l.Href}}">{{$l.Text}}</a>{{end}}</p>
</main>`)

// fxAboutParts are the questions of /rates/about (HL35), as RatesAbout.vue.
var fxAboutParts = []string{"what", "bank", "when", "official", "old", "wrong"}

func (p *page) fxText(key string, args ...string) string { return p.t("sys.seo.xr."+key, args...) }

// fxPage answers /rates, /rates/about and a pair's page.
func (p *page) fxPage(m []string) (*PageHead, error) {
	if p.site.OwnSite() {
		// the rates are the mall's
		return redirect(p.local("/")), nil
	}
	switch {
	case m[1] != "":
		return p.fxAbout()
	case m[2] != "":
		return p.fxPair(m[2], m[3])
	}
	return p.fxHome()
}

// fxHead is the head every rates page starts from: its address, and its
// languages when it is at that address and search engines may list it.
func (p *page) fxHead(path string, langs []string, listed bool) *PageHead {
	mall := p.a.mallOrigin(p.reqOrigin)
	h := &PageHead{Status: http.StatusOK, Canonical: langURL(mall+path, p.urlLang), Lang: p.lang, Kind: "rates"}
	h.SiteName = p.t("sys.seo.brand")
	switch {
	case !listed:
		h.Robots = robotsNoIndexFollow
	case p.urlLang != "" && !hasLang(langs, p.urlLang):
		h.Robots = robotsNoIndex
	}
	if strings.TrimSuffix(p.self(), "/") == strings.TrimSuffix(h.Canonical, "/") {
		h.Alternates = alternates(mall+path, langs)
	}
	return h
}

func (p *page) fxFoot() []fsLink {
	return []fsLink{{Text: p.fxText("all_rates"), Href: p.local("/rates")}, {Text: p.fxText("about_t"), Href: p.local("/rates/about")}}
}

func (p *page) fxView(h1 string) fxFsView {
	source := p.fxText("source")
	if p.a.fxSourceKind() == "oxr" {
		source = p.fxText("source_oxr")
	}
	return fxFsView{H1: h1, SourceT: p.fxText("source_t"), Source: source, Disclaimer: p.fxText("disclaimer"), Foot: p.fxFoot()}
}

// fxPushed says where the prices the platform gives are from, as the page's
// foot does; the central banks' line goes when every money but the dollar is
// one of them (review bea0966 B53-12).
func (p *page) fxPushed(v *fxFsView, pushed map[string]string, codes ...string) {
	others := false
	for _, c := range codes {
		note, ok := pushed[c]
		if !ok {
			others = others || c != "USD"
			continue
		}
		if note == "" {
			note = p.fxText("pushed")
		}
		v.Pushed = append(v.Pushed, fxName(c, p.lang)+fxColon(p.lang)+note)
	}
	if len(v.Pushed) > 0 && !others {
		v.Source = ""
	}
}

// fxLD is the page's structured data with its crumbs (BreadcrumbList).
func (p *page) fxLD(crumbs []fsLink, items ...any) any {
	mall := p.a.mallOrigin(p.reqOrigin)
	var ld []fsLink
	for _, c := range crumbs {
		ld = append(ld, fsLink{Text: c.Text, Href: mall + p.unlocal(c.Href)})
	}
	bc := breadcrumbs(ld).(map[string]any)
	delete(bc, "@context")
	return map[string]any{"@context": "https://schema.org", "@graph": append(items, bc)}
}

// fxHome is /rates: the platform's country's board (the page shows the
// visitor's own once its scripts are in), and every mall country's pairs.
func (p *page) fxHome() (*PageHead, error) {
	a, ctx := p.a, p.ctx
	langs, err := a.fxPageLangs(ctx)
	if err != nil {
		return nil, err
	}
	b, err := a.FxBoardOf(ctx, FxBoardIn{Lang: p.lang})
	if err != nil {
		return nil, err
	}
	h := p.fxHead("/rates", langs, true)
	v := p.fxView(p.fxText("today"))
	if b.Hero != nil {
		v.Big = fxLine(b.Hero, p.lang)
	}
	if b.Day != "" {
		v.Lines = append(v.Lines, p.fxText("source_day", "day", b.Day))
	}
	rates := fxFsGroup{Title: fxName(b.Local, p.lang)}
	for i := range b.Rows {
		r := &b.Rows[i]
		rates.Links = append(rates.Links, fsLink{Text: fxLine(r, p.lang), Href: p.local(fxPairPath(r.Base, r.Quote))})
	}
	if b.Hero != nil {
		rates.Links = append([]fsLink{{Text: fxLine(b.Hero, p.lang), Href: p.local(fxPairPath(b.Hero.Base, b.Hero.Quote))}}, rates.Links...)
	}
	if len(rates.Links) > 0 {
		v.Groups = append(v.Groups, rates)
	}
	on := []string{b.Local}
	if b.Hero != nil {
		on = append(on, b.Hero.Base)
		if n := b.Notes[b.Hero.Base]; n != "" {
			v.Lines = append(v.Lines, n)
		}
	}
	if n := b.Notes[b.Local]; n != "" {
		v.Lines = append(v.Lines, n)
	}
	for i := range b.Rows {
		on = append(on, b.Rows[i].Base)
	}
	p.fxPushed(&v, b.Pushed, on...)
	mall, err := a.fxMallCountries(ctx)
	if err != nil {
		return nil, err
	}
	curs, err := a.fxCurrencies(ctx)
	if err != nil {
		return nil, err
	}
	for _, cc := range mall {
		local := CurrencyOf(cc)
		if local == "" || !fxShownCode(curs, local) {
			continue
		}
		g := fxFsGroup{Title: countryName(cc, p.lang) + " · " + fxName(local, p.lang)}
		for _, m := range fx.Majors {
			if m != local && fxShownCode(curs, m) {
				g.Links = append(g.Links, fsLink{Text: fxName(m, p.lang) + " / " + fxName(local, p.lang), Href: p.local(fxPairPath(m, local))})
			}
		}
		v.Groups = append(v.Groups, g)
	}
	brand := p.t("sys.seo.brand")
	h.Title = p.fxText("home_t") + " - " + brand
	h.Description = seoClip(p.fxText("home_d"), p.lang)
	h.OGTitle, h.OGDescription, h.OGURL = h.Title, h.Description, h.Canonical
	h.Body = render(fxFsTpl, v)
	if h.Robots == "" {
		crumbs := []fsLink{{Text: p.fxText("title"), Href: p.local("/rates")}}
		page := map[string]any{"@type": "WebPage", "name": h.Title, "url": h.Canonical, "description": h.Description, "inLanguage": hreflang(p.lang)}
		h.JSONLD = p.fxLD(crumbs, page)
	}
	return h, nil
}

// fxPairPath is a pair's address: /rates/cny-php.
func fxPairPath(base, quote string) string {
	return "/rates/" + strings.ToLower(base) + "-" + strings.ToLower(quote)
}

// fxPair is a pair's page: today's number, the last 30 trading days, the
// common amounts and the source (§14).
func (p *page) fxPair(b, q string) (*PageHead, error) {
	a, ctx := p.a, p.ctx
	if b != strings.ToLower(b) || q != strings.ToLower(q) {
		return redirect(p.local(fxPairPath(b, q))), nil
	}
	base, quote := strings.ToUpper(b), strings.ToUpper(q)
	if base == quote {
		return gonePage(http.StatusNotFound), nil
	}
	month, err := a.FxHistoryOf(ctx, base, quote, "1m", p.lang)
	if err == ErrNotFound {
		return gonePage(http.StatusNotFound), nil
	}
	if err != nil {
		return nil, err
	}
	indexed, err := a.fxIndexedPairs(ctx)
	if err != nil {
		return nil, err
	}
	countries, listed := indexed[base+"-"+quote]
	path := fxPairPath(base, quote)
	h := p.fxHead(path, indexLangs(countries, nil), listed && !month.NoData)
	names := []string{"base", fxName(base, p.lang), "quote", fxName(quote, p.lang)}
	h1 := p.fxText("pair_h1", names...)
	crumbs := []fsLink{{Text: p.fxText("title"), Href: p.local("/rates")}, {Text: h1, Href: p.local(path)}}
	v := p.fxView(h1)
	v.Crumbs = crumbs[:1]
	p.fxPushed(&v, month.Pushed, base, quote)
	brand := p.t("sys.seo.brand")
	code := base + "/" + quote
	if month.NoData || month.Row == nil {
		v.Lines = []string{p.fxText("no_data")}
		h.Title = h1 + "（" + code + "） - " + brand
		h.Description = seoClip(p.fxText("no_data"), p.lang)
		h.OGTitle, h.OGDescription, h.OGURL = h.Title, h.Description, h.Canonical
		h.Body = render(fxFsTpl, v)
		return h, nil
	}
	r := month.Row
	u := max(r.Unit, 1)
	line := fxLine(r, p.lang)
	v.Big = line
	v.Lines = append(v.Lines, p.fxText("source_day", "day", r.Day))
	if r.Stale {
		v.Lines = append(v.Lines, p.fxText("stale", "day", r.Day))
	}
	for _, c := range []string{base, quote} {
		// what one really gets may be far off it (HL37)
		if n := month.Notes[c]; n != "" {
			v.Lines = append(v.Lines, n)
		}
	}
	st := month.Stats
	num := func(x float64) string { return fxSig(x*float64(u), 5, p.lang) }
	if st.Hi > 0 {
		v.Lines = append(v.Lines, p.fxText("hi")+" "+num(st.Hi)+" · "+p.fxText("lo")+" "+num(st.Lo)+" · "+p.fxText("avg")+" "+num(st.Avg))
	}
	// the last 30 trading days, the newest first
	three, err := a.FxHistoryOf(ctx, base, quote, "3m", p.lang)
	if err != nil {
		return nil, err
	}
	pts := three.Points
	if len(pts) > fxTablePoints {
		pts = pts[len(pts)-fxTablePoints:]
	}
	days := fxFsTable{Caption: p.fxText("days", "n", strconv.Itoa(len(pts))), Head: []string{p.fxText("col_day"), fxUnitText(u, p.lang) + " " + code}}
	for i := len(pts) - 1; i >= 0; i-- {
		days.Rows = append(days.Rows, []string{pts[i].Day, num(pts[i].V)})
	}
	if len(days.Rows) > 0 {
		v.Tables = append(v.Tables, days)
	}
	// the common amounts both ways (HL26)
	list, err := a.FxCurrencyList(ctx, p.lang)
	if err != nil {
		return nil, err
	}
	cur := map[string]FxCurrency{}
	for _, c := range list {
		cur[c.Code] = c
	}
	amounts := func(from, to string, xs []float64, rate float64) {
		t := fxFsTable{Caption: p.fxText("amounts"), Head: []string{fxName(from, p.lang) + " " + from, fxName(to, p.lang) + " " + to}}
		digits := 2
		if c, ok := cur[to]; ok {
			digits = c.Digits
		}
		for _, x := range xs {
			_, frac, _ := strings.Cut(strconv.FormatFloat(x, 'f', -1, 64), ".")
			t.Rows = append(t.Rows, []string{fxNum(x, min(len(frac), 6), p.lang), fxNum(x*rate, digits, p.lang)})
		}
		if len(t.Rows) > 0 {
			v.Tables = append(v.Tables, t)
		}
	}
	amounts(base, quote, cur[base].Out, r.V)
	amounts(quote, base, cur[quote].In, 1/r.V)
	// the pair the other way, and the local money's other pairs
	more := fxFsGroup{Title: p.fxText("more"), Links: []fsLink{{Text: p.fxText("swap") + fxColon(p.lang) + fxName(quote, p.lang) + " / " + fxName(base, p.lang),
		Href: p.local(fxPairPath(quote, base))}}}
	local := quote
	if fx.IsMajor(quote) && !fx.IsMajor(base) {
		local = base
	}
	for _, m := range fx.Majors {
		k := m + "-" + local
		if m == local || m == base && local == quote || m == quote && local == base {
			continue
		}
		if _, ok := indexed[k]; ok {
			more.Links = append(more.Links, fsLink{Text: fxName(m, p.lang) + " / " + fxName(local, p.lang), Href: p.local(fxPairPath(m, local))})
		}
	}
	v.Groups = append(v.Groups, more)
	h.Title = p.fxText("pair_t", append(names, "pair", code, "v", fxSig(r.V*float64(u), 5, p.lang))...) + " - " + brand
	pairD := "pair_d"
	if len(month.Pushed) > 0 {
		pairD = "pair_d_pushed"
	}
	desc := p.fxText(pairD, "line", line, "hi", num(st.Hi), "lo", num(st.Lo), "day", r.Day)
	h.Description = seoClip(desc, p.lang)
	h.OGTitle, h.OGDescription, h.OGURL = h.Title, h.Description, h.Canonical
	h.Body = render(fxFsTpl, v)
	if h.Robots == "" {
		spec := map[string]any{"@type": "ExchangeRateSpecification", "name": h1, "url": h.Canonical, "currency": base,
			"currentExchangeRate": map[string]any{"@type": "UnitPriceSpecification", "price": fxRound(r.V*float64(u), 6),
				"priceCurrency": quote, "referenceQuantity": map[string]any{"@type": "QuantitativeValue", "value": u, "unitText": base},
				"validFrom": r.Day}}
		h.JSONLD = p.fxLD(crumbs, spec)
	}
	return h, nil
}

// fxAbout is /rates/about (HL35), with its questions as FAQPage.
func (p *page) fxAbout() (*PageHead, error) {
	langs, err := p.a.fxPageLangs(p.ctx)
	if err != nil {
		return nil, err
	}
	h := p.fxHead("/rates/about", langs, true)
	h1 := p.fxText("about_t")
	v := p.fxView(h1)
	crumbs := []fsLink{{Text: p.fxText("title"), Href: p.local("/rates")}, {Text: h1, Href: p.local("/rates/about")}}
	v.Crumbs = crumbs[:1]
	var qs []any
	for _, k := range fxAboutParts {
		part := fxFsPart{Title: p.fxText("ab." + k + "_t"), Text: p.fxText("ab." + k)}
		v.Parts = append(v.Parts, part)
		qs = append(qs, map[string]any{"@type": "Question", "name": part.Title,
			"acceptedAnswer": map[string]any{"@type": "Answer", "text": part.Text}})
	}
	h.Title = h1 + " - " + p.t("sys.seo.brand")
	h.Description = seoClip(v.Parts[0].Text, p.lang)
	h.OGTitle, h.OGDescription, h.OGURL = h.Title, h.Description, h.Canonical
	h.Body = render(fxFsTpl, v)
	if h.Robots == "" {
		h.JSONLD = p.fxLD(crumbs, map[string]any{"@type": "FAQPage", "url": h.Canonical, "mainEntity": qs})
	}
	return h, nil
}

// ---- the sitemap ----

// fxSitemapURLs are /rates, /rates/about and the pairs search engines are
// given, each in its languages; they change with the last day's numbers.
func (a *App) fxSitemapURLs(ctx context.Context, origin string) ([]smURL, error) {
	var last *time.Time
	if err := a.DB.QueryRow(ctx, `SELECT max(day)::timestamptz FROM fx_rates WHERE src='blend'`).Scan(&last); err != nil {
		return nil, err
	}
	langs, err := a.fxPageLangs(ctx)
	if err != nil {
		return nil, err
	}
	indexed, err := a.fxIndexedPairs(ctx)
	if err != nil {
		return nil, err
	}
	home, about := origin+"/rates", origin+"/rates/about"
	urls := []smURL{{Loc: home, LastMod: last, Alts: alternates(home, langs)}, {Loc: about, Alts: alternates(about, langs)}}
	keys := make([]string, 0, len(indexed))
	for k := range indexed {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	// a money without a price for 15 days: its pairs' pages say noindex, and
	// are not given either (review bea0966 B53-13)
	priced := map[string]bool{}
	curs, err := a.FxCurrencyList(ctx, "en")
	if err != nil {
		return nil, err
	}
	for _, c := range curs {
		priced[c.Code] = true
	}
	for _, k := range keys {
		base, quote, _ := strings.Cut(k, "-")
		if !priced[base] || !priced[quote] {
			continue
		}
		u := origin + fxPairPath(base, quote)
		urls = append(urls, smURL{Loc: u, LastMod: last, Alts: alternates(u, indexLangs(indexed[k], nil))})
	}
	return urls, nil
}

// fxSitemapPath is the rates' sitemap in the index.
const fxSitemapPath = "/sitemap-rates.xml"
