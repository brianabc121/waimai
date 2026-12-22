package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/storage"
)

// Manuals on goods (docs/TRAINING_DESIGN.md §7, the second batch): a good has
// up to three manuals (a recipe card, how to pack it), a manual may be on
// several goods (Q6). The back office links them from the good's form and
// the goods page; staff open them from the task card and the kitchen screen,
// the column of the order line's size marked (§7.3). Nothing here touches an
// order or a price.

const (
	trainingItemMax  = 3   // manuals on one good (Q6)
	trainingBatchMax = 100 // goods given a recipe card at once (§7.2)
)

var errTrainingItemFull = Err(http.StatusConflict, "TRAINING_ITEM_FULL", "a good has at most three training manuals")

// trainingTemplateTitles are the boxes a manual begun from a template starts
// with (§5.2), in the language of its store. The kinds: cover (the good's
// picture), table (its ingredients), "" a step.
var trainingTemplateTitles = map[string]map[string][]string{
	"zh": {
		"recipe":  {"成品", "用料", "第 1 步", "常见错误", "注意（过敏原、保存时间）"},
		"goods":   {"商品照", "卖点", "规格和保存", "陈列方式", "顾客常问"},
		"service": {"准备", "第 1 步", "话术", "收尾"},
	},
	"zh-Hant": {
		"recipe":  {"成品", "用料", "第 1 步", "常見錯誤", "注意（過敏原、保存時間）"},
		"goods":   {"商品照", "賣點", "規格和保存", "陳列方式", "顧客常問"},
		"service": {"準備", "第 1 步", "話術", "收尾"},
	},
	"en": {
		"recipe":  {"Finished", "Ingredients", "Step 1", "Common mistakes", "Note (allergens, how long it keeps)"},
		"goods":   {"The product", "Selling points", "Sizes and storage", "How to display it", "What guests ask"},
		"service": {"Prepare", "Step 1", "What to say", "Finish"},
	},
}

// the column of an ingredient table when the good has no sizes
var trainingAmountCol = map[string]string{"zh": "用量", "zh-Hant": "用量", "en": "Amount"}

// trainingTemplateKinds says which boxes are the picture and the table.
var trainingTemplateKinds = map[string][]string{
	"recipe":  {"cover", "table", "", "", ""},
	"goods":   {"cover", "", "", "", ""},
	"service": {"", "", "", ""},
}

// trainingTemplateFor is the template a good's manual begins with: a service's
// flow, a shop's product knowledge, else a recipe card.
func trainingTemplateFor(kind, business string) string {
	switch {
	case kind == "service":
		return "service"
	case business == "mart":
		return "goods"
	}
	return "recipe"
}

// trainingItem is what a manual begun from a good takes from it (§7.1).
type trainingItem struct {
	id       int64
	branch   int64
	merchant int64
	name     string
	image    string
	kind     string
	business string
	lang     string
	sizes    []string // the names of its first spec template's choices
}

func (a *App) trainingItem(ctx context.Context, q Querier, branchID, itemID int64) (*trainingItem, error) {
	it := &trainingItem{id: itemID, branch: branchID}
	err := q.QueryRow(ctx, `SELECT i.name, i.image_url, i.kind, b.business_type, b.menu_lang, b.merchant_id
		FROM menu_items i JOIN branches b ON b.id = i.branch_id
		WHERE i.id=$1 AND i.branch_id=$2 AND NOT i.archived AND i.kind <> 'fee'`, itemID, branchID).
		Scan(&it.name, &it.image, &it.kind, &it.business, &it.lang, &it.merchant)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	sizes, err := itemSizes(ctx, q, []int64{itemID})
	it.sizes = sizes[itemID]
	return it, err
}

// itemSizes are the names of the choices of each good's first spec template
// (大杯 / 中杯 / 小杯), at most six: the columns of its ingredient table.
func itemSizes(ctx context.Context, q Querier, items []int64) (map[int64][]string, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT ON (mt.item_id) mt.item_id,
			(SELECT coalesce(array_agg(x.name ORDER BY x.sort, x.id), '{}') FROM option_template_items x WHERE x.template_id = t.id AND x.active)
		FROM menu_item_option_templates mt JOIN option_templates t ON t.id = mt.template_id AND t.purpose = 'spec'
		WHERE mt.item_id = ANY($1) ORDER BY mt.item_id, mt.sort, t.id`, items)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64][]string{}
	for rows.Next() {
		var id int64
		var names []string
		if err := rows.Scan(&id, &names); err != nil {
			return nil, err
		}
		if len(names) > trainingTableCols {
			names = names[:trainingTableCols]
		}
		for i, n := range names {
			names[i] = firstRunes(n, trainingColMax)
		}
		if len(names) > 0 {
			out[id] = names
		}
	}
	return out, rows.Err()
}

// templateSteps are a template's boxes, for a good (nil for none): its name
// is the manual's title, its sizes the table's columns; the picture is added
// by the caller.
func templateSteps(ctx context.Context, q Querier, template, lang string, it *trainingItem) ([]TrainingStep, error) {
	titles, ok := trainingTemplateTitles[lang]
	if !ok {
		titles = trainingTemplateTitles["en"]
	}
	col, ok := trainingAmountCol[lang]
	if !ok {
		col = trainingAmountCol["en"]
	}
	out := []TrainingStep{}
	for i, title := range titles[template] {
		st := TrainingStep{Title: title}
		if trainingTemplateKinds[template][i] == "table" {
			cols := []string{col}
			if it != nil && len(it.sizes) > 0 {
				cols = slices.Clone(it.sizes)
			}
			st.Table = &TrainingTable{Cols: cols, Rows: []TrainingRow{}}
			for range 3 {
				st.Table.Rows = append(st.Table.Rows, TrainingRow{Qty: make([]string, len(cols))})
			}
		}
		if err := q.QueryRow(ctx, `SELECT nextval('training_step_ids')`).Scan(&st.ID); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, nil
}

// copyItemPicture keeps a copy of the good's picture as a file of the
// manual's merchant (a manual's files are private, the good's picture is
// public and may change): the finished product of a recipe card (§7.1).
// Nothing when the good has no picture or it cannot be read.
func (a *App) copyItemPicture(ctx context.Context, it *trainingItem, by int64) (*int64, error) {
	token, ok := strings.CutPrefix(it.image, imagePath)
	if !ok || token == "" {
		return nil, nil
	}
	var r io.ReadCloser
	var size int64
	var data []byte
	var object *string
	err := a.DB.QueryRow(ctx, `SELECT content, object FROM store_images WHERE token=$1 AND branch_id=$2`, token, it.branch).Scan(&data, &object)
	switch {
	case err == nil:
		if object == nil {
			size = int64(len(data))
		} else if err := a.DB.QueryRow(ctx, `SELECT size FROM uploads WHERE token=$1`, *object).Scan(&size); err != nil {
			return nil, nil
		}
		if r, err = a.trainingSource(ctx, data, object); err != nil {
			return nil, nil
		}
	case isNoRows(err):
		// a picture sent straight to the object store
		var bucket, key string
		// a good's picture only (kind image, a JPEG): not another file of
		// the store's that the address was set to
		if err := a.DB.QueryRow(ctx, `SELECT bucket, key, size FROM uploads WHERE token=$1 AND state='ready' AND branch_id=$2 AND kind='image'`,
			token, it.branch).Scan(&bucket, &key, &size); err != nil {
			return nil, nil
		}
		store := a.objects()
		if store == nil {
			return nil, nil
		}
		if r, err = store.Open(ctx, storage.Bucket(bucket), key); err != nil {
			return nil, nil
		}
	default:
		return nil, err
	}
	defer r.Close()
	if size <= 0 || size > ImageMaxBytes*10 {
		return nil, nil
	}
	usage, err := a.trainingUsage(ctx, a.DB, it.merchant)
	if err != nil || usage.Used+size > usage.Quota {
		return nil, err
	}
	// a good's picture is a JPEG, whichever way it came: AddImage and the
	// direct upload take nothing else (jpegOnly; review 5b80f72 B17b-17)
	kept, obj, err := a.keepTrainingOutput(ctx, it.branch, jpegOnly, r, size)
	if err != nil {
		return nil, nil // the manual begins without the picture
	}
	var id int64
	if err := a.DB.QueryRow(ctx, `INSERT INTO training_files (merchant_id, branch_id, kind, name, mime, size, data, object, created_by)
		VALUES ($1,$2,'image',$3,$8,$4,$5,$6,$7) RETURNING id`,
		it.merchant, it.branch, firstRunes(it.name, 100)+".jpg", size, kept, obj, by, jpegOnly).Scan(&id); err != nil {
		return nil, err
	}
	return &id, nil
}

// itemsCategory is the merchant's shelf of manuals on goods (§5.5), made
// when it has none.
func (a *App) itemsCategory(ctx context.Context, s *trainingScope) (*int64, error) {
	if err := a.ensureTrainingCategories(ctx, s); err != nil {
		return nil, err
	}
	var id int64
	err := a.DB.QueryRow(ctx, `SELECT id FROM training_categories WHERE merchant_id=$1 AND items`, s.merchant).Scan(&id)
	if isNoRows(err) {
		return nil, nil
	}
	return &id, err
}

// TrainingGood is a good a manual is on.
type TrainingGood struct {
	ItemID   int64  `json:"item_id"`
	BranchID int64  `json:"branch_id"`
	Name     string `json:"name"`
}

// manualGoods are the goods each of the manuals is on.
func manualGoods(ctx context.Context, q Querier, ids []int64) (map[int64][]TrainingGood, error) {
	out := map[int64][]TrainingGood{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT l.manual_id, i.id, i.branch_id, i.name FROM training_item_links l JOIN menu_items i ON i.id = l.item_id
		WHERE l.manual_id = ANY($1) AND NOT i.archived ORDER BY l.manual_id, i.branch_id, i.sort, i.id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var m int64
		var g TrainingGood
		if err := rows.Scan(&m, &g.ItemID, &g.BranchID, &g.Name); err != nil {
			return nil, err
		}
		out[m] = append(out[m], g)
	}
	return out, rows.Err()
}

// goodsNames are the names of the goods, each once (the same good in two stores).
func goodsNames(gs []TrainingGood) []string {
	out := []string{}
	for _, g := range gs {
		if !slices.Contains(out, g.Name) {
			out = append(out, g.Name)
		}
	}
	return out
}

// ---- the back office: a good's manuals ----

// ItemTrainingManual is a manual on a good, for its form.
type ItemTrainingManual struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	Template  string    `json:"template"`
	Status    string    `json:"status"`
	Steps     int       `json:"steps"`
	Readers   int       `json:"readers"`
	Done      int       `json:"done"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ItemTraining is the "培训手册" part of a good's form (§7.1).
type ItemTraining struct {
	Manuals  []ItemTrainingManual `json:"manuals"`
	Max      int                  `json:"max"`
	Template string               `json:"template"` // what a new one begins as
	Sizes    []string             `json:"sizes"`
	// the manuals that could be linked: published or drafts of the stores
	// the person manages, applying to this store
	Choices []TrainingListItem `json:"choices,omitempty"`
}

// ItemTrainingManuals is a good's manuals. choices adds the manuals that may
// be linked to it.
func (a *App) ItemTrainingManuals(ctx context.Context, u *User, branchID, itemID int64, choices bool) (*ItemTraining, error) {
	it, err := a.trainingItem(ctx, a.DB, branchID, itemID)
	if err != nil {
		return nil, err
	}
	out := &ItemTraining{Manuals: []ItemTrainingManual{}, Max: trainingItemMax, Template: trainingTemplateFor(it.kind, it.business), Sizes: it.sizes}
	if out.Sizes == nil {
		out.Sizes = []string{}
	}
	rows, err := a.DB.Query(ctx, `SELECT m.id, m.title, m.template, m.status, coalesce(m.published, m.draft), m.updated_at,
			(SELECT count(*) FROM training_progress p WHERE p.manual_id = m.id),
			(SELECT count(*) FROM training_progress p WHERE p.manual_id = m.id AND p.done_at IS NOT NULL)
		FROM training_item_links l JOIN training_manuals m ON m.id = l.manual_id
		WHERE l.item_id = $1 AND m.deleted_at IS NULL ORDER BY l.sort, l.created_at`, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var m ItemTrainingManual
		var raw []byte
		if err := rows.Scan(&m.ID, &m.Title, &m.Template, &m.Status, &raw, &m.UpdatedAt, &m.Readers, &m.Done); err != nil {
			return nil, err
		}
		var doc trainingDoc
		_ = json.Unmarshal(raw, &doc)
		m.Steps = len(doc.Steps)
		out.Manuals = append(out.Manuals, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if choices {
		lib, err := a.TrainingLibrary(ctx, u, branchID, false)
		if err != nil {
			return nil, err
		}
		out.Choices = []TrainingListItem{}
		for _, m := range lib.Manuals {
			if m.Status != "off" && trainingAppliesTo(ctx, a.DB, m.ID, branchID) && !slices.ContainsFunc(out.Manuals, func(x ItemTrainingManual) bool { return x.ID == m.ID }) {
				out.Choices = append(out.Choices, m)
			}
		}
	}
	return out, nil
}

// trainingAppliesTo says whether the manual applies to the store (§10).
func trainingAppliesTo(ctx context.Context, q Querier, manualID, branchID int64) bool {
	var ok bool
	_ = q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM training_manuals m WHERE m.id=$1 AND (m.all_branches
		OR EXISTS (SELECT 1 FROM training_manual_branches mb WHERE mb.manual_id = m.id AND mb.branch_id = $2)))`, manualID, branchID).Scan(&ok)
	return ok
}

// SetItemTrainingManuals puts these manuals on the good, in this order (§7.1):
// at most three, each the merchant's, not in the trash, applying to the
// good's store.
func (a *App) SetItemTrainingManuals(ctx context.Context, u *User, branchID, itemID int64, ids []int64) (*ItemTraining, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(s.manage, branchID) {
		return nil, errForbiddenTraining
	}
	// each once, in the order given: [5, 7, 5, 9] is three (review 5b80f72
	// B17b-15)
	uniq := []int64{}
	for _, id := range ids {
		if !slices.Contains(uniq, id) {
			uniq = append(uniq, id)
		}
	}
	ids = uniq
	if len(ids) > trainingItemMax {
		return nil, errTrainingItemFull
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := a.lockTrainingItem(ctx, tx, branchID, itemID); err != nil {
			return err
		}
		for _, id := range ids {
			if _, err := a.manualFor(ctx, tx, s, id, false); err != nil {
				return err
			}
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT deleted_at IS NULL FROM training_manuals WHERE id=$1`, id).Scan(&ok); err != nil {
				return err
			}
			if !ok || !trainingAppliesTo(ctx, tx, id, branchID) {
				return ErrValidation("the manual does not apply to this store")
			}
		}
		// those of manuals in the trash stay, for when they come back
		if _, err := tx.Exec(ctx, `DELETE FROM training_item_links WHERE item_id=$1 AND NOT (manual_id = ANY($2))
			AND manual_id NOT IN (SELECT id FROM training_manuals WHERE deleted_at IS NOT NULL)`, itemID, ids); err != nil {
			return err
		}
		for i, id := range ids {
			if _, err := tx.Exec(ctx, `INSERT INTO training_item_links (manual_id, item_id, sort) VALUES ($1,$2,$3)
				ON CONFLICT (manual_id, item_id) DO UPDATE SET sort = excluded.sort`, id, itemID, i); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return a.ItemTrainingManuals(ctx, u, branchID, itemID, false)
}

// liveItemLinks counts the manuals on the good of the link l that are not in
// the trash: those are the good's three. A manual in the trash keeps its
// links, to come back to its goods (review 21f1e0c B17a…B22a-6).
const liveItemLinks = `(SELECT count(*) FROM training_item_links o JOIN training_manuals om ON om.id = o.manual_id
	WHERE o.item_id = l.item_id AND o.manual_id <> l.manual_id AND om.deleted_at IS NULL)`

// lockTrainingItem locks the good while its manuals change, so that two
// links at once cannot make four, and counts the manuals on it.
func (a *App) lockTrainingItem(ctx context.Context, tx pgx.Tx, branchID, itemID int64) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM training_item_links l JOIN training_manuals m ON m.id = l.manual_id
			WHERE l.item_id = i.id AND m.deleted_at IS NULL) FROM menu_items i
		WHERE i.id=$1 AND i.branch_id=$2 AND NOT i.archived AND i.kind <> 'fee' FOR UPDATE`, itemID, branchID).Scan(&n)
	if isNoRows(err) {
		return 0, ErrNotFound
	}
	return n, err
}

// CreateItemTrainingManual begins a manual from a good and puts it on the
// good (§7.1): the template's boxes, the good's name as its title, its
// picture as the finished product, its sizes as the ingredients' columns.
// template "" is the good's usual one.
func (a *App) CreateItemTrainingManual(ctx context.Context, u *User, branchID, itemID int64, template string) (*TrainingManual, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(s.manage, branchID) {
		return nil, errForbiddenTraining
	}
	id, err := a.newItemManual(ctx, u, s, itemID, template)
	if err != nil {
		return nil, err
	}
	return a.TrainingManual(ctx, u, branchID, id)
}

func (a *App) newItemManual(ctx context.Context, u *User, s *trainingScope, itemID int64, template string) (int64, error) {
	it, err := a.trainingItem(ctx, a.DB, s.branch, itemID)
	if err != nil {
		return 0, err
	}
	if template == "" {
		template = trainingTemplateFor(it.kind, it.business)
	}
	if !slices.Contains([]string{"recipe", "goods", "service"}, template) {
		return 0, ErrValidation("unknown template")
	}
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM training_item_links l JOIN training_manuals m ON m.id = l.manual_id
		WHERE l.item_id=$1 AND m.deleted_at IS NULL`, itemID).Scan(&n); err != nil {
		return 0, err
	}
	if n >= trainingItemMax {
		return 0, errTrainingItemFull
	}
	cat, err := a.itemsCategory(ctx, s)
	if err != nil {
		return 0, err
	}
	var picture *int64
	if trainingTemplateKinds[template][0] == "cover" {
		if picture, err = a.copyItemPicture(ctx, it, u.ID); err != nil {
			return 0, err
		}
	}
	all := s.manages(nil, true)
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if n, err := a.lockTrainingItem(ctx, tx, s.branch, itemID); err != nil {
			return err
		} else if n >= trainingItemMax {
			return errTrainingItemFull
		}
		steps, err := templateSteps(ctx, tx, template, it.lang, it)
		if err != nil {
			return err
		}
		if picture != nil && len(steps) > 0 {
			steps[0].Media = &TrainingMedia{File: *picture, Kind: "image"}
		}
		draft, _ := json.Marshal(trainingDoc{Steps: steps})
		if err := tx.QueryRow(ctx, `INSERT INTO training_manuals (merchant_id, branch_id, category_id, title, start, template, draft,
				all_branches, owner_id, created_by) VALUES ($1,$2,$3,$4,'steps',$5,$6,$7,$8,$8) RETURNING id`,
			s.merchant, s.branch, cat, firstRunes(it.name, trainingTitleMax), template, draft, all, u.ID).Scan(&id); err != nil {
			return err
		}
		if !all {
			if _, err := tx.Exec(ctx, `INSERT INTO training_manual_branches (manual_id, branch_id) SELECT $1, unnest($2::bigint[])`, id, s.manage); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO training_item_links (manual_id, item_id, sort) VALUES ($1,$2,$3)`, id, itemID, n)
		return err
	})
	return id, err
}

// TrainingBatchResult says how many goods got a recipe card, and which had
// three manuals already.
type TrainingBatchResult struct {
	Made    int     `json:"made"`
	Full    []int64 `json:"full"`
	Manuals []int64 `json:"manuals"`
}

// CreateItemTrainingManuals gives each of the goods an empty manual of its
// usual template ("批量新建做法卡", §7.2); a good with three already is
// passed over.
func (a *App) CreateItemTrainingManuals(ctx context.Context, u *User, branchID int64, items []int64) (*TrainingBatchResult, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(s.manage, branchID) {
		return nil, errForbiddenTraining
	}
	items = slices.Compact(slices.Sorted(slices.Values(items)))
	if len(items) == 0 || len(items) > trainingBatchMax {
		return nil, ErrValidation("choose 1 to " + strconv.Itoa(trainingBatchMax) + " goods")
	}
	// every good looked at first: one gone (archived, of another store)
	// stops the batch before a card is made, not half way (review 5b80f72
	// B17b-8)
	for _, item := range items {
		if _, err := a.trainingItem(ctx, a.DB, s.branch, item); err != nil {
			return nil, err
		}
	}
	out := &TrainingBatchResult{Full: []int64{}, Manuals: []int64{}}
	for _, item := range items {
		id, err := a.newItemManual(ctx, u, s, item, "")
		if errors.Is(err, errTrainingItemFull) {
			out.Full = append(out.Full, item)
			continue
		}
		if err != nil {
			// gone meanwhile: the cards made so far are said, this one is
			// passed over like a full one. Anything else is said as it is
			// (review 21f1e0c B17a…B22a-8: no category for goods' manuals,
			// the storage refusing the picture, all read as "full")
			if errors.Is(err, ErrNotFound) {
				out.Full = append(out.Full, item)
				continue
			}
			return out, err
		}
		out.Made++
		out.Manuals = append(out.Manuals, id)
	}
	return out, nil
}

// itemManualCounts is how many manuals each good of the store has, for the
// goods page (§7.2).
func itemManualCounts(ctx context.Context, q Querier, branchID int64) (map[int64]int, error) {
	rows, err := q.Query(ctx, `SELECT l.item_id, count(*) FROM training_item_links l
		JOIN menu_items i ON i.id = l.item_id JOIN training_manuals m ON m.id = l.manual_id
		WHERE i.branch_id=$1 AND m.deleted_at IS NULL GROUP BY l.item_id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// TrainingItemManuals is how many manuals each good of the store has.
func (a *App) TrainingItemManuals(ctx context.Context, u *User, branchID int64) (map[int64]int, error) {
	if _, err := a.trainingScopeFor(ctx, u, branchID); err != nil {
		return nil, err
	}
	return itemManualCounts(ctx, a.DB, branchID)
}

// ---- staff: the recipe card ----

// TrainingItemRef is a manual on a good that the person may read.
type TrainingItemRef struct {
	ID       int64  `json:"id"`
	Template string `json:"template"`
}

// readableItemManuals are the published manuals on the store's goods the
// person may read, by good (§7.3): those that apply to the store.
func (a *App) readableItemManuals(ctx context.Context, u *User, branchID int64, items []int64) (map[int64][]TrainingItemRef, error) {
	out := map[int64][]TrainingItemRef{}
	if u.RoleIn(branchID) == "" {
		return out, nil
	}
	ids, err := a.readableManuals(ctx, u, nil)
	if err != nil || len(ids) == 0 {
		return out, err
	}
	rows, err := a.DB.Query(ctx, `SELECT l.item_id, m.id, m.template FROM training_item_links l
		JOIN menu_items i ON i.id = l.item_id JOIN training_manuals m ON m.id = l.manual_id
		WHERE i.branch_id = $1 AND m.id = ANY($2) AND (coalesce(cardinality($3::bigint[]), 0) = 0 OR i.id = ANY($3))
			AND (m.all_branches OR EXISTS (SELECT 1 FROM training_manual_branches mb WHERE mb.manual_id = m.id AND mb.branch_id = $1))
		ORDER BY l.item_id, l.sort, l.created_at`, branchID, ids, items)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var item int64
		var r TrainingItemRef
		if err := rows.Scan(&item, &r.ID, &r.Template); err != nil {
			return nil, err
		}
		out[item] = append(out[item], r)
	}
	return out, rows.Err()
}

// TrainingItemsOf is which goods of the store have a manual the person may
// read: the task cards and the kitchen screen show "做法" on them.
func (a *App) TrainingItemsOf(ctx context.Context, u *User, branchID int64) (map[int64][]TrainingItemRef, error) {
	return a.readableItemManuals(ctx, u, branchID, nil)
}

// TrainingCard is a good's manuals as the task card and the kitchen screen
// open them (§7.3): its sizes, to mark the order line's column.
type TrainingCard struct {
	ItemID  int64           `json:"item_id"`
	Name    string          `json:"name"`
	Sizes   []string        `json:"sizes"`
	Manuals []*TrainingRead `json:"manuals"`
}

// TrainingCardOf is the good's manuals the person may read, as the reader
// gets them.
func (a *App) TrainingCardOf(ctx context.Context, u *User, itemID int64, lang string) (*TrainingCard, error) {
	var branch int64
	out := &TrainingCard{ItemID: itemID, Manuals: []*TrainingRead{}}
	if err := a.DB.QueryRow(ctx, `SELECT branch_id, name FROM menu_items WHERE id=$1`, itemID).Scan(&branch, &out.Name); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	refs, err := a.readableItemManuals(ctx, u, branch, []int64{itemID})
	if err != nil {
		return nil, err
	}
	if len(refs[itemID]) == 0 {
		return nil, ErrNotFound
	}
	sizes, err := itemSizes(ctx, a.DB, []int64{itemID})
	if err != nil {
		return nil, err
	}
	out.Sizes = sizes[itemID]
	if out.Sizes == nil {
		out.Sizes = []string{}
	}
	for _, ref := range refs[itemID] {
		r, err := a.ReadTraining(ctx, u, ref.ID, lang)
		if err != nil {
			return nil, err
		}
		out.Manuals = append(out.Manuals, r)
	}
	return out, nil
}
