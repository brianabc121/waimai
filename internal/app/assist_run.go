package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The message assistant's background work (docs/MESSAGE_ASSISTANT_DESIGN.md
// §12.2): answering, handing on, the staff's card, the reminders and the
// clock. Every model call happens outside a transaction; what the answer
// changes is written in one, after checking that nothing newer came in
// meanwhile.

// errAssistStale: the customer or the staff wrote while the model was
// thinking. The answer is dropped; the newer message has its own job.
var errAssistStale = errors.New("assist: overtaken")

// customerSide is the SQL for "written by the other side, not the staff".
func customerSide(kind string) string {
	if kind == "support" {
		return `sender IN ('customer','store') AND NOT bot`
	}
	return `sender='customer'`
}

// runAssistReply answers the customer's latest message of an inquiry.
func (a *App) runAssistReply(ctx context.Context, j assistJob) error {
	a.freshSettings(ctx)
	c, err := a.loadAssistCase(ctx, a.DB, j.Case, false)
	if isNoRows(err) {
		return nil
	}
	if err != nil || !c.talking() {
		return err
	}
	var latest int64
	var latestAt time.Time
	var act string
	err = a.DB.QueryRow(ctx, fmt.Sprintf(`SELECT id, sent_at, assist_act FROM %s WHERE assist_case_id=$1 AND %s ORDER BY id DESC LIMIT 1`,
		msgTable(c.Kind), customerSide(c.Kind)), c.ID).Scan(&latest, &latestAt, &act)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if j.Msg != 0 && latest != j.Msg {
		return nil // a newer message has its own job
	}
	var answered bool
	if err := a.DB.QueryRow(ctx, fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s WHERE assist_case_id=$1 AND bot AND id > $2)`, msgTable(c.Kind)),
		c.ID, latest).Scan(&answered); err != nil || answered {
		return err
	}
	// The staff have the conversation open and read the message: they get
	// the first word, once (§5.1).
	if !c.Waited && act == "" {
		col := "store_read_id"
		if c.Kind == "support" {
			col = "platform_read_id"
		}
		var readID int64
		if err := a.DB.QueryRow(ctx, fmt.Sprintf(`SELECT %s FROM %s WHERE id=$1`, col, threadTable(c.Kind)), c.ThreadID).Scan(&readID); err != nil {
			return err
		}
		if readID >= latest {
			return a.inTx(ctx, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `UPDATE assist_cases SET waited=true WHERE id=$1`, c.ID); err != nil {
					return err
				}
				return enqueueAfter(ctx, tx, "assist_reply", assistJob{Case: c.ID, Msg: latest}, assistWatching)
			})
		}
	}
	w, err := a.assistLoad(ctx, c)
	if err != nil {
		return err
	}
	ctx = a.assistUse(ctx, c, latest, "reply")
	// every message since the last answer, not only the newest: "我食物中毒了"
	// then "怎么办" is still the staff's at once (review 5b80f72 B22a-5)
	var forget, voice, staff, sensitive bool
	for _, l := range w.customerSinceAnswer() {
		forget = forget || forgetAsked(l.Text)
		voice = voice || l.kind == "voice" || l.kind == "video"
		staff = staff || wantsStaff(l.Text, w.settings.HandoffWords)
		sensitive = sensitive || sensitiveKind(l.Text) != ""
	}
	// what the code decides, whatever the model would say (§5.5)
	switch {
	case act == "" && forget:
		// "忘掉我的信息": deleted there and then (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §6.2)
		return a.assistForget(ctx, w, latest)
	case act == "" && voice:
		// the assistant does not listen: the staff take it at once
		return a.assistHandOn(ctx, w, latest, handVoice, nil)
	case act == "staff" || staff:
		return a.assistHandOn(ctx, w, latest, handCustomer, nil)
	case sensitive:
		c.Urgent = true
		return a.assistHandOn(ctx, w, latest, handSensitive, nil)
	case act == "confirm" && c.Status == caseConfirming:
		yes := true
		return a.assistHandOn(ctx, w, latest, handConfirmed, &yes)
	case c.Turns >= w.cfg.MaxTurns:
		return a.assistHandOn(ctx, w, latest, handTurns, nil)
	}
	// ① a thank-you or an "ok" alone needs no model and no answer (§4)
	if c.Turns == 0 && act == "" && w.onlyPleasantries() {
		a.assistGateLog(ctx, c.ID, "pleasantry")
		// closed with the inquiry held: a question come in meanwhile keeps it
		// open for its own job (review 5b80f72 B22a-8)
		return a.inTx(ctx, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT 1 FROM assist_cases WHERE id=$1 FOR UPDATE`, c.ID); err != nil {
				return err
			}
			var newer bool
			if err := tx.QueryRow(ctx, fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s WHERE assist_case_id=$1 AND %s AND id > $2)`,
				msgTable(c.Kind), customerSide(c.Kind)), c.ID, latest).Scan(&newer); err != nil || newer {
				return err
			}
			_, err := tx.Exec(ctx, `UPDATE assist_cases SET status='done', done_at=now(), updated_at=now()
				WHERE id=$1 AND status='active' AND turns=0`, c.ID)
			return err
		})
	}
	// a merchant that can only look for what it owes the platform is not
	// answered for either: its people read and write back themselves
	// (docs/PLATFORM_FEE_DESIGN.md §4.9)
	var feeLocked bool
	if err := a.DB.QueryRow(ctx, `SELECT fee_locked(merchant_id) IS NOT NULL FROM branches WHERE id=$1`, c.BranchID).Scan(&feeLocked); err != nil &&
		!isNoRows(err) {
		return err
	}
	if over, err := a.assistOverTokens(ctx, a.DB, c.BranchID, w.cfg); err != nil || over || feeLocked || a.assistPaused(ctx, a.DB, c.BranchID) {
		if err != nil {
			return err
		}
		return a.assistHandOn(ctx, w, latest, handDown, nil)
	}
	a.botTyping(ctx, c)
	turn, err := a.assistThink(ctx, w, a.assistBusy(ctx, c.BranchID, w.cfg))
	if turn != nil && turn.Tier != "" && (turn.Tier != c.Tier || turn.TierWhy != c.TierWhy) {
		c.Tier, c.TierWhy = turn.Tier, cutText(turn.TierWhy, 80)
		if _, err := a.DB.Exec(ctx, `UPDATE assist_cases SET tier=$2, tier_why=$3 WHERE id=$1`, c.ID, c.Tier, c.TierWhy); err != nil {
			return err
		}
	}
	switch {
	case err != nil:
		log.Printf("assist: case %d: %v", c.ID, err)
		return a.assistHandOn(ctx, w, latest, handDown, nil)
	case turn.Handoff == "customer_request":
		return a.assistHandOn(ctx, w, latest, handCustomer, nil)
	case turn.Handoff == "not_taken" && c.Kind == "store":
		return a.assistHandOn(ctx, w, latest, handNotTaken, nil)
	case turn.Out == nil:
		return a.assistHandOn(ctx, w, latest, handUnsure, nil)
	case turn.Blocked != "":
		log.Printf("assist: case %d: answer held back (%s)", c.ID, turn.Blocked)
		return a.assistHandOn(ctx, w, latest, handBlocked, nil)
	}
	return a.assistApply(ctx, w, latest, turn.Out)
}

// assistApply checks the model's answer and sends it, or hands on.
func (a *App) assistApply(ctx context.Context, w *assistWorld, upTo int64, out *assistOut) error {
	c := w.c
	c.Fields = mergeFields(c.Fields, w.verifyFields(out.Fields))
	intents := assistIntents
	if c.Kind == "support" {
		intents = w.facts.Intents
	}
	if slices.Contains(intents, out.Intent) {
		c.Intent = out.Intent
	}
	c.Urgent = c.Urgent || out.Urgency == "urgent"
	if l := strings.TrimSpace(out.Language); l != "" && utf8.RuneCountInString(l) <= 10 {
		c.Lang = l
	}
	reply := strings.TrimSpace(out.Reply)
	switch {
	case c.Kind == "store" && c.Intent != "" && !slices.Contains(w.settings.Intents, c.Intent):
		return a.assistHandOn(ctx, w, upTo, handNotTaken, nil)
	case out.Stage == "handoff" && out.HandoffReason == "not_taken":
		return a.assistHandOn(ctx, w, upTo, handNotTaken, nil)
	case out.Stage == "handoff" || reply == "":
		return a.assistHandOn(ctx, w, upTo, handUnsure, nil)
	}
	if why := w.assistBlocked(out); why != "" {
		log.Printf("assist: case %d: answer held back (%s)", c.ID, why)
		return a.assistHandOn(ctx, w, upTo, handBlocked, nil)
	}
	status := caseActive
	ex := assistEx{Picker: out.OrderPicker && len(w.orders) > 0, C: cardRefsOf(w.cardsOf(out.Cards))}
	mentioned := w.mentioned(out)
	used, learnt := w.kbUsed()
	ex.KB = learnt
	switch out.Stage {
	case "confirm":
		status = caseConfirming
		lang := w.lang()
		ex.Choices = a.confirmChoices(ctx, c.Kind, lang)
		ex.Picker = false
	case "answered":
		status = caseAnswered
	default:
		for _, ch := range out.Choices {
			if ch = strings.TrimSpace(ch); ch != "" && utf8.RuneCountInString(ch) <= 24 && len(ex.Choices) < 4 {
				ex.Choices = append(ex.Choices, assistEntry{T: ch})
			}
		}
	}
	if utf8.RuneCountInString(reply) > 600 {
		reply = string([]rune(reply)[:600]) + "…"
	}
	// sealed (assist_seal.go): what it gathered, and what it told the customer so far
	fields, err := a.sealCase(ctx, "fields", c.ID, c.Fields)
	if err != nil {
		return err
	}
	answered, err := a.sealCase(ctx, "answered", c.ID, append(slices.Clone(c.Answered), cutText(reply, 400)))
	if err != nil {
		return err
	}
	return a.assistSay(ctx, w, upTo, a.assistFirst(ctx, w)+reply, ex, func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE assist_cases SET status=$2, intent=$3, urgent=$4, lang=$5, fields=$6,
				answered = $7, done_at = CASE WHEN $2='answered' THEN now() END,
				promo_mentioned = CASE WHEN $8 <> '' AND promo_mentioned = '' THEN $8 ELSE promo_mentioned END,
				promo_mentioned_at = CASE WHEN $8 <> '' AND promo_mentioned = '' THEN now() ELSE promo_mentioned_at END WHERE id=$1`,
			c.ID, status, c.Intent, c.Urgent, c.Lang, fields, answered, mentioned)
		if err != nil || len(used) == 0 {
			return err
		}
		return kbMarkUsed(ctx, tx, c.ID, c.BranchID, used)
	})
}

// mergeFields keeps what was learnt before and takes the newer value of a key.
func mergeFields(old, new []AssistField) []AssistField {
	out := slices.Clone(old)
	for _, f := range new {
		if i := slices.IndexFunc(out, func(x AssistField) bool { return x.Key == f.Key }); i >= 0 {
			out[i] = f
		} else if len(out) < 16 {
			out = append(out, f)
		}
	}
	if out == nil {
		out = []AssistField{}
	}
	return out
}

func jsonOf(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// assistFirst is the first sentence of an inquiry: who is speaking (§6.2).
// Later replies have none.
func (a *App) assistFirst(ctx context.Context, w *assistWorld) string {
	if w.c.Turns > 0 {
		return ""
	}
	if w.c.Kind == "support" {
		return a.sysText(ctx, w.lang(), "sys.ast.support_greeting") + "\n"
	}
	if g := strings.TrimSpace(w.settings.Greeting); g != "" {
		return g + "\n"
	}
	return a.sysText(ctx, w.lang(), "sys.ast.greeting", "store", w.facts.Store, "name", w.name) + "\n"
}

// assistHandOn gives the inquiry to the staff with a fixed sentence, and
// queues the staff's card.
func (a *App) assistHandOn(ctx context.Context, w *assistWorld, upTo int64, reason string, confirmed *bool) error {
	c := w.c
	lang := w.lang()
	var text string
	needs := "sys.ast.needs_staff"
	if c.Kind == "support" {
		needs = "sys.ast.needs_support"
	}
	switch {
	case reason == handDown:
		text = a.sysText(ctx, lang, "sys.ast.unavailable")
	case reason == handNotTaken && c.Kind == "store":
		text = a.sysText(ctx, lang, "sys.ast.noted")
	case reason == handVoice && c.Kind == "support":
		text = a.sysText(ctx, lang, "sys.ast.voice_support")
	case reason == handVoice:
		text = a.sysText(ctx, lang, "sys.ast.voice")
	case reason == handBlocked:
		text = a.sysText(ctx, lang, needs) + "\n" + a.handedLine(ctx, w)
	case reason == handSensitive:
		text = a.handedLine(ctx, w)
		// the emergency numbers for health, in any message since the last
		// answer (review 5b80f72 B22a-5)
		for _, l := range w.customerSinceAnswer() {
			if sensitiveKind(l.Text) == "health" {
				text = a.sysText(ctx, lang, "sys.ast.emergency") + "\n" + text
				break
			}
		}
	default:
		text = a.handedLine(ctx, w)
	}
	if confirmed == nil && c.Status == caseConfirming && reason == handNoReply {
		no := false
		confirmed = &no
	}
	fields, err := a.sealCase(ctx, "fields", c.ID, c.Fields)
	if err != nil {
		return err
	}
	err = a.assistSay(ctx, w, upTo, a.assistFirst(ctx, w)+text, assistEx{}, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE assist_cases SET status='pending', handoff_reason=$2, handed_at=now(), urgent=$3, confirmed=$4,
				intent=$5, lang=$6, fields=$7 WHERE id=$1`, c.ID, reason, c.Urgent, confirmed, c.Intent, c.Lang, fields); err != nil {
			return err
		}
		if reason == handCustomer && c.Kind == "store" && a.learnOn() {
			// the customer asked for a person after an answer: a bad sign for what it used
			if err := enqueueAfter(ctx, tx, "assist_learn", assistJob{Case: c.ID}, learnAfterStaff); err != nil {
				return err
			}
		}
		return enqueue(ctx, tx, "assist_summary", assistJob{Case: c.ID})
	})
	if errors.Is(err, errAssistSend) {
		return nil
	}
	return err
}

// handedLine says the staff have it, and when they will answer when the
// store is closed (§5.5: the assistant does not pretend someone is there).
func (a *App) handedLine(ctx context.Context, w *assistWorld) string {
	lang := w.lang()
	if w.c.Kind == "support" {
		return a.sysText(ctx, lang, "sys.ast.handed_support")
	}
	b := w.branch
	if b == nil || (b.takesOrders() && b.isOpen(time.Now())) || b.OpenTime == b.CloseTime {
		return a.sysText(ctx, lang, "sys.ast.handed")
	}
	now := time.Now().In(b.location())
	when := b.OpenTime
	if now.Format("15:04") >= b.OpenTime {
		when = a.sysText(ctx, lang, "sys.ast.tomorrow", "time", b.OpenTime)
	}
	return a.sysText(ctx, lang, "sys.ast.handed_closed", "time", when)
}

// errAssistSend: the assistant's message did not go out; the
// inquiry went to the staff instead.
var errAssistSend = errors.New("assist: not sent")

// assistSay writes the assistant's message and what it changes, then sends
// it. Nothing is sent when the inquiry moved on meanwhile.
func (a *App) assistSay(ctx context.Context, w *assistWorld, upTo int64, text string, ex assistEx,
	change func(context.Context, pgx.Tx) error) error {
	c := w.c
	nb := make([]byte, 8)
	_, _ = rand.Read(nb)
	ex.Bot, ex.Case, ex.Nonce, ex.Name, ex.At = true, c.ID, hex.EncodeToString(nb), w.name, time.Now().Unix()
	from, to := branchIM(c.BranchID), customerIM(c.CustomerID)
	if c.Kind == "support" {
		from, to = platformIM, c.Party
	}
	ex.Sig = a.assistSig(c.ID, ex.Nonce, ex.At, from, to, text, ex.C)
	var status string
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		cur, err := a.loadAssistCase(ctx, tx, c.ID, true)
		if err != nil {
			return err
		}
		if !cur.talking() && !(w.sayHanded && (cur.Status == casePending || cur.Status == caseHandling)) {
			return errAssistStale
		}
		var newer bool
		if err := tx.QueryRow(ctx, fmt.Sprintf(`SELECT EXISTS (SELECT 1 FROM %s WHERE assist_case_id=$1 AND id > $2 AND (%s OR bot))`,
			msgTable(c.Kind), customerSide(c.Kind)), c.ID, upTo).Scan(&newer); err != nil {
			return err
		}
		if newer {
			return errAssistStale
		}
		if err := change(ctx, tx); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `UPDATE assist_cases SET turns = turns + 1, last_bot_at=now(), updated_at=now(),
				first_reply_ms = COALESCE(first_reply_ms, (extract(epoch from now() - started_at) * 1000)::int)
			WHERE id=$1 RETURNING status`, c.ID).Scan(&status); err != nil {
			return err
		}
		ex.State = status
		return a.assistStore(ctx, tx, c, text, string(jsonOf(ex)))
	})
	if errors.Is(err, errAssistStale) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := a.sendText(ctx, from, to, text, string(jsonOf(ex))); err != nil {
		log.Printf("assist: case %d: send: %v", c.ID, err)
		if status == caseActive || status == caseConfirming || status == caseAnswered {
			// the customer did not get it: the staff take over
			_ = a.inTx(ctx, func(tx pgx.Tx) error {
				tag, err := tx.Exec(ctx, `UPDATE assist_cases SET status='pending', handoff_reason=$2, handed_at=now(), updated_at=now()
					WHERE id=$1 AND status IN ('active','confirming','answered')`, c.ID, handDown)
				if err != nil || tag.RowsAffected() == 0 {
					return err
				}
				return enqueue(ctx, tx, "assist_summary", assistJob{Case: c.ID})
			})
		}
		return errAssistSend
	}
	return nil
}

// assistStore keeps this system's copy of the assistant's message: the
// keeping of it leaves it alone (chatKeep). The
// customer has one more unread message; the store's side does not change:
// nobody at the store wrote, nor read anything (§12.2).
func (a *App) assistStore(ctx context.Context, tx pgx.Tx, c *assistCase, text, ex string) error {
	nb := make([]byte, 8)
	_, _ = rand.Read(nb)
	id := "ast-" + hex.EncodeToString(nb)
	// the assistant's words are sealed like anybody's (chat_seal.go)
	msgs, threads := msgTable(c.Kind), threadTable(c.Kind)
	rowID, err := nextID(ctx, tx, msgs)
	if err != nil {
		return err
	}
	_, sealed, err := a.keptWords(ctx, msgs, rowID, "text", text)
	if err != nil {
		return err
	}
	_, pvSealed, err := a.keptLast(ctx, threads, c.ThreadID, "text", preview("text", text))
	if err != nil {
		return err
	}
	if c.Kind == "support" {
		if _, err := tx.Exec(ctx, `INSERT INTO support_messages (id, thread_id, sender, kind, body, im_msg_id, sent_at, bot, assist_case_id, ex, sealed, has_link)
			VALUES ($6, $1,'platform','text','',$2, now(), true, $3, $4, $5, $7)`, c.ThreadID, id, c.ID, keptEx(ex), sealed, rowID, hasLink(text)); err != nil {
			return err
		}
		var unread int
		if err := tx.QueryRow(ctx, `UPDATE support_threads SET last_kind='text', last_text='', last_sealed=$2, last_sender='platform', last_at=now(),
				msg_count = msg_count + 1, party_unread = party_unread + 1 WHERE id=$1 RETURNING party_unread`, c.ThreadID, pvSealed).Scan(&unread); err != nil {
			return err
		}
		if unread == 1 {
			if err := enqueueAfter(ctx, tx, "support_alert", supportAlertJob{ThreadID: c.ThreadID}, chatNudgeAfter); err != nil {
				return err
			}
		}
		if c.BranchID != 0 {
			return notify(ctx, tx, Event{BranchID: c.BranchID})
		}
		return nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO chat_messages (id, thread_id, sender, kind, body, im_msg_id, sent_at, brand_id, bot, assist_case_id, ex, sealed, has_link)
		VALUES ($6, $1,'store','text','',$2, now(), (SELECT brand_id FROM chat_threads WHERE id=$1), true, $3, $4, $5, $7)`,
		c.ThreadID, id, c.ID, keptEx(ex), sealed, rowID, hasLink(text)); err != nil {
		return err
	}
	var unread int
	if err := tx.QueryRow(ctx, `UPDATE chat_threads SET last_kind='text', last_text='', last_sealed=$2, last_sender='store', last_at=now(),
			msg_count = msg_count + 1, customer_unread = customer_unread + 1 WHERE id=$1 RETURNING customer_unread`, c.ThreadID, pvSealed).Scan(&unread); err != nil {
		return err
	}
	if unread == 1 {
		// a push to the customer's browsers, no text message for the assistant's words
		if err := enqueueAfter(ctx, tx, "chat_alert", chatAlertJob{ThreadID: c.ThreadID, To: "customer"}, chatNudgeAfter); err != nil {
			return err
		}
	}
	return notify(ctx, tx, Event{BranchID: c.BranchID})
}

// ---- the staff's card ----

// runAssistSummary writes the card of an inquiry that was handed on (§7.1).
func (a *App) runAssistSummary(ctx context.Context, j assistJob) error {
	a.freshSettings(ctx)
	c, err := a.loadAssistCase(ctx, a.DB, j.Case, false)
	if isNoRows(err) {
		return nil
	}
	if err != nil || len(c.Summary) > 0 && string(c.Summary) != "null" {
		return err
	}
	w, err := a.assistLoad(ctx, c)
	if err != nil {
		return err
	}
	var msgID int64
	if l := w.lastCustomer(); l != nil {
		msgID = l.msgID
	}
	// every call of the card is the case's: the store's route and daily
	// tokens, the customer's names and phones hidden
	ctx = a.assistUse(ctx, c, msgID, "summary")
	if c.Kind == "store" {
		if w.products, err = a.assistProducts(ctx, w, w.customerText(), nil); err != nil {
			return err
		}
	}
	w.send = a.assistRolling(ctx, w)
	s := &assistSummary{Intent: c.Intent, Urgent: c.Urgent, Fields: c.Fields, Missing: []string{}, Answered: c.Answered, Next: []assistNext{},
		Lang: w.facts.StoreLang}
	if s.Answered == nil {
		s.Answered = []string{}
	}
	if len(w.lines) == 0 {
		s.Inferred = true
	} else if out, err := a.assistSummaryOf(ctx, w); err != nil {
		log.Printf("assist: case %d: summary: %v", c.ID, err)
		s.Inferred = true
	} else {
		s.Title = cutText(strings.TrimSpace(out.Title), 300)
		if fs := w.verifyFields(out.Fields); len(fs) > 0 {
			s.Fields = fs
		}
		s.Missing, s.Answered = cleanLines(out.Missing), cleanLines(out.Answered)
		if slices.Contains(assistIntents, out.Intent) || slices.Contains(w.facts.Intents, out.Intent) {
			s.Intent = out.Intent
		}
		s.Urgent = s.Urgent || out.Urgency == "urgent"
		for _, n := range out.Next {
			if !slices.Contains(assistNextKinds, n.Kind) || len(s.Next) >= 4 {
				continue
			}
			x := assistNext{Kind: n.Kind}
			// an order only when it is the customer's own
			for _, o := range w.orders {
				if n.Order != "" && strings.EqualFold(o.No, strings.TrimSpace(n.Order)) {
					x.Order, x.ID = o.No, o.id
				}
			}
			s.Next = append(s.Next, x)
		}
		// a suggested answer is held to the customer's rules too
		check := &assistOut{Reply: out.Reply}
		if w.assistBlocked(check) == "" {
			s.Reply, s.ReplyStore = cutText(strings.TrimSpace(out.Reply), 1500), cutText(strings.TrimSpace(out.ReplyStore), 1500)
		}
	}
	if s.Fields == nil {
		s.Fields = []AssistField{}
	}
	sealed, err := a.sealCase(ctx, "summary", c.ID, s)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		if err := tx.QueryRow(ctx, `UPDATE assist_cases SET summary=$2, summary_lang=$3, intent=COALESCE(NULLIF($4,''), intent), urgent=$5,
				updated_at=now() WHERE id=$1 RETURNING status`, c.ID, sealed, s.Lang, s.Intent, s.Urgent).Scan(&status); err != nil {
			return err
		}
		if c.Kind == "store" {
			if err := notify(ctx, tx, Event{BranchID: c.BranchID}); err != nil {
				return err
			}
			if status == casePending {
				return enqueueAfter(ctx, tx, "assist_alert", assistJob{Case: c.ID}, assistAlert)
			}
		} else if c.BranchID != 0 {
			return notify(ctx, tx, Event{BranchID: c.BranchID})
		}
		return nil
	})
}

func cleanLines(in []string) []string {
	out := []string{}
	for _, s := range in {
		if s = strings.TrimSpace(s); s != "" && len(out) < 10 {
			out = append(out, cutText(s, 300))
		}
	}
	return out
}

// runAssistAlert reminds the store's desk of a need nobody took yet; the
// push says what kind it is, never what the customer wrote (Q14).
func (a *App) runAssistAlert(ctx context.Context, j assistJob) error {
	var branchID, customerID int64
	var store string
	err := a.DB.QueryRow(ctx, `SELECT c.branch_id, c.customer_id, b.name FROM assist_cases c JOIN branches b ON b.id=c.branch_id
		WHERE c.id=$1 AND c.kind='store' AND c.status='pending'`, j.Case).Scan(&branchID, &customerID, &store)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	rows, err := a.DB.Query(ctx, `SELECT DISTINCT r.user_id FROM user_branch_roles r JOIN users u ON u.id=r.user_id
		WHERE r.branch_id=$1 AND u.active AND r.role IN ('owner','manager','cashier')
		  AND EXISTS (SELECT 1 FROM rider_devices d WHERE d.user_id=r.user_id)`, branchID)
	if err != nil {
		return err
	}
	users, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	m := PushMessage{TitleKey: "sys.push.ast.title", Body: store, Tag: fmt.Sprintf("assist-%d", j.Case),
		URL: fmt.Sprintf("/merchant/messages?c=%d", customerID)}
	for _, u := range users {
		if err := a.sendPush(ctx, pushJob{UserID: u, Message: m}); err != nil {
			log.Printf("assist: reminder to user %d: %v", u, err)
		}
	}
	return nil
}

// ---- waiting for the staff first (the "idle" mode) ----

// runAssistIdle starts an inquiry for a customer nobody at the store answered
// in the minutes the store set.
func (a *App) runAssistIdle(ctx context.Context, j assistJob) error {
	cfg := a.assistCfg()
	if !cfg.On {
		return nil
	}
	var branchID, brandID, customerID int64
	if err := a.DB.QueryRow(ctx, `SELECT branch_id, COALESCE(brand_id,0), customer_id FROM chat_threads WHERE id=$1`, j.Thread).
		Scan(&branchID, &brandID, &customerID); err != nil {
		if isNoRows(err) {
			return nil
		}
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		// one at a time per conversation
		if _, err := tx.Exec(ctx, `SELECT 1 FROM chat_threads WHERE id=$1 FOR UPDATE`, j.Thread); err != nil {
			return err
		}
		var busy bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_messages WHERE thread_id=$1 AND id > $2 AND `+storeWroteSQL+`)
			OR EXISTS (SELECT 1 FROM assist_cases WHERE kind='store' AND thread_id=$1 AND status IN `+openStates+`)`, j.Thread, j.Msg).Scan(&busy); err != nil || busy {
			return err
		}
		s, err := assistSettingsOf(ctx, tx, branchID)
		if err != nil || !s.Enabled || s.Mode != "idle" {
			return err
		}
		if ok, err := a.assistMayStart(ctx, tx, "store", j.Thread, branchID, cfg); err != nil || !ok {
			return err
		}
		caseID, err := startAssistCase(ctx, tx, "store", j.Thread, branchID, brandID, customerID, "")
		if err != nil {
			return err
		}
		var latest int64
		if err := tx.QueryRow(ctx, `WITH m AS (UPDATE chat_messages SET assist_case_id=$3 WHERE thread_id=$1 AND id >= $2 AND sender='customer'
				AND assist_case_id IS NULL RETURNING id) SELECT COALESCE(max(id), 0) FROM m`, j.Thread, j.Msg, caseID).Scan(&latest); err != nil {
			return err
		}
		return enqueue(ctx, tx, "assist_reply", assistJob{Case: caseID, Msg: latest})
	})
}

// ---- the clock ----

// AssistSweep moves the inquiries time decides (§12.2): the customer who
// went quiet (handed on), the inquiry the staff handle with nothing new for
// a day (done).
func (a *App) AssistSweep(ctx context.Context) (int, error) {
	// not one the customer wrote to within the time, nor one whose answer is
	// being written: the clock runs from the last word of either side
	// (review 5b80f72 B22a-4)
	rows, err := a.DB.Query(ctx, `SELECT c.id FROM assist_cases c WHERE c.status IN ('active','confirming')
		AND c.updated_at < now() - make_interval(secs => $1)
		AND NOT EXISTS (SELECT 1 FROM chat_messages m WHERE c.kind='store' AND m.assist_case_id=c.id AND m.sender='customer'
			AND m.sent_at > now() - make_interval(secs => $1))
		AND NOT EXISTS (SELECT 1 FROM support_messages m WHERE c.kind='support' AND m.assist_case_id=c.id AND m.sender <> 'platform'
			AND m.sent_at > now() - make_interval(secs => $1))
		AND NOT EXISTS (SELECT 1 FROM jobs j WHERE j.kind='assist_reply' AND j.status='pending' AND (j.payload->>'case')::bigint = c.id)
		ORDER BY c.id LIMIT 50`, assistNoReply.Seconds())
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		// one that fails is written down; the others and the day's closing
		// still go on (review 5b80f72 B22a-10)
		if err := a.sweepAssistCase(ctx, id); err != nil {
			log.Printf("assist: sweep case %d: %v", id, err)
			continue
		}
		n++
	}
	tag, err := a.DB.Exec(ctx, `UPDATE assist_cases c SET status='done', done_at=now(), updated_at=now()
		WHERE c.status='handling' AND c.updated_at < now() - make_interval(secs => $1)
		  AND NOT EXISTS (SELECT 1 FROM chat_messages m WHERE c.kind='store' AND m.thread_id=c.thread_id AND m.sent_at > now() - make_interval(secs => $1))
		  AND NOT EXISTS (SELECT 1 FROM support_messages m WHERE c.kind='support' AND m.thread_id=c.thread_id AND m.sent_at > now() - make_interval(secs => $1))`,
		assistIdleDone.Seconds())
	if err != nil {
		return n, err
	}
	return n + int(tag.RowsAffected()), nil
}

// sweepAssistCase hands on an inquiry the customer went quiet in.
func (a *App) sweepAssistCase(ctx context.Context, id int64) error {
	c, err := a.loadAssistCase(ctx, a.DB, id, false)
	if err != nil {
		return err
	}
	w, err := a.assistLoad(ctx, c)
	if err != nil {
		return err
	}
	var upTo int64
	reason := handNoReply
	if len(w.lines) > 0 {
		upTo = w.lines[len(w.lines)-1].msgID
		if w.lines[len(w.lines)-1].From == "customer" {
			reason = handDown // the answer never came
		}
	}
	// the inquiry may hold more than the 30 messages read: the latest of all
	_ = a.DB.QueryRow(ctx, fmt.Sprintf(`SELECT COALESCE(max(id), 0) FROM %s WHERE assist_case_id=$1`, msgTable(c.Kind)), c.ID).Scan(&upTo)
	return a.assistHandOn(ctx, w, upTo, reason, nil)
}

// assistCleanup: what was sent to the model and what came back is kept 7
// days (docs/SECURITY_DESIGN.md Q12), the rest of the log 30; an inquiry
// goes with its conversation's messages.
var assistCleanup = append([]string{
	fmt.Sprintf(`UPDATE assist_call_logs SET sealed = NULL WHERE sealed IS NOT NULL AND created_at < now() - interval '%d days'`, assistLogDays),
	fmt.Sprintf(`DELETE FROM assist_call_logs WHERE created_at < now() - interval '%d days'`, assistLogRowDays),
	fmt.Sprintf(`DELETE FROM assist_cases WHERE started_at < now() - interval '%d days' AND status IN ('answered','done')`, chatKeepDays),
}, append(learnCleanup, memoryCleanup...)...)

// confirmChoices are the two buttons under the recap (§5.4).
func (a *App) confirmChoices(ctx context.Context, kind, lang string) []assistEntry {
	yes := a.sysText(ctx, lang, "sys.ast.yes")
	if kind == "support" {
		yes = a.sysText(ctx, lang, "sys.ast.yes_support")
	}
	return []assistEntry{{T: yes, A: "confirm"}, {T: a.sysText(ctx, lang, "sys.ast.more"), A: "amend"}}
}
