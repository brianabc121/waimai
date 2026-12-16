package app

import (
	"context"
	_ "embed"
	"encoding/json"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// Texts the server sends itself, in every language (docs/I18N_DESIGN.md §10):
// SMS, push reminders. They ship in systexts/texts.json; the platform's
// language page lists them (keys "sys.…") and its corrections win.

//go:embed systexts/texts.json
var sysTextsJSON []byte

var sysTexts = func() map[string]map[string]string {
	m := map[string]map[string]string{}
	if err := json.Unmarshal(sysTextsJSON, &m); err != nil {
		panic("systexts: " + err.Error())
	}
	return m
}()

// sysFixCache keeps each language's corrections for a minute.
type sysFixCache struct {
	mu sync.Mutex
	m  map[string]sysFixes
}

type sysFixes struct {
	at    time.Time
	texts map[string]string
}

// sysFix reads the corrections through q: inside a transaction that is the
// transaction itself, so that a cold cache never waits for a second
// connection while holding the first.
func (a *App) sysFix(ctx context.Context, q Querier, lang string) map[string]string {
	c := a.fixed
	if c == nil {
		return nil
	}
	c.mu.Lock()
	f, ok := c.m[lang]
	c.mu.Unlock()
	if ok && time.Since(f.at) < time.Minute {
		return f.texts
	}
	texts, err := readSysFixes(ctx, q, lang)
	if err != nil {
		// not kept: the next text reads them again; till then the ones read
		// last, if any (review 5b80f72 B28b-13)
		log.Printf("system texts: the corrections in %s: %v", lang, err)
		if ok {
			return f.texts
		}
		return nil
	}
	c.mu.Lock()
	if c.m == nil {
		c.m = map[string]sysFixes{}
	}
	c.m[lang] = sysFixes{at: time.Now(), texts: texts}
	c.mu.Unlock()
	return texts
}

// readSysFixes reads a language's corrections; in a transaction under a
// savepoint, so that a read that fails does not spoil the caller's
// transaction.
func readSysFixes(ctx context.Context, q Querier, lang string) (map[string]string, error) {
	if tx, ok := q.(pgx.Tx); ok {
		sp, err := tx.Begin(ctx)
		if err != nil {
			return nil, err
		}
		texts, err := readSysFixesIn(ctx, sp, lang)
		if err != nil {
			_ = sp.Rollback(ctx)
			return nil, err
		}
		return texts, sp.Commit(ctx)
	}
	return readSysFixesIn(ctx, q, lang)
}

func readSysFixesIn(ctx context.Context, q Querier, lang string) (map[string]string, error) {
	texts := map[string]string{}
	// the offer texts are the pages' own (offer_text.go): their corrections count too
	rows, err := q.Query(ctx, `SELECT key, text FROM ui_translations WHERE lang=$1 AND (key LIKE 'sys.%' OR key = ANY($2::text[]))`, lang, offerKeys())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, t string
		if err := rows.Scan(&k, &t); err != nil {
			return nil, err
		}
		texts[k] = t
	}
	return texts, rows.Err()
}

// sysText is a system text in lang (English when the language is unknown),
// with {name} filled in from args.
func (a *App) sysText(ctx context.Context, lang, key string, args ...string) string {
	return a.sysTextIn(ctx, a.DB, lang, key, args...)
}

// sysTextIn is sysText for code that already holds a transaction.
func (a *App) sysTextIn(ctx context.Context, q Querier, lang, key string, args ...string) string {
	if !IsLang(lang) {
		lang = "en"
	}
	s, ok := a.sysFix(ctx, q, lang)[key]
	if !ok {
		s = sysTexts[key][lang]
	}
	if s == "" {
		s = sysTexts[key]["en"]
	}
	// in one pass: what one argument puts in is not read for another's
	// {name} (review 5b80f72 B28b-12)
	pairs := make([]string, 0, len(args))
	for i := 0; i+1 < len(args); i += 2 {
		pairs = append(pairs, "{"+args[i]+"}", args[i+1])
	}
	if len(pairs) == 0 {
		return s
	}
	return strings.NewReplacer(pairs...).Replace(s)
}
