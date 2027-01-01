package app

// 平台运营接口第四批上① (docs/OPS_API_DESIGN.md §10, YY61–YY70): the
// directory's entries a key puts in. Shops and institutions only, each
// from a registered source, checked as anyone's (categories, words, the
// numbers of people), never one there already (it waits in 黄页 › 导入 for
// a person to merge it or let it in), 2,000 a day and 50 of a kind in a
// city first. An entry put in is the platform's (its post's author), says
// "平台整理 · 待商家确认" and where it is from until a person checks it
// (平台核实) or its owner claims it; nobody keeps it, so what people say is
// wrong goes to the platform, and it is checked again every 180 days.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/phone"
)

const (
	// opsYpCheckDays: one put in is checked again so often (YY67)
	opsYpCheckDays = 180
	// opsYpHeldDays: one waiting in 黄页 › 导入 is kept so long once decided
	opsYpHeldDays = 90
)

var (
	errOpsYpNotFound = Err(http.StatusNotFound, "ENTRY_NOT_FOUND", "no such entry this key put in")
	errOpsYpHeld     = Err(http.StatusNotFound, "HELD_NOT_FOUND", "no such one waiting in 黄页 › 导入")
	errOpsYpDecided  = Err(http.StatusConflict, "HELD_DECIDED", "this one was decided already")
	errOpsYpKept     = Err(http.StatusConflict, "YP_KEPT", "its owner keeps this entry: what it lacks is theirs to add")
	errOpsYpClaimed  = Err(http.StatusConflict, "YP_CLAIMED", "its owner claimed this entry: it is theirs now")
)

// ypOpsKeptSQL: one the platform put in, nobody claimed it (yp_entries, no alias).
const ypOpsKeptSQL = `(ops_src IS NOT NULL AND customer_id IS NULL AND branch_id IS NULL)`

// opsKept: put in by the platform, and nobody claimed it since (YY66).
func (e *ypRow) opsKept() bool {
	return e.OpsSrc != nil && e.CustomerID == 0 && e.BranchID == 0 && e.MergedInto == 0
}

// OpsYpIn is an entry put in (YY64): a shop or an institution, where it is
// (an address and its point), from a source; its numbers the public ones.
type OpsYpIn struct {
	// Kind: business, org (a person lists their own services, YY62)
	Kind       string            `json:"kind"`
	Category   string            `json:"category"`
	Extra      []string          `json:"extra"`
	Name       string            `json:"name"`
	Tagline    string            `json:"tagline"`
	Intro      string            `json:"intro"`
	Phones     []string          `json:"phones"`
	Messengers map[string]string `json:"messengers"`
	Website    string            `json:"website"`
	Address    string            `json:"address"`
	At         *LatLng           `json:"at"`
	Hours      YpHours           `json:"hours"`
	Langs      []string          `json:"langs"`
	PriceNote  string            `json:"price_note"`
	Lang       string            `json:"lang"`
	Source     OpsSourceRef      `json:"source"`
	Ref        string            `json:"ref"`
}

func (in *OpsYpIn) yp() YpIn {
	return YpIn{Kind: in.Kind, Own: true, Category: in.Category, Extra: in.Extra, Name: in.Name, Tagline: in.Tagline, Intro: in.Intro,
		Phones: in.Phones, Messengers: in.Messengers, Website: in.Website, PlaceMode: "shop", Address: in.Address, At: in.At,
		Hours: in.Hours, Langs: in.Langs, PriceNote: in.PriceNote, Lang: in.Lang, noPhoneOK: true}
}

// clean checks what an item says by itself, naming the field that is wrong.
func (in *OpsYpIn) clean(now time.Time) (*YpIn, error) {
	in.Kind = strings.TrimSpace(in.Kind)
	if in.Kind == "" {
		in.Kind = "business"
	}
	if in.Kind != "business" && in.Kind != "org" {
		return nil, OpenFieldError("kind", "business or org: a person lists their own services (YY62)")
	}
	if strings.TrimSpace(in.Name) == "" {
		return nil, OpenFieldError("name", "the name on its sign")
	}
	if strings.TrimSpace(in.Category) == "" {
		return nil, OpenFieldError("category", "a second-level category's slug (GET /directory/categories)")
	}
	if strings.TrimSpace(in.Address) == "" {
		return nil, OpenFieldError("address", "its address")
	}
	if in.At == nil || !validLatLng(*in.At) {
		return nil, OpenFieldError("at", "its point on the map, [lat, lng]")
	}
	if !slices.Contains(Langs, in.Lang) {
		in.Lang = "zh"
	}
	if in.Source.ID <= 0 {
		return nil, OpenFieldError("source.id", "the number of a source registered in the back office (YY90)")
	}
	in.Source.URL = strings.TrimSpace(in.Source.URL)
	if in.Source.URL != "" {
		if _, err := opsNormURL(in.Source.URL); err != nil || len(in.Source.URL) > 500 {
			return nil, OpenFieldError("source.url", "an address on the web")
		}
	}
	in.Source.By = strings.Join(strings.Fields(in.Source.By), " ")
	if utf8.RuneCountInString(in.Source.By) > 60 {
		return nil, OpenFieldError("source.by", "at most 60 characters")
	}
	in.Source.Date = strings.TrimSpace(in.Source.Date)
	if in.Source.Date != "" {
		d, err := time.Parse("2006-01-02", in.Source.Date)
		if err != nil || d.After(now.Add(48*time.Hour)) {
			return nil, OpenFieldError("source.date", "a day, like 2026-11-30, not to come")
		}
	}
	in.Ref = strings.TrimSpace(in.Ref)
	if utf8.RuneCountInString(in.Ref) > 100 {
		return nil, OpenFieldError("ref", "at most 100 characters")
	}
	y := in.yp()
	if err := y.clean(); err != nil {
		return nil, err
	}
	return &y, nil
}

// opsYpPlan is an item checked before it is written: everything but the
// day's numbers and the same one there.
type opsYpPlan struct {
	key    *OpsKey
	rules  OpsRules
	in     OpsYpIn
	y      *YpIn
	src    *OpsSource
	cat    *YpCategory
	extra  []int64
	where  *ypWhere
	phones []ypPhone
	msgs   map[string]string
	chk    *TextCheck
	held   string
	jobID  int64
	seq    *int
}

func (a *App) opsYpPlan(ctx context.Context, key *OpsKey, in OpsYpIn, jobID int64) (*opsYpPlan, error) {
	now := time.Now()
	y, err := in.clean(now)
	if err != nil {
		return nil, err
	}
	rules, err := readOpsRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	src, err := opsSourceByID(ctx, a.DB, in.Source.ID)
	if err != nil {
		return nil, err
	}
	if err := src.usable(now); err != nil {
		return nil, err
	}
	yr, err := a.ypRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	// the platform's own categories (consulates, the government) are listed
	// in the back office, never put in (YY62)
	cat, extra, err := ypCats(ctx, a.DB, y)
	if err != nil {
		return nil, err
	}
	chk, held, err := a.ypChecks(ctx, yr, y, cat)
	if err != nil {
		return nil, err
	}
	if err := a.syncPlazas(ctx); err != nil {
		return nil, err
	}
	crules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	pl, area, err := a.plazaAt(ctx, a.DB, crules, *y.At)
	if err != nil {
		return nil, err
	}
	if pl == nil {
		return nil, OpenFieldError("at", "a point in a city of the plaza")
	}
	if len(key.PlazaIDs) > 0 && !slices.Contains(key.PlazaIDs, pl.ID) {
		return nil, ErrD(http.StatusForbidden, "PLAZA_NOT_ALLOWED", "this key may not put entries in that city", map[string]any{"field": "at", "plaza": pl.ID})
	}
	if area == "" {
		area = pl.Name
	}
	where := &ypWhere{at: *y.At, area: clipRunes(area, 80), plazaID: pl.ID, country: pl.Country}
	mode, err := ypMode(ctx, a.DB, where.country)
	if err != nil {
		return nil, err
	}
	if mode != "open" {
		return nil, errYpOff
	}
	phones, err := opsYpNumbers(ctx, a.DB, yr, y.Phones, where.country, 0)
	if err != nil {
		return nil, err
	}
	msgs, err := ypMessengersOf(y.Messengers, where.country)
	if err != nil {
		return nil, err
	}
	return &opsYpPlan{key: key, rules: rules, in: in, y: y, src: src, cat: cat, extra: extra, where: where, phones: phones, msgs: msgs,
		chk: chk, held: held, jobID: jobID}, nil
}

// opsYpNumbers keeps an item's numbers as E.164 for its country: never the
// number of an account on the platform (a person's, HY22), on no more than
// PhoneMax entries but the stores' (YY64). self: the entry they go on.
func opsYpNumbers(ctx context.Context, q Querier, yr YpRules, raw []string, country string, self int64) ([]ypPhone, error) {
	out := []ypPhone{}
	for _, r := range raw {
		n, err := phoneOf(r, country, phone.Business)
		if err != nil {
			return nil, ErrD(http.StatusUnprocessableEntity, "VALIDATION", "a number of its country", map[string]any{"field": "phones", "phone": r})
		}
		if slices.ContainsFunc(out, func(p ypPhone) bool { return p.N == n }) {
			continue
		}
		var someone bool
		var on int
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customers WHERE phone=$1),
				(SELECT count(*) FROM yp_entries WHERE $1 = ANY(phone_keys) AND status <> 'deleted' AND id <> $2 AND branch_id IS NULL)`,
			n, self).Scan(&someone, &on); err != nil {
			return nil, err
		}
		if someone {
			return nil, ErrD(http.StatusUnprocessableEntity, "YP_PERSONAL_NUMBER", "this is the number of someone's account: they list it themselves",
				map[string]any{"field": "phones", "phone": n})
		}
		if on >= yr.PhoneMax {
			return nil, ErrD(http.StatusConflict, "YP_PHONE_FULL", fmt.Sprintf("this number is on %d entries already", yr.PhoneMax),
				map[string]any{"field": "phones", "phone": n, "max": yr.PhoneMax})
		}
		out = append(out, ypPhone{N: n})
	}
	return out, nil
}

// snap is where the entry is from, as its page says it (YY63).
func (p *opsYpPlan) snap(now time.Time) OpsSrc {
	s := OpsSrc{Name: p.src.shown(), Kind: p.src.Kind, Date: p.in.Source.Date, By: p.in.Source.By}
	if s.Date == "" {
		s.Date = opsDay(now)[:7]
	}
	if p.src.Kind != "own" {
		s.URL = p.in.Source.URL
	}
	return s
}

// OpsYpSaved is an entry just put in: live, or review while its category
// is looked at first; Existing when its ref was put in before.
type OpsYpSaved struct {
	ID       int64  `json:"id"`
	Code     string `json:"code"`
	Status   string `json:"status"`
	Existing bool   `json:"existing,omitempty"`
}

// errOpsYpSame: it may be one there already, waiting in 黄页 › 导入 (YY65).
func errOpsYpSame(list []YpSame, heldID int64) *Error {
	d := map[string]any{"by": "same", "kind": "yp", "entries": list}
	if len(list) > 0 {
		d["code"] = list[0].Code
	}
	if heldID != 0 {
		d["held_id"] = heldID
	}
	return ErrD(http.StatusConflict, "DUPLICATE", "this may be an entry there already: it waits in the back office's 黄页 › 导入", d)
}

// OpsCreateYp puts an entry in (YY61).
func (a *App) OpsCreateYp(ctx context.Context, key *OpsKey, in OpsYpIn) (*OpsYpSaved, error) {
	return a.opsCreateYp(ctx, key, in, 0, nil)
}

// lockOpsYp: the entries go in one at a time.
func lockOpsYp(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('ops_yp'), 0)`)
	return err
}

// opsCreateYp writes an item; jobID and seq: the batch's.
func (a *App) opsCreateYp(ctx context.Context, key *OpsKey, in OpsYpIn, jobID int64, seq *int) (*OpsYpSaved, error) {
	if out, err := opsYpRef(ctx, a.DB, key, in.Ref); err != nil || out != nil {
		return out, err
	}
	p, err := a.opsYpPlan(ctx, key, in, jobID)
	if err != nil {
		return nil, err
	}
	if p.rules.Off {
		return nil, errOpsOff // switched off while a batch was under way
	}
	p.seq = seq
	out := &OpsYpSaved{}
	var same *Error
	now := time.Now()
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// the platform's day, one at a time
		if err := lockOpsYp(ctx, tx); err != nil {
			return err
		}
		// the same ref sent twice at once: the other went in first (review bea0966 B54b-13)
		was, err := opsYpRef(ctx, tx, key, in.Ref)
		if err == nil && was == nil {
			was, err = opsYpAgain(ctx, tx, p)
		}
		if err != nil || was != nil {
			if was != nil {
				out = was
			}
			return err
		}
		if err := opsYpRoom(ctx, tx, p, now); err != nil {
			return err
		}
		list, err := ypSame(ctx, tx, 0, p.y.Name, phoneKeys(p.phones), &p.where.at, 0)
		if err != nil {
			return err
		}
		if len(list) > 0 {
			id, err := opsYpHold(ctx, tx, p, list)
			if err != nil {
				return err
			}
			same = errOpsYpSame(list, id)
			return nil
		}
		return a.opsYpWrite(ctx, tx, p, now, nil, out)
	})
	if err != nil {
		return nil, err
	}
	if same != nil {
		return nil, same
	}
	return out, nil
}

// opsYpWas is what came of one sent before that waited in 黄页 › 导入: it
// waits still, it went into an entry, or it was left out (review bea0966
// B54b-7: sent again it waited again, day after day).
func opsYpWas(ctx context.Context, q Querier, where string, args ...any) (*OpsYpSaved, error) {
	var id, entry int64
	var status, note string
	var same []byte
	err := q.QueryRow(ctx, `SELECT h.id, h.same, h.status, coalesce(h.entry_id, 0), h.note FROM ops_yp_held h WHERE `+where+`
		ORDER BY h.status = 'pending' DESC, h.id DESC LIMIT 1`, args...).Scan(&id, &same, &status, &entry, &note)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	switch {
	case status == "pending":
		var list []YpSame
		_ = json.Unmarshal(same, &list)
		return nil, errOpsYpSame(list, id)
	case status == "dropped":
		return nil, ErrD(http.StatusConflict, "DUPLICATE", "the back office left this one out before",
			map[string]any{"by": "dropped", "kind": "yp", "held_id": id, "note": note})
	case entry == 0:
		return nil, nil // it went into one that is gone for good: a new one
	}
	return opsYpSaved(ctx, q, entry)
}

// opsYpAgain: one without a ref that says word for word what one before said.
func opsYpAgain(ctx context.Context, q Querier, p *opsYpPlan) (*OpsYpSaved, error) {
	if p.in.Ref != "" {
		return nil, nil
	}
	input, _ := json.Marshal(p.in)
	was, err := opsYpWas(ctx, q, `h.key_id = $1 AND h.ref = '' AND md5(h.input::text) = md5($2::jsonb::text)`, p.key.ID, input)
	if err != nil || was == nil || was.Status != "deleted" {
		return was, err
	}
	// it went into one deleted since: without a ref nothing says it is the
	// same one, and it is put in anew (review 1184f67 B52b-4: a batch said ok
	// and the directory had none)
	return nil, nil
}

func opsYpSaved(ctx context.Context, q Querier, id int64) (*OpsYpSaved, error) {
	e, err := loadYp(ctx, q, `e.id = $1`, id, false)
	if err != nil {
		return nil, err
	}
	return &OpsYpSaved{ID: e.ID, Code: e.Code, Status: opsYpState(e), Existing: true}, nil
}

// opsYpRef answers the entry its ref was put in as before, or what came of
// the one that waited with it (YY8).
func opsYpRef(ctx context.Context, q Querier, key *OpsKey, ref string) (*OpsYpSaved, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, nil
	}
	var id int64
	err := q.QueryRow(ctx, `SELECT object_id FROM ops_refs WHERE key_id = $1 AND kind = 'yp' AND ref = $2`, key.ID, ref).Scan(&id)
	switch {
	case err == nil:
		return opsYpSaved(ctx, q, id)
	case !isNoRows(err):
		return nil, err
	}
	return opsYpWas(ctx, q, `h.key_id = $1 AND h.ref <> '' AND h.ref = $2`, key.ID, ref)
}

// opsYpRoom: 2,000 a day of every key's, and 50 of a kind in a city until
// those have been out a week with fewer than one in twenty said to be
// wrong (YY70). One a person let in from 黄页 › 导入 is not of the numbers
// (review bea0966 B54b-15).
func opsYpRoom(ctx context.Context, tx pgx.Tx, p *opsYpPlan, now time.Time) error {
	var today int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM ops_yp WHERE day = $1::date AND NOT by_admin`, opsDay(now)).Scan(&today); err != nil {
		return err
	}
	if today >= p.rules.YpDay {
		return errOpsLimit("directory_day", p.rules.YpDay)
	}
	var n, flagged int
	var first *time.Time
	if err := tx.QueryRow(ctx, `SELECT count(*), min(o.created_at),
			count(*) FILTER (WHERE EXISTS (SELECT 1 FROM yp_flags f WHERE f.entry_id = o.entry_id))
		FROM ops_yp o WHERE o.plaza_id = $1 AND o.category_id = $2 AND NOT o.by_admin`, p.where.plazaID, p.cat.ID).Scan(&n, &first, &flagged); err != nil {
		return err
	}
	if n < p.rules.YpTrial || first == nil {
		return nil
	}
	until := first.Add(time.Duration(p.rules.YpTrialDays) * 24 * time.Hour)
	if now.Before(until) || flagged*100 >= n*p.rules.YpTrialFlags {
		d := map[string]any{"limit": "directory_trial", "max": p.rules.YpTrial, "entries": n, "flagged": flagged,
			"category": p.cat.Slug, "plaza": p.where.plazaID}
		if now.Before(until) {
			d["until"] = until
		}
		return ErrD(http.StatusTooManyRequests, "OPS_LIMIT",
			fmt.Sprintf("%d of this kind in this city first: put in more once they have been out %d days with fewer than %d%% said to be wrong",
				p.rules.YpTrial, p.rules.YpTrialDays, p.rules.YpTrialFlags), d)
	}
	return nil
}

// opsYpHold keeps an item that may be one there already for 黄页 › 导入.
func opsYpHold(ctx context.Context, tx pgx.Tx, p *opsYpPlan, list []YpSame) (int64, error) {
	input, _ := json.Marshal(p.in)
	same, _ := json.Marshal(list)
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO ops_yp_held (key_id, job_id, seq, ref, input, same) VALUES ($1, nullif($2, 0), $3, $4, $5, $6)
		ON CONFLICT (key_id, ref) WHERE ref <> '' AND status = 'pending' DO UPDATE SET input = EXCLUDED.input, same = EXCLUDED.same
		RETURNING id`, p.key.ID, p.jobID, p.seq, p.in.Ref, input, same).Scan(&id)
	if err != nil {
		return 0, err
	}
	return id, opsLog(ctx, tx, opsAct{KeyID: p.key.ID, Action: "yp.held", Kind: "yp_held", ObjectID: id, Ref: p.in.Ref, PlazaID: p.where.plazaID,
		Detail: map[string]any{"name": p.y.Name, "same": list, "job_id": p.jobID}})
}

// opsYpWrite writes the entry and its post: the platform's, out at once
// unless its category is looked at first (YY64).
func (a *App) opsYpWrite(ctx context.Context, tx pgx.Tx, p *opsYpPlan, now time.Time, by *AdminActor, out *OpsYpSaved) error {
	code, err := newYpCode(ctx, tx)
	if err != nil {
		return err
	}
	snap, _ := json.Marshal(p.snap(now))
	phonesJSON, _ := json.Marshal(p.phones)
	msgJSON, _ := json.Marshal(p.msgs)
	hours, _ := json.Marshal(p.y.Hours)
	tz := TimezoneOf(p.where.country, p.where.at[0], p.where.at[1])
	if err := tx.QueryRow(ctx, `INSERT INTO yp_entries (code, kind, category_id, extra_cats, name, tagline, intro,
			phones, phone_keys, messengers, website, place_mode, address, lat, lng, area, plaza_id,
			country_code, tz, hours, langs, price_note, ops_src)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'shop',$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22)
		RETURNING id`,
		code, p.y.Kind, p.cat.ID, p.extra, p.y.Name, p.y.Tagline, p.y.Intro, phonesJSON, phoneKeys(p.phones), msgJSON, p.y.Website,
		p.y.Address, p.where.at[0], p.where.at[1], p.where.area, p.where.plazaID, p.where.country, tz, hours, p.y.Langs, p.y.PriceNote, snap).
		Scan(&out.ID); err != nil {
		return err
	}
	status := "published"
	if p.held != "" {
		status = "pending"
	}
	var postID int64
	if err := tx.QueryRow(ctx, `INSERT INTO posts (author, body, lang, media, status, held, plaza_id, plaza, topic,
			tag_items, same_key, lat, lng, area, cards, yp_id)
		VALUES ('platform',$1,$2,'[]',$3,$4,$5,'','yp','[]','',$6,$7,left($8, 80),$9,$10) RETURNING id`,
		ypPostBody(p.y.Name, p.y.Tagline, p.y.PriceNote, p.y.Intro), p.y.Lang, status, p.held != "", p.where.plazaID, p.where.at[0], p.where.at[1],
		p.where.area, cardsBody([]CardRef{{K: "yp", ID: out.ID, N: code}}), out.ID).Scan(&postID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE yp_entries SET post_id=$2 WHERE id=$1`, out.ID, postID); err != nil {
		return err
	}
	if status == "pending" {
		// 黄页 › 待审核, as a category looked at first is for anyone (YY64)
		if _, err := openCase(ctx, tx, caseIn{Kind: "post", ID: postID, Source: "ops_check", Priority: 2, Words: p.chk.Hits}); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO ops_yp (entry_id, key_id, source_id, source_url, ref, job_id, plaza_id, category_id, day, by_admin)
		VALUES ($1, $2, $3, $4, $5, nullif($6, 0), $7, $8, $9::date, $10)`, out.ID, p.key.ID, p.src.ID, p.in.Source.URL, p.in.Ref, p.jobID,
		p.where.plazaID, p.cat.ID, opsDay(now), by != nil); err != nil {
		return err
	}
	if p.in.Ref != "" {
		if _, err := tx.Exec(ctx, `INSERT INTO ops_refs (key_id, kind, ref, object_id) VALUES ($1, 'yp', $2, $3)
			ON CONFLICT (key_id, kind, ref) DO NOTHING`, p.key.ID, p.in.Ref, out.ID); err != nil {
			return err
		}
	}
	out.Code, out.Status = code, "live"
	if status == "pending" {
		out.Status = "review"
	}
	act := opsAct{KeyID: p.key.ID, Action: "yp.create", Kind: "yp", ObjectID: out.ID, Ref: p.in.Ref, PlazaID: p.where.plazaID,
		Detail: map[string]any{"code": code, "name": p.y.Name, "status": out.Status, "source_id": p.src.ID, "job_id": p.jobID}}
	if by != nil {
		act.AdminID = by.ID
	}
	return opsLog(ctx, tx, act)
}

// opsCheckYp checks an item without writing it (validate_only): what its
// writing would refuse first, but the day's numbers, which change by then.
func (a *App) opsCheckYp(ctx context.Context, key *OpsKey, in OpsYpIn) error {
	p, err := a.opsYpPlan(ctx, key, in, 0)
	if err != nil {
		return err
	}
	list, err := ypSame(ctx, a.DB, 0, p.y.Name, phoneKeys(p.phones), &p.where.at, 0)
	if err != nil {
		return err
	}
	if len(list) > 0 {
		return errOpsYpSame(list, 0)
	}
	return nil
}

// opsYpState is an entry as the key reads it: review, live, folded,
// claimed (its owner keeps it now), store (one with a store's), removed (the
// platform took its page down), deleted.
func opsYpState(e *ypRow) string {
	switch {
	case e.MergedInto != 0:
		return "store"
	case e.Status == "deleted" || e.PostStatus == "deleted":
		return "deleted"
	case e.PostStatus == "removed":
		return "removed"
	case e.CustomerID != 0:
		return "claimed"
	}
	return e.state()
}

// OpsYpRow is an entry the key put in, as it reads it.
type OpsYpRow struct {
	ID       int64     `json:"id"`
	Code     string    `json:"code"`
	Name     string    `json:"name"`
	Category string    `json:"category"`
	PlazaID  int64     `json:"plaza_id"`
	State    string    `json:"state"`
	Verified bool      `json:"verified"`
	Ref      string    `json:"ref,omitempty"`
	JobID    int64     `json:"job_id,omitempty"`
	Flags    int       `json:"flags"`
	Src      OpsSrc    `json:"source"`
	At       time.Time `json:"created_at"`
	// CaseID: the look at it that waits, for the back office only
	CaseID int64 `json:"case_id,omitempty"`
}

// OpsYps lists what the key put in, newest first, 50 a page; state= one
// kind; before: the last one read, for the next page.
func (a *App) OpsYps(ctx context.Context, key *OpsKey, state string, before int64, offset int) ([]OpsYpRow, bool, error) {
	return a.opsYps(ctx, key.ID, 0, state, before, offset)
}

// AdminOpsYps lists what every key (or one) put in, for 冷启动.
func (a *App) AdminOpsYps(ctx context.Context, keyID int64, state string, before int64) ([]OpsYpRow, bool, error) {
	l, more, err := a.opsYps(ctx, keyID, 0, state, before, 0)
	if err != nil {
		return nil, false, err
	}
	at := map[int64]int{}
	for i, x := range l {
		if x.State == "review" {
			at[x.ID] = i
		}
	}
	err = rowsEach(ctx, a.DB, `SELECT p.yp_id, m.id FROM moderation_cases m JOIN posts p ON p.id = m.target_id
		WHERE m.target_kind = 'post' AND m.status = 'open' AND p.yp_id = ANY($1)`, []any{slices.Collect(maps.Keys(at))}, func(r pgx.Rows) error {
		var entry, id int64
		if err := r.Scan(&entry, &id); err != nil {
			return err
		}
		l[at[entry]].CaseID = id
		return nil
	})
	return l, more, err
}

// OpsYpOf is one entry the key put in, by its code.
func (a *App) OpsYpOf(ctx context.Context, key *OpsKey, code string) (*OpsYpRow, error) {
	if !ypCodeOK(code) {
		return nil, errOpsYpNotFound
	}
	var id int64
	err := a.DB.QueryRow(ctx, `SELECT e.id FROM yp_entries e JOIN ops_yp o ON o.entry_id = e.id WHERE e.code = $1 AND o.key_id = $2`,
		strings.ToUpper(code), key.ID).Scan(&id)
	if isNoRows(err) {
		return nil, errOpsYpNotFound
	}
	if err != nil {
		return nil, err
	}
	l, _, err := a.opsYps(ctx, key.ID, id, "", 0, 0)
	if err != nil {
		return nil, err
	}
	if len(l) == 0 {
		return nil, errOpsYpNotFound
	}
	return &l[0], nil
}

var opsYpStates = []string{"", "review", "live", "folded", "paused", "claimed", "store", "deleted", "removed"}

// opsYpBatch: so many entries are read at a time while a page of one state is looked for
const opsYpBatch = 500

func (a *App) opsYps(ctx context.Context, keyID, id int64, state string, before int64, offset int) ([]OpsYpRow, bool, error) {
	if !slices.Contains(opsYpStates, state) {
		return nil, false, OpenFieldError("state", "review, live, folded, claimed, store, removed or deleted")
	}
	if offset < 0 || offset > 100000 {
		return nil, false, OpenFieldError("offset", "0 or more")
	}
	where, args := `true`, []any{}
	if keyID != 0 {
		args = append(args, keyID)
		where += fmt.Sprintf(` AND o.key_id = $%d`, len(args))
	}
	if id != 0 {
		args = append(args, id)
		where += fmt.Sprintf(` AND e.id = $%d`, len(args))
	}
	_, cats, err := ypCategories(ctx, a.DB, true)
	if err != nil {
		return nil, false, err
	}
	type row struct {
		e     *ypRow
		ref   string
		job   int64
		flags int
	}
	// a page of all of them is read as a page; a state is read from the
	// entry, so one of a state goes through them so many at a time until it is
	// full (review bea0966 B54b-11: every entry was read for each page)
	read := func(before int64, limit, offset int) ([]row, error) {
		at := slices.Concat(args, []any{before, limit, offset})
		n := len(args)
		rs, err := a.DB.Query(ctx, `SELECT `+ypCols+`, o.ref, coalesce(o.job_id, 0),
				(SELECT count(*) FROM yp_flags f WHERE f.entry_id = e.id AND f.status = 'open')`+ypFrom+`
			JOIN ops_yp o ON o.entry_id = e.id WHERE `+where+fmt.Sprintf(` AND ($%d::bigint = 0 OR e.id < $%d) ORDER BY e.id DESC LIMIT $%d OFFSET $%d`,
			n+1, n+1, n+2, n+3), at...)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rs, func(r pgx.CollectableRow) (row, error) {
			var x row
			e, err := scanYpWith(r, &x.ref, &x.job, &x.flags)
			x.e = e
			return x, err
		})
	}
	out := []OpsYpRow{}
	skip, limit := offset, opsYpBatch
	if state == "" {
		skip, limit = 0, ypPageSize+1
	}
	for {
		list, err := read(before, limit, map[bool]int{true: offset, false: 0}[state == ""])
		if err != nil {
			return nil, false, err
		}
		for _, x := range list {
			before = x.e.ID
			st := opsYpState(x.e)
			if state != "" && st != state {
				continue
			}
			if skip > 0 {
				skip--
				continue
			}
			if len(out) == ypPageSize {
				return out, true, nil
			}
			r := OpsYpRow{ID: x.e.ID, Code: x.e.Code, Name: x.e.Name, PlazaID: x.e.PlazaID, State: st, Verified: x.e.Verified,
				Ref: x.ref, JobID: x.job, Flags: x.flags, At: x.e.CreatedAt}
			if c := cats[x.e.CategoryID]; c != nil {
				r.Category = c.Slug
			}
			if x.e.OpsSrc != nil {
				r.Src = *x.e.OpsSrc
			}
			out = append(out, r)
		}
		if len(list) < limit || state == "" {
			return out, false, nil
		}
	}
}

// OpsDeleteYp takes back an entry the key put in, while nobody claimed it:
// its page says it is gone, its post goes with it.
func (a *App) OpsDeleteYp(ctx context.Context, key *OpsKey, code string) error {
	if !ypCodeOK(code) {
		return errOpsYpNotFound
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		e, err := loadYp(ctx, tx, `e.code = $1 AND EXISTS (SELECT 1 FROM ops_yp o WHERE o.entry_id = e.id AND o.key_id = `+fmt.Sprint(key.ID)+`)`,
			strings.ToUpper(code), true)
		if errors.Is(err, errYpNotFound) {
			return errOpsYpNotFound
		}
		if err != nil {
			return err
		}
		if e.Status == "deleted" {
			return nil
		}
		if !e.opsKept() {
			return errOpsYpClaimed
		}
		if err := a.ypGone(ctx, tx, e, "平台已删除"); err != nil {
			return err
		}
		return opsLog(ctx, tx, opsAct{KeyID: key.ID, Action: "yp.delete", Kind: "yp", ObjectID: e.ID, PlazaID: e.PlazaID,
			Detail: map[string]any{"code": e.Code, "name": e.Name}})
	})
}

// ypGone takes an entry away with its post (as AdminDeleteYp does).
func (a *App) ypGone(ctx context.Context, tx pgx.Tx, e *ypRow, why string) error {
	if _, err := tx.Exec(ctx, `UPDATE yp_entries SET status='deleted', fold_why='', updated_at=now() WHERE id=$1`, e.ID); err != nil {
		return err
	}
	if e.PostID == 0 {
		return nil
	}
	tag, err := tx.Exec(ctx, `UPDATE posts SET status='deleted', gone_at=now() WHERE id=$1 AND status NOT IN ('deleted', 'removed')`, e.PostID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() > 0 {
		return a.contentGone(ctx, tx, "post", e.PostID, why)
	}
	return nil
}

// OpsYpCategory is a category as a key puts entries in it.
type OpsYpCategory struct {
	Slug   string            `json:"slug"`
	Parent string            `json:"parent"`
	Names  map[string]string `json:"names"`
	Kinds  []string          `json:"kinds"`
	// Mode: open, held (looked at first, 待审核); the platform's own and the
	// banned ones are not put in and not listed
	Mode string `json:"mode"`
}

// OpsYpCategories are the categories an entry may be put in.
func (a *App) OpsYpCategories(ctx context.Context) ([]OpsYpCategory, error) {
	_, cats, err := ypCategories(ctx, a.DB, true)
	if err != nil {
		return nil, err
	}
	out := []OpsYpCategory{}
	for _, c := range cats {
		if c.ParentID == 0 || c.Mode == "platform" || c.Mode == "banned" {
			continue
		}
		k := slices.DeleteFunc(slices.Clone(c.Kinds), func(s string) bool { return s == "person" })
		if len(k) == 0 {
			continue
		}
		r := OpsYpCategory{Slug: c.Slug, Names: c.Names, Kinds: k, Mode: c.Mode}
		if p := cats[c.ParentID]; p != nil {
			r.Parent = p.Slug
		}
		out = append(out, r)
	}
	slices.SortFunc(out, func(x, y OpsYpCategory) int { return strings.Compare(x.Parent+"/"+x.Slug, y.Parent+"/"+y.Slug) })
	return out, nil
}

// ---- 黄页 › 导入: the ones that may be there already (YY65) ----

// OpsYpHeld is one waiting for a person: what the key sent, the entries it may be.
type OpsYpHeld struct {
	ID        int64      `json:"id"`
	KeyID     int64      `json:"key_id"`
	KeyName   string     `json:"key_name"`
	JobID     int64      `json:"job_id,omitempty"`
	Ref       string     `json:"ref,omitempty"`
	Input     OpsYpIn    `json:"input"`
	Same      []YpSame   `json:"same"`
	Status    string     `json:"status"`
	Code      string     `json:"code,omitempty"`
	Note      string     `json:"note,omitempty"`
	By        string     `json:"decided_by,omitempty"`
	DecidedAt *time.Time `json:"decided_at,omitempty"`
	At        time.Time  `json:"created_at"`
}

// AdminOpsYpHeld lists 黄页 › 导入: pending first by default, 50 a page.
func (a *App) AdminOpsYpHeld(ctx context.Context, status string, offset int) ([]OpsYpHeld, bool, error) {
	if status == "" {
		status = "pending"
	}
	if !slices.Contains([]string{"pending", "merged", "created", "dropped"}, status) {
		return nil, false, ErrValidation("pending, merged, created or dropped")
	}
	if offset < 0 || offset > 100000 {
		return nil, false, ErrValidation("offset out of range")
	}
	out := []OpsYpHeld{}
	err := rowsEach(ctx, a.DB, `SELECT h.id, h.key_id, k.name, coalesce(h.job_id, 0), h.ref, h.input, h.same, h.status,
			coalesce(e.code, ''), h.note, coalesce(u.username, ''), h.decided_at, h.created_at
		FROM ops_yp_held h JOIN ops_keys k ON k.id = h.key_id LEFT JOIN yp_entries e ON e.id = h.entry_id
		LEFT JOIN users u ON u.id = h.decided_by
		WHERE h.status = $1 ORDER BY h.id DESC LIMIT $2 OFFSET $3`, []any{status, ypPageSize + 1, offset}, func(r pgx.Rows) error {
		var h OpsYpHeld
		var input, same []byte
		if err := r.Scan(&h.ID, &h.KeyID, &h.KeyName, &h.JobID, &h.Ref, &input, &same, &h.Status, &h.Code, &h.Note, &h.By, &h.DecidedAt, &h.At); err != nil {
			return err
		}
		_ = json.Unmarshal(input, &h.Input)
		_ = json.Unmarshal(same, &h.Same)
		if h.Same == nil {
			h.Same = []YpSame{}
		}
		out = append(out, h)
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	more := len(out) > ypPageSize
	if more {
		out = out[:ypPageSize]
	}
	return out, more, nil
}

// heldFor is one waiting, locked for a decision.
func heldFor(ctx context.Context, tx pgx.Tx, id int64) (int64, OpsYpIn, error) {
	var keyID int64
	var status string
	var input []byte
	var in OpsYpIn
	err := tx.QueryRow(ctx, `SELECT key_id, status, input FROM ops_yp_held WHERE id = $1 FOR UPDATE`, id).Scan(&keyID, &status, &input)
	if isNoRows(err) {
		return 0, in, errOpsYpHeld
	}
	if err != nil {
		return 0, in, err
	}
	if status != "pending" {
		return 0, in, errOpsYpDecided
	}
	_ = json.Unmarshal(input, &in)
	return keyID, in, nil
}

func cleanHeldNote(note string) (string, error) {
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > 200 {
		return "", ErrValidation("a note is 200 characters at most")
	}
	return note, nil
}

// YpMerged is what a merge filled in of the entry.
type YpMerged struct {
	Code   string   `json:"code"`
	Filled []string `json:"filled"`
}

// AdminOpsYpMerge merges one waiting into the entry it is (code): what the
// entry lacks is filled in from it, nothing it has is changed; never one
// its owner keeps.
func (a *App) AdminOpsYpMerge(ctx context.Context, actor AdminActor, id int64, code, note string) (*YpMerged, error) {
	note, err := cleanHeldNote(note)
	if err != nil {
		return nil, err
	}
	if !ypCodeOK(code) {
		return nil, errYpNotFound
	}
	yr, err := a.ypRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &YpMerged{Code: strings.ToUpper(code), Filled: []string{}}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		keyID, in, err := heldFor(ctx, tx, id)
		if err != nil {
			return err
		}
		e, err := loadYp(ctx, tx, `e.code = $1`, out.Code, true)
		if err != nil {
			return err
		}
		if e.Status == "deleted" {
			return errYpNotFound
		}
		if e.CustomerID != 0 || e.BranchID != 0 {
			return errOpsYpKept
		}
		y := in.yp()
		set, args := []string{}, []any{e.ID}
		fill := func(field, col string, v any) {
			args = append(args, v)
			set = append(set, fmt.Sprintf("%s = $%d", col, len(args)))
			out.Filled = append(out.Filled, field)
		}
		if e.Tagline == "" && strings.TrimSpace(y.Tagline) != "" {
			fill("tagline", "tagline", clipRunes(strings.Join(strings.Fields(y.Tagline), " "), ypTaglineMax))
		}
		if e.Intro == "" && strings.TrimSpace(y.Intro) != "" {
			fill("intro", "intro", clipRunes(strings.TrimSpace(y.Intro), ypIntroMax))
		}
		if e.PriceNote == "" && strings.TrimSpace(y.PriceNote) != "" {
			fill("price_note", "price_note", clipRunes(strings.TrimSpace(y.PriceNote), ypPriceMax))
		}
		if e.Website == "" && ypWebsiteOK(strings.TrimSpace(y.Website)) == nil && strings.TrimSpace(y.Website) != "" {
			fill("website", "website", strings.TrimSpace(y.Website))
		}
		if (e.Hours.Mode == "" || e.Hours.Mode == "none") && y.Hours.clean() == nil && y.Hours.Mode != "none" {
			b, _ := json.Marshal(y.Hours)
			fill("hours", "hours", b)
		}
		if len(e.Langs) == 0 {
			if l, err := ypCleanLangs(y.Langs); err == nil && len(l) > 0 {
				fill("langs", "langs", l)
			}
		}
		if m, err := ypCleanMessengers(y.Messengers); err == nil {
			if m, err = ypMessengersOf(m, e.Country); err == nil {
				msgs := maps.Clone(e.Messengers)
				added := false
				for k, v := range m {
					if msgs[k] == "" {
						msgs[k], added = v, true
					}
				}
				if added {
					b, _ := json.Marshal(msgs)
					fill("messengers", "messengers", b)
				}
			}
		}
		if len(e.Phones) < ypPhonesMax && len(y.Phones) > 0 {
			got, err := opsYpNumbers(ctx, tx, yr, y.Phones, e.Country, e.ID)
			if err != nil {
				return err
			}
			phones := slices.Clone(e.Phones)
			for _, p := range got {
				if len(phones) < ypPhonesMax && !slices.ContainsFunc(phones, func(x ypPhone) bool { return x.N == p.N }) {
					phones = append(phones, p)
				}
			}
			if len(phones) > len(e.Phones) {
				b, _ := json.Marshal(phones)
				fill("phones", "phones", b)
				args = append(args, phoneKeys(phones))
				set = append(set, fmt.Sprintf("phone_keys = $%d", len(args)))
			}
		}
		if len(set) > 0 {
			if _, err := tx.Exec(ctx, `UPDATE yp_entries SET `+strings.Join(set, ", ")+`, updated_at = now() WHERE id = $1`, args...); err != nil {
				return err
			}
			if slices.ContainsFunc(out.Filled, func(f string) bool { return f == "tagline" || f == "intro" || f == "price_note" }) && e.PostID != 0 {
				var tagline, intro, price string
				if err := tx.QueryRow(ctx, `SELECT tagline, intro, price_note FROM yp_entries WHERE id = $1`, e.ID).Scan(&tagline, &intro, &price); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE posts SET body = $2, tr = '{}', edited_at = now() WHERE id = $1`, e.PostID,
					ypPostBody(e.Name, tagline, price, intro)); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE ops_yp_held SET status = 'merged', entry_id = $2, note = $3, decided_by = $4, decided_at = now() WHERE id = $1`,
			id, e.ID, note, actor.ID); err != nil {
			return err
		}
		if in.Ref != "" {
			// sent again under its ref, it is this entry (YY8)
			if _, err := tx.Exec(ctx, `INSERT INTO ops_refs (key_id, kind, ref, object_id) VALUES ($1, 'yp', $2, $3)
				ON CONFLICT (key_id, kind, ref) DO NOTHING`, keyID, in.Ref, e.ID); err != nil {
				return err
			}
		}
		if err := opsLog(ctx, tx, opsAct{KeyID: keyID, AdminID: actor.ID, Action: "yp.merge", Kind: "yp", ObjectID: e.ID, Ref: in.Ref, PlazaID: e.PlazaID,
			Detail: map[string]any{"held_id": id, "code": e.Code, "filled": out.Filled}}); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "yp.import_merge", "yp_entry", e.ID, map[string]any{"held_id": id, "filled": out.Filled, "note": note})
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// AdminOpsYpCreate lets one waiting in as not the same: put in as the key
// would have, checked again but for the same one and the day's numbers.
func (a *App) AdminOpsYpCreate(ctx context.Context, actor AdminActor, id int64, note string) (*OpsYpSaved, error) {
	note, err := cleanHeldNote(note)
	if err != nil {
		return nil, err
	}
	var keyID int64
	var in OpsYpIn
	if err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		keyID, in, err = heldFor(ctx, tx, id)
		return err
	}); err != nil {
		return nil, err
	}
	key, err := opsKeyByID(ctx, a.DB, keyID)
	if err != nil {
		return nil, err
	}
	p, err := a.opsYpPlan(ctx, key, in, 0)
	if err != nil {
		return nil, err
	}
	saved := &OpsYpSaved{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockOpsYp(ctx, tx); err != nil {
			return err
		}
		// it waits still, as it was when it was checked: written and decided
		// in one go (review bea0966 B54b-2: two pressed at once wrote it twice)
		_, now, err := heldFor(ctx, tx, id)
		if err != nil {
			return err
		}
		if !jsonSame(now, in) {
			return Err(http.StatusConflict, "HELD_CHANGED", "the key sent it again meanwhile: look at it once more")
		}
		if err := a.opsYpWrite(ctx, tx, p, time.Now(), &actor, saved); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE ops_yp_held SET status = 'created', entry_id = $2, note = $3, decided_by = $4, decided_at = now() WHERE id = $1`,
			id, saved.ID, note, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "yp.import_create", "yp_entry", saved.ID, map[string]any{"held_id": id, "code": saved.Code, "note": note})
	})
	if err != nil {
		return nil, err
	}
	return saved, nil
}

// AdminOpsYpDrop drops one waiting: not put in.
func (a *App) AdminOpsYpDrop(ctx context.Context, actor AdminActor, id int64, note string) error {
	note, err := cleanHeldNote(note)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		keyID, in, err := heldFor(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE ops_yp_held SET status = 'dropped', note = $2, decided_by = $3, decided_at = now() WHERE id = $1`,
			id, note, actor.ID); err != nil {
			return err
		}
		if err := opsLog(ctx, tx, opsAct{KeyID: keyID, AdminID: actor.ID, Action: "yp.drop", Kind: "yp_held", ObjectID: id, Ref: in.Ref,
			Detail: map[string]any{"name": in.Name}}); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "yp.import_drop", "ops_yp_held", id, map[string]any{"name": in.Name, "note": note})
	})
}

// rollOpsYp: the ones a source's licence put in are folded once it ended
// (YY94), unless their owners claimed them; those decided in 黄页 › 导入
// go after 90 days.
func rollOpsYp(ctx context.Context, q Querier) (int, error) {
	tag, err := q.Exec(ctx, `UPDATE yp_entries e SET status = 'folded', fold_why = 'platform', updated_at = now()
		FROM ops_yp o JOIN ops_sources s ON s.id = o.source_id
		WHERE o.entry_id = e.id AND s.expires_on < (now() AT TIME ZONE '`+opsZone+`')::date AND e.status = 'live'
			AND e.customer_id IS NULL AND e.branch_id IS NULL`)
	if err != nil {
		return 0, err
	}
	if _, err := q.Exec(ctx, `DELETE FROM ops_yp_held WHERE status <> 'pending' AND decided_at < now() - make_interval(days => $1)`, opsYpHeldDays); err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}
