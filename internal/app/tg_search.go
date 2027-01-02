package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/pricing"
)

// 竞价推广's third batch, its first part (docs/MALL_ADS_DESIGN.md §7.2,
// §7.3, §18.4): ads in the mall's search and in 到店服务, the words a plan
// buys, the platform's look at a word and the words it keeps off, and C
// worked out from the last 14 days. A click costs and is booked as in the
// second batch (tg_ads.go): nothing here moves money.

const (
	tgSearch   = "search"
	tgServices = "services"
	// the words a plan may buy (§7.2)
	tgWordsMax = 30
	// a city with fewer shows than this at a kind of place in 14 days
	// gives C its country's average instead (TG22)
	tgCityShowsLeast = 1000
	// how far back C looks (TG22)
	tgRateDays = 14
)

// tgTerm is a search word as words are kept and matched: small letters,
// one space between words, 1 to 40 characters, no marks of their own.
func tgTerm(s string) (string, bool) {
	s = strings.Join(strings.Fields(strings.ToLower(strings.ToValidUTF8(s, ""))), " ")
	n := utf8.RuneCountInString(s)
	if n == 0 || n > 40 {
		return "", false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", false
		}
	}
	return s, true
}

// tgSearchSlots are the places for ads in a search of n results (TG4,
// §5.1): the 1st and 2nd, the 10th, then every 10th; the k-th place only
// when there are k ÷ 0.3 results or more (rounded up), and never past the
// results, so that ads are never more than three in ten.
func tgSearchSlots(n int) []int {
	var out []int
	for k := 1; ; k++ {
		p := 0
		switch k {
		case 1:
			p = 1
		case 2:
			p = 2
		default:
			p = 10 * (k - 2)
		}
		if 3*n < 10*k || p > n {
			return out
		}
		out = append(out, p)
	}
}

// ---- the words of a plan ----

// TgWord is a word a plan buys in the mall's search, its bid and whether
// it may be bought: ok, review (the platform looks first: nothing of the
// store's holds it), refused (why: another store's name, a word the
// platform keeps off, or the platform's note when it looked).
type TgWord struct {
	ID     int64  `json:"id"`
	Term   string `json:"term"`
	Bid    int64  `json:"bid"`
	Status string `json:"status"`
	Why    string `json:"why"`
	Note   string `json:"note"`
	// Alias: the same word in the platform's translations, matched as it
	Alias []string `json:"alias"`
}

// TgWordInput is a word the owner sets.
type TgWordInput struct {
	Term string `json:"term"`
	Bid  int64  `json:"bid"`
}

// tgWords are the plans' words, by plan.
func tgWords(ctx context.Context, q Querier, plans []int64) (map[int64][]TgWord, error) {
	out := map[int64][]TgWord{}
	err := rowsEach(ctx, q, `SELECT plan_id, id, term, bid, status, why, note, alias FROM tg_bids WHERE plan_id = ANY($1) AND kind = 'search'
		ORDER BY plan_id, term`, []any{plans}, func(r pgx.Rows) error {
		var plan int64
		var w TgWord
		if err := r.Scan(&plan, &w.ID, &w.Term, &w.Bid, &w.Status, &w.Why, &w.Note, &w.Alias); err != nil {
			return err
		}
		out[plan] = append(out[plan], w)
		return nil
	})
	return out, err
}

// tgOthers are the names of the other merchants' stores and brands in a
// country, as words are kept: a word holding one is another store's name,
// which may not be bought (TG19, Q9). A name of Latin letters needs 4 of
// them, any other 2, so that "Tea" alone does not keep "milk tea" off.
func tgOthers(ctx context.Context, q Querier, country string, merchant int64) ([]string, error) {
	var out []string
	err := rowsEach(ctx, q, `SELECT DISTINCT n FROM (
			SELECT b.name AS n FROM branches b WHERE b.country_code = $1 AND b.merchant_id <> $2 AND b.deleted_at IS NULL
			UNION SELECT b.name_en FROM branches b WHERE b.country_code = $1 AND b.merchant_id <> $2 AND b.deleted_at IS NULL
			UNION SELECT br.name FROM brands br JOIN branches b ON b.id = br.branch_id
				WHERE b.country_code = $1 AND b.merchant_id <> $2 AND b.deleted_at IS NULL AND br.status = 'active'
			UNION SELECT br.name_en FROM brands br JOIN branches b ON b.id = br.branch_id
				WHERE b.country_code = $1 AND b.merchant_id <> $2 AND b.deleted_at IS NULL AND br.status = 'active') x`,
		[]any{country, merchant}, func(r pgx.Rows) error {
			var n string
			if err := r.Scan(&n); err != nil {
				return err
			}
			if t, ok := tgTerm(n); ok && tgNameLong(t) {
				out = append(out, t)
			}
			return nil
		})
	return out, err
}

func tgNameLong(t string) bool {
	latin := true
	for _, r := range t {
		if r > unicode.MaxASCII {
			latin = false
			break
		}
	}
	if latin {
		return len(strings.ReplaceAll(t, " ", "")) >= 4
	}
	return utf8.RuneCountInString(t) >= 2
}

// tgTold: the translation x is the platform's, or the merchant's own ($2).
const tgTold = `(x.status IN ('machine', 'converted') OR EXISTS (SELECT 1 FROM branches o WHERE o.id = x.branch_id AND o.merchant_id = $2))`

// tgWordState says whether a word may be bought, before the platform looks
// (TG19): one holding a word the platform keeps off, or another store's
// name, is refused; one the store's own goods, categories or names hold
// may be; any other waits for the platform. alias is the same word in the
// platform's translations: of goods and categories named the word, and the
// names of those translated as it (TG18); what a merchant typed is the
// word's for that merchant alone, or it would be every plan's that buys
// the word. One that may not be bought itself, or is so short that it is
// in nearly every search, is no alias (review bea0966 B50b-1).
func tgWordState(ctx context.Context, q Querier, b *Branch, term string, others []string) (status, why string, alias []string, err error) {
	var off []string
	if err = q.QueryRow(ctx, `SELECT COALESCE(array_agg(word), '{}') FROM tg_banned_words WHERE country_code IN ('', $1)`, b.CountryCode).Scan(&off); err != nil {
		return
	}
	holds := func(s string, words []string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(s, w) })
	}
	banned := holds(term, off)
	alias = []string{}
	err = rowsEach(ctx, q, `SELECT DISTINCT a FROM (
			SELECT lower(x.text) AS a FROM content_translations x JOIN menu_items i ON x.entity = 'item' AND x.field = 'name' AND x.entity_id = i.id
				WHERE lower(i.name) = $1 AND i.published AND NOT i.archived AND `+tgTold+`
			UNION SELECT lower(i.name_en) FROM menu_items i JOIN branches o ON o.id = i.branch_id
				WHERE lower(i.name) = $1 AND i.published AND NOT i.archived AND o.merchant_id = $2
			UNION SELECT lower(i.name) FROM menu_items i JOIN branches o ON o.id = i.branch_id
				WHERE lower(i.name_en) = $1 AND i.published AND NOT i.archived AND o.merchant_id = $2
			UNION SELECT lower(i.name) FROM content_translations x JOIN menu_items i ON x.entity = 'item' AND x.field = 'name' AND x.entity_id = i.id
				WHERE lower(x.text) = $1 AND i.published AND NOT i.archived AND `+tgTold+`
			UNION SELECT lower(x.text) FROM content_translations x JOIN menu_categories c ON x.entity = 'category' AND x.field = 'name' AND x.entity_id = c.id
				WHERE lower(c.name) = $1 AND NOT c.archived AND `+tgTold+`
			UNION SELECT lower(c.name_en) FROM menu_categories c JOIN branches o ON o.id = c.branch_id
				WHERE lower(c.name) = $1 AND NOT c.archived AND o.merchant_id = $2
			UNION SELECT lower(c.name) FROM menu_categories c JOIN branches o ON o.id = c.branch_id
				WHERE lower(c.name_en) = $1 AND NOT c.archived AND o.merchant_id = $2) x
		ORDER BY a LIMIT 40`, []any{term, b.MerchantID}, func(r pgx.Rows) error {
		var a string
		if err := r.Scan(&a); err != nil {
			return err
		}
		if t, ok := tgTerm(a); ok && t != term && len(alias) < 10 && !slices.Contains(alias, t) && tgNameLong(t) && !holds(t, off) && !holds(t, others) {
			alias = append(alias, t)
		}
		return nil
	})
	if err != nil {
		return
	}
	slices.Sort(alias)
	if banned {
		return "refused", "banned", alias, nil
	}
	if holds(term, others) {
		return "refused", "brand", alias, nil
	}
	var own bool
	err = q.QueryRow(ctx, `SELECT strpos(lower($2), $3) > 0 OR strpos(lower($4), $3) > 0
		OR EXISTS (SELECT 1 FROM menu_items i WHERE i.branch_id = $1 AND i.published AND NOT i.archived
			AND (strpos(lower(i.name), $3) > 0 OR strpos(lower(i.name_en), $3) > 0
				OR EXISTS (SELECT 1 FROM content_translations x WHERE x.entity = 'item' AND x.entity_id = i.id AND x.field = 'name'
					AND strpos(lower(x.text), $3) > 0)
				OR EXISTS (SELECT 1 FROM brand_items bi WHERE bi.item_id = i.id AND (strpos(lower(bi.name), $3) > 0 OR strpos(lower(bi.name_en), $3) > 0))))
		OR EXISTS (SELECT 1 FROM menu_categories c WHERE c.branch_id = $1 AND NOT c.archived
			AND (strpos(lower(c.name), $3) > 0 OR strpos(lower(c.name_en), $3) > 0))
		OR EXISTS (SELECT 1 FROM brands br WHERE br.branch_id = $1 AND br.status = 'active'
			AND (strpos(lower(br.name), $3) > 0 OR strpos(lower(br.name_en), $3) > 0))`,
		b.ID, b.Name, term, b.NameEn).Scan(&own)
	if err != nil {
		return
	}
	if own {
		return "ok", "", alias, nil
	}
	return "review", "", alias, nil
}

// saveTgWords sets a plan's words (TG18, TG19): the ones the owner left out
// go, a word the platform has said yes or no to keeps what it said, taken
// out and put back meanwhile too (tg_word_looks: review bea0966 B50b-2),
// unless it now holds a store's name or a word kept off; the rest are
// looked at again (one let be bought and kept off since waits for the
// platform anew once it is let go; one refused stays so).
func saveTgWords(ctx context.Context, tx pgx.Tx, b *Branch, plan int64, words []TgWordInput) error {
	keep := make([]string, 0, len(words))
	for _, w := range words {
		keep = append(keep, w.Term)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM tg_bids WHERE plan_id = $1 AND kind = 'search' AND NOT (term = ANY($2))`, plan, keep); err != nil {
		return err
	}
	if len(words) == 0 {
		return nil
	}
	others, err := tgOthers(ctx, tx, b.CountryCode, b.MerchantID)
	if err != nil {
		return err
	}
	for _, w := range words {
		status, why, alias, err := tgWordState(ctx, tx, b, w.Term, others)
		if err != nil {
			return err
		}
		if why != "" {
			if _, err := tx.Exec(ctx, `DELETE FROM tg_word_looks WHERE plan_id = $1 AND term = $2 AND status = 'ok'`, plan, w.Term); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO tg_bids (plan_id, kind, term, bid, status, why, alias, note, reviewed_by, reviewed_at)
			SELECT $1, 'search', $2, $3, COALESCE(l.status, $4), CASE WHEN l.status = 'refused' THEN 'platform' ELSE $5 END, $6,
				COALESCE(l.note, ''), l.reviewed_by, l.reviewed_at
			FROM (SELECT 1) one LEFT JOIN tg_word_looks l ON l.plan_id = $1 AND l.term = $2 AND $5 = ''
			ON CONFLICT (plan_id, kind, term) DO UPDATE SET bid = EXCLUDED.bid, alias = EXCLUDED.alias, status = EXCLUDED.status,
				why = EXCLUDED.why, note = EXCLUDED.note, reviewed_by = EXCLUDED.reviewed_by, reviewed_at = EXCLUDED.reviewed_at`,
			plan, w.Term, w.Bid, status, why, alias); err != nil {
			return err
		}
	}
	return nil
}

// TgWordIdeas are words a brand's store might buy (TG18): its categories
// and the names of its goods, short ones, as words are kept.
func (a *App) TgWordIdeas(ctx context.Context, branchID int64) ([]string, error) {
	out := []string{}
	err := rowsEach(ctx, a.DB, `SELECT n FROM (
			SELECT c.name AS n, 0 AS k, c.sort AS s, c.id FROM menu_categories c WHERE c.branch_id = $1 AND NOT c.archived
			UNION ALL SELECT i.name, 1, i.sort, i.id FROM menu_items i WHERE i.branch_id = $1 AND i.published AND NOT i.archived) x
		ORDER BY k, s, id LIMIT 200`, []any{branchID}, func(r pgx.Rows) error {
		var n string
		if err := r.Scan(&n); err != nil {
			return err
		}
		if t, ok := tgTerm(n); ok && utf8.RuneCountInString(t) <= 12 && len(out) < 20 && !slices.Contains(out, t) {
			out = append(out, t)
		}
		return nil
	})
	return out, err
}

// ---- the platform's look at words, and the words it keeps off ----

// TgWordToLook is a word waiting for the platform, or one it looked at.
type TgWordToLook struct {
	TgWord
	PlanID       int64      `json:"plan_id"`
	MerchantID   int64      `json:"merchant_id"`
	MerchantName string     `json:"merchant_name"`
	BranchName   string     `json:"branch_name"`
	BrandName    string     `json:"brand_name"`
	Country      string     `json:"country"`
	Currency     string     `json:"currency"`
	CreatedAt    time.Time  `json:"created_at"`
	ReviewedAt   *time.Time `json:"reviewed_at,omitempty"`
	ReviewedBy   string     `json:"reviewed_by,omitempty"`
}

// TgWordList is the platform's list of words.
type TgWordList struct {
	Words []TgWordToLook `json:"words"`
	More  bool           `json:"more"`
	// Next: where the next page goes on from
	Next string `json:"next,omitempty"`
}

// AdminTgWords lists the words of a state (default review: waiting),
// oldest first while waiting, the last looked at first otherwise (one
// refused by itself, by when it was added). before is a page's Next.
func (a *App) AdminTgWords(ctx context.Context, status, country, before string) (*TgWordList, error) {
	if status == "" {
		status = "review"
	}
	if status != "review" && status != "ok" && status != "refused" {
		return nil, ErrValidation("a state is review, ok or refused")
	}
	// the page before's last word: when it was looked at, in microseconds,
	// and its id
	var at, last int64
	if before != "" {
		if n, err := fmt.Sscanf(before, "%d-%d", &at, &last); n != 2 || err != nil || last <= 0 {
			return nil, ErrValidation("before is the last page's next")
		}
	}
	order, cmp := `floor(extract(epoch FROM COALESCE(x.reviewed_at, x.created_at)) * 1000000)::bigint DESC, x.id DESC`,
		`($3::bigint = 0 OR (floor(extract(epoch FROM COALESCE(x.reviewed_at, x.created_at)) * 1000000)::bigint, x.id) < ($4::bigint, $3::bigint))`
	if status == "review" {
		order, cmp = "x.id", "($3::bigint = 0 OR x.id > $3::bigint) AND $4::bigint = $4::bigint"
	}
	out := &TgWordList{Words: []TgWordToLook{}}
	err := rowsEach(ctx, a.DB, `SELECT x.id, x.term, x.bid, x.status, x.why, x.note, x.alias, p.id, p.merchant_id, m.name, b.name, COALESCE(cb.name, br.name),
			b.country_code, p.currency, x.created_at, x.reviewed_at, COALESCE(u.display_name, '')
		FROM tg_bids x JOIN tg_plans p ON p.id = x.plan_id JOIN merchants m ON m.id = p.merchant_id JOIN branches b ON b.id = p.branch_id
		LEFT JOIN brands br ON br.id = p.brand_id LEFT JOIN chain_brands cb ON cb.id = p.chain_brand_id LEFT JOIN users u ON u.id = x.reviewed_by
		WHERE x.kind = 'search' AND x.status = $1 AND ($2 = '' OR b.country_code = $2) AND `+cmp+`
		ORDER BY `+order+` LIMIT 51`, []any{status, strings.ToUpper(country), last, at}, func(r pgx.Rows) error {
		var w TgWordToLook
		if err := r.Scan(&w.ID, &w.Term, &w.Bid, &w.Status, &w.Why, &w.Note, &w.Alias, &w.PlanID, &w.MerchantID, &w.MerchantName,
			&w.BranchName, &w.BrandName, &w.Country, &w.Currency, &w.CreatedAt, &w.ReviewedAt, &w.ReviewedBy); err != nil {
			return err
		}
		out.Words = append(out.Words, w)
		return nil
	})
	if len(out.Words) > 50 {
		out.Words, out.More = out.Words[:50], true
		w := out.Words[49]
		looked := w.CreatedAt
		if w.ReviewedAt != nil {
			looked = *w.ReviewedAt
		}
		out.Next = fmt.Sprintf("%d-%d", looked.UnixMicro(), w.ID)
	}
	return out, err
}

// LookAtTgWord is the platform's word on a word (TG19): it may be bought,
// or not, with why, which the owner reads. A word holding another store's
// name or one kept off stays refused.
func (a *App) LookAtTgWord(ctx context.Context, actor AdminActor, id int64, ok bool, note, idemKey string) (*TgWordToLook, error) {
	note = strings.TrimSpace(note)
	if !ok && note == "" {
		return nil, ErrValidation("say why the word may not be bought")
	}
	if utf8.RuneCountInString(note) > 200 {
		return nil, ErrValidation("the note is up to 200 characters")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		return idemOnce(ctx, tx, fmt.Sprintf("tg-word:%d", id), idemKey, []any{ok, note}, func() error {
			var why, term string
			err := tx.QueryRow(ctx, `SELECT why, term FROM tg_bids WHERE id = $1 AND kind = 'search' FOR UPDATE`, id).Scan(&why, &term)
			if isNoRows(err) {
				return ErrNotFound
			} else if err != nil {
				return err
			}
			if why == "brand" || why == "banned" {
				return Err(http.StatusConflict, "TG_WORD_KEPT_OFF", "the word holds another store's name or a word kept off")
			}
			status, w := "ok", ""
			if !ok {
				status, w = "refused", "platform"
			}
			if _, err := tx.Exec(ctx, `UPDATE tg_bids SET status = $2, why = $3, note = $4, reviewed_by = $5, reviewed_at = now() WHERE id = $1`,
				id, status, w, note, actor.ID); err != nil {
				return err
			}
			// and for when the owner takes it out and puts it back
			if _, err := tx.Exec(ctx, `INSERT INTO tg_word_looks (plan_id, term, status, note, reviewed_by, reviewed_at)
					SELECT plan_id, term, status, note, reviewed_by, reviewed_at FROM tg_bids WHERE id = $1
				ON CONFLICT (plan_id, term) DO UPDATE SET status = EXCLUDED.status, note = EXCLUDED.note, reviewed_by = EXCLUDED.reviewed_by,
					reviewed_at = EXCLUDED.reviewed_at`, id); err != nil {
				return err
			}
			return adminAudit(ctx, tx, actor, "tg.word", "tg_bid", id, map[string]any{"term": term, "ok": ok, "note": note})
		})
	})
	if err != nil {
		return nil, err
	}
	var w TgWordToLook
	err = a.DB.QueryRow(ctx, `SELECT x.id, x.term, x.bid, x.status, x.why, x.note, x.alias, p.id, p.merchant_id, m.name, b.name, COALESCE(cb.name, br.name),
			b.country_code, p.currency, x.created_at, x.reviewed_at, COALESCE(u.display_name, '')
		FROM tg_bids x JOIN tg_plans p ON p.id = x.plan_id JOIN merchants m ON m.id = p.merchant_id JOIN branches b ON b.id = p.branch_id
		LEFT JOIN brands br ON br.id = p.brand_id LEFT JOIN chain_brands cb ON cb.id = p.chain_brand_id LEFT JOIN users u ON u.id = x.reviewed_by WHERE x.id = $1`, id).Scan(&w.ID, &w.Term, &w.Bid,
		&w.Status, &w.Why, &w.Note, &w.Alias, &w.PlanID, &w.MerchantID, &w.MerchantName, &w.BranchName, &w.BrandName, &w.Country,
		&w.Currency, &w.CreatedAt, &w.ReviewedAt, &w.ReviewedBy)
	return &w, err
}

// TgBanned is a word the platform keeps off, in a country or everywhere.
type TgBanned struct {
	ID        int64     `json:"id"`
	Country   string    `json:"country"`
	Word      string    `json:"word"`
	Note      string    `json:"note"`
	By        string    `json:"by"`
	CreatedAt time.Time `json:"created_at"`
}

// AdminTgBanned lists the words kept off.
func (a *App) AdminTgBanned(ctx context.Context) ([]TgBanned, error) {
	out := []TgBanned{}
	err := rowsEach(ctx, a.DB, `SELECT w.id, w.country_code, w.word, w.note, COALESCE(u.display_name, ''), w.created_at
		FROM tg_banned_words w LEFT JOIN users u ON u.id = w.created_by ORDER BY w.country_code, w.word`, nil, func(r pgx.Rows) error {
		var x TgBanned
		if err := r.Scan(&x.ID, &x.Country, &x.Word, &x.Note, &x.By, &x.CreatedAt); err != nil {
			return err
		}
		out = append(out, x)
		return nil
	})
	return out, err
}

// BanTgWord keeps a word off (TG19): in a country, or everywhere (""),
// with why; the words of plans holding it are refused at once.
func (a *App) BanTgWord(ctx context.Context, actor AdminActor, country, word, note string) ([]TgBanned, error) {
	country = strings.ToUpper(strings.TrimSpace(country))
	if country != "" && !tgCountryRe.MatchString(country) {
		return nil, ErrValidation("a country is two letters, or none for everywhere")
	}
	term, ok := tgTerm(word)
	if !ok {
		return nil, ErrValidation("a word is 1 to 40 characters")
	}
	note = strings.TrimSpace(note)
	if note == "" || utf8.RuneCountInString(note) > 200 {
		return nil, ErrValidation("say why, up to 200 characters")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `INSERT INTO tg_banned_words (country_code, word, note, created_by) VALUES ($1, $2, $3, $4)
			ON CONFLICT (country_code, word) DO NOTHING RETURNING id`, country, term, note, actor.ID).Scan(&id)
		if isNoRows(err) {
			return Err(http.StatusConflict, "TG_WORD_BANNED", "the word is kept off already")
		} else if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE tg_bids x SET status = 'refused', why = 'banned' FROM tg_plans p JOIN branches b ON b.id = p.branch_id
			WHERE x.plan_id = p.id AND x.kind = 'search' AND strpos(x.term, $2) > 0 AND ($1 = '' OR b.country_code = $1)`, country, term); err != nil {
			return err
		}
		// let go one day, they wait for the platform anew
		if _, err := tx.Exec(ctx, `DELETE FROM tg_word_looks l USING tg_plans p, branches b WHERE p.id = l.plan_id AND b.id = p.branch_id
			AND l.status = 'ok' AND strpos(l.term, $2) > 0 AND ($1 = '' OR b.country_code = $1)`, country, term); err != nil {
			return err
		}
		// nor is it another word's alias (review bea0966 B50b-1)
		if _, err := tx.Exec(ctx, `UPDATE tg_bids x SET alias = ARRAY(SELECT al FROM unnest(x.alias) al WHERE strpos(al, $2) = 0) FROM tg_plans p
				JOIN branches b ON b.id = p.branch_id
			WHERE x.plan_id = p.id AND x.kind = 'search' AND ($1 = '' OR b.country_code = $1)
				AND EXISTS (SELECT 1 FROM unnest(x.alias) al WHERE strpos(al, $2) > 0)`, country, term); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "tg.word_banned", "tg_banned_word", id, map[string]any{"country": country, "word": term, "note": note})
	})
	if err != nil {
		return nil, err
	}
	return a.AdminTgBanned(ctx)
}

// UnbanTgWord lets a word be bought again: a plan's word refused for it is
// looked at again when its owner saves the plan.
func (a *App) UnbanTgWord(ctx context.Context, actor AdminActor, id int64) ([]TgBanned, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var country, word string
		err := tx.QueryRow(ctx, `DELETE FROM tg_banned_words WHERE id = $1 RETURNING country_code, word`, id).Scan(&country, &word)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "tg.word_unbanned", "tg_banned_word", id, map[string]any{"country": country, "word": word})
	})
	if err != nil {
		return nil, err
	}
	return a.AdminTgBanned(ctx)
}

// ---- ads in the search and in 到店服务 ----

// tgSearchAds holds the auction of a search (TG4, TG18, TG23): cards are
// the results without ads (the ones that deliver first), pool the stores
// around that deliver, take orders now and pass the customer's filters but
// do not have the words, which a word of theirs may bring in. R is 1.2 for
// a store whose goods hold the words typed, 1.0 otherwise.
func (a *App) tgSearchAds(ctx context.Context, country, query string, cards, pool []MallStore, page int) ([]MallStore, error) {
	term, ok := tgTerm(query)
	if !ok {
		return cards, nil
	}
	n := 0
	for n < len(cards) && !cards[n].NoDelivery {
		n++
	}
	shown := n
	if page > 0 && shown > page {
		shown = page
	}
	in := tgAuctionIn{country: country, kind: tgSearch, query: term, n: n, slots: tgSearchSlots(shown)}
	if len(in.slots) == 0 {
		return cards, nil
	}
	for i := 0; i < n; i++ {
		if sp, ok := mallSpot(&cards[i], i); ok {
			sp.r = pricing.TgReachSearch(len(cards[i].Dishes) > 0)
			in.spots = append(in.spots, sp)
		}
	}
	for i := range pool {
		if sp, ok := mallSpot(&pool[i], -1); ok {
			sp.extra, sp.r = i, pricing.TgReachSearch(false)
			in.spots = append(in.spots, sp)
		}
	}
	won, err := a.tgAuction(ctx, in)
	if err != nil || len(won) == 0 {
		return cards, err
	}
	ads, used := map[int]MallStore{}, map[int]bool{}
	for _, w := range won {
		sp := in.spots[w.spot]
		var card MallStore
		if sp.card >= 0 {
			card = cards[sp.card]
			used[sp.card] = true
		} else {
			card = pool[sp.extra]
		}
		card.Ad = w.ad
		ads[w.slot] = card
	}
	return tgMerge(cards, n, ads, used), nil
}

// tgServiceAds holds the auction of 到店服务 around a customer (TG1, §5.1):
// the places of 附近的店 in the list nearest first; a store bids with its
// main brand's plan, when it has a time to book today or tomorrow (a
// service store's "taking orders now").
func (a *App) tgServiceAds(ctx context.Context, country string, cards []MallService) ([]MallService, error) {
	in := tgAuctionIn{country: country, kind: tgServices, n: len(cards), slots: tgSlots(len(cards))}
	if len(in.slots) == 0 {
		return cards, nil
	}
	if on, err := tgOn(ctx, a.DB, country); err != nil || !on {
		return cards, err
	}
	ids := make([]int64, 0, len(cards))
	for _, s := range cards {
		if s.branch != nil {
			ids = append(ids, s.branch.ID)
		}
	}
	// the main brands with a plan at 到店服务: only those look at their diary
	// (an outlet of a head office brand: the head office's plan, §18.7)
	brandOf, chainOf := map[int64]int64{}, map[int64]int64{}
	err := rowsEach(ctx, a.DB, `SELECT br.branch_id, br.id, COALESCE(br.chain_brand_id, 0) FROM brands br
		WHERE br.branch_id = ANY($1) AND br.is_main AND br.status = 'active'
			AND EXISTS (SELECT 1 FROM tg_plans p JOIN tg_bids x ON x.plan_id = p.id AND x.kind = 'services'
				WHERE (p.brand_id = br.id AND br.chain_brand_id IS NULL OR p.chain_brand_id = br.chain_brand_id) AND p.active AND p.paused_at IS NULL)`,
		[]any{ids}, func(r pgx.Rows) error {
			var b, br, chain int64
			if err := r.Scan(&b, &br, &chain); err != nil {
				return err
			}
			brandOf[b], chainOf[b] = br, chain
			return nil
		})
	if err != nil || len(brandOf) == 0 {
		return cards, err
	}
	for i := range cards {
		s := &cards[i]
		br, ok := brandOf[s.branch.ID]
		if !ok || !s.Visit {
			continue
		}
		if len(s.Times) == 0 {
			at := shortest(slices.DeleteFunc(slices.Clone(s.items), func(it *Item) bool { return !atTime(it) || !it.Service.at(WhereVisit) }))
			if at == nil || !s.branch.takesOrders() {
				continue
			}
			f, err := a.soonest(ctx, s.branch, at, WhereVisit)
			if err != nil {
				return cards, err
			}
			if f.day == "" {
				continue
			}
		}
		sp := tgSpot{brand: br, chain: chainOf[s.branch.ID], branch: s.branch.ID, currency: s.Currency, card: i, extra: -1, rating: s.Rating,
			made: s.RatingDefault}
		if s.DistanceM != nil {
			sp.distance = *s.DistanceM
		}
		sp.r = pricing.TgReachNearby(sp.distance)
		in.spots = append(in.spots, sp)
	}
	won, err := a.tgAuction(ctx, in)
	if err != nil || len(won) == 0 {
		return cards, err
	}
	ads, used := map[int]MallService{}, map[int]bool{}
	for _, w := range won {
		sp := in.spots[w.spot]
		card := cards[sp.card]
		card.Ad = w.ad
		ads[w.slot] = card
		used[sp.card] = true
	}
	return tgMerge(cards, len(cards), ads, used), nil
}

// ---- C from the last 14 days (TG22) ----

// tgRates works C out once a UTC day, for every plan at each kind of place
// it bids at: its clicks and shows of the last 14 days (clicks of the
// store's own people and of machines left out) against its city's, or its
// country's when the city has had fewer than tgCityShowsLeast shows of
// that kind. A plan with no shows yet stays at 1.00 (no row).
func (a *App) tgRates(ctx context.Context) error {
	var due bool
	if err := a.DB.QueryRow(ctx, `SELECT rates_on IS NULL OR rates_on < (now() AT TIME ZONE 'UTC')::date FROM tg_setup`).Scan(&due); err != nil || !due {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT rates_on IS NULL OR rates_on < (now() AT TIME ZONE 'UTC')::date FROM tg_setup FOR UPDATE`).Scan(&due); err != nil || !due {
			return err
		}
		type row struct {
			plan                          int64
			kind, country, city           string
			clicks, shows, cClick, cShows int64
		}
		var rows []row
		city := map[[3]string][2]int64{}    // country, city, kind → clicks, shows
		country := map[[2]string][2]int64{} // country, kind
		// the mall's: a listing's C is its own (tgItemRates)
		err := rowsEach(ctx, tx, `WITH s AS (SELECT plan_id, kind, sum(shows)::bigint AS shows FROM tg_shows
				WHERE day >= (now() AT TIME ZONE 'UTC')::date - $1::int AND day < (now() AT TIME ZONE 'UTC')::date
					AND kind IN ('nearby', 'search', 'services') GROUP BY 1, 2),
			c AS (SELECT plan_id, kind, count(*)::bigint AS clicks FROM tg_clicks
				WHERE day >= (now() AT TIME ZONE 'UTC')::date - $1::int AND day < (now() AT TIME ZONE 'UTC')::date
				AND reason NOT IN ('staff', 'fast', 'net') GROUP BY 1, 2)
			SELECT s.plan_id, s.kind, b.country_code, b.city, COALESCE(c.clicks, 0), s.shows
			FROM s LEFT JOIN c ON c.plan_id = s.plan_id AND c.kind = s.kind
			JOIN tg_plans p ON p.id = s.plan_id JOIN branches b ON b.id = p.branch_id`, []any{tgRateDays}, func(r pgx.Rows) error {
			var x row
			if err := r.Scan(&x.plan, &x.kind, &x.country, &x.city, &x.clicks, &x.shows); err != nil {
				return err
			}
			rows = append(rows, x)
			k := [3]string{x.country, x.city, x.kind}
			v := city[k]
			city[k] = [2]int64{v[0] + x.clicks, v[1] + x.shows}
			ck := [2]string{x.country, x.kind}
			w := country[ck]
			country[ck] = [2]int64{w[0] + x.clicks, w[1] + x.shows}
			return nil
		})
		if err != nil {
			return err
		}
		for _, x := range rows {
			avg := city[[3]string{x.country, x.city, x.kind}]
			if avg[1] < tgCityShowsLeast {
				avg = country[[2]string{x.country, x.kind}]
			}
			c := pricing.TgClickRate(x.clicks, x.shows, avg[0], avg[1])
			if _, err := tx.Exec(ctx, `INSERT INTO tg_rates (plan_id, kind, clicks, shows, city_clicks, city_shows, c, day)
				VALUES ($1, $2, $3, $4, $5, $6, $7, (now() AT TIME ZONE 'UTC')::date)
				ON CONFLICT (plan_id, kind) DO UPDATE SET clicks = EXCLUDED.clicks, shows = EXCLUDED.shows, city_clicks = EXCLUDED.city_clicks,
					city_shows = EXCLUDED.city_shows, c = EXCLUDED.c, day = EXCLUDED.day`,
				x.plan, x.kind, x.clicks, x.shows, avg[0], avg[1], c); err != nil {
				return err
			}
		}
		// a plan not shown in the 14 days goes back to 1.00
		if _, err := tx.Exec(ctx, `DELETE FROM tg_rates WHERE day < (now() AT TIME ZONE 'UTC')::date`); err != nil {
			return err
		}
		if err := tgItemRates(ctx, tx); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE tg_setup SET rates_on = (now() AT TIME ZONE 'UTC')::date`)
		return err
	})
}
