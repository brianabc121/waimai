package app

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/storage"
)

// Customers' posts in the plaza (docs/FEED_PLAZA_DESIGN.md §8): words and
// pictures (no video, Q10), one topic, and maybe a store they ordered from
// with the products they had. They pass the gate, the levels and the pace
// (§12), their city's state and their country's rules (§12.4, §13.3), the
// word list, the same text or picture again (§12.3), and the model.

const (
	// postSameLeast: a post this long or longer is compared for "the same again"
	postSameLeast = 6
	// photoSameBits: two pictures this close (bits of their fingerprints) are the same picture
	photoSameBits = 5
	// photosPerHour a customer may upload
	photosPerHour = 60
)

var postPhotoRe = regexp.MustCompile(`^` + regexp.QuoteMeta(imagePath) + `([0-9a-f]{16,64})$`)

// ---- pictures ----

// PostPhoto is a picture a customer uploaded for a post.
type PostPhoto struct {
	URL string `json:"url"`
	W   int    `json:"w"`
	H   int    `json:"h"`
}

// SavePostPhoto keeps a picture for a customer's post: the browser has
// shrunk it and taken its location out (§8.2, §18.3). Its fingerprint is
// kept to find the same picture again (§12.3).
func (a *App) SavePostPhoto(ctx context.Context, customerID int64, up Upload, w, h int) (*PostPhoto, error) {
	return a.savePostPhoto(ctx, customerID, up, w, h, photosPerHour)
}

// savePostPhoto is SavePostPhoto with so many an hour: a customer's, or an
// account of the platform's (ops_media.go).
func (a *App) savePostPhoto(ctx context.Context, customerID int64, up Upload, w, h, perHour int) (*PostPhoto, error) {
	if up.Token == "" && !isJPEG(up.Data, ImageMaxBytes) {
		return nil, ErrValidation("the picture must be a JPEG of at most 1 MB")
	}
	var n int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM post_photos WHERE customer_id=$1 AND created_at > now() - interval '1 hour'`,
		customerID).Scan(&n); err != nil {
		return nil, err
	}
	if n >= perHour {
		return nil, errUploadLimit
	}
	f, err := a.place(ctx, "post_photo", 0, up, jpegOnly)
	if err != nil {
		return nil, err
	}
	body := f.Data
	token := ""
	if f.Object != nil {
		token = *f.Object
		if body == nil {
			body = a.objectBytes(ctx, token)
		}
	} else {
		// kept here: as short as a store's pictures, since /images/ takes a
		// token of 32 for one in the object store
		token = hex.EncodeToString(randomBytes(12))
	}
	var hash *int64
	if h, ok := photoHash(body); ok {
		hash = &h
	}
	if _, err := a.DB.Exec(ctx, `INSERT INTO post_photos (token, customer_id, image, object, w, h, hash) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		token, customerID, f.Data, f.Object, max(w, 0), max(h, 0), hash); err != nil {
		return nil, err
	}
	a.makeSmallNow(ctx, token, body)
	return &PostPhoto{URL: imagePath + token, W: max(w, 0), H: max(h, 0)}, nil
}

// objectBytes reads a picture just put in the object store, to take its fingerprint; nil when it cannot.
func (a *App) objectBytes(ctx context.Context, token string) []byte {
	store := a.objects()
	if store == nil {
		return nil
	}
	var key, bucket string
	if err := a.DB.QueryRow(ctx, `SELECT key, bucket FROM uploads WHERE token=$1`, token).Scan(&key, &bucket); err != nil {
		return nil
	}
	b, err := store.Get(ctx, storage.Bucket(bucket), key, ImageMaxBytes, "")
	if err != nil {
		return nil
	}
	return b
}

// photoHash is a picture's fingerprint (a difference hash): nearly the same
// pictures, shrunk or saved again, differ in a few of its 64 bits.
func photoHash(b []byte) (int64, bool) {
	if len(b) == 0 {
		return 0, false
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return 0, false
	}
	r := img.Bounds()
	if r.Dx() < 9 || r.Dy() < 8 {
		return 0, false
	}
	// the mean grey of 9×8 blocks
	var grey [8][9]float64
	for y := range 8 {
		for x := range 9 {
			x0, x1 := r.Min.X+x*r.Dx()/9, r.Min.X+(x+1)*r.Dx()/9
			y0, y1 := r.Min.Y+y*r.Dy()/8, r.Min.Y+(y+1)*r.Dy()/8
			var sum float64
			n := 0
			// a few points of each block are enough
			for yy := y0; yy < y1; yy += max(1, (y1-y0)/6) {
				for xx := x0; xx < x1; xx += max(1, (x1-x0)/6) {
					cr, cg, cb, _ := img.At(xx, yy).RGBA()
					sum += 0.299*float64(cr) + 0.587*float64(cg) + 0.114*float64(cb)
					n++
				}
			}
			if n > 0 {
				grey[y][x] = sum / float64(n)
			}
		}
	}
	var h uint64
	for y := range 8 {
		for x := range 8 {
			h <<= 1
			if grey[y][x] > grey[y][x+1] {
				h |= 1
			}
		}
	}
	return int64(h), true
}

// samePhotos counts the other posts of the last day with a picture that is
// the same as one of these (§12.3).
func samePhotos(ctx context.Context, q Querier, tokens []string, except int64) (int, error) {
	if len(tokens) == 0 {
		return 0, nil
	}
	// the other posts of the last day with the same picture, uploaded again
	// or the very same one used again (review 5b80f72 B24-9); the post being
	// edited is not one of them
	var n int
	err := q.QueryRow(ctx, `SELECT count(DISTINCT p.id) FROM posts p CROSS JOIN LATERAL jsonb_array_elements(p.media) e
		JOIN post_photos o ON o.token = substr(e->>'url', length($3) + 1) AND o.hash IS NOT NULL
		JOIN post_photos m ON m.token = ANY($1) AND m.hash IS NOT NULL AND bit_count((o.hash # m.hash)::bit(64)) <= $2
		WHERE p.created_at > now() - interval '1 day' AND p.id <> $4 AND jsonb_typeof(p.media) = 'array'
			AND left(e->>'url', length($3)) = $3`, tokens, photoSameBits, imagePath, except).Scan(&n)
	return n, err
}

// ---- the stores a customer may tag ----

// TagOrder is an order a customer may tag their post with: the store and
// the products, never the order's number, total or address (§8.2).
type TagOrder struct {
	// the customer knows their order by its order number (docs/ORDER_NO_DESIGN.md §5.2)
	OrderID int64          `json:"-"`
	OrderNo string         `json:"order_no"`
	Store   PostFace       `json:"store"`
	BrandID int64          `json:"brand_id"`
	PlazaID int64          `json:"plaza_id"`
	At      time.Time      `json:"at"`
	Items   []TagOrderItem `json:"items"`
	// Open: customers can write in the store's city now (open, in a country
	// open to them, not read-only), for the order's "晒一晒" (§15)
	Open bool `json:"open"`
}

// TagOrderItem is a product of the order.
type TagOrderItem struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	NameEn string `json:"name_en,omitempty"`
}

// tagOrderSQL is an order (o) of the customer ($1) finished within the days a tag allows.
const tagOrderSQL = `o.customer_id = $1 AND o.fulfillment_status IN ('delivered', 'picked_up') AND o.brand_id IS NOT NULL
	AND coalesce(o.completed_at, o.updated_at) > now() - make_interval(days => ` + "90" + `)`

// TagOrders lists the customer's orders of the last 90 days they may tag a post with (Q13).
func (a *App) TagOrders(ctx context.Context, customerID int64) ([]TagOrder, error) {
	if err := a.syncPlazas(ctx); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT o.id, o.order_no, o.brand_id, coalesce(pc.plaza_id, 0), o.created_at FROM orders o
		JOIN branches b ON b.id = o.branch_id JOIN brands br ON br.id = o.brand_id AND br.status = 'active'
		LEFT JOIN `+plazaCityOf+`
		WHERE `+tagOrderSQL+` AND b.deleted_at IS NULL ORDER BY o.created_at DESC LIMIT 30`, customerID)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (TagOrder, error) {
		var t TagOrder
		return t, r.Scan(&t.OrderID, &t.OrderNo, &t.BrandID, &t.PlazaID, &t.At)
	})
	if err != nil || len(out) == 0 {
		return []TagOrder{}, err
	}
	var brands, ids []int64
	for _, t := range out {
		brands, ids = append(brands, t.BrandID), append(ids, t.OrderID)
	}
	faces, err := brandFaces(ctx, a.DB, brands)
	if err != nil {
		return nil, err
	}
	items := map[int64][]TagOrderItem{}
	irows, err := a.DB.Query(ctx, `SELECT DISTINCT ON (order_id, item_id) order_id, item_id, name, name_en FROM order_items
		WHERE order_id = ANY($1) AND prep_status <> 'cancelled' AND item_id > 0 ORDER BY order_id, item_id, id`, ids)
	if err != nil {
		return nil, err
	}
	for irows.Next() {
		var oid int64
		var it TagOrderItem
		if err := irows.Scan(&oid, &it.ID, &it.Name, &it.NameEn); err != nil {
			irows.Close()
			return nil, err
		}
		items[oid] = append(items[oid], it)
	}
	irows.Close()
	if err := irows.Err(); err != nil {
		return nil, err
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	open := map[int64]bool{}
	if !rules.Paused {
		prows, err := a.DB.Query(ctx, `SELECT `+plazaInfoCols+plazaInfoFrom+` WHERE p.id IN (SELECT plaza_id FROM plaza_cities)`)
		if err != nil {
			return nil, err
		}
		ps, err := pgx.CollectRows(prows, scanPlaza)
		if err != nil {
			return nil, err
		}
		for _, p := range ps {
			open[p.ID] = p.shown(rules) && p.Mode == "open" && p.State() != "readonly"
		}
	}
	for i := range out {
		out[i].Store = faces[out[i].BrandID]
		out[i].Items = items[out[i].OrderID]
		if out[i].Items == nil {
			out[i].Items = []TagOrderItem{}
		}
		out[i].Open = open[out[i].PlazaID]
	}
	return out, nil
}

// ---- writing ----

// CustomerPostIn is a post a customer writes.
type CustomerPostIn struct {
	Body   string      `json:"body"`
	Photos []PostPhoto `json:"photos"`
	// Video instead of pictures: one of theirs, on its way or made, and the
	// cover they chose (docs/PLAZA_VIDEO_DESIGN.md §8)
	Video *PostMedia `json:"video"`
	Topic string     `json:"topic"`
	// OrderNo tags the post with the store of one of their orders (by its
	// order number), Items the products they had; OrderID is that order
	OrderNo string  `json:"order_no"`
	OrderID int64   `json:"-"`
	Items   []int64 `json:"items"`
	// At is where they are, PlazaID the city the page shows (§10.4)
	At      *LatLng `json:"at"`
	PlazaID int64   `json:"plaza_id"`
	// Anyway: they saw the reminder (§8.4) and send it as it is
	Anyway bool   `json:"anyway"`
	Lang   string `json:"lang"`
	// NearOnly: "只给附近的人看" (docs/PLAZA_RECO_DESIGN.md RC6, RC72): it
	// never leaves its city, however hot it gets
	NearOnly bool `json:"near_only"`
	// NewsID passes a news on to the plaza (docs/NEWS_DESIGN.md §5.5): its
	// card is the post, the words are the customer's and may be none
	NewsID int64 `json:"news_id"`
	// GoCode passes a group order on to the plaza by its link's code
	// (docs/MERCHANT_GROUP_ORDER_DESIGN.md GC3, GC4): its card is the post,
	// the words are the customer's and may be none, the topic is 拼单;
	// goKept: an edit of such a post, which keeps it
	GoCode string `json:"go_code"`
	goKept bool
	// house: an edit of a home sent to the feed (homes_feed.go): its words
	// may be left out, and it has no topic
	house bool
	// ops: a post of an account of the platform (ops_posts.go): in the
	// middle of its city, where it is from, so many a day; opsEdit: an edit
	// of one, which may have no topic
	ops     *opsPostHook
	opsEdit bool
}

func (in *CustomerPostIn) clean() error {
	in.Body = strings.TrimSpace(in.Body)
	if utf8.RuneCountInString(in.Body) > postBodyMax {
		return ErrValidation(fmt.Sprintf("a post is at most %d characters", postBodyMax))
	}
	in.GoCode = strings.TrimSpace(in.GoCode)
	passed := in.NewsID != 0 || in.GoCode != "" || in.goKept || in.house
	if in.house {
		in.Topic = ""
		// as when it was sent, and as a store's (review 1184f67 B10-3)
		if utf8.RuneCountInString(in.Body) > houseFeedWords || len(in.Photos) > 0 || in.Video != nil {
			return errPostHouse
		}
	}
	if in.Body == "" && len(in.Photos) == 0 && in.Video == nil && !passed {
		return ErrValidation("write something or add a picture")
	}
	if in.NewsID != 0 && in.GoCode != "" {
		return ErrValidation("a post passes one thing on")
	}
	if in.Video != nil && (in.Video.Video <= 0 || len(in.Photos) > 0) {
		return ErrValidation("a post holds pictures or one video")
	}
	if len(in.Photos) > postImagesMax {
		return ErrValidation(fmt.Sprintf("a post holds at most %d pictures", postImagesMax))
	}
	// a news passed on has no topic of its own: it shows under 全部; a
	// group order's is 拼单 (GC6)
	// an account of the platform's is under 全部, or 新店 (OpsPostIn.clean)
	if !slices.Contains(customerTopics, in.Topic) && (!passed && in.ops == nil && !in.opsEdit || in.Topic != "") {
		return ErrValidation("pick a topic")
	}
	if in.GoCode != "" || in.goKept {
		// where it is, the store's (GC6), not a store they ordered from
		in.Topic, in.OrderNo, in.Items = "run", "", nil
	}
	if len(in.Items) > plazaTagItems {
		return ErrValidation(fmt.Sprintf("show at most %d products", plazaTagItems))
	}
	in.OrderID = 0
	if in.OrderNo == "" {
		in.Items = nil
	}
	if in.At != nil && !validLatLng(*in.At) {
		in.At = nil
	}
	if !IsLang(in.Lang) {
		in.Lang = ""
	}
	return nil
}

// readPhotos checks the pictures are the customer's own uploads.
func readPhotos(ctx context.Context, q Querier, customerID int64, in []PostPhoto) ([]PostMedia, []string, error) {
	out := []PostMedia{}
	var tokens []string
	for _, p := range in {
		m := postPhotoRe.FindStringSubmatch(p.URL)
		if m == nil {
			return nil, nil, ErrValidation("a picture of the post is not one uploaded here")
		}
		var w, h int
		err := q.QueryRow(ctx, `SELECT w, h FROM post_photos WHERE token=$1 AND customer_id=$2`, m[1], customerID).Scan(&w, &h)
		if isNoRows(err) {
			return nil, nil, ErrValidation("a picture of the post is not one uploaded here")
		}
		if err != nil {
			return nil, nil, err
		}
		if w == 0 {
			w, h = max(p.W, 0), max(p.H, 0)
		}
		out = append(out, PostMedia{T: "image", URL: p.URL, W: w, H: h})
		tokens = append(tokens, m[1])
	}
	return out, tokens, nil
}

// readPhotosOr is readPhotos of what is changed: a picture it has already
// (have) stays, whoever uploaded it.
func readPhotosOr(ctx context.Context, q Querier, customerID int64, in []PostPhoto, have []PostMedia) ([]PostMedia, error) {
	out := []PostMedia{}
	for _, p := range in {
		if i := slices.IndexFunc(have, func(m PostMedia) bool { return m.T == "image" && m.URL == p.URL }); i >= 0 {
			out = append(out, have[i])
			continue
		}
		m, _, err := readPhotos(ctx, q, customerID, []PostPhoto{p})
		if err != nil {
			return nil, err
		}
		out = append(out, m...)
	}
	return out, nil
}

var errTagNotYours = Err(http.StatusUnprocessableEntity, "TAG_NOT_YOURS", "tag a store you had an order from in the last 90 days")

// postTag reads the store and products a post is tagged with: an order of
// the customer's, finished within 90 days, and products of it.
func postTag(ctx context.Context, tx pgx.Tx, customerID int64, orderNo string, items []int64) (orderID, brandID, branchID int64, tag []tagItem, err error) {
	err = tx.QueryRow(ctx, `SELECT o.id, o.brand_id, o.branch_id FROM orders o JOIN brands br ON br.id = o.brand_id AND br.status = 'active'
		WHERE o.order_no = $2 AND `+tagOrderSQL, customerID, orderNo).Scan(&orderID, &brandID, &branchID)
	if isNoRows(err) {
		return 0, 0, 0, nil, errTagNotYours
	}
	if err != nil {
		return 0, 0, 0, nil, err
	}
	tag = []tagItem{}
	for _, id := range items {
		if slices.ContainsFunc(tag, func(t tagItem) bool { return t.ID == id }) {
			continue
		}
		var name string
		// a product of the order: not a line of a fee with no product (item 0),
		// as TagOrders lists them (review 5b80f72 B24-25)
		err := tx.QueryRow(ctx, `SELECT name FROM order_items WHERE order_id=$1 AND item_id=$2 AND item_id > 0 AND prep_status <> 'cancelled' ORDER BY id LIMIT 1`,
			orderID, id).Scan(&name)
		if isNoRows(err) {
			return 0, 0, 0, nil, ErrValidation("a product shown is not one of the order")
		}
		if err != nil {
			return 0, 0, 0, nil, err
		}
		tag = append(tag, tagItem{ID: id, Name: name})
	}
	return orderID, brandID, branchID, tag, nil
}

// SavedPost is a post a customer just wrote: Status says whether it is out or waiting.
type SavedPost struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
}

// CreateCustomerPost writes a customer's post in their city (§8).
func (a *App) CreateCustomerPost(ctx context.Context, customerID int64, in CustomerPostIn, idemKey string) (*SavedPost, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	chk, err := a.checkText(ctx, in.Body, false)
	if err != nil {
		return nil, err
	}
	// a store that moved to a city of the addresses with no city of the plaza yet
	if err := a.syncPlazas(ctx); err != nil {
		return nil, err
	}
	out := &SavedPost{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		scope := fmt.Sprintf("customer_post:%d", customerID)
		if replayed, err := idemBegin(ctx, tx, scope, idemKey, hashJSON(in), out); err != nil || replayed {
			return err
		}
		w, rules, err := a.mayWrite(ctx, tx, customerID, "post", 0)
		if err != nil {
			return err
		}
		if in.ops != nil {
			if err := in.ops.room(ctx, tx, in.Body); err != nil {
				return err
			}
		}
		// where it is and its city (PLAZA_RADIUS_DESIGN §7): the tagged
		// store's; else where they are, their address, their last order's
		// store, some hundred metres off, or the middle of the city they look at
		var brandID int64
		var tag []tagItem
		var plazaID int64
		var pt *LatLng
		var area string
		var goT *goTarget
		if in.GoCode != "" {
			if goT, err = a.goTargetOf(ctx, tx, customerID, in.GoCode); err != nil {
				return err
			}
			if plazaID, err = branchPlaza(ctx, tx, goT.branchID); err != nil {
				return err
			}
			if pt, area, err = branchPoint(ctx, tx, goT.branchID); err != nil {
				return err
			}
		}
		if in.OrderNo != "" {
			var branchID int64
			if in.OrderID, brandID, branchID, tag, err = postTag(ctx, tx, customerID, in.OrderNo, in.Items); err != nil {
				return err
			}
			if plazaID, err = branchPlaza(ctx, tx, branchID); err != nil {
				return err
			}
			if pt, area, err = branchPoint(ctx, tx, branchID); err != nil {
				return err
			}
		}
		if in.ops != nil {
			// an account of the platform's: in the middle of its city (docs/OPS_API_DESIGN.md YY48)
			p, err := loadPlaza(ctx, tx, in.ops.plazaID)
			if err != nil {
				return err
			}
			plazaID, pt = p.ID, p.Center
		} else if pt == nil && plazaID != 0 {
			// a store not on the map yet: the middle of its own city, never
			// where the customer is (review d70f746 B24-3: the post of a group
			// order at it went to the city of the customer, from their point)
			p, err := loadPlaza(ctx, tx, plazaID)
			if err != nil {
				return err
			}
			pt = p.Center
		} else if pt == nil {
			pl, err := a.customerPlace(ctx, tx, rules, customerID, in.At, in.PlazaID)
			if err != nil {
				return err
			}
			if in.OrderID == 0 {
				plazaID = pl.plaza.ID
			}
			at := pl.at
			if pl.by != "city" {
				at[0], at[1] = a.blurPoint(fmt.Sprintf("plaza:%d", customerID), at[0], at[1])
			}
			pt, area = &at, pl.area
		}
		if tag == nil {
			tag = []tagItem{}
		}
		var place *plazaInfo
		if plazaID != 0 {
			if place, err = loadPlaza(ctx, tx, plazaID); err != nil {
				return err
			}
			if !place.shown(rules) {
				return errPlazaClosedOut
			}
		}
		pc, err := a.checkPlace(ctx, tx, rules, w, customerID, place, "post", true)
		if err != nil {
			return err
		}
		switch {
		case chk.Contact != "":
			return errContact(chk.Contact)
		case chk.Block:
			return errBlocked(chk.BlockRule)
		case chk.Rude && !in.Anyway:
			return errKindness
		}
		if in.Video != nil {
			why, until, err := customerVideoWhy(ctx, tx, rules, w, customerID, place)
			if err != nil {
				return err
			}
			if why != "" {
				return errVideoWhy(why, until)
			}
		}
		media, tokens, err := readCustomerMedia(ctx, tx, customerID, 0, in)
		if err != nil {
			return err
		}
		key := sameKey(in.Body, postSameLeast)
		status, src := "preparing", "" // a video is looked at when it is made: customerPostOut
		if in.Video == nil {
			if src, err = heldBy(ctx, tx, rules, w, chk, key, tokens, pc.held, 0, 0); err != nil {
				return err
			}
			// the ones of an account picked for a person's look (运营内容抽查, docs/OPS_API_DESIGN.md YY23)
			if src == "" && in.ops != nil && in.ops.check != "" {
				src = "ops_check"
			}
			switch {
			case src != "":
				status = "pending"
			case a.aiReviewOn(rules):
				status = "checking"
			default:
				status = "published"
			}
		}
		// one of an account's put off till later: looked at again when it goes out (PublishDuePosts)
		if in.ops != nil && in.ops.in.PublishAt != nil {
			status, src = "scheduled", ""
		}
		mediaJSON, _ := json.Marshal(media)
		tagJSON, _ := json.Marshal(tag)
		var lat, lng *float64 // none: a city none of whose stores is on the map
		if pt != nil {
			lat, lng = &pt[0], &pt[1]
		}
		// (one that asks for a recommendation never leaves its city, from the
		// first minute: docs/PLAZA_RECO_DESIGN.md RC5; the rest of what it is
		// about is worked out once it is out, reco_tags.go)
		// its writer may keep it to those near, whatever it is about (RC6)
		if err := tx.QueryRow(ctx, `INSERT INTO posts (author, customer_id, body, lang, media, status, held, plaza_id, plaza, topic,
				tag_brand_id, tag_order_id, tag_items, same_key, lat, lng, area, travel, travel_by)
			VALUES ('customer',$1,$2,$3,$4,$5,$6,$7,'in',$8,nullif($9,0),nullif($10,0),$11,$12,$13,$14,left($15, 80),
				CASE WHEN $16 OR $8 = 'ask' THEN 'local_only' ELSE 'local' END, CASE WHEN $16 THEN 'author' ELSE 'rule' END) RETURNING id`,
			customerID, in.Body, in.Lang, mediaJSON, status, src != "", plazaID, in.Topic, brandID, in.OrderID, tagJSON, key, lat, lng, area, in.NearOnly).Scan(&out.ID); err != nil {
			return err
		}
		out.Status = status
		// an account of the platform writing in another city stays in its own
		if in.ops == nil {
			if _, err := tx.Exec(ctx, `UPDATE community_profiles SET plaza_id=$2 WHERE customer_id=$1`, customerID, plazaID); err != nil {
				return err
			}
		}
		if err := a.attachNews(ctx, tx, out.ID, in.NewsID); err != nil {
			return err
		}
		if err := attachGo(ctx, tx, out.ID, customerID, goT); err != nil {
			return err
		}
		if in.ops != nil {
			if err := in.ops.saved(ctx, tx, out.ID, status); err != nil {
				return err
			}
		}
		switch {
		case in.Video != nil:
			out.Status, err = a.customerPostOut(ctx, tx, rules, out.ID)
		case status != "scheduled":
			err = a.afterCustomerPost(ctx, tx, rules, out.ID, customerID, status, src, chk)
		}
		if err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, idemKey, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// afterCustomerPost is what follows a customer's post being written: held
// ones open a case, the model reads it, one in ten out straight away is looked at.
func (a *App) afterCustomerPost(ctx context.Context, tx pgx.Tx, rules CommunityRules, postID, customerID int64, status, src string, chk *TextCheck) error {
	if status == "pending" {
		if _, err := openCase(ctx, tx, caseIn{Kind: "post", ID: postID, CustomerID: customerID, Source: src, Priority: 2, Words: chk.Hits}); err != nil {
			return err
		}
	}
	if a.aiReviewOn(rules) {
		return enqueue(ctx, tx, "community_review", communityReviewJob{Kind: "post", ID: postID})
	}
	if status == "published" && sampled(rules) {
		_, err := openCase(ctx, tx, caseIn{Kind: "post", ID: postID, CustomerID: customerID, Source: "sample", Priority: 3})
		return err
	}
	return nil
}

// countedPost is how many of the writer's counted posts (published or folded) a
// post in this status is: 1 or 0.
func countedPost(status string) int {
	if status == "published" || status == "folded" {
		return 1
	}
	return 0
}

// errEditLate: a customer's post is changed within 15 minutes, then only deleted (Q31).
var errEditLate = Err(http.StatusConflict, "EDIT_LATE", "a post can be changed within 15 minutes; it can still be deleted")

// EditCustomerPost changes a customer's post within 15 minutes of its going
// out: its words, pictures and topic; it is checked again as a new one is
// (Q31). One whose video is on its way, or did not come out, is changed at any
// time, its video too; the video of one that is out stays (§8.4 of
// docs/PLAZA_VIDEO_DESIGN.md).
func (a *App) EditCustomerPost(ctx context.Context, customerID, postID int64, in CustomerPostIn) (*SavedPost, error) {
	// a news passed on stays what it was, and so does a group order (GC6):
	// an edit neither links one nor lets a plain post be emptied as if it
	// passed one on (review 5b80f72 B24-14)
	in.NewsID, in.GoCode, in.goKept, in.house = 0, "", false, false
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(news_id, 0), run_id IS NOT NULL OR gorder_id IS NOT NULL, house_id IS NOT NULL FROM posts WHERE id=$1 AND customer_id=$2`,
		postID, customerID).Scan(&in.NewsID, &in.goKept, &in.house); err != nil && !isNoRows(err) {
		return nil, err
	}
	if err := notMeetupPost(ctx, a.DB, postID); err != nil {
		return nil, err
	}
	if err := notYpPost(ctx, a.DB, postID); err != nil {
		return nil, err
	}
	if err := in.clean(); err != nil {
		return nil, err
	}
	chk, err := a.checkText(ctx, in.Body, false)
	if err != nil {
		return nil, err
	}
	out := &SavedPost{ID: postID}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var status, wasBody, wasTopic string
		var since time.Time
		var plazaID int64
		var raw []byte
		err := tx.QueryRow(ctx, `SELECT status, body, CASE WHEN `+postVideoID+` IS NULL THEN created_at ELSE publish_at END,
				coalesce(plaza_id, 0), media, topic FROM posts WHERE id=$1 AND customer_id=$2 FOR UPDATE`,
			postID, customerID).Scan(&status, &wasBody, &since, &plazaID, &raw, &wasTopic)
		if isNoRows(err) || err == nil && (status == "deleted" || status == "removed") {
			return errPostNotFound
		}
		if err != nil {
			return err
		}
		// one of an account's put off to a time (docs/OPS_API_DESIGN.md YY35)
		// has its words changed and keeps its time (review bea0966 B54a-1: it
		// went out at once, past the look it was picked for, or was "too late"
		// to change a quarter of an hour after it was written)
		later := status == "scheduled"
		waits := status == "preparing" || later
		if !waits && time.Since(since) > postEditWindow {
			return errEditLate
		}
		var had []PostMedia
		_ = json.Unmarshal(raw, &had)
		var video int64
		if in.Video != nil {
			video = in.Video.Video
		}
		if !waits && video != longVideo(had) {
			return errVideoStays
		}
		rules, err := a.communityRules(ctx)
		if err != nil {
			return err
		}
		if rules.Paused {
			return errCommunityPaused
		}
		w, err := a.writer(ctx, tx, customerID)
		if err != nil {
			return err
		}
		if w.muted != nil {
			return errMuted(*w.muted)
		}
		place, err := postPlaza(ctx, tx, "customer", plazaID, 0)
		if err != nil {
			return err
		}
		pc, err := a.checkPlace(ctx, tx, rules, w, customerID, place, "edit", true)
		if err != nil {
			return err
		}
		switch {
		case chk.Contact != "":
			return errContact(chk.Contact)
		case chk.Block:
			return errBlocked(chk.BlockRule)
		case chk.Rude && !in.Anyway:
			return errKindness
		}
		media, tokens, err := readCustomerMedia(ctx, tx, customerID, postID, in)
		if err != nil {
			return err
		}
		mediaJSON, _ := json.Marshal(media)
		key := sameKey(in.Body, postSameLeast)
		if waits {
			if old := longVideo(had); old != video {
				if err := dropPostVideo(ctx, tx, had); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE posts SET body=$2, media=$3, topic=$4, same_key=$5, lang = CASE WHEN $6 = '' THEN lang ELSE $6 END WHERE id=$1`,
				postID, in.Body, mediaJSON, in.Topic, key, in.Lang); err != nil {
				return err
			}
			if err := setNearOnly(ctx, tx, postID, in.NearOnly); err != nil {
				return err
			}
			if later {
				out.Status = status
				return nil
			}
			out.Status, err = a.customerPostOut(ctx, tx, rules, postID)
			return err
		}
		// one of a new writer's first posts is looked at again after a change,
		// as it was when first written (review 58fcf7d M5)
		src, err := heldBy(ctx, tx, rules, w, chk, key, tokens, pc.held, postID, countedPost(status))
		if err != nil {
			return err
		}
		if src == "" && status == "pending" {
			src = "prereview"
		}
		next := "published"
		switch {
		case src != "":
			next = "pending"
		case status == "folded":
			// folded after reports it stays folded: changing it does not undo
			// the reports (review 58fcf7d M4)
			next = "folded"
		case a.aiReviewOn(rules):
			next = "checking"
		}
		if _, err := tx.Exec(ctx, `UPDATE posts SET body=$2, media=$3, topic=$4, status=$5, held=$6, same_key=$7, tr='{}', edited_at=now(),
				lang = CASE WHEN $8 = '' THEN lang ELSE $8 END WHERE id=$1`,
			postID, in.Body, mediaJSON, in.Topic, next, src != "", key, in.Lang); err != nil {
			return err
		}
		// changed while hot, it goes back to its city (docs/PLAZA_HEAT_DESIGN.md
		// §10); saved as it was, or with another topic only, it stays
		// (review d70f746 B24-13)
		if err := otherVideo(ctx, tx, postID, raw, media); err != nil {
			return err
		}
		if in.Body != wasBody || !sameMedia(raw, media) {
			if err := heatEdited(ctx, tx, postID); err != nil {
				return err
			}
		} else if in.Topic != wasTopic {
			// another topic says how far it may travel ("求推荐" stays in its
			// city, docs/PLAZA_RECO_DESIGN.md RC5): worked out again
			if err := recoEdited(ctx, tx, postID); err != nil {
				return err
			}
		}
		if err := setNearOnly(ctx, tx, postID, in.NearOnly); err != nil {
			return err
		}
		out.Status = next
		if next == "folded" {
			return nil
		}
		return a.afterCustomerPost(ctx, tx, rules, postID, customerID, next, src, chk)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// setNearOnly keeps a post to those near or lets it go as far as what it is
// about and its heat take it, as its writer says on the page it is written
// on (docs/PLAZA_RECO_DESIGN.md RC6: they may narrow it, never widen it past
// what the rules say). Kept near while cities further away read it, it comes
// back at once and its record says why.
func setNearOnly(ctx context.Context, tx pgx.Tx, postID int64, on bool) error {
	if !on {
		// theirs to undo: what it is about says again how far it may go, or
		// the platform's word on it (RC7) when it had said (review bea0966
		// B24-1: narrowed and let go again, that was lost)
		_, err := tx.Exec(ctx, `UPDATE posts SET tagged_at = CASE WHEN travel_admin = '' THEN NULL ELSE tagged_at END,
				travel_by = CASE WHEN travel_admin = '' THEN 'rule' ELSE 'admin' END,
				travel = CASE WHEN travel_admin <> '' THEN travel_admin WHEN author = 'customer' AND topic = 'ask' THEN 'local_only' ELSE 'local' END,
				travel_admin = ''
			WHERE id=$1 AND travel_by = 'author'`, postID)
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO post_heat_log (post_id, heat, tier, reach_km, what)
		SELECT id, heat, heat_tier, 0, 'far_off' FROM posts WHERE id=$1 AND reach_km > 0 AND NOT (travel = 'local_only' AND travel_by = 'author')`, postID); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE posts SET travel_admin = CASE WHEN travel_by = 'admin' THEN travel ELSE '' END,
			travel = 'local_only', travel_by = 'author', reach_km = 0, reach_wait = ''
		WHERE id=$1 AND NOT (travel = 'local_only' AND travel_by = 'author')`, postID)
	return err
}

// DeleteMyPost takes down a customer's own post (§8.4: at any time); the
// platform keeps it 90 days.
func (a *App) DeleteMyPost(ctx context.Context, customerID, postID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := notMeetupPost(ctx, tx, postID); err != nil {
			return err
		}
		if err := notYpPost(ctx, tx, postID); err != nil {
			return err
		}
		var raw []byte
		err := tx.QueryRow(ctx, `UPDATE posts SET status='deleted', gone_at=now() WHERE id=$1 AND customer_id=$2 AND status NOT IN ('deleted', 'removed')
			RETURNING media`, postID, customerID).Scan(&raw)
		if isNoRows(err) {
			return errPostNotFound
		}
		if err != nil {
			return err
		}
		var media []PostMedia
		_ = json.Unmarshal(raw, &media)
		if err := dropPostVideo(ctx, tx, media); err != nil {
			return err
		}
		return a.contentGone(ctx, tx, "post", postID, "作者已删除")
	})
}

// DeleteCommentOnMyPost takes down a comment under the customer's own post
// (§8.4: unlike a store, a customer may, to keep off those who harass them).
func (a *App) DeleteCommentOnMyPost(ctx context.Context, customerID, commentID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		t, err := a.loadTarget(ctx, tx, "comment", commentID, true)
		if err == ErrNotFound {
			return Err(http.StatusNotFound, "COMMENT_NOT_FOUND", "no such comment")
		}
		if err != nil {
			return err
		}
		var owner int64
		var yp bool
		if err := tx.QueryRow(ctx, `SELECT coalesce(customer_id, 0), yp_id IS NOT NULL FROM posts WHERE id=$1`, t.PostID).Scan(&owner, &yp); err != nil {
			return err
		}
		if yp {
			// under an entry of the directory its keeper only folds (docs/YELLOW_PAGES_DESIGN.md HY31)
			return Err(http.StatusConflict, "YP_COMMENT_FOLD", "under a directory entry a comment is folded, not taken down")
		}
		if owner != customerID || t.Status == "deleted" || t.Status == "removed" {
			return Err(http.StatusNotFound, "COMMENT_NOT_FOUND", "no such comment")
		}
		if err := setTargetStatus(ctx, tx, t, "deleted"); err != nil {
			return err
		}
		return a.contentGone(ctx, tx, "comment", commentID, "动态作者已删除")
	})
}
