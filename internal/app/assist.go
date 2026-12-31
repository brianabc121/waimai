package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The message assistant (docs/MESSAGE_ASSISTANT_DESIGN.md): when a customer
// writes to a store, or a customer or a store writes to platform support, a
// language model answers first, asks what is needed, has the customer
// confirm it and hands a summary to the staff. It only reads: it never
// promises, works out money or changes anything.
//
// This file is the inquiry ("case") and its states (§5.6); assist_brain.go
// asks the model, assist_run.go is the background work, assist_desk.go what
// the staff and the platform see and do.

// The states of an inquiry.
const (
	caseActive     = "active"     // the assistant is asking
	caseConfirming = "confirming" // the customer was asked to confirm
	casePending    = "pending"    // handed on, nobody took it yet
	caseHandling   = "handling"   // a member of staff took it
	caseAnswered   = "answered"   // the assistant answered and nobody is needed
	caseDone       = "done"
)

// openStates are the states of an inquiry in progress: a conversation has
// one at most, and a customer's new message belongs to it.
const openStates = `('active','confirming','pending','handling')`

// Why an inquiry was handed to the staff (§5.5).
const (
	handConfirmed = "confirmed"        // the customer confirmed the summary
	handCustomer  = "customer_request" // asked for a person
	handStaff     = "staff"            // a member of staff wrote
	handSensitive = "sensitive"
	handTurns     = "turns"
	handNoReply   = "no_reply" // the customer went quiet
	handUnsure    = "unsure"
	handDown      = "unavailable" // the model failed, or a cap was reached
	handNotTaken  = "not_taken"   // a kind of request the store does not let it take
	handBlocked   = "needs_staff" // the answer promised or named money and was not sent
	handVoice     = "voice"       // a voice message or a video: the assistant does not listen (docs/IM_UX_DESIGN.md §6.11)
)

// The kinds of request of a store's customers (§5.3), in the settings' order.
var assistIntents = []string{"order_status", "aftersale", "change_order", "product", "booking", "invoice", "store_info", "other"}

// The kinds of request in platform support (§8.1).
var (
	supportCustomerIntents = []string{"complaint", "order_issue", "account", "payment", "suggestion", "other"}
	supportStoreIntents    = []string{"onboarding", "howto", "billing", "account_staff", "platforms", "bug", "suggestion", "other"}
)

const (
	// assistPromptVersion goes up with every change of the fixed prompts;
	// the platform's page shows it, and the evaluation records it. 2: the
	// sorting step and the code's look-up (docs/MESSAGE_ASSISTANT_COST_DESIGN.md);
	// 3: the store's offers, bringing one up, cards (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §5);
	// 4: the staff's corrections and style (§7); 5: the customer's memory (§6);
	// 6: a parcel store's lines and what it will not send (docs/PARCEL_DESIGN.md §18).
	// Run the evaluation on the platform's learning tab before and after a
	// change (§7.5): it records the version and marks what got worse.
	assistPromptVersion = 6
	// assistBriefRules is how many of the staff's corrections the store's
	// brief carries (the most used).
	assistBriefRules = 5

	assistDebounce = 3 * time.Second  // a customer often splits one sentence in three
	assistWatching = 30 * time.Second // the staff have the conversation open: wait this long
	assistQuietFor = 30 * time.Minute // the staff wrote this recently: no new inquiry
	assistNoReply  = 10 * time.Minute
	assistIdleDone = 24 * time.Hour // handling, nothing new: done
	assistAlert    = 20 * time.Second
	// assistPerCustomer caps a customer's inquiries with one store a day (§11.6).
	assistPerCustomer = 5
	assistMaxMsgs     = 30 // messages of the inquiry sent to the model
	assistLogDays     = 7  // what was sent to the model is kept this long (docs/SECURITY_DESIGN.md Q12)
	assistLogRowDays  = 30 // and the rest of the log (the usage page counts its steps)
	assistPlatformFAQ = 200
	assistNameMax     = 12
	assistTextMax     = 1000
)

// ---- the platform's settings ----

type assistConfig struct {
	On, SupportOn bool
	Model         string
	DailyCases    int
	DailyTokens   int64
	MonthlyTokens int64 // 0: no cap
	MaxTurns      int
}

func (a *App) assistCfg() assistConfig {
	a.mu.RLock()
	cfg := a.effective
	a.mu.RUnlock()
	if cfg == nil {
		cfg = &a.base
	}
	c := assistConfig{On: cfg.AssistantOn == "true", SupportOn: cfg.SupportAssistantOn == "true",
		Model: strings.TrimSpace(cfg.AssistantModel), DailyCases: 50, DailyTokens: 500000, MaxTurns: 8}
	if n, err := strconv.Atoi(cfg.AssistantDailyCases); err == nil && n > 0 {
		c.DailyCases = n
	}
	if n, err := strconv.ParseInt(cfg.AssistantDailyTokens, 10, 64); err == nil && n > 0 {
		c.DailyTokens = n
	}
	if n, err := strconv.ParseInt(cfg.AssistantMonthlyTokens, 10, 64); err == nil && n > 0 {
		c.MonthlyTokens = n
	}
	if n, err := strconv.Atoi(cfg.AssistantMaxTurns); err == nil && n > 0 {
		c.MaxTurns = n
	}
	return c
}

func checkAssistLimit(key, v string) error {
	n, err := strconv.ParseInt(v, 10, 64)
	lo, hi := int64(1), int64(10000)
	switch key {
	case "ASSISTANT_DAILY_TOKENS":
		lo, hi = 1000, 1_000_000_000
	case "ASSISTANT_MONTHLY_TOKENS":
		lo, hi = 0, 1_000_000_000_000
	case "ASSISTANT_MAX_TURNS":
		lo, hi = 2, 20
	}
	if err != nil || n < lo || n > hi {
		return ErrValidation(fmt.Sprintf("%s must be a number from %d to %d", key, lo, hi))
	}
	return nil
}

// ---- a store's settings ----

// AssistSettings is a store's message assistant (§7.4).
type AssistSettings struct {
	Enabled          bool     `json:"enabled"`
	Mode             string   `json:"mode"` // instant, idle, closed
	IdleMinutes      int      `json:"idle_minutes"`
	Name             string   `json:"name"`
	Greeting         string   `json:"greeting"`
	Intents          []string `json:"intents"`
	BookingQuestions []string `json:"booking_questions"`
	HandoffWords     []string `json:"handoff_words"`
	// Promote: the assistant may bring up one offer itself, once an
	// inquiry, when the customer asks about products or a booking (§5.3).
	// PromoteDefault: the store never changed it, so it follows the
	// platform's default (ASSISTANT_PROMOTE_DEFAULT, §10).
	Promote        bool `json:"promote"`
	PromoteDefault bool `json:"promote_default"`
	// LearnReview: what the assistant learns waits for the owner or a
	// manager before it is used ("学到的东西先给我看再用", off: §7.4, Q17).
	LearnReview bool `json:"learn_review"`
	// Remember: the assistant remembers what the store's customers say of
	// themselves ("记住顾客的偏好", on: §6).
	Remember  bool       `json:"remember"`
	UpdatedAt *time.Time `json:"updated_at"`
	UpdatedBy string     `json:"updated_by"`
	// Saved is false for a store that never changed anything: the defaults.
	Saved bool `json:"saved"`
}

func defaultAssistSettings() *AssistSettings {
	return &AssistSettings{Enabled: true, Mode: "instant", IdleMinutes: 3, Intents: slices.Clone(assistIntents),
		BookingQuestions: []string{}, HandoffWords: []string{}, Promote: true, PromoteDefault: true, Remember: true}
}

func assistSettingsOf(ctx context.Context, q Querier, branchID int64) (*AssistSettings, error) {
	s := defaultAssistSettings()
	var at time.Time
	var promote *bool
	err := q.QueryRow(ctx, `SELECT s.enabled, s.mode, s.idle_minutes, s.name, s.greeting, s.intents, s.booking_questions, s.handoff_words,
			s.promote, s.learn_review, s.remember, s.updated_at, COALESCE(NULLIF(u.display_name,''), u.username, '')
		FROM assist_settings s LEFT JOIN users u ON u.id = s.updated_by WHERE s.branch_id=$1`, branchID).
		Scan(&s.Enabled, &s.Mode, &s.IdleMinutes, &s.Name, &s.Greeting, &s.Intents, &s.BookingQuestions, &s.HandoffWords, &promote,
			&s.LearnReview, &s.Remember, &at, &s.UpdatedBy)
	if isNoRows(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if promote != nil {
		s.Promote, s.PromoteDefault = *promote, false
	}
	s.UpdatedAt, s.Saved = &at, true
	return s, nil
}

// promoteDefault is the platform's default for "主动提活动" (on unless
// turned off): the stores that never changed it follow it.
func (a *App) promoteDefault() bool {
	a.mu.RLock()
	cfg := a.effective
	a.mu.RUnlock()
	if cfg == nil {
		cfg = &a.base
	}
	return strings.TrimSpace(cfg.AssistantPromoteDefault) != "false"
}

// assistSettings is a store's settings with the platform's defaults filled in.
func (a *App) assistSettings(ctx context.Context, q Querier, branchID int64) (*AssistSettings, error) {
	s, err := assistSettingsOf(ctx, q, branchID)
	if err == nil && s.PromoteDefault {
		s.Promote = a.promoteDefault()
	}
	return s, err
}

// AssistSettingsOf is a store's settings for its settings page.
func (a *App) AssistSettingsOf(ctx context.Context, branchID int64) (*AssistSettings, error) {
	return a.assistSettings(ctx, a.DB, branchID)
}

// cleanList trims, drops empty and repeated lines, and checks the sizes.
func cleanList(in []string, most, longest int, what string) ([]string, error) {
	out := []string{}
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" || slices.Contains(out, v) {
			continue
		}
		if utf8.RuneCountInString(v) > longest {
			return nil, ErrValidation(fmt.Sprintf("%s: a line has %d characters at most", what, longest))
		}
		out = append(out, v)
	}
	if len(out) > most {
		return nil, ErrValidation(fmt.Sprintf("%s: %d at most", what, most))
	}
	return out, nil
}

// SaveAssistSettings saves a store's settings.
func (a *App) SaveAssistSettings(ctx context.Context, branchID, userID int64, in AssistSettings) (*AssistSettings, error) {
	switch in.Mode {
	case "instant", "idle", "closed":
	default:
		return nil, ErrValidation("mode must be instant, idle or closed")
	}
	if in.IdleMinutes != 1 && in.IdleMinutes != 3 && in.IdleMinutes != 5 {
		return nil, ErrValidation("idle_minutes must be 1, 3 or 5")
	}
	in.Name = strings.TrimSpace(in.Name)
	if utf8.RuneCountInString(in.Name) > assistNameMax {
		return nil, ErrValidation("the assistant's name has 12 characters at most")
	}
	in.Greeting = strings.TrimSpace(in.Greeting)
	if utf8.RuneCountInString(in.Greeting) > 200 {
		return nil, ErrValidation("the first sentence has 200 characters at most")
	}
	// the customer must always be told that it is an AI (§6.2, Q15)
	if in.Greeting != "" && !saysAI(in.Greeting) {
		return nil, Err(http.StatusUnprocessableEntity, "ASSIST_NEEDS_AI", "the first sentence must keep the words 智能助手（AI）")
	}
	intents := []string{}
	for _, k := range in.Intents {
		if !slices.Contains(assistIntents, k) {
			return nil, ErrValidation("unknown kind of request " + k)
		}
		if !slices.Contains(intents, k) {
			intents = append(intents, k)
		}
	}
	qs, err := cleanList(in.BookingQuestions, 5, 60, "booking questions")
	if err != nil {
		return nil, err
	}
	words, err := cleanList(in.HandoffWords, 30, 20, "words")
	if err != nil {
		return nil, err
	}
	// a store that keeps the platform's default goes on following it
	cur, err := assistSettingsOf(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	var promote *bool
	if !cur.PromoteDefault || in.Promote != a.promoteDefault() {
		promote = &in.Promote
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// the switch and when it answers may be the head office's (设置下发,
		// docs/CHAIN_DESIGN.md §24.21); the store's row is held against a
		// hand-down at the same time
		if _, err := tx.Exec(ctx, `SELECT 1 FROM branches WHERE id=$1 FOR UPDATE`, branchID); err != nil {
			return err
		}
		if err := checkHQLocks(ctx, tx, branchID, map[string]SettingValue{"assist": {On: ptr(in.Enabled), When: in.Mode}}); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO assist_settings (branch_id, enabled, mode, idle_minutes, name, greeting, intents, booking_questions,
				handoff_words, promote, learn_review, remember, updated_by, updated_at) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$13,$12, now())
			ON CONFLICT (branch_id) DO UPDATE SET enabled=EXCLUDED.enabled, mode=EXCLUDED.mode, idle_minutes=EXCLUDED.idle_minutes,
				name=EXCLUDED.name, greeting=EXCLUDED.greeting, intents=EXCLUDED.intents, booking_questions=EXCLUDED.booking_questions,
				handoff_words=EXCLUDED.handoff_words, promote=EXCLUDED.promote, learn_review=EXCLUDED.learn_review, remember=EXCLUDED.remember,
				updated_by=EXCLUDED.updated_by, updated_at=now()`,
			branchID, in.Enabled, in.Mode, in.IdleMinutes, in.Name, in.Greeting, intents, qs, words, promote, in.LearnReview, userID, in.Remember)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.AssistSettingsOf(ctx, branchID)
}

// ---- questions and answers ----

// AssistFAQ is one of a store's (or the platform's) questions and answers.
type AssistFAQ struct {
	ID       int64  `json:"id"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
	Sort     int    `json:"sort"`
}

func assistFAQs(ctx context.Context, q Querier, branchID int64) ([]AssistFAQ, error) {
	where, args := `branch_id IS NULL AND merchant_id IS NULL`, []any{}
	if branchID != 0 {
		where, args = `branch_id=$1 AND kind='faq' AND origin='manual'`, []any{branchID}
	}
	rows, err := q.Query(ctx, `SELECT id, question, answer, sort FROM assist_faqs WHERE `+where+` ORDER BY sort, id`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AssistFAQ, error) {
		var f AssistFAQ
		return f, r.Scan(&f.ID, &f.Question, &f.Answer, &f.Sort)
	})
}

// AssistFAQs lists the questions and answers a store's owner wrote (the
// learnt ones are on the knowledge tab, assist_kb.go); branchID 0 the
// platform's.
func (a *App) AssistFAQs(ctx context.Context, branchID int64) ([]AssistFAQ, error) {
	return assistFAQs(ctx, a.DB, branchID)
}

// SaveAssistFAQ adds (id 0) or changes one; branchID 0 is the platform's.
func (a *App) SaveAssistFAQ(ctx context.Context, branchID, userID int64, f AssistFAQ) (*AssistFAQ, error) {
	f.Question, f.Answer = strings.TrimSpace(f.Question), strings.TrimSpace(f.Answer)
	if f.Question == "" || f.Answer == "" || utf8.RuneCountInString(f.Question) > 200 || utf8.RuneCountInString(f.Answer) > 1000 {
		return nil, ErrValidation("a question has 1 to 200 characters and its answer 1 to 1000")
	}
	var branch *int64
	most := assistPlatformFAQ
	if branchID != 0 {
		branch = &branchID
		// a store's own questions count toward its knowledge's limit (the
		// learnt ones make room by themselves, assist_compress.go)
		l, err := kbLimits(ctx, a.DB, branchID)
		if err != nil {
			return nil, err
		}
		most = l.MaxFAQs
	}
	if f.ID == 0 {
		var n int
		if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM assist_faqs WHERE branch_id IS NOT DISTINCT FROM $1 AND merchant_id IS NULL
				AND kind='faq' AND origin='manual' AND status <> 'archived'`, branch).Scan(&n); err != nil {
			return nil, err
		}
		if n >= most {
			return nil, ErrValidation(fmt.Sprintf("%d questions at most", most))
		}
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			err := tx.QueryRow(ctx, `INSERT INTO assist_faqs (branch_id, question, answer, sort, updated_by)
				VALUES ($1,$2,$3, COALESCE((SELECT max(sort)+1 FROM assist_faqs WHERE branch_id IS NOT DISTINCT FROM $1 AND merchant_id IS NULL), 0), $4)
				RETURNING id, sort`, branch, f.Question, f.Answer, userID).Scan(&f.ID, &f.Sort)
			if err != nil || branchID == 0 {
				return err
			}
			return addLearnEvent(ctx, tx, learnEvent{BranchID: branchID, Kind: "added", ItemID: f.ID, ActorID: userID, Question: f.Question, Answer: f.Answer})
		})
		return &f, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var brand int64
		err := tx.QueryRow(ctx, `UPDATE assist_faqs SET question=$3, answer=$4, origin='manual', updated_by=$5, updated_at=now(),
				prev = CASE WHEN branch_id IS NULL THEN NULL ELSE jsonb_build_object('question', question, 'answer', answer, 'origin', origin,
					'status', status, 'paused_reason', paused_reason, 'taught_by', taught_by, 'at', now()) END
			WHERE id=$1 AND branch_id IS NOT DISTINCT FROM $2 AND merchant_id IS NULL AND kind='faq' RETURNING COALESCE(brand_id, 0)`,
			f.ID, branch, f.Question, f.Answer, userID).Scan(&brand)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil || branchID == 0 {
			return err
		}
		// what changed the knowledge is on its page, as when it is changed
		// there (review 58fcf7d L50)
		return addLearnEvent(ctx, tx, learnEvent{BranchID: branchID, BrandID: brand, Kind: "edited", ItemID: f.ID, ActorID: userID,
			Question: f.Question, Answer: f.Answer})
	})
	if err != nil {
		return nil, err
	}
	return &f, nil
}

// DeleteAssistFAQ takes a question away; a store's is kept on its
// knowledge's page as deleted, and by whom.
func (a *App) DeleteAssistFAQ(ctx context.Context, branchID, userID, id int64) error {
	var branch *int64
	if branchID != 0 {
		branch = &branchID
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var q, ans string
		var brand int64
		err := tx.QueryRow(ctx, `DELETE FROM assist_faqs WHERE id=$1 AND branch_id IS NOT DISTINCT FROM $2 AND merchant_id IS NULL AND kind='faq'
			RETURNING question, answer, COALESCE(brand_id, 0)`, id, branch).Scan(&q, &ans, &brand)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil || branchID == 0 {
			return err
		}
		return addLearnEvent(ctx, tx, learnEvent{BranchID: branchID, BrandID: brand, Kind: "deleted", ItemID: id, ActorID: userID,
			Question: q, Answer: ans})
	})
}

// ---- the inquiry ----

// AssistField is one piece of what the customer needs, with the customer's
// messages it was read from.
type AssistField struct {
	Key   string  `json:"key"`
	Label string  `json:"label"`
	Value string  `json:"value"`
	Src   []int64 `json:"src"`
	// Verified is false when the sources named were not the customer's
	// messages of this inquiry: the desk shows it as inferred (§7.1).
	Verified bool `json:"verified"`
}

// assistCase is an inquiry as the background work reads it.
type assistCase struct {
	ID         int64
	Kind       string
	ThreadID   int64
	BranchID   int64
	BrandID    int64
	CustomerID int64
	Party      string
	Status     string
	Intent     string
	Urgent     bool
	Lang       string
	Fields     []AssistField
	Answered   []string
	Turns      int
	Waited     bool
	StartedAt  time.Time
	LastBotAt  *time.Time
	Summary    json.RawMessage
	// Tier is the reply tier so far (s, m, l): it only goes up.
	Tier, TierWhy string
	// RollingSummary sums up the messages up to RollingUpto.
	RollingSummary string
	RollingUpto    int64
	// PromoMentioned is the offer the assistant brought up itself (once an inquiry).
	PromoMentioned string
}

// changed is the hint to the store that its conversation shows this inquiry
// anew: one with a customer, or the store's own with the platform.
func (c *assistCase) changed() Event {
	if c.Kind == "store" {
		return storeChatEvent(c.BranchID, c.CustomerID)
	}
	return supportEvent(c.BranchID)
}

const assistCaseCols = `id, kind, thread_id, COALESCE(branch_id,0), COALESCE(brand_id,0), COALESCE(customer_id,0), party, status,
	intent, urgent, lang, fields, answered, turns, waited, started_at, last_bot_at, summary, tier, tier_why, rolling_summary, rolling_upto,
	promo_mentioned`

func (a *App) scanAssistCase(ctx context.Context, row pgx.Row) (*assistCase, error) {
	c := &assistCase{}
	var fields, answered, summary, rolling []byte
	err := row.Scan(&c.ID, &c.Kind, &c.ThreadID, &c.BranchID, &c.BrandID, &c.CustomerID, &c.Party, &c.Status, &c.Intent, &c.Urgent,
		&c.Lang, &fields, &answered, &c.Turns, &c.Waited, &c.StartedAt, &c.LastBotAt, &summary, &c.Tier, &c.TierWhy, &rolling, &c.RollingUpto,
		&c.PromoMentioned)
	if err != nil {
		return nil, err
	}
	// sealed (assist_seal.go)
	_ = json.Unmarshal(a.openCase(ctx, "fields", c.ID, fields), &c.Fields)
	_ = json.Unmarshal(a.openCase(ctx, "answered", c.ID, answered), &c.Answered)
	if s := a.openCase(ctx, "summary", c.ID, summary); len(s) > 0 {
		c.Summary = s
	}
	c.RollingSummary = string(a.openCase(ctx, "rolling_summary", c.ID, rolling))
	if c.Fields == nil {
		c.Fields = []AssistField{}
	}
	return c, nil
}

func (a *App) loadAssistCase(ctx context.Context, q Querier, id int64, lock bool) (*assistCase, error) {
	sql := `SELECT ` + assistCaseCols + ` FROM assist_cases WHERE id=$1`
	if lock {
		sql += ` FOR UPDATE`
	}
	return a.scanAssistCase(ctx, q.QueryRow(ctx, sql, id))
}

// open reports whether the assistant still talks in the inquiry.
func (c *assistCase) talking() bool { return c.Status == caseActive || c.Status == caseConfirming }

// ---- the assistant's own messages ----

// assistEx is what an assistant's message carries beside its text: the
// pages show the "AI" mark, the name and the buttons from it. sig proves the
// message is this system's: a browser signed in as the store cannot pass a
// message of its own off as the assistant's. It covers who sends it to whom,
// the text and when, so that the ex of a message the store's staff saw
// cannot be put on another text, to another customer, or sent again later
// (CODEX_REVIEW_979ad91 M10).
type assistEx struct {
	Bot     bool          `json:"bot"`
	Case    int64         `json:"case"`
	Name    string        `json:"name"`
	Choices []assistEntry `json:"choices,omitempty"`
	Picker  bool          `json:"picker,omitempty"`
	// C are the products and offers shown under the message (§5.4), as card
	// messages carry them (docs/CARD_MESSAGE_DESIGN.md §6.5); the signature
	// covers them. Older messages had them written out under "cards".
	C []CardRef `json:"c,omitempty"`
	// KB are the learnt pieces the answer had: the desk shows where they
	// came from under the message (§8.1).
	KB []int64 `json:"kb,omitempty"`
	// Forgot: the customer asked to be forgotten and was; the pages show a
	// line about it (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §6.2).
	Forgot bool   `json:"forgot,omitempty"`
	State  string `json:"state,omitempty"` // the inquiry's state after this message
	Nonce  string `json:"n"`
	At     int64  `json:"at"` // when it was signed, Unix seconds
	Sig    string `json:"sig"`
}

// assistSigFor is how long a signed assistant's message may take to be
// checked and kept.
const assistSigFor = 5 * time.Minute

// assistEntry is a button under an assistant's message: tapping it sends T,
// with A (confirm, amend) in the message's ex.
type assistEntry struct {
	T string `json:"t"`
	A string `json:"a,omitempty"`
}

func (a *App) assistSig(caseID int64, nonce string, at int64, from, to, text string, cards []CardRef) string {
	m := hmac.New(sha256.New, a.Secret)
	fmt.Fprintf(m, "assist:%d:%s:%d:%s:%s:", caseID, nonce, at, from, to)
	m.Write([]byte(strings.TrimSpace(text)))
	if len(cards) > 0 {
		// the cards too: the same text cannot go out under other cards
		m.Write([]byte("\x00cards:" + cardsBody(cards)))
	}
	return hex.EncodeToString(m.Sum(nil))[:32]
}

// assistBotEx reads a message's ex: whether this system's assistant sent it,
// from this account to that one, with this text, a moment ago.
func (a *App) assistBotEx(ex, from, to, text string) (bool, int64) {
	if !strings.Contains(ex, `"bot"`) {
		return false, 0
	}
	var e assistEx
	if json.Unmarshal([]byte(ex), &e) != nil || !e.Bot {
		return false, 0
	}
	if age := time.Since(time.Unix(e.At, 0)); age > assistSigFor || age < -time.Minute {
		return false, 0
	}
	return hmac.Equal([]byte(e.Sig), []byte(a.assistSig(e.Case, e.Nonce, e.At, from, to, text, e.C))), e.Case
}

// storeWroteSQL picks the messages someone at the store wrote: not the
// assistant's, nor what this system sent for the store (the closed store's
// answer, the cards of a sending, an offer outside the window) (review
// 5b80f72 B22a-3). platformWroteSQL is the same for platform support.
const (
	storeWroteSQL = `(sender='store' AND NOT bot AND NOT promo AND NOT (ex IS NOT NULL AND ex ? 'send')
		AND NOT (kind = 'text' AND COALESCE(ex->>'auto', '') = 'true' AND COALESCE(ex->>'uid', '0') IN ('0', '')))`
	platformWroteSQL = `(sender='platform' AND NOT bot
		AND NOT (kind = 'text' AND COALESCE(ex->>'auto', '') = 'true' AND COALESCE(ex->>'uid', '0') IN ('0', '')))`
)

// aiWord is "AI" as a word of its own: not the letters inside "available"
// or "email" (review 5b80f72 B22a-13); next to Chinese or a bracket it counts.
var aiWord = regexp.MustCompile(`(?i)(^|[^a-z0-9])ai($|[^a-z0-9])`)

// saysAI says a sentence tells the customer they are talking to an AI.
func saysAI(s string) bool {
	return aiWord.MatchString(s) || strings.Contains(s, "智能助手") || strings.Contains(s, "人工智能")
}

// assistBotLate says a message is the assistant's own, signed by it, that
// came back after its signature's time (review 5b80f72 B22a-12): the
// assistant stored it already, so it is not kept again as the staff's.
func (a *App) assistBotLate(ex, from, to, text string) bool {
	var e assistEx
	if !strings.Contains(ex, `"bot"`) || json.Unmarshal([]byte(ex), &e) != nil || !e.Bot {
		return false
	}
	if time.Since(time.Unix(e.At, 0)) <= assistSigFor {
		return false
	}
	return hmac.Equal([]byte(e.Sig), []byte(a.assistSig(e.Case, e.Nonce, e.At, from, to, text, e.C)))
}

// ---- when a message comes ----

// assistGate is what the assistant decided about a customer's message,
// inside the transaction that stored it.
type assistGate struct {
	// Quiet: the assistant is on it; the staff are not told (§7.2).
	Quiet bool
	// Took: the assistant answers instead of the closed store's
	// automatic sentence.
	Took bool
}

// assistJob is what the background work gets for an inquiry.
type assistJob struct {
	Case int64 `json:"case"`
	// Msg is the customer's message the job was queued for: a newer one has
	// its own job, and this one does nothing.
	Msg  int64 `json:"msg,omitempty"`
	Turn int   `json:"turn,omitempty"`
	// for an inquiry not yet started (the idle mode)
	Thread int64 `json:"thread,omitempty"`
	// Note: learn from the correction written with a "not right" rating.
	Note bool `json:"note,omitempty"`
}

// assistStoreMessage runs in chatKeep's transaction, after a fresh
// message of a store conversation was stored as msgID.
func (a *App) assistStoreMessage(ctx context.Context, tx pgx.Tx, m *chatMsg, threadID, msgID int64, at time.Time) (assistGate, error) {
	var g assistGate
	if m.sender == "store" {
		// what this system sent for the store (the closed store's answer, a
		// sending of cards, an offer outside the window) is nobody at the
		// store taking the conversation over (review 5b80f72 B22a-3)
		if m.auto || m.send != nil || m.promo {
			return g, nil
		}
		return g, a.assistStaffWrote(ctx, tx, "store", threadID, msgID, m.staffID, m.kind, m.body)
	}
	if err := memoryWrote(ctx, tx, m.branchID, m.customerID, at); err != nil {
		return g, err
	}
	cfg := a.assistCfg()
	if !cfg.On {
		return g, nil
	}
	// "忘掉我的信息" is the code's to answer, whoever is talking (§6.2 of the second version)
	forget := m.kind == "text" && m.customerID != 0 && forgetAsked(m.body)
	// a lone "谢谢", "好的", "拜拜" sticker asks nothing: no answer, no cost (Q21)
	polite := m.kind == "sticker" && a.stickerPolite(ctx, m.body)
	var caseID int64
	var status string
	err := tx.QueryRow(ctx, `SELECT id, status FROM assist_cases WHERE kind='store' AND thread_id=$1 AND status IN `+openStates+` FOR UPDATE`,
		threadID).Scan(&caseID, &status)
	if err != nil && !isNoRows(err) {
		return g, err
	}
	if caseID == 0 && polite {
		return g, nil
	}
	if caseID != 0 {
		if _, err := tx.Exec(ctx, `UPDATE chat_messages SET assist_case_id=$2 WHERE id=$1`, msgID, caseID); err != nil {
			return g, err
		}
		if polite {
			// nothing to answer; while the assistant is on it the staff need not look
			g.Quiet = status == caseActive || status == caseConfirming
			return g, nil
		}
		if err := a.memorySoon(ctx, tx, caseID, msgID); err != nil {
			return g, err
		}
		if status != caseActive && status != caseConfirming {
			if forget {
				return g, enqueueAfter(ctx, tx, "assist_forget", assistJob{Case: caseID, Msg: msgID}, assistDebounce)
			}
			// handed on: the staff read it as any message; the assistant says
			// once that they are on it when they have not answered for a while
			return g, a.stillWaiting(ctx, tx, "store", caseID, msgID)
		}
		g.Quiet, g.Took = true, true
		return g, enqueueAfter(ctx, tx, "assist_reply", assistJob{Case: caseID, Msg: msgID}, assistDebounce)
	}
	s, err := assistSettingsOf(ctx, tx, m.branchID)
	if err != nil || !s.Enabled {
		return g, err
	}
	b, err := branchByIDTx(ctx, tx, m.branchID)
	if err != nil {
		return g, err
	}
	if forget {
		// whatever the hours, the staff writing lately or the day's inquiries
		return g, a.forgetCase(ctx, tx, &g, "store", threadID, msgID, m.branchID, m.brandID, m.customerID, "")
	}
	open := b.takesOrders() && b.isOpen(at)
	if s.Mode == "closed" && open {
		return g, nil
	}
	if ok, err := a.assistMayStart(ctx, tx, "store", threadID, m.branchID, cfg); err != nil || !ok {
		return g, err
	}
	if s.Mode == "idle" {
		// the staff have a few minutes first; the message is theirs until then
		return g, enqueueAfter(ctx, tx, "assist_idle", assistJob{Thread: threadID, Msg: msgID}, time.Duration(s.IdleMinutes)*time.Minute)
	}
	if caseID, err = startAssistCase(ctx, tx, "store", threadID, m.branchID, m.brandID, m.customerID, ""); err != nil {
		return g, err
	}
	if _, err := tx.Exec(ctx, `UPDATE chat_messages SET assist_case_id=$2 WHERE id=$1`, msgID, caseID); err != nil {
		return g, err
	}
	if err := a.memorySoon(ctx, tx, caseID, msgID); err != nil {
		return g, err
	}
	g.Quiet, g.Took = true, true
	return g, enqueueAfter(ctx, tx, "assist_reply", assistJob{Case: caseID, Msg: msgID}, assistDebounce)
}

// branchByIDTx reads a store inside a transaction.
func branchByIDTx(ctx context.Context, q Querier, id int64) (*Branch, error) {
	return scanBranch(q.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, id))
}

func startAssistCase(ctx context.Context, tx pgx.Tx, kind string, threadID, branchID, brandID, customerID int64, party string) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `INSERT INTO assist_cases (kind, thread_id, branch_id, brand_id, customer_id, party, status)
		VALUES ($1,$2,$3,$4,$5,$6,'active') RETURNING id`, kind, threadID, nullID(branchID), nullID(brandID), nullID(customerID), party).Scan(&id)
	return id, err
}

// assistMayStart checks what keeps the assistant from starting an inquiry
// (§5.2, §10.6, §11.5, §11.6). branchID is the store the usage goes to; 0
// is the platform's.
func (a *App) assistMayStart(ctx context.Context, q Querier, kind string, threadID, branchID int64, cfg assistConfig) (bool, error) {
	if !a.assistHasLine(ctx, q) {
		return false, nil
	}
	msgs := "chat_messages"
	staff := storeWroteSQL
	if kind == "support" {
		msgs, staff = "support_messages", platformWroteSQL
	}
	var staffLately bool
	var today, storeToday int
	err := q.QueryRow(ctx, fmt.Sprintf(`SELECT
		EXISTS (SELECT 1 FROM %s WHERE thread_id=$1 AND %s AND NOT bot AND sent_at > now() - make_interval(secs => $3)),
		(SELECT count(*) FROM assist_cases WHERE kind=$2 AND thread_id=$1 AND started_at > now() - interval '1 day' AND NOT only_forget),
		(SELECT count(*) FROM assist_cases WHERE kind=$2 AND branch_id IS NOT DISTINCT FROM $4 AND $4 IS NOT NULL
			AND started_at > now() - interval '1 day' AND NOT only_forget)`, msgs, staff),
		threadID, kind, assistQuietFor.Seconds(), nullID(branchID)).Scan(&staffLately, &today, &storeToday)
	if err != nil || staffLately || today >= assistPerCustomer || (branchID != 0 && storeToday >= cfg.DailyCases) {
		return false, err
	}
	over, err := a.assistOverTokens(ctx, q, branchID, cfg)
	if err != nil || over {
		return false, err
	}
	return !a.assistPaused(ctx, q, branchID), nil
}

// assistHasLine: the assistant answers only through a line that may take
// customers' chats (docs/SECURITY_DESIGN.md Q13); without one every message
// is the staff's. The tests' stand-in models need none.
func (a *App) assistHasLine(ctx context.Context, q Querier) bool {
	if a.aiGateway().chatOn() {
		return true
	}
	m, _, err := a.assistModelsNow(ctx, q)
	return err == nil && m.allStub()
}

// assistFeatures are the usage records' names of the assistant's calls.
const assistFeatures = `('chat_assistant','support_assistant')`

// assistFeaturesAll adds the debug page's calls, for the usage page's steps.
const assistFeaturesAll = `('chat_assistant','support_assistant','assistant_debug')`

// assistOverTokens reports whether a store's day, or the platform's month,
// has used up its tokens.
func (a *App) assistOverTokens(ctx context.Context, q Querier, branchID int64, cfg assistConfig) (bool, error) {
	if branchID != 0 {
		var used int64
		if err := q.QueryRow(ctx, `SELECT COALESCE(sum(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens), 0)
			FROM ai_calls WHERE branch_id=$1 AND feature IN `+assistFeatures+` AND created_at > now() - interval '24 hours'`, branchID).Scan(&used); err != nil {
			return false, err
		}
		if used >= cfg.DailyTokens {
			return true, nil
		}
	}
	if cfg.MonthlyTokens > 0 {
		var used int64
		if err := q.QueryRow(ctx, `SELECT COALESCE(sum(input_tokens + output_tokens + cache_read_tokens + cache_write_tokens), 0)
			FROM ai_calls WHERE feature IN `+assistFeatures+` AND created_at >= date_trunc('month', now())`).Scan(&used); err != nil {
			return false, err
		}
		if used >= cfg.MonthlyTokens {
			return true, nil
		}
	}
	return false, nil
}

// assistPaused: the last five calls for the store all failed, the latest
// within ten minutes (§11.5). Its new messages go to the staff meanwhile.
func (a *App) assistPaused(ctx context.Context, q Querier, branchID int64) bool {
	var failed int
	var latest *time.Time
	err := q.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status='failed'), max(created_at) FROM (
			SELECT status, created_at FROM ai_calls WHERE branch_id IS NOT DISTINCT FROM $1 AND feature IN `+assistFeatures+`
			ORDER BY id DESC LIMIT 5) x`, nullID(branchID)).Scan(&failed, &latest)
	return err == nil && failed >= 5 && latest != nil && time.Since(*latest) < 10*time.Minute
}

// assistStaffWrote: a member of staff wrote in the conversation. The
// assistant stops at once, and the inquiry is theirs (§5.5).
func (a *App) assistStaffWrote(ctx context.Context, tx pgx.Tx, kind string, threadID, msgID, staffID int64, msgKind, body string) error {
	var caseID int64
	var hadSummary bool
	err := tx.QueryRow(ctx, `UPDATE assist_cases SET
			handoff_reason = CASE WHEN status IN ('active','confirming') THEN 'staff' ELSE handoff_reason END,
			handed_at = COALESCE(handed_at, now()), status='handling',
			taken_by = COALESCE(taken_by, $3), taken_at = COALESCE(taken_at, now()), updated_at=now()
		WHERE kind=$1 AND thread_id=$2 AND status IN ('active','confirming','pending')
		RETURNING id, summary IS NOT NULL`, kind, threadID, nullID(staffID)).Scan(&caseID, &hadSummary)
	if isNoRows(err) {
		// a message in an inquiry the staff already handle belongs to it, and
		// so does one right after the assistant answered: the staff setting it
		// right (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7.1 ②)
		err = tx.QueryRow(ctx, fmt.Sprintf(`UPDATE %s SET assist_case_id=(SELECT id FROM assist_cases WHERE kind=$1 AND thread_id=$2
			AND (status='handling' OR (status='answered' AND done_at > now() - make_interval(hours => $4))) ORDER BY id DESC LIMIT 1)
			WHERE id=$3 RETURNING COALESCE(assist_case_id, 0)`, msgTable(kind)), kind, threadID, msgID, learnAnsweredHours).Scan(&caseID)
		if err != nil {
			return err
		}
		return a.assistStaffTaught(ctx, tx, kind, threadID, caseID, msgID, staffID, msgKind, body)
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, fmt.Sprintf(`UPDATE %s SET assist_case_id=$2 WHERE id=$1`, msgTable(kind)), msgID, caseID); err != nil {
		return err
	}
	if !hadSummary {
		// what the assistant gathered before the staff came in is still worth a card
		if err := enqueue(ctx, tx, "assist_summary", assistJob{Case: caseID}); err != nil {
			return err
		}
	}
	return a.assistStaffTaught(ctx, tx, kind, threadID, caseID, msgID, staffID, msgKind, body)
}

// assistStaffTaught: what a member of staff sends from the back office
// teaches the assistant (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §7.1): the
// inquiry is learnt from ten minutes after their latest message in it, and
// the message may become a sample of how the staff write.
func (a *App) assistStaffTaught(ctx context.Context, tx pgx.Tx, kind string, threadID, caseID, msgID, staffID int64, msgKind, body string) error {
	if kind != "store" || staffID == 0 || !a.learnOn() || !a.assistCfg().On {
		return nil
	}
	if caseID != 0 {
		if err := a.learnSoon(ctx, tx, kind, caseID, msgID); err != nil {
			return err
		}
	}
	if msgKind != "text" {
		return nil
	}
	var branchID int64
	if err := tx.QueryRow(ctx, `SELECT branch_id FROM chat_threads WHERE id=$1`, threadID).Scan(&branchID); err != nil {
		return err
	}
	return a.keepStyle(ctx, tx, branchID, threadID, msgID, staffID, body)
}

func msgTable(kind string) string {
	if kind == "support" {
		return "support_messages"
	}
	return "chat_messages"
}

func threadTable(kind string) string {
	if kind == "support" {
		return "support_threads"
	}
	return "chat_threads"
}

// assistSupportMessage is assistStoreMessage for platform support: a
// customer or a store writing to the platform (§8).
func (a *App) assistSupportMessage(ctx context.Context, tx pgx.Tx, m *supportMsg, threadID, msgID int64) (assistGate, error) {
	var g assistGate
	if m.sender == "platform" {
		if m.auto {
			return g, nil // written by this system, not by an administrator (B22a-3)
		}
		return g, a.assistStaffWrote(ctx, tx, "support", threadID, msgID, m.staffID, m.kind, m.body)
	}
	if m.msgKind == "cards" {
		if refs := cardsOfBody(m.body); len(refs) > 0 && refs[0].K == "helper" {
			// the helper's question, taken here (helper_support.go): the
			// person's own words come next, and they are what is answered
			return g, nil
		}
	}
	if m.kind == "customer" {
		if err := memoryWrote(ctx, tx, 0, m.id, time.Now()); err != nil {
			return g, err
		}
	}
	cfg := a.assistCfg()
	if !cfg.SupportOn {
		return g, nil
	}
	var caseID int64
	var status string
	err := tx.QueryRow(ctx, `SELECT id, status FROM assist_cases WHERE kind='support' AND thread_id=$1 AND status IN `+openStates+` FOR UPDATE`,
		threadID).Scan(&caseID, &status)
	if err != nil && !isNoRows(err) {
		return g, err
	}
	forget := m.kind == "customer" && m.msgKind == "text" && forgetAsked(m.body)
	polite := m.msgKind == "sticker" && a.stickerPolite(ctx, m.body)
	if caseID == 0 && polite {
		return g, nil
	}
	if caseID == 0 && forget {
		return g, a.forgetCase(ctx, tx, &g, "support", threadID, msgID, 0, m.brandID, m.id, m.party)
	}
	if caseID == 0 {
		var branch int64
		if m.kind == "store" {
			branch = m.id
		}
		if ok, err := a.assistMayStart(ctx, tx, "support", threadID, branch, cfg); err != nil || !ok {
			return g, err
		}
		var customer int64
		if m.kind == "customer" {
			customer = m.id
		}
		if caseID, err = startAssistCase(ctx, tx, "support", threadID, branch, m.brandID, customer, m.party); err != nil {
			return g, err
		}
		status = caseActive
	}
	if _, err := tx.Exec(ctx, `UPDATE support_messages SET assist_case_id=$2 WHERE id=$1`, msgID, caseID); err != nil {
		return g, err
	}
	if m.kind == "customer" {
		// what a customer says of themselves to the platform is remembered apart
		if err := a.memorySoon(ctx, tx, caseID, msgID); err != nil {
			return g, err
		}
	}
	if polite {
		g.Quiet = status == caseActive || status == caseConfirming
		return g, nil
	}
	if status != caseActive && status != caseConfirming {
		if forget {
			return g, enqueueAfter(ctx, tx, "assist_forget", assistJob{Case: caseID, Msg: msgID}, assistDebounce)
		}
		return g, a.stillWaiting(ctx, tx, "support", caseID, msgID)
	}
	g.Quiet, g.Took = true, true
	return g, enqueueAfter(ctx, tx, "assist_reply", assistJob{Case: caseID, Msg: msgID}, assistDebounce)
}

// ---- what the customer's page shows ----

// AssistState is the assistant as the customer's chat page shows it (§6.1).
type AssistState struct {
	// On: the assistant may answer in this conversation, so the page says
	// "some answers are written by an AI assistant".
	On bool `json:"on"`
	// State of the inquiry in progress: active, confirming (the line "the
	// assistant is on it" and "talk to staff"), pending (handed on), or "".
	State string `json:"state"`
	Name  string `json:"name"`
	Case  int64  `json:"case,omitempty"`
	// Remember: it remembers what the customer says of themselves here, so
	// the page says so too (docs/MESSAGE_ASSISTANT_V2_DESIGN.md §6.4).
	Remember bool `json:"remember,omitempty"`
}

func (a *App) assistStateOf(ctx context.Context, kind string, threadID, branchID int64) (*AssistState, error) {
	cfg := a.assistCfg()
	out := &AssistState{}
	if kind == "support" {
		out.On = cfg.SupportOn
		out.Remember = out.On && a.memoryOn()
	} else if cfg.On {
		s, err := assistSettingsOf(ctx, a.DB, branchID)
		if err != nil {
			return nil, err
		}
		out.On, out.Name = s.Enabled, s.Name
		out.Remember = s.Enabled && s.Remember && a.memoryOn()
	}
	if threadID == 0 {
		return out, nil
	}
	err := a.DB.QueryRow(ctx, `SELECT id, status FROM assist_cases WHERE kind=$1 AND thread_id=$2 AND status IN ('active','confirming','pending')`,
		kind, threadID).Scan(&out.Case, &out.State)
	if err != nil && !isNoRows(err) {
		return nil, err
	}
	if out.State != "" {
		out.On = true
	}
	return out, nil
}

// assistAct reads what a customer's tap meant; anything else is nothing.
func assistAct(v string) string {
	switch v {
	case "confirm", "amend", "staff":
		return v
	}
	return ""
}
