package app

// 广场“黄页” (docs/YELLOW_PAGES_DESIGN.md): the plaza's sixth channel, a
// directory of the businesses, people's services and institutions near by,
// by city and by category, as the phone books of old.
//
// An entry (yp_entries) is a business, a person's own services or an
// institution; a customer lists their own (登我自己的) or someone else's
// shop (推荐一家: unclaimed, added_by says who). Each entry has one post
// (posts.yp_id): its likes are the entry's recommendations (推荐), its
// comments the entry's talk, and the post is held, read by the model,
// reported, folded and taken down as the plaza's posts are. So an entry
// waiting for the platform is one whose post is pending, and one the
// platform took down is one whose post was removed. The post stays out of
// the feed (plaza '') unless its keeper sends it there (第三批).
//
// No money here (§16.7): nothing is sold, given or counted; "在线点单" only
// opens a store's page.
//
// This file: the platform's numbers, the countries' switches, the
// categories and an entry's link. yp_write.go lists and changes entries,
// yp_read.go reads the channel, yp_admin.go is the platform's tab.

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// YpRules are the platform's numbers for the directory (HY25, HY55, HY62).
type YpRules struct {
	// MaxOwn of a customer's own entries at once, NewbieOwn for a new
	// account (younger than NewbieDays and no finished order, HY23, HY25)
	MaxOwn     int `json:"max_own"`
	NewbieOwn  int `json:"newbie_own"`
	NewbieDays int `json:"newbie_days"`
	// AddsDay shops someone else's one lists a day (推荐一家), AddsMax in all
	AddsDay int `json:"adds_day"`
	AddsMax int `json:"adds_max"`
	// NewDay entries one account lists a day, whatever they are
	NewDay int `json:"new_day"`
	// PhoneMax entries one number is on (HY20); CodesDay codes a number
	// takes a day to be checked (HY21)
	PhoneMax int `json:"phone_max"`
	CodesDay int `json:"codes_day"`
	// RevealsDay entries' numbers one is shown a day (HY12); one shown
	// RevealsHour in an hour sees none for RevealStopHours (HY55)
	RevealsDay      int `json:"reveals_day"`
	RevealsHour     int `json:"reveals_hour"`
	RevealStopHours int `json:"reveal_stop_hours"`
	// "还在营业吗" every ConfirmDays; unanswered StaleDays more and it goes
	// to the end ("半年多没确认"), FoldDays more and it is folded (HY35, HY36)
	ConfirmDays int `json:"confirm_days"`
	StaleDays   int `json:"stale_days"`
	FoldDays    int `json:"fold_days"`
	// FlagMin people saying one thing in 30 days hang the yellow bar, its
	// keeper has FlagDays to answer (HY33, 第二批)
	FlagMin  int `json:"flag_min"`
	FlagDays int `json:"flag_days"`
	// an entry of HeldRecs recommendations or more whose name changes much
	// is looked at first (HY27)
	HeldRecs int `json:"held_recs"`
	// AgeMin: who lists said they are this old (HY17)
	AgeMin int `json:"age_min"`
	// NewDays: "附近新登记" is the entries of so many days (HY3)
	NewDays int `json:"new_days"`
	// ReservedWords in a name: only the platform lists it, or a claim the
	// platform checked (HY51); BannedWords never listed (HY50); HeldWords
	// looked at first (HY29, HY52)
	ReservedWords []string `json:"reserved_words"`
	BannedWords   []string `json:"banned_words"`
	HeldWords     []string `json:"held_words"`
	// HomesWords: a home to rent or sell is listed in 房屋, not here (HY50,
	// docs/HOMES_DESIGN.md §23.7); a real estate agency's entry is not asked
	HomesWords []string `json:"homes_words"`
}

func defaultYpRules() YpRules {
	return YpRules{MaxOwn: 3, NewbieOwn: 1, NewbieDays: 7, AddsDay: 3, AddsMax: 30, NewDay: 2, PhoneMax: 3, CodesDay: 3,
		RevealsDay: 30, RevealsHour: 20, RevealStopHours: 24, ConfirmDays: 180, StaleDays: 30, FoldDays: 90, FlagMin: 3, FlagDays: 7,
		HeldRecs: 10, AgeMin: 16, NewDays: 14,
		ReservedWords: []string{"大使馆", "使馆", "领事馆", "领馆", "外交部", "移民局", "海关", "警察", "警局", "法院", "银行",
			"embassy", "consulate", "immigration", "police", "customs", "court", "Grab", "Shopee", "Lazada", "GCash", "Maya", "BDO", "BPI", "Metrobank"},
		BannedWords: []string{"换汇", "换钱", "兑换人民币", "私人汇款", "跑分", "地下钱庄", "网贷", "高利贷", "套现", "放款", "借贷",
			"博彩", "赌场", "菠菜", "娱乐城", "百家乐", "资金盘", "虚拟币", "炒币", "USDT", "代孕", "卵子", "精子",
			"特殊服务", "伴游", "陪玩", "陪聊", "外围", "涉外婚介", "婚介", "介绍对象", "mail order bride",
			"假证", "办证", "代考", "改分", "包过", "内部渠道", "代办护照", "护照代办", "代办旅行证", "旅行证代办",
			"减肥药", "处方药", "枪支", "管制刀具", "查人", "查开房", "黑客"},
		HeldWords: []string{"先付定金", "先交定金", "付定金", "押金", "先转账", "预付", "保下签", "包下签", "下签", "返现",
			"加我领", "推荐送", "推荐有礼", "好评返现", "点赞领", "点赞送"},
		// words that offer a home; a layout alone (两房一厅) is not one: movers and cleaners say it too
		HomesWords: []string{"房屋出租", "房间出租", "单间出租", "整套出租", "整租", "合租", "招租", "转租", "床位出租", "求租",
			"房子出售", "房屋出售", "卖房", "room for rent", "unit for rent", "condo for rent", "condo for sale",
			"house for rent", "house for sale", "bedspace", "for lease"},
	}
}

func (r YpRules) check() error {
	in := func(v, lo, hi int) bool { return v >= lo && v <= hi }
	switch {
	case !in(r.MaxOwn, 1, 20), !in(r.NewbieOwn, 0, r.MaxOwn), !in(r.NewbieDays, 0, 90):
		return ErrValidation("own entries: 1–20 at once, a new account fewer, new for 0–90 days")
	case !in(r.AddsDay, 0, 50), !in(r.AddsMax, 0, 1000), !in(r.NewDay, 1, 50):
		return ErrValidation("listings a day and in all out of range")
	case !in(r.PhoneMax, 1, 20), !in(r.CodesDay, 1, 10):
		return ErrValidation("a number on 1–20 entries, 1–10 codes a day")
	case !in(r.RevealsDay, 1, 500), !in(r.RevealsHour, 1, 500), !in(r.RevealStopHours, 1, 720):
		return ErrValidation("numbers shown: 1–500 a day and an hour, stopped 1–720 hours")
	case !in(r.ConfirmDays, 30, 730), !in(r.StaleDays, 1, 365), !in(r.FoldDays, r.StaleDays, 730):
		return ErrValidation("asked every 30–730 days; stale, then folded, after so many more")
	case !in(r.FlagMin, 1, 20), !in(r.FlagDays, 1, 60), !in(r.HeldRecs, 1, 10000), !in(r.AgeMin, 13, 21), !in(r.NewDays, 1, 90):
		return ErrValidation("numbers out of range")
	}
	for _, l := range [][]string{r.ReservedWords, r.BannedWords, r.HeldWords, r.HomesWords} {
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

func (a *App) ypRules(ctx context.Context, q Querier) (YpRules, error) {
	r := defaultYpRules()
	var raw []byte
	err := q.QueryRow(ctx, `SELECT rules FROM yp_settings`).Scan(&raw)
	if err != nil && !isNoRows(err) {
		return r, err
	}
	if raw != nil {
		if err := json.Unmarshal(raw, &r); err != nil {
			return defaultYpRules(), nil
		}
	}
	return r, nil
}

// YpRulesOf are the numbers in force, for the platform's page.
func (a *App) YpRulesOf(ctx context.Context) (YpRules, error) { return a.ypRules(ctx, a.DB) }

// SaveYpRules replaces the numbers.
func (a *App) SaveYpRules(ctx context.Context, actor AdminActor, r YpRules) (YpRules, error) {
	clean := func(l []string) []string {
		out := []string{}
		for _, w := range l {
			if w = strings.TrimSpace(w); w != "" && !slices.Contains(out, w) {
				out = append(out, w)
			}
		}
		return out
	}
	r.ReservedWords, r.BannedWords, r.HeldWords, r.HomesWords = clean(r.ReservedWords), clean(r.BannedWords), clean(r.HeldWords), clean(r.HomesWords)
	if err := r.check(); err != nil {
		return r, err
	}
	b, _ := json.Marshal(r)
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO yp_settings (id, rules, updated_at, updated_by) VALUES (true, $1, now(), $2)
			ON CONFLICT (id) DO UPDATE SET rules=EXCLUDED.rules, updated_at=now(), updated_by=EXCLUDED.updated_by`, b, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "yp.rules", "yp_settings", 0, r)
	})
	return r, err
}

// ---- the countries (HY62) ----

var ypModes = []string{"open", "view", "off"}

// ypMode is the directory's switch in a country: open, view (read only), off.
// YpModeOf is the directory's mode in a country, for the plaza's bar: open,
// view or off (HY1, HY62).
func (a *App) YpModeOf(ctx context.Context, cc string) (string, error) {
	return ypMode(ctx, a.DB, cc)
}

func ypMode(ctx context.Context, q Querier, cc string) (string, error) {
	cc = strings.ToUpper(strings.TrimSpace(cc))
	if cc == "" {
		return "open", nil
	}
	var mode string
	err := q.QueryRow(ctx, `SELECT mode FROM yp_countries WHERE country_code=$1`, cc).Scan(&mode)
	if isNoRows(err) {
		return "open", nil
	}
	return mode, err
}

// YpCountry is the switch of one country, with how many entries are there.
type YpCountry struct {
	Code    string `json:"code"`
	Mode    string `json:"mode"`
	Entries int    `json:"entries"`
}

// YpCountries lists every country a store or an entry is in, or the platform set.
func (a *App) YpCountries(ctx context.Context) ([]YpCountry, error) {
	rows, err := a.DB.Query(ctx, `SELECT c.code, coalesce(y.mode, 'open'),
			(SELECT count(*) FROM yp_entries e WHERE e.country_code = c.code AND e.status = 'live')
		FROM (SELECT DISTINCT upper(coalesce(nullif(country_code, ''), 'PH')) AS code FROM branches WHERE deleted_at IS NULL
			UNION SELECT country_code FROM yp_countries UNION SELECT country_code FROM yp_entries WHERE country_code <> '') c
		LEFT JOIN yp_countries y ON y.country_code = c.code ORDER BY c.code`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (YpCountry, error) {
		var c YpCountry
		return c, r.Scan(&c.Code, &c.Mode, &c.Entries)
	})
}

// SetYpCountry switches the directory in one country.
func (a *App) SetYpCountry(ctx context.Context, actor AdminActor, cc, mode string) error {
	cc = strings.ToUpper(strings.TrimSpace(cc))
	if len(cc) != 2 || cc[0] < 'A' || cc[0] > 'Z' || cc[1] < 'A' || cc[1] > 'Z' {
		return ErrValidation("not a country code")
	}
	if !slices.Contains(ypModes, mode) {
		return ErrValidation("open, view or off")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO yp_countries (country_code, mode, updated_by) VALUES ($1, $2, $3)
			ON CONFLICT (country_code) DO UPDATE SET mode=EXCLUDED.mode, updated_at=now(), updated_by=EXCLUDED.updated_by`, cc, mode, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "yp.country", "yp_country", 0, map[string]string{"country": cc, "mode": mode})
	})
}

// ---- the categories (HY4, HY59) ----

// YpCategory is a category: a first-level one holds the second-level ones
// (Subs) that entries are of.
type YpCategory struct {
	ID       int64             `json:"id"`
	ParentID int64             `json:"parent_id,omitempty"`
	Slug     string            `json:"slug"`
	Names    map[string]string `json:"names"`
	// Mode: open, held (looked at first), platform (only the platform
	// lists), banned; Kinds: business, person, org
	Mode  string   `json:"mode"`
	Kinds []string `json:"kinds"`
	Icon  string   `json:"icon,omitempty"`
	Sort  int      `json:"sort"`
	// Hidden from the directory's page (the platform's own); Count: entries in the city's circle
	Hidden bool          `json:"hidden,omitempty"`
	Count  int           `json:"count"`
	Subs   []*YpCategory `json:"subs,omitempty"`
}

var (
	ypCategoryModes = []string{"open", "held", "platform", "banned"}
	ypKinds         = []string{"business", "person", "org"}
	ypSlugRe        = regexp.MustCompile(`^[a-z][a-z0-9-]{1,30}$`)
)

// ypCategories reads every category, the first level in order, each with
// its second level; hidden ones too when all.
func ypCategories(ctx context.Context, q Querier, all bool) ([]*YpCategory, map[int64]*YpCategory, error) {
	rows, err := q.Query(ctx, `SELECT id, coalesce(parent_id, 0), slug, names, mode, kinds, icon, sort, hidden FROM yp_categories
		WHERE $1 OR NOT hidden ORDER BY parent_id NULLS FIRST, sort, id`, all)
	if err != nil {
		return nil, nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*YpCategory, error) {
		c := &YpCategory{}
		var names []byte
		if err := r.Scan(&c.ID, &c.ParentID, &c.Slug, &names, &c.Mode, &c.Kinds, &c.Icon, &c.Sort, &c.Hidden); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(names, &c.Names)
		if c.Names == nil {
			c.Names = map[string]string{}
		}
		return c, nil
	})
	if err != nil {
		return nil, nil, err
	}
	byID := map[int64]*YpCategory{}
	var top []*YpCategory
	for _, c := range list {
		byID[c.ID] = c
		if c.ParentID == 0 {
			top = append(top, c)
		}
	}
	for _, c := range list {
		if p := byID[c.ParentID]; p != nil {
			p.Subs = append(p.Subs, c)
		}
	}
	if top == nil {
		top = []*YpCategory{}
	}
	return top, byID, nil
}

// ypCategoryBySlug is a second-level category by its slug.
func ypCategoryBySlug(ctx context.Context, q Querier, slug string) (*YpCategory, error) {
	c := &YpCategory{}
	var names []byte
	err := q.QueryRow(ctx, `SELECT id, coalesce(parent_id, 0), slug, names, mode, kinds, icon, sort, hidden FROM yp_categories
		WHERE slug=$1 AND parent_id IS NOT NULL`, slug).Scan(&c.ID, &c.ParentID, &c.Slug, &names, &c.Mode, &c.Kinds, &c.Icon, &c.Sort, &c.Hidden)
	if isNoRows(err) {
		return nil, errYpCategory
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(names, &c.Names)
	return c, nil
}

// YpCategoryIn is a category the platform adds or changes.
type YpCategoryIn struct {
	Parent string            `json:"parent"` // the first level's slug; "" for a first-level one
	Slug   string            `json:"slug"`
	Names  map[string]string `json:"names"`
	Mode   string            `json:"mode"`
	Kinds  []string          `json:"kinds"`
	Icon   string            `json:"icon"`
	Sort   int               `json:"sort"`
	Hidden bool              `json:"hidden"`
}

func (in *YpCategoryIn) clean() error {
	in.Slug = strings.ToLower(strings.TrimSpace(in.Slug))
	if !ypSlugRe.MatchString(in.Slug) {
		return ErrValidation("a slug is 2–31 lowercase letters, digits and dashes, a letter first")
	}
	names := map[string]string{}
	for k, v := range in.Names {
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if v == "" || len(k) > 10 {
			continue
		}
		if utf8.RuneCountInString(v) > 30 {
			return ErrValidation("a name is 30 characters at most")
		}
		names[k] = v
	}
	if names["zh"] == "" {
		return ErrValidation("a category has a Chinese name")
	}
	in.Names = names
	if in.Mode == "" {
		in.Mode = "open"
	}
	if !slices.Contains(ypCategoryModes, in.Mode) {
		return ErrValidation("open, held, platform or banned")
	}
	kinds := []string{}
	for _, k := range in.Kinds {
		if slices.Contains(ypKinds, k) && !slices.Contains(kinds, k) {
			kinds = append(kinds, k)
		}
	}
	if len(kinds) == 0 {
		kinds = []string{"business", "person"}
	}
	in.Kinds = kinds
	in.Icon = strings.TrimSpace(in.Icon)
	if utf8.RuneCountInString(in.Icon) > 8 {
		return ErrValidation("an icon is one emoji")
	}
	if in.Sort < -100000 || in.Sort > 100000 {
		return ErrValidation("sort out of range")
	}
	return nil
}

// SaveYpCategory adds a category (id 0) or changes one; its slug is its
// address in the city's pages (HY63), so it stays once entries use it.
func (a *App) SaveYpCategory(ctx context.Context, actor AdminActor, id int64, in YpCategoryIn) (*YpCategory, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	out := &YpCategory{}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var parent *int64
		if in.Parent != "" {
			var pid int64
			err := tx.QueryRow(ctx, `SELECT id FROM yp_categories WHERE slug=$1 AND parent_id IS NULL`, in.Parent).Scan(&pid)
			if isNoRows(err) {
				return ErrValidation("no such first-level category")
			}
			if err != nil {
				return err
			}
			parent = &pid
		}
		names, _ := json.Marshal(in.Names)
		if id == 0 {
			err := tx.QueryRow(ctx, `INSERT INTO yp_categories (parent_id, slug, names, mode, kinds, icon, sort, hidden)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, parent, in.Slug, names, in.Mode, in.Kinds, in.Icon, in.Sort, in.Hidden).Scan(&id)
			if isUnique(err, "yp_categories_slug_key") {
				return Err(http.StatusConflict, "YP_SLUG_TAKEN", "that slug is taken")
			}
			if err != nil {
				return err
			}
		} else {
			var oldSlug string
			var oldParent *int64
			err := tx.QueryRow(ctx, `SELECT slug, parent_id FROM yp_categories WHERE id=$1 FOR UPDATE`, id).Scan(&oldSlug, &oldParent)
			if isNoRows(err) {
				return errYpCategory
			}
			if err != nil {
				return err
			}
			if (oldParent == nil) != (parent == nil) {
				return ErrValidation("a category stays at its level")
			}
			if oldSlug != in.Slug {
				var used bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM yp_entries WHERE category_id=$1 OR $1 = ANY(extra_cats))`, id).Scan(&used); err != nil {
					return err
				}
				if used {
					return Err(http.StatusConflict, "YP_SLUG_USED", "entries are listed under this slug: it stays")
				}
			}
			_, err = tx.Exec(ctx, `UPDATE yp_categories SET parent_id=$2, slug=$3, names=$4, mode=$5, kinds=$6, icon=$7, sort=$8, hidden=$9,
				updated_at=now() WHERE id=$1`, id, parent, in.Slug, names, in.Mode, in.Kinds, in.Icon, in.Sort, in.Hidden)
			if isUnique(err, "yp_categories_slug_key") {
				return Err(http.StatusConflict, "YP_SLUG_TAKEN", "that slug is taken")
			}
			if err != nil {
				return err
			}
		}
		if err := adminAudit(ctx, tx, actor, "yp.category", "yp_category", id, in); err != nil {
			return err
		}
		out = &YpCategory{ID: id, Slug: in.Slug, Names: in.Names, Mode: in.Mode, Kinds: in.Kinds, Icon: in.Icon, Sort: in.Sort, Hidden: in.Hidden}
		if parent != nil {
			out.ParentID = *parent
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// DeleteYpCategory takes away a category no entry was ever listed under.
func (a *App) DeleteYpCategory(ctx context.Context, actor AdminActor, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var used bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM yp_entries e JOIN yp_categories c ON c.id = e.category_id
				WHERE c.id = $1 OR c.parent_id = $1)
			OR EXISTS (SELECT 1 FROM yp_entries e WHERE e.extra_cats && ARRAY(SELECT c.id FROM yp_categories c WHERE c.id = $1 OR c.parent_id = $1))`,
			id).Scan(&used); err != nil {
			return err
		}
		if used {
			return Err(http.StatusConflict, "YP_CATEGORY_USED", "entries are listed under it: hide it instead")
		}
		tag, err := tx.Exec(ctx, `DELETE FROM yp_categories WHERE id=$1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errYpCategory
		}
		return adminAudit(ctx, tx, actor, "yp.category_delete", "yp_category", id, nil)
	})
}

// YpCategoriesAll is every category for the platform's tab.
func (a *App) YpCategoriesAll(ctx context.Context) ([]*YpCategory, error) {
	top, _, err := ypCategories(ctx, a.DB, true)
	return top, err
}

// YpCategoryTree is the categories one lists in and reads by (the platform's own hidden ones not).
func (a *App) YpCategoryTree(ctx context.Context) ([]*YpCategory, error) {
	top, _, err := ypCategories(ctx, a.DB, false)
	return top, err
}

// ---- an entry's link ----

var ypCodeRe = regexp.MustCompile(`^[A-Z0-9]{8}$`)

func ypCodeOK(s string) bool { return ypCodeRe.MatchString(s) }

func newYpCode(ctx context.Context, q Querier) (string, error) {
	for range 5 {
		// the group orders' letters, none read as another (no I, L, O, 0, 1)
		c := strings.ToUpper(newGoCode())
		var taken bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM yp_entries WHERE code=$1)`, c).Scan(&taken); err != nil {
			return "", err
		}
		if !taken {
			return c, nil
		}
	}
	return "", Err(http.StatusServiceUnavailable, "TRY_AGAIN", "try again")
}

var (
	errYpNotFound = Err(http.StatusNotFound, "YP_NOT_FOUND", "no such entry")
	errYpCategory = Err(http.StatusUnprocessableEntity, "YP_CATEGORY", "no such category")
	errYpOff      = Err(http.StatusForbidden, "YP_OFF", "the directory is not open for listing here")
)

// ypWordsHit is the first of words in text, "" for none.
func ypWordsHit(text string, words []string) string {
	t := newYpText(text)
	for _, w := range words {
		if t.has(w) {
			return w
		}
	}
	return ""
}

// ypText is a text as ypWordsHit reads it: normText's characters, and where
// a word of it begins (one more at the end).
type ypText struct {
	runes []rune
	head  []bool
}

func newYpText(s string) *ypText {
	t := &ypText{}
	last, apart := 0, true
	for _, r := range s {
		n := normText(string(r))
		if n == "" {
			apart = apart || !invisible(r)
			continue
		}
		for _, r := range n {
			class := 3
			switch {
			case unicode.Is(unicode.Latin, r):
				class = 1
			case unicode.IsDigit(r):
				class = 2
			}
			t.runes = append(t.runes, r)
			t.head = append(t.head, apart || class != last)
			last, apart = class, false
		}
	}
	t.head = append(t.head, true)
	return t
}

// ypLongWord: a word so long is found stuck to another too (onlinecasino).
const ypLongWord = 6

// has says w is in the text: a word of Latin letters and digits as a word
// (or its plural), not the end of one and the start of the next ("Club
// Dorado" has no BDO in it, "Courtyard" no court; review bea0966 B52a-26),
// a long one stuck to the front or the back of one too; any other wherever
// it stands.
func (t *ypText) has(w string) bool {
	word := []rune(normText(w))
	if len(word) == 0 {
		return false
	}
	latin := !slices.ContainsFunc(word, func(r rune) bool { return !unicode.Is(unicode.Latin, r) && !unicode.IsDigit(r) })
	for i := 0; i+len(word) <= len(t.runes); i++ {
		end := i + len(word)
		if !slices.Equal(t.runes[i:end], word) {
			continue
		}
		if !latin {
			return true
		}
		front, back := t.head[i], t.head[end] || t.runes[end] == 's' && t.head[end+1]
		if front && back || (front || back) && len(word) >= ypLongWord && !slices.Contains(t.head[i+1:end], true) {
			return true
		}
	}
	return false
}

// ypPostState is a post's entry as the two below read it: "off" while the
// directory is off in its country (HY62), its status otherwise.
const ypPostState = `SELECT CASE WHEN e.status = 'live' AND EXISTS (SELECT 1 FROM yp_countries y WHERE y.country_code = e.country_code AND y.mode = 'off')
		THEN 'off' ELSE e.status END, coalesce(e.customer_id, 0), coalesce(e.added_by, 0)
	FROM posts p JOIN yp_entries e ON e.id = p.yp_id WHERE p.id=$1`

// ypPostSees: an entry's post (its recommendations and talk) is seen while
// its entry is out; any other post is not this file's business.
func ypPostSees(ctx context.Context, q Querier, postID, customerID int64) (bool, error) {
	var status string
	var keeper, adder int64
	err := q.QueryRow(ctx, ypPostState, postID).Scan(&status, &keeper, &adder)
	if isNoRows(err) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if customerID != 0 && (customerID == keeper || customerID == adder) {
		return status != "deleted", nil
	}
	return status == "live", nil
}

// ypPostGate lets an entry's post be recommended and talked about while
// the entry is out; never recommended by the one who listed it (HY28);
// any other post passes. on: a like being given (taking one back passes).
func ypPostGate(ctx context.Context, q Querier, postID, customerID int64, liking bool) error {
	var status string
	var keeper, adder int64
	err := q.QueryRow(ctx, ypPostState, postID).Scan(&status, &keeper, &adder)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	mine := customerID != 0 && (customerID == keeper || customerID == adder)
	switch {
	case mine && liking:
		return Err(http.StatusConflict, "YP_OWN_REC", "you cannot recommend an entry you listed")
	case mine && status != "deleted", status == "live":
		return nil
	}
	return errPostNotFound
}

// notYpPost refuses to change or take down an entry's post as a post: it
// goes with its entry (changed or deleted there).
func notYpPost(ctx context.Context, q Querier, postID int64) error {
	var is bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM posts WHERE id=$1 AND yp_id IS NOT NULL)`, postID).Scan(&is); err != nil {
		return err
	}
	if is {
		return Err(http.StatusConflict, "YP_POST", "a directory entry's post changes with its entry; change or delete the entry")
	}
	return nil
}
