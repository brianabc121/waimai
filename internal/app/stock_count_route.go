package app

// 盘点的路线和分人 (docs/INVENTORY_FORM_DESIGN.md §9, Q10, Q11): a count sheet
// keeps the order one walks the store in (its places, the stock items of
// each as they stand on the shelves) and who counts each place; whoever
// counts may change the order of the count in hand, and a manager may keep
// it for the sheet. A count shows each place: counted, being counted (by
// whom), nobody yet (我来盘这里). Several people count one count at the same
// time, each a place; a place given to someone may be counted by anyone (to
// stand in), it is only theirs first.

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"
)

const countRouteMax = 500

// PlacePerson is who counts a place of a count sheet.
type PlacePerson struct {
	PlaceID int64 `json:"place_id"`
	UserID  int64 `json:"user_id"`
}

// CountPlace is a place of a count: its lines, how many are counted, who it
// is given to on the sheet, who took it in this count and who counted there.
type CountPlace struct {
	PlaceID int64    `json:"place_id"`
	Name    string   `json:"name"`
	Lines   int      `json:"lines"`
	Counted int      `json:"counted"`
	Items   []string `json:"items"`
	UserID  *int64   `json:"user_id"`
	User    string   `json:"user"`
	ByID    *int64   `json:"by_id"`
	By      string   `json:"by"`
	Names   []string `json:"names"`
	// Mine: given to the one asking or taken by them
	Mine bool `json:"mine"`
}

// sheetPeople fills in who counts each place of the sheets.
func sheetPeople(ctx context.Context, q Querier, sheets []CountSheet) error {
	if len(sheets) == 0 {
		return nil
	}
	at := map[int64]int{}
	ids := make([]int64, len(sheets))
	for i, c := range sheets {
		at[c.ID], ids[i] = i, c.ID
	}
	return rowsEach(ctx, q, `SELECT sheet_id, place_id, user_id FROM count_sheet_places WHERE sheet_id = ANY($1) ORDER BY sheet_id, place_id`,
		[]any{ids}, func(r pgx.Rows) error {
			var sid int64
			var p PlacePerson
			if err := r.Scan(&sid, &p.PlaceID, &p.UserID); err != nil {
				return err
			}
			sheets[at[sid]].People = append(sheets[at[sid]].People, p)
			return nil
		})
}

// countPlaces sums a count's lines up by place, in the order of its lines:
// a stock item kept in several places is a line in each (its parts, G4),
// a place only such parts are in after the others.
func countPlaces(ctx context.Context, q Querier, u *User, c *StockCount) error {
	c.Places = []CountPlace{}
	at := map[int64]int{}
	names := map[int64]map[string]bool{}
	add := func(pid int64, place, name string, qty *int64, by string) {
		i, ok := at[pid]
		if !ok {
			i = len(c.Places)
			at[pid] = i
			c.Places = append(c.Places, CountPlace{PlaceID: pid, Name: place, Items: []string{}, Names: []string{}})
			names[pid] = map[string]bool{}
		}
		p := &c.Places[i]
		p.Lines++
		if len(p.Items) < 4 {
			p.Items = append(p.Items, name)
		}
		if qty != nil {
			p.Counted++
			if by != "" && !names[pid][by] {
				names[pid][by] = true
				p.Names = append(p.Names, by)
			}
		}
	}
	for _, l := range c.Lines {
		if len(l.Parts) == 0 {
			add(l.PlaceID, l.Place, l.Name, l.Qty, l.CountedBy)
		} else if _, ok := at[l.PlaceID]; !ok {
			// its first place takes its turn as a line would
			at[l.PlaceID] = len(c.Places)
			c.Places = append(c.Places, CountPlace{PlaceID: l.PlaceID, Name: l.Place, Items: []string{}, Names: []string{}})
			names[l.PlaceID] = map[string]bool{}
		}
	}
	for _, l := range c.Lines {
		for _, p := range l.Parts {
			add(p.PlaceID, p.Place, l.Name, p.Qty, p.CountedBy)
		}
	}
	// a place with nothing to count in it (the first place of a stock item
	// no longer kept there)
	c.Places = slices.DeleteFunc(c.Places, func(p CountPlace) bool { return p.Lines == 0 })
	// numbered again from nothing: a place taken out keeps no old number
	// (review 5b80f72 B08-5: it pointed past the end, and the count 500'd)
	clear(at)
	for i, p := range c.Places {
		at[p.PlaceID] = i
	}
	me := int64(0)
	if u != nil {
		me = u.ID
	}
	// given on the sheet
	if c.SheetID != nil {
		if err := rowsEach(ctx, q, `SELECT p.place_id, p.user_id, `+fmt.Sprintf(personName, "u")+` FROM count_sheet_places p JOIN users u ON u.id = p.user_id
			WHERE p.sheet_id=$1`, []any{*c.SheetID}, func(r pgx.Rows) error {
			var pid, uid int64
			var name string
			if err := r.Scan(&pid, &uid, &name); err != nil {
				return err
			}
			if i, ok := at[pid]; ok {
				c.Places[i].UserID, c.Places[i].User = &uid, name
				c.Places[i].Mine = c.Places[i].Mine || uid == me
				c.Split = true
			}
			return nil
		}); err != nil {
			return err
		}
	}
	// taken in this count
	return rowsEach(ctx, q, `SELECT k.place_id, k.user_id, `+fmt.Sprintf(personName, "u")+` FROM stock_count_claims k JOIN users u ON u.id = k.user_id
		WHERE k.doc_id=$1`, []any{c.ID}, func(r pgx.Rows) error {
		var pid, uid int64
		var name string
		if err := r.Scan(&pid, &uid, &name); err != nil {
			return err
		}
		if i, ok := at[pid]; ok {
			c.Places[i].ByID, c.Places[i].By = &uid, name
			c.Places[i].Mine = c.Places[i].Mine || uid == me
		}
		return nil
	})
}

// ClaimCountPlace is 我来盘这里: the place is taken by the one asking, unless
// someone took it first (it stays theirs; anyone may still count there).
func (a *App) ClaimCountPlace(ctx context.Context, u *User, branchID, docID, placeID int64, actor Actor) (*StockCount, error) {
	by := moveUser(actor)
	if by == nil {
		return nil, ErrValidation("a place is taken by someone of the store")
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := countOpen(ctx, tx, branchID, docID); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM stock_count_lines WHERE doc_id=$1 AND COALESCE(place_id, 0)=$2)
			+ (SELECT count(*) FROM stock_count_parts WHERE doc_id=$1 AND place_id=$2)`, docID, placeID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		_, err := tx.Exec(ctx, `INSERT INTO stock_count_claims (doc_id, place_id, user_id) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`,
			docID, placeID, by)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.StockCountOne(ctx, u, branchID, docID)
}

// countOpen locks a count being counted.
func countOpen(ctx context.Context, tx pgx.Tx, branchID, docID int64) error {
	var status string
	err := tx.QueryRow(ctx, `SELECT status FROM stock_docs WHERE id=$1 AND branch_id=$2 AND kind='count' FOR UPDATE`, docID, branchID).
		Scan(&status)
	if isNoRows(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	if status != "counting" {
		return Err(http.StatusConflict, "COUNT_CLOSED", "the count was handed in")
	}
	return nil
}

// OrderCountLines puts the lines of a count in the order given (every
// stock item of it once): the shelves as they stand, for this count only.
func (a *App) OrderCountLines(ctx context.Context, u *User, branchID, docID int64, items []int64) (*StockCount, error) {
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := countOpen(ctx, tx, branchID, docID); err != nil {
			return err
		}
		var have []int64
		if err := rowsEach(ctx, tx, `SELECT stock_item_id FROM stock_count_lines WHERE doc_id=$1 ORDER BY stock_item_id`, []any{docID},
			func(r pgx.Rows) error {
				var id int64
				if err := r.Scan(&id); err != nil {
					return err
				}
				have = append(have, id)
				return nil
			}); err != nil {
			return err
		}
		got := slices.Clone(items)
		slices.Sort(got)
		if !slices.Equal(got, have) {
			return ErrValidation("the order names each line of the count once")
		}
		_, err := tx.Exec(ctx, `UPDATE stock_count_lines l SET sort = x.i FROM unnest($2::bigint[]) WITH ORDINALITY AS x(id, i)
			WHERE l.doc_id=$1 AND l.stock_item_id = x.id`, docID, items)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.StockCountOne(ctx, u, branchID, docID)
}

// CountRoute is a count sheet's route: its places in order with who counts
// each and their stock items in order, as a count of it would have them now.
type CountRoute struct {
	Places []RoutePlace `json:"places"`
}

type RoutePlace struct {
	PlaceID int64       `json:"place_id"`
	Name    string      `json:"name"`
	UserID  *int64      `json:"user_id"`
	Items   []RouteItem `json:"items"`
}

type RouteItem struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Unit string `json:"unit"`
}

func (a *App) CountSheetRoute(ctx context.Context, branchID, sheetID int64) (*CountRoute, error) {
	all, err := a.CountSheets(ctx, nil, branchID, false)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(all, func(c CountSheet) bool { return c.ID == sheetID })
	if i < 0 {
		return nil, ErrNotFound
	}
	c := &all[i]
	items, err := sheetItems(ctx, a.DB, branchID, c)
	if err != nil {
		return nil, err
	}
	out := &CountRoute{Places: []RoutePlace{}}
	for _, x := range items {
		pid := int64(0)
		if x.placeID != nil {
			pid = *x.placeID
		}
		if n := len(out.Places); n == 0 || out.Places[n-1].PlaceID != pid {
			p := RoutePlace{PlaceID: pid, Name: x.place, Items: []RouteItem{}}
			for _, pp := range c.People {
				if pp.PlaceID == pid {
					uid := pp.UserID
					p.UserID = &uid
				}
			}
			out.Places = append(out.Places, p)
		}
		p := &out.Places[len(out.Places)-1]
		p.Items = append(p.Items, RouteItem{ID: x.id, Name: x.name, Unit: x.unit})
	}
	return out, nil
}

// CountRouteInput: the places in order, the stock items in order, and who
// counts each place (nil: as it was; a place left out: whoever is free).
type CountRouteInput struct {
	PlaceOrder []int64        `json:"place_order"`
	ItemOrder  []int64        `json:"item_order"`
	People     *[]PlacePerson `json:"people"`
	// Part: the orders are of part of the sheet only (one count of a sheet
	// counted in turns): fitted into the route kept where they were, the
	// rest kept as it was (review 5b80f72 B08-6: the rest's order was lost)
	Part bool `json:"part"`
}

// countRouteItemsMax is how many stock items a route puts in order: a whole
// store's (review 5b80f72 B08-7: a sheet of 600 could keep no route, nor
// who counts each place).
const countRouteItemsMax = 5000

// fitRoute puts part of a route in its new order into the route kept: the
// part takes the place of the first of it in the route, the others stay
// where they were; ones new to the route go there too.
func fitRoute(kept, part []int64) []int64 {
	in := map[int64]bool{}
	for _, x := range part {
		in[x] = true
	}
	out := make([]int64, 0, len(kept)+len(part))
	put := false
	for _, x := range kept {
		if !in[x] {
			out = append(out, x)
			continue
		}
		if !put {
			out = append(out, part...)
			put = true
		}
	}
	if !put {
		out = append(out, part...)
	}
	return out
}

// SaveCountRoute keeps a count sheet's route (and who counts each place).
func (a *App) SaveCountRoute(ctx context.Context, branchID, sheetID int64, in CountRouteInput) (*CountRoute, error) {
	if in.PlaceOrder == nil {
		in.PlaceOrder = []int64{}
	}
	if in.ItemOrder == nil {
		in.ItemOrder = []int64{}
	}
	once := func(xs []int64) bool {
		ys := slices.Clone(xs)
		slices.Sort(ys)
		return len(slices.Compact(ys)) == len(xs)
	}
	if len(in.PlaceOrder) > countRouteMax || len(in.ItemOrder) > countRouteItemsMax {
		return nil, ErrValidation(fmt.Sprintf("a route has up to %d places and %d stock items", countRouteMax, countRouteItemsMax))
	}
	if !once(in.PlaceOrder) || !once(in.ItemOrder) {
		return nil, ErrValidation("a route names each place and stock item once")
	}
	mid, err := merchantOfBranch(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	var places, users []int64
	if in.People != nil {
		for _, p := range *in.People {
			if slices.Contains(places, p.PlaceID) {
				return nil, ErrValidation("a place is counted by one person")
			}
			places, users = append(places, p.PlaceID), append(users, p.UserID)
		}
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM count_sheets WHERE id=$1 AND branch_id=$2 AND NOT archived)`,
			sheetID, branchID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		var np, ni, nq, nu int
		if err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM stock_places WHERE branch_id=$1 AND id = ANY($2)),
			(SELECT count(*) FROM stock_items WHERE merchant_id=$3 AND id = ANY($4)),
			(SELECT count(*) FROM stock_places WHERE branch_id=$1 AND id = ANY($5)),
			(SELECT count(*) FROM unnest($6::bigint[]) x(id) WHERE EXISTS (SELECT 1 FROM user_branch_roles r WHERE r.branch_id=$1 AND r.user_id = x.id))`,
			branchID, in.PlaceOrder, mid, in.ItemOrder, places, users).Scan(&np, &ni, &nq, &nu); err != nil {
			return err
		}
		if np != len(in.PlaceOrder) || ni != len(in.ItemOrder) || nq != len(places) || nu != len(users) {
			return ErrValidation("a place, stock item or person is not this store's")
		}
		placeOrder, itemOrder := in.PlaceOrder, in.ItemOrder
		if in.Part {
			var keptPlaces, keptItems []int64
			if err := tx.QueryRow(ctx, `SELECT place_order, item_order FROM count_sheets WHERE id=$1 FOR UPDATE`, sheetID).
				Scan(&keptPlaces, &keptItems); err != nil {
				return err
			}
			placeOrder, itemOrder = fitRoute(keptPlaces, placeOrder), fitRoute(keptItems, itemOrder)
			if len(placeOrder) > countRouteMax || len(itemOrder) > countRouteItemsMax {
				return ErrValidation(fmt.Sprintf("a route has up to %d places and %d stock items", countRouteMax, countRouteItemsMax))
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE count_sheets SET place_order=$2, item_order=$3, updated_at=now() WHERE id=$1`,
			sheetID, placeOrder, itemOrder); err != nil {
			return err
		}
		if in.People == nil {
			return nil
		}
		if _, err := tx.Exec(ctx, `DELETE FROM count_sheet_places WHERE sheet_id=$1`, sheetID); err != nil {
			return err
		}
		for i := range places {
			if _, err := tx.Exec(ctx, `INSERT INTO count_sheet_places (sheet_id, place_id, user_id) VALUES ($1,$2,$3)`,
				sheetID, places[i], users[i]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return a.CountSheetRoute(ctx, branchID, sheetID)
}
