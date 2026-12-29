package app

import (
	"context"
	"net"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/brianabc121/waimai/internal/help"
)

// The helper grows, first batch "会记" (docs/HELPER_GROW_DESIGN.md 第 6 节,
// 18 节): what people do once they looked something up is kept, so that the
// nights of the next batch can learn from it. What was typed (ZS51), where
// 带我去 ended (ZS52), "刚才问的是这个吗？" (ZS53), 👎 and what was wrong
// (ZS54), the answer the platform's support marked (ZS55). Typed words are
// veiled like a question's and go after 30 days with who and their network
// (helperCleanup); nothing is learned from them yet.

// network is where a person asks from: a hash of their address's first 24
// bits (48 of an IPv6). On the customers' side two devices on one network
// are not two people (ZS65).
func (w HelperAsker) network() string {
	ip := net.ParseIP(strings.TrimSpace(w.IP))
	if ip == nil {
		return ""
	}
	if v4 := ip.To4(); v4 != nil {
		return hashOf("helper-net:" + v4.Mask(net.CIDRMask(24, 32)).String())
	}
	return hashOf("helper-net:" + ip.Mask(net.CIDRMask(48, 128)).String())
}

// helperWho: the asker's columns as helperMine reads them ($2 kind, $3 id,
// $4 device).
func helperWho(w HelperAsker) (kind string, id int64, device string) {
	if w.Kind == "" {
		return "", 0, w.device()
	}
	return w.Kind, w.ID, ""
}

func helperEntryIDs(ov *help.Overlay, side string) (map[string]*help.Entry, error) {
	es, err := help.EntriesIn(ov, side)
	if err != nil {
		return nil, ErrValidation("side is one of customer, merchant, hq, work, admin")
	}
	out := make(map[string]*help.Entry, len(es))
	for i := range es {
		out[es[i].ID] = &es[i]
	}
	return out, nil
}

func helperLang(l string) string {
	if slices.Contains(help.Langs, l) {
		return l
	}
	return "en"
}

// ---- ZS51: typed, then pressed one (or none) ----

// HelperPickIn is one look-up in the panel: the words typed, the entry
// pressed and its place among the results (from 1; 0 for one the model's
// answer gave), or no entry when the panel was closed with nothing pressed.
// Taught: the answer to "刚才问的是这个吗？" after such a look-up (ZS53):
// yes, no, or seen (found on their own, not asked or no answer).
type HelperPickIn struct {
	Q      string `json:"q"`
	Entry  string `json:"entry"`
	Rank   int    `json:"rank"`
	Page   string `json:"page"`
	Lang   string `json:"lang"`
	Taught string `json:"taught"`
}

// HelperPicksIn: the browser sends a few at once.
type HelperPicksIn struct {
	Side     string         `json:"side"`
	Picks    []HelperPickIn `json:"picks"`
	Device   string         `json:"device"`
	BranchID int64          `json:"branch_id"`
}

const (
	helperMaxPickQ = 40
	helperMaxPicks = 20
)

// HelperPicks keeps the look-ups, the words veiled; it says how many. Ones
// of entries the catalog no longer has are left out.
func (a *App) HelperPicks(ctx context.Context, w HelperAsker, in HelperPicksIn) (int, error) {
	ids, err := helperEntryIDs(a.helperOverlay(ctx), in.Side)
	if err != nil {
		return 0, err
	}
	if len(in.Picks) > helperMaxPicks {
		return 0, ErrValidation("at most 20 at a time")
	}
	var words []veilWord
	if w.Kind == "customer" {
		words = a.customerVeil(ctx, w.ID)
	}
	var langs, pages, qs, entries, taught []string
	var ranks []int32
	for _, p := range in.Picks {
		if p.Taught != "" && (!slices.Contains(help.TaughtAs, p.Taught) || p.Entry == "") {
			return 0, ErrValidation("taught is yes, no or seen, with the entry")
		}
		q := strings.Join(strings.Fields(noControls(p.Q)), " ")
		if q == "" || p.Entry != "" && ids[p.Entry] == nil {
			continue
		}
		if utf8.RuneCountInString(q) > helperMaxPickQ {
			q = string([]rune(q)[:helperMaxPickQ])
		}
		langs = append(langs, helperLang(p.Lang))
		pages = append(pages, helperPage(p.Page))
		qs = append(qs, newAIVeil(words).hide(q))
		entries = append(entries, p.Entry)
		ranks = append(ranks, int32(min(max(p.Rank, 0), 50)))
		taught = append(taught, p.Taught)
	}
	if len(qs) == 0 {
		return 0, nil
	}
	kind, id, device := helperWho(w)
	tag, err := a.DB.Exec(ctx, `INSERT INTO helper_picks (side, account_kind, account_id, device, net, merchant_id, branch_id, lang, page, q_veiled, entry_id, rank, taught)
		SELECT $1, NULLIF($2, ''), CASE WHEN $2 = '' THEN NULL ELSE $3::bigint END, $4, $5,
			COALESCE($6, (SELECT merchant_id FROM branches WHERE id = $7)), $7, l, p, q, e, r, t
		FROM unnest($8::text[], $9::text[], $10::text[], $11::text[], $12::int[], $13::text[]) AS x(l, p, q, e, r, t)`,
		in.Side, kind, id, device, w.network(), nullID(w.MerchantID), nullID(w.BranchID), langs, pages, qs, entries, ranks, taught)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// ---- ZS52: where 带我去 ended ----

// HelperWalkIn is one walk of an entry's steps as it ended: what it came
// from (ask: the card of a question, AskID; pick: typed and pressed; tip:
// the hippo's bubble; other), how many steps were lit, how it ended, and
// for missing the place that was not on the page.
type HelperWalkIn struct {
	Side     string `json:"side"`
	Entry    string `json:"entry"`
	Came     string `json:"came"`
	AskID    int64  `json:"ask_id"`
	Reached  int    `json:"reached"`
	Ended    string `json:"ended"`
	Anchor   string `json:"anchor"`
	Page     string `json:"page"`
	Device   string `json:"device"`
	BranchID int64  `json:"branch_id"`
}

// HelperWalk keeps a walk. Its steps are the catalog's; a place that is no
// step of the entry is not kept.
func (a *App) HelperWalk(ctx context.Context, w HelperAsker, in HelperWalkIn) error {
	ids, err := helperEntryIDs(a.helperOverlay(ctx), in.Side)
	if err != nil {
		return err
	}
	e := ids[in.Entry]
	if e == nil {
		return ErrValidation("no such entry")
	}
	if !slices.Contains(help.WalkCame, in.Came) || !slices.Contains(help.WalkEnded, in.Ended) {
		return ErrValidation("came is ask, pick, tip or other; ended is done, left, esc, timeout or missing")
	}
	steps := len(e.Steps)
	reached := min(max(in.Reached, 0), steps)
	anchor := ""
	if help.AnchorOK(in.Anchor) && slices.ContainsFunc(e.Steps, func(s help.Step) bool { return s.Anchor == in.Anchor }) {
		anchor = in.Anchor
	}
	kind, id, device := helperWho(w)
	_, err = a.DB.Exec(ctx, `INSERT INTO helper_walks (side, account_kind, account_id, device, merchant_id, branch_id, entry_id, came, ask_id, reached, steps, ended, anchor, page)
		VALUES ($1, NULLIF($2, ''), CASE WHEN $2 = '' THEN NULL ELSE $3::bigint END, $4, COALESCE($5, (SELECT merchant_id FROM branches WHERE id = $6)), $6, $7, $8,
			(SELECT id FROM helper_asks WHERE id = $9 AND side = $1 AND created_at > now() - interval '1 day' AND `+helperMine+`),
			$10, $11, $12, $13, $14)`,
		in.Side, kind, id, device, nullID(w.MerchantID), nullID(w.BranchID), e.ID, in.Came, in.AskID, reached, steps, in.Ended, anchor, helperPage(in.Page))
	return err
}

// ---- ZS53: "刚才问的是这个吗？" ----

// HelperTaughtIn: after a question found nothing, the person reached an
// entry on their own: yes, no, or seen (not asked, or no answer).
type HelperTaughtIn struct {
	Entry  string `json:"entry"`
	Answer string `json:"answer"`
	Device string `json:"device"`
}

// HelperTaught keeps it on the person's own question of the last day. A
// yes or a no stays; seen may become either.
func (a *App) HelperTaught(ctx context.Context, w HelperAsker, id int64, in HelperTaughtIn) error {
	if !slices.Contains(help.TaughtAs, in.Answer) {
		return ErrValidation("answer is yes, no or seen")
	}
	kind, who, device := helperWho(w)
	var side string
	err := a.DB.QueryRow(ctx, `SELECT side FROM helper_asks WHERE id=$1 AND created_at > now() - interval '1 day' AND `+helperMine, id, kind, who, device).Scan(&side)
	if isNoRows(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	ids, err := helperEntryIDs(a.helperOverlay(ctx), side)
	if err != nil {
		return err
	}
	if ids[in.Entry] == nil {
		return ErrValidation("no such entry")
	}
	_, err = a.DB.Exec(ctx, `UPDATE helper_asks SET taught_entry=$5, taught=$6 WHERE id=$1 AND `+helperMine+` AND taught IN ('', 'seen')`,
		id, kind, who, device, in.Entry, in.Answer)
	return err
}

// ---- ZS55: the platform's support marks the answer ----

// HelperSupportAnswerIn: the entries that answer the question (one to
// three), or 系统没有这个功能 (None), or 是故障 (Bug); none of them takes the
// mark away.
type HelperSupportAnswerIn struct {
	Entries []string `json:"entries"`
	None    bool     `json:"none"`
	Bug     bool     `json:"bug"`
}

// HelperSupportMark is the mark as the card shows it.
type HelperSupportMark struct {
	As      string           `json:"as"`
	Entries []HelperEntryRef `json:"entries"`
}

const helperMaxSupportEntries = 3

// HelperSupportAnswer marks a question of the conversation with party (the
// customer's, or one asked at the store): one of the platform's people is
// enough (ZS55), and it is a strong sign for the nights that learn.
func (a *App) HelperSupportAnswer(ctx context.Context, by int64, party string, id int64, in HelperSupportAnswerIn, lang string) (*HelperSupportMark, error) {
	kind, pid, err := a.supportParty(ctx, party)
	if err != nil {
		return nil, err
	}
	var side string
	err = a.DB.QueryRow(ctx, `SELECT side FROM helper_asks WHERE id=$1 AND CASE WHEN $2 = 'customer' THEN account_kind = 'customer' AND account_id = $3
		ELSE account_kind = 'staff' AND branch_id = $3 END`, id, kind, pid).Scan(&side)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	out := &HelperSupportMark{Entries: []HelperEntryRef{}}
	entries := []string{}
	switch {
	case in.None && in.Bug, (in.None || in.Bug) && len(in.Entries) > 0:
		return nil, ErrValidation("the entries, 系统没有这个功能 or 是故障: one of them")
	case in.None:
		out.As = "none"
	case in.Bug:
		out.As = "bug"
	case len(in.Entries) > 0:
		ids, err := helperEntryIDs(a.helperOverlay(ctx), side)
		if err != nil {
			return nil, err
		}
		for _, e := range in.Entries {
			if ids[e] == nil {
				return nil, ErrValidation("no such entry: " + e)
			}
			if !slices.Contains(entries, e) {
				entries = append(entries, e)
			}
		}
		if len(entries) > helperMaxSupportEntries {
			return nil, ErrValidation("at most three entries")
		}
		out.As = "entries"
		for _, e := range entries {
			r := HelperEntryRef{ID: e, Title: e}
			if en := ids[e]; en != nil {
				r.Title = help.TitleOf(en, lang)
			}
			out.Entries = append(out.Entries, r)
		}
	}
	var at *time.Time
	var who *int64
	if out.As != "" {
		now := time.Now()
		at, who = &now, &by
	}
	_, err = a.DB.Exec(ctx, `UPDATE helper_asks SET support_as=$2, support_entries=$3, support_by=$4, support_at=$5 WHERE id=$1`, id, out.As, entries, who, at)
	return out, err
}

// HelperCardBit is what the platform's support sees more on a question's
// card: the side it was asked on (whose catalog the answer is picked
// from), 👎 and what was wrong, "刚才问的是这个吗？", and its own mark.
type HelperCardBit struct {
	Side        string           `json:"side"`
	Wrong       string           `json:"wrong,omitempty"`
	Taught      string           `json:"taught,omitempty"`
	TaughtEntry *HelperEntryRef  `json:"taught_entry,omitempty"`
	SupportAs   string           `json:"support_as,omitempty"`
	Support     []HelperEntryRef `json:"support"`
}

// helperCardBit reads it for the platform.
func (a *App) helperCardBit(ctx context.Context, id int64, lang string) (*HelperCardBit, error) {
	b := &HelperCardBit{Support: []HelperEntryRef{}}
	var taughtEntry string
	var support []string
	err := a.DB.QueryRow(ctx, `SELECT side, wrong, taught, taught_entry, support_as, support_entries FROM helper_asks WHERE id=$1`, id).
		Scan(&b.Side, &b.Wrong, &b.Taught, &taughtEntry, &b.SupportAs, &support)
	if err != nil {
		return nil, err
	}
	ref := func(e string) HelperEntryRef {
		r := HelperEntryRef{ID: e, Title: e}
		if en := a.helperEntry(ctx, b.Side, e); en != nil {
			r.Title = help.TitleOf(en, lang)
		}
		return r
	}
	if taughtEntry != "" {
		r := ref(taughtEntry)
		b.TaughtEntry = &r
	}
	for _, e := range support {
		b.Support = append(b.Support, ref(e))
	}
	return b, nil
}
