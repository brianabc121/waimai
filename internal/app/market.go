package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/keep"
)

// 二手闲置 (docs/SECONDHAND_JOBS_DESIGN.md §6): a customer who has had an
// order lists something of their own, to sell or give away, for people near
// to find; they talk about it in a conversation of the listing (deals.go,
// market_deal.go), meet and pay in person. The price is only shown: nothing
// is paid here (§16.6). Where it is stays on the server: the area's name and
// a point some hundred metres off are what anyone sees (§10).

const (
	marketPhotosMax = 9
	marketPageSize  = 20
	// marketNearKm is what the mall's card counts and the channel starts
	// with (§5.1); marketCityKm is "全城"
	marketNearKm = 10
	marketCityKm = 50
	// the shown point is this far from the real one, in a direction drawn at random (§10)
	marketBlurMin, marketBlurMax = 300.0, 500.0
	// a distance is said to a tenth of a kilometre, and never under half of one (§10)
	marketDistMinKm = 0.5
	// the middle price of the city is trusted from this many listings (§8.2)
	marketMedianMin = 3
	// the same picture on another account in these days holds a listing (§8.2)
	marketSamePhotoDays = 7
)

// MarketConditions are how worn a thing is (§6.3).
var MarketConditions = []string{"new", "like_new", "light", "worn", "broken"}

// marketHotCats are the kinds where a price far under the city's is how
// a scam starts ("低价引流", §8.2): phones, computers, cameras, game consoles.
var marketHotCats = []string{"phones", "computers"}

// usdRate is roughly how many of a currency make a US dollar: only to hold a
// listing above the platform's line for a look (§8.2, "约合 2,000 美元").
// A currency not here is never held for its price.
var usdRate = map[string]float64{
	"USD": 1, "PHP": 58, "SGD": 1.35, "MYR": 4.6, "THB": 35, "VND": 25000, "IDR": 16000, "KHR": 4100, "LAK": 21000, "MMK": 2100,
	"BND": 1.35, "CNY": 7.2, "HKD": 7.8, "MOP": 8, "TWD": 32, "JPY": 150, "KRW": 1380, "AUD": 1.5, "NZD": 1.7, "CAD": 1.37,
	"GBP": 0.79, "EUR": 0.92, "CHF": 0.88, "AED": 3.67, "SAR": 3.75, "QAR": 3.64, "INR": 84, "MXN": 18, "BRL": 5.5,
}

var (
	errListingNotFound = Err(http.StatusNotFound, "LISTING_NOT_FOUND", "no such listing")
	errMarketView      = Err(http.StatusForbidden, "MARKET_VIEW_ONLY", "listing things here is not open in this country yet")
	errMarketOff       = Err(http.StatusForbidden, "MARKET_OFF", "the second-hand market is not open in this country")
	errMarketNoPlace   = Err(http.StatusUnprocessableEntity, "MARKET_NO_PLACE", "the place is not in a city of the platform")
	errListingRepeat   = Err(http.StatusConflict, "LISTING_REPEAT", "the same thing was listed in the last 24 hours")
	errListingFolded   = Err(http.StatusConflict, "LISTING_FOLDED", "the listing is hidden after reports until the platform decides")
	errListingEnded    = Err(http.StatusConflict, "LISTING_ENDED", "the listing has ended")
)

func errMarketPhone(prefix string) *Error {
	e := Err(http.StatusForbidden, "MARKET_PHONE", "only numbers of this country list things and start conversations here")
	e.Details = map[string]any{"prefix": prefix}
	return e
}

func errMarketStopped(until time.Time) *Error {
	e := Err(http.StatusForbidden, "MARKET_STOPPED", "you cannot list things nor start conversations for now")
	if until.Year() < 9000 {
		e.Details = map[string]any{"until": until}
	} else {
		e.Details = map[string]any{"forever": true}
	}
	return e
}

// marketBanned are the words of the things not to be sold (§6.3), by the
// number of the list. The platform's word list applies on top.
var marketBanned = map[int][]string{
	1: {"毒品", "大麻", "冰毒", "摇头丸", "枪支", "手枪", "子弹", "弹药", "管制刀具", "军刀", "电击器", "防狼喷雾", "文物", "古董盗", "赃物",
		"marijuana", "cannabis", "cocaine", "shabu", "meth", "handgun", "pistol", "ammo", "ammunition", "bullets", "firearm", "taser"},
	2: {"处方药", "药品", "抗生素", "安眠药", "减肥药", "壮阳药", "保健品", "医疗器械", "香烟", "烟草", "电子烟", "雪茄", "白酒", "红酒", "洋酒", "啤酒",
		"prescription", "antibiotic", "sleeping pills", "viagra", "supplement", "cigarette", "tobacco", "vape", "ecig", "e cig", "cigar", "liquor", "whisky",
		"vodka", "beer"},
	3: {"活体", "宠物狗", "宠物猫", "幼犬", "幼猫", "猫咪出售", "狗狗出售", "鹦鹉", "乌龟", "仓鼠", "活鱼", "puppy", "puppies", "kitten", "live animal", "pet for sale"},
	4: {"身份证", "护照", "驾照", "银行卡", "信用卡", "电话卡", "手机卡", "sim卡", "靓号", "账号", "游戏号", "微信号出售", "实名",
		"passport", "id card", "drivers license", "bank card", "credit card", "sim card", "account"},
	5: {"礼品卡", "充值卡", "购物卡", "购物券", "代金券", "门票", "演唱会票", "车票", "机票", "船票", "gift card", "load card", "voucher", "ticket", "airfare"},
	6: {"换汇", "兑换", "汇率", "人民币兑", "比索兑", "usdt", "比特币", "虚拟币", "加密货币", "代购", "代付", "签证代办", "办签证", "移民中介", "贷款", "借贷",
		"money change", "money changer", "forex", "bitcoin", "crypto", "visa assist", "visa assistance", "loan"},
	7: {"出租", "转租", "合租", "租房", "房屋出租", "二手车", "汽车转让", "摩托车转让", "店铺转让", "门面转让", "代驾", "家政服务",
		"for rent", "room for rent", "car for sale", "secondhand car", "second hand car", "shop for takeover"},
	8:  {"自制食品", "手工食品", "家常菜", "便当外卖", "饺子出售", "母乳", "已开封", "homemade food", "breast milk", "meal prep"},
	9:  {"高仿", "仿品", "a货", "复刻", "原单", "假货", "召回", "replica", "fake brand", "counterfeit", "recalled"},
	10: {"成人用品", "情趣", "二手内衣", "原味", "sex toy", "adult toy", "used underwear"},
}

// marketBannedOK read like the words above and are something else: the
// hot pot "shabu shabu" (review 5b80f72 B25-1).
var marketBannedOK = []string{"shabu shabu"}

// marketBannedIn says which kind of thing not to sell the words are about,
// and the words found; 0 when none. Words in Latin letters are found only
// as whole words (readList).
func marketBannedIn(text string) (int, []string) {
	n := readList(text).without(marketBannedOK)
	for _, k := range []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10} {
		if w := wordsIn(n, marketBanned[k]); len(w) > 0 {
			return k, w
		}
	}
	return 0, nil
}

func errListingBanned(kind int, words []string) *Error {
	e := Err(http.StatusUnprocessableEntity, "LISTING_BANNED", "this cannot be sold here")
	e.Details = map[string]any{"kind": kind, "words": words}
	return e
}

// ---- where it is ----

// blurPoint moves a person's point 300–500 m (§10). How far and which way
// come from the server's secret, who it is (owner: "hire:12") and where (to
// about 100 m), never drawn afresh: the same person at the same place shows
// the same offset in every post, so many posts cannot be put together to
// find the real place (docs/SECURITY_REVIEW_NEW_MODULES.md R30).
func (a *App) blurPoint(owner string, lat, lng float64) (float64, float64) {
	const cell = 0.001
	m := hmac.New(sha256.New, a.Secret)
	fmt.Fprintf(m, "blur-point:%s:%d:%d", owner, int64(math.Floor(lat/cell)), int64(math.Floor(lng/cell)))
	sum := m.Sum(nil)
	u1 := float64(binary.BigEndian.Uint32(sum[0:4])) / math.MaxUint32
	u2 := float64(binary.BigEndian.Uint32(sum[4:8])) / math.MaxUint32
	d := marketBlurMin + u1*(marketBlurMax-marketBlurMin)
	ang := u2 * 2 * math.Pi
	dLat := d * math.Cos(ang) / 111320
	dLng := d * math.Sin(ang) / (111320 * math.Max(math.Cos(lat*math.Pi/180), 0.2))
	return lat + dLat, lng + dLng
}

// shownKm is the distance said to a reader, from the shown point (§10): to a
// tenth of a kilometre, never under half of one. The real point is never
// used, so no number of readers can find it from the distances.
func shownKm(from LatLng, lat, lng float64) float64 {
	km := metresBetween(from, LatLng{lat, lng}) / 1000
	km = math.Round(km*10) / 10
	return math.Max(km, marketDistMinKm)
}

// ---- the listing a seller writes ----

// ListingIn is what a seller fills in (§6.3).
type ListingIn struct {
	Category    string      `json:"category"`
	Title       string      `json:"title"`
	Body        string      `json:"body"`
	Lang        string      `json:"lang"`
	Condition   string      `json:"condition"`
	Price       int64       `json:"price"`
	Free        bool        `json:"free"`
	Haggle      bool        `json:"haggle"`
	Deliver     bool        `json:"deliver"`
	DeliverNote string      `json:"deliver_note"`
	LeavingOn   string      `json:"leaving_on"`
	Photos      []PostPhoto `json:"photos"`
	Lat         float64     `json:"lat"`
	Lng         float64     `json:"lng"`
	Area        string      `json:"area"`
	// what makes it complete for 推一推 (docs/LISTING_ADS_DESIGN.md TG84):
	// where to meet (见面点), what it cost new, the month it was bought
	// (YYYY-MM); none needed to post
	MeetNote  string `json:"meet_note"`
	OrigPrice int64  `json:"orig_price,omitempty"`
	BoughtOn  string `json:"bought_on,omitempty"`
}

func (in *ListingIn) clean(cats []string) error {
	in.Title = strings.TrimSpace(in.Title)
	in.Body = strings.TrimSpace(in.Body)
	in.DeliverNote = strings.TrimSpace(in.DeliverNote)
	in.Area = strings.TrimSpace(in.Area)
	in.LeavingOn = strings.TrimSpace(in.LeavingOn)
	in.MeetNote = strings.TrimSpace(in.MeetNote)
	in.BoughtOn = strings.TrimSpace(in.BoughtOn)
	if !IsLang(in.Lang) {
		in.Lang = ""
	}
	switch {
	case in.Title == "" || utf8.RuneCountInString(in.Title) > 30:
		return ErrValidation("a title of 1 to 30 characters")
	case utf8.RuneCountInString(in.Body) > 1000:
		return ErrValidation("the description is at most 1000 characters")
	case !slices.Contains(cats, in.Category):
		return ErrValidation("pick a kind")
	case !slices.Contains(MarketConditions, in.Condition):
		return ErrValidation("say how worn it is")
	case len(in.Photos) == 0:
		return ErrValidation("add a picture or more")
	case len(in.Photos) > marketPhotosMax:
		return ErrValidation(fmt.Sprintf("at most %d pictures", marketPhotosMax))
	case !validLatLng(LatLng{in.Lat, in.Lng}):
		return ErrValidation("say where it is")
	case utf8.RuneCountInString(in.Area) > 60 || utf8.RuneCountInString(in.DeliverNote) > 60 || utf8.RuneCountInString(in.MeetNote) > 60:
		return ErrValidation("the place is at most 60 characters")
	case in.OrigPrice < 0 || in.OrigPrice > 1e13:
		return ErrValidation("what it cost new, or nothing")
	}
	if in.BoughtOn != "" {
		d, err := time.Parse("2006-01", in.BoughtOn)
		if err != nil || d.After(time.Now()) || d.Year() < 1950 {
			return ErrValidation("the month it was bought (YYYY-MM), not after this one")
		}
	}
	// a price, or given away: never "ask me" (§6.3, Q12)
	if in.Free {
		in.Price, in.Haggle = 0, false
	} else if in.Price <= 0 || in.Price > 1e13 {
		return ErrValidation("put a price, or give it away")
	}
	if !in.Deliver {
		in.DeliverNote = ""
	}
	if in.LeavingOn != "" {
		d, err := time.Parse("2006-01-02", in.LeavingOn)
		if err != nil || d.Before(time.Now().AddDate(0, 0, -1)) || d.After(time.Now().AddDate(1, 0, 0)) {
			return ErrValidation("the day of leaving is within a year from today")
		}
	}
	return nil
}

// marketWriter is a seller as the checks see them.
type marketWriter struct {
	*writerState
	offUntil *time.Time
	sold     int
	listed   int // listings that went out before
}

// level is the seller's level in the market (§9): new until a week old and
// a first sale, limited a while after a decision against them.
func (w *marketWriter) level(cr CommunityRules) string {
	if w.struckAt != nil && time.Since(*w.struckAt) < time.Duration(cr.LimitedDays)*24*time.Hour {
		return "limited"
	}
	if time.Since(w.joined) < 7*24*time.Hour || w.sold == 0 {
		return "new"
	}
	return "normal"
}

func (a *App) marketWriter(ctx context.Context, q Querier, customerID int64) (*marketWriter, error) {
	w, err := a.writer(ctx, q, customerID)
	if err != nil {
		return nil, err
	}
	mw := &marketWriter{writerState: w}
	err = q.QueryRow(ctx, `SELECT p.market_off_until,
			(SELECT count(*) FROM market_listings WHERE customer_id=$1 AND phase='sold'),
			(SELECT count(*) FROM market_listings WHERE customer_id=$1 AND published_at IS NOT NULL)
		FROM community_profiles p WHERE p.customer_id=$1`, customerID).Scan(&mw.offUntil, &mw.sold, &mw.listed)
	if mw.offUntil != nil && !mw.offUntil.After(time.Now()) {
		mw.offUntil = nil
	}
	return mw, err
}

// marketPlace is the city and country of a point: a listing needs one.
func (a *App) marketPlace(ctx context.Context, q Querier, at LatLng) (*plazaInfo, error) {
	id, _, err := a.customerPlaza(ctx, q, 0, &at)
	if err != nil {
		return nil, err
	}
	if id == 0 {
		return nil, errMarketNoPlace
	}
	p, err := loadPlaza(ctx, q, id)
	if err == errPlazaNotFound {
		return nil, errMarketNoPlace
	}
	return p, err
}

// MarketForm is what the form of a listing needs (§6.3): the kinds, the
// money of the place, and what is missing before the customer can list.
type MarketForm struct {
	Categories []string `json:"categories"`
	Conditions []string `json:"conditions"`
	Currency   string   `json:"currency"`
	Country    string   `json:"country"`
	Market     string   `json:"market"` // open, view, off
	// Need: what to do first: age, rules, name, order, phone, stopped
	Need     []string   `json:"need"`
	AgeMin   int        `json:"age_min"`
	Prefix   string     `json:"phone_prefix,omitempty"`
	Stopped  *time.Time `json:"stopped_until,omitempty"`
	Level    string     `json:"level"`
	Live     int        `json:"live"`
	LiveMax  int        `json:"live_max"`
	Today    int        `json:"today"`
	TodayMax int        `json:"today_max"`
	// Held: the next one is looked at first (a new seller's first few)
	Held bool `json:"held"`
	// Fill: "帮我填" can be offered (§7.1)
	Fill bool `json:"fill"`
}

// MarketFormOf answers the form for a customer at a place.
func (a *App) MarketFormOf(ctx context.Context, customerID int64, at *LatLng) (*MarketForm, error) {
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &MarketForm{Categories: slices.Clone(rules.MarketCategories), Conditions: MarketConditions, Need: []string{}, Market: "view"}
	country := ""
	if at != nil && validLatLng(*at) {
		if p, err := a.marketPlace(ctx, a.DB, *at); err == nil {
			country = p.Country
		} else if err != errMarketNoPlace {
			return nil, err
		}
	}
	if country == "" {
		// where they last ordered
		if err := a.DB.QueryRow(ctx, `SELECT coalesce(b.country_code, '') FROM orders o JOIN branches b ON b.id = o.branch_id
			WHERE o.customer_id=$1 ORDER BY o.created_at DESC LIMIT 1`, customerID).Scan(&country); err != nil && !isNoRows(err) {
			return nil, err
		}
	}
	if country == "" {
		country = "PH"
	}
	c, err := a.channelCountry(ctx, country)
	if err != nil {
		return nil, err
	}
	out.Country, out.Market, out.Currency, out.AgeMin = c.Code, c.Market, CurrencyOf(c.Code), max(c.MarketAge, cr.AgeMin)
	w, err := a.marketWriter(ctx, a.DB, customerID)
	if err != nil {
		return nil, err
	}
	if !w.ageOK || w.ageMin < out.AgeMin {
		out.Need = append(out.Need, "age")
	}
	if !w.rulesOK {
		out.Need = append(out.Need, "rules")
	}
	if strings.TrimSpace(w.nickname) == "" {
		out.Need = append(out.Need, "name")
	}
	if !w.hasOrder {
		out.Need = append(out.Need, "order")
	}
	if c.LocalPhone && !phoneIn(w.phone, c.Code) {
		out.Need = append(out.Need, "phone")
		out.Prefix = "+" + dialCodes[c.Code]
	}
	if w.offUntil != nil || w.off || w.muted != nil {
		out.Need = append(out.Need, "stopped")
		out.Stopped = w.offUntil
		if out.Stopped == nil {
			out.Stopped = w.muted
		}
	}
	out.Level = w.level(cr)
	out.LiveMax, out.TodayMax = rules.ListingsLive.of(out.Level), rules.ListingsDay.of(out.Level)
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status IN ('pending', 'published', 'folded') AND phase IN ('selling', 'reserved')),
			count(*) FILTER (WHERE created_at > now() - interval '1 day') FROM market_listings WHERE customer_id=$1`, customerID).
		Scan(&out.Live, &out.Today); err != nil {
		return nil, err
	}
	out.Held = w.listed < rules.MarketNewHeld || out.Level == "limited"
	out.Fill = a.marketFillModel(cr, rules) != ""
	return out, nil
}

// SavedListing is what a write did.
type SavedListing struct {
	ID     int64    `json:"id"`
	Status string   `json:"status"`
	Flags  []string `json:"flags"`
}

// listingPhotos checks the pictures are the seller's own uploads, and
// returns their tokens for the checks of the same picture.
func listingPhotos(ctx context.Context, q Querier, customerID int64, in []PostPhoto) ([]PostPhoto, []string, error) {
	out := []PostPhoto{}
	var tokens []string
	for _, p := range in {
		m := postPhotoRe.FindStringSubmatch(p.URL)
		if m == nil {
			return nil, nil, ErrValidation("a picture is not one uploaded here")
		}
		var ok bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM post_photos WHERE token=$1 AND customer_id=$2)`, m[1], customerID).Scan(&ok); err != nil {
			return nil, nil, err
		}
		if !ok {
			return nil, nil, ErrValidation("a picture is not one uploaded here")
		}
		if slices.Contains(tokens, m[1]) {
			continue
		}
		tokens = append(tokens, m[1])
		out = append(out, PostPhoto{URL: p.URL, W: max(p.W, 0), H: max(p.H, 0)})
	}
	return out, tokens, nil
}

// photosElsewhere counts the other sellers of the last days whose listings
// show the same picture as one of these (§8.2: 同图多号).
func photosElsewhere(ctx context.Context, q Querier, customerID int64, tokens []string) (int, error) {
	if len(tokens) == 0 {
		return 0, nil
	}
	var n int
	err := q.QueryRow(ctx, `SELECT count(DISTINCT l.customer_id) FROM post_photos m
		JOIN post_photos o ON o.hash IS NOT NULL AND bit_count((o.hash # m.hash)::bit(64)) <= $3 AND o.customer_id <> $1
		JOIN market_listings l ON l.customer_id = o.customer_id AND l.created_at > now() - make_interval(days => $4)
			AND l.photos @> jsonb_build_array(jsonb_build_object('url', $5 || o.token))
		WHERE m.token = ANY($2) AND m.hash IS NOT NULL`, customerID, tokens, photoSameBits, marketSamePhotoDays, imagePath).Scan(&n)
	return n, err
}

// listedAgain says whether the seller listed the same thing in the last day:
// the same title, or the same picture, deleted since or not (§9).
func listedAgain(ctx context.Context, q Querier, customerID, except int64, key string, tokens []string) (bool, error) {
	var same bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM market_listings WHERE customer_id=$1 AND id <> $2 AND created_at > now() - interval '1 day'
			AND $3 <> '' AND same_key = $3)
		OR EXISTS (SELECT 1 FROM post_photos m JOIN post_photos o ON o.customer_id = $1 AND o.hash IS NOT NULL
				AND bit_count((o.hash # m.hash)::bit(64)) <= $5
			JOIN market_listings l ON l.customer_id = $1 AND l.id <> $2 AND l.created_at > now() - interval '1 day'
				AND l.photos @> jsonb_build_array(jsonb_build_object('url', $6 || o.token))
			WHERE m.token = ANY($4) AND m.hash IS NOT NULL)`, customerID, except, key, tokens, photoSameBits, imagePath).Scan(&same)
	return same, err
}

// marketMedian is the middle price of what is listed of a kind in a city
// now, and how many there are.
func marketMedian(ctx context.Context, q Querier, plazaID int64, cat, currency string, except int64) (int64, int, error) {
	rows, err := q.Query(ctx, `SELECT price FROM market_listings WHERE plaza_id=$1 AND category=$2 AND currency=$3 AND id <> $4
		AND NOT free AND status='published' AND phase IN ('selling', 'reserved', 'sold') AND created_at > now() - interval '90 days'
		ORDER BY price LIMIT 500`, plazaID, cat, currency, except)
	if err != nil {
		return 0, 0, err
	}
	prices, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil || len(prices) < marketMedianMin {
		return 0, len(prices), err
	}
	m := prices[len(prices)/2]
	if len(prices)%2 == 0 {
		m = (prices[len(prices)/2-1] + prices[len(prices)/2]) / 2
	}
	return m, len(prices), nil
}

// listingCheck is what the checks of a listing found: why it waits for the platform (§8.2).
type listingCheck struct {
	flags []string
	words *TextCheck
}

func (c *listingCheck) held() bool { return len(c.flags) > 0 }

// checkListing runs the checks of §6.3 and §8.2 that hold a listing or turn it back.
func (a *App) checkListing(ctx context.Context, tx pgx.Tx, rules ChannelRules, cr CommunityRules, w *marketWriter, place *plazaInfo,
	customerID, id int64, in *ListingIn, currency string, tokens []string) (*listingCheck, error) {
	text := in.Title + "\n" + in.Body + "\n" + in.Area + "\n" + in.DeliverNote + "\n" + in.MeetNote
	if k, words := marketBannedIn(text); k > 0 {
		return nil, errListingBanned(k, words)
	}
	tc, err := a.checkText(ctx, text, false)
	if err != nil {
		return nil, err
	}
	switch {
	case tc.Contact != "":
		return nil, errContact(tc.Contact)
	case tc.Block:
		return nil, errBlocked(tc.BlockRule)
	}
	if _, link := dealRisk(text); link {
		return nil, errContact("link")
	}
	again, err := listedAgain(ctx, tx, customerID, id, sameKey(in.Title, 2), tokens)
	if err != nil {
		return nil, err
	}
	if again {
		return nil, errListingRepeat
	}
	out := &listingCheck{words: tc, flags: []string{}}
	add := func(f string) {
		if !slices.Contains(out.flags, f) {
			out.flags = append(out.flags, f)
		}
	}
	if tc.Held || tc.Rude {
		add("words")
	}
	if w.listed < rules.MarketNewHeld {
		add("new_seller")
	}
	if w.level(cr) == "limited" {
		add("struck")
	}
	if place.State() == "strict" {
		add("strict")
	}
	if r, ok := usdRate[currency]; ok && !in.Free && float64(in.Price)/100/r > float64(rules.MarketHighUSD) {
		add("high_price")
	}
	if !in.Free && slices.Contains(marketHotCats, in.Category) {
		m, _, err := marketMedian(ctx, tx, place.ID, in.Category, currency, id)
		if err != nil {
			return nil, err
		}
		if m > 0 && in.Price*100 < m*int64(rules.MarketLowPct) {
			add("low_price")
		}
	}
	n, err := photosElsewhere(ctx, tx, customerID, tokens)
	if err != nil {
		return nil, err
	}
	if n >= 1 {
		add("same_photo")
	}
	return out, nil
}

// mayList checks the customer may list now (§6.3, §9, §11): the gate of the
// community, an order, the country, the number, the platform's decisions,
// the city's state and the counts of the day.
func (a *App) mayList(ctx context.Context, tx pgx.Tx, rules ChannelRules, cr CommunityRules, customerID int64, at LatLng, isNew bool) (*marketWriter, *plazaInfo, ChannelCountry, error) {
	var c ChannelCountry
	if cr.Paused {
		return nil, nil, c, errCommunityPaused
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('market:' || $1::bigint::text))`, customerID); err != nil {
		return nil, nil, c, err
	}
	w, err := a.marketWriter(ctx, tx, customerID)
	if err != nil {
		return nil, nil, c, err
	}
	place, err := a.marketPlace(ctx, tx, at)
	if err != nil {
		return nil, nil, c, err
	}
	if c, err = a.channelCountry(ctx, place.Country); err != nil {
		return nil, nil, c, err
	}
	switch c.Market {
	case "off":
		return nil, nil, c, errMarketOff
	case "view":
		return nil, nil, c, errMarketView
	}
	var need []string
	ageMin := max(c.MarketAge, cr.AgeMin)
	if !w.ageOK || w.ageMin < ageMin {
		need = append(need, "age")
	}
	if !w.rulesOK {
		need = append(need, "rules")
	}
	if strings.TrimSpace(w.nickname) == "" {
		need = append(need, "name")
	}
	switch {
	case w.off:
		return nil, nil, c, errCommunityOff
	case len(need) > 0:
		e := errGate(need...)
		e.Details = map[string]any{"need": need, "age_min": ageMin}
		return nil, nil, c, e
	case !w.hasOrder:
		return nil, nil, c, errNeedOrder
	case w.offUntil != nil:
		return nil, nil, c, errMarketStopped(*w.offUntil)
	case w.muted != nil:
		return nil, nil, c, errMuted(*w.muted)
	case c.LocalPhone && !phoneIn(w.phone, c.Code):
		return nil, nil, c, errMarketPhone("+" + dialCodes[c.Code])
	case place.State() == "readonly":
		return nil, nil, c, errPlazaReadonly(place.Name)
	}
	if isNew {
		lvl := w.level(cr)
		var live, today int
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status IN ('pending', 'published', 'folded') AND phase IN ('selling', 'reserved')),
				count(*) FILTER (WHERE created_at > now() - interval '1 day') FROM market_listings WHERE customer_id=$1`, customerID).Scan(&live, &today); err != nil {
			return nil, nil, c, err
		}
		if live >= rules.ListingsLive.of(lvl) {
			return nil, nil, c, errDailyLimit("listings_live", rules.ListingsLive.of(lvl))
		}
		if today >= rules.ListingsDay.of(lvl) {
			return nil, nil, c, errDailyLimit("listings", rules.ListingsDay.of(lvl))
		}
	}
	return w, place, c, nil
}

// CreateListing puts a listing up, or holds it for the platform (§6.3, §8.2).
func (a *App) CreateListing(ctx context.Context, customerID int64, in ListingIn, idemKey string) (*SavedListing, error) {
	return a.writeListing(ctx, customerID, 0, in, idemKey)
}

// EditListing changes a listing; it is checked again. A change of price
// counts as an update (§6.6).
func (a *App) EditListing(ctx context.Context, customerID, id int64, in ListingIn) (*SavedListing, error) {
	return a.writeListing(ctx, customerID, id, in, "")
}

func (a *App) writeListing(ctx context.Context, customerID, id int64, in ListingIn, idemKey string) (*SavedListing, error) {
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	if err := in.clean(rules.MarketCategories); err != nil {
		return nil, err
	}
	if err := a.syncPlazas(ctx); err != nil {
		return nil, err
	}
	out := &SavedListing{Flags: []string{}}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("market_listing:%d", customerID)
		if id == 0 {
			if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), out); err != nil || replayed {
				return err
			}
		}
		var old struct {
			status, phase string
			lat, lng      float64
			slat, slng    float64
			price         int64
			free          bool
			currency      string
		}
		if id != 0 {
			err := tx.QueryRow(ctx, `SELECT status, phase, lat, lng, shown_lat, shown_lng, price, free, currency FROM market_listings
				WHERE id=$1 AND customer_id=$2 FOR UPDATE`, id, customerID).
				Scan(&old.status, &old.phase, &old.lat, &old.lng, &old.slat, &old.slng, &old.price, &old.free, &old.currency)
			if isNoRows(err) {
				return errListingNotFound
			}
			if err != nil {
				return err
			}
			switch {
			case old.status == "folded":
				return errListingFolded
			case old.status == "removed" || old.status == "deleted":
				return errListingNotFound
			case old.phase == "sold" || old.phase == "off" || old.phase == "expired":
				return errListingEnded
			}
		}
		w, place, c, err := a.mayList(ctx, tx, rules, cr, customerID, LatLng{in.Lat, in.Lng}, id == 0)
		if err != nil {
			return err
		}
		photos, tokens, err := listingPhotos(ctx, tx, customerID, in.Photos)
		if err != nil {
			return err
		}
		currency := CurrencyOf(c.Code)
		if currency == "" {
			currency = "USD"
		}
		chk, err := a.checkListing(ctx, tx, rules, cr, w, place, customerID, id, &in, currency, tokens)
		if err != nil {
			return err
		}
		status := "published"
		if chk.held() {
			status = "pending"
		}
		// one waiting keeps waiting; one out stays out unless the change needs a look
		if id != 0 && old.status == "pending" {
			status = "pending"
		}
		slat, slng := old.slat, old.slng
		if id == 0 || metresBetween(LatLng{old.lat, old.lng}, LatLng{in.Lat, in.Lng}) > 50 {
			slat, slng = a.blurPoint(fmt.Sprintf("market:%d", customerID), in.Lat, in.Lng)
		}
		var leaving *string
		if in.LeavingOn != "" {
			leaving = &in.LeavingOn
		}
		photosJSON, _ := json.Marshal(photos)
		key := sameKey(in.Title, 2)
		var orig *int64
		if in.OrigPrice > 0 {
			orig = &in.OrigPrice
		}
		var bought *string
		if in.BoughtOn != "" {
			b := in.BoughtOn + "-01"
			bought = &b
		}
		if id == 0 {
			err = tx.QueryRow(ctx, `INSERT INTO market_listings (customer_id, plaza_id, country_code, category, title, body, lang, condition, price, currency,
					free, haggle, deliver, deliver_note, leaving_on, photos, lat, lng, area, shown_lat, shown_lng, status, held, flags, same_key, idem_key,
					expires_at, published_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,
					now() + make_interval(days => $27), CASE WHEN $22 = 'published' THEN now() END) RETURNING id`,
				customerID, place.ID, c.Code, in.Category, in.Title, in.Body, in.Lang, in.Condition, in.Price, currency,
				in.Free, in.Haggle, in.Deliver, in.DeliverNote, leaving, photosJSON, in.Lat, in.Lng, in.Area, slat, slng,
				status, status == "pending", chk.flags, key, idemKey, rules.ListingDays).Scan(&id)
		} else {
			_, err = tx.Exec(ctx, `UPDATE market_listings SET plaza_id=$3, country_code=$4, category=$5, title=$6, body=$7, lang=$8, condition=$9, price=$10,
					currency=$11, free=$12, haggle=$13, deliver=$14, deliver_note=$15, leaving_on=$16, photos=$17, lat=$18, lng=$19, area=$20,
					shown_lat=$21, shown_lng=$22, status=$23, held=$24, flags=$25, same_key=$26, updated_at=now(),
					published_at = CASE WHEN $23 = 'published' THEN coalesce(published_at, now()) ELSE published_at END
				WHERE id=$1 AND customer_id=$2`, id, customerID, place.ID, c.Code, in.Category, in.Title, in.Body, in.Lang, in.Condition, in.Price,
				currency, in.Free, in.Haggle, in.Deliver, in.DeliverNote, leaving, photosJSON, in.Lat, in.Lng, in.Area, slat, slng,
				status, status == "pending", chk.flags, key)
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE market_listings SET meet_note = $2, orig_price = $3, bought_on = $4::date WHERE id = $1`,
			id, in.MeetNote, orig, bought); err != nil {
			return err
		}
		if old.status != "" && (in.Price != old.price || in.Free != old.free || currency != old.currency) {
			// a new price counts as an update: its days start again (§6.6)
			if _, err := tx.Exec(ctx, `UPDATE market_listings SET expires_at = greatest(expires_at, now() + make_interval(days => $2)), reminded_at=NULL
				WHERE id=$1`, id, rules.ListingDays); err != nil {
				return err
			}
			cheaper := currency == old.currency && !old.free && (in.Free || in.Price < old.price)
			if cheaper && status == "published" && old.status == "published" {
				if err := listingCheaper(ctx, tx, id, customerID, in.Title, currency, old.price, in.Price, in.Free); err != nil {
					return err
				}
			}
		}
		out.ID, out.Status, out.Flags = id, status, chk.flags
		if out.Flags == nil {
			out.Flags = []string{}
		}
		if err := a.afterListingWrite(ctx, tx, rules, cr, id, customerID, status, chk); err != nil {
			return err
		}
		afterCommit(tx, forgetMarketHome)
		if idemKey != "" && old.status == "" {
			return idemSave(ctx, tx, scope, idemKey, out)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// afterListingWrite opens the listing's case: held, it waits for the
// platform; out, a watched word puts it in the queue, the model reads it,
// and one in ten is looked at (§8.1, §8.2).
func (a *App) afterListingWrite(ctx context.Context, tx pgx.Tx, rules ChannelRules, cr CommunityRules, id, customerID int64, status string, chk *listingCheck) error {
	words := flagWords(chk.flags, chk.words)
	switch {
	case status == "pending":
		if _, err := openCase(ctx, tx, caseIn{Kind: "listing", ID: id, CustomerID: customerID, Source: "prereview", Priority: 2, Words: words}); err != nil {
			return err
		}
	case rules.MarketSamplePct > 0 && rand.IntN(100) < rules.MarketSamplePct:
		if _, err := openCase(ctx, tx, caseIn{Kind: "listing", ID: id, CustomerID: customerID, Source: "sample", Priority: 3}); err != nil {
			return err
		}
	}
	if a.aiReviewOn(cr) {
		return enqueue(ctx, tx, "community_review", communityReviewJob{Kind: "listing", ID: id})
	}
	return nil
}

// ---- what the seller does with it ----

// ListingPhaseIn is the seller's switch (§6.6): selling, reserved, sold
// (to one of those who talked about it, or elsewhere), or taken off.
type ListingPhaseIn struct {
	Phase string `json:"phase"`
	// SoldTo: the conversation of the buyer; 0 sold elsewhere
	SoldTo int64 `json:"sold_to_thread"`
}

// SetListingPhase moves a listing. Sold or taken off, its conversations
// close some days later (§6.4); a reserved one goes back to selling.
func (a *App) SetListingPhase(ctx context.Context, customerID, id int64, in ListingPhaseIn) error {
	if !slices.Contains([]string{"selling", "reserved", "sold", "off"}, in.Phase) {
		return ErrValidation("unknown phase")
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var status, phase, title string
		err := tx.QueryRow(ctx, `SELECT status, phase, title FROM market_listings WHERE id=$1 AND customer_id=$2 FOR UPDATE`, id, customerID).Scan(&status, &phase, &title)
		if isNoRows(err) || status == "removed" || status == "deleted" {
			return errListingNotFound
		}
		if err != nil {
			return err
		}
		if phase == in.Phase {
			return nil
		}
		switch {
		case phase == "sold" || phase == "off" || phase == "expired":
			return errListingEnded
		case status == "folded" && in.Phase != "off" && in.Phase != "sold":
			return errListingFolded
		}
		var soldTo *int64
		if in.Phase == "sold" && in.SoldTo != 0 {
			var buyer int64
			if err := tx.QueryRow(ctx, `SELECT customer_id FROM deal_threads WHERE id=$1 AND listing_id=$2`, in.SoldTo, id).Scan(&buyer); isNoRows(err) {
				return ErrValidation("pick one of those who talked about it")
			} else if err != nil {
				return err
			}
			soldTo = &buyer
		}
		if _, err := tx.Exec(ctx, `UPDATE market_listings SET phase=$2, sold_to=$3, sold_at = CASE WHEN $2 = 'sold' THEN now() END, updated_at=now()
			WHERE id=$1`, id, in.Phase, soldTo); err != nil {
			return err
		}
		if in.Phase == "sold" || in.Phase == "off" {
			if err := a.endListingDeals(ctx, tx, rules, id, in.Phase, soldTo); err != nil {
				return err
			}
		}
		afterCommit(tx, forgetMarketHome)
		return nil
	})
	return err
}

// endListingDeals tells each conversation of a listing that it ended, and
// closes them some days later (§6.4).
func (a *App) endListingDeals(ctx context.Context, tx pgx.Tx, rules ChannelRules, listingID int64, how string, soldTo *int64) error {
	rows, err := tx.Query(ctx, `SELECT id FROM deal_threads WHERE listing_id=$1 AND (closes_at IS NULL OR closes_at > now())`, listingID)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	for _, tid := range ids {
		t, err := loadDealThread(ctx, tx, tid, true)
		if err != nil {
			return err
		}
		ev := how
		if how == "sold" && soldTo != nil && *soldTo == t.CustomerID {
			ev = "sold_you"
		}
		if _, err := a.postDeal(ctx, tx, t, dealMsg{Sender: "system", Kind: "event", Data: map[string]any{"event": ev}}); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE deal_threads SET closes_at = now() + make_interval(days => $2)
		WHERE listing_id=$1 AND (closes_at IS NULL OR closes_at > now() + make_interval(days => $2))`, listingID, rules.DealCloseDays)
	return err
}

// RenewListing keeps a listing up for another round of days (§6.6, Q11):
// one past its days comes back, one near the end goes on.
func (a *App) RenewListing(ctx context.Context, customerID, id int64) error {
	rules, err := a.channelRules(ctx)
	if err != nil {
		return err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var status, phase string
		var expires time.Time
		var lat, lng float64
		err := tx.QueryRow(ctx, `SELECT status, phase, expires_at, lat, lng FROM market_listings WHERE id=$1 AND customer_id=$2 FOR UPDATE`, id, customerID).
			Scan(&status, &phase, &expires, &lat, &lng)
		if isNoRows(err) || status == "removed" || status == "deleted" {
			return errListingNotFound
		}
		if err != nil {
			return err
		}
		if phase == "sold" || phase == "off" {
			return errListingEnded
		}
		if phase != "expired" && time.Until(expires) > 3*24*time.Hour {
			return Err(http.StatusConflict, "TOO_EARLY", "a listing is renewed in its last three days")
		}
		// one that ran out comes back on sale: as for a new one, a seller
		// the platform stopped, muted or kept out does not, nor past the
		// number on sale at once (review 5b80f72 B25-3)
		if phase == "expired" {
			w, _, _, err := a.mayList(ctx, tx, rules, cr, customerID, LatLng{lat, lng}, false)
			if err != nil {
				return err
			}
			var live int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM market_listings WHERE customer_id=$1 AND status IN ('pending', 'published', 'folded')
					AND phase IN ('selling', 'reserved')`, customerID).Scan(&live); err != nil {
				return err
			}
			if lvl := w.level(cr); live >= rules.ListingsLive.of(lvl) {
				return errDailyLimit("listings_live", rules.ListingsLive.of(lvl))
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE market_listings SET phase = CASE WHEN phase='expired' THEN 'selling' ELSE phase END,
				expires_at = now() + make_interval(days => $2), reminded_at = NULL, updated_at = now() WHERE id=$1`, id, rules.ListingDays); err != nil {
			return err
		}
		// its conversations that were to close stay open
		_, err = tx.Exec(ctx, `UPDATE deal_threads SET closes_at = NULL WHERE listing_id=$1 AND closes_at > now()`, id)
		afterCommit(tx, forgetMarketHome)
		return err
	})
}

// DeleteListing deletes a listing of the seller's; the platform keeps it 90
// days (§8.6) and its conversations can still be read.
func (a *App) DeleteListing(ctx context.Context, customerID, id int64) error {
	rules, err := a.channelRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var status, phase string
		err := tx.QueryRow(ctx, `SELECT status, phase FROM market_listings WHERE id=$1 AND customer_id=$2 FOR UPDATE`, id, customerID).Scan(&status, &phase)
		if isNoRows(err) || status == "deleted" {
			return errListingNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE market_listings SET status='deleted', gone_at=now(), updated_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE moderation_cases SET status='closed', closed_at=now(), note='卖家已删除'
			WHERE target_kind='listing' AND target_id=$1 AND status='open' AND NOT ('report' = ANY(sources))`, id); err != nil {
			return err
		}
		if phase == "selling" || phase == "reserved" {
			if err := a.endListingDeals(ctx, tx, rules, id, "off", nil); err != nil {
				return err
			}
		}
		afterCommit(tx, forgetMarketHome)
		return nil
	})
}

// TakeAllOff takes every listing of the seller off at once (回国清仓, §6.8).
func (a *App) TakeAllOff(ctx context.Context, customerID int64) (int, error) {
	rules, err := a.channelRules(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE market_listings SET phase='off', updated_at=now() WHERE customer_id=$1 AND phase IN ('selling', 'reserved')
			AND status NOT IN ('removed', 'deleted') RETURNING id`, customerID)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := a.endListingDeals(ctx, tx, rules, id, "off", nil); err != nil {
				return err
			}
		}
		n = len(ids)
		return nil
	})
	forgetMarketHome()
	return n, err
}

// ---- the channel ----

// ListingCard is a listing in a list (§6.1).
type ListingCard struct {
	ID        int64      `json:"id"`
	Title     string     `json:"title"`
	Category  string     `json:"category"`
	Condition string     `json:"condition"`
	Price     int64      `json:"price"`
	Currency  string     `json:"currency"`
	Free      bool       `json:"free"`
	Haggle    bool       `json:"haggle"`
	Deliver   bool       `json:"deliver"`
	Cover     *PostPhoto `json:"cover,omitempty"`
	Photos    int        `json:"photos"`
	Area      string     `json:"area"`
	// DistanceKm from the reader, to a tenth, never under half a kilometre
	DistanceKm *float64  `json:"distance_km,omitempty"`
	Phase      string    `json:"phase"`
	Leaving    *string   `json:"leaving_on,omitempty"`
	Seller     PostFace  `json:"seller"`
	At         time.Time `json:"at"`
	Wants      int       `json:"wants"`
	// Ad: it is at a place for an ad (推一推, docs/LISTING_ADS_DESIGN.md TG69)
	Ad *ListingAd `json:"ad,omitempty"`

	sellerID int64
	shown    LatLng
	country  string
	photos   []PostPhoto
	status   string
}

const listingCardCols = `l.id, l.customer_id, l.category, l.title, l.condition, l.price, l.currency, l.free, l.haggle, l.deliver, l.photos,
	l.area, l.shown_lat, l.shown_lng, l.phase, to_char(l.leaving_on, 'YYYY-MM-DD'), coalesce(l.published_at, l.created_at), l.wants, l.country_code, l.status`

// listingLiveSQL: a listing anyone can find (§6.6).
const listingLiveSQL = `l.status = 'published' AND l.phase IN ('selling', 'reserved') AND l.expires_at > now()`

func scanListingCard(r pgx.CollectableRow) (*ListingCard, error) {
	c := &ListingCard{}
	var photos []byte
	err := r.Scan(&c.ID, &c.sellerID, &c.Category, &c.Title, &c.Condition, &c.Price, &c.Currency, &c.Free, &c.Haggle, &c.Deliver, &photos,
		&c.Area, &c.shown[0], &c.shown[1], &c.Phase, &c.Leaving, &c.At, &c.Wants, &c.country, &c.status)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(photos, &c.photos)
	c.Photos = len(c.photos)
	if len(c.photos) > 0 {
		p := c.photos[0]
		c.Cover = &p
	}
	return c, nil
}

// dressListings fills in the sellers' faces.
func dressListings(ctx context.Context, q Querier, list []*ListingCard) error {
	ids := make([]int64, 0, len(list))
	for _, c := range list {
		ids = append(ids, c.sellerID)
	}
	faces, err := customerFaces(ctx, q, ids)
	if err != nil {
		return err
	}
	for _, c := range list {
		c.Seller = faces[c.sellerID]
	}
	return nil
}

// marketOffCountries are the countries where the platform switched the market off.
func (a *App) marketOffCountries(ctx context.Context) ([]string, error) {
	if err := a.loadChannels(ctx); err != nil {
		return nil, err
	}
	chanCache.mu.Lock()
	defer chanCache.mu.Unlock()
	out := []string{}
	for code, c := range chanCache.countries {
		if c.Market == "off" {
			out = append(out, code)
		}
	}
	return out, nil
}

// blockedSQL leaves out the listings of those the reader blocked or who
// blocked the reader (§13: 拉黑通用); $2 is the reader.
const blockedSQL = ` AND NOT EXISTS (SELECT 1 FROM customer_blocks k WHERE (k.customer_id = $2 AND k.blocked_id = l.customer_id)
	OR (k.customer_id = l.customer_id AND k.blocked_id = $2))`

// candidateCap is how many things a list of the channels reads at most.
var candidateCap = 2000

// candidateListings loads the live listings a place can see (near: where,
// by circleKm's rule; nil anywhere), with their distance from near's point
// when it looks within a circle.
func (a *App) candidateListings(ctx context.Context, viewer int64, near *nearRule, where string, args ...any) ([]*ListingCard, error) {
	off, err := a.marketOffCountries(ctx)
	if err != nil {
		return nil, err
	}
	all := append([]any{off, viewer}, args...)
	arg := func(x any) string { all = append(all, x); return fmt.Sprintf("$%d", len(all)) }
	box, order := near.sql("l.shown_lat", "l.shown_lng", arg)
	rows, err := a.DB.Query(ctx, `SELECT `+listingCardCols+` FROM market_listings l JOIN customers c ON c.id = l.customer_id AND c.closed_at IS NULL
		WHERE `+listingLiveSQL+` AND l.country_code <> ALL($1)`+blockedSQL+box+where+` ORDER BY `+order+`l.id DESC LIMIT `+arg(candidateCap), all...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanListingCard)
	if err != nil || near == nil || near.far {
		return list, err
	}
	for _, c := range list {
		d := shownKm(near.at, c.shown[0], c.shown[1])
		c.DistanceKm = &d
	}
	return list, nil
}

// ListingQuery is what the channel asks for (§6.1).
type ListingQuery struct {
	Viewer int64
	At     *LatLng
	Cat    string
	Q      string
	// Tab: near (default), new, free
	Tab string
	// the filter: a price range (minor units), how worn, how far, brought
	// to the door, 回国清仓
	MinPrice  int64
	MaxPrice  int64
	Condition string
	DistKm    int
	Deliver   bool
	Leaving   bool
	Offset    int
	// PlazaID: the city the plaza's channels are read in (PLAZA_RADIUS_DESIGN
	// §6.5): "全城" is its circle; Far what is past it, in its country
	PlazaID int64
	Far     bool
	// Ads: the list with its ads (推一推, docs/LISTING_ADS_DESIGN.md §5.1):
	// 附近 and a search in it; Seen the ads of the pages before (TG67)
	Ads  bool
	Seen []string
}

// ListingPage is a page of the channel.
type ListingPage struct {
	Listings []*ListingCard `json:"listings"`
	More     bool           `json:"more"`
	// Next: where the next page starts (an ad from further down makes a page longer, TG66)
	Next int      `json:"next"`
	Cats []string `json:"cats"`
	// Market: open, view or off where the reader is
	Market string `json:"market"`
}

// Listings lists the channel: near, newest, or given away; no guessing what
// someone likes (§6.1). Reserved ones come after the others.
func (a *App) Listings(ctx context.Context, q ListingQuery) (*ListingPage, error) {
	if q.Offset < 0 || q.Offset > 3000 {
		return nil, ErrValidation("offset out of range")
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return nil, err
	}
	km := q.DistKm
	if km <= 0 || km > marketCityKm {
		km = marketCityKm
	}
	where := ""
	args := []any{}
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args)+2)
	}
	if q.Cat != "" {
		where += ` AND l.category = ` + arg(q.Cat)
	}
	if q.Tab == "free" {
		where += ` AND l.free`
	}
	if q.MinPrice > 0 {
		where += ` AND NOT l.free AND l.price >= ` + arg(q.MinPrice)
	}
	if q.MaxPrice > 0 {
		where += ` AND l.price <= ` + arg(q.MaxPrice)
	}
	if slices.Contains(MarketConditions, q.Condition) {
		where += ` AND l.condition = ` + arg(q.Condition)
	}
	if q.Deliver {
		where += ` AND l.deliver`
	}
	if q.Leaving {
		where += ` AND l.leaving_on IS NOT NULL AND l.leaving_on >= current_date`
	}
	if s := strings.TrimSpace(q.Q); s != "" {
		like := "%" + strings.ReplaceAll(strings.ReplaceAll(s, "%", ""), "_", "") + "%"
		p := arg(like)
		where += ` AND (l.title ILIKE ` + p + ` OR l.body ILIKE ` + p + `)`
	}
	city, err := circleOf(ctx, a.DB, q.PlazaID)
	if err != nil {
		return nil, err
	}
	var list []*ListingCard
	switch {
	case city == nil && q.Far:
		list = []*ListingCard{}
	case city == nil:
		list, err = a.candidateListings(ctx, q.Viewer, nearOf(q.At, km).nearest(q.Tab != "new", q.At), where, args...)
	default:
		// in the city's country (§6.6); "附近" from the reader in its circle, else from its middle
		where += ` AND l.country_code = ` + arg(city.Country)
		from := city.origin(q.At)
		switch {
		case q.Far:
			// past the circle, the nearest first: what is in it does not crowd it out (review 2e50bcc M09)
			list, err = a.candidateListings(ctx, q.Viewer, &nearRule{at: *city.Center, km: city.RadiusKm, far: true, from: *from}, where, args...)
		case q.DistKm > 0:
			list, err = a.candidateListings(ctx, q.Viewer, nearOf(from, km).nearest(q.Tab != "new", from), where, args...)
		default:
			list, err = a.candidateListings(ctx, q.Viewer, nearOf(city.Center, city.RadiusKm).nearest(q.Tab != "new", from), where, args...)
		}
		for _, c := range list {
			d := shownKm(*from, c.shown[0], c.shown[1])
			c.DistanceKm = &d
		}
	}
	if err != nil {
		return nil, err
	}
	sort.SliceStable(list, func(i, j int) bool {
		x, y := list[i], list[j]
		if (x.Phase == "reserved") != (y.Phase == "reserved") {
			return y.Phase == "reserved"
		}
		if (q.Tab != "new" || q.Far) && x.DistanceKm != nil && y.DistanceKm != nil && *x.DistanceKm != *y.DistanceKm {
			return *x.DistanceKm < *y.DistanceKm
		}
		return x.At.After(y.At)
	})
	out := &ListingPage{Listings: []*ListingCard{}, Cats: slices.Clone(rules.MarketCategories), Market: "view"}
	if city != nil {
		c, err := a.channelCountry(ctx, city.Country)
		if err != nil {
			return nil, err
		}
		out.Market = c.Market
	} else if q.At != nil {
		if p, err := a.marketPlace(ctx, a.DB, *q.At); err == nil {
			c, err := a.channelCountry(ctx, p.Country)
			if err != nil {
				return nil, err
			}
			out.Market = c.Market
		} else if err != errMarketNoPlace {
			return nil, err
		}
	}
	if q.Offset < len(list) {
		end := min(q.Offset+marketPageSize, len(list))
		out.Listings = list[q.Offset:end]
		out.More, out.Next = end < len(list), end
		// ads on 附近 and a search in it, in the circle only (TG63, TG64)
		if q.Ads && (q.Tab == "" || q.Tab == "near") && !q.Far && city != nil {
			if out.Listings, err = a.marketAds(ctx, city.Country, q, list[q.Offset:], end-q.Offset); err != nil {
				return nil, err
			}
		}
	}
	return out, dressListings(ctx, a.DB, out.Listings)
}

// MarketHome is the channel's card in the mall (§5.1): how many things near,
// how many given away, the newest pictures.
type MarketHome struct {
	On     bool        `json:"on"`
	Market string      `json:"market"`
	Count  int         `json:"count"`
	Free   int         `json:"free"`
	Covers []PostPhoto `json:"covers"`
}

var marketHomes = keep.New[*MarketHome](jobsHomeFor, 5000)

// MarketHomeOf answers the card for a place; the numbers are kept ten minutes.
func (a *App) MarketHomeOf(ctx context.Context, at *LatLng, country string) (*MarketHome, error) {
	c, err := a.channelCountry(ctx, country)
	if err != nil {
		return nil, err
	}
	if c.Market == "off" {
		return &MarketHome{Market: "off", Covers: []PostPhoto{}}, nil
	}
	key := c.Code
	if at != nil {
		key += fmt.Sprintf(":%.2f:%.2f", at[0], at[1])
	}
	out, _, err := marketHomes.Get(ctx, key, func(ctx context.Context) (*MarketHome, error) { return a.marketHome(ctx, at, c) })
	return out, err
}

func (a *App) marketHome(ctx context.Context, at *LatLng, c ChannelCountry) (*MarketHome, error) {
	// with no place, the country's: never the whole world's (review 5b80f72 B25-9)
	where, args := "", []any{}
	if at == nil {
		where, args = ` AND l.country_code = $3`, append(args, c.Code)
	}
	list, err := a.candidateListings(ctx, 0, nearOf(at, marketNearKm), where, args...)
	if err != nil {
		return nil, err
	}
	out := &MarketHome{On: true, Market: c.Market, Count: len(list), Covers: []PostPhoto{}}
	for _, l := range list {
		if l.Free {
			out.Free++
		}
		if len(out.Covers) < 3 && l.Cover != nil {
			out.Covers = append(out.Covers, *l.Cover)
		}
	}
	return out, nil
}

// forgetMarketHome drops the cached cards (a listing changed, and tests).
func forgetMarketHome() { marketHomes.Forget(nil) }

// ---- one listing ----

// SellerCard is the seller as a listing shows them (§6.2).
type SellerCard struct {
	PostFace
	// Real: they finished an order on the platform (how many is not said)
	Real    bool      `json:"real"`
	Joined  time.Time `json:"joined_at"`
	Selling int       `json:"selling"`
	Sold    int       `json:"sold"`
	// ReplyMins: how long they take to answer, of their last conversations
	ReplyMins *int    `json:"reply_mins,omitempty"`
	Leaving   *string `json:"leaving_on,omitempty"`
	// what buyers said of them (§6.7): how many reviews, the good ones, the last three
	Reviews int          `json:"reviews"`
	Good    int          `json:"good"`
	Recent  []ReviewLine `json:"recent"`
}

// ListingDetail is one listing (§6.2).
type ListingDetail struct {
	ListingCard
	PhotoList   []PostPhoto `json:"photo_list"`
	Body        string      `json:"body"`
	Lang        string      `json:"lang"`
	DeliverNote string      `json:"deliver_note,omitempty"`
	MeetNote    string      `json:"meet_note,omitempty"`
	OrigPrice   int64       `json:"orig_price,omitempty"`
	BoughtOn    string      `json:"bought_on,omitempty"`
	// the shown point, for the circle on the map: never the real one (§10)
	Lat       float64    `json:"lat"`
	Lng       float64    `json:"lng"`
	Updated   time.Time  `json:"updated_at"`
	Expires   time.Time  `json:"expires_at"`
	SellerAt  SellerCard `json:"seller_card"`
	Mine      bool       `json:"mine"`
	Wanted    bool       `json:"wanted"`
	Status    string     `json:"status,omitempty"`
	Flags     []string   `json:"flags,omitempty"`
	Views     int        `json:"views,omitempty"`
	Deals     int        `json:"deals,omitempty"`
	MyThread  int64      `json:"thread_id,omitempty"`
	Market    string     `json:"market"`
	SoldToYou bool       `json:"sold_to_you,omitempty"`
}

// ListingOf is a listing for anyone. One not out, or in a country with the
// market off, is found only by its seller and those who talked about it.
func (a *App) ListingOf(ctx context.Context, id, viewer int64, at *LatLng) (*ListingDetail, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+listingCardCols+`, l.body, l.lang, l.deliver_note, l.updated_at, l.expires_at, l.flags, l.views, l.deals,
			coalesce(l.sold_to, 0), l.expires_at > now(), l.meet_note, COALESCE(l.orig_price, 0), COALESCE(to_char(l.bought_on, 'YYYY-MM'), '')
		FROM market_listings l JOIN customers c ON c.id = l.customer_id AND c.closed_at IS NULL WHERE l.id=$1`, id)
	if err != nil {
		return nil, err
	}
	var d *ListingDetail
	for rows.Next() {
		var flags []string
		var soldTo int64
		var current bool
		dd := &ListingDetail{}
		var photos []byte
		c := &dd.ListingCard
		if err := rows.Scan(&c.ID, &c.sellerID, &c.Category, &c.Title, &c.Condition, &c.Price, &c.Currency, &c.Free, &c.Haggle, &c.Deliver, &photos,
			&c.Area, &c.shown[0], &c.shown[1], &c.Phase, &c.Leaving, &c.At, &c.Wants, &c.country, &c.status,
			&dd.Body, &dd.Lang, &dd.DeliverNote, &dd.Updated, &dd.Expires, &flags, &dd.Views, &dd.Deals, &soldTo, &current,
			&dd.MeetNote, &dd.OrigPrice, &dd.BoughtOn); err != nil {
			rows.Close()
			return nil, err
		}
		_ = json.Unmarshal(photos, &dd.PhotoList)
		if dd.PhotoList == nil {
			dd.PhotoList = []PostPhoto{}
		}
		c.Photos = len(dd.PhotoList)
		if len(dd.PhotoList) > 0 {
			p := dd.PhotoList[0]
			c.Cover = &p
		}
		if c.Phase == "selling" || c.Phase == "reserved" {
			if !current {
				c.Phase = "expired"
			}
		}
		dd.Flags, dd.SoldToYou = flags, viewer != 0 && soldTo == viewer
		d = dd
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if d == nil {
		return nil, errListingNotFound
	}
	d.Mine = viewer != 0 && viewer == d.sellerID
	if viewer != 0 && !d.Mine {
		if err := a.DB.QueryRow(ctx, `SELECT coalesce((SELECT id FROM deal_threads WHERE listing_id=$1 AND customer_id=$2), 0)`, id, viewer).Scan(&d.MyThread); err != nil {
			return nil, err
		}
	}
	live := d.status == "published" && (d.Phase == "selling" || d.Phase == "reserved")
	gone := d.status == "removed" || d.status == "deleted"
	switch {
	case gone && d.MyThread == 0:
		return nil, errListingNotFound
	case !live && !d.Mine && d.MyThread == 0 && !(d.status == "published" && d.Phase == "sold"):
		return nil, errListingNotFound
	}
	c, err := a.channelCountry(ctx, d.country)
	if err != nil {
		return nil, err
	}
	d.Market = c.Market
	if d.Market == "off" && !d.Mine && d.MyThread == 0 {
		// the market is off there: an old link goes with the lists, as a home's
		// and an entry's of the directory (review bea0966 B52a-13)
		return nil, errListingNotFound
	}
	if viewer != 0 && !d.Mine {
		var blocked bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_blocks WHERE (customer_id=$1 AND blocked_id=$2) OR (customer_id=$2 AND blocked_id=$1))`,
			viewer, d.sellerID).Scan(&blocked); err != nil {
			return nil, err
		}
		if blocked && d.MyThread == 0 {
			return nil, errListingNotFound
		}
	}
	if gone {
		// what is left for those who talked about it: the title and the price
		d.Body, d.PhotoList, d.Cover = "", []PostPhoto{}, nil
	}
	if !d.Mine {
		d.Flags, d.Views, d.Deals = nil, 0, 0
		if d.status != "published" {
			d.Status = d.status
		}
	} else {
		d.Status = d.status
	}
	d.Lat, d.Lng = d.shown[0], d.shown[1]
	if at != nil {
		km := shownKm(*at, d.shown[0], d.shown[1])
		d.DistanceKm = &km
	}
	if err := a.sellerCard(ctx, d); err != nil {
		return nil, err
	}
	if viewer != 0 {
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM market_wants WHERE listing_id=$1 AND customer_id=$2)`, id, viewer).Scan(&d.Wanted); err != nil {
			return nil, err
		}
		if !d.Mine && live {
			// counted once a person (§6.8)
			if _, err := a.DB.Exec(ctx, `WITH v AS (INSERT INTO market_views (listing_id, customer_id) VALUES ($1,$2) ON CONFLICT DO NOTHING RETURNING 1)
				UPDATE market_listings SET views = views + 1 WHERE id=$1 AND EXISTS (SELECT 1 FROM v)`, id, viewer); err != nil {
				return nil, err
			}
		}
	}
	return d, nil
}

// sellerCard fills in the seller (§6.2).
func (a *App) sellerCard(ctx context.Context, d *ListingDetail) error {
	faces, err := customerFaces(ctx, a.DB, []int64{d.sellerID})
	if err != nil {
		return err
	}
	d.Seller = faces[d.sellerID]
	s := &d.SellerAt
	s.PostFace = d.Seller
	var reply *float64
	err = a.DB.QueryRow(ctx, `SELECT c.created_at,
			EXISTS (SELECT 1 FROM orders o WHERE o.customer_id = c.id AND o.fulfillment_status IN ('delivered', 'picked_up', 'dined')),
			(SELECT count(*) FROM market_listings l WHERE l.customer_id = c.id AND `+listingLiveSQL+`),
			(SELECT count(*) FROM market_listings l WHERE l.customer_id = c.id AND l.phase = 'sold' AND l.status = 'published'),
			(SELECT max(to_char(l.leaving_on, 'YYYY-MM-DD')) FROM market_listings l WHERE l.customer_id = c.id AND `+listingLiveSQL+` AND l.leaving_on >= current_date),
			(SELECT avg(extract(epoch FROM r.at - f.at) / 60) FROM (
				SELECT t.id, (SELECT min(m.sent_at) FROM deal_messages m WHERE m.thread_id = t.id AND m.sender = 'customer') AS at
				FROM deal_threads t WHERE t.seller_id = c.id AND t.kind <> 'member' ORDER BY t.id DESC LIMIT 20) f
				CROSS JOIN LATERAL (SELECT min(m.sent_at) AS at FROM deal_messages m WHERE m.thread_id = f.id AND m.sender = 'other' AND m.sent_at >= f.at) r
				WHERE f.at IS NOT NULL AND r.at IS NOT NULL)
		FROM customers c WHERE c.id=$1`, d.sellerID).Scan(&s.Joined, &s.Real, &s.Selling, &s.Sold, &s.Leaving, &reply)
	if err != nil {
		return err
	}
	if reply != nil {
		m := int(math.Round(*reply))
		s.ReplyMins = &m
	}
	return a.sellerReviews(ctx, s, d.sellerID)
}

// WantListing keeps a listing among what the customer wants (♡), or lets it go.
func (a *App) WantListing(ctx context.Context, customerID, id int64, on bool) (int, error) {
	var wants int
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var seller int64
		var status string
		if err := tx.QueryRow(ctx, `SELECT customer_id, status FROM market_listings WHERE id=$1 FOR UPDATE`, id).Scan(&seller, &status); isNoRows(err) {
			return errListingNotFound
		} else if err != nil {
			return err
		}
		if seller == customerID {
			return ErrValidation("this is your own listing")
		}
		if on {
			if status != "published" {
				return errListingNotFound
			}
			if _, err := tx.Exec(ctx, `WITH x AS (INSERT INTO market_wants (listing_id, customer_id) VALUES ($1,$2) ON CONFLICT DO NOTHING RETURNING 1)
				UPDATE market_listings SET wants = wants + 1 WHERE id=$1 AND EXISTS (SELECT 1 FROM x)`, id, customerID); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `WITH x AS (DELETE FROM market_wants WHERE listing_id=$1 AND customer_id=$2 RETURNING 1)
				UPDATE market_listings SET wants = greatest(wants - 1, 0) WHERE id=$1 AND EXISTS (SELECT 1 FROM x)`, id, customerID); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT wants FROM market_listings WHERE id=$1`, id).Scan(&wants)
	})
	return wants, err
}

// MyListing is a seller's listing in "我的闲置" (§6.8).
type MyListing struct {
	ListingCard
	Status  string    `json:"status"`
	Flags   []string  `json:"flags"`
	Views   int       `json:"views"`
	Deals   int       `json:"deals"`
	Unread  int       `json:"unread"`
	Expires time.Time `json:"expires_at"`
}

// MyListings are the seller's listings of a tab: selling (with those
// waiting for the platform), reserved, sold, or off and past their days.
func (a *App) MyListings(ctx context.Context, customerID int64, tab string) ([]MyListing, error) {
	where := map[string]string{
		"selling":  `l.phase = 'selling' AND l.expires_at > now() AND l.status <> 'removed'`,
		"reserved": `l.phase = 'reserved' AND l.expires_at > now() AND l.status <> 'removed'`,
		"sold":     `l.phase = 'sold'`,
		"off":      `(l.phase IN ('off', 'expired') OR l.expires_at <= now() OR l.status = 'removed')`,
	}[tab]
	if where == "" {
		return nil, ErrValidation("unknown tab")
	}
	rows, err := a.DB.Query(ctx, `SELECT `+listingCardCols+`, l.flags, l.views, l.deals, l.expires_at,
			(SELECT coalesce(sum(t.other_unread), 0) FROM deal_threads t WHERE t.listing_id = l.id)
		FROM market_listings l WHERE l.customer_id=$1 AND l.status <> 'deleted' AND `+where+` ORDER BY l.updated_at DESC LIMIT 200`, customerID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (MyListing, error) {
		var m MyListing
		var photos []byte
		c := &m.ListingCard
		err := r.Scan(&c.ID, &c.sellerID, &c.Category, &c.Title, &c.Condition, &c.Price, &c.Currency, &c.Free, &c.Haggle, &c.Deliver, &photos,
			&c.Area, &c.shown[0], &c.shown[1], &c.Phase, &c.Leaving, &c.At, &c.Wants, &c.country, &c.status, &m.Flags, &m.Views, &m.Deals, &m.Expires, &m.Unread)
		_ = json.Unmarshal(photos, &c.photos)
		c.Photos = len(c.photos)
		if len(c.photos) > 0 {
			p := c.photos[0]
			c.Cover = &p
		}
		if (c.Phase == "selling" || c.Phase == "reserved") && !m.Expires.After(time.Now()) {
			c.Phase = "expired"
		}
		m.Status = c.status
		if m.Flags == nil {
			m.Flags = []string{}
		}
		return m, err
	})
	if out == nil {
		out = []MyListing{}
	}
	return out, err
}

// MyListingOf is one of the seller's listings to edit.
func (a *App) MyListingOf(ctx context.Context, customerID, id int64) (*ListingIn, error) {
	var in ListingIn
	var photos []byte
	var leaving *string
	err := a.DB.QueryRow(ctx, `SELECT category, title, body, lang, condition, price, free, haggle, deliver, deliver_note, to_char(leaving_on, 'YYYY-MM-DD'),
			photos, lat, lng, area, meet_note, COALESCE(orig_price, 0), COALESCE(to_char(bought_on, 'YYYY-MM'), '')
		FROM market_listings WHERE id=$1 AND customer_id=$2 AND status <> 'deleted'`, id, customerID).
		Scan(&in.Category, &in.Title, &in.Body, &in.Lang, &in.Condition, &in.Price, &in.Free, &in.Haggle, &in.Deliver, &in.DeliverNote, &leaving,
			&photos, &in.Lat, &in.Lng, &in.Area, &in.MeetNote, &in.OrigPrice, &in.BoughtOn)
	if isNoRows(err) {
		return nil, errListingNotFound
	}
	if err != nil {
		return nil, err
	}
	if leaving != nil {
		in.LeavingOn = *leaving
	}
	_ = json.Unmarshal(photos, &in.Photos)
	return &in, nil
}

// SellerListings are what a person has up, for their page's "在卖" (§13):
// none when their page is for themselves only, except to them.
func (a *App) SellerListings(ctx context.Context, viewer int64, handle string, at *LatLng) ([]*ListingCard, error) {
	var id int64
	var vis string
	err := a.DB.QueryRow(ctx, `SELECT p.customer_id, p.visibility FROM community_profiles p JOIN customers c ON c.id = p.customer_id AND c.closed_at IS NULL
		WHERE p.handle=$1`, handle).Scan(&id, &vis)
	if isNoRows(err) {
		return nil, errPersonNotFound
	}
	if err != nil {
		return nil, err
	}
	if vis == "self" && viewer != id {
		return []*ListingCard{}, nil
	}
	rows, err := a.DB.Query(ctx, `SELECT `+listingCardCols+` FROM market_listings l WHERE l.customer_id=$1 AND `+listingLiveSQL+`
		AND NOT EXISTS (SELECT 1 FROM customer_blocks k WHERE (k.customer_id = $2 AND k.blocked_id = $1) OR (k.customer_id = $1 AND k.blocked_id = $2))
		ORDER BY l.id DESC LIMIT 100`, id, viewer)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanListingCard)
	if err != nil {
		return nil, err
	}
	for _, c := range list {
		if at != nil {
			d := shownKm(*at, c.shown[0], c.shown[1])
			c.DistanceKm = &d
		}
	}
	return list, dressListings(ctx, a.DB, list)
}

// sellingCount is how many things a person has up, for their page (§13).
func sellingCount(ctx context.Context, q Querier, customerID int64) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT count(*) FROM market_listings l WHERE l.customer_id=$1 AND `+listingLiveSQL, customerID).Scan(&n)
	return n, err
}

// MyWants are the listings the customer wants (♡), newest first; those that
// ended stay, with their phase, until the customer lets them go.
func (a *App) MyWants(ctx context.Context, customerID int64, at *LatLng) ([]*ListingCard, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+listingCardCols+` FROM market_wants w JOIN market_listings l ON l.id = w.listing_id
		JOIN customers c ON c.id = l.customer_id AND c.closed_at IS NULL
		WHERE w.customer_id=$1 AND l.status IN ('published', 'folded')
		AND NOT EXISTS (SELECT 1 FROM customer_blocks k WHERE (k.customer_id = $1 AND k.blocked_id = l.customer_id) OR (k.customer_id = l.customer_id AND k.blocked_id = $1))
		ORDER BY w.created_at DESC LIMIT 200`, customerID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanListingCard)
	if err != nil {
		return nil, err
	}
	for _, c := range list {
		if at != nil {
			d := shownKm(*at, c.shown[0], c.shown[1])
			c.DistanceKm = &d
		}
	}
	if list == nil {
		list = []*ListingCard{}
	}
	return list, dressListings(ctx, a.DB, list)
}
