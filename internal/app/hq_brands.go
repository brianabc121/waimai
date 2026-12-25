package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Brands up to the head office (docs/CHAIN_DESIGN.md §8.1, §9.1, §24.11).
//
// A chain brand (一品湘) is the merchant's: its name, code, colour, pictures
// and its members. A store "opens" the brand by having an outlet of it,
// which is a row of brands like any (一品湘（BGC 店）): the store's own page,
// hours, pause, platform shops and reviews, and everything orders, members,
// coupons and chats already hang on. The outlet carries its brand's code,
// colour and pictures, written there by the head office for every outlet at
// once. A store's main brand can itself be the outlet ("this store is
// 一品湘"), or the store opens one more.
//
// Members: one list and one run of numbers for the brand, kept under its
// first outlet (chain_brands.member_brand_id); every outlet looks members up
// and numbers them there (memberBrand). A store's own members join the list
// when its brand becomes an outlet: the same phone number is one member, the
// others get the next numbers and keep their old ones in former_nos (LS5).
// Parcel stores stay out: their marks (唛头) name members by store.

// ChainBrand is one of the head office's brands, with its outlets.
type ChainBrand struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	NameEn   string `json:"name_en"`
	Code     string `json:"code"`
	Slug     string `json:"slug"`
	Color    string `json:"color"`
	LogoURL  string `json:"logo_url"`
	CoverURL string `json:"cover_url"`
	Intro    string `json:"intro"`
	Status   string `json:"status"`
	// MemberBrandID: the outlet the brand's members are kept under.
	MemberBrandID *int64 `json:"member_brand_id"`
	// Members: live members of the brand, at every outlet.
	Members int           `json:"members"`
	Outlets []ChainOutlet `json:"outlets"`
	// MenuHQ: the head office set the brand's catalog when it last handed
	// it down (§8.2), and when
	MenuHQ          bool       `json:"menu_hq"`
	MenuPublishedAt *time.Time `json:"menu_published_at"`
}

// ChainOutlet is a store's outlet of a chain brand.
type ChainOutlet struct {
	BrandID   int64  `json:"brand_id"`
	BranchID  int64  `json:"branch_id"`
	StoreName string `json:"store_name"`
	Name      string `json:"name"`
	NameEn    string `json:"name_en"`
	Slug      string `json:"slug"`
	StoreNo   int    `json:"store_no"`
	IsMain    bool   `json:"is_main"`
	DineIn    bool   `json:"dine_in"`
	Delivery  bool   `json:"delivery"`
	// OpenTime, CloseTime: the outlet's own hours; empty = the store's.
	OpenTime   string `json:"open_time"`
	CloseTime  string `json:"close_time"`
	StoreOpen  string `json:"store_open"`
	StoreClose string `json:"store_close"`
	Paused     bool   `json:"paused"`
	Status     string `json:"status"`
	// StoreStatus: the store's own (open, paused, preparing, suspended).
	StoreStatus string `json:"store_status"`
	// Platforms: the delivery platforms the outlet has a shop on.
	Platforms []string `json:"platforms"`
	InReach   bool     `json:"in_reach"`
}

// HQStoreBrand is a brand of a store, for opening a chain brand there or
// making one of it.
type HQStoreBrand struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	NameEn       string `json:"name_en"`
	Code         string `json:"code"`
	Color        string `json:"color"`
	IsMain       bool   `json:"is_main"`
	DineIn       bool   `json:"dine_in"`
	Delivery     bool   `json:"delivery"`
	Status       string `json:"status"`
	ChainBrandID *int64 `json:"chain_brand_id"`
	// Members: live members kept under it.
	Members int `json:"members"`
}

type HQBrandStore struct {
	ID         int64          `json:"id"`
	Name       string         `json:"name"`
	Slug       string         `json:"slug"`
	OpenTime   string         `json:"open_time"`
	CloseTime  string         `json:"close_time"`
	Parcel     bool           `json:"parcel"`
	Brands     []HQStoreBrand `json:"brands"`
	BrandLimit int            `json:"brand_limit"`
}

// HQBrands is the head office's brands page.
type HQBrands struct {
	Brands []ChainBrand   `json:"brands"`
	Stores []HQBrandStore `json:"stores"`
}

var (
	errChainParcel  = Err(http.StatusConflict, "CHAIN_BRAND_PARCEL", "a parcel store's members go by its marks: it cannot take a head office brand")
	errOutletTaken  = Err(http.StatusConflict, "OUTLET_TAKEN", "the store already has an outlet of this brand")
	errMainIsOutlet = Err(http.StatusConflict, "MAIN_IS_OUTLET", "this store is already an outlet of another brand")
	errChainOutlet  = Err(http.StatusConflict, "CHAIN_OUTLET", "this brand is already the head office's")
)

const chainBrandCols = `id, name, name_en, code, slug, color, logo_url, cover_url, intro, status, member_brand_id`

func scanChainBrand(row interface{ Scan(...any) error }) (*ChainBrand, error) {
	var c ChainBrand
	err := row.Scan(&c.ID, &c.Name, &c.NameEn, &c.Code, &c.Slug, &c.Color, &c.LogoURL, &c.CoverURL, &c.Intro,
		&c.Status, &c.MemberBrandID)
	if isNoRows(err) {
		return nil, ErrNotFound
	}
	return &c, err
}

func loadChainBrand(ctx context.Context, q Querier, merchantID, id int64, lock bool) (*ChainBrand, error) {
	sql := `SELECT ` + chainBrandCols + ` FROM chain_brands WHERE id=$1 AND merchant_id=$2`
	if lock {
		sql += ` FOR UPDATE`
	}
	return scanChainBrand(q.QueryRow(ctx, sql, id, merchantID))
}

// HQBrandsOf reads the head office's brands, their outlets, and the stores
// in reach with their brands.
func (a *App) HQBrandsOf(ctx context.Context, s *HQScope) (*HQBrands, error) {
	if !s.Can(PermHQBrands) {
		return nil, errHQForbidden
	}
	out := &HQBrands{Brands: []ChainBrand{}, Stores: []HQBrandStore{}}
	idx := map[int64]int{}
	if err := rowsEach(ctx, a.DB, `SELECT `+chainBrandCols+`,
			(SELECT count(*) FROM store_members m WHERE m.brand_id = c.member_brand_id AND `+liveMemberM+`),
			COALESCE((c.menu_live->>'own_menu')::bool, false), c.menu_published_at
		FROM chain_brands c WHERE merchant_id=$1 ORDER BY sort, id`, []any{s.MerchantID}, func(r pgx.Rows) error {
		var c ChainBrand
		if err := r.Scan(&c.ID, &c.Name, &c.NameEn, &c.Code, &c.Slug, &c.Color, &c.LogoURL, &c.CoverURL, &c.Intro,
			&c.Status, &c.MemberBrandID, &c.Members, &c.MenuHQ, &c.MenuPublishedAt); err != nil {
			return err
		}
		c.Outlets = []ChainOutlet{}
		idx[c.ID] = len(out.Brands)
		out.Brands = append(out.Brands, c)
		return nil
	}); err != nil {
		return nil, err
	}
	var merchantStatus string
	if err := a.DB.QueryRow(ctx, `SELECT status FROM merchants WHERE id=$1`, s.MerchantID).Scan(&merchantStatus); err != nil {
		return nil, err
	}
	at := map[int64][2]int{}
	if err := rowsEach(ctx, a.DB, `SELECT br.chain_brand_id, br.id, br.branch_id, b.name, br.name, br.name_en, br.slug, br.store_no,
			br.is_main, br.dine_in, br.delivery, br.open_time, br.close_time, b.open_time, b.close_time, br.paused, br.status,
			b.paused, b.opened_at IS NULL
		FROM brands br JOIN branches b ON b.id = br.branch_id JOIN chain_brands c ON c.id = br.chain_brand_id
		WHERE c.merchant_id=$1 AND b.deleted_at IS NULL ORDER BY b.id`, []any{s.MerchantID}, func(r pgx.Rows) error {
		var cid int64
		var o ChainOutlet
		var paused, preparing bool
		if err := r.Scan(&cid, &o.BrandID, &o.BranchID, &o.StoreName, &o.Name, &o.NameEn, &o.Slug, &o.StoreNo, &o.IsMain,
			&o.DineIn, &o.Delivery, &o.OpenTime, &o.CloseTime, &o.StoreOpen, &o.StoreClose, &o.Paused, &o.Status,
			&paused, &preparing); err != nil {
			return err
		}
		o.StoreStatus = storeStatus(paused, preparing, merchantStatus)
		o.InReach = s.Has(o.BranchID)
		o.Platforms = []string{}
		i := idx[cid]
		at[o.BrandID] = [2]int{i, len(out.Brands[i].Outlets)}
		out.Brands[i].Outlets = append(out.Brands[i].Outlets, o)
		return nil
	}); err != nil {
		return nil, err
	}
	if len(at) > 0 {
		ids := make([]int64, 0, len(at))
		for id := range at {
			ids = append(ids, id)
		}
		if err := rowsEach(ctx, a.DB, `SELECT bp.brand_id, p.name FROM branch_platforms bp JOIN delivery_platforms p ON p.id = bp.platform_id
			WHERE bp.brand_id = ANY($1) AND bp.enabled ORDER BY p.id`, []any{ids}, func(r pgx.Rows) error {
			var id int64
			var name string
			if err := r.Scan(&id, &name); err != nil {
				return err
			}
			p := at[id]
			o := &out.Brands[p[0]].Outlets[p[1]]
			o.Platforms = append(o.Platforms, name)
			return nil
		}); err != nil {
			return nil, err
		}
	}
	sidx := map[int64]int{}
	if err := rowsEach(ctx, a.DB, `SELECT id, name, slug, open_time, close_time, 'parcel' = ANY (service_modes), brand_limit
		FROM branches WHERE merchant_id=$1 AND deleted_at IS NULL AND id = ANY($2) ORDER BY id`,
		[]any{s.MerchantID, s.Branches}, func(r pgx.Rows) error {
			var x HQBrandStore
			if err := r.Scan(&x.ID, &x.Name, &x.Slug, &x.OpenTime, &x.CloseTime, &x.Parcel, &x.BrandLimit); err != nil {
				return err
			}
			x.Brands = []HQStoreBrand{}
			sidx[x.ID] = len(out.Stores)
			out.Stores = append(out.Stores, x)
			return nil
		}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT br.branch_id, br.id, br.name, br.name_en, br.code, br.color, br.is_main, br.dine_in,
			br.delivery, br.status, br.chain_brand_id,
			(SELECT count(*) FROM store_members m WHERE m.brand_id = br.id AND `+liveMemberM+`)
		FROM brands br WHERE br.branch_id = ANY($1) ORDER BY br.branch_id, br.is_main DESC, br.sort, br.id`,
		[]any{s.Branches}, func(r pgx.Rows) error {
			var bid int64
			var x HQStoreBrand
			if err := r.Scan(&bid, &x.ID, &x.Name, &x.NameEn, &x.Code, &x.Color, &x.IsMain, &x.DineIn, &x.Delivery,
				&x.Status, &x.ChainBrandID, &x.Members); err != nil {
				return err
			}
			if i, ok := sidx[bid]; ok {
				out.Stores[i].Brands = append(out.Stores[i].Brands, x)
			}
			return nil
		}); err != nil {
		return nil, err
	}
	return out, nil
}

// liveMemberM is liveMember for a query that calls the member m.
const liveMemberM = `(m.status = 'active' OR m.expires_at > now())`

// ChainBrandInput is what the brand form sends. FromBrandID (a new brand
// only) makes the brand of one of the stores the head office's: that brand
// becomes its first outlet, its members the brand's.
type ChainBrandInput struct {
	Name        string `json:"name"`
	NameEn      string `json:"name_en"`
	Code        string `json:"code"`
	Color       string `json:"color"`
	LogoURL     string `json:"logo_url"`
	CoverURL    string `json:"cover_url"`
	Intro       string `json:"intro"`
	FromBrandID int64  `json:"from_brand_id"`
}

func (in *ChainBrandInput) clean() error {
	b := BrandInput{Name: in.Name, NameEn: in.NameEn, Code: in.Code, Color: in.Color, LogoURL: in.LogoURL,
		CoverURL: in.CoverURL, Intro: in.Intro, Delivery: true}
	if err := b.clean(); err != nil {
		return err
	}
	in.Name, in.NameEn, in.Code, in.Color = b.Name, b.NameEn, b.Code, b.Color
	in.LogoURL, in.CoverURL, in.Intro = b.LogoURL, b.CoverURL, b.Intro
	return nil
}

// chainBrandErr turns the database's refusals into answers the form can show.
func chainBrandErr(err error) error {
	if isUnique(err, "chain_brands_code") {
		return Err(http.StatusConflict, "BRAND_CODE_TAKEN", "another brand already uses this code")
	}
	return brandErr(err)
}

// freeChainSlug is the brand page's address: the Latin of its English name
// (or its name), else its code.
func freeChainSlug(ctx context.Context, q Querier, in *ChainBrandInput) (string, error) {
	base := slugFrom(in.NameEn)
	if base == "" {
		base = slugFrom(in.Name)
	}
	if base == "" {
		base = strings.ToLower(in.Code)
	}
	if len(base) > 30 {
		base = strings.Trim(base[:30], "-")
	}
	for i := 1; i <= 50; i++ {
		c := base
		if i > 1 {
			c = fmt.Sprintf("%s-%d", base, i)
		}
		var taken bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chain_brands WHERE slug=$1)`, c).Scan(&taken); err != nil {
			return "", err
		}
		if !taken && slugRe.MatchString(c) {
			return c, nil
		}
	}
	return "", fmt.Errorf("no free brand page address for %q", in.Name)
}

// SaveChainBrand creates (id 0) or changes a head office brand. What the
// outlets carry of it (code, colour, pictures, introduction) changes at every
// outlet with it.
func (a *App) SaveChainBrand(ctx context.Context, s *HQScope, id int64, in ChainBrandInput) (int64, error) {
	if s.ReadOnly || !s.Can(PermHQBrands) {
		return 0, errHQForbidden
	}
	if err := in.clean(); err != nil {
		return 0, err
	}
	if err := a.hqImageLinks(ctx, s.MerchantID, []*string{&in.LogoURL, &in.CoverURL}); err != nil {
		return 0, err
	}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if _, _, deletedAt, err := lockMerchant(ctx, tx, s.MerchantID); err != nil {
			return err
		} else if deletedAt != nil {
			return ErrNotFound
		}
		if id == 0 {
			var from *Brand
			if in.FromBrandID != 0 {
				var branchID int64
				var parcel bool
				err := tx.QueryRow(ctx, `SELECT b.id, 'parcel' = ANY (b.service_modes) FROM brands br JOIN branches b ON b.id = br.branch_id
					WHERE br.id=$1 AND b.merchant_id=$2 AND b.deleted_at IS NULL FOR UPDATE OF b`, in.FromBrandID, s.MerchantID).
					Scan(&branchID, &parcel)
				if isNoRows(err) || err == nil && !s.Has(branchID) {
					return ErrNotFound
				} else if err != nil {
					return err
				}
				if parcel {
					return errChainParcel
				}
				if from, err = loadBrand(ctx, tx, branchID, in.FromBrandID); err != nil {
					return err
				}
				if from.ChainBrandID != nil {
					return errChainOutlet
				}
				// the brand gives up its code for the moment, so that the
				// head office's brand can take it
				if _, err := tx.Exec(ctx, `UPDATE brands SET code='' WHERE id=$1`, from.ID); err != nil {
					return err
				}
			}
			slug, err := freeChainSlug(ctx, tx, &in)
			if err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `INSERT INTO chain_brands (merchant_id, name, name_en, code, slug, color, logo_url, cover_url,
					intro, sort) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9, (SELECT COALESCE(max(sort), 0) + 1 FROM chain_brands WHERE merchant_id=$1))
				RETURNING id`, s.MerchantID, in.Name, in.NameEn, in.Code, slug, in.Color, in.LogoURL, in.CoverURL, in.Intro).
				Scan(&id); err != nil {
				return chainBrandErr(err)
			}
			if from != nil {
				// the brand is the first outlet, its members the brand's
				if _, err := tx.Exec(ctx, `UPDATE brands SET chain_brand_id=$2, code=$3, color=$4, logo_url=$5, cover_url=$6, intro=$7
					WHERE id=$1`, from.ID, id, in.Code, in.Color, in.LogoURL, in.CoverURL, in.Intro); err != nil {
					return chainBrandErr(err)
				}
				if _, err := tx.Exec(ctx, `UPDATE chain_brands SET member_brand_id=$2 WHERE id=$1`, id, from.ID); err != nil {
					return err
				}
				// the brand's staff order counts go with it: a member who
				// ordered today already gets -2 next, at whichever outlet (LS5)
				old := "staff:"
				if !from.IsMain {
					old = fmt.Sprintf("staff:%d:", from.ID)
				}
				if _, err := tx.Exec(ctx, `INSERT INTO order_counters (branch_id, kind, period, seq)
					SELECT branch_id, $3 || substr(kind, length($2) + 1), period, seq FROM order_counters
					WHERE branch_id=$1 AND starts_with(kind, $2) AND substr(kind, length($2) + 1) ~ '^[0-9]+$'
						AND period >= current_date - 1
					ON CONFLICT (branch_id, kind, period) DO UPDATE SET seq = greatest(order_counters.seq, excluded.seq)`,
					from.BranchID, old, fmt.Sprintf("staff:c%d:", id)); err != nil {
					return err
				}
				if err := branchChanged(ctx, tx, from.BranchID); err != nil {
					return err
				}
				if err := audit(ctx, tx, from.BranchID, 0, Actor{Type: "staff", ID: s.UserID}, "brand.to_hq",
					map[string]any{"brand_id": from.ID, "chain_brand_id": id, "code": in.Code}); err != nil {
					return err
				}
			}
			return hqLog(ctx, tx, s.MerchantID, s.UserID, "brand.create", map[string]any{"chain_brand_id": id,
				"name": in.Name, "code": in.Code, "from_brand_id": in.FromBrandID})
		}
		old, err := loadChainBrand(ctx, tx, s.MerchantID, id, true)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE chain_brands SET name=$2, name_en=$3, code=$4, color=$5, logo_url=$6, cover_url=$7,
				intro=$8, updated_at=now() WHERE id=$1`, id, in.Name, in.NameEn, in.Code, in.Color, in.LogoURL, in.CoverURL, in.Intro); err != nil {
			return chainBrandErr(err)
		}
		var branches []int64
		if err := rowsEach(ctx, tx, `UPDATE brands SET code=$2, color=$3, logo_url=$4, cover_url=$5, intro=$6
			WHERE chain_brand_id=$1 RETURNING branch_id`, []any{id, in.Code, in.Color, in.LogoURL, in.CoverURL, in.Intro},
			func(r pgx.Rows) error {
				var b int64
				if err := r.Scan(&b); err != nil {
					return err
				}
				branches = append(branches, b)
				return nil
			}); err != nil {
			return chainBrandErr(err)
		}
		for _, b := range branches {
			if err := branchChanged(ctx, tx, b); err != nil {
				return err
			}
		}
		return hqLog(ctx, tx, s.MerchantID, s.UserID, "brand.update", map[string]any{"chain_brand_id": id,
			"before": map[string]any{"name": old.Name, "code": old.Code}, "after": map[string]any{"name": in.Name, "code": in.Code}})
	})
	if err != nil {
		return 0, wrap("save chain brand", err)
	}
	return id, nil
}

// OutletInput is what the outlet form sends. How (opening only): "main"
// makes the store's main brand the outlet (the store is 一品湘), "new" opens
// one more brand there.
type OutletInput struct {
	BranchID  int64  `json:"branch_id"`
	How       string `json:"how"`
	Name      string `json:"name"`
	NameEn    string `json:"name_en"`
	OpenTime  string `json:"open_time"`
	CloseTime string `json:"close_time"`
	DineIn    bool   `json:"dine_in"`
	Delivery  bool   `json:"delivery"`
	Paused    bool   `json:"paused"`
	// Status: active or disabled (an outlet that is not the store's main brand)
	Status string `json:"status"`
}

func (in *OutletInput) clean() error {
	b := BrandInput{Name: in.Name, NameEn: in.NameEn, Code: "XX", OpenTime: in.OpenTime, CloseTime: in.CloseTime,
		DineIn: in.DineIn, Delivery: in.Delivery, Status: in.Status}
	if err := b.clean(); err != nil {
		return err
	}
	in.Name, in.NameEn, in.OpenTime, in.CloseTime, in.Status = b.Name, b.NameEn, b.OpenTime, b.CloseTime, b.Status
	return nil
}

// OutletPreview says what opening the brand at a store does to members.
type OutletPreview struct {
	// Members: the store's brand's live members; Merge of them have the
	// phone number of one of the brand's members and become that member,
	// the rest (Renumber) get the brand's next numbers.
	Members  int `json:"members"`
	Merge    int `json:"merge"`
	Renumber int `json:"renumber"`
	// First: the store's brand is the brand's first outlet; its members keep their numbers.
	First bool `json:"first"`
	// NextNo: the first number the members renumbered get.
	NextNo int `json:"next_no"`
}

// OutletPreviewOf says what opening the chain brand at the store's main
// brand would do to its members (a new outlet has none).
func (a *App) OutletPreviewOf(ctx context.Context, s *HQScope, chainID, branchID int64) (*OutletPreview, error) {
	if !s.Can(PermHQBrands) {
		return nil, errHQForbidden
	}
	if !s.Has(branchID) {
		return nil, ErrNotFound
	}
	c, err := loadChainBrand(ctx, a.DB, s.MerchantID, chainID, false)
	if err != nil {
		return nil, err
	}
	main, err := loadBrand(ctx, a.DB, branchID, 0)
	if err != nil {
		return nil, err
	}
	out := &OutletPreview{First: c.MemberBrandID == nil}
	to := int64(0)
	if c.MemberBrandID != nil {
		to = *c.MemberBrandID
	}
	err = a.DB.QueryRow(ctx, `SELECT count(*),
			count(*) FILTER (WHERE $2 > 0 AND m.status = 'active' AND m.phone <> '' AND EXISTS (SELECT 1 FROM store_members t
				WHERE t.brand_id = $2 AND t.status = 'active' AND t.phone = m.phone)),
			(SELECT COALESCE(max(member_no), 0) + 1 FROM store_members WHERE brand_id = $2)
		FROM store_members m WHERE m.brand_id = $1 AND `+liveMemberM, main.ID, to).Scan(&out.Members, &out.Merge, &out.NextNo)
	if err != nil {
		return nil, err
	}
	if !out.First {
		out.Renumber = out.Members - out.Merge
	}
	return out, nil
}

// OpenChainOutlet opens the head office's brand at a store: its main brand
// becomes the outlet (how "main"), or the store gets one more brand ("new").
func (a *App) OpenChainOutlet(ctx context.Context, s *HQScope, chainID int64, in OutletInput) (int64, error) {
	if s.ReadOnly || !s.Can(PermHQBrands) {
		return 0, errHQForbidden
	}
	if in.How != "main" && in.How != "new" {
		return 0, ErrValidation("how is main or new")
	}
	in.Status = "active"
	if err := in.clean(); err != nil {
		return 0, err
	}
	if !s.Has(in.BranchID) {
		return 0, ErrNotFound
	}
	var brandID int64
	var res struct{ merged, renumbered int }
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		var slug string
		var parcel bool
		err := tx.QueryRow(ctx, `SELECT slug, 'parcel' = ANY (service_modes) FROM branches
			WHERE id=$1 AND merchant_id=$2 AND deleted_at IS NULL FOR UPDATE`, in.BranchID, s.MerchantID).Scan(&slug, &parcel)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if parcel {
			return errChainParcel
		}
		c, err := loadChainBrand(ctx, tx, s.MerchantID, chainID, true)
		if err != nil {
			return err
		}
		if c.Status != "active" {
			return Err(http.StatusConflict, "BRAND_CLOSED", "this brand is switched off")
		}
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM brands WHERE branch_id=$1 AND chain_brand_id=$2)`,
			in.BranchID, chainID).Scan(&taken); err != nil {
			return err
		}
		if taken {
			return errOutletTaken
		}
		if in.How == "main" {
			main, err := loadBrand(ctx, tx, in.BranchID, 0)
			if err != nil {
				return err
			}
			if main.ChainBrandID != nil {
				return errMainIsOutlet
			}
			if in.Delivery && !main.Delivery {
				if err := checkBrandLimit(ctx, tx, in.BranchID, main.ID); err != nil {
					return err
				}
			}
			brandID = main.ID
			if c.MemberBrandID != nil {
				if res.merged, res.renumbered, err = joinMembers(ctx, tx, main.ID, *c.MemberBrandID); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE brands SET chain_brand_id=$2, code=$3, name=$4, name_en=$5, color=$6, logo_url=$7,
					cover_url=$8, intro=$9, dine_in=$10, delivery=$11, open_time=$12, close_time=$13
				WHERE id=$1`, main.ID, chainID, c.Code, in.Name, in.NameEn, c.Color, c.LogoURL, c.CoverURL, c.Intro,
				in.DineIn, in.Delivery, in.OpenTime, in.CloseTime); err != nil {
				return brandErr(err)
			}
		} else {
			if in.Delivery {
				if err := checkBrandLimit(ctx, tx, in.BranchID, 0); err != nil {
					return err
				}
			}
			free, err := freeOutletSlug(ctx, tx, c.Slug, slug)
			if err != nil {
				return err
			}
			if err := tx.QueryRow(ctx, `INSERT INTO brands (branch_id, chain_brand_id, name, name_en, code, slug, dine_in, delivery,
					color, open_time, close_time, logo_url, cover_url, intro, sort)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14, (SELECT COALESCE(max(sort), 0) + 1 FROM brands WHERE branch_id=$1))
				RETURNING id`, in.BranchID, chainID, in.Name, in.NameEn, c.Code, free, in.DineIn, in.Delivery, c.Color,
				in.OpenTime, in.CloseTime, c.LogoURL, c.CoverURL, c.Intro).Scan(&brandID); err != nil {
				return brandErr(err)
			}
		}
		if c.MemberBrandID == nil {
			if _, err := tx.Exec(ctx, `UPDATE chain_brands SET member_brand_id=$2 WHERE id=$1`, chainID, brandID); err != nil {
				return err
			}
		}
		// the brand's menu, when the head office writes it (§8.2)
		if err := syncOutletMenus(ctx, tx, []int64{in.BranchID}); err != nil {
			return err
		}
		// and the head office's promotions for the brand (§10.1)
		if err := syncHQPromosAt(ctx, tx, []int64{in.BranchID}); err != nil {
			return err
		}
		if err := branchChanged(ctx, tx, in.BranchID); err != nil {
			return err
		}
		detail := map[string]any{"chain_brand_id": chainID, "brand_id": brandID, "how": in.How, "name": in.Name,
			"merged": res.merged, "renumbered": res.renumbered}
		if err := audit(ctx, tx, in.BranchID, 0, Actor{Type: "staff", ID: s.UserID}, "brand.outlet_open", detail); err != nil {
			return err
		}
		detail["branch_id"] = in.BranchID
		return hqLog(ctx, tx, s.MerchantID, s.UserID, "brand.outlet_open", detail)
	})
	if err != nil {
		return 0, wrap("open outlet", err)
	}
	return brandID, nil
}

// freeOutletSlug is a new outlet's address: the brand's and the store's.
func freeOutletSlug(ctx context.Context, q Querier, brandSlug, storeSlug string) (string, error) {
	base := brandSlug + "-" + storeSlug
	if len(base) > 36 {
		base = strings.Trim(base[:36], "-")
	}
	for i := 1; i <= 50; i++ {
		c := base
		if i > 1 {
			c = fmt.Sprintf("%s-%d", base, i)
		}
		ok, err := slugFree(ctx, q, c)
		if err != nil {
			return "", err
		}
		if ok && slugRe.MatchString(c) {
			return c, nil
		}
	}
	return "", fmt.Errorf("no free slug for %s", base)
}

// SaveChainOutlet changes an outlet: its name, hours, how it sells, its
// pause; an outlet that is not the store's main brand can be switched off.
func (a *App) SaveChainOutlet(ctx context.Context, s *HQScope, chainID, brandID int64, in OutletInput) error {
	if s.ReadOnly || !s.Can(PermHQBrands) {
		return errHQForbidden
	}
	if err := in.clean(); err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var branchID int64
		err := tx.QueryRow(ctx, `SELECT br.branch_id FROM brands br JOIN branches b ON b.id = br.branch_id
			JOIN chain_brands c ON c.id = br.chain_brand_id
			WHERE br.id=$1 AND c.id=$2 AND c.merchant_id=$3 AND b.deleted_at IS NULL`, brandID, chainID, s.MerchantID).Scan(&branchID)
		if isNoRows(err) || err == nil && !s.Has(branchID) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT id FROM branches WHERE id=$1 FOR UPDATE`, branchID); err != nil {
			return err
		}
		old, err := loadBrand(ctx, tx, branchID, brandID)
		if err != nil {
			return err
		}
		if old.IsMain && in.Status != "active" {
			return Err(http.StatusConflict, "MAIN_BRAND", "the main brand cannot be switched off")
		}
		if in.Delivery && in.Status == "active" && (!old.Delivery || old.Status != "active") {
			if err := checkBrandLimit(ctx, tx, branchID, brandID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE brands SET name=$2, name_en=$3, open_time=$4, close_time=$5, dine_in=$6, delivery=$7,
				paused=$8, status=$9 WHERE id=$1`, brandID, in.Name, in.NameEn, in.OpenTime, in.CloseTime, in.DineIn, in.Delivery,
			in.Paused, in.Status); err != nil {
			return brandErr(err)
		}
		if err := branchChanged(ctx, tx, branchID); err != nil {
			return err
		}
		detail := map[string]any{"chain_brand_id": chainID, "brand_id": brandID,
			"before": map[string]any{"name": old.Name, "paused": old.Paused, "status": old.Status},
			"after":  map[string]any{"name": in.Name, "paused": in.Paused, "status": in.Status}}
		if err := audit(ctx, tx, branchID, 0, Actor{Type: "staff", ID: s.UserID}, "brand.outlet", detail); err != nil {
			return err
		}
		return hqLog(ctx, tx, s.MerchantID, s.UserID, "brand.outlet", detail)
	})
}

// joinMembers brings the members kept under a store's brand into the chain
// brand's list (to): a member with the phone number of one of the brand's is
// that member (their orders, addresses and class seats move there, their
// numbers join its former ones); the others get the brand's next numbers in
// the order of their old ones and keep the old ones in former_nos, so the
// staff orders numbered with them still end with one of their numbers (LS5).
// Temporary members nobody filled in in time go first.
func joinMembers(ctx context.Context, tx pgx.Tx, from, to int64) (merged, renumbered int, err error) {
	if from == to {
		return 0, 0, nil
	}
	if _, err := tx.Exec(ctx, `SELECT id FROM brands WHERE id=$1 FOR UPDATE`, to); err != nil {
		return 0, 0, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM store_members WHERE brand_id=$1 AND status = 'temp' AND expires_at <= now()
		AND NOT EXISTS (SELECT 1 FROM orders o WHERE o.member_id = store_members.id)`, from); err != nil {
		return 0, 0, err
	}
	type member struct {
		id    int64
		no    int
		phone string
		live  bool
	}
	var list []member
	if err := rowsEach(ctx, tx, `SELECT id, member_no, phone, status = 'active' FROM store_members WHERE brand_id=$1
		ORDER BY member_no`, []any{from}, func(r pgx.Rows) error {
		var m member
		if err := r.Scan(&m.id, &m.no, &m.phone, &m.live); err != nil {
			return err
		}
		list = append(list, m)
		return nil
	}); err != nil {
		return 0, 0, err
	}
	var next int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(max(member_no), 0) + 1 FROM store_members WHERE brand_id=$1`, to).Scan(&next); err != nil {
		return 0, 0, err
	}
	for _, m := range list {
		var into int64
		if m.live && m.phone != "" {
			err := tx.QueryRow(ctx, `SELECT id FROM store_members WHERE brand_id=$1 AND status = 'active' AND phone=$2
				ORDER BY member_no LIMIT 1`, to, m.phone).Scan(&into)
			if err != nil && !isNoRows(err) {
				return 0, 0, err
			}
		}
		if into != 0 {
			if err := mergeMember(ctx, tx, m.id, into); err != nil {
				return 0, 0, err
			}
			merged++
			continue
		}
		if _, err := tx.Exec(ctx, `UPDATE store_members SET brand_id=$2, member_no=$3, former_nos = former_nos || member_no,
			updated_at=now() WHERE id=$1`, m.id, to, next); err != nil {
			return 0, 0, err
		}
		next++
		renumbered++
	}
	return merged, renumbered, nil
}

// mergeMember makes member from the member into: its orders and class seats
// are into's, its addresses into's unless into has them already, and its
// numbers join into's former ones; what into has not filled in, from has.
func mergeMember(ctx context.Context, tx pgx.Tx, from, into int64) error {
	for _, sql := range []string{
		`UPDATE orders SET member_id=$2 WHERE member_id=$1`,
		`UPDATE class_seats SET member_id=$2 WHERE member_id=$1`,
		`UPDATE store_member_addresses a SET member_id=$2 WHERE a.member_id=$1 AND NOT EXISTS (SELECT 1 FROM store_member_addresses t
			WHERE t.member_id=$2 AND lower(btrim(t.address_line)) = lower(btrim(a.address_line))
				AND lower(btrim(t.address_unit)) = lower(btrim(a.address_unit)))`,
		`UPDATE store_members t SET former_nos = t.former_nos || f.member_no || f.former_nos,
			name = CASE WHEN t.name = '' THEN f.name ELSE t.name END,
			contact = CASE WHEN t.contact = '' THEN f.contact ELSE t.contact END,
			note = CASE WHEN f.note = '' OR t.note = f.note THEN t.note WHEN t.note = '' THEN f.note ELSE t.note || E'\n' || f.note END,
			address_line = CASE WHEN t.address_line = '' THEN f.address_line ELSE t.address_line END,
			address_unit = CASE WHEN t.address_line = '' THEN f.address_unit ELSE t.address_unit END,
			address_note = CASE WHEN t.address_line = '' THEN f.address_note ELSE t.address_note END,
			lat = CASE WHEN t.address_line = '' THEN f.lat ELSE t.lat END,
			lng = CASE WHEN t.address_line = '' THEN f.lng ELSE t.lng END,
			updated_at = now()
		FROM store_members f WHERE t.id=$2 AND f.id=$1`,
		`DELETE FROM store_members WHERE id=$1 AND $2::bigint <> $1`,
	} {
		if _, err := tx.Exec(ctx, sql, from, into); err != nil {
			return err
		}
	}
	return nil
}

// ---------- the head office's members (§9.1) ----------

// HQMember is a line of the head office's members page.
type HQMember struct {
	ID           int64      `json:"id"`
	ChainBrandID int64      `json:"chain_brand_id"`
	Code         string     `json:"code"`
	No           int        `json:"no"`
	Name         string     `json:"name"`
	Phone        string     `json:"phone"`
	Status       string     `json:"status"`
	JoinedAt     time.Time  `json:"joined_at"`
	JoinedStore  string     `json:"joined_store"`
	Orders       int        `json:"orders"`
	LastAt       *time.Time `json:"last_at"`
	// LastStore: where the last order was; Usual: where most orders were.
	LastStore  string `json:"last_store"`
	UsualStore string `json:"usual_store"`
	UsualID    int64  `json:"usual_id"`
	LastID     int64  `json:"last_id"`
}

type HQMembers struct {
	Items []HQMember `json:"items"`
	Total int        `json:"total"`
}

// HQMemberFilter picks the members: of one brand (0 = all the head
// office's), whose usual or last store is one, matching a search.
type HQMemberFilter struct {
	ChainBrandID int64
	UsualStore   int64
	LastStore    int64
	Q            string
	Page         Page
}

// HQMembersOf lists the members of the head office's brands (§9.1): the
// brand's one list, whichever outlet they joined at, with where they order
// most and last.
func (a *App) HQMembersOf(ctx context.Context, s *HQScope, f HQMemberFilter) (*HQMembers, error) {
	if !s.Can(PermHQBrands) {
		return nil, errHQForbidden
	}
	args := []any{s.MerchantID}
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	where := []string{`c.merchant_id = $1`, liveMemberM}
	if f.ChainBrandID != 0 {
		where = append(where, "c.id = "+arg(f.ChainBrandID))
	}
	if q := SearchText(f.Q, 100); q != "" {
		cond := []string{"m.name ILIKE " + arg(like(q))}
		if d := phoneLook(q); d != "" {
			cond = append(cond, phoneHas("m.phone", arg(d)+"::text"))
		}
		if d := onlyDigits(strings.TrimLeft(q, "0")); d != "" {
			cond = append(cond, "lpad(m.member_no::text, greatest(6, length(m.member_no::text)), '0') LIKE "+arg("%"+d+"%"))
		}
		where = append(where, "("+strings.Join(cond, " OR ")+")")
	}
	// where they order most and last, and in which order they are listed, by
	// what is kept of each (docs/RECOMPUTE_DESIGN.md CF8); those shown are
	// worked out from the orders now
	a.settleMembersFirst(ctx, `(SELECT member_brand_id FROM chain_brands WHERE merchant_id = $1 AND ($2 = 0 OR id = $2))`, s.MerchantID, f.ChainBrandID)
	if f.UsualStore != 0 {
		where = append(where, "t.usual_branch_id = "+arg(f.UsualStore))
	}
	if f.LastStore != 0 {
		where = append(where, "t.last_branch_id = "+arg(f.LastStore))
	}
	from := `FROM store_members m JOIN chain_brands c ON c.member_brand_id = m.brand_id
		LEFT JOIN member_totals t ON t.member_id = m.id WHERE ` + strings.Join(where, " AND ")
	out := &HQMembers{Items: []HQMember{}}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) `+from, args...).Scan(&out.Total); err != nil {
		return nil, err
	}
	limit, offset := f.Page.limitOffset()
	var ids []int64
	if err := rowsEach(ctx, a.DB, `SELECT m.id `+from+` ORDER BY t.last_at DESC NULLS LAST, m.id DESC LIMIT `+arg(limit)+` OFFSET `+arg(offset),
		args, func(r pgx.Rows) error {
			var id int64
			err := r.Scan(&id)
			ids = append(ids, id)
			return err
		}); err != nil || len(ids) == 0 {
		return out, err
	}
	err := rowsEach(ctx, a.DB, `SELECT m.id, c.id, c.code, m.member_no, m.name, m.phone, m.status, m.created_at, jb.name,
			s.orders, s.last_at, COALESCE(lb.name, ''), COALESCE(ub.name, ''), COALESCE(s.usual_branch_id, 0), COALESCE(s.last_branch_id, 0)
		FROM store_members m JOIN chain_brands c ON c.member_brand_id = m.brand_id JOIN branches jb ON jb.id = m.branch_id
			JOIN `+memberTotalsSQL("$1::bigint[]")+` s ON s.member_id = m.id
			LEFT JOIN branches ub ON ub.id = s.usual_branch_id LEFT JOIN branches lb ON lb.id = s.last_branch_id
		ORDER BY array_position($1::bigint[], m.id)`, []any{ids}, func(r pgx.Rows) error {
		var x HQMember
		if err := r.Scan(&x.ID, &x.ChainBrandID, &x.Code, &x.No, &x.Name, &x.Phone, &x.Status, &x.JoinedAt, &x.JoinedStore,
			&x.Orders, &x.LastAt, &x.LastStore, &x.UsualStore, &x.UsualID, &x.LastID); err != nil {
			return err
		}
		out.Items = append(out.Items, x)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// storeMemberBrands is, in SQL, the brands a store's members are kept under
// (p names the store): its brands, and for its outlets the brands' first
// outlets.
func storeMemberBrands(p string) string {
	return `(SELECT COALESCE(c.member_brand_id, x.id) FROM brands x LEFT JOIN chain_brands c ON c.id = x.chain_brand_id
		WHERE x.branch_id = ` + p + `)`
}

// memberBrandSQL is, in SQL, the brand the members of brand p are kept under.
func memberBrandSQL(p string) string {
	return `COALESCE((SELECT c.member_brand_id FROM brands x JOIN chain_brands c ON c.id = x.chain_brand_id WHERE x.id = ` +
		p + `), ` + p + `)`
}

// memberOutlets is every brand whose orders are a member's: the brand they
// are kept under and, for a chain brand's member, every outlet of it.
func memberOutlets(ctx context.Context, q Querier, memberBrandID int64) ([]int64, error) {
	ids := []int64{}
	err := rowsEach(ctx, q, `SELECT id FROM brands WHERE id=$1
		OR chain_brand_id = (SELECT chain_brand_id FROM brands WHERE id=$1) ORDER BY id`, []any{memberBrandID}, func(r pgx.Rows) error {
		var id int64
		if err := r.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
		return nil
	})
	return ids, err
}

// isOutlet says whether the brand is an outlet of a head office brand.
func (b *Brand) isOutlet() bool { return b != nil && b.ChainBrandID != nil }
