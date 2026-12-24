package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Reviews and reports on the customer's store page. A review belongs to one
// finished delivery or pickup order and is written by whoever holds that
// order's link, so it needs no customer account.
//
// The rules of a review (docs/STORE_REVIEW_DESIGN.md §3, PJ1–PJ11): one a
// order, within 30 days of its end, never changed once sent. Who wrote it
// may delete it at any time: it is gone for good, from every place that
// reads reviews, and the order cannot be reviewed again (review_removals
// keeps one row of it, without its words).

const reviewWindow = 30 * 24 * time.Hour

// ReviewSummary is the store's score under the platform's rules (rating.go,
// docs/RATING_DESIGN.md). Count is every review (the list); Average and the
// parts are of the reviews of the last Months months, Recent of them, or
// the platform's default score while there are too few (Default). A part
// with no recent review (no delivery among them) is 0.
type ReviewSummary struct {
	Count     int     `json:"count"`
	Average   float64 `json:"average"`
	Recent    int     `json:"recent"`
	Default   bool    `json:"default"`
	Months    int     `json:"months"`
	Taste     float64 `json:"taste"`
	Packaging float64 `json:"packaging"`
	Delivery  float64 `json:"delivery"`
	// Goods counts the reviews of goods orders (with taste and packaging):
	// a store that only serves has none, and the page hides those two.
	Goods int `json:"goods"`
	// A parcel forwarder's (docs/PARCEL_DESIGN.md §4.8): how fast, how well
	// packed (Packaging), how it served; Parcel counts those reviews.
	Speed   float64 `json:"speed"`
	Service float64 `json:"service"`
	Parcel  int     `json:"parcel"`
}

type Review struct {
	ID          int64     `json:"id"`
	DisplayName string    `json:"display_name"`
	Rating      int       `json:"rating"`
	Taste       int       `json:"taste"`
	Packaging   int       `json:"packaging"`
	Delivery    *int      `json:"delivery"`
	Speed       *int      `json:"speed,omitempty"`
	Service     *int      `json:"service,omitempty"`
	Comment     string    `json:"comment"`
	CreatedAt   time.Time `json:"created_at"`
	// Items are the dishes of the reviewed order.
	Items []ReviewItem `json:"items"`
	// Staff are the stars a service order's people got (§10.3 of BOOKING_DESIGN).
	Staff []ReviewStaff `json:"staff,omitempty"`
	// Mine: of an order of the customer who is reading (the store's page,
	// signed in); Token is that order's link, which deletes it. Token alone
	// is set on the customer's own list.
	Mine  bool   `json:"mine,omitempty"`
	Token string `json:"token,omitempty"`
	// Lv: the level of who wrote it, where others may see it
	// (docs/USER_LEVEL_DESIGN.md §9.4, DJ37); it changes neither the
	// store's stars nor the order of the list (Q13)
	Lv int `json:"lv,omitempty"`
}

// ReviewStaff is a person of a service order and their stars (0 = none given).
type ReviewStaff struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Photo string `json:"photo"`
	Stars int    `json:"stars"`
}

type ReviewItem struct {
	Name   string `json:"name"`
	NameEn string `json:"name_en"`
}

type ReviewInput struct {
	Rating    int `json:"rating"`
	Taste     int `json:"taste"`
	Packaging int `json:"packaging"`
	Delivery  int `json:"delivery"`
	// a shipment's: how fast, how it served (packing is Packaging)
	Speed   int    `json:"speed"`
	Service int    `json:"service"`
	Comment string `json:"comment"`
	// Staff are stars for the people of a service order (optional).
	Staff []StaffStars `json:"staff"`
}

// StaffStars is a guest's stars for one person.
type StaffStars struct {
	StaffID int64 `json:"staff_id"`
	Stars   int   `json:"stars"`
}

// staffStarsMin is how many reviews a person needs before their stars show.
const staffStarsMin = 5

type starsOf struct {
	Avg   float64
	Count int
}

// staffStars sums up each person's stars at a store.
func staffStars(ctx context.Context, q Querier, branchID int64) (map[int64]starsOf, error) {
	rows, err := q.Query(ctx, `SELECT rs.staff_id, round(avg(rs.stars), 1)::float8, count(*) FROM review_staff rs
		JOIN reviews r ON r.id = rs.review_id WHERE r.branch_id=$1 GROUP BY rs.staff_id`, branchID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]starsOf{}
	for rows.Next() {
		var id int64
		var x starsOf
		if err := rows.Scan(&id, &x.Avg, &x.Count); err != nil {
			return nil, err
		}
		out[id] = x
	}
	return out, rows.Err()
}

// salesCounts returns how many of each item were ordered and how many orders
// the store has taken. Rejected, cancelled and unanswered orders do not count.
// With a brand, only its orders count (the brand's page shows its own sales).
func salesCounts(ctx context.Context, q Querier, branchID, brandID int64) (map[int64]int, int, error) {
	rows, err := q.Query(ctx, `SELECT oi.item_id, sum(oi.qty)::int FROM order_items oi JOIN orders o ON o.id = oi.order_id
		WHERE oi.branch_id=$1 AND o.acceptance_status='accepted' AND oi.prep_status <> 'cancelled'
			AND ($2 = 0 OR o.brand_id = $2) GROUP BY 1`, branchID, brandID)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	sold := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, 0, err
		}
		sold[id] = n
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var orders int
	err = q.QueryRow(ctx, `SELECT count(*) FROM orders WHERE branch_id=$1 AND acceptance_status='accepted'
		AND ($2 = 0 OR brand_id = $2)`, branchID, brandID).Scan(&orders)
	return sold, orders, err
}

// reviewSummary sums up the reviews of one of the store's brands (0 = all
// of them) under the platform's rules of a score.
func reviewSummary(ctx context.Context, q Querier, branchID, brandID int64) (*ReviewSummary, error) {
	rules, err := readRatingRules(ctx, q)
	if err != nil {
		return nil, err
	}
	s := ReviewSummary{Months: rules.Months}
	err = q.QueryRow(ctx, `SELECT count(*), count(taste), count(speed), count(*) FILTER (WHERE created_at >= $3),
		coalesce(round(avg(rating) FILTER (WHERE created_at >= $3), 1), 0)::float8,
		coalesce(round(avg(taste) FILTER (WHERE created_at >= $3), 1), 0)::float8,
		coalesce(round(avg(packaging) FILTER (WHERE created_at >= $3), 1), 0)::float8,
		coalesce(round(avg(delivery) FILTER (WHERE created_at >= $3), 1), 0)::float8,
		coalesce(round(avg(speed) FILTER (WHERE created_at >= $3), 1), 0)::float8,
		coalesce(round(avg(service) FILTER (WHERE created_at >= $3), 1), 0)::float8
		FROM reviews WHERE branch_id=$1 AND ($2 = 0 OR brand_id = $2)`, branchID, brandID, rules.since(time.Now())).
		Scan(&s.Count, &s.Goods, &s.Parcel, &s.Recent, &s.Average, &s.Taste, &s.Packaging, &s.Delivery, &s.Speed, &s.Service)
	if err != nil {
		return nil, err
	}
	s.Average, s.Default = rules.score(s.Average, s.Recent)
	if s.Default {
		// every part starts at the default too
		d := rules.DefaultScore
		s.Taste, s.Packaging, s.Delivery, s.Speed, s.Service = d, d, d, d, d
	}
	return &s, nil
}

// ReviewPage is one page of a store's reviews.
type ReviewPage struct {
	Summary ReviewSummary `json:"summary"`
	Reviews []Review      `json:"reviews"`
	More    bool          `json:"more"`
}

const reviewPageSize = 20

// StoreReviews lists reviews, newest first. filter is all, latest (the last
// 30 days), good (4 or 5 stars) or bad (1 or 2 stars).
func (a *App) StoreReviews(ctx context.Context, slug, filter string, offset int) (*ReviewPage, error) {
	return a.StoreReviewsFor(ctx, slug, filter, offset, 0)
}

// StoreReviewsFor is StoreReviews as a signed-in customer reads it
// (customerID, 0 for anyone): the reviews of their own orders are marked
// Mine and carry the order's link, with which they delete them (PJ4).
func (a *App) StoreReviewsFor(ctx context.Context, slug, filter string, offset int, customerID int64) (*ReviewPage, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return nil, err
	}
	cond := "true"
	switch filter {
	case "", "all":
	case "latest":
		cond = "r.created_at >= now() - interval '30 days'"
	case "good":
		cond = "r.rating >= 4"
	case "bad":
		cond = "r.rating <= 2"
	default:
		return nil, ErrValidation("filter must be all, latest, good or bad")
	}
	if offset < 0 || offset > 10000 {
		return nil, ErrValidation("offset out of range")
	}
	br, err := brandBySlug(ctx, a.DB, b.ID, slug)
	if err != nil {
		return nil, err
	}
	sum, err := reviewSummary(ctx, a.DB, b.ID, br.ID)
	if err != nil {
		return nil, err
	}
	out := &ReviewPage{Summary: *sum, Reviews: []Review{}}
	rows, err := a.DB.Query(ctx, `SELECT r.id, r.order_id, r.display_name, r.rating, COALESCE(r.taste, 0), COALESCE(r.packaging, 0), r.delivery,
		r.speed, r.service, r.comment, r.created_at, customer_lv((SELECT o.customer_id FROM orders o WHERE o.id = r.order_id))
		FROM reviews r WHERE r.branch_id=$1 AND r.brand_id=$4 AND `+cond+`
		ORDER BY r.created_at DESC, r.id DESC LIMIT $2 OFFSET $3`, b.ID, reviewPageSize+1, offset, br.ID)
	if err != nil {
		return nil, err
	}
	idx := map[int64]int{}
	ids := []int64{}
	for rows.Next() {
		r := Review{Items: []ReviewItem{}}
		var orderID int64
		if err := rows.Scan(&r.ID, &orderID, &r.DisplayName, &r.Rating, &r.Taste, &r.Packaging, &r.Delivery,
			&r.Speed, &r.Service, &r.Comment, &r.CreatedAt, &r.Lv); err != nil {
			rows.Close()
			return nil, err
		}
		if len(out.Reviews) == reviewPageSize {
			out.More = true
			continue
		}
		idx[orderID] = len(out.Reviews)
		ids = append(ids, orderID)
		out.Reviews = append(out.Reviews, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err = a.DB.Query(ctx, `SELECT order_id, name, name_en FROM order_items
		WHERE order_id = ANY($1) AND prep_status <> 'cancelled' AND line_kind <> 'fee' ORDER BY id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var orderID int64
		var it ReviewItem
		if err := rows.Scan(&orderID, &it.Name, &it.NameEn); err != nil {
			return nil, err
		}
		r := &out.Reviews[idx[orderID]]
		dup := false
		for _, x := range r.Items {
			dup = dup || x.Name == it.Name
		}
		if !dup {
			r.Items = append(r.Items, it)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	if customerID == 0 {
		return out, nil
	}
	own, err := a.DB.Query(ctx, `SELECT id, token_nonce FROM orders WHERE id = ANY($1) AND customer_id = $2`, ids, customerID)
	if err != nil {
		return nil, err
	}
	defer own.Close()
	for own.Next() {
		var orderID int64
		var nonce []byte
		if err := own.Scan(&orderID, &nonce); err != nil {
			return nil, err
		}
		r := &out.Reviews[idx[orderID]]
		r.Mine, r.Token = true, a.orderToken(nonce)
	}
	return out, own.Err()
}

// OrderReview is what the order page needs to offer or show a review.
type OrderReview struct {
	CanReview bool    `json:"can_review"`
	Review    *Review `json:"review"`
	// Service: a service order, reviewed with stars for the store and for
	// each of Staff, not for taste and packaging.
	Service bool          `json:"service"`
	Staff   []ReviewStaff `json:"staff"`
	// Parcel: a shipment, reviewed for speed, packing and service.
	Parcel bool `json:"parcel"`
	// DaysLeft is how many days the order can still be reviewed (PJ2), while
	// it can; Alias the name its review would be shown under.
	DaysLeft int    `json:"days_left,omitempty"`
	Alias    string `json:"alias,omitempty"`
	// RemovedAt: the customer deleted this order's review then. It is not
	// shown and the order is not reviewed again (PJ6, PJ7).
	RemovedAt *time.Time `json:"removed_at,omitempty"`
}

// reviewDaysLeft is how many days are left to review an order completed
// then: 30 on the day it ends, 1 on the last day, 0 once the window is over.
func reviewDaysLeft(completed *time.Time) int {
	if completed == nil {
		return 0
	}
	left := reviewWindow - time.Since(*completed)
	if left <= 0 {
		return 0
	}
	return int(math.Ceil(left.Hours() / 24))
}

// reviewRemoved says when the order's review was deleted, nil if it was not.
func reviewRemoved(ctx context.Context, q Querier, orderID int64) (*time.Time, error) {
	var at time.Time
	err := q.QueryRow(ctx, `SELECT removed_at FROM review_removals WHERE order_id=$1`, orderID).Scan(&at)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &at, nil
}

// errReviewDeleted: the order's review was deleted, so it has had its one review (PJ7).
func errReviewDeleted() *Error {
	return Err(http.StatusConflict, "REVIEW_DELETED", "this order's review was deleted: it cannot be reviewed again")
}

// reviewsNotRemoved says err is the database refusing a review of an order
// whose review was deleted (the trigger reviews_not_removed).
func reviewsNotRemoved(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23514" && pg.ConstraintName == "reviews_not_removed"
}

func reviewable(o *Order) bool {
	if o.Kind == KindParcel {
		return o.DisplayStatus == "parcel_done" && o.CompletedAt != nil && time.Since(*o.CompletedAt) < reviewWindow
	}
	if o.Kind == KindService {
		return o.Service != nil && o.Service.Status == SvcDone && o.CompletedAt != nil && time.Since(*o.CompletedAt) < reviewWindow
	}
	return (o.DisplayStatus == "delivered" || o.DisplayStatus == "picked_up") &&
		o.CompletedAt != nil && time.Since(*o.CompletedAt) < reviewWindow
}

// orderStaff lists the people of a service order's lines, with their stars
// of the review when there is one.
func orderStaff(ctx context.Context, q Querier, orderID, reviewID int64) ([]ReviewStaff, error) {
	rows, err := q.Query(ctx, `SELECT DISTINCT ON (s.id) s.id, s.name, s.photo, COALESCE(rs.stars, 0)
		FROM order_items i JOIN service_staff s ON s.id = i.staff_id
		LEFT JOIN review_staff rs ON rs.staff_id = s.id AND rs.review_id = $2
		WHERE i.order_id=$1 AND i.line_kind='service' AND i.prep_status <> 'cancelled' ORDER BY s.id`, orderID, reviewID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (ReviewStaff, error) {
		var x ReviewStaff
		err := r.Scan(&x.ID, &x.Name, &x.Photo, &x.Stars)
		return x, err
	})
}

func (a *App) OrderReview(ctx context.Context, token string) (*OrderReview, error) {
	o, err := a.OrderByToken(ctx, token)
	if err != nil {
		return nil, err
	}
	out := &OrderReview{Service: o.Kind == KindService, Staff: []ReviewStaff{}, Parcel: o.Kind == KindParcel}
	r := Review{Items: []ReviewItem{}}
	err = a.DB.QueryRow(ctx, `SELECT id, display_name, rating, COALESCE(taste, 0), COALESCE(packaging, 0), delivery, speed, service,
		comment, created_at FROM reviews WHERE order_id=$1`, o.ID).Scan(&r.ID, &r.DisplayName, &r.Rating, &r.Taste, &r.Packaging,
		&r.Delivery, &r.Speed, &r.Service, &r.Comment, &r.CreatedAt)
	switch {
	case isNoRows(err):
		// none: never written, or written and deleted (then never again)
		if out.RemovedAt, err = reviewRemoved(ctx, a.DB, o.ID); err != nil {
			return nil, err
		}
		if out.RemovedAt == nil && reviewable(o) {
			out.CanReview, out.DaysLeft, out.Alias = true, reviewDaysLeft(o.CompletedAt), a.reviewerName(o.CustomerPhone)
		}
	case err != nil:
		return nil, err
	default:
		out.Review = &r
	}
	if out.Service {
		if out.Staff, err = orderStaff(ctx, a.DB, o.ID, r.ID); err != nil {
			return nil, err
		}
		if out.Review != nil {
			out.Review.Staff = out.Staff
		}
	}
	return out, nil
}

// reviewerName is a stable alias for a phone number that does not reveal it.
func (a *App) reviewerName(phone string) string {
	m := hmac.New(sha256.New, a.Secret)
	m.Write([]byte("reviewer:" + phone))
	return fmt.Sprintf("用户-%06d", binary.BigEndian.Uint32(m.Sum(nil))%1000000)
}

// SubmitReview stores the customer's one review of a finished order.
func (a *App) SubmitReview(ctx context.Context, token string, in ReviewInput) (*OrderReview, error) {
	o, err := a.OrderByToken(ctx, token)
	if err != nil {
		return nil, err
	}
	// its review was deleted: the one review it had is used up (PJ7)
	if at, err := reviewRemoved(ctx, a.DB, o.ID); err != nil {
		return nil, err
	} else if at != nil {
		return nil, errReviewDeleted()
	}
	if !reviewable(o) {
		return nil, Err(http.StatusConflict, "NOT_REVIEWABLE", "only a finished order of the last 30 days can be reviewed")
	}
	in.Comment = strings.TrimSpace(in.Comment)
	if len([]rune(in.Comment)) > 500 {
		return nil, ErrValidation("the comment must be at most 500 characters")
	}
	var delivery, taste, packaging, speed, served *int
	scores := []int{in.Rating}
	service := o.Kind == KindService
	switch {
	case o.Kind == KindParcel:
		// a shipment: how fast, how well packed, how it was served (§4.8)
		packaging, speed, served = &in.Packaging, &in.Speed, &in.Service
		scores = append(scores, in.Packaging, in.Speed, in.Service)
	case !service:
		taste, packaging = &in.Taste, &in.Packaging
		scores = append(scores, in.Taste, in.Packaging)
	}
	if o.ServiceType == "delivery" && o.Kind != KindParcel {
		delivery = &in.Delivery
		scores = append(scores, in.Delivery)
	}
	for _, v := range scores {
		if v < 1 || v > 5 {
			return nil, ErrValidation("every score must be 1 to 5 stars")
		}
	}
	people := map[int64]bool{}
	if service {
		list, err := orderStaff(ctx, a.DB, o.ID, 0)
		if err != nil {
			return nil, err
		}
		for _, p := range list {
			people[p.ID] = true
		}
	} else if len(in.Staff) > 0 {
		return nil, ErrValidation("only a service order rates its people")
	}
	seen := map[int64]bool{}
	for _, s := range in.Staff {
		if !people[s.StaffID] || seen[s.StaffID] {
			return nil, ErrValidation("rate the people of this order once each")
		}
		if s.Stars < 1 || s.Stars > 5 {
			return nil, ErrValidation("every score must be 1 to 5 stars")
		}
		seen[s.StaffID] = true
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var id int64
		err := tx.QueryRow(ctx, `INSERT INTO reviews (branch_id, order_id, rating, taste, packaging, delivery, speed, service, comment,
			display_name) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT (order_id) DO NOTHING RETURNING id`,
			o.BranchID, o.ID, in.Rating, taste, packaging, delivery, speed, served, in.Comment, a.reviewerName(o.CustomerPhone)).Scan(&id)
		if isNoRows(err) {
			return Err(http.StatusConflict, "ALREADY_REVIEWED", "this order was already reviewed")
		}
		if reviewsNotRemoved(err) {
			// deleted between the look above and here: the database says no
			return errReviewDeleted()
		}
		if err != nil {
			return wrap("insert review", err)
		}
		for _, s := range in.Staff {
			if _, err := tx.Exec(ctx, `INSERT INTO review_staff (review_id, staff_id, stars) VALUES ($1,$2,$3)`, id, s.StaffID, s.Stars); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return a.OrderReview(ctx, token)
}

// RemoveReview deletes the review of an order for whoever holds the order's
// link (PJ4), at any time (PJ5). It cannot be brought back (PJ6) and the
// order cannot be reviewed again (PJ7). The review leaves the reviews
// table, with the stars it gave the order's people (PJ9), so every score
// and list is without it from now on (PJ8); review_removals keeps one row
// of it, without its words (PJ10). Deleting again answers the same.
// byCustomer is the customer signed in, 0 for none.
func (a *App) RemoveReview(ctx context.Context, token string, byCustomer int64) (*OrderReview, error) {
	o, err := a.OrderByToken(ctx, token)
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var id, branchID int64
		var brandID *int64
		var rating int
		var words bool
		var at time.Time
		err := tx.QueryRow(ctx, `SELECT id, branch_id, brand_id, rating, comment <> '', created_at FROM reviews WHERE order_id=$1 FOR UPDATE`,
			o.ID).Scan(&id, &branchID, &brandID, &rating, &words, &at)
		if isNoRows(err) {
			gone, err := reviewRemoved(ctx, tx, o.ID)
			if err != nil {
				return err
			}
			if gone == nil {
				return Err(http.StatusNotFound, "NOT_REVIEWED", "this order has no review")
			}
			return nil // deleted already: the same answer
		}
		if err != nil {
			return err
		}
		var by *int64
		if byCustomer != 0 {
			by = &byCustomer
		}
		if _, err := tx.Exec(ctx, `INSERT INTO review_removals (order_id, review_id, branch_id, brand_id, rating, had_comment, written_at, removed_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, o.ID, id, branchID, brandID, rating, words, at, by); err != nil {
			return wrap("keep review removal", err)
		}
		// review_staff goes with it (ON DELETE CASCADE)
		if _, err := tx.Exec(ctx, `DELETE FROM reviews WHERE id=$1`, id); err != nil {
			return wrap("delete review", err)
		}
		// a merchant's program that was told of the review is told it is gone
		// (docs/OPEN_API_DESIGN.md §6.8): its id, nothing of what it said
		_, err = tx.Exec(ctx, `SELECT open_event($1, 'review.deleted', 'review', $2, '{}')`, branchID, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return a.OrderReview(ctx, token)
}

// ---- reports ----

var reportReasons = map[string]bool{"food_safety": true, "wrong_info": true, "bad_service": true, "fraud": true, "other": true}

type ReportInput struct {
	Reason  string `json:"reason"`
	Detail  string `json:"detail"`
	Contact string `json:"contact"`
}

// ReportStore files a customer's complaint about a store for the platform to read.
func (a *App) ReportStore(ctx context.Context, slug string, in ReportInput) error {
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return err
	}
	in.Detail, in.Contact = strings.TrimSpace(in.Detail), strings.TrimSpace(in.Contact)
	if !reportReasons[in.Reason] {
		return ErrValidation("choose a reason")
	}
	if len([]rune(in.Detail)) > 500 || len([]rune(in.Contact)) > 80 {
		return ErrValidation("text too long")
	}
	if in.Reason == "other" && in.Detail == "" {
		return ErrValidation("describe the problem")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO store_reports (branch_id, reason, detail, contact) VALUES ($1,$2,$3,$4)`,
			b.ID, in.Reason, in.Detail, in.Contact); err != nil {
			return err
		}
		// enough reports take a new store off the mall (docs/MERCHANT_SIGNUP_DESIGN.md §8.4)
		return afterStoreReport(ctx, tx, b.ID)
	})
}

type StoreReport struct {
	ID         int64     `json:"id"`
	BranchID   int64     `json:"branch_id"`
	BranchName string    `json:"branch_name"`
	Reason     string    `json:"reason"`
	Detail     string    `json:"detail"`
	Contact    string    `json:"contact"`
	CreatedAt  time.Time `json:"created_at"`
}

// MerchantReports lists the latest reports against a merchant's stores.
func (a *App) MerchantReports(ctx context.Context, merchantID int64) ([]StoreReport, error) {
	rows, err := a.DB.Query(ctx, `SELECT r.id, r.branch_id, b.name, r.reason, r.detail, r.contact, r.created_at
		FROM store_reports r JOIN branches b ON b.id = r.branch_id WHERE b.merchant_id=$1
		ORDER BY r.created_at DESC, r.id DESC LIMIT 100`, merchantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StoreReport{}
	for rows.Next() {
		var r StoreReport
		if err := rows.Scan(&r.ID, &r.BranchID, &r.BranchName, &r.Reason, &r.Detail, &r.Contact, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
