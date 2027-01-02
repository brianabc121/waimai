package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// The platform's own accounts (运营号, docs/OPS_API_DESIGN.md §6, YY11–YY24):
// a customer that cannot sign in (its phone is ops:<id>), that the
// platform's keys write as, and that always says whose it is: its page and
// its card say "这是河马平台的运营账号" whatever its label shows (YY12a, YY13).
// What it does counts for nothing (YY16, opsOut) and it may do nothing that
// is a customer's own: order, pay, like, rate, report, join (YY15).

// OpsTeam is who answers for the accounts (YY13).
const OpsTeam = "河马点餐运营团队"

// OpsLabelTexts are the label's words to choose from (YY12); "" is the first.
var OpsLabelTexts = []string{"平台运营", "河马小编", "河马编辑部"}

// The two places a label shows (YY12): there is no third that shows it nowhere (§3.7).
const (
	OpsLabelEverywhere = "everywhere"
	OpsLabelProfile    = "profile"
)

// OpsRules are the platform's numbers of the accounts (YY19, YY30, YY17, YY5).
type OpsRules struct {
	// Max accounts on the platform, and in one city of the plaza
	Max     int `json:"max"`
	CityMax int `json:"city_max"`
	// comments: an account's a day, a city's (every account's) a day, the
	// seconds between two of an account's, and every account's under one post
	CommentDay     int `json:"comment_day"`
	CommentCityDay int `json:"comment_city_day"`
	CommentGap     int `json:"comment_gap"`
	CommentPost    int `json:"comment_post"`
	// follows: an account's a day, and at most
	FollowDay int `json:"follow_day"`
	FollowMax int `json:"follow_max"`
	// a key's calls: reads and writes a second, at once, a day
	Read    int `json:"read"`
	Write   int `json:"write"`
	Running int `json:"running"`
	Daily   int `json:"daily"`
	// posts (YY39, YY99): an account's a day; a city's (every account's) a
	// day while its real posts are fewer than CapFrom a day (the 7 days
	// before), then CapShare per cent of them; from CapInfo real ones a day
	// only information
	PostDay     int `json:"post_day"`
	CityPostDay int `json:"city_post_day"`
	CapFrom     int `json:"cap_from"`
	CapShare    int `json:"cap_share"`
	CapInfo     int `json:"cap_info"`
	// 运营内容抽查 (YY23): a job's first, one in so many hundred after, a
	// key's first single posts of the day
	CheckFirst int `json:"check_first"`
	CheckShare int `json:"check_share"`
	CheckDay   int `json:"check_day"`
	// videos (YY45): an account's a day; the minutes every account sends in
	// a day, and of those the ones converted here
	VideoDay   int `json:"video_day"`
	VideoMins  int `json:"video_mins"`
	RenderMins int `json:"render_mins"`
	// private chats begun by the accounts (YY52): an account's, a key's,
	// the platform's a day; and the messages an account writes before the
	// person answers
	ChatDay    int `json:"chat_day"`
	ChatKeyDay int `json:"chat_key_day"`
	ChatAllDay int `json:"chat_all_day"`
	ChatFirst  int `json:"chat_first"`
	// the directory (YY70): entries every key puts in a day; of a kind in a
	// city so many first, then more once they were out so many days with
	// fewer than so many per cent said to be wrong
	YpDay        int `json:"yp_day"`
	YpTrial      int `json:"yp_trial"`
	YpTrialDays  int `json:"yp_trial_days"`
	YpTrialFlags int `json:"yp_trial_flags"`
	// the news (YY77): leads every key pushes a day, drafts every key writes
	NewsLeadDay  int `json:"news_lead_day"`
	NewsDraftDay int `json:"news_draft_day"`
	// Off: every write of every key is refused for now (YY102 紧急开关)
	Off bool `json:"off"`
}

func defaultOpsRules() OpsRules {
	return OpsRules{Max: 200, CityMax: 10, CommentDay: 30, CommentCityDay: 100, CommentGap: 10, CommentPost: 3, FollowDay: 50,
		FollowMax: 2000, Read: 10, Write: 2, Running: 3, Daily: 50000, PostDay: 5, CityPostDay: 20, CapFrom: 20, CapShare: 30, CapInfo: 100,
		CheckFirst: 10, CheckShare: 5, CheckDay: 5, VideoDay: 3, VideoMins: 600, RenderMins: 120,
		ChatDay: 50, ChatKeyDay: 300, ChatAllDay: 1000, ChatFirst: 2, YpDay: 2000, YpTrial: 50, YpTrialDays: 7, YpTrialFlags: 5,
		NewsLeadDay: 2000, NewsDraftDay: 200}
}

func readOpsRules(ctx context.Context, q Querier) (OpsRules, error) {
	r := defaultOpsRules()
	var raw []byte
	err := q.QueryRow(ctx, `SELECT ops_rules FROM community_settings`).Scan(&raw)
	if isNoRows(err) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	_ = json.Unmarshal(raw, &r)
	return r, nil
}

// OpsRulesOf is the platform's numbers now.
func (a *App) OpsRulesOf(ctx context.Context) (OpsRules, error) { return readOpsRules(ctx, a.DB) }

// AdminSaveOpsRules keeps the platform's numbers, all of them.
func (a *App) AdminSaveOpsRules(ctx context.Context, actor AdminActor, r OpsRules) (OpsRules, error) {
	b, err := json.Marshal(r)
	if err != nil {
		return r, err
	}
	return a.AdminChangeOpsRules(ctx, actor, b)
}

// AdminChangeOpsRules changes the numbers that are said (JSON, as OpsRules)
// and keeps the others as they are now: a page opened in the morning put
// its whole form back, and with it the switch someone had thrown since
// (YY102; review bea0966 F29-3).
func (a *App) AdminChangeOpsRules(ctx context.Context, actor AdminActor, change []byte) (OpsRules, error) {
	var r OpsRules
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// one at a time
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('ops_rules'))`); err != nil {
			return err
		}
		old, err := readOpsRules(ctx, tx)
		if err != nil {
			return err
		}
		r = old
		if err := json.Unmarshal(change, &r); err != nil {
			return ErrValidation("numbers, and off true or false")
		}
		if err := r.check(); err != nil {
			return err
		}
		b, _ := json.Marshal(r)
		if _, err := tx.Exec(ctx, `INSERT INTO community_settings (id, ops_rules, updated_by) VALUES (true, $1, $2)
			ON CONFLICT (id) DO UPDATE SET ops_rules = EXCLUDED.ops_rules, updated_at = now(), updated_by = EXCLUDED.updated_by`, b, actor.ID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "ops.rules", "community_settings", 0, map[string]any{"old": old, "new": r})
	})
	return r, err
}

func (r OpsRules) check() error {
	for _, n := range []struct {
		v        int
		name     string
		min, max int
	}{{r.Max, "max", 0, 1000}, {r.CityMax, "city_max", 0, 100}, {r.CommentDay, "comment_day", 0, 200},
		{r.CommentCityDay, "comment_city_day", 0, 2000}, {r.CommentGap, "comment_gap", 0, 3600}, {r.CommentPost, "comment_post", 0, 10},
		{r.FollowDay, "follow_day", 0, 200}, {r.FollowMax, "follow_max", 0, 5000}, {r.Read, "read", 1, 100}, {r.Write, "write", 1, 50},
		{r.Running, "running", 1, 20}, {r.Daily, "daily", 100, 1000000}, {r.PostDay, "post_day", 0, 50},
		{r.CityPostDay, "city_post_day", 0, 500}, {r.CapFrom, "cap_from", 1, 10000}, {r.CapShare, "cap_share", 0, 100},
		{r.CapInfo, "cap_info", 1, 10000}, {r.CheckFirst, "check_first", 0, 100}, {r.CheckShare, "check_share", 0, 100},
		{r.CheckDay, "check_day", 0, 50}, {r.VideoDay, "video_day", 0, 20}, {r.VideoMins, "video_mins", 0, 6000},
		{r.RenderMins, "render_mins", 0, 1440}, {r.ChatDay, "chat_day", 0, 500}, {r.ChatKeyDay, "chat_key_day", 0, 5000},
		{r.ChatAllDay, "chat_all_day", 0, 20000}, {r.ChatFirst, "chat_first", 1, 5}, {r.YpDay, "yp_day", 0, 20000},
		{r.YpTrial, "yp_trial", 0, 2000}, {r.YpTrialDays, "yp_trial_days", 0, 60}, {r.YpTrialFlags, "yp_trial_flags", 1, 100},
		{r.NewsLeadDay, "news_lead_day", 0, 20000}, {r.NewsDraftDay, "news_draft_day", 0, 2000}} {
		if n.v < n.min || n.v > n.max {
			return OpenFieldError(n.name, fmt.Sprintf("between %d and %d", n.min, n.max))
		}
	}
	return nil
}

// OpsTag is what a face of an account of the platform carries: where its
// label shows and its words (YY12). Every answer that names an author has
// it, whatever the label shows (§17.3): the pages choose where to show it.
type OpsTag struct {
	Label string `json:"label"`
	Text  string `json:"text"`
}

// opsLabelText is the label's words: its own, or the first.
func opsLabelText(s string) string {
	if s == "" {
		return OpsLabelTexts[0]
	}
	return s
}

// shownName is the name as a message or a list shows it: with the label in
// front where it shows everywhere ("平台运营 · 河马吃喝", YY31).
func (f PostFace) shownName() string {
	if f.Ops != nil && f.Ops.Label == OpsLabelEverywhere {
		return f.Ops.Text + " · " + f.Name
	}
	return f.Name
}

// OpsAccount is one account of the platform, as the keys and the back
// office see it.
type OpsAccount struct {
	ID        int64      `json:"id"`
	Handle    string     `json:"handle"`
	Name      string     `json:"name"`
	OldName   string     `json:"old_name,omitempty"`
	NamedAt   *time.Time `json:"named_at,omitempty"`
	Intro     string     `json:"intro"`
	PlazaID   int64      `json:"plaza_id"`
	PlazaName string     `json:"plaza_name"`
	Lang      string     `json:"lang"`
	Topic     string     `json:"topic"`
	Note      string     `json:"note"`
	OwnerID   int64      `json:"owner_id"`
	Owner     string     `json:"owner"`
	Label     string     `json:"label"`
	LabelText string     `json:"label_text"`
	// State: active, paused (writes nothing), closed (注销)
	State     string    `json:"state"`
	PauseWhy  string    `json:"pause_reason,omitempty"`
	Followers int       `json:"followers"`
	Following int       `json:"following"`
	CreatedAt time.Time `json:"created_at"`
	KeyID     int64     `json:"key_id,omitempty"`
	// Avatar: it has a face (PUT /ops/v1/accounts/{id}/avatar), at
	// /api/v1/people/{handle}/avatar
	Avatar bool `json:"avatar"`
	// Watched: the platform paused it because people reported or blocked it
	// (YY24); only the back office resumes it
	Watched bool `json:"watched"`
	// ByAdmin: the back office paused it; only the back office resumes it
	ByAdmin bool `json:"paused_by_admin,omitempty"`
}

const opsAccountCols = `c.id, coalesce(p.handle, ''), c.nickname, c.ops_old_name, c.ops_named_at, c.ops_intro, coalesce(p.plaza_id, 0),
	coalesce((SELECT z.name FROM plazas z WHERE z.id = p.plaza_id), ''), c.lang, c.ops_topic, c.ops_note, coalesce(c.ops_owner, 0),
	coalesce((SELECT u.display_name FROM users u WHERE u.id = c.ops_owner), ''), c.ops_label, c.ops_label_text,
	CASE WHEN c.closed_at IS NOT NULL THEN 'closed' WHEN c.ops_paused_at IS NOT NULL THEN 'paused' ELSE 'active' END,
	c.ops_pause_why, coalesce(p.followers, 0), coalesce(p.following, 0), c.ops_at, coalesce(c.ops_key_id, 0), c.avatar_at IS NOT NULL,
	c.ops_watch_at IS NOT NULL, c.ops_paused_at IS NOT NULL AND c.ops_paused_admin`

const opsAccountFrom = ` FROM customers c LEFT JOIN community_profiles p ON p.customer_id = c.id WHERE c.ops_at IS NOT NULL`

func scanOpsAccount(row pgx.Row) (*OpsAccount, error) {
	o := &OpsAccount{}
	if err := row.Scan(&o.ID, &o.Handle, &o.Name, &o.OldName, &o.NamedAt, &o.Intro, &o.PlazaID, &o.PlazaName, &o.Lang, &o.Topic, &o.Note,
		&o.OwnerID, &o.Owner, &o.Label, &o.LabelText, &o.State, &o.PauseWhy, &o.Followers, &o.Following, &o.CreatedAt, &o.KeyID, &o.Avatar,
		&o.Watched, &o.ByAdmin); err != nil {
		return nil, err
	}
	o.LabelText = opsLabelText(o.LabelText)
	return o, nil
}

func opsAccountByID(ctx context.Context, q Querier, id int64, lock bool) (*OpsAccount, error) {
	sql := `SELECT ` + opsAccountCols + opsAccountFrom + ` AND c.id=$1`
	if lock {
		sql += ` FOR UPDATE OF c`
	}
	o, err := scanOpsAccount(q.QueryRow(ctx, sql, id))
	if isNoRows(err) {
		return nil, errOpsAccountNotFound
	}
	return o, err
}

var (
	errOpsAccountNotFound = Err(http.StatusNotFound, "ACCOUNT_NOT_FOUND", "no such account of the platform")
	errOpsAccountReach    = Err(http.StatusForbidden, "ACCOUNT_NOT_ALLOWED", "this key may not write as that account")
	errOpsAccountPaused   = Err(http.StatusConflict, "ACCOUNT_PAUSED", "the account is paused: it writes nothing until it is resumed")
	errOpsAccountClosed   = Err(http.StatusConflict, "ACCOUNT_CLOSED", "the account was closed")
	errOpsOff             = ErrOpsOff
	// ErrOpsOff: the platform's switch of every write by the ops keys (YY10)
	ErrOpsOff = Err(http.StatusServiceUnavailable, "OPS_OFF", "the platform stopped every write of the ops keys for now")
	// ErrOpsNotAllowed: an account of the platform does none of what is a
	// customer's own (YY15), whatever way it is asked
	ErrOpsNotAllowed = Err(http.StatusForbidden, "OPS_NOT_ALLOWED", "an account of the platform may not do this")
)

// OpsAccountTotal is how many accounts the platform has, of the most it may
// (OpsRules.Max), whatever the list beside it is narrowed to.
func (a *App) OpsAccountTotal(ctx context.Context) (n int, err error) {
	err = a.DB.QueryRow(ctx, `SELECT count(*) FROM customers WHERE ops_at IS NOT NULL AND closed_at IS NULL`).Scan(&n)
	return n, err
}

// OpsAccountFilter is what a list of the accounts asks for.
type OpsAccountFilter struct {
	PlazaID int64
	State   string
	Q       string
	Offset  int
}

// OpsAccounts lists the accounts: those the key reaches, or for the back
// office (key nil) every one.
func (a *App) OpsAccounts(ctx context.Context, key *OpsKey, f OpsAccountFilter) ([]*OpsAccount, bool, error) {
	if f.Offset < 0 || f.Offset > 5000 {
		return nil, false, ErrValidation("offset out of range")
	}
	sql := `SELECT ` + opsAccountCols + opsAccountFrom
	args := []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		sql += fmt.Sprintf(" AND "+cond, len(args))
	}
	if f.PlazaID != 0 {
		add("p.plaza_id = $%d", f.PlazaID)
	}
	switch f.State {
	case "":
		sql += ` AND c.closed_at IS NULL`
	case "active":
		sql += ` AND c.closed_at IS NULL AND c.ops_paused_at IS NULL`
	case "paused":
		sql += ` AND c.closed_at IS NULL AND c.ops_paused_at IS NOT NULL`
	case "closed":
		sql += ` AND c.closed_at IS NOT NULL`
	case "all":
	default:
		return nil, false, ErrValidation("unknown state")
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		add("(c.nickname ILIKE '%%' || $%[1]d || '%%' OR c.ops_topic ILIKE '%%' || $%[1]d || '%%')", q)
	}
	if key != nil && (len(key.AccountIDs) > 0 || len(key.PlazaIDs) > 0) {
		args = append(args, key.AccountIDs, key.PlazaIDs)
		sql += fmt.Sprintf(" AND (c.id = ANY($%d) OR p.plaza_id = ANY($%d))", len(args)-1, len(args))
	}
	args = append(args, f.Offset)
	sql += fmt.Sprintf(" ORDER BY c.id LIMIT 101 OFFSET $%d", len(args))
	rows, err := a.DB.Query(ctx, sql, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := []*OpsAccount{}
	for rows.Next() {
		o, err := scanOpsAccount(rows)
		if err != nil {
			return nil, false, err
		}
		out = append(out, o)
	}
	more := len(out) > 100
	if more {
		out = out[:100]
	}
	return out, more, rows.Err()
}

// OpsAccountOf is one account the key reaches (nil key: the back office).
func (a *App) OpsAccountOf(ctx context.Context, key *OpsKey, id int64) (*OpsAccount, error) {
	o, err := opsAccountByID(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	if key != nil && !key.reaches(o.ID, o.PlazaID) {
		return nil, errOpsAccountNotFound
	}
	return o, nil
}

// opsWriter is an account a key writes as now: reached, working, and the
// platform's switch on.
func (a *App) opsWriter(ctx context.Context, q Querier, key *OpsKey, id int64) (*OpsAccount, OpsRules, error) {
	rules, err := readOpsRules(ctx, q)
	if err != nil {
		return nil, rules, err
	}
	if rules.Off {
		return nil, rules, errOpsOff
	}
	o, err := opsAccountByID(ctx, q, id, false)
	if err != nil {
		return nil, rules, err
	}
	if key != nil && !key.reaches(o.ID, o.PlazaID) {
		return nil, rules, errOpsAccountReach
	}
	switch o.State {
	case "paused":
		return nil, rules, errOpsAccountPaused
	case "closed":
		return nil, rules, errOpsAccountClosed
	}
	return o, rules, nil
}

// ---- names and labels (YY12, YY14) ----

var (
	errOpsNameRule  = Err(http.StatusUnprocessableEntity, "NAME_RULE", "")
	errOpsNameSoon  = Err(http.StatusConflict, "NAME_TOO_SOON", "an account changes its name once in 30 days")
	errOpsLabelRule = Err(http.StatusUnprocessableEntity, "LABEL_RULE", "")
)

func opsNameErr(rule, msg string) error {
	return ErrD(errOpsNameRule.Status, errOpsNameRule.Code, msg, map[string]any{"field": "name", "rule": rule})
}

// opsPersonWords pass for a person, not a column (YY14: "马尼拉宝妈", "阿杰").
var opsPersonWords = []string{"宝妈", "宝爸", "寶媽", "寶爸", "阿姨", "大叔", "姐姐", "哥哥", "妹妹", "弟弟", "小姐姐", "小哥哥", "本人", "老公", "老婆"}

// opsPersonName: two or three Chinese characters, or 阿/小/老 and one more,
// is a person's name.
var opsPersonName = regexp.MustCompile(`^[阿小老]\p{Han}$`)

// opsCleanName checks a name of an account (YY14) by its words alone.
func opsCleanName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	n := utf8.RuneCountInString(name)
	if n < 2 || n > 20 {
		return name, opsNameErr("length", "a name of 2 to 20 characters")
	}
	norm := normText(name)
	for _, w := range []string{"官方", "客服", "官网", "official", "support"} {
		if strings.Contains(norm, w) {
			return name, opsNameErr("reserved", "官方 and 客服 are the platform's support's")
		}
	}
	for _, w := range opsPersonWords {
		if strings.Contains(norm, w) {
			return name, opsNameErr("person", "a name that passes for a person's: name it as a column (河马吃喝 · Makati)")
		}
	}
	han := 0
	for _, r := range norm {
		if unicode.Is(unicode.Han, r) {
			han++
		}
	}
	if opsPersonName.MatchString(norm) || han == utf8.RuneCountInString(norm) && han <= 3 {
		return name, opsNameErr("person", "a name that passes for a person's: name it as a column (河马吃喝 · Makati)")
	}
	for _, w := range []string{"政府", "大使馆", "大使館", "领事馆", "領事館", "警察", "移民局", "新华社", "人民日报", "embassy", "police"} {
		if strings.Contains(norm, w) {
			return name, opsNameErr("authority", "not a name of a government or a news agency")
		}
	}
	return name, nil
}

var errOpsNameTaken = ErrD(http.StatusConflict, "NAME_TAKEN", "another account of the platform goes by this name", map[string]any{"field": "name"})

// opsNameTaken says the name is another account's of the platform, or so
// like a store's or a directory entry's that it would pass for theirs.
func opsNameTaken(ctx context.Context, q Querier, name string, self int64) error {
	var ops, store bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customers WHERE ops_at IS NOT NULL AND closed_at IS NULL AND id <> $2
				AND lower(nickname) = lower($1)),
			EXISTS (SELECT 1 FROM brands WHERE similarity(lower(name), lower($1)) > 0.6)
			OR EXISTS (SELECT 1 FROM yp_entries WHERE status <> 'deleted' AND similarity(lower(name), lower($1)) > 0.6)`, name, self).
		Scan(&ops, &store); err != nil {
		return err
	}
	switch {
	case ops:
		return errOpsNameTaken
	case store:
		return ErrD(http.StatusConflict, "NAME_LIKE_STORE", "a store or a directory entry goes by a name like it", map[string]any{"field": "name"})
	}
	return nil
}

// opsCleanLabel checks where the label shows and its words (YY12).
func opsCleanLabel(label, text string) (string, string, error) {
	switch label {
	case "":
		label = OpsLabelEverywhere
	case OpsLabelEverywhere, OpsLabelProfile:
	default:
		// there is no setting that shows it nowhere (§3.7, YY12a)
		return "", "", ErrD(errOpsLabelRule.Status, errOpsLabelRule.Code, "the label shows everywhere or on the page and the card; never nowhere",
			map[string]any{"field": "label"})
	}
	text = strings.TrimSpace(text)
	if text == OpsLabelTexts[0] {
		text = ""
	}
	if text == "" || slices.Contains(OpsLabelTexts, text) {
		return label, text, nil
	}
	n := utf8.RuneCountInString(text)
	norm := normText(text)
	switch {
	case n < 2 || n > 6:
		return "", "", ErrD(errOpsLabelRule.Status, errOpsLabelRule.Code, "the label's words are 2 to 6 characters", map[string]any{"field": "label_text"})
	case !strings.Contains(norm, "河马") && !strings.Contains(norm, "河馬") && !strings.Contains(norm, "平台") && !strings.Contains(norm, "平臺"):
		return "", "", ErrD(errOpsLabelRule.Status, errOpsLabelRule.Code, "the label says 河马 or 平台", map[string]any{"field": "label_text"})
	case strings.Contains(norm, "官方") || strings.Contains(norm, "客服"):
		return "", "", ErrD(errOpsLabelRule.Status, errOpsLabelRule.Code, "官方 and 客服 are the platform's support's", map[string]any{"field": "label_text"})
	}
	return label, text, nil
}

// ---- making the accounts (YY20) ----

// OpsAccountIn is one account to make.
type OpsAccountIn struct {
	Ref       string `json:"ref"`
	Name      string `json:"name"`
	Intro     string `json:"intro"`
	PlazaID   int64  `json:"plaza_id"`
	Lang      string `json:"lang"`
	Topic     string `json:"topic"`
	Note      string `json:"note"`
	OwnerID   int64  `json:"owner_id"`
	Label     string `json:"label"`
	LabelText string `json:"label_text"`
}

// OpsBatchResult is what came of one of a batch (YY20): made (or made
// before under the same ref), or why not.
type OpsBatchResult struct {
	Ref      string      `json:"ref"`
	OK       bool        `json:"ok"`
	Existing bool        `json:"existing,omitempty"`
	Account  *OpsAccount `json:"account,omitempty"`
	Error    *OpsItemErr `json:"error,omitempty"`
}

// OpsItemErr is why one of a batch was not done.
type OpsItemErr struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

func opsItemErr(err error) *OpsItemErr {
	if ae, ok := err.(*Error); ok {
		return &OpsItemErr{Code: ae.Code, Message: ae.Message, Details: ae.Details}
	}
	return nil
}

const opsBatchMax = 100

// opsRefRe: the caller's own number of a thing in a batch
var opsRefRe = regexp.MustCompile(`^[A-Za-z0-9._:\-]{1,100}$`)

// OpsCreateAccounts makes up to 100 accounts, each on its own: one that
// cannot be made says why and the others go on. With validateOnly nothing
// is made. A ref made before by the key answers what it made (YY8).
func (a *App) OpsCreateAccounts(ctx context.Context, key *OpsKey, items []OpsAccountIn, validateOnly bool) ([]OpsBatchResult, error) {
	if len(items) == 0 || len(items) > opsBatchMax {
		return nil, OpenFieldError("accounts", "1 to 100 accounts")
	}
	seen := map[string]bool{}
	for i, it := range items {
		if !opsRefRe.MatchString(it.Ref) {
			return nil, OpenFieldError(fmt.Sprintf("accounts[%d].ref", i), "a ref of 1 to 100 letters, digits and ._:-")
		}
		if seen[it.Ref] {
			return nil, OpenFieldError(fmt.Sprintf("accounts[%d].ref", i), "the same ref twice")
		}
		seen[it.Ref] = true
	}
	out := make([]OpsBatchResult, len(items))
	// what this batch takes of the numbers and the names, when nothing is made
	planned, plannedCity, names := 0, map[int64]int{}, map[string]bool{}
	for i, it := range items {
		r := OpsBatchResult{Ref: it.Ref}
		acc, existing, err := a.opsCreateAccount(ctx, key, it, validateOnly, planned, plannedCity[it.PlazaID])
		if err == nil && validateOnly && !existing {
			// an earlier one of the batch has the name (review bea0966 B54a-23)
			if n := strings.ToLower(acc.Name); names[n] {
				acc, err = nil, errOpsNameTaken
			} else {
				names[n] = true
			}
		}
		switch {
		case err == nil:
			r.OK, r.Existing, r.Account = true, existing, acc
			if validateOnly && !existing {
				planned++
				plannedCity[it.PlazaID]++
			}
		case opsItemErr(err) != nil:
			r.Error = opsItemErr(err)
		default:
			return nil, err
		}
		out[i] = r
	}
	return out, nil
}

func (a *App) opsCreateAccount(ctx context.Context, key *OpsKey, in OpsAccountIn, validateOnly bool, planned, plannedCity int) (*OpsAccount, bool, error) {
	var made *OpsAccount
	existing := false
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// one at a time: the numbers of the platform and its cities are
		// counted in each
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('ops_accounts'))`); err != nil {
			return err
		}
		var id int64
		err := tx.QueryRow(ctx, `SELECT object_id FROM ops_refs WHERE key_id=$1 AND kind='account' AND ref=$2`, key.ID, in.Ref).Scan(&id)
		if err == nil {
			existing = true
			made, err = opsAccountByID(ctx, tx, id, false)
			return err
		}
		if !isNoRows(err) {
			return err
		}
		rules, err := readOpsRules(ctx, tx)
		if err != nil {
			return err
		}
		if rules.Off && !validateOnly {
			return errOpsOff
		}
		in.Name, err = opsCleanName(in.Name)
		if err != nil {
			return err
		}
		if err := opsNameTaken(ctx, tx, in.Name, 0); err != nil {
			return err
		}
		if err := a.opsCleanAccountIn(ctx, tx, key, &in); err != nil {
			return err
		}
		var total, city int
		if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE p.plaza_id = $1) FROM customers c
			LEFT JOIN community_profiles p ON p.customer_id = c.id WHERE c.ops_at IS NOT NULL AND c.closed_at IS NULL`, in.PlazaID).
			Scan(&total, &city); err != nil {
			return err
		}
		if total+planned >= rules.Max {
			return ErrD(http.StatusConflict, "ACCOUNT_LIMIT", fmt.Sprintf("the platform has at most %d accounts", rules.Max),
				map[string]any{"limit": "platform", "max": rules.Max})
		}
		if city+plannedCity >= rules.CityMax {
			return ErrD(http.StatusConflict, "ACCOUNT_LIMIT", fmt.Sprintf("a city has at most %d accounts", rules.CityMax),
				map[string]any{"limit": "city", "max": rules.CityMax})
		}
		if validateOnly {
			made = &OpsAccount{Name: in.Name, Intro: in.Intro, PlazaID: in.PlazaID, Lang: in.Lang, Topic: in.Topic, Note: in.Note,
				OwnerID: in.OwnerID, Label: in.Label, LabelText: opsLabelText(in.LabelText), State: "active"}
			return nil
		}
		if err := tx.QueryRow(ctx, `WITH n AS (SELECT nextval(pg_get_serial_sequence('customers', 'id')) AS id)
			INSERT INTO customers (id, phone, nickname, lang, ops_at, ops_topic, ops_owner, ops_note, ops_intro, ops_label, ops_label_text,
				ops_key_id, push_preview)
			SELECT id, 'ops:' || id, $1, $2, now(), $3, $4, $5, $6, $7, $8, $9, false FROM n RETURNING id`,
			in.Name, in.Lang, in.Topic, in.OwnerID, in.Note, in.Intro, in.Label, in.LabelText, key.ID).Scan(&id); err != nil {
			return err
		}
		if err := opsProfile(ctx, tx, id, in.PlazaID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO ops_refs (key_id, kind, ref, object_id) VALUES ($1, 'account', $2, $3)`, key.ID, in.Ref, id); err != nil {
			return err
		}
		if err := opsLog(ctx, tx, opsAct{KeyID: key.ID, AccountID: id, Action: "account.create", Kind: "account", ObjectID: id, Ref: in.Ref,
			PlazaID: in.PlazaID, Detail: map[string]any{"name": in.Name, "label": in.Label}}); err != nil {
			return err
		}
		made, err = opsAccountByID(ctx, tx, id, false)
		return err
	})
	return made, existing, err
}

// opsProfile gives a new account its page in the community: of age, the
// rules taken (the platform wrote them), in its city; never suggested to
// follow and taking no messages (第三批 opens the chats).
func opsProfile(ctx context.Context, tx pgx.Tx, id, plazaID int64) error {
	for range 5 {
		_, err := tx.Exec(ctx, `INSERT INTO community_profiles (customer_id, handle, age_ok_at, rules_ok_at, age_ok_min, plaza_id, suggest_ok, dm_who)
			VALUES ($1, $2, now(), now(), 18, $3, false, 'none')`, id, newHandle(), plazaID)
		if err == nil || !isUnique(err, "community_profiles_handle_key") {
			return err
		}
	}
	return fmt.Errorf("ops account %d: no free handle", id)
}

// opsCleanAccountIn checks what is not the name: the intro, the city, the
// language, the owner, the label.
func (a *App) opsCleanAccountIn(ctx context.Context, q Querier, key *OpsKey, in *OpsAccountIn) error {
	in.Intro = strings.TrimSpace(in.Intro)
	if utf8.RuneCountInString(in.Intro) > 120 {
		return OpenFieldError("intro", "at most 120 characters")
	}
	if in.Intro != "" {
		chk, err := a.checkText(ctx, in.Intro, false)
		if err != nil {
			return err
		}
		if chk.Contact != "" {
			return errContact(chk.Contact)
		}
		if chk.Block {
			return errBlocked(chk.BlockRule)
		}
	}
	in.Topic = strings.TrimSpace(in.Topic)
	if utf8.RuneCountInString(in.Topic) > 40 {
		return OpenFieldError("topic", "at most 40 characters")
	}
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > 200 {
		return OpenFieldError("note", "at most 200 characters")
	}
	if in.Lang == "" {
		in.Lang = "zh"
	}
	if !IsLang(in.Lang) {
		return OpenFieldError("lang", "unknown language")
	}
	var plaza bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plazas WHERE id=$1)`, in.PlazaID).Scan(&plaza); err != nil {
		return err
	}
	if !plaza {
		return ErrD(http.StatusUnprocessableEntity, "PLAZA_UNKNOWN", "no such city of the plaza", map[string]any{"field": "plaza_id"})
	}
	// a key of some cities makes accounts in them; a key of some accounts makes none
	if key != nil && (len(key.PlazaIDs) > 0 || len(key.AccountIDs) > 0) && !slices.Contains(key.PlazaIDs, in.PlazaID) {
		return ErrD(http.StatusForbidden, "PLAZA_NOT_ALLOWED", "this key works in other cities", map[string]any{"field": "plaza_id"})
	}
	if in.OwnerID == 0 && key != nil {
		in.OwnerID = key.createdByID
	}
	var admin bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE id=$1 AND is_platform_admin AND active)`, in.OwnerID).Scan(&admin); err != nil {
		return err
	}
	if !admin {
		return OpenFieldError("owner_id", "a platform administrator answers for the account")
	}
	var err error
	in.Label, in.LabelText, err = opsCleanLabel(in.Label, in.LabelText)
	return err
}

// OpsAccountPatch is what changes of an account; a field left out stays.
type OpsAccountPatch struct {
	Name      *string `json:"name"`
	Intro     *string `json:"intro"`
	PlazaID   *int64  `json:"plaza_id"`
	Lang      *string `json:"lang"`
	Topic     *string `json:"topic"`
	Note      *string `json:"note"`
	OwnerID   *int64  `json:"owner_id"`
	Label     *string `json:"label"`
	LabelText *string `json:"label_text"`
}

// OpsPatchAccount changes an account (YY21): its name once in 30 days (its
// page says the name before), the rest any time. key nil: the back office
// (actor).
func (a *App) OpsPatchAccount(ctx context.Context, key *OpsKey, actor *AdminActor, id int64, in OpsAccountPatch) (*OpsAccount, error) {
	var out *OpsAccount
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('ops_accounts'))`); err != nil {
			return err
		}
		o, err := opsAccountByID(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if key != nil && !key.reaches(o.ID, o.PlazaID) {
			return errOpsAccountNotFound
		}
		if o.State == "closed" {
			return errOpsAccountClosed
		}
		rules, err := readOpsRules(ctx, tx)
		if err != nil {
			return err
		}
		if rules.Off && key != nil {
			return errOpsOff
		}
		next := OpsAccountIn{Name: o.Name, Intro: o.Intro, PlazaID: o.PlazaID, Lang: o.Lang, Topic: o.Topic, Note: o.Note,
			OwnerID: o.OwnerID, Label: o.Label, LabelText: o.LabelText}
		set := func(p *string, to *string) {
			if p != nil {
				*to = *p
			}
		}
		set(in.Intro, &next.Intro)
		set(in.Lang, &next.Lang)
		set(in.Topic, &next.Topic)
		set(in.Note, &next.Note)
		set(in.Label, &next.Label)
		set(in.LabelText, &next.LabelText)
		if in.PlazaID != nil {
			next.PlazaID = *in.PlazaID
		}
		if in.OwnerID != nil {
			next.OwnerID = *in.OwnerID
		}
		renamed := false
		if in.Name != nil {
			name, err := opsCleanName(*in.Name)
			if err != nil {
				return err
			}
			if name != o.Name {
				if o.NamedAt != nil && time.Since(*o.NamedAt) < 30*24*time.Hour {
					return errOpsNameSoon
				}
				if err := opsNameTaken(ctx, tx, name, o.ID); err != nil {
					return err
				}
				next.Name, renamed = name, true
			}
		}
		// the key's cities are asked of a move only: a key of some accounts changes them where they are
		inKey := key
		if next.PlazaID == o.PlazaID {
			inKey = nil
		}
		if err := a.opsCleanAccountIn(ctx, tx, inKey, &next); err != nil {
			return err
		}
		if next.PlazaID != o.PlazaID {
			var city int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM customers c JOIN community_profiles p ON p.customer_id = c.id
				WHERE c.ops_at IS NOT NULL AND c.closed_at IS NULL AND p.plaza_id = $1`, next.PlazaID).Scan(&city); err != nil {
				return err
			}
			if city >= rules.CityMax {
				return ErrD(http.StatusConflict, "ACCOUNT_LIMIT", fmt.Sprintf("a city has at most %d accounts", rules.CityMax),
					map[string]any{"limit": "city", "max": rules.CityMax})
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE customers SET nickname=$2, ops_intro=$3, lang=$4, ops_topic=$5, ops_note=$6, ops_owner=$7,
				ops_label=$8, ops_label_text=$9,
				ops_old_name = CASE WHEN $10 THEN nickname ELSE ops_old_name END,
				ops_named_at = CASE WHEN $10 THEN now() ELSE ops_named_at END WHERE id=$1`,
			id, next.Name, next.Intro, next.Lang, next.Topic, next.Note, next.OwnerID, next.Label, next.LabelText, renamed); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE community_profiles SET plaza_id=$2, seo_at=now() WHERE customer_id=$1`, id, next.PlazaID); err != nil {
			return err
		}
		act := opsAct{AccountID: id, Action: "account.update", Kind: "account", ObjectID: id, PlazaID: next.PlazaID,
			Detail: map[string]any{"name": next.Name, "old_name": o.Name, "label": next.Label, "old_label": o.Label,
				"label_text": opsLabelText(next.LabelText), "plaza_id": next.PlazaID, "owner_id": next.OwnerID}}
		if key != nil {
			act.KeyID = key.ID
		}
		if actor != nil {
			act.AdminID = actor.ID
			// changing where the label shows is in the platform's record too (YY12a)
			if err := adminAudit(ctx, tx, *actor, "ops.account.update", "customer", id, act.Detail); err != nil {
				return err
			}
		}
		if err := opsLog(ctx, tx, act); err != nil {
			return err
		}
		out, err = opsAccountByID(ctx, tx, id, false)
		return err
	})
	return out, err
}

// OpsAccountState pauses an account (it writes nothing, what it wrote
// stays), resumes it, or closes it (注销: what it wrote is taken down, kept
// 90 days for the platform), YY21.
func (a *App) OpsAccountState(ctx context.Context, key *OpsKey, actor *AdminActor, id int64, action, reason string) (*OpsAccount, error) {
	reason = strings.TrimSpace(reason)
	if utf8.RuneCountInString(reason) > 200 {
		return nil, OpenFieldError("reason", "at most 200 characters")
	}
	o, err := opsAccountByID(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	if key != nil && !key.reaches(o.ID, o.PlazaID) {
		return nil, errOpsAccountNotFound
	}
	if o.State == "closed" {
		return nil, errOpsAccountClosed
	}
	act := opsAct{AccountID: id, Action: "account." + action, Kind: "account", ObjectID: id, PlazaID: o.PlazaID,
		Detail: map[string]any{"reason": reason}}
	if key != nil {
		act.KeyID = key.ID
	}
	if actor != nil {
		act.AdminID = actor.ID
	}
	switch action {
	case "pause", "resume":
		if action == "resume" && o.Watched && key != nil {
			return nil, errOpsAccountWatched
		}
		if action == "resume" && o.ByAdmin && key != nil {
			// a person of the platform stopped it: not the script's to undo
			// (review bea0966 B54a-13)
			return nil, errOpsAccountStopped
		}
		if action == "pause" && o.State == "paused" && key != nil {
			break // it is already, for the reason first given
		}
		err = a.inTx(ctx, func(tx pgx.Tx) error {
			// paused already, the reason first given stays unless the back
			// office gives another (review bea0966 B54a-14)
			q, args := `UPDATE customers SET ops_paused_at = coalesce(ops_paused_at, now()),
				ops_pause_why = CASE WHEN ops_paused_at IS NULL OR $2 <> '' THEN $2 ELSE ops_pause_why END,
				ops_paused_admin = ops_paused_admin OR $3 WHERE id=$1`, []any{id, reason, key == nil}
			if action == "resume" {
				// the watch counts again from now (YY24)
				q, args = `UPDATE customers SET ops_paused_at = NULL, ops_pause_why = '', ops_paused_admin = false, ops_watch_from = CASE WHEN ops_watch_at IS NULL
					THEN ops_watch_from ELSE now() END, ops_watch_at = NULL WHERE id=$1`, args[:1]
				if key != nil {
					// looked at again under the row: the back office may have
					// stopped it since it was read (review 1184f67 B52b-11)
					q += ` AND NOT ops_paused_admin AND ops_watch_at IS NULL`
				}
			}
			tag, err := tx.Exec(ctx, q, args...)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return errOpsAccountStopped
			}
			if actor != nil {
				if err := adminAudit(ctx, tx, *actor, "ops.account."+action, "customer", id, act.Detail); err != nil {
					return err
				}
			}
			return opsLog(ctx, tx, act)
		})
	case "close":
		if err = a.CloseAccount(ctx, id, "ops"); err != nil {
			return nil, err
		}
		a.opsDone(ctx, act, func(ctx context.Context, tx pgx.Tx) error {
			if actor != nil {
				if err := adminAudit(ctx, tx, *actor, "ops.account.close", "customer", id, act.Detail); err != nil {
					return err
				}
			}
			// what it took may be put in again, by another account (as
			// OpsDeletePost; review bea0966 B54a-26)
			_, err := tx.Exec(ctx, `DELETE FROM ops_prints WHERE object_kind = 'post' AND object_id IN (SELECT post_id FROM ops_posts WHERE account_id = $1)`, id)
			return err
		})
	default:
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return opsAccountByID(ctx, a.DB, id, false)
}

// ---- what was done (YY7) ----

type opsAct struct {
	KeyID, AdminID, AccountID int64
	Action, Kind              string
	ObjectID                  int64
	Ref                       string
	PlazaID                   int64
	Detail                    map[string]any
}

func opsLog(ctx context.Context, q Querier, x opsAct) error {
	if x.Detail == nil {
		x.Detail = map[string]any{}
	}
	b, err := json.Marshal(x.Detail)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `INSERT INTO ops_actions (key_id, admin_id, account_id, action, object_kind, object_id, ref, plaza_id, detail)
		VALUES (nullif($1::bigint, 0), nullif($2::bigint, 0), nullif($3::bigint, 0), $4, $5, $6, $7, nullif($8::bigint, 0), $9)`,
		x.KeyID, x.AdminID, x.AccountID, x.Action, x.Kind, x.ObjectID, x.Ref, x.PlazaID, b)
	return err
}

// opsDone writes down something done and committed, with what goes with it
// (more), in a transaction of its own. The thing is done: the request's time
// running out does not lose the record, and a record that cannot be written
// is our trouble, not a refusal the script would try again (review bea0966
// B54a-9).
func (a *App) opsDone(ctx context.Context, x opsAct, more func(context.Context, pgx.Tx) error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := a.inTx(ctx, func(tx pgx.Tx) error {
		if more != nil {
			if err := more(ctx, tx); err != nil {
				return err
			}
		}
		return opsLog(ctx, tx, x)
	}); err != nil {
		log.Printf("ops: %s %s %d done, not written down: %v", x.Action, x.Kind, x.ObjectID, err)
	}
}

// OpsAction is one thing done, for the back office's "运营内容".
type OpsAction struct {
	ID        int64          `json:"id"`
	At        time.Time      `json:"at"`
	KeyID     int64          `json:"key_id,omitempty"`
	KeyName   string         `json:"key_name,omitempty"`
	AdminName string         `json:"admin_name,omitempty"`
	AccountID int64          `json:"account_id,omitempty"`
	Account   string         `json:"account,omitempty"`
	Action    string         `json:"action"`
	Kind      string         `json:"object_kind"`
	ObjectID  int64          `json:"object_id"`
	Ref       string         `json:"ref,omitempty"`
	PlazaID   int64          `json:"plaza_id,omitempty"`
	Detail    map[string]any `json:"detail"`
}

// OpsActionFilter is what a page of the record asks for.
type OpsActionFilter struct {
	KeyID, AccountID int64
	Action           string
	Before           int64
}

// AdminOpsActions is the record of what the keys did, newest first.
func (a *App) AdminOpsActions(ctx context.Context, f OpsActionFilter) ([]OpsAction, bool, error) {
	rows, err := a.DB.Query(ctx, `SELECT x.id, x.at, coalesce(x.key_id, 0), coalesce(k.name, ''), coalesce(u.display_name, ''),
			coalesce(x.account_id, 0), coalesce(nullif(c.nickname, ''), c.ops_old_name, ''), x.action, x.object_kind, x.object_id, x.ref,
			coalesce(x.plaza_id, 0), x.detail
		FROM ops_actions x LEFT JOIN ops_keys k ON k.id = x.key_id LEFT JOIN users u ON u.id = x.admin_id
		LEFT JOIN customers c ON c.id = x.account_id
		WHERE ($1::bigint = 0 OR x.key_id = $1) AND ($2::bigint = 0 OR x.account_id = $2) AND ($3 = '' OR x.action LIKE $3 || '%')
			AND ($4::bigint = 0 OR x.id < $4)
		ORDER BY x.id DESC LIMIT 101`, f.KeyID, f.AccountID, f.Action, f.Before)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := []OpsAction{}
	for rows.Next() {
		var x OpsAction
		var detail []byte
		if err := rows.Scan(&x.ID, &x.At, &x.KeyID, &x.KeyName, &x.AdminName, &x.AccountID, &x.Account, &x.Action, &x.Kind, &x.ObjectID,
			&x.Ref, &x.PlazaID, &detail); err != nil {
			return nil, false, err
		}
		x.Detail = map[string]any{}
		_ = json.Unmarshal(detail, &x.Detail)
		out = append(out, x)
	}
	more := len(out) > 100
	if more {
		out = out[:100]
	}
	return out, more, rows.Err()
}

// RollOpsActions drops the record past two years (YY7), the refs past 90
// days, the batches and the callbacks past 30; the fingerprints past the
// year they are looked up for, and the cities' numbers of days long gone
// (review bea0966 B54a-27).
func (a *App) RollOpsActions(ctx context.Context) (int, error) {
	n := 0
	for _, q := range []string{
		`DELETE FROM ops_actions WHERE at < now() - interval '2 years'`,
		`DELETE FROM ops_refs WHERE created_at < now() - interval '90 days'`,
		`DELETE FROM ops_jobs WHERE created_at < now() - interval '30 days' AND status IN ('done', 'cancelled')`,
		`DELETE FROM ops_callbacks WHERE created_at < now() - interval '30 days' AND status <> 'pending'`,
		`DELETE FROM ops_takedowns WHERE status <> 'open' AND handled_at < now() - interval '1 year'`,
		fmt.Sprintf(`DELETE FROM ops_prints WHERE at < now() - interval '%d days'`, opsSeenDays),
		`DELETE FROM ops_caps WHERE day < (now() - interval '90 days')::date`,
	} {
		tag, err := a.DB.Exec(ctx, q)
		if err != nil {
			return n, err
		}
		n += int(tag.RowsAffected())
	}
	return n, nil
}

// opsOut is the one condition that leaves the platform's accounts out of a
// count (docs/OPS_API_DESIGN.md YY16): heat, the hot tab, levels, the
// followers, the stores' and the platform's numbers. col is a customer's
// number (NULL: a store's, counted). TestOpsNeverCounts and
// TestOpsCountSites keep every count of people honest.
// opsPhone says the number is an account's of the platform (it has none of its own).
func opsPhone(phone string) bool { return strings.HasPrefix(phone, "ops:") }

func opsOut(col string) string {
	return `NOT EXISTS (SELECT 1 FROM customers ops_x WHERE ops_x.id = ` + col + ` AND ops_x.ops_at IS NOT NULL)`
}

// OpsProfile is what the page and the card of an account of the platform
// say of it, whatever its label shows (YY12a, YY13): whose it is, what it
// is for, who answers for it, the name it went by.
type OpsProfile struct {
	Label   string `json:"label"`
	Text    string `json:"text"`
	Intro   string `json:"intro,omitempty"`
	Topic   string `json:"topic,omitempty"`
	Team    string `json:"team"`
	OldName string `json:"old_name,omitempty"`
}

func opsProfileOf(ctx context.Context, q Querier, s *personSeen) (*OpsProfile, error) {
	if s.face.Ops == nil {
		return nil, nil
	}
	out := &OpsProfile{Label: s.face.Ops.Label, Text: s.face.Ops.Text, Team: OpsTeam}
	err := q.QueryRow(ctx, `SELECT ops_intro, ops_topic, CASE WHEN ops_named_at > now() - interval '90 days' THEN ops_old_name ELSE '' END
		FROM customers WHERE id=$1`, s.id).Scan(&out.Intro, &out.Topic, &out.OldName)
	return out, err
}

// opsUnfollowAll ends the follows of the platform's accounts of a customer
// who said no to them (YY18). Their pages are locked already
// (lockFollowsOf).
func opsUnfollowAll(ctx context.Context, tx pgx.Tx, customerID int64) error {
	rows, err := tx.Query(ctx, `DELETE FROM customer_follows WHERE target_id=$1 AND by_ops RETURNING follower_id`, customerID)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil || len(ids) == 0 {
		return err
	}
	for _, id := range ids {
		if err := logFollow(ctx, tx, id, customerID, 0, false, "ops_off"); err != nil {
			return err
		}
	}
	return recountPeople(ctx, tx, append(ids, customerID)...)
}
