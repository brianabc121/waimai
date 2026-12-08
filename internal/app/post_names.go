package app

import (
	"context"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Other posts (docs/CHECKLIST_DESIGN.md §5.3, Q6): names the owner gives to
// what people do besides the workbench's posts (waiter, cleaner, cashier).
// They decide who gets checklists (and training); they take no order tasks.

const postNamesMax = 20

// PostName is one other post of a store.
type PostName struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// People: how many hold it
	People int `json:"people"`
}

func (a *App) PostNames(ctx context.Context, branchID int64) ([]PostName, error) {
	rows, err := a.DB.Query(ctx, `SELECT n.id, n.name, (SELECT count(*) FROM staff_posts p JOIN users u ON u.id = p.user_id
			WHERE p.custom_post_id = n.id AND u.active AND u.deleted_at IS NULL)
		FROM staff_post_names n WHERE n.branch_id=$1 ORDER BY n.sort, n.id`, branchID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (PostName, error) {
		var p PostName
		return p, r.Scan(&p.ID, &p.Name, &p.People)
	})
}

var errPostNameTaken = Err(http.StatusConflict, "POST_NAME_TAKEN", "the store already has a post of that name")

func cleanPostName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 20 {
		return "", ErrValidation("a post needs a name of at most 20 characters")
	}
	return name, nil
}

// SavePostName adds an other post (id 0) or renames one.
func (a *App) SavePostName(ctx context.Context, u *User, branchID, id int64, name string) ([]PostName, error) {
	name, err := cleanPostName(name)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM staff_post_names WHERE branch_id=$1 AND lower(name)=lower($2) AND id <> $3)`,
			branchID, name, id).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return errPostNameTaken
		}
		var old string
		if id == 0 {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM staff_post_names WHERE branch_id=$1`, branchID).Scan(&n); err != nil {
				return err
			}
			if n >= postNamesMax {
				return ErrValidation("a store has at most 20 other posts")
			}
			if _, err := tx.Exec(ctx, `INSERT INTO staff_post_names (branch_id, name, sort) VALUES ($1,$2,$3)`, branchID, name, n); err != nil {
				return err
			}
		} else {
			err := tx.QueryRow(ctx, `SELECT name FROM staff_post_names WHERE id=$1 AND branch_id=$2 FOR UPDATE`, id, branchID).Scan(&old)
			if isNoRows(err) {
				return ErrNotFound
			} else if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE staff_post_names SET name=$3 WHERE id=$1 AND branch_id=$2`, id, branchID, name); err != nil {
				return err
			}
			// the checklists that name it follow the new name in this store's merchant
			if !strings.EqualFold(old, name) {
				if _, err := tx.Exec(ctx, `UPDATE checklist_targets t SET name=$3 FROM checklists c
					WHERE c.id = t.checklist_id AND t.kind='custom' AND lower(t.name)=lower($2)
						AND EXISTS (SELECT 1 FROM checklist_branches cb WHERE cb.checklist_id = c.id AND cb.branch_id=$1)`,
					branchID, old, name); err != nil {
					return err
				}
			}
		}
		if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "staff.post_name", map[string]any{"id": id, "name": name, "was": old}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID})
	})
	if err != nil {
		return nil, err
	}
	return a.PostNames(ctx, branchID)
}

// DeletePostName removes an other post; the people who held it no longer do.
func (a *App) DeletePostName(ctx context.Context, u *User, branchID, id int64) ([]PostName, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var users []int64
		if err := tx.QueryRow(ctx, `SELECT ARRAY(SELECT user_id FROM staff_posts WHERE custom_post_id=$1)`, id).Scan(&users); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `DELETE FROM staff_post_names WHERE id=$1 AND branch_id=$2`, id, branchID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: u.ID}, "staff.post_name_delete", map[string]any{"id": id}); err != nil {
			return err
		}
		return notify(ctx, tx, Event{BranchID: branchID, RiderIDs: users})
	})
	if err != nil {
		return nil, err
	}
	return a.PostNames(ctx, branchID)
}
