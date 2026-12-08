package app

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The platform's "粘贴识别" page (docs/ADDRESS_PASTE_DESIGN.md section 12,
// 05-admin.png): how pastes were read in the last 7 or 30 days, what was
// changed before saving (by field, by language, by country), the model's
// share and cost, the pastes customers said were read wrong, and the
// platform's own cases made from them ("加进测试集").

// PasteStats are the numbers of the page.
type PasteStats struct {
	Days     int `json:"days"`
	Total    int `json:"total"`
	Customer int `json:"customer"`
	Desk     int `json:"desk"`
	// Saved: saved after the paste (the address, the order); Unchanged:
	// saved with nothing changed by hand
	Saved     int `json:"saved"`
	Unchanged int `json:"unchanged"`
	// Model: the model asked; ModelOK: it gave something; Limited: it was
	// not asked, the day's calls used up
	Model   int     `json:"model"`
	ModelOK int     `json:"model_ok"`
	Limited int     `json:"limited"`
	CostUSD float64 `json:"cost_usd"`
	// Millis: the rules' time on average; ModelMillis: of those the model read
	Millis      int `json:"millis"`
	ModelMillis int `json:"model_millis"`
	Reported    int `json:"reported"`
	// Found: how many pastes had each field found
	Found     map[string]int `json:"found"`
	Langs     []PasteRow     `json:"langs"`
	Countries []PasteRow     `json:"countries"`
	Settings  PasteSettings  `json:"settings"`
	Cases     int            `json:"cases"`
}

// PasteRow is one language's (or country's) line: how many pastes, how many
// saved, and in how many of those each field was changed by hand.
type PasteRow struct {
	Key     string         `json:"key"`
	N       int            `json:"n"`
	Saved   int            `json:"saved"`
	Changed map[string]int `json:"changed"`
}

// AdminPasteStats are the last days' numbers (7 or 30).
func (a *App) AdminPasteStats(ctx context.Context, days int) (*PasteStats, error) {
	if days != 30 {
		days = 7
	}
	out := &PasteStats{Days: days, Found: map[string]int{}, Langs: []PasteRow{}, Countries: []PasteRow{}}
	var found [6]int
	err := a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE source='customer'), count(*) FILTER (WHERE source='desk'),
		count(saved_at), count(*) FILTER (WHERE saved_at IS NOT NULL AND cardinality(changed) = 0),
		count(*) FILTER (WHERE model IN ('ok', 'none', 'failed')), count(*) FILTER (WHERE model = 'ok'), count(*) FILTER (WHERE model = 'limit'),
		coalesce(avg(millis), 0)::int, coalesce(avg(millis + model_millis) FILTER (WHERE model IN ('ok', 'none', 'failed')), 0)::int,
		count(*) FILTER (WHERE reported),
		count(*) FILTER (WHERE 'name' = ANY(found)), count(*) FILTER (WHERE 'phone' = ANY(found)), count(*) FILTER (WHERE 'address' = ANY(found)),
		count(*) FILTER (WHERE 'unit' = ANY(found)), count(*) FILTER (WHERE 'note' = ANY(found)), count(*) FILTER (WHERE 'point' = ANY(found))
		FROM address_parses WHERE at > now() - make_interval(days => $1)`, days).
		Scan(&out.Total, &out.Customer, &out.Desk, &out.Saved, &out.Unchanged, &out.Model, &out.ModelOK, &out.Limited,
			&out.Millis, &out.ModelMillis, &out.Reported, &found[0], &found[1], &found[2], &found[3], &found[4], &found[5])
	if err != nil {
		return nil, err
	}
	for i, k := range append(append([]string{}, pasteFieldNames...), "point") {
		out.Found[k] = found[i]
	}
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(sum(cost_usd), 0)::float8 FROM ai_calls WHERE feature='address_parse'
		AND started_at > now() - make_interval(days => $1)`, days).Scan(&out.CostUSD); err != nil {
		return nil, err
	}
	for _, by := range []string{"lang", "country"} {
		rows, err := a.DB.Query(ctx, `SELECT `+by+`, count(*), count(saved_at),
			count(*) FILTER (WHERE 'name' = ANY(changed)), count(*) FILTER (WHERE 'phone' = ANY(changed)),
			count(*) FILTER (WHERE 'address' = ANY(changed)), count(*) FILTER (WHERE 'unit' = ANY(changed)),
			count(*) FILTER (WHERE 'note' = ANY(changed))
			FROM address_parses WHERE at > now() - make_interval(days => $1) GROUP BY 1 ORDER BY 2 DESC, 1`, days)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			r := PasteRow{Changed: map[string]int{}}
			var c [5]int
			if err := rows.Scan(&r.Key, &r.N, &r.Saved, &c[0], &c[1], &c[2], &c[3], &c[4]); err != nil {
				rows.Close()
				return nil, err
			}
			for i, k := range pasteFieldNames {
				r.Changed[k] = c[i]
			}
			if by == "lang" {
				out.Langs = append(out.Langs, r)
			} else {
				out.Countries = append(out.Countries, r)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	if out.Settings, err = a.pasteSettings(ctx); err != nil {
		return nil, err
	}
	err = a.DB.QueryRow(ctx, `SELECT count(*) FROM address_parse_cases`).Scan(&out.Cases)
	return out, err
}

// ---- the reports ----

// PasteReport is one paste a customer said was read wrong, opened.
type PasteReport struct {
	ID       int64     `json:"id"`
	ParseID  int64     `json:"parse_id"`
	At       time.Time `json:"at"`
	Expires  time.Time `json:"expires"`
	Customer string    `json:"customer"` // the phone, most of it hidden
	Store    string    `json:"store"`
	City     string    `json:"city"`
	Changed  []string  `json:"changed"`
	pasteReportData
	// Draft is the case it would make: the numbers in it made up
	Draft PasteCaseIn `json:"draft"`
}

// AdminPasteReports are the reports not yet past their 7 days, newest first.
func (a *App) AdminPasteReports(ctx context.Context) ([]PasteReport, error) {
	rows, err := a.DB.Query(ctx, `SELECT r.id, r.parse_id, r.created_at, r.expires_at, coalesce(c.phone, ''), coalesce(b.name, ''),
		coalesce(b.city, ''), p.changed, r.data
		FROM address_parse_reports r JOIN address_parses p ON p.id = r.parse_id
		LEFT JOIN customers c ON c.id = r.customer_id LEFT JOIN branches b ON b.id = r.branch_id
		WHERE r.expires_at > now() ORDER BY r.created_at DESC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	type row struct {
		r    PasteReport
		data []byte
	}
	var got []row
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.r.ID, &x.r.ParseID, &x.r.At, &x.r.Expires, &x.r.Customer, &x.r.Store, &x.r.City, &x.r.Changed, &x.data); err != nil {
			rows.Close()
			return nil, err
		}
		got = append(got, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []PasteReport{}
	for _, x := range got {
		r := x.r
		if err := a.openJSON(ctx, pasteReportWhat(r.ParseID), x.data, &r.pasteReportData); err != nil {
			// its key is gone: it is past keeping, whatever the row says
			continue
		}
		r.Customer = maskPhone(r.Customer)
		r.Draft = pasteDraft(r.pasteReportData)
		out = append(out, r)
	}
	return out, nil
}

// AdminDeletePasteReport deletes a report before its 7 days are up.
func (a *App) AdminDeletePasteReport(ctx context.Context, actor AdminActor, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM address_parse_reports WHERE id=$1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return adminAudit(ctx, tx, actor, "address_parse.report_delete", "address_parse_report", id, nil)
	})
}

// ---- the platform's cases ("加进测试集") ----

// PasteCaseIn is a case: the text (its numbers made up), the store's country
// and the right reading. From is the report it is made from (deleted then).
type PasteCaseIn struct {
	Text    string    `json:"text"`
	Country string    `json:"country"`
	Want    PasteWant `json:"want"`
	From    int64     `json:"from"`
}

// PasteCase is a case with how the rules read it now: Wrong says what
// differs ("" when the reading is right).
type PasteCase struct {
	ID      int64       `json:"id"`
	Lang    string      `json:"lang"`
	Country string      `json:"country"`
	Text    string      `json:"text"`
	Want    PasteWant   `json:"want"`
	AddedAt time.Time   `json:"added_at"`
	Got     PasteFields `json:"got"`
	Wrong   string      `json:"wrong"`
}

// pasteDraft is the case a report would make: every number in the text made
// up (the digits after the first four), the right reading as the customer
// saved it where they did, else as it was read.
func pasteDraft(r pasteReportData) PasteCaseIn {
	rs := []rune(r.Text)
	u16 := 0
	at := make([]int, 0, len(rs)+1)
	for _, c := range rs {
		at = append(at, u16)
		u16 += utf16Len(c)
	}
	at = append(at, u16)
	runeOf := func(u int) int {
		for i, x := range at {
			if x >= u {
				return i
			}
		}
		return len(rs)
	}
	var spans [][2]int
	if r.Fields.Phone != nil {
		spans = append(spans, r.Fields.Phone.At...)
	}
	for _, x := range r.Alt {
		spans = append(spans, x.At...)
	}
	for _, sp := range spans {
		madeUpDigits(rs[runeOf(sp[0]):runeOf(sp[1])])
	}
	text := string(rs)
	d := PasteCaseIn{Text: text, Country: r.Country, Want: PasteWant{Alt: []string{}}}
	in := pasteIn{Text: text, Country: r.Country, Force: r.Kinds}
	got := parsePaste(in)
	d.Want.Name, d.Want.Phone, d.Want.Address = fv(got.Fields.Name), fv(got.Fields.Phone), fv(got.Fields.Address)
	d.Want.Unit, d.Want.Note = fv(got.Fields.Unit), fv(got.Fields.Note)
	if got.Fields.Name != nil {
		d.Want.Title = got.Fields.Name.Title
	}
	for _, x := range got.Alt {
		d.Want.Alt = append(d.Want.Alt, x.V)
	}
	if p := got.Fields.Point; p != nil && p.Lat != nil {
		d.Want.Point = []float64{*p.Lat, *p.Lng}
	}
	if f := r.Final; f != nil {
		// what the customer saved: their name and unit and note (the place is
		// a map's name, not the words pasted)
		if f.Name != "" {
			n, title := splitTitle(f.Name)
			d.Want.Name, d.Want.Title = n, title
		}
		if f.Unit != "" || f.Note != "" {
			d.Want.Unit, d.Want.Note = f.Unit, f.Note
		}
	}
	return d
}

// madeUpDigits makes up the digits of a number after its first four.
func madeUpDigits(rs []rune) {
	const fake = "5550123456789"
	n := 0
	for i, c := range rs {
		if !unicode.IsDigit(c) {
			continue
		}
		if n >= 4 {
			rs[i] = rune(fake[(n-4)%len(fake)])
		}
		n++
	}
}

func pasteCaseWhat(id int64) string { return "address_parse_cases:" + strconv.FormatInt(id, 10) }

// AdminAddPasteCase keeps a case (sealed): its text is what the platform
// typed in, the report's numbers made up; the report it came from goes.
func (a *App) AdminAddPasteCase(ctx context.Context, actor AdminActor, in PasteCaseIn) (*PasteCase, error) {
	in.Text = strings.TrimSpace(in.Text)
	in.Country = strings.ToUpper(strings.TrimSpace(in.Country))
	if in.Text == "" || utf8.RuneCountInString(in.Text) > pasteMax {
		return nil, ErrValidation("the text of a case is 1 to 1000 characters")
	}
	if _, ok := dialCodes[in.Country]; !ok {
		return nil, ErrValidation("which country's store")
	}
	if in.Want.Alt == nil {
		in.Want.Alt = []string{}
	}
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `INSERT INTO address_parse_cases (lang, country, data, added_by) VALUES ($1, $2, '\x00', $3) RETURNING id`,
			pasteLang(in.Text), in.Country, nullID(actor.ID)).Scan(&id); err != nil {
			return err
		}
		sealed, err := a.sealJSON(ctx, "paste_case", pasteCaseWhat(id), pasteCaseData{Text: in.Text, Want: in.Want})
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE address_parse_cases SET data=$2 WHERE id=$1`, id, sealed); err != nil {
			return err
		}
		if in.From != 0 {
			if _, err := tx.Exec(ctx, `DELETE FROM address_parse_reports WHERE id=$1`, in.From); err != nil {
				return err
			}
		}
		return adminAudit(ctx, tx, actor, "address_parse.case_add", "address_parse_case", id, map[string]any{"from_report": in.From})
	})
	if err != nil {
		return nil, err
	}
	cases, err := a.pasteCases(ctx, id)
	if err != nil || len(cases) == 0 {
		return nil, err
	}
	return &cases[0], nil
}

type pasteCaseData struct {
	Text string    `json:"text"`
	Want PasteWant `json:"want"`
}

// AdminPasteCases are the platform's cases, each read by the rules as they
// are now.
func (a *App) AdminPasteCases(ctx context.Context) ([]PasteCase, error) { return a.pasteCases(ctx, 0) }

func (a *App) pasteCases(ctx context.Context, only int64) ([]PasteCase, error) {
	rows, err := a.DB.Query(ctx, `SELECT id, lang, country, added_at, data FROM address_parse_cases
		WHERE $1 = 0 OR id = $1 ORDER BY id DESC LIMIT 1000`, only)
	if err != nil {
		return nil, err
	}
	type row struct {
		c    PasteCase
		data []byte
	}
	var got []row
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.c.ID, &x.c.Lang, &x.c.Country, &x.c.AddedAt, &x.data); err != nil {
			rows.Close()
			return nil, err
		}
		got = append(got, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []PasteCase{}
	for _, x := range got {
		c := x.c
		var d pasteCaseData
		if err := a.openJSON(ctx, pasteCaseWhat(c.ID), x.data, &d); err != nil {
			return nil, err
		}
		c.Text, c.Want = d.Text, d.Want
		r := parsePaste(pasteIn{Text: c.Text, Country: c.Country, Near: storeNear(c.Country)})
		c.Got, c.Wrong = r.Fields, pasteWrong(r, c.Want)
		out = append(out, c)
	}
	return out, nil
}

// storeNear is a store's place in each country of the test sets, for short
// Plus Codes in a case (the test sets read them so too).
func storeNear(cc string) *LatLng {
	at, ok := map[string]LatLng{"CN": {31.2304, 121.4737}, "US": {37.7749, -122.4194}, "TH": {13.7563, 100.5018}, "FR": {48.8566, 2.3522},
		"AE": {25.2048, 55.2708}, "MM": {16.8409, 96.1735}, "KH": {11.5564, 104.9282}, "PH": {14.5547, 121.0244}, "SG": {1.3521, 103.8198}}[cc]
	if !ok {
		return nil
	}
	return &at
}

// AdminDeletePasteCase deletes one of the platform's cases.
func (a *App) AdminDeletePasteCase(ctx context.Context, actor AdminActor, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM address_parse_cases WHERE id=$1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return adminAudit(ctx, tx, actor, "address_parse.case_delete", "address_parse_case", id, nil)
	})
}

// PasteCaseFile is one case as the test sets have it
// (internal/app/testdata/paste-*.json.gz), for the developers.
type PasteCaseFile struct {
	Lang    string    `json:"lang"`
	Country string    `json:"country"`
	Text    string    `json:"text"`
	Want    PasteWant `json:"want"`
}

// AdminExportPasteCases are all the cases as a test set.
func (a *App) AdminExportPasteCases(ctx context.Context) ([]PasteCaseFile, error) {
	cases, err := a.pasteCases(ctx, 0)
	if err != nil {
		return nil, err
	}
	out := make([]PasteCaseFile, 0, len(cases))
	for i := len(cases) - 1; i >= 0; i-- {
		c := cases[i]
		out = append(out, PasteCaseFile{Lang: c.Lang, Country: c.Country, Text: c.Text, Want: c.Want})
	}
	return out, nil
}
