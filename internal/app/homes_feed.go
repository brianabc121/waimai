package app

// 广场“房屋”第二批③ (docs/HOMES_DESIGN.md §23.7): 同时发到动态 (FY29), the
// home's card in a chat and on a post (FY18), and what a brand's visits
// say (FY40).

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// houseOutSQL: a post of a home (p) is seen while its home is out and can be
// asked about (FY29): gone with it when it is rented or sold, taken off,
// expired, held or taken down, or 房屋 is off in its country. The countries
// switched off are read once for the whole question, not once for each post.
const houseOutSQL = `(p.house_id IS NULL OR coalesce((SELECT hp.country_code FROM house_listings hp WHERE hp.id = p.house_id
	AND hp.status = 'published' AND hp.phase IN ('open', 'talking') AND hp.expires_at > now()), '-')
	NOT IN (SELECT '-' UNION ALL SELECT hpk.country_code FROM house_countries hpk WHERE hpk.mode = 'off'))`

// houseSendableSQL ($1 the home, $2 the store sending it, 0 any): a home
// anyone can find now. A store sends its own only.
var houseSendableSQL = `SELECT EXISTS (SELECT 1 FROM house_listings h WHERE h.id = $1 AND ` + branchMatch("h.branch_id", 2) + `
	AND h.status = 'published' AND h.phase IN ('open', 'talking') AND h.expires_at > now()
	AND NOT EXISTS (SELECT 1 FROM house_countries k WHERE k.country_code = h.country_code AND k.mode = 'off')
	AND (h.customer_id IS NULL OR EXISTS (SELECT 1 FROM customers c WHERE c.id = h.customer_id AND c.closed_at IS NULL))
	AND (h.branch_id IS NULL OR ` + houseStoreLiveSQL + `))`

// a home's address, in a language's pages too (/en/homes/…), its number
// however it is written (review bea0966 B51b-24)
var houseLinkRe = regexp.MustCompile(`^/(?:[a-zA-Z-]{2,7}/)?homes/([A-Za-z0-9]{8})/?$`)

// houseLinkCard is the card a link to a home is.
func houseLinkCard(ctx context.Context, q Querier, path string) (CardRef, bool) {
	m := houseLinkRe.FindStringSubmatch(path)
	if m == nil {
		return CardRef{}, false
	}
	var id int64
	code := strings.ToUpper(m[1])
	if err := q.QueryRow(ctx, `SELECT id FROM house_listings WHERE code=$1`, code).Scan(&id); err != nil {
		return CardRef{}, false
	}
	return CardRef{K: "house", ID: id, N: code}, true
}

// HouseCardBit is what a home's card says besides its name, picture, price
// and where (FY18): to rent or to buy, what kind, how many bedrooms, how big.
type HouseCardBit struct {
	Deal    string  `json:"deal"`
	Kind    string  `json:"kind"`
	BizDeal string  `json:"biz_deal,omitempty"`
	Beds    int     `json:"beds"`
	SizeSqm float64 `json:"size_sqm"`
}

// viewHouses reads homes as their cards show them: what its page shows, the
// building and area and never the point; nothing of one not out, nor of one
// whose lister and the reader blocked each other.
func (a *App) viewHouses(ctx context.Context, v CardViewer, cs []*CardView, _ string) error {
	for _, c := range cs {
		var photos []byte
		var status, phase, deal, kind, biz, building, area, code string
		var price int64
		var currency string
		var beds int
		var size float64
		var current, off bool
		var lister, branch int64
		err := a.DB.QueryRow(ctx, `SELECT h.code, h.title, h.price, h.currency, h.photos || h.renders, h.building, h.area, h.status, h.phase, h.deal, h.kind,
				h.biz_deal, h.beds, h.size_sqm, h.expires_at > now(), coalesce(h.customer_id, 0), coalesce(h.branch_id, 0),
				EXISTS (SELECT 1 FROM house_countries hk WHERE hk.country_code = h.country_code AND hk.mode = 'off')
			FROM house_listings h WHERE h.id = $1 AND (h.branch_id IS NULL OR `+houseStoreLiveSQL+`)
				AND (h.customer_id IS NULL OR EXISTS (SELECT 1 FROM customers hc WHERE hc.id = h.customer_id AND hc.closed_at IS NULL))`, c.ID).
			Scan(&code, &c.Name, &price, &currency, &photos, &building, &area, &status, &phase, &deal, &kind, &biz, &beds, &size, &current, &lister, &branch, &off)
		if isNoRows(err) {
			continue
		}
		if err != nil {
			return err
		}
		// 房屋 off in its country: its page is not there either (review bea0966 B51b-13)
		hidden := status != "published" || off
		if !hidden && v.Kind == "customer" && v.CustomerID != 0 && lister != 0 && v.CustomerID != lister {
			var blocked bool
			if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_blocks WHERE (customer_id=$1 AND blocked_id=$2) OR (customer_id=$2 AND blocked_id=$1))`,
				v.CustomerID, lister).Scan(&blocked); err != nil {
				return err
			}
			hidden = blocked
		}
		if hidden {
			c.Name = ""
			if status == "folded" || off {
				c.State = "off"
			}
			continue
		}
		var list []PostPhoto
		_ = json.Unmarshal(photos, &list)
		if len(list) > 0 {
			c.Pic = list[0].URL
		}
		c.Code, c.Price, c.Currency = code, price, currency
		c.Where = strings.Join(nonEmpty(building, area), " · ")
		// a month's rent: to rent, and a shop rented or handed over (转让)
		if deal == "rent" || deal == "biz" && biz != "sale" {
			c.Unit = "month"
		}
		c.House = &HouseCardBit{Deal: deal, Kind: kind, BizDeal: biz, Beds: beds, SizeSqm: size}
		switch {
		case phase == "done":
			c.Status, c.State = "done", "ended"
		case phase == "off" || phase == "deleted":
			c.Status, c.State = "off", "off"
		case !current:
			c.Status, c.State = "expired", "off"
		default:
			c.Status, c.State = phase, "ok"
		}
	}
	return nil
}

var (
	errHouseFed     = Err(http.StatusConflict, "HOUSE_FED", "this home is in the feed already")
	errHouseNoPlaza = Err(http.StatusUnprocessableEntity, "HOUSE_NO_PLAZA", "this home is in no city of the plaza")
	errPostHouse    = Err(http.StatusUnprocessableEntity, "HOUSE_POST", "a home's post keeps its card; only its line, of 200 characters at most, is changed")
)

// houseFeedWords: the line that goes with a home sent to the feed
const houseFeedWords = 200

// HouseFeedIn is what goes with a home sent to the feed: a line of its
// lister's, which may be left out.
type HouseFeedIn struct {
	Words string `json:"words"`
	Lang  string `json:"lang"`
}

// HouseFed is the post a home went to the feed as.
type HouseFed struct {
	PostID int64 `json:"post_id"`
	// Status: published; pending or checking (the platform looks first);
	// waiting (the home itself is not out yet)
	Status string `json:"status"`
}

// housePostGone deletes the posts of homes about to be forgotten (sql: their
// ids, with args): with house_id gone with them, a post would be seen again,
// words of a home taken down and all (review bea0966 B51b-4).
func housePostGone(ctx context.Context, tx pgx.Tx, sql string, args ...any) error {
	_, err := tx.Exec(ctx, `UPDATE posts SET status='deleted', gone_at=now(), pinned_at=NULL
		WHERE house_id IN (`+sql+`) AND status NOT IN ('deleted', 'removed')`, args...)
	return err
}

// HouseToFeed sends a home to the plaza's feed (FY29): once a home, while it
// can be asked about (held for the platform it waits there, unseen); a
// customer's counts as a post of the day (with the community's limits), a
// store's as its brand's post of the day. The post carries the home's card
// and may be commented on and liked; the home's page still has no comments
// (FY36).
func (a *App) HouseToFeed(ctx context.Context, by houseBy, code string, in HouseFeedIn) (*HouseFed, error) {
	in.Words = strings.TrimSpace(in.Words)
	if len([]rune(in.Words)) > houseFeedWords {
		return nil, ErrValidation("a line of 200 characters at most")
	}
	if !houseCodeOK(code) {
		return nil, errHouseNotFound
	}
	chk := &TextCheck{}
	if in.Words != "" {
		var err error
		if chk, err = a.checkText(ctx, in.Words, false); err != nil {
			return nil, err
		}
		switch {
		case chk.Contact != "":
			return nil, errContact(chk.Contact)
		case chk.Block:
			return nil, errBlocked(chk.BlockRule)
		}
	}
	out := &HouseFed{}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		col, who := by.owner()
		var id, plaza, brand int64
		var status, phase, area, title string
		var current bool
		var lat, lng float64
		err := tx.QueryRow(ctx, `SELECT id, coalesce(plaza_id, 0), coalesce(brand_id, 0), status, phase, expires_at > now(), shown_lat, shown_lng, area, title
			FROM house_listings WHERE code=$1 AND `+col+`=$2 FOR UPDATE`, code, who).
			Scan(&id, &plaza, &brand, &status, &phase, &current, &lat, &lng, &area, &title)
		if isNoRows(err) || status == "deleted" || status == "removed" {
			return errHouseNotFound
		}
		if err != nil {
			return err
		}
		if status == "folded" {
			return errHouseFolded
		}
		if phase != "open" && phase != "talking" || !current {
			return errHouseEnded
		}
		var fed bool
		// one its writer deleted does not count (M3-1); one the platform took
		// down does
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM posts WHERE house_id=$1 AND status <> 'deleted')`, id).Scan(&fed); err != nil {
			return err
		}
		if fed {
			return errHouseFed
		}
		if plaza == 0 {
			return errHouseNoPlaza
		}
		cards := cardsBody([]CardRef{{K: "house", ID: id, N: code}})
		lang := in.Lang
		if !IsLang(lang) {
			lang = "zh"
		}
		// published; pending: looked at first; checking: the model reads it
		post := "published"
		if by.CustomerID != 0 {
			rules, err := a.communityRules(ctx)
			if err != nil {
				return err
			}
			w, _, err := a.mayWrite(ctx, tx, by.CustomerID, "post", 0)
			if err != nil {
				return err
			}
			place, err := loadPlaza(ctx, tx, plaza)
			if err != nil {
				return err
			}
			if !place.shown(rules) {
				return errPlazaClosedOut
			}
			// a post like any other of theirs (CreateCustomerPost): the city's
			// own rule, and what a person looks at first (review bea0966 B51b-6)
			pc, err := a.checkPlace(ctx, tx, rules, w, by.CustomerID, place, "post", true)
			if err != nil {
				return err
			}
			key := sameKey(in.Words, postSameLeast)
			src, err := heldBy(ctx, tx, rules, w, chk, key, nil, pc.held, 0, 0)
			if err != nil {
				return err
			}
			if in.Words == "" && status == "pending" {
				// the home is looked at first itself, and is all the post
				// shows: one look lets both out
				src = ""
			}
			switch {
			case src != "":
				post = "pending"
			case in.Words != "" && a.aiReviewOn(rules):
				post = "checking"
			}
			if err := tx.QueryRow(ctx, `INSERT INTO posts (author, customer_id, body, lang, media, status, held, plaza_id, plaza, topic,
					tag_items, same_key, lat, lng, area, cards, house_id)
				VALUES ('customer',$1,$2,$3,'[]',$10,$11,$4,'in','','[]',$12,$5,$6,left($7, 80),$8,$9) RETURNING id`,
				by.CustomerID, in.Words, lang, plaza, lat, lng, area, cards, id, post, src != "", key).Scan(&out.PostID); err != nil {
				return err
			}
			if in.Words != "" || src != "" {
				if err := a.afterCustomerPost(ctx, tx, rules, out.PostID, by.CustomerID, post, src, chk); err != nil {
					return err
				}
			}
		} else {
			// a store's: its brand's post of the day (FY29)
			rules, err := a.communityRules(ctx)
			if err != nil {
				return err
			}
			// one at a time a store, as its other posts are counted (CreatePosts;
			// review bea0966 B51b-20: two homes sent at once went past the day's)
			if _, err := tx.Exec(ctx, `SELECT 1 FROM branches WHERE id=$1 FOR UPDATE`, by.BranchID); err != nil {
				return err
			}
			var today int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM posts WHERE brand_id=$1 AND created_at > now() - interval '1 day' AND meetup_id IS NULL AND yp_id IS NULL`,
				brand).Scan(&today); err != nil {
				return err
			}
			if today >= rules.BrandPostsDay {
				return errDailyLimit("brand_posts", rules.BrandPostsDay)
			}
			// what the plaza asks of a store's posts (Q7: a new one's, or of
			// one decided against lately, looked at first), and what follows
			// any of them (watched words, the model); how many a day is
			// the brand's own rule above (review bea0966 B51b-5)
			paused, held, err := storePlazaRule(ctx, tx, rules, by.BranchID)
			if err != nil {
				return err
			}
			state := "in"
			switch {
			case paused:
				state = "out"
			case held:
				state, post = "held", "pending"
			}
			if err := tx.QueryRow(ctx, `INSERT INTO posts (author, branch_id, brand_id, by_user_id, body, lang, template, media, cards, status,
					comments_on, publish_at, audience, plaza_id, plaza, lat, lng, area, house_id)
				VALUES ('brand',$1,$2,nullif($3,0),$4,$5,'','[]',$6,'published',true,now(),'public',$7,$12,$8,$9,left($10, 80),$11) RETURNING id`,
				by.BranchID, brand, by.UserID, in.Words, lang, cards, plaza, lat, lng, area, id, state).Scan(&out.PostID); err != nil {
				return err
			}
			if held && !paused {
				if _, err := openCase(ctx, tx, caseIn{Kind: "post", ID: out.PostID, BranchID: by.BranchID, Source: "plaza", Priority: 2}); err != nil {
					return err
				}
			}
			if err := a.afterStorePost(ctx, tx, rules, out.PostID, by.BranchID, chk); err != nil {
				return err
			}
		}
		out.Status = post
		if status == "pending" {
			// seen once the platform lets the home out
			out.Status = "waiting"
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// houseFedOf says whether a home went to the feed, and its post; one its
// writer deleted is gone, and it may go again (M3-1).
func houseFedOf(ctx context.Context, q Querier, houseID int64) (int64, error) {
	var id int64
	err := q.QueryRow(ctx, `SELECT coalesce((SELECT id FROM posts WHERE house_id=$1 AND status <> 'deleted'), 0)`, houseID).Scan(&id)
	return id, err
}

// HouseBrandSeen is what a brand's visits said in 90 days (FY40): how many
// visits there were, and of those who said how it was, how many said it is
// as listed.
type HouseBrandSeen struct {
	Viewings int `json:"viewings"`
	Said     int `json:"said"`
	SamePct  int `json:"same_pct"`
}

// houseBrandSeen reads a brand's last 90 days of visits; nil with none.
func houseBrandSeen(ctx context.Context, q Querier, brandID int64) (*HouseBrandSeen, error) {
	s := &HouseBrandSeen{}
	var same int
	since := time.Now().Add(-90 * 24 * time.Hour)
	if err := q.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM house_viewings v JOIN house_listings h ON h.id = v.house_id
				WHERE h.brand_id = $1 AND v.state = 'confirmed' AND v.at > $2 AND v.at <= now()),
			count(*) FILTER (WHERE f.answer <> 'missed'), count(*) FILTER (WHERE f.answer = 'same')
		FROM house_feedback f JOIN house_listings h ON h.id = f.house_id WHERE h.brand_id = $1 AND f.created_at > $2`, brandID, since).
		Scan(&s.Viewings, &s.Said, &same); err != nil {
		return nil, err
	}
	if s.Viewings == 0 {
		return nil, nil
	}
	if s.Said > 0 {
		s.SamePct = same * 100 / s.Said
	}
	return s, nil
}
