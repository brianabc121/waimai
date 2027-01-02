package app

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Post kinds. A staff member can hold any number of them in a branch.
const (
	PostStation = "station" // one kitchen station
	PostPacking = "packing" // the packing counter
	PostRider   = "rider"   // may be assigned deliveries
	// a parcel store's warehouse (take in, pack, load) and pickup point
	// (arrivals, shelves, pickup), docs/PARCEL_DESIGN.md §5.6
	PostWarehouse = "warehouse"
	PostPickup    = "pickup_point"
	// an other post the owner named (waiter, cleaner): checklists and
	// training go by it, no order tasks (docs/CHECKLIST_DESIGN.md §5.3)
	PostCustom = "custom"
)

// Post is one job a staff member does in a branch.
type Post struct {
	Kind          string `json:"kind"`
	StationID     *int64 `json:"station_id"`
	StationName   string `json:"station_name,omitempty"`
	StationNameEn string `json:"station_name_en,omitempty"`
	StationActive bool   `json:"station_active,omitempty"`
	// A parcel store's warehouse post can keep the person to one
	// warehouse, its pickup point post to one point; Partner says they come
	// from a partner and see marks, not customers (第四批, ParcelScope).
	WarehouseID   *int64 `json:"warehouse_id,omitempty"`
	WarehouseName string `json:"warehouse_name,omitempty"`
	PointID       *int64 `json:"point_id,omitempty"`
	PointName     string `json:"point_name,omitempty"`
	Partner       bool   `json:"partner,omitempty"`
	// an other post: its id and name
	CustomPostID *int64 `json:"custom_post_id,omitempty"`
	CustomName   string `json:"custom_name,omitempty"`
}

type PostInput struct {
	Kind         string `json:"kind"`
	StationID    *int64 `json:"station_id"`
	WarehouseID  *int64 `json:"warehouse_id"`
	PointID      *int64 `json:"point_id"`
	Partner      bool   `json:"partner"`
	CustomPostID *int64 `json:"custom_post_id"`
}

type postKey struct{ user, branch int64 }

// loadPosts reads posts matching where (aliases: p = staff_posts), grouped by
// user and branch, stations first in the kitchen's own order.
func loadPosts(ctx context.Context, q Querier, where string, args ...any) (map[postKey][]Post, error) {
	rows, err := q.Query(ctx, `SELECT p.user_id, p.branch_id, p.kind, p.station_id,
		coalesce(s.name,''), coalesce(s.name_en,''), coalesce(s.active,false),
		p.parcel_warehouse_id, coalesce(w.name, ''), p.parcel_point_id, coalesce(pt.name, ''), p.partner,
		p.custom_post_id, coalesce(cn.name, '')
		FROM staff_posts p LEFT JOIN kitchen_stations s ON s.id = p.station_id
		LEFT JOIN parcel_warehouses w ON w.id = p.parcel_warehouse_id LEFT JOIN parcel_points pt ON pt.id = p.parcel_point_id
		LEFT JOIN staff_post_names cn ON cn.id = p.custom_post_id
		WHERE `+where+`
		ORDER BY (p.kind='custom'), (p.kind='rider'), (p.kind='packing'), s.sort, s.id, cn.sort, cn.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[postKey][]Post{}
	for rows.Next() {
		var k postKey
		var p Post
		if err := rows.Scan(&k.user, &k.branch, &p.Kind, &p.StationID, &p.StationName, &p.StationNameEn, &p.StationActive,
			&p.WarehouseID, &p.WarehouseName, &p.PointID, &p.PointName, &p.Partner, &p.CustomPostID, &p.CustomName); err != nil {
			return nil, err
		}
		out[k] = append(out[k], p)
	}
	return out, rows.Err()
}

var errHasDeliveries = Err(http.StatusConflict, "STAFF_HAS_DELIVERIES",
	"this person still has deliveries in progress; reassign them first")

// openDeliveriesAnywhere: the person's deliveries on the way at any store
func openDeliveriesAnywhere(ctx context.Context, tx pgx.Tx, userID int64) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM delivery_tasks WHERE rider_id=$1
		AND status IN ('assigned','picked_up','arrived')`, userID).Scan(&n)
	return n, err
}

func openDeliveries(ctx context.Context, tx pgx.Tx, userID, branchID int64) (int, error) {
	var n int
	err := tx.QueryRow(ctx, `SELECT count(*) FROM delivery_tasks WHERE rider_id=$1 AND branch_id=$2
		AND status IN ('assigned','picked_up','arrived')`, userID, branchID).Scan(&n)
	return n, err
}

// ownRidersOn refuses a rider of the store's own where 配送 is off
// (docs/MERCHANT_FEATURES_DESIGN.md §22.3): FEATURE_OFF.
// A store that does not deliver has no such switch (GJ2): as it was.
func ownRidersOn(ctx context.Context, q Querier, branchID int64) error {
	if _, _, err := switchable(ctx, q, branchID, "own_riders"); err == ErrNotFound {
		return nil
	} else if err != nil {
		return err
	}
	on, err := featureOn(ctx, q, branchID, "own_riders")
	if err == nil && !on {
		err = ErrFeatureOff("own_riders")
	}
	return err
}

// setPosts replaces a person's posts in a branch. The rider post cannot be
// taken away while they still carry deliveries.
func setPosts(ctx context.Context, tx pgx.Tx, userID, branchID int64, posts []PostInput) error {
	var stations, customs []int64
	packing, rider := false, false
	var warehouse, point *PostInput
	for _, p := range posts {
		switch p.Kind {
		case PostStation:
			if p.StationID == nil {
				return ErrValidation("a station post needs station_id")
			}
			if !contains(stations, *p.StationID) {
				stations = append(stations, *p.StationID)
			}
		case PostPacking:
			packing = true
		case PostRider:
			rider = true
		case PostWarehouse:
			warehouse = &p
		case PostPickup:
			point = &p
		case PostCustom:
			if p.CustomPostID == nil {
				return ErrValidation("an other post needs custom_post_id")
			}
			if !contains(customs, *p.CustomPostID) {
				customs = append(customs, *p.CustomPostID)
			}
		default:
			return ErrValidation("unknown post")
		}
	}
	if len(customs) > 0 {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM staff_post_names WHERE branch_id=$1 AND id = ANY($2)`,
			branchID, customs).Scan(&n); err != nil {
			return err
		}
		if n != len(customs) {
			return ErrValidation("post not found in this branch")
		}
	}
	if len(stations) > 0 {
		var n int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM kitchen_stations WHERE branch_id=$1 AND id = ANY($2)`,
			branchID, stations).Scan(&n); err != nil {
			return err
		}
		if n != len(stations) {
			return ErrValidation("station not found in this branch")
		}
	}
	var had bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_posts WHERE user_id=$1 AND branch_id=$2 AND kind='rider')`,
		userID, branchID).Scan(&had); err != nil {
		return err
	}
	// a new rider only where the store has its own riders (配送, §22.3);
	// one there already keeps the post till it is taken off
	if rider && !had {
		if err := ownRidersOn(ctx, tx, branchID); err != nil {
			return err
		}
	}
	if !rider {
		if had {
			if n, err := openDeliveries(ctx, tx, userID, branchID); err != nil {
				return err
			} else if n > 0 {
				return errHasDeliveries
			}
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM staff_posts WHERE user_id=$1 AND branch_id=$2`, userID, branchID); err != nil {
		return err
	}
	if len(stations) > 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO staff_posts (user_id, branch_id, kind, station_id)
			SELECT $1, $2, 'station', unnest($3::bigint[])`, userID, branchID, stations); err != nil {
			return err
		}
	}
	if len(customs) > 0 {
		if _, err := tx.Exec(ctx, `INSERT INTO staff_posts (user_id, branch_id, kind, custom_post_id)
			SELECT $1, $2, 'custom', unnest($3::bigint[])`, userID, branchID, customs); err != nil {
			return err
		}
	}
	for kind, on := range map[string]bool{PostPacking: packing, PostRider: rider} {
		if !on {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO staff_posts (user_id, branch_id, kind) VALUES ($1,$2,$3)`, userID, branchID, kind); err != nil {
			return err
		}
	}
	if warehouse != nil {
		if warehouse.WarehouseID != nil {
			if _, err := warehouseOf(ctx, tx, branchID, *warehouse.WarehouseID); err == ErrNotFound {
				return ErrValidation("choose one of the store's warehouses")
			} else if err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO staff_posts (user_id, branch_id, kind, parcel_warehouse_id, partner) VALUES ($1,$2,$3,$4,$5)`,
			userID, branchID, PostWarehouse, warehouse.WarehouseID, warehouse.Partner); err != nil {
			return err
		}
	}
	if point != nil {
		if point.PointID != nil {
			var ok bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM parcel_points WHERE id=$1 AND branch_id=$2)`,
				*point.PointID, branchID).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return ErrValidation("choose one of the store's pickup points")
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO staff_posts (user_id, branch_id, kind, parcel_point_id, partner) VALUES ($1,$2,$3,$4,$5)`,
			userID, branchID, PostPickup, point.PointID, point.Partner); err != nil {
			return err
		}
	}
	return nil
}

func contains(xs []int64, x int64) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

type StaffMember struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Phone       string `json:"phone"`
	Role        string `json:"role"`
	Active      bool   `json:"active"`
	Posts       []Post `json:"posts"`
	// What they have on their plate right now.
	OpenTasks        int `json:"open_tasks"`        // dishes waiting at their stations
	ActiveDeliveries int `json:"active_deliveries"` // deliveries not finished yet
	// OnDuty is set for people who clocked on and have not clocked off.
	OnDuty bool `json:"on_duty"`
	// BrandIDs are the brands they work on; nil = all (docs/MULTI_BRAND_DESIGN.md §10).
	BrandIDs []int64 `json:"brand_ids"`
	// HiredOn is the day they started in the store, "" not given: leave is
	// due after so many months (docs/STAFF_REQUEST_DESIGN.md §6.3)
	HiredOn string `json:"hired_on"`
	// StockActs: what a workbench person was ticked to do with the stock
	// (docs/INVENTORY_FORM_DESIGN.md §12, Q15): view, receive, waste,
	// count, make, return
	StockActs []string `json:"stock_acts"`
	// StockPayLimit: and may pay a supplier paid on the spot from the drawer
	// when taking its goods in, up to so much at a time (nil: may not;
	// docs/INVENTORY_FORM_DESIGN.md §6, Q3)
	StockPayLimit *int64 `json:"stock_pay_limit"`
	// Via: the role comes from the head office (boss, admin, area;
	// docs/CHAIN_DESIGN.md §11): it is changed there, not on this page.
	Via string `json:"via,omitempty"`
}

// ListStaff returns everyone with a role in the branch, active people first.
func (a *App) ListStaff(ctx context.Context, branchID int64) ([]StaffMember, error) {
	return listStaff(ctx, a.DB, branchID, "")
}

// ListRiders returns the active staff who hold the rider post.
func (a *App) ListRiders(ctx context.Context, branchID int64) ([]StaffMember, error) {
	return listRiders(ctx, a.DB, branchID)
}

func listRiders(ctx context.Context, q Querier, branchID int64) ([]StaffMember, error) {
	return listStaff(ctx, q, branchID, ` AND u.active AND EXISTS (SELECT 1 FROM staff_posts p
		WHERE p.user_id = u.id AND p.branch_id = r.branch_id AND p.kind = 'rider')`)
}

func listStaff(ctx context.Context, q Querier, branchID int64, extra string) ([]StaffMember, error) {
	rows, err := q.Query(ctx, `SELECT u.id, u.username, u.display_name, u.phone, r.role, u.active,
		(SELECT count(*) FROM order_items oi JOIN orders o ON o.id = oi.order_id
			JOIN staff_posts p ON p.station_id = oi.station_id AND p.user_id = u.id AND p.branch_id = r.branch_id
			WHERE oi.branch_id = r.branch_id AND oi.prep_status IN ('pending','preparing') AND o.acceptance_status = 'accepted'),
		(SELECT count(*) FROM delivery_tasks d WHERE d.rider_id = u.id AND d.branch_id = r.branch_id
			AND d.status IN ('assigned','picked_up','arrived')),
		EXISTS (SELECT 1 FROM staff_shifts sh WHERE sh.user_id = u.id AND sh.branch_id = r.branch_id
			AND sh.ended_at IS NULL AND NOT sh.voided)
		OR (coalesce((SELECT rs.on_duty FROM rider_status rs WHERE rs.user_id = u.id), false) AND EXISTS (SELECT 1
			FROM staff_posts p WHERE p.user_id = u.id AND p.branch_id = r.branch_id AND p.kind = 'rider')),
		`+ownBrandIDs+`, COALESCE(to_char(r.hired_on, 'YYYY-MM-DD'), ''), r.stock_acts, COALESCE(r.via, ''), r.stock_pay_limit
		FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id=$1 AND u.deleted_at IS NULL`+extra+` ORDER BY u.active DESC, u.id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StaffMember{}
	for rows.Next() {
		s := StaffMember{Posts: []Post{}}
		if err := rows.Scan(&s.ID, &s.Username, &s.DisplayName, &s.Phone, &s.Role, &s.Active, &s.OpenTasks, &s.ActiveDeliveries, &s.OnDuty, &s.BrandIDs, &s.HiredOn,
			&s.StockActs, &s.Via, &s.StockPayLimit); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	posts, err := loadPosts(ctx, q, `p.branch_id=$1`, branchID)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if ps := posts[postKey{out[i].ID, branchID}]; ps != nil {
			out[i].Posts = ps
		}
	}
	return out, nil
}

var errOwnerOnly = Err(http.StatusForbidden, "OWNER_ONLY", "only an owner can appoint or manage owners and managers")

// senior roles are appointed and managed by an owner only
// (docs/STAFF_ACCESS_DESIGN.md §6.3): a manager manages order takers and staff.
func senior(role string) bool { return role == "owner" || role == "manager" }

func staffRole(role string) bool {
	return role == "owner" || role == "manager" || role == "cashier" || role == "staff"
}

// staffChanged tells the branch's screens and the person's own workbench to
// re-read: posts decide what the workbench shows.
func staffChanged(ctx context.Context, tx pgx.Tx, branchID, userID int64) error {
	return notify(ctx, tx, Event{BranchID: branchID, RiderIDs: []int64{userID}, Reauth: []int64{userID}})
}

// CreateStaff adds a person to the branch (seed, setup and tests).
func (a *App) CreateStaff(ctx context.Context, branchID int64, in NewUser) (int64, error) {
	return a.CreateStaffBy(ctx, branchID, in, nil)
}

// CreateStaffBy adds a person on behalf of a signed-in manager, who cannot
// create an owner; the change is audited.
func (a *App) CreateStaffBy(ctx context.Context, branchID int64, in NewUser, by *User) (int64, error) {
	if by != nil && senior(in.Role) && by.RoleIn(branchID) != "owner" {
		return 0, errOwnerOnly
	}
	var id int64
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// a new store has a cap on its staff (docs/MERCHANT_SIGNUP_DESIGN.md §8.2)
		if by != nil {
			if _, err := tx.Exec(ctx, `SELECT 1 FROM branches WHERE id=$1 FOR UPDATE`, branchID); err != nil {
				return err
			}
			if err := needFeature(ctx, tx, branchID, "staff"); err != nil {
				return err
			}
			if err := checkNewStoreStaff(ctx, tx, branchID); err != nil {
				return err
			}
		}
		var err error
		if id, err = createUser(ctx, tx, in, branchID); err != nil {
			return err
		}
		if by != nil {
			if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: by.ID}, "staff.create",
				map[string]any{"user_id": id, "username": strings.ToLower(strings.TrimSpace(in.Username)), "role": in.Role}); err != nil {
				return err
			}
		}
		if in.Role == "owner" {
			if err := oneStoreBosses(ctx, tx, branchID); err != nil {
				return err
			}
		}
		return staffChanged(ctx, tx, branchID, id)
	})
	return id, err
}

// StaffPatch changes what is set; nil fields stay as they are.
type StaffPatch struct {
	Username    *string      `json:"username"`
	DisplayName *string      `json:"display_name"`
	Phone       *string      `json:"phone"`
	Role        *string      `json:"role"`
	Posts       *[]PostInput `json:"posts"`
	Active      *bool        `json:"active"`
	// HiredOn: YYYY-MM-DD, or "" to clear
	HiredOn *string `json:"hired_on"`
	// StockActs: what a workbench person may do with the stock (staff
	// only; Q15): the whole set ticked, [] takes them all away
	StockActs *[]string `json:"stock_acts"`
	// StockPayLimit: 收货时从钱箱付现结货款, at most so much at a time
	// (cents, staff ticked for the stock only); 0 takes it away
	StockPayLimit *int64 `json:"stock_pay_limit"`
}

type lockedStaff struct {
	role     string
	active   bool
	username string
	// via: the role comes from the head office
	via string
}

// errHQRole: the person's role here comes from the head office
// (docs/CHAIN_DESIGN.md §11): it changes there.
var errHQRole = Err(http.StatusConflict, "HQ_ROLE", "this person's role here comes from the head office: change it there")

// lockStaff locks the person's account row and returns their standing in the
// branch. People of other branches, and deleted ones, are not found.
func lockStaff(ctx context.Context, tx pgx.Tx, branchID, userID int64) (*lockedStaff, error) {
	s := &lockedStaff{}
	err := tx.QueryRow(ctx, `SELECT r.role, u.active, u.username, COALESCE(r.via, '') FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id=$1 AND r.user_id=$2 AND u.deleted_at IS NULL FOR UPDATE OF u`, branchID, userID).
		Scan(&s.role, &s.active, &s.username, &s.via)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return s, err
}

// keepAnOwner refuses to leave the branch without an active owner.
func keepAnOwner(ctx context.Context, tx pgx.Tx, branchID, leaving int64) error {
	// the store's row locked first: two owners taking each other's place at
	// once count one after the other, and the second finds none left
	// (review 5b80f72 B12a-6)
	if _, err := tx.Exec(ctx, `SELECT 1 FROM branches WHERE id=$1 FOR UPDATE`, branchID); err != nil {
		return err
	}
	var others int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM user_branch_roles r JOIN users u ON u.id = r.user_id
		WHERE r.branch_id=$1 AND r.role='owner' AND u.active AND u.id <> $2`, branchID, leaving).Scan(&others); err != nil {
		return err
	}
	if others == 0 {
		return Err(http.StatusConflict, "LAST_OWNER", "a store needs at least one active owner")
	}
	return nil
}

// errSeniorElsewhere: the account runs another store too, and a change to
// the account (password, sign-in name, number, disabling it) reaches there.
var errSeniorElsewhere = Err(http.StatusForbidden, "OWNER_ONLY",
	"this person is an owner or manager at another store: only that store's owner can change their account")

// errPlatformAccount: the account also signs in to the platform (an
// administrator, a news editor). Its password, sign-in name, number and
// whether it works at all are the platform's to change, not a store's: a
// store's manager who reset it would hold a platform sign-in (review
// 5b80f72 B12a-8).
var errPlatformAccount = Err(http.StatusForbidden, "PLATFORM_ACCOUNT",
	"this account also works for the platform: a store cannot change its sign-in or switch it off")

// platformAccount: the account is a platform administrator or a news editor.
func platformAccount(ctx context.Context, q Querier, userID int64) (bool, error) {
	var p bool
	err := q.QueryRow(ctx, `SELECT u.is_platform_admin OR EXISTS (SELECT 1 FROM news_editors e WHERE e.user_id = u.id)
		FROM users u WHERE u.id=$1`, userID).Scan(&p)
	return p, err
}

// errElsewhere: the account works at another store the actor does not
// manage, and a change to the account reaches there (review 2e50bcc H01).
var errElsewhere = Err(http.StatusForbidden, "ELSEWHERE",
	"this person also works at a store you do not manage: only someone who manages them there, or they themselves, can change their account")

// accountChangeAllowed refuses a change to the account itself (not to the
// role here) of someone who works at another store the actor cannot manage
// them in: the password, sign-in name, number and disabling reach every store
// the account is at, so a manager here must not get a way into another one
// (review 58fcf7d M1, review 2e50bcc H01). At each other store the actor must
// be its owner when the person is an owner or manager there, else its owner
// or one allowed to manage its staff. The person may always change their own.
// Disabling also keeps an active owner at every store the person owns.
func accountChangeAllowed(ctx context.Context, tx pgx.Tx, branchID, userID int64, by *User, disabling bool) error {
	if userID == by.ID {
		return nil
	}
	if p, err := platformAccount(ctx, tx, userID); err != nil {
		return err
	} else if p {
		return errPlatformAccount
	}
	type held struct {
		branch int64
		role   string
	}
	var roles []held
	if err := rowsEach(ctx, tx, `SELECT branch_id, role FROM user_branch_roles WHERE user_id=$1 AND branch_id <> $2`,
		[]any{userID, branchID}, func(r pgx.Rows) error {
			var h held
			if err := r.Scan(&h.branch, &h.role); err != nil {
				return err
			}
			roles = append(roles, h)
			return nil
		}); err != nil {
		return err
	}
	for _, h := range roles {
		owner := by.RoleIn(h.branch) == "owner"
		if senior(h.role) && !owner {
			return errSeniorElsewhere
		}
		if !owner && !by.Can(h.branch, PermStaffManage) {
			return errElsewhere
		}
		if disabling && h.role == "owner" {
			if err := keepAnOwner(ctx, tx, h.branch, userID); err != nil {
				return err
			}
		}
	}
	return nil
}

// UpdateStaff edits a person's details, back-office role, posts or active flag.
func (a *App) UpdateStaff(ctx context.Context, branchID, userID int64, in StaffPatch, by *User) error {
	byRole := by.RoleIn(branchID)
	return a.inTx(ctx, func(tx pgx.Tx) error {
		cur, err := lockStaff(ctx, tx, branchID, userID)
		if err != nil {
			return err
		}
		if senior(cur.role) && byRole != "owner" && userID != by.ID {
			return errOwnerOnly
		}
		// the form sends the name and number every time: only a real change counts
		var curName, curPhone string
		if err := tx.QueryRow(ctx, `SELECT display_name, phone FROM users WHERE id=$1`, userID).Scan(&curName, &curPhone); err != nil {
			return err
		}
		// a number as it is kept (+63…), so the same number typed another
		// way is no change, and anything that is not a number is refused
		// (review 5b80f72 B12a-10)
		var newPhone *string
		if in.Phone != nil && strings.TrimSpace(*in.Phone) != curPhone {
			p := strings.TrimSpace(*in.Phone)
			if p != "" {
				if p, err = phoneAt(ctx, tx, branchID, p, forContact); err != nil {
					return err
				}
			}
			newPhone = &p
		}
		disabling := in.Active != nil && !*in.Active && cur.active
		if disabling || (in.Active != nil && *in.Active != cur.active) ||
			(in.Username != nil && strings.ToLower(strings.TrimSpace(*in.Username)) != cur.username) ||
			(in.DisplayName != nil && strings.TrimSpace(*in.DisplayName) != curName) ||
			(newPhone != nil && *newPhone != curPhone) {
			if err := accountChangeAllowed(ctx, tx, branchID, userID, by, disabling); err != nil {
				return err
			}
		}
		changed := map[string]any{"user_id": userID}
		// 员工 off: nobody is let in again, and an owner does not become staff
		if in.Active != nil && *in.Active && !cur.active || in.Role != nil && *in.Role != cur.role && *in.Role != "owner" {
			if err := needFeature(ctx, tx, branchID, "staff"); err != nil {
				return err
			}
		}
		if in.Role != nil && *in.Role != cur.role {
			if cur.via != "" {
				if err := hqRowHere(ctx, tx, branchID, userID); err != nil {
					return err
				}
			}
			if !staffRole(*in.Role) {
				return ErrValidation("unknown role")
			}
			if senior(*in.Role) && byRole != "owner" {
				return errOwnerOnly
			}
			if userID == by.ID {
				return ErrValidation("you cannot change your own role")
			}
			if cur.role == "owner" {
				if err := keepAnOwner(ctx, tx, branchID, userID); err != nil {
					return err
				}
			}
			// what a workbench person may do with the stock, and the drawer's
			// line the owner gave them, end with the workbench role: made
			// staff again later, they start with none, and the line is the
			// owner's to give again (W53; review 5b80f72 B12a-11: the old
			// line came back with the role, no owner asked). An owner works
			// on every brand: the limit of the role they had goes (B10-5).
			var hadLine bool
			if err := tx.QueryRow(ctx, `WITH was AS (SELECT stock_pay_limit FROM user_branch_roles WHERE branch_id=$1 AND user_id=$2)
				UPDATE user_branch_roles r SET role=$3,
					brand_ids = CASE WHEN $3 = 'owner' THEN NULL ELSE r.brand_ids END,
					stock_acts = CASE WHEN $3 = 'staff' THEN r.stock_acts ELSE '{}' END,
					stock_pay_limit = CASE WHEN $3 = 'staff' THEN r.stock_pay_limit END
				FROM was WHERE r.branch_id=$1 AND r.user_id=$2
				RETURNING was.stock_pay_limit IS NOT NULL AND r.stock_pay_limit IS NULL`,
				branchID, userID, *in.Role).Scan(&hadLine); err != nil {
				return err
			}
			changed["role"] = *in.Role
			if hadLine {
				changed["stock_pay_limit"] = nil
			}
			// a one-store merchant's owners are its bosses
			if err := oneStoreBosses(ctx, tx, branchID); err != nil {
				return err
			}
		}
		if in.Active != nil && *in.Active != cur.active {
			if !*in.Active {
				if userID == by.ID {
					return ErrValidation("you cannot disable your own account")
				}
				if cur.role == "owner" {
					if err := keepAnOwner(ctx, tx, branchID, userID); err != nil {
						return err
					}
				}
				// the account stops at every store: deliveries on the way at
				// any of them hold it (review 5b80f72 B12a-5)
				if n, err := openDeliveriesAnywhere(ctx, tx, userID); err != nil {
					return err
				} else if n > 0 {
					return errHasDeliveries
				}
				// signed out everywhere, the phone's pushes and the shift too (H2)
				if err := endAllSessions(ctx, tx, userID); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE users SET active=$2 WHERE id=$1`, userID, *in.Active); err != nil {
				return err
			}
			changed["active"] = *in.Active
		}
		if in.Username != nil {
			name := strings.ToLower(strings.TrimSpace(*in.Username))
			if name != cur.username {
				if !usernameRe.MatchString(name) {
					return ErrValidation("username must be 3-32 chars of a-z, 0-9, _ . -")
				}
				var taken bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users WHERE username=$1)`, name).Scan(&taken); err != nil {
					return err
				}
				if taken {
					return Err(http.StatusConflict, "USERNAME_TAKEN", "username already exists")
				}
				if _, err := tx.Exec(ctx, `UPDATE users SET username=$2 WHERE id=$1`, userID, name); err != nil {
					return err
				}
				changed["username"] = name
			}
		}
		if in.DisplayName != nil {
			name := strings.TrimSpace(*in.DisplayName)
			if name == "" {
				return ErrValidation("display_name is required")
			}
			if _, err := tx.Exec(ctx, `UPDATE users SET display_name=$2 WHERE id=$1`, userID, name); err != nil {
				return err
			}
			changed["display_name"] = name
		}
		if newPhone != nil && *newPhone != curPhone {
			// A number typed in here is not verified: it cannot sign in or
			// reset the password until its owner proves it with a code
			// (BindPhone). Only the same number keeps its check (review
			// 58fcf7d H1). The change goes in the staff log, the number
			// masked (review 5b80f72 B12a-10).
			if _, err := tx.Exec(ctx, `UPDATE users SET phone=$2,
				phone_verified_at = CASE WHEN phone = $2 THEN phone_verified_at END WHERE id=$1`, userID, *newPhone); err != nil {
				return err
			}
			changed["phone"] = ""
			if *newPhone != "" {
				changed["phone"] = maskPhone(*newPhone)
			}
		}
		if in.Posts != nil {
			if err := setPosts(ctx, tx, userID, branchID, *in.Posts); err != nil {
				return err
			}
			changed["posts"] = *in.Posts
		}
		if in.HiredOn != nil {
			var day any
			if d := strings.TrimSpace(*in.HiredOn); d != "" {
				t, err := time.Parse("2006-01-02", d)
				if err != nil || t.After(time.Now().AddDate(0, 3, 0)) || t.Year() < 1950 {
					return ErrValidation("hired_on is a day like 2025-03-01")
				}
				day = d
			}
			tag, err := tx.Exec(ctx, `UPDATE user_branch_roles SET hired_on=$3 WHERE branch_id=$1 AND user_id=$2
				AND hired_on IS DISTINCT FROM $3::date`, branchID, userID, day)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				changed["hired_on"] = day
			}
		}
		if in.StockActs != nil {
			for _, x := range *in.StockActs {
				if !slices.Contains(StockActs, x) {
					return ErrValidation("no such thing to do with the stock: " + x)
				}
			}
			acts := ckStockActs(*in.StockActs)
			// what an account of the back office may do comes from its role;
			// no 收货, no paying for it from the drawer
			tag, err := tx.Exec(ctx, `UPDATE user_branch_roles SET stock_acts=$3,
				stock_pay_limit = CASE WHEN 'receive' = ANY ($3::text[]) THEN stock_pay_limit END WHERE branch_id=$1 AND user_id=$2
				AND stock_acts <> $3::text[] AND (role = 'staff' OR cardinality($3::text[]) = 0)`, branchID, userID, acts)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				changed["stock_acts"] = acts
			}
		}
		if in.StockPayLimit != nil {
			if *in.StockPayLimit < 0 || *in.StockPayLimit > moneyMax {
				return ErrValidation("the line is from 0")
			}
			var limit *int64
			if *in.StockPayLimit > 0 {
				limit = in.StockPayLimit
			}
			// only a workbench person who takes goods in pays for them there
			var ok bool
			var was *int64
			if err := tx.QueryRow(ctx, `SELECT role = 'staff' AND 'receive' = ANY (stock_acts), stock_pay_limit FROM user_branch_roles
				WHERE branch_id=$1 AND user_id=$2`, branchID, userID).Scan(&ok, &was); err != nil {
				return err
			}
			if limit != nil && !ok {
				return ErrValidation("tick 收货 first: only a workbench person who takes goods in pays from the drawer")
			}
			// the drawer's money is the owner's to hand out (W53)
			if byRole != "owner" && (limit == nil) != (was == nil) || byRole != "owner" && limit != nil && was != nil && *limit != *was {
				return errOwnerOnly
			}
			tag, err := tx.Exec(ctx, `UPDATE user_branch_roles SET stock_pay_limit=$3 WHERE branch_id=$1 AND user_id=$2
				AND stock_pay_limit IS DISTINCT FROM $3`, branchID, userID, limit)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				changed["stock_pay_limit"] = limit
			}
		}
		if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: by.ID}, "staff.update", changed); err != nil {
			return err
		}
		return staffChanged(ctx, tx, branchID, userID)
	})
}

// OwnPassword is what changing one's own password takes besides the new
// one: the password now, and the sign-in it is changed from, which stays.
type OwnPassword struct {
	Current string
	Session string
}

var errOwnPassword = Err(http.StatusUnprocessableEntity, "PASSWORD_NEEDED", "your own password is changed with the password you have now")

// ResetStaffPassword sets a new password for someone else of the store and
// signs the person out everywhere.
func (a *App) ResetStaffPassword(ctx context.Context, branchID, userID int64, password string, by *User) error {
	return a.resetStaffPassword(ctx, branchID, userID, password, by, nil)
}

// ChangeOwnPassword sets the caller's own new password. The password now is
// asked for and counted like a sign-in, as the approval code, the way into
// the back office and two steps ask for it: a back office left open does not
// let a passer-by take the account. Every other sign-in of the account ends
// (review 5b80f72 B12a-7).
func (a *App) ChangeOwnPassword(ctx context.Context, branchID int64, password string, own OwnPassword, by *User) error {
	return a.resetStaffPassword(ctx, branchID, by.ID, password, by, &own)
}

func (a *App) resetStaffPassword(ctx context.Context, branchID, userID int64, password string, by *User, own *OwnPassword) error {
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	if userID == by.ID {
		if own == nil || own.Current == "" {
			return errOwnPassword
		}
		if err := a.checkPassword(ctx, userID, own.Current); err != nil {
			return err
		}
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		cur, err := lockStaff(ctx, tx, branchID, userID)
		if err != nil {
			return err
		}
		if senior(cur.role) && by.RoleIn(branchID) != "owner" && userID != by.ID {
			return errOwnerOnly
		}
		if err := accountChangeAllowed(ctx, tx, branchID, userID, by, false); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE users SET password_hash=$2 WHERE id=$1`, userID, hash); err != nil {
			return err
		}
		var keep []byte
		if userID == by.ID && own.Session != "" {
			keep = hashToken(own.Session)
		}
		if err := endSessions(ctx, tx, userID, keep); err != nil {
			return err
		}
		return audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: by.ID}, "staff.password", map[string]any{"user_id": userID})
	})
}

// DeleteStaff removes a person from the branch. When that was their only
// branch the account is retired: it can no longer sign in and the username
// becomes free, while orders and the audit log keep their name.
func (a *App) DeleteStaff(ctx context.Context, branchID, userID int64, by *User) error {
	return a.DeleteStaffWith(ctx, branchID, userID, by, false, time.Now())
}

// DeleteStaffWith removes a person; a person whose account with the store
// is not square (docs/STAFF_REQUEST_DESIGN.md §7.7) goes only when the
// remover says so (unsettled): it is written down as their leaving, "离职未结".
func (a *App) DeleteStaffWith(ctx context.Context, branchID, userID int64, by *User, unsettled bool, now time.Time) error {
	if userID == by.ID {
		return ErrValidation("you cannot delete your own account")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		cur, err := lockStaff(ctx, tx, branchID, userID)
		if err != nil {
			return err
		}
		if senior(cur.role) && by.RoleIn(branchID) != "owner" {
			return errOwnerOnly
		}
		return removeStaffTx(ctx, tx, branchID, userID, cur, by, unsettled, now)
	})
}

// removeStaffTx takes a person off a store once the caller checked it may:
// not a role the head office gave, not the store's last owner, no delivery
// on the way, their account with the store square (or written down as
// unsettled); an account with no store left is retired.
func removeStaffTx(ctx context.Context, tx pgx.Tx, branchID, userID int64, cur *lockedStaff, by *User, unsettled bool, now time.Time) error {
	if cur.via != "" {
		if err := hqRowHere(ctx, tx, branchID, userID); err != nil {
			return err
		}
	}
	if cur.role == "owner" {
		if cur.active {
			if err := keepAnOwner(ctx, tx, branchID, userID); err != nil {
				return err
			}
		}
	}
	if n, err := openDeliveries(ctx, tx, userID, branchID); err != nil {
		return err
	} else if n > 0 {
		return errHasDeliveries
	}
	b, err := loadRqBranch(ctx, tx, branchID)
	if err != nil {
		return err
	}
	if err := leaveSquare(ctx, tx, b, userID, by, unsettled, now); err != nil {
		return err
	}
	// leaving a one-store merchant's only store, the person leaves its bosses too
	mid, one, err := storeMerchant(ctx, tx, branchID)
	if err != nil {
		return err
	}
	if one {
		if _, err := tx.Exec(ctx, `DELETE FROM merchant_roles WHERE merchant_id=$1 AND user_id=$2`, mid, userID); err != nil {
			return err
		}
	}
	if err := retireStaffTx(ctx, tx, b, userID, cur.username, Actor{Type: "staff", ID: by.ID}, b.today(now), now); err != nil {
		return err
	}
	return oneStoreBosses(ctx, tx, branchID)
}

// retireStaffTx takes a person off a store: their role, their place at the
// desk; their shifts from the day from on are given up and they are off the
// rota's usual week (§7.7); an account with no store left is retired.
func retireStaffTx(ctx context.Context, tx pgx.Tx, b *rqBranch, userID int64, username string, actor Actor, from string,
	now time.Time) error {
	branchID := b.id
	if _, err := tx.Exec(ctx, `DELETE FROM user_branch_roles WHERE branch_id=$1 AND user_id=$2`, branchID, userID); err != nil {
		return err
	}
	if err := freeRotaFrom(ctx, tx, branchID, userID, from); err != nil {
		return err
	}
	// The person they were at the desk keeps the bookings (a name the
	// store hands to someone else) but no longer signs in as them: the
	// workbench finds a person by account, so someone still working at
	// another store would otherwise keep reading this store's guests and
	// starting their services (docs/SECURITY_REVIEW_NEW_MODULES.md R2).
	// Nobody books them online meanwhile.
	if _, err := tx.Exec(ctx, `UPDATE service_staff SET user_id=NULL, online=false WHERE branch_id=$1 AND user_id=$2`,
		branchID, userID); err != nil {
		return err
	}
	var elsewhere bool
	// a platform administrator or a news editor who also worked here keeps
	// the account: leaving the store does not retire the platform's sign-in
	// (review 5b80f72 B12a-8)
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_branch_roles WHERE user_id=$1)
		OR EXISTS (SELECT 1 FROM merchant_roles WHERE user_id=$1)
		OR EXISTS (SELECT 1 FROM users WHERE id=$1 AND is_platform_admin)
		OR EXISTS (SELECT 1 FROM news_editors WHERE user_id=$1)`, userID).Scan(&elsewhere); err != nil {
		return err
	}
	if !elsewhere {
		// '~' is not allowed in usernames, so the retired name cannot clash.
		// the number is let go too: its owner can open a store or join
		// another one with it later (M9)
		if _, err := tx.Exec(ctx, `UPDATE users SET active=false, deleted_at=now(), username = username || '~' || id,
			phone_verified_at = NULL WHERE id=$1`, userID); err != nil {
			return err
		}
		if err := endAllSessions(ctx, tx, userID); err != nil {
			return err
		}
	} else {
		// still working at another store: a shift open at this one ends (H2)
		var here bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_shifts WHERE user_id=$1 AND branch_id=$2
			AND ended_at IS NULL AND NOT voided)`, userID, branchID).Scan(&here); err != nil {
			return err
		}
		if here {
			if err := clockOff(ctx, tx, userID, "manager", now, nil); err != nil {
				return err
			}
		}
	}
	if err := audit(ctx, tx, branchID, 0, actor, "staff.delete",
		map[string]any{"user_id": userID, "username": username}); err != nil {
		return err
	}
	return staffChanged(ctx, tx, branchID, userID)
}
