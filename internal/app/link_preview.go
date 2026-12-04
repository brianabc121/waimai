package app

// What a link to a store shows when it is pasted into WhatsApp, LINE,
// Telegram, Messenger or Slack (docs/CARD_MESSAGE_DESIGN.md §7.3, §13.5):
// the Open Graph tags of the store's page, its offers page and a product
// (?item=). Names are as the store wrote them; prices are the brand's.

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// LinkPreview is what another app shows for a link of ours.
type LinkPreview struct {
	Title       string
	Description string
	Image       string // absolute
	URL         string // absolute
}

// linkPagePath is a store's page or its offers page: /mall/s/<slug>,
// /s/<slug>, …/offers; on a store's own site / and /offers.
var linkPagePath = regexp.MustCompile(`^/(?:(?:mall/)?s/([^/]+)(?:/offers)?|offers)?/?$`)

// IsLinkPage says whether a path is one LinkPreview may describe.
func IsLinkPage(path string) bool { return linkPagePath.MatchString(path) }

// linkWords are the few words of a store's preview, in the visitor's language.
var linkWords = map[string][3]string{
	"zh": {"外卖", "自取", "可在线预约"}, "zh-Hant": {"外賣", "自取", "可線上預約"}, "en": {"Delivery", "Pickup", "Book online"},
	"th": {"จัดส่ง", "รับเอง", "จองออนไลน์"}, "vi": {"Giao hàng", "Tự đến lấy", "Đặt lịch trực tuyến"}, "fr": {"Livraison", "À emporter", "Réservation en ligne"},
	"ar": {"توصيل", "استلام", "حجز عبر الإنترنت"}, "es": {"Entrega a domicilio", "Recoger en tienda", "Reserva en línea"}, "ru": {"Доставка", "Самовывоз", "Онлайн-запись"},
	"ja": {"デリバリー", "テイクアウト", "オンライン予約"}, "my": {"ပို့ဆောင်ခြင်း", "ဆိုင်တွင် လာယူ", "အွန်လိုင်းမှ ချိန်းဆိုနိုင်"}, "km": {"ដឹកជញ្ជូន", "មកយកផ្ទាល់", "កក់តាមអនឡាញ"},
}

// LinkPreview describes the page at uri (a path with its query) on host, as
// origin (https://host) serves it; nil when it is not a store's page or the
// store is gone.
func (a *App) LinkPreview(ctx context.Context, origin, host, uri, lang string) (*LinkPreview, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return nil, nil
	}
	m := linkPagePath.FindStringSubmatch(u.Path)
	if m == nil {
		return nil, nil
	}
	var brandID int64
	if slug := m[1]; slug != "" {
		b, err := branchBySlug(ctx, a.DB, slug)
		if err == ErrNotFound {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		br, err := brandBySlug(ctx, a.DB, b.ID, slug)
		if err == ErrNotFound {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		brandID = br.ID
	} else {
		site, err := a.SiteFor(ctx, host)
		if err != nil {
			return nil, err
		}
		if !site.OwnSite() {
			return nil, nil
		}
		brandID = site.Store.BrandID
	}
	refs := []CardRef{{K: "store", ID: brandID}}
	item, _ := strconv.ParseInt(u.Query().Get("item"), 10, 64)
	if item > 0 && !strings.HasSuffix(strings.TrimSuffix(u.Path, "/"), "/offers") {
		var here bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM menu_items i JOIN brands br ON br.branch_id = i.branch_id
			WHERE i.id=$1 AND br.id=$2)`, item, brandID).Scan(&here); err != nil {
			return nil, err
		}
		if here {
			refs = append(refs, CardRef{K: "item", ID: item, B: brandID})
		}
	}
	// as the store wrote it: names in their own words
	vs, err := a.CardViews(ctx, CardViewer{Kind: "platform"}, refs, "")
	if err != nil {
		return nil, err
	}
	var store, it *CardView
	for i := range vs {
		switch v := &vs[i]; v.K {
		case "store":
			if v.State == "ok" || v.State == "paused" {
				store = v
			}
		case "item":
			if v.State == "ok" || v.State == "sold_out" {
				it = v
			}
		}
	}
	if store == nil {
		return nil, nil
	}
	abs := func(s string) string {
		if strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//") {
			return origin + s
		}
		return s
	}
	words, ok := linkWords[lang]
	if !ok {
		words = linkWords["en"]
	}
	p := &LinkPreview{Title: store.Name, Image: abs(firstOf(store.Cover, store.Logo)), URL: origin + uri}
	var d []string
	if store.Deliver {
		d = append(d, words[0])
	}
	if store.Pickup {
		d = append(d, words[1])
	}
	if store.Book {
		d = append(d, words[2])
	}
	if store.Reviews > 0 {
		d = append(d, fmt.Sprintf("★%.1f", store.Rating))
	}
	p.Description = strings.Join(d, " · ")
	if it != nil && it.ID == item {
		price := fmtMoney(it.Price, it.Currency)
		if it.From {
			price += "+"
		}
		p.Title = it.Name
		p.Description = price + " · " + store.Name
		if it.Pic != "" {
			p.Image = abs(it.Pic)
		}
	}
	return p, nil
}

func firstOf(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

// Tags are the page's head tags for the preview.
func (p *LinkPreview) Tags() string {
	e := html.EscapeString
	var b strings.Builder
	fmt.Fprintf(&b, "<title>%s</title>\n", e(p.Title))
	meta := func(attr, key, v string) {
		if v != "" {
			fmt.Fprintf(&b, "<meta %s=\"%s\" content=\"%s\" />\n", attr, key, e(v))
		}
	}
	meta("name", "description", p.Description)
	meta("property", "og:type", "website")
	meta("property", "og:title", p.Title)
	meta("property", "og:description", p.Description)
	meta("property", "og:url", p.URL)
	meta("property", "og:image", p.Image)
	card := "summary"
	if p.Image != "" {
		card = "summary_large_image"
	}
	meta("name", "twitter:card", card)
	return b.String()
}

// InPage puts the preview's tags into the built index.html in place of its
// own title.
func (p *LinkPreview) InPage(index string) string {
	start, end := strings.Index(index, "<title>"), strings.Index(index, "</title>")
	if start < 0 || end < start {
		return strings.Replace(index, "</head>", p.Tags()+"</head>", 1)
	}
	return index[:start] + p.Tags() + index[end+len("</title>"):]
}

// Page is a page of its own for a link reader that runs no script: the tags
// and a link to the real page.
func (p *LinkPreview) Page(lang string) string {
	e := html.EscapeString
	return "<!doctype html>\n<html lang=\"" + e(lang) + "\">\n<head>\n<meta charset=\"utf-8\" />\n" + p.Tags() +
		"<link rel=\"canonical\" href=\"" + e(p.URL) + "\" />\n</head>\n<body><a href=\"" + e(p.URL) + "\">" + e(p.Title) + "</a></body>\n</html>\n"
}
