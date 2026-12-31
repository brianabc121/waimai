package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// What the staff and the platform see of the message assistant and what
// they do with it (docs/MESSAGE_ASSISTANT_DESIGN.md §7, §8, §9).

// ThreadAssist is a conversation's latest inquiry, as a list shows it: the
// assistant asking, a need waiting, someone handling it, or answered.
type ThreadAssist struct {
	Case    int64  `json:"case"`
	Status  string `json:"status"`
	Intent  string `json:"intent"`
	Urgent  bool   `json:"urgent"`
	Title   string `json:"title,omitempty"`
	TakenBy string `json:"taken_by,omitempty"`
}

// threadAssists finds the latest inquiry of each conversation listed. A done
// inquiry shows nothing, nor one the assistant answered more than a day ago.
func (a *App) threadAssists(ctx context.Context, kind string, ids []int64) (map[int64]*ThreadAssist, error) {
	out := map[int64]*ThreadAssist{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := a.DB.Query(ctx, `SELECT DISTINCT ON (c.thread_id) c.thread_id, c.id, c.status, c.intent, c.urgent,
			c.summary, COALESCE(NULLIF(u.display_name,''), u.username, ''), c.started_at
		FROM assist_cases c LEFT JOIN users u ON u.id=c.taken_by
		WHERE c.kind=$1 AND c.thread_id = ANY($2::bigint[]) ORDER BY c.thread_id, c.id DESC`, kind, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var thread int64
		var at time.Time
		t := &ThreadAssist{}
		var summary []byte
		if err := rows.Scan(&thread, &t.Case, &t.Status, &t.Intent, &t.Urgent, &summary, &t.TakenBy, &at); err != nil {
			return nil, err
		}
		if s := a.openCase(ctx, "summary", t.Case, summary); len(s) > 0 {
			var card struct {
				Title string `json:"title"`
			}
			_ = json.Unmarshal(s, &card)
			t.Title = card.Title
		}
		if t.Status == caseDone || (t.Status == caseAnswered && time.Since(at) > 24*time.Hour) {
			continue
		}
		out[thread] = t
	}
	return out, rows.Err()
}

// assistListFilter narrows a list to conversations with a need waiting, or
// the assistant asking; t is the thread's alias.
func assistListFilter(kind string, need, bot bool) string {
	where := ""
	if need {
		where += ` AND EXISTS (SELECT 1 FROM assist_cases ac WHERE ac.kind='` + kind + `' AND ac.thread_id=t.id AND ac.status='pending')`
	}
	if bot {
		where += ` AND EXISTS (SELECT 1 FROM assist_cases ac WHERE ac.kind='` + kind + `' AND ac.thread_id=t.id AND ac.status IN ('active','confirming'))`
	}
	return where
}

// assistFirstOrder puts the conversations with a need waiting first, the
// urgent ones on top.
func assistFirstOrder(kind string) string { return assistFirst(kind) + ` DESC NULLS LAST` }

// assistFirst is 2 for an urgent need waiting in a conversation (t), 1 for
// another, else NULL.
func assistFirst(kind string) string {
	return `(SELECT max(CASE WHEN ac.urgent THEN 2 ELSE 1 END) FROM assist_cases ac WHERE ac.kind='` + kind +
		`' AND ac.thread_id=t.id AND ac.status='pending')`
}

// AssistNeeds is the number of needs waiting at a store, for the menu and
// the line across the top.
type AssistNeeds struct {
	Pending int    `json:"pending"`
	Urgent  int    `json:"urgent"`
	Latest  int64  `json:"latest"` // the latest need's inquiry
	Intent  string `json:"intent"` // its kind
}

func (a *App) StoreNeeds(ctx context.Context, branchID int64) (*AssistNeeds, error) {
	n := &AssistNeeds{}
	err := a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE urgent), COALESCE(max(id), 0),
			COALESCE((SELECT intent FROM assist_cases WHERE kind='store' AND branch_id=$1 AND status='pending' ORDER BY id DESC LIMIT 1), '')
		FROM assist_cases WHERE kind='store' AND branch_id=$1 AND status='pending'`, branchID).Scan(&n.Pending, &n.Urgent, &n.Latest, &n.Intent)
	return n, err
}

// ---- one conversation's inquiries ----

// AssistCaseView is an inquiry as the desk shows it.
type AssistCaseView struct {
	ID            int64          `json:"id"`
	Kind          string         `json:"kind"`
	Status        string         `json:"status"`
	Intent        string         `json:"intent"`
	Urgent        bool           `json:"urgent"`
	Lang          string         `json:"lang"`
	HandoffReason string         `json:"handoff_reason"`
	Confirmed     *bool          `json:"confirmed"`
	Turns         int            `json:"turns"`
	Fields        []AssistField  `json:"fields"`
	Summary       *assistSummary `json:"summary"`
	StartedAt     time.Time      `json:"started_at"`
	HandedAt      *time.Time     `json:"handed_at"`
	TakenBy       string         `json:"taken_by,omitempty"`
	TakenAt       *time.Time     `json:"taken_at"`
	DoneBy        string         `json:"done_by,omitempty"`
	DoneAt        *time.Time     `json:"done_at"`
	Rating        string         `json:"rating,omitempty"`
	FirstReplyMs  *int           `json:"first_reply_ms"`
	// Msgs is what the chat pages know the source messages by: this
	// system's id → the sender's own id (the "original words" link).
	Msgs map[string]string `json:"msgs"`
	// for the platform's lists
	ThreadID int64  `json:"thread_id,omitempty"`
	Store    string `json:"store,omitempty"`
	Party    string `json:"party,omitempty"`
}

const assistViewCols = `c.id, c.kind, c.status, c.intent, c.urgent, c.lang, c.handoff_reason, c.confirmed, c.turns, c.fields, c.summary,
	c.started_at, c.handed_at, COALESCE(NULLIF(tu.display_name,''), tu.username, ''), c.taken_at,
	COALESCE(NULLIF(du.display_name,''), du.username, ''), c.done_at, COALESCE(c.rating, ''), c.first_reply_ms, c.thread_id,
	COALESCE(b.name, ''), c.party`

const assistViewFrom = ` FROM assist_cases c LEFT JOIN users tu ON tu.id=c.taken_by LEFT JOIN users du ON du.id=c.done_by
	LEFT JOIN branches b ON b.id=c.branch_id`

func (a *App) scanAssistView(ctx context.Context, row pgx.Row) (AssistCaseView, error) {
	var v AssistCaseView
	var fields, summary []byte
	err := row.Scan(&v.ID, &v.Kind, &v.Status, &v.Intent, &v.Urgent, &v.Lang, &v.HandoffReason, &v.Confirmed, &v.Turns, &fields, &summary,
		&v.StartedAt, &v.HandedAt, &v.TakenBy, &v.TakenAt, &v.DoneBy, &v.DoneAt, &v.Rating, &v.FirstReplyMs, &v.ThreadID, &v.Store, &v.Party)
	if err != nil {
		return v, err
	}
	// sealed (assist_seal.go)
	_ = json.Unmarshal(a.openCase(ctx, "fields", v.ID, fields), &v.Fields)
	if v.Fields == nil {
		v.Fields = []AssistField{}
	}
	if s := a.openCase(ctx, "summary", v.ID, summary); len(s) > 0 && string(s) != "null" {
		v.Summary = &assistSummary{}
		_ = json.Unmarshal(s, v.Summary)
	}
	v.Msgs = map[string]string{}
	return v, nil
}

func (a *App) assistViews(ctx context.Context, where string, args ...any) ([]AssistCaseView, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+assistViewCols+assistViewFrom+` WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (AssistCaseView, error) { return a.scanAssistView(ctx, r) })
	if err != nil {
		return nil, err
	}
	// the source messages' own ids
	byKind := map[string][]int64{}
	for _, v := range out {
		for _, f := range v.Fields {
			byKind[v.Kind] = append(byKind[v.Kind], f.Src...)
		}
		if v.Summary != nil {
			for _, f := range v.Summary.Fields {
				byKind[v.Kind] = append(byKind[v.Kind], f.Src...)
			}
		}
	}
	ids := map[string]map[int64]string{}
	for kind, list := range byKind {
		ids[kind] = map[int64]string{}
		rows, err := a.DB.Query(ctx, fmt.Sprintf(`SELECT id, client_msg_id FROM %s WHERE id = ANY($1::bigint[])`, msgTable(kind)), list)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var cm string
			if rows.Scan(&id, &cm) == nil && cm != "" {
				ids[kind][id] = cm
			}
		}
		rows.Close()
	}
	for i := range out {
		v := &out[i]
		add := func(fs []AssistField) {
			for _, f := range fs {
				for _, s := range f.Src {
					if cm, ok := ids[v.Kind][s]; ok {
						v.Msgs[strconv.FormatInt(s, 10)] = cm
					}
				}
			}
		}
		add(v.Fields)
		if v.Summary != nil {
			add(v.Summary.Fields)
		}
	}
	return out, nil
}

// StoreChatCases lists a conversation's inquiries, the latest first: the
// card on top and the history on the side (§7.1).
func (a *App) StoreChatCases(ctx context.Context, branchID, customerID int64) ([]AssistCaseView, error) {
	return a.assistViews(ctx, `c.kind='store' AND c.thread_id = (SELECT id FROM chat_threads WHERE branch_id=$1 AND customer_id=$2)
		ORDER BY c.id DESC LIMIT 20`, branchID, customerID)
}

// SupportCases is the same for a platform support conversation.
func (a *App) SupportCases(ctx context.Context, party string) ([]AssistCaseView, error) {
	return a.assistViews(ctx, `c.kind='support' AND c.thread_id = (SELECT id FROM support_threads WHERE party=$1) ORDER BY c.id DESC LIMIT 20`, party)
}

// ---- what the staff do ----

// AssistAction is take, done, resume or feedback.
type AssistAction struct {
	Do     string `json:"do"`
	Rating string `json:"rating"` // good, bad (feedback)
	// Note is the correction written with a "not right" rating: the
	// assistant learns from it (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7.1 ③).
	Note string `json:"note"`
}

// ActOnAssistCase does what a member of staff (or the platform, kind
// support) chose on an inquiry's card. branchID scopes a store's.
func (a *App) ActOnAssistCase(ctx context.Context, kind string, branchID, caseID, userID int64, in AssistAction) (*AssistCaseView, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		c, err := a.loadAssistCase(ctx, tx, caseID, true)
		if isNoRows(err) || (err == nil && (c.Kind != kind || (kind == "store" && c.BranchID != branchID))) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var tag pgconn.CommandTag
		switch in.Do {
		case "take":
			tag, err = tx.Exec(ctx, `UPDATE assist_cases SET status='handling', taken_by=$2, taken_at=now(), updated_at=now(),
					handoff_reason = CASE WHEN status IN ('active','confirming') THEN 'staff' ELSE handoff_reason END,
					handed_at = COALESCE(handed_at, now())
				WHERE id=$1 AND status IN ('active','confirming','pending','handling')`, caseID, userID)
			if err == nil && tag.RowsAffected() > 0 && len(c.Summary) == 0 {
				err = enqueue(ctx, tx, "assist_summary", assistJob{Case: caseID})
			}
		case "done":
			tag, err = tx.Exec(ctx, `UPDATE assist_cases SET status='done', done_by=$2, done_at=now(), updated_at=now(),
					taken_by = COALESCE(taken_by, $2), taken_at = COALESCE(taken_at, now())
				WHERE id=$1 AND status <> 'done'`, caseID, userID)
			if err == nil && tag.RowsAffected() > 0 && kind == "store" && a.learnOn() {
				// done: learn from it now rather than in ten minutes
				err = enqueue(ctx, tx, "assist_learn", assistJob{Case: caseID})
			}
			if err == nil && tag.RowsAffected() > 0 && c.CustomerID != 0 && a.memoryOn() {
				// and note what the customer said of themselves
				err = enqueue(ctx, tx, "assist_memory", assistJob{Case: caseID})
			}
		case "resume":
			// the staff give it back to the assistant (§7.3)
			tag, err = tx.Exec(ctx, `UPDATE assist_cases SET status='active', taken_by=NULL, taken_at=NULL, waited=true, summary=NULL,
					handoff_reason='', handed_at=NULL, updated_at=now()
				WHERE id=$1 AND status IN ('pending','handling')`, caseID)
			if err == nil && tag.RowsAffected() > 0 {
				// the customer's words nobody answered get the assistant's
				// answer now, not the "unavailable" of the clock (review 5b80f72 B22a-9)
				var latest int64
				err = tx.QueryRow(ctx, fmt.Sprintf(`SELECT COALESCE((SELECT id FROM %s WHERE assist_case_id=$1 AND %s ORDER BY id DESC LIMIT 1), 0)`,
					msgTable(kind), customerSide(kind)), caseID).Scan(&latest)
				var answered bool
				if err == nil && latest != 0 {
					err = tx.QueryRow(ctx, fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s WHERE thread_id=$1 AND id > $2 AND NOT (%s))`,
						msgTable(kind), customerSide(kind)), c.ThreadID, latest).Scan(&answered)
				}
				if err == nil && latest != 0 && !answered {
					err = enqueue(ctx, tx, "assist_reply", assistJob{Case: caseID, Msg: latest})
				}
			}
		case "feedback":
			if in.Rating != "good" && in.Rating != "bad" {
				return ErrValidation("rating must be good or bad")
			}
			note := strings.TrimSpace(in.Note)
			if in.Rating != "bad" {
				note = ""
			}
			if utf8.RuneCountInString(note) > 500 {
				return ErrValidation("the correction has 500 characters at most")
			}
			tag, err = tx.Exec(ctx, `UPDATE assist_cases SET rating=$2, rated_by=$3, rated_at=now(), rating_note=$4 WHERE id=$1`,
				caseID, in.Rating, userID, note)
			if err == nil && tag.RowsAffected() > 0 && kind == "store" && in.Rating == "bad" && a.learnOn() {
				// a "not right" counts against what it used; a correction is learnt from
				err = enqueue(ctx, tx, "assist_learn", assistJob{Case: caseID, Note: true})
			}
		default:
			return ErrValidation("do must be take, done, resume or feedback")
		}
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return Err(http.StatusConflict, "ASSIST_STATE", "the inquiry has moved on")
		}
		if c.BranchID != 0 {
			return notify(ctx, tx, c.changed())
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	vs, err := a.assistViews(ctx, `c.id=$1`, caseID)
	if err != nil || len(vs) == 0 {
		return nil, err
	}
	return &vs[0], nil
}

// ---- trying it out ----

// AssistTryIn is a conversation typed on the settings page: the staff play
// the customer (§7.4). Nothing reaches a customer.
type AssistTryIn struct {
	Messages []struct {
		From string `json:"from"` // customer, assistant
		Text string `json:"text"`
	} `json:"messages"`
	Lang string `json:"lang"`
	// CustomerID: try it as one of the customers the store remembers, with
	// what it remembers of them ("以某位顾客的身份试", §8.2).
	CustomerID int64 `json:"customer_id"`
}

type AssistTryOut struct {
	Reply   string        `json:"reply"`
	Choices []assistEntry `json:"choices"`
	Picker  bool          `json:"picker"`
	Stage   string        `json:"stage"`
	Intent  string        `json:"intent"`
	Urgent  bool          `json:"urgent"`
	Fields  []AssistField `json:"fields"`
	// Handed: the assistant would hand on here, for this reason.
	Handed string `json:"handed,omitempty"`
	Held   string `json:"held,omitempty"` // the model's answer was held back: money or promise
	// Gate: the code would answer without a model (pleasantry: nothing at all).
	Gate string `json:"gate,omitempty"`
	// Tier is the reply's tier (s, m, l), Rewritten that it was written
	// again one tier up.
	Tier      string `json:"tier,omitempty"`
	Rewritten bool   `json:"rewritten,omitempty"`
	// Cards are the products and offers under the reply; Mentioned the offer
	// it brought up itself (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §5).
	Cards     []assistCard `json:"cards"`
	Mentioned string       `json:"mentioned,omitempty"`
}

const assistTriesPerDay = 100

// AssistTry answers a made-up conversation with the store's settings, or
// the platform's (branchID 0). The call is put down as a try.
func (a *App) AssistTry(ctx context.Context, branchID, userID int64, actorKind, actorName string, in AssistTryIn) (*AssistTryOut, error) {
	if len(in.Messages) == 0 || len(in.Messages) > 20 {
		return nil, ErrValidation("1 to 20 messages")
	}
	var tries int
	// a try is one reply (the sorting before it and a rewrite do not count)
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM ai_calls WHERE feature IN `+assistFeatures+` AND step='try' AND tier <> '' AND try < 2
		AND branch_id IS NOT DISTINCT FROM $1 AND created_at > now() - interval '1 day'`, nullID(branchID)).Scan(&tries); err != nil {
		return nil, err
	}
	if tries >= assistTriesPerDay {
		return nil, Err(http.StatusTooManyRequests, "ASSIST_TRY_LIMIT", "enough tries for today")
	}
	c := &assistCase{Kind: "store", BranchID: branchID, Status: caseActive, Fields: []AssistField{}, StartedAt: time.Now()}
	if branchID == 0 {
		c.Kind = "support"
	}
	w, err := a.assistTryWorld(ctx, c, in)
	if err != nil {
		return nil, err
	}
	feature := "chat_assistant"
	if c.Kind == "support" {
		feature = "support_assistant"
	}
	ctx = withAIUse(ctx, AIUse{Feature: feature, BranchID: branchID, ActorKind: actorKind, ActorID: userID, ActorName: actorName, Detail: "try"})
	ctx = withAIStep(ctx, "try")
	out := &AssistTryOut{Choices: []assistEntry{}, Fields: []AssistField{}, Cards: []assistCard{}}
	last := w.lastCustomer()
	text := ""
	if last != nil {
		text = last.Text
	}
	lang := w.lang()
	switch {
	case wantsStaff(text, w.settings.HandoffWords):
		out.Handed = handCustomer
	case sensitiveKind(text) != "":
		out.Handed, out.Urgent = handSensitive, true
	}
	if out.Handed != "" {
		out.Reply = a.handedLine(ctx, w)
		return out, nil
	}
	if c.Turns == 0 && w.onlyPleasantries() {
		out.Gate = "pleasantry"
		return out, nil
	}
	turn, err := a.assistThink(ctx, w, false)
	if turn != nil {
		out.Tier, out.Rewritten = turn.Tier, turn.Rewritten
	}
	switch {
	case err != nil:
		out.Handed, out.Reply = handDown, a.sysText(ctx, lang, "sys.ast.unavailable")
		return out, nil
	case turn.Handoff == "customer_request":
		out.Handed, out.Reply = handCustomer, a.handedLine(ctx, w)
		return out, nil
	case turn.Handoff == "not_taken" && c.Kind == "store":
		out.Handed, out.Reply = handNotTaken, a.sysText(ctx, lang, "sys.ast.noted")
		return out, nil
	case turn.Out == nil:
		// as a real conversation would (runAssistReply): to a person, unsure (B22a-1)
		out.Handed, out.Reply = handUnsure, a.handedLine(ctx, w)
		return out, nil
	}
	o := turn.Out
	out.Stage, out.Intent, out.Urgent, out.Picker = o.Stage, o.Intent, o.Urgency == "urgent", o.OrderPicker
	out.Fields = w.verifyFields(o.Fields)
	if l := strings.TrimSpace(o.Language); IsLang(l) {
		lang, c.Lang = l, l
	}
	switch {
	case c.Kind == "store" && o.Intent != "" && slices.Contains(assistIntents, o.Intent) && !slices.Contains(w.settings.Intents, o.Intent):
		out.Handed, out.Reply = handNotTaken, a.sysText(ctx, lang, "sys.ast.noted")
	case o.Stage == "handoff" || strings.TrimSpace(o.Reply) == "":
		out.Handed, out.Reply = handUnsure, a.handedLine(ctx, w)
	default:
		if why := turn.Blocked; why != "" {
			out.Held, out.Handed = why, handBlocked
			needs := "sys.ast.needs_staff"
			if c.Kind == "support" {
				needs = "sys.ast.needs_support"
			}
			out.Reply = a.sysText(ctx, lang, needs) + "\n" + a.handedLine(ctx, w)
			break
		}
		out.Reply = a.assistFirst(ctx, w) + strings.TrimSpace(o.Reply)
		out.Cards, out.Mentioned = w.cardsOf(o.Cards), w.mentioned(o)
		if o.Stage == "confirm" {
			out.Choices = a.confirmChoices(ctx, c.Kind, lang)
		} else {
			for _, ch := range o.Choices {
				if ch = strings.TrimSpace(ch); ch != "" && len(out.Choices) < 4 {
					out.Choices = append(out.Choices, assistEntry{T: ch})
				}
			}
		}
	}
	return out, nil
}

// assistTryWorld is assistLoad for a conversation that exists only on the
// settings page.
func (a *App) assistTryWorld(ctx context.Context, c *assistCase, in AssistTryIn) (*assistWorld, error) {
	w := &assistWorld{c: c, cfg: a.assistCfg(), uiLang: in.Lang, detail: "try"}
	var err error
	if w.models, _, _, err = a.assistModelsFor(ctx, a.DB, c.BranchID); err != nil {
		return nil, err
	}
	if c.Kind == "store" {
		if w.settings, err = a.assistSettings(ctx, a.DB, c.BranchID); err != nil {
			return nil, err
		}
		if w.branch, err = a.BranchByID(ctx, c.BranchID); err != nil {
			return nil, err
		}
		w.currency = w.branch.Currency
	} else {
		w.settings = defaultAssistSettings()
	}
	if err := a.assistFactsOf(ctx, w); err != nil {
		return nil, err
	}
	turns := 0
	for i, m := range in.Messages {
		t := strings.TrimSpace(m.Text)
		if t == "" || utf8.RuneCountInString(t) > chatTextMax {
			return nil, ErrValidation("a message has 1 to 1000 characters")
		}
		from := "customer"
		if m.From == "assistant" {
			from = "assistant"
			turns++
		}
		w.lines = append(w.lines, assistLine{ID: "m" + strconv.Itoa(i+1), From: from, Text: t, At: time.Now().UTC().Format("15:04"), msgID: int64(-(i + 1))})
	}
	c.Turns = turns
	if in.CustomerID != 0 && c.Kind == "store" {
		var known bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM assist_memory_people WHERE scope=$1 AND customer_id=$2)`, c.BranchID,
			in.CustomerID).Scan(&known); err != nil {
			return nil, err
		}
		if !known {
			return nil, ErrValidation("the store remembers nothing of this customer")
		}
		if w.memory, err = a.memoryFacts(ctx, c.BranchID, nil, in.CustomerID); err != nil {
			return nil, err
		}
	}
	return w, nil
}

// ---- numbers ----

// AssistStats is how the assistant did: a store sees counts only (Q9), the
// platform also the reasons, the stores and the tokens.
type AssistStats struct {
	From     time.Time      `json:"from"`
	Cases    int            `json:"cases"`
	Handed   int            `json:"handed"`
	Answered int            `json:"answered"`
	Asked    int            `json:"asked_staff"` // the customer asked for a person
	Rated    int            `json:"rated"`
	Good     int            `json:"good"`
	AvgTurns float64        `json:"avg_turns"`
	AvgFirst int            `json:"avg_first_reply_ms"`
	Reasons  map[string]int `json:"reasons,omitempty"`
	Days     []AssistDay    `json:"days,omitempty"`
	Stores   []AssistStore  `json:"stores,omitempty"`
	Tokens   *int64         `json:"tokens,omitempty"`
	AtCap    *int           `json:"stores_at_cap,omitempty"`
}

type AssistDay struct {
	Day    string `json:"day"`
	Cases  int    `json:"cases"`
	Handed int    `json:"handed"`
}

type AssistStore struct {
	BranchID int64  `json:"branch_id"`
	Store    string `json:"store"`
	Merchant string `json:"merchant"`
	Cases    int    `json:"cases"`
	Bad      int    `json:"bad"`
	Tokens   int64  `json:"tokens"`
}

const assistStatCols = `count(*), count(*) FILTER (WHERE handed_at IS NOT NULL),
	count(*) FILTER (WHERE status='answered' OR (status='done' AND handed_at IS NULL)),
	count(*) FILTER (WHERE handoff_reason='customer_request'), count(rating), count(*) FILTER (WHERE rating='good'),
	COALESCE(avg(turns), 0), COALESCE(avg(first_reply_ms), 0)::int`

// StoreAssistStats is a store's month so far, in its own time.
func (a *App) StoreAssistStats(ctx context.Context, branchID int64) (*AssistStats, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	now := time.Now().In(b.location())
	s := &AssistStats{From: time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())}
	err = a.DB.QueryRow(ctx, `SELECT `+assistStatCols+` FROM assist_cases WHERE kind='store' AND branch_id=$1 AND started_at >= $2`,
		branchID, s.From).Scan(&s.Cases, &s.Handed, &s.Answered, &s.Asked, &s.Rated, &s.Good, &s.AvgTurns, &s.AvgFirst)
	return s, err
}

// AdminAssistStats is the platform's view over the last days (§9.2).
func (a *App) AdminAssistStats(ctx context.Context, kind string, days int) (*AssistStats, error) {
	if days <= 0 || days > 90 {
		days = 30
	}
	if kind != "support" {
		kind = "store"
	}
	s := &AssistStats{From: time.Now().AddDate(0, 0, -days), Reasons: map[string]int{}, Days: []AssistDay{}, Stores: []AssistStore{}}
	if err := a.DB.QueryRow(ctx, `SELECT `+assistStatCols+` FROM assist_cases WHERE kind=$1 AND started_at >= $2`, kind, s.From).
		Scan(&s.Cases, &s.Handed, &s.Answered, &s.Asked, &s.Rated, &s.Good, &s.AvgTurns, &s.AvgFirst); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT handoff_reason, count(*) FROM assist_cases WHERE kind=$1 AND started_at >= $2 AND handoff_reason <> ''
		GROUP BY 1`, kind, s.From)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var r string
		var n int
		if rows.Scan(&r, &n) == nil {
			s.Reasons[r] = n
		}
	}
	rows.Close()
	rows, err = a.DB.Query(ctx, `SELECT to_char(date_trunc('day', started_at), 'YYYY-MM-DD'), count(*), count(*) FILTER (WHERE handed_at IS NOT NULL)
		FROM assist_cases WHERE kind=$1 AND started_at >= $2 GROUP BY 1 ORDER BY 1`, kind, s.From)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var d AssistDay
		if rows.Scan(&d.Day, &d.Cases, &d.Handed) == nil {
			s.Days = append(s.Days, d)
		}
	}
	rows.Close()
	feature := "chat_assistant"
	if kind == "support" {
		feature = "support_assistant"
	}
	rows, err = a.DB.Query(ctx, `SELECT b.id, b.name, m.name, count(c.id), count(c.id) FILTER (WHERE c.rating='bad'),
			COALESCE((SELECT sum(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens) FROM ai_calls x
				WHERE x.branch_id=b.id AND x.feature=$3 AND x.created_at >= $2), 0)
		FROM assist_cases c JOIN branches b ON b.id=c.branch_id JOIN merchants m ON m.id=b.merchant_id
		WHERE c.kind=$1 AND c.started_at >= $2 GROUP BY b.id, b.name, m.name ORDER BY 6 DESC, 4 DESC LIMIT 20`, kind, s.From, feature)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var st AssistStore
		if rows.Scan(&st.BranchID, &st.Store, &st.Merchant, &st.Cases, &st.Bad, &st.Tokens) == nil {
			s.Stores = append(s.Stores, st)
		}
	}
	rows.Close()
	var tokens int64
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE(sum(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens), 0) FROM ai_calls
		WHERE feature=$1 AND created_at >= date_trunc('month', now())`, feature).Scan(&tokens); err != nil {
		return nil, err
	}
	s.Tokens = &tokens
	cfg := a.assistCfg()
	var capped int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM (SELECT branch_id FROM assist_cases WHERE kind='store' AND branch_id IS NOT NULL
			AND started_at > now() - interval '1 day' GROUP BY branch_id HAVING count(*) >= $1) x`, cfg.DailyCases).Scan(&capped); err != nil {
		return nil, err
	}
	s.AtCap = &capped
	return s, nil
}

// AdminAssistCases lists inquiries for the platform: the ones the staff
// called wrong by default (§9.2).
func (a *App) AdminAssistCases(ctx context.Context, kind, rating string, page Page) ([]AssistCaseView, int, error) {
	where, args := `c.kind=$1`, []any{kind}
	if kind != "support" {
		args[0] = "store"
	}
	if rating == "bad" || rating == "good" {
		args = append(args, rating)
		where += fmt.Sprintf(` AND c.rating=$%d`, len(args))
	}
	var total int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM assist_cases c WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	limit, offset := page.limitOffset()
	args = append(args, limit, offset)
	out, err := a.assistViews(ctx, where+fmt.Sprintf(` ORDER BY c.id DESC LIMIT $%d OFFSET $%d`, len(args)-1, len(args)), args...)
	return out, total, err
}

// AdminAssistCase opens one inquiry with its messages for the platform,
// read-only, and writes down who looked.
func (a *App) AdminAssistCase(ctx context.Context, actor AdminActor, id int64) (*AdminAssistCase, error) {
	vs, err := a.assistViews(ctx, `c.id=$1`, id)
	if err != nil {
		return nil, err
	}
	if len(vs) == 0 {
		return nil, ErrNotFound
	}
	out := &AdminAssistCase{AssistCaseView: vs[0], Messages: []ChatLine{}}
	who := `CASE WHEN m.bot THEN 'assistant' ELSE m.sender END`
	rows, err := a.DB.Query(ctx, fmt.Sprintf(`SELECT m.id, %s, m.kind, m.body, COALESCE(o.order_no,''), COALESCE(o.public_no,''), m.sent_at, m.sealed
		FROM %s m LEFT JOIN orders o ON o.id=m.order_id WHERE m.assist_case_id=$1 ORDER BY m.id LIMIT 200`, who, msgTable(out.Kind)), id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var l ChatLine
		var sealed []byte
		if err := rows.Scan(&l.ID, &l.Sender, &l.Kind, &l.Body, &l.OrderNo, &l.PublicNo, &l.SentAt, &sealed); err != nil {
			return nil, err
		}
		l.Body = a.words(ctx, msgTable(out.Kind), l.ID, l.Body, sealed)
		switch l.Kind {
		case "image":
			l.Body = chatImagePath + l.Body
		case "voice", "video":
			l.Body = chatMediaPath + l.Body
		}
		l.cardLine()
		out.Messages = append(out.Messages, l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, adminAudit(ctx, a.DB, actor, "assist.view", "assist_case", id, map[string]any{"kind": out.Kind})
}

type AdminAssistCase struct {
	AssistCaseView
	Messages []ChatLine `json:"messages"`
}

// ---- the platform's settings page ----

// assistSettingKeys are the platform settings the assistant's page edits.
var assistSettingKeys = []string{"ASSISTANT_ON", "SUPPORT_ASSISTANT_ON", "ASSISTANT_MODEL", "ASSISTANT_DAILY_CASES",
	"ASSISTANT_DAILY_TOKENS", "ASSISTANT_MONTHLY_TOKENS", "ASSISTANT_MAX_TURNS", "ASSISTANT_LEARN_ON", "ASSISTANT_MEMORY_ON",
	"SUPPORT_MEMORY_MAX_PEOPLE", "ASSISTANT_PROMOTE_DEFAULT", "ASSISTANT_EVAL_WEEKLY"}

// AdminAssistant is the settings tab of /admin/assistant.
type AdminAssistant struct {
	Settings      map[string]string `json:"settings"`
	Defaults      map[string]string `json:"defaults"`
	PromptVersion int               `json:"prompt_version"`
	ModelService  bool              `json:"model_service"` // the token relay (or Anthropic) is set up
	// ChatLine: a line may take customers' chats (Q13); without one the
	// assistant leaves every message to the staff
	ChatLine bool `json:"chat_line"`
}

func (a *App) AdminAssistantSettings(ctx context.Context) (*AdminAssistant, error) {
	saved, _, err := a.readSettings(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	m, _, err := a.assistModelsNow(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &AdminAssistant{Settings: map[string]string{}, PromptVersion: assistPromptVersion, ModelService: a.aiGateway().on() || m.allStub(),
		ChatLine: a.aiGateway().chatOn() || m.allStub(),
		Defaults: map[string]string{"ASSISTANT_ON": "false", "SUPPORT_ASSISTANT_ON": "false", "ASSISTANT_MODEL": "",
			"ASSISTANT_DAILY_CASES": "50", "ASSISTANT_DAILY_TOKENS": "500000", "ASSISTANT_MONTHLY_TOKENS": "0", "ASSISTANT_MAX_TURNS": "8", "ASSISTANT_LEARN_ON": "true",
			"ASSISTANT_MEMORY_ON": "true", "SUPPORT_MEMORY_MAX_PEOPLE": "500", "ASSISTANT_PROMOTE_DEFAULT": "true", "ASSISTANT_EVAL_WEEKLY": "true"}}
	for _, k := range assistSettingKeys {
		out.Settings[k] = saved[k].value
	}
	return out, nil
}

// AdminSaveAssistant saves the assistant's platform settings.
func (a *App) AdminSaveAssistant(ctx context.Context, actor AdminActor, values map[string]string) (*AdminAssistant, error) {
	for k := range values {
		if !slices.Contains(assistSettingKeys, k) {
			return nil, ErrValidation("unknown setting " + k)
		}
	}
	if _, err := a.AdminSaveSettings(ctx, actor, values); err != nil {
		return nil, err
	}
	return a.AdminAssistantSettings(ctx)
}

// AssistPlatformState is what a store's settings page says of the
// platform's switches: the assistant answers only once the platform turned
// it on.
type AssistPlatformState struct {
	On        bool `json:"on"`
	MaxTurns  int  `json:"max_turns"`
	DailyCase int  `json:"daily_cases"`
	// Memory: the platform lets the assistant remember customers (§6).
	Memory bool `json:"memory"`
	// Promote: the platform's default for "主动提活动" (§10).
	Promote bool `json:"promote"`
}

func (a *App) AssistPlatform() AssistPlatformState {
	cfg := a.assistCfg()
	return AssistPlatformState{On: cfg.On, MaxTurns: cfg.MaxTurns, DailyCase: cfg.DailyCases, Memory: a.memoryOn(),
		Promote: a.promoteDefault()}
}

// AssistCaseCustomer is the customer of a store's inquiry, for the brand
// check of the person acting on it.
func (a *App) AssistCaseCustomer(ctx context.Context, branchID, caseID int64) (int64, error) {
	var customer int64
	err := a.DB.QueryRow(ctx, `SELECT COALESCE(customer_id, 0) FROM assist_cases WHERE id=$1 AND kind='store' AND branch_id=$2`, caseID, branchID).
		Scan(&customer)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return customer, err
}

// ActOnSupportCase is ActOnAssistCase for the platform's support inbox.
func (a *App) ActOnSupportCase(ctx context.Context, party string, caseID, userID int64, in AssistAction) (*AssistCaseView, error) {
	var ok bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM assist_cases WHERE id=$1 AND kind='support' AND party=$2)`, caseID, party).Scan(&ok); err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}
	return a.ActOnAssistCase(ctx, "support", 0, caseID, userID, in)
}

// SupportThreadRef finds a platform support conversation by its id, and one
// of its messages by this system's id: where the token usage page's "source"
// link of the support assistant leads (docs/MESSAGE_ASSISTANT_DESIGN.md §9.3).
type SupportThreadRef struct {
	Party       string `json:"party"`
	ClientMsgID string `json:"client_msg_id,omitempty"`
}

func (a *App) SupportThreadRef(ctx context.Context, threadID, msgID int64) (*SupportThreadRef, error) {
	out := &SupportThreadRef{}
	err := a.DB.QueryRow(ctx, `SELECT t.party, COALESCE((SELECT m.client_msg_id FROM support_messages m WHERE m.id=$2 AND m.thread_id=t.id), '')
		FROM support_threads t WHERE t.id=$1`, threadID, msgID).Scan(&out.Party, &out.ClientMsgID)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return out, err
}
