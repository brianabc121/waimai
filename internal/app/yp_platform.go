package app

// The platform's own part of the directory (docs/YELLOW_PAGES_DESIGN.md HY60,
// HY61, §22.7): 常用电话, the numbers it keeps for a country or one of its
// cities (报警、急救、使领馆领事保护), shown on the directory's first page and
// checked against the official site every 90 days; and the entries it lists
// itself (a consulate, a government office: the categories only it lists),
// 平台核实 from the start, kept by the platform's editors. Their post is the
// platform's: recommended, talked of and reported as any other.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/brianabc121/waimai/internal/phone"
	"github.com/jackc/pgx/v5"
)

// ypCheckDays: a number the platform keeps, or an entry it lists, is checked
// again so often (HY60); past it the tab says so.
const ypCheckDays = 90

// ---- 常用电话 (HY60) ----

// YpHotline is one of 常用电话.
type YpHotline struct {
	ID      int64  `json:"id"`
	Country string `json:"country"`
	// PlazaID: one city's (City its name); 0 the whole country's
	PlazaID int64             `json:"plaza_id,omitempty"`
	City    string            `json:"city,omitempty"`
	Names   map[string]string `json:"names"`
	Notes   map[string]string `json:"notes"`
	Phone   string            `json:"phone"`
	// Source: where an editor checked it (the platform's alone)
	Source    string `json:"source,omitempty"`
	Sort      int    `json:"sort"`
	CheckedAt string `json:"checked_at"`
	// Due: not checked for ypCheckDays (the platform's)
	Due bool `json:"due,omitempty"`
}

// YpHotlineIn is one the platform adds or changes; Checked: its editor
// checked it just now (a new one is).
type YpHotlineIn struct {
	Country string            `json:"country"`
	PlazaID int64             `json:"plaza_id"`
	Names   map[string]string `json:"names"`
	Notes   map[string]string `json:"notes"`
	Phone   string            `json:"phone"`
	Source  string            `json:"source"`
	Sort    int               `json:"sort"`
	Checked bool              `json:"checked"`
}

var (
	ypHotlinePhoneRe = regexp.MustCompile(`^\+?[0-9][0-9 ()-]{1,24}$`)
	ypCountryRe      = regexp.MustCompile(`^[A-Z]{2}$`)
)

const (
	ypHotlineNameMax = 40
	ypHotlineNoteMax = 80
	ypHotlinesShown  = 8
)

func ypLangTexts(in map[string]string, max int, need bool, what string) (map[string]string, error) {
	out := map[string]string{}
	for k, v := range in {
		k, v = strings.TrimSpace(k), strings.Join(strings.Fields(v), " ")
		if v == "" || !IsLang(k) {
			continue
		}
		if utf8.RuneCountInString(v) > max {
			return nil, ErrValidation(fmt.Sprintf("%s is %d characters at most", what, max))
		}
		out[k] = v
	}
	if need && out["zh"] == "" {
		return nil, ErrValidation(what + " in Chinese, at least")
	}
	return out, nil
}

func (in *YpHotlineIn) clean() error {
	in.Country = strings.ToUpper(strings.TrimSpace(in.Country))
	in.Phone = strings.Join(strings.Fields(in.Phone), " ")
	in.Source = strings.TrimSpace(in.Source)
	if !ypCountryRe.MatchString(in.Country) {
		return ErrValidation("a country's two letters")
	}
	if !ypHotlinePhoneRe.MatchString(in.Phone) {
		return ErrValidation("a number as it is dialled: digits, spaces, a plus first")
	}
	if utf8.RuneCountInString(in.Source) > 300 {
		return ErrValidation("the source is 300 characters at most")
	}
	if u, err := url.Parse(in.Source); in.Source != "" && (err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "") {
		return ErrValidation("the source is a page's address: https://…")
	}
	if in.Sort < -10000 || in.Sort > 10000 {
		return ErrValidation("sort out of range")
	}
	var err error
	if in.Names, err = ypLangTexts(in.Names, ypHotlineNameMax, true, "a name"); err != nil {
		return err
	}
	in.Notes, err = ypLangTexts(in.Notes, ypHotlineNoteMax, false, "a note")
	return err
}

var ypHotlineCols = `h.id, h.country_code, coalesce(h.plaza_id, 0), coalesce(pl.name, ''), h.names, h.notes, h.phone, h.source, h.sort,
	to_char(h.checked_at, 'YYYY-MM-DD'), h.checked_at < current_date - ` + fmt.Sprint(ypCheckDays) + `
	FROM yp_hotlines h LEFT JOIN plazas pl ON pl.id = h.plaza_id`

func scanYpHotline(r pgx.CollectableRow) (*YpHotline, error) {
	h := &YpHotline{}
	var names, notes []byte
	if err := r.Scan(&h.ID, &h.Country, &h.PlazaID, &h.City, &names, &notes, &h.Phone, &h.Source, &h.Sort, &h.CheckedAt, &h.Due); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(names, &h.Names)
	_ = json.Unmarshal(notes, &h.Notes)
	if h.Names == nil {
		h.Names = map[string]string{}
	}
	if h.Notes == nil {
		h.Notes = map[string]string{}
	}
	return h, nil
}

// ypHotlinesOf are a city's 常用电话 for the directory's first page: the
// country's first, then the city's own.
func ypHotlinesOf(ctx context.Context, q Querier, country string, plazaID int64) ([]*YpHotline, error) {
	rows, err := q.Query(ctx, `SELECT `+ypHotlineCols+` WHERE h.country_code = $1 AND (h.plaza_id IS NULL OR h.plaza_id = $2)
		ORDER BY h.plaza_id NULLS FIRST, h.sort, h.id LIMIT `+fmt.Sprint(ypHotlinesShown), country, plazaID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanYpHotline)
	if err != nil {
		return nil, err
	}
	for _, h := range list {
		// the editors' own
		h.Source, h.Due, h.City = "", false, ""
	}
	if list == nil {
		list = []*YpHotline{}
	}
	return list, nil
}

// AdminYpHotlines lists 常用电话 for the platform, of one country or all, the due first.
func (a *App) AdminYpHotlines(ctx context.Context, country string) ([]*YpHotline, error) {
	cc := strings.ToUpper(strings.TrimSpace(country))
	rows, err := a.DB.Query(ctx, `SELECT `+ypHotlineCols+` WHERE $1 = '' OR h.country_code = $1
		ORDER BY h.checked_at < current_date - `+fmt.Sprint(ypCheckDays)+` DESC, h.country_code, h.plaza_id NULLS FIRST, pl.name, h.sort, h.id`, cc)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanYpHotline)
	if list == nil {
		list = []*YpHotline{}
	}
	return list, err
}

var errYpHotline = Err(http.StatusNotFound, "YP_HOTLINE_NOT_FOUND", "no such number")

// SaveYpHotline adds one of 常用电话 (id 0) or changes one.
func (a *App) SaveYpHotline(ctx context.Context, actor AdminActor, id int64, in YpHotlineIn) (*YpHotline, error) {
	defer a.PlazaChanged()
	if err := in.clean(); err != nil {
		return nil, err
	}
	saved := id
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		saved = id // again after a deadlock too
		var plaza any
		if in.PlazaID != 0 {
			var cc string
			err := tx.QueryRow(ctx, `SELECT country_code FROM plazas WHERE id=$1`, in.PlazaID).Scan(&cc)
			if isNoRows(err) || err == nil && cc != in.Country {
				return ErrValidation("a city of that country")
			}
			if err != nil {
				return err
			}
			plaza = in.PlazaID
		}
		names, _ := json.Marshal(in.Names)
		notes, _ := json.Marshal(in.Notes)
		if id == 0 {
			if err := tx.QueryRow(ctx, `INSERT INTO yp_hotlines (country_code, plaza_id, names, notes, phone, source, sort, checked_by)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, in.Country, plaza, names, notes, in.Phone, in.Source, in.Sort, actor.ID).Scan(&saved); err != nil {
				return err
			}
		} else {
			tag, err := tx.Exec(ctx, `UPDATE yp_hotlines SET country_code=$2, plaza_id=$3, names=$4, notes=$5, phone=$6, source=$7, sort=$8,
					checked_at = CASE WHEN $9 THEN current_date ELSE checked_at END, checked_by = CASE WHEN $9 THEN $10 ELSE checked_by END, updated_at=now()
				WHERE id=$1`, id, in.Country, plaza, names, notes, in.Phone, in.Source, in.Sort, in.Checked, actor.ID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return errYpHotline
			}
		}
		return adminAudit(ctx, tx, actor, "yp.hotline", "yp_hotline", saved, map[string]any{"phone": in.Phone, "country": in.Country, "checked": in.Checked || id == 0})
	})
	if err != nil {
		return nil, err
	}
	return a.ypHotline(ctx, saved)
}

func (a *App) ypHotline(ctx context.Context, id int64) (*YpHotline, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+ypHotlineCols+` WHERE h.id = $1`, id)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanYpHotline)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, errYpHotline
	}
	return list[0], nil
}

// CheckYpHotline: an editor checked the number against the official site today.
func (a *App) CheckYpHotline(ctx context.Context, actor AdminActor, id int64) (*YpHotline, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE yp_hotlines SET checked_at=current_date, checked_by=$2, updated_at=now() WHERE id=$1`, id, actor.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errYpHotline
		}
		return adminAudit(ctx, tx, actor, "yp.hotline.check", "yp_hotline", id, nil)
	})
	if err != nil {
		return nil, err
	}
	return a.ypHotline(ctx, id)
}

// DeleteYpHotline takes one of 常用电话 away.
func (a *App) DeleteYpHotline(ctx context.Context, actor AdminActor, id int64) error {
	defer a.PlazaChanged()
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var phone string
		err := tx.QueryRow(ctx, `DELETE FROM yp_hotlines WHERE id=$1 RETURNING phone`, id).Scan(&phone)
		if isNoRows(err) {
			return errYpHotline
		}
		if err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "yp.hotline.delete", "yp_hotline", id, map[string]any{"phone": phone})
	})
}

// ---- the platform lists an entry itself (HY17, HY61) ----

// AdminYpEntryIn is an entry the platform lists or changes: a business or
// an institution (a person's services are that person's), in any category
// but those never listed, at a point on the map (where its city is read
// from); Note says why, for the record.
type AdminYpEntryIn struct {
	Kind       string            `json:"kind"`
	Category   string            `json:"category"`
	Extra      []string          `json:"extra"`
	Name       string            `json:"name"`
	Tagline    string            `json:"tagline"`
	Intro      string            `json:"intro"`
	Phones     []string          `json:"phones"`
	Messengers map[string]string `json:"messengers"`
	Website    string            `json:"website"`
	PlaceMode  string            `json:"place_mode"`
	Address    string            `json:"address"`
	At         *LatLng           `json:"at"`
	VisitKm    int               `json:"visit_km"`
	Hours      YpHours           `json:"hours"`
	Langs      []string          `json:"langs"`
	PriceNote  string            `json:"price_note"`
	Note       string            `json:"note"`
}

// yp is the entry as one listed by its own (the same checks of its fields).
func (in AdminYpEntryIn) yp() YpIn {
	return YpIn{Kind: in.Kind, Own: true, Category: in.Category, Extra: in.Extra, Name: in.Name, Tagline: in.Tagline, Intro: in.Intro,
		Phones: in.Phones, Messengers: in.Messengers, Website: in.Website, PlaceMode: in.PlaceMode, Address: in.Address, At: in.At,
		VisitKm: in.VisitKm, Hours: in.Hours, Langs: in.Langs, PriceNote: in.PriceNote, Lang: "zh"}
}

// ypPlatformEntry checks an entry the platform lists: its fields, its
// categories (a platform-only one too, never a banned one), where it is,
// its numbers (kept as E.164 for its country; the platform checked them).
func (a *App) ypPlatformEntry(ctx context.Context, q Querier, raw AdminYpEntryIn) (*YpIn, *YpCategory, []int64, *ypWhere, []ypPhone, map[string]string, error) {
	in := raw.yp()
	if in.Kind == "person" {
		return nil, nil, nil, nil, nil, nil, ErrValidation("a person's services are listed by that person")
	}
	if err := in.clean(); err != nil {
		return nil, nil, nil, nil, nil, nil, err
	}
	if in.At == nil {
		return nil, nil, nil, nil, nil, nil, ErrValidation("where it is on the map")
	}
	ok := func(c *YpCategory) error {
		switch {
		case c.Mode == "banned":
			return ErrD(http.StatusUnprocessableEntity, "YP_CATEGORY_BANNED", "this kind cannot be listed in the directory", map[string]any{"category": c.Slug})
		case !slices.Contains(c.Kinds, in.Kind):
			return ErrD(http.StatusUnprocessableEntity, "YP_KIND_CATEGORY", "this category does not take this kind", map[string]any{"category": c.Slug, "kinds": c.Kinds})
		}
		return nil
	}
	cat, err := ypCategoryBySlug(ctx, q, in.Category)
	if err != nil {
		return nil, nil, nil, nil, nil, nil, err
	}
	if err := ok(cat); err != nil {
		return nil, nil, nil, nil, nil, nil, err
	}
	extra := []int64{}
	for _, s := range in.Extra {
		if s == in.Category {
			continue
		}
		c, err := ypCategoryBySlug(ctx, q, s)
		if err != nil {
			return nil, nil, nil, nil, nil, nil, err
		}
		if err := ok(c); err != nil {
			return nil, nil, nil, nil, nil, nil, err
		}
		if !slices.Contains(extra, c.ID) {
			extra = append(extra, c.ID)
		}
	}
	// a link goes in the website's field, as for anyone (HY52)
	if m := postLinkRe.FindString(halfWidth(in.text())); m != "" {
		return nil, nil, nil, nil, nil, nil, ErrD(http.StatusUnprocessableEntity, "YP_LINK", "a link goes in the website's field", map[string]any{"found": m})
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return nil, nil, nil, nil, nil, nil, err
	}
	pl, area, err := a.plazaAt(ctx, q, rules, *in.At)
	if err != nil {
		return nil, nil, nil, nil, nil, nil, err
	}
	if pl == nil {
		return nil, nil, nil, nil, nil, nil, errPlazaUnknown
	}
	if area == "" {
		area = pl.Name
	}
	where := &ypWhere{at: *in.At, area: clipRunes(area, 80), plazaID: pl.ID, country: pl.Country}
	phones := []ypPhone{}
	for _, r := range in.Phones {
		n, err := phoneOf(r, where.country, phone.Business)
		if err != nil {
			return nil, nil, nil, nil, nil, nil, err
		}
		if !slices.ContainsFunc(phones, func(p ypPhone) bool { return p.N == n }) {
			phones = append(phones, ypPhone{N: n})
		}
	}
	msgs, err := ypMessengersOf(in.Messengers, where.country)
	if err != nil {
		return nil, nil, nil, nil, nil, nil, err
	}
	return &in, cat, extra, where, phones, msgs, nil
}

// AdminCreateYp lists an entry as the platform: 平台核实, out at once.
func (a *App) AdminCreateYp(ctx context.Context, actor AdminActor, raw AdminYpEntryIn) (*SavedYp, error) {
	if err := a.syncPlazas(ctx); err != nil {
		return nil, err
	}
	out := &SavedYp{}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		in, cat, extra, where, phones, msgs, err := a.ypPlatformEntry(ctx, tx, raw)
		if err != nil {
			return err
		}
		code, err := newYpCode(ctx, tx)
		if err != nil {
			return err
		}
		phonesJSON, _ := json.Marshal(phones)
		msgJSON, _ := json.Marshal(msgs)
		hours, _ := json.Marshal(in.Hours)
		var visit any
		if in.PlaceMode == "visit" && in.VisitKm > 0 {
			visit = in.VisitKm
		}
		tz := TimezoneOf(where.country, where.at[0], where.at[1])
		if err := tx.QueryRow(ctx, `INSERT INTO yp_entries (code, kind, by_admin, category_id, extra_cats, name, tagline, intro,
				phones, phone_keys, messengers, website, place_mode, address, lat, lng, visit_km, area, plaza_id,
				country_code, tz, hours, langs, price_note, verified)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,true)
			RETURNING id`,
			code, in.Kind, actor.ID, cat.ID, extra, in.Name, in.Tagline, in.Intro,
			phonesJSON, phoneKeys(phones), msgJSON, in.Website, in.PlaceMode, in.Address, where.at[0], where.at[1], visit,
			where.area, where.plazaID, where.country, tz, hours, in.Langs, in.PriceNote).Scan(&out.ID); err != nil {
			return err
		}
		out.Code, out.Status = code, "live"
		if err := tx.QueryRow(ctx, `INSERT INTO posts (author, body, lang, media, status, held, plaza_id, plaza, topic,
				tag_items, same_key, lat, lng, area, cards, yp_id)
			VALUES ('platform',$1,'zh','[]','published',false,$2,'','yp','[]','',$3,$4,left($5, 80),$6,$7) RETURNING id`,
			ypPostBody(in.Name, in.Tagline, in.PriceNote, in.Intro), where.plazaID, where.at[0], where.at[1], where.area,
			cardsBody([]CardRef{{K: "yp", ID: out.ID, N: code}}), out.ID).Scan(&out.PostID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE yp_entries SET post_id=$2 WHERE id=$1`, out.ID, out.PostID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "yp.create", "yp_entry", out.ID, map[string]any{"code": code, "name": in.Name, "note": strings.TrimSpace(raw.Note)})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

var errYpNotPlatform = Err(http.StatusForbidden, "YP_NOT_PLATFORM", "only the platform's own entries are changed here")

// platformYp is an entry the platform listed, locked for a change.
func platformYp(ctx context.Context, tx pgx.Tx, id int64) (*ypRow, error) {
	e, err := loadYp(ctx, tx, `e.id = $1`, id, true)
	if err != nil {
		return nil, err
	}
	if e.Status == "deleted" {
		return nil, errYpNotFound
	}
	if e.ByAdmin == 0 {
		return nil, errYpNotPlatform
	}
	return e, nil
}

// AdminEditYp changes an entry the platform listed: checked again by the
// change (confirmed today).
func (a *App) AdminEditYp(ctx context.Context, actor AdminActor, id int64, raw AdminYpEntryIn) (*SavedYp, error) {
	if err := a.syncPlazas(ctx); err != nil {
		return nil, err
	}
	out := &SavedYp{}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		e, err := platformYp(ctx, tx, id)
		if err != nil {
			return err
		}
		in, cat, extra, where, phones, msgs, err := a.ypPlatformEntry(ctx, tx, raw)
		if err != nil {
			return err
		}
		phonesJSON, _ := json.Marshal(phones)
		msgJSON, _ := json.Marshal(msgs)
		hours, _ := json.Marshal(in.Hours)
		var visit any
		if in.PlaceMode == "visit" && in.VisitKm > 0 {
			visit = in.VisitKm
		}
		moved := in.Name != e.Name || !slices.Equal(phoneKeys(phones), phoneKeys(e.Phones))
		tz := TimezoneOf(where.country, where.at[0], where.at[1])
		if _, err := tx.Exec(ctx, `UPDATE yp_entries SET kind=$2, category_id=$3, extra_cats=$4, name=$5, tagline=$6, intro=$7, phones=$8,
				phone_keys=$9, messengers=$10, website=$11, place_mode=$12, address=$13, lat=$14, lng=$15, visit_km=$16,
				area=$17, plaza_id=$18, country_code=$19, tz=$20, hours=$21, langs=$22, price_note=$23, verified=true, confirmed_at=now(),
				changed_at = CASE WHEN $24 THEN now() ELSE changed_at END, updated_at=now()
			WHERE id=$1`,
			e.ID, in.Kind, cat.ID, extra, in.Name, in.Tagline, in.Intro, phonesJSON, phoneKeys(phones), msgJSON, in.Website, in.PlaceMode,
			in.Address, where.at[0], where.at[1], visit, where.area, where.plazaID, where.country, tz, hours, in.Langs, in.PriceNote, moved); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE posts SET body=$2, plaza_id=nullif($3,0), lat=$4, lng=$5, area=left($6, 80), tr='{}', edited_at=now() WHERE id=$1`,
			e.PostID, ypPostBody(in.Name, in.Tagline, in.PriceNote, in.Intro), where.plazaID, where.at[0], where.at[1], where.area); err != nil {
			return err
		}
		if err := ypLookedAt(ctx, tx, e); err != nil {
			return err
		}
		// as it stands: folded by the platform it stays so (review bea0966 B52b-22)
		if e, err = loadYp(ctx, tx, `e.id = $1`, e.ID, false); err != nil {
			return err
		}
		out.ID, out.Code, out.PostID, out.Status = e.ID, e.Code, e.PostID, e.state()
		return adminAudit(ctx, tx, actor, "yp.edit", "yp_entry", e.ID, map[string]any{"name": in.Name, "note": strings.TrimSpace(raw.Note)})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// AdminConfirmYp: an editor checked the platform's entry today (还在, HY35);
// one the platform's key put in is 平台核实 from then (YY63), still to be
// claimed by its owner.
func (a *App) AdminConfirmYp(ctx context.Context, actor AdminActor, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		e, err := loadYp(ctx, tx, `e.id = $1`, id, true)
		if err != nil {
			return err
		}
		if e.Status != "deleted" && e.opsKept() {
			if _, err := tx.Exec(ctx, `UPDATE yp_entries SET verified=true WHERE id=$1`, e.ID); err != nil {
				return err
			}
			if err := ypLookedAt(ctx, tx, e); err != nil {
				return err
			}
			if err := opsLog(ctx, tx, opsAct{AdminID: actor.ID, Action: "yp.verify", Kind: "yp", ObjectID: e.ID, PlazaID: e.PlazaID,
				Detail: map[string]any{"code": e.Code, "name": e.Name}}); err != nil {
				return err
			}
			return adminAudit(ctx, tx, actor, "yp.verify_import", "yp_entry", e.ID, map[string]any{"code": e.Code})
		}
		e, err = platformYp(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := ypLookedAt(ctx, tx, e); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "yp.confirm", "yp_entry", e.ID, nil)
	})
}

// AdminDeleteYp takes away an entry the platform listed (a consulate that
// closed): its page says it is gone, its post goes with it.
func (a *App) AdminDeleteYp(ctx context.Context, actor AdminActor, id int64, note string) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		e, err := platformYp(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE yp_entries SET status='deleted', fold_why='', updated_at=now() WHERE id=$1`, e.ID); err != nil {
			return err
		}
		if e.PostID != 0 {
			tag, err := tx.Exec(ctx, `UPDATE posts SET status='deleted', gone_at=now() WHERE id=$1 AND status NOT IN ('deleted', 'removed')`, e.PostID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				if err := a.contentGone(ctx, tx, "post", e.PostID, "平台已删除"); err != nil {
					return err
				}
			}
		}
		return adminAudit(ctx, tx, actor, "yp.delete", "yp_entry", e.ID, map[string]any{"name": e.Name, "note": strings.TrimSpace(note)})
	})
}

// ypDue: the platform's entry not checked for ypCheckDays.
func (e *ypRow) due() bool {
	return e.ByAdmin != 0 && time.Since(e.ConfirmedAt) > ypCheckDays*24*time.Hour
}
