package app

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// What is kept of each paste and what the platform sees of it
// (docs/ADDRESS_PASTE_DESIGN.md sections 9 and 12, Q8). The words pasted
// are never kept and never logged: only which fields were found, which the
// rules were not sure of, whether the model was asked, how long it took and
// which fields the person changed before saving. When a customer says it
// was read wrong ("识别得不对") the words, how they were read and what the
// customer saved in the end are sealed for 7 days (the "paste" keys), for
// the platform to look at and make into one of its cases.

// pasteReportDays: a report is deleted so long after it was made
const pasteReportDays = 7

// pasteFieldNames are the fields a paste fills, as the stats name them.
var pasteFieldNames = []string{"name", "phone", "address", "unit", "note"}

// pasteRun is one reading: its row, whether it is the paste read again,
// what came of the model, and when it began.
type pasteRun struct {
	id      int64
	again   bool
	state   string
	modelMs int
	start   time.Time
}

// cleanSaid keeps the parts the model said that a page may send back.
func cleanSaid(in []PasteForce) []PasteForce {
	out := []PasteForce{}
	for _, f := range in {
		if k, ok := PasteKinds[f.Kind]; ok && k != kDrop && f.At[0] >= 0 && f.At[0] < f.At[1] && len(out) < 40 {
			out = append(out, f)
		}
	}
	return out
}

// readPaste reads a paste by the rules and, when the page asks for it and
// the rules are not sure, by the model too (section 8). The paste's row is
// made (or found again: a part said to be another kind, the model asked)
// before the model is asked, so that its call is traced to it.
func (a *App) readPaste(ctx context.Context, who pasteWho, ask PasteAsk, in pasteIn) (*PasteResult, pasteRun, error) {
	run := pasteRun{start: time.Now()}
	in.Said = cleanSaid(ask.Said)
	r := parsePaste(in)
	id, err := a.pasteRowOf(ctx, who, ask.ParseID)
	if err != nil {
		return nil, run, err
	}
	if id == 0 {
		err = a.DB.QueryRow(ctx, `INSERT INTO address_parses (source, customer_id, branch_id, country, lang, chars)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, who.Source, nullID(who.CustomerID), nullID(who.BranchID), in.Country,
			pasteLang(in.Text), r.N).Scan(&id)
		if err != nil {
			return nil, run, err
		}
	} else {
		run.again = !ask.Model
	}
	run.id = id
	if doubt := pasteDoubt(r, who); doubt != "" {
		set, err := a.pasteSettings(ctx)
		if err != nil {
			return nil, run, err
		}
		if model := a.pasteModel(set); model != "" {
			if ask.Model {
				ok, err := a.pasteQuota(ctx, set, who, true)
				if err != nil {
					return nil, run, err
				}
				if !ok {
					run.state = "limit"
				} else {
					t := time.Now()
					said, state := a.askPasteModel(ctx, model, in.Text, in.Country, who, id)
					run.state, run.modelMs = state, int(time.Since(t).Milliseconds())
					if said = saidFor(doubt, said); len(said) == 0 && state == "ok" {
						run.state = "none"
					}
					if len(said) > 0 {
						in.Said = said
						cut := r.Cut
						r = parsePaste(in)
						r.Cut = cut
					}
				}
			} else if r.More, err = a.pasteQuota(ctx, set, who, false); err != nil {
				return nil, run, err
			}
		}
	}
	r.Said, r.Model, r.ParseID = in.Said, run.state, id
	return r, run, nil
}

// pasteRowOf is the row of a paste read before by the same person (within a
// day), 0 when there is none.
func (a *App) pasteRowOf(ctx context.Context, who pasteWho, id int64) (int64, error) {
	if id <= 0 {
		return 0, nil
	}
	err := a.DB.QueryRow(ctx, `SELECT id FROM address_parses WHERE id=$1 AND source=$2 AND coalesce(customer_id, 0)=$3
		AND ($2 = 'customer' OR branch_id=$4) AND at > now() - interval '1 day'`, id, who.Source, who.CustomerID, who.BranchID).Scan(&id)
	if isNoRows(err) {
		return 0, nil
	}
	return id, err
}

// notePaste writes down what the reading found (never what it said). A
// failure is logged and passed over: the person has their reading.
func (a *App) notePaste(ctx context.Context, run pasteRun, r *PasteResult) {
	f := r.Fields
	all := map[string]*PasteField{"name": f.Name, "phone": f.Phone, "address": f.Address, "unit": f.Unit, "note": f.Note}
	found, unsure, byModel := []string{}, []string{}, []string{}
	for _, k := range pasteFieldNames {
		x := all[k]
		if x == nil || x.V == "" {
			continue
		}
		found = append(found, k)
		if !x.Sure {
			unsure = append(unsure, k)
		}
		if x.By == "model" {
			byModel = append(byModel, k)
		}
	}
	if f.Point != nil && f.Point.Lat != nil {
		found = append(found, "point")
	}
	ms := int(time.Since(run.start).Milliseconds()) - run.modelMs
	_, err := a.DB.Exec(ctx, `UPDATE address_parses SET found=$2, unsure=$3, places=$4,
		millis = CASE WHEN millis = 0 THEN $6 ELSE millis END,
		reads = reads + CASE WHEN $7 THEN 1 ELSE 0 END,
		model = CASE WHEN $8 = '' OR ($8 = 'limit' AND model <> '') THEN model ELSE $8 END,
		model_fields = CASE WHEN $8 <> '' OR $9 THEN $10 ELSE model_fields END,
		model_millis = CASE WHEN $5 > 0 THEN $5 ELSE model_millis END
		WHERE id=$1`, run.id, found, unsure, len(r.Places), run.modelMs, max(ms, 0), run.again, run.state, len(r.Said) > 0, byModel)
	if err != nil {
		log.Printf("address parse %d: stats not written: %v", run.id, err)
	}
}

// pasteLang is the language of a paste by its letters: the script most of
// them are in, Latin letters told apart as Vietnamese, French or English
// (and the rest written so).
func pasteLang(s string) string {
	n := map[string]int{}
	kana, vi, fr := 0, 0, 0
	for _, c := range s {
		switch {
		// a Chinese, Japanese or Korean character says about as much as two
		// letters: "王小虎 … PK1 Garden, 12楼1203室 到楼下打电话" is Chinese
		case unicode.In(c, unicode.Hiragana, unicode.Katakana):
			kana++
			n["zh"] += 2
		case unicode.Is(unicode.Han, c):
			n["zh"] += 2
		case unicode.Is(unicode.Hangul, c):
			n["ko"] += 2
		case unicode.Is(unicode.Thai, c):
			n["th"]++
		case unicode.Is(unicode.Arabic, c):
			n["ar"]++
		case unicode.Is(unicode.Myanmar, c):
			n["my"]++
		case unicode.Is(unicode.Khmer, c):
			n["km"]++
		case unicode.Is(unicode.Latin, c):
			n["en"]++
			switch {
			case strings.ContainsRune("ăđơưĂĐƠƯ", c) || (c >= 0x1EA0 && c <= 0x1EF9):
				vi++
			case strings.ContainsRune("àâçèéêëîïôùûüÿœÀÂÇÈÉÊËÎÏÔÙÛÜŸŒ", c):
				fr++
			}
		}
	}
	best, most := "", 0
	for _, k := range []string{"zh", "en", "th", "ar", "my", "km", "ko"} {
		if n[k] > most {
			best, most = k, n[k]
		}
	}
	switch {
	case best == "zh" && kana > 0:
		return "ja"
	case best == "en" && vi > 0:
		return "vi"
	case best == "en" && fr > 0:
		return "fr"
	}
	return best
}

// ---- saved: what was changed before saving ----

// PasteSavedIn is what the page says once the address is saved (the order
// placed, at the desk): the fields changed by hand after the paste filled
// them. Final is what the customer saved, sent only when they said the
// paste was read wrong (it goes with their report, sealed).
type PasteSavedIn struct {
	Changed []string    `json:"changed"`
	Final   *PasteFinal `json:"final"`
}

// PasteFinal is what the customer saved in the end.
type PasteFinal struct {
	Name  string `json:"name"`
	Phone string `json:"phone"`
	Place string `json:"place"`
	Unit  string `json:"unit"`
	Note  string `json:"note"`
}

func (f *PasteFinal) cut() {
	f.Name, f.Phone, f.Place = cutText(strings.TrimSpace(f.Name), 80), cutText(strings.TrimSpace(f.Phone), 30), cutText(strings.TrimSpace(f.Place), 200)
	f.Unit, f.Note = cutText(strings.TrimSpace(f.Unit), 100), cutText(strings.TrimSpace(f.Note), 300)
}

// PasteSaved notes the fields a customer changed before saving the address
// pasted.
func (a *App) PasteSaved(ctx context.Context, customerID, id int64, in PasteSavedIn) error {
	return a.pasteSaved(ctx, pasteWho{Source: "customer", CustomerID: customerID}, id, in)
}

// DeskPasteSaved notes the fields staff changed before placing the order.
func (a *App) DeskPasteSaved(ctx context.Context, branchID, id int64, in PasteSavedIn) error {
	in.Final = nil
	return a.pasteSaved(ctx, pasteWho{Source: "desk", BranchID: branchID}, id, in)
}

func (a *App) pasteSaved(ctx context.Context, who pasteWho, id int64, in PasteSavedIn) error {
	changed := []string{}
	for _, k := range in.Changed {
		if slices.Contains(pasteFieldNames, k) && !slices.Contains(changed, k) {
			changed = append(changed, k)
		}
	}
	var reported bool
	err := a.DB.QueryRow(ctx, `UPDATE address_parses SET saved_at=now(), changed=$5
		WHERE id=$1 AND source=$2 AND coalesce(customer_id, 0)=$3 AND ($2 = 'customer' OR branch_id=$4)
		AND saved_at IS NULL AND at > now() - interval '1 day' RETURNING reported`,
		id, who.Source, who.CustomerID, who.BranchID, changed).Scan(&reported)
	if isNoRows(err) {
		return ErrNotFound
	}
	if err != nil || !reported || in.Final == nil {
		return err
	}
	// what the customer saved goes with their report
	in.Final.cut()
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var rid int64
		var data []byte
		err := tx.QueryRow(ctx, `SELECT id, data FROM address_parse_reports WHERE parse_id=$1 FOR UPDATE`, id).Scan(&rid, &data)
		if isNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		var rep pasteReportData
		if err := a.openJSON(ctx, pasteReportWhat(id), data, &rep); err != nil {
			return err
		}
		rep.Final = in.Final
		sealed, err := a.sealJSON(ctx, "paste", pasteReportWhat(id), rep)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE address_parse_reports SET data=$2 WHERE id=$1`, rid, sealed)
		return err
	})
}

// ---- "识别得不对" ----

// PasteReportIn is what the page sends when the customer says the paste was
// read wrong: the words, and the parts said to be another kind (by them and
// by the model), to read it again as it was shown.
type PasteReportIn struct {
	Text  string       `json:"text"`
	Kinds []PasteForce `json:"kinds"`
	Said  []PasteForce `json:"said"`
}

// pasteReportData is what is sealed: the words, how they were read, and
// what the customer saved in the end (once they have).
type pasteReportData struct {
	Text    string       `json:"text"`
	Country string       `json:"country"`
	Lang    string       `json:"lang"`
	Kinds   []PasteForce `json:"kinds"`
	Said    []PasteForce `json:"said"`
	Fields  PasteFields  `json:"fields"`
	Alt     []PasteField `json:"alt"`
	Unused  [][2]int     `json:"unused"`
	Final   *PasteFinal  `json:"final"`
}

func pasteReportWhat(parseID int64) string {
	return "address_parse_reports:" + strconv.FormatInt(parseID, 10)
}

// pasteReportsDay: a customer may say so many pastes a day were read wrong
const pasteReportsDay = 10

var errPasteReports = Err(http.StatusTooManyRequests, "PASTE_REPORT_LIMIT", "that is enough reports for today")

// ReportPaste keeps a paste a customer says was read wrong, sealed, for 7
// days. The text is read again as it was shown, so that the platform sees
// the reading the customer saw.
func (a *App) ReportPaste(ctx context.Context, customerID, id int64, in PasteReportIn) error {
	var branchID *int64
	var country, lang string
	var reported bool
	err := a.DB.QueryRow(ctx, `SELECT branch_id, country, lang, reported FROM address_parses
		WHERE id=$1 AND source='customer' AND customer_id=$2 AND at > now() - interval '1 day'`, id, customerID).
		Scan(&branchID, &country, &lang, &reported)
	if isNoRows(err) {
		return ErrNotFound
	}
	if err != nil || reported {
		return err
	}
	ask := PasteAsk{Text: in.Text, Kinds: in.Kinds}
	if err := ask.clean(); err != nil {
		return err
	}
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM address_parse_reports WHERE customer_id=$1 AND created_at > now() - interval '1 day'`,
		customerID).Scan(&n); err != nil {
		return err
	}
	if n >= pasteReportsDay {
		return errPasteReports
	}
	pin := pasteIn{Text: ask.Text, Country: country, Force: ask.Kinds, Said: cleanSaid(in.Said)}
	if branchID != nil {
		var city, province, district string
		if err := a.DB.QueryRow(ctx, `SELECT city, province, district FROM branches WHERE id=$1`, *branchID).Scan(&city, &province, &district); err == nil {
			pin.Places = []string{city, province, district}
		}
	}
	mine, err := a.ListAddresses(ctx, customerID, "")
	if err != nil {
		return err
	}
	for _, m := range mine {
		if m.ContactName != "" {
			pin.Known = append(pin.Known, m.ContactName)
		}
	}
	r := parsePaste(pin)
	rep := pasteReportData{Text: string([]rune(ask.Text)[:min(utf8.RuneCountInString(ask.Text), pasteMax)]), Country: country, Lang: lang,
		Kinds: ask.Kinds, Said: pin.Said, Fields: r.Fields, Alt: r.Alt, Unused: r.Unused}
	if rep.Kinds == nil {
		rep.Kinds = []PasteForce{}
	}
	sealed, err := a.sealJSON(ctx, "paste", pasteReportWhat(id), rep)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO address_parse_reports (parse_id, customer_id, branch_id, data, expires_at)
			VALUES ($1, $2, $3, $4, now() + make_interval(days => $5)) ON CONFLICT (parse_id) DO NOTHING`,
			id, customerID, branchID, sealed, pasteReportDays); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE address_parses SET reported=true WHERE id=$1`, id)
		return err
	})
}

func (a *App) sealJSON(ctx context.Context, purpose, what string, v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return a.seal(ctx, purpose, what, b)
}

func (a *App) openJSON(ctx context.Context, what string, sealed []byte, v any) error {
	b, err := a.open(ctx, what, sealed)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// pasteCleanup: reports past their 7 days, the calls of days gone, the
// stats of half a year ago
var pasteCleanup = []string{
	`DELETE FROM address_parse_reports WHERE expires_at < now()`,
	`DELETE FROM address_parse_quota WHERE day < current_date - 2`,
	`DELETE FROM address_parses WHERE at < now() - interval '180 days'`,
}
