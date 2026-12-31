package app

import (
	"context"
	"encoding/xml"
	"fmt"
	"html/template"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// 新闻的搜索引擎 (docs/NEWS_DESIGN.md §7): the channel, a news, an editor's
// page, "关于" and "编辑方针" in plain HTML with their heads (NewsArticle,
// Open Graph article, max-image-preview:large); 410 for a news taken down;
// the news sitemap of the last two days, the monthly archive and the pages;
// IndexNow for what went out, changed or was taken down (seo_notify.go).
// The second batch adds the countries', sections' and cities' pages and the
// Traditional Chinese ones (hreflang).

var newsPagePath = regexp.MustCompile(`^/news(?:/([0-9]+)|/author/([a-z0-9-]+)|/(about|policy)|/topic/([a-z0-9-]+)|/(china|world|[a-z]{2})(?:/([a-z0-9-]+))?)?/?$`)

// newsListMin: a list with fewer news than this is read, not listed (§6.6, §7.1)
const newsListMin = 3

// newsIndexMin: a brief shorter than this is read, not listed (§4.1).
const newsIndexMin = 80

// newsListed says search engines are given a news: a report, or a brief
// that says enough.
func newsListed(kind string, body []NewsBlock) bool {
	return kind == "report" || kind == "brief" && newsTextRunes(body) >= newsIndexMin
}

// newsZone is the clock a news's times are shown in: its country's, else Manila's.
func newsZone(country string) *time.Location {
	if country != "" {
		if loc, err := time.LoadLocation(TimezoneOf(country, 0, 0)); err == nil {
			return loc
		}
	}
	loc, err := time.LoadLocation("Asia/Manila")
	if err != nil {
		return time.UTC
	}
	return loc
}

// newsLangCode is the language a news sitemap names (§7.4).
func newsLangCode(lang string) string {
	switch lang {
	case "zh":
		return "zh-cn"
	case "zh-Hant":
		return "zh-tw"
	}
	return lang
}

// ---- the first screens ----

type fsNewsItem struct {
	Title, Href, Line, Dek, Img string
}

type fsNewsList struct {
	Crumbs     []fsLink
	H1, Intro  string
	Items      []fsNewsItem
	None       string
	Prev, Next *fsLink
	Foot       []fsLink
}

type fsNewsBlock struct {
	T, X, By, URL, Credit string
	W, H                  int
	Items                 []string
	Head                  []string
	Rows                  [][]string
	Store                 *fsLink
}

type fsNewsSource struct {
	Name, Title, Lang string
	Href              string
}

type fsNews struct {
	Crumbs      []fsLink
	Section     string
	Alert       bool
	Title, Dek  string
	Author      fsLink
	Desk        string
	At, AtISO   string
	Updated     string
	UpdatedISO  string
	Cover       string
	CoverW      int
	CoverH      int
	Credit      string
	Blocks      []fsNewsBlock
	ImpactLabel string
	Impact      []string
	SourceLabel string
	Sources     []fsNewsSource
	FixLabel    string
	Fixes       []string
	Note        string
	Counts      string
	MoreLabel   string
	More        []fsLink
	Foot        []fsLink
	// a licensed copy's source, a link's original (§5.3, §4.1)
	Repost   string
	Original *fsLink
}

type fsNewsPage struct {
	Crumbs []fsLink
	H1     string
	Lines  []string
	Items  []fsNewsItem
	Foot   []fsLink
}

var fsNewsListTpl = fsTemplate("news-list", fsCrumbs+`
<main class="fs">
{{template "crumbs" .Crumbs}}
<h1>{{.H1}}</h1>
<p class="fs-text">{{.Intro}}</p>
{{if .Items}}<ul class="fs-cards">{{range $i, $x := .Items}}<li>{{if .Img}}<img src="{{.Img}}"{{with small .Img}} srcset="{{.}}" sizes="112px"{{end}} alt="" width="96" height="54"{{if gt $i 3}} loading="lazy"{{end}}>{{end}}
<a href="{{.Href}}"><h2>{{.Title}}</h2></a><p>{{.Line}}</p>{{if .Dek}}<p>{{.Dek}}</p>{{end}}</li>{{end}}</ul>{{end}}
{{if .None}}<p class="fs-text">{{.None}}</p>{{end}}
{{if or .Prev .Next}}<nav class="fs-pager">{{with .Prev}}<a href="{{.Href}}" rel="prev">{{.Text}}</a>{{end}}{{with .Next}}<a href="{{.Href}}" rel="next">{{.Text}}</a>{{end}}</nav>{{end}}
<p class="fs-sub">{{range $i, $l := .Foot}}{{if $i}} · {{end}}<a href="{{$l.Href}}">{{$l.Text}}</a>{{end}}</p>
</main>`)

var fsNewsTpl = fsTemplate("news", fsCrumbs+`
<main class="fs">
{{template "crumbs" .Crumbs}}
<p class="fs-sub">{{.Section}}</p>
{{if .Repost}}<p class="fs-sub">{{.Repost}}{{with .Original}} · <a href="{{.Href}}" target="_blank" rel="noopener">{{.Text}}</a>{{end}}</p>{{end}}
<h1>{{.Title}}</h1>
{{if .Dek}}<p class="fs-text">{{.Dek}}</p>{{end}}
{{if and .Original (not .Repost)}}<p class="fs-text"><a href="{{.Original.Href}}" target="_blank" rel="noopener">{{.Original.Text}}</a></p>{{end}}
<p class="fs-sub">{{.Desk}}{{if .Author.Text}} · {{if .Author.Href}}<a href="{{.Author.Href}}" rel="author">{{.Author.Text}}</a>{{else}}{{.Author.Text}}{{end}}{{end}}
 · <time datetime="{{.AtISO}}">{{.At}}</time>{{if .Updated}} · <time datetime="{{.UpdatedISO}}">{{.Updated}}</time>{{end}}</p>
{{if .Cover}}<figure><img class="fs-hero" src="{{.Cover}}" alt="" width="{{.CoverW}}" height="{{.CoverH}}" fetchpriority="high">{{if .Credit}}<figcaption class="fs-sub">{{.Credit}}</figcaption>{{end}}</figure>{{end}}
<article>{{range .Blocks}}{{if eq .T "p"}}<p class="fs-text">{{.X}}</p>{{else if eq .T "h"}}<h2>{{.X}}</h2>{{else if eq .T "ul"}}<ul class="fs-facts">{{range .Items}}<li>{{.}}</li>{{end}}</ul>{{else if eq .T "quote"}}<blockquote class="fs-text">“{{.X}}”{{if .By}}<cite> — {{.By}}</cite>{{end}}</blockquote>{{else if eq .T "img"}}<figure><img class="fs-pic" src="{{.URL}}" alt="{{.X}}"{{if .W}} width="{{.W}}" height="{{.H}}"{{end}} loading="lazy">{{if or .X .Credit}}<figcaption class="fs-sub">{{.X}}{{if and .X .Credit}} · {{end}}{{.Credit}}</figcaption>{{end}}</figure>{{else if eq .T "table"}}<table class="fs-table">{{if .X}}<caption>{{.X}}</caption>{{end}}<thead><tr>{{range .Head}}<th>{{.}}</th>{{end}}</tr></thead><tbody>{{range .Rows}}<tr>{{range .}}<td>{{.}}</td>{{end}}</tr>{{end}}</tbody></table>{{else if eq .T "bars"}}<table class="fs-table">{{if .X}}<caption>{{.X}}</caption>{{end}}<tbody>{{range .Rows}}<tr><td>{{index . 0}}</td><td>{{index . 1}}%</td></tr>{{end}}</tbody></table>{{else if .Store}}<p class="fs-sub"><a href="{{.Store.Href}}">{{.Store.Text}}</a></p>{{end}}{{end}}</article>
{{if .Impact}}<section><h2>{{.ImpactLabel}}</h2><ul class="fs-facts">{{range .Impact}}<li>{{.}}</li>{{end}}</ul></section>{{end}}
{{if .Sources}}<section><h2>{{.SourceLabel}}</h2><ul class="fs-links">{{range .Sources}}<li>{{.Name}}{{if .Title}}：{{end}}{{if .Href}}<a href="{{.Href}}" target="_blank" rel="noopener">{{if .Title}}{{.Title}}{{else}}{{.Href}}{{end}}</a>{{else}}{{.Title}}{{end}}{{if .Lang}} ({{.Lang}}){{end}}</li>{{end}}</ul></section>{{end}}
{{if .Fixes}}<section id="corrections"><h2>{{.FixLabel}}</h2><ul class="fs-facts">{{range .Fixes}}<li>{{.}}</li>{{end}}</ul></section>{{end}}
<p class="fs-sub">{{.Note}}</p>
<p class="fs-sub">{{.Counts}}</p>
{{if .More}}<section><h2>{{.MoreLabel}}</h2><ul class="fs-links">{{range .More}}<li><a href="{{.Href}}">{{.Text}}</a></li>{{end}}</ul></section>{{end}}
<p class="fs-sub">{{range $i, $l := .Foot}}{{if $i}} · {{end}}<a href="{{$l.Href}}">{{$l.Text}}</a>{{end}}</p>
</main>`)

var fsNewsPageTpl = fsTemplate("news-page", fsCrumbs+`
<main class="fs">
{{template "crumbs" .Crumbs}}
<h1>{{.H1}}</h1>
{{range .Lines}}<p class="fs-text">{{.}}</p>{{end}}
{{if .Items}}<ul class="fs-cards">{{range .Items}}<li><a href="{{.Href}}"><h2>{{.Title}}</h2></a><p>{{.Line}}</p></li>{{end}}</ul>{{end}}
<p class="fs-sub">{{range $i, $l := .Foot}}{{if $i}} · {{end}}<a href="{{$l.Href}}">{{$l.Text}}</a>{{end}}</p>
</main>`)

// ensure html/template is used for the template.URL type of links
var _ template.URL

// news answers the news's public pages.
func (p *page) news(m []string) (*PageHead, error) {
	if p.site.OwnSite() {
		// the news are the mall's
		return redirect(p.local("/")), nil
	}
	switch {
	case m[1] != "":
		id, _ := strconv.ParseInt(m[1], 10, 64)
		return p.newsArticle(id)
	case m[2] != "":
		return p.newsAuthor(m[2])
	case m[3] != "":
		return p.newsAbout(m[3])
	case m[4] != "":
		return p.newsList("", "", m[4])
	case m[5] != "":
		return p.newsList(m[5], m[6], "")
	}
	return p.newsHome()
}

func (p *page) newsFoot() []fsLink {
	return []fsLink{{Text: p.t("sys.seo.nw.policy_link"), Href: p.local("/news/policy")}, {Text: p.t("sys.seo.nw.about_link"), Href: p.local("/news/about")}}
}

func (p *page) newsBrand() string { return p.t("sys.seo.nw.brand") }

// newsHead is the head every news page shares; canonical is in Chinese,
// the language the news are written in (§7.1).
func (p *page) newsHead(path string) *PageHead {
	mall := p.a.mallOrigin(p.reqOrigin)
	h := &PageHead{Status: http.StatusOK, Canonical: langURL(mall+path, p.newsCanonLang("zh")), Lang: p.lang, Alternates: newsAlternates(mall + path)}
	if p.urlLang != "" && p.urlLang != "zh" && p.urlLang != "zh-Hant" {
		// the pages in another language than the news's own are read, not listed
		h.Robots = robotsNoIndex
	}
	h.SiteName = p.newsBrand()
	return h
}

// newsCanonLang is the language a news page is listed in: Traditional
// Chinese when the address asks for it and the news is in Chinese (§5.8).
func (p *page) newsCanonLang(own string) string {
	if own == "zh" && p.urlLang == "zh-Hant" {
		return "zh-Hant"
	}
	return own
}

// newsAlternates are a page of the news in Simplified and Traditional
// Chinese; the Simplified is for everyone else (§7.1).
func newsAlternates(base string) []PageAlt {
	return []PageAlt{{Lang: hreflang("zh"), URL: langURL(base, "zh")}, {Lang: "zh-Hant", URL: langURL(base, "zh-Hant")},
		{Lang: "x-default", URL: langURL(base, "zh")}}
}

func (p *page) newsItem(c NewsCard) fsNewsItem {
	at := c.At.In(newsZone(c.Country)).Format("2006-01-02 15:04")
	place := c.City
	if place == "" && c.Country != "" {
		place = countryName(c.Country, p.lang)
	}
	title := c.Title
	if c.Unconfirmed {
		title += p.t("sys.seo.nw.unconfirmed")
	}
	return fsNewsItem{Title: title, Href: p.local(fmt.Sprintf("/news/%d", c.ID)), Line: strings.Join(nonEmpty(c.Section, place, at), " · "),
		Dek: c.Dek, Img: p.abs(c.Pic)}
}

// newsHome is the channel's first screen: the latest news, 30 a page, with real links (§7.2).
func (p *page) newsHome() (*PageHead, error) {
	a, ctx := p.a, p.ctx
	q := p.u.Query()
	n, _ := strconv.Atoi(q.Get("page"))
	if n < 1 {
		n = 1
	}
	if n > 50 {
		return gonePage(http.StatusNotFound), nil
	}
	h := p.newsHead("/news")
	if n > 1 {
		h.Canonical += "?page=" + strconv.Itoa(n)
	}
	for k := range q {
		if k != "page" {
			// a search, a sort: read, not listed (§7.1)
			h.Robots = robotsNoIndexFollow
		}
	}
	const size = 30
	rows, err := a.DB.Query(ctx, `SELECT `+newsCardCols+newsCardFrom+` WHERE n.status = 'published' AND s.active
		ORDER BY n.published_at DESC, n.id DESC LIMIT $1 OFFSET $2`, size+1, (n-1)*size)
	if err != nil {
		return nil, err
	}
	list, err := a.scanNewsCards(ctx, rows, p.lang)
	if err != nil {
		return nil, err
	}
	more := len(list) > size
	if more {
		list = list[:size]
	}
	if len(list) == 0 && h.Robots == "" {
		h.Robots = robotsNoIndexFollow
	}
	brand := p.newsBrand()
	h1 := p.t("sys.seo.nw.h1")
	h.Title = h1
	if !strings.Contains(h1, brand) {
		h.Title = h1 + " - " + brand
	}
	if n > 1 {
		h.Title = p.t("sys.seo.page_n", "n", strconv.Itoa(n)) + " - " + h.Title
	}
	h.Description = seoClip(p.t("sys.seo.nw.desc"), p.lang)
	h.OGTitle, h.OGDescription, h.OGURL = h.Title, h.Description, h.Canonical
	v := fsNewsList{Crumbs: []fsLink{{Text: p.t("sys.seo.ot.t.mall"), Href: p.local("/")}, {Text: brand, Href: p.local("/news")}},
		H1: h1, Intro: h.Description, Foot: p.newsFoot()}
	for _, c := range list {
		v.Items = append(v.Items, p.newsItem(c))
	}
	if len(v.Items) == 0 {
		v.None = p.t("sys.seo.nw.none")
	}
	if n > 1 {
		href := p.local("/news")
		if n > 2 {
			href += "?page=" + strconv.Itoa(n-1)
		}
		v.Prev = &fsLink{Text: p.t("sys.seo.prev"), Href: href}
	}
	if more {
		v.Next = &fsLink{Text: p.t("sys.seo.next"), Href: p.local("/news") + "?page=" + strconv.Itoa(n+1)}
	}
	h.Body = render(fsNewsListTpl, v)
	var items []any
	for i, c := range list {
		items = append(items, map[string]any{"@type": "ListItem", "position": i + 1, "url": langURL(a.mallOrigin(p.reqOrigin)+fmt.Sprintf("/news/%d", c.ID), p.newsCanonLang("zh"))})
	}
	if h.Robots == "" {
		h.JSONLD = []any{
			map[string]any{"@context": "https://schema.org", "@type": "CollectionPage", "name": h1, "url": h.Canonical,
				"mainEntity": map[string]any{"@type": "ItemList", "itemListElement": items}},
			breadcrumbs([]fsLink{{Text: p.t("sys.seo.ot.t.mall"), Href: a.mallOrigin(p.reqOrigin) + "/"}, {Text: brand, Href: h.Canonical}}),
		}
	}
	return h, nil
}

// newsPublisherLD is the publication (§7.3).
func (p *page) newsPublisherLD() map[string]any {
	mall := p.a.mallOrigin(p.reqOrigin)
	return map[string]any{"@type": "NewsMediaOrganization", "name": newsPublisher, "alternateName": newsPublisherEn,
		"url": mall + "/zh/news", "logo": map[string]any{"@type": "ImageObject", "url": mall + "/icons/hippo-512.png", "width": 512, "height": 512},
		"publishingPrinciples": mall + "/zh/news/policy", "correctionsPolicy": mall + "/zh/news/policy#corrections",
		// the news is the platform's (docs/GEO_DESIGN.md §11.2)
		"parentOrganization": map[string]any{"@id": p.platformOrgID()}}
}

// newsArticle is a news's page (§7.2, §7.3): its whole text, its sources,
// its corrections; 410 once taken down; the comments are not in it.
func (p *page) newsArticle(id int64) (*PageHead, error) {
	a, ctx := p.a, p.ctx
	n, err := loadNews(ctx, a.DB, id, false)
	switch {
	case err == errNewsNotFound:
		return gonePage(http.StatusNotFound), nil
	case err != nil:
		return nil, err
	case n.Status == "removed":
		return gonePage(http.StatusGone), nil
	case n.Status != "published":
		return gonePage(http.StatusNotFound), nil
	}
	v, err := a.newsView(ctx, NewsViewer{Lang: p.lang}, n)
	if err != nil {
		return nil, err
	}
	mall := a.mallOrigin(p.reqOrigin)
	h := p.newsHead(fmt.Sprintf("/news/%d", id))
	canon := p.newsCanonLang(n.Lang)
	h.Canonical = langURL(mall+fmt.Sprintf("/news/%d", id), canon)
	if n.Lang != "zh" {
		h.Alternates = nil
	}
	if p.urlLang != "" && p.urlLang != canon {
		h.Robots = robotsNoIndex
	}
	listed := newsListed(n.Kind, n.Body)
	if n.Kind == "repost" {
		// a licensed copy is the original's: listed only when the licence says we may (§4.1)
		lic, err := newsLicOf(ctx, a.DB, n.LicenseID)
		if err != nil {
			return nil, err
		}
		listed = lic != nil && lic.MayIndex && newsTextRunes(n.Body) >= newsIndexMin
	}
	if !listed {
		h.Robots = robotsNoIndex
	}
	brand := p.newsBrand()
	title := v.Title
	if v.Unconfirmed {
		title += p.t("sys.seo.nw.unconfirmed")
	}
	h.Title = title + " - " + brand
	text := oneLine(newsPlain(v.Body, false))
	h.Description = seoClip(firstOf(v.Dek, text), p.lang)
	h.OGTitle, h.OGDescription, h.OGURL, h.OGType = title, h.Description, h.Canonical, "article"
	h.LargeImages = true
	if v.Cover != nil {
		h.OGImage = p.abs(v.Cover.URL)
		h.Preload = h.OGImage
	}
	zone := newsZone(n.Country)
	h.Article = &OGArticle{Published: v.PublishedAt, Section: v.Section.Name}
	modified := v.PublishedAt
	if v.ModifiedAt != nil {
		modified = *v.ModifiedAt
		h.Article.Modified = v.ModifiedAt
	}
	place := v.City
	if place == "" && v.Country != "" {
		place = countryName(v.Country, p.lang)
	}
	fs := fsNews{Crumbs: []fsLink{{Text: brand, Href: p.local("/news")}}, Section: strings.Join(nonEmpty(v.Section.Name, place), " · "),
		Alert: v.Section.Alert, Title: title, Dek: v.Dek, Desk: p.t("sys.seo.nw.desk"),
		At: v.PublishedAt.In(zone).Format("2006-01-02 15:04"), AtISO: v.PublishedAt.In(zone).Format(time.RFC3339),
		ImpactLabel: p.t("sys.seo.nw.impact"), Impact: v.Impact, SourceLabel: p.t("sys.seo.nw.sources"), FixLabel: p.t("sys.seo.nw.corrections"),
		Counts:    strings.Join([]string{p.t("sys.seo.nw.useful", "n", strconv.Itoa(v.Likes)), p.t("sys.seo.ps.comments", "n", strconv.Itoa(v.Comments))}, " · "),
		MoreLabel: p.t("sys.seo.nw.related"), Foot: p.newsFoot()}
	switch {
	case v.Repost != nil:
		fs.Repost = p.t("sys.seo.nw.repost", "source", v.Repost.Name)
		if v.Repost.URL != "" {
			fs.Original = &fsLink{Text: p.t("sys.seo.nw.original"), Href: v.Repost.URL}
		}
	case v.LinkURL != "":
		fs.Original = &fsLink{Text: p.t("sys.seo.nw.original"), Href: v.LinkURL}
	}
	if v.Author.Name != newsDeskName {
		fs.Author = fsLink{Text: v.Author.Name}
		if v.Author.Slug != "" {
			fs.Author.Href = p.local("/news/author/" + v.Author.Slug)
		}
	}
	if v.ModifiedAt != nil {
		fs.Updated = p.t("sys.seo.nw.updated", "time", v.ModifiedAt.In(zone).Format("2006-01-02 15:04"))
		fs.UpdatedISO = v.ModifiedAt.In(zone).Format(time.RFC3339)
	}
	if v.Cover != nil {
		fs.Cover, fs.CoverW, fs.CoverH = p.abs(v.Cover.URL), v.Cover.W, v.Cover.H
		if fs.CoverW == 0 {
			fs.CoverW, fs.CoverH = 1200, 675
		}
		credit := v.Cover.Credit
		if credit == "" && (v.Cover.CreditKind == "own" || v.Cover.CreditKind == "title") {
			credit = brand
		}
		if credit != "" {
			fs.Credit = p.t("sys.seo.nw.photo", "credit", credit)
		}
	}
	var images []string
	if fs.Cover != "" {
		images = append(images, fs.Cover)
	}
	for _, b := range v.Body {
		x := fsNewsBlock{T: b.T, X: b.X, By: b.By, Items: b.Items, W: b.W, H: b.H, Head: b.Head, Rows: b.Rows}
		switch b.T {
		case "img":
			x.URL = p.abs(b.URL)
			if b.Credit != "" {
				x.Credit = p.t("sys.seo.nw.photo", "credit", b.Credit)
			}
			images = append(images, x.URL)
		case "store":
			if b.Store == nil || b.Store.Slug == "" {
				continue
			}
			x.Store = &fsLink{Text: b.Store.Name, Href: p.local("/s/" + b.Store.Slug)}
		}
		fs.Blocks = append(fs.Blocks, x)
	}
	var basedOn []string
	for _, s := range v.Sources {
		fs.Sources = append(fs.Sources, fsNewsSource{Name: s.Name, Title: s.Title, Href: s.URL, Lang: newsSourceLang(s.Lang, n.Lang)})
		if s.URL != "" {
			basedOn = append(basedOn, s.URL)
		}
	}
	for _, c := range v.Corrections {
		fs.Fixes = append(fs.Fixes, c.At.In(zone).Format("2006-01-02 15:04")+" "+c.Note)
	}
	fs.Note = p.t("sys.seo.nw.note")
	if v.UsedAI {
		fs.Note = p.t("sys.seo.nw.note_ai")
	}
	for _, r := range v.Related {
		fs.More = append(fs.More, fsLink{Text: r.Title, Href: p.local(fmt.Sprintf("/news/%d", r.ID))})
	}
	h.Body = render(fsNewsTpl, fs)
	if h.Robots == "" {
		ld := map[string]any{"@context": "https://schema.org", "@type": "NewsArticle", "mainEntityOfPage": h.Canonical,
			"headline": title, "description": h.Description, "datePublished": v.PublishedAt.In(zone).Format(time.RFC3339),
			"dateModified": modified.In(zone).Format(time.RFC3339), "articleSection": v.Section.Name, "inLanguage": hreflang(canon),
			"publisher": p.newsPublisherLD(), "isAccessibleForFree": true,
			"interactionStatistic": []any{map[string]any{"@type": "InteractionCounter", "interactionType": "https://schema.org/CommentAction",
				"userInteractionCount": v.Comments}}}
		if len(images) > 0 {
			ld["image"] = images
		}
		author := map[string]any{"@type": "Organization", "name": firstOf(v.Author.Name, newsDeskName), "url": mall + "/zh/news/about"}
		if v.Author.Slug != "" && v.Author.Name != newsDeskName {
			author = map[string]any{"@type": "Person", "name": v.Author.Name, "url": mall + "/zh/news/author/" + v.Author.Slug}
		}
		ld["author"] = []any{author}
		if len(basedOn) > 0 {
			ld["isBasedOn"] = basedOn
		}
		h.JSONLD = []any{ld, breadcrumbs([]fsLink{{Text: brand, Href: mall + "/zh/news"}, {Text: title, Href: h.Canonical}})}
	}
	return h, nil
}

// newsSourceLang is a source's language as the page names it, when it is
// not the news's own (§5.3: "外文来源后面标语言").
func newsSourceLang(l, own string) string {
	if l == "" || l == own || (strings.HasPrefix(l, "zh") && strings.HasPrefix(own, "zh")) {
		return ""
	}
	return strings.ToUpper(l)
}

// newsAuthor is an editor's page (§7.6): who they are and what they wrote.
func (p *page) newsAuthor(slug string) (*PageHead, error) {
	a, ctx := p.a, p.ctx
	ap, err := a.NewsAuthor(ctx, slug, p.lang, 0)
	if err != nil {
		if e, ok := err.(*Error); ok && e.Status == http.StatusNotFound {
			return gonePage(http.StatusNotFound), nil
		}
		return nil, err
	}
	mall := a.mallOrigin(p.reqOrigin)
	h := p.newsHead("/news/author/" + slug)
	brand := p.newsBrand()
	h.Title = p.t("sys.seo.nw.author_title", "name", ap.Author.Name)
	h.Description = seoClip(firstOf(ap.Author.Bio, p.t("sys.seo.nw.author_intro", "name", ap.Author.Name)), p.lang)
	h.OGTitle, h.OGDescription, h.OGURL, h.OGImage = h.Title, h.Description, h.Canonical, p.abs(ap.Author.Avatar)
	v := fsNewsPage{Crumbs: []fsLink{{Text: brand, Href: p.local("/news")}}, H1: ap.Author.Name, Foot: p.newsFoot()}
	v.Lines = nonEmpty(ap.Author.Bio)
	for _, c := range ap.Items {
		it := p.newsItem(c)
		v.Items = append(v.Items, it)
	}
	h.Body = render(fsNewsPageTpl, v)
	if len(ap.Items) == 0 {
		h.Robots = robotsNoIndexFollow
	}
	if h.Robots == "" {
		person := map[string]any{"@type": "Person", "name": ap.Author.Name, "url": mall + "/zh/news/author/" + slug,
			"worksFor": map[string]any{"@type": "NewsMediaOrganization", "name": newsPublisher}}
		if ap.Author.Bio != "" {
			person["description"] = ap.Author.Bio
		}
		if ap.Author.Avatar != "" {
			person["image"] = p.abs(ap.Author.Avatar)
		}
		h.JSONLD = map[string]any{"@context": "https://schema.org", "@type": "ProfilePage", "url": h.Canonical, "mainEntity": person}
	}
	return h, nil
}

// newsAbout is "关于河马新闻" or "编辑方针" (§7.6): what Google News asks
// a publication to say about itself.
func (p *page) newsAbout(which string) (*PageHead, error) {
	h := p.newsHead("/news/" + which)
	brand := p.newsBrand()
	h1 := p.t("sys.seo.nw." + which + "_title")
	h.Title = h1 + " - " + brand
	lines := nonEmpty(strings.Split(p.t("sys.seo.nw."+which+"_body"), "\n")...)
	if len(lines) > 0 {
		h.Description = seoClip(lines[0], p.lang)
	}
	h.OGTitle, h.OGDescription, h.OGURL = h.Title, h.Description, h.Canonical
	h.Body = render(fsNewsPageTpl, fsNewsPage{Crumbs: []fsLink{{Text: brand, Href: p.local("/news")}}, H1: h1, Lines: lines, Foot: p.newsFoot()})
	if which == "about" && h.Robots == "" {
		org := p.newsPublisherLD()
		org["@context"] = "https://schema.org"
		org["description"] = h.Description
		h.JSONLD = org
	}
	return h, nil
}

// ---- the sitemaps (§7.4) ----

// newsSitemapRow is a news as the sitemaps list it.
type newsSitemapRow struct {
	ID          int64
	Lang, Title string
	Kind        string
	Body        []NewsBlock
	Cover       string
	Published   time.Time
	Modified    time.Time
}

func (a *App) newsSitemapRows(ctx context.Context, where string, args ...any) ([]newsSitemapRow, error) {
	rows, err := a.DB.Query(ctx, `SELECT n.id, n.lang, n.title, n.kind, n.body, coalesce(n.cover->>'url', ''), n.published_at,
			coalesce(n.modified_at, n.published_at)
		FROM news_articles n JOIN news_sections s ON s.id = n.section_id
		WHERE n.status = 'published' AND n.kind IN ('report', 'brief') AND s.active AND `+where+` ORDER BY n.published_at DESC LIMIT 50000`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []newsSitemapRow
	for rows.Next() {
		var r newsSitemapRow
		var body []byte
		if err := rows.Scan(&r.ID, &r.Lang, &r.Title, &r.Kind, &body, &r.Cover, &r.Published, &r.Modified); err != nil {
			return nil, err
		}
		_ = unjson(body, &r.Body)
		if newsListed(r.Kind, r.Body) {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

// newsSitemap is the news sitemap: what went out in the last 48 hours (Google News).
func (a *App) newsSitemap(ctx context.Context, origin string) (string, error) {
	list, err := a.newsSitemapRows(ctx, `n.published_at > now() - interval '48 hours'`)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(xml.Header + `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:news="http://www.google.com/schemas/sitemap-news/0.9">` + "\n")
	n := 0
	for _, r := range list {
		// a news in Chinese is listed in Traditional Chinese too (§5.8)
		langs := []string{r.Lang}
		if r.Lang == "zh" {
			langs = append(langs, "zh-Hant")
		}
		for _, l := range langs {
			if n == 1000 {
				break
			}
			n++
			title := r.Title
			if l == "zh-Hant" {
				title = newsHant(title)
			}
			fmt.Fprintf(&b, "<url><loc>%s</loc><news:news><news:publication><news:name>%s</news:name><news:language>%s</news:language></news:publication>"+
				"<news:publication_date>%s</news:publication_date><news:title>%s</news:title></news:news></url>\n",
				xmlText(langURL(origin+fmt.Sprintf("/news/%d", r.ID), l)), xmlText(newsPublisher), newsLangCode(l),
				r.Published.UTC().Format(time.RFC3339), xmlText(title))
		}
	}
	b.WriteString("</urlset>\n")
	return b.String(), nil
}

var newsMonthRe = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}$`)

// newsArchive is one month of the news, with when each last changed and its pictures.
func (a *App) newsArchive(ctx context.Context, origin, month string) (string, bool, error) {
	if !newsMonthRe.MatchString(month) {
		return "", false, nil
	}
	from, err := time.Parse("2006-01", month)
	if err != nil {
		return "", false, nil
	}
	list, err := a.newsSitemapRows(ctx, `n.published_at >= $1 AND n.published_at < $2`, from, from.AddDate(0, 1, 0))
	if err != nil {
		return "", false, err
	}
	var b strings.Builder
	b.WriteString(xml.Header + `<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:image="http://www.google.com/schemas/sitemap-image/1.1">` + "\n")
	for _, r := range list {
		langs := []string{r.Lang}
		if r.Lang == "zh" {
			langs = append(langs, "zh-Hant")
		}
		for _, l := range langs {
			fmt.Fprintf(&b, "<url><loc>%s</loc><lastmod>%s</lastmod>", xmlText(langURL(origin+fmt.Sprintf("/news/%d", r.ID), l)),
				r.Modified.UTC().Format(time.RFC3339))
			if r.Cover != "" {
				img := r.Cover
				if strings.HasPrefix(img, "/") {
					img = origin + img
				}
				fmt.Fprintf(&b, "<image:image><image:loc>%s</image:loc></image:image>", xmlText(img))
			}
			b.WriteString("</url>\n")
		}
	}
	b.WriteString("</urlset>\n")
	return b.String(), true, nil
}

// newsArchiveMonths are the months with news, newest first, for the sitemap index.
func (a *App) newsArchiveMonths(ctx context.Context) ([]string, error) {
	rows, err := a.DB.Query(ctx, `SELECT DISTINCT to_char(date_trunc('month', published_at AT TIME ZONE 'UTC'), 'YYYY-MM') AS m
		FROM news_articles WHERE status = 'published' AND kind IN ('report', 'brief') ORDER BY m DESC LIMIT 240`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// newsPageURLs are the channel, "关于", "编辑方针" and the editors' pages.
func (a *App) newsPageURLs(ctx context.Context, origin string) ([]smURL, error) {
	var last *time.Time
	if err := a.DB.QueryRow(ctx, `SELECT max(published_at) FROM news_articles WHERE status = 'published'`).Scan(&last); err != nil {
		return nil, err
	}
	urls := []smURL{{Loc: origin + "/zh/news", LastMod: last}, {Loc: origin + "/zh/news/about"}, {Loc: origin + "/zh/news/policy"}}
	if last == nil {
		urls = urls[1:]
	}
	rows, err := a.DB.Query(ctx, `SELECT e.slug, max(n.published_at) FROM news_editors e JOIN users u ON u.id = e.user_id
		JOIN news_articles n ON n.author_id = e.user_id AND n.status = 'published'
		WHERE e.active AND u.active GROUP BY e.slug ORDER BY e.slug`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var slug string
		var at time.Time
		if err := rows.Scan(&slug, &at); err != nil {
			return nil, err
		}
		urls = append(urls, smURL{Loc: origin + "/zh/news/author/" + slug, LastMod: &at})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	lists, err := a.newsListURLs(ctx, origin)
	return append(urls, lists...), err
}

// newsSitemaps answers the news's sitemaps; ok is false for another path.
func (a *App) newsSitemaps(ctx context.Context, origin, path, month string) (string, bool, error) {
	switch path {
	case "/sitemap-news.xml":
		doc, err := a.newsSitemap(ctx, origin)
		return doc, err == nil, err
	case "/sitemap-news-archive.xml":
		return a.newsArchive(ctx, origin, month)
	case "/sitemap-news-pages.xml":
		urls, err := a.newsPageURLs(ctx, origin)
		if err != nil {
			return "", false, err
		}
		return urlset(urls), true, nil
	}
	return "", false, nil
}

// newsSitemapPaths are the news's sitemaps in the index.
func (a *App) newsSitemapPaths(ctx context.Context) ([]string, error) {
	months, err := a.newsArchiveMonths(ctx)
	if err != nil {
		return nil, err
	}
	out := []string{"/sitemap-news.xml", "/sitemap-news-pages.xml"}
	for _, m := range months {
		out = append(out, "/sitemap-news-archive.xml?m="+m)
	}
	return out, nil
}

// newsChangedURLs are the news that went out, changed their text or were
// taken down in a stretch of time, for IndexNow (§7.4).
func (a *App) newsChangedURLs(ctx context.Context, mall string, from, to time.Time) ([]string, error) {
	rows, err := a.DB.Query(ctx, `SELECT id, lang FROM news_articles
		WHERE (published_at > $1 AND published_at <= $2) OR (modified_at > $1 AND modified_at <= $2) OR (removed_at > $1 AND removed_at <= $2)
		ORDER BY id`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id int64
		var lang string
		if err := rows.Scan(&id, &lang); err != nil {
			return nil, err
		}
		out = append(out, langURL(mall+fmt.Sprintf("/news/%d", id), lang))
		if lang == "zh" {
			out = append(out, langURL(mall+fmt.Sprintf("/news/%d", id), "zh-Hant"))
		}
	}
	return out, rows.Err()
}

// ---- the lists of a country, a section, a city, a topic (§7.1) ----

// newsList is a list's first screen: its news, 20 a page with real links;
// listed once it has enough (a city: in the last 30 days).
func (p *page) newsList(place, sub, topic string) (*PageHead, error) {
	a, ctx := p.a, p.ctx
	q := p.u.Query()
	n, _ := strconv.Atoi(q.Get("page"))
	if n < 1 {
		n = 1
	}
	if n > 100 {
		return gonePage(http.StatusNotFound), nil
	}
	l, err := a.NewsList(ctx, p.lang, NewsListQuery{Place: place, Sub: sub, Topic: topic, Offset: (n - 1) * newsPageSize})
	if err != nil {
		if e, ok := err.(*Error); ok && e.Status == http.StatusNotFound {
			return gonePage(http.StatusNotFound), nil
		}
		return nil, err
	}
	path := "/news/" + place
	if sub != "" {
		path += "/" + sub
	}
	if topic != "" {
		path = "/news/topic/" + topic
	}
	mall := a.mallOrigin(p.reqOrigin)
	h := p.newsHead(path)
	if n > 1 {
		h.Canonical += "?page=" + strconv.Itoa(n)
	}
	for k := range q {
		if k != "page" {
			h.Robots = robotsNoIndexFollow
		}
	}
	brand := p.newsBrand()
	name := ""
	switch l.Kind {
	case "topic":
		name = l.Topic.Name
	case "global":
		name = l.Section.Name
	case "country":
		name = countryName(l.Country, p.lang)
	case "section":
		name = p.t("sys.seo.nw.place_sec", "place", countryName(l.Country, p.lang), "section", l.Section.Name)
	case "city":
		name = l.City
	}
	h1 := p.t("sys.seo.nw.list_title", "name", name)
	if l.Kind == "topic" {
		h1 = p.t("sys.seo.nw.topic_title", "name", name)
	}
	h.Title = h1 + " - " + brand
	if n > 1 {
		h.Title = p.t("sys.seo.page_n", "n", strconv.Itoa(n)) + " - " + h.Title
	}
	intro := p.t("sys.seo.nw.list_desc", "name", name)
	if l.Topic != nil && l.Topic.Intro != "" {
		intro = l.Topic.Intro
		if p.lang == "zh-Hant" {
			intro = newsHant(intro)
		}
	}
	h.Description = seoClip(intro, p.lang)
	h.OGTitle, h.OGDescription, h.OGURL = h.Title, h.Description, h.Canonical
	if l.Topic != nil && l.Topic.Cover != nil {
		h.OGImage = p.abs(l.Topic.Cover.URL)
	}
	// enough to be worth a search engine's while (§6.6, §7.1)
	enough := len(l.Items) >= newsListMin || n > 1
	if l.Kind == "city" {
		enough = l.Total >= newsListMin
	}
	if l.Kind == "country" {
		enough = len(l.Items) > 0
	}
	// a page past the end is empty: not one for a search engine (review
	// 5b80f72 B26-13)
	if n > 1 && len(l.Items) == 0 {
		enough = false
	}
	if !enough && h.Robots == "" {
		h.Robots = robotsNoIndexFollow
	}
	crumbs := []fsLink{{Text: brand, Href: p.local("/news")}}
	ldCrumbs := []fsLink{{Text: brand, Href: mall + "/zh/news"}}
	if l.Kind == "section" || l.Kind == "city" {
		cn := countryName(l.Country, p.lang)
		crumbs = append(crumbs, fsLink{Text: cn, Href: p.local("/news/" + place)})
		ldCrumbs = append(ldCrumbs, fsLink{Text: cn, Href: langURL(mall+"/news/"+place, p.newsCanonLang("zh"))})
	}
	ldCrumbs = append(ldCrumbs, fsLink{Text: name, Href: h.Canonical})
	v := fsNewsList{Crumbs: crumbs, H1: h1, Intro: h.Description, Foot: p.newsFoot()}
	for _, c := range l.Items {
		v.Items = append(v.Items, p.newsItem(c))
	}
	if len(v.Items) == 0 {
		v.None = p.t("sys.seo.nw.none")
	}
	if n > 1 {
		href := p.local(path)
		if n > 2 {
			href += "?page=" + strconv.Itoa(n-1)
		}
		v.Prev = &fsLink{Text: p.t("sys.seo.prev"), Href: href}
	}
	if l.More {
		v.Next = &fsLink{Text: p.t("sys.seo.next"), Href: p.local(path) + "?page=" + strconv.Itoa(n+1)}
	}
	h.Body = render(fsNewsListTpl, v)
	if h.Robots == "" {
		var items []any
		for i, c := range l.Items {
			items = append(items, map[string]any{"@type": "ListItem", "position": i + 1,
				"url": langURL(mall+fmt.Sprintf("/news/%d", c.ID), p.newsCanonLang("zh"))})
		}
		h.JSONLD = []any{
			map[string]any{"@context": "https://schema.org", "@type": "CollectionPage", "name": h1, "url": h.Canonical, "inLanguage": hreflang(p.newsCanonLang("zh")),
				"mainEntity": map[string]any{"@type": "ItemList", "itemListElement": items}},
			breadcrumbs(ldCrumbs),
		}
	}
	return h, nil
}

// newsListURLs are the lists worth listing (§7.4): the countries with news,
// their sections with three, the cities with three of the last 30 days,
// China, the world and the topics with three; of the countries that show
// news, with the sections shown there, as NewsList (review 5b80f72 B26-19).
func (a *App) newsListURLs(ctx context.Context, origin string) ([]smURL, error) {
	rows, err := a.DB.Query(ctx, `WITH out AS (
			SELECT n.id, n.country, n.scope, n.plaza_id, n.topic_id, s.code, s.scope AS sscope, n.published_at,
				(cardinality(s.countries) = 0 OR n.country = ANY(s.countries)) AS shown
			FROM news_articles n JOIN news_sections s ON s.id = n.section_id WHERE n.status = 'published' AND s.active)
		SELECT '/news/' || lower(o.country), max(o.published_at) FROM out o LEFT JOIN channel_countries c ON c.country_code = o.country
			WHERE o.country <> '' AND coalesce(c.news_on, true) AND o.shown GROUP BY o.country
		UNION ALL SELECT '/news/' || lower(o.country) || '/' || o.code, max(o.published_at) FROM out o LEFT JOIN channel_countries c ON c.country_code = o.country
			WHERE o.country <> '' AND coalesce(c.news_on, true) AND o.sscope = 'country' AND o.shown GROUP BY o.country, o.code HAVING count(*) >= $1
		UNION ALL SELECT '/news/' || o.code, max(o.published_at) FROM out o WHERE o.code IN ('china', 'world') GROUP BY o.code HAVING count(*) >= $1
		UNION ALL SELECT '/news/' || lower(p.country_code) || '/' || p.slug, max(o.published_at) FROM out o JOIN plazas p ON p.id = o.plaza_id
			LEFT JOIN channel_countries c ON c.country_code = p.country_code
			WHERE o.scope = 'city' AND coalesce(p.slug, '') <> '' AND p.open <> 'off' AND coalesce(c.news_on, true)
				AND o.published_at > now() - interval '30 days'
			GROUP BY p.country_code, p.slug HAVING count(*) >= $1
		UNION ALL SELECT '/news/topic/' || t.slug, max(o.published_at) FROM out o JOIN news_topics t ON t.id = o.topic_id WHERE t.active
			GROUP BY t.slug HAVING count(*) >= $1
		ORDER BY 1`, newsListMin)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []smURL
	for rows.Next() {
		var path string
		var at time.Time
		if err := rows.Scan(&path, &at); err != nil {
			return nil, err
		}
		for _, l := range []string{"zh", "zh-Hant"} {
			t := at
			out = append(out, smURL{Loc: langURL(origin+path, l), LastMod: &t})
		}
	}
	return out, rows.Err()
}
