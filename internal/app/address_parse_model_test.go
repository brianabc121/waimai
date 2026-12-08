package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// Reading a pasted message, the second batch (docs/ADDRESS_PASTE_DESIGN.md
// sections 8, 9 and 12).

// pasteSettings sets the platform's switch for the test and puts it back.
func pasteSettings(t *testing.T, a *app.App, s app.PasteSettings) {
	t.Helper()
	ctx, admin := context.Background(), adminActor(t)
	_, err := a.AdminSavePasteSettings(ctx, admin, s)
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = a.AdminSavePasteSettings(ctx, admin, app.PasteSettings{Model: "claude-haiku-5-5", CustomerDay: 5, StoreDay: 200})
	})
}

type pasteRow struct {
	Source, Country, Lang, Model        string
	Found, Unsure, ModelFields, Changed []string
	Reads, Chars                        int
	Saved, Reported                     bool
}

func pasteRowOf(t *testing.T, id int64) pasteRow {
	t.Helper()
	var r pasteRow
	var saved *time.Time
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT source, country, lang, model, found, unsure, model_fields, changed, reads, chars,
		saved_at, reported FROM address_parses WHERE id=$1`, id).Scan(&r.Source, &r.Country, &r.Lang, &r.Model, &r.Found, &r.Unsure,
		&r.ModelFields, &r.Changed, &r.Reads, &r.Chars, &saved, &r.Reported))
	r.Saved = saved != nil
	return r
}

// the words pasted are nowhere in the row (section 9); its times left out
// (a time may have "555" in it)
func noWords(t *testing.T, id int64, words ...string) {
	t.Helper()
	var row string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT (to_jsonb(p) - 'at' - 'saved_at')::text FROM address_parses p WHERE id=$1`, id).Scan(&row))
	for _, w := range words {
		if strings.Contains(row, w) {
			t.Fatalf("%q is kept: %s", w, row)
		}
	}
}

// The model through a relay: only when the rules are not sure, the number
// hidden from it, what it made up dropped, the day's calls counted.
func TestPasteModelRelay(t *testing.T) {
	need(t)
	answer := `{"name":"Juan","phone":"[PHONE_1]","address":["12 Mango Street Makati","Fake Avenue 9"],"unit":[],"note":[]}`
	relay := newFakeRelay(t, func(n int, r relayReq, w http.ResponseWriter) {
		anthropicStream(w, "msg_paste", "claude-haiku-5-5", answer, 900, 60, "end_turn")
	})
	a := relayApp(t, config.Config{AIRelayBaseURL: relay.srv.URL, AIRelayAPIKey: "sk-relay-test-123456", AIRelayChatOK: true})
	ctx := context.Background()
	pasteSettings(t, a, app.PasteSettings{ModelOn: true, Model: "claude-haiku-5-5", CustomerDay: 1, StoreDay: 200})
	cust, _ := customer(t)
	text := "Hi po! Juan here 0917 555 0123 12 Mango Street Makati"

	// the rules: a number and an address, no name; the page may ask the model
	r, err := a.ParsePaste(ctx, cust, app.PasteAsk{Text: text, Country: "PH"})
	noErr(t, err)
	if !r.More || r.Model != "" || r.ParseID == 0 || r.Fields.Name != nil || relay.count() != 0 {
		t.Fatalf("first reading: more %v model %q id %d name %+v calls %d", r.More, r.Model, r.ParseID, r.Fields.Name, relay.count())
	}
	id := r.ParseID
	r, err = a.ParsePaste(ctx, cust, app.PasteAsk{Text: text, Country: "PH", ParseID: id, Model: true})
	noErr(t, err)
	if relay.count() != 1 || r.Model != "ok" || r.ParseID != id {
		t.Fatalf("asked: %d calls, %q, %d", relay.count(), r.Model, r.ParseID)
	}
	body := relay.req(1).RawBody
	if strings.Contains(body, "555 0123") || strings.Contains(body, "5550123") || !strings.Contains(body, "[PHONE_1]") {
		t.Fatalf("the number went to the model: %s", body)
	}
	// asked for the name, only the name is taken; not sure, by the model
	if r.Fields.Name == nil || r.Fields.Name.V != "Juan" || r.Fields.Name.By != "model" || r.Fields.Name.Sure {
		t.Fatalf("name %+v", r.Fields.Name)
	}
	if r.Fields.Phone == nil || r.Fields.Phone.V != "+639175550123" || len(r.Said) != 1 || r.Said[0].Kind != "name" {
		t.Fatalf("phone %+v said %v", r.Fields.Phone, r.Said)
	}
	calls := callsFor(t, "feature='address_parse' AND ref_kind='paste' AND ref_id=$1", id)
	if len(calls) != 1 || calls[0].ActorKind != "system" || calls[0].Detail == "" || calls[0].Status != "ok" {
		t.Fatalf("calls %+v", calls)
	}
	// read again with a part marked: what the model said comes back from the page; no call
	r, err = a.ParsePaste(ctx, cust, app.PasteAsk{Text: text, Country: "PH", ParseID: id, Said: r.Said,
		Kinds: []app.PasteForce{{At: [2]int{0, 6}, Kind: "none"}}})
	noErr(t, err)
	if relay.count() != 1 || r.More || r.Fields.Name == nil || r.Fields.Name.V != "Juan" {
		t.Fatalf("again: %d calls, more %v, name %+v", relay.count(), r.More, r.Fields.Name)
	}
	row := pasteRowOf(t, id)
	if row.Model != "ok" || len(row.ModelFields) != 1 || row.ModelFields[0] != "name" || row.Reads != 2 || row.Lang != "en" || row.Country != "PH" {
		t.Fatalf("row %+v", row)
	}
	noWords(t, id, "Juan", "Mango", "0917", "555 0123", "5550123")
	// the customer's one call of the day is used: the rules' reading stands
	r2, err := a.ParsePaste(ctx, cust, app.PasteAsk{Text: text + " ", Country: "PH"})
	noErr(t, err)
	if r2.More {
		t.Fatal("more after the day's calls")
	}
	r2, err = a.ParsePaste(ctx, cust, app.PasteAsk{Text: text + " ", Country: "PH", ParseID: r2.ParseID, Model: true})
	noErr(t, err)
	if r2.Model != "limit" || relay.count() != 1 {
		t.Fatalf("limit: %q, %d calls", r2.Model, relay.count())
	}

	// what the model says that is not in the text is dropped
	answer = `{"name":"Maria","phone":"","address":["Fake Avenue 9"],"unit":[],"note":[]}`
	other, _ := customer(t)
	r, err = a.ParsePaste(ctx, other, app.PasteAsk{Text: text, Country: "PH"})
	noErr(t, err)
	r, err = a.ParsePaste(ctx, other, app.PasteAsk{Text: text, Country: "PH", ParseID: r.ParseID, Model: true})
	noErr(t, err)
	if r.Model != "none" || r.Fields.Name != nil || relay.count() != 2 {
		t.Fatalf("made up: %q %+v %d", r.Model, r.Fields.Name, relay.count())
	}
	// someone else's paste number is a new paste
	r, err = a.ParsePaste(ctx, cust, app.PasteAsk{Text: text, Country: "PH", ParseID: r.ParseID})
	noErr(t, err)
	if r.ParseID == 0 || pasteRowOf(t, r.ParseID).Reads != 1 {
		t.Fatalf("another's number: %d", r.ParseID)
	}
}

// Without a line marked for customers' words the model is not asked.
func TestPasteModelNoChatLine(t *testing.T) {
	need(t)
	relay := newFakeRelay(t, func(n int, r relayReq, w http.ResponseWriter) {
		anthropicStream(w, "msg_paste", "claude-haiku-5-5", `{}`, 10, 10, "end_turn")
	})
	a := relayApp(t, config.Config{AIRelayBaseURL: relay.srv.URL, AIRelayAPIKey: "sk-relay-test-123456"})
	pasteSettings(t, a, app.PasteSettings{ModelOn: true, Model: "claude-haiku-5-5", CustomerDay: 5, StoreDay: 200})
	cust, _ := customer(t)
	ctx := context.Background()
	s, err := a.AdminPasteSettings(ctx)
	noErr(t, err)
	if s.ChatLine {
		t.Fatal("a line for chats")
	}
	r, err := a.ParsePaste(ctx, cust, app.PasteAsk{Text: "Hi po! Juan here 0917 555 0123 12 Mango Street Makati", Country: "PH"})
	noErr(t, err)
	if r.More {
		t.Fatal("more without a line")
	}
	r, err = a.ParsePaste(ctx, cust, app.PasteAsk{Text: "Hi po! Juan here 0917 555 0123 12 Mango Street Makati", Country: "PH", ParseID: r.ParseID, Model: true})
	noErr(t, err)
	if r.Model != "" || relay.count() != 0 {
		t.Fatalf("asked: %q %d", r.Model, relay.count())
	}
}

// "识别得不对": the words sealed for 7 days, what the customer saved with
// them, the platform's page, a case made of it with its numbers made up,
// deleted when the days are up.
func TestPasteReportAndCases(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	before, err := a.AdminPasteStats(ctx, 7)
	noErr(t, err)
	cust, _ := customer(t)
	text := "Ate Joy 0917 555 0188\nUnit 5 Bldg C Mango Residences, Makati\nleave it at the guard"
	r, err := a.ParsePaste(ctx, cust, app.PasteAsk{Text: text, Country: "PH"})
	noErr(t, err)
	id := r.ParseID
	if r.More || r.Model != "" {
		t.Fatalf("model off: %v %q", r.More, r.Model)
	}
	other, _ := customer(t)
	wantCode(t, a.ReportPaste(ctx, other, id, app.PasteReportIn{Text: text}), "NOT_FOUND")
	wantCode(t, a.PasteSaved(ctx, other, id, app.PasteSavedIn{}), "NOT_FOUND")
	noErr(t, a.ReportPaste(ctx, cust, id, app.PasteReportIn{Text: text}))
	noErr(t, a.ReportPaste(ctx, cust, id, app.PasteReportIn{Text: text})) // once is enough
	var sealed []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT data FROM address_parse_reports WHERE parse_id=$1`, id).Scan(&sealed))
	if strings.Contains(string(sealed), "Mango") || strings.Contains(string(sealed), "0188") {
		t.Fatal("the report is not sealed")
	}
	noErr(t, a.PasteSaved(ctx, cust, id, app.PasteSavedIn{Changed: []string{"unit", "bogus", "unit", "name"},
		Final: &app.PasteFinal{Name: "Joy", Phone: "+639175550188", Place: "Mango Residences", Unit: "Unit 5, Bldg C", Note: "leave it at the guard"}}))
	wantCode(t, a.PasteSaved(ctx, cust, id, app.PasteSavedIn{}), "NOT_FOUND") // saved once
	row := pasteRowOf(t, id)
	if !row.Saved || !row.Reported || strings.Join(row.Changed, ",") != "unit,name" || strings.Join(row.Found, ",") != "name,phone,address,unit,note" {
		t.Fatalf("row %+v", row)
	}
	noWords(t, id, "Joy", "Mango", "0917", "0188", "guard")

	reps, err := a.AdminPasteReports(ctx)
	noErr(t, err)
	var rep *app.PasteReport
	for i := range reps {
		if reps[i].ParseID == id {
			rep = &reps[i]
		}
	}
	if rep == nil || rep.Text != text || rep.Final == nil || rep.Final.Unit != "Unit 5, Bldg C" || !strings.Contains(rep.Customer, "•") ||
		rep.Fields.Phone == nil || rep.Expires.Sub(rep.At) < 6*24*time.Hour {
		t.Fatalf("report %+v", rep)
	}
	if strings.Contains(rep.Draft.Text, "555 0188") || rep.Draft.Want.Phone != "+639175550123" || rep.Draft.Want.Unit != "Unit 5, Bldg C" {
		t.Fatalf("draft %+v", rep.Draft)
	}
	after, err := a.AdminPasteStats(ctx, 7)
	noErr(t, err)
	if after.Total-before.Total != 1 || after.Customer-before.Customer != 1 || after.Saved-before.Saved != 1 || after.Reported-before.Reported != 1 ||
		after.Unchanged != before.Unchanged || after.Found["unit"]-before.Found["unit"] != 1 {
		t.Fatalf("stats %+v → %+v", before, after)
	}
	en := func(s *app.PasteStats) app.PasteRow {
		for _, r := range s.Langs {
			if r.Key == "en" {
				return r
			}
		}
		return app.PasteRow{}
	}
	if e0, e1 := en(before), en(after); e1.Changed["unit"]-e0.Changed["unit"] != 1 || e1.Changed["phone"] != e0.Changed["phone"] {
		t.Fatalf("en %+v → %+v", e0, e1)
	}

	// a case made of it: the report goes, the case is read by the rules as they are
	_, err = a.AdminAddPasteCase(ctx, adminActor(t), app.PasteCaseIn{Text: rep.Draft.Text, Country: "XX", Want: rep.Draft.Want})
	wantCode(t, err, "VALIDATION")
	c, err := a.AdminAddPasteCase(ctx, adminActor(t), app.PasteCaseIn{Text: rep.Draft.Text, Country: "PH", Want: rep.Draft.Want, From: rep.ID})
	noErr(t, err)
	if c.Wrong == "" || !strings.Contains(c.Wrong, "unit") {
		t.Fatalf("the customer's unit is not the rules': %+v", c)
	}
	var n int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM address_parse_reports WHERE parse_id=$1`, id).Scan(&n))
	if n != 0 {
		t.Fatal("the report is still there")
	}
	files, err := a.AdminExportPasteCases(ctx)
	noErr(t, err)
	if len(files) == 0 || files[len(files)-1].Text != rep.Draft.Text || files[len(files)-1].Country != "PH" {
		t.Fatalf("export %+v", files)
	}
	noErr(t, a.AdminDeletePasteCase(ctx, adminActor(t), c.ID))
	wantCode(t, a.AdminDeletePasteCase(ctx, adminActor(t), c.ID), "NOT_FOUND")

	// 7 days on, the report is gone
	r, err = a.ParsePaste(ctx, cust, app.PasteAsk{Text: text + "\n", Country: "PH"})
	noErr(t, err)
	noErr(t, a.ReportPaste(ctx, cust, r.ParseID, app.PasteReportIn{Text: text + "\n"}))
	_, err = a.DB.Exec(ctx, `UPDATE address_parse_reports SET expires_at = now() - interval '1 minute' WHERE parse_id=$1`, r.ParseID)
	noErr(t, err)
	noErr(t, a.Cleanup(ctx))
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM address_parse_reports WHERE parse_id=$1`, r.ParseID).Scan(&n))
	if n != 0 {
		t.Fatal("kept past 7 days")
	}
}

// The order desk: its pastes counted to the store, the model's calls of the
// store's day, what staff changed before placing the order.
func TestPasteDesk(t *testing.T) {
	a := need(t)
	s := newStore(t, false)
	ctx := context.Background()
	pasteSettings(t, a, app.PasteSettings{ModelOn: true, Model: "stub", CustomerDay: 5, StoreDay: 1})
	text := "Juan here\n0917 555 0123\n12 Mango Street, Makati"
	var brand int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM brands WHERE branch_id=$1 AND is_main`, s.branchID).Scan(&brand))
	r, err := a.DeskParsePaste(ctx, s.branchID, 0, app.PasteAsk{Text: text, BrandID: brand})
	noErr(t, err)
	if !r.More {
		t.Fatal("words left: the model may be asked")
	}
	r, err = a.DeskParsePaste(ctx, s.branchID, 0, app.PasteAsk{Text: text, BrandID: brand, ParseID: r.ParseID, Model: true})
	noErr(t, err)
	// the tests' stand-in model: a short line first is the name
	if r.Model != "ok" || r.Fields.Name == nil || r.Fields.Name.V != "Juan here" || r.Fields.Name.By != "model" || r.Fields.Address == nil ||
		r.Fields.Address.By != "model" || r.Fields.Address.Sure {
		t.Fatalf("model %q %+v %+v", r.Model, r.Fields.Name, r.Fields.Address)
	}
	id := r.ParseID
	wantCode(t, a.DeskPasteSaved(ctx, s.branchID+1, id, app.PasteSavedIn{}), "NOT_FOUND")
	noErr(t, a.DeskPasteSaved(ctx, s.branchID, id, app.PasteSavedIn{Changed: []string{"name"}, Final: &app.PasteFinal{Name: "x"}}))
	row := pasteRowOf(t, id)
	if row.Source != "desk" || !row.Saved || strings.Join(row.Changed, ",") != "name" || strings.Join(row.ModelFields, ",") != "name,address" {
		t.Fatalf("row %+v", row)
	}
	// the store's one call of the day is used
	r, err = a.DeskParsePaste(ctx, s.branchID, 0, app.PasteAsk{Text: text + " ", BrandID: brand})
	noErr(t, err)
	if r.More {
		t.Fatal("more after the store's calls")
	}
}
