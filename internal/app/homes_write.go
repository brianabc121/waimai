package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Listing a home of one's own (docs/HOMES_DESIGN.md §7): four steps on the
// page, one write here. What the checks hold or turn back is homes_check.go.

// The kinds of a customer's home (FY20, FY21): to rent a whole one, a room
// in one or a bed in a room; for sale one built. A home not built yet
// (期房), shops, offices and warehouses are the stores' (FY17, FY58).
var (
	houseRentKinds  = []string{"whole", "room", "bed"}
	houseSaleKinds  = []string{"ready"}
	houseStoreSales = []string{"ready", "presale"}
	houseBizKinds   = []string{"shop", "office", "warehouse"}
	// a shop or an office is rented, sold, or its lease handed over with
	// what is in it for a fee (转让, FY17)
	houseBizDeals = []string{"rent", "sale", "transfer"}
	// how a customer lists (FY20): the owner, for family or friends, a
	// sublet (the landlord agreeing), a roommate wanted
	housePersonRoles = []string{"owner", "family", "sublet", "roommate"}
	// how a store lists (FY54): an agent, the developer, the building's
	// manager, the store's own (a shop it lets, its staff's rooms)
	houseStoreRoles = []string{"agent", "developer", "property", "own"}
	// what is in the home and in its building (FY13)
	HouseItems     = []string{"bed", "aircon", "fridge", "washer", "heater", "stove", "tv", "sofa", "wardrobe", "desk", "wifi", "microwave"}
	HouseAmenities = []string{"pool", "gym", "security", "lift", "generator", "access", "parking", "playground", "laundry", "near_train"}
	// the names of a home's videos (FY25)
	houseVideoNames = []string{"tour", "estate", "area"}
	houseMessengers = []string{"whatsapp", "viber", "wechat", "line", "telegram"}
	housePhoneRe    = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)
	houseMonthRe    = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)
)

// houseRendersMax: the pictures of what a home not built yet will look like (FY24)
const houseRendersMax = 10

// HouseFee is one of the other costs (FY12): how it is paid, and how much
// when it is a sum of its own.
type HouseFee struct {
	How    string `json:"how"`
	Amount int64  `json:"amount,omitempty"`
}

// HouseAgentFee is what the tenant pays an agent (FY12): none, months of
// rent (in tenths: 5 is half a month), a sum, or written out.
type HouseAgentFee struct {
	How    string `json:"how"` // none, months, amount, other
	Tenths int    `json:"tenths,omitempty"`
	Amount int64  `json:"amount,omitempty"`
	Note   string `json:"note,omitempty"`
}

// HouseFees are the costs besides the rent (FY12). How "" is "没写".
type HouseFees struct {
	Assoc     HouseFee      `json:"assoc"`     // in (含在租金里), extra (另付每月 Amount)
	Utilities HouseFee      `json:"utilities"` // meter (按表自己交), in, fixed (每月 Amount)
	Internet  HouseFee      `json:"internet"`  // has (已经装了), own (自己装), in
	Parking   HouseFee      `json:"parking"`   // in, extra (Amount a month), none
	AgentFee  HouseAgentFee `json:"agent_fee"`
}

var houseFeeHows = map[string][]string{"assoc": {"", "in", "extra"}, "utilities": {"", "meter", "in", "fixed"}, "internet": {"", "has", "own", "in"},
	"parking": {"", "in", "extra", "none"}}

func (f *HouseFees) clean(personal bool) error {
	for name, x := range map[string]*HouseFee{"assoc": &f.Assoc, "utilities": &f.Utilities, "internet": &f.Internet, "parking": &f.Parking} {
		if !slices.Contains(houseFeeHows[name], x.How) {
			return ErrValidation("say how " + name + " is paid")
		}
		if x.Amount < 0 || x.Amount > 1e13 {
			return ErrValidation("a cost is a sum of 0 or more")
		}
		if x.How != "extra" && x.How != "fixed" {
			x.Amount = 0
		}
	}
	a := &f.AgentFee
	a.Note = strings.TrimSpace(a.Note)
	if personal {
		// a customer lists their own: no agent's fee (FY12 "个人发的写‘没有’")
		*a = HouseAgentFee{How: "none"}
		return nil
	}
	switch a.How {
	case "none":
		*a = HouseAgentFee{How: "none"}
	case "months":
		if a.Tenths <= 0 || a.Tenths > 240 {
			return ErrValidation("the agent's fee is 0.1 to 24 months")
		}
		a.Amount, a.Note = 0, ""
	case "amount":
		if a.Amount <= 0 || a.Amount > 1e13 {
			return ErrValidation("the agent's fee is a sum")
		}
		a.Tenths, a.Note = 0, ""
	case "other":
		if a.Note == "" || utf8.RuneCountInString(a.Note) > 60 {
			return ErrValidation("write the agent's fee out in 60 characters")
		}
		a.Tenths, a.Amount = 0, 0
	default:
		return ErrValidation("say who pays the agent")
	}
	return nil
}

// HouseRoommates are who lives in a home of which a room or a bed is let (FY12).
type HouseRoommates struct {
	People int    `json:"people"`
	Gender string `json:"gender"` // any, female, male
	Bath   string `json:"bath"`   // own, shared
}

// HouseVideo is a video of the home (FY25): one of the lister's, named.
type HouseVideo struct {
	ID   int64  `json:"id"`
	Name string `json:"name"` // tour, estate, area
}

// HouseIn is what a customer, or a store, fills in (FY21, FY22, FY54).
type HouseIn struct {
	Deal string `json:"deal"` // rent, sale; biz (a store's)
	Kind string `json:"kind"` // whole, room, bed; ready, presale; shop, office, warehouse
	Role string `json:"role"` // owner, family, sublet, roommate; agent, developer, property, own
	// a store's (FY54): the brand it is listed in the name of (0: the main
	// one) and the member of staff who handles it (0: the one writing)
	BrandID int64 `json:"brand_id"`
	AgentID int64 `json:"agent_id"`
	// a shop's or an office's (FY17): rented, sold or 转让 (TransferFee for
	// what is handed over); on the street; one may cook there
	BizDeal     string `json:"biz_deal"`
	TransferFee *int64 `json:"transfer_fee"`
	Frontage    *bool  `json:"frontage"`
	FoodOK      *bool  `json:"food_ok"`
	// a home not built yet's (FY16, FY58): the month it is handed over, its
	// license to sell, pictures of what it will look like
	Handover  string      `json:"handover"`
	LicenseNo string      `json:"license_no"`
	Renders   []PostPhoto `json:"renders"`
	// where (FY15): a condominium's building, its tower and how high; or a
	// house's street or village
	Building  string  `json:"building"`
	Tower     string  `json:"tower"`
	FloorBand string  `json:"floor_band"`
	Floor     *int    `json:"floor"`
	Street    string  `json:"street"`
	Area      string  `json:"area"`
	Lat       float64 `json:"lat"`
	Lng       float64 `json:"lng"`
	// the home
	Beds      int             `json:"beds"`
	Baths     int             `json:"baths"`
	SizeSqm   float64         `json:"size_sqm"`
	Furnish   string          `json:"furnish"`
	Items     []string        `json:"items"`
	Amenities []string        `json:"amenities"`
	Cook      string          `json:"cook"`
	Pets      string          `json:"pets"`
	Roommates *HouseRoommates `json:"roommates"`
	// money, only shown: the rent a month or the price, minor units
	Price int64 `json:"price"`
	// Currency: what the form showed beside the price; another than the
	// home's country has and nothing is saved (none: not checked)
	Currency string    `json:"currency,omitempty"`
	Advance  *int      `json:"advance_months"`
	Deposit  *int      `json:"deposit_months"`
	Fees     HouseFees `json:"fees"`
	// for sale (FY16)
	TitleType string `json:"title_type"`
	ForeignOK string `json:"foreign_ok"`
	Loan      string `json:"loan"`
	Finish    string `json:"finish"`
	BuiltYear *int   `json:"built_year"`
	TaxNote   string `json:"tax_note"`
	// when
	MinMonths *int     `json:"min_months"`
	MoveIn    string   `json:"move_in"`
	ViewTimes string   `json:"view_times"`
	Langs     []string `json:"langs"`
	Title     string   `json:"title"`
	Intro     string   `json:"intro"`
	Lang      string   `json:"lang"`
	// the pictures of the home (the first one a room as it is), its plans, its videos
	Photos []PostPhoto   `json:"photos"`
	Plans  []PostPhoto   `json:"plans"`
	Videos []HouseVideo  `json:"videos"`
	Phone  string        `json:"phone"`
	Msgrs  HouseMsgrsMap `json:"messengers"`
	// ShowPhone: those signed in see the number, one home at a time (FY34)
	ShowPhone bool `json:"show_phone"`
	// NotesOK: the notes of listing a home were read (发布须知, FY67)
	NotesOK bool `json:"notes_ok"`
}

// HouseMsgrsMap are the apps the number is on (FY34): whatsapp, viber, … → the id there.
type HouseMsgrsMap map[string]string

// houseCutDays: a price is called cut when it is under the lowest one asked
// in so many days.
const houseCutDays = 30

func houseMonths(p *int, name string) error {
	if p != nil && (*p < 0 || *p > 24) {
		return ErrValidation(name + " is 0 to 24 months")
	}
	return nil
}

// clean checks what was filled in; store: a store's listing (FY54), with
// its kinds and roles.
func (in *HouseIn) clean(r HouseRules, store bool) error {
	trim := func(s *string) { *s = strings.Join(strings.Fields(*s), " ") }
	for _, s := range []*string{&in.Building, &in.Tower, &in.Street, &in.Area, &in.Title, &in.ViewTimes, &in.TaxNote, &in.MoveIn, &in.Phone,
		&in.Handover, &in.LicenseNo} {
		trim(s)
	}
	kinds := map[string][]string{"rent": houseRentKinds, "sale": houseSaleKinds}
	roles := housePersonRoles
	if store {
		kinds = map[string][]string{"rent": houseRentKinds, "sale": houseStoreSales, "biz": houseBizKinds}
		roles = houseStoreRoles
	} else {
		in.BrandID, in.AgentID = 0, 0
	}
	// sold, or a shop's: the price is of the whole; rented (a shop's too): a month's
	sale := in.Deal == "sale" || in.Deal == "biz" && in.BizDeal == "sale"
	in.Intro = strings.TrimSpace(in.Intro)
	in.Phone = strings.NewReplacer(" ", "", "-", "", "(", "", ")", "").Replace(in.Phone)
	if !IsLang(in.Lang) {
		in.Lang = ""
	}
	runes := utf8.RuneCountInString
	switch {
	case in.Deal == "biz" && !store:
		return Err(http.StatusUnprocessableEntity, "HOUSE_BIZ_STORE", "shops and offices are listed by a store")
	case kinds[in.Deal] == nil:
		return ErrValidation("to rent or to sell")
	case !slices.Contains(kinds[in.Deal], in.Kind):
		if in.Kind == "presale" && !store {
			return Err(http.StatusUnprocessableEntity, "HOUSE_PRESALE_STORE", "a home not built yet is listed by its developer or an agent, as a store")
		}
		return ErrValidation("pick whole, a room or a bed to rent; built (or not yet) to sell; a shop, an office or a warehouse")
	case in.Deal == "biz" && !slices.Contains(houseBizDeals, in.BizDeal):
		return ErrValidation("a shop or an office is rented, sold or handed over (转让)")
	case !slices.Contains(roles, in.Role):
		if store {
			return ErrValidation("say how the store lists it: an agent, the developer, the building's manager or its own")
		}
		return ErrValidation("say how you list it: the owner, for family, a sublet or a roommate")
	case in.Deal == "sale" && (in.Role == "sublet" || in.Role == "roommate"):
		return ErrValidation("a home for sale is listed by its owner, or for family")
	case in.Role == "roommate" && in.Kind == "whole":
		return ErrValidation("a roommate is wanted for a room or a bed")
	case runes(in.Title) < 6 || runes(in.Title) > 40:
		return ErrValidation("a title of 6 to 40 characters")
	case runes(in.Intro) > 1000:
		return ErrValidation("the introduction is at most 1000 characters")
	case runes(in.Building) > 80 || runes(in.Tower) > 30 || runes(in.Street) > 120 || runes(in.Area) > 80 || runes(in.ViewTimes) > 60 || runes(in.TaxNote) > 100:
		return ErrValidation("a field is too long")
	case in.Building == "" && in.Street == "":
		return ErrValidation("say the building, or the street or village")
	case !slices.Contains([]string{"", "low", "mid", "high"}, in.FloorBand):
		return ErrValidation("low, middle or high")
	case in.Floor != nil && (*in.Floor < -5 || *in.Floor > 200):
		return ErrValidation("the floor is -5 to 200")
	case !validLatLng(LatLng{in.Lat, in.Lng}):
		return ErrValidation("say where it is")
	case in.Beds < 0 || in.Beds > 20 || in.Baths < 0 || in.Baths > 20:
		return ErrValidation("bedrooms and bathrooms are 0 to 20")
	case !(in.SizeSqm >= 0.1 && in.SizeSqm <= 100000):
		// kept to a tenth: less than one is none (review bea0966 B51a-9)
		return ErrValidation("the floor area in square metres")
	case in.Deal == "rent" && !slices.Contains([]string{"full", "half", "none"}, in.Furnish), in.Deal != "rent" && !slices.Contains([]string{"", "full", "half", "none"}, in.Furnish):
		return ErrValidation("say how furnished it is")
	case !slices.Contains([]string{"", "fire", "electric", "no"}, in.Cook), !slices.Contains([]string{"", "yes", "no", "ask"}, in.Pets):
		return ErrValidation("cooking and pets: pick one")
	case in.Price <= 0 || in.Price > 1e15:
		// a price always: never "面议" (FY22)
		return ErrValidation("put the price")
	case len(in.Photos) < r.PhotosMin && (in.Kind != "presale" || len(in.Photos)+len(in.Renders) < r.PhotosMin):
		// one not built yet: pictures of the place and of what it will be
		return ErrD(http.StatusUnprocessableEntity, "HOUSE_PHOTOS", fmt.Sprintf("%d pictures of the home at least", r.PhotosMin), map[string]any{"min": r.PhotosMin})
	case len(in.Photos) > r.PhotosMax || len(in.Plans) > r.PlansMax || len(in.Renders) > houseRendersMax:
		return ErrValidation(fmt.Sprintf("at most %d pictures, %d plans and %d pictures of what it will be", r.PhotosMax, r.PlansMax, houseRendersMax))
	case len(in.Videos) > r.VideosMax:
		return ErrValidation(fmt.Sprintf("at most %d videos", r.VideosMax))
	case len(in.Langs) > 6:
		return ErrValidation("six languages at most")
	}
	in.SizeSqm = float64(int64(in.SizeSqm*10+0.5)) / 10
	for _, l := range [][]string{in.Items, in.Amenities} {
		for _, x := range l {
			if !slices.Contains(HouseItems, x) && !slices.Contains(HouseAmenities, x) {
				return ErrValidation("pick what is in the home from the list")
			}
		}
	}
	in.Items = dedupe(slices.DeleteFunc(slices.Clone(in.Items), func(x string) bool { return !slices.Contains(HouseItems, x) }))
	in.Amenities = dedupe(slices.DeleteFunc(slices.Clone(in.Amenities), func(x string) bool { return !slices.Contains(HouseAmenities, x) }))
	for _, l := range in.Langs {
		if !IsLang(l) {
			return ErrValidation("pick the languages from the list")
		}
	}
	in.Langs = dedupe(in.Langs)
	// rooms and beds say who lives there (FY12)
	if in.Kind == "room" || in.Kind == "bed" {
		if in.Roommates == nil {
			in.Roommates = &HouseRoommates{Gender: "any", Bath: "shared"}
		}
		m := in.Roommates
		if m.People < 0 || m.People > 20 || !slices.Contains([]string{"any", "female", "male"}, m.Gender) || !slices.Contains([]string{"own", "shared"}, m.Bath) {
			return ErrValidation("say who lives there, for women, men or anyone, and the bathroom")
		}
	} else {
		in.Roommates = nil
	}
	if err := in.Fees.clean(!store); err != nil {
		return err
	}
	// a shop's, an office's (FY17)
	if in.Deal == "biz" {
		if in.BizDeal == "transfer" {
			if in.TransferFee == nil || *in.TransferFee <= 0 || *in.TransferFee > 1e15 {
				return ErrValidation("put what the transfer costs")
			}
		} else {
			in.TransferFee = nil
		}
		in.Roommates = nil
	} else {
		in.BizDeal, in.TransferFee, in.Frontage, in.FoodOK = "", nil, nil, nil
	}
	// one not built yet (FY16, FY58): the month it is handed over; its
	// license to sell, which the country may ask for (the write checks)
	if in.Kind == "presale" {
		y, _ := strconv.Atoi(in.Handover[:min(4, len(in.Handover))])
		switch {
		case !houseMonthRe.MatchString(in.Handover) || y < time.Now().Year()-1 || y > time.Now().Year()+15:
			return ErrValidation("the month it is handed over, 2027-06")
		case utf8.RuneCountInString(in.LicenseNo) > 60:
			return ErrValidation("the license to sell is 60 characters at most")
		}
	} else {
		in.Handover, in.LicenseNo, in.Renders = "", "", nil
	}
	if in.Renders == nil {
		in.Renders = []PostPhoto{}
	}
	if !sale {
		if err := houseMonths(in.Advance, "rent ahead"); err != nil {
			return err
		}
		if err := houseMonths(in.Deposit, "the deposit"); err != nil {
			return err
		}
		in.TitleType, in.ForeignOK, in.Loan, in.Finish, in.BuiltYear, in.TaxNote = "", "", "", "", nil, ""
		if in.MinMonths != nil && (*in.MinMonths < 1 || *in.MinMonths > 120) {
			return ErrValidation("the shortest stay is 1 to 120 months")
		}
	} else {
		// for sale: the title, and whether a foreigner may buy, are always said (FY16)
		switch {
		case !slices.Contains([]string{"cct", "tct", "contract", "other"}, in.TitleType):
			return ErrValidation("say the title")
		case !slices.Contains([]string{"yes", "no", "unsure"}, in.ForeignOK):
			return ErrValidation("say whether a foreigner may buy it")
		case !slices.Contains([]string{"", "yes", "cash", "mortgaged"}, in.Loan), !slices.Contains([]string{"", "fitted", "basic", "bare"}, in.Finish):
			return ErrValidation("pick one")
		case in.BuiltYear != nil && (*in.BuiltYear < 1800 || *in.BuiltYear > time.Now().Year()+1):
			return ErrValidation("the year it was built")
		}
		in.Advance, in.Deposit, in.MinMonths, in.Fees.Utilities, in.Fees.Internet = nil, nil, nil, HouseFee{}, HouseFee{}
	}
	// (a day gone by is the writers' to turn back: houseMoveDay)
	if err := houseMoveDay(in.MoveIn, in.MoveIn); err != nil {
		return err
	}
	for i, v := range in.Videos {
		if v.ID <= 0 || !slices.Contains(houseVideoNames, v.Name) {
			return ErrValidation("a video of the home, the estate or around it")
		}
		for _, w := range in.Videos[:i] {
			if w.ID == v.ID {
				return ErrValidation("the same video twice")
			}
		}
	}
	if in.ShowPhone && !housePhoneRe.MatchString(in.Phone) {
		return ErrValidation("the number with its country code, +63…")
	}
	if in.Phone != "" && !housePhoneRe.MatchString(in.Phone) {
		return ErrValidation("the number with its country code, +63…")
	}
	msgrs := HouseMsgrsMap{}
	for k, v := range in.Msgrs {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if !slices.Contains(houseMessengers, k) || utf8.RuneCountInString(v) > 40 {
			return ErrValidation("WhatsApp, Viber, WeChat, LINE or Telegram, 40 characters at most")
		}
		msgrs[k] = v
	}
	in.Msgrs = msgrs
	if !in.ShowPhone {
		in.Msgrs = HouseMsgrsMap{}
	}
	return nil
}

// houseMoveDay checks the day one moves in: within a year from today, or
// the one there was. A day that has gone by since it was written says "any
// day", and does not keep its owner from changing the price (FY30; review
// bea0966 B51a-1, F26a-27).
func houseMoveDay(day, was string) error {
	if day == "" {
		return nil
	}
	d, err := time.Parse("2006-01-02", day)
	if err != nil || d.After(time.Now().AddDate(1, 0, 0)) || day != was && d.Before(time.Now().AddDate(0, 0, -1)) {
		return ErrValidation("the day one can move in is within a year from today")
	}
	return nil
}

func dedupe(l []string) []string {
	out := []string{}
	for _, x := range l {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

// houseKey is the same home (FY26, FY48): its building and tower, or its
// street, how high, its kind and bedrooms; the area is compared apart
// (3 m² either way).
func houseKey(in *HouseIn) string {
	base := normText(in.Building)
	if base == "" {
		base = normText(in.Street)
	}
	if base == "" {
		return ""
	}
	floor := in.FloorBand
	if in.Floor != nil {
		floor = fmt.Sprint(*in.Floor)
	}
	return fmt.Sprintf("%s|%s|%s|%s|%d", base, normText(in.Tower), floor, in.Kind, in.Beds)
}

// housePlaceSQL is where a home is by its key, without its kind and its
// bedrooms: what its papers are of. Two bedrooms put right to three are no
// other home (review 1184f67 B51a-14: its papers went without a word).
func housePlaceSQL(key string) string { return `regexp_replace(` + key + `, '\|[^|]*\|[^|]*$', '')` }

// ---- who may list, and the form ----

// houseWriter is a customer as the checks of homes see them.
type houseWriter struct {
	*writerState
	// avatar: a picture of their own on their page (FY20)
	avatar   bool
	notesOK  bool
	offUntil *time.Time
	listed   int // homes that went out before
}

// newbie: a new account (younger than NewbieDays, no finished order, FY27, FY31)
func (w *houseWriter) newbie(r HouseRules) bool {
	return !w.hasOrder && time.Since(w.joined) < time.Duration(r.NewbieDays)*24*time.Hour
}

func (a *App) houseWriter(ctx context.Context, q Querier, customerID int64) (*houseWriter, error) {
	w, err := a.writer(ctx, q, customerID)
	if err != nil {
		return nil, err
	}
	hw := &houseWriter{writerState: w}
	err = q.QueryRow(ctx, `SELECT p.house_ok_at IS NOT NULL, p.house_off_until,
			(SELECT count(*) FROM house_listings WHERE customer_id=$1 AND published_at IS NOT NULL),
			(SELECT avatar_at IS NOT NULL FROM customers WHERE id=$1)
		FROM community_profiles p WHERE p.customer_id=$1`, customerID).Scan(&hw.notesOK, &hw.offUntil, &hw.listed, &hw.avatar)
	if hw.offUntil != nil && !hw.offUntil.After(time.Now()) {
		hw.offUntil = nil
	}
	return hw, err
}

// housePlace is the city and the country of a point: a home needs one.
func (a *App) housePlace(ctx context.Context, q Querier, at LatLng) (*plazaInfo, error) {
	p, err := a.marketPlace(ctx, q, at)
	if err == errMarketNoPlace {
		return nil, errHouseNoPlace
	}
	return p, err
}

// HouseForm is what the form of a home needs (FY21–FY23): the country's
// money and caps, the lists, and what is missing before the customer can list.
type HouseForm struct {
	Country  string `json:"country"`
	Mode     string `json:"mode"` // open, view, off
	Currency string `json:"currency"`
	AreaUnit string `json:"area_unit"`
	// the most months ahead and of deposit: up to RentLine a month the law's
	AdvanceMax  int               `json:"advance_max"`
	DepositMax  int               `json:"deposit_max"`
	RentLine    int64             `json:"rent_line"`
	LineAdvance int               `json:"line_advance"`
	LineDeposit int               `json:"line_deposit"`
	SaleNote    map[string]string `json:"sale_note"`
	Items       []string          `json:"items"`
	Amenities   []string          `json:"amenities"`
	PhotosMin   int               `json:"photos_min"`
	PhotosMax   int               `json:"photos_max"`
	PlansMax    int               `json:"plans_max"`
	VideosMax   int               `json:"videos_max"`
	// Need: what to do first: age, rules, name, notes, stopped
	Need    []string   `json:"need"`
	AgeMin  int        `json:"age_min"`
	Stopped *time.Time `json:"stopped_until,omitempty"`
	Live    int        `json:"live"`
	LiveMax int        `json:"live_max"`
	Today   int        `json:"today"`
	DayMax  int        `json:"today_max"`
	// Held: the next one is looked at first (a new account's first few)
	Held bool `json:"held"`
	// New: the account is new, so LiveMax is a new account's
	New bool `json:"new,omitempty"`
}

// HouseFormOf answers the form for a customer at a place: the home's own
// once it has one, whose country says the currency and the caps (they are
// taken from it when the home is saved), else where the customer is.
func (a *App) HouseFormOf(ctx context.Context, customerID int64, at *LatLng) (*HouseForm, error) {
	r, err := houseRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	country := ""
	if at != nil && validLatLng(*at) {
		if p, err := a.housePlace(ctx, a.DB, *at); err == nil {
			country = p.Country
		} else if err != errHouseNoPlace {
			return nil, err
		}
	}
	if country == "" {
		if err := a.DB.QueryRow(ctx, `SELECT coalesce(b.country_code, '') FROM orders o JOIN branches b ON b.id = o.branch_id
			WHERE o.customer_id=$1 ORDER BY o.created_at DESC LIMIT 1`, customerID).Scan(&country); err != nil && !isNoRows(err) {
			return nil, err
		}
	}
	if country == "" {
		country = "PH"
	}
	c, err := houseCountry(ctx, a.DB, country)
	if err != nil {
		return nil, err
	}
	out := &HouseForm{Country: c.Code, Mode: c.Mode, Currency: c.Currency, AreaUnit: c.AreaUnit, AdvanceMax: c.AdvanceMax, DepositMax: c.DepositMax,
		RentLine: c.RentLine, LineAdvance: c.LineAdvance, LineDeposit: c.LineDeposit, SaleNote: c.SaleNote, Items: HouseItems, Amenities: HouseAmenities,
		PhotosMin: r.PhotosMin, PhotosMax: r.PhotosMax, PlansMax: r.PlansMax, VideosMax: r.VideosMax, Need: []string{}, AgeMin: max(r.AgeMin, cr.AgeMin)}
	w, err := a.houseWriter(ctx, a.DB, customerID)
	if err != nil {
		return nil, err
	}
	out.Need = houseNeeds(w, out.AgeMin)
	if w.offUntil != nil || w.off || w.muted != nil {
		out.Need = append(out.Need, "stopped")
		out.Stopped = w.offUntil
		if out.Stopped == nil {
			out.Stopped = w.muted
		}
	}
	out.LiveMax, out.DayMax = r.LiveMax, r.NewDay
	if out.New = w.newbie(r); out.New {
		out.LiveMax = r.NewbieLive
	}
	if err := a.DB.QueryRow(ctx, houseCountsSQL, customerID).Scan(&out.Live, &out.Today); err != nil {
		return nil, err
	}
	out.Held = w.newbie(r) && w.listed < r.NewHeld || w.level(cr) == "limited"
	return out, nil
}

// houseCountsSQL: a customer's homes up (or waiting, or folded), and listed today.
const houseCountsSQL = `SELECT count(*) FILTER (WHERE status IN ('pending', 'published', 'folded') AND phase IN ('open', 'talking')),
	count(*) FILTER (WHERE created_at > now() - interval '1 day') FROM house_listings WHERE customer_id=$1`

// houseNeeds is what a customer has to do before they list (FY20).
func houseNeeds(w *houseWriter, ageMin int) []string {
	need := []string{}
	if !w.ageOK || w.ageMin < ageMin {
		need = append(need, "age")
	}
	if !w.rulesOK {
		need = append(need, "rules")
	}
	if strings.TrimSpace(w.nickname) == "" {
		need = append(need, "name")
	}
	if !w.avatar {
		need = append(need, "avatar")
	}
	if !w.notesOK {
		need = append(need, "notes")
	}
	return need
}

// mayListHouse checks the customer may list (or change a home) now (FY20,
// FY27, FY68, FY69): the community's gate, the notes, the country, the
// platform's decisions, the city's state and the counts.
func (a *App) mayListHouse(ctx context.Context, tx pgx.Tx, r HouseRules, cr CommunityRules, customerID int64, at LatLng, isNew, notesOK bool) (*houseWriter, *plazaInfo, *HouseCountry, error) {
	if cr.Paused {
		return nil, nil, nil, errCommunityPaused
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('house:' || $1::bigint::text))`, customerID); err != nil {
		return nil, nil, nil, err
	}
	w, err := a.houseWriter(ctx, tx, customerID)
	if err != nil {
		return nil, nil, nil, err
	}
	if !w.notesOK && notesOK {
		if _, err := tx.Exec(ctx, `UPDATE community_profiles SET house_ok_at=now() WHERE customer_id=$1`, customerID); err != nil {
			return nil, nil, nil, err
		}
		w.notesOK = true
	}
	place, err := a.housePlace(ctx, tx, at)
	if err != nil {
		return nil, nil, nil, err
	}
	c, err := houseCountry(ctx, tx, place.Country)
	if err != nil {
		return nil, nil, nil, err
	}
	switch c.Mode {
	case "off":
		return nil, nil, nil, errHouseOff
	case "view":
		return nil, nil, nil, errHouseView
	}
	ageMin := max(r.AgeMin, cr.AgeMin)
	need := slices.DeleteFunc(houseNeeds(w, ageMin), func(s string) bool { return s == "notes" })
	switch {
	case w.off:
		return nil, nil, nil, errCommunityOff
	case len(need) > 0:
		e := errGate(need...)
		e.Details = map[string]any{"need": need, "age_min": ageMin}
		return nil, nil, nil, e
	case !w.notesOK:
		return nil, nil, nil, errHouseNotes
	case w.offUntil != nil:
		return nil, nil, nil, errHouseStopped(*w.offUntil)
	case w.muted != nil:
		return nil, nil, nil, errMuted(*w.muted)
	case place.State() == "readonly":
		return nil, nil, nil, errPlazaReadonly(place.Name)
	}
	if isNew {
		var live, today int
		if err := tx.QueryRow(ctx, houseCountsSQL, customerID).Scan(&live, &today); err != nil {
			return nil, nil, nil, err
		}
		limit := r.LiveMax
		if w.newbie(r) {
			limit = r.NewbieLive
		}
		if live >= limit {
			// past five: an agent, who opens a store (FY27, FY64)
			return nil, nil, nil, ErrD(http.StatusConflict, "HOUSE_TOO_MANY", "that many homes is an agent's: open a real estate store",
				map[string]any{"max": limit, "agent": limit == r.LiveMax})
		}
		if today >= r.NewDay {
			return nil, nil, nil, errDailyLimit("homes", r.NewDay)
		}
	}
	return w, place, c, nil
}

// ---- the write ----

// SavedHouse is what a write did.
type SavedHouse struct {
	ID     int64    `json:"id"`
	Code   string   `json:"code"`
	Status string   `json:"status"`
	Flags  []string `json:"flags"`
	// PapersGone: the papers sent, or the mark they gave, were of another
	// place: they are sent again (FY59)
	PapersGone bool `json:"papers_gone,omitempty"`
}

// houseBy is who lists a home: a customer, their own (FY20); or a store,
// in the name of one of its brands, by a member of staff (FY51–FY54).
type houseBy struct {
	CustomerID int64
	BranchID   int64
	UserID     int64
}

func (b houseBy) store() bool { return b.BranchID != 0 }

// owner is the column that says a home is theirs, and its value.
func (b houseBy) owner() (string, int64) {
	if b.store() {
		return "branch_id", b.BranchID
	}
	return "customer_id", b.CustomerID
}

// scope keeps a lister's writes, points and locks apart from the others'.
func (b houseBy) scope() string {
	if b.store() {
		return fmt.Sprintf("house_store:%d", b.BranchID)
	}
	return fmt.Sprintf("house:%d", b.CustomerID)
}

// CreateHouse lists a home, or holds it for the platform (FY21, FY31).
func (a *App) CreateHouse(ctx context.Context, customerID int64, in HouseIn, idemKey string) (*SavedHouse, error) {
	return a.writeHouse(ctx, houseBy{CustomerID: customerID}, "", in, idemKey)
}

// EditHouse changes a home; it is checked again, its place in "最新发布"
// does not change (FY30, FY48).
func (a *App) EditHouse(ctx context.Context, customerID int64, code string, in HouseIn) (*SavedHouse, error) {
	if !houseCodeOK(code) {
		return nil, errHouseNotFound
	}
	return a.writeHouse(ctx, houseBy{CustomerID: customerID}, code, in, "")
}

// houseOld is the home before a change.
type houseOld struct {
	id                    int64
	deal, status, phase   string
	lat, lng, slat, slng  float64
	price                 int64
	currency, moveIn      string
	priceAt               time.Time
	published             bool
	photos, plans, videos []byte
}

func (a *App) writeHouse(ctx context.Context, by houseBy, code string, in HouseIn, idemKey string) (*SavedHouse, error) {
	r, err := houseRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	if err := in.clean(r, by.store()); err != nil {
		return nil, err
	}
	if err := a.syncPlazas(ctx); err != nil {
		return nil, err
	}
	col, who := by.owner()
	out := &SavedHouse{Flags: []string{}}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		scope := by.scope()
		if code == "" {
			if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), out); err != nil || replayed {
				return err
			}
		}
		var old houseOld
		if code != "" {
			err := tx.QueryRow(ctx, `SELECT id, deal, status, phase, lat, lng, shown_lat, shown_lng, price, currency, price_at, published_at IS NOT NULL,
					coalesce(to_char(move_in, 'YYYY-MM-DD'), ''), photos, plans, videos
				FROM house_listings WHERE code=$1 AND `+col+`=$2 FOR UPDATE`, code, who).
				Scan(&old.id, &old.deal, &old.status, &old.phase, &old.lat, &old.lng, &old.slat, &old.slng, &old.price, &old.currency, &old.priceAt,
					&old.published, &old.moveIn, &old.photos, &old.plans, &old.videos)
			if isNoRows(err) {
				return errHouseNotFound
			}
			if err != nil {
				return err
			}
			switch {
			case old.status == "folded":
				return errHouseFolded
			case old.status == "removed" || old.status == "deleted":
				return errHouseNotFound
			case old.phase == "done" || old.phase == "off" || old.phase == "expired":
				return errHouseEnded
			case old.deal != in.Deal:
				return ErrValidation("a home to rent stays one to rent: list it again to sell it")
			}
		}
		if err := houseMoveDay(in.MoveIn, old.moveIn); err != nil {
			return err
		}
		l := &houseLister{by: by}
		var place *plazaInfo
		var c *HouseCountry
		if by.store() {
			l.st, place, c, err = a.mayStoreListHouse(ctx, tx, r, cr, by, &in, code == "")
		} else {
			l.w, place, c, err = a.mayListHouse(ctx, tx, r, cr, by.CustomerID, LatLng{in.Lat, in.Lng}, code == "", in.NotesOK)
		}
		if err != nil {
			return err
		}
		chk, err := a.checkHouse(ctx, tx, r, cr, l, place, c, old.id, &in)
		if err != nil {
			return err
		}
		currency := c.Currency
		if currency == "" {
			currency = "USD"
		}
		if in.Currency != "" && in.Currency != currency {
			return ErrD(http.StatusConflict, "HOUSE_CURRENCY", "the home's country has another currency: write its price again", map[string]any{"currency": currency})
		}
		if code != "" && in.Price > old.price && currency == old.currency && time.Since(old.priceAt) < time.Duration(r.PriceUpDays)*24*time.Hour {
			// a price goes up only a week after it last changed (FY30)
			return ErrD(http.StatusConflict, "HOUSE_PRICE_UP", "the price goes up only a week after it last changed",
				map[string]any{"after": old.priceAt.Add(time.Duration(r.PriceUpDays) * 24 * time.Hour)})
		}
		var videos []HouseVideo
		if by.store() {
			videos, err = storeHouseVideosIn(ctx, tx, by.BranchID, old.id, in.Videos, old.videos)
		} else {
			videos, err = a.houseVideosIn(ctx, tx, cr, l.w, place, by.CustomerID, old.id, in.Videos, old.videos)
		}
		if err != nil {
			return err
		}
		status := "published"
		if chk.held() {
			status = "pending"
		}
		if code != "" && old.status == "pending" {
			status = "pending"
		}
		// a building is a public place: its point is shown; a house's moves 300–500 m (FY8, FY15)
		exact := in.Building != ""
		slat, slng := old.slat, old.slng
		switch {
		case exact:
			slat, slng = in.Lat, in.Lng
		case code == "" || metresBetween(LatLng{old.lat, old.lng}, LatLng{in.Lat, in.Lng}) > 50 || old.slat == old.lat && old.slng == old.lng:
			slat, slng = a.blurPoint(scope, in.Lat, in.Lng)
		}
		var moveIn *string
		if in.MoveIn != "" {
			moveIn = &in.MoveIn
		}
		photos, _ := json.Marshal(chk.photos)
		plans, _ := json.Marshal(chk.plans)
		renders, _ := json.Marshal(chk.renders)
		vj, _ := json.Marshal(videos)
		fees, _ := json.Marshal(in.Fees)
		msgrs, _ := json.Marshal(in.Msgrs)
		mates := []byte(`{}`)
		if in.Roommates != nil {
			mates, _ = json.Marshal(in.Roommates)
		}
		key := houseKey(&in)
		days := r.RentDays
		if in.Deal != "rent" {
			days = r.SaleDays
		}
		cols := `deal, kind, role, building, tower, floor_band, floor, street, area, lat, lng, shown_lat, shown_lng, exact, plaza_id, country_code,
			beds, baths, size_sqm, furnish, items, amenities, cook, pets, roommates, price, currency, advance_months, deposit_months, fees,
			title_type, foreign_ok, loan, finish, built_year, tax_note, min_months, move_in, view_times, langs, title, intro, lang,
			photos, plans, videos, phone, messengers, show_phone, status, held, flags, house_key, biz_deal, transfer_fee, frontage, food_ok,
			handover, license_no, renders`
		vals := []any{in.Deal, in.Kind, in.Role, in.Building, in.Tower, in.FloorBand, in.Floor, in.Street, in.Area, in.Lat, in.Lng, slat, slng, exact,
			place.ID, c.Code, in.Beds, in.Baths, in.SizeSqm, in.Furnish, in.Items, in.Amenities, in.Cook, in.Pets, mates, in.Price, currency,
			in.Advance, in.Deposit, fees, in.TitleType, in.ForeignOK, in.Loan, in.Finish, in.BuiltYear, in.TaxNote, in.MinMonths, moveIn,
			in.ViewTimes, in.Langs, in.Title, in.Intro, in.Lang, photos, plans, vj, in.Phone, msgrs, in.ShowPhone, status, status == "pending",
			chk.flags, key, in.BizDeal, in.TransferFee, in.Frontage, in.FoodOK, in.Handover, in.LicenseNo, renders}
		if l.st != nil {
			// the brand it is in the name of and who handles it (FY54)
			cols += `, brand_id, agent_user_id`
			vals = append(vals, l.st.brand.ID, l.st.agentID)
		}
		// where status is among vals, for the SQL that reads it again
		st := slices.Index(strings.Split(strings.Join(strings.Fields(cols), " "), ", "), "status") + 1
		if code == "" {
			if code, err = newHouseCode(ctx, tx); err != nil {
				return err
			}
			// the same home deleted, taken off or run out of days within a
			// month keeps the day it first went out (FY48): the month is from
			// the day it left the list, not from when its old row was deleted,
			// and one rented or sold is a new one (review bea0966 B51a-3)
			var first *time.Time
			if key != "" {
				if err := tx.QueryRow(ctx, `SELECT min(first_published_at) FROM house_listings WHERE `+col+`=$1 AND house_key=$2
						AND abs(size_sqm - $3) <= 3 AND first_published_at IS NOT NULL
						AND phase <> 'done' AND (status = 'deleted' OR phase IN ('off', 'expired'))
						AND coalesce(ended_at, gone_at, updated_at) > now() - make_interval(days => $4)`,
					who, key, in.SizeSqm, r.RelistDays).Scan(&first); err != nil {
					return err
				}
			}
			n := len(vals)
			ph := make([]string, n)
			for i := range ph {
				ph[i] = fmt.Sprintf("$%d", i+1)
			}
			vals = append(vals, who, code, idemKey, days, first)
			err = tx.QueryRow(ctx, `INSERT INTO house_listings (`+cols+`, `+col+`, code, idem_key, expires_at, first_published_at, published_at)
				VALUES (`+strings.Join(ph, ",")+fmt.Sprintf(`, $%d, $%d, $%d, now() + make_interval(days => $%d),
					CASE WHEN $%d = 'published' THEN coalesce($%d, now()) ELSE $%d END, CASE WHEN $%d = 'published' THEN now() END) RETURNING id`,
				n+1, n+2, n+3, n+4, st, n+5, n+5, st), vals...).Scan(&old.id)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO house_prices (house_id, price, currency) VALUES ($1, $2, $3)`, old.id, in.Price, currency); err != nil {
				return err
			}
		} else {
			// the papers were of where it was (FY59): a home moved loses its mark
			moved := housePlaceSQL(`h.house_key`) + ` IS DISTINCT FROM ` + housePlaceSQL(`$2::text`)
			marks, err := tx.Exec(ctx, `UPDATE house_listings h SET papers_ok_at = NULL, papers_kind = ''
				WHERE h.id=$1 AND h.papers_ok_at IS NOT NULL AND `+moved, old.id, key)
			if err != nil {
				return err
			}
			// and papers not looked at yet were of the old place too: they are
			// sent again (review bea0966 B51a-4: passed on a list opened
			// before, the mark went to the new address)
			checks, err := tx.Exec(ctx, `DELETE FROM house_checks c USING house_listings h WHERE h.id = c.house_id AND h.id = $1
				AND c.status IN ('draft', 'pending') AND `+moved, old.id, key)
			if err != nil {
				return err
			}
			out.PapersGone = marks.RowsAffected()+checks.RowsAffected() > 0
			// so was the license to sell the platform looked up (FY58)
			if _, err := tx.Exec(ctx, `UPDATE house_listings SET license_checked_at = NULL, license_checked_by = NULL
				WHERE id=$1 AND license_checked_at IS NOT NULL AND (license_no <> $2 OR kind <> $3)`, old.id, in.LicenseNo, in.Kind); err != nil {
				return err
			}
			sets := strings.Split(strings.Join(strings.Fields(cols), " "), ", ")
			for i, s := range sets {
				sets[i] = fmt.Sprintf("%s=$%d", s, i+3)
			}
			if _, err := tx.Exec(ctx, `UPDATE house_listings SET `+strings.Join(sets, ", ")+fmt.Sprintf(`, updated_at=now(),
					published_at = CASE WHEN $%[1]d = 'published' THEN coalesce(published_at, now()) ELSE published_at END,
					first_published_at = CASE WHEN $%[1]d = 'published' THEN coalesce(first_published_at, now()) ELSE first_published_at END
				WHERE id=$1 AND `+col+`=$2`, st+2), append([]any{old.id, who}, vals...)...); err != nil {
				return err
			}
			if in.Price != old.price || currency != old.currency {
				// a cut shows (降 ₱2,000) to whoever saw it before (FY49): under
				// the lowest it asked in the last houseCutDays, not under a price
				// put up a minute ago (review bea0966 B51a-13)
				was := old.price
				if err := tx.QueryRow(ctx, `SELECT least($3::bigint, min(price)) FROM house_prices WHERE house_id=$1 AND currency=$2
						AND at >= coalesce((SELECT max(at) FROM house_prices WHERE house_id=$1 AND at <= now() - make_interval(days => $4)), '-infinity')`,
					old.id, currency, old.price, houseCutDays).Scan(&was); err != nil {
					return err
				}
				cut := currency == old.currency && in.Price < was && old.published
				if _, err := tx.Exec(ctx, `UPDATE house_listings SET price_at=now(), was_price = CASE WHEN $2 THEN $3::bigint END WHERE id=$1`,
					old.id, cut, was); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `INSERT INTO house_prices (house_id, price, currency) VALUES ($1, $2, $3)`, old.id, in.Price, currency); err != nil {
					return err
				}
				if cut && status == "published" {
					if err := houseCheaper(ctx, tx, old.id, code, in.Title, currency, was, in.Price); err != nil {
						return err
					}
				}
			}
		}
		out.ID, out.Code, out.Status, out.Flags = old.id, code, status, chk.flags
		// the building it is in (FY75)
		if err := houseBuildingSet(ctx, tx, old.id); err != nil {
			return err
		}
		if err := a.afterHouseWrite(ctx, tx, cr, old.id, by, status, chk); err != nil {
			return err
		}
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

// afterHouseWrite opens the home's case: held, it waits for the platform;
// out, the model reads it, and some are looked at (FY31, §14).
func (a *App) afterHouseWrite(ctx context.Context, tx pgx.Tx, cr CommunityRules, id int64, by houseBy, status string, chk *houseCheck) error {
	if status == "published" {
		if err := houseAskSmall(ctx, tx, id); err != nil {
			return err
		}
	}
	switch {
	case status == "pending":
		if _, err := openCase(ctx, tx, caseIn{Kind: "house", ID: id, CustomerID: by.CustomerID, BranchID: by.BranchID, Source: "prereview", Priority: 2,
			Words: flagWords(chk.flags, chk.words)}); err != nil {
			return err
		}
	case sampled(cr):
		if _, err := openCase(ctx, tx, caseIn{Kind: "house", ID: id, CustomerID: by.CustomerID, BranchID: by.BranchID, Source: "sample", Priority: 3}); err != nil {
			return err
		}
	}
	if a.aiReviewOn(cr) {
		return enqueue(ctx, tx, "community_review", communityReviewJob{Kind: "house", ID: id})
	}
	return nil
}

// houseAskSmall has the 480p copies of a home's videos made once it is out,
// as a post's are (docs/PLAZA_VIDEO_DESIGN.md §9): those made already.
func houseAskSmall(ctx context.Context, tx pgx.Tx, id int64) error {
	var raw []byte
	if err := tx.QueryRow(ctx, `SELECT videos FROM house_listings WHERE id=$1`, id).Scan(&raw); err != nil {
		return err
	}
	var list []HouseVideo
	_ = json.Unmarshal(raw, &list)
	for _, v := range list {
		if err := askSmall(ctx, tx, v.ID); err != nil {
			return err
		}
	}
	return nil
}

// houseVideosIn checks the videos of a home (FY25): the lister's own, on
// their way or made; a new one only when they may send videos now.
func (a *App) houseVideosIn(ctx context.Context, tx pgx.Tx, cr CommunityRules, w *houseWriter, place *plazaInfo, customerID, id int64,
	in []HouseVideo, was []byte) ([]HouseVideo, error) {
	var had []HouseVideo
	_ = json.Unmarshal(was, &had)
	out := []HouseVideo{}
	for _, v := range in {
		var state, token string
		err := tx.QueryRow(ctx, `SELECT state, token FROM videos WHERE id=$1 AND actor_type='customer' AND actor_id=$2 AND use='post' FOR SHARE`,
			v.ID, customerID).Scan(&state, &token)
		if isNoRows(err) {
			return nil, ErrValidation("a video of the home is not one uploaded here")
		}
		if err != nil {
			return nil, err
		}
		if state == "failed" {
			return nil, Err(http.StatusConflict, "VIDEO_FAILED", "the video did not come out, pick another")
		}
		if !slices.ContainsFunc(had, func(h HouseVideo) bool { return h.ID == v.ID }) {
			why, until, err := customerVideoWhy(ctx, tx, cr, w.writerState, customerID, place)
			if err != nil {
				return nil, err
			}
			if why != "" {
				return nil, errVideoWhy(why, until)
			}
			if err := videoTakenDown(ctx, tx, customerID, 0, PostMedia{T: "video", URL: videoPath + token}); err != nil {
				return nil, err
			}
			var taken bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM house_listings WHERE id <> $2 AND status NOT IN ('deleted', 'removed')
					AND videos @> jsonb_build_array(jsonb_build_object('id', $1::bigint)))`, v.ID, id).Scan(&taken); err != nil {
				return nil, err
			}
			if taken {
				return nil, ErrValidation("this video is on another home of yours")
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// ---- what the owner does with it (FY46, FY47) ----

// HousePhaseIn is the owner's switch: open (在租 / 在售), talking (有人在谈,
// 14 days at most), done (已租出 / 已卖), off (下架), renew (还在, another
// round of days; one run out comes back).
type HousePhaseIn struct {
	Phase string `json:"phase"`
}

// SetHousePhase moves a home. Rented, sold or taken off, its conversations
// close some days later.
func (a *App) SetHousePhase(ctx context.Context, customerID int64, code string, in HousePhaseIn) error {
	return a.setHousePhase(ctx, houseBy{CustomerID: customerID}, code, in)
}

func (a *App) setHousePhase(ctx context.Context, by houseBy, code string, in HousePhaseIn) error {
	if !houseCodeOK(code) {
		return errHouseNotFound
	}
	if in.Phase == "renew" {
		return a.renewHouse(ctx, by, code)
	}
	col, who := by.owner()
	if !slices.Contains([]string{"open", "talking", "done", "off"}, in.Phase) {
		return ErrValidation("unknown phase")
	}
	r, err := houseRules(ctx, a.DB)
	if err != nil {
		return err
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		var status, phase string
		err := tx.QueryRow(ctx, `SELECT id, status, phase FROM house_listings WHERE code=$1 AND `+col+`=$2 FOR UPDATE`, code, who).
			Scan(&id, &status, &phase)
		if isNoRows(err) || status == "removed" || status == "deleted" {
			return errHouseNotFound
		}
		if err != nil {
			return err
		}
		if phase == in.Phase && in.Phase != "talking" {
			return nil
		}
		switch {
		case phase == "done" || phase == "off" || phase == "expired":
			return errHouseEnded
		case status == "folded" && in.Phase != "off" && in.Phase != "done":
			return errHouseFolded
		}
		if _, err := tx.Exec(ctx, `UPDATE house_listings SET phase=$2, updated_at=now(),
				talking_until = CASE WHEN $2 = 'talking' THEN now() + make_interval(days => $3) END,
				done_at = CASE WHEN $2 = 'done' THEN now() END, gone_at = CASE WHEN $2 = 'off' THEN now() ELSE gone_at END,
				ended_at = CASE WHEN $2 IN ('done', 'off') THEN now() END,
				said_gone_at = CASE WHEN $2 IN ('done', 'off') THEN NULL ELSE said_gone_at END
			WHERE id=$1`, id, in.Phase, r.TalkingDays); err != nil {
			return err
		}
		if in.Phase == "done" || in.Phase == "off" {
			return a.endHouseDeals(ctx, tx, rules, id, in.Phase)
		}
		return nil
	})
}

// endHouseDeals tells each conversation of a home it ended, and closes them
// some days later.
func (a *App) endHouseDeals(ctx context.Context, tx pgx.Tx, rules ChannelRules, id int64, how string) error {
	rows, err := tx.Query(ctx, `SELECT id FROM deal_threads WHERE house_id=$1 AND (closes_at IS NULL OR closes_at > now())`, id)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	if _, err := endHouseViewings(ctx, tx, `h.id = $1`, id); err != nil {
		return err
	}
	ev := map[string]string{"done": "house_done", "off": "off", "removed": "off"}[how]
	for _, tid := range ids {
		t, err := loadDealThread(ctx, tx, tid, true)
		if err != nil {
			return err
		}
		if _, err := a.postDeal(ctx, tx, t, dealMsg{Sender: "system", Kind: "event", Data: map[string]any{"event": ev}}); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE deal_threads SET closes_at = now() + make_interval(days => $2)
		WHERE house_id=$1 AND (closes_at IS NULL OR closes_at > now() + make_interval(days => $2))`, id, rules.DealCloseDays)
	return err
}

// RenewHouse keeps a home up for another round of days (还在, FY46): one
// past its days comes back, one near the end goes on. It does not move up
// in "最新发布" (FY48).
func (a *App) RenewHouse(ctx context.Context, customerID int64, code string) error {
	return a.renewHouse(ctx, houseBy{CustomerID: customerID}, code)
}

func (a *App) renewHouse(ctx context.Context, by houseBy, code string) error {
	col, who := by.owner()
	r, err := houseRules(ctx, a.DB)
	if err != nil {
		return err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		var deal, status, phase, key string
		var expires time.Time
		var lat, lng, size float64
		err := tx.QueryRow(ctx, `SELECT id, deal, status, phase, expires_at, lat, lng, house_key, size_sqm FROM house_listings
			WHERE code=$1 AND `+col+`=$2 FOR UPDATE`, code, who).Scan(&id, &deal, &status, &phase, &expires, &lat, &lng, &key, &size)
		if isNoRows(err) || status == "removed" || status == "deleted" {
			return errHouseNotFound
		}
		if err != nil {
			return err
		}
		if phase == "done" || phase == "off" {
			return errHouseEnded
		}
		if phase != "expired" && time.Until(expires) > 3*24*time.Hour {
			return Err(http.StatusConflict, "TOO_EARLY", "a home is renewed in its last three days")
		}
		if phase == "expired" && by.store() {
			if err := a.mayStoreRenew(ctx, tx, r, cr, by, LatLng{lat, lng}); err != nil {
				return err
			}
		} else if phase == "expired" {
			// as a new one: a lister stopped, muted or kept out does not
			// come back, nor past the number up at once
			w, _, _, err := a.mayListHouse(ctx, tx, r, cr, by.CustomerID, LatLng{lat, lng}, false, false)
			if err != nil {
				return err
			}
			var live, today int
			if err := tx.QueryRow(ctx, houseCountsSQL, by.CustomerID).Scan(&live, &today); err != nil {
				return err
			}
			limit := r.LiveMax
			if w.newbie(r) {
				limit = r.NewbieLive
			}
			if live >= limit {
				return ErrD(http.StatusConflict, "HOUSE_TOO_MANY", "that many homes is an agent's: open a real estate store",
					map[string]any{"max": limit, "agent": limit == r.LiveMax})
			}
		}
		if phase == "expired" {
			// one home, one listing: it was listed again while this one was
			// over (FY26, review bea0966 B51a-8)
			if err := houseRepeat(ctx, tx, by, id, key, size); err != nil {
				return err
			}
		}
		days := r.RentDays
		if deal != "rent" {
			days = r.SaleDays
		}
		if _, err := tx.Exec(ctx, `UPDATE house_listings SET phase = CASE WHEN phase = 'expired' THEN 'open' ELSE phase END, ended_at = NULL,
				expires_at = now() + make_interval(days => $2), reminded_at = NULL, updated_at = now() WHERE id=$1`, id, days); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE deal_threads SET closes_at = NULL WHERE house_id=$1 AND closes_at > now()`, id)
		return err
	})
}

// DeleteHouse deletes a home of the owner's; the platform keeps it 90 days
// and its conversations can still be read for a while.
func (a *App) DeleteHouse(ctx context.Context, customerID int64, code string) error {
	return a.deleteHouse(ctx, houseBy{CustomerID: customerID}, code)
}

func (a *App) deleteHouse(ctx context.Context, by houseBy, code string) error {
	if !houseCodeOK(code) {
		return errHouseNotFound
	}
	col, who := by.owner()
	rules, err := a.channelRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		var status, phase string
		err := tx.QueryRow(ctx, `SELECT id, status, phase FROM house_listings WHERE code=$1 AND `+col+`=$2 FOR UPDATE`, code, who).
			Scan(&id, &status, &phase)
		if isNoRows(err) || status == "deleted" {
			return errHouseNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE house_listings SET status='deleted', gone_at=now(), ended_at=coalesce(ended_at, now()), updated_at=now()
			WHERE id=$1`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE moderation_cases SET status='closed', closed_at=now(), note='发布人已删除'
			WHERE target_kind='house' AND target_id=$1 AND status='open' AND NOT ('report' = ANY(sources))`, id); err != nil {
			return err
		}
		if phase == "open" || phase == "talking" {
			return a.endHouseDeals(ctx, tx, rules, id, "off")
		}
		return nil
	})
}

// MyHouseOf is a home of the owner's as its form fills in again.
func (a *App) MyHouseOf(ctx context.Context, customerID int64, code string) (*HouseIn, error) {
	return a.houseInOf(ctx, houseBy{CustomerID: customerID}, code)
}

func (a *App) houseInOf(ctx context.Context, by houseBy, code string) (*HouseIn, error) {
	if !houseCodeOK(code) {
		return nil, errHouseNotFound
	}
	col, who := by.owner()
	var in HouseIn
	var fees, msgrs, mates, photos, plans, videos, renders []byte
	var moveIn *time.Time
	var status string
	var brand, agent *int64
	err := a.DB.QueryRow(ctx, `SELECT deal, kind, role, building, tower, floor_band, floor, street, area, lat, lng, beds, baths, size_sqm, furnish,
			items, amenities, cook, pets, roommates, price, advance_months, deposit_months, fees, title_type, foreign_ok, loan, finish, built_year,
			tax_note, min_months, move_in, view_times, langs, title, intro, lang, photos, plans, videos, phone, messengers, show_phone, status,
			brand_id, agent_user_id, biz_deal, transfer_fee, frontage, food_ok, handover, license_no, renders
		FROM house_listings WHERE code=$1 AND `+col+`=$2`, code, who).
		Scan(&in.Deal, &in.Kind, &in.Role, &in.Building, &in.Tower, &in.FloorBand, &in.Floor, &in.Street, &in.Area, &in.Lat, &in.Lng, &in.Beds,
			&in.Baths, &in.SizeSqm, &in.Furnish, &in.Items, &in.Amenities, &in.Cook, &in.Pets, &mates, &in.Price, &in.Advance, &in.Deposit, &fees,
			&in.TitleType, &in.ForeignOK, &in.Loan, &in.Finish, &in.BuiltYear, &in.TaxNote, &in.MinMonths, &moveIn, &in.ViewTimes, &in.Langs,
			&in.Title, &in.Intro, &in.Lang, &photos, &plans, &videos, &in.Phone, &msgrs, &in.ShowPhone, &status,
			&brand, &agent, &in.BizDeal, &in.TransferFee, &in.Frontage, &in.FoodOK, &in.Handover, &in.LicenseNo, &renders)
	if isNoRows(err) || status == "deleted" || status == "removed" {
		return nil, errHouseNotFound
	}
	if err != nil {
		return nil, err
	}
	if brand != nil {
		in.BrandID = *brand
	}
	if agent != nil {
		in.AgentID = *agent
	}
	_ = json.Unmarshal(fees, &in.Fees)
	_ = json.Unmarshal(msgrs, &in.Msgrs)
	if string(mates) != "{}" {
		in.Roommates = &HouseRoommates{}
		_ = json.Unmarshal(mates, in.Roommates)
	}
	_ = json.Unmarshal(photos, &in.Photos)
	_ = json.Unmarshal(plans, &in.Plans)
	_ = json.Unmarshal(videos, &in.Videos)
	_ = json.Unmarshal(renders, &in.Renders)
	if in.Renders == nil {
		in.Renders = []PostPhoto{}
	}
	if moveIn != nil {
		in.MoveIn = moveIn.Format("2006-01-02")
	}
	in.NotesOK = true
	return &in, nil
}
