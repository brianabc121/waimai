package app

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// A store tapping a customer's picture (docs/PROFILE_MOMENTS_DESIGN.md §8,
// second batch): what the store knows of them already, their community
// page as anyone may see it, and what they did about this store. Only from
// where the store deals with them (a conversation, its fans' group, an
// order of the last year, a rider's conversation), never by searching a
// name; not when they keep their posts from stores; at most 500 customers
// a day a store. Never the other stores they ate at, their listings or
// their job card, and nothing tells the customer who looked.

const (
	// shopViewsDay is how many customers' posts a store may open in a day (Q12)
	shopViewsDay = 500
	// a group they left this long ago still counts; an order this old
	groupPastDays = 90
	orderPastDays = 365
	// shopMomentsPage is a page of their posts in the drawer
	shopMomentsPage = 24
)

var errNotYourCustomer = Err(http.StatusNotFound, "CUSTOMER_NOT_HERE", "this customer has nothing to do with this store from here")

// CardFrom is where the store opened the card: chat (Ref unused, the
// conversation with the customer), group (Ref the group), order (Ref the
// order), rider (Ref the order of the rider's conversation). Brands limits
// a person who sees some of the store's brands only (nil: all).
type CardFrom struct {
	From   string
	Ref    int64
	Brands []int64
}

// ShopKnows is what the store knew of the customer before (§8.2, block 2).
type ShopKnows struct {
	Name      string     `json:"name"`
	PhoneTail string     `json:"phone_tail,omitempty"`
	Orders    int        `json:"orders"`
	Going     int        `json:"going"`
	FirstAt   *time.Time `json:"first_at,omitempty"`
	LastAt    *time.Time `json:"last_at,omitempty"`
	// opened in the fans' group: when and how they came, and their orders of the group's brand
	JoinedAt    *time.Time `json:"joined_at,omitempty"`
	Source      string     `json:"source,omitempty"`
	BrandOrders *int       `json:"brand_orders,omitempty"`
}

// ShopOurs counts what the customer did about this store (§8.2, block 5).
type ShopOurs struct {
	Shown    int `json:"shown"`    // their posts tagged with the store
	Reviews  int `json:"reviews"`  // their reviews of it
	Comments int `json:"comments"` // their comments under its posts
}

// CustomerCard is the store's card of a customer. Why says why there is no
// community part: none (no community name), off (they keep their posts
// from stores, or hid the store), limit (500 today); a page kept to
// themselves shows the name, the picture, the cover and the line only (Hidden).
type CustomerCard struct {
	CustomerID int64     `json:"customer_id"`
	Store      ShopKnows `json:"store"`
	Why        string    `json:"why,omitempty"`
	Handle     string    `json:"handle,omitempty"`
	Nickname   string    `json:"nickname,omitempty"`
	Avatar     bool      `json:"avatar,omitempty"`
	City       string    `json:"city,omitempty"`
	Bio        string    `json:"bio,omitempty"`
	Cover      string    `json:"cover,omitempty"`
	Hidden     bool      `json:"hidden,omitempty"`
	// Ops: an account of the platform (its private chats with stores, YY51):
	// shown to the store always, whatever its page shows
	Ops *OpsTag `json:"ops,omitempty"`
	// Visibility is "month" when only the last 30 days show
	Visibility string        `json:"visibility,omitempty"`
	Posts      int           `json:"posts"`
	Thumbs     []MomentThumb `json:"thumbs"`
	Ours       ShopOurs      `json:"ours"`
}

// shopBrands are the store's brands the person may see.
func shopBrands(ctx context.Context, q Querier, branchID int64, limit []int64) ([]int64, error) {
	rows, err := q.Query(ctx, `SELECT id FROM brands WHERE branch_id=$1 ORDER BY id`, branchID)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil || limit == nil {
		return all, err
	}
	return slices.DeleteFunc(all, func(id int64) bool { return !slices.Contains(limit, id) }), nil
}

// shopKnows checks the store deals with the customer from where the card
// was opened, and answers what it knows of them.
func (a *App) shopKnows(ctx context.Context, branchID, customerID int64, in CardFrom, brands []int64) (*ShopKnows, error) {
	var ok bool
	var err error
	out := &ShopKnows{}
	switch in.From {
	case "chat":
		err = a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_threads WHERE branch_id=$1 AND customer_id=$2)
				OR EXISTS (SELECT 1 FROM telegram_chats WHERE branch_id=$1 AND linked_id=$2)`, branchID, customerID).Scan(&ok)
	case "group":
		var brandID int64
		// one in a meetup's group is the brand's by the group (HZ89)
		err = a.DB.QueryRow(ctx, `SELECT m.joined_at, m.source, g.brand_id FROM chat_group_members m JOIN chat_groups g ON g.id = m.group_id
			WHERE m.group_id=$1 AND g.branch_id=$2 AND m.customer_id=$3 AND g.kind = 'fan' AND g.brand_id = ANY($4)
			  AND (m.left_at IS NULL OR m.left_at > now() - make_interval(days => $5))`,
			in.Ref, branchID, customerID, brands, groupPastDays).Scan(&out.JoinedAt, &out.Source, &brandID)
		if isNoRows(err) {
			return nil, errNotYourCustomer
		}
		if err != nil {
			return nil, err
		}
		ok, out.BrandOrders = true, new(int)
		err = a.DB.QueryRow(ctx, `SELECT count(*) FROM orders WHERE branch_id=$1 AND brand_id=$2 AND customer_id=$3 AND acceptance_status <> 'cancelled'`,
			branchID, brandID, customerID).Scan(out.BrandOrders)
	case "order", "rider":
		cond := ``
		if in.From == "rider" {
			cond = ` AND EXISTS (SELECT 1 FROM rider_threads r WHERE r.order_id = o.id)`
		}
		err = a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM orders o WHERE o.id=$1 AND o.branch_id=$2 AND o.customer_id=$3
			AND o.brand_id = ANY($4) AND o.created_at > now() - make_interval(days => $5)`+cond+`)`,
			in.Ref, branchID, customerID, brands, orderPastDays).Scan(&ok)
	case "fan":
		// who follows one of the store's brands (docs/FOLLOW_DESIGN.md GS70)
		err = a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_favorites WHERE customer_id=$1 AND brand_id = ANY($2))`, customerID, brands).Scan(&ok)
	default:
		return nil, ErrValidation("from: chat, group, order, rider or fan")
	}
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errNotYourCustomer
	}
	var phone string
	err = a.DB.QueryRow(ctx, `SELECT coalesce(nullif(c.nickname, ''), (SELECT o.customer_name FROM orders o WHERE o.branch_id=$1 AND o.customer_id=c.id
			ORDER BY o.id DESC LIMIT 1), ''), coalesce(c.phone, ''),
			(SELECT count(*) FROM orders o WHERE o.branch_id=$1 AND o.customer_id=c.id AND o.acceptance_status <> 'cancelled'),
			(SELECT count(*) FROM orders o WHERE o.branch_id=$1 AND o.customer_id=c.id AND `+openOrder("o")+`),
			(SELECT min(o.created_at) FROM orders o WHERE o.branch_id=$1 AND o.customer_id=c.id),
			(SELECT max(o.created_at) FROM orders o WHERE o.branch_id=$1 AND o.customer_id=c.id)
		FROM customers c WHERE c.id=$2`, branchID, customerID).Scan(&out.Name, &phone, &out.Orders, &out.Going, &out.FirstAt, &out.LastAt)
	if isNoRows(err) {
		return nil, errNotYourCustomer
	}
	if err != nil {
		return nil, err
	}
	// following a store gives it nothing of a number: the tail is of one who
	// ordered here (GS74)
	if r := []rune(phone); len(r) >= 4 && (in.From != "fan" || out.Orders > 0) {
		out.PhoneTail = string(r[len(r)-4:])
	}
	return out, nil
}

// shopPerson is the customer's community page as the store sees it, or why not.
type shopPerson struct {
	s      *personSeen
	handle string
	why    string
}

// seeAsShop reads the customer's page for the store; open counts the
// customer among the store's 500 today (a customer counts once a day).
func (a *App) seeAsShop(ctx context.Context, branchID, customerID int64, brands []int64, open bool) (*shopPerson, error) {
	var handle string
	var shopsSee, off bool
	err := a.DB.QueryRow(ctx, `SELECT handle, shops_see, off_at IS NOT NULL FROM community_profiles WHERE customer_id=$1`, customerID).
		Scan(&handle, &shopsSee, &off)
	if isNoRows(err) || err == nil && off {
		return &shopPerson{why: "none"}, nil
	}
	if err != nil {
		return nil, err
	}
	var hid bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_hidden_brands WHERE customer_id=$1 AND brand_id = ANY($2))`,
		customerID, brands).Scan(&hid); err != nil {
		return nil, err
	}
	if !shopsSee || hid {
		return &shopPerson{why: "off"}, nil
	}
	if open {
		ok, err := a.countShopView(ctx, branchID, customerID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return &shopPerson{why: "limit"}, nil
		}
	}
	// the store reads as anyone does: no blocks between people, no own page
	s, err := a.seePerson(ctx, PostViewer{}, handle)
	if err == errPersonNotFound {
		return &shopPerson{why: "none"}, nil
	}
	if err != nil {
		return nil, err
	}
	return &shopPerson{s: s, handle: handle}, nil
}

// countShopView counts the customer among the store's today; false past the
// day's limit. Seen once today, they are not counted again.
func (a *App) countShopView(ctx context.Context, branchID, customerID int64) (bool, error) {
	ok := true
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		// one at a time a store, so that two pages cannot both take the 500th
		if _, err := tx.Exec(ctx, `INSERT INTO merchant_profile_views (branch_id, day) VALUES ($1, current_date) ON CONFLICT DO NOTHING`, branchID); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, `SELECT n FROM merchant_profile_views WHERE branch_id=$1 AND day=current_date FOR UPDATE`, branchID).Scan(&n); err != nil {
			return err
		}
		var seen bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM merchant_profile_seen WHERE branch_id=$1 AND day=current_date AND customer_id=$2)`,
			branchID, customerID).Scan(&seen); err != nil || seen {
			return err
		}
		if n >= shopViewsDay {
			ok = false
			_, err := tx.Exec(ctx, `UPDATE merchant_profile_views SET refused = refused + 1 WHERE branch_id=$1 AND day=current_date`, branchID)
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO merchant_profile_seen (branch_id, day, customer_id) VALUES ($1, current_date, $2)`, branchID, customerID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE merchant_profile_views SET n = n + 1 WHERE branch_id=$1 AND day=current_date`, branchID)
		return err
	})
	return ok, err
}

// CustomerCardOf is the store's card of a customer (§8.2).
func (a *App) CustomerCardOf(ctx context.Context, branchID, customerID int64, in CardFrom, lang string) (*CustomerCard, error) {
	brands, err := shopBrands(ctx, a.DB, branchID, in.Brands)
	if err != nil {
		return nil, err
	}
	knows, err := a.shopKnows(ctx, branchID, customerID, in, brands)
	if err != nil {
		return nil, err
	}
	out := &CustomerCard{CustomerID: customerID, Store: *knows, Thumbs: []MomentThumb{}}
	faces, err := customerFaces(ctx, a.DB, []int64{customerID})
	if err != nil {
		return nil, err
	}
	out.Ops = faces[customerID].Ops
	sp, err := a.seeAsShop(ctx, branchID, customerID, brands, true)
	if err != nil {
		return nil, err
	}
	// their reviews were written for the store: shown whatever they chose
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM reviews r JOIN orders o ON o.id = r.order_id
		WHERE r.branch_id=$1 AND o.customer_id=$2 AND (r.brand_id IS NULL OR r.brand_id = ANY($3))`, branchID, customerID, brands).
		Scan(&out.Ours.Reviews); err != nil {
		return nil, err
	}
	if sp.why != "" {
		out.Why = sp.why
		return out, nil
	}
	s := sp.s
	out.Handle, out.Nickname, out.Avatar, out.Bio, out.Cover, out.Hidden = sp.handle, s.face.Name, s.face.Avatar, s.bio, s.cover, s.hidden
	// a page kept to oneself shows no city either, to a store as to anyone
	// (review 21f1e0c B38-2)
	if s.showCity && !s.hidden {
		if out.City, err = a.personCity(ctx, s, lang); err != nil {
			return nil, err
		}
	}
	// (under the posts the drawer lists them under, CustomerMomentsOf: one
	// under a post taken down is not counted; review 21f1e0c B38-10)
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM post_comments k JOIN posts p ON p.id = k.post_id
		WHERE k.customer_id=$1 AND k.status IN ('published', 'folded') AND p.author='brand' AND p.brand_id = ANY($2)
			AND p.status IN ('published', 'folded')`, customerID, brands).
		Scan(&out.Ours.Comments); err != nil {
		return nil, err
	}
	if s.hidden {
		return out, nil
	}
	if s.vis == "month" {
		out.Visibility = "month"
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE p.tag_brand_id = ANY($2)) FROM posts p WHERE p.customer_id=$1 AND `+s.status+s.window,
		s.id, brands).Scan(&out.Posts, &out.Ours.Shown); err != nil {
		return nil, err
	}
	ps, err := a.personPosts(ctx, s, cardThumbs, 0)
	if err != nil {
		return nil, err
	}
	out.Thumbs = thumbsOf(ps)
	return out, nil
}

// ShopComment is a customer's comment under one of the store's posts, with the start of the post.
type ShopComment struct {
	ID     int64     `json:"id"`
	PostID int64     `json:"post_id"`
	Post   string    `json:"post"`
	Body   string    `json:"body"`
	At     time.Time `json:"at"`
}

// ShopReview is a customer's review of the store.
type ShopReview struct {
	ID      int64     `json:"id"`
	Rating  int       `json:"rating"`
	Comment string    `json:"comment"`
	OrderNo string    `json:"order_no"`
	At      time.Time `json:"at"`
}

// CustomerMoments is the drawer (§8.3): their posts, or with ours the posts
// tagged with the store, their comments under its posts and their reviews.
type CustomerMoments struct {
	Why      string        `json:"why,omitempty"`
	Hidden   bool          `json:"hidden,omitempty"`
	Posts    []FeedPost    `json:"posts"`
	More     bool          `json:"more"`
	Comments []ShopComment `json:"comments"`
	Reviews  []ShopReview  `json:"reviews"`
}

// CustomerMomentsOf answers the drawer's list; reading it counts as the card does.
func (a *App) CustomerMomentsOf(ctx context.Context, branchID, customerID int64, in CardFrom, ours bool, offset int) (*CustomerMoments, error) {
	if offset < 0 || offset > 3000 {
		return nil, ErrValidation("offset out of range")
	}
	brands, err := shopBrands(ctx, a.DB, branchID, in.Brands)
	if err != nil {
		return nil, err
	}
	if _, err := a.shopKnows(ctx, branchID, customerID, in, brands); err != nil {
		return nil, err
	}
	out := &CustomerMoments{Posts: []FeedPost{}, Comments: []ShopComment{}, Reviews: []ShopReview{}}
	if ours && offset == 0 {
		rows, err := a.DB.Query(ctx, `SELECT r.id, r.rating, r.comment, o.public_no, r.created_at FROM reviews r JOIN orders o ON o.id = r.order_id
			WHERE r.branch_id=$1 AND o.customer_id=$2 AND (r.brand_id IS NULL OR r.brand_id = ANY($3)) ORDER BY r.id DESC LIMIT 50`, branchID, customerID, brands)
		if err != nil {
			return nil, err
		}
		if out.Reviews, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ShopReview]); err != nil {
			return nil, err
		}
	}
	sp, err := a.seeAsShop(ctx, branchID, customerID, brands, true)
	if err != nil {
		return nil, err
	}
	if sp.why != "" {
		out.Why = sp.why
		return out, nil
	}
	s := sp.s
	if ours && offset == 0 {
		rows, err := a.DB.Query(ctx, `SELECT k.id, p.id, left(p.body, 40), k.body, k.created_at FROM post_comments k JOIN posts p ON p.id = k.post_id
			WHERE k.customer_id=$1 AND k.status IN ('published', 'folded') AND p.author='brand' AND p.brand_id = ANY($2) AND p.status IN ('published', 'folded')
			ORDER BY k.id DESC LIMIT 50`, customerID, brands)
		if err != nil {
			return nil, err
		}
		if out.Comments, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ShopComment]); err != nil {
			return nil, err
		}
		for i := range out.Comments {
			out.Comments[i].Post = strings.Join(strings.Fields(out.Comments[i].Post), " ")
		}
	}
	if s.hidden {
		out.Hidden = true
		return out, nil
	}
	cond := ``
	args := []any{s.id, shopMomentsPage + 1, offset}
	if ours {
		cond, args = ` AND p.tag_brand_id = ANY($4)`, append(args, brands)
	}
	rows, err := a.DB.Query(ctx, `SELECT `+postCols+` FROM posts p WHERE p.customer_id=$1 AND `+s.status+s.window+cond+`
		ORDER BY p.publish_at DESC, p.id DESC LIMIT $2 OFFSET $3`, args...)
	if err != nil {
		return nil, err
	}
	ps, err := pgx.CollectRows(rows, scanPost)
	if err != nil {
		return nil, err
	}
	if len(ps) > shopMomentsPage {
		ps, out.More = ps[:shopMomentsPage], true
	}
	if err := a.dressPosts(ctx, PostViewer{BranchID: branchID}, ps, false); err != nil {
		return nil, err
	}
	out.Posts = postsOf(ps)
	return out, nil
}

// ShopViewDay is how many customers a store opened in a day (§8.4: the
// platform watches for a store going through customers one by one).
type ShopViewDay struct {
	BranchID int64  `json:"branch_id"`
	Store    string `json:"store"`
	Day      string `json:"day"`
	N        int    `json:"n"`
	Refused  int    `json:"refused"`
}

// ShopViews lists the stores that opened the most customers in the last days.
func (a *App) ShopViews(ctx context.Context, days int) ([]ShopViewDay, error) {
	if days < 1 || days > 90 {
		days = 7
	}
	rows, err := a.DB.Query(ctx, `SELECT v.branch_id, b.name, to_char(v.day, 'YYYY-MM-DD'), v.n, v.refused FROM merchant_profile_views v JOIN branches b ON b.id = v.branch_id
		WHERE v.day > current_date - $1::int AND (v.n > 0 OR v.refused > 0) ORDER BY v.day DESC, v.n DESC, v.branch_id LIMIT 200`, days)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ShopViewDay])
}
