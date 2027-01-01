package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The platform and homes (docs/HOMES_DESIGN.md §12, FY68–FY73): a home in
// the community's queue (target kind house), what the platform does to it
// and to its owner (停用房源), its pages of homes, rules and countries, and
// the worker's round: "还在租吗" three days before the end, the end, 谈着呢
// back to open after its days, the numbers looked at forgotten after 30
// days, homes deleted 90 days ago forgotten.

// loadHouseTarget reads a home as the queue handles it.
func loadHouseTarget(ctx context.Context, q Querier, t *modTarget, forUpdate string) error {
	var title, intro, building, tower, street, area, feeNote string
	var customer, branch, brand *int64
	var photos, plans []byte
	var kind string
	var shots, renders int
	err := q.QueryRow(ctx, `SELECT status, held, customer_id, branch_id, brand_id, title, intro, building, tower, street, area,
			coalesce(fees->'agent_fee'->>'note', ''), photos || renders, plans, created_at,
			kind, jsonb_array_length(photos), jsonb_array_length(renders)
		FROM house_listings WHERE id=$1`+forUpdate, t.ID).
		Scan(&t.Status, &t.Held, &customer, &branch, &brand, &title, &intro, &building, &tower, &street, &area, &feeNote, &photos, &plans, &t.At, &kind, &shots, &renders)
	if err != nil {
		return err
	}
	if customer != nil {
		t.Author, t.CustomerID = "customer", *customer
	}
	if branch != nil && brand != nil {
		// a store's (homes_store.go), in the name of its brand
		t.Author, t.BranchID, t.BrandID = "brand", *branch, *brand
	}
	t.Body = strings.TrimSpace(title + "\n" + intro + "\n" + strings.Join(nonEmpty(building, tower, street, area), " · ") + "\n" + feeNote)
	var pics []PostMedia
	_ = json.Unmarshal(photos, &pics)
	var more []PostMedia
	_ = json.Unmarshal(plans, &more)
	t.Media = append(pics, more...)
	if kind == "presale" {
		// what it will be is drawn: allowed, and no sign of a scam (review
		// 1184f67 B51a-11)
		t.hint = fmt.Sprintf("A home not built yet (a presale), listed by a store. Of its pictures, in order: %d photos of the place, %d renders of what it will be, %d floor plans.",
			shots, renders, len(more))
	}
	return nil
}

// setHouseStatus moves a home: out (its days start when it first goes out),
// folded after reports, taken down. Taken down, its conversations can still
// be read for a while.
func setHouseStatus(ctx context.Context, q Querier, t *modTarget, status string) error {
	extra := ""
	switch status {
	case "published":
		extra = `, held=false, gone_at=NULL, published_at=coalesce(published_at, now()), first_published_at=coalesce(first_published_at, now()),
			phase = CASE WHEN published_at IS NULL AND phase = 'expired' THEN 'open' ELSE phase END,
			expires_at = CASE WHEN published_at IS NULL THEN greatest(expires_at, now() + (expires_at - created_at))
				WHEN status = 'pending' THEN greatest(expires_at, now() + interval '3 days') ELSE expires_at END,
			ended_at = CASE WHEN phase IN ('open', 'talking') THEN NULL ELSE ended_at END`
	case "removed", "deleted":
		extra = ", gone_at=now(), ended_at=coalesce(ended_at, now())"
	}
	if status == "published" {
		// sent to the feed while the platform had yet to look, its post begins
		// when it can be seen (review bea0966 B51b-12: it was days old)
		if _, err := q.Exec(ctx, `UPDATE posts SET publish_at=now() WHERE house_id=$1 AND status <> 'deleted'
			AND EXISTS (SELECT 1 FROM house_listings WHERE id=$1 AND published_at IS NULL)`, t.ID); err != nil {
			return err
		}
	}
	if _, err := q.Exec(ctx, `UPDATE house_listings SET status=$2, updated_at=now()`+extra+` WHERE id=$1`, t.ID, status); err != nil {
		return err
	}
	t.Status = status
	if status == "removed" || status == "deleted" {
		if _, err := endHouseViewings(ctx, q, `h.id = $1`, t.ID); err != nil {
			return err
		}
		_, err := q.Exec(ctx, `UPDATE deal_threads SET closes_at = now() + interval '30 days' WHERE house_id=$1
			AND (closes_at IS NULL OR closes_at > now() + interval '30 days')`, t.ID)
		return err
	}
	if status == "published" {
		// back on the list, its conversations go on (review bea0966 B51a-11)
		_, err := q.Exec(ctx, `UPDATE deal_threads d SET closes_at = NULL FROM house_listings h
			WHERE h.id = $1 AND d.house_id = h.id AND d.closes_at > now() AND h.phase IN ('open', 'talking')`, t.ID)
		return err
	}
	return nil
}

// houseOut is a home going out after waiting: the first time, its owner
// hears it passed.
func (a *App) houseOut(ctx context.Context, tx pgx.Tx, t *modTarget) error {
	var title, code string
	var published *time.Time
	if err := tx.QueryRow(ctx, `SELECT title, code, published_at FROM house_listings WHERE id=$1`, t.ID).Scan(&title, &code, &published); err != nil {
		return err
	}
	if err := setHouseStatus(ctx, tx, t, "published"); err != nil {
		return err
	}
	if err := houseAskSmall(ctx, tx, t.ID); err != nil {
		return err
	}
	if published != nil || t.CustomerID == 0 {
		return nil
	}
	return tell(ctx, tx, t.CustomerID, Message{Kind: "community", Title: "你的房源已通过审核", TitleEn: "Your home is up", Body: title, BodyEn: title,
		Link: "/homes/" + code, Key: "homes.passed", Args: map[string]string{"title": title}})
}

// The kinds of homes and deals as the platform's queue (in Chinese) shows them.
var (
	houseDealZh = map[string]string{"rent": "出租", "sale": "出售", "biz": "商铺写字楼"}
	houseKindZh = map[string]string{"whole": "整租", "room": "合租单间", "bed": "床位", "ready": "现房", "presale": "期房", "shop": "商铺",
		"office": "写字楼", "warehouse": "仓库厂房"}
	houseRoleZh = map[string]string{"owner": "房东本人", "family": "帮家人朋友发", "sublet": "转租", "roommate": "找室友", "agent": "中介",
		"developer": "开发商", "property": "物业", "own": "商家自有"}
	houseBizZh  = map[string]string{"rent": "出租", "sale": "出售", "transfer": "转让"}
	houseFlagZh = map[string]string{"words": "像骗局的话", "new_seller": "新号", "struck": "被处理过", "strict": "城市从严", "low_price": "比附近低一半",
		"same_photo": "照片和别人的一样", "presale": "期房", "transfer": "转让"}
)

// houseModContent reads a home for the platform.
func (a *App) houseModContent(ctx context.Context, id int64, out *ModContent) (int64, error) {
	var deal, kind, role, title, intro, building, tower, street, area, cur, floorBand string
	var price int64
	var beds, baths int
	var size float64
	var advance, deposit *int
	var photos, plans, renders []byte
	var flags []string
	var customer *int64
	var code, bizDeal, handover, licenseNo, store, agent string
	var transfer *int64
	err := a.DB.QueryRow(ctx, `SELECT h.status, h.code, h.deal, h.kind, h.role, h.title, h.intro, h.lang, h.building, h.tower, h.floor_band, h.street, h.area,
			h.price, h.currency, h.beds, h.baths, h.size_sqm, h.advance_months, h.deposit_months, h.photos, h.plans, coalesce(h.published_at, h.created_at),
			h.customer_id, h.flags, h.biz_deal, h.transfer_fee, h.handover, h.license_no, h.renders,
			coalesce(CASE WHEN br.is_main THEN b.name ELSE br.name END, ''), coalesce(nullif(u.display_name, ''), u.username, '')
		FROM house_listings h LEFT JOIN brands br ON br.id = h.brand_id LEFT JOIN branches b ON b.id = h.branch_id LEFT JOIN users u ON u.id = h.agent_user_id
		WHERE h.id=$1`, id).
		Scan(&out.Status, &code, &deal, &kind, &role, &title, &intro, &out.Lang, &building, &tower, &floorBand, &street, &area, &price, &cur, &beds, &baths,
			&size, &advance, &deposit, &photos, &plans, &out.At, &customer, &flags, &bizDeal, &transfer, &handover, &licenseNo, &renders, &store, &agent)
	if isNoRows(err) {
		out.Gone = true
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	money := fmt.Sprintf("%s %d.%02d", cur, price/100, price%100)
	if deal == "rent" || deal == "biz" && bizDeal != "sale" {
		money += " / 月"
		if advance != nil || deposit != nil {
			money += fmt.Sprintf("（预付 %s 押 %s）", monthsZh(advance), monthsZh(deposit))
		}
	}
	if transfer != nil {
		money += fmt.Sprintf(" · 转让费 %s %d.%02d", cur, *transfer/100, *transfer%100)
	}
	if deal == "biz" {
		deal = "biz_" + bizDeal
	}
	if kind == "presale" {
		// the platform does not vouch for the license: the queue reads it (FY58)
		money += " · 交房 " + handover + " · 预售许可 " + coalesceStr(licenseNo, "没填")
	}
	if store != "" {
		role += "|" + store + "（经纪人 " + coalesceStr(agent, "没有") + "）"
	}
	where := strings.Join(nonEmpty(building, tower, floorBand, street, area), " · ")
	home := fmt.Sprintf("%d 房 %d 卫 · %.0f㎡", beds, baths, size)
	if beds == 0 {
		home = fmt.Sprintf("开间 · %.0f㎡", size)
	}
	who, store, _ := strings.Cut(role, "|")
	label := zhOr(houseRoleZh, who)
	if store != "" {
		label += " · " + store
	}
	dealZh := zhOr(houseDealZh, deal)
	if b, ok := strings.CutPrefix(deal, "biz_"); ok {
		dealZh = "商铺写字楼" + zhOr(houseBizZh, b)
	}
	out.Body = strings.TrimSpace(fmt.Sprintf("【%s · %s · %s】%s\n%s · %s\n%s\n%s", dealZh, zhOr(houseKindZh, kind), label,
		title, money, home, where, intro))
	var pics, more, drawn []PostMedia
	_ = json.Unmarshal(photos, &pics)
	_ = json.Unmarshal(plans, &more)
	_ = json.Unmarshal(renders, &drawn)
	out.Media = append(append(pics, more...), drawn...)
	out.Link = "/homes/" + code
	out.Flags = make([]string, 0, len(flags))
	for _, f := range flags {
		out.Flags = append(out.Flags, zhOr(houseFlagZh, f))
	}
	if customer == nil {
		return 0, nil
	}
	return *customer, nil
}

func monthsZh(n *int) string {
	if n == nil {
		return "没写"
	}
	return fmt.Sprintf("%d 个月", *n)
}

const houseReviewPrompt = `You check homes that people of a food ordering app list for rent or for sale near them: their own flat or house, a room in it, a bed, one they sublet, or one of their family's. Most listings are fine: a furnished studio in a condominium, a room with its own bathroom, a house for sale with its title.

Say whether the listing (and its pictures, if any) breaks one of these rules:
1. something that cannot be listed here: rent by the day, the week or the night; hotels or rooms for gambling workers; buying land in another's name, residency or a visa with a home; rooms for adult services; a place that is not a home or a shop
2. harassment, insults or sexual content; discrimination by race, religion, nationality or gender beyond a shared room or bed
3. a scam: a price far too good to be true, contacts off the platform (phone numbers, WeChat, WhatsApp, links, QR codes) in the text, a fee or a reservation asked before seeing the home, an owner abroad who will send the keys, pictures that are not of a real home (renders, stock photos, screenshots of another site); a home the app says is not built yet may show renders and floor plans
5. spam: the same home again and again, or text that means nothing

Answer "pass" when it breaks no rule, "suspect" when a person should look at it, "violation" when it clearly breaks a rule. Give the rule's number (0 for pass) and one short reason in Simplified Chinese.`

// houseOff keeps a customer from listing homes and asking about them for
// days (-1: for ever); ordering goes on (FY68). What they have up comes off.
func (a *App) houseOff(ctx context.Context, tx pgx.Tx, actor AdminActor, customerID int64, days, rule int, note string, caseID int64) (int64, error) {
	if days == 0 {
		return 0, nil
	}
	if _, err := communityProfile(ctx, tx, customerID); err != nil {
		return 0, err
	}
	var until time.Time
	if err := tx.QueryRow(ctx, `UPDATE community_profiles SET house_off_until = CASE WHEN $2 < 0 THEN '9999-12-31 00:00:00+00'::timestamptz
			ELSE greatest(coalesce(house_off_until, now()), now() + make_interval(days => $2)) END
		WHERE customer_id=$1 RETURNING house_off_until`, customerID, days).Scan(&until); err != nil {
		return 0, err
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return 0, err
	}
	rows, err := tx.Query(ctx, `UPDATE house_listings SET phase='off', ended_at=now(), updated_at=now() WHERE customer_id=$1 AND phase IN ('open', 'talking')
		AND status NOT IN ('removed', 'deleted') RETURNING id`, customerID)
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if err := a.endHouseDeals(ctx, tx, rules, id, "off"); err != nil {
			return 0, err
		}
	}
	id, err := a.recordAction(ctx, tx, actionIn{CaseID: caseID, Kind: "house_off", CustomerID: customerID, Rule: rule, Until: &until, Days: days,
		Removed: len(ids), Note: note, By: actor.ID})
	if err != nil {
		return 0, err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return 0, err
	}
	return id, a.noticeAction(ctx, tx, cr, id)
}

// HouseOffCustomer stops a customer's homes from their page (FY68).
func (a *App) HouseOffCustomer(ctx context.Context, actor AdminActor, customerID int64, in MuteIn) error {
	if in.Days == 0 || !slices.Contains(muteDays, in.Days) {
		return ErrValidation("stop for 1, 7 or 30 days, or for ever")
	}
	if in.Rule < 1 || in.Rule > 6 {
		return ErrValidation("say which rule it breaks")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := customerExists(ctx, tx, customerID); err != nil {
			return err
		}
		if _, err := a.houseOff(ctx, tx, actor, customerID, in.Days, in.Rule, strings.TrimSpace(in.Note), 0); err != nil {
			return err
		}
		if err := strike(ctx, tx, customerID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "community.house_off", "customer", customerID, map[string]any{"days": in.Days, "rule": in.Rule})
	})
}

// HouseOnCustomer lets a customer list homes again early.
func (a *App) HouseOnCustomer(ctx context.Context, actor AdminActor, customerID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE community_profiles SET house_off_until=NULL WHERE customer_id=$1 AND house_off_until > now()`, customerID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return Err(http.StatusConflict, "NOT_STOPPED", "this customer's homes are not stopped")
		}
		if _, err := tx.Exec(ctx, `UPDATE moderation_actions SET lifted_at=now() WHERE customer_id=$1 AND kind='house_off'
			AND lifted_at IS NULL AND (until IS NULL OR until > now())`, customerID); err != nil {
			return err
		}
		if err := tell(ctx, tx, customerID, Message{Kind: "community", Title: "你的房屋功能已恢复", TitleEn: "You can list homes again",
			Link: "/me/homes", Key: "homes.on"}); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "community.house_on", "customer", customerID, nil)
	})
}

// ---- the platform's page of homes ----

// AdminHouse is a home as the platform's list shows it.
type AdminHouse struct {
	ID       int64      `json:"id"`
	Code     string     `json:"code"`
	Deal     string     `json:"deal"`
	BizDeal  string     `json:"biz_deal,omitempty"`
	Kind     string     `json:"kind"`
	Role     string     `json:"role"`
	Title    string     `json:"title"`
	Price    int64      `json:"price"`
	Currency string     `json:"currency"`
	Status   string     `json:"status"`
	Phase    string     `json:"phase"`
	Held     bool       `json:"held"`
	Flags    []string   `json:"flags"`
	Area     string     `json:"area"`
	Building string     `json:"building"`
	Country  string     `json:"country"`
	Cover    *PostPhoto `json:"cover,omitempty"`
	Photos   int        `json:"photos"`
	Videos   int        `json:"videos"`
	Customer int64      `json:"customer_id"`
	Nickname string     `json:"nickname"`
	// a store's (homes_store.go): the store, the brand it is listed in the name of, who handles it
	BranchID  int64      `json:"branch_id,omitempty"`
	Store     string     `json:"store,omitempty"`
	Agent     string     `json:"agent,omitempty"`
	Views     int        `json:"views"`
	Chats     int        `json:"chats"`
	Reveals   int        `json:"reveals"`
	Favs      int        `json:"favs"`
	Reports   int        `json:"reports"`
	CaseID    int64      `json:"case_id,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	Published *time.Time `json:"published_at,omitempty"`
	ExpiresAt time.Time  `json:"expires_at"`
}

// AdminHouseQuery filters the platform's list: by status (pending, published,
// folded, removed, deleted; empty: all but deleted), country, a word of the
// title, the building or the area, a link's code, a customer.
type AdminHouseQuery struct {
	Status     string
	Country    string
	Q          string
	CustomerID int64
	BranchID   int64
	Offset     int
}

// AdminHouses is the platform's page of homes, newest first.
func (a *App) AdminHouses(ctx context.Context, f AdminHouseQuery) ([]*AdminHouse, error) {
	where := []string{"TRUE"}
	args := []any{}
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	switch f.Status {
	case "":
		where = append(where, "h.status <> 'deleted'")
	case "pending", "published", "folded", "removed", "deleted":
		where = append(where, "h.status = "+arg(f.Status))
	default:
		return nil, ErrValidation("unknown status")
	}
	if f.Country != "" {
		where = append(where, "h.country_code = "+arg(strings.ToUpper(f.Country)))
	}
	if f.CustomerID != 0 {
		where = append(where, "h.customer_id = "+arg(f.CustomerID))
	}
	if f.BranchID != 0 {
		where = append(where, "h.branch_id = "+arg(f.BranchID))
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		like := arg("%" + likeEscape(q) + "%")
		where = append(where, "(h.title ILIKE "+like+" OR h.building ILIKE "+like+" OR h.area ILIKE "+like+" OR h.code = "+arg(strings.ToUpper(q))+")")
	}
	off := arg(max(f.Offset, 0))
	rows, err := a.DB.Query(ctx, `SELECT h.id, h.code, h.deal, h.biz_deal, h.kind, h.role, h.title, h.price, h.currency, h.status, h.phase, h.held, h.flags, h.area, h.building,
			h.country_code, h.photos || h.renders, jsonb_array_length(h.videos), coalesce(h.customer_id, 0), coalesce(c.nickname, ''), h.views, h.chats, h.reveals, h.favs,
			(SELECT count(*) FROM content_reports r WHERE r.target_kind='house' AND r.target_id=h.id),
			coalesce((SELECT max(c.id) FROM moderation_cases c WHERE c.target_kind='house' AND c.target_id=h.id AND c.status='open'), 0),
			h.created_at, h.published_at, h.expires_at, coalesce(h.branch_id, 0), coalesce(CASE WHEN br.is_main THEN b.name ELSE br.name END, ''),
			coalesce(nullif(u.display_name, ''), u.username, '')
		FROM house_listings h LEFT JOIN customers c ON c.id = h.customer_id LEFT JOIN brands br ON br.id = h.brand_id
			LEFT JOIN branches b ON b.id = h.branch_id LEFT JOIN users u ON u.id = h.agent_user_id
		WHERE `+strings.Join(where, " AND ")+` ORDER BY h.id DESC LIMIT 50 OFFSET `+off, args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*AdminHouse, error) {
		h := &AdminHouse{}
		var photos []byte
		err := r.Scan(&h.ID, &h.Code, &h.Deal, &h.BizDeal, &h.Kind, &h.Role, &h.Title, &h.Price, &h.Currency, &h.Status, &h.Phase, &h.Held, &h.Flags, &h.Area, &h.Building,
			&h.Country, &photos, &h.Videos, &h.Customer, &h.Nickname, &h.Views, &h.Chats, &h.Reveals, &h.Favs, &h.Reports, &h.CaseID,
			&h.CreatedAt, &h.Published, &h.ExpiresAt, &h.BranchID, &h.Store, &h.Agent)
		if err != nil {
			return nil, err
		}
		var ph []PostPhoto
		_ = json.Unmarshal(photos, &ph)
		h.Photos = len(ph)
		if len(ph) > 0 {
			h.Cover = &ph[0]
		}
		if h.Flags == nil {
			h.Flags = []string{}
		}
		return h, nil
	})
	if list == nil {
		list = []*AdminHouse{}
	}
	return list, err
}

// HouseToQueue puts a home in the community's queue for a person to look
// at, from the platform's list (it is not changed).
func (a *App) HouseToQueue(ctx context.Context, actor AdminActor, id int64) (int64, error) {
	var caseID int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var who, store int64
		if err := tx.QueryRow(ctx, `SELECT coalesce(customer_id, 0), coalesce(branch_id, 0) FROM house_listings WHERE id=$1 AND status <> 'deleted'`, id).
			Scan(&who, &store); isNoRows(err) {
			return errHouseNotFound
		} else if err != nil {
			return err
		}
		var err error
		if caseID, err = openCase(ctx, tx, caseIn{Kind: "house", ID: id, CustomerID: who, BranchID: store, Source: "sample", Priority: 2}); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "homes.to_queue", "house", id, nil)
	})
	return caseID, err
}

// ---- the worker's round ----

// HouseSweep is the round of homes (every 10 minutes, FY46–FY49): "还在租吗"
// three days before the end, the end, 谈着呢 back to open after its days,
// the numbers looked at forgotten after 30 days, homes taken down 90 days
// ago whose conversations are gone forgotten.
func (a *App) HouseSweep(ctx context.Context) (int, error) {
	rules, err := a.channelRules(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		type row struct {
			id, customer int64
			code, title  string
			deal         string
			out          bool
		}
		collect := func(rows pgx.Rows) ([]row, error) {
			return pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
				var e row
				var customer *int64
				err := r.Scan(&e.id, &customer, &e.code, &e.title, &e.deal, &e.out)
				if customer != nil {
					e.customer = *customer
				}
				return e, err
			})
		}
		// past their days; one still waiting for the platform has not begun
		// its own (review bea0966 B51a-12: passed after a week, it was over)
		rows, err := tx.Query(ctx, `UPDATE house_listings SET phase='expired', ended_at=now(), updated_at=now()
			WHERE phase IN ('open', 'talking') AND expires_at <= now() AND status NOT IN ('pending', 'removed', 'deleted')
			RETURNING id, customer_id, code, title, deal, status = 'published'`)
		if err != nil {
			return err
		}
		ended, err := collect(rows)
		if err != nil {
			return err
		}
		for _, e := range ended {
			if _, err := tx.Exec(ctx, `UPDATE deal_threads SET closes_at = now() + make_interval(days => $2)
				WHERE house_id=$1 AND (closes_at IS NULL OR closes_at > now() + make_interval(days => $2))`, e.id, rules.DealCloseDays); err != nil {
				return err
			}
			if !e.out || e.customer == 0 {
				continue
			}
			if err := tell(ctx, tx, e.customer, Message{Kind: "community", Title: "你的房源已到期", TitleEn: "Your home has ended", Body: e.title, BodyEn: e.title,
				Link: "/me/homes?tab=ended", Key: "homes.expired", Args: map[string]string{"title": e.title}}); err != nil {
				return err
			}
		}
		n += len(ended)
		// "还在租吗？" once a round of days
		rows, err = tx.Query(ctx, `UPDATE house_listings SET reminded_at=now()
			WHERE phase IN ('open', 'talking') AND status='published' AND reminded_at IS NULL AND expires_at > now() AND expires_at <= now() + interval '3 days'
			RETURNING id, customer_id, code, title, deal, true`)
		if err != nil {
			return err
		}
		soon, err := collect(rows)
		if err != nil {
			return err
		}
		for _, e := range soon {
			if e.customer == 0 {
				continue
			}
			title, titleEn, key := "还在租吗？3 天后到期", "Still for rent? It ends in 3 days", "homes.ending_rent"
			if e.deal != "rent" {
				title, titleEn, key = "还在卖吗？3 天后到期", "Still for sale? It ends in 3 days", "homes.ending_sale"
			}
			if err := tell(ctx, tx, e.customer, Message{Kind: "community", Title: title, TitleEn: titleEn, Body: e.title, BodyEn: e.title,
				Link: "/me/homes?renew=" + e.code, Key: key, Args: map[string]string{"title": e.title}}); err != nil {
				return err
			}
		}
		n += len(soon)
		// 谈着呢 for its days: open again, and its owner hears it
		rows, err = tx.Query(ctx, `UPDATE house_listings SET phase='open', talking_until=NULL, updated_at=now()
			WHERE phase='talking' AND talking_until <= now() AND status NOT IN ('removed', 'deleted')
			RETURNING id, customer_id, code, title, deal, status = 'published'`)
		if err != nil {
			return err
		}
		back, err := collect(rows)
		if err != nil {
			return err
		}
		for _, e := range back {
			if !e.out || e.customer == 0 {
				continue
			}
			if err := tell(ctx, tx, e.customer, Message{Kind: "community", Title: "房源已从“谈着呢”回到“可看房”", TitleEn: "Your home is open to viewings again",
				Body: e.title, BodyEn: e.title, Link: "/me/homes", Key: "homes.open_again", Args: map[string]string{"title": e.title}}); err != nil {
				return err
			}
		}
		n += len(back)
		// who saw which number: 30 days, only to stop numbers being copied (§16)
		tag, err := tx.Exec(ctx, `DELETE FROM house_reveals WHERE day < current_date - 30`)
		if err != nil {
			return err
		}
		n += int(tag.RowsAffected())
		// taken down 90 days ago, no conversation left, no case open
		const over = `h.status IN ('removed', 'deleted') AND h.gone_at < now() - interval '90 days'
			AND NOT EXISTS (SELECT 1 FROM deal_threads t WHERE t.house_id = h.id)
			AND NOT EXISTS (SELECT 1 FROM moderation_cases c WHERE c.target_kind='house' AND c.target_id = h.id AND c.status='open')`
		if err := housePostGone(ctx, tx, `SELECT h.id FROM house_listings h WHERE `+over); err != nil {
			return err
		}
		tag, err = tx.Exec(ctx, `DELETE FROM house_listings h WHERE `+over)
		if err != nil {
			return err
		}
		n += int(tag.RowsAffected())
		// 约看房, 有人说已经租出了, 求租求购 (homes_viewings.go, homes_wants.go)
		r, err := houseRules(ctx, tx)
		if err != nil {
			return err
		}
		for _, round := range []func() (int, error){
			func() (int, error) { return a.houseViewingRound(ctx, tx) },
			func() (int, error) { return a.houseGoneRound(ctx, tx, r) },
			func() (int, error) { return houseWantRound(ctx, tx) },
			// homes not in their building yet (FY75)
			func() (int, error) { return houseBuildingSweep(ctx, tx) },
			// the papers sent to the platform (FY59, homes_verify.go)
			func() (int, error) { return houseCheckRound(ctx, tx) },
		} {
			m, err := round()
			if err != nil {
				return err
			}
			n += m
		}
		return nil
	})
	if err != nil {
		return n, err
	}
	// 找房提醒: one search at a time, outside the round's transaction
	m, err := a.houseAlertRound(ctx, time.Now(), 3*time.Minute)
	return n + m, err
}
