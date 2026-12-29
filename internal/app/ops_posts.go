package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Posts written as an account of the platform (docs/OPS_API_DESIGN.md §8,
// YY34–YY48): one goes through the customer's writing (CreateCustomerPost)
// with what it carries (opsPostHook): the community's checks as anyone's
// (YY23), where it is from under its words (YY36), the same thing not put
// in twice (YY42), so many a day for an account and a city (YY39, YY99),
// and a person's look first at the key's first ones of the day
// (运营内容抽查, YY23). It is in the middle of its city (YY48). Batches,
// pictures and videos follow in the second half (§23).

// The kinds of a post (YY99): information (news, rates, the directory,
// reminders) or the rest.
const (
	opsKindInfo = "info"
	opsKindLife = "life"
)

// opsPublishMax: a post is put off by at most so long (YY35)
const opsPublishMax = 30 * 24 * time.Hour

// opsSeenDays: what was put in is compared with what came in so long before (YY42, YY93)
const opsSeenDays = 365

var opsLoc = sync.OnceValue(func() *time.Location {
	if l, err := time.LoadLocation(opsZone); err == nil {
		return l
	}
	return time.FixedZone(opsZone, 8*3600)
})

// opsDay is the platform's day a time is on.
func opsDay(t time.Time) string { return t.In(opsLoc()).Format("2006-01-02") }

var (
	errOpsInfoOnly = ErrD(http.StatusConflict, "OPS_INFO_ONLY", "this city has enough of its own: the platform's accounts write information only here",
		map[string]any{"field": "kind"})
	errOpsPostNotFound = Err(http.StatusNotFound, "POST_NOT_FOUND", "no such post of the key's accounts")
)

func errOpsDuplicate(by, kind string, id int64) *Error {
	return ErrD(http.StatusConflict, "DUPLICATE", "this was put in before", map[string]any{"by": by, "kind": kind, "id": id})
}

// OpsSrc is where a post of an account is from, as its page says it (YY36):
// the source's credit, its date, the address, who wrote it, and whether a
// model helped (YY46).
type OpsSrc struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Date string `json:"date,omitempty"`
	URL  string `json:"url,omitempty"`
	By   string `json:"by,omitempty"`
	AI   bool   `json:"ai,omitempty"`
	// NotAd: it carries a store's or an entry's card, and its page says
	// 平台整理的信息，不是广告 (YY38)
	NotAd bool `json:"not_ad,omitempty"`
}

// OpsSourceRef is a post's source (YY90): one registered, the address of
// what it took, who wrote that and when.
type OpsSourceRef struct {
	ID   int64  `json:"id"`
	URL  string `json:"url"`
	By   string `json:"by"`
	Date string `json:"date"`
}

// OpsCard is the card a post carries (YY35, YY38): a news of the
// platform's (news, id), an entry of the directory (yp, id), a store
// (store, id the store, brand one of its brands, 0 its main one) or a pair
// of the rates page (fx, pair "CNY-PHP").
type OpsCard struct {
	Kind  string `json:"kind"`
	ID    int64  `json:"id"`
	Brand int64  `json:"brand,omitempty"`
	Pair  string `json:"pair,omitempty"`
}

// opsCardKinds are the cards a post of an account carries.
var opsCardKinds = []string{"news", "yp", "store", "fx"}

// opsCardDays: a store or an entry is in one post of the accounts in so
// many days (YY38)
const opsCardDays = 30

// opsPairRe is a pair of the rates page.
var opsPairRe = regexp.MustCompile(`^([A-Z]{3})-([A-Z]{3})$`)

func (c OpsCard) ref() CardRef {
	switch c.Kind {
	case "store":
		return CardRef{K: "store", ID: c.ID, B: c.Brand}
	case "fx":
		m := opsPairRe.FindStringSubmatch(c.Pair)
		return CardRef{K: "fx", ID: ratePairID(m[1], m[2])}
	}
	return CardRef{K: c.Kind, ID: c.ID}
}

// OpsPostIn is a post written as an account (YY35).
type OpsPostIn struct {
	As     int64        `json:"as"`
	Plaza  int64        `json:"plaza"`
	Body   string       `json:"body"`
	Lang   string       `json:"lang"`
	Topic  string       `json:"topic"`
	Cards  []OpsCard    `json:"cards"`
	Source OpsSourceRef `json:"source"`
	AI     bool         `json:"ai"`
	// Kind: info or life (YY99); one with a news is information
	Kind      string     `json:"kind"`
	Ref       string     `json:"ref"`
	PublishAt *time.Time `json:"publish_at"`
	Anyway    bool       `json:"anyway"`
	// Media: up to 9 pictures, or one video (YY35, YY43, YY44; ops_media.go)
	Media []OpsMediaIn `json:"media"`
}

// opsTopics: an account's post is under 全部, or 新店; never 晒单, 求推荐 or 优惠 (YY37, YY96)
var opsTopics = []string{"", "new"}

func (in *OpsPostIn) clean(now time.Time) error {
	in.Topic = strings.TrimSpace(in.Topic)
	if !slices.Contains(opsTopics, in.Topic) {
		return OpenFieldError("topic", "empty, or new")
	}
	if in.Source.ID <= 0 {
		return OpenFieldError("source.id", "the number of a source registered in the back office (YY90)")
	}
	in.Source.URL = strings.TrimSpace(in.Source.URL)
	if in.Source.URL != "" {
		if _, err := opsNormURL(in.Source.URL); err != nil || len(in.Source.URL) > 500 {
			return OpenFieldError("source.url", "an address on the web")
		}
	}
	in.Source.By = strings.Join(strings.Fields(in.Source.By), " ")
	if utf8.RuneCountInString(in.Source.By) > 60 {
		return OpenFieldError("source.by", "at most 60 characters")
	}
	in.Source.Date = strings.TrimSpace(in.Source.Date)
	if in.Source.Date != "" {
		d, err := time.Parse("2006-01-02", in.Source.Date)
		if err != nil || d.After(now.Add(48*time.Hour)) {
			return OpenFieldError("source.date", "a day, like 2026-12-20, not to come")
		}
	}
	if len(in.Cards) > 1 {
		return OpenFieldError("cards", "one card a post")
	}
	for i := range in.Cards {
		c := &in.Cards[i]
		c.Kind = strings.TrimSpace(c.Kind)
		c.Pair = strings.ToUpper(strings.TrimSpace(c.Pair))
		switch c.Kind {
		case "news", "yp", "store":
			if c.ID <= 0 || c.Brand < 0 || c.Kind != "store" && c.Brand != 0 {
				return OpenFieldError("cards[0].id", "the number of the news, the entry or the store")
			}
			c.Pair = ""
		case "fx":
			if m := opsPairRe.FindStringSubmatch(c.Pair); m == nil || m[1] == m[2] {
				return OpenFieldError("cards[0].pair", `two currencies of the rates page, like "CNY-PHP"`)
			}
			c.ID, c.Brand = 0, 0
		default:
			return OpenFieldError("cards[0].kind", "news, yp, store or fx")
		}
		// a card is information (YY99)
		if in.Kind == "" {
			in.Kind = opsKindInfo
		}
	}
	if in.Kind == "" {
		in.Kind = opsKindLife
	}
	if in.Kind != opsKindInfo && in.Kind != opsKindLife {
		return OpenFieldError("kind", "info or life")
	}
	if err := in.cleanMedia(); err != nil {
		return err
	}
	in.Ref = strings.TrimSpace(in.Ref)
	if utf8.RuneCountInString(in.Ref) > 100 {
		return OpenFieldError("ref", "at most 100 characters")
	}
	if in.PublishAt != nil {
		switch {
		case !in.PublishAt.After(now.Add(time.Minute)):
			in.PublishAt = nil
		case in.PublishAt.After(now.Add(opsPublishMax)):
			return OpenFieldError("publish_at", "within 30 days")
		}
	}
	return nil
}

// opsNormURL is an address as compared for "the same again" (YY42): without
// its scheme, www., fragment, trailing slash and the trackers' parameters.
func opsNormURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", err
	}
	if u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" {
		return "", url.InvalidHostError(raw)
	}
	q := u.Query()
	for k := range q {
		if l := strings.ToLower(k); strings.HasPrefix(l, "utm_") || l == "fbclid" || l == "gclid" || l == "spm" {
			q.Del(k)
		}
	}
	s := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") + strings.TrimSuffix(u.EscapedPath(), "/")
	if e := q.Encode(); e != "" {
		s += "?" + e
	}
	return s, nil
}

// opsCityCap is how many posts the accounts may write in a city on a day,
// and whether information only (YY99).
type opsCityCap struct {
	RealAvg  float64 `json:"real_avg"`
	Cap      int     `json:"cap"`
	InfoOnly bool    `json:"info_only"`
}

// cityCap reads it from the real posts a day of the 7 days before: the
// city's number while they are fewer than CapFrom, then CapShare per cent
// of them and never more; information only from CapInfo.
func (r OpsRules) cityCap(avg float64) opsCityCap {
	c := opsCityCap{RealAvg: avg, Cap: r.CityPostDay, InfoOnly: avg >= float64(r.CapInfo)}
	if avg >= float64(r.CapFrom) {
		c.Cap = min(c.Cap, int(math.Floor(avg*float64(r.CapShare)/100)))
	}
	return c
}

// opsRealSQL is how many real posts a day a city ($1) had in the 7 days
// before a day ($2): its customers' and its stores', never the accounts'.
const opsRealSQL = `round(count(*) / 7.0, 1) FROM posts p
	WHERE p.plaza_id = $1 AND p.plaza = 'in' AND p.ops_src IS NULL AND p.status IN ('published', 'folded')
		AND p.publish_at >= ($2::date - 7)::timestamp AT TIME ZONE '` + opsZone + `'
		AND p.publish_at < $2::date::timestamp AT TIME ZONE '` + opsZone + `'
		AND `

// opsCapOf is a city's numbers on a day, worked out the first time asked
// and kept; a day to come goes by the 7 days before today, and is kept by
// nobody: its own 7 days have not been yet (review bea0966 B54a-4: a post
// put off ten days had that day's number written as 0 for good).
func opsCapOf(ctx context.Context, q Querier, rules OpsRules, plazaID int64, day string) (opsCityCap, error) {
	var avg float64
	if today := opsDay(time.Now()); day > today {
		if err := q.QueryRow(ctx, `SELECT `+opsRealSQL+opsOut("p.customer_id"), plazaID, today).Scan(&avg); err != nil {
			return opsCityCap{}, err
		}
		return rules.cityCap(avg), nil
	}
	err := q.QueryRow(ctx, `SELECT real_avg FROM ops_caps WHERE plaza_id=$1 AND day=$2::date`, plazaID, day).Scan(&avg)
	if isNoRows(err) {
		err = q.QueryRow(ctx, `INSERT INTO ops_caps (plaza_id, day, real_avg)
			SELECT $1, $2::date, `+opsRealSQL+opsOut("p.customer_id")+`
			ON CONFLICT (plaza_id, day) DO UPDATE SET real_avg = ops_caps.real_avg RETURNING real_avg`, plazaID, day).Scan(&avg)
	}
	if err != nil {
		return opsCityCap{}, err
	}
	return rules.cityCap(avg), nil
}

// opsPostHook is what a post of an account carries through the customer's
// writing.
type opsPostHook struct {
	key     *OpsKey
	rules   OpsRules
	account *OpsAccount
	src     *OpsSource
	in      OpsPostIn
	plazaID int64
	day     string
	url     string
	// jobID: the batch that writes it
	jobID int64
	// photos: its pictures, compared with the plaza's of the year (YY42)
	photos []string
	// check: why a person looks at it before it is out (YY23), worked out in room
	check string
}

// room is what the key and the city still take today, asked with the
// writer locked and the city's posts one at a time: so many an account, so
// many a city and information only in a busy one; the same not twice; and
// the key's first ones of the day looked at.
func (h *opsPostHook) room(ctx context.Context, tx pgx.Tx, body string) error {
	if err := lockOpsCity(ctx, tx, h.plazaID); err != nil {
		return err
	}
	return h.fits(ctx, tx, body)
}

func lockOpsCity(ctx context.Context, tx pgx.Tx, plazaID int64) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('ops_city_posts'), $1::int)`, plazaID)
	return err
}

// fits is what room asks, nothing locked: asked first of a post whose
// pictures are fetched, so that one the day has no room for fetches none
// (review bea0966 B54a-19).
func (h *opsPostHook) fits(ctx context.Context, q Querier, body string) error {
	var mine, city, keyDay, ofJob int
	if err := q.QueryRow(ctx, `SELECT count(*) FILTER (WHERE account_id = $1), count(*) FILTER (WHERE plaza_id = $2),
			count(*) FILTER (WHERE key_id = $3 AND job_id IS NULL),
			(SELECT count(*) FROM ops_posts WHERE job_id = $5)
		FROM ops_posts WHERE day = $4::date AND (account_id = $1 OR plaza_id = $2 OR key_id = $3)`,
		h.account.ID, h.plazaID, h.key.ID, h.day, h.jobID).Scan(&mine, &city, &keyDay, &ofJob); err != nil {
		return err
	}
	if mine >= h.rules.PostDay {
		return errOpsLimit("account_post_day", h.rules.PostDay)
	}
	c, err := opsCapOf(ctx, q, h.rules, h.plazaID, h.day)
	if err != nil {
		return err
	}
	if city >= c.Cap {
		return errOpsLimit("city_post_day", c.Cap)
	}
	if c.InfoOnly && h.in.Kind != opsKindInfo {
		return errOpsInfoOnly
	}
	if err := opsSeen(ctx, q, h.url, sameKey(body, postSameLeast), 0); err != nil {
		return err
	}
	if err := opsSamePhoto(ctx, q, h.photos); err != nil {
		return err
	}
	for _, c := range h.in.Cards {
		if err := opsCardOK(ctx, q, c, h.plazaID); err != nil {
			return err
		}
	}
	h.check = ""
	// a batch's first ones and one in so many after; a key's first single ones of the day
	switch {
	case h.jobID != 0 && ofJob < h.rules.CheckFirst:
		h.check = "first"
	case h.jobID != 0 && h.rules.CheckShare > 0 && rand.IntN(100) < h.rules.CheckShare:
		h.check = "random"
	case h.jobID == 0 && keyDay < h.rules.CheckDay:
		h.check = "day"
	}
	return nil
}

// opsSeen refuses what was put in within the year (YY42): the same
// address, or the same words anyone wrote in the plaza.
func opsSeen(ctx context.Context, q Querier, link, key string, except int64) error {
	if link != "" {
		var kind string
		var id int64
		err := q.QueryRow(ctx, `SELECT object_kind, object_id FROM ops_prints WHERE kind = 'url' AND print = $1
			AND at > now() - make_interval(days => $2) AND NOT (object_kind = 'post' AND object_id = $3) ORDER BY at DESC LIMIT 1`,
			link, opsSeenDays, except).Scan(&kind, &id)
		if err == nil {
			return errOpsDuplicate("url", kind, id)
		}
		if !isNoRows(err) {
			return err
		}
	}
	if link != "" {
		// a news out within the year that took it, an entry put in from it (YY42)
		var kind string
		var id int64
		err := q.QueryRow(ctx, `SELECT 'news', n.id FROM news_articles n WHERE n.status = 'published'
				AND n.published_at > now() - make_interval(days => $2)
				AND (`+opsURLSQL("n.link_url")+` = $1
					OR EXISTS (SELECT 1 FROM jsonb_array_elements(n.sources) s WHERE `+opsURLSQL("s->>'url'")+` = $1))
			UNION ALL
			SELECT 'yp', e.id FROM yp_entries e WHERE e.ops_src IS NOT NULL AND e.status <> 'deleted' AND `+opsURLSQL("e.ops_src->>'url'")+` = $1
			LIMIT 1`, strings.ToLower(link), opsSeenDays).Scan(&kind, &id)
		if err == nil {
			return errOpsDuplicate("url", kind, id)
		}
		if !isNoRows(err) {
			return err
		}
	}
	if key != "" {
		var id int64
		err := q.QueryRow(ctx, `SELECT id FROM posts WHERE same_key = $1 AND created_at > now() - make_interval(days => $2)
			AND status NOT IN ('deleted', 'removed') AND id <> $3 ORDER BY id DESC LIMIT 1`, key, opsSeenDays, except).Scan(&id)
		if err == nil {
			return errOpsDuplicate("text", "post", id)
		}
		if !isNoRows(err) {
			return err
		}
	}
	return nil
}

// opsURLSQL is an address kept as written, told as opsNormURL tells one
// (lower case): without http(s)://, www., what follows #, the / before the
// query or at the end. An address whose query is written another way, or
// carries utm_, is not found: a miss, never a wrong match.
func opsURLSQL(col string) string {
	return `regexp_replace(regexp_replace(regexp_replace(lower(btrim(coalesce(` + col + `, ''))), '^https?://(www\.)?', ''), '#.*$', ''), '/+(\?|$)', '\1')`
}

// opsCardOK is the card of a post of an account: an entry that is out, a
// store the mall lists, a pair of currencies the rates page shows; a store
// or an entry in no other post of the accounts within 30 days (YY38).
// A news's card is checked as a customer's.
func opsCardOK(ctx context.Context, q Querier, c OpsCard, plazaID int64) error {
	var ok bool
	var err error
	switch c.Kind {
	case "news":
		return nil
	case "yp":
		err = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM yp_entries WHERE id = $1 AND status = 'live')`, c.ID).Scan(&ok)
	case "store":
		err = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM branches b JOIN merchants m ON m.id = b.merchant_id
			JOIN brands br ON br.branch_id = b.id AND (br.id = $2 OR $2 = 0 AND br.is_main)
			WHERE b.id = $1 AND `+mallListedSQL+`)`, c.ID, c.Brand).Scan(&ok)
	case "fx":
		m := opsPairRe.FindStringSubmatch(c.Pair)
		var n int
		err = q.QueryRow(ctx, `SELECT count(*) FROM fx_currencies WHERE code IN ($1, $2) AND shown`, m[1], m[2]).Scan(&n)
		ok = n == 2
		if err == nil && !ok {
			return OpenFieldError("cards[0].pair", "two currencies the rates page shows")
		}
		return err
	}
	if err != nil {
		return err
	}
	if !ok {
		return OpenFieldError("cards[0].id", "an entry of the directory that is out, or a store the mall lists")
	}
	var post int64
	err = q.QueryRow(ctx, `SELECT p.id FROM ops_posts o JOIN posts p ON p.id = o.post_id
		WHERE p.cards @> $1::jsonb AND p.created_at > now() - make_interval(days => $2) AND p.status NOT IN ('deleted', 'removed')
		ORDER BY p.id DESC LIMIT 1`, fmt.Sprintf(`[{"k": %q, "id": %d}]`, c.Kind, c.ID), opsCardDays).Scan(&post)
	if err == nil {
		return ErrD(http.StatusConflict, "CARD_SEEN", fmt.Sprintf("this %s was in a post of the accounts within %d days", c.Kind, opsCardDays),
			map[string]any{"kind": c.Kind, "id": c.ID, "post_id": post})
	}
	if !isNoRows(err) {
		return err
	}
	return nil
}

// snap is the post's source as its page says it.
func (h *opsPostHook) snap() OpsSrc {
	s := OpsSrc{Name: h.src.shown(), Kind: h.src.Kind, Date: h.in.Source.Date, By: h.in.Source.By, AI: h.in.AI}
	if h.src.Kind != "own" {
		s.URL = h.in.Source.URL
	}
	for _, c := range h.in.Cards {
		s.NotAd = s.NotAd || c.Kind == "store" || c.Kind == "yp"
	}
	return s
}

// saved is what follows the post's being written in the same transaction:
// where it is from, the key's record of it, its fingerprint, its ref.
func (h *opsPostHook) saved(ctx context.Context, tx pgx.Tx, postID int64, status string) error {
	snap, _ := json.Marshal(h.snap())
	if _, err := tx.Exec(ctx, `UPDATE posts SET ops_src = $2, publish_at = coalesce($3, publish_at) WHERE id = $1`,
		postID, snap, h.in.PublishAt); err != nil {
		return err
	}
	// a news's card is the customer's writing's; the others the account's
	for _, c := range h.in.Cards {
		if c.Kind != "news" {
			if _, err := tx.Exec(ctx, `UPDATE posts SET cards = $2 WHERE id = $1`, postID, cardsBody([]CardRef{c.ref()})); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO ops_posts (post_id, key_id, account_id, plaza_id, source_id, source_url, ai, kind, ref, day, check_why, job_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::date, $11, nullif($12, 0))`, postID, h.key.ID, h.account.ID, h.plazaID, h.src.ID, h.in.Source.URL,
		h.in.AI, h.in.Kind, h.in.Ref, h.day, h.check, h.jobID); err != nil {
		return err
	}
	if h.url != "" {
		if _, err := tx.Exec(ctx, `INSERT INTO ops_prints (kind, print, object_kind, object_id) VALUES ('url', $1, 'post', $2)`, h.url, postID); err != nil {
			return err
		}
	}
	if h.in.Ref != "" {
		// one whose post is gone for good (the bin emptied) is written anew
		if _, err := tx.Exec(ctx, `DELETE FROM ops_refs r WHERE r.key_id = $1 AND r.kind = 'post' AND r.ref = $2
				AND NOT EXISTS (SELECT 1 FROM posts p WHERE p.id = r.object_id)`, h.key.ID, h.in.Ref); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ops_refs (key_id, kind, ref, object_id) VALUES ($1, 'post', $2, $3)`, h.key.ID, h.in.Ref, postID); err != nil {
			return err
		}
	}
	return opsLog(ctx, tx, opsAct{KeyID: h.key.ID, AccountID: h.account.ID, Action: "post.create", Kind: "post", ObjectID: postID,
		Ref: h.in.Ref, PlazaID: h.plazaID, Detail: map[string]any{"status": status, "source_id": h.src.ID, "kind": h.in.Kind,
			"check": h.check, "publish_at": h.in.PublishAt, "job_id": h.jobID}})
}

// opsPutOff moves a post that waited past its day (its account was paused,
// or the platform's switch was off: PublishDuePosts) to the day it goes out
// on, for that day's numbers (YY39): today when the account's and the
// city's have room, else the first day after that has, at the same time.
// It answers whether it is put off.
func opsPutOff(ctx context.Context, tx pgx.Tx, rules OpsRules, postID int64) (bool, error) {
	var account, plaza int64
	var was, status string
	err := tx.QueryRow(ctx, `SELECT o.account_id, coalesce(o.plaza_id, 0), to_char(o.day, 'YYYY-MM-DD'), p.status
		FROM ops_posts o JOIN posts p ON p.id = o.post_id WHERE o.post_id = $1`, postID).Scan(&account, &plaza, &was, &status)
	if isNoRows(err) {
		return false, nil
	}
	now := time.Now()
	if err != nil || was >= opsDay(now) {
		return false, err
	}
	if err := lockOpsCity(ctx, tx, plaza); err != nil {
		return false, err
	}
	day := opsDay(now)
	// a video just made does not wait again
	for i := 0; status == "scheduled" && i < 30; i++ {
		d := opsDay(now.AddDate(0, 0, i))
		var mine, city int
		if err := tx.QueryRow(ctx, `SELECT count(*) FILTER (WHERE account_id = $1), count(*) FILTER (WHERE plaza_id = $2)
			FROM ops_posts WHERE day = $3::date AND (account_id = $1 OR plaza_id = $2)`, account, plaza, d).Scan(&mine, &city); err != nil {
			return false, err
		}
		c, err := opsCapOf(ctx, tx, rules, plaza, d)
		if err != nil {
			return false, err
		}
		if mine < rules.PostDay && city < c.Cap {
			day = d
			break
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE ops_posts SET day = $2::date WHERE post_id = $1`, postID, day); err != nil {
		return false, err
	}
	if day == opsDay(now) {
		return false, nil
	}
	_, err = tx.Exec(ctx, `UPDATE posts SET publish_at = publish_at + make_interval(days => $2::date - $3::date) WHERE id = $1`, postID, day, was)
	return true, err
}

// opsHeldFor says why a person looks at a post of an account before it is
// out (YY23), when it is one picked for that.
func opsHeldFor(ctx context.Context, q Querier, postID int64) (string, error) {
	var why string
	err := q.QueryRow(ctx, `SELECT check_why FROM ops_posts WHERE post_id = $1`, postID).Scan(&why)
	if isNoRows(err) {
		return "", nil
	}
	return why, err
}

// OpsPostSaved is a post just written as an account: where it stands, and
// Existing when its ref had been written before.
type OpsPostSaved struct {
	ID       int64  `json:"id"`
	Status   string `json:"status"`
	Check    bool   `json:"check,omitempty"`
	Existing bool   `json:"existing,omitempty"`
}

// OpsCreatePost writes a post as an account of the platform.
func (a *App) OpsCreatePost(ctx context.Context, key *OpsKey, in OpsPostIn) (*OpsPostSaved, error) {
	return a.opsCreatePost(ctx, key, in, 0)
}

// opsPostPlan is a post checked before it is written: the account, the
// source, the hook that carries it.
func (a *App) opsPostPlan(ctx context.Context, key *OpsKey, in *OpsPostIn, jobID int64) (*opsPostHook, *OpsPostSaved, error) {
	now := time.Now()
	if err := in.clean(now); err != nil {
		return nil, nil, err
	}
	o, rules, err := a.opsWriter(ctx, a.DB, key, in.As)
	if err != nil {
		return nil, nil, err
	}
	if was, err := a.opsPostRef(ctx, key, in.Ref); err != nil || was != nil {
		return nil, was, err
	}
	if in.Plaza == 0 {
		in.Plaza = o.PlazaID
	}
	// another city than the account's: one of the key's, when it names some
	if in.Plaza != o.PlazaID && len(key.PlazaIDs) > 0 && !slices.Contains(key.PlazaIDs, in.Plaza) {
		return nil, nil, ErrD(http.StatusForbidden, "PLAZA_NOT_ALLOWED", "this key may not write in that city", map[string]any{"field": "plaza"})
	}
	src, err := opsSourceByID(ctx, a.DB, in.Source.ID)
	if err != nil {
		return nil, nil, err
	}
	if err := src.usable(now); err != nil {
		return nil, nil, err
	}
	if src.Kind != "own" && src.Uses == "link" && in.Source.URL == "" {
		return nil, nil, OpenFieldError("source.url", "the address of what this source's post links to")
	}
	at := now
	if in.PublishAt != nil {
		at = *in.PublishAt
	}
	h := &opsPostHook{key: key, rules: rules, account: o, src: src, in: *in, plazaID: in.Plaza, day: opsDay(at), jobID: jobID}
	if in.Source.URL != "" {
		h.url, _ = opsNormURL(in.Source.URL)
	}
	return h, nil, nil
}

// opsPostRef is the post its ref was written as before (YY8), nil when none.
func (a *App) opsPostRef(ctx context.Context, key *OpsKey, ref string) (*OpsPostSaved, error) {
	if ref == "" {
		return nil, nil
	}
	out := &OpsPostSaved{Existing: true}
	err := a.DB.QueryRow(ctx, `SELECT r.object_id, p.status FROM ops_refs r JOIN posts p ON p.id = r.object_id
		WHERE r.key_id = $1 AND r.kind = 'post' AND r.ref = $2`, key.ID, ref).Scan(&out.ID, &out.Status)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (a *App) opsCreatePost(ctx context.Context, key *OpsKey, in OpsPostIn, jobID int64) (*OpsPostSaved, error) {
	h, existing, err := a.opsPostPlan(ctx, key, &in, jobID)
	if err != nil || existing != nil {
		return existing, err
	}
	cin := CustomerPostIn{Body: in.Body, Topic: in.Topic, PlazaID: in.Plaza, Lang: in.Lang, Anyway: in.Anyway, ops: h}
	for _, c := range in.Cards {
		if c.Kind == "news" {
			cin.NewsID = c.ID
		}
	}
	if slices.ContainsFunc(in.Media, func(m OpsMediaIn) bool { return m.VideoID == 0 && !postPhotoRe.MatchString(m.URL) }) {
		if err := h.fits(ctx, a.DB, strings.TrimSpace(in.Body)); err != nil {
			return nil, err
		}
	}
	if cin.Photos, cin.Video, h.photos, err = a.opsMedia(ctx, h, in.Media, true); err != nil {
		return nil, err
	}
	saved, err := a.CreateCustomerPost(ctx, h.account.ID, cin, "")
	if err != nil {
		// the same ref at the same time: the other one wrote it, and this one
		// was the same words again (review bea0966 B54b-13)
		if was, e := a.opsPostRef(ctx, key, in.Ref); e == nil && was != nil {
			return was, nil
		}
		return nil, err
	}
	return &OpsPostSaved{ID: saved.ID, Status: saved.Status, Check: h.check != "" && saved.Status == "pending"}, nil
}

// opsCheckPost checks a post without writing it (validate_only): what its
// writing would refuse first, but the day's numbers, which change by then.
func (a *App) opsCheckPost(ctx context.Context, key *OpsKey, in OpsPostIn) error {
	h, existing, err := a.opsPostPlan(ctx, key, &in, 0)
	if err != nil || existing != nil {
		return err
	}
	if _, err := loadPlaza(ctx, a.DB, h.plazaID); err != nil {
		return err
	}
	cin := CustomerPostIn{Body: in.Body, Topic: in.Topic, Lang: in.Lang, opsEdit: true}
	for _, c := range in.Cards {
		if c.Kind == "news" {
			cin.NewsID = c.ID
		}
	}
	if cin.Photos, cin.Video, h.photos, err = a.opsMedia(ctx, h, in.Media, false); err != nil {
		return err
	}
	if err := cin.clean(); err != nil {
		return err
	}
	if err := opsSamePhoto(ctx, a.DB, h.photos); err != nil {
		return err
	}
	chk, err := a.checkText(ctx, in.Body, false)
	if err != nil {
		return err
	}
	switch {
	case chk.Contact != "":
		return errContact(chk.Contact)
	case chk.Block:
		return errBlocked(chk.BlockRule)
	}
	if err := opsSeen(ctx, a.DB, h.url, sameKey(in.Body, postSameLeast), 0); err != nil {
		return err
	}
	// a card its writing would refuse (review bea0966 B54a-18)
	for _, c := range in.Cards {
		if err := opsCardOK(ctx, a.DB, c, h.plazaID); err != nil {
			return err
		}
	}
	return nil
}

// opsPostOf is the account of a post of the key's accounts, by its number.
// writes: it must be one that may write now; taking a post down asks only
// that the key reaches it (review bea0966 B54a-8: a paused account's post
// could not be taken down, only a comment of it).
func (a *App) opsPostOf(ctx context.Context, key *OpsKey, postID int64, writes bool) (*OpsAccount, error) {
	var who int64
	err := a.DB.QueryRow(ctx, `SELECT o.account_id FROM ops_posts o JOIN posts p ON p.id = o.post_id
		WHERE o.post_id = $1 AND p.status NOT IN ('deleted', 'removed')`, postID).Scan(&who)
	if isNoRows(err) {
		return nil, errOpsPostNotFound
	}
	if err != nil {
		return nil, err
	}
	o, err := a.OpsAccountOf(ctx, key, who)
	if err == nil && writes {
		o, _, err = a.opsWriter(ctx, a.DB, key, who)
	}
	var no *Error
	if errors.As(err, &no) && (no.Code == errOpsAccountReach.Code || no.Code == errOpsAccountNotFound.Code) {
		return nil, errOpsPostNotFound
	}
	return o, err
}

// OpsPostPatch changes a post's words (YY47): checked again as a new one,
// within the time a customer has.
type OpsPostPatch struct {
	Body   string `json:"body"`
	Lang   string `json:"lang"`
	AI     *bool  `json:"ai"`
	Anyway bool   `json:"anyway"`
}

// OpsEditPost changes the words of a post of the key's accounts.
func (a *App) OpsEditPost(ctx context.Context, key *OpsKey, postID int64, in OpsPostPatch) (*SavedPost, error) {
	o, err := a.opsPostOf(ctx, key, postID, true)
	if err != nil {
		return nil, err
	}
	var topic, link string
	var raw []byte
	if err := a.DB.QueryRow(ctx, `SELECT p.topic, p.media, o.source_url FROM posts p JOIN ops_posts o ON o.post_id = p.id WHERE p.id = $1`, postID).
		Scan(&topic, &raw, &link); err != nil {
		return nil, err
	}
	// the words are compared with what is there, past this one (YY42)
	if err := opsSeen(ctx, a.DB, "", sameKey(in.Body, postSameLeast), postID); err != nil {
		return nil, err
	}
	var media []PostMedia
	_ = json.Unmarshal(raw, &media)
	var photos []PostPhoto
	// the pictures and the video stay as they are (review bea0966 B54a-2:
	// the video was left out, and lost)
	var video *PostMedia
	for _, m := range media {
		switch {
		case m.Video != 0:
			video = &m
		case m.T == "image":
			photos = append(photos, PostPhoto{URL: m.URL, W: m.W, H: m.H})
		}
	}
	saved, err := a.EditCustomerPost(ctx, o.ID, postID, CustomerPostIn{Body: in.Body, Lang: in.Lang, Topic: topic, Photos: photos, Video: video,
		Anyway: in.Anyway, opsEdit: true})
	if err != nil {
		return nil, err
	}
	a.opsDone(ctx, opsAct{KeyID: key.ID, AccountID: o.ID, Action: "post.update", Kind: "post", ObjectID: postID, PlazaID: o.PlazaID,
		Detail: map[string]any{"status": saved.Status}}, func(ctx context.Context, tx pgx.Tx) error {
		if in.AI == nil {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE ops_posts SET ai = $2 WHERE post_id = $1`, postID, *in.AI); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE posts SET ops_src = jsonb_set(ops_src, '{ai}', to_jsonb($2::bool)) WHERE id = $1`, postID, *in.AI)
		return err
	})
	return saved, nil
}

// OpsDeletePost takes down a post of the key's accounts (YY47); its
// address may be put in again.
func (a *App) OpsDeletePost(ctx context.Context, key *OpsKey, postID int64) error {
	o, err := a.opsPostOf(ctx, key, postID, false)
	if err != nil {
		return err
	}
	if err := a.DeleteMyPost(ctx, o.ID, postID); err != nil {
		return err
	}
	a.opsDone(ctx, opsAct{KeyID: key.ID, AccountID: o.ID, Action: "post.delete", Kind: "post", ObjectID: postID, PlazaID: o.PlazaID},
		func(ctx context.Context, tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `DELETE FROM ops_prints WHERE object_kind = 'post' AND object_id = $1`, postID)
			return err
		})
	return nil
}

// OpsPostRow is a post of an account as the back office lists it (运营内容).
type OpsPostRow struct {
	ID        int64     `json:"id"`
	AccountID int64     `json:"account_id"`
	Account   string    `json:"account"`
	KeyID     int64     `json:"key_id"`
	Key       string    `json:"key"`
	PlazaID   int64     `json:"plaza_id"`
	Plaza     string    `json:"plaza"`
	Body      string    `json:"body"`
	Status    string    `json:"status"`
	Src       OpsSrc    `json:"src"`
	Kind      string    `json:"kind"`
	Check     string    `json:"check,omitempty"`
	Ref       string    `json:"ref,omitempty"`
	Day       string    `json:"day"`
	PublishAt time.Time `json:"publish_at"`
	CreatedAt time.Time `json:"created_at"`
	Likes     int       `json:"likes"`
	Comments  int       `json:"comments"`
	// CaseID: the look at it that waits; no page of the customers' shows it yet
	CaseID int64 `json:"case_id,omitempty"`
}

// OpsPostFilter narrows the back office's list.
type OpsPostFilter struct {
	AccountID, KeyID, PlazaID, SourceID int64
	Status                              string
	// Before: the last one read (0: from the newest)
	Before int64
}

// AdminOpsPosts lists the accounts' posts, newest first.
func (a *App) AdminOpsPosts(ctx context.Context, f OpsPostFilter) ([]OpsPostRow, bool, error) {
	const page = 50
	out := []OpsPostRow{}
	err := rowsEach(ctx, a.DB, `SELECT p.id, o.account_id, coalesce(c.nickname, ''), o.key_id, coalesce(k.name, ''), coalesce(o.plaza_id, 0),
			coalesce(z.name, ''), p.body, p.status, coalesce(p.ops_src, '{}'), o.kind, o.check_why, o.ref, to_char(o.day, 'YYYY-MM-DD'),
			p.publish_at, p.created_at, p.likes, p.comments,
			coalesce((SELECT m.id FROM moderation_cases m WHERE m.target_kind = 'post' AND m.target_id = p.id AND m.status = 'open'), 0)
		FROM ops_posts o JOIN posts p ON p.id = o.post_id LEFT JOIN customers c ON c.id = o.account_id
			LEFT JOIN ops_keys k ON k.id = o.key_id LEFT JOIN plazas z ON z.id = o.plaza_id
		WHERE ($1::bigint = 0 OR o.account_id = $1) AND ($2::bigint = 0 OR o.key_id = $2) AND ($3::bigint = 0 OR o.plaza_id = $3)
			AND ($4::bigint = 0 OR o.source_id = $4) AND ($5 = '' OR p.status = $5) AND ($6::bigint = 0 OR p.id < $6)
		ORDER BY p.id DESC LIMIT $7`,
		[]any{f.AccountID, f.KeyID, f.PlazaID, f.SourceID, f.Status, f.Before, page + 1}, func(r pgx.Rows) error {
			var x OpsPostRow
			var src []byte
			if err := r.Scan(&x.ID, &x.AccountID, &x.Account, &x.KeyID, &x.Key, &x.PlazaID, &x.Plaza, &x.Body, &x.Status, &src, &x.Kind,
				&x.Check, &x.Ref, &x.Day, &x.PublishAt, &x.CreatedAt, &x.Likes, &x.Comments, &x.CaseID); err != nil {
				return err
			}
			_ = json.Unmarshal(src, &x.Src)
			out = append(out, x)
			return nil
		})
	if err != nil {
		return nil, false, err
	}
	more := len(out) > page
	if more {
		out = out[:page]
	}
	return out, more, nil
}

// OpsCityDay is a city's numbers today, for the key and the back office.
type OpsCityDay struct {
	PlazaID int64  `json:"plaza_id"`
	Day     string `json:"day"`
	Posts   int    `json:"posts"`
	opsCityCap
}

// OpsCityToday is how many posts the accounts wrote in a city today and may.
func (a *App) OpsCityToday(ctx context.Context, plazaID int64) (*OpsCityDay, error) {
	rules, err := readOpsRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	if _, err := loadPlaza(ctx, a.DB, plazaID); err != nil {
		return nil, err
	}
	out := &OpsCityDay{PlazaID: plazaID, Day: opsDay(time.Now())}
	if out.opsCityCap, err = opsCapOf(ctx, a.DB, rules, plazaID, out.Day); err != nil {
		return nil, err
	}
	err = a.DB.QueryRow(ctx, `SELECT count(*) FROM ops_posts WHERE plaza_id = $1 AND day = $2::date`, plazaID, out.Day).Scan(&out.Posts)
	return out, err
}
