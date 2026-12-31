package app

// The first screen of a public page in plain HTML (docs/SEO_DESIGN.md §6.2):
// what people see before the app's scripts are in, and what a search engine
// or a chat app that runs no script reads. Every text goes through
// html/template, so it is escaped; the app replaces it all when it mounts.

import (
	"html/template"
	"log"
	"strings"

	"github.com/brianabc121/waimai/internal/phone"
)

type fsLink struct{ Text, Href string }

type fsFact struct {
	Label, Text string
	Href        template.URL // a tel: link, made from digits only (telHref)
}

type fsItem struct {
	Name, Price, Desc, Img string
	SoldOut                bool
}

type fsSection struct {
	Name  string
	Items []fsItem
}

type fsReview struct{ Stars, Name, Date, Text string }

type fsStore struct {
	Crumbs                     []fsLink
	Hero, Logo                 string
	Name, Place, Kinds, Rating string
	// Glance is the paragraph an AI answer can quote (docs/GEO_DESIGN.md §6.2)
	Glance        string
	Facts         []fsFact
	ReviewsLabel  string
	Reviews       []fsReview
	Notice, Intro string
	Sections      []fsSection
	SoldOut       string
	PostsLabel    string
	Posts         []fsLink
	JobsLabel     string
	Jobs          []fsLink
}

type fsCity struct {
	Name, Href string
	Stores     []fsLink
}

type fsCountry struct {
	code       string
	Name, Href string
	Cities     []fsCity
}

type fsMall struct {
	H1, Intro string
	Channels  []fsLink
	Countries []fsCountry
}

type fsJob struct{ Title, Href, Store, Kind, Pay, Place string }

type fsJobs struct {
	Crumbs      []fsLink
	H1, Intro   string
	CitiesLabel string
	Cities      []fsLink
	Jobs        []fsJob
}

type fsJobPage struct {
	Crumbs        []fsLink
	Title         string
	Store         fsLink
	Line, Pay     string
	Facts         []fsFact
	BodyTag, Body string
	Photos        []string
	MoreLabel     string
	More          []fsLink
}

// fsPlace is a city page: a country's cities, a city's stores or jobs.
type fsPlace struct {
	// Everywhere: the latest of every city, where the page itself shows those
	// around the reader, so the pictures here are only as large as they look
	Everywhere  bool
	Crumbs      []fsLink
	H1, Intro   string
	Note        string
	Cats        []fsLink
	Lists       []fsRank
	ReportLabel string
	Report      *fsLink
	Items       []fsPlaceItem
	None        string
	Prev, Next  *fsLink
	CitiesLabel string
	Cities      []fsLink
}

type fsPlaceItem struct{ Name, Href, Img, Line, Price, W string }

// Shown is how wide the page itself shows the item's picture, as an img's
// sizes: a browser that reads the first screen fetches the copy the page then
// shows, not two (docs/PLAZA_CHANNELS_PERF_DESIGN.md SP16). It is the
// v-small of the card in web/src/views.
func (i fsPlaceItem) Shown() string { return firstOf(i.W, "56px") }

// fsRank is a city page's list of stores (docs/GEO_DESIGN.md §6.7).
type fsRank struct {
	Title, Note string
	Items       []fsPlaceItem
}

type fsPost struct {
	Author          fsLink
	At, Body        string
	Pics            []string
	Video           *fsVideo
	Likes, Comments string
	// About is the store a customer's post is about (晒单)
	About *fsLink
}

// fsVideo is a post's long video: its file and its cover, where they are kept.
type fsVideo struct{ URL, Poster string }

// fsListing is a second-hand listing's first screen (docs/SEO_DESIGN.md §8.6).
type fsListing struct {
	Crumbs       []fsLink
	H1, Price    string
	Notice       string
	Facts        []fsFact
	Body         string
	Pics         []string
	Seller       fsLink
	SimilarLabel string
	Similar      []fsPlaceItem
}

// bookHref is the store's booking page beside its page (an address of our own).
func bookHref(storeURL string) template.URL { return template.URL(bookURLOf(storeURL)) }

// phoneShown is a store's number as a page shows it: with its code, and
// its extension after it when it has one ("+63 2 8123 4567 ext. 12",
// "… 转 12" in Chinese). The pages search engines read, and the line the
// owner copies to a map's listing, gave the switchboard alone (review
// 21f1e0c B28…B30-12; docs/PHONE_CHECK_DESIGN.md §9).
func phoneShown(e164, ext, lang string) string {
	s := phone.International(e164)
	if s == "" || ext == "" {
		return s
	}
	if strings.HasPrefix(lang, "zh") {
		return s + " 转 " + ext
	}
	return s + " ext. " + ext
}

// telExt is a number with its extension as a machine reads it (RFC 3966:
// "+63281234567;ext=12").
func telExt(e164, ext string) string {
	if ext == "" {
		return e164
	}
	return e164 + ";ext=" + ext
}

// telHref is a tel: link to a phone number: its digits and a leading +.
func telHref(phone string) template.URL {
	var b strings.Builder
	for i, r := range strings.TrimSpace(phone) {
		if (r >= '0' && r <= '9') || (r == '+' && i == 0) {
			b.WriteRune(r)
		}
	}
	if b.Len() < 3 {
		return ""
	}
	return template.URL("tel:" + b.String())
}

func render(t *template.Template, v any) string {
	var b strings.Builder
	if err := t.Execute(&b, v); err != nil {
		log.Printf("first screen %s: %v", t.Name(), err)
		return ""
	}
	return b.String()
}

func fsTemplate(name, body string) *template.Template {
	return template.Must(template.New(name).Funcs(template.FuncMap{"small": smallSet}).Parse(strings.Join(strings.Fields(body), " ")))
}

const fsCrumbs = `{{define "crumbs"}}{{if .}}<nav class="fs-crumbs">{{range $i, $c := .}}{{if $i}} › {{end}}<a href="{{$c.Href}}">{{$c.Text}}</a>{{end}}</nav>{{end}}{{end}}`

const fsFacts = `{{define "facts"}}{{if .}}<ul class="fs-facts">{{range .}}<li>{{if .Label}}<b>{{.Label}}</b> {{end}}{{if .Href}}<a href="{{.Href}}">{{.Text}}</a>{{else}}{{.Text}}{{end}}</li>{{end}}</ul>{{end}}{{end}}`

var fsStoreTpl = fsTemplate("store", fsCrumbs+fsFacts+`
<main class="fs">
{{template "crumbs" .Crumbs}}
{{if .Hero}}<img class="fs-hero" src="{{.Hero}}" alt="" width="1280" height="720" fetchpriority="high">{{end}}
<header class="fs-head">
{{if .Logo}}<img class="fs-logo" src="{{.Logo}}"{{with small .Logo}} srcset="{{.}}" sizes="64px"{{end}} alt="" width="64" height="64">{{end}}
<div><h1>{{.Name}}</h1>
<p class="fs-sub">{{.Place}}{{if and .Place .Kinds}} · {{end}}{{.Kinds}}{{if .Rating}} · {{.Rating}}{{end}}</p></div>
</header>
{{if .Glance}}<p class="fs-text fs-glance">{{.Glance}}</p>{{end}}
{{template "facts" .Facts}}
{{if .Notice}}<p class="fs-notice">{{.Notice}}</p>{{end}}
{{if .Intro}}<p class="fs-text">{{.Intro}}</p>{{end}}
{{range .Sections}}<section><h2>{{.Name}}</h2><ul class="fs-items">
{{range .Items}}<li>{{if .Img}}<img src="{{.Img}}"{{with small .Img}} srcset="{{.}}" sizes="72px"{{end}} alt="{{.Name}}" width="72" height="72" loading="lazy">{{end}}
<div><h3>{{.Name}}</h3>{{if .Desc}}<p>{{.Desc}}</p>{{end}}</div>
<span class="fs-price">{{.Price}}{{if .SoldOut}} · {{$.SoldOut}}{{end}}</span></li>{{end}}
</ul></section>{{end}}
{{if .Reviews}}<section class="fs-reviews"><h2>{{.ReviewsLabel}}</h2><ul class="fs-links">{{range .Reviews}}<li><p><span aria-hidden="true">{{.Stars}}</span> {{.Name}} · <time datetime="{{.Date}}">{{.Date}}</time></p><p>{{.Text}}</p></li>{{end}}</ul></section>{{end}}
{{if .Posts}}<section><h2>{{.PostsLabel}}</h2><ul class="fs-links">{{range .Posts}}<li><a href="{{.Href}}">{{.Text}}</a></li>{{end}}</ul></section>{{end}}
{{if .Jobs}}<section><h2>{{.JobsLabel}}</h2><ul class="fs-links">{{range .Jobs}}<li><a href="{{.Href}}">{{.Text}}</a></li>{{end}}</ul></section>{{end}}
</main>`)

var fsMallTpl = fsTemplate("mall", `
<main class="fs">
<h1>{{.H1}}</h1>
<p class="fs-text">{{.Intro}}</p>
<ul class="fs-chips">{{range .Channels}}<li><a href="{{.Href}}">{{.Text}}</a></li>{{end}}</ul>
{{range .Countries}}<section><h2>{{if .Href}}<a href="{{.Href}}">{{.Name}}</a>{{else}}{{.Name}}{{end}}</h2>
{{range .Cities}}<h3>{{if .Href}}<a href="{{.Href}}">{{.Name}}</a>{{else}}{{.Name}}{{end}}</h3><ul class="fs-links">{{range .Stores}}<li><a href="{{.Href}}">{{.Text}}</a></li>{{end}}</ul>{{end}}
</section>{{end}}
</main>`)

var fsPlaceTpl = fsTemplate("place", fsCrumbs+`
<main class="fs">
{{template "crumbs" .Crumbs}}
<h1>{{.H1}}</h1>
<p class="fs-text">{{.Intro}}</p>
{{if .Note}}<p class="fs-notice">{{.Note}}</p>{{end}}
{{if .Cats}}<ul class="fs-chips">{{range .Cats}}<li><a href="{{.Href}}">{{.Text}}</a></li>{{end}}</ul>{{end}}
{{range .Lists}}<section class="fs-rank"><h2>{{.Title}}</h2><ol class="fs-links">{{range .Items}}<li><a href="{{.Href}}">{{.Name}}</a>{{if .Line}} · {{.Line}}{{end}}</li>{{end}}</ol><p class="fs-sub">{{.Note}}</p></section>
{{end}}{{with .Report}}<p class="fs-text">{{$.ReportLabel}} · <a href="{{.Href}}">{{.Text}}</a></p>
{{end}}{{if .Items}}<ul class="fs-cards">{{range $i, $x := .Items}}<li>{{if .Img}}<img src="{{.Img}}"{{with small .Img}} srcset="{{.}}" sizes="{{if $.Everywhere}}56px{{else}}{{$x.Shown}}{{end}}"{{end}} alt="" width="56" height="56"{{if gt $i 3}} loading="lazy"{{end}}>{{end}}
<a href="{{.Href}}"><h2>{{.Name}}</h2></a>{{if .Line}}<p>{{.Line}}</p>{{end}}{{if .Price}}<p class="fs-price">{{.Price}}</p>{{end}}</li>{{end}}</ul>{{end}}
{{if .None}}<p class="fs-text">{{.None}}</p>{{end}}
{{if or .Prev .Next}}<nav class="fs-pager">{{with .Prev}}<a href="{{.Href}}" rel="prev">{{.Text}}</a>{{end}}{{with .Next}}<a href="{{.Href}}" rel="next">{{.Text}}</a>{{end}}</nav>{{end}}
{{if .Cities}}<section><h2>{{.CitiesLabel}}</h2><ul class="fs-chips">{{range .Cities}}<li><a href="{{.Href}}">{{.Text}}</a></li>{{end}}</ul></section>{{end}}
</main>`)

var fsJobsTpl = fsTemplate("jobs", fsCrumbs+`
<main class="fs">
{{template "crumbs" .Crumbs}}
<h1>{{.H1}}</h1>
<p class="fs-text">{{.Intro}}</p>
{{if .Cities}}<section><h2>{{.CitiesLabel}}</h2><ul class="fs-chips">{{range .Cities}}<li><a href="{{.Href}}">{{.Text}}</a></li>{{end}}</ul></section>{{end}}
<ul class="fs-cards">{{range .Jobs}}<li><a href="{{.Href}}"><h2>{{.Title}}</h2></a>
<p>{{.Store}} · {{.Kind}}{{if .Place}} · {{.Place}}{{end}}</p><p class="fs-price">{{.Pay}}</p></li>{{end}}</ul>
</main>`)

var fsJobTpl = fsTemplate("job", fsCrumbs+fsFacts+fsPics+`
<main class="fs">
{{template "crumbs" .Crumbs}}
<h1>{{.Title}}</h1>
<p class="fs-sub">{{if .Store.Href}}<a href="{{.Store.Href}}">{{.Store.Text}}</a>{{else}}{{.Store.Text}}{{end}}{{if .Line}} · {{.Line}}{{end}}</p>
<p class="fs-price">{{.Pay}}</p>
{{template "facts" .Facts}}
{{if .Body}}<section><h2>{{.BodyTag}}</h2><p class="fs-text fs-pre">{{.Body}}</p></section>{{end}}
{{template "thumbs" .Photos}}
{{if .More}}<section><h2>{{.MoreLabel}}</h2><ul class="fs-links">{{range .More}}<li><a href="{{.Href}}">{{.Text}}</a></li>{{end}}</ul></section>{{end}}
</main>`)

var fsPostTpl = fsTemplate("post", fsPics+`
<main class="fs">
<p class="fs-sub">{{if .Author.Href}}<a href="{{.Author.Href}}">{{.Author.Text}}</a>{{else}}{{.Author.Text}}{{end}} · <time>{{.At}}</time></p>
<p class="fs-text fs-pre">{{.Body}}</p>
{{with .Video}}<video class="fs-pic" src="{{.URL}}" poster="{{.Poster}}" controls playsinline preload="none"></video>{{else}}{{template "pics" .Pics}}{{end}}
{{with .About}}<p class="fs-sub">@ <a href="{{.Href}}">{{.Text}}</a></p>{{end}}
<p class="fs-sub">{{.Likes}} · {{.Comments}}</p>
</main>`)

var fsListingTpl = fsTemplate("listing", fsCrumbs+fsFacts+fsPics+`
<main class="fs">
{{template "crumbs" .Crumbs}}
<h1>{{.H1}}</h1>
<p class="fs-price">{{.Price}}</p>
{{if .Notice}}<p class="fs-notice">{{.Notice}}</p>{{end}}
{{template "facts" .Facts}}
{{if .Body}}<p class="fs-text fs-pre">{{.Body}}</p>{{end}}
{{template "pics" .Pics}}
<p class="fs-sub">{{if .Seller.Href}}<a href="{{.Seller.Href}}">{{.Seller.Text}}</a>{{else}}{{.Seller.Text}}{{end}}</p>
{{if .Similar}}<section><h2>{{.SimilarLabel}}</h2><ul class="fs-cards">{{range $x := .Similar}}<li>{{if .Img}}<img src="{{.Img}}"{{with small .Img}} srcset="{{.}}" sizes="{{$x.Shown}}"{{end}} alt="" width="56" height="56" loading="lazy">{{end}}
<a href="{{.Href}}"><h2>{{.Name}}</h2></a>{{if .Line}}<p>{{.Line}}</p>{{end}}{{if .Price}}<p class="fs-price">{{.Price}}</p>{{end}}</li>{{end}}</ul></section>{{end}}
</main>`)

// fsPics are the pictures of one thing: the first as large as the page shows
// it, and the others small, as the page asks for each only when it is turned
// to (docs/PLAZA_CHANNELS_PERF_DESIGN.md SP16). Search engines read the full
// address of each all the same.
const fsPics = `{{define "thumb"}}<img class="fs-thumb" src="{{.}}"{{with small .}} srcset="{{.}}" sizes="72px"{{end}} alt="" width="72" height="72" loading="lazy">{{end}}
{{define "thumbs"}}{{range .}}{{template "thumb" .}}{{end}}{{end}}
{{define "pics"}}{{range $i, $u := .}}{{if $i}}{{template "thumb" $u}}{{else}}<img class="fs-pic" src="{{$u}}" alt="">{{end}}{{end}}{{end}}`

// fsStyle is the first screen's look: the customer pages' deep red, beige
// and gold, plainly.
const fsStyle = `<style data-p>
.fs{max-width:760px;margin:0 auto;padding:16px;font:14px/1.6 system-ui,-apple-system,"Segoe UI",Roboto,"PingFang SC","Noto Sans",sans-serif;color:#2b2118;background:#fbf6ee}
.fs h1{font-size:22px;margin:4px 0;color:#7a1f1f}.fs h2{font-size:17px;margin:20px 0 8px;color:#7a1f1f;border-bottom:1px solid #e8dcc6;padding-bottom:4px}
.fs h3{font-size:15px;margin:0}.fs a{color:#8b2323}.fs ul{list-style:none;margin:0;padding:0}
.fs-crumbs{font-size:12px;color:#8a7a66;margin-bottom:8px}.fs-sub{color:#8a7a66;margin:0}
.fs-hero{display:block;width:100%;height:auto;aspect-ratio:16/9;object-fit:cover;border-radius:10px;margin-bottom:12px}
.fs-head{display:flex;gap:12px;align-items:center}.fs-logo{border-radius:10px;object-fit:cover;flex:none}
.fs-facts li{margin:2px 0}.fs-facts b{color:#8a7a66;font-weight:normal}
.fs-notice{background:#f6ead0;border-left:3px solid #c9a24a;padding:6px 10px}.fs-pre{white-space:pre-line}
.fs-items li{display:flex;gap:10px;align-items:flex-start;padding:8px 0;border-bottom:1px solid #efe5d3}
.fs-items img{border-radius:8px;object-fit:cover;flex:none}.fs-items div{flex:1;min-width:0}.fs-items p{margin:2px 0 0;color:#8a7a66;font-size:12px}
.fs-price{color:#b0281c;font-weight:600;white-space:nowrap}
.fs-links li,.fs-cards li{padding:6px 0;border-bottom:1px solid #efe5d3}.fs-cards p{margin:2px 0}
.fs-chips{display:flex;flex-wrap:wrap;gap:8px}.fs-chips a{display:inline-block;padding:4px 12px;border:1px solid #8b2323;border-radius:16px;text-decoration:none}
.fs-thumb{width:72px;height:72px;object-fit:cover;border-radius:8px;margin:4px 6px 4px 0}
.fs-pic{display:block;max-width:100%;height:auto;border-radius:8px;margin:8px 0}
.fs-cards li:has(img){display:grid;grid-template-columns:56px 1fr;column-gap:10px}.fs-cards li img{grid-row:span 3;border-radius:8px;object-fit:cover}
.fs-cards h2{border:0;margin:0;padding:0;font-size:15px}.fs-pager{display:flex;gap:16px;margin:12px 0}
.fs-rank ol{margin:0;padding-inline-start:22px}.fs-table{width:100%;border-collapse:collapse;margin:8px 0}
.fs-table th,.fs-table td{text-align:start;padding:4px 6px;border-bottom:1px solid #efe5d3}.fs-table caption{text-align:start;color:#8a7a66}
</style>
`
