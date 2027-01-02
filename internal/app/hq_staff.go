package app

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// The head office's people page (docs/CHAIN_DESIGN.md §11.1, Q21, mockup
// 12): everyone at the merchant's stores in one list, each with the stores
// they are at and their role and posts there; "加到别的店" puts a person into
// another store without a new account, and moving them (调店) is adding them
// there and taking them off the old store in one go. A person's account is
// one for every store (name, number, password); roles, posts, the rota and
// what the store and the person owe each other stay by store.

// HQStaffPlace is one store a person is at.
type HQStaffPlace struct {
	BranchID   int64  `json:"branch_id"`
	BranchName string `json:"branch_name"`
	Role       string `json:"role"`
	// Via: the role comes from the head office (boss, admin, area).
	Via string `json:"via,omitempty"`
	// Posts are the workbench posts there (rider, packing, station, ...).
	Posts []string `json:"posts"`
	// Reach: the asker may add from or move away from this store.
	Reach bool `json:"reach"`
}

// HQStaffPerson is one row of the people page.
type HQStaffPerson struct {
	UserID      int64  `json:"user_id"`
	DisplayName string `json:"display_name"`
	Username    string `json:"username"`
	Phone       string `json:"phone"`
	// HQRole is their head office role, "" none; HQGroups the area manager's
	// groups by name.
	HQRole   string         `json:"hq_role"`
	HQGroups []string       `json:"hq_groups"`
	Where    []HQStaffPlace `json:"where"`
	// Shifts this month, every store together (§11.1: 考勤按人跨店合计).
	Shifts int `json:"shifts"`
}

// HQStaffStore is a store the asker may add people to.
type HQStaffStore struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	City     string `json:"city"`
	Currency string `json:"currency"`
}

type HQStaffList struct {
	People []HQStaffPerson `json:"people"`
	Stores []HQStaffStore  `json:"stores"`
	// Managers: the asker may make someone a store's manager (the boss and
	// the administrator; an area manager adds order takers and staff, as a
	// store's manager does).
	Managers bool `json:"managers"`
}

// HQStaff lists the people of the stores in reach. The boss and the
// administrator see every store and the head office people who are at no
// store (finance); an area manager sees the people of their stores, and of
// each only the stores in their groups.
func (a *App) HQStaff(ctx context.Context, s *HQScope, now time.Time) (*HQStaffList, error) {
	if !s.Can(PermHQStaff) && !s.ReadOnly {
		return nil, errHQForbidden
	}
	out := &HQStaffList{People: []HQStaffPerson{}, Stores: []HQStaffStore{}, Managers: s.Role == HQBoss || s.Role == HQAdmin}
	if err := rowsEach(ctx, a.DB, `SELECT id, name, COALESCE(city, ''), currency FROM branches
		WHERE merchant_id=$1 AND deleted_at IS NULL AND id = ANY($2) ORDER BY id`, []any{s.MerchantID, s.Branches},
		func(r pgx.Rows) error {
			var b HQStaffStore
			if err := r.Scan(&b.ID, &b.Name, &b.City, &b.Currency); err != nil {
				return err
			}
			out.Stores = append(out.Stores, b)
			return nil
		}); err != nil {
		return nil, err
	}
	idx := map[int64]int{}
	person := func(id int64, name, username, phone string) int {
		i, ok := idx[id]
		if !ok {
			i = len(out.People)
			idx[id] = i
			out.People = append(out.People, HQStaffPerson{UserID: id, DisplayName: name, Username: username, Phone: phone,
				HQGroups: []string{}, Where: []HQStaffPlace{}})
		}
		return i
	}
	if err := rowsEach(ctx, a.DB, `SELECT u.id, u.display_name, u.username, u.phone, b.id, b.name, r.role, COALESCE(r.via, ''),
			COALESCE((SELECT array_agg(p.kind ORDER BY p.kind) FROM staff_posts p WHERE p.user_id = u.id AND p.branch_id = b.id), '{}')
		FROM user_branch_roles r JOIN users u ON u.id = r.user_id JOIN branches b ON b.id = r.branch_id
		WHERE b.merchant_id = $1 AND b.deleted_at IS NULL AND u.deleted_at IS NULL AND b.id = ANY($2)
		ORDER BY u.display_name, u.id, b.id LIMIT 5000`, []any{s.MerchantID, s.Branches}, func(r pgx.Rows) error {
		var id int64
		var name, username, phone string
		var p HQStaffPlace
		if err := r.Scan(&id, &name, &username, &phone, &p.BranchID, &p.BranchName, &p.Role, &p.Via, &p.Posts); err != nil {
			return err
		}
		p.Reach = !s.ReadOnly
		i := person(id, name, username, phone)
		out.People[i].Where = append(out.People[i].Where, p)
		return nil
	}); err != nil {
		return nil, err
	}
	// the head office's own people: their role, and those at no store
	if err := rowsEach(ctx, a.DB, `SELECT u.id, u.display_name, u.username, u.phone, m.role,
			COALESCE((SELECT array_agg(g.name ORDER BY g.position, g.id) FROM store_groups g WHERE g.id = ANY(m.group_ids)), '{}')
		FROM merchant_roles m JOIN users u ON u.id = m.user_id
		WHERE m.merchant_id = $1 AND u.deleted_at IS NULL ORDER BY u.display_name, u.id`, []any{s.MerchantID}, func(r pgx.Rows) error {
		var id int64
		var name, username, phone, role string
		var groups []string
		if err := r.Scan(&id, &name, &username, &phone, &role, &groups); err != nil {
			return err
		}
		if _, ok := idx[id]; !ok && !s.All {
			return nil
		}
		i := person(id, name, username, phone)
		out.People[i].HQRole, out.People[i].HQGroups = role, groups
		return nil
	}); err != nil {
		return nil, err
	}
	// shifts this month, each by its store's own month
	ids := make([]int64, len(out.People))
	for i, p := range out.People {
		ids[i] = p.UserID
	}
	if err := rowsEach(ctx, a.DB, `SELECT sh.user_id, count(*) FROM staff_shifts sh JOIN branches b ON b.id = sh.branch_id
		WHERE sh.user_id = ANY($1) AND b.merchant_id = $2 AND NOT sh.voided
		  AND (sh.started_at AT TIME ZONE b.timezone) >= date_trunc('month', $3::timestamptz AT TIME ZONE b.timezone)
		GROUP BY sh.user_id`, []any{ids, s.MerchantID, now}, func(r pgx.Rows) error {
		var id int64
		var n int
		if err := r.Scan(&id, &n); err != nil {
			return err
		}
		out.People[idx[id]].Shifts = n
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// HQAddInput puts a person into a store (加到别的店). UserID 0 with New is
// a new account (新建员工). MoveFrom takes them off that store in the same
// go (调店).
type HQAddInput struct {
	BranchID int64    `json:"branch_id"`
	Role     string   `json:"role"`
	Posts    []string `json:"posts"`
	MoveFrom int64    `json:"move_from"`
	New      *NewUser `json:"new"`
}

var (
	errAlreadyThere = Err(http.StatusConflict, "ALREADY_THERE", "this person is already at that store")
	errNotThere     = Err(http.StatusNotFound, "NOT_FOUND", "this person is not at that store")
)

// HQAddToStore adds a person to a store of the merchant. The boss and the
// administrator reach every store and may add managers; an area manager adds
// order takers and staff between the stores of their groups, as a store's
// manager does in their store (§11.1). Moving a person off a store goes
// the store's own way: a role the head office gave is changed there, the
// last owner stays, a rider with deliveries on the way stays, and what the
// store and the person owe each other must be square first (W34).
func (a *App) HQAddToStore(ctx context.Context, s *HQScope, by *User, userID int64, in HQAddInput, now time.Time) (int64, error) {
	if !s.Can(PermHQStaff) {
		return 0, errHQForbidden
	}
	if !s.Has(in.BranchID) || in.MoveFrom != 0 && !s.Has(in.MoveFrom) {
		return 0, ErrNotFound
	}
	if in.MoveFrom == in.BranchID {
		return 0, ErrValidation("move to another store")
	}
	switch in.Role {
	case "manager":
		if s.Role != HQBoss && s.Role != HQAdmin {
			return 0, errOwnerOnly
		}
	case "cashier", "staff":
	default:
		return 0, ErrValidation("the role at the store is manager, cashier or staff")
	}
	var posts []PostInput
	for _, p := range in.Posts {
		if p != PostRider && p != PostPacking {
			return 0, ErrValidation("posts given here are rider and packing; the store sets the others")
		}
		if !slices.ContainsFunc(posts, func(x PostInput) bool { return x.Kind == p }) {
			posts = append(posts, PostInput{Kind: p})
		}
	}
	if (userID == 0) == (in.New == nil) {
		return 0, ErrValidation("a person or a new account")
	}
	if in.New != nil && in.MoveFrom != 0 {
		return 0, ErrValidation("a new account is at no store yet")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM branches WHERE id=$1 FOR UPDATE`, in.BranchID); err != nil {
			return err
		}
		// a store that goes without staff turns 员工 on first
		if err := needFeature(ctx, tx, in.BranchID, "staff"); err != nil {
			return err
		}
		if err := checkNewStoreStaff(ctx, tx, in.BranchID); err != nil {
			return err
		}
		if in.New != nil {
			nu := *in.New
			nu.Role, nu.Posts = in.Role, posts
			id, err := createUser(ctx, tx, nu, in.BranchID)
			if err != nil {
				return err
			}
			userID = id
		} else {
			if userID == by.ID {
				return ErrValidation("your own role comes from the head office")
			}
			// the person is someone the asker can see: at a store in reach,
			// or for the boss and the administrator anyone of the merchant
			var known bool
			// (a head office person at no store, for the boss and the
			// administrator, is one too: review 5b80f72 B10-8)
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM user_branch_roles r JOIN users u ON u.id = r.user_id
					JOIN branches b ON b.id = r.branch_id
				WHERE r.user_id=$1 AND b.merchant_id=$2 AND b.deleted_at IS NULL AND u.deleted_at IS NULL AND u.active
				  AND ($4 OR b.id = ANY($3)))
				OR $4 AND EXISTS (SELECT 1 FROM merchant_roles m JOIN users u ON u.id = m.user_id
					WHERE m.user_id=$1 AND m.merchant_id=$2 AND u.deleted_at IS NULL AND u.active)`,
				userID, s.MerchantID, s.Branches, s.All).Scan(&known); err != nil {
				return err
			}
			if !known {
				return ErrNotFound
			}
			added, err := addToStore(ctx, tx, s.MerchantID, in.BranchID, 0, HQOpenPerson{UserID: userID, Role: in.Role})
			if err != nil {
				return err
			}
			if !added {
				return errAlreadyThere
			}
			if len(posts) > 0 {
				if err := setPosts(ctx, tx, userID, in.BranchID, posts); err != nil {
					return err
				}
			}
		}
		if err := audit(ctx, tx, in.BranchID, 0, Actor{Type: "staff", ID: by.ID}, "staff.create",
			map[string]any{"user_id": userID, "role": in.Role, "hq": true, "from": in.MoveFrom}); err != nil {
			return err
		}
		if err := staffChanged(ctx, tx, in.BranchID, userID); err != nil {
			return err
		}
		if in.MoveFrom != 0 {
			cur, err := lockStaff(ctx, tx, in.MoveFrom, userID)
			if errors.Is(err, ErrNotFound) {
				return errNotThere
			}
			if err != nil {
				return err
			}
			// a store's manager and owner leave by the boss's or the
			// administrator's hand, as at the store only its owner does
			if senior(cur.role) && s.Role != HQBoss && s.Role != HQAdmin {
				return errOwnerOnly
			}
			if cur.role == "owner" && s.Role != HQBoss {
				return errOwnerOnly
			}
			if err := removeStaffTx(ctx, tx, in.MoveFrom, userID, cur, by, false, now); err != nil {
				return err
			}
		}
		return hqLog(ctx, tx, s.MerchantID, s.UserID, "staff.add", map[string]any{"user_id": userID, "branch_id": in.BranchID,
			"role": in.Role, "posts": in.Posts, "move_from": in.MoveFrom, "new": in.New != nil})
	})
	return userID, err
}
