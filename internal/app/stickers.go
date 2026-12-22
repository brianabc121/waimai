package app

import (
	"context"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/mozillazg/go-pinyin"
	"golang.org/x/text/width"
)

// Stickers and GIFs in conversations (docs/STICKER_DESIGN.md). The platform
// adds them; a message is {"t":"sticker","id":…} and nothing else, checked
// before it goes out (who may send what: a store sends GIFs with the store
// membership, membership.go) and looked up by whoever opens it.

const (
	// stickerUsesKept: each one's "frequently used" keeps this many (§11.1)
	stickerUsesKept = 50
	// stickerRecentShown: how many of them a panel shows, per tab
	stickerRecentShown = 10
	// stickerHalfLife: a sticker not sent for a week counts half (§11.1)
	stickerHalfLife = 7.0
	// the hot list: 7 days, a day counts half two days later, 60 at most (§11.2)
	stickerHotDays = 7
	stickerHotHalf = 2.0
	stickerHotMax  = 60
	// a new GIF is put in every tenth place of the hot list for a week
	stickerFreshEvery = 10
	stickerFavMax     = 100
	stickerPage       = 40
	stickerSuggestMax = 8
	stickerCacheFor   = 10 * time.Minute
	stickerIDsMax     = 50
)

var (
	errStickerGone       = Err(http.StatusGone, "STICKER_GONE", "this sticker can no longer be sent")
	errStickerNotAllowed = Err(http.StatusForbidden, "STICKER_NOT_ALLOWED", "this sticker cannot be sent here")
	errNeedMember        = Err(http.StatusForbidden, "CHAT_NEED_MEMBER", "sending GIFs needs the store membership")
)

// stickerCleanup: the counts of a day are kept a year and a bit, the words
// searched 90 days; the reminders of memberships that ended long ago go.
var stickerCleanup = []string{
	`DELETE FROM sticker_daily WHERE day < (now() AT TIME ZONE 'UTC')::date - 400`,
	`DELETE FROM sticker_search_daily WHERE day < current_date - 90`,
	`DELETE FROM membership_reminders WHERE ends_at < now() - interval '90 days'`,
}

// StickerSide is who looks at the panel or sends: a customer, a store (the
// whole store, Q13) or an administrator answering for the platform.
type StickerSide struct {
	Kind       string // customer, store, platform or rider
	CustomerID int64
	BranchID   int64
	AdminID    int64
	RiderID    int64
	Lang       string
}

// owner is the column and the id the side's own uses and favourites are kept under.
func (s StickerSide) owner() (string, int64) {
	switch s.Kind {
	case "customer":
		return "customer_id", s.CustomerID
	case "store":
		return "branch_id", s.BranchID
	case "rider":
		return "rider_id", s.RiderID
	}
	return "admin_id", s.AdminID
}

// rankSide is the hot list the side sees: customers send other GIFs than
// stores (Q14); the platform answers as stores do.
func (s StickerSide) rankSide() []string {
	if s.Kind == "customer" {
		return []string{"customer"}
	}
	return []string{"store", "platform"}
}

// StickerView is a sticker as the pages show it.
type StickerView struct {
	ID      int64  `json:"id"`
	Kind    string `json:"kind"` // static or gif
	Name    string `json:"name"`
	Meaning string `json:"meaning"`
	URL     string `json:"url,omitempty"`   // the file of the message
	Panel   string `json:"panel,omitempty"` // a cell of the panel (a GIF's smaller one)
	Still   string `json:"still,omitempty"` // a GIF before it plays and once it stopped
	GIF     string `json:"gif,omitempty"`   // a GIF for phones that do not play the other
	W       int    `json:"w"`
	H       int    `json:"h"`
	MS      int    `json:"ms,omitempty"`
	// Gone: taken away for good; old messages say it is no longer there
	Gone bool `json:"gone,omitempty"`
	// Off: it shows in old messages but cannot be sent now
	Off bool `json:"off,omitempty"`
	// Lock: this side may not send it (a store without the membership)
	Lock bool `json:"lock,omitempty"`
}

// stickerSettings are the platform's settings of stickers.
type stickerSettings struct {
	CustomerGIF bool
	// AISuggest: a model suggests a new sticker's name, tags and category (Q18)
	AISuggest bool
	Version   int64
}

func readStickerSettings(ctx context.Context, q Querier) (stickerSettings, error) {
	s := stickerSettings{CustomerGIF: true, Version: 1}
	err := q.QueryRow(ctx, `SELECT customer_gif, ai_suggest, version FROM sticker_settings WHERE id=1`).Scan(&s.CustomerGIF, &s.AISuggest, &s.Version)
	if isNoRows(err) {
		return s, nil
	}
	return s, err
}

// stickersChanged: every panel reads its data again. The lists kept a while
// (the hot list, the row while typing) are kept by the version, so one
// worked out before this change commits, or by another server, is not read
// after it (review 5b80f72 B20-8).
func stickersChanged(ctx context.Context, q Querier) error {
	_, err := q.Exec(ctx, `UPDATE sticker_settings SET version = version + 1, updated_at = now() WHERE id=1`)
	stickerCache.clear()
	return err
}

// stickerCacheKey is a key of the lists kept a while, under the settings'
// version now.
func stickerCacheKey(ctx context.Context, q Querier, k string) (string, error) {
	var v int64 = 1
	if err := q.QueryRow(ctx, `SELECT version FROM sticker_settings WHERE id=1`).Scan(&v); err != nil && !isNoRows(err) {
		return "", err
	}
	return "v" + strconv.FormatInt(v, 10) + ":" + k, nil
}

// stickerRow is what is checked and shown of a sticker.
type stickerRow struct {
	ID                      int64
	Kind, Name, Meaning     string
	Status                  string
	CustomerSend, StoreSend string
	Langs, Tags             []string
	Hot                     string
	W, H, MS                int
	// live: on, within its time and, a static one, in a pack that is on
	live bool
	// packCustomer: the pack lets customers send its stickers
	packCustomer bool
}

const stickerRowCols = `s.id, s.kind, s.name, s.meaning, s.status, s.customer_send, s.store_send, s.langs, s.tags, s.hot, s.width, s.height, s.duration_ms,
	s.status = 'on' AND (s.show_from IS NULL OR s.show_from <= now()) AND (s.show_to IS NULL OR s.show_to > now())
		AND (s.kind = 'gif' OR (p.id IS NOT NULL AND p.status = 'on' AND (p.show_from IS NULL OR p.show_from <= now()) AND (p.show_to IS NULL OR p.show_to > now()))),
	COALESCE(p.customer_ok, true)`

const stickerFrom = ` FROM stickers s LEFT JOIN sticker_packs p ON p.id = s.pack_id `

// stickerLive is the condition of a sticker that can be sent now, for the queries of the panel.
const stickerLive = `s.status = 'on' AND (s.show_from IS NULL OR s.show_from <= now()) AND (s.show_to IS NULL OR s.show_to > now())`

func scanStickerRow(row pgx.Row) (*stickerRow, error) {
	var r stickerRow
	err := row.Scan(&r.ID, &r.Kind, &r.Name, &r.Meaning, &r.Status, &r.CustomerSend, &r.StoreSend, &r.Langs, &r.Tags, &r.Hot, &r.W, &r.H, &r.MS,
		&r.live, &r.packCustomer)
	return &r, err
}

func (a *App) stickerRows(ctx context.Context, q Querier, ids []int64) (map[int64]*stickerRow, error) {
	out := map[int64]*stickerRow{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT `+stickerRowCols+stickerFrom+`WHERE s.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		r, err := scanStickerRow(rows)
		if err != nil {
			return nil, err
		}
		out[r.ID] = r
	}
	return out, rows.Err()
}

// meaningOr is what a sticker says: its meaning, else its name.
func (r *stickerRow) meaningOr() string {
	if strings.TrimSpace(r.Meaning) != "" {
		return r.Meaning
	}
	return r.Name
}

// needsMember: a store sends it only with the membership. A GIF does by
// default; the platform can let every store send one, or keep a static
// sticker to members.
func (r *stickerRow) needsMember() bool {
	return r.StoreSend == "member" || (r.StoreSend == "default" && r.Kind == "gif")
}

// customerMay: a customer may send it. A static sticker as its pack says,
// a GIF as the platform's setting says (Q2), unless the sticker says otherwise.
func (r *stickerRow) customerMay(set stickerSettings) bool {
	switch r.CustomerSend {
	case "yes":
		return true
	case "no":
		return false
	}
	if r.Kind == "gif" {
		return set.CustomerGIF
	}
	return r.packCustomer
}

// showsIn: the panel of a language shows it (Q20).
func (r *stickerRow) showsIn(lang string) bool {
	return len(r.Langs) == 0 || lang == "" || slices.Contains(r.Langs, lang)
}

// ---- who may send what ----

// stickerAccess is what a side may send: whether it is a store with the
// membership, and the platform's settings.
type stickerAccess struct {
	side   string
	member bool
	set    stickerSettings
}

func (a *App) stickerAccessOf(ctx context.Context, q Querier, side string, branchID int64) (stickerAccess, error) {
	acc := stickerAccess{side: side}
	var err error
	if acc.set, err = readStickerSettings(ctx, q); err != nil {
		return acc, err
	}
	if side == "store" && branchID != 0 {
		acc.member, err = branchIsMember(ctx, q, branchID, time.Now())
	}
	return acc, err
}

// may reports whether the side may send the sticker, and why not.
func (acc stickerAccess) may(r *stickerRow) error {
	if r == nil || !r.live {
		return errStickerGone
	}
	switch acc.side {
	case "customer":
		if !r.customerMay(acc.set) {
			return errStickerNotAllowed
		}
	case "store":
		if r.needsMember() && !acc.member {
			return errNeedMember
		}
	case "rider":
		// the conversation of an order: stickers, no GIFs (Q9), and none
		// the platform keeps to members
		if r.Kind == "gif" || r.needsMember() {
			return errStickerNotAllowed
		}
	}
	return nil
}

// checkStickerSend is the check before a sticker message goes out: the
// sticker can be sent now and the side may send it.
func (a *App) checkStickerSend(ctx context.Context, side string, branchID int64, body string) error {
	id, err := strconv.ParseInt(body, 10, 64)
	if err != nil || id <= 0 {
		return ErrValidation("unreadable sticker")
	}
	rows, err := a.stickerRows(ctx, a.DB, []int64{id})
	if err != nil {
		return err
	}
	acc, err := a.stickerAccessOf(ctx, a.DB, side, branchID)
	if err != nil {
		return err
	}
	return acc.may(rows[id])
}

// stickerStored is how a sticker message is kept and listed: its number,
// and the list's "[表情] 谢谢".
func (a *App) stickerStored(ctx context.Context, body string) (lastKind, lastText string) {
	id, _ := strconv.ParseInt(body, 10, 64)
	rows, err := a.stickerRows(ctx, a.DB, []int64{id})
	if err != nil || rows[id] == nil {
		return "sticker:static", ""
	}
	r := rows[id]
	return "sticker:" + r.Kind, r.meaningOr()
}

// noteStickerSent counts a sticker that went out: the sender's own
// "frequently used" (§11.1) and the day's number (§11.2). owner is nil for
// a message no person sent.
func noteStickerSent(ctx context.Context, tx pgx.Tx, side StickerSide, body string, at time.Time) error {
	id, err := strconv.ParseInt(body, 10, 64)
	if err != nil || id <= 0 {
		return nil
	}
	day := at.UTC().Format("2006-01-02")
	if _, err := tx.Exec(ctx, `INSERT INTO sticker_daily (day, sticker_id, side, n) SELECT $1::date, id, $3, 1 FROM stickers WHERE id=$2
		ON CONFLICT (day, sticker_id, side) DO UPDATE SET n = sticker_daily.n + 1`, day, id, side.Kind); err != nil {
		return err
	}
	// sent once, never taken back as if it had not been uploaded: the days
	// counted go after 400 days (review 5b80f72 B20-9)
	if _, err := tx.Exec(ctx, `UPDATE stickers SET sent_ever = true WHERE id=$1 AND NOT sent_ever`, id); err != nil {
		return err
	}
	col, who := side.owner()
	if who == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO sticker_uses (`+col+`, sticker_id, score, last_at) SELECT $1, id, 1, $3 FROM stickers WHERE id=$2
		ON CONFLICT (COALESCE(customer_id, 0), COALESCE(branch_id, 0), COALESCE(admin_id, 0), COALESCE(rider_id, 0), sticker_id) DO UPDATE
		SET score = sticker_uses.score * power(0.5, GREATEST(extract(epoch FROM $3::timestamptz - sticker_uses.last_at), 0) / 86400 / $4) + 1,
			last_at = GREATEST(sticker_uses.last_at, $3)`, who, id, at, stickerHalfLife); err != nil {
		return err
	}
	// each one keeps the 50 it uses most
	_, err = tx.Exec(ctx, `DELETE FROM sticker_uses WHERE `+col+` = $1 AND sticker_id NOT IN (
		SELECT sticker_id FROM sticker_uses WHERE `+col+` = $1
		ORDER BY score * power(0.5, extract(epoch FROM now() - last_at) / 86400 / $3) DESC LIMIT $2)`, who, stickerUsesKept, stickerHalfLife)
	return err
}

// ---- what the pages show ----

// stickerViews shows stickers to a side: names in its language, the
// addresses of their files, whether it may send them.
func (a *App) stickerViews(ctx context.Context, side StickerSide, ids []int64) (map[int64]StickerView, error) {
	out := map[int64]StickerView{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := a.stickerRows(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	acc, err := a.stickerAccessOf(ctx, a.DB, side.Kind, side.BranchID)
	if err != nil {
		return nil, err
	}
	urls, err := a.stickerFileURLs(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	loc, err := loadPlatformLocale(ctx, a.DB, side.Lang)
	if err != nil {
		return nil, err
	}
	for id, r := range rows {
		v := StickerView{ID: id, Kind: r.Kind, Name: r.Name, Meaning: r.meaningOr(), W: r.W, H: r.H, MS: r.MS}
		if t := loc.text("sticker", id, "name", r.Name, ""); t != "" {
			v.Name = t
		}
		if t := loc.text("sticker", id, "meaning", r.meaningOr(), ""); t != "" {
			v.Meaning = t
		} else if strings.TrimSpace(r.Meaning) == "" {
			v.Meaning = v.Name
		}
		if r.Status == "deleted" {
			v.Gone = true
			out[id] = v
			continue
		}
		u := urls[id]
		v.URL, v.Panel, v.Still, v.GIF = u["send"], u["panel"], u["still"], u["gif"]
		if v.Panel == "" {
			v.Panel = v.URL
		}
		if r.Kind == "static" {
			v.W, v.H = stickerStaticSide, stickerStaticSide
		} else {
			v.W, v.H = fitSide(r.W, r.H, stickerSendSide)
		}
		switch err := acc.may(r); {
		case err == nil:
		case errorCode(err) == "STICKER_GONE":
			v.Off = true
		default:
			v.Lock = true
		}
		out[id] = v
	}
	return out, nil
}

// errorCode is the code of an error of this package, "" for any other.
func errorCode(err error) string {
	if e, ok := err.(*Error); ok {
		return e.Code
	}
	return ""
}

// StickersByID answers stickers by their numbers, for the messages on a
// page: also those that cannot be sent any more.
func (a *App) StickersByID(ctx context.Context, side StickerSide, ids []int64) ([]StickerView, error) {
	if len(ids) > stickerIDsMax {
		ids = ids[:stickerIDsMax]
	}
	vs, err := a.stickerViews(ctx, side, ids)
	if err != nil {
		return nil, err
	}
	out := []StickerView{}
	for _, id := range ids {
		if v, ok := vs[id]; ok {
			out = append(out, v)
		}
	}
	return out, nil
}

// StickerPack is a pack of static stickers in a panel.
type StickerPack struct {
	ID      int64   `json:"id"`
	Name    string  `json:"name"`
	Icon    int64   `json:"icon"`
	Items   []int64 `json:"items"`
	Builtin bool    `json:"builtin,omitempty"`
}

// StickerCat is a category of GIFs in a panel.
type StickerCat struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Cover    int64  `json:"cover"`
	Festival bool   `json:"festival,omitempty"`
	Count    int    `json:"count"`
}

// StickerPanel is what a panel opens with (§12.3): its groups, the side's
// own, the hot list, and every sticker they name.
type StickerPanel struct {
	Version int64 `json:"version"`
	// GIFs: this side may send the GIFs it is shown without a lock
	GIFs bool `json:"gifs"`
	// Member: a store's membership, for its label and the lock
	Member    *MembershipState      `json:"member,omitempty"`
	Packs     []StickerPack         `json:"packs"`
	Cats      []StickerCat          `json:"cats"`
	Recent    []int64               `json:"recent"`
	RecentGIF []int64               `json:"recent_gif"`
	Favs      []int64               `json:"favs"`
	Hot       []int64               `json:"hot"`
	Items     map[int64]StickerView `json:"items"`
}

// StickerPanelOf answers a side's panel.
func (a *App) StickerPanelOf(ctx context.Context, side StickerSide) (*StickerPanel, error) {
	a.ensureBuiltinStickers(ctx)
	set, err := readStickerSettings(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	p := &StickerPanel{Version: set.Version, Packs: []StickerPack{}, Cats: []StickerCat{}, Recent: []int64{}, RecentGIF: []int64{},
		Favs: []int64{}, Hot: []int64{}}
	if side.Kind == "store" {
		st, err := a.membershipState(ctx, a.DB, side.BranchID, time.Now())
		if err != nil {
			return nil, err
		}
		p.Member = st
		p.GIFs = st.Active
	} else {
		p.GIFs = side.Kind == "platform" || (side.Kind == "customer" && set.CustomerGIF)
	}
	loc, err := loadPlatformLocale(ctx, a.DB, side.Lang)
	if err != nil {
		return nil, err
	}
	want := []int64{}
	// the packs, each with its stickers in their order
	rows, err := a.DB.Query(ctx, `SELECT p.id, p.name, COALESCE(p.icon_id, 0), p.builtin IS NOT NULL,
			COALESCE(array_agg(s.id ORDER BY s.sort, s.id) FILTER (WHERE s.id IS NOT NULL), '{}')
		FROM sticker_packs p LEFT JOIN stickers s ON s.pack_id = p.id AND s.kind = 'static' AND `+stickerLive+`
			AND (cardinality(s.langs) = 0 OR $1 = ANY(s.langs))
		WHERE p.status = 'on' AND (p.show_from IS NULL OR p.show_from <= now()) AND (p.show_to IS NULL OR p.show_to > now())
			AND ($2 OR p.customer_ok)
		GROUP BY p.id ORDER BY p.sort, p.id`, side.Lang, side.Kind != "customer")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k StickerPack
		if err := rows.Scan(&k.ID, &k.Name, &k.Icon, &k.Builtin, &k.Items); err != nil {
			rows.Close()
			return nil, err
		}
		if len(k.Items) == 0 {
			continue
		}
		if k.Icon == 0 || !slices.Contains(k.Items, k.Icon) {
			k.Icon = k.Items[0]
		}
		if t := loc.text("sticker_pack", k.ID, "name", k.Name, ""); t != "" {
			k.Name = t
		}
		want = append(want, k.Items...)
		p.Packs = append(p.Packs, k)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// the categories: a festival's first while it shows (§9.4)
	rows, err = a.DB.Query(ctx, `SELECT c.id, c.name, c.show_to IS NOT NULL, count(s.id),
			COALESCE(c.cover_id, (SELECT i.sticker_id FROM sticker_category_items i JOIN stickers s2 ON s2.id = i.sticker_id
				LEFT JOIN sticker_daily d ON d.sticker_id = i.sticker_id AND d.day > (now() AT TIME ZONE 'UTC')::date - 7
				WHERE i.category_id = c.id AND s2.kind = 'gif' AND s2.status = 'on'
				GROUP BY i.sticker_id ORDER BY COALESCE(sum(d.n), 0) DESC, i.sticker_id DESC LIMIT 1), 0)
		FROM sticker_categories c JOIN sticker_category_items ci ON ci.category_id = c.id
			JOIN stickers s ON s.id = ci.sticker_id AND s.kind = 'gif' AND `+stickerLive+` AND (cardinality(s.langs) = 0 OR $1 = ANY(s.langs))
		WHERE c.status = 'on' AND (c.show_from IS NULL OR c.show_from <= now()) AND (c.show_to IS NULL OR c.show_to > now())
		GROUP BY c.id ORDER BY (c.show_to IS NOT NULL) DESC, c.sort, c.id`, side.Lang)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var c StickerCat
		if err := rows.Scan(&c.ID, &c.Name, &c.Festival, &c.Count, &c.Cover); err != nil {
			rows.Close()
			return nil, err
		}
		if t := loc.text("sticker_cat", c.ID, "name", c.Name, ""); t != "" {
			c.Name = t
		}
		if c.Cover != 0 {
			want = append(want, c.Cover)
		}
		p.Cats = append(p.Cats, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// the side's own: what it sent most lately, then its favourites
	col, who := side.owner()
	if who != 0 {
		rows, err = a.DB.Query(ctx, `SELECT u.sticker_id, s.kind FROM sticker_uses u JOIN stickers s ON s.id = u.sticker_id
			LEFT JOIN sticker_packs p ON p.id = s.pack_id
			WHERE u.`+col+` = $1 AND `+stickerLive+` AND (s.kind = 'gif' OR p.status = 'on')
			ORDER BY u.score * power(0.5, extract(epoch FROM now() - u.last_at) / 86400 / $2) DESC, u.last_at DESC`, who, stickerHalfLife)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var kind string
			if err := rows.Scan(&id, &kind); err != nil {
				rows.Close()
				return nil, err
			}
			if kind == "gif" && len(p.RecentGIF) < stickerRecentShown {
				p.RecentGIF = append(p.RecentGIF, id)
			} else if kind == "static" && len(p.Recent) < stickerRecentShown {
				p.Recent = append(p.Recent, id)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
		rows, err = a.DB.Query(ctx, `SELECT f.sticker_id FROM sticker_favs f JOIN stickers s ON s.id = f.sticker_id
			WHERE f.`+col+` = $1 AND s.status <> 'deleted' ORDER BY f.at DESC LIMIT $2`, who, stickerFavMax)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			p.Favs = append(p.Favs, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	if p.Hot, err = a.stickerHot(ctx, side); err != nil {
		return nil, err
	}
	want = append(append(append(append(want, p.Recent...), p.RecentGIF...), p.Favs...), p.Hot...)
	if p.Items, err = a.stickerViews(ctx, side, uniqIDs(want)); err != nil {
		return nil, err
	}
	// what is not shown in the side's language stays out of its own lists:
	// a sticker kept for other languages since it was sent or starred too
	// (review 5b80f72 B20-5)
	own, err := a.stickerRows(ctx, a.DB, uniqIDs(append(append(append([]int64{}, p.Recent...), p.RecentGIF...), p.Favs...)))
	if err != nil {
		return nil, err
	}
	keep := func(ids []int64) []int64 {
		out := []int64{}
		for _, id := range ids {
			if r := own[id]; r != nil && !r.showsIn(side.Lang) {
				continue
			}
			if _, ok := p.Items[id]; ok {
				out = append(out, id)
			}
		}
		return out
	}
	p.Recent, p.RecentGIF, p.Favs = keep(p.Recent), keep(p.RecentGIF), keep(p.Favs)
	return p, nil
}

func uniqIDs(ids []int64) []int64 {
	seen := map[int64]bool{}
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// ---- the hot list (§11.2) ----

type stickerCacheT struct {
	mu sync.Mutex
	m  map[string]stickerCached
}

type stickerCached struct {
	at  time.Time
	ids []int64
}

var stickerCache = &stickerCacheT{m: map[string]stickerCached{}}

func (c *stickerCacheT) get(k string) ([]int64, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[k]
	if !ok || time.Since(v.at) > stickerCacheFor {
		return nil, false
	}
	return v.ids, true
}

func (c *stickerCacheT) put(k string, ids []int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.m) > 2000 {
		c.m = map[string]stickerCached{}
	}
	c.m[k] = stickerCached{time.Now(), ids}
}

func (c *stickerCacheT) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m = map[string]stickerCached{}
}

// stickerHot is the list "everybody sends" of a side, worked out at most
// every ten minutes.
func (a *App) stickerHot(ctx context.Context, side StickerSide) ([]int64, error) {
	key, err := stickerCacheKey(ctx, a.DB, "hot:"+strings.Join(side.rankSide(), ",")+":"+side.Lang)
	if err != nil {
		return nil, err
	}
	if ids, ok := stickerCache.get(key); ok {
		return ids, nil
	}
	ids, err := hotStickers(ctx, a.DB, side.rankSide(), side.Lang, time.Now())
	if err != nil {
		return nil, err
	}
	stickerCache.put(key, ids)
	return ids, nil
}

// hotStickers ranks the GIFs by how often they were sent in 7 days, a day
// counting half two days later; pinned ones first, "not hot" ones never, a
// new one in every tenth place for its first week.
func hotStickers(ctx context.Context, q Querier, sides []string, lang string, now time.Time) ([]int64, error) {
	// the days are UTC days, as noteStickerSent counts them (review 5b80f72 B20-12)
	rows, err := q.Query(ctx, `SELECT s.id, s.hot = 'pin', s.created_at > $3::timestamptz - interval '7 days',
			COALESCE(sum(d.n * power(0.5, ($6::date - d.day)::float / $4)), 0)
		FROM stickers s LEFT JOIN sticker_daily d ON d.sticker_id = s.id AND d.day > $6::date - $5::int AND d.side = ANY($1)
		WHERE s.kind = 'gif' AND `+stickerLive+` AND s.hot <> 'out' AND (cardinality(s.langs) = 0 OR $2 = ANY(s.langs))
		GROUP BY s.id ORDER BY 2 DESC, 4 DESC, s.id DESC LIMIT 500`, sides, lang, now, stickerHotHalf, stickerHotDays, now.UTC().Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var pinned, ranked, fresh []int64
	for rows.Next() {
		var id int64
		var pin, isNew bool
		var score float64
		if err := rows.Scan(&id, &pin, &isNew, &score); err != nil {
			return nil, err
		}
		switch {
		case pin:
			pinned = append(pinned, id)
		case score > 0:
			ranked = append(ranked, id)
			if isNew {
				fresh = append(fresh, id)
			}
		case isNew:
			fresh = append(fresh, id)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return mixHot(pinned, ranked, fresh, stickerHotMax), nil
}

// mixHot puts the pinned first, then the ranked, with a new one in every
// tenth place that it has not reached by itself.
func mixHot(pinned, ranked, fresh []int64, limit int) []int64 {
	out := append([]int64{}, pinned...)
	// the pinned ones, as many as the list holds (review 5b80f72 B20-11)
	if len(out) > limit {
		out = out[:limit]
	}
	placed := map[int64]bool{}
	for _, id := range out {
		placed[id] = true
	}
	fi := 0
	nextFresh := func() int64 {
		for fi < len(fresh) {
			id := fresh[fi]
			fi++
			if !placed[id] {
				return id
			}
		}
		return 0
	}
	for _, id := range ranked {
		if len(out) >= limit {
			break
		}
		if placed[id] {
			continue
		}
		if (len(out)+1)%stickerFreshEvery == 0 {
			if f := nextFresh(); f != 0 {
				out = append(out, f)
				placed[f] = true
				if len(out) >= limit {
					break
				}
			}
		}
		if !placed[id] {
			out = append(out, id)
			placed[id] = true
		}
	}
	// a hot list that is short is filled with the new ones
	for len(out) < limit {
		f := nextFresh()
		if f == 0 {
			break
		}
		out = append(out, f)
		placed[f] = true
	}
	return out
}

// StickerList is a page of GIFs: of a category, of the hot list's tail.
type StickerList struct {
	Items []StickerView `json:"items"`
	More  bool          `json:"more"`
	// Tags: the words over a category's grid
	Tags []string `json:"tags,omitempty"`
}

// StickerCategory answers a page of a category's GIFs, narrowed to a tag.
func (a *App) StickerCategory(ctx context.Context, side StickerSide, id int64, tag string, page int) (*StickerList, error) {
	page = max(page, 1)
	var filters []string
	err := a.DB.QueryRow(ctx, `SELECT filters FROM sticker_categories WHERE id=$1 AND status='on'
		AND (show_from IS NULL OR show_from <= now()) AND (show_to IS NULL OR show_to > now())`, id).Scan(&filters)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	out := &StickerList{Items: []StickerView{}, Tags: filters}
	if len(filters) == 0 {
		// the commonest tags of its GIFs, five at most
		rows, err := a.DB.Query(ctx, `SELECT t FROM sticker_category_items i JOIN stickers s ON s.id = i.sticker_id, unnest(s.tags) t
			WHERE i.category_id = $1 AND s.kind = 'gif' AND `+stickerLive+` GROUP BY t HAVING count(*) > 1 ORDER BY count(*) DESC, t LIMIT 5`, id)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var t string
			if err := rows.Scan(&t); err != nil {
				rows.Close()
				return nil, err
			}
			out.Tags = append(out.Tags, t)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	tag = strings.TrimSpace(tag)
	rows, err := a.DB.Query(ctx, `SELECT s.id FROM sticker_category_items i JOIN stickers s ON s.id = i.sticker_id
			LEFT JOIN (SELECT sticker_id, sum(n) AS n FROM sticker_daily WHERE day > (now() AT TIME ZONE 'UTC')::date - 7 GROUP BY sticker_id) d ON d.sticker_id = s.id
		WHERE i.category_id = $1 AND s.kind = 'gif' AND `+stickerLive+` AND (cardinality(s.langs) = 0 OR $2 = ANY(s.langs))
			AND ($3 = '' OR $3 = ANY(s.tags) OR s.name = $3)
		ORDER BY i.sort, COALESCE(d.n, 0) DESC, s.id DESC LIMIT $4 OFFSET $5`, id, side.Lang, tag, stickerPage+1, (page-1)*stickerPage)
	if err != nil {
		return nil, err
	}
	ids, err := scanIDs(rows)
	if err != nil {
		return nil, err
	}
	return a.stickerPage(ctx, side, out, ids)
}

// StickerBrowse is the tail of the hot list, "往下滑一直加载": every other GIF,
// the newest first.
func (a *App) StickerBrowse(ctx context.Context, side StickerSide, page int) (*StickerList, error) {
	page = max(page, 1)
	hot, err := a.stickerHot(ctx, side)
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT s.id FROM stickers s WHERE s.kind = 'gif' AND `+stickerLive+`
			AND (cardinality(s.langs) = 0 OR $1 = ANY(s.langs)) AND NOT (s.id = ANY($2))
		ORDER BY s.created_at DESC, s.id DESC LIMIT $3 OFFSET $4`, side.Lang, hot, stickerPage+1, (page-1)*stickerPage)
	if err != nil {
		return nil, err
	}
	ids, err := scanIDs(rows)
	if err != nil {
		return nil, err
	}
	return a.stickerPage(ctx, side, &StickerList{Items: []StickerView{}}, ids)
}

func scanIDs(rows pgx.Rows) ([]int64, error) {
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// stickerPage fills a page with the views of ids; one more than a page
// says there is more.
func (a *App) stickerPage(ctx context.Context, side StickerSide, out *StickerList, ids []int64) (*StickerList, error) {
	if len(ids) > stickerPage {
		out.More, ids = true, ids[:stickerPage]
	}
	vs, err := a.stickerViews(ctx, side, ids)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if v, ok := vs[id]; ok {
			out.Items = append(out.Items, v)
		}
	}
	return out, nil
}

// ---- favourites (§11.3) ----

// SetStickerFav adds a sticker to the side's favourites, or takes it away.
func (a *App) SetStickerFav(ctx context.Context, side StickerSide, id int64, on bool) error {
	col, who := side.owner()
	if who == 0 {
		return ErrNotFound
	}
	if !on {
		_, err := a.DB.Exec(ctx, `DELETE FROM sticker_favs WHERE `+col+` = $1 AND sticker_id = $2`, who, id)
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		// one at a time for each person, and the sticker starred already only
		// moves up (review 5b80f72 B20-10)
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('sticker_favs:' || $1::text || ':' || $2::bigint::text, 0))`,
			col, who); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM sticker_favs WHERE `+col+` = $1 AND sticker_id <> $2`, who, id).Scan(&n); err != nil {
			return err
		}
		if n >= stickerFavMax {
			return Err(http.StatusConflict, "STICKER_FAVS_FULL", "at most 100 favourites")
		}
		tag, err := tx.Exec(ctx, `INSERT INTO sticker_favs (`+col+`, sticker_id) SELECT $1, id FROM stickers WHERE id=$2 AND status <> 'deleted'
			ON CONFLICT (COALESCE(customer_id, 0), COALESCE(branch_id, 0), COALESCE(admin_id, 0), COALESCE(rider_id, 0), sticker_id) DO UPDATE SET at = now()`, who, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// ---- search (§10) ----

// stickerNorm is how a word is kept and looked for: lower case, half width,
// without spaces.
func stickerNorm(s string) string {
	s = width.Fold.String(strings.ToLower(strings.TrimSpace(s)))
	var b strings.Builder
	for _, r := range s {
		if unicode.IsSpace(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isLatin(s string) bool {
	for _, r := range s {
		if r > unicode.MaxASCII {
			return false
		}
	}
	return s != ""
}

var pinyinArgs = func() pinyin.Args {
	a := pinyin.NewArgs()
	a.Style = pinyin.Normal
	return a
}()

// pinyinOf answers the pinyin and the initials of the Chinese in a word.
func pinyinOf(s string) (full, initials string) {
	parts := pinyin.LazyPinyin(s, pinyinArgs)
	var f, i strings.Builder
	for _, p := range parts {
		if p == "" {
			continue
		}
		f.WriteString(p)
		i.WriteByte(p[0])
	}
	return f.String(), i.String()
}

type stickerTerm struct{ term, source, lang string }

// stickerTermsOf are the words a sticker is found by, but its translations.
func stickerTermsOf(name, meaning string, tags, emojis, cats []string) []stickerTerm {
	var out []stickerTerm
	seen := map[string]bool{}
	add := func(term, source, lang string) {
		term = stickerNorm(term)
		if term == "" || len([]rune(term)) > 60 || seen[term+"|"+source] {
			return
		}
		seen[term+"|"+source] = true
		out = append(out, stickerTerm{term, source, lang})
	}
	chinese := func(s string) {
		if !hasHan(s) {
			return
		}
		full, ini := pinyinOf(s)
		add(full, "pinyin", "")
		if len(ini) > 1 {
			add(ini, "initials", "")
		}
		if h := convertChinese(s, "zh-Hant"); h != "" && h != s {
			add(h, "hant", "zh-Hant")
		}
	}
	add(name, "name", "")
	chinese(name)
	if strings.TrimSpace(meaning) != "" && meaning != name {
		add(meaning, "meaning", "")
		chinese(meaning)
	}
	for _, t := range tags {
		add(t, "tag", "")
		chinese(t)
	}
	for _, e := range emojis {
		add(e, "emoji", "")
	}
	for _, c := range cats {
		add(c, "category", "")
	}
	return out
}

// rebuildStickerTerms writes down again the words a sticker is found by.
func rebuildStickerTerms(ctx context.Context, tx pgx.Tx, id int64) error {
	var name, meaning, status string
	var tags, emojis []string
	if err := tx.QueryRow(ctx, `SELECT name, meaning, tags, emojis, status FROM stickers WHERE id=$1`, id).Scan(&name, &meaning, &tags, &emojis, &status); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sticker_terms WHERE sticker_id=$1`, id); err != nil {
		return err
	}
	if status == "deleted" {
		return nil
	}
	var cats []string
	if err := tx.QueryRow(ctx, `SELECT COALESCE(array_agg(c.name), '{}') FROM sticker_category_items i JOIN sticker_categories c ON c.id = i.category_id
		WHERE i.sticker_id = $1`, id).Scan(&cats); err != nil {
		return err
	}
	terms := stickerTermsOf(name, meaning, tags, emojis, cats)
	// the translations of its name and meaning (platform_translate.go)
	rows, err := tx.Query(ctx, `SELECT lang, text FROM content_translations WHERE branch_id IS NULL AND entity = 'sticker' AND entity_id = $1
		AND field IN ('name', 'meaning')`, id)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, t := range terms {
		seen[t.term] = true
	}
	for rows.Next() {
		var lang, text string
		if err := rows.Scan(&lang, &text); err != nil {
			rows.Close()
			return err
		}
		if n := stickerNorm(text); n != "" && !seen[n] && len([]rune(n)) <= 60 {
			seen[n] = true
			terms = append(terms, stickerTerm{n, "tr", lang})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, t := range terms {
		if _, err := tx.Exec(ctx, `INSERT INTO sticker_terms (sticker_id, term, source, lang) VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING`,
			id, t.term, t.source, t.lang); err != nil {
			return err
		}
	}
	return nil
}

// syncStickerTrTerms writes down again the words stickers are found by in
// the other languages, once their translations changed (platform_translate.go).
func (a *App) syncStickerTrTerms(ctx context.Context) error {
	rows, err := a.DB.Query(ctx, `SELECT t.entity_id, t.lang, t.text FROM content_translations t JOIN stickers s ON s.id = t.entity_id
		WHERE t.branch_id IS NULL AND t.entity = 'sticker' AND t.field IN ('name', 'meaning') AND s.status <> 'deleted'`)
	if err != nil {
		return err
	}
	var ids []int64
	var terms, langs []string
	seen := map[string]bool{}
	for rows.Next() {
		var id int64
		var lang, text string
		if err := rows.Scan(&id, &lang, &text); err != nil {
			rows.Close()
			return err
		}
		n := stickerNorm(text)
		k := strconv.FormatInt(id, 10) + "|" + n
		if n == "" || len([]rune(n)) > 60 || seen[k] {
			continue
		}
		seen[k] = true
		ids, terms, langs = append(ids, id), append(terms, n), append(langs, lang)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	// the words as they are kept: the panels are told to read again only
	// when they changed, not at every run of the platform's translations
	// (review 21f1e0c B17a…B22a-9)
	const kept = `SELECT coalesce(md5(string_agg(sticker_id || '|' || term || '|' || coalesce(lang, ''), ',' ORDER BY sticker_id, term, lang)), '')
		FROM sticker_terms WHERE source = 'tr'`
	return a.inTx(ctx, func(tx pgx.Tx) error {
		// one at a time: two runs would each see the other's half
		if _, err := tx.Exec(ctx, `SELECT 1 FROM sticker_settings WHERE id=1 FOR UPDATE`); err != nil {
			return err
		}
		var before, after string
		if err := tx.QueryRow(ctx, kept).Scan(&before); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM sticker_terms WHERE source = 'tr'`); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO sticker_terms (sticker_id, term, source, lang)
			SELECT i, t, 'tr', l FROM unnest($1::bigint[], $2::text[], $3::text[]) AS x(i, t, l)
			WHERE NOT EXISTS (SELECT 1 FROM sticker_terms o WHERE o.sticker_id = x.i AND o.term = x.t)
			ON CONFLICT DO NOTHING`, ids, terms, langs); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, kept).Scan(&after); err != nil {
			return err
		}
		if after == before {
			return nil
		}
		return stickersChanged(ctx, tx)
	})
}

// queueStickerTranslations asks for the names of stickers, packs and
// categories to be translated (Q19).
func (a *App) queueStickerTranslations(ctx context.Context, q Querier) error {
	return queueTranslatePlatform(ctx, q)
}

// synonymsOf: the words searched together with one (sticker_synonyms).
func synonymsOf(ctx context.Context, q Querier, word string) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT words FROM sticker_synonyms`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var words []string
		if err := rows.Scan(&words); err != nil {
			return nil, err
		}
		hit := false
		for _, w := range words {
			if stickerNorm(w) == word {
				hit = true
			}
		}
		if hit {
			for _, w := range words {
				if n := stickerNorm(w); n != word && !slices.Contains(out, n) {
					out = append(out, n)
				}
			}
		}
	}
	return out, rows.Err()
}

// StickerSearch is what a search found: stickers and GIFs apart, words
// related to it, and words to try when it found nothing.
type StickerSearch struct {
	Static  []StickerView `json:"static"`
	GIF     []StickerView `json:"gif"`
	More    bool          `json:"more"`
	Related []string      `json:"related"`
	Try     []string      `json:"try,omitempty"`
}

type stickerHit struct {
	id   int64
	kind string
	tier int
	// named: its name (or meaning) is the very word typed, not a tag or a synonym
	named bool
	heat  float64
}

// findStickers finds the stickers a word leads to, best first (§10.2):
// exact (also its synonyms), the start of a word, pinyin or initials, a part
// of a word, a spelling that is nearly the same (Latin letters only). Within
// a tier the one named so comes first ("谢谢" before "辛苦了" tagged 谢谢), then
// the ones sent more lately, and the side's own a little before the others.
func (a *App) findStickers(ctx context.Context, side StickerSide, word string, exactOnly bool) ([]stickerHit, []string, error) {
	syn, err := synonymsOf(ctx, a.DB, word)
	if err != nil {
		return nil, nil, err
	}
	words := append([]string{word}, syn...)
	like := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(word)
	latin := isLatin(word) && len(word) >= 3
	col, who := side.owner()
	rows, err := a.DB.Query(ctx, `WITH m AS (
			SELECT t.sticker_id, min(CASE
				WHEN t.term = ANY($1) THEN 1
				WHEN t.source NOT IN ('pinyin', 'initials') AND t.term LIKE $2 || '%' THEN 2
				WHEN t.source IN ('pinyin', 'initials') AND t.term LIKE $2 || '%' THEN 3
				WHEN t.term LIKE '%' || $2 || '%' THEN 4
				ELSE 5 END) AS tier,
				bool_or(t.term = $5 AND t.source IN ('name', 'meaning')) AS named
			FROM sticker_terms t
			WHERE t.term = ANY($1) OR (NOT $3 AND (t.term LIKE '%' || $2 || '%' OR ($4 AND t.term % $5)))
			GROUP BY t.sticker_id)
		SELECT s.id, s.kind, m.tier, m.named, ln(1 + COALESCE((SELECT sum(n) FROM sticker_daily d WHERE d.sticker_id = s.id AND d.day > (now() AT TIME ZONE 'UTC')::date - 7), 0))
			+ CASE WHEN EXISTS (SELECT 1 FROM sticker_uses u WHERE u.sticker_id = s.id AND u.`+col+` = $7) THEN 0.5 ELSE 0 END
		FROM m JOIN stickers s ON s.id = m.sticker_id LEFT JOIN sticker_packs p ON p.id = s.pack_id
		WHERE `+stickerLive+` AND (s.kind = 'gif' OR (p.status = 'on' AND (p.show_from IS NULL OR p.show_from <= now()) AND (p.show_to IS NULL OR p.show_to > now())
				AND ($8 OR p.customer_ok)))
			AND (cardinality(s.langs) = 0 OR $6 = ANY(s.langs))
		ORDER BY m.tier, m.named DESC, 5 DESC, s.id DESC LIMIT 400`, words, like, exactOnly, latin, word, side.Lang, who, side.Kind != "customer")
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var hits []stickerHit
	for rows.Next() {
		var h stickerHit
		if err := rows.Scan(&h.id, &h.kind, &h.tier, &h.named, &h.heat); err != nil {
			return nil, nil, err
		}
		hits = append(hits, h)
	}
	return hits, syn, rows.Err()
}

// SearchStickers answers a search of the panel. kind is all, static or gif.
func (a *App) SearchStickers(ctx context.Context, side StickerSide, q, kind string, page int) (*StickerSearch, error) {
	page = max(page, 1)
	word := stickerNorm(q)
	out := &StickerSearch{Static: []StickerView{}, GIF: []StickerView{}, Related: []string{}}
	if word == "" || len([]rune(word)) > 30 {
		return out, nil
	}
	hits, syn, err := a.findStickers(ctx, side, word, false)
	if err != nil {
		return nil, err
	}
	var st, gif []int64
	for _, h := range hits {
		if h.kind == "static" && kind != "gif" {
			st = append(st, h.id)
		} else if h.kind == "gif" && kind != "static" {
			gif = append(gif, h.id)
		}
	}
	from, to := (page-1)*stickerPage, page*stickerPage
	cut := func(ids []int64) []int64 {
		if from >= len(ids) {
			return nil
		}
		return ids[from:min(to, len(ids))]
	}
	out.More = len(st) > to || len(gif) > to
	st, gif = cut(st), cut(gif)
	vs, err := a.stickerViews(ctx, side, append(append([]int64{}, st...), gif...))
	if err != nil {
		return nil, err
	}
	for _, id := range st {
		if v, ok := vs[id]; ok {
			out.Static = append(out.Static, v)
		}
	}
	for _, id := range gif {
		if v, ok := vs[id]; ok {
			out.GIF = append(out.GIF, v)
		}
	}
	// related: its synonyms, then the commonest tags of what it found
	out.Related = append(out.Related, syn...)
	if len(hits) > 0 {
		ids := make([]int64, 0, 60)
		for _, h := range hits[:min(len(hits), 60)] {
			ids = append(ids, h.id)
		}
		rows, err := a.DB.Query(ctx, `SELECT t FROM stickers s, unnest(s.tags) t WHERE s.id = ANY($1) GROUP BY t ORDER BY count(*) DESC, t LIMIT 12`, ids)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var t string
			if err := rows.Scan(&t); err != nil {
				rows.Close()
				return nil, err
			}
			if n := stickerNorm(t); n != word && !slices.Contains(out.Related, n) && !slices.Contains(out.Related, t) {
				out.Related = append(out.Related, t)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	if len(out.Related) > 6 {
		out.Related = out.Related[:6]
	}
	if page == 1 {
		empty := len(out.Static)+len(out.GIF) == 0
		if _, err := a.DB.Exec(ctx, `INSERT INTO sticker_search_daily (day, term, searches, empty) VALUES (current_date, $1, 1, $2::int)
			ON CONFLICT (day, term) DO UPDATE SET searches = sticker_search_daily.searches + 1, empty = sticker_search_daily.empty + $2::int`,
			word, boolInt(empty)); err != nil {
			return nil, err
		}
		if empty {
			if out.Try, err = stickerTryWords(ctx, a.DB); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// stickerTryWords are the words searched most in 7 days that found something.
func stickerTryWords(ctx context.Context, q Querier) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT term FROM sticker_search_daily WHERE day > current_date - 7 GROUP BY term
		HAVING sum(searches) > sum(empty) ORDER BY sum(picked) DESC, sum(searches) DESC, term LIMIT 6`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, w := range []string{"谢谢", "好的", "催单", "抱歉", "晚安", "开心"} {
		if len(out) >= 6 {
			break
		}
		if !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	return out, nil
}

// SuggestStickers answers the row over the box while typing (§6.5, Q12):
// only when the words typed are exactly a sticker's name, tag or synonym;
// stickers first, then GIFs, by how often they are sent; never one the side
// may not send.
func (a *App) SuggestStickers(ctx context.Context, side StickerSide, q string) ([]StickerView, error) {
	word := stickerNorm(q)
	out := []StickerView{}
	if word == "" || len([]rune(word)) > 12 {
		return out, nil
	}
	key, err := stickerCacheKey(ctx, a.DB, "sg:"+side.Kind+":"+side.Lang+":"+word)
	if err != nil {
		return nil, err
	}
	ids, ok := stickerCache.get(key)
	if !ok {
		hits, _, err := a.findStickers(ctx, side, word, true)
		if err != nil {
			return nil, err
		}
		sort.SliceStable(hits, func(i, j int) bool {
			if hits[i].kind != hits[j].kind {
				return hits[i].kind == "static"
			}
			if hits[i].named != hits[j].named {
				return hits[i].named
			}
			return hits[i].heat > hits[j].heat
		})
		ids = []int64{}
		for _, h := range hits {
			if h.tier == 1 {
				ids = append(ids, h.id)
			}
		}
		if len(ids) > 3*stickerSuggestMax {
			ids = ids[:3*stickerSuggestMax]
		}
		stickerCache.put(key, ids)
	}
	vs, err := a.stickerViews(ctx, side, ids)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if v, ok := vs[id]; ok && !v.Lock && !v.Off && len(out) < stickerSuggestMax {
			out = append(out, v)
		}
	}
	return out, nil
}

// StickerPicked counts a sticker sent from a search or a suggestion, for how
// well the search does (§9.5); nothing about who.
func (a *App) StickerPicked(ctx context.Context, q string) error {
	word := stickerNorm(q)
	if word == "" || len([]rune(word)) > 30 {
		return nil
	}
	_, err := a.DB.Exec(ctx, `INSERT INTO sticker_search_daily (day, term, searches, picked) VALUES (current_date, $1, 0, 1)
		ON CONFLICT (day, term) DO UPDATE SET picked = sticker_search_daily.picked + 1`, word)
	return err
}

// ---- the message assistant (Q21) ----

// politeMeanings: a customer who sends only one of these is not answered by
// the assistant; nothing is asked of it.
var politeMeanings = []string{"谢谢", "感谢", "多谢", "谢谢老板", "好的", "好", "ok", "收到", "收到收到", "没问题", "拜拜", "再见", "赞", "比心", "比心心",
	"辛苦了", "晚安", "晚安啦", "早上好", "开心", "好评", "好评五星", "抱抱", "已送达", "到啦", "欢迎光临", "吃饱了", "好吃", "好香", "thanks", "thankyou", "bye"}

// stickerPolite reports whether a sticker message says only thanks, okay, bye and the like.
func (a *App) stickerPolite(ctx context.Context, body string) bool {
	id, _ := strconv.ParseInt(body, 10, 64)
	rows, err := a.stickerRows(ctx, a.DB, []int64{id})
	if err != nil || rows[id] == nil {
		return false
	}
	r := rows[id]
	return slices.Contains(politeMeanings, stickerNorm(r.meaningOr())) || slices.Contains(politeMeanings, stickerNorm(r.Name))
}

// stickerLines is how the assistant reads sticker messages: "[sticker: 谢谢]".
func (a *App) stickerLines(ctx context.Context, bodies []string) map[string]string {
	ids := make([]int64, 0, len(bodies))
	for _, b := range bodies {
		if id, err := strconv.ParseInt(b, 10, 64); err == nil {
			ids = append(ids, id)
		}
	}
	out := map[string]string{}
	rows, err := a.stickerRows(ctx, a.DB, uniqIDs(ids))
	if err != nil {
		return out
	}
	for id, r := range rows {
		out[strconv.FormatInt(id, 10)] = r.meaningOr()
	}
	return out
}
