package app

import "context"

// What pages need that only pick a good, or only set up the store: the whole
// item list (AdminMenu) is some 25 queries and, at 400 goods, 250 KB
// (docs/MERCHANT_PERF_DESIGN.md SD11).

// StoreSetup is the store with its delivery zones and kitchen stations.
type StoreSetup struct {
	Branch   *Branch   `json:"branch"`
	Zones    []Zone    `json:"zones"`
	Stations []Station `json:"stations"`
}

func (a *App) StoreSetup(ctx context.Context, branchID int64) (*StoreSetup, error) {
	out := &StoreSetup{}
	var err error
	if out.Branch, err = a.BranchByID(ctx, branchID); err != nil {
		return nil, err
	}
	if out.Zones, err = loadZones(ctx, a.DB, branchID, false); err != nil {
		return nil, err
	}
	out.Stations, err = a.ListStations(ctx, branchID)
	return out, err
}

// GoodName is a good as a page that picks one shows it.
type GoodName struct {
	ID        int64  `json:"id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	NameEn    string `json:"name_en"`
	Price     int64  `json:"price"`
	Kind      string `json:"kind"`
	ImageURL  string `json:"image_url"`
	Published bool   `json:"published"`
}

type GoodNames struct {
	ID     int64      `json:"id"`
	Name   string     `json:"name"`
	NameEn string     `json:"name_en"`
	Items  []GoodName `json:"items"`
}

// GoodNames are the store's categories and what is in them, in the order of
// AdminMenu and the same ones.
func (a *App) GoodNames(ctx context.Context, branchID int64) ([]GoodNames, error) {
	out := []GoodNames{}
	at := map[int64]int{}
	rows, err := a.DB.Query(ctx, `SELECT c.id, c.name, c.name_en, i.id, i.code, i.name, i.name_en, i.price, i.kind, i.image_url, i.published
		FROM menu_categories c LEFT JOIN menu_items i ON i.category_id = c.id AND i.branch_id = c.branch_id AND NOT i.archived
		WHERE c.branch_id = $1 AND NOT c.archived ORDER BY c.sort, c.id, i.sort, i.id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c GoodNames
		var id, price *int64
		var code, name, en, kind, image *string
		var published *bool
		if err := rows.Scan(&c.ID, &c.Name, &c.NameEn, &id, &code, &name, &en, &price, &kind, &image, &published); err != nil {
			return nil, err
		}
		n, ok := at[c.ID]
		if !ok {
			c.Items = []GoodName{}
			n = len(out)
			at[c.ID] = n
			out = append(out, c)
		}
		if id != nil {
			out[n].Items = append(out[n].Items, GoodName{ID: *id, Code: *code, Name: *name, NameEn: *en, Price: *price, Kind: *kind, ImageURL: *image, Published: *published})
		}
	}
	return out, rows.Err()
}
