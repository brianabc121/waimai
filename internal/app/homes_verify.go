package app

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// 产权核验 (FY59) and 执照核对 (FY56, FY60): docs/HOMES_DESIGN.md §23.10.
//
// A lister sends the papers of a home, one photo at a time into a draft and
// then all at once; a person of the platform looks at them, and the home
// carries the mark for 180 days (产权已核验 · 12 月 20 日), till where it is
// changes. The papers are sealed (vault purpose house_doc), seen only by the
// platform, each look written down, and deleted 30 days after it decided.

const (
	// HouseCheckFilesMax: at most this many photos to one asking
	HouseCheckFilesMax = 8
	// housePapersDays: how long a mark lasts (FY59)
	housePapersDays = 180
	// houseCheckForgetDays: the papers are deleted this long after the decision
	houseCheckForgetDays = 30
)

// houseCheckedSQL: a home (h) carries a mark (已核验, FY5, FY61): its papers
// looked at within 180 days, its store's or its agent's number checked
// within the year, or three visitors or more said it is as listed and none
// said worse (FY40).
var houseCheckedSQL = `(h.papers_ok_at > now() - make_interval(days => ` + strconv.Itoa(housePapersDays) + `) OR (h.seen_same >= 3 AND h.seen_bad = 0)
	OR EXISTS (SELECT 1 FROM house_licenses hl WHERE (hl.brand_id = h.brand_id OR hl.user_id = h.agent_user_id)
		AND hl.checked_at > now() - interval '365 days'))`

// houseCheckKinds are what a lister may send: a person the title and the
// owner's ID, or for a sublet the lease and the owner's yes; a store the
// title, or its exclusive mandate.
func houseCheckKinds(store bool) []string {
	if store {
		return []string{"title", "mandate"}
	}
	return []string{"title", "lease"}
}

var (
	errHouseCheckWaiting = Err(http.StatusConflict, "HOUSE_CHECK_WAITING", "the papers wait for the platform: take them back first")
	errHouseCheckNone    = Err(http.StatusNotFound, "HOUSE_CHECK_NOT_FOUND", "no papers are being sent")
	errHouseCheckFull    = Err(http.StatusUnprocessableEntity, "HOUSE_CHECK_FULL", fmt.Sprintf("at most %d photos", HouseCheckFilesMax))
	errHouseCheckEmpty   = Err(http.StatusUnprocessableEntity, "HOUSE_CHECK_EMPTY", "add a photo of the papers first")
	errHouseCheckDone    = Err(http.StatusConflict, "HOUSE_CHECK_DECIDED", "the platform has decided this already")
	errHouseCheckGone    = Err(http.StatusGone, "HOUSE_CHECK_FILES_GONE", "the papers were deleted")
)

// HouseCheck is where a home's papers are, as its lister sees it: the last
// asking, and the mark the home carries.
type HouseCheck struct {
	// the home: its code and its title
	Code  string `json:"code"`
	Title string `json:"title"`
	// Status: none, draft (photos being added), pending, ok, refused
	Status    string     `json:"status"`
	Kind      string     `json:"kind,omitempty"`
	Note      string     `json:"note,omitempty"`
	Files     []int      `json:"files"`
	Reason    string     `json:"reason,omitempty"`
	SentAt    *time.Time `json:"sent_at,omitempty"`
	DecidedAt *time.Time `json:"decided_at,omitempty"`
	// the mark: of which papers, since when, till when
	Papers *HousePapers `json:"papers,omitempty"`
	// Kinds: what this lister may send
	Kinds []string `json:"kinds"`
	Max   int      `json:"max"`
}

// HousePapers is a home's mark (FY59): the platform looked at its title
// (title), the lease and the owner's yes (lease), the store's exclusive
// mandate (mandate), on At; it lasts till Until.
type HousePapers struct {
	Kind  string    `json:"kind"`
	At    time.Time `json:"at"`
	Until time.Time `json:"until"`
}

// papersOf is the mark from what a row holds: none once it ran out.
func papersOf(at *time.Time, kind string) *HousePapers {
	if at == nil || kind == "" {
		return nil
	}
	until := at.Add(housePapersDays * 24 * time.Hour)
	if !until.After(time.Now()) {
		return nil
	}
	return &HousePapers{Kind: kind, At: *at, Until: until}
}

// houseCheckHome finds a lister's home that papers may be sent for (not
// taken down nor deleted), locked.
func houseCheckHome(ctx context.Context, q Querier, by houseBy, code string, lock bool) (int64, error) {
	if !houseCodeOK(code) {
		return 0, errHouseNotFound
	}
	col, who := by.owner()
	var id int64
	var status string
	sql := `SELECT id, status FROM house_listings WHERE code=$1 AND ` + col + `=$2`
	if lock {
		sql += ` FOR UPDATE`
	}
	err := q.QueryRow(ctx, sql, strings.ToUpper(code), who).Scan(&id, &status)
	if isNoRows(err) || status == "removed" || status == "deleted" {
		return 0, errHouseNotFound
	}
	return id, err
}

func (a *App) houseCheckOf(ctx context.Context, by houseBy, code string) (*HouseCheck, error) {
	id, err := houseCheckHome(ctx, a.DB, by, code, false)
	if err != nil {
		return nil, err
	}
	return houseCheckView(ctx, a.DB, by, id)
}

func houseCheckView(ctx context.Context, q Querier, by houseBy, houseID int64) (*HouseCheck, error) {
	out := &HouseCheck{Status: "none", Files: []int{}, Kinds: houseCheckKinds(by.store()), Max: HouseCheckFilesMax}
	var at *time.Time
	var kind string
	if err := q.QueryRow(ctx, `SELECT code, title, papers_ok_at, papers_kind FROM house_listings WHERE id=$1`, houseID).
		Scan(&out.Code, &out.Title, &at, &kind); err != nil {
		return nil, err
	}
	out.Papers = papersOf(at, kind)
	var checkID int64
	err := q.QueryRow(ctx, `SELECT id, status, kind, note, reason, sent_at, decided_at FROM house_checks WHERE house_id=$1 ORDER BY id DESC LIMIT 1`, houseID).
		Scan(&checkID, &out.Status, &out.Kind, &out.Note, &out.Reason, &out.SentAt, &out.DecidedAt)
	if isNoRows(err) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := q.Query(ctx, `SELECT n FROM house_check_files WHERE check_id=$1 ORDER BY n`, checkID)
	if err != nil {
		return nil, err
	}
	if out.Files, err = pgx.CollectRows(rows, pgx.RowTo[int]); err != nil {
		return nil, err
	}
	if out.Files == nil {
		out.Files = []int{}
	}
	return out, nil
}

// houseCheckWhat names a photo of the papers for the vault.
func houseCheckWhat(token string) string { return fileWhat("house_check_files", "image", token) }

// addHouseCheckFile adds a photo of the papers (a JPEG the browser shrank)
// to the draft, which it begins.
func (a *App) addHouseCheckFile(ctx context.Context, by houseBy, code string, up Upload) (*HouseCheck, error) {
	if up.Token != "" {
		return nil, errChatFileHere // sealed here, never put in the bucket by the browser
	}
	if !isJPEG(up.Data, ProofMaxBytes) {
		return nil, ErrValidation("the photo must be a JPEG of at most 600 KB")
	}
	if _, err := houseCheckHome(ctx, a.DB, by, code, false); err != nil {
		return nil, err
	}
	token := newUploadToken()
	k, err := a.fileKeyOf(ctx, "house_doc")
	if err != nil {
		return nil, err
	}
	f, err := a.keepChatFile(ctx, k, "house_doc", up, by.BranchID, houseCheckWhat(token))
	if err != nil {
		return nil, err
	}
	var out *HouseCheck
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		houseID, err := houseCheckHome(ctx, tx, by, code, true)
		if err != nil {
			return err
		}
		var checkID int64
		var status string
		err = tx.QueryRow(ctx, `SELECT id, status FROM house_checks WHERE house_id=$1 AND status IN ('draft', 'pending')`, houseID).Scan(&checkID, &status)
		switch {
		case isNoRows(err):
			if err := tx.QueryRow(ctx, `INSERT INTO house_checks (house_id, customer_id, branch_id, user_id, kind)
				VALUES ($1, nullif($2, 0), nullif($3, 0), nullif($4, 0), $5) RETURNING id`,
				houseID, by.CustomerID, by.BranchID, by.UserID, houseCheckKinds(by.store())[0]).Scan(&checkID); err != nil {
				return err
			}
		case err != nil:
			return err
		case status == "pending":
			return errHouseCheckWaiting
		}
		// the first number free: a photo taken out leaves its place
		var n int
		if err := tx.QueryRow(ctx, `SELECT coalesce(min(g), 0) FROM generate_series(1, $2::int) g
			WHERE NOT EXISTS (SELECT 1 FROM house_check_files f WHERE f.check_id = $1 AND f.n = g)`, checkID, HouseCheckFilesMax).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return errHouseCheckFull
		}
		if _, err := tx.Exec(ctx, `INSERT INTO house_check_files (token, check_id, n, image, object) VALUES ($1, $2, $3, $4, $5)`,
			token, checkID, n, f.Data, f.Object); err != nil {
			return err
		}
		out, err = houseCheckView(ctx, tx, by, houseID)
		return err
	})
	return out, err
}

// dropHouseCheckFile takes a photo out of the draft.
func (a *App) dropHouseCheckFile(ctx context.Context, by houseBy, code string, n int) (*HouseCheck, error) {
	var out *HouseCheck
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		houseID, err := houseCheckHome(ctx, tx, by, code, true)
		if err != nil {
			return err
		}
		var checkID int64
		var status string
		err = tx.QueryRow(ctx, `SELECT id, status FROM house_checks WHERE house_id=$1 AND status IN ('draft', 'pending')`, houseID).Scan(&checkID, &status)
		if isNoRows(err) {
			return errHouseCheckNone
		}
		if err != nil {
			return err
		}
		if status == "pending" {
			return errHouseCheckWaiting
		}
		if _, err := tx.Exec(ctx, `DELETE FROM house_check_files WHERE check_id=$1 AND n=$2`, checkID, n); err != nil {
			return err
		}
		out, err = houseCheckView(ctx, tx, by, houseID)
		return err
	})
	return out, err
}

// HouseCheckIn is what is said with the papers.
type HouseCheckIn struct {
	Kind string `json:"kind"`
	Note string `json:"note"`
}

// sendHouseCheck sends the draft to the platform.
func (a *App) sendHouseCheck(ctx context.Context, by houseBy, code string, in HouseCheckIn) (*HouseCheck, error) {
	if !slices.Contains(houseCheckKinds(by.store()), in.Kind) {
		return nil, ErrValidation("say what the papers are")
	}
	in.Note = strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(in.Note) > 300 {
		return nil, ErrValidation("the note is at most 300 characters")
	}
	var out *HouseCheck
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		houseID, err := houseCheckHome(ctx, tx, by, code, true)
		if err != nil {
			return err
		}
		var checkID int64
		var status string
		var files int
		err = tx.QueryRow(ctx, `SELECT c.id, c.status, (SELECT count(*) FROM house_check_files f WHERE f.check_id = c.id)
			FROM house_checks c WHERE c.house_id=$1 AND c.status IN ('draft', 'pending')`, houseID).Scan(&checkID, &status, &files)
		switch {
		case isNoRows(err):
			return errHouseCheckEmpty
		case err != nil:
			return err
		case status == "pending":
			return errHouseCheckWaiting
		case files == 0:
			return errHouseCheckEmpty
		}
		if _, err := tx.Exec(ctx, `UPDATE house_checks SET status='pending', kind=$2, note=$3, sent_at=now(), user_id=coalesce(nullif($4, 0), user_id)
			WHERE id=$1`, checkID, in.Kind, in.Note, by.UserID); err != nil {
			return err
		}
		out, err = houseCheckView(ctx, tx, by, houseID)
		return err
	})
	return out, err
}

// dropHouseCheck takes the papers back: the draft, or what waits for the
// platform; they are deleted at once.
func (a *App) dropHouseCheck(ctx context.Context, by houseBy, code string) (*HouseCheck, error) {
	var out *HouseCheck
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		houseID, err := houseCheckHome(ctx, tx, by, code, true)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM house_checks WHERE house_id=$1 AND status IN ('draft', 'pending')`, houseID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errHouseCheckNone
		}
		out, err = houseCheckView(ctx, tx, by, houseID)
		return err
	})
	return out, err
}

// ---- a customer's, a store's ----

// HouseCheckOf is where a customer's home's papers are.
func (a *App) HouseCheckOf(ctx context.Context, customerID int64, code string) (*HouseCheck, error) {
	return a.houseCheckOf(ctx, houseBy{CustomerID: customerID}, code)
}

// AddHouseCheckFile adds a photo of a customer's home's papers.
func (a *App) AddHouseCheckFile(ctx context.Context, customerID int64, code string, up Upload) (*HouseCheck, error) {
	return a.addHouseCheckFile(ctx, houseBy{CustomerID: customerID}, code, up)
}

// DropHouseCheckFile takes a photo out.
func (a *App) DropHouseCheckFile(ctx context.Context, customerID int64, code string, n int) (*HouseCheck, error) {
	return a.dropHouseCheckFile(ctx, houseBy{CustomerID: customerID}, code, n)
}

// SendHouseCheck sends a customer's papers to the platform.
func (a *App) SendHouseCheck(ctx context.Context, customerID int64, code string, in HouseCheckIn) (*HouseCheck, error) {
	return a.sendHouseCheck(ctx, houseBy{CustomerID: customerID}, code, in)
}

// DropHouseCheck takes a customer's papers back.
func (a *App) DropHouseCheck(ctx context.Context, customerID int64, code string) (*HouseCheck, error) {
	return a.dropHouseCheck(ctx, houseBy{CustomerID: customerID}, code)
}

// StoreHouseCheckOf is where a store's home's papers are.
func (a *App) StoreHouseCheckOf(ctx context.Context, branchID int64, code string) (*HouseCheck, error) {
	return a.houseCheckOf(ctx, houseBy{BranchID: branchID}, code)
}

// AddStoreHouseCheckFile adds a photo of a store's home's papers.
func (a *App) AddStoreHouseCheckFile(ctx context.Context, branchID, userID int64, code string, up Upload) (*HouseCheck, error) {
	return a.addHouseCheckFile(ctx, houseBy{BranchID: branchID, UserID: userID}, code, up)
}

// DropStoreHouseCheckFile takes a photo out.
func (a *App) DropStoreHouseCheckFile(ctx context.Context, branchID, userID int64, code string, n int) (*HouseCheck, error) {
	return a.dropHouseCheckFile(ctx, houseBy{BranchID: branchID, UserID: userID}, code, n)
}

// SendStoreHouseCheck sends a store's papers to the platform.
func (a *App) SendStoreHouseCheck(ctx context.Context, branchID, userID int64, code string, in HouseCheckIn) (*HouseCheck, error) {
	return a.sendHouseCheck(ctx, houseBy{BranchID: branchID, UserID: userID}, code, in)
}

// DropStoreHouseCheck takes a store's papers back.
func (a *App) DropStoreHouseCheck(ctx context.Context, branchID, userID int64, code string) (*HouseCheck, error) {
	return a.dropHouseCheck(ctx, houseBy{BranchID: branchID, UserID: userID}, code)
}

// ---- the platform's ----

// AdminHouseCheck is an asking in the platform's list: the home as it is
// listed, beside the photos of its papers.
type AdminHouseCheck struct {
	ID        int64      `json:"id"`
	Kind      string     `json:"kind"`
	Note      string     `json:"note"`
	Status    string     `json:"status"`
	Reason    string     `json:"reason,omitempty"`
	Files     []int      `json:"files"`
	FilesGone bool       `json:"files_gone,omitempty"`
	SentAt    *time.Time `json:"sent_at,omitempty"`
	DecidedAt *time.Time `json:"decided_at,omitempty"`
	Decider   string     `json:"decider,omitempty"`
	// the home
	HouseID  int64  `json:"house_id"`
	Code     string `json:"code"`
	Deal     string `json:"deal"`
	HKind    string `json:"house_kind"`
	Title    string `json:"title"`
	Role     string `json:"role"`
	Building string `json:"building"`
	Tower    string `json:"tower"`
	Street   string `json:"street"`
	Area     string `json:"area"`
	Country  string `json:"country"`
	HStatus  string `json:"house_status"`
	// who asked: a customer, or a store and its member of staff
	Customer int64  `json:"customer_id,omitempty"`
	Nickname string `json:"nickname,omitempty"`
	BranchID int64  `json:"branch_id,omitempty"`
	Store    string `json:"store,omitempty"`
	Staff    string `json:"staff,omitempty"`
	// Before: how many times the platform said no to this home's papers
	Before int `json:"refused_before"`
}

// AdminHouseChecks lists the askings: those waiting (status pending, the
// oldest first), or those decided (ok, refused, the newest first).
func (a *App) AdminHouseChecks(ctx context.Context, status string, offset int) ([]*AdminHouseCheck, error) {
	order := `c.sent_at, c.id`
	switch status {
	case "", "pending":
		status = "pending"
	case "ok", "refused":
		order = `c.decided_at DESC, c.id DESC`
	default:
		return nil, ErrValidation("unknown status")
	}
	rows, err := a.DB.Query(ctx, `SELECT c.id, c.kind, c.note, c.status, c.reason, c.files_gone_at IS NOT NULL, c.sent_at, c.decided_at,
			coalesce(nullif(d.display_name, ''), d.username, ''),
			h.id, h.code, h.deal, h.kind, h.title, h.role, h.building, h.tower, h.street, h.area, h.country_code, h.status,
			coalesce(c.customer_id, 0), coalesce(cu.nickname, ''), coalesce(c.branch_id, 0), coalesce(b.name, ''),
			coalesce(nullif(u.display_name, ''), u.username, ''),
			(SELECT count(*) FROM house_checks o WHERE o.house_id = h.id AND o.status = 'refused' AND o.id < c.id),
			coalesce((SELECT array_agg(f.n::int ORDER BY f.n) FROM house_check_files f WHERE f.check_id = c.id), '{}')
		FROM house_checks c JOIN house_listings h ON h.id = c.house_id
			LEFT JOIN customers cu ON cu.id = c.customer_id LEFT JOIN branches b ON b.id = c.branch_id
			LEFT JOIN users u ON u.id = c.user_id LEFT JOIN users d ON d.id = c.decided_by
		WHERE c.status = $1 ORDER BY `+order+` LIMIT 50 OFFSET $2`, status, max(offset, 0))
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*AdminHouseCheck, error) {
		x := &AdminHouseCheck{}
		var files []int32
		err := r.Scan(&x.ID, &x.Kind, &x.Note, &x.Status, &x.Reason, &x.FilesGone, &x.SentAt, &x.DecidedAt, &x.Decider,
			&x.HouseID, &x.Code, &x.Deal, &x.HKind, &x.Title, &x.Role, &x.Building, &x.Tower, &x.Street, &x.Area, &x.Country, &x.HStatus,
			&x.Customer, &x.Nickname, &x.BranchID, &x.Store, &x.Staff, &x.Before, &files)
		x.Files = make([]int, len(files))
		for i, n := range files {
			x.Files[i] = int(n)
		}
		return x, err
	})
	if list == nil {
		list = []*AdminHouseCheck{}
	}
	return list, err
}

// AdminHouseCheckCount is how many askings wait, for the tab's red number.
func (a *App) AdminHouseCheckCount(ctx context.Context) (int, error) {
	var n int
	err := a.DB.QueryRow(ctx, `SELECT count(*) FROM house_checks WHERE status = 'pending'`).Scan(&n)
	return n, err
}

// AdminHouseCheckFile opens a photo of the papers for the platform; each
// look is written down (docs/SECURITY_DESIGN.md §6).
func (a *App) AdminHouseCheckFile(ctx context.Context, actor AdminActor, id int64, n int) (File, error) {
	var token *string
	var image []byte
	var object *string
	var status string
	var gone bool
	err := a.DB.QueryRow(ctx, `SELECT f.token, f.image, f.object, c.status, c.files_gone_at IS NOT NULL
		FROM house_checks c LEFT JOIN house_check_files f ON f.check_id = c.id AND f.n = $2 WHERE c.id = $1`, id, n).
		Scan(&token, &image, &object, &status, &gone)
	if isNoRows(err) {
		return File{}, errHouseCheckNone
	}
	if err != nil {
		return File{}, err
	}
	if gone {
		return File{}, errHouseCheckGone
	}
	if status == "draft" || token == nil {
		return File{}, ErrNotFound
	}
	if err := adminAudit(ctx, a.DB, actor, "house.check_file_viewed", "house_check", id, map[string]any{"n": n}); err != nil {
		return File{}, err
	}
	return a.chatFileOf(ctx, houseCheckWhat(*token), image, object)
}

// HouseCheckDecision is the platform's word on the papers: ok, or why not.
type HouseCheckDecision struct {
	OK     bool   `json:"ok"`
	Reason string `json:"reason"`
}

// DecideHouseCheck says yes or no to the papers. Yes: the home carries the
// mark for 180 days. The customer hears it either way; a store sees it on
// its home.
func (a *App) DecideHouseCheck(ctx context.Context, actor AdminActor, id int64, in HouseCheckDecision) error {
	in.Reason = strings.TrimSpace(in.Reason)
	if !in.OK && in.Reason == "" {
		return ErrValidation("say why the papers are not enough")
	}
	if utf8.RuneCountInString(in.Reason) > 300 {
		return ErrValidation("the reason is at most 300 characters")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var houseID int64
		var kind, status, title, code string
		var customer *int64
		// the home first, then its papers, as an edit that moves the home does
		// (SaveHouse forgets papers of the old place)
		if _, err := tx.Exec(ctx, `SELECT 1 FROM house_listings WHERE id = (SELECT house_id FROM house_checks WHERE id=$1) FOR NO KEY UPDATE`, id); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `SELECT c.house_id, c.kind, c.status, c.customer_id, h.title, h.code
			FROM house_checks c JOIN house_listings h ON h.id = c.house_id WHERE c.id=$1 FOR UPDATE OF c`, id).
			Scan(&houseID, &kind, &status, &customer, &title, &code)
		if isNoRows(err) {
			return errHouseCheckNone
		}
		if err != nil {
			return err
		}
		if status != "pending" {
			return errHouseCheckDone
		}
		next := "refused"
		if in.OK {
			next = "ok"
			in.Reason = ""
		}
		if _, err := tx.Exec(ctx, `UPDATE house_checks SET status=$2, reason=$3, decided_by=nullif($4, 0), decided_at=now() WHERE id=$1`,
			id, next, in.Reason, actor.ID); err != nil {
			return err
		}
		if in.OK {
			if _, err := tx.Exec(ctx, `UPDATE house_listings SET papers_ok_at=now(), papers_kind=$2 WHERE id=$1`, houseID, kind); err != nil {
				return err
			}
		}
		if err := adminAudit(ctx, tx, actor, "house.check_decided", "house_check", id, map[string]any{"house": code, "ok": in.OK, "reason": in.Reason}); err != nil {
			return err
		}
		if customer == nil {
			return nil
		}
		m := Message{Kind: "community", Title: "房源资料核验通过", TitleEn: "Your papers were checked", Body: title, BodyEn: title,
			Link: "/me/homes/" + code + "/check", Key: "homes.check_ok", Args: map[string]string{"title": title}}
		if !in.OK {
			m = Message{Kind: "community", Title: "房源资料没有通过核验", TitleEn: "Your papers were not enough", Body: in.Reason, BodyEn: in.Reason,
				Link: "/me/homes/" + code + "/check", Key: "homes.check_refused", Args: map[string]string{"title": title, "reason": in.Reason}}
		}
		return tell(ctx, tx, *customer, m)
	})
}

// houseCheckRound, in the homes' sweep: the papers of what was decided 30
// days ago are deleted; so are a draft left a day, and what a deleted home
// had sent.
func houseCheckRound(ctx context.Context, tx pgx.Tx) (int, error) {
	n := 0
	tag, err := tx.Exec(ctx, `DELETE FROM house_checks c USING house_listings h WHERE h.id = c.house_id
		AND ((c.status = 'draft' AND c.created_at < now() - interval '1 day')
			OR (c.status IN ('draft', 'pending') AND h.status IN ('removed', 'deleted')))`)
	if err != nil {
		return 0, err
	}
	n += int(tag.RowsAffected())
	rows, err := tx.Query(ctx, `UPDATE house_checks c SET files_gone_at = now() FROM house_listings h
		WHERE h.id = c.house_id AND c.decided_at IS NOT NULL AND c.files_gone_at IS NULL
			AND (c.decided_at < now() - make_interval(days => $1) OR h.status IN ('removed', 'deleted'))
		RETURNING c.id`, houseCheckForgetDays)
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return 0, err
	}
	if len(ids) > 0 {
		// the bucket's copies go with the orphans (uploads.go objectRefs)
		if _, err := tx.Exec(ctx, `DELETE FROM house_check_files WHERE check_id = ANY ($1)`, ids); err != nil {
			return 0, err
		}
	}
	return n + len(ids), nil
}

// ---- 执照核对 (FY56, FY60) ----

// AdminHouseLicense is a number a store or one of its people wrote, for the
// platform to look up in the official list (PRC's in the Philippines).
type AdminHouseLicense struct {
	ID int64 `json:"id"`
	// Of: brand (the store's, under one of its brands), staff (a person's),
	// or presale (a home's license to sell, FY58: ID is the home's)
	Of        string     `json:"of"`
	Number    string     `json:"number"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
	// Fresh: checked within the year (FY56)
	Fresh     bool      `json:"fresh"`
	CheckedBy string    `json:"checked_by,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
	BranchID  int64     `json:"branch_id"`
	Store     string    `json:"store"`
	Brand     string    `json:"brand,omitempty"`
	Person    string    `json:"person,omitempty"`
	Country   string    `json:"country"`
	// what the country calls the number, and where it is checked
	NoName   string `json:"no_name"`
	CheckURL string `json:"check_url,omitempty"`
	Homes    int    `json:"homes"`
	// a presale's: the home and its state
	Code   string `json:"code,omitempty"`
	Title  string `json:"title,omitempty"`
	Status string `json:"status,omitempty"`
}

// AdminHouseLicenseQuery: Todo, only those not checked within the year (a
// presale's: not checked); Presale, the licenses to sell of the homes not
// built yet instead of the stores' numbers.
type AdminHouseLicenseQuery struct {
	Todo    bool
	Presale bool
	Country string
	Q       string
	Offset  int
}

// AdminHouseLicenses lists the numbers of the stores that list homes.
func (a *App) AdminHouseLicenses(ctx context.Context, f AdminHouseLicenseQuery) ([]*AdminHouseLicense, error) {
	if f.Presale {
		return a.adminHousePresales(ctx, f)
	}
	where := []string{"b.deleted_at IS NULL", "'homes' = ANY (b.service_modes) OR EXISTS (SELECT 1 FROM house_listings h WHERE h.branch_id = b.id)"}
	args := []any{}
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	if f.Todo {
		where = append(where, "(l.checked_at IS NULL OR l.checked_at < now() - interval '365 days')")
	}
	if f.Country != "" {
		where = append(where, "b.country_code = "+arg(strings.ToUpper(f.Country)))
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		like := arg("%" + likeEscape(q) + "%")
		where = append(where, "(l.number ILIKE "+like+" OR b.name ILIKE "+like+" OR coalesce(br.name, '') ILIKE "+like+" OR coalesce(u.display_name, '') ILIKE "+like+")")
	}
	for i := range where {
		where[i] = "(" + where[i] + ")"
	}
	// a person's number is read with the first store they work at that lists homes
	rows, err := a.DB.Query(ctx, `SELECT l.id, CASE WHEN l.brand_id IS NOT NULL THEN 'brand' ELSE 'staff' END, l.number, l.checked_at,
			coalesce(l.checked_at > now() - interval '365 days', false), coalesce(nullif(cb.display_name, ''), cb.username, ''), l.updated_at,
			b.id, b.name, coalesce(CASE WHEN br.is_main THEN '' ELSE br.name END, ''), coalesce(nullif(u.display_name, ''), u.username, ''),
			coalesce(b.country_code, ''),
			coalesce(CASE WHEN l.brand_id IS NOT NULL THEN hc.agent_no_name ELSE hc.staff_no_name END, ''), coalesce(hc.agent_check_url, ''),
			(SELECT count(*) FROM house_listings h WHERE h.status = 'published' AND (h.brand_id = l.brand_id OR h.agent_user_id = l.user_id))
		FROM house_licenses l
			LEFT JOIN brands br ON br.id = l.brand_id
			LEFT JOIN users u ON u.id = l.user_id
			JOIN branches b ON b.id = coalesce(br.branch_id, (SELECT r.branch_id FROM user_branch_roles r JOIN branches rb ON rb.id = r.branch_id
				WHERE r.user_id = l.user_id AND rb.deleted_at IS NULL ORDER BY 'homes' = ANY (rb.service_modes) DESC, r.branch_id LIMIT 1))
			LEFT JOIN house_countries hc ON hc.country_code = b.country_code
			LEFT JOIN users cb ON cb.id = l.checked_by
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY l.checked_at IS NOT NULL, l.checked_at, l.updated_at DESC, l.id LIMIT 50 OFFSET `+arg(max(f.Offset, 0)), args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*AdminHouseLicense, error) {
		x := &AdminHouseLicense{}
		return x, r.Scan(&x.ID, &x.Of, &x.Number, &x.CheckedAt, &x.Fresh, &x.CheckedBy, &x.UpdatedAt, &x.BranchID, &x.Store, &x.Brand, &x.Person,
			&x.Country, &x.NoName, &x.CheckURL, &x.Homes)
	})
	if list == nil {
		list = []*AdminHouseLicense{}
	}
	return list, err
}

// adminHousePresales lists the licenses to sell of the presales up or
// waiting (FY58), those not looked up first. A presale is a store's.
func (a *App) adminHousePresales(ctx context.Context, f AdminHouseLicenseQuery) ([]*AdminHouseLicense, error) {
	where := []string{"h.kind = 'presale'", "h.license_no <> ''", "h.status IN ('pending', 'published', 'folded')",
		"h.phase NOT IN ('off', 'expired')", "b.deleted_at IS NULL"}
	args := []any{}
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	if f.Todo {
		where = append(where, "h.license_checked_at IS NULL")
	}
	if f.Country != "" {
		where = append(where, "h.country_code = "+arg(strings.ToUpper(f.Country)))
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		like := arg("%" + likeEscape(q) + "%")
		where = append(where, "(h.license_no ILIKE "+like+" OR h.title ILIKE "+like+" OR h.building ILIKE "+like+" OR b.name ILIKE "+like+
			" OR coalesce(br.name, '') ILIKE "+like+" OR h.code = upper("+arg(q)+"))")
	}
	rows, err := a.DB.Query(ctx, `SELECT h.id, h.license_no, h.license_checked_at, h.license_checked_at IS NOT NULL,
			coalesce(nullif(cb.display_name, ''), cb.username, ''), h.updated_at, b.id, b.name, coalesce(CASE WHEN br.is_main THEN '' ELSE br.name END, ''),
			coalesce(nullif(u.display_name, ''), u.username, ''), h.country_code, coalesce(hc.presale_no_name, ''), coalesce(hc.presale_check_url, ''),
			h.code, h.title, h.status
		FROM house_listings h
			JOIN branches b ON b.id = h.branch_id
			LEFT JOIN brands br ON br.id = h.brand_id
			LEFT JOIN users u ON u.id = h.agent_user_id
			LEFT JOIN house_countries hc ON hc.country_code = h.country_code
			LEFT JOIN users cb ON cb.id = h.license_checked_by
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY h.license_checked_at IS NOT NULL, h.license_checked_at DESC, h.created_at DESC, h.id LIMIT 50 OFFSET `+arg(max(f.Offset, 0)), args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*AdminHouseLicense, error) {
		x := &AdminHouseLicense{Of: "presale", Homes: 1}
		return x, r.Scan(&x.ID, &x.Number, &x.CheckedAt, &x.Fresh, &x.CheckedBy, &x.UpdatedAt, &x.BranchID, &x.Store, &x.Brand, &x.Person,
			&x.Country, &x.NoName, &x.CheckURL, &x.Code, &x.Title, &x.Status)
	})
	if list == nil {
		list = []*AdminHouseLicense{}
	}
	return list, err
}

// licenseSeen holds the number of q and refuses to mark another than the one seen.
func licenseSeen(ctx context.Context, tx pgx.Tx, q string, id int64, seen string, on bool) error {
	var number string
	err := tx.QueryRow(ctx, q, id).Scan(&number)
	if isNoRows(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if on && number != strings.TrimSpace(seen) {
		return ErrD(http.StatusConflict, "LICENSE_CHANGED", "the number was changed meanwhile: look the new one up", map[string]any{"number": number})
	}
	return nil
}

// CheckHousePresale says the platform found a presale's license to sell in
// the official list (on), or takes that back (FY58). The number changed, it
// is not checked any more (homes_write.go).
//
// seen is the number that was looked up: changed since, nothing is marked
// (review bea0966 F26b-14).
func (a *App) CheckHousePresale(ctx context.Context, actor AdminActor, id int64, seen string, on bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := licenseSeen(ctx, tx, `SELECT license_no FROM house_listings WHERE id=$1 AND kind = 'presale' AND license_no <> ''
			AND status <> 'deleted' FOR UPDATE`, id, seen, on); err != nil {
			return err
		}
		var number, code string
		err := tx.QueryRow(ctx, `UPDATE house_listings SET license_checked_at = CASE WHEN $2 THEN now() END,
				license_checked_by = CASE WHEN $2 THEN nullif($3, 0) END
			WHERE id=$1 AND kind = 'presale' AND license_no <> '' AND status <> 'deleted' RETURNING license_no, code`, id, on, actor.ID).Scan(&number, &code)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "house.presale_checked", "house", id, map[string]any{"code": code, "number": number, "on": on})
	})
}

// CheckHouseLicense says the platform found the number in the official
// list (on), or takes that back. A number changed is not checked
// (homes_store.go); seen as at CheckHousePresale.
func (a *App) CheckHouseLicense(ctx context.Context, actor AdminActor, id int64, seen string, on bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := licenseSeen(ctx, tx, `SELECT number FROM house_licenses WHERE id=$1 FOR UPDATE`, id, seen, on); err != nil {
			return err
		}
		var number string
		err := tx.QueryRow(ctx, `UPDATE house_licenses SET checked_at = CASE WHEN $2 THEN now() END, checked_by = CASE WHEN $2 THEN nullif($3, 0) END
			WHERE id=$1 RETURNING number`, id, on, actor.ID).Scan(&number)
		if isNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "house.license_checked", "house_license", id, map[string]any{"number": number, "on": on})
	})
}
