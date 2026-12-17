package app

// Option templates (docs/OPTION_TEMPLATE_DESIGN.md): a set of choices a store
// writes once, names itself ("加料", "加项", "甜度", "力度") and uses on many
// items. A template whose choices may cost extra (priced) gives each item an
// ordinary option group built from it (option_groups.template_id), kept in
// step whenever the template or the item changes, so ordering, the price, the
// kitchen, receipts and translations treat it like any option (rule T1). A
// free template's choices are tags that never touch the money (T2): an order
// line keeps them in order_items.note_tags under the template's title.
//
// Every item also has the store's item note (purpose item_note): common tags
// and words the customer types, always last, never taken off (T6).

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

const (
	maxOptionTemplates     = 50
	maxTemplateItems       = 50
	maxItemNoteTags        = 30
	maxItemOptionTemplates = 10
	maxLineNoteTags        = 30
	maxTemplateNameLen     = 30
	maxTemplateTitleLen    = 20
	maxTemplateItemLen     = 30
	maxPlaceholderLen      = 40
	// itemNotePos puts the item note after every other choice.
	itemNotePos = 1 << 20
)

// The purposes a template starts from (§4.2); item_note is the store's own.
const (
	PurposeSpec      = "spec"
	PurposeAddon     = "addon"
	PurposeFlavor    = "flavor"
	PurposeOrderNote = "order_note"
	PurposeItemNote  = "item_note"
)

type OptionItem struct {
	ID      int64  `json:"id"`
	Code    string `json:"code"`
	Name    string `json:"name"`
	NameEn  string `json:"name_en"`
	Price   int64  `json:"price"`
	SoldOut bool   `json:"sold_out"`
	Active  bool   `json:"active"`
	// ExtraMin is how many minutes the choice adds (a timed template, for
	// services); Preset: picked to start with (中杯).
	ExtraMin int  `json:"extra_min"`
	Preset   bool `json:"preset"`
	// Stock: what it takes from stock, a head office template's (§7.7)
	Stock []OptionStockRow `json:"stock,omitempty"`
}

type OptionTemplate struct {
	ID          int64  `json:"id"`
	Purpose     string `json:"purpose"`
	Name        string `json:"name"`
	Title       string `json:"title"`
	TitleEn     string `json:"title_en"`
	Icon        string `json:"icon"`
	MinSelect   int    `json:"min_select"`
	MaxSelect   int    `json:"max_select"`
	AllowQty    bool   `json:"allow_qty"`
	Priced      bool   `json:"priced"`
	FreeText    bool   `json:"free_text"`
	MaxChars    int    `json:"max_chars"`
	Placeholder string `json:"placeholder"`
	Sort        int    `json:"sort"`
	// Timed: the choices may add minutes (服务行业).
	Timed bool         `json:"timed"`
	Items []OptionItem `json:"items"`
	// ItemIDs are the items using it; the item note is on every item.
	ItemIDs []int64 `json:"item_ids"`
	// Modes are where a note for the whole order is offered (delivery,
	// pickup, dine_in, manual, booking).
	Modes     []string `json:"modes"`
	UpdatedAt string   `json:"updated_at"`
	// HQ: the store's copy of a head office template, locked at the store
	// but for choices sold out (docs/CHAIN_DESIGN.md §7.6).
	HQ bool `json:"hq,omitempty"`
}

// NoteTag is a choice of a free template as an item offers it.
type NoteTag struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	NameEn string `json:"name_en"`
	Active bool   `json:"active"`
	NameTr string `json:"name_tr,omitempty"`
}

// NoteGroup is a free template as an item offers it: its title and the tags
// on offer. The item note comes last, with Free set: the customer may also
// type, up to MaxChars.
type NoteGroup struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	NameEn    string    `json:"name_en"`
	Multi     bool      `json:"multi"`
	MinSelect int       `json:"min_select,omitempty"`
	MaxSelect int       `json:"max_select,omitempty"`
	Tags      []NoteTag `json:"tags"`
	NameTr    string    `json:"name_tr,omitempty"`
	// TemplatePurpose retains the editor type when a free template is renamed.
	TemplatePurpose string `json:"template_purpose,omitempty"`
	Free            bool   `json:"free,omitempty"`
	MaxChars        int    `json:"max_chars,omitempty"`
	Placeholder     string `json:"placeholder,omitempty"`
	// PlaceholderTr is the placeholder in the customer's language.
	PlaceholderTr string `json:"placeholder_tr,omitempty"`
	// Pos orders it among the item's option groups (OptionGroup.Pos).
	Pos int `json:"pos"`
}

// LineNoteTag is a chosen tag as an order line keeps it, under the title the
// template had then (T2). Note marks the item note's tags.
type LineNoteTag struct {
	ID      int64  `json:"id"`
	Group   string `json:"group"`
	Name    string `json:"name"`
	GroupTr string `json:"group_tr,omitempty"`
	NameTr  string `json:"name_tr,omitempty"`
	Note    bool   `json:"note,omitempty"`
}

// noteTagsJSON is what an order line stores: never null.
func noteTagsJSON(t []LineNoteTag) []byte {
	if t == nil {
		t = []LineNoteTag{}
	}
	b, _ := json.Marshal(t)
	return b
}

// loadOptionTemplates returns a store's templates, the item note first, then
// in the store's order, every choice included.
func loadOptionTemplates(ctx context.Context, q Querier, branchID int64) ([]OptionTemplate, error) {
	rows, err := q.Query(ctx, `SELECT id, purpose, name, title, title_en, icon, min_select, max_select, allow_qty, priced, free_text,
		max_chars, placeholder, sort, to_char(updated_at, 'YYYY-MM-DD"T"HH24:MI:SSOF'), timed,
		COALESCE((SELECT array_agg(m.mode ORDER BY array_position(ARRAY['delivery','pickup','dine_in','manual','booking'], m.mode))
			FROM option_template_modes m WHERE m.template_id = t.id), '{}'), hq_template_id IS NOT NULL
		FROM option_templates t WHERE branch_id=$1 ORDER BY purpose <> 'item_note', sort, id`, branchID)
	if err != nil {
		return nil, err
	}
	out := []OptionTemplate{}
	idx := map[int64]int{}
	for rows.Next() {
		t := OptionTemplate{Items: []OptionItem{}, ItemIDs: []int64{}}
		if err := rows.Scan(&t.ID, &t.Purpose, &t.Name, &t.Title, &t.TitleEn, &t.Icon, &t.MinSelect, &t.MaxSelect, &t.AllowQty, &t.Priced,
			&t.FreeText, &t.MaxChars, &t.Placeholder, &t.Sort, &t.UpdatedAt, &t.Timed, &t.Modes, &t.HQ); err != nil {
			rows.Close()
			return nil, err
		}
		idx[t.ID] = len(out)
		out = append(out, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}
	rows, err = q.Query(ctx, `SELECT x.template_id, x.id, x.code, x.name, x.name_en, x.price, x.sold_out, x.active, x.extra_min, x.preset
		FROM option_template_items x JOIN option_templates t ON t.id = x.template_id WHERE t.branch_id=$1 ORDER BY x.sort, x.id`, branchID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var tid int64
		var x OptionItem
		if err := rows.Scan(&tid, &x.ID, &x.Code, &x.Name, &x.NameEn, &x.Price, &x.SoldOut, &x.Active, &x.ExtraMin, &x.Preset); err != nil {
			rows.Close()
			return nil, err
		}
		if i, ok := idx[tid]; ok {
			out[i].Items = append(out[i].Items, x)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = q.Query(ctx, `SELECT l.template_id, l.item_id FROM menu_item_option_templates l
		JOIN menu_items i ON i.id = l.item_id WHERE i.branch_id=$1 AND NOT i.archived ORDER BY i.sort, i.id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var tid, iid int64
		if err := rows.Scan(&tid, &iid); err != nil {
			return nil, err
		}
		if i, ok := idx[tid]; ok {
			out[i].ItemIDs = append(out[i].ItemIDs, iid)
		}
	}
	return out, rows.Err()
}

// OptionTemplates lists a store's templates for its template page.
func (a *App) OptionTemplates(ctx context.Context, branchID int64) ([]OptionTemplate, error) {
	return loadOptionTemplates(ctx, a.DB, branchID)
}

// attachNotes fills in each item's templates (TemplateIDs, in order) and the
// free ones it offers with their live tags (Notes), the item note last.
func attachNotes(ctx context.Context, q Querier, branchID int64, items []*Item) error {
	tpls, err := loadOptionTemplates(ctx, q, branchID)
	if err != nil || len(tpls) == 0 {
		return err
	}
	byID := map[int64]*OptionTemplate{}
	var note *OptionTemplate
	for i := range tpls {
		byID[tpls[i].ID] = &tpls[i]
		if tpls[i].Purpose == PurposeItemNote {
			note = &tpls[i]
		}
	}
	rows, err := q.Query(ctx, `SELECT l.item_id, l.template_id, l.sort FROM menu_item_option_templates l
		JOIN option_templates t ON t.id = l.template_id WHERE t.branch_id=$1 ORDER BY l.sort, t.sort, t.id`, branchID)
	if err != nil {
		return err
	}
	type link struct {
		tid  int64
		sort int
	}
	bound := map[int64][]link{}
	for rows.Next() {
		var iid int64
		var l link
		if err := rows.Scan(&iid, &l.tid, &l.sort); err != nil {
			rows.Close()
			return err
		}
		bound[iid] = append(bound[iid], l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, it := range items {
		for _, l := range bound[it.ID] {
			t := byID[l.tid]
			if t == nil {
				continue
			}
			it.TemplateIDs = append(it.TemplateIDs, t.ID)
			if t.Priced {
				continue // an option group of the item (syncItemTemplates)
			}
			// by the link's own sort, as the priced ones are placed
			// (syncItemTemplates): a gap left by one taken off does not
			// put a free one before a priced one (review 5b80f72 B11-13)
			if g := t.offer(templatePos(l.sort)); len(g.Tags) > 0 {
				it.Notes = append(it.Notes, g)
			}
		}
		if note != nil {
			it.Notes = append(it.Notes, note.offer(itemNotePos))
		}
	}
	return nil
}

// attachOverrides fills in what each item changes of its templates' choices
// (the back office's menu: the item form shows them).
func attachOverrides(ctx context.Context, q Querier, branchID int64, byID map[int64]*Item) error {
	rows, err := q.Query(ctx, `SELECT v.item_id, v.template_item_id, v.price, v.hidden FROM menu_item_option_overrides v
		JOIN menu_items i ON i.id = v.item_id WHERE i.branch_id=$1 AND NOT i.archived ORDER BY v.item_id, v.template_item_id`, branchID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var iid int64
		var v OptionOverride
		if err := rows.Scan(&iid, &v.TemplateItemID, &v.Price, &v.Hidden); err != nil {
			return err
		}
		if it := byID[iid]; it != nil {
			it.TemplateOverrides = append(it.TemplateOverrides, v)
		}
	}
	return rows.Err()
}

// templatePos is where the i-th template of an item goes among its choices:
// after the item's own option groups.
func templatePos(i int) int { return 1000 + i }

// offer is a free template as an item offers it: the live tags only.
func (t *OptionTemplate) offer(pos int) NoteGroup {
	g := NoteGroup{ID: t.ID, Name: t.Title, NameEn: t.TitleEn, Multi: t.MaxSelect != 1, MinSelect: t.MinSelect, MaxSelect: t.MaxSelect,
		Tags: []NoteTag{}, Pos: pos, TemplatePurpose: t.Purpose}
	if t.Purpose == PurposeItemNote {
		g.Free, g.MaxChars, g.Placeholder, g.MinSelect = true, t.MaxChars, t.Placeholder, 0
	}
	for _, x := range t.Items {
		if x.Active && !x.SoldOut {
			g.Tags = append(g.Tags, NoteTag{ID: x.ID, Name: x.Name, NameEn: x.NameEn, Active: true})
		}
	}
	// fewer left to choose than it asks for (some sold out): as many as are
	// left, as syncItemTemplates does for the priced ones, or the item could
	// not be ordered at all (review 5b80f72 B11-14)
	if !g.Free && g.MinSelect > len(g.Tags) {
		g.MinSelect = len(g.Tags)
	}
	return g
}

// itemNote is the item note an item offers (always there once the store's
// templates are loaded).
func (it *Item) itemNote() *NoteGroup {
	for i := range it.Notes {
		if it.Notes[i].Free {
			return &it.Notes[i]
		}
	}
	return nil
}

// pickNotes checks the tags chosen for one line of an item and returns them
// in the item's own order, and checks the words typed into the item note.
func pickNotes(it *Item, ids []int64, note string) ([]LineNoteTag, error) {
	if n := it.itemNote(); n != nil && utf8.RuneCountInString(strings.TrimSpace(note)) > n.MaxChars {
		return nil, ErrD(http.StatusUnprocessableEntity, "NOTE_TOO_LONG", "the note is too long",
			map[string]any{"item_id": it.ID, "max": n.MaxChars})
	}
	return pickTags(it.Notes, ids, map[string]any{"item_id": it.ID})
}

// pickTags checks tags chosen from these free templates and returns them in
// the templates' order, under their titles.
func pickTags(groups []NoteGroup, ids []int64, where map[string]any) ([]LineNoteTag, error) {
	out := []LineNoteTag{}
	bad := ErrD(http.StatusUnprocessableEntity, "NOTE_TAGS_INVALID", "a note tag does not belong here or is no longer offered", where)
	if len(ids) > maxLineNoteTags {
		return nil, bad
	}
	want := map[int64]bool{}
	for _, id := range ids {
		if want[id] {
			return nil, ErrValidation("duplicate note tag")
		}
		want[id] = true
	}
	found := 0
	for _, g := range groups {
		n := 0
		for _, x := range g.Tags {
			if want[x.ID] {
				n++
				found++
				out = append(out, LineNoteTag{ID: x.ID, Group: g.Name, Name: x.Name, Note: g.Free, GroupTr: g.NameTr, NameTr: x.NameTr})
			}
		}
		if (n > 1 && !g.Multi) || (g.MaxSelect > 0 && n > g.MaxSelect) || n < g.MinSelect {
			d := map[string]any{"group_id": g.ID}
			for k, v := range where {
				d[k] = v
			}
			return nil, ErrD(http.StatusUnprocessableEntity, "NOTE_TAGS_INVALID", "choose as many as the template asks", d)
		}
	}
	if found != len(want) {
		return nil, bad
	}
	return out, nil
}

// OrderNote is a note for the whole order (整单备注) as a store offers it:
// its tags, and where it is offered.
type OrderNote struct {
	NoteGroup
	Modes []string `json:"modes"`
}

// orderNotes are a store's notes for the whole order, in its order; mode
// "" gives all of them, else those offered there.
func orderNotes(ctx context.Context, q Querier, branchID int64, mode string) ([]OrderNote, error) {
	tpls, err := loadOptionTemplates(ctx, q, branchID)
	if err != nil {
		return nil, err
	}
	out := []OrderNote{}
	for i := range tpls {
		t := &tpls[i]
		if t.Purpose != PurposeOrderNote || (mode != "" && !slices.Contains(t.Modes, mode)) || len(t.Modes) == 0 {
			continue
		}
		g := t.offer(0)
		// tags only: the words go into the order's own note
		g.Free = false
		if len(g.Tags) > 0 {
			out = append(out, OrderNote{NoteGroup: g, Modes: t.Modes})
		}
	}
	return out, nil
}

// pickOrderNotes checks the tags chosen from the store's notes for the
// whole order offered in this mode, named in the customer's language too
// (lang "" for staff).
func pickOrderNotes(ctx context.Context, q Querier, b *Branch, mode, lang string, ids []int64) ([]LineNoteTag, error) {
	if len(ids) == 0 {
		return []LineNoteTag{}, nil
	}
	notes, err := orderNotes(ctx, q, b.ID, mode)
	if err != nil {
		return nil, err
	}
	m, err := localeFor(ctx, q, b, lang)
	if err != nil {
		return nil, err
	}
	groups := make([]NoteGroup, len(notes))
	for i := range notes {
		groups[i] = notes[i].NoteGroup
		if m != nil {
			m.noteGroup(&groups[i])
		}
	}
	return pickTags(groups, ids, map[string]any{"order": true})
}

// addOrderNoteTags adds picked tags of notes for the whole order to an
// order; a tag already there stays once (a table orders round after round).
func addOrderNoteTags(ctx context.Context, tx pgx.Tx, orderID int64, tags []LineNoteTag) error {
	if len(tags) == 0 {
		return nil
	}
	var raw []byte
	if err := tx.QueryRow(ctx, `SELECT note_tags FROM orders WHERE id=$1`, orderID).Scan(&raw); err != nil {
		return err
	}
	have := []LineNoteTag{}
	_ = json.Unmarshal(raw, &have)
	for _, x := range tags {
		if !slices.ContainsFunc(have, func(h LineNoteTag) bool { return h.ID == x.ID }) {
			have = append(have, x)
		}
	}
	_, err := tx.Exec(ctx, `UPDATE orders SET note_tags=$2 WHERE id=$1`, orderID, noteTagsJSON(have))
	return err
}

// ---- the store's template page ----

type OptionItemInput struct {
	ID      int64  `json:"id"` // 0 for a new one
	Code    string `json:"code"`
	Name    string `json:"name"`
	NameEn  string `json:"name_en"`
	Price   int64  `json:"price"`
	SoldOut bool   `json:"sold_out"`
	// Active left out keeps a choice offered.
	Active   *bool `json:"active"`
	ExtraMin int   `json:"extra_min"`
	Preset   bool  `json:"preset"`
}

type OptionTemplateInput struct {
	// Purpose is set when the template is made and never changes.
	Purpose     string            `json:"purpose"`
	Name        string            `json:"name"`
	Title       string            `json:"title"`
	TitleEn     string            `json:"title_en"`
	Icon        string            `json:"icon"`
	MinSelect   int               `json:"min_select"`
	MaxSelect   int               `json:"max_select"`
	AllowQty    bool              `json:"allow_qty"`
	Priced      bool              `json:"priced"`
	MaxChars    int               `json:"max_chars"`
	Placeholder string            `json:"placeholder"`
	Timed       bool              `json:"timed"`
	Items       []OptionItemInput `json:"items"`
	Sort        *int              `json:"sort"`
	// Modes: where a note for the whole order is offered (order_note only).
	Modes []string `json:"modes"`
}

// OrderNoteModes are the ways of selling a note for the whole order can be
// offered in: the customer's checkout for delivery and pickup, ordering at a
// table by its code, orders staff take, and booking a service.
var OrderNoteModes = []string{"delivery", "pickup", "dine_in", "manual", "booking"}

const maxExtraMin = 600

func (in *OptionTemplateInput) clean(purpose string) error {
	in.Purpose = purpose
	in.Name, in.Title = strings.TrimSpace(in.Name), strings.TrimSpace(in.Title)
	in.Icon, in.Placeholder, in.TitleEn = strings.TrimSpace(in.Icon), strings.TrimSpace(in.Placeholder), strings.TrimSpace(in.TitleEn)
	if in.Name == "" || utf8.RuneCountInString(in.Name) > maxTemplateNameLen {
		return ErrValidation(fmt.Sprintf("the template needs a name of at most %d characters", maxTemplateNameLen))
	}
	if in.Title == "" || utf8.RuneCountInString(in.Title) > maxTemplateTitleLen {
		return ErrValidation(fmt.Sprintf("the title customers see is 1 to %d characters", maxTemplateTitleLen))
	}
	if len(in.TitleEn) > 80 {
		return ErrValidation("the English title is at most 80 characters")
	}
	if utf8.RuneCountInString(in.Icon) > 8 {
		return ErrValidation("the icon is at most 8 characters")
	}
	note := purpose == PurposeItemNote
	orderNote := purpose == PurposeOrderNote
	if orderNote {
		// T2: a note for the whole order is free tags, never required
		if in.Priced || in.MinSelect != 0 {
			return ErrValidation("a note for the whole order is never required and its tags are free")
		}
		modes := []string{}
		for _, m := range in.Modes {
			if !slices.Contains(OrderNoteModes, m) {
				return ErrValidation("unknown way of selling: " + m)
			}
			if !slices.Contains(modes, m) {
				modes = append(modes, m)
			}
		}
		in.Modes = modes
	} else {
		in.Modes = nil
	}
	// minutes are for choices of a size or of extras (services)
	if in.Timed && purpose != PurposeSpec && purpose != PurposeAddon {
		in.Timed = false
	}
	if note {
		// the item note is never required and never costs (T6)
		if in.MinSelect != 0 || in.Priced {
			return ErrValidation("the item note is never required and its tags are free")
		}
		in.AllowQty = false
		if in.MaxChars < 1 || in.MaxChars > 200 {
			return ErrValidation("a note is 1 to 200 characters")
		}
		if utf8.RuneCountInString(in.Placeholder) > maxPlaceholderLen {
			return ErrValidation(fmt.Sprintf("the hint is at most %d characters", maxPlaceholderLen))
		}
	} else {
		in.MaxChars, in.Placeholder = 50, ""
	}
	if !in.Priced {
		in.AllowQty = false
	}
	items := in.Items[:0]
	codes, names := map[string]bool{}, map[string]bool{}
	active, presets := 0, 0
	for _, x := range in.Items {
		x.Code = strings.ToUpper(strings.TrimSpace(x.Code))
		x.Name, x.NameEn = strings.TrimSpace(x.Name), strings.TrimSpace(x.NameEn)
		if x.Name == "" {
			continue
		}
		if utf8.RuneCountInString(x.Name) > maxTemplateItemLen || len(x.NameEn) > 80 {
			return ErrValidation(fmt.Sprintf("a choice is at most %d characters", maxTemplateItemLen))
		}
		if utf8.RuneCountInString(x.Code) > 12 || strings.ContainsAny(x.Code, " \t") {
			return ErrValidation("a code is at most 12 characters without spaces")
		}
		if x.Price < 0 || x.Price > 100000000 {
			return ErrValidation("a price must not be negative")
		}
		if !in.Priced && x.Price != 0 {
			return ErrD(http.StatusUnprocessableEntity, "TEMPLATE_FREE", "the choices of a template that costs nothing are free", nil)
		}
		if x.Code != "" && codes[x.Code] {
			return ErrD(http.StatusUnprocessableEntity, "TEMPLATE_CODE_TWICE", "two choices have the same code", map[string]any{"code": x.Code})
		}
		if names[x.Name] {
			return ErrD(http.StatusUnprocessableEntity, "TEMPLATE_CHOICE_TWICE", "two choices have the same name", map[string]any{"name": x.Name})
		}
		if x.ExtraMin < 0 || x.ExtraMin > maxExtraMin {
			return ErrValidation(fmt.Sprintf("a choice adds 0 to %d minutes", maxExtraMin))
		}
		if !in.Timed {
			x.ExtraMin = 0
		}
		codes[x.Code], names[x.Name] = x.Code != "", true
		on := x.Active == nil || *x.Active
		if on {
			active++
		}
		// only a choice of a priced template (an option group of the item)
		// can be picked to start with, and only an offered one
		if !in.Priced || !on || x.SoldOut {
			x.Preset = false
		}
		if x.Preset {
			presets++
		}
		items = append(items, x)
	}
	in.Items = items
	limit := maxTemplateItems
	if note {
		limit = maxItemNoteTags
	}
	if (!note && len(in.Items) == 0) || len(in.Items) > limit {
		return ErrValidation(fmt.Sprintf("a template has 1 to %d choices", limit))
	}
	if in.MinSelect < 0 || in.MaxSelect < 0 || in.MinSelect > active || (in.MaxSelect > 0 && in.MaxSelect < max(in.MinSelect, 1)) ||
		in.MaxSelect > len(in.Items) {
		return ErrValidation("choose how many customers pick: at least, at most")
	}
	if in.MaxSelect > 0 && presets > in.MaxSelect {
		return ErrD(http.StatusUnprocessableEntity, "TEMPLATE_PRESETS", "more choices are picked to start with than customers may pick",
			map[string]any{"max": in.MaxSelect})
	}
	return nil
}

// newPurposes are the starting points a store makes templates from; the item
// note comes with the store.
var newPurposes = []string{PurposeSpec, PurposeAddon, PurposeFlavor, PurposeOrderNote}

// SaveOptionTemplate creates (id 0) or updates a template. Choices keep their
// ids when the input names them, so carts and translations stay good; those
// left out are deleted. Every item using it follows at once; orders keep
// what they were placed with (T4).
func (a *App) SaveOptionTemplate(ctx context.Context, branchID, id int64, in OptionTemplateInput) (int64, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		id, err = saveOptionTemplate(ctx, tx, branchID, id, in)
		return err
	})
	return id, err
}

func saveOptionTemplate(ctx context.Context, tx pgx.Tx, branchID, id int64, in OptionTemplateInput) (int64, error) {
	purpose := in.Purpose
	if id != 0 {
		var hq bool
		if err := tx.QueryRow(ctx, `SELECT purpose, hq_template_id IS NOT NULL FROM option_templates WHERE id=$1 AND branch_id=$2`,
			id, branchID).Scan(&purpose, &hq); isNoRows(err) {
			return 0, ErrNotFound
		} else if err != nil {
			return 0, err
		}
		if hq {
			return id, soldOutOnCopy(ctx, tx, branchID, id, in.Items)
		}
	} else if !slices.Contains(newPurposes, purpose) {
		return 0, ErrValidation("a template is to choose a spec, add something, choose a flavour or note the whole order")
	}
	if err := in.clean(purpose); err != nil {
		return 0, err
	}
	err := func() error {
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM option_templates WHERE branch_id=$1 AND name=$2 AND id<>$3)`,
			branchID, in.Name, id).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return Err(http.StatusConflict, "TEMPLATE_NAME_TAKEN", "another template already has this name")
		}
		if id == 0 {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM option_templates WHERE branch_id=$1 AND purpose <> 'item_note'
				AND hq_template_id IS NULL`, branchID).Scan(&n); err != nil {
				return err
			}
			if n >= maxOptionTemplates {
				return ErrValidation(fmt.Sprintf("a store has at most %d templates", maxOptionTemplates))
			}
			sort := n
			if in.Sort != nil {
				sort = *in.Sort
			}
			if err := tx.QueryRow(ctx, `INSERT INTO option_templates (branch_id, purpose, name, title, icon, min_select, max_select,
				allow_qty, priced, free_text, max_chars, placeholder, sort, title_en, timed)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$2 = 'order_note',$10,$11,$12,$13,$14) RETURNING id`, branchID, purpose, in.Name, in.Title, in.Icon,
				in.MinSelect, in.MaxSelect, in.AllowQty, in.Priced, in.MaxChars, in.Placeholder, sort, in.TitleEn, in.Timed).Scan(&id); err != nil {
				return err
			}
		} else {
			// the prices go to 0 before a template stops costing anything
			if !in.Priced {
				if _, err := tx.Exec(ctx, `UPDATE option_template_items SET price=0 WHERE template_id=$1 AND price<>0`, id); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE option_templates SET name=$3, title=$4, icon=$5, min_select=$6, max_select=$7,
				allow_qty=$8, priced=$9, max_chars=$10, placeholder=$11, sort=coalesce($12, sort), title_en=$13, timed=$14, updated_at=now()
				WHERE id=$1 AND branch_id=$2`, id, branchID, in.Name, in.Title, in.Icon, in.MinSelect, in.MaxSelect, in.AllowQty,
				in.Priced, in.MaxChars, in.Placeholder, in.Sort, in.TitleEn, in.Timed); err != nil {
				return err
			}
		}
		if purpose == PurposeOrderNote {
			if _, err := tx.Exec(ctx, `DELETE FROM option_template_modes WHERE template_id=$1`, id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO option_template_modes (template_id, mode) SELECT $1, unnest($2::text[])`,
				id, in.Modes); err != nil {
				return err
			}
		}
		if err := saveTemplateItems(ctx, tx, id, in.Items); err != nil {
			return err
		}
		if err := syncTemplateUsers(ctx, tx, id); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	}()
	return id, err
}

// soldOutOnCopy is all a store changes of its copy of a head office
// template: which choices are sold out (by the choice's id), every good using
// it following at once.
func soldOutOnCopy(ctx context.Context, tx pgx.Tx, branchID, id int64, items []OptionItemInput) error {
	for _, x := range items {
		if x.ID == 0 {
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE option_template_items SET sold_out=$3, preset = preset AND NOT $3 WHERE id=$1 AND template_id=$2`,
			x.ID, id, x.SoldOut); err != nil {
			return err
		}
	}
	if err := syncTemplateUsers(ctx, tx, id); err != nil {
		return err
	}
	return branchChanged(ctx, tx, branchID)
}

func saveTemplateItems(ctx context.Context, tx pgx.Tx, tplID int64, items []OptionItemInput) error {
	own, err := idSet(ctx, tx, `SELECT id FROM option_template_items WHERE template_id=$1`, tplID)
	if err != nil {
		return err
	}
	keep := []int64{}
	for i, x := range items {
		active := x.Active == nil || *x.Active
		xid := x.ID
		if own[xid] && !slices.Contains(keep, xid) {
			if _, err := tx.Exec(ctx, `UPDATE option_template_items SET code=$2, name=$3, name_en=$4, price=$5, sold_out=$6,
				active=$7, sort=$8, extra_min=$9, preset=$10 WHERE id=$1`, xid, x.Code, x.Name, x.NameEn, x.Price, x.SoldOut, active, i,
				x.ExtraMin, x.Preset); err != nil {
				return err
			}
		} else if err := tx.QueryRow(ctx, `INSERT INTO option_template_items (template_id, code, name, name_en, price, sold_out, active, sort,
			extra_min, preset) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`, tplID, x.Code, x.Name, x.NameEn, x.Price, x.SoldOut,
			active, i, x.ExtraMin, x.Preset).Scan(&xid); err != nil {
			return err
		}
		keep = append(keep, xid)
	}
	_, err = tx.Exec(ctx, `DELETE FROM option_template_items WHERE template_id=$1 AND NOT id = ANY($2)`, tplID, keep)
	return err
}

func idSet(ctx context.Context, q Querier, sql string, args ...any) (map[int64]bool, error) {
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

var errItemNoteStays = Err(http.StatusConflict, "ITEM_NOTE_STAYS", "every item has the item note: it can be changed, not removed")

// DeleteOptionTemplate removes a template; the items stop offering it.
// Orders keep what they were placed with. The item note stays.
func (a *App) DeleteOptionTemplate(ctx context.Context, branchID, id int64) error {
	var purpose string
	var hq bool
	if err := a.DB.QueryRow(ctx, `SELECT purpose, hq_template_id IS NOT NULL FROM option_templates WHERE id=$1 AND branch_id=$2`,
		id, branchID).Scan(&purpose, &hq); isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if purpose == PurposeItemNote {
		return errItemNoteStays
	}
	if hq {
		return errHQTemplate
	}
	// the items' option groups made from it go with it (ON DELETE CASCADE)
	if _, err := a.DB.Exec(ctx, `DELETE FROM option_templates WHERE id=$1 AND branch_id=$2`, id, branchID); err != nil {
		return err
	}
	return branchChanged(ctx, a.DB, branchID)
}

// ReorderOptionTemplates sets the order of the template list.
func (a *App) ReorderOptionTemplates(ctx context.Context, branchID int64, ids []int64) error {
	// a store has at most maxOptionTemplates of its own, as many copies of
	// the head office's and the item note (review R12)
	if len(ids) > 2*maxOptionTemplates+1 {
		return ErrValidation(fmt.Sprintf("a store has at most %d templates", maxOptionTemplates))
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		for i, id := range ids {
			if _, err := tx.Exec(ctx, `UPDATE option_templates SET sort=$3 WHERE id=$1 AND branch_id=$2 AND purpose <> 'item_note'`,
				id, branchID, i); err != nil {
				return err
			}
		}
		return nil
	})
}

// SetOptionTemplateItems makes exactly these items use the template (the
// "apply to items" dialog). An item already using ten other templates is
// refused. The item note is on every item and cannot be set.
func (a *App) SetOptionTemplateItems(ctx context.Context, branchID, tplID int64, itemIDs []int64) error {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var purpose string
		var hq bool
		if err := tx.QueryRow(ctx, `SELECT purpose, hq_template_id IS NOT NULL FROM option_templates WHERE id=$1 AND branch_id=$2`,
			tplID, branchID).Scan(&purpose, &hq); isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if purpose == PurposeItemNote {
			return errItemNoteStays
		}
		if hq {
			return errHQTemplate
		}
		// a note for the whole order goes with ways of ordering, not items
		if purpose == PurposeOrderNote {
			return ErrValidation("a note for the whole order is offered by way of ordering, not on items")
		}
		if itemIDs == nil {
			itemIDs = []int64{}
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM menu_items WHERE id = ANY($1) AND branch_id=$2 AND NOT archived`,
			itemIDs, branchID).Scan(&n); err != nil {
			return err
		}
		if n != len(itemIDs) {
			return ErrValidation("an item was not found")
		}
		// a good of the head office takes the head office's templates only,
		// as its own form says (storeItemFree): a store's priced template on
		// it would change its choices and prices until the next hand-down
		// (review 5b80f72 B11-6)
		var hqName *string
		if err := tx.QueryRow(ctx, `SELECT (SELECT name FROM menu_items WHERE id = ANY($1) AND branch_id=$2 AND hq_item_id IS NOT NULL
			ORDER BY id LIMIT 1)`, itemIDs, branchID).Scan(&hqName); err != nil {
			return err
		}
		if hqName != nil {
			return errHQItem(*hqName)
		}
		var gone []int64
		rows, err := tx.Query(ctx, `DELETE FROM menu_item_option_templates WHERE template_id=$1 AND NOT item_id = ANY($2) RETURNING item_id`,
			tplID, itemIDs)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			gone = append(gone, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil { // (review 5b80f72 B11-22)
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO menu_item_option_templates (item_id, template_id, sort)
			SELECT i, $1, (SELECT count(*) FROM menu_item_option_templates b WHERE b.item_id = i)
			FROM unnest($2::bigint[]) AS u(i) ON CONFLICT DO NOTHING`, tplID, itemIDs); err != nil {
			return err
		}
		var full []string
		rows, err = tx.Query(ctx, `SELECT i.name FROM menu_items i WHERE i.id = ANY($1)
			AND (SELECT count(*) FROM menu_item_option_templates b WHERE b.item_id = i.id) > $2 ORDER BY i.sort, i.id`,
			itemIDs, maxItemOptionTemplates)
		if err != nil {
			return err
		}
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				rows.Close()
				return err
			}
			full = append(full, s)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		if len(full) > 0 {
			return ErrD(http.StatusUnprocessableEntity, "ITEM_TEMPLATES_FULL",
				fmt.Sprintf("an item uses at most %d templates", maxItemOptionTemplates), map[string]any{"names": full})
		}
		for _, id := range append(gone, itemIDs...) {
			if err := syncItemTemplates(ctx, tx, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return branchChanged(ctx, a.DB, branchID)
}

// setItemTemplates replaces the templates of one item (the item form), in
// the order given.
func setItemTemplates(ctx context.Context, tx pgx.Tx, branchID, itemID int64, ids []int64) error {
	clean := []int64{}
	for _, id := range ids {
		if !slices.Contains(clean, id) {
			clean = append(clean, id)
		}
	}
	if len(clean) > maxItemOptionTemplates {
		return ErrValidation(fmt.Sprintf("an item uses at most %d templates", maxItemOptionTemplates))
	}
	var n, hq int
	if err := tx.QueryRow(ctx, `SELECT count(*), count(hq_template_id) FROM option_templates WHERE id = ANY($1) AND branch_id=$2
		AND purpose IN ('spec','addon','flavor')`, clean, branchID).Scan(&n, &hq); err != nil {
		return err
	}
	if n != len(clean) {
		return ErrValidation("template not found")
	}
	// the head office's templates are on its goods only
	if hq > 0 {
		return errHQTemplate
	}
	if _, err := tx.Exec(ctx, `DELETE FROM menu_item_option_templates WHERE item_id=$1`, itemID); err != nil {
		return err
	}
	for i, id := range clean {
		if _, err := tx.Exec(ctx, `INSERT INTO menu_item_option_templates (item_id, template_id, sort) VALUES ($1,$2,$3)`,
			itemID, id, i); err != nil {
			return err
		}
	}
	return nil
}

// OptionOverride is what one item changes of a choice of a priced template
// it uses (T3): Price set is its own price, kept when the template's price
// changes; Hidden leaves the choice off this item.
type OptionOverride struct {
	TemplateItemID int64  `json:"template_item_id"`
	Price          *int64 `json:"price"`
	Hidden         bool   `json:"hidden"`
}

// setItemOverrides replaces what an item changes of its templates' choices.
// Only choices of priced templates the item uses count; a template must keep
// as many choices on the item as customers have to pick.
func setItemOverrides(ctx context.Context, tx pgx.Tx, itemID int64, list []OptionOverride) error {
	if _, err := tx.Exec(ctx, `DELETE FROM menu_item_option_overrides WHERE item_id=$1`, itemID); err != nil {
		return err
	}
	seen := map[int64]bool{}
	for _, v := range list {
		if v.Price == nil && !v.Hidden {
			continue
		}
		if seen[v.TemplateItemID] {
			return ErrValidation("a choice is changed twice")
		}
		seen[v.TemplateItemID] = true
		if v.Price != nil && (*v.Price < 0 || *v.Price > 100000000) {
			return ErrValidation("a price must not be negative")
		}
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM option_template_items x JOIN option_templates t ON t.id = x.template_id
			JOIN menu_item_option_templates l ON l.template_id = t.id AND l.item_id=$1 WHERE x.id=$2 AND t.priced)`,
			itemID, v.TemplateItemID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrValidation("the choice is not one of this item's priced templates")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO menu_item_option_overrides (item_id, template_item_id, price, hidden) VALUES ($1,$2,$3,$4)`,
			itemID, v.TemplateItemID, v.Price, v.Hidden); err != nil {
			return err
		}
	}
	var short string
	err := tx.QueryRow(ctx, `SELECT t.title FROM menu_item_option_templates l JOIN option_templates t ON t.id = l.template_id
		WHERE l.item_id=$1 AND t.priced AND t.min_select > (SELECT count(*) FROM option_template_items x WHERE x.template_id=t.id AND x.active
			AND NOT EXISTS (SELECT 1 FROM menu_item_option_overrides v WHERE v.item_id=$1 AND v.template_item_id=x.id AND v.hidden))
		LIMIT 1`, itemID).Scan(&short)
	if err == nil {
		return ErrD(http.StatusUnprocessableEntity, "TEMPLATE_TOO_FEW", "customers must pick more choices than this item keeps",
			map[string]any{"title": short})
	}
	if !isNoRows(err) {
		return err
	}
	return nil
}

// syncTemplateUsers brings every item using a template in step with it.
func syncTemplateUsers(ctx context.Context, tx pgx.Tx, tplID int64) error {
	rows, err := tx.Query(ctx, `SELECT item_id FROM menu_item_option_templates WHERE template_id=$1`, tplID)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if err := syncItemTemplates(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

// syncItemTemplates makes an item's template groups match its priced
// templates: one group per template, after the item's own groups, with an
// option per offered choice. Existing groups and options are updated in place
// so their ids stay (carts, translations). What the item changes of a choice
// (menu_item_option_overrides, T3) wins: its own price, or the choice left
// off this item.
func syncItemTemplates(ctx context.Context, tx pgx.Tx, itemID int64) error {
	if _, err := tx.Exec(ctx, `DELETE FROM option_groups g WHERE g.item_id=$1 AND g.template_id IS NOT NULL
		AND NOT EXISTS (SELECT 1 FROM menu_item_option_templates l JOIN option_templates t ON t.id = l.template_id
			WHERE l.item_id=$1 AND l.template_id=g.template_id AND t.priced)`, itemID); err != nil {
		return err
	}
	type tpl struct {
		id, gid   int64
		title, en string
		min, max  int
		n, sort   int
	}
	rows, err := tx.Query(ctx, `SELECT t.id, t.title, t.title_en, t.min_select, t.max_select, l.sort,
		(SELECT count(*) FROM option_template_items x WHERE x.template_id=t.id AND x.active AND NOT EXISTS
			(SELECT 1 FROM menu_item_option_overrides v WHERE v.item_id=$1 AND v.template_item_id=x.id AND v.hidden)),
		COALESCE((SELECT g.id FROM option_groups g WHERE g.item_id=$1 AND g.template_id=t.id), 0)
		FROM menu_item_option_templates l JOIN option_templates t ON t.id = l.template_id
		WHERE l.item_id=$1 AND t.priced ORDER BY l.sort, t.id`, itemID)
	if err != nil {
		return err
	}
	var list []tpl
	for rows.Next() {
		var t tpl
		if err := rows.Scan(&t.id, &t.title, &t.en, &t.min, &t.max, &t.sort, &t.n, &t.gid); err != nil {
			rows.Close()
			return err
		}
		list = append(list, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, t := range list {
		// nothing left to offer on this item: no group
		if t.n == 0 {
			if _, err := tx.Exec(ctx, `DELETE FROM option_groups WHERE item_id=$1 AND template_id=$2`, itemID, t.id); err != nil {
				return err
			}
			continue
		}
		hi := t.max
		if hi == 0 || hi > t.n {
			hi = t.n
		}
		hi = max(hi, 1)
		lo := min(t.min, hi)
		if t.gid == 0 {
			if err := tx.QueryRow(ctx, `INSERT INTO option_groups (item_id, name, name_en, min_select, max_select, sort, template_id)
				VALUES ($1,$2,$7,$3,$4,$5,$6) RETURNING id`, itemID, t.title, lo, hi, templatePos(t.sort), t.id, t.en).Scan(&t.gid); err != nil {
				return err
			}
		} else if _, err := tx.Exec(ctx, `UPDATE option_groups SET name=$2, min_select=$3, max_select=$4, sort=$5, name_en=$6 WHERE id=$1`,
			t.gid, t.title, lo, hi, templatePos(t.sort), t.en); err != nil {
			return err
		}
		// the item's own price of a choice, when it has one (T3)
		if _, err := tx.Exec(ctx, `UPDATE options o SET name=x.name, name_en=x.name_en, code=x.code,
			price_delta=COALESCE(v.price, x.price), price_custom=(v.price IS NOT NULL),
			sold_out=x.sold_out, sort=x.sort, extra_min=x.extra_min, preset=x.preset
			FROM option_template_items x LEFT JOIN menu_item_option_overrides v ON v.item_id=$2 AND v.template_item_id=x.id
			WHERE o.group_id=$1 AND o.template_item_id=x.id`, t.gid, itemID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO options (group_id, name, name_en, price_delta, sold_out, sort, code, template_item_id,
			extra_min, preset, price_custom)
			SELECT $1, x.name, x.name_en, COALESCE(v.price, x.price), x.sold_out, x.sort, x.code, x.id, x.extra_min, x.preset, v.price IS NOT NULL
			FROM option_template_items x LEFT JOIN menu_item_option_overrides v ON v.item_id=$3 AND v.template_item_id=x.id
			WHERE x.template_id=$2 AND x.active AND NOT COALESCE(v.hidden, false)
				AND NOT EXISTS (SELECT 1 FROM options o WHERE o.group_id=$1 AND o.template_item_id=x.id)`,
			t.gid, t.id, itemID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM options WHERE group_id=$1 AND (template_item_id IS NULL
			OR template_item_id NOT IN (SELECT x.id FROM option_template_items x WHERE x.template_id=$2 AND x.active AND NOT EXISTS
				(SELECT 1 FROM menu_item_option_overrides v WHERE v.item_id=$3 AND v.template_item_id=x.id AND v.hidden)))`,
			t.gid, t.id, itemID); err != nil {
			return err
		}
	}
	return nil
}

// ---- ready-made templates ----

type starterText struct{ Zh, En string }

type starterTemplate struct {
	Key     string
	Icon    string
	Purpose string
	Title   starterText
	// Name is the store's own name when it is not the title (two "加料").
	Name   starterText
	Multi  bool
	Priced bool
	// Timed: the choices add minutes (Mins), for services.
	Timed  bool
	Items  []starterText
	Prices []int64 // in minor units, with Priced
	Mins   []int
	// Preset is the choice picked to start with, counted from 1; 0 none.
	Preset int
	// Modes: where a note for the whole order is offered.
	Modes []string
}

// StarterTemplates are offered to a store with an "add common templates"
// button and by industry (docs/OPTION_TEMPLATE_DESIGN.md §4.6); they are
// added in the menu's language and can be changed after.
var StarterTemplates = []starterTemplate{
	// 奶茶咖啡
	{Key: "cup_size", Icon: "🥤", Purpose: PurposeSpec, Title: starterText{"杯型", "Cup size"}, Priced: true,
		Items: []starterText{{"中杯", "Medium"}, {"大杯", "Large"}}, Prices: []int64{0, 2000}, Preset: 1},
	{Key: "sweetness", Icon: "🧋", Purpose: PurposeFlavor, Title: starterText{"甜度", "Sweetness"}, Items: []starterText{
		{"正常糖", "Normal sugar"}, {"少糖", "Less sugar"}, {"半糖", "Half sugar"}, {"微糖", "Light sugar"}, {"无糖", "No sugar"}}},
	{Key: "ice", Icon: "🧊", Purpose: PurposeFlavor, Title: starterText{"冰量", "Ice"}, Items: []starterText{
		{"正常冰", "Normal ice"}, {"少冰", "Less ice"}, {"去冰", "No ice"}, {"常温", "Room temperature"}, {"热", "Hot"}}},
	{Key: "toppings", Icon: "🧋", Purpose: PurposeAddon, Title: starterText{"加料", "Toppings"}, Multi: true, Priced: true,
		Items: []starterText{{"珍珠", "Pearls"}, {"椰果", "Coconut jelly"}, {"布丁", "Pudding"}}, Prices: []int64{1500, 1500, 2000}},
	{Key: "no_straw", Icon: "📝", Purpose: PurposeOrderNote, Title: starterText{"备注", "Notes"}, Name: starterText{"整单备注", "Order notes"},
		Multi: true, Items: []starterText{{"不要吸管", "No straw"}, {"不要袋子", "No bag"}}, Modes: []string{"delivery", "pickup", "dine_in", "manual"}},
	// 面馆、快餐
	{Key: "portion", Icon: "🍜", Purpose: PurposeSpec, Title: starterText{"份量", "Portion"}, Priced: true,
		Items: []starterText{{"标准", "Regular"}, {"大份", "Large"}}, Prices: []int64{0, 1000}, Preset: 1},
	{Key: "spice", Icon: "🌶️", Purpose: PurposeFlavor, Title: starterText{"辣度", "Spiciness"}, Items: []starterText{
		{"不辣", "Not spicy"}, {"微辣", "Mild"}, {"中辣", "Medium spicy"}, {"特辣", "Extra spicy"}}},
	{Key: "method", Icon: "🍳", Purpose: PurposeFlavor, Title: starterText{"做法", "How it is made"}, Items: []starterText{
		{"汤面", "In soup"}, {"干拌", "Dry tossed"}, {"炒", "Stir-fried"}}},
	{Key: "noodle_extras", Icon: "🥚", Purpose: PurposeAddon, Title: starterText{"加料", "Extras"}, Name: starterText{"面加料", "Noodle extras"},
		Multi: true, Priced: true, Items: []starterText{{"加蛋", "Egg"}, {"加肉", "More meat"}, {"加面", "More noodles"}},
		Prices: []int64{1000, 2500, 1000}},
	{Key: "cutlery", Icon: "🥢", Purpose: PurposeOrderNote, Title: starterText{"餐具", "Cutlery"},
		Items: []starterText{{"不要餐具", "No cutlery"}, {"1 份", "1 set"}, {"2 份", "2 sets"}, {"3 份以上", "3 sets or more"}},
		Modes: []string{"delivery", "pickup", "manual"}},
	{Key: "leave_out", Icon: "🥢", Purpose: PurposeFlavor, Title: starterText{"忌口", "Leave out"}, Multi: true, Items: []starterText{
		{"少油", "Less oil"}, {"少盐", "Less salt"}, {"不要葱", "No scallion"}, {"不要姜", "No ginger"}, {"不要蒜", "No garlic"},
		{"不要香菜", "No coriander"}}},
	{Key: "texture", Icon: "🍜", Purpose: PurposeFlavor, Title: starterText{"软硬", "Texture"}, Items: []starterText{
		{"正常", "Regular"}, {"软一点", "Softer"}, {"硬一点", "Firmer"}}},
	{Key: "strength", Icon: "☕", Purpose: PurposeFlavor, Title: starterText{"浓度", "Strength"}, Items: []starterText{
		{"正常", "Regular"}, {"浓一点", "Stronger"}, {"淡一点", "Lighter"}}},
	// 按摩足疗
	{Key: "duration", Icon: "⏱️", Purpose: PurposeSpec, Title: starterText{"时长", "Duration"}, Priced: true, Timed: true,
		Items:  []starterText{{"60 分钟", "60 min"}, {"90 分钟", "90 min"}, {"120 分钟", "120 min"}},
		Prices: []int64{0, 30000, 60000}, Mins: []int{0, 30, 60}, Preset: 1},
	{Key: "pressure", Icon: "💪", Purpose: PurposeFlavor, Title: starterText{"力度", "Pressure"}, Items: []starterText{
		{"轻", "Light"}, {"适中", "Medium"}, {"重", "Firm"}}},
	{Key: "focus", Icon: "🎯", Purpose: PurposeFlavor, Title: starterText{"重点部位", "Focus areas"}, Multi: true, Items: []starterText{
		{"肩颈", "Neck and shoulders"}, {"腰背", "Back"}, {"腿脚", "Legs and feet"}, {"头部", "Head"}}},
	{Key: "massage_extras", Icon: "✨", Purpose: PurposeAddon, Title: starterText{"加项", "Add-ons"}, Name: starterText{"按摩加项", "Massage add-ons"},
		Multi: true, Priced: true, Timed: true, Items: []starterText{{"热石", "Hot stones"}, {"刮痧", "Gua sha"}, {"拔罐", "Cupping"}},
		Prices: []int64{20000, 15000, 15000}, Mins: []int{15, 15, 15}},
	{Key: "visit_note", Icon: "📝", Purpose: PurposeOrderNote, Title: starterText{"到店备注", "Visit notes"}, Multi: true,
		Items: []starterText{{"第一次来", "First visit"}, {"不想聊天", "Quiet, please"}, {"需要停车位", "Need parking"}},
		Modes: []string{"booking", "manual"}},
	// 美发
	{Key: "shampoo", Icon: "🧴", Purpose: PurposeFlavor, Title: starterText{"洗发水", "Shampoo"}, Items: []starterText{
		{"店里推荐", "House choice"}, {"去屑", "Anti-dandruff"}, {"滋润", "Moisturising"}, {"控油", "Oil control"}}},
	{Key: "hair_extras", Icon: "✨", Purpose: PurposeAddon, Title: starterText{"加项", "Add-ons"}, Name: starterText{"美发加项", "Hair add-ons"},
		Multi: true, Priced: true, Timed: true, Items: []starterText{{"护理", "Treatment"}, {"造型", "Styling"}},
		Prices: []int64{20000, 15000}, Mins: []int{30, 20}},
	// 美甲
	{Key: "nail_length", Icon: "💅", Purpose: PurposeSpec, Title: starterText{"款式长度", "Length"}, Priced: true,
		Items: []starterText{{"短", "Short"}, {"中", "Medium"}, {"长", "Long"}}, Prices: []int64{0, 10000, 20000}, Preset: 1},
	{Key: "nail_extras", Icon: "✨", Purpose: PurposeAddon, Title: starterText{"附加项目", "Extras"}, Name: starterText{"美甲附加项目", "Nail extras"},
		Multi: true, Priced: true, Timed: true, Items: []starterText{{"卸甲", "Removal"}, {"延长", "Extensions"}},
		Prices: []int64{10000, 30000}, Mins: []int{15, 30}},
	// 宠物美容
	{Key: "pet_size", Icon: "🐕", Purpose: PurposeSpec, Title: starterText{"体型", "Pet size"}, Priced: true, Timed: true,
		Items: []starterText{{"小型", "Small"}, {"中型", "Medium"}, {"大型", "Large"}}, Prices: []int64{0, 20000, 40000},
		Mins: []int{0, 30, 60}, Preset: 1},
	{Key: "pet_extras", Icon: "✨", Purpose: PurposeAddon, Title: starterText{"加项", "Add-ons"}, Name: starterText{"宠物加项", "Pet add-ons"},
		Multi: true, Priced: true, Timed: true, Items: []starterText{{"剪指甲", "Nail trim"}, {"驱虫", "Deworming"}},
		Prices: []int64{5000, 10000}, Mins: []int{10, 10}},
	// 洗车
	{Key: "car_type", Icon: "🚗", Purpose: PurposeSpec, Title: starterText{"车型", "Vehicle"}, Priced: true,
		Items: []starterText{{"轿车", "Sedan"}, {"SUV", "SUV"}, {"MPV", "MPV"}}, Prices: []int64{0, 5000, 8000}, Preset: 1},
	{Key: "car_extras", Icon: "✨", Purpose: PurposeAddon, Title: starterText{"加购服务", "Extras"}, Name: starterText{"洗车加购", "Car wash extras"},
		Multi: true, Priced: true, Timed: true, Items: []starterText{{"打蜡", "Waxing"}, {"内饰清洁", "Interior cleaning"}},
		Prices: []int64{20000, 30000}, Mins: []int{30, 45}},
	// 家政保洁、维修（上门）
	{Key: "clean_hours", Icon: "🧹", Purpose: PurposeSpec, Title: starterText{"时长", "Hours"}, Name: starterText{"保洁时长", "Cleaning hours"},
		Priced: true, Timed: true, Items: []starterText{{"2 小时", "2 hours"}, {"3 小时", "3 hours"}, {"4 小时", "4 hours"}},
		Prices: []int64{0, 35000, 68000}, Mins: []int{0, 60, 120}, Preset: 1},
	{Key: "clean_extras", Icon: "✨", Purpose: PurposeAddon, Title: starterText{"附加项目", "Extras"}, Name: starterText{"保洁附加项目", "Cleaning extras"},
		Multi: true, Priced: true, Timed: true, Items: []starterText{{"冰箱清洁", "Fridge"}, {"擦窗", "Windows"}, {"阳台", "Balcony"}},
		Prices: []int64{30000, 20000, 15000}, Mins: []int{60, 30, 30}},
	{Key: "ac_units", Icon: "❄️", Purpose: PurposeSpec, Title: starterText{"台数", "Units"}, Name: starterText{"空调台数", "Air conditioner units"},
		Priced: true, Timed: true, Items: []starterText{{"1 台", "1 unit"}, {"2 台", "2 units"}, {"3 台", "3 units"}},
		Prices: []int64{0, 100000, 200000}, Mins: []int{0, 45, 90}, Preset: 1},
	{Key: "home_note", Icon: "🏠", Purpose: PurposeOrderNote, Title: starterText{"上门备注", "Home visit notes"}, Multi: true,
		Items: []starterText{{"家里有宠物", "Pets at home"}, {"钥匙在保安处", "Key with the guard"}, {"要在物业登记", "Sign in at the front desk"}},
		Modes: []string{"booking", "manual"}},
}

// starterSet is an industry's examples (§4.6): its templates, and the title
// and common tags of the item note.
type starterSet struct {
	Key  string
	Icon string
	Name starterText
	// Types are the store types (branches.business_type) it is for.
	Types     []string
	Templates []string
	// NoteTitle is the item note's title, when the industry calls it
	// something else (给技师的话).
	NoteTitle starterText
	NoteTags  []starterText
}

var StarterSets = []starterSet{
	{Key: "tea", Icon: "🧋", Name: starterText{"奶茶咖啡", "Tea and coffee"}, Types: []string{"tea"},
		Templates: []string{"cup_size", "sweetness", "ice", "toppings", "no_straw"},
		NoteTags:  []starterText{{"杯子写名字", "Name on the cup"}, {"奶盖分开装", "Cream on the side"}, {"不要封口", "No seal"}}},
	{Key: "noodles", Icon: "🍜", Name: starterText{"面馆、快餐", "Noodles and fast food"}, Types: []string{"quick", "full"},
		Templates: []string{"portion", "spice", "method", "noodle_extras", "cutlery"},
		NoteTags:  []starterText{{"少辣", "Less spicy"}, {"不要葱", "No scallion"}, {"不要香菜", "No coriander"}, {"汤分开", "Soup on the side"}}},
	{Key: "mart", Icon: "🛒", Name: starterText{"超市", "Grocery"}, Types: []string{"mart"}},
	{Key: "massage", Icon: "💆", Name: starterText{"按摩足疗", "Massage"}, Types: []string{"massage"},
		Templates: []string{"duration", "pressure", "focus", "massage_extras", "visit_note"},
		NoteTitle: starterText{"给技师的话", "For your therapist"},
		NoteTags:  []starterText{{"不想聊天", "Quiet, please"}, {"怕痒", "Ticklish"}, {"轻一点", "Gentler"}}},
	{Key: "hair", Icon: "💇", Name: starterText{"美发", "Hair salon"}, Types: []string{"hair"},
		Templates: []string{"shampoo", "hair_extras", "visit_note"}},
	{Key: "nails", Icon: "💅", Name: starterText{"美甲", "Nails"}, Types: []string{"nails"},
		Templates: []string{"nail_length", "nail_extras"}},
	{Key: "pet", Icon: "🐕", Name: starterText{"宠物美容", "Pet grooming"}, Types: []string{"pet"},
		Templates: []string{"pet_size", "pet_extras"}},
	{Key: "carwash", Icon: "🚗", Name: starterText{"洗车", "Car wash"}, Types: []string{"car"},
		Templates: []string{"car_type", "car_extras"}},
	{Key: "cleaning", Icon: "🧹", Name: starterText{"家政保洁", "Home cleaning"}, Types: []string{"domestic"},
		Templates: []string{"clean_hours", "clean_extras", "home_note"},
		NoteTitle: starterText{"给阿姨的话", "For your cleaner"},
		NoteTags:  []starterText{{"重点打扫厨房", "Kitchen first"}, {"木地板请用干拖", "Dry mop on wood floors"}, {"书桌不用动", "Leave the desk as it is"}}},
	{Key: "repair", Icon: "🔧", Name: starterText{"维修安装", "Repairs"}, Types: []string{"repair"},
		Templates: []string{"ac_units", "home_note"},
		NoteTitle: starterText{"给师傅的话", "For your technician"},
		NoteTags:  []starterText{{"设备型号见照片", "Model in the photo"}, {"需要带梯子", "Bring a ladder"}, {"先发消息再上门", "Message before coming"}}},
}

// starterSetOf is the industry examples for a store type, if any.
func starterSetOf(businessType string) *starterSet {
	for i := range StarterSets {
		if slices.Contains(StarterSets[i].Types, businessType) {
			return &StarterSets[i]
		}
	}
	return nil
}

// StarterTemplate is a ready-made template as the dialog lists it, in the
// store's menu language.
type StarterTemplate struct {
	Key     string       `json:"key"`
	Icon    string       `json:"icon"`
	Purpose string       `json:"purpose"`
	Name    string       `json:"name"`
	Title   string       `json:"title"`
	Timed   bool         `json:"timed,omitempty"`
	Items   []OptionItem `json:"items"`
	Modes   []string     `json:"modes,omitempty"`
	// Added: the store has a template of this name already.
	Added bool `json:"added"`
}

// StarterSet is an industry's examples as the dialog lists them.
type StarterSet struct {
	Key       string   `json:"key"`
	Icon      string   `json:"icon"`
	Name      string   `json:"name"`
	Templates []string `json:"templates"`
	NoteTitle string   `json:"note_title,omitempty"`
	NoteTags  []string `json:"note_tags"`
}

// Starters is what the dialog shows: every ready-made template, the
// industries, and the store's own industry.
type Starters struct {
	Starters []StarterTemplate `json:"starters"`
	Sets     []StarterSet      `json:"sets"`
	Set      string            `json:"set"`
}

func (s starterText) in(lang string) (text, en string) {
	switch lang {
	case "zh":
		return s.Zh, s.En
	case "zh-Hant":
		if t := convertChinese(s.Zh, "zh-Hant"); t != "" {
			return t, s.En
		}
		return s.Zh, s.En
	}
	// Other menu languages get the English, which the merchant can change.
	return s.En, ""
}

func (s starterTemplate) in(lang string) (OptionTemplateInput, StarterTemplate) {
	title, en := s.Title.in(lang)
	name := title
	if s.Name.Zh != "" {
		name, _ = s.Name.in(lang)
	}
	in := OptionTemplateInput{Purpose: s.Purpose, Name: name, Title: title, TitleEn: en, Icon: s.Icon, Priced: s.Priced,
		Timed: s.Timed, Modes: s.Modes}
	if !s.Multi {
		in.MaxSelect = 1
	}
	if s.Purpose == PurposeSpec {
		in.MinSelect = 1
	}
	if s.Priced && s.Multi {
		in.AllowQty = true
	}
	view := StarterTemplate{Key: s.Key, Icon: s.Icon, Purpose: s.Purpose, Name: name, Title: title, Timed: s.Timed,
		Items: []OptionItem{}, Modes: s.Modes}
	for i, x := range s.Items {
		xn, xen := x.in(lang)
		var price int64
		if i < len(s.Prices) {
			price = s.Prices[i]
		}
		var mins int
		if i < len(s.Mins) {
			mins = s.Mins[i]
		}
		preset := s.Preset == i+1
		in.Items = append(in.Items, OptionItemInput{Name: xn, NameEn: xen, Price: price, ExtraMin: mins, Preset: preset})
		view.Items = append(view.Items, OptionItem{Name: xn, NameEn: xen, Price: price, Active: true, ExtraMin: mins, Preset: preset})
	}
	return in, view
}

func (s starterSet) in(lang string) StarterSet {
	name, _ := s.Name.in(lang)
	v := StarterSet{Key: s.Key, Icon: s.Icon, Name: name, Templates: s.Templates, NoteTags: []string{}}
	if v.Templates == nil {
		v.Templates = []string{}
	}
	if s.NoteTitle.Zh != "" {
		v.NoteTitle, _ = s.NoteTitle.in(lang)
	}
	for _, x := range s.NoteTags {
		n, _ := x.in(lang)
		v.NoteTags = append(v.NoteTags, n)
	}
	return v
}

func (a *App) menuLangOf(ctx context.Context, branchID int64) (string, error) {
	var lang string
	err := a.DB.QueryRow(ctx, `SELECT menu_lang FROM branches WHERE id=$1`, branchID).Scan(&lang)
	if isNoRows(err) {
		return "", ErrNotFound
	}
	return lang, err
}

// StarterOptionTemplates lists the ready-made templates and the industries
// for a store, its own industry first picked.
func (a *App) StarterOptionTemplates(ctx context.Context, branchID int64) (*Starters, error) {
	var lang, bt string
	err := a.DB.QueryRow(ctx, `SELECT menu_lang, business_type FROM branches WHERE id=$1`, branchID).Scan(&lang, &bt)
	if isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	have, err := loadOptionTemplates(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := &Starters{Starters: []StarterTemplate{}, Sets: []StarterSet{}}
	for _, s := range StarterTemplates {
		_, v := s.in(lang)
		v.Added = slices.ContainsFunc(have, func(t OptionTemplate) bool { return t.Name == v.Name })
		out.Starters = append(out.Starters, v)
	}
	for _, s := range StarterSets {
		out.Sets = append(out.Sets, s.in(lang))
	}
	if set := starterSetOf(bt); set != nil {
		out.Set = set.Key
	}
	return out, nil
}

// AddStarterTemplates adds the chosen ready-made templates, returning the new
// ids in that order; ones the store already has (by name) are skipped. With
// an industry, its item note's title
// and common tags come too.
func (a *App) AddStarterTemplates(ctx context.Context, branchID int64, keys []string, set string) ([]int64, error) {
	var ids []int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var err error
		ids, err = addStarters(ctx, tx, branchID, keys, set)
		return err
	})
	return ids, err
}

func addStarters(ctx context.Context, tx pgx.Tx, branchID int64, keys []string, set string) ([]int64, error) {
	var lang string
	if err := tx.QueryRow(ctx, `SELECT menu_lang FROM branches WHERE id=$1`, branchID).Scan(&lang); isNoRows(err) {
		return nil, ErrNotFound
	} else if err != nil {
		return nil, err
	}
	have, err := loadOptionTemplates(ctx, tx, branchID)
	if err != nil {
		return nil, err
	}
	// in the order asked for, so the ids line up with the keys
	ids := []int64{}
	for _, key := range keys {
		j := slices.IndexFunc(StarterTemplates, func(s starterTemplate) bool { return s.Key == key })
		if j < 0 {
			return nil, ErrValidation("unknown ready-made template: " + key)
		}
		in, v := StarterTemplates[j].in(lang)
		if slices.ContainsFunc(have, func(t OptionTemplate) bool { return t.Name == v.Name }) {
			continue
		}
		id, err := saveOptionTemplate(ctx, tx, branchID, 0, in)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if set == "" {
		return ids, nil
	}
	i := slices.IndexFunc(StarterSets, func(s starterSet) bool { return s.Key == set })
	if i < 0 {
		return nil, ErrValidation("unknown industry: " + set)
	}
	s := StarterSets[i]
	k := slices.IndexFunc(have, func(t OptionTemplate) bool { return t.Purpose == PurposeItemNote })
	if k < 0 || (s.NoteTitle.Zh == "" && len(s.NoteTags) == 0) {
		return ids, nil
	}
	note := have[k]
	in := OptionTemplateInput{Name: note.Name, Title: note.Title, TitleEn: note.TitleEn, Icon: note.Icon,
		MaxSelect: note.MaxSelect, MaxChars: note.MaxChars, Placeholder: note.Placeholder}
	// the industry's title replaces the one the store came with only
	if s.NoteTitle.Zh != "" && slices.Contains([]string{"备注", "備註", "Note"}, note.Title) {
		in.Title, in.TitleEn = s.NoteTitle.in(lang)
	}
	for _, x := range note.Items {
		on := x.Active
		in.Items = append(in.Items, OptionItemInput{ID: x.ID, Code: x.Code, Name: x.Name, NameEn: x.NameEn, SoldOut: x.SoldOut, Active: &on})
	}
	for _, x := range s.NoteTags {
		n, en := x.in(lang)
		if !slices.ContainsFunc(note.Items, func(o OptionItem) bool { return o.Name == n }) {
			in.Items = append(in.Items, OptionItemInput{Name: n, NameEn: en})
		}
	}
	if _, err := saveOptionTemplate(ctx, tx, branchID, note.ID, in); err != nil {
		return nil, err
	}
	return ids, nil
}

// liveNoteTags maps each item to the tags it offers now: those of its free
// templates and of the store's item note.
func liveNoteTags(ctx context.Context, q Querier, itemIDs []int64) (map[int64]map[int64]bool, error) {
	rows, err := q.Query(ctx, `SELECT l.item_id, x.id FROM menu_item_option_templates l
		JOIN option_templates t ON t.id = l.template_id AND NOT t.priced
		JOIN option_template_items x ON x.template_id = t.id
		WHERE l.item_id = ANY($1) AND x.active AND NOT x.sold_out
		UNION ALL
		SELECT i.id, x.id FROM menu_items i JOIN option_templates t ON t.branch_id = i.branch_id AND t.purpose = 'item_note'
		JOIN option_template_items x ON x.template_id = t.id
		WHERE i.id = ANY($1) AND x.active AND NOT x.sold_out`, itemIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]map[int64]bool{}
	for rows.Next() {
		var iid, xid int64
		if err := rows.Scan(&iid, &xid); err != nil {
			return nil, err
		}
		if out[iid] == nil {
			out[iid] = map[int64]bool{}
		}
		out[iid][xid] = true
	}
	return out, rows.Err()
}

// carryNotes takes an earlier line's tags into a new cart line: the tags
// still offered by id, the others as words in the note, cut to max runes.
func carryNotes(it OrderItem, live map[int64]bool, maxRunes int) ([]int64, string) {
	ids := []int64{}
	words := []string{}
	for _, x := range it.NoteTags {
		if live[x.ID] {
			ids = append(ids, x.ID)
		} else {
			words = append(words, x.Name)
		}
	}
	note := it.Note
	if len(words) > 0 {
		note = strings.TrimSpace(strings.Join(words, "，") + " " + note)
	}
	if maxRunes > 0 && utf8.RuneCountInString(note) > maxRunes {
		note = string([]rune(note)[:maxRunes])
	}
	return ids, note
}

// AdminOptionTemplateChange checks a store the platform edits the templates
// of and notes the change in the platform's audit log.
func (a *App) AdminOptionTemplateChange(ctx context.Context, actor AdminActor, branchID, tplID int64, action string) error {
	if err := a.liveBranch(ctx, branchID); err != nil {
		return err
	}
	if action == "" {
		return nil
	}
	return adminAudit(ctx, a.DB, actor, action, "option_template", tplID, map[string]any{"branch_id": branchID})
}
