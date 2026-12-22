package app

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Training manuals (docs/TRAINING_DESIGN.md): a merchant writes manuals of
// steps (the pages of a PDF, a video, pictures and words) for its staff, and
// its staff read them in the workbench or the back office. This file is the
// back office's side: the library, the editor, publishing, who may read a
// manual. training_files.go keeps the files, training_read.go is the staff's
// side.

// Limits of a manual (§5.2).
const (
	trainingMaxSteps     = 300
	trainingTitleMax     = 60
	trainingStepTitleMax = 60
	trainingBodyMax      = 1000
	trainingPointMax     = 100
	trainingPointsMax    = 6
	trainingTimerMax     = 4 * 3600
	trainingRulesMax     = 50
	trainingCategoryMax  = 30
	// an ingredient table (§5.2)
	trainingTableCols = 6
	trainingTableRows = 30
	trainingColMax    = 20
	trainingRowMax    = 30
	trainingQtyMax    = 20
	// a manual deleted waits in the trash this long (§5.5)
	trainingTrashDays = 30
)

// TrainingMedia is the main picture of a step: a file of the manual's
// merchant, shown as a picture, a GIF, a video or a page of a PDF. A pair
// shows two pictures, the right way (File) and the wrong one (Wrong); a video
// may show a part of itself, From to To in milliseconds (§5.3; To 0 is the
// end), one long video cut into steps.
type TrainingMedia struct {
	File  int64  `json:"file"`
	Kind  string `json:"kind"` // image, gif, video, page, pdf (a PDF being turned into pages), pair
	Wrong int64  `json:"wrong,omitempty"`
	From  int    `json:"from,omitempty"`
	To    int    `json:"to,omitempty"`
}

// TrainingStep is one page of a manual (§5.2).
type TrainingStep struct {
	ID     int64          `json:"id"`
	Title  string         `json:"title"`
	Body   string         `json:"body,omitempty"`
	Points []string       `json:"points,omitempty"`
	Timer  int            `json:"timer,omitempty"` // seconds of the countdown, 0 for none
	Media  *TrainingMedia `json:"media,omitempty"`
	Table  *TrainingTable `json:"table,omitempty"`
}

// TrainingTable is a step's ingredients (§5.2): a row an ingredient, a column
// a size of the good (大杯 / 中杯, from its specs or written by hand); Qty
// has one amount a column.
type TrainingTable struct {
	Cols []string      `json:"cols"`
	Rows []TrainingRow `json:"rows"`
	// taken over from a good's recipe (Q20 of the inventory): which good and
	// the recipe's signature then, so the editor can say it changed
	Recipe *TrainingRecipeRef `json:"recipe,omitempty"`
}

// TrainingRecipeRef is the good a table was taken from and the signature of
// its recipe then (RecipeTable.Sig).
type TrainingRecipeRef struct {
	ItemID int64  `json:"item_id"`
	Sig    string `json:"sig"`
}

// TrainingRow is an ingredient and its amounts.
type TrainingRow struct {
	Name string   `json:"name"`
	Qty  []string `json:"qty"`
}

// trainingDoc is a manual's draft, what was published, a version: the steps,
// the quiz at the end (§6.6), whether a trainer checks the person (§6.7).
type trainingDoc struct {
	Steps   []TrainingStep `json:"steps"`
	Quiz    *TrainingQuiz  `json:"quiz,omitempty"`
	Signoff bool           `json:"signoff,omitempty"`
}

// docFiles are the files a manual shows: its steps' and its quiz's pictures.
func docFiles(d trainingDoc) []int64 {
	return append(stepFiles(d.Steps), quizFiles(d.Quiz)...)
}

// TrainingRule says who a manual is for (§6.3): everyone, a post, a role, a
// person. Must ones are the third batch's.
type TrainingRule struct {
	Target string `json:"target"` // all, post, role, user, new_hire
	Ref    string `json:"ref,omitempty"`
	Must   bool   `json:"must,omitempty"`
	// a must is learned within days (from the day it was sent, or from
	// joining for new staff) or by a day (YYYY-MM-DD), or has no due (§6.3)
	Due     *int    `json:"due_days,omitempty"`
	DueDate *string `json:"due_date,omitempty"`
	Name    string  `json:"name,omitempty"` // what Ref names, for the page
}

// TrainingFileInfo is what the pages know of a file.
type TrainingFileInfo struct {
	ID      int64  `json:"id"`
	Kind    string `json:"kind"`
	State   string `json:"state"`
	Error   string `json:"error,omitempty"`
	Name    string `json:"name,omitempty"`
	Size    int64  `json:"size"`
	Seconds int    `json:"seconds,omitempty"`
	Width   int    `json:"width,omitempty"`
	Height  int    `json:"height,omitempty"`
	Pages   int    `json:"pages,omitempty"`
	PageNo  int    `json:"page_no,omitempty"`
	Poster  *int64 `json:"poster,omitempty"` // the still of a video
}

// TrainingManual is a manual as its editor shows it.
type TrainingManual struct {
	ID           int64                      `json:"id"`
	BranchID     int64                      `json:"branch_id"` // where it was written
	Lang         string                     `json:"lang"`      // the language it is written in
	CategoryID   *int64                     `json:"category_id"`
	Title        string                     `json:"title"`
	Start        string                     `json:"start"`
	Template     string                     `json:"template"`
	Status       string                     `json:"status"`
	Version      int                        `json:"version"`
	Rev          int64                      `json:"rev"` // changes on every save, to tell a save made from an old copy
	Steps        []TrainingStep             `json:"steps"`
	Files        map[int64]TrainingFileInfo `json:"files"`
	DraftChanged bool                       `json:"draft_changed"`
	PublishedAt  *time.Time                 `json:"published_at"`
	AllBranches  bool                       `json:"all_branches"`
	Branches     []int64                    `json:"branches"`
	SeeAll       bool                       `json:"see_all"`
	Rules        []TrainingRule             `json:"rules"`
	OwnerID      *int64                     `json:"owner_id"`
	OwnerName    string                     `json:"owner_name"`
	UpdatedAt    time.Time                  `json:"updated_at"`
	DeletedAt    *time.Time                 `json:"deleted_at,omitempty"`
	Goods        []TrainingGood             `json:"goods"` // the goods it is on (§7.1)
	Quiz         *TrainingQuiz              `json:"quiz"`
	Signoff      bool                       `json:"signoff"`
	// ask the person in charge every few months whether it is still right (§5.5)
	ReviewMonths *int    `json:"review_months"`
	ReviewDue    *string `json:"review_due"`
	ReviewLate   bool    `json:"review_late"`
	// Editable: the person may change it (they manage every store it applies to, §10)
	Editable bool `json:"editable"`
	// AI is the writing help (§14), for the editor
	AI *TrainingAIState `json:"ai,omitempty"`
}

// trainingScope is who is asking in which store: the merchant, and the
// merchant's stores where they may manage manuals.
type trainingScope struct {
	merchant int64
	branch   int64
	user     int64
	owner    bool    // the owner of this store
	manage   []int64 // stores of the merchant where they manage manuals
	all      []int64 // every store of the merchant
}

func (s *trainingScope) manages(branches []int64, all bool) bool {
	if all {
		branches = s.all
	}
	for _, b := range branches {
		if !slices.Contains(s.manage, b) {
			return false
		}
	}
	return len(branches) > 0
}

// TrainingScopeFor is the scope of a person in a store, for the back office.
func (a *App) trainingScopeFor(ctx context.Context, u *User, branchID int64) (*trainingScope, error) {
	s := &trainingScope{branch: branchID, user: u.ID, owner: u.RoleIn(branchID) == "owner"}
	if err := a.DB.QueryRow(ctx, `SELECT merchant_id FROM branches WHERE id=$1`, branchID).Scan(&s.merchant); err != nil {
		if isNoRows(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT id FROM branches WHERE merchant_id=$1 AND deleted_at IS NULL ORDER BY id`, s.merchant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		s.all = append(s.all, id)
		if u.Can(id, PermTrainingManage) {
			s.manage = append(s.manage, id)
		}
	}
	return s, rows.Err()
}

// ---- the library ----

// TrainingCategory is one of the merchant's shelves.
type TrainingCategory struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
	Items bool   `json:"items"` // the shelf of the manuals on goods
}

// TrainingListItem is a manual in the library (§6.2).
type TrainingListItem struct {
	ID           int64      `json:"id"`
	Title        string     `json:"title"`
	CategoryID   *int64     `json:"category_id"`
	Start        string     `json:"start"`
	Template     string     `json:"template"`
	Status       string     `json:"status"`
	Version      int        `json:"version"`
	Steps        int        `json:"steps"`
	Kinds        []string   `json:"kinds"` // doc, video, steps: what its steps are
	Cover        *int64     `json:"cover"` // a file to show as its picture
	Video        bool       `json:"video"` // the cover is a video's: read its still
	DraftChanged bool       `json:"draft_changed"`
	SeeAll       bool       `json:"see_all"`
	AllBranches  bool       `json:"all_branches"`
	Readers      int        `json:"readers"` // people who opened it
	Done         int        `json:"done"`    // people who learned it
	UpdatedAt    time.Time  `json:"updated_at"`
	PublishedAt  *time.Time `json:"published_at"`
	DeletedAt    *time.Time `json:"deleted_at,omitempty"`
	OwnerName    string     `json:"owner_name"`
	Editable     bool       `json:"editable"`
	Goods        []string   `json:"goods"` // the goods it is on (§7.2)
	// its person in charge is asked whether it is still right (§5.5)
	ReviewLate bool `json:"review_late"`
}

// TrainingLibrary is the page "培训手册 → 手册库".
type TrainingLibrary struct {
	Manuals    []TrainingListItem `json:"manuals"`
	Categories []TrainingCategory `json:"categories"`
	Usage      TrainingUsage      `json:"usage"`
	Watermark  bool               `json:"watermark"`
	Trash      int                `json:"trash"` // manuals in the trash
	// right answers in a row that take a question out of a person's wrong
	// book (docs/TRAINING_EXAM_DESIGN.md §8.3)
	WrongClear int `json:"wrong_clear"`
	// three questions a day after clocking in (§6.4, §8.3)
	Daily bool `json:"daily"`
	// what a rule can name in this store: its stations, posts, roles, people
	Targets []TrainingTarget `json:"targets"`
	Owner   bool             `json:"owner"`
	// the merchant's stores the person manages manuals in, for "适用门店"
	Stores []TrainingStore `json:"stores"`
	// people waiting for the person's check here (§6.7), -1 when they check none
	Signoffs int `json:"signoffs"`
}

// TrainingStore is a store a manual can apply to.
type TrainingStore struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// TrainingTarget is something a rule can name (§6.3).
type TrainingTarget struct {
	Target string `json:"target"`
	Ref    string `json:"ref"`
	Name   string `json:"name"`
}

// defaultTrainingCategories are the shelves a merchant starts with (§5.5),
// in the language of its store.
var defaultTrainingCategories = map[string][]string{
	"zh":      {"入职必读", "店规制度", "食品安全", "岗位操作", "商品手册", "设备使用", "服务话术"},
	"zh-Hant": {"入職必讀", "店規制度", "食品安全", "崗位操作", "商品手冊", "設備使用", "服務話術"},
	"en":      {"New staff", "Store rules", "Food safety", "How we work", "Goods", "Equipment", "Serving guests"},
}

// ensureTrainingCategories gives a merchant the default shelves once: a
// merchant that deleted them all keeps none (B17b-16).
func (a *App) ensureTrainingCategories(ctx context.Context, s *trainingScope) error {
	var made bool
	if err := a.DB.QueryRow(ctx, `SELECT training_shelves_made FROM merchants WHERE id=$1`, s.merchant).Scan(&made); err != nil || made {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE merchants SET training_shelves_made = true WHERE id=$1 AND NOT training_shelves_made`, s.merchant)
		if err != nil || tag.RowsAffected() == 0 {
			return err // another request made them
		}
		var have bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM training_categories WHERE merchant_id=$1)`, s.merchant).Scan(&have); err != nil || have {
			return err
		}
		var lang string
		if err := tx.QueryRow(ctx, `SELECT menu_lang FROM branches WHERE id=$1`, s.branch).Scan(&lang); err != nil {
			return err
		}
		names, ok := defaultTrainingCategories[lang]
		if !ok {
			names = defaultTrainingCategories["en"]
		}
		// the fifth is the shelf of the manuals on goods (§5.5)
		for i, name := range names {
			if _, err := tx.Exec(ctx, `INSERT INTO training_categories (merchant_id, branch_id, name, sort, items) VALUES ($1,$2,$3,$4,$5)
				ON CONFLICT DO NOTHING`, s.merchant, s.branch, name, i, i == 4); err != nil {
				return err
			}
		}
		return nil
	})
}

// trainingManaged: the manual m is for a store of $2 (the stores the person
// manages manuals of).
const trainingManaged = `(m.all_branches OR EXISTS (SELECT 1 FROM training_manual_branches mb WHERE mb.manual_id = m.id AND mb.branch_id = ANY($2)))`

// TrainingLibrary lists the manuals of the store's merchant that the person
// manages: those that apply to a store where they may manage manuals.
// trash lists the manuals in the trash instead.
func (a *App) TrainingLibrary(ctx context.Context, u *User, branchID int64, trash bool) (*TrainingLibrary, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	if err := a.ensureTrainingCategories(ctx, s); err != nil {
		return nil, err
	}
	out := &TrainingLibrary{Manuals: []TrainingListItem{}, Categories: []TrainingCategory{}, Owner: s.owner}
	rows, err := a.DB.Query(ctx, `SELECT m.id, m.title, m.category_id, m.start, m.template, m.status, m.version,
			coalesce(m.published, m.draft), m.draft_changed, m.see_all, m.all_branches, m.updated_at, m.published_at, m.deleted_at,
			coalesce(o.display_name, ''),
			coalesce((SELECT array_agg(branch_id) FROM training_manual_branches mb WHERE mb.manual_id = m.id), '{}'),
			(SELECT count(*) FROM training_progress p WHERE p.manual_id = m.id),
			(SELECT count(*) FROM training_progress p WHERE p.manual_id = m.id AND p.done_at IS NOT NULL),
			coalesce(m.review_due <= (now() AT TIME ZONE wb.timezone)::date AND m.status = 'published', false)
		FROM training_manuals m LEFT JOIN users o ON o.id = m.owner_id JOIN branches wb ON wb.id = m.branch_id
		WHERE m.merchant_id = $1 AND (m.deleted_at IS NOT NULL) = $3 AND `+trainingManaged+`
		ORDER BY m.updated_at DESC, m.id DESC`, s.merchant, s.manage, trash)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var it TrainingListItem
		var raw []byte
		var branches []int64
		if err := rows.Scan(&it.ID, &it.Title, &it.CategoryID, &it.Start, &it.Template, &it.Status, &it.Version, &raw, &it.DraftChanged,
			&it.SeeAll, &it.AllBranches, &it.UpdatedAt, &it.PublishedAt, &it.DeletedAt, &it.OwnerName, &branches, &it.Readers, &it.Done,
			&it.ReviewLate); err != nil {
			return nil, err
		}
		if !it.AllBranches && !slices.ContainsFunc(branches, func(b int64) bool { return slices.Contains(s.manage, b) }) {
			continue
		}
		var doc trainingDoc
		_ = json.Unmarshal(raw, &doc)
		it.Steps = len(doc.Steps)
		it.Kinds = trainingKinds(doc.Steps)
		it.Cover, it.Video = trainingCover(doc.Steps)
		it.Editable = s.manages(branches, it.AllBranches)
		out.Manuals = append(out.Manuals, it)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, m := range out.Manuals {
		ids = append(ids, m.ID)
	}
	goods, err := manualGoods(ctx, a.DB, ids)
	if err != nil {
		return nil, err
	}
	for i := range out.Manuals {
		out.Manuals[i].Goods = goodsNames(goods[out.Manuals[i].ID])
	}
	// the counts are of the manuals the list shows: of the stores the person
	// manages (B17b-14)
	cats, err := a.DB.Query(ctx, `SELECT c.id, c.name, (SELECT count(*) FROM training_manuals m WHERE m.category_id = c.id AND m.deleted_at IS NULL
				AND `+trainingManaged+`),
			c.items
		FROM training_categories c WHERE c.merchant_id=$1 ORDER BY c.sort, c.id`, s.merchant, s.manage)
	if err != nil {
		return nil, err
	}
	defer cats.Close()
	for cats.Next() {
		var c TrainingCategory
		if err := cats.Scan(&c.ID, &c.Name, &c.Count, &c.Items); err != nil {
			return nil, err
		}
		out.Categories = append(out.Categories, c)
	}
	if err := cats.Err(); err != nil {
		return nil, err
	}
	if out.Usage, err = a.trainingUsage(ctx, a.DB, s.merchant); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT training_watermark, (SELECT count(*) FROM training_manuals m WHERE m.merchant_id=$1 AND m.deleted_at IS NOT NULL
				AND `+trainingManaged+`),
			training_wrong_clear, training_daily
		FROM merchants WHERE id=$1`, s.merchant, s.manage).Scan(&out.Watermark, &out.Trash, &out.WrongClear, &out.Daily); err != nil {
		return nil, err
	}
	if out.Targets, err = a.trainingTargets(ctx, s.branch); err != nil {
		return nil, err
	}
	out.Signoffs = -1
	if u.RoleIn(branchID) != "" {
		list, signer, err := a.TrainingSignoffs(ctx, u, branchID, "")
		if err != nil {
			return nil, err
		}
		if signer {
			out.Signoffs = len(list)
		}
	}
	out.Stores = []TrainingStore{}
	stores, err := a.DB.Query(ctx, `SELECT id, name FROM branches WHERE id = ANY($1) AND deleted_at IS NULL ORDER BY id`, s.manage)
	if err != nil {
		return nil, err
	}
	defer stores.Close()
	for stores.Next() {
		var st TrainingStore
		if err := stores.Scan(&st.ID, &st.Name); err != nil {
			return nil, err
		}
		out.Stores = append(out.Stores, st)
	}
	return out, stores.Err()
}

// trainingKinds says what a manual is made of, for its icons: doc (pages of a
// PDF), video, steps (pictures and words).
func trainingKinds(steps []TrainingStep) []string {
	has := map[string]bool{}
	for _, st := range steps {
		switch {
		case st.Media == nil, st.Media.Kind == "image", st.Media.Kind == "gif", st.Media.Kind == "pair":
			has["steps"] = true
		case st.Media.Kind == "video":
			has["video"] = true
		default:
			has["doc"] = true
		}
	}
	out := []string{}
	for _, k := range []string{"doc", "video", "steps"} {
		if has[k] {
			out = append(out, k)
		}
	}
	return out
}

// trainingCover is the file a manual is shown with: its first picture or
// page, or the still of its first video (the pages ask for it by the video).
func trainingCover(steps []TrainingStep) (*int64, bool) {
	for _, st := range steps {
		if st.Media != nil && st.Media.Kind != "pdf" {
			id := st.Media.File
			return &id, st.Media.Kind == "video"
		}
	}
	return nil, false
}

// trainingTargets lists what a rule can name in a store: its stations and
// posts, the back-office roles, its people.
func (a *App) trainingTargets(ctx context.Context, branchID int64) ([]TrainingTarget, error) {
	out := []TrainingTarget{}
	rows, err := a.DB.Query(ctx, `SELECT 'station:' || id, name FROM kitchen_stations WHERE branch_id=$1 AND active ORDER BY sort, id`, branchID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		t := TrainingTarget{Target: "post"}
		if err := rows.Scan(&t.Ref, &t.Name); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, t)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, p := range []string{PostPacking, PostRider, PostWarehouse, PostPickup, "service"} {
		out = append(out, TrainingTarget{Target: "post", Ref: p})
	}
	out = append(out, TrainingTarget{Target: "role", Ref: "manager"}, TrainingTarget{Target: "role", Ref: "cashier"})
	people, err := a.DB.Query(ctx, `SELECT u.id::text, u.display_name FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id=$1 AND u.active AND u.deleted_at IS NULL AND r.role <> 'owner' ORDER BY u.display_name, u.id`, branchID)
	if err != nil {
		return nil, err
	}
	defer people.Close()
	for people.Next() {
		t := TrainingTarget{Target: "user"}
		if err := people.Scan(&t.Ref, &t.Name); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, people.Err()
}

// ---- one manual ----

const trainingManualCols = `m.id, m.branch_id, b.menu_lang, m.category_id, m.title, m.start, m.template, m.status, m.version,
	(extract(epoch FROM m.updated_at) * 1000000)::bigint, m.draft, m.draft_changed, m.published_at, m.all_branches, m.see_all,
	m.owner_id, coalesce(o.display_name, ''), m.updated_at, m.deleted_at, m.merchant_id,
	coalesce((SELECT array_agg(branch_id ORDER BY branch_id) FROM training_manual_branches mb WHERE mb.manual_id = m.id), '{}'),
	m.review_months, to_char(m.review_due, 'YYYY-MM-DD'), coalesce(m.review_due <= (now() AT TIME ZONE b.timezone)::date, false)`

const trainingManualFrom = ` FROM training_manuals m JOIN branches b ON b.id = m.branch_id LEFT JOIN users o ON o.id = m.owner_id `

func scanTrainingManual(row pgx.Row) (*TrainingManual, int64, error) {
	var m TrainingManual
	var raw []byte
	var merchant int64
	err := row.Scan(&m.ID, &m.BranchID, &m.Lang, &m.CategoryID, &m.Title, &m.Start, &m.Template, &m.Status, &m.Version, &m.Rev,
		&raw, &m.DraftChanged, &m.PublishedAt, &m.AllBranches, &m.SeeAll, &m.OwnerID, &m.OwnerName, &m.UpdatedAt, &m.DeletedAt,
		&merchant, &m.Branches, &m.ReviewMonths, &m.ReviewDue, &m.ReviewLate)
	if isNoRows(err) {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	var doc trainingDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, 0, err
	}
	m.Steps = doc.Steps
	if m.Steps == nil {
		m.Steps = []TrainingStep{}
	}
	m.Quiz, m.Signoff = doc.Quiz, doc.Signoff
	return &m, merchant, nil
}

// manualFor reads a manual of the scope's merchant that the person may see in
// the back office (it applies to a store they manage).
func (a *App) manualFor(ctx context.Context, q Querier, s *trainingScope, id int64, lock bool) (*TrainingManual, error) {
	sql := `SELECT ` + trainingManualCols + trainingManualFrom + `WHERE m.id=$1`
	if lock {
		// the merchant's lock of who has to learn what first, then the
		// manual: the order syncTrainingDue takes them in, so a save and a
		// sync at once wait instead of deadlocking (review 5b80f72 B17b-7)
		if _, err := q.Exec(ctx, `SELECT pg_advisory_xact_lock(19311, $1::int)`, s.merchant); err != nil {
			return nil, err
		}
		sql += ` FOR UPDATE OF m`
	}
	m, merchant, err := scanTrainingManual(q.QueryRow(ctx, sql, id))
	if err != nil {
		return nil, err
	}
	if merchant != s.merchant {
		return nil, ErrNotFound
	}
	// it applies to a store where the person manages manuals
	if len(s.manage) == 0 || (!m.AllBranches && !slices.ContainsFunc(m.Branches, func(b int64) bool { return slices.Contains(s.manage, b) })) {
		return nil, ErrNotFound
	}
	m.Editable = s.manages(m.Branches, m.AllBranches)
	if m.Rules, err = trainingRules(ctx, q, m.ID); err != nil {
		return nil, err
	}
	return m, nil
}

// ruleName is a rule's name for the one it names: a person working at a
// store of the merchant (m.merchant_id), a station of one of its stores. Any
// other id names no one: by their ids a manager read the names of anyone on
// the platform and the stations of every store (review 5b80f72 B17b-3).
const ruleName = `CASE
			WHEN r.target = 'user' THEN coalesce((SELECT u.display_name FROM users u WHERE u.id::text = r.ref
				AND EXISTS (SELECT 1 FROM user_branch_roles ur JOIN branches b ON b.id = ur.branch_id
					WHERE ur.user_id = u.id AND b.merchant_id = m.merchant_id)), '')
			WHEN r.target = 'post' AND r.ref LIKE 'station:%' THEN coalesce((SELECT k.name FROM kitchen_stations k
				JOIN branches b ON b.id = k.branch_id WHERE k.id::text = substr(r.ref, 9) AND b.merchant_id = m.merchant_id), '')
			ELSE '' END`

// checkRuleRefs checks the people and the stations rules name are the
// merchant's, and gives the rules to keep. Someone who has left, or a station
// taken away, that a manual or an exam of the merchant still names is an old
// rule the editor sent back as it was kept: it names nobody, so it goes
// quietly and the rest is saved (review 21f1e0c B17a…B22a-1). Anyone else
// unknown is refused.
func checkRuleRefs(ctx context.Context, q Querier, merchant int64, rules []TrainingRule) ([]TrainingRule, error) {
	var users, stations []int64
	for _, r := range rules {
		switch {
		case r.Target == "user":
			n, _ := strconv.ParseInt(r.Ref, 10, 64)
			users = append(users, n)
		case r.Target == "post" && strings.HasPrefix(r.Ref, "station:"):
			n, _ := strconv.ParseInt(strings.TrimPrefix(r.Ref, "station:"), 10, 64)
			stations = append(stations, n)
		}
	}
	if len(users) == 0 && len(stations) == 0 {
		return rules, nil
	}
	var goneUsers, goneStations []string
	if err := q.QueryRow(ctx, `SELECT coalesce(array(SELECT x::text FROM unnest($2::bigint[]) x WHERE NOT EXISTS (SELECT 1 FROM user_branch_roles ur
			JOIN branches b ON b.id = ur.branch_id WHERE ur.user_id = x AND b.merchant_id = $1)), '{}'),
		coalesce(array(SELECT 'station:' || x FROM unnest($3::bigint[]) x WHERE NOT EXISTS (SELECT 1 FROM kitchen_stations k
			JOIN branches b ON b.id = k.branch_id WHERE k.id = x AND b.merchant_id = $1)), '{}')`,
		merchant, users, stations).Scan(&goneUsers, &goneStations); err != nil {
		return nil, err
	}
	if len(goneUsers) == 0 && len(goneStations) == 0 {
		return rules, nil
	}
	// the ones the merchant's own manuals and exams already name
	var kept []string
	if err := q.QueryRow(ctx, `SELECT coalesce(array_agg(DISTINCT r.target || '|' || r.ref), '{}') FROM (
			SELECT r.target, r.ref FROM training_rules r JOIN training_manuals m ON m.id = r.manual_id WHERE m.merchant_id = $1
			UNION ALL
			SELECT r.target, r.ref FROM training_exam_rules r JOIN training_exams e ON e.id = r.exam_id WHERE e.merchant_id = $1) r
		WHERE (r.target = 'user' AND r.ref = ANY($2::text[])) OR (r.target = 'post' AND r.ref = ANY($3::text[]))`,
		merchant, goneUsers, goneStations).Scan(&kept); err != nil {
		return nil, err
	}
	out := make([]TrainingRule, 0, len(rules))
	for _, r := range rules {
		user := r.Target == "user" && slices.Contains(goneUsers, r.Ref)
		station := r.Target == "post" && slices.Contains(goneStations, r.Ref)
		switch {
		case !user && !station:
			out = append(out, r)
		case slices.Contains(kept, r.Target+"|"+r.Ref):
			// an old rule for someone gone
		case user:
			return nil, ErrValidation("unknown person")
		default:
			return nil, ErrValidation("unknown post")
		}
	}
	return out, nil
}

func trainingRules(ctx context.Context, q Querier, manualID int64) ([]TrainingRule, error) {
	rows, err := q.Query(ctx, `SELECT r.target, r.ref, r.must, r.due_days, to_char(r.due_date, 'YYYY-MM-DD'), `+ruleName+`
		FROM training_rules r JOIN training_manuals m ON m.id = r.manual_id WHERE r.manual_id=$1 ORDER BY r.id`, manualID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TrainingRule{}
	for rows.Next() {
		var r TrainingRule
		if err := rows.Scan(&r.Target, &r.Ref, &r.Must, &r.Due, &r.DueDate, &r.Name); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// TrainingManual is one manual, for its editor.
func (a *App) TrainingManual(ctx context.Context, u *User, branchID, id int64) (*TrainingManual, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	m, err := a.manualFor(ctx, a.DB, s, id, false)
	if err != nil {
		return nil, err
	}
	goods, err := manualGoods(ctx, a.DB, []int64{id})
	if err != nil {
		return nil, err
	}
	m.Goods = goods[id]
	if m.Goods == nil {
		m.Goods = []TrainingGood{}
	}
	if m.Editable {
		if m.AI, err = a.trainingAIState(ctx, s.merchant, branchID, id); err != nil {
			return nil, err
		}
	}
	return m, a.withTrainingFiles(ctx, s.merchant, m)
}

// withTrainingFiles adds what the steps' files are.
func (a *App) withTrainingFiles(ctx context.Context, merchant int64, m *TrainingManual) error {
	files, err := a.trainingFileInfos(ctx, a.DB, merchant, docFiles(trainingDoc{Steps: m.Steps, Quiz: m.Quiz}))
	m.Files = files
	return err
}

// TrainingInput is what the editor saves (§5.2, §6.3). Rev is the Rev the
// editor read: a save from an older copy is refused (a PDF turned into pages
// in the meantime added steps).
type TrainingInput struct {
	Title       string         `json:"title"`
	CategoryID  *int64         `json:"category_id"`
	Steps       []TrainingStep `json:"steps"`
	AllBranches bool           `json:"all_branches"`
	Branches    []int64        `json:"branches"`
	SeeAll      bool           `json:"see_all"`
	Rules       []TrainingRule `json:"rules"`
	OwnerID     *int64         `json:"owner_id"`
	Rev         int64          `json:"rev"`
	// the fourth batch (§6.6, §6.7, §5.5): a quiz, a trainer's check, the
	// months between asking the person in charge (0 or none: never)
	Quiz         *TrainingQuiz `json:"quiz"`
	Signoff      bool          `json:"signoff"`
	ReviewMonths *int          `json:"review_months"`
}

var errTrainingChanged = Err(http.StatusConflict, "TRAINING_CHANGED", "the manual changed since it was opened, open it again")

func cleanTrainingText(s string, max int, what string) (string, error) {
	s = strings.TrimSpace(strings.ToValidUTF8(s, ""))
	if utf8.RuneCountInString(s) > max {
		return "", ErrValidation(what + " is at most " + strconv.Itoa(max) + " characters")
	}
	return s, nil
}

// checkSteps cleans the steps and gives new ones their ids. known are the
// ids the manual's steps have now: a step may keep one of them, or come
// without one.
func (a *App) checkSteps(ctx context.Context, q Querier, steps []TrainingStep, known map[int64]bool) ([]TrainingStep, error) {
	if len(steps) > trainingMaxSteps {
		return nil, ErrValidation("a manual has at most " + strconv.Itoa(trainingMaxSteps) + " steps")
	}
	out := make([]TrainingStep, 0, len(steps))
	seen := map[int64]bool{}
	for i, st := range steps {
		var err error
		at := "step " + strconv.Itoa(i+1)
		if st.Title, err = cleanTrainingText(st.Title, trainingStepTitleMax, "the title of "+at); err != nil {
			return nil, err
		}
		if st.Body, err = cleanTrainingText(st.Body, trainingBodyMax, "the text of "+at); err != nil {
			return nil, err
		}
		points := []string{}
		for _, p := range st.Points {
			if p, err = cleanTrainingText(p, trainingPointMax, "a key point of "+at); err != nil {
				return nil, err
			}
			if p != "" {
				points = append(points, p)
			}
		}
		if len(points) > trainingPointsMax {
			return nil, ErrValidation(at + " has at most " + strconv.Itoa(trainingPointsMax) + " key points")
		}
		st.Points = points
		if st.Timer < 0 || st.Timer > trainingTimerMax {
			return nil, ErrValidation("the timer of " + at + " is at most 4 hours")
		}
		if st.Media != nil {
			if err := checkStepMedia(st.Media, at); err != nil {
				return nil, err
			}
		}
		if st.Table != nil {
			if st.Table, err = checkTable(st.Table, at); err != nil {
				return nil, err
			}
		}
		if st.ID != 0 && (!known[st.ID] || seen[st.ID]) {
			st.ID = 0
		}
		if st.ID == 0 {
			if err := q.QueryRow(ctx, `SELECT nextval('training_step_ids')`).Scan(&st.ID); err != nil {
				return nil, err
			}
		}
		seen[st.ID] = true
		out = append(out, st)
	}
	return out, nil
}

// checkStepMedia checks what a step shows says what it is: a pair has its
// wrong picture, only a video has a part.
func checkStepMedia(m *TrainingMedia, at string) error {
	if !slices.Contains([]string{"image", "gif", "video", "page", "pdf", "pair"}, m.Kind) {
		return ErrValidation("the picture of " + at + " is not one")
	}
	if (m.Kind == "pair") != (m.Wrong != 0) {
		return ErrValidation("the right and wrong pictures of " + at + " are two pictures")
	}
	if m.Kind != "video" {
		m.From, m.To = 0, 0
	}
	if m.From < 0 || m.To < 0 || (m.To != 0 && m.To <= m.From) {
		return ErrValidation("the part of the video of " + at + " ends after it begins")
	}
	return nil
}

// checkTable cleans an ingredient table: every row has an amount a column; a
// table with nothing in it is none.
func checkTable(t *TrainingTable, at string) (*TrainingTable, error) {
	if len(t.Cols) == 0 || len(t.Cols) > trainingTableCols {
		return nil, ErrValidation("the ingredients of " + at + " have 1 to " + strconv.Itoa(trainingTableCols) + " columns")
	}
	if len(t.Rows) > trainingTableRows {
		return nil, ErrValidation("the ingredients of " + at + " have at most " + strconv.Itoa(trainingTableRows) + " rows")
	}
	out := &TrainingTable{Cols: make([]string, len(t.Cols)), Rows: []TrainingRow{}}
	if r := t.Recipe; r != nil && r.ItemID > 0 && len(r.Sig) <= 32 {
		out.Recipe = &TrainingRecipeRef{ItemID: r.ItemID, Sig: r.Sig}
	}
	var err error
	for i, c := range t.Cols {
		if out.Cols[i], err = cleanTrainingText(c, trainingColMax, "a column of the ingredients of "+at); err != nil {
			return nil, err
		}
	}
	for _, r := range t.Rows {
		row := TrainingRow{Qty: make([]string, len(out.Cols))}
		if row.Name, err = cleanTrainingText(r.Name, trainingRowMax, "an ingredient of "+at); err != nil {
			return nil, err
		}
		for i := range row.Qty {
			if i < len(r.Qty) {
				if row.Qty[i], err = cleanTrainingText(r.Qty[i], trainingQtyMax, "an amount in the ingredients of "+at); err != nil {
					return nil, err
				}
			}
		}
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}

// checkTrainingFiles makes sure every file a step shows is the merchant's,
// and is of the kind the step says.
func checkTrainingFiles(ctx context.Context, q Querier, merchant int64, steps []TrainingStep) error {
	ids := stepFiles(steps)
	if len(ids) == 0 {
		return nil
	}
	rows, err := q.Query(ctx, `SELECT id, kind FROM training_files WHERE merchant_id=$1 AND id = ANY($2)`, merchant, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	kinds := map[int64]string{}
	for rows.Next() {
		var id int64
		var k string
		if err := rows.Scan(&id, &k); err != nil {
			return err
		}
		kinds[id] = k
	}
	if err := rows.Err(); err != nil {
		return err
	}
	picture := func(id int64) bool { return kinds[id] == "image" || kinds[id] == "gif" }
	for _, st := range steps {
		if st.Media == nil {
			continue
		}
		k, ok := kinds[st.Media.File]
		if st.Media.Kind == "pair" {
			if !picture(st.Media.File) || !picture(st.Media.Wrong) {
				return ErrValidation("the right and wrong pictures are pictures of this manual")
			}
			continue
		}
		if !ok || k != st.Media.Kind {
			return ErrValidation("a step shows a file that is not this manual's")
		}
	}
	return nil
}

// checkRules cleans the rules of who a manual is for.
func checkRules(in []TrainingRule) ([]TrainingRule, error) {
	if len(in) > trainingRulesMax {
		return nil, ErrValidation("a manual has at most " + strconv.Itoa(trainingRulesMax) + " rules")
	}
	out := []TrainingRule{}
	for _, r := range in {
		switch r.Target {
		case "all", "new_hire":
			r.Ref = ""
		case "post":
			if !trainingPostRef(r.Ref) {
				return nil, ErrValidation("unknown post")
			}
		case "role":
			if r.Ref != "manager" && r.Ref != "cashier" {
				return nil, ErrValidation("unknown role")
			}
		case "user":
			if n, err := strconv.ParseInt(r.Ref, 10, 64); err != nil || n <= 0 {
				return nil, ErrValidation("unknown person")
			}
		default:
			return nil, ErrValidation("unknown kind of rule")
		}
		if r.Due != nil && (*r.Due < 1 || *r.Due > 365) {
			return nil, ErrValidation("the due is 1 to 365 days")
		}
		if r.DueDate != nil && *r.DueDate == "" {
			r.DueDate = nil
		}
		if r.DueDate != nil {
			if _, err := time.Parse(time.DateOnly, *r.DueDate); err != nil {
				return nil, ErrValidation("the due day is YYYY-MM-DD")
			}
			if r.Due != nil {
				return nil, ErrValidation("a due is days or a day, not both")
			}
		}
		if !r.Must && r.Target == "new_hire" {
			// who may read a manual goes by who they are, not when they
			// came: a "new staff" rule only says who must learn it (B17b-12)
			return nil, ErrValidation("new staff is a rule of who must learn it")
		}
		if !r.Must {
			r.Due, r.DueDate = nil, nil
		} else if r.Target == "new_hire" && r.Due == nil {
			return nil, ErrValidation("new staff learn it within days of joining")
		}
		// one rule a kind of person, a must or not
		if slices.ContainsFunc(out, func(x TrainingRule) bool { return x.Target == r.Target && x.Ref == r.Ref && x.Must == r.Must }) {
			continue
		}
		r.Name = ""
		out = append(out, r)
	}
	return out, nil
}

func trainingPostRef(ref string) bool {
	if id, ok := strings.CutPrefix(ref, "station:"); ok {
		n, err := strconv.ParseInt(id, 10, 64)
		return err == nil && n > 0
	}
	return slices.Contains([]string{PostPacking, PostRider, PostWarehouse, PostPickup, "service"}, ref)
}

// NewTrainingInput begins a manual (§5.1).
type NewTrainingInput struct {
	Title      string `json:"title"`
	Start      string `json:"start"` // doc, video, steps
	CategoryID *int64 `json:"category_id"`
	// steps may begin from a template's boxes (§5.2): recipe, goods, service
	Template string `json:"template"`
}

// CreateTrainingManual begins a manual, a draft. It applies to every store of
// the merchant when the person manages them all, else to those they manage.
func (a *App) CreateTrainingManual(ctx context.Context, u *User, branchID int64, in NewTrainingInput) (*TrainingManual, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(s.manage, branchID) {
		return nil, errForbiddenTraining
	}
	title, err := cleanTrainingText(in.Title, trainingTitleMax, "the title")
	if err != nil {
		return nil, err
	}
	if title == "" {
		return nil, ErrValidation("the manual needs a title")
	}
	if !slices.Contains([]string{"doc", "video", "steps"}, in.Start) {
		return nil, ErrValidation("a manual begins with a document, a video or steps")
	}
	if in.Template == "" || in.Start != "steps" {
		in.Template = "none"
	}
	if !slices.Contains([]string{"none", "recipe", "goods", "service"}, in.Template) {
		return nil, ErrValidation("unknown template")
	}
	if err := a.checkTrainingCategory(ctx, a.DB, s.merchant, in.CategoryID); err != nil {
		return nil, err
	}
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		draft := `{"steps": []}`
		if in.Template != "none" {
			// a template's boxes (§5.2)
			var lang string
			if err := tx.QueryRow(ctx, `SELECT menu_lang FROM branches WHERE id=$1`, branchID).Scan(&lang); err != nil {
				return err
			}
			steps, err := templateSteps(ctx, tx, in.Template, lang, nil)
			if err != nil {
				return err
			}
			b, _ := json.Marshal(trainingDoc{Steps: steps})
			draft = string(b)
		} else if in.Start == "steps" {
			// the first page's boxes are there to fill in (§5.1)
			var sid int64
			if err := tx.QueryRow(ctx, `SELECT nextval('training_step_ids')`).Scan(&sid); err != nil {
				return err
			}
			b, _ := json.Marshal(trainingDoc{Steps: []TrainingStep{{ID: sid}}})
			draft = string(b)
		}
		id, err = insertTrainingManual(ctx, tx, s, branchID, u.ID, newManual{category: in.CategoryID, title: title, start: in.Start,
			template: in.Template, draft: draft})
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.TrainingManual(ctx, u, branchID, id)
}

// newManual is a manual being begun: in the library, from a template.
type newManual struct {
	category                      *int64
	title, start, template, draft string
	from                          *int64 // the platform's template it is a copy of
}

// insertTrainingManual adds a draft manual that applies to every store of
// the merchant when the person manages them all, else to those they manage.
func insertTrainingManual(ctx context.Context, tx pgx.Tx, s *trainingScope, branchID, by int64, m newManual) (int64, error) {
	all := s.manages(nil, true)
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO training_manuals (merchant_id, branch_id, category_id, title, start, template, draft, all_branches,
			owner_id, created_by, from_template) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$9,$10) RETURNING id`,
		s.merchant, branchID, m.category, m.title, m.start, m.template, m.draft, all, by, m.from).Scan(&id); err != nil {
		return 0, err
	}
	if !all {
		_, err := tx.Exec(ctx, `INSERT INTO training_manual_branches (manual_id, branch_id) SELECT $1, unnest($2::bigint[])`, id, s.manage)
		return id, err
	}
	return id, nil
}

var errForbiddenTraining = Err(http.StatusForbidden, "FORBIDDEN", "only those who manage every store a manual applies to may change it")

func (a *App) checkTrainingCategory(ctx context.Context, q Querier, merchant int64, id *int64) error {
	if id == nil {
		return nil
	}
	var ok bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM training_categories WHERE id=$1 AND merchant_id=$2)`, *id, merchant).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return ErrValidation("unknown category")
	}
	return nil
}

// SaveTrainingManual saves the editor's draft (§6.8: the published manual is
// changed in its draft, and staff read the published one until it is
// published again). The title, the category, the stores and who may read it
// count at once.
func (a *App) SaveTrainingManual(ctx context.Context, u *User, branchID, id int64, in TrainingInput) (*TrainingManual, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	title, err := cleanTrainingText(in.Title, trainingTitleMax, "the title")
	if err != nil {
		return nil, err
	}
	if title == "" {
		return nil, ErrValidation("the manual needs a title")
	}
	rules, err := checkRules(in.Rules)
	if err != nil {
		return nil, err
	}
	if rules, err = checkRuleRefs(ctx, a.DB, s.merchant, rules); err != nil {
		return nil, err
	}
	if !in.AllBranches {
		in.Branches = slices.Compact(slices.Sorted(slices.Values(in.Branches)))
		if len(in.Branches) == 0 {
			return nil, ErrValidation("a manual applies to at least one store")
		}
		for _, b := range in.Branches {
			if !slices.Contains(s.all, b) {
				return nil, ErrValidation("unknown store")
			}
		}
	}
	// the person must manage the stores it applies to, before and after
	if !s.manages(in.Branches, in.AllBranches) {
		return nil, errForbiddenTraining
	}
	translate := false
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := a.manualFor(ctx, tx, s, id, true)
		if err != nil {
			return err
		}
		if !m.Editable {
			return errForbiddenTraining
		}
		if m.DeletedAt != nil {
			return ErrInvalidState("the manual is in the trash")
		}
		if in.Rev != 0 && in.Rev != m.Rev {
			return errTrainingChanged
		}
		known, asked := map[int64]bool{}, map[int64]bool{}
		for _, st := range m.Steps {
			known[st.ID] = true
		}
		if m.Quiz != nil {
			for _, x := range m.Quiz.Questions {
				asked[x.ID] = true
			}
		}
		// a published step or question keeps its id when it comes back, and
		// one of a version put back in the draft (§6.8)
		rows, err := tx.Query(ctx, `SELECT published FROM training_manuals WHERE id=$1 AND published IS NOT NULL
			UNION ALL SELECT doc FROM training_versions WHERE manual_id=$1`, id)
		if err != nil {
			return err
		}
		docs, err := pgx.CollectRows(rows, pgx.RowTo[[]byte])
		if err != nil {
			return err
		}
		for _, raw := range docs {
			var doc trainingDoc
			_ = json.Unmarshal(raw, &doc)
			for _, st := range doc.Steps {
				known[st.ID] = true
			}
			if doc.Quiz != nil {
				for _, x := range doc.Quiz.Questions {
					asked[x.ID] = true
				}
			}
		}
		steps, err := a.checkSteps(ctx, tx, in.Steps, known)
		if err != nil {
			return err
		}
		quiz, err := a.checkQuiz(ctx, tx, in.Quiz, asked)
		if err != nil {
			return err
		}
		quizSteps(quiz, steps)
		if err := checkTrainingFiles(ctx, tx, s.merchant, steps); err != nil {
			return err
		}
		if err := checkQuizFiles(ctx, tx, s.merchant, quiz); err != nil {
			return err
		}
		if in.ReviewMonths != nil && *in.ReviewMonths == 0 {
			in.ReviewMonths = nil
		}
		if in.ReviewMonths != nil && !slices.Contains([]int{3, 6, 12}, *in.ReviewMonths) {
			return ErrValidation("a manual is asked about every 3, 6 or 12 months")
		}
		if err := a.checkTrainingCategory(ctx, tx, s.merchant, in.CategoryID); err != nil {
			return err
		}
		owner := m.OwnerID
		if in.OwnerID != nil {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_branch_roles r JOIN branches b ON b.id = r.branch_id
				WHERE r.user_id=$1 AND b.merchant_id=$2 AND r.role <> 'staff')`, *in.OwnerID, s.merchant).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return ErrValidation("the person in charge works in the back office of one of the stores")
			}
			owner = in.OwnerID
		}
		draft, _ := json.Marshal(trainingDoc{Steps: steps, Quiz: quiz, Signoff: in.Signoff})
		var changed bool
		// the months changed, the next question is that far from today
		if err := tx.QueryRow(ctx, `UPDATE training_manuals m SET title=$2, category_id=$3, draft=$4, all_branches=$5, see_all=$6, owner_id=$7,
				draft_changed = (version > 0 AND published IS DISTINCT FROM $4::jsonb), updated_at=clock_timestamp(),
				review_due = CASE WHEN $8::int IS NULL THEN NULL
					WHEN m.review_months IS NOT DISTINCT FROM $8 THEN m.review_due
					WHEN m.version > 0 THEN (now() AT TIME ZONE b.timezone)::date + make_interval(months => $8) ELSE NULL END,
				review_months = $8
			FROM branches b WHERE b.id = m.branch_id AND m.id=$1 RETURNING m.draft_changed`,
			id, title, in.CategoryID, draft, in.AllBranches, in.SeeAll, owner, in.ReviewMonths).Scan(&changed); err != nil {
			return err
		}
		translate = m.Status == "published" && m.Title != title
		if _, err := tx.Exec(ctx, `DELETE FROM training_manual_branches WHERE manual_id=$1`, id); err != nil {
			return err
		}
		if !in.AllBranches {
			if _, err := tx.Exec(ctx, `INSERT INTO training_manual_branches (manual_id, branch_id) SELECT $1, unnest($2::bigint[])`, id, in.Branches); err != nil {
				return err
			}
		}
		if err := saveTrainingRules(ctx, tx, id, rules); err != nil {
			return err
		}
		// who has to learn it may have changed (§6.3)
		if m.Status == "published" {
			_, err = a.syncTrainingDue(ctx, tx, s.merchant)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	if translate {
		a.queueTrainingTranslate(ctx, id)
	}
	return a.TrainingManual(ctx, u, branchID, id)
}

// PublishTrainingManual makes the draft what staff read (§6.8): a new version
// when it changed, or the manual back on when it was switched off.
func (a *App) PublishTrainingManual(ctx context.Context, u *User, branchID, id int64) (*TrainingManual, error) {
	return a.PublishTrainingManualWith(ctx, u, branchID, id, TrainingPublishInput{})
}

// TrainingPublishInput is what the publish window asks.
type TrainingPublishInput struct {
	// a manual on goods published for the first time becomes a must for
	// those who make the goods, within a week (Q7), unless this is false
	AutoMust *bool `json:"auto_must"`
	// an important update (§6.8, Q13): those who learned it read the steps
	// changed again; Note says what changed; Resign asks the trainer to
	// check them again
	Major  bool   `json:"major"`
	Note   string `json:"note"`
	Resign bool   `json:"resign"`
}

// PublishTrainingManualWith publishes with the choices of the publish window.
func (a *App) PublishTrainingManualWith(ctx context.Context, u *User, branchID, id int64, in TrainingPublishInput) (*TrainingManual, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := a.manualFor(ctx, tx, s, id, true)
		if err != nil {
			return err
		}
		if !m.Editable {
			return errForbiddenTraining
		}
		if m.DeletedAt != nil {
			return ErrInvalidState("the manual is in the trash")
		}
		if len(m.Steps) == 0 {
			return ErrValidation("the manual has no steps yet")
		}
		if err := quizReady(m.Quiz); err != nil {
			return err
		}
		bump := m.Version == 0 || m.DraftChanged
		note, err := cleanTrainingText(in.Note, trainingNoteMax, "what changed")
		if err != nil {
			return err
		}
		major := in.Major && bump && m.Version > 0
		if major && note == "" {
			return ErrValidation("say in a line what changed")
		}
		var prev trainingDoc
		if m.Version > 0 {
			if prev, _, err = publishedTraining(ctx, tx, id); err != nil {
				return err
			}
		}
		changed := []int64{}
		if m.Version > 0 {
			changed = changedSteps(prev.Steps, m.Steps)
		}
		quizChanged := m.Version > 0 && !sameQuiz(prev.Quiz, m.Quiz)
		if major && len(changed) == 0 && !quizChanged {
			return ErrD(http.StatusUnprocessableEntity, "TRAINING_NOTHING_CHANGED", "no step or question changed: publish it as a small change", nil)
		}
		files, err := a.trainingFileInfos(ctx, tx, s.merchant, stepFiles(m.Steps))
		if err != nil {
			return err
		}
		for i, st := range m.Steps {
			if st.Title == "" && st.Media == nil {
				return ErrD(http.StatusUnprocessableEntity, "TRAINING_EMPTY_STEP", "a step has neither a title nor a picture", map[string]int{"step": i + 1})
			}
			if st.Media == nil || st.Media.Kind == "pair" {
				continue
			}
			f := files[st.Media.File]
			// a PDF that could not be made pages is replaced, not waited for
			// (review 5b80f72 B17b-9)
			if f.State == "failed" {
				return ErrD(http.StatusUnprocessableEntity, "TRAINING_FILE_FAILED", "a video or document could not be used, replace it", map[string]int{"step": i + 1})
			}
			if st.Media.Kind == "pdf" || f.State == "processing" {
				return ErrD(http.StatusConflict, "TRAINING_PROCESSING", "a video or document is still being processed", map[string]int{"step": i + 1})
			}
			if f.State != "ready" {
				return ErrD(http.StatusUnprocessableEntity, "TRAINING_FILE_FAILED", "a video or document could not be used, replace it", map[string]int{"step": i + 1})
			}
		}
		_, err = tx.Exec(ctx, `UPDATE training_manuals m SET status='published',
				version = CASE WHEN version = 0 OR draft_changed THEN version + 1 ELSE version END,
				published = draft, draft_changed = false,
				published_at = CASE WHEN version = 0 OR draft_changed THEN now() ELSE published_at END, updated_at=clock_timestamp(),
				review_due = CASE WHEN review_months IS NOT NULL AND (version = 0 OR draft_changed)
					THEN (now() AT TIME ZONE b.timezone)::date + make_interval(months => review_months) ELSE review_due END
			FROM branches b WHERE b.id = m.branch_id AND m.id=$1`, id)
		if err != nil {
			return err
		}
		if bump {
			doc := trainingDoc{Steps: m.Steps, Quiz: m.Quiz, Signoff: m.Signoff}
			if err := recordTrainingVersion(ctx, tx, id, m.Version+1, u.ID, major, note, doc, changed); err != nil {
				return err
			}
			switch {
			case major:
				if err := a.trainingMajor(ctx, tx, id, m.Title, note, changed, in.Resign && m.Signoff, quizChanged); err != nil {
					return err
				}
			case quizChanged:
				// a small change keeps who learned it; the others take the new quiz
				if _, err := tx.Exec(ctx, `UPDATE training_progress SET quiz_ok = false WHERE manual_id=$1 AND done_at IS NULL`, id); err != nil {
					return err
				}
			}
			if gone := changedQuestions(prev.Quiz, m.Quiz); len(gone) > 0 {
				if _, err := tx.Exec(ctx, `DELETE FROM training_quiz_misses WHERE manual_id=$1 AND question_id = ANY($2)`, id, gone); err != nil {
					return err
				}
			}
		}
		if m.Version == 0 && (in.AutoMust == nil || *in.AutoMust) && !slices.ContainsFunc(m.Rules, func(r TrainingRule) bool { return r.Must }) {
			more, err := goodsMustRules(ctx, tx, id)
			if err != nil {
				return err
			}
			if len(more) > 0 {
				if err := saveTrainingRules(ctx, tx, id, append(m.Rules, more...)); err != nil {
					return err
				}
			}
		}
		_, err = a.syncTrainingDue(ctx, tx, s.merchant)
		return err
	})
	if err != nil {
		return nil, err
	}
	a.queueTrainingTranslate(ctx, id)
	return a.TrainingManual(ctx, u, branchID, id)
}

func stepFiles(steps []TrainingStep) []int64 {
	out := []int64{}
	for _, st := range steps {
		if st.Media != nil {
			out = append(out, st.Media.File)
			if st.Media.Wrong != 0 {
				out = append(out, st.Media.Wrong)
			}
		}
	}
	return out
}

// queueTrainingTranslate has the manual's words translated with the rest of
// the store's (§11): they are among what menuFields lists.
func (a *App) queueTrainingTranslate(ctx context.Context, id int64) {
	var branch int64
	if err := a.DB.QueryRow(ctx, `SELECT branch_id FROM training_manuals WHERE id=$1`, id).Scan(&branch); err == nil {
		_ = a.QueueTranslate(ctx, branch, false)
	}
}

// SetTrainingManualState switches a manual off (staff no longer see it; what
// they read is kept), deletes one that is off (to the trash, §5.5) or brings
// one back from the trash (off).
func (a *App) SetTrainingManualState(ctx context.Context, u *User, branchID, id int64, action string) (*TrainingManual, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := a.manualFor(ctx, tx, s, id, true)
		if err != nil {
			return err
		}
		if !m.Editable {
			return errForbiddenTraining
		}
		switch action {
		case "off":
			if m.DeletedAt != nil {
				return ErrInvalidState("the manual is in the trash")
			}
			// a draft never published goes straight to the trash when deleted;
			// switching it off means nothing
			if m.Status != "published" {
				return ErrInvalidState("only a published manual is switched off")
			}
			_, err = tx.Exec(ctx, `UPDATE training_manuals SET status='off', updated_at=clock_timestamp() WHERE id=$1`, id)
		case "delete":
			if m.Status == "published" {
				return ErrInvalidState("switch the manual off before deleting it")
			}
			if m.DeletedAt != nil {
				return nil
			}
			_, err = tx.Exec(ctx, `UPDATE training_manuals SET status = CASE WHEN version = 0 THEN 'off' ELSE status END,
				published = coalesce(published, draft), deleted_at=now(), updated_at=clock_timestamp() WHERE id=$1`, id)
			// it stays on its goods, to come back to them: a manual in the
			// trash is not counted among a good's three (review 5b80f72
			// B17b-4; liveItemLinks) and is listed on none
		case "restore":
			if m.DeletedAt == nil {
				return nil
			}
			// back on the goods it was on (review 21f1e0c B17a…B22a-6: it
			// came back on none, and the people who make them were no longer
			// asked to read it), except those that have their three since
			if _, err = tx.Exec(ctx, `DELETE FROM training_item_links l WHERE l.manual_id=$1 AND `+liveItemLinks+` >= $2`, id, trainingItemMax); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `UPDATE training_manuals SET deleted_at=NULL,
				status = CASE WHEN version = 0 THEN 'draft' ELSE 'off' END,
				published = CASE WHEN version = 0 THEN NULL ELSE published END, updated_at=clock_timestamp() WHERE id=$1`, id)
		default:
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		// a manual switched off is no one's must any more (§6.3)
		_, err = a.syncTrainingDue(ctx, tx, s.merchant)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.TrainingManual(ctx, u, branchID, id)
}

// CopyTrainingManual makes a draft that is a copy of a manual's draft, with
// the same files (§6.2).
func (a *App) CopyTrainingManual(ctx context.Context, u *User, branchID, id int64) (*TrainingManual, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(s.manage, branchID) {
		return nil, errForbiddenTraining
	}
	var nid int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := a.manualFor(ctx, tx, s, id, false)
		if err != nil {
			return err
		}
		steps := make([]TrainingStep, len(m.Steps))
		for i, st := range m.Steps {
			st.ID = 0
			if st.Media != nil && st.Media.Kind == "pdf" {
				st.Media = nil // a PDF still being turned stays with the first
			}
			steps[i] = st
		}
		if steps, err = a.checkSteps(ctx, tx, steps, nil); err != nil {
			return err
		}
		// the copy's steps are new: a question points at the copy of its step
		moved := map[int64]int64{}
		for i, st := range m.Steps {
			moved[st.ID] = steps[i].ID
		}
		var quiz *TrainingQuiz
		if m.Quiz != nil {
			q := *m.Quiz
			q.Questions = slices.Clone(q.Questions)
			for i := range q.Questions {
				q.Questions[i].ID = 0
				q.Questions[i].Step = moved[q.Questions[i].Step]
			}
			if quiz, err = a.checkQuiz(ctx, tx, &q, nil); err != nil {
				return err
			}
		}
		draft, _ := json.Marshal(trainingDoc{Steps: steps, Quiz: quiz, Signoff: m.Signoff})
		title := firstRunes(m.Title, trainingTitleMax-4) + " (2)"
		all := s.manages(nil, true) && m.AllBranches
		if err := tx.QueryRow(ctx, `INSERT INTO training_manuals (merchant_id, branch_id, category_id, title, start, template, draft,
				all_branches, see_all, owner_id, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$10) RETURNING id`,
			s.merchant, branchID, m.CategoryID, title, m.Start, m.Template, draft, all, m.SeeAll, u.ID).Scan(&nid); err != nil {
			return err
		}
		if !all {
			branches := m.Branches
			if m.AllBranches {
				branches = s.manage
			}
			mine := []int64{}
			for _, b := range branches {
				if slices.Contains(s.manage, b) {
					mine = append(mine, b)
				}
			}
			if _, err := tx.Exec(ctx, `INSERT INTO training_manual_branches (manual_id, branch_id) SELECT $1, unnest($2::bigint[])`, nid, mine); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `INSERT INTO training_rules (manual_id, target, ref, must, due_days, due_date)
			SELECT $2, target, ref, must, due_days, due_date FROM training_rules WHERE manual_id=$1 ORDER BY id`, id, nid)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.TrainingManual(ctx, u, branchID, nid)
}

// ---- categories and settings ----

// SaveTrainingCategory adds a shelf (id 0) or renames one.
func (a *App) SaveTrainingCategory(ctx context.Context, u *User, branchID, id int64, name string) (*TrainingCategory, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(s.manage, branchID) {
		return nil, errForbiddenTraining
	}
	if name, err = cleanTrainingText(name, 20, "the name"); err != nil {
		return nil, err
	}
	if name == "" {
		return nil, ErrValidation("the category needs a name")
	}
	c := &TrainingCategory{ID: id, Name: name}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM merchants WHERE id=$1 FOR UPDATE`, s.merchant); err != nil {
			return err
		}
		var dup bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM training_categories WHERE merchant_id=$1 AND lower(name)=lower($2) AND id <> $3)`,
			s.merchant, name, id).Scan(&dup); err != nil {
			return err
		}
		if dup {
			return Err(http.StatusConflict, "DUPLICATE", "there is a category of that name")
		}
		if id == 0 {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM training_categories WHERE merchant_id=$1`, s.merchant).Scan(&n); err != nil {
				return err
			}
			if n >= trainingCategoryMax {
				return ErrValidation("at most " + strconv.Itoa(trainingCategoryMax) + " categories")
			}
			return tx.QueryRow(ctx, `INSERT INTO training_categories (merchant_id, branch_id, name, sort) VALUES ($1,$2,$3,$4) RETURNING id`,
				s.merchant, branchID, name, n).Scan(&c.ID)
		}
		tag, err := tx.Exec(ctx, `UPDATE training_categories SET name=$3 WHERE id=$1 AND merchant_id=$2`, id, s.merchant, name)
		if err == nil && tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	_ = a.QueueTranslate(ctx, branchID, false)
	return c, nil
}

// DeleteTrainingCategory removes a shelf; its manuals stay, on no shelf.
func (a *App) DeleteTrainingCategory(ctx context.Context, u *User, branchID, id int64) error {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return err
	}
	if !slices.Contains(s.manage, branchID) {
		return errForbiddenTraining
	}
	tag, err := a.DB.Exec(ctx, `DELETE FROM training_categories WHERE id=$1 AND merchant_id=$2`, id, s.merchant)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// SetTrainingWatermark switches the watermark on what staff read (§13, Q14):
// the owner's to decide.
func (a *App) SetTrainingWatermark(ctx context.Context, u *User, branchID int64, on bool) error {
	if u.RoleIn(branchID) != "owner" {
		return Err(http.StatusForbidden, "OWNER_ONLY", "only the owner can do this")
	}
	_, err := a.DB.Exec(ctx, `UPDATE merchants SET training_watermark=$2 WHERE id = (SELECT merchant_id FROM branches WHERE id=$1)`, branchID, on)
	return err
}

// TrainingView is a person's reading of a manual on a day (§6.5).
type TrainingView struct {
	UserID  int64     `json:"user_id"`
	Name    string    `json:"name"`
	Day     string    `json:"day"`
	Steps   int       `json:"steps"`
	Seconds int       `json:"seconds"`
	FirstAt time.Time `json:"first_at"`
	LastAt  time.Time `json:"last_at"`
}

// TrainingViews is who read a manual, a day a line, latest first, for a year.
func (a *App) TrainingViews(ctx context.Context, u *User, branchID, id int64) ([]TrainingView, error) {
	s, err := a.trainingScopeFor(ctx, u, branchID)
	if err != nil {
		return nil, err
	}
	if _, err := a.manualFor(ctx, a.DB, s, id, false); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT v.user_id, coalesce(u.display_name, ''), to_char(v.day, 'YYYY-MM-DD'), cardinality(v.seen), v.seconds,
			v.first_at, v.last_at
		FROM training_views v LEFT JOIN users u ON u.id = v.user_id
		WHERE v.manual_id=$1 AND v.day > current_date - 366 ORDER BY v.day DESC, v.last_at DESC LIMIT 1000`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TrainingView{}
	for rows.Next() {
		var v TrainingView
		if err := rows.Scan(&v.UserID, &v.Name, &v.Day, &v.Steps, &v.Seconds, &v.FirstAt, &v.LastAt); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// TrainingClean empties the trash of manuals after 30 days, forgets views
// after a year, and removes files no manual shows any more (§5.5, §6.5).
func (a *App) TrainingClean(ctx context.Context) (int, error) {
	tag, err := a.DB.Exec(ctx, `DELETE FROM training_manuals WHERE deleted_at < now() - make_interval(days => $1)`, trainingTrashDays)
	if err != nil {
		return 0, err
	}
	n := int(tag.RowsAffected())
	if _, err := a.DB.Exec(ctx, `DELETE FROM training_views WHERE day < current_date - 366`); err != nil {
		return n, err
	}
	// a file is in use while a manual (its draft or what was published, in
	// the trash too) shows it or one of its pages; a day's grace for one
	// just uploaded and not saved yet
	// (the wrong picture of a pair too)
	// (the versions kept, and the quiz's pictures, too)
	tag, err = a.DB.Exec(ctx, `WITH docs AS (
			SELECT draft AS d FROM training_manuals
			UNION ALL SELECT published FROM training_manuals WHERE published IS NOT NULL
			UNION ALL SELECT doc FROM training_versions),
		steps AS (SELECT st FROM docs, jsonb_array_elements(coalesce(d->'steps', '[]'::jsonb)) st),
		used AS (
			SELECT (st->'media'->>'file')::bigint AS id FROM steps WHERE st->'media'->>'file' IS NOT NULL
			UNION
			SELECT (st->'media'->>'wrong')::bigint FROM steps WHERE st->'media'->>'wrong' IS NOT NULL
			UNION
			SELECT (q->>'picture')::bigint FROM docs, jsonb_array_elements(coalesce(d->'quiz'->'questions', '[]'::jsonb)) q
			WHERE q->>'picture' IS NOT NULL
			UNION
			-- the pictures of the question bank's own (docs/TRAINING_EXAM_DESIGN.md §5)
			SELECT picture FROM training_bank_questions WHERE picture IS NOT NULL
			UNION
			-- and of the questions as exams asked them (§7.4)
			SELECT (q->>'picture')::bigint FROM training_exam_tries x, jsonb_array_elements(x.paper) q WHERE q->>'picture' IS NOT NULL)
		DELETE FROM training_files f WHERE f.parent_id IS NULL AND f.created_at < now() - interval '1 day'
			AND NOT EXISTS (SELECT 1 FROM used WHERE used.id = f.id)
			AND NOT EXISTS (SELECT 1 FROM training_files c JOIN used ON used.id = c.id WHERE c.parent_id = f.id)`)
	if err != nil {
		return n, err
	}
	return n + int(tag.RowsAffected()), nil
}

// saveTrainingRules puts the rules in place of the manual's, each keeping
// the day it was first set: new staff are those who join after it (§6.3).
func saveTrainingRules(ctx context.Context, tx pgx.Tx, id int64, rules []TrainingRule) error {
	rows, err := tx.Query(ctx, `DELETE FROM training_rules WHERE manual_id=$1 RETURNING target, ref, must, created_at`, id)
	if err != nil {
		return err
	}
	set := map[string]time.Time{}
	for rows.Next() {
		var target, ref string
		var must bool
		var at time.Time
		if err := rows.Scan(&target, &ref, &must, &at); err != nil {
			rows.Close()
			return err
		}
		set[target+"|"+ref+"|"+strconv.FormatBool(must)] = at
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range rules {
		var at *time.Time
		if t, ok := set[r.Target+"|"+r.Ref+"|"+strconv.FormatBool(r.Must)]; ok {
			at = &t
		}
		if _, err := tx.Exec(ctx, `INSERT INTO training_rules (manual_id, target, ref, must, due_days, due_date, created_at)
			VALUES ($1,$2,$3,$4,$5,$6::date, coalesce($7, now()))`, id, r.Target, r.Ref, r.Must, r.Due, r.DueDate, at); err != nil {
			return err
		}
	}
	return nil
}
