package app

// The head office brand's page and the outlet switch (docs/CHAIN_DESIGN.md
// §8.3, §24.13, 效果图 09). A customer knows 一品湘, not 一品湘（BGC 店）: the
// brand has a page of its own at /mall/b/<slug> listing its outlets nearest
// first, the ones that deliver to the customer ahead, and picks the nearest
// one that delivers and is open; the mall shows one card a brand. On an
// outlet's page the customer may switch to another outlet: the cart goes with
// them, line by line to what the other outlet sells, and is priced there as
// any cart is (the quote, then the order: no money is worked out here).

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// ChainRef names a head office brand on an outlet's card and page.
type ChainRef struct {
	ID     int64  `json:"id"`
	Slug   string `json:"slug"`
	Name   string `json:"name"`
	NameEn string `json:"name_en"`
	// Outlets is how many outlets the brand has that sell for delivery or
	// pickup (on an outlet's page); More, on a mall card, how many more of
	// them the list has besides the card's.
	Outlets int `json:"outlets,omitempty"`
	More    int `json:"more"`
	// Store is the outlet's own store name (on an outlet's page), for
	// telling the outlets apart when they go by the brand's name.
	Store string `json:"store,omitempty"`
}

// mallChains marks the cards that are outlets of a head office brand.
func (a *App) mallChains(ctx context.Context, list []*MallStore) error {
	ids := []int64{}
	for _, s := range list {
		if s.brand != nil && s.brand.ChainBrandID != nil {
			ids = append(ids, *s.brand.ChainBrandID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	refs := map[int64]*ChainRef{}
	err := rowsEach(ctx, a.DB, `SELECT id, slug, name, name_en FROM chain_brands WHERE id = ANY($1) AND status = 'active'`,
		[]any{ids}, func(r pgx.Rows) error {
			var c ChainRef
			if err := r.Scan(&c.ID, &c.Slug, &c.Name, &c.NameEn); err != nil {
				return err
			}
			refs[c.ID] = &c
			return nil
		})
	if err != nil {
		return err
	}
	for _, s := range list {
		if s.brand != nil && s.brand.ChainBrandID != nil {
			s.Chain = refs[*s.brand.ChainBrandID]
		}
	}
	return nil
}

// storeChain is the head office brand an outlet's page belongs to, with how
// many outlets sell for delivery or pickup; nil for a brand of the store's own.
func storeChain(ctx context.Context, q Querier, brand *Brand) (*ChainRef, error) {
	if brand.ChainBrandID == nil {
		return nil, nil
	}
	var c ChainRef
	err := q.QueryRow(ctx, `SELECT c.id, c.slug, c.name, c.name_en,
			(SELECT count(*) FROM brands br JOIN branches b ON b.id = br.branch_id
			 WHERE br.chain_brand_id = c.id AND br.status = 'active' AND br.delivery AND b.deleted_at IS NULL),
			coalesce((SELECT b.name FROM branches b WHERE b.id = $2), '')
		FROM chain_brands c WHERE c.id = $1 AND c.status = 'active'`, *brand.ChainBrandID, brand.BranchID).
		Scan(&c.ID, &c.Slug, &c.Name, &c.NameEn, &c.Outlets, &c.Store)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// MallBrandPage is a head office brand's page.
type MallBrandPage struct {
	ID       int64  `json:"id"`
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	NameEn   string `json:"name_en"`
	Code     string `json:"code"`
	Color    string `json:"color"`
	LogoURL  string `json:"logo_url"`
	CoverURL string `json:"cover_url"`
	Intro    string `json:"intro"`
	// Rating and Reviews are of every outlet together: Rating is the score
	// under the platform's rules (rating.go), RatingDefault the default one;
	// Reviews is every review.
	Rating        *float64 `json:"rating"`
	RatingDefault bool     `json:"rating_default"`
	Reviews       int      `json:"reviews"`
	// recent is how many reviews of the last months the score is of
	recent int
	// Outlets are the ones the mall lists near the customer, in the mall's
	// order: delivering to them first, then open, then nearest. Without a
	// spot, every listed outlet.
	Outlets []MallStore `json:"outlets"`
	// Pick is the outlet chosen for the customer: the first that delivers to
	// them and is open; else the first open one they can pick up from; else
	// none, and they choose.
	Pick string `json:"pick"`
	// Far is how many outlets are too far from the customer to list.
	Far int `json:"far"`
}

// MallBrand answers the brand's page at /mall/b/<slug>, for a customer at a
// spot (nil: listing every outlet).
func (a *App) MallBrand(ctx context.Context, slug string, at *LatLng, lang string) (*MallBrandPage, error) {
	if at != nil && !validLatLng(*at) {
		return nil, ErrValidation("invalid coordinates")
	}
	p := &MallBrandPage{Outlets: []MallStore{}}
	err := a.DB.QueryRow(ctx, `SELECT c.id, c.slug, c.name, c.name_en, c.code, c.color, c.logo_url, c.cover_url, c.intro
		FROM chain_brands c JOIN merchants m ON m.id = c.merchant_id
		WHERE c.slug = $1 AND c.status = 'active' AND m.deleted_at IS NULL AND m.status = 'active' AND fee_locked(m.id) IS NULL`,
		strings.ToLower(strings.TrimSpace(slug))).
		Scan(&p.ID, &p.Slug, &p.Name, &p.NameEn, &p.Code, &p.Color, &p.LogoURL, &p.CoverURL, &p.Intro)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, Err(http.StatusNotFound, "BRAND_UNKNOWN", "no such brand")
	}
	if err != nil {
		return nil, err
	}
	rules, err := readRatingRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	var avg float64
	if err := a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE r.created_at >= $2),
		coalesce(round(avg(r.rating) FILTER (WHERE r.created_at >= $2), 1), 0)::float8
		FROM reviews r JOIN brands br ON br.id = r.brand_id WHERE br.chain_brand_id = $1`, p.ID, rules.since(time.Now())).
		Scan(&p.Reviews, &p.recent, &avg); err != nil {
		return nil, err
	}
	score, def := rules.score(avg, p.recent)
	p.Rating, p.RatingDefault = &score, def
	cands, err := a.mallCandidates(ctx, `EXISTS (SELECT 1 FROM brands x WHERE x.branch_id = b.id AND x.chain_brand_id = $1 AND x.status = 'active')`,
		``, p.ID)
	if err != nil {
		return nil, err
	}
	outlets := []*MallStore{}
	for _, s := range cands {
		if s.brand.ChainBrandID != nil && *s.brand.ChainBrandID == p.ID {
			outlets = append(outlets, s)
		}
	}
	zones, err := a.mallZones(ctx, storeIDs(outlets))
	if err != nil {
		return nil, err
	}
	listed := []*MallStore{}
	for _, s := range outlets {
		if at == nil {
			s.minOrderFrom(zones)
			listed = append(listed, s)
			continue
		}
		if d := s.place(*at, zones); s.Delivery == nil {
			if d > mallNearM {
				p.Far++
				continue
			}
			s.NoDelivery = true
		}
		listed = append(listed, s)
	}
	if err := a.mallPromos(ctx, listed); err != nil {
		return nil, err
	}
	if err := a.mallNames(ctx, listed, lang); err != nil {
		return nil, err
	}
	sorted := mallSorted(listed, "")
	for _, s := range sorted {
		p.Outlets = append(p.Outlets, *s)
	}
	for _, s := range sorted {
		if s.Status == "open" && (s.Delivery != nil || at == nil) {
			p.Pick = s.Slug
			break
		}
	}
	if p.Pick == "" {
		for _, s := range sorted {
			if s.Status == "open" && s.Pickup {
				p.Pick = s.Slug
				break
			}
		}
	}
	return p, nil
}

// CarryLine is a cart line as the customer's device keeps it.
type CarryLine struct {
	ItemID    int64   `json:"item_id"`
	OptionIDs []int64 `json:"option_ids"`
	NoteTags  []int64 `json:"note_tags"`
}

// CarryInput asks to take a cart from one outlet of a brand to another.
type CarryInput struct {
	From  string      `json:"from"`
	To    string      `json:"to"`
	Lines []CarryLine `json:"lines"`
}

// CarriedLine is a line as the other outlet has it: the same good, the same
// choices and tags there. Missing says why it cannot go: item (the outlet
// does not sell it for delivery or pickup) or option (a choice it does not
// offer); the line is then dropped from the cart.
type CarriedLine struct {
	ItemID    int64   `json:"item_id"`
	OptionIDs []int64 `json:"option_ids"`
	NoteTags  []int64 `json:"note_tags"`
	Missing   string  `json:"missing,omitempty"`
}

// Carried answers CarryCart, a line for each line asked about, in order.
type Carried struct {
	Lines []CarriedLine `json:"lines"`
}

// carryMax is the most lines a cart takes along at once.
const carryMax = 100

// CarryCart works out what a cart at one outlet of a head office brand is at
// another (docs/CHAIN_DESIGN.md §8.3): each good is the outlet's copy of the
// same head office good, or else the store's good with the same code, or
// else with the same name; each choice is the one of the same name in the
// group of the same name; each flavour tag likewise (a tag it has not is
// left out, as a tag the store stopped offering is). Only prices change: they
// are the other outlet's, as its page shows them and its quote works them out.
func (a *App) CarryCart(ctx context.Context, chainSlug string, in CarryInput) (*Carried, error) {
	if len(in.Lines) > carryMax {
		return nil, ErrValidation("a cart takes up to 100 lines along")
	}
	if in.From == in.To {
		return nil, ErrValidation("the cart is at that outlet already")
	}
	var chainID int64
	err := a.DB.QueryRow(ctx, `SELECT id FROM chain_brands WHERE slug = $1 AND status = 'active'`,
		strings.ToLower(strings.TrimSpace(chainSlug))).Scan(&chainID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, Err(http.StatusNotFound, "BRAND_UNKNOWN", "no such brand")
	}
	if err != nil {
		return nil, err
	}
	outlet := func(slug string) (*Storefront, error) {
		sf, err := a.StorefrontOf(ctx, slug, 0)
		if err != nil {
			return nil, err
		}
		if sf.Chain == nil || sf.Chain.ID != chainID {
			return nil, Err(http.StatusNotFound, "BRAND_UNKNOWN", "not an outlet of this brand")
		}
		return sf, nil
	}
	from, err := outlet(in.From)
	if err != nil {
		return nil, err
	}
	to, err := outlet(in.To)
	if err != nil {
		return nil, err
	}
	fromItems, toItems := map[int64]*Item{}, []*Item{}
	ids := []int64{}
	for _, sf := range []*Storefront{from, to} {
		for i := range sf.Categories {
			for j := range sf.Categories[i].Items {
				it := &sf.Categories[i].Items[j]
				if sf == from {
					fromItems[it.ID] = it
				} else if it.DeliveryAvailable || it.PickupAvailable {
					toItems = append(toItems, it)
				}
				ids = append(ids, it.ID)
			}
		}
	}
	// the head office good each is a copy of
	hqOf := map[int64]int64{}
	err = rowsEach(ctx, a.DB, `SELECT id, hq_item_id FROM menu_items WHERE id = ANY($1) AND hq_item_id IS NOT NULL`, []any{ids},
		func(r pgx.Rows) error {
			var id, hq int64
			if err := r.Scan(&id, &hq); err != nil {
				return err
			}
			hqOf[id] = hq
			return nil
		})
	if err != nil {
		return nil, err
	}
	base := func(it *Item) string {
		if it.BaseName != "" {
			return it.BaseName
		}
		return it.Name
	}
	// the first of the goods in the menu's order, when two have the same code or name
	byHQ, byCode, byName := map[int64]*Item{}, map[string]*Item{}, map[string]*Item{}
	for _, it := range toItems {
		if hq, ok := hqOf[it.ID]; ok && byHQ[hq] == nil {
			byHQ[hq] = it
		}
		if c := strings.ToLower(strings.TrimSpace(it.Code)); c != "" && byCode[c] == nil {
			byCode[c] = it
		}
		if n := strings.TrimSpace(base(it)); byName[n] == nil {
			byName[n] = it
		}
	}
	match := func(it *Item) *Item {
		if hq, ok := hqOf[it.ID]; ok {
			if x := byHQ[hq]; x != nil {
				return x
			}
		}
		if c := strings.ToLower(strings.TrimSpace(it.Code)); c != "" {
			if x := byCode[c]; x != nil {
				return x
			}
		}
		return byName[strings.TrimSpace(base(it))]
	}
	out := &Carried{Lines: make([]CarriedLine, 0, len(in.Lines))}
	for _, l := range in.Lines {
		line := CarriedLine{OptionIDs: []int64{}, NoteTags: []int64{}}
		it := fromItems[l.ItemID]
		var x *Item
		if it != nil {
			x = match(it)
		}
		if x == nil {
			line.Missing = "item"
			out.Lines = append(out.Lines, line)
			continue
		}
		line.ItemID = x.ID
		for _, id := range l.OptionIDs {
			o := carryOption(it, x, id)
			if o == 0 {
				line.Missing = "option"
				break
			}
			line.OptionIDs = append(line.OptionIDs, o)
		}
		if line.Missing == "" {
			for _, id := range l.NoteTags {
				if tag := carryTag(it, x, id); tag != 0 {
					line.NoteTags = append(line.NoteTags, tag)
				}
			}
			// the choices must do there too: a group it has to choose in, or fewer to choose
			if !choicesFit(x, line.OptionIDs, line.NoteTags) {
				line.Missing = "option"
			}
		}
		if line.Missing != "" {
			line.ItemID, line.OptionIDs, line.NoteTags = 0, []int64{}, []int64{}
		}
		out.Lines = append(out.Lines, line)
	}
	return out, nil
}

// choicesFit says whether the choices and tags make a whole line of the good,
// as the quote takes it: each group with as many different choices as it
// asks for, each tag group it must have a tag of with one.
func choicesFit(it *Item, ids, tags []int64) bool {
	for _, g := range it.Groups {
		n := 0
		for _, o := range g.Options {
			if slices.Contains(ids, o.ID) {
				n++
			}
		}
		if n < g.MinSelect || n > g.MaxSelect {
			return false
		}
	}
	for _, g := range it.Notes {
		n := 0
		for _, x := range g.Tags {
			if slices.Contains(tags, x.ID) {
				n++
			}
		}
		if n < g.MinSelect {
			return false
		}
	}
	return true
}

// carryOption is the choice at the other outlet's good that answers a choice
// of this one: same group name, same choice name; 0 when there is none.
func carryOption(from, to *Item, id int64) int64 {
	for _, g := range from.Groups {
		for _, o := range g.Options {
			if o.ID != id {
				continue
			}
			for _, g2 := range to.Groups {
				if g2.Name != g.Name {
					continue
				}
				for _, o2 := range g2.Options {
					if o2.Name == o.Name {
						return o2.ID
					}
				}
			}
			return 0
		}
	}
	return 0
}

// carryTag is the flavour tag at the other outlet's good that answers a tag
// of this one; 0 when there is none.
func carryTag(from, to *Item, id int64) int64 {
	for _, g := range from.Notes {
		for _, t := range g.Tags {
			if t.ID != id {
				continue
			}
			for _, g2 := range to.Notes {
				if g2.Name != g.Name {
					continue
				}
				for _, t2 := range g2.Tags {
					if t2.Name == t.Name {
						return t2.ID
					}
				}
			}
			return 0
		}
	}
	return 0
}
