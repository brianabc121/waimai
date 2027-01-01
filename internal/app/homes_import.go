package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/xuri/excelize/v2"
)

// A store's homes in an Excel sheet (docs/HOMES_DESIGN.md FY53, §23.11): an
// agent lists many at once from a sheet (read first and shown row by row,
// then the good rows listed through the same write as the form, a row that
// went wrong not stopping the others), takes its homes out in the same
// columns, and copies one home into a new form (the page's).

// houseImportMax: rows of one sheet; houseImportLinks: picture links of one
// sheet, each fetched and kept here while the sheet goes in.
const (
	houseImportMax   = 50
	houseImportLinks = 400
	// a request lists homes for so long and begins no more: what is left is
	// for the next one (the page asks again by itself). A sheet of pictures
	// took longer than a proxy waits, and not one home went out (review
	// bea0966 B51b-10). One home's pictures have to the end.
	houseImportFor = 25 * time.Second
	houseImportEnd = 50 * time.Second
)

// houseSheetCols are the sheet's columns, in order: a key, the Chinese and
// the English header, and other words a header may use.
var houseSheetCols = []struct {
	key, zh, en string
	also        []string
}{
	{"deal", "租售", "Deal", []string{"出租出售", "租还是卖", "rent or sale"}},
	{"kind", "种类", "Kind", []string{"类型", "房型", "type"}},
	{"title", "标题", "Title", nil},
	{"price", "价钱", "Price", []string{"价格", "租金", "售价", "月租或总价", "rent"}},
	{"place", "位置", "Location", []string{"坐标", "经纬度", "地图链接", "定位", "map", "map link", "coordinates"}},
	{"building", "楼盘", "Building", []string{"楼盘名", "小区", "condominium", "condo"}},
	{"tower", "栋", "Tower", []string{"楼栋", "座"}},
	{"floor", "楼层", "Floor", nil},
	{"street", "街道", "Street", []string{"街道或村子", "村子", "village"}},
	{"area", "区", "Area", []string{"区域", "片区", "district"}},
	{"beds", "几房", "Bedrooms", []string{"卧室", "房间数", "beds"}},
	{"baths", "几卫", "Bathrooms", []string{"卫生间", "baths"}},
	{"size", "面积", "Size", []string{"面积㎡", "平方米", "size sqm", "floor area", "sqm"}},
	{"furnish", "家具", "Furnishing", []string{"furnish", "furniture"}},
	{"advance", "预付月数", "Months ahead", []string{"预付", "advance"}},
	{"deposit", "押金月数", "Deposit months", []string{"押金", "deposit"}},
	{"agent_fee", "中介费", "Agent fee", []string{"佣金", "commission"}},
	{"transfer_fee", "转让费", "Transfer fee", nil},
	{"title_type", "产权", "Ownership", []string{"产权类型", "title type"}},
	{"foreign", "外国人能买", "Foreigners", []string{"外国人", "foreigners may buy", "foreign"}},
	{"handover", "交房年月", "Handover", []string{"交房", "交楼"}},
	{"license_no", "预售许可号", "LTS", []string{"预售许可", "license to sell", "lts no"}},
	{"min_months", "最短租期", "Min months", []string{"最短租期月", "minimum stay", "min stay"}},
	{"move_in", "入住日期", "Move in", []string{"可入住", "入住", "available"}},
	{"intro", "介绍", "Intro", []string{"描述", "详情", "description"}},
	{"photos", "照片链接", "Photos", []string{"照片", "图片链接", "图片", "photo links", "pictures"}},
	{"plans", "户型图链接", "Plans", []string{"户型图", "floor plans", "plan links"}},
	{"renders", "效果图链接", "Renders", []string{"效果图", "render links", "artist impressions"}},
	{"agent", "经纪人", "Agent", []string{"负责人", "负责的经纪人"}},
	{"brand", "品牌", "Brand", nil},
	{"role", "身份", "Role", []string{"发布身份"}},
	{"phone", "电话", "Phone", []string{"手机", "联系电话", "mobile"}},
}

var houseImportCols = func() map[string][]string {
	m := map[string][]string{}
	for _, c := range houseSheetCols {
		m[c.key] = append([]string{c.zh, c.en}, c.also...)
	}
	return m
}()

// the words of a sheet's cells, as people write them
var (
	houseDealWords = map[string]string{"出租": "rent", "租": "rent", "招租": "rent", "rent": "rent", "for rent": "rent", "lease": "rent",
		"出售": "sale", "卖": "sale", "售": "sale", "卖房": "sale", "sale": "sale", "for sale": "sale", "sell": "sale",
		"转让": "transfer", "转": "transfer", "transfer": "transfer", "handover": "transfer"}
	houseKindWords = map[string]string{"整租": "whole", "整套": "whole", "whole": "whole", "entire": "whole",
		"合租": "room", "单间": "room", "一间": "room", "room": "room", "床位": "bed", "bed": "bed", "bedspace": "bed",
		"现房": "ready", "二手房": "ready", "买房": "ready", "ready": "ready", "resale": "ready",
		"期房": "presale", "楼花": "presale", "presale": "presale", "pre-selling": "presale", "preselling": "presale",
		"商铺": "shop", "店面": "shop", "铺面": "shop", "shop": "shop", "retail": "shop",
		"写字楼": "office", "办公室": "office", "office": "office",
		"仓库": "warehouse", "厂房": "warehouse", "仓库厂房": "warehouse", "warehouse": "warehouse"}
	houseFurnishWords = map[string]string{"全配": "full", "全家具": "full", "家具全": "full", "拎包入住": "full", "full": "full", "fully furnished": "full", "furnished": "full",
		"半配": "half", "半家具": "half", "half": "half", "semi": "half", "semi furnished": "half", "semi-furnished": "half",
		"空房": "none", "无家具": "none", "没家具": "none", "none": "none", "bare": "none", "unfurnished": "none"}
	houseFloorWords = map[string]string{"低层": "low", "低楼层": "low", "低区": "low", "low": "low", "low floor": "low", "中层": "mid", "中楼层": "mid", "中区": "mid",
		"mid": "mid", "middle": "mid", "mid floor": "mid", "middle floor": "mid", "高层": "high", "高楼层": "high", "高区": "high", "high": "high", "high floor": "high"}
	houseTitleWords = map[string]string{"cct": "cct", "tct": "tct", "合同": "contract", "购房合同": "contract", "contract": "contract",
		"其他": "other", "其它": "other", "other": "other"}
	houseForeignWords = map[string]string{"能": "yes", "可以": "yes", "能买": "yes", "是": "yes", "yes": "yes", "y": "yes",
		"不能": "no", "不可以": "no", "否": "no", "no": "no", "n": "no", "不确定": "unsure", "不知道": "unsure", "unsure": "unsure", "ask": "unsure"}
	houseRoleWords = map[string]string{"中介": "agent", "经纪人": "agent", "agent": "agent", "broker": "agent",
		"开发商": "developer", "developer": "developer", "物业": "property", "property": "property", "property manager": "property",
		"自己的": "own", "本店": "own", "自有": "own", "own": "own", "owner": "own"}
	houseNoneWords = []string{"不收", "无", "没有", "免", "免中介费", "0", "none", "no", "free", "n/a"}
	// two numbers that are a point: "14.5547, 121.0244", Google's
	// "@14.5547,121.0244,17z" or "?q=14.5547,121.0244"; not from inside a
	// longer number, so that "121.0244, 14.5547" is no 21.0244 (review
	// bea0966 B51b-8)
	housePointRe = regexp.MustCompile(`(?:^|[^\d.\-])(-?\d{1,2}\.\d{3,})\s*,\s*(-?\d{1,3}\.\d{3,})(?:$|[^\d.]|\.(?:$|\D))`)
	// a sum: figures, then 万, k or m, then at most the money's name. Any
	// other word after it ("45000 monthly", "5%") makes it no sum (B51b-1)
	// its thousands apart by dots, as Vietnam and Indonesia write: 15.000.000.
	// One dot and three figures ("45.000") is forty-five or forty-five thousand
	houseDotsRe   = regexp.MustCompile(`\d{1,3}(?:\.\d{3}){2,}`)
	houseDotRe    = regexp.MustCompile(`^\d{1,3}\.\d{3}$`)
	houseAmountRe = regexp.MustCompile(`^[^\d.\-+%]{0,6}(\d[\d,]*(?:\.\d+)?|\.\d+)\s*(万|k|m)?\s*(?:php|pesos?|比索|元|块|usd|dollars?|美元|₱|\$)?\.?$`)
	// months of rent: "1个月", "1个月租金", "1.5 months rent", "one month's rent"
	houseMonthsRe   = regexp.MustCompile(`^(\d+(?:\.\d+)?|半|一|两|二|三|half a|one|two|three)\s*(?:个月|月|months?|mos?\.?)(?:'s|’s|')?\s*(?:的)?(?:月租|租金|房租|(?:of )?(?:the )?rent)?$`)
	houseMonthWords = map[string]float64{"半": 0.5, "half a": 0.5, "一": 1, "one": 1, "两": 2, "二": 2, "two": 2, "三": 3, "three": 3}
	houseLinkSep    = regexp.MustCompile(`[\s,，;；|]+`)
)

// HouseImportRow is one row of a sheet: what it says, and what it becomes
// or why not.
type HouseImportRow struct {
	Row      int     `json:"row"`
	Title    string  `json:"title,omitempty"`
	Deal     string  `json:"deal,omitempty"`
	Kind     string  `json:"kind,omitempty"`
	BizDeal  string  `json:"biz_deal,omitempty"`
	Price    int64   `json:"price,omitempty"`
	Building string  `json:"building,omitempty"`
	Area     string  `json:"area,omitempty"`
	Beds     int     `json:"beds"`
	SizeSqm  float64 `json:"size_sqm,omitempty"`
	Photos   int     `json:"photos"`
	Agent    string  `json:"agent,omitempty"`
	// Result: read, new (to be listed), same (the store has it out already,
	// or a row above is it) or error; applied, out (listed), held (waits for
	// the platform), same or error
	Result string `json:"result"`
	// Code says why not: one of the sheet's (houseImportErrors) or the
	// write's (an error code of the form, such as HOUSE_BANNED); Error in words
	Code  string `json:"code,omitempty"`
	Error string `json:"error,omitempty"`
	// Details: the numbers and words of the form's error (the caps, a banned word)
	Details any `json:"details,omitempty"`
	// Home: the home's code, listed, or the one it repeats
	Home string `json:"home,omitempty"`
	in   *HouseIn
}

// houseImportErrors are why a row cannot be read.
var houseImportErrors = map[string]string{
	"deal":         "deal: 出租, 出售 or 转让 (rent, sale, transfer)",
	"kind":         "kind: 整租, 合租, 床位, 现房, 期房, 商铺, 写字楼 or 仓库厂房",
	"transfer":     "转让 is for a shop, an office or a warehouse",
	"title":        "a title of 6 to 40 characters",
	"price":        "the price is a number: the rent a month, or the whole price",
	"place":        "location: the point as Google Maps gives it, 14.5547, 121.0244, or its link",
	"where":        "the building, or the street or village",
	"size":         "size: square metres, a number",
	"number":       "bedrooms, bathrooms, floor (or 低层, 中层, 高层) and months are whole numbers",
	"furnish":      "furnishing: 全配, 半配 or 空房 (full, half, none)",
	"agent_fee":    "agent fee: 不收, months of rent (1个月) or a sum",
	"transfer_fee": "the transfer fee is a number",
	"title_type":   "ownership: CCT, TCT, 合同 or 其他",
	"foreign":      "foreigners: 能, 不能 or 不确定",
	"handover":     "handover: the month, 2027-06",
	"move_in":      "move in: a day, 2027-01-15",
	"photo":        "a picture link is not a web address",
	"photos":       "too few pictures",
	"agent":        "no member of the store has this name",
	"brand":        "the store has no brand of this name",
	"role":         "role: 中介, 开发商, 物业 or 自己的",
	"phone":        "the number with its country code, +63…",
	"agent_no":     "the brand's license number is not written yet (on 房源)",
	"staff_no":     "the agent's license number is not written yet (on 房源)",
	"license_no":   "a home not built yet needs its license to sell",
	"same":         "the store has this home out already",
	"same_row":     "a row above is the same home",
	"photo_link":   "a picture link gave no picture",
}

// HouseImport is a sheet read (Done false) or listed (Done true).
type HouseImport struct {
	// Left: rows a listing had no time for: asked again, without those that
	// have an answer (HouseImportIn.Skip), it goes on
	Left     int              `json:"left,omitempty"`
	Rows     []HouseImportRow `json:"rows"`
	Counts   map[string]int   `json:"counts"`
	Done     bool             `json:"done"`
	Currency string           `json:"currency"`
	// how many the store has out and lists today, against its limits
	Live    int `json:"live"`
	LiveMax int `json:"live_max"`
	Today   int `json:"today"`
	DayMax  int `json:"today_max"`
}

func (x *HouseImportRow) fail(code string) {
	x.Result, x.Code, x.Error = "error", code, houseImportErrors[code]
}

// failWith marks a row with an error of the write (or of the form's checks).
func (x *HouseImportRow) failWith(err error) {
	x.Result, x.Code, x.Error = "error", "other", errText(err)
	var e *Error
	if errors.As(err, &e) {
		x.Code, x.Details = e.Code, e.Details
		if e.Code == "HOUSE_REPEAT" {
			x.Result, x.Code = "same", "same"
			if d, ok := e.Details.(map[string]any); ok {
				x.Home, _ = d["code"].(string)
			}
		}
	}
}

// HouseImportIn is what to do with a sheet: read it, or list its good rows
// (Apply) but those answered before (Skip, by their row). Lang is what the
// page is in: the homes' words are taken to be, as the form's are.
type HouseImportIn struct {
	Apply bool
	Skip  []int
	Lang  string
}

// ImportStoreHouses reads a sheet of homes for the store, or lists its good
// rows as userID, each as the form would: the checks, the limits and the
// platform's look are the same.
func (a *App) ImportStoreHouses(ctx context.Context, branchID, userID int64, content []byte, opt HouseImportIn) (*HouseImport, error) {
	form, err := a.StoreHouseFormOf(ctx, branchID, userID)
	if err != nil {
		return nil, err
	}
	r, err := houseRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	rows, lines, col, err := a.readSheet(ctx, content, houseImportCols, "deal", "kind", "title", "price")
	if err != nil {
		return nil, err
	}
	if len(rows) > houseImportMax {
		return nil, ErrValidation(fmt.Sprintf("at most %d homes at a time", houseImportMax))
	}
	out := &HouseImport{Rows: make([]HouseImportRow, 0, len(rows)), Currency: form.Currency, Live: form.Live, LiveMax: form.LiveMax,
		Today: form.Today, DayMax: form.DayMax}
	type seen struct {
		row  int
		size float64
	}
	keys := map[string][]seen{}
	links := 0
	for i, cells := range rows {
		if slices.Contains(opt.Skip, lines[i]) {
			continue
		}
		x := HouseImportRow{Row: lines[i], Result: "new"}
		in, code := houseFromRow(cells, col, form, a.PublicBaseURL)
		if in != nil {
			x.Title, x.Deal, x.Kind, x.BizDeal, x.Price, x.Building, x.Area, x.Beds, x.SizeSqm, x.Photos =
				in.Title, in.Deal, in.Kind, in.BizDeal, in.Price, in.Building, in.Area, in.Beds, in.SizeSqm, len(in.Photos)+len(in.Renders)
			in.Lang = opt.Lang
			if x.Building == "" {
				x.Building = in.Street
			}
			for _, ag := range form.Agents {
				if ag.ID == in.AgentID {
					x.Agent = ag.Name
				}
			}
		}
		switch {
		case code != "":
			x.fail(code)
		default:
			err := in.clean(r, true)
			if err == nil {
				err = houseMoveDay(in.MoveIn, "")
			}
			if err != nil {
				var e *Error
				if errors.As(err, &e) && e.Code == "HOUSE_PHOTOS" {
					x.fail("photos")
					x.Error = fmt.Sprintf("%d pictures of the home at least", r.PhotosMin)
				} else {
					x.failWith(err)
				}
				break
			}
			x.in = in
			// the same home: a row above, or one the store has out (FY26)
			key := houseKey(in)
			for _, s := range keys[key] {
				if math.Abs(s.size-in.SizeSqm) <= 3 {
					x.fail("same_row")
					x.Error = fmt.Sprintf("row %d is the same home", s.row)
				}
			}
			if x.Result == "error" {
				break
			}
			keys[key] = append(keys[key], seen{x.Row, in.SizeSqm})
			var same string
			err = a.DB.QueryRow(ctx, `SELECT code FROM house_listings WHERE branch_id=$1 AND house_key=$2 AND abs(size_sqm - $3) <= 3
				AND status IN ('pending', 'published', 'folded') AND phase IN ('open', 'talking') ORDER BY id LIMIT 1`, branchID, key, in.SizeSqm).Scan(&same)
			switch {
			case err == nil:
				x.Result, x.Code, x.Error, x.Home = "same", "same", houseImportErrors["same"], same
			case !isNoRows(err):
				return nil, err
			}
		}
		if x.Result == "new" {
			links += len(in.Photos) + len(in.Plans) + len(in.Renders)
		}
		out.Rows = append(out.Rows, x)
	}
	if links > houseImportLinks {
		return nil, ErrValidation(fmt.Sprintf("at most %d picture links at a time: import the sheet in parts", houseImportLinks))
	}
	if opt.Apply {
		if err := a.listImportedHouses(ctx, r, branchID, userID, out); err != nil {
			return nil, err
		}
		for _, x := range out.Rows {
			if x.Result == "new" {
				out.Left++
			}
		}
		out.Done = true
		if err := a.DB.QueryRow(ctx, houseStoreCountsSQL, branchID).Scan(&out.Live, &out.Today); err != nil {
			return nil, err
		}
	}
	out.Counts = map[string]int{}
	for _, x := range out.Rows {
		out.Counts[x.Result]++
	}
	return out, nil
}

// houseImportMay says whether a row could be listed now, its pictures
// aside: the store's right to list, its limits, the numbers, the words. It
// changes nothing.
func (a *App) houseImportMay(ctx context.Context, r HouseRules, cr CommunityRules, branchID, userID int64, in HouseIn) error {
	sure := errors.New("nothing is written")
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		_, _, c, err := a.mayStoreListHouse(ctx, tx, r, cr, houseBy{BranchID: branchID, UserID: userID}, &in, true)
		if err != nil {
			return err
		}
		if err := houseCapsOK(c, &in); err != nil {
			return err
		}
		if _, _, err := a.houseWordsOK(ctx, r, &in); err != nil {
			return err
		}
		return sure
	})
	if errors.Is(err, sure) {
		return nil
	}
	return err
}

// listImportedHouses lists the new rows one after another as the form
// would, each with its pictures on other sites kept here first: those done
// stay done when the rest is not (review bea0966 B51b-10), and nothing is
// fetched for a row that could not go out (B51b-17). Rows it has no time
// for stay new.
func (a *App) listImportedHouses(ctx context.Context, r HouseRules, branchID, userID int64, out *HouseImport) error {
	cr, err := a.communityRules(ctx)
	if err != nil {
		return err
	}
	// (as writeHouse: a city just come has its place)
	if err := a.syncPlazas(ctx); err != nil {
		return err
	}
	start, begun := time.Now(), 0
	for i := range out.Rows {
		x := &out.Rows[i]
		if x.Result != "new" {
			continue
		}
		if begun > 0 && time.Since(start) > houseImportFor {
			break
		}
		begun++
		if err := a.houseImportMay(ctx, r, cr, branchID, userID, *x.in); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			x.failWith(err)
			continue
		}
		var links []string
		for _, l := range [][]PostPhoto{x.in.Photos, x.in.Plans, x.in.Renders} {
			for _, p := range l {
				links = append(links, p.URL)
			}
		}
		fctx, stop := context.WithDeadline(ctx, start.Add(houseImportEnd))
		own, failed, err := a.ownImageLinks(fctx, branchID, links)
		late := fctx.Err() != nil
		stop()
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case late && begun > 1:
			// its turn is the next request's, with all its time
			return nil
		case late:
			x.fail("photo_link")
			x.Error = "its pictures took too long to fetch"
			continue
		case err != nil:
			return err
		}
		bad := ""
		for _, l := range []*[]PostPhoto{&x.in.Photos, &x.in.Plans, &x.in.Renders} {
			for j, p := range *l {
				if failed[p.URL] != nil || own[p.URL] == "" {
					if bad == "" {
						bad = p.URL
					}
					continue
				}
				(*l)[j].URL = own[p.URL]
			}
		}
		if bad != "" {
			x.fail("photo_link")
			x.Error = houseImportErrors["photo_link"] + ": " + bad
			continue
		}
		saved, err := a.CreateStoreHouse(ctx, branchID, userID, *x.in, "")
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			x.failWith(err)
			continue
		}
		x.Home, x.Result = saved.Code, "out"
		if saved.Status != "published" {
			x.Result = "held"
		}
	}
	return nil
}

// houseFromRow reads a row into what the form sends, or the reason it
// cannot (houseImportErrors). Pictures are the links as written.
func houseFromRow(cells []string, col map[string]int, form *StoreHouseForm, base string) (*HouseIn, string) {
	cell := func(k string) string { return cellOf(cells, col, k) }
	word := func(k string) string { return strings.ToLower(strings.Join(strings.Fields(cell(k)), " ")) }
	in := &HouseIn{Title: strings.Join(strings.Fields(cell("title")), " "), Intro: strings.TrimSpace(cell("intro")), Building: cell("building"),
		Tower: cell("tower"), Street: cell("street"), Area: cell("area"), LicenseNo: cell("license_no"), NotesOK: true,
		Photos: []PostPhoto{}, Plans: []PostPhoto{}, Renders: []PostPhoto{}, Videos: []HouseVideo{}, Items: []string{}, Amenities: []string{}, Langs: []string{}}
	// what it is: a shop's deal is rented, sold or handed over
	deal, ok := houseDealWords[word("deal")]
	if !ok {
		return in, "deal"
	}
	kind, ok := houseKindWords[word("kind")]
	if !ok {
		return in, "kind"
	}
	switch {
	case slices.Contains(houseBizKinds, kind):
		in.Deal, in.BizDeal = "biz", deal
	case deal == "transfer":
		return in, "transfer"
	case deal == "rent" && (kind == "ready" || kind == "presale"):
		return in, "kind"
	case deal == "sale" && !slices.Contains(houseStoreSales, kind):
		return in, "kind"
	default:
		in.Deal = deal
	}
	in.Kind = kind
	if n := utf8.RuneCountInString(in.Title); n < 6 || n > 40 {
		return in, "title"
	}
	price, ok := houseAmount(cell("price"))
	if !ok {
		return in, "price"
	}
	in.Price = price
	m := housePointRe.FindStringSubmatch(cell("place"))
	if m == nil {
		return in, "place"
	}
	in.Lat, _ = strconv.ParseFloat(m[1], 64)
	in.Lng, _ = strconv.ParseFloat(m[2], 64)
	if !validLatLng(LatLng{in.Lat, in.Lng}) {
		return in, "place"
	}
	if in.Building == "" && in.Street == "" {
		return in, "where"
	}
	size, err := strconv.ParseFloat(strings.TrimSpace(strings.NewReplacer("㎡", "", "m²", "", "sq.m.", "", "sq.m", "", "sq m", "", "sqm", "", "m2", "",
		"平方米", "", "平米", "", "平方", "", "平", "", ",", "").Replace(strings.ToLower(cell("size")))), 64)
	if err != nil || size <= 0 {
		return in, "size"
	}
	in.SizeSqm = size
	// the whole numbers: empty is none written
	ints := map[string]**int{"floor": &in.Floor, "advance": &in.Advance, "deposit": &in.Deposit, "min_months": &in.MinMonths}
	for k, p := range ints {
		s := bareNumber(word(k), "个月", "月", "months", "month", "mos", "楼", "层", "f")
		if s == "" {
			continue
		}
		if k == "floor" {
			if in.FloorBand = houseFloorWords[word(k)]; in.FloorBand != "" {
				continue
			}
		}
		n, err := strconv.Atoi(s)
		if err != nil {
			return in, "number"
		}
		*p = &n
	}
	for k, p := range map[string]*int{"beds": &in.Beds, "baths": &in.Baths} {
		s := bareNumber(word(k), "房", "卫", "室", "间", "bedrooms", "bedroom", "beds", "bed", "br", "bathrooms", "bathroom", "baths", "bath", "ba")
		if word(k) == "单间" || word(k) == "开间" {
			s = "studio"
		}
		switch s {
		case "":
		case "studio":
			*p = 0
		default:
			n, err := strconv.Atoi(s)
			if err != nil {
				return in, "number"
			}
			*p = n
		}
	}
	if s := word("furnish"); s != "" {
		if in.Furnish, ok = houseFurnishWords[s]; !ok {
			return in, "furnish"
		}
	} else if in.Deal == "rent" {
		return in, "furnish"
	}
	fee, ok := houseAgentFeeOf(cell("agent_fee"))
	if !ok {
		return in, "agent_fee"
	}
	in.Fees.AgentFee = fee
	if s := cell("transfer_fee"); s != "" {
		v, ok := houseAmount(s)
		if !ok {
			return in, "transfer_fee"
		}
		in.TransferFee = &v
	}
	if in.Deal == "sale" || in.Deal == "biz" && in.BizDeal == "sale" {
		if in.TitleType, ok = houseTitleWords[word("title_type")]; !ok {
			return in, "title_type"
		}
		if in.ForeignOK, ok = houseForeignWords[word("foreign")]; !ok {
			return in, "foreign"
		}
	}
	if kind == "presale" {
		h, ok := houseMonthOf(cell("handover"))
		if !ok {
			return in, "handover"
		}
		in.Handover = h
		if form.PresaleNoRequired && in.LicenseNo == "" {
			return in, "license_no"
		}
	}
	if s := cell("move_in"); s != "" && !slices.Contains([]string{"现在", "随时", "now", "anytime", "立即"}, strings.ToLower(s)) {
		d, ok := houseDayOf(s)
		if !ok {
			return in, "move_in"
		}
		in.MoveIn = d
	}
	// the pictures: links, one after another
	for k, l := range map[string]*[]PostPhoto{"photos": &in.Photos, "plans": &in.Plans, "renders": &in.Renders} {
		for _, u := range houseLinkSep.Split(cell(k), -1) {
			if u == "" {
				continue
			}
			if !validPhotoLink(u) && !ownImageRe.MatchString(u) {
				return in, "photo"
			}
			if base != "" && strings.HasPrefix(u, strings.TrimRight(base, "/")+imagePath) {
				u = strings.TrimPrefix(u, strings.TrimRight(base, "/"))
			}
			*l = append(*l, PostPhoto{URL: u})
		}
	}
	if _, apart := col["renders"]; kind == "presale" && !apart {
		// a home not built yet, in a sheet of one column of pictures: they
		// are of what it will be; past as many as those may be, of the place
		// (review bea0966 B51b-15: the thirteenth turned the row back)
		n := min(len(in.Photos), houseRendersMax)
		in.Renders, in.Photos = slices.Clone(in.Photos[:n]), slices.Clone(in.Photos[n:])
	}
	// who: the brand, the agent (the one importing when none), how the store lists it
	if s := word("brand"); s != "" {
		for _, b := range form.Brands {
			if strings.EqualFold(b.Face.Name, s) || b.Face.NameEn != "" && strings.EqualFold(b.Face.NameEn, s) {
				in.BrandID = b.ID
			}
		}
		if in.BrandID == 0 {
			return in, "brand"
		}
	} else if len(form.Brands) > 0 {
		in.BrandID = form.Brands[0].ID
	}
	in.AgentID = form.Me
	if s := word("agent"); s != "" {
		in.AgentID = 0
		for _, ag := range form.Agents {
			if strings.EqualFold(ag.Name, s) {
				in.AgentID = ag.ID
			}
		}
		if in.AgentID == 0 {
			return in, "agent"
		}
	}
	in.Role = "own"
	if form.HomesOnly {
		in.Role = "agent"
	}
	if s := word("role"); s != "" {
		if in.Role, ok = houseRoleWords[s]; !ok {
			return in, "role"
		}
	}
	if s := strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(cell("phone")); s != "" {
		if !housePhoneRe.MatchString(s) {
			return in, "phone"
		}
		in.Phone, in.ShowPhone = s, true
	}
	// the license numbers the country asks for (FY56): the write asks again
	// of an agent's homes only, as it does (review bea0966 B51b-7)
	if form.AgentNoRequired && in.Role == "agent" {
		for _, b := range form.Brands {
			if b.ID == in.BrandID && b.No == "" {
				return in, "agent_no"
			}
		}
		for _, ag := range form.Agents {
			if ag.ID == in.AgentID && ag.No == "" && form.StaffNoName != "" {
				return in, "staff_no"
			}
		}
	}
	return in, ""
}

// bareNumber is a cell without the unit after its number: "2 个月", "2BR"
// → "2" (the space went with it, review bea0966 B51b-9). One with no number
// before the unit is as it was.
func bareNumber(s string, units ...string) string {
	for _, u := range units {
		if n, ok := strings.CutSuffix(s, u); ok {
			if n = strings.TrimSpace(n); n != "" && n[len(n)-1] >= '0' && n[len(n)-1] <= '9' {
				return n
			}
		}
	}
	return s
}

// houseAmount reads a price in the store's money: "45000", "₱45,000",
// "1850万" (ten thousands), "4.5k", "18.5m"; in minor units. With other
// words after the figures it is no price: which one they mean is a guess
// (review bea0966 B51b-1: the m of "45000 monthly" was read as a million).
// "15.000.000" is fifteen million; "45.000" is not read, and the row says so
// (review 1184f67 B51a-15: it was listed at 45).
func houseAmount(s string) (int64, bool) {
	s = strings.ToLower(strings.Join(strings.Fields(halfWidth(s)), " "))
	if !strings.Contains(s, ",") {
		s = houseDotsRe.ReplaceAllStringFunc(s, func(x string) string { return strings.ReplaceAll(x, ".", "") })
	}
	m := houseAmountRe.FindStringSubmatch(s)
	if m == nil || m[2] == "" && houseDotRe.MatchString(m[1]) {
		return 0, false
	}
	mul := map[string]float64{"": 1, "万": 1e4, "k": 1e3, "m": 1e6}[m[2]]
	v, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", ""), 64)
	if err != nil || v <= 0 || v*mul > 1e13 {
		return 0, false
	}
	return int64(math.Round(v * mul * 100)), true
}

// houseAgentFeeOf reads what the tenant pays the agent (FY12): none, months
// of rent ("1个月", "0.5 month", "1 month's rent", or a number up to 24), a
// sum (₱20,000, or a larger number), else written out: a share of the price
// ("5%"), a month and the tax (review bea0966 B51b-2).
func houseAgentFeeOf(s string) (HouseAgentFee, bool) {
	l := strings.ToLower(strings.Join(strings.Fields(s), " "))
	if l == "" {
		return HouseAgentFee{}, false
	}
	if slices.Contains(houseNoneWords, l) {
		return HouseAgentFee{How: "none"}, true
	}
	if m := houseMonthsRe.FindStringSubmatch(l); m != nil {
		v, ok := houseMonthWords[m[1]]
		if !ok {
			v, _ = strconv.ParseFloat(m[1], 64)
		}
		if v > 0 && v <= 24 {
			return HouseAgentFee{How: "months", Tenths: int(math.Round(v * 10))}, true
		}
	}
	if v, err := strconv.ParseFloat(l, 64); err == nil && v > 0 && v <= 24 {
		return HouseAgentFee{How: "months", Tenths: int(math.Round(v * 10))}, true
	}
	if v, ok := houseAmount(l); ok {
		return HouseAgentFee{How: "amount", Amount: v}, true
	}
	if utf8.RuneCountInString(s) > 60 {
		return HouseAgentFee{}, false
	}
	return HouseAgentFee{How: "other", Note: strings.TrimSpace(s)}, true
}

// houseDayOf reads a day: 2027-01-15, 2027/1/15, or Excel's number of it.
func houseDayOf(s string) (string, bool) {
	if v, err := strconv.ParseFloat(s, 64); err == nil && v > 30000 && v < 80000 {
		t, err := excelize.ExcelDateToTime(v, false)
		if err != nil {
			return "", false
		}
		return t.Format("2006-01-02"), true
	}
	s = strings.NewReplacer("/", "-", ".", "-", "年", "-", "月", "-", "日", "").Replace(strings.TrimSpace(s))
	for _, f := range []string{"2006-1-2", "2006-01-02"} {
		if t, err := time.Parse(f, s); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	return "", false
}

// houseMonthOf reads a month: 2027-06, 2027/6, 2027年6月, or a day of it.
func houseMonthOf(s string) (string, bool) {
	if d, ok := houseDayOf(s); ok {
		return d[:7], true
	}
	s = strings.TrimSuffix(strings.NewReplacer("/", "-", ".", "-", "年", "-", "月", "").Replace(strings.TrimSpace(s)), "-")
	t, err := time.Parse("2006-1", s)
	if err != nil {
		return "", false
	}
	return t.Format("2006-01"), true
}

// ---- the sheet out: the template, and the store's homes ----

// the words a sheet out uses, in Chinese or in English
var houseSheetWords = map[string][2]string{
	"rent": {"出租", "rent"}, "sale": {"出售", "sale"}, "transfer": {"转让", "transfer"},
	"whole": {"整租", "whole"}, "room": {"合租", "room"}, "bed": {"床位", "bed"}, "ready": {"现房", "ready"}, "presale": {"期房", "presale"},
	"shop": {"商铺", "shop"}, "office": {"写字楼", "office"}, "warehouse": {"仓库厂房", "warehouse"},
	"full": {"全配", "full"}, "half": {"半配", "half"}, "none": {"空房", "none"},
	"cct": {"CCT", "CCT"}, "tct": {"TCT", "TCT"}, "contract": {"合同", "contract"}, "other": {"其他", "other"},
	"yes": {"能", "yes"}, "no": {"不能", "no"}, "unsure": {"不确定", "unsure"},
	"agent": {"中介", "agent"}, "developer": {"开发商", "developer"}, "property": {"物业", "property"}, "own": {"自己的", "own"},
	"fee_none": {"不收", "none"},
	// where a home stands, for the sheet out
	"low": {"低层", "low"}, "mid": {"中层", "mid"}, "high": {"高层", "high"},
	"st_pending": {"审核中", "being checked"}, "st_open": {"在租在售", "up"}, "st_talking": {"有人在谈", "being talked over"},
	"st_done": {"已租出或卖出", "rented or sold"}, "st_expired": {"已过期", "expired"}, "st_off": {"已下架", "taken off"},
	"st_folded": {"收起来了", "put away"},
}

func houseSheetWord(k string, zh bool) string {
	w, ok := houseSheetWords[k]
	if !ok {
		return k
	}
	if zh {
		return w[0]
	}
	return w[1]
}

func houseSheetHead(extra ...[2]string) []any {
	head := []any{}
	for _, e := range extra {
		head = append(head, e[0]+" "+e[1])
	}
	for _, c := range houseSheetCols {
		h := c.zh + " " + c.en
		if c.key == "size" {
			h = "面积(㎡) Size"
		}
		head = append(head, h)
	}
	return head
}

// houseSheetRow is a home in the sheet's columns.
func houseSheetRow(in *HouseIn, zh bool, agents map[int64]string, brands map[int64]string, base string) []any {
	major := func(v int64) any {
		if v%100 == 0 {
			return v / 100
		}
		return float64(v) / 100
	}
	num := func(p *int) any {
		if p == nil {
			return ""
		}
		return *p
	}
	deal, kind := in.Deal, in.Kind
	if deal == "biz" {
		deal = in.BizDeal
	}
	fee := ""
	switch a := in.Fees.AgentFee; a.How {
	case "none":
		fee = houseSheetWord("fee_none", zh)
	case "months":
		n := strconv.FormatFloat(float64(a.Tenths)/10, 'f', -1, 64)
		if zh {
			fee = n + "个月"
		} else {
			fee = n + " months"
		}
	case "amount":
		fee = strconv.FormatFloat(float64(a.Amount)/100, 'f', -1, 64)
	case "other":
		fee = a.Note
	}
	links := func(l []PostPhoto) string {
		out := make([]string, 0, len(l))
		for _, p := range l {
			u := p.URL
			if strings.HasPrefix(u, "/") && base != "" {
				u = strings.TrimRight(base, "/") + u
			}
			out = append(out, u)
		}
		return strings.Join(out, "\n")
	}
	word := func(k string) string {
		if k == "" {
			return ""
		}
		return houseSheetWord(k, zh)
	}
	// the floor, or how high where only that was said: the same home is known
	// by it when the sheet comes back (review bea0966 B51b-11)
	floor := num(in.Floor)
	if in.Floor == nil {
		floor = word(in.FloorBand)
	}
	transfer := any("")
	if in.TransferFee != nil {
		transfer = major(*in.TransferFee)
	}
	return []any{word(deal), word(kind), in.Title, major(in.Price), fmt.Sprintf("%.6f, %.6f", in.Lat, in.Lng), in.Building, in.Tower,
		floor, in.Street, in.Area, in.Beds, in.Baths, in.SizeSqm, word(in.Furnish), num(in.Advance), num(in.Deposit), fee, transfer,
		word(in.TitleType), word(in.ForeignOK), in.Handover, in.LicenseNo, num(in.MinMonths), in.MoveIn, in.Intro, links(in.Photos), links(in.Plans), links(in.Renders),
		agents[in.AgentID], brands[in.BrandID], word(in.Role), in.Phone}
}

// houseSheetHelp is the template's second sheet: each column, whether it
// must be filled, what it takes.
var houseSheetHelp = [][3]string{
	{"租售 Deal", "必填 required", "出租、出售；商铺写字楼还能写转让 · rent, sale; a shop or an office also transfer"},
	{"种类 Kind", "必填 required", "出租：整租、合租、床位；出售：现房、期房；商铺、写字楼、仓库厂房 · whole, room, bed; ready, presale; shop, office, warehouse"},
	{"标题 Title", "必填 required", "6 到 40 个字 · 6 to 40 characters"},
	{"价钱 Price", "必填 required", "出租写每月租金，出售写总价；可以写 45000、₱45,000、1850万 · the rent a month, or the whole price"},
	{"位置 Location", "必填 required", "在谷歌地图上右键点那个位置，复制出来的“14.5547, 121.0244”，或者地图链接 · the point from Google Maps, or its link"},
	{"楼盘 Building / 街道 Street", "填一个 one of them", "公寓写楼盘名，独栋写街道或村子 · a condominium's name, or the street or village"},
	{"面积(㎡) Size", "必填 required", "平方米 · square metres"},
	{"家具 Furnishing", "出租必填 required to rent", "全配、半配、空房 · full, half, none"},
	{"中介费 Agent fee", "必填 required", "不收；几个月租金（1个月、0.5）；或者金额（20000） · none, months of rent, or a sum"},
	{"产权 Ownership", "出售必填 required to sell", "CCT、TCT、合同、其他"},
	{"外国人能买 Foreigners", "出售必填 required to sell", "能、不能、不确定 · yes, no, unsure"},
	{"交房年月 Handover", "期房必填 presale", "2027-06"},
	{"预售许可号 LTS", "期房 presale", "国家要求时必填 · when the country asks"},
	{"照片链接 Photos", "必填 required", "每张一个网址，用换行或空格隔开；第一张要是实拍；期房可以不放 · one web address each, the first a real photo; none needed of a home not built yet"},
	{"户型图链接 Plans", "", "同上 · as photos"},
	{"效果图链接 Renders", "期房 presale", "期房建成的样子，最多 10 张 · what a home not built yet will look like, 10 at most"},
	{"楼层 Floor", "", "第几层，或者写低层、中层、高层 · the floor, or low, mid, high"},
	{"经纪人 Agent", "", "员工的名字，不写就是导入的人 · a member of staff's name; none: the one importing"},
	{"品牌 Brand", "", "不写就是主品牌 · none: the main brand"},
	{"身份 Role", "", "中介、开发商、物业、自己的 · agent, developer, property, own"},
	{"电话 Phone", "", "带国家区号 +63…，写了就显示给登录的人 · with the country code; shown to those signed in"},
	{"其他 Others", "", "几房、几卫、栋、区、预付月数、押金月数、转让费、最短租期、入住日期（2027-01-15）、介绍；设施、看房时间、视频导入后在页面上补 · the rest; amenities, viewing times and videos on the page"},
}

// HouseImportTemplate is the empty sheet: the headers in Chinese and
// English, an example row, and what each column takes.
func HouseImportTemplate(zh bool) ([]byte, error) {
	f := excelize.NewFile()
	defer f.Close()
	sheet := f.GetSheetName(0)
	head := houseSheetHead()
	one, two := 1, 2
	ex := &HouseIn{Deal: "rent", Kind: "whole", Title: "Salcedo 两房两卫 高层看城景", Price: 4500000, Lat: 14.5605, Lng: 121.0244, Building: "The Shang Grand Tower",
		Tower: "B", Area: "Salcedo Village", Beds: 2, Baths: 2, SizeSqm: 78, Furnish: "full", Advance: &one, Deposit: &two,
		Fees: HouseFees{AgentFee: HouseAgentFee{How: "months", Tenths: 5}}, MoveIn: "", Intro: "业主委托出租，随时看房。",
		Photos: []PostPhoto{{URL: "https://example.com/living-room.jpg"}, {URL: "https://example.com/bedroom.jpg"}, {URL: "https://example.com/kitchen.jpg"}},
		Role:   "agent"}
	if !zh {
		ex.Title, ex.Intro = "Salcedo 2BR high floor city view", "For rent by the owner, viewings any day."
	}
	row := houseSheetRow(ex, zh, map[int64]string{}, map[int64]string{}, "")
	if err := f.SetSheetRow(sheet, "A1", &head); err != nil {
		return nil, err
	}
	if err := f.SetSheetRow(sheet, "A2", &row); err != nil {
		return nil, err
	}
	houseSheetLook(f, sheet, len(head))
	help := "说明 Help"
	if _, err := f.NewSheet(help); err != nil {
		return nil, err
	}
	for i, h := range houseSheetHelp {
		r := []any{h[0], h[1], h[2]}
		if err := f.SetSheetRow(help, fmt.Sprintf("A%d", i+1), &r); err != nil {
			return nil, err
		}
	}
	_ = f.SetColWidth(help, "A", "A", 26)
	_ = f.SetColWidth(help, "B", "B", 22)
	_ = f.SetColWidth(help, "C", "C", 90)
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// houseSheetLook makes the header bold and the columns wide enough.
func houseSheetLook(f *excelize.File, sheet string, cols int) {
	last, _ := excelize.ColumnNumberToName(cols)
	_ = f.SetColWidth(sheet, "A", last, 16)
	if st, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}, Fill: excelize.Fill{Type: "pattern", Color: []string{"FDF1E7"}, Pattern: 1}}); err == nil {
		_ = f.SetCellStyle(sheet, "A1", last+"1", st)
	}
	_ = f.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"})
}

// ExportStoreHouses is the store's homes (not deleted), the newest first,
// in the sheet's columns after their code and where they stand: the same
// sheet, changed, lists them again as new homes.
func (a *App) ExportStoreHouses(ctx context.Context, branchID int64, zh bool) ([]byte, error) {
	form, err := a.StoreHouseFormOf(ctx, branchID, 0)
	if err != nil {
		return nil, err
	}
	agents, brands := map[int64]string{}, map[int64]string{}
	for _, ag := range form.Agents {
		agents[ag.ID] = ag.Name
	}
	for _, b := range form.Brands {
		brands[b.ID] = b.Face.Name
	}
	rows, err := a.DB.Query(ctx, `SELECT code, status, phase FROM house_listings WHERE branch_id=$1 AND status NOT IN ('deleted', 'removed')
		ORDER BY id DESC LIMIT 2000`, branchID)
	if err != nil {
		return nil, err
	}
	type one struct{ code, status, phase string }
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (one, error) {
		var x one
		return x, r.Scan(&x.code, &x.status, &x.phase)
	})
	if err != nil {
		return nil, err
	}
	f := excelize.NewFile()
	defer f.Close()
	sheet := f.GetSheetName(0)
	head := houseSheetHead([2]string{"编号", "Code"}, [2]string{"状态", "Status"})
	if err := f.SetSheetRow(sheet, "A1", &head); err != nil {
		return nil, err
	}
	by := houseBy{BranchID: branchID}
	n := 1
	for _, x := range list {
		in, err := a.houseInOf(ctx, by, x.code)
		if errors.Is(err, errHouseNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		st := "st_" + x.phase
		if x.status == "pending" || x.status == "folded" {
			st = "st_" + x.status
		}
		row := append([]any{x.code, houseSheetWord(st, zh)}, houseSheetRow(in, zh, agents, brands, a.PublicBaseURL)...)
		n++
		if err := f.SetSheetRow(sheet, fmt.Sprintf("A%d", n), &row); err != nil {
			return nil, err
		}
	}
	houseSheetLook(f, sheet, len(head))
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
