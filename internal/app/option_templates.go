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
}

type OptionTemplate struct {
	ID          int64        `json:"id"`
	Purpose     string       `json:"purpose"`
	Name        string       `json:"name"`
	Title       string       `json:"title"`
	TitleEn     string       `json:"title_en"`
	Icon        string       `json:"icon"`
	MinSelect   int          `json:"min_select"`
	MaxSelect   int          `json:"max_select"`
	AllowQty    bool         `json:"allow_qty"`
	Priced      bool         `json:"priced"`
	FreeText    bool         `json:"free_text"`
	MaxChars    int          `json:"max_chars"`
	Placeholder string       `json:"placeholder"`
	Sort        int          `json:"sort"`
	Items       []OptionItem `json:"items"`
	// ItemIDs are the items using it; the item note is on every item.
	ItemIDs   []int64 `json:"item_ids"`
	UpdatedAt string  `json:"updated_at"`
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
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	NameEn      string    `json:"name_en"`
	Multi       bool      `json:"multi"`
	MinSelect   int       `json:"min_select,omitempty"`
	MaxSelect   int       `json:"max_select,omitempty"`
	Tags        []NoteTag `json:"tags"`
	NameTr      string    `json:"name_tr,omitempty"`
	Free        bool      `json:"free,omitempty"`
	MaxChars    int       `json:"max_chars,omitempty"`
	Placeholder string    `json:"placeholder,omitempty"`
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
		max_chars, placeholder, sort, to_char(updated_at, 'YYYY-MM-DD"T"HH24:MI:SSOF')
		FROM option_templates WHERE branch_id=$1 ORDER BY purpose <> 'item_note', sort, id`, branchID)
	if err != nil {
		return nil, err
	}
	out := []OptionTemplate{}
	idx := map[int64]int{}
	for rows.Next() {
		t := OptionTemplate{Items: []OptionItem{}, ItemIDs: []int64{}}
		if err := rows.Scan(&t.ID, &t.Purpose, &t.Name, &t.Title, &t.TitleEn, &t.Icon, &t.MinSelect, &t.MaxSelect, &t.AllowQty, &t.Priced,
			&t.FreeText, &t.MaxChars, &t.Placeholder, &t.Sort, &t.UpdatedAt); err != nil {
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
	rows, err = q.Query(ctx, `SELECT x.template_id, x.id, x.code, x.name, x.name_en, x.price, x.sold_out, x.active
		FROM option_template_items x JOIN option_templates t ON t.id = x.template_id WHERE t.branch_id=$1 ORDER BY x.sort, x.id`, branchID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var tid int64
		var x OptionItem
		if err := rows.Scan(&tid, &x.ID, &x.Code, &x.Name, &x.NameEn, &x.Price, &x.SoldOut, &x.Active); err != nil {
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
		for i, l := range bound[it.ID] {
			t := byID[l.tid]
			if t == nil {
				continue
			}
			it.TemplateIDs = append(it.TemplateIDs, t.ID)
			if t.Priced {
				continue // an option group of the item (syncItemTemplates)
			}
			if g := t.offer(templatePos(i)); len(g.Tags) > 0 {
				it.Notes = append(it.Notes, g)
			}
		}
		if note != nil {
			it.Notes = append(it.Notes, note.offer(itemNotePos))
		}
	}
	return nil
}

// templatePos is where the i-th template of an item goes among its choices:
// after the item's own option groups.
func templatePos(i int) int { return 1000 + i }

// offer is a free template as an item offers it: the live tags only.
func (t *OptionTemplate) offer(pos int) NoteGroup {
	g := NoteGroup{ID: t.ID, Name: t.Title, NameEn: t.TitleEn, Multi: t.MaxSelect != 1, MinSelect: t.MinSelect, MaxSelect: t.MaxSelect,
		Tags: []NoteTag{}, Pos: pos}
	if t.Purpose == PurposeItemNote {
		g.Free, g.MaxChars, g.Placeholder, g.MinSelect = true, t.MaxChars, t.Placeholder, 0
	}
	for _, x := range t.Items {
		if x.Active && !x.SoldOut {
			g.Tags = append(g.Tags, NoteTag{ID: x.ID, Name: x.Name, NameEn: x.NameEn, Active: true})
		}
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
	out := []LineNoteTag{}
	bad := ErrD(http.StatusUnprocessableEntity, "NOTE_TAGS_INVALID", "a note tag does not belong to this item or is no longer offered",
		map[string]any{"item_id": it.ID})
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
	for _, g := range it.Notes {
		n := 0
		for _, x := range g.Tags {
			if want[x.ID] {
				n++
				found++
				out = append(out, LineNoteTag{ID: x.ID, Group: g.Name, Name: x.Name, Note: g.Free})
			}
		}
		if (n > 1 && !g.Multi) || (g.MaxSelect > 0 && n > g.MaxSelect) || n < g.MinSelect {
			return nil, ErrD(http.StatusUnprocessableEntity, "NOTE_TAGS_INVALID", "choose as many as the template asks",
				map[string]any{"item_id": it.ID, "group_id": g.ID})
		}
	}
	if found != len(want) {
		return nil, bad
	}
	return out, nil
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
	Active *bool `json:"active"`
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
	Items       []OptionItemInput `json:"items"`
	Sort        *int              `json:"sort"`
}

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
	active := 0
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
		codes[x.Code], names[x.Name] = x.Code != "", true
		if x.Active == nil || *x.Active {
			active++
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
	return nil
}

// newPurposes are the starting points a store makes templates from; the item
// note comes with the store, notes for the whole order come later (第二批).
var newPurposes = []string{PurposeSpec, PurposeAddon, PurposeFlavor}

// SaveOptionTemplate creates (id 0) or updates a template. Choices keep their
// ids when the input names them, so carts and translations stay good; those
// left out are deleted. Every item using it follows at once; orders keep
// what they were placed with (T4).
func (a *App) SaveOptionTemplate(ctx context.Context, branchID, id int64, in OptionTemplateInput) (int64, error) {
	purpose := in.Purpose
	if id != 0 {
		if err := a.DB.QueryRow(ctx, `SELECT purpose FROM option_templates WHERE id=$1 AND branch_id=$2`, id, branchID).Scan(&purpose); isNoRows(err) {
			return 0, ErrNotFound
		} else if err != nil {
			return 0, err
		}
	} else if !slices.Contains(newPurposes, purpose) {
		return 0, ErrValidation("a template is to choose a spec, add something or choose a flavour")
	}
	if err := in.clean(purpose); err != nil {
		return 0, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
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
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM option_templates WHERE branch_id=$1 AND purpose <> 'item_note'`,
				branchID).Scan(&n); err != nil {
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
				allow_qty, priced, free_text, max_chars, placeholder, sort, title_en)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,false,$10,$11,$12,$13) RETURNING id`, branchID, purpose, in.Name, in.Title, in.Icon,
				in.MinSelect, in.MaxSelect, in.AllowQty, in.Priced, in.MaxChars, in.Placeholder, sort, in.TitleEn).Scan(&id); err != nil {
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
				allow_qty=$8, priced=$9, max_chars=$10, placeholder=$11, sort=coalesce($12, sort), title_en=$13, updated_at=now()
				WHERE id=$1 AND branch_id=$2`, id, branchID, in.Name, in.Title, in.Icon, in.MinSelect, in.MaxSelect, in.AllowQty,
				in.Priced, in.MaxChars, in.Placeholder, in.Sort, in.TitleEn); err != nil {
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
	})
	return id, err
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
				active=$7, sort=$8 WHERE id=$1`, xid, x.Code, x.Name, x.NameEn, x.Price, x.SoldOut, active, i); err != nil {
				return err
			}
		} else if err := tx.QueryRow(ctx, `INSERT INTO option_template_items (template_id, code, name, name_en, price, sold_out, active, sort)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id`, tplID, x.Code, x.Name, x.NameEn, x.Price, x.SoldOut, active, i).Scan(&xid); err != nil {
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
	if err := a.DB.QueryRow(ctx, `SELECT purpose FROM option_templates WHERE id=$1 AND branch_id=$2`, id, branchID).Scan(&purpose); isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if purpose == PurposeItemNote {
		return errItemNoteStays
	}
	// the items' option groups made from it go with it (ON DELETE CASCADE)
	if _, err := a.DB.Exec(ctx, `DELETE FROM option_templates WHERE id=$1 AND branch_id=$2`, id, branchID); err != nil {
		return err
	}
	return branchChanged(ctx, a.DB, branchID)
}

// ReorderOptionTemplates sets the order of the template list.
func (a *App) ReorderOptionTemplates(ctx context.Context, branchID int64, ids []int64) error {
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
		if err := tx.QueryRow(ctx, `SELECT purpose FROM option_templates WHERE id=$1 AND branch_id=$2`, tplID, branchID).Scan(&purpose); isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if purpose == PurposeItemNote {
			return errItemNoteStays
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
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM option_templates WHERE id = ANY($1) AND branch_id=$2 AND purpose IN ('spec','addon','flavor')`,
		clean, branchID).Scan(&n); err != nil {
		return err
	}
	if n != len(clean) {
		return ErrValidation("template not found")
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
// so their ids stay (carts, translations).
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
		(SELECT count(*) FROM option_template_items x WHERE x.template_id=t.id AND x.active),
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
		if _, err := tx.Exec(ctx, `UPDATE options o SET name=x.name, name_en=x.name_en, code=x.code, price_delta=x.price,
			sold_out=x.sold_out, sort=x.sort
			FROM option_template_items x WHERE o.group_id=$1 AND o.template_item_id=x.id`, t.gid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO options (group_id, name, name_en, price_delta, sold_out, sort, code, template_item_id)
			SELECT $1, x.name, x.name_en, x.price, x.sold_out, x.sort, x.code, x.id FROM option_template_items x
			WHERE x.template_id=$2 AND x.active AND NOT EXISTS (SELECT 1 FROM options o WHERE o.group_id=$1 AND o.template_item_id=x.id)`,
			t.gid, t.id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM options WHERE group_id=$1 AND (template_item_id IS NULL
			OR template_item_id NOT IN (SELECT id FROM option_template_items WHERE template_id=$2 AND active))`, t.gid, t.id); err != nil {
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
	Multi   bool
	Priced  bool
	Items   []starterText
	Prices  []int64 // in minor units, with Priced
}

// StarterTemplates are offered to a store with an "add common templates"
// button; they are added in the menu's language and can be changed after.
var StarterTemplates = []starterTemplate{
	{Key: "sweetness", Icon: "🧋", Purpose: PurposeFlavor, Title: starterText{"甜度", "Sweetness"}, Items: []starterText{
		{"正常糖", "Normal sugar"}, {"少糖", "Less sugar"}, {"半糖", "Half sugar"}, {"微糖", "Light sugar"}, {"无糖", "No sugar"}}},
	{Key: "ice", Icon: "🧊", Purpose: PurposeFlavor, Title: starterText{"冰量", "Ice"}, Items: []starterText{
		{"正常冰", "Normal ice"}, {"少冰", "Less ice"}, {"去冰", "No ice"}, {"常温", "Room temperature"}, {"热", "Hot"}}},
	{Key: "spice", Icon: "🌶️", Purpose: PurposeFlavor, Title: starterText{"辣度", "Spiciness"}, Items: []starterText{
		{"不辣", "Not spicy"}, {"微辣", "Mild"}, {"中辣", "Medium spicy"}, {"特辣", "Extra spicy"}}},
	{Key: "leave_out", Icon: "🥢", Purpose: PurposeFlavor, Title: starterText{"忌口", "Leave out"}, Multi: true, Items: []starterText{
		{"少油", "Less oil"}, {"少盐", "Less salt"}, {"不要葱", "No scallion"}, {"不要姜", "No ginger"}, {"不要蒜", "No garlic"},
		{"不要香菜", "No coriander"}}},
	{Key: "texture", Icon: "🍜", Purpose: PurposeFlavor, Title: starterText{"软硬", "Texture"}, Items: []starterText{
		{"正常", "Regular"}, {"软一点", "Softer"}, {"硬一点", "Firmer"}}},
	{Key: "strength", Icon: "☕", Purpose: PurposeFlavor, Title: starterText{"浓度", "Strength"}, Items: []starterText{
		{"正常", "Regular"}, {"浓一点", "Stronger"}, {"淡一点", "Lighter"}}},
	{Key: "toppings", Icon: "🧋", Purpose: PurposeAddon, Title: starterText{"加料", "Toppings"}, Multi: true, Priced: true,
		Items: []starterText{{"珍珠", "Pearls"}, {"椰果", "Coconut jelly"}, {"布丁", "Pudding"}}, Prices: []int64{1500, 1500, 2000}},
}

// StarterTemplate is a ready-made template as the dialog lists it, in the
// store's menu language.
type StarterTemplate struct {
	Key     string       `json:"key"`
	Icon    string       `json:"icon"`
	Purpose string       `json:"purpose"`
	Name    string       `json:"name"`
	Items   []OptionItem `json:"items"`
	// Added: the store has a template of this name already.
	Added bool `json:"added"`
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
	name, en := s.Title.in(lang)
	in := OptionTemplateInput{Purpose: s.Purpose, Name: name, Title: name, TitleEn: en, Icon: s.Icon, Priced: s.Priced}
	if !s.Multi {
		in.MaxSelect = 1
	}
	if s.Priced && s.Multi {
		in.AllowQty = true
	}
	view := StarterTemplate{Key: s.Key, Icon: s.Icon, Purpose: s.Purpose, Name: name, Items: []OptionItem{}}
	for i, x := range s.Items {
		xn, xen := x.in(lang)
		var price int64
		if i < len(s.Prices) {
			price = s.Prices[i]
		}
		in.Items = append(in.Items, OptionItemInput{Name: xn, NameEn: xen, Price: price})
		view.Items = append(view.Items, OptionItem{Name: xn, NameEn: xen, Price: price, Active: true})
	}
	return in, view
}

func (a *App) menuLangOf(ctx context.Context, branchID int64) (string, error) {
	var lang string
	err := a.DB.QueryRow(ctx, `SELECT menu_lang FROM branches WHERE id=$1`, branchID).Scan(&lang)
	if isNoRows(err) {
		return "", ErrNotFound
	}
	return lang, err
}

// StarterOptionTemplates lists the ready-made templates for a store.
func (a *App) StarterOptionTemplates(ctx context.Context, branchID int64) ([]StarterTemplate, error) {
	lang, err := a.menuLangOf(ctx, branchID)
	if err != nil {
		return nil, err
	}
	have, err := loadOptionTemplates(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := []StarterTemplate{}
	for _, s := range StarterTemplates {
		_, v := s.in(lang)
		v.Added = slices.ContainsFunc(have, func(t OptionTemplate) bool { return t.Name == v.Name })
		out = append(out, v)
	}
	return out, nil
}

// AddStarterTemplates adds the chosen ready-made templates; ones the store
// already has (by name) are skipped.
func (a *App) AddStarterTemplates(ctx context.Context, branchID int64, keys []string) ([]int64, error) {
	lang, err := a.menuLangOf(ctx, branchID)
	if err != nil {
		return nil, err
	}
	have, err := loadOptionTemplates(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, s := range StarterTemplates {
		if !slices.Contains(keys, s.Key) {
			continue
		}
		in, v := s.in(lang)
		if slices.ContainsFunc(have, func(t OptionTemplate) bool { return t.Name == v.Name }) {
			continue
		}
		id, err := a.SaveOptionTemplate(ctx, branchID, 0, in)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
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
