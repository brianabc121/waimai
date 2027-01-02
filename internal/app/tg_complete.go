package app

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// 信息完整度 (docs/LISTING_ADS_DESIGN.md §7.3, TG84): how complete a listing
// of the plaza is, 0 to 100, from what anyone sees on it. It makes E of the
// listing's ads (pricing.TgListingE, TG83) and tells the one who promotes it
// what it lacks and what each would add. Nothing here is paid for: the
// marks (看过的人说, 执照已核对, 平台核实, 推荐) are what others or the
// platform said (TG101).

// TgComplete is a listing's score and what it lacks.
type TgComplete struct {
	Score   int      `json:"score"`
	Missing []TgMiss `json:"missing"`
}

// TgMiss is an item of the table a listing lacks (or has in part), and the
// points it would add.
type TgMiss struct {
	Item   string `json:"item"`
	Points int    `json:"points"`
}

func (c *TgComplete) add(item string, got, of int) {
	c.Score += got
	if got < of {
		c.Missing = append(c.Missing, TgMiss{Item: item, Points: of - got})
	}
}

// tgHouseRow is what a home's score reads.
type tgHouseRow struct {
	id                                int64
	photos                            int
	video                             bool
	deal, kind, bizDeal               string
	building, floorBand               string
	floor                             *int
	advance, deposit, minMonths       *int
	fees                              HouseFees
	furnish, pets, cook               string
	titleType, foreignOK, loan        string
	finish, handover, taxNote, permit string
	builtYear                         *int
	transferFee                       *int64
	frontage, foodOK                  *bool
	seenSame                          int
	// licensed: the home's papers looked at within 180 days (the title, a
	// sublet's lease, a store's mandate: the mark of FY59), or the store's
	// license or that of who handles it found in the official list within a
	// year (FY56)
	licensed bool
}

// houseComplete scores homes (TG84, 房屋):
//
//	照片 8 张以上 20（4–7 张 10）        有视频 10
//	户型、面积、楼层都写了 10             入住先付和每项费用都写了 15
//	“签之前要知道的”没有一项写“没写” 15 产权已核验或执照已核对 20
//	看过的人说“一样”至少 1 个 10
func houseComplete(ctx context.Context, q Querier, ids []int64) (map[int64]*TgComplete, error) {
	out := map[int64]*TgComplete{}
	if len(ids) == 0 {
		return out, nil
	}
	err := rowsEach(ctx, q, `SELECT h.id, jsonb_array_length(h.photos), jsonb_array_length(h.videos) > 0, h.deal, h.kind, h.biz_deal, h.building,
			h.floor_band, h.floor, h.advance_months, h.deposit_months, h.min_months, h.fees, h.furnish, h.pets, h.cook, h.title_type, h.foreign_ok,
			h.loan, h.finish, h.handover, h.tax_note, h.license_no, h.built_year, h.transfer_fee, h.frontage, h.food_ok, h.seen_same,
			COALESCE(h.papers_ok_at > now() - make_interval(days => $2), false) OR EXISTS (SELECT 1 FROM house_licenses l WHERE (l.brand_id = h.brand_id OR l.user_id = h.agent_user_id)
				AND l.checked_at > now() - interval '365 days')
		FROM house_listings h WHERE h.id = ANY($1)`, []any{ids, housePapersDays}, func(r pgx.Rows) error {
		var h tgHouseRow
		var fees []byte
		if err := r.Scan(&h.id, &h.photos, &h.video, &h.deal, &h.kind, &h.bizDeal, &h.building, &h.floorBand, &h.floor, &h.advance, &h.deposit,
			&h.minMonths, &fees, &h.furnish, &h.pets, &h.cook, &h.titleType, &h.foreignOK, &h.loan, &h.finish, &h.handover, &h.taxNote,
			&h.permit, &h.builtYear, &h.transferFee, &h.frontage, &h.foodOK, &h.seenSame, &h.licensed); err != nil {
			return err
		}
		_ = json.Unmarshal(fees, &h.fees)
		out[h.id] = h.complete()
		return nil
	})
	return out, err
}

func (h *tgHouseRow) complete() *TgComplete {
	c := &TgComplete{Missing: []TgMiss{}}
	switch {
	case h.photos >= 8:
		c.add("photos", 20, 20)
	case h.photos >= 4:
		c.add("photos", 10, 20)
	default:
		c.add("photos", 0, 20)
	}
	c.add("video", tgIf(h.video, 10), 10)
	// a house (no building) has no floor to say
	c.add("layout", tgIf(h.building == "" || h.floorBand != "" || h.floor != nil, 10), 10)
	// a month's (rent, a shop rented) or the price's (sale, a shop sold or
	// handed over): the rows of 签之前要知道的 the home's page shows (FY12,
	// FY16, FY17), the money first
	monthly := h.deal == "rent" || h.deal == "biz" && h.bizDeal == "rent"
	how := func(f HouseFee) bool { return f.How != "" }
	var fees, said bool
	if monthly {
		fees = h.advance != nil && h.deposit != nil && how(h.fees.Assoc) && how(h.fees.Utilities) && how(h.fees.Internet) && how(h.fees.Parking)
		said = h.fees.AgentFee.How != "" && h.minMonths != nil
		if h.deal != "biz" {
			said = said && h.furnish != "" && h.pets != "" && h.cook != ""
		}
	} else {
		fees = how(h.fees.Assoc) && how(h.fees.Parking)
		said = h.titleType != "" && h.foreignOK != "" && h.loan != "" && h.finish != "" && h.builtYear != nil && h.taxNote != "" && h.furnish != ""
	}
	if h.deal == "biz" {
		said = said && h.bizDeal != "" && h.frontage != nil && h.foodOK != nil && (h.bizDeal != "transfer" || h.transferFee != nil)
	}
	if h.kind == "presale" {
		said = said && h.handover != "" && h.permit != ""
	}
	c.add("fees", tgIf(fees, 15), 15)
	c.add("unsaid", tgIf(said, 15), 15)
	c.add("license", tgIf(h.licensed, 20), 20)
	c.add("seen", tgIf(h.seenSame >= 1, 10), 10)
	return c
}

// ypComplete scores a directory's entry (TG84, 黄页):
//
//	有照片或门头 15     写了营业时间 15   写了价钱 15   介绍 30 字以上 10
//	写了会说的语言 5    推荐 5 个以上 20（1–4 个 10）  平台核实或平台商家 20
func (e *ypRow) complete() *TgComplete {
	c := &TgComplete{Missing: []TgMiss{}}
	photo := e.Logo != "" || e.Cover != "" || slices.ContainsFunc(e.Photos, func(m PostMedia) bool { return m.T == "image" })
	c.add("photo", tgIf(photo, 15), 15)
	c.add("hours", tgIf(e.Hours.Mode == "week" || e.Hours.Mode == "24h", 15), 15)
	c.add("price", tgIf(e.PriceNote != "", 15), 15)
	c.add("intro", tgIf(utf8.RuneCountInString(e.Intro) >= 30, 10), 10)
	c.add("langs", tgIf(len(e.Langs) > 0, 5), 5)
	switch {
	case e.Likes >= 5:
		c.add("recs", 20, 20)
	case e.Likes >= 1:
		c.add("recs", 10, 20)
	default:
		c.add("recs", 0, 20)
	}
	c.add("marked", tgIf(e.Verified || e.BranchID != 0, 20), 20)
	return c
}

// jobComplete scores jobs (TG84, 招聘):
//
//	工资写了数或范围 25       写了上班时间和休息 15    写了地点（到区）10
//	职责 30 字以上 15         写了吃住和福利 10        有门店或工作环境照片 10
//	近 30 天的投递一半以上 48 小时内回过 15
//
// The hours: the shifts or a note of them, and the days a week (the rest);
// a one-off job its days and hours. The place: the store's district, or
// the area a person showed. A photo: the job's own, or the store's cover.
// An application is answered when the one who posted it opened it within
// 48 hours (the applicant is told it was seen, OPEN_HIRING §7.4); those of
// the last 30 days counted once they had their 48 hours, withdrawn ones
// not; none, no points (as 好评 and 推荐 of the others). The items are
// named apart from the directory's (shifts, workplace) as the pages say
// them by name.
func jobComplete(ctx context.Context, q Querier, ids []int64) (map[int64]*TgComplete, error) {
	out := map[int64]*TgComplete{}
	if len(ids) == 0 {
		return out, nil
	}
	err := rowsEach(ctx, q, `SELECT j.id, j.pay_min > 0, j.kind, jsonb_array_length(j.shifts) > 0 OR btrim(j.hours_note) <> '', j.days_week > 0,
			jsonb_array_length(j.gig_dates) > 0 AND j.gig_hours > 0,
			btrim(CASE WHEN j.poster = 'person' THEN j.place_area ELSE COALESCE(b.district, '') END) <> '', j.body, cardinality(j.perks) > 0 OR j.live_in,
			jsonb_array_length(j.photos) > 0 OR j.poster = 'store' AND COALESCE(b.cover_url, '') <> '',
			(SELECT count(*) FROM hire_applications x WHERE x.post_id = j.id AND x.withdrawn_at IS NULL AND x.status <> 'asking'
				AND x.created_at > now() - interval '30 days' AND x.created_at <= now() - interval '48 hours')::int,
			(SELECT count(*) FROM hire_applications x WHERE x.post_id = j.id AND x.withdrawn_at IS NULL AND x.status <> 'asking'
				AND x.created_at > now() - interval '30 days' AND x.created_at <= now() - interval '48 hours'
				AND x.seen_at IS NOT NULL AND x.seen_at <= x.created_at + interval '48 hours')::int
		FROM hire_posts j LEFT JOIN branches b ON b.id = j.branch_id WHERE j.id = ANY($1)`, []any{ids}, func(r pgx.Rows) error {
		var id int64
		var pay, shifts, days, gig, place, perks, photo bool
		var kind, body string
		var asked, answered int
		if err := r.Scan(&id, &pay, &kind, &shifts, &days, &gig, &place, &body, &perks, &photo, &asked, &answered); err != nil {
			return err
		}
		c := &TgComplete{Missing: []TgMiss{}}
		c.add("pay", tgIf(pay, 25), 25)
		c.add("shifts", tgIf(kind == "gig" && gig || kind != "gig" && shifts && days, 15), 15)
		c.add("place", tgIf(place, 10), 10)
		c.add("duties", tgIf(utf8.RuneCountInString(strings.TrimSpace(body)) >= 30, 15), 15)
		c.add("perks", tgIf(perks, 10), 10)
		c.add("workplace", tgIf(photo, 10), 10)
		c.add("replies", tgIf(asked > 0 && answered*2 >= asked, 15), 15)
		out[id] = c
		return nil
	})
	return out, err
}

func tgIf(on bool, points int) int {
	if on {
		return points
	}
	return 0
}

// tgCheckedYear: a 推广先审 passed is good for a year (§6.3).
const tgCheckedYear = 365 * 24 * time.Hour
