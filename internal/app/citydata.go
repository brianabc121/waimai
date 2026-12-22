package app

// AI 搜索第三批 (docs/GEO_DESIGN.md §7): 每月城市外卖数据. On the 1st of
// each month (from 03:00 in the city) the worker looks at last month in each
// city search engines are given; one with at least 500 completed takeaway
// orders and 10 open stores gets a draft in the news desk, signed 河马数据,
// that an editor checks and publishes (machine-written news goes out only
// after a person read it: docs/NEWS_DESIGN.md). It says counts, ranks and
// shares only — the stores most ordered from (ranks, not their orders), the
// products sold most (portions), the kinds of store's shares, delivery and
// pickup, the busiest hours, the new stores — never money (§7, §14), so it
// computes no amount at all. Once published, the city page links to it.

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// cityDataOrders and cityDataStores: last month's completed takeaway
	// orders, and the open stores, a city needs for its monthly data
	cityDataOrders = 500
	cityDataStores = 10
	// cityDataTop: the stores and the products named
	cityDataTop = 10
	// cityDataKinds: the kinds of store named; the others are 其他
	cityDataKinds = 4
	// cityDataByline signs the drafts
	cityDataByline = "河马数据"
	// cityDataOther is what is not one of the kinds named
	cityDataOther = "其他"
)

// cityDataNeed is what a city needs for its monthly data: the worker's are
// cityDataOrders and cityDataStores; the tests' are smaller.
type cityDataNeed struct{ orders, stores int }

// CityData is a city's month in numbers: counts, ranks and shares, no money.
type CityData struct {
	Month  string `json:"month"` // 2026-11
	Orders int    `json:"orders"`
	Stores int    `json:"stores"`
	// Skip says why there is no draft: orders, stores
	Skip      string      `json:"skip,omitempty"`
	TopStores []string    `json:"top_stores,omitempty"`
	TopItems  [][2]string `json:"top_items,omitempty"` // the product, its store
	Kinds     []CityShare `json:"kinds,omitempty"`
	// Delivery is delivery's share of the orders in per cent; pickup is the rest
	Delivery int `json:"delivery"`
	// PeakFrom is the hour the busiest two hours start at; PeakShare their share of the day's orders
	PeakFrom  int `json:"peak_from"`
	PeakShare int `json:"peak_share"`
	NewStores int `json:"new_stores"`
}

// CityShare is a kind of store and its share of the orders in per cent.
type CityShare struct {
	Name  string `json:"name"`
	Share int    `json:"share"`
}

// wholeShares are counts as whole per cents that add up to 100: each gets
// its share rounded down, and what is left goes one by one to the largest
// remainders (the first of equal ones first). All 0 when the counts are.
func wholeShares(counts []int) []int {
	out := make([]int, len(counts))
	total := 0
	for _, c := range counts {
		total += c
	}
	if total == 0 {
		return out
	}
	left := 100
	order := make([]int, len(counts))
	for i, c := range counts {
		out[i] = c * 100 / total
		left -= out[i]
		order[i] = i
	}
	slices.SortStableFunc(order, func(x, y int) int { return cmp.Compare(counts[y]*100%total, counts[x]*100%total) })
	for k := 0; k < left; k++ {
		out[order[k]]++
	}
	return out
}

// peakHours finds the two hours in a row (23:00–01:00 too) with the most
// orders, the earliest of equal ones, and their share of all, rounded.
func peakHours(hours [24]int) (from, share int) {
	total, best := 0, -1
	for h := range 24 {
		total += hours[h]
		if n := hours[h] + hours[(h+1)%24]; n > best {
			from, best = h, n
		}
	}
	if total == 0 {
		return 0, 0
	}
	return from, (best*200 + total) / (2 * total)
}

// cityOrders are a city's completed takeaway orders of a month: delivered or
// picked up, at the stores its page lists, not those a delivery platform
// passed on (they were not ordered here).
const (
	cityOrdersFrom  = cityStoreFrom + ` JOIN ` + plazaCityOf + ` JOIN orders o ON o.branch_id = b.id`
	cityOrdersWhere = ` WHERE pc.plaza_id = $1 AND o.created_at >= $2 AND o.created_at < $3 AND ` + cityStoreSQL + `
		AND o.service_type IN ('delivery', 'pickup') AND o.order_type <> 'platform'
		AND o.acceptance_status = 'accepted' AND o.fulfillment_status IN ('delivered', 'picked_up')`
	cityOrders = cityOrdersFrom + cityOrdersWhere
)

// cityDataOf works out a city's month [from, to).
func (a *App) cityDataOf(ctx context.Context, plazaID int64, stores int, from, to time.Time, need cityDataNeed) (*CityData, error) {
	d := &CityData{Month: from.Format("2006-01"), Stores: stores}
	var delivery int
	if err := a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE o.service_type = 'delivery') FROM `+cityOrders,
		plazaID, from, to).Scan(&d.Orders, &delivery); err != nil {
		return nil, err
	}
	switch {
	case d.Orders < need.orders:
		d.Skip = "orders"
		return d, nil
	case d.Stores < need.stores:
		d.Skip = "stores"
		return d, nil
	}
	d.Delivery = wholeShares([]int{delivery, d.Orders - delivery})[0]

	// the busiest hours, each store's own clock
	var hours [24]int
	rows, err := a.DB.Query(ctx, `SELECT extract(hour FROM o.created_at AT TIME ZONE b.timezone)::int, count(*) FROM `+cityOrders+` GROUP BY 1`,
		plazaID, from, to)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var h, n int
		if err := rows.Scan(&h, &n); err != nil {
			rows.Close()
			return nil, err
		}
		hours[h%24] += n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	d.PeakFrom, d.PeakShare = peakHours(hours)

	// the stores most ordered from, as the brand the customer saw
	rows, err = a.DB.Query(ctx, `SELECT coalesce((SELECT CASE WHEN br.is_main AND br.chain_brand_id IS NULL THEN b.name ELSE br.name END FROM brands br WHERE br.id = o.brand_id), b.name)
		FROM `+cityOrders+` GROUP BY b.id, b.name, o.brand_id ORDER BY count(*) DESC, b.id, o.brand_id LIMIT `+strconv.Itoa(cityDataTop),
		plazaID, from, to)
	if err != nil {
		return nil, err
	}
	if d.TopStores, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		return nil, err
	}

	// the products sold most: portions, the ones taken back and the free ones (gifts, cutlery) aside
	rows, err = a.DB.Query(ctx, `SELECT (array_agg(oi.name ORDER BY o.created_at DESC))[1],
			coalesce((SELECT CASE WHEN br.is_main AND br.chain_brand_id IS NULL THEN b.name ELSE br.name END FROM brands br WHERE br.id = o.brand_id), b.name)
		FROM `+cityOrdersFrom+` JOIN order_items oi ON oi.order_id = o.id AND oi.prep_status <> 'cancelled' AND oi.unit_price > 0
		`+cityOrdersWhere+`
		GROUP BY b.id, b.name, o.brand_id, oi.item_id ORDER BY sum(oi.qty) DESC, b.id, oi.item_id LIMIT `+strconv.Itoa(cityDataTop),
		plazaID, from, to)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var item, store string
		if err := rows.Scan(&item, &store); err != nil {
			rows.Close()
			return nil, err
		}
		d.TopItems = append(d.TopItems, [2]string{item, store})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// the kinds: each order counts for its store's first kind
	rows, err = a.DB.Query(ctx, `SELECT coalesce(k.name, ''), count(*) FROM `+cityOrdersFrom+`
		LEFT JOIN LATERAL (SELECT c.name FROM branch_categories bc JOIN store_categories c ON c.id = bc.category_id AND c.active
			WHERE bc.branch_id = b.id ORDER BY c.sort, c.id LIMIT 1) k ON true
		`+cityOrdersWhere+` GROUP BY 1 ORDER BY 2 DESC, 1`, plazaID, from, to)
	if err != nil {
		return nil, err
	}
	var names []string
	var counts []int
	other := 0
	for rows.Next() {
		var name string
		var n int
		if err := rows.Scan(&name, &n); err != nil {
			rows.Close()
			return nil, err
		}
		if name == "" || name == cityDataOther || len(names) == cityDataKinds {
			other += n
			continue
		}
		names, counts = append(names, name), append(counts, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if other > 0 {
		names, counts = append(names, cityDataOther), append(counts, other)
	}
	for i, s := range wholeShares(counts) {
		d.Kinds = append(d.Kinds, CityShare{Name: names[i], Share: s})
	}

	// the stores that opened that month
	err = a.DB.QueryRow(ctx, `SELECT count(DISTINCT b.id) FROM `+cityStoreFrom+` JOIN `+plazaCityOf+`
		WHERE pc.plaza_id = $1 AND b.opened_at >= $2 AND b.opened_at < $3 AND `+cityStoreSQL, plazaID, from, to).Scan(&d.NewStores)
	return d, err
}

// cityDraft is the news a city's month makes, in Chinese (the news' own
// language; readers have it translated): every sentence from the numbers.
func cityDraft(city string, from time.Time, d *CityData, cityURL string) NewsIn {
	m := int(from.Month())
	last := from.AddDate(0, 1, -1).Day()
	in := NewsIn{Kind: "report", Lang: "zh", Scope: "city"}
	in.Title = fmt.Sprintf("%d 月%s外卖数据", m, city)
	if len(d.TopItems) > 0 {
		if t := fmt.Sprintf("%d 月%s外卖数据：%s卖得最多", m, city, d.TopItems[0][0]); runes(t) <= newsTitleMax {
			in.Title = t
		}
	}
	in.Dek = fmt.Sprintf("%s上个月最多人点的店、卖得最多的商品、各类店铺的订单占比和下单高峰。", city)
	if runes(in.Dek) > newsDekMax {
		in.Dek = "上个月最多人点的店、卖得最多的商品、各类店铺的订单占比和下单高峰。"
	}
	peak := fmt.Sprintf("%02d:00–%02d:00", d.PeakFrom, (d.PeakFrom+2)%24)
	var lead strings.Builder
	fmt.Fprintf(&lead, "%d 月，%s在河马点餐上完成的外卖和自取订单里，", m, city)
	// the numbers the editor checks one by one before it goes out: each a
	// phrase of the text, marked there (docs/NEWS_DESK_DESIGN.md §6.2)
	var facts []string
	var named []string
	for _, k := range d.Kinds {
		if k.Name != cityDataOther && len(named) < 2 {
			named = append(named, fmt.Sprintf("%s占 %d%%", k.Name, k.Share))
		}
	}
	if len(named) > 0 {
		lead.WriteString(strings.Join(named, "，") + "。")
	}
	peakSays := fmt.Sprintf("%s 是下单最多的两个小时，占全天的 %d%%", peak, d.PeakShare)
	lead.WriteString(peakSays + "。")
	facts = append(facts, named...)
	facts = append(facts, peakSays)
	in.Body = append(in.Body, NewsBlock{T: "p", X: lead.String()})
	if len(d.TopItems) > 0 {
		t := NewsBlock{T: "table", Head: []string{"#", "商品", "店铺"}}
		for i, it := range d.TopItems {
			t.Rows = append(t.Rows, []string{strconv.Itoa(i + 1), it[0], it[1]})
		}
		in.Body = append(in.Body, NewsBlock{T: "h", X: fmt.Sprintf("卖得最多的 %d 个商品", len(d.TopItems))}, t)
	}
	if len(d.TopStores) > 0 {
		t := NewsBlock{T: "table", Head: []string{"#", "店铺"}}
		for i, s := range d.TopStores {
			t.Rows = append(t.Rows, []string{strconv.Itoa(i + 1), s})
		}
		in.Body = append(in.Body, NewsBlock{T: "h", X: fmt.Sprintf("下单最多的 %d 家店", len(d.TopStores))}, t)
	}
	if len(d.Kinds) > 0 {
		b := NewsBlock{T: "bars"}
		for _, k := range d.Kinds {
			b.Rows = append(b.Rows, []string{k.Name, strconv.Itoa(k.Share)})
		}
		in.Body = append(in.Body, NewsBlock{T: "h", X: "各类店铺的订单占比"}, b)
	}
	var tops []string
	if len(d.TopItems) > 0 {
		tops = append(tops, fmt.Sprintf("卖得最多的是%s的%s", d.TopItems[0][1], d.TopItems[0][0]))
	}
	if len(d.TopStores) > 0 {
		tops = append(tops, "下单最多的店是"+d.TopStores[0])
	}
	tail := ""
	if len(tops) > 0 {
		tail = strings.Join(tops, "，") + "。"
	}
	split := fmt.Sprintf("外卖占 %d%%，到店自取占 %d%%", d.Delivery, 100-d.Delivery)
	tail += split + "。"
	facts = append(append(tops, facts...), split)
	if d.NewStores > 0 {
		opened := fmt.Sprintf("新开了 %d 家店", d.NewStores)
		tail += fmt.Sprintf("这个月%s%s。", city, opened)
		facts = append(facts, opened)
	}
	in.Body = append(in.Body, NewsBlock{T: "p", X: tail},
		NewsBlock{T: "p", X: fmt.Sprintf("数据来自河马点餐平台 %d 年 %d 月 1–%d 日在%s完成的外卖和自取订单，不含取消的订单、退掉的商品和外卖平台转来的订单；"+
			"店铺按顾客下单时看到的店名算，每单算进店铺的第一个分类；只列排名和比例，不公布单店订单数和金额。", from.Year(), m, last, city)})
	in.Impact = []string{fmt.Sprintf("想知道附近哪家店最多人点，可以看%s页面上的榜单，每天更新。", city),
		"这些数字只算河马点餐上的订单，不代表整个城市。"}
	if cityURL != "" {
		in.Sources = []NewsSourceRef{{Name: "河马点餐订单数据", URL: cityURL, Use: "ref"}}
	}
	for _, x := range facts {
		in.Facts = append(in.Facts, NewsFact{X: x})
	}
	return in
}

// MakeCityReports is the worker's task: last month's data of each city
// search engines are given, once, from 03:00 on the 1st there.
func (a *App) MakeCityReports(ctx context.Context) (int, error) {
	return a.makeCityReports(ctx, time.Now(), cityDataNeed{cityDataOrders, cityDataStores})
}

func (a *App) makeCityReports(ctx context.Context, now time.Time, need cityDataNeed) (int, error) {
	rules, err := a.seoRules(ctx)
	if err != nil {
		return 0, err
	}
	cities, err := a.seoCities(ctx, "")
	if err != nil {
		return 0, err
	}
	zones, err := a.cityZones(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, c := range cities {
		if !c.listed(rules) || zones[c.ID] == nil || ctx.Err() != nil {
			continue
		}
		local := now.In(zones[c.ID])
		if local.Day() == 1 && local.Hour() < cityListsHour {
			continue
		}
		this := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, zones[c.ID])
		from := this.AddDate(0, -1, 0)
		var done bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM geo_city_reports WHERE plaza_id=$1 AND month=$2)`,
			c.ID, from.Format("2006-01-02")).Scan(&done); err != nil {
			return n, err
		}
		if done {
			continue
		}
		made, err := a.makeCityReport(ctx, c, from, this, need)
		if err != nil {
			return n, err
		}
		if made {
			n++
		}
	}
	return n, nil
}

// makeCityReport keeps a city's month, and its draft when it has enough.
func (a *App) makeCityReport(ctx context.Context, c *seoCity, from, to time.Time, need cityDataNeed) (bool, error) {
	d, err := a.cityDataOf(ctx, c.ID, c.Stores, from, to, need)
	if err != nil {
		return false, err
	}
	raw, _ := json.Marshal(d)
	made := false
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `INSERT INTO geo_city_reports (plaza_id, month, data) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`,
			c.ID, from.Format("2006-01-02"), raw)
		if err != nil || tag.RowsAffected() == 0 || d.Skip != "" {
			return err
		}
		cityURL := ""
		if mall := a.mallOrigin(""); mall != "" {
			cityURL = mall + cityPath("mall", c.Country, c.Slug, "")
		}
		in := cityDraft(c.Name, from, d, cityURL)
		in.Country, in.PlazaID = c.Country, c.ID
		if err := tx.QueryRow(ctx, `SELECT id FROM news_sections WHERE active AND scope = 'country'
			ORDER BY (code = 'local') DESC, sort, id LIMIT 1`).Scan(&in.SectionID); err != nil {
			if isNoRows(err) {
				return nil // no section to put it in: the numbers are kept
			}
			return err
		}
		if err := a.cleanNews(ctx, tx, &in); err != nil {
			return err
		}
		sec, err := newsSection(ctx, tx, in.SectionID)
		if err != nil {
			return err
		}
		body, _ := json.Marshal(in.Body)
		impact, _ := json.Marshal(in.Impact)
		sources, _ := json.Marshal(in.Sources)
		facts, _ := json.Marshal(in.Facts)
		var id int64
		if err := tx.QueryRow(ctx, `INSERT INTO news_articles (kind, lang, title, dek, body, impact, section_id, scope, country, plaza_id,
				comment_mode, comment_days, sources, facts, byline, search)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) RETURNING id`,
			in.Kind, in.Lang, in.Title, in.Dek, body, impact, in.SectionID, in.Scope, in.Country, in.PlazaID,
			sec.CommentMode, newsCommentDays, sources, facts, cityDataByline, strings.TrimSpace(in.Title+" "+in.Dek)).Scan(&id); err != nil {
			return err
		}
		made = true
		_, err = tx.Exec(ctx, `UPDATE geo_city_reports SET article_id=$3 WHERE plaza_id=$1 AND month=$2`, c.ID, from.Format("2006-01-02"), id)
		return err
	})
	return made, err
}
