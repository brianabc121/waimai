package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Own groups, the second batch (docs/USER_GROUP_DESIGN.md §11.1): a poll
// that any member starts ("where do we eat at noon"). Its answers are words
// or the cards of stores and goods; it says who chose what or it does not;
// a vote can be changed until the poll ends, at its time or when the one who
// started it (or one who keeps the group) ends it.
//
// A poll is a message of kind poll. Its question and answers are that
// message's words, kept sealed like any text (chat_seal.go); own_polls keeps
// what it counts with and own_poll_votes what each member chose. The fan
// groups' polls (groups_perks.go) are a store's and stay as they are.

const (
	ownPollMinOptions  = 2
	ownPollMaxOptions  = 10
	ownPollQuestionMax = 60
	ownPollOptionMax   = 30
	// a poll is open a day when its starter names no time, a week at most
	ownPollHours    = 24
	ownPollMaxHours = 7 * 24
	// ownPollsOpen: so many polls are open in a group at a time
	ownPollsOpen = 3
	// ownPollNames: so many of those who chose an answer are named under it
	ownPollNames = 30
)

var (
	errOwnPollEnded = Err(http.StatusConflict, "POLL_ENDED", "the poll has ended")
	errOwnPollsOpen = Err(http.StatusConflict, "POLLS_OPEN", fmt.Sprintf("a group has %d polls open at most; end one first", ownPollsOpen))
)

// OwnPollIn is the poll a member starts.
type OwnPollIn struct {
	Question string         `json:"question"`
	Options  []OwnPollOptIn `json:"options"`
	Multi    bool           `json:"multi"`
	// Named: under each answer, who chose it
	Named bool `json:"named"`
	// Hours it is open for (0: a day)
	Hours int `json:"hours"`
}

// OwnPollOptIn is an answer: words, or the card of a store or of goods.
type OwnPollOptIn struct {
	Text string   `json:"text"`
	Card *CardRef `json:"card"`
}

func (p *OwnPollIn) clean() error {
	if p == nil {
		return ErrValidation("no poll")
	}
	p.Question = strings.TrimSpace(p.Question)
	if p.Question == "" {
		return ErrValidation("ask something")
	}
	if utf8.RuneCountInString(p.Question) > ownPollQuestionMax {
		return ErrValidation(fmt.Sprintf("a question is at most %d characters", ownPollQuestionMax))
	}
	if n := len(p.Options); n < ownPollMinOptions || n > ownPollMaxOptions {
		return ErrValidation(fmt.Sprintf("a poll has %d to %d answers", ownPollMinOptions, ownPollMaxOptions))
	}
	seen := map[string]bool{}
	for i := range p.Options {
		o := &p.Options[i]
		o.Text = strings.TrimSpace(o.Text)
		key := "t:" + strings.ToLower(o.Text)
		switch {
		case o.Card != nil:
			c := CardRef{K: o.Card.K, ID: o.Card.ID, B: o.Card.B}
			if c.K != "item" && c.K != "store" || c.ID <= 0 || c.B < 0 {
				return ErrValidation("an answer is a store or one of its goods")
			}
			o.Card, o.Text = &c, ""
			key = fmt.Sprintf("c:%s:%d:%d", c.K, c.ID, c.B)
		case o.Text == "":
			return ErrValidation("an answer is empty")
		case utf8.RuneCountInString(o.Text) > ownPollOptionMax:
			return ErrValidation(fmt.Sprintf("an answer is at most %d characters", ownPollOptionMax))
		}
		if seen[key] {
			return ErrValidation("the same answer twice")
		}
		seen[key] = true
	}
	switch {
	case p.Hours == 0:
		p.Hours = ownPollHours
	case p.Hours < 1 || p.Hours > ownPollMaxHours:
		return ErrValidation(fmt.Sprintf("a poll is open for %d hours at most", ownPollMaxHours))
	}
	return nil
}

// words: what the poll says, for the words that never go out and for the
// same poll sent to group after group.
func (p *OwnPollIn) words() string {
	out := []string{p.Question}
	for _, o := range p.Options {
		if o.Text != "" {
			out = append(out, o.Text)
		}
	}
	return strings.Join(out, "\n")
}

func (p *OwnPollIn) cards() []CardRef {
	var out []CardRef
	for _, o := range p.Options {
		if o.Card != nil {
			out = append(out, *o.Card)
		}
	}
	return out
}

// ownPollKept is a poll message's words as they are kept (sealed): the
// question and the answers; an answer that is a card keeps the name the card
// had, for when the card is gone.
type ownPollKept struct {
	Q string           `json:"q"`
	O []ownPollOptKept `json:"o"`
}

type ownPollOptKept struct {
	T string   `json:"t,omitempty"`
	C *CardRef `json:"c,omitempty"`
}

// readOwnPoll reads a poll message's words. One whose key was destroyed, or
// whose words were taken out, reads as a poll that says nothing.
func readOwnPoll(body string) *ownPollKept {
	var k ownPollKept
	_ = json.Unmarshal([]byte(body), &k)
	return &k
}

func (k *ownPollKept) cards() []CardRef {
	var out []CardRef
	for _, o := range k.O {
		if o.C != nil {
			out = append(out, *o.C)
		}
	}
	return out
}

// pollWords is a message's words as the platform reads a reported one, and
// as a list says them: a poll's question and its answers in lines, anything
// else as it is.
func pollWords(kind, body string) string {
	if kind == "gorder" {
		// a group order: its store and what its starter wrote with it
		k := readGOrder(body)
		return strings.TrimSpace(k.S + "\n" + k.N)
	}
	if kind != "poll" {
		return body
	}
	k := readOwnPoll(body)
	out := []string{k.Q}
	for i, o := range k.O {
		out = append(out, fmt.Sprintf("%d. %s", i+1, o.T))
	}
	return strings.Join(out, "\n")
}

// pollLast: what the lists say of a message that is the group's last one.
func pollLast(kind, body string) string {
	if kind == "gorder" {
		return readGOrder(body).S
	}
	if kind != "poll" {
		return body
	}
	return readOwnPoll(body).Q
}

// ownPollNames is what a poll's cards are called as its asker reads them,
// read before the message's transaction: inside it, it took a second
// connection of the pool (review d70f746 B42-8).
func (a *App) ownPollNames(ctx context.Context, customerID int64, p *OwnPollIn, lang string) (map[string]string, error) {
	names := map[string]string{}
	refs := p.cards()
	if len(refs) == 0 {
		return names, nil
	}
	vs, err := a.cardViewsAll(ctx, CardViewer{Kind: "customer", CustomerID: customerID}, refs, lang)
	if err != nil {
		return nil, err
	}
	for _, v := range vs {
		names[cardKey(v.K, v.ID, v.B)] = v.Name
	}
	return names, nil
}

// ownPollStart is the part of sending a message that is a poll's own, before
// the message is written: no more than a few open at a time, answers that
// are cards anyone can open, and the words as they are kept. names is
// ownPollNames'.
func (a *App) ownPollStart(ctx context.Context, tx pgx.Tx, groupID int64, in *GroupSendIn, names map[string]string) error {
	var open int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM own_polls p JOIN chat_group_messages m ON m.id = p.msg_id
		WHERE p.group_id = $1 AND p.ended_at IS NULL AND p.ends_at > now() AND m.status = 'published'`, groupID).Scan(&open); err != nil {
		return err
	}
	if open >= ownPollsOpen {
		return errOwnPollsOpen
	}
	for _, r := range in.Poll.cards() {
		ok, err := a.cardSendable(ctx, tx, cardScope{Sender: "customer", AnyStore: true}, r)
		if err != nil {
			return err
		}
		if !ok {
			return errCardNotHere
		}
	}
	kept := ownPollKept{Q: in.Poll.Question}
	for _, o := range in.Poll.Options {
		k := ownPollOptKept{T: o.Text, C: o.Card}
		if o.Card != nil {
			if k.T = names[cardKey(o.Card.K, o.Card.ID, o.Card.B)]; k.T == "" {
				return errCardNotHere
			}
		}
		kept.O = append(kept.O, k)
	}
	b, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	in.Body = string(b)
	return nil
}

func cardKey(k string, id, b int64) string { return fmt.Sprintf("%s:%d:%d", k, id, b) }

// ownPollStarted keeps the poll of the message just written.
func ownPollStarted(ctx context.Context, tx pgx.Tx, customerID, groupID, msgID int64, p *OwnPollIn) error {
	_, err := tx.Exec(ctx, `INSERT INTO own_polls (group_id, msg_id, customer_id, options, multi, named, ends_at)
		VALUES ($1, $2, $3, $4, $5, $6, now() + make_interval(hours => $7))`, groupID, msgID, customerID, len(p.Options), p.Multi, p.Named, p.Hours)
	return err
}

// OwnPollView is a poll as a member sees it now.
type OwnPollView struct {
	ID       int64           `json:"id"`
	Question string          `json:"question"`
	Options  []OwnPollOption `json:"options"`
	Multi    bool            `json:"multi,omitempty"`
	Named    bool            `json:"named,omitempty"`
	EndsAt   time.Time       `json:"ends_at"`
	// State: open, or ended (at its time, or by EndedBy: starter, keeper)
	State   string `json:"state"`
	EndedBy string `json:"ended_by,omitempty"`
	// Voters: how many voted
	Voters int `json:"voters"`
	// Voted: what the reader chose; Counts: the reader sees how the answers
	// stand (they voted, or it ended)
	Voted  []int `json:"voted,omitempty"`
	Counts bool  `json:"counts,omitempty"`
	// CanEnd: the reader may end it (they started it, or keep the group)
	CanEnd bool `json:"can_end,omitempty"`
}

// OwnPollOption is an answer and, to those who see the counts, how many
// chose it; in a poll that names them, who.
type OwnPollOption struct {
	Text  string         `json:"text"`
	Card  *CardView      `json:"card,omitempty"`
	Count int            `json:"count"`
	Who   []OwnPollVoter `json:"who,omitempty"`
}

// OwnPollVoter is one who chose an answer of a poll that names them.
type OwnPollVoter struct {
	Handle string `json:"handle,omitempty"`
	Name   string `json:"name"`
	Avatar bool   `json:"avatar,omitempty"`
}

// ownPoll is a poll as the tables keep it, read for one reader.
type ownPoll struct {
	id, msgID, starter int64
	options            int
	multi, named       bool
	endsAt             time.Time
	endedAt            *time.Time
	endedHow           string
	voters             int
	voted              []int
	counts             []int
	who                [][]int64
}

func (p *ownPoll) ended() bool { return p.endedAt != nil || !p.endsAt.After(time.Now()) }

// sees: who sees how the answers stand. One who has not voted does not, so
// that nobody follows the others; the platform reading a reported poll does.
func (p *ownPoll) sees(r groupReader) bool { return p.voted != nil || p.ended() || r.Platform }

func (p *ownPoll) people() []int64 {
	var out []int64
	for _, w := range p.who {
		out = append(out, w...)
	}
	return out
}

// loadOwnPolls reads the polls of these messages for the reader, by message.
func loadOwnPolls(ctx context.Context, q Querier, msgIDs []int64, r groupReader) (map[int64]*ownPoll, error) {
	out := map[int64]*ownPoll{}
	if len(msgIDs) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT p.id, p.msg_id, coalesce(p.customer_id, 0), p.options, p.multi, p.named, p.ends_at, p.ended_at, p.ended_how,
			(SELECT count(*) FROM own_poll_votes v WHERE v.poll_id = p.id),
			(SELECT v.choices FROM own_poll_votes v WHERE v.poll_id = p.id AND v.customer_id = $2)
		FROM own_polls p WHERE p.msg_id = ANY($1)`, msgIDs, r.CustomerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byID := map[int64]*ownPoll{}
	var counted, named []int64
	for rows.Next() {
		var p ownPoll
		if err := rows.Scan(&p.id, &p.msgID, &p.starter, &p.options, &p.multi, &p.named, &p.endsAt, &p.endedAt, &p.endedHow, &p.voters, &p.voted); err != nil {
			return nil, err
		}
		p.counts, p.who = make([]int, p.options), make([][]int64, p.options)
		out[p.msgID], byID[p.id] = &p, &p
		if p.sees(r) {
			counted = append(counted, p.id)
			if p.named {
				named = append(named, p.id)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(counted) > 0 {
		rows, err := q.Query(ctx, `SELECT v.poll_id, c, count(*) FROM own_poll_votes v, unnest(v.choices) AS c WHERE v.poll_id = ANY($1) GROUP BY 1, 2`, counted)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var c, n int
			if err := rows.Scan(&id, &c, &n); err != nil {
				return nil, err
			}
			if p := byID[id]; c >= 0 && c < p.options {
				p.counts[c] = n
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	if len(named) > 0 {
		// the first to choose each answer
		rows, err := q.Query(ctx, `SELECT poll_id, c, customer_id FROM (
				SELECT v.poll_id, c, v.customer_id, row_number() OVER (PARTITION BY v.poll_id, c ORDER BY v.at, v.customer_id) AS n
				FROM own_poll_votes v, unnest(v.choices) AS c
				WHERE v.poll_id = ANY($1)) x WHERE n <= $2 ORDER BY poll_id, c, n`, named, ownPollNames)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var id, who int64
			var c int
			if err := rows.Scan(&id, &c, &who); err != nil {
				return nil, err
			}
			if p := byID[id]; c >= 0 && c < p.options {
				p.who[c] = append(p.who[c], who)
			}
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// view is the poll as the reader sees it: body, the message's words opened;
// cards and voter, the cards and the people as the reader sees them.
func (p *ownPoll) view(body string, r groupReader, keeper bool, cards map[string]CardView, voter func(int64) OwnPollVoter) *OwnPollView {
	k := readOwnPoll(body)
	v := &OwnPollView{ID: p.id, Question: k.Q, Multi: p.multi, Named: p.named, EndsAt: p.endsAt, State: "open", Voters: p.voters,
		Voted: p.voted, Counts: p.sees(r), Options: make([]OwnPollOption, p.options)}
	if p.ended() {
		v.State, v.EndedBy = "ended", p.endedHow
		if v.EndedBy == "time" {
			v.EndedBy = ""
		}
		if p.endedAt != nil && p.endedAt.Before(v.EndsAt) {
			v.EndsAt = *p.endedAt
		}
	} else if r.CustomerID != 0 {
		v.CanEnd = keeper || p.starter == r.CustomerID
	}
	for i := range v.Options {
		o := &v.Options[i]
		if i < len(k.O) {
			o.Text = k.O[i].T
			if c := k.O[i].C; c != nil {
				if cv, ok := cards[cardKey(c.K, c.ID, c.B)]; ok {
					o.Card = &cv
				}
			}
		}
		if !v.Counts {
			continue
		}
		o.Count = p.counts[i]
		for _, id := range p.who[i] {
			o.Who = append(o.Who, voter(id))
		}
	}
	return v
}

// ownPollFor is the poll and its group for one who acts on it: a member in
// the group, who can read the poll's message.
func (a *App) ownPollFor(ctx context.Context, tx pgx.Tx, customerID, pollID int64) (*ownPoll, *chatGroup, *groupMember, error) {
	var p ownPoll
	var groupID int64
	err := tx.QueryRow(ctx, `SELECT p.id, p.msg_id, p.group_id, coalesce(p.customer_id, 0), p.options, p.multi, p.named, p.ends_at, p.ended_at, p.ended_how
		FROM own_polls p WHERE p.id = $1 FOR UPDATE`, pollID).
		Scan(&p.id, &p.msgID, &groupID, &p.starter, &p.options, &p.multi, &p.named, &p.endsAt, &p.endedAt, &p.endedHow)
	if isNoRows(err) {
		return nil, nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, nil, err
	}
	g, err := loadOwnGroup(ctx, tx, groupID, false)
	if err != nil {
		return nil, nil, nil, err
	}
	m, err := loadMember(ctx, tx, groupID, customerID)
	if err != nil {
		return nil, nil, nil, err
	}
	// one outside the group learns nothing of it, not even that it is there
	if !m.in() {
		return nil, nil, nil, ErrNotFound
	}
	if !g.active() {
		return nil, nil, nil, errGroupGone
	}
	// the message as this member reads it: from before they may read back
	// to, taken back, deleted, or folded for the others once enough people
	// reported it, the poll is not there to act on
	days, err := a.historyDays(ctx, g)
	if err != nil {
		return nil, nil, nil, err
	}
	var status string
	err = tx.QueryRow(ctx, `SELECT m.status FROM chat_group_messages m WHERE `+ownSees(days)+` AND m.id = $3`, groupID, customerID, p.msgID).Scan(&status)
	if isNoRows(err) {
		return nil, nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, nil, err
	}
	if status != "published" && !(status == "folded" && p.starter == customerID) {
		return nil, nil, nil, ErrNotFound
	}
	return &p, g, m, nil
}

// OwnPollVote is a member's vote, or their vote changed: until the poll
// ends, as often as they like.
func (a *App) OwnPollVote(ctx context.Context, customerID, pollID int64, choices []int, lang string) (*OwnPollView, error) {
	var groupID int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		p, g, _, err := a.ownPollFor(ctx, tx, customerID, pollID)
		if err != nil {
			return err
		}
		groupID = g.ID
		if p.ended() {
			return errOwnPollEnded
		}
		choices = slices.Compact(slices.Sorted(slices.Values(choices)))
		if len(choices) == 0 || !p.multi && len(choices) != 1 {
			return ErrValidation("choose one answer")
		}
		for _, c := range choices {
			if c < 0 || c >= p.options {
				return ErrValidation("no such answer")
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO own_poll_votes (poll_id, customer_id, choices) VALUES ($1, $2, $3)
			ON CONFLICT (poll_id, customer_id) DO UPDATE SET choices = excluded.choices, at = now()
			WHERE own_poll_votes.choices <> excluded.choices`, pollID, customerID, choices)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.ownPollView(ctx, customerID, groupID, pollID, lang)
}

// OwnPollEnd ends a poll before its time: the one who started it, or the
// group's owner or an admin.
func (a *App) OwnPollEnd(ctx context.Context, customerID, pollID int64, lang string) (*OwnPollView, error) {
	var groupID int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		p, g, m, err := a.ownPollFor(ctx, tx, customerID, pollID)
		if err != nil {
			return err
		}
		groupID = g.ID
		how := "starter"
		if p.starter != customerID {
			if !m.admin() {
				return errGroupAdminOnly
			}
			how = "keeper"
		}
		if p.ended() {
			return nil // ended already: the same poll again
		}
		_, err = tx.Exec(ctx, `UPDATE own_polls SET ended_at = now(), ended_how = $2 WHERE id = $1`, pollID, how)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.ownPollView(ctx, customerID, groupID, pollID, lang)
}

func (a *App) ownPollView(ctx context.Context, customerID, groupID, pollID int64, lang string) (*OwnPollView, error) {
	vs, err := a.OwnPolls(ctx, customerID, groupID, []int64{pollID}, lang)
	if err != nil {
		return nil, err
	}
	if len(vs) == 0 {
		return nil, ErrNotFound
	}
	return vs[0], nil
}

// OwnPolls are polls of a group as a member sees them now: the page asks
// again while one it shows is open, so that the counts move.
func (a *App) OwnPolls(ctx context.Context, customerID, groupID int64, ids []int64, lang string) ([]*OwnPollView, error) {
	out := []*OwnPollView{}
	if len(ids) == 0 {
		return out, nil
	}
	if len(ids) > 20 {
		ids = ids[:20]
	}
	g, err := loadOwnGroup(ctx, a.DB, groupID, false)
	if err != nil {
		return nil, err
	}
	m, err := loadMember(ctx, a.DB, groupID, customerID)
	if err != nil {
		return nil, err
	}
	if !m.in() {
		return nil, errNotMember
	}
	days, err := a.historyDays(ctx, g)
	if err != nil {
		return nil, err
	}
	ms, err := a.queryGroupMsgs(ctx, a.DB, ownSees(days)+` AND m.kind = 'poll' AND m.id IN (SELECT msg_id FROM own_polls WHERE id = ANY($3))
		ORDER BY m.seq`, groupID, customerID, ids)
	if err != nil {
		return nil, err
	}
	if err := a.dressGroupMsgs(ctx, g, groupReader{CustomerID: customerID, Lang: lang}, ms); err != nil {
		return nil, err
	}
	for _, x := range ms {
		if x.Poll != nil {
			out = append(out, x.Poll)
		}
	}
	return out, nil
}

// OwnPollStores are the stores a member picks a poll's answers from ("where
// do we eat"): those they keep and those they ordered from, the most
// recently used first, as the cards the answers will be.
func (a *App) OwnPollStores(ctx context.Context, customerID int64, lang string) ([]CardView, error) {
	rows, err := a.DB.Query(ctx, `SELECT br.id FROM brands br JOIN branches b ON b.id = br.branch_id
		LEFT JOIN customer_favorites f ON f.brand_id = br.id AND f.customer_id = $1
		LEFT JOIN (SELECT brand_id, max(created_at) AS at FROM orders WHERE customer_id = $1 GROUP BY 1) lo ON lo.brand_id = br.id
		WHERE b.deleted_at IS NULL AND br.status = 'active' AND EXISTS (SELECT 1 FROM merchants m WHERE m.id = b.merchant_id AND m.deleted_at IS NULL)
			AND (f.customer_id IS NOT NULL OR lo.at IS NOT NULL)
		ORDER BY greatest(lo.at, f.created_at) DESC NULLS LAST, br.id LIMIT 30`, customerID)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, err
	}
	var refs []CardRef
	for _, id := range ids {
		r := CardRef{K: "store", ID: id}
		ok, err := a.cardSendable(ctx, a.DB, cardScope{Sender: "customer", AnyStore: true}, r)
		if err != nil {
			return nil, err
		}
		if ok {
			refs = append(refs, r)
		}
	}
	out := []CardView{}
	if len(refs) == 0 {
		return out, nil
	}
	vs, err := a.cardViewsAll(ctx, CardViewer{Kind: "customer", CustomerID: customerID}, refs, lang)
	if err != nil {
		return nil, err
	}
	for _, v := range vs {
		if v.Name != "" {
			out = append(out, v)
		}
	}
	return out, nil
}
