package app

import (
	"cmp"
	"context"
	"fmt"
	"log"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
)

// 常用备注 (docs/NOTE_MEMORY_DESIGN.md): what one person wrote by hand in a
// note, kept as phrases so that a tap writes them again. Staff are
// remembered by their account at the dine-in and delivery desks, customers
// by theirs for the orders they placed themselves.

// Who a note memory belongs to.
const (
	NoteOwnerStaff    = "staff"
	NoteOwnerCustomer = "customer"
)

// The notes remembered: an item's note, a round's notes, the table's notes
// when it opened, the order's note and the note only staff see.
const (
	MemItem  = "item"
	MemRound = "round"
	MemTable = "table"
	MemOrder = "order"
	MemInner = "inner"
)

const (
	memPhraseMax  = 20  // longer phrases are seldom written again word for word (Q8)
	memDigitsMax  = 6   // seven digits or more: a phone, a card, a room key (Q8)
	memHalfLife   = 30  // days for a use to count half (§5)
	memKeepDays   = 180 // not written for half a year: forgotten (Q9)
	memKeepPerOne = 200 // phrases a person keeps in each note (Q9)
)

// NoteEntry is one note written on an order, as it is remembered: which
// note, for which item (item notes only), and its words.
type NoteEntry struct {
	Field  string
	ItemID int64
	Text   string
}

// RememberTableNotes keeps the notes on a table written by hand when it
// opened (这桌备注 → 其他): hand are those of the table's tags the desk says
// were typed rather than tapped.
func (a *App) RememberTableNotes(ctx context.Context, actor Actor, bill *Bill, hand []string) {
	if actor.ID == 0 || actor.Via == "api" || bill == nil || bill.Order == nil {
		return
	}
	var notes []NoteEntry
	for _, x := range hand {
		if slices.Contains(bill.Tags, strings.TrimSpace(x)) {
			notes = append(notes, NoteEntry{Field: MemTable, Text: x})
		}
	}
	a.RememberNotes(ctx, NoteOwnerStaff, actor.ID, bill.Order.BranchID, notes)
}

// lineNotes are the item notes written on these lines.
func lineNotes(lines []QuoteLineInput) []NoteEntry {
	var out []NoteEntry
	for _, l := range lines {
		if strings.TrimSpace(l.Note) != "" {
			out = append(out, NoteEntry{Field: MemItem, ItemID: l.ItemID, Text: l.Note})
		}
	}
	return out
}

var memPhraseSep = regexp.MustCompile(`[，,；;。\n\r]+`)

// memNumberRun is digits with only spaces and the marks of a written number
// between them: a phone number however it is spaced or broken up.
var memNumberRun = regexp.MustCompile(`\p{Nd}[\p{Nd}\s,，.。·\-–—()（）+/]*\p{Nd}`)

// longNumbers are the stretches of s that are one number of seven digits or
// more, across the commas and full stops that split phrases too: "0917, 123,
// 4567" is a phone number, not three short phrases (review 21f1e0c B40-11).
func longNumbers(s string) [][]int {
	var out [][]int
	for _, m := range memNumberRun.FindAllStringIndex(s, -1) {
		digits := 0
		for _, r := range s[m[0]:m[1]] {
			if unicode.IsDigit(r) {
				digits++
			}
		}
		if digits > memDigitsMax {
			out = append(out, m)
		}
	}
	return out
}

// NotePhrases splits what was written into the phrases remembered: between
// commas, semicolons, full stops and new lines; each once. 、 joins what is
// one wish (葱、蒜都不要), as on the desk (web/src/handNote.ts). Long phrases,
// those with seven digits or more, those a number of seven digits or more
// runs into, and those with no letter at all (only marks, emoji or numbers)
// are left out (§4).
func NotePhrases(s string) []string {
	out := []string{}
	seen := map[string]bool{}
	numbers := longNumbers(s)
	from := 0
	cuts := append(memPhraseSep.FindAllStringIndex(s, -1), []int{len(s), len(s)})
	for _, cut := range cuts {
		lo, hi := from, cut[0]
		from = cut[1]
		p := strings.TrimSpace(s[lo:hi])
		if p == "" || seen[p] || len([]rune(p)) > memPhraseMax {
			continue
		}
		if slices.ContainsFunc(numbers, func(n []int) bool { return n[0] < hi && lo < n[1] }) {
			continue
		}
		digits, letters := 0, 0
		for _, r := range p {
			switch {
			case unicode.IsDigit(r):
				digits++
			case unicode.IsLetter(r):
				letters++
			}
		}
		if digits > memDigitsMax || letters == 0 {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

// RememberNotes keeps the phrases of the notes one person just wrote on an
// order that went through. It is called after the order is saved: what goes
// wrong here is logged and never fails the order. The store's own note
// tags are not kept: they are a tap away already.
func (a *App) RememberNotes(ctx context.Context, ownerKind string, ownerID, branchID int64, entries []NoteEntry) {
	if ownerID == 0 || len(entries) == 0 {
		return
	}
	// the order is saved: its notes are kept whether or not who sent it is
	// still there. On the request's own time, a phone that lost its signal
	// as the order went through left none of them (review 21f1e0c B40-12).
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), memKeepWait)
	defer cancel()
	if err := a.rememberNotes(ctx, ownerKind, ownerID, branchID, entries); err != nil {
		log.Printf("note memory %s %d: not kept: %v", ownerKind, ownerID, err)
	}
}

// memKeepWait is how long keeping an order's notes may take.
const memKeepWait = 5 * time.Second

func (a *App) rememberNotes(ctx context.Context, ownerKind string, ownerID, branchID int64, entries []NoteEntry) error {
	type key struct {
		field string
		item  int64
		text  string
	}
	var keys []key
	seen := map[key]bool{}
	for _, e := range entries {
		item := e.ItemID
		if e.Field != MemItem {
			item = 0
		}
		for _, p := range NotePhrases(e.Text) {
			k := key{e.Field, item, p}
			if !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
	}
	if len(keys) == 0 {
		return nil
	}
	// in one order whoever writes them: two orders of one person with the
	// same phrases the other way round ("少辣，不要葱" and "不要葱，少辣")
	// each held the row the other waited for, and one lost its phrases
	// (review 21f1e0c B40-13)
	slices.SortFunc(keys, func(x, y key) int {
		return cmp.Or(cmp.Compare(x.field, y.field), cmp.Compare(x.item, y.item), cmp.Compare(x.text, y.text))
	})
	// the store's free tags, in either of its languages
	rows, err := a.DB.Query(ctx, `SELECT i.name, i.name_en FROM option_template_items i
		JOIN option_templates t ON t.id = i.template_id WHERE t.branch_id=$1 AND NOT t.priced`, branchID)
	if err != nil {
		return err
	}
	tags := map[string]bool{}
	for rows.Next() {
		var name, en string
		if err := rows.Scan(&name, &en); err != nil {
			rows.Close()
			return err
		}
		tags[strings.TrimSpace(name)], tags[strings.TrimSpace(en)] = true, true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		// a customer who turned it off, or closed the account, keeps none;
		// the row stays locked so a switch turned off meanwhile waits and
		// then takes these too (SetRememberNotes)
		if ownerKind == NoteOwnerCustomer {
			var on bool
			err := tx.QueryRow(ctx, `SELECT remember_notes FROM customers WHERE id=$1 AND closed_at IS NULL FOR SHARE`, ownerID).Scan(&on)
			if isNoRows(err) || (err == nil && !on) {
				return nil
			} else if err != nil {
				return err
			}
		}
		for _, k := range keys {
			if tags[k.text] {
				continue
			}
			// a use counts 1, halving every 30 days since the last one
			if _, err := tx.Exec(ctx, `INSERT INTO note_memory (owner_kind, owner_id, field, item_id, text, uses, score, last_at, last_branch)
				VALUES ($1,$2,$3,$4,$5,1,1,now(),$6)
				ON CONFLICT (owner_kind, owner_id, field, item_id, text) DO UPDATE SET uses = note_memory.uses + 1,
					score = note_memory.score * power(0.5, greatest(extract(epoch FROM now() - note_memory.last_at), 0) / 86400.0 / $7) + 1,
					last_at = now(), last_branch = EXCLUDED.last_branch`,
				ownerKind, ownerID, k.field, k.item, k.text, branchID, memHalfLife); err != nil {
				return err
			}
		}
		return nil
	})
}

// NoteMemoryRow is one phrase a person wrote, with how often and lately;
// Score is as of now.
type NoteMemoryRow struct {
	Text   string    `json:"text"`
	ItemID int64     `json:"item_id,omitempty"`
	Uses   int       `json:"uses"`
	Score  float64   `json:"score"`
	LastAt time.Time `json:"last_at"`
}

// NoteMemoryList is a person's phrases by note, the most written lately
// first. Staff have all five notes; customers the item's and the order's.
type NoteMemoryList struct {
	Item  []NoteMemoryRow `json:"item"`
	Round []NoteMemoryRow `json:"round,omitempty"`
	Table []NoteMemoryRow `json:"table,omitempty"`
	Order []NoteMemoryRow `json:"order"`
	Inner []NoteMemoryRow `json:"inner,omitempty"`
	// Remember: a customer's 记住我写的备注 (Q10); staff have no switch
	Remember *bool `json:"remember,omitempty"`
}

// NoteMemory lists one person's own phrases; nobody reads another's (Q11).
func (a *App) NoteMemory(ctx context.Context, ownerKind string, ownerID int64) (*NoteMemoryList, error) {
	rows, err := a.DB.Query(ctx, `SELECT field, item_id, text, uses, score, last_at FROM note_memory
		WHERE owner_kind=$1 AND owner_id=$2`, ownerKind, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &NoteMemoryList{Item: []NoteMemoryRow{}, Order: []NoteMemoryRow{}}
	if ownerKind == NoteOwnerStaff {
		out.Round, out.Table, out.Inner = []NoteMemoryRow{}, []NoteMemoryRow{}, []NoteMemoryRow{}
	}
	now := time.Now()
	for rows.Next() {
		var field string
		var r NoteMemoryRow
		var score float32
		if err := rows.Scan(&field, &r.ItemID, &r.Text, &r.Uses, &score, &r.LastAt); err != nil {
			return nil, err
		}
		r.Score = memScore(float64(score), r.LastAt, now)
		switch field {
		case MemItem:
			out.Item = append(out.Item, r)
		case MemOrder:
			out.Order = append(out.Order, r)
		case MemRound:
			if out.Round != nil {
				out.Round = append(out.Round, r)
			}
		case MemTable:
			if out.Table != nil {
				out.Table = append(out.Table, r)
			}
		case MemInner:
			if out.Inner != nil {
				out.Inner = append(out.Inner, r)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, l := range []*[]NoteMemoryRow{&out.Item, &out.Round, &out.Table, &out.Order, &out.Inner} {
		sortMemRows(*l)
	}
	return out, nil
}

// memScore is a score kept at last, as of now: half every 30 days.
func memScore(score float64, last, now time.Time) float64 {
	days := now.Sub(last).Hours() / 24
	if days < 0 {
		days = 0
	}
	return math.Round(score*math.Pow(0.5, days/memHalfLife)*1000) / 1000
}

// sortMemRows: the most written lately first, then the latest, then by words.
func sortMemRows(l []NoteMemoryRow) {
	sort.SliceStable(l, func(i, j int) bool { return memBefore(l[i], l[j]) })
}

func memBefore(x, y NoteMemoryRow) bool {
	if x.Score != y.Score {
		return x.Score > y.Score
	}
	if !x.LastAt.Equal(y.LastAt) {
		return x.LastAt.After(y.LastAt)
	}
	return x.Text < y.Text
}

// memFields are the notes each kind of person has.
var memFields = map[string][]string{
	NoteOwnerStaff:    {MemItem, MemRound, MemTable, MemOrder, MemInner},
	NoteOwnerCustomer: {MemItem, MemOrder},
}

// ForgetNote takes one phrase out of one of a person's notes; an item note's
// phrase goes for every item. Written again, it is remembered again.
func (a *App) ForgetNote(ctx context.Context, ownerKind string, ownerID int64, field, text string) error {
	ok := false
	for _, f := range memFields[ownerKind] {
		ok = ok || f == field
	}
	if !ok {
		return ErrValidation("no such note")
	}
	_, err := a.DB.Exec(ctx, `DELETE FROM note_memory WHERE owner_kind=$1 AND owner_id=$2 AND field=$3 AND text=$4`,
		ownerKind, ownerID, field, strings.TrimSpace(text))
	return err
}

// CustomerNoteMemory is a customer's own phrases and whether they are kept.
func (a *App) CustomerNoteMemory(ctx context.Context, customerID int64) (*NoteMemoryList, error) {
	on := false
	if err := a.DB.QueryRow(ctx, `SELECT remember_notes FROM customers WHERE id=$1 AND closed_at IS NULL`, customerID).Scan(&on); isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	out, err := a.NoteMemory(ctx, NoteOwnerCustomer, customerID)
	if err != nil {
		return nil, err
	}
	out.Remember = &on
	return out, nil
}

// SetRememberNotes turns a customer's 记住我写的备注 on or off (Q10): off,
// what was kept goes at once and nothing more is kept.
func (a *App) SetRememberNotes(ctx context.Context, customerID int64, on bool) (*NoteMemoryList, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE customers SET remember_notes=$2 WHERE id=$1 AND closed_at IS NULL`, customerID, on)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if !on {
			_, err = tx.Exec(ctx, `DELETE FROM note_memory WHERE owner_kind=$1 AND owner_id=$2`, NoteOwnerCustomer, customerID)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.CustomerNoteMemory(ctx, customerID)
}

// ForgetAllNotes empties one person's phrases (清空全部); what they write
// next is kept again, as long as they keep it on.
func (a *App) ForgetAllNotes(ctx context.Context, ownerKind string, ownerID int64) error {
	_, err := a.DB.Exec(ctx, `DELETE FROM note_memory WHERE owner_kind=$1 AND owner_id=$2`, ownerKind, ownerID)
	return err
}

// noteMemoryCleanup forgets what was not written for half a year, and keeps
// each person's 200 best phrases of each note (Q9).
var noteMemoryCleanup = []string{
	fmt.Sprintf(`DELETE FROM note_memory WHERE last_at < now() - make_interval(days => %d)`, memKeepDays),
	fmt.Sprintf(`DELETE FROM note_memory m USING (
		SELECT id, row_number() OVER (PARTITION BY owner_kind, owner_id, field
			ORDER BY score * power(0.5, extract(epoch FROM now() - last_at) / 86400.0 / %d) DESC, last_at DESC, id DESC) AS k
		FROM note_memory) r
	WHERE m.id = r.id AND r.k > %d`, memHalfLife, memKeepPerOne),
}
