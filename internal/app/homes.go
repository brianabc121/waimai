package app

// 广场“房屋” (docs/HOMES_DESIGN.md): the plaza's seventh channel, homes to
// rent (a whole home, a room in one, a bed in a room) and to buy. A
// customer lists only a home of their own, saying how (the owner, for
// family, subletting, looking for a roommate, FY20); the stores' listings,
// shops and offices, and those who look for a home come with the second
// batch. People talk about a home in its conversation (deal_threads kind
// house, homes_contact.go), are shown the number its owner gives one home
// at a time, keep it and report it. There are no public comments (FY36).
//
// No money here (§17.7): the rent, the deposit and "入住先付" are numbers
// its owner wrote, only shown; nothing is paid, ordered or counted.
// houseUpfront and housePerSqm are the only sums, and they are only shown.
//
// Tables, kinds and Go names are house: home is taken by the visits at home
// of services (home.go) and the mall's home page.
//
// This file: the platform's numbers, the countries, a listing's link and
// the two sums. homes_write.go lists and changes homes, homes_check.go is
// what holds one for the platform or turns it back, homes_read.go reads the
// channel, homes_contact.go is talking, the number, keeping and reporting,
// homes_admin.go the platform's tab and the round of the worker.

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// HouseRules are the platform's numbers for homes (FY27, FY31, FY34, FY46, FY72).
type HouseRules struct {
	// LiveMax homes of a customer up at once (rent and sale together),
	// NewbieLive for a new account (younger than NewbieDays and no
	// finished order); past LiveMax: "像是中介" (FY27, FY64)
	LiveMax    int `json:"live_max"`
	NewbieLive int `json:"newbie_live"`
	NewbieDays int `json:"newbie_days"`
	// NewDay homes one customer lists a day
	NewDay int `json:"new_day"`
	// NewHeld: a new account's first homes are looked at first (FY31)
	NewHeld int `json:"new_held"`
	// LowPct: a price under this share of the middle one of the same homes
	// near is looked at first, when LowMin of them were listed in 90 days
	LowPct int `json:"low_pct"`
	LowMin int `json:"low_min"`
	// SameBits: pictures this close (perceptual hash) are the same (FY31)
	SameBits int `json:"same_bits"`
	// the days a home to rent and one for sale stay up (FY46)
	RentDays int `json:"rent_days"`
	SaleDays int `json:"sale_days"`
	// "有人在谈" lasts so many days at most (FY47); a home rented or sold
	// stays greyed in the lists so many (FY6)
	TalkingDays int `json:"talking_days"`
	DoneDays    int `json:"done_days"`
	// a home deleted and listed again within RelistDays keeps the day it
	// first went out (FY48)
	RelistDays int `json:"relist_days"`
	// the price goes up only PriceUpDays after its last change (FY30)
	PriceUpDays int `json:"price_up_days"`
	// RevealsDay homes' numbers one is shown a day; one shown RevealsHour
	// in an hour sees none for RevealStopHours (FY34)
	RevealsDay      int `json:"reveals_day"`
	RevealsHour     int `json:"reveals_hour"`
	RevealStopHours int `json:"reveal_stop_hours"`
	// ChatsDay conversations one starts a day, ChatsNew a new account
	ChatsDay int `json:"chats_day"`
	ChatsNew int `json:"chats_new"`
	// FoldReports people saying it does not exist, asks money first or is
	// an agent in 30 days fold it until the platform looks (FY63)
	FoldReports int `json:"fold_reports"`
	// AgeMin: who lists said they are this old (FY20)
	AgeMin int `json:"age_min"`
	// a store's (FY51–FY54): StoreLive homes up at once, StoreDay listed a
	// day; its first StoreNewHeld are looked at first (FY31: 新店前 2 套)
	StoreLive    int `json:"store_live"`
	StoreDay     int `json:"store_day"`
	StoreNewHeld int `json:"store_new_held"`
	// 求租求购 (FY41, FY43): a want lasts WantDays; WantAnswersDay people
	// answer one a day; a person answers WantPersonDay wants a day, a
	// store's brand WantBrandDay
	WantDays       int `json:"want_days"`
	WantAnswersDay int `json:"want_answers_day"`
	WantPersonDay  int `json:"want_person_day"`
	WantBrandDay   int `json:"want_brand_day"`
	// 约看房 (FY35, FY38): ViewingsOpen asked at once; one who did not come
	// ViewingNoShows times in 30 days asks none for ViewingStopDays
	ViewingsOpen    int `json:"viewings_open"`
	ViewingNoShows  int `json:"viewing_no_shows"`
	ViewingStopDays int `json:"viewing_stop_days"`
	// 有人说已经租出了 (FY50): GoneVotes people in 30 days put the yellow
	// bar up; the lister has GoneDays to say it is still there
	GoneVotes int `json:"gone_votes"`
	GoneDays  int `json:"gone_days"`
	// 找房提醒 (FY9): AlertsMax kept a person, AlertsDay told a day each
	AlertsMax int `json:"alerts_max"`
	AlertsDay int `json:"alerts_day"`
	// pictures (FY24): at least PhotosMin of the home, at most PhotosMax;
	// PlansMax floor plans; VideosMax videos (FY25)
	PhotosMin int `json:"photos_min"`
	PhotosMax int `json:"photos_max"`
	PlansMax  int `json:"plans_max"`
	VideosMax int `json:"videos_max"`
	// HeldWords are what a scam says (FY31: 定金, 看房费, 人在国外 …): looked
	// at first; BannedWords never listed (FY66); DiscrimWords never written
	// (FY28: only for some nationality, people or faith); GenderWords only
	// for a room or a bed (限女生)
	HeldWords    []string `json:"held_words"`
	BannedWords  []string `json:"banned_words"`
	DiscrimWords []string `json:"discrim_words"`
	GenderWords  []string `json:"gender_words"`
}

func defaultHouseRules() HouseRules {
	return HouseRules{LiveMax: 5, NewbieLive: 1, NewbieDays: 7, NewDay: 3, NewHeld: 2, LowPct: 50, LowMin: 5, SameBits: 6,
		RentDays: 30, SaleDays: 90, TalkingDays: 14, DoneDays: 7, RelistDays: 30, PriceUpDays: 7,
		RevealsDay: 30, RevealsHour: 20, RevealStopHours: 24, ChatsDay: 30, ChatsNew: 10, FoldReports: 3, AgeMin: 18,
		PhotosMin: 3, PhotosMax: 30, PlansMax: 3, VideosMax: 3, StoreLive: 200, StoreDay: 30, StoreNewHeld: 2,
		WantDays: 30, WantAnswersDay: 20, WantPersonDay: 10, WantBrandDay: 30, ViewingsOpen: 5, ViewingNoShows: 3, ViewingStopDays: 7,
		GoneVotes: 3, GoneDays: 3, AlertsMax: 5, AlertsDay: 3,
		HeldWords: []string{"定金", "订金", "预约费", "带看费", "诚意金", "意向金", "占房费", "先转账", "先付款", "先打款", "转账给我",
			"人在国外", "我在国外", "人不在菲律宾", "寄钥匙", "快递钥匙", "钥匙寄给你", "gcash", "汇款",
			"reservation fee", "viewing fee", "holding fee", "deposit first", "pay first", "send the deposit", "i am abroad", "i'm abroad",
			"out of the country", "mail the keys", "send the keys"},
		// (not 短租 nor 民宿: "不接短租" says the other thing)
		BannedWords: []string{"日租", "周租", "按天租", "按周租", "按晚租", "钟点房", "pogo", "博彩公司", "菠菜公司", "博彩宿舍", "博彩员工",
			"代持", "借名买地", "菲律宾人名义", "用菲律宾人的名字", "买房送身份", "买房送签证", "买房移民", "包移民", "送绿卡",
			"特殊服务", "看房费", "会员费", "daily rent", "weekly rent", "per night", "staycation", "dummy", "nominee"},
		DiscrimWords: []string{"只租中国人", "只租华人", "只租给中国人", "只租给华人", "不租菲律宾人", "不租本地人", "不租黑人", "不租印度人",
			"不租外国人", "限中国人", "限华人", "限国籍", "限民族", "只租基督徒", "只租穆斯林", "不租穆斯林",
			"chinese only", "no filipinos", "no filipino", "no locals", "no indians", "no blacks", "no foreigners", "christians only", "no muslims"},
		GenderWords: []string{"限女生", "限男生", "只租女生", "只租男生", "只限女", "只限男", "仅限女", "仅限男", "女生优先", "男生优先",
			"ladies only", "female only", "females only", "male only", "males only", "girls only", "boys only"},
	}
}

func (r HouseRules) check() error {
	in := func(v, lo, hi int) bool { return v >= lo && v <= hi }
	switch {
	case !in(r.LiveMax, 1, 50), !in(r.NewbieLive, 0, r.LiveMax), !in(r.NewbieDays, 0, 90), !in(r.NewDay, 1, 50), !in(r.NewHeld, 0, 20):
		return ErrValidation("homes at once 1–50, a new account fewer, new for 0–90 days, 1–50 a day")
	case !in(r.LowPct, 1, 99), !in(r.LowMin, 1, 100), !in(r.SameBits, 0, 16):
		return ErrValidation("a low price is 1–99% of the middle one of 1–100 homes; the same picture 0–16 bits apart")
	case !in(r.RentDays, 7, 180), !in(r.SaleDays, 7, 365), !in(r.TalkingDays, 1, 60), !in(r.DoneDays, 0, 30), !in(r.RelistDays, 0, 180),
		!in(r.PriceUpDays, 0, 60):
		return ErrValidation("days out of range")
	case !in(r.RevealsDay, 1, 500), !in(r.RevealsHour, 1, 500), !in(r.RevealStopHours, 1, 720), !in(r.ChatsDay, 1, 500),
		!in(r.ChatsNew, 1, r.ChatsDay), !in(r.FoldReports, 1, 50), !in(r.AgeMin, 16, 21):
		return ErrValidation("numbers out of range")
	case !in(r.PhotosMin, 1, 10), !in(r.PhotosMax, r.PhotosMin, 50), !in(r.PlansMax, 0, 10), !in(r.VideosMax, 0, 5):
		return ErrValidation("pictures: at least 1–10, at most 50; plans 0–10; videos 0–5")
	case !in(r.StoreLive, 1, 5000), !in(r.StoreDay, 1, 1000), !in(r.StoreNewHeld, 0, 50):
		return ErrValidation("a store's homes at once 1–5000, 1–1000 a day, its first 0–50 looked at")
	case !in(r.WantDays, 7, 90), !in(r.WantAnswersDay, 1, 200), !in(r.WantPersonDay, 1, 200), !in(r.WantBrandDay, 1, 1000):
		return ErrValidation("a want lasts 7–90 days; 1–200 answer one a day; a person answers 1–200 a day, a brand 1–1000")
	case !in(r.ViewingsOpen, 1, 20), !in(r.ViewingNoShows, 1, 20), !in(r.ViewingStopDays, 1, 90):
		return ErrValidation("visits asked at once 1–20; 1–20 missed stop one for 1–90 days")
	case !in(r.GoneVotes, 1, 50), !in(r.GoneDays, 1, 30), !in(r.AlertsMax, 1, 20), !in(r.AlertsDay, 1, 20):
		return ErrValidation("1–50 people say it is gone, 1–30 days to answer; 1–20 searches kept, told 1–20 times a day")
	}
	for _, l := range [][]string{r.HeldWords, r.BannedWords, r.DiscrimWords, r.GenderWords} {
		if len(l) > 500 {
			return ErrValidation("500 words at most a list")
		}
		for _, w := range l {
			if utf8.RuneCountInString(strings.TrimSpace(w)) > 40 {
				return ErrValidation("a word is 40 characters at most")
			}
		}
	}
	return nil
}

func houseRules(ctx context.Context, q Querier) (HouseRules, error) {
	r := defaultHouseRules()
	var raw []byte
	err := q.QueryRow(ctx, `SELECT rules FROM house_settings`).Scan(&raw)
	if err != nil && !isNoRows(err) {
		return r, err
	}
	if raw != nil {
		if err := json.Unmarshal(raw, &r); err != nil {
			return defaultHouseRules(), nil
		}
	}
	return r, nil
}

// HouseRulesOf are the numbers in force, for the platform's page.
func (a *App) HouseRulesOf(ctx context.Context) (HouseRules, error) { return houseRules(ctx, a.DB) }

// SaveHouseRules replaces the numbers.
func (a *App) SaveHouseRules(ctx context.Context, actor AdminActor, r HouseRules) (HouseRules, error) {
	clean := func(l []string) []string {
		out := []string{}
		for _, w := range l {
			if w = strings.TrimSpace(w); w != "" && !slices.Contains(out, w) {
				out = append(out, w)
			}
		}
		return out
	}
	r.HeldWords, r.BannedWords, r.DiscrimWords, r.GenderWords = clean(r.HeldWords), clean(r.BannedWords), clean(r.DiscrimWords), clean(r.GenderWords)
	if err := r.check(); err != nil {
		return r, err
	}
	b, _ := json.Marshal(r)
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO house_settings (id, rules, updated_at, updated_by) VALUES (true, $1, now(), $2)
			ON CONFLICT (id) DO UPDATE SET rules=EXCLUDED.rules, updated_at=now(), updated_by=EXCLUDED.updated_by`, b, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "homes.rules", "house_settings", 0, r)
	})
	return r, err
}

// ---- the countries (FY23, FY72) ----

// HouseCountry is the switch of homes in one country and its caps: how
// many months ahead and of deposit a landlord may ask; up to RentLine a
// month (minor units, 0: no such law) the law's lower ones (the
// Philippines' RA 9653 §7: one ahead, two of deposit).
type HouseCountry struct {
	Code        string            `json:"code"`
	Mode        string            `json:"mode"` // open, view, off
	AdvanceMax  int               `json:"advance_max"`
	DepositMax  int               `json:"deposit_max"`
	RentLine    int64             `json:"rent_line"`
	LineAdvance int               `json:"line_advance"`
	LineDeposit int               `json:"line_deposit"`
	SaleNote    map[string]string `json:"sale_note"`
	AreaUnit    string            `json:"area_unit"` // sqm, sqft
	Currency    string            `json:"currency"`
	// the numbers of agents (FY56) and of homes not built yet (FY58): what
	// the country calls them (PRC REB, PRC, DHSUD LTS), whether one lists
	// without them, where they are looked up
	AgentNoName       string `json:"agent_no_name"`
	StaffNoName       string `json:"staff_no_name"`
	AgentNoRequired   bool   `json:"agent_no_required"`
	AgentCheckURL     string `json:"agent_check_url"`
	PresaleNoName     string `json:"presale_no_name"`
	PresaleNoRequired bool   `json:"presale_no_required"`
	PresaleCheckURL   string `json:"presale_check_url"`
	// Homes: how many are up there now, for the platform's list
	Homes int `json:"homes"`
}

var houseModes = []string{"open", "view", "off"}

// defaultHouseCountry is a country nobody set: open, three and three.
func defaultHouseCountry(cc string) *HouseCountry {
	cur := CurrencyOf(cc)
	if cur == "" {
		cur = "USD" // a country with no money of its own here (a test's)
	}
	return &HouseCountry{Code: cc, Mode: "open", AdvanceMax: 3, DepositMax: 3, LineAdvance: 1, LineDeposit: 2, SaleNote: map[string]string{},
		AreaUnit: "sqm", Currency: cur}
}

func houseCountry(ctx context.Context, q Querier, cc string) (*HouseCountry, error) {
	cc = strings.ToUpper(strings.TrimSpace(cc))
	c := defaultHouseCountry(cc)
	if cc == "" {
		return c, nil
	}
	var note []byte
	err := q.QueryRow(ctx, `SELECT mode, advance_max, deposit_max, rent_line, line_advance, line_deposit, sale_note, area_unit,
			agent_no_name, staff_no_name, agent_no_required, agent_check_url, presale_no_name, presale_no_required, presale_check_url
		FROM house_countries WHERE country_code=$1`, cc).Scan(&c.Mode, &c.AdvanceMax, &c.DepositMax, &c.RentLine, &c.LineAdvance, &c.LineDeposit,
		&note, &c.AreaUnit, &c.AgentNoName, &c.StaffNoName, &c.AgentNoRequired, &c.AgentCheckURL, &c.PresaleNoName, &c.PresaleNoRequired,
		&c.PresaleCheckURL)
	if isNoRows(err) {
		return c, nil
	}
	_ = json.Unmarshal(note, &c.SaleNote)
	if c.SaleNote == nil {
		c.SaleNote = map[string]string{}
	}
	return c, err
}

// caps are the most months ahead and of deposit a home of this rent may
// ask (FY23): the law's lower ones up to its line.
func (c *HouseCountry) caps(rent int64) (advance, deposit int) {
	if c.RentLine > 0 && rent <= c.RentLine {
		return min(c.LineAdvance, c.AdvanceMax), min(c.LineDeposit, c.DepositMax)
	}
	return c.AdvanceMax, c.DepositMax
}

// HouseModeOf is the mode of homes in a country, for the plaza's bar (FY1).
func (a *App) HouseModeOf(ctx context.Context, cc string) (string, error) {
	c, err := houseCountry(ctx, a.DB, cc)
	if err != nil {
		return "", err
	}
	return c.Mode, nil
}

// HouseCountries lists the countries set, and those with homes up.
func (a *App) HouseCountries(ctx context.Context) ([]*HouseCountry, error) {
	rows, err := a.DB.Query(ctx, `SELECT k.cc, coalesce((SELECT count(*) FROM house_listings h WHERE h.country_code = k.cc
			AND h.status = 'published' AND h.phase IN ('open', 'talking')), 0)
		FROM (SELECT country_code AS cc FROM house_countries UNION SELECT DISTINCT country_code FROM house_listings WHERE country_code <> '') k
		ORDER BY k.cc`)
	if err != nil {
		return nil, err
	}
	type row struct {
		cc string
		n  int
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		return x, r.Scan(&x.cc, &x.n)
	})
	if err != nil {
		return nil, err
	}
	out := []*HouseCountry{}
	for _, x := range list {
		c, err := houseCountry(ctx, a.DB, x.cc)
		if err != nil {
			return nil, err
		}
		c.Homes = x.n
		out = append(out, c)
	}
	return out, nil
}

// SaveHouseCountry sets a country's switch and caps.
func (a *App) SaveHouseCountry(ctx context.Context, actor AdminActor, in HouseCountry) (*HouseCountry, error) {
	in.Code = strings.ToUpper(strings.TrimSpace(in.Code))
	if in.AreaUnit == "" {
		in.AreaUnit = "sqm"
	}
	switch {
	case !regexp.MustCompile(`^[A-Z]{2}$`).MatchString(in.Code):
		return nil, ErrValidation("a country's two letters")
	case !slices.Contains(houseModes, in.Mode):
		return nil, ErrValidation("open, view or off")
	case in.AdvanceMax < 0 || in.AdvanceMax > 24 || in.DepositMax < 0 || in.DepositMax > 24 || in.LineAdvance < 0 || in.LineAdvance > 24 ||
		in.LineDeposit < 0 || in.LineDeposit > 24 || in.RentLine < 0:
		return nil, ErrValidation("months ahead and of deposit are 0–24")
	case in.AreaUnit != "sqm" && in.AreaUnit != "sqft":
		return nil, ErrValidation("square metres or feet")
	}
	for _, s := range []*string{&in.AgentNoName, &in.StaffNoName, &in.PresaleNoName, &in.AgentCheckURL, &in.PresaleCheckURL} {
		*s = strings.TrimSpace(*s)
	}
	switch {
	case utf8.RuneCountInString(in.AgentNoName) > 30 || utf8.RuneCountInString(in.StaffNoName) > 30 || utf8.RuneCountInString(in.PresaleNoName) > 30:
		return nil, ErrValidation("a number's name is 30 characters at most")
	case in.AgentCheckURL != "" && !strings.HasPrefix(in.AgentCheckURL, "https://"), in.PresaleCheckURL != "" && !strings.HasPrefix(in.PresaleCheckURL, "https://"),
		len(in.AgentCheckURL) > 300, len(in.PresaleCheckURL) > 300:
		return nil, ErrValidation("where one looks a number up is an https:// address")
	case in.AgentNoRequired && in.AgentNoName == "", in.PresaleNoRequired && in.PresaleNoName == "":
		return nil, ErrValidation("name the number a store has to give")
	}
	note := map[string]string{}
	for k, v := range in.SaleNote {
		if v = strings.TrimSpace(v); v != "" && IsLang(k) {
			if utf8.RuneCountInString(v) > 300 {
				return nil, ErrValidation("the line is 300 characters at most")
			}
			note[k] = v
		}
	}
	nb, _ := json.Marshal(note)
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO house_countries (country_code, mode, advance_max, deposit_max, rent_line, line_advance, line_deposit,
				sale_note, area_unit, agent_no_name, staff_no_name, agent_no_required, agent_check_url, presale_no_name, presale_no_required,
				presale_check_url, updated_at, updated_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$11,$12,$13,$14,$15,$16,$17,now(),$10)
			ON CONFLICT (country_code) DO UPDATE SET mode=EXCLUDED.mode, advance_max=EXCLUDED.advance_max, deposit_max=EXCLUDED.deposit_max,
				rent_line=EXCLUDED.rent_line, line_advance=EXCLUDED.line_advance, line_deposit=EXCLUDED.line_deposit, sale_note=EXCLUDED.sale_note,
				area_unit=EXCLUDED.area_unit, agent_no_name=EXCLUDED.agent_no_name, staff_no_name=EXCLUDED.staff_no_name,
				agent_no_required=EXCLUDED.agent_no_required, agent_check_url=EXCLUDED.agent_check_url, presale_no_name=EXCLUDED.presale_no_name,
				presale_no_required=EXCLUDED.presale_no_required, presale_check_url=EXCLUDED.presale_check_url, updated_at=now(), updated_by=EXCLUDED.updated_by`,
			in.Code, in.Mode, in.AdvanceMax, in.DepositMax, in.RentLine, in.LineAdvance, in.LineDeposit, nb, in.AreaUnit, actor.ID,
			in.AgentNoName, in.StaffNoName, in.AgentNoRequired, in.AgentCheckURL, in.PresaleNoName, in.PresaleNoRequired, in.PresaleCheckURL); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "homes.country", "house_countries", 0, in)
	})
	if err != nil {
		return nil, err
	}
	out, err := houseCountry(ctx, a.DB, in.Code)
	if err != nil {
		return nil, err
	}
	// with how many are out in it, as the list says
	return out, a.DB.QueryRow(ctx, houseCountryHomesSQL, in.Code).Scan(&out.Homes)
}

// houseCountryHomesSQL: how many homes are out in a country.
const houseCountryHomesSQL = `SELECT count(*) FROM house_listings h WHERE h.country_code = $1 AND h.status = 'published' AND h.phase IN ('open', 'talking')`

// ---- a home's link ----

var houseCodeRe = regexp.MustCompile(`^[A-Z0-9]{8}$`)

func houseCodeOK(s string) bool { return houseCodeRe.MatchString(s) }

func newHouseCode(ctx context.Context, q Querier) (string, error) {
	for range 5 {
		// the group orders' letters, none read as another (no I, L, O, 0, 1)
		c := strings.ToUpper(newGoCode())
		var taken bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM house_listings WHERE code=$1)`, c).Scan(&taken); err != nil {
			return "", err
		}
		if !taken {
			return c, nil
		}
	}
	return "", Err(http.StatusServiceUnavailable, "TRY_AGAIN", "try again")
}

// ---- the two sums, only shown (FY14, §17.7) ----

// HouseUpfront is what a tenant pays on the day of signing (入住先付,
// FY14): the months ahead and of deposit times the rent, and the agent's
// fee when the tenant pays it (in months of rent, or a sum). Months not
// written count as none: the page says "没写" for them.
type HouseUpfront struct {
	Advance  int64 `json:"advance"`   // months ahead × rent
	Deposit  int64 `json:"deposit"`   // months of deposit × rent
	AgentFee int64 `json:"agent_fee"` // what the tenant pays the agent
	Total    int64 `json:"total"`
}

// houseUpfront sums 入住先付 of a rent a month (FY14). Nothing is paid
// through the platform: the number is only shown.
func houseUpfront(rent int64, advance, deposit *int, fee HouseAgentFee) HouseUpfront {
	var out HouseUpfront
	if advance != nil {
		out.Advance = rent * int64(*advance)
	}
	if deposit != nil {
		out.Deposit = rent * int64(*deposit)
	}
	switch fee.How {
	case "months":
		// half months are written as tenths: 0.5 is 5
		out.AgentFee = rent * int64(fee.Tenths) / 10
	case "amount":
		out.AgentFee = fee.Amount
	}
	out.Total = out.Advance + out.Deposit + out.AgentFee
	return out
}

// HouseUpfrontOf is houseUpfront, for the tests of its numbers.
func HouseUpfrontOf(rent int64, advance, deposit *int, fee HouseAgentFee) HouseUpfront {
	return houseUpfront(rent, advance, deposit, fee)
}

// housePerSqm is the price of a square metre of a home for sale (FY14,
// FY16): the price over the floor area, to the nearest minor unit; 0 when
// it has no area.
func housePerSqm(price int64, sqm float64) int64 {
	if sqm <= 0 {
		return 0
	}
	return int64(math.Round(float64(price) / sqm))
}

// HousePerSqmOf is housePerSqm, for the tests of its numbers.
func HousePerSqmOf(price int64, sqm float64) int64 { return housePerSqm(price, sqm) }

// ---- errors ----

var (
	errHouseNotFound = Err(http.StatusNotFound, "HOUSE_NOT_FOUND", "no such home")
	errHouseView     = Err(http.StatusForbidden, "HOUSE_VIEW_ONLY", "listing homes is not open in this country yet")
	errHouseOff      = Err(http.StatusForbidden, "HOUSE_OFF", "homes are not open in this country")
	errHouseNoPlace  = Err(http.StatusUnprocessableEntity, "HOUSE_NO_PLACE", "the place is not in a city of the platform")
	errHouseFolded   = Err(http.StatusConflict, "HOUSE_FOLDED", "the home is hidden after reports until the platform decides")
	errHouseEnded    = Err(http.StatusConflict, "HOUSE_ENDED", "the home was rented, sold, taken off or ran out of days")
	errHouseNotes    = Err(http.StatusForbidden, "HOUSE_NOTES", "read the notes of listing a home first")
)

func errHouseStopped(until time.Time) *Error {
	e := Err(http.StatusForbidden, "HOUSE_STOPPED", "you cannot list homes nor start conversations about them for now")
	if until.Year() < 9000 {
		e.Details = map[string]any{"until": until}
	} else {
		e.Details = map[string]any{"forever": true}
	}
	return e
}
