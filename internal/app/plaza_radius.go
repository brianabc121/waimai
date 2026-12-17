package app

import (
	"context"
	"math"

	"github.com/jackc/pgx/v5"
)

// Where a post is (docs/PLAZA_RADIUS_DESIGN.md §7, brian 2026-12-01): every
// post has a point, taken for its writer, who never picks a city. A store's
// post is where the store is; a customer's is where the store they tagged
// is, else where they are, else their address, else the store of their last
// order, else the middle of the city they are looking at. The city a point
// is of (its "归属城市", §8) is what the platform manages it by.

// postPlace is where a customer's post goes.
type postPlace struct {
	at    LatLng
	plaza *plazaInfo
	area  string
	// by: where the point came from: position, address, order, city
	by string
}

// customerPoint is where a customer is for a post that tags no store (§7):
// where they say they are (the mall's place), their address, the store of
// their last finished order; nil when none is known.
func customerPoint(ctx context.Context, q Querier, customerID int64, at *LatLng) (*LatLng, string, error) {
	if at != nil && validLatLng(*at) {
		return at, "position", nil
	}
	var lat, lng float64
	err := q.QueryRow(ctx, `SELECT lat, lng FROM customer_addresses WHERE customer_id=$1 AND deleted_at IS NULL AND lat IS NOT NULL
		ORDER BY is_default DESC, last_used_at DESC NULLS LAST, id DESC LIMIT 1`, customerID).Scan(&lat, &lng)
	if err == nil {
		return &LatLng{lat, lng}, "address", nil
	}
	if !isNoRows(err) {
		return nil, "", err
	}
	err = q.QueryRow(ctx, `SELECT b.lat, b.lng FROM orders o JOIN branches b ON b.id = o.branch_id
		WHERE o.customer_id=$1 AND o.fulfillment_status IN ('delivered', 'picked_up') AND b.lat IS NOT NULL AND b.lng IS NOT NULL
		ORDER BY coalesce(o.completed_at, o.updated_at) DESC LIMIT 1`, customerID).Scan(&lat, &lng)
	if err == nil {
		return &LatLng{lat, lng}, "order", nil
	}
	if isNoRows(err) {
		return nil, "", nil
	}
	return nil, "", err
}

// branchPoint is where a store is and the city of its address; nil while it is not on the map.
func branchPoint(ctx context.Context, q Querier, branchID int64) (*LatLng, string, error) {
	var lat, lng *float64
	var city string
	if err := q.QueryRow(ctx, `SELECT lat, lng, city FROM branches WHERE id=$1`, branchID).Scan(&lat, &lng, &city); err != nil {
		return nil, "", err
	}
	if lat == nil || lng == nil {
		return nil, city, nil
	}
	return &LatLng{*lat, *lng}, city, nil
}

// circleOf is a city the channels are read in, nil for none (0, gone) or
// one with no middle yet: the channels read around the reader then.
func circleOf(ctx context.Context, q Querier, plazaID int64) (*plazaInfo, error) {
	if plazaID == 0 {
		return nil, nil
	}
	p, err := loadPlaza(ctx, q, plazaID)
	if err == errPlazaNotFound || err == nil && p.Center == nil {
		return nil, nil
	}
	return p, err
}

// allPlazas loads every city with its middle and reach.
func allPlazas(ctx context.Context, q Querier) ([]*plazaInfo, error) {
	rows, err := q.Query(ctx, `SELECT `+plazaInfoCols+plazaInfoFrom+` ORDER BY p.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanPlaza)
}

// plazaAt is the city a point is of (§8), and the city of the address
// there (Makati, §6.3): the city of the nearest store within 50 km when
// customers see it; else the nearest city customers see whose circle holds
// the point, in that store's country when there is one; else that store's
// city, which customers do not see (the caller says so). Nil: no city near.
func (a *App) plazaAt(ctx context.Context, q Querier, rules CommunityRules, at LatLng) (*plazaInfo, string, error) {
	reach := plazaNearKm / 111.32
	cos := math.Max(0.2, math.Cos(at[0]*math.Pi/180))
	var storePlaza int64
	var country, city string
	var sLat, sLng float64
	err := q.QueryRow(ctx, `SELECT pc.plaza_id, pc.country_code, b.city, b.lat, b.lng FROM branches b JOIN `+plazaCityOf+`
		WHERE `+plazaStoreSQL+` AND b.lat BETWEEN $1 AND $2 AND b.lng BETWEEN $3 AND $4
		ORDER BY power(b.lat - $5, 2) + power((b.lng - $6) * $7, 2), b.id LIMIT 1`,
		at[0]-reach, at[0]+reach, at[1]-reach/cos, at[1]+reach/cos, at[0], at[1], cos).Scan(&storePlaza, &country, &city, &sLat, &sLng)
	if err != nil && !isNoRows(err) {
		return nil, "", err
	}
	area := ""
	if storePlaza != 0 && metresBetween(at, LatLng{sLat, sLng}) <= plazaAreaKm*1000 {
		area = city
	}
	all, err := allPlazas(ctx, q)
	if err != nil {
		return nil, "", err
	}
	var own, best *plazaInfo
	bestM := math.Inf(1)
	for _, p := range all {
		if p.ID == storePlaza {
			own = p
		}
		if p.Mode == "closed" || !p.shown(rules) || !p.holds(at) || (country != "" && p.Country != country) {
			continue
		}
		if m := metresBetween(at, *p.Center); m < bestM {
			best, bestM = p, m
		}
	}
	switch {
	case own != nil && own.Mode != "closed" && own.shown(rules):
		return own, area, nil
	case best != nil:
		return best, area, nil
	}
	return own, area, nil
}

// customerPlace is where a customer's post that tags no store goes (§7):
// their point, or the middle of the city they look at (viewing) when no
// point of theirs is known.
func (a *App) customerPlace(ctx context.Context, q Querier, rules CommunityRules, customerID int64, at *LatLng, viewing int64) (*postPlace, error) {
	pt, by, err := customerPoint(ctx, q, customerID, at)
	if err != nil {
		return nil, err
	}
	if pt == nil {
		if viewing == 0 {
			return nil, errPlazaUnknown
		}
		p, err := loadPlaza(ctx, q, viewing)
		if err == errPlazaNotFound || err == nil && p.Center == nil {
			return nil, errPlazaUnknown
		}
		if err != nil {
			return nil, err
		}
		return &postPlace{at: *p.Center, plaza: p, area: p.Name, by: "city"}, nil
	}
	p, area, err := a.plazaAt(ctx, q, rules, *pt)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, errPlazaUnknown
	}
	if area == "" {
		area = p.Name
	}
	return &postPlace{at: *pt, plaza: p, area: area, by: by}, nil
}

// PostWhere is where a customer's post would go, said on the page they write
// it on (§7): "会出现在：大马尼拉附近 100 公里 · 位置 Makati 附近".
type PostWhere struct {
	City *PlazaCity `json:"city"`
	Area string     `json:"area"`
	// By: where its point comes from: store (the tagged one), position, address, order, city
	By string `json:"by"`
}

// PostWhereOf says where a customer's post would go: about the store of an
// order of theirs, or from where they are (at), or the city they look at.
func (a *App) PostWhereOf(ctx context.Context, customerID int64, at *LatLng, viewing int64, orderNo, lang string) (*PostWhere, error) {
	rules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	if err := a.syncPlazas(ctx); err != nil {
		return nil, err
	}
	out := &PostWhere{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if orderNo != "" {
			var branchID int64
			err := tx.QueryRow(ctx, `SELECT o.branch_id FROM orders o WHERE o.order_no = $2 AND `+tagOrderSQL, customerID, orderNo).Scan(&branchID)
			if isNoRows(err) {
				return errTagNotYours
			}
			if err != nil {
				return err
			}
			id, err := branchPlaza(ctx, tx, branchID)
			if err != nil {
				return err
			}
			pt, city, err := branchPoint(ctx, tx, branchID)
			if err != nil {
				return err
			}
			if id != 0 {
				p, err := loadPlaza(ctx, tx, id)
				if err != nil {
					return err
				}
				c := p.city(rules, lang)
				out.City = &c
			}
			if pt != nil {
				out.Area, out.By = city, "store"
				return nil
			}
		}
		pl, err := a.customerPlace(ctx, tx, rules, customerID, at, viewing)
		if err != nil {
			return err
		}
		if out.City == nil {
			c := pl.plaza.city(rules, lang)
			out.City = &c
		}
		out.Area, out.By = pl.area, pl.by
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// PlazaReach is where a store's posts show in the plaza, said on the page
// it writes them on (§12): the city and its reach, or that the store is not
// on the map yet, so its posts stay out of the plaza.
type PlazaReach struct {
	City     string `json:"city"`
	RadiusKm int    `json:"radius_km"`
	Located  bool   `json:"located"`
}

func (a *App) plazaReach(ctx context.Context, branchID int64) (*PlazaReach, error) {
	out := &PlazaReach{}
	var plazaID *int64
	if err := a.DB.QueryRow(ctx, `SELECT b.lat IS NOT NULL AND b.lng IS NOT NULL,
			(SELECT pc.plaza_id FROM plaza_cities pc WHERE `+plazaCityMatch+`)
		FROM branches b WHERE b.id=$1`, branchID).Scan(&out.Located, &plazaID); err != nil {
		return nil, err
	}
	if plazaID != nil {
		p, err := loadPlaza(ctx, a.DB, *plazaID)
		if err != nil && err != errPlazaNotFound {
			return nil, err
		}
		if p != nil {
			out.City, out.RadiusKm = p.Name, p.RadiusKm
		}
	}
	return out, nil
}
