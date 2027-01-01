package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Store posts (docs/FEED_PLAZA_DESIGN.md §5, §6): a brand writes what is
// new today, like a WeChat Moments feed, with pictures or a short video and
// cards of its products and offers; customers read them on the store page's
// "动态" tab, like them and comment; the store answers and folds comments
// but cannot delete them (Q8). What is written is checked as moderation.go
// says. Cards only show prices: nothing here works out what an order costs.

const (
	postBodyMax    = 1000
	postImagesMax  = 9
	commentBodyMax = 300
	// postScheduleMax: a post may wait at most this long to go out (§5.2)
	postScheduleMax = 7 * 24 * time.Hour
	postPageSize    = 10
	// postShownComments are shown under a post in the feed (§6.2)
	postShownComments = 3
	postLikerNames    = 10
	// commentSameLeast: a comment this long or longer is compared for "the same again" (§12.3)
	commentSameLeast = 10
	// postEditWindow: a customer may change a post this long after it went out (Q31)
	postEditWindow = 15 * time.Minute
	// postTrashDays: removed and deleted posts and comments are kept this long for the platform (Q30)
	postTrashDays = 90
)

// postCardKinds are the cards a post carries (§5.2): products, offers,
// coupons to claim and top-up tiers; and one of the store's runs, alone
// (docs/MERCHANT_GROUP_ORDER_DESIGN.md GC1).
var postCardKinds = []string{"item", "promo", "coupon", "tier", "run"}

// postTemplates are where a post starts (§5.2).
var postTemplates = []string{"", "new", "special", "event", "closed", "soldout"}

// PostMedia is a picture or the video of a post.
type PostMedia struct {
	T      string `json:"t"` // image, video
	URL    string `json:"url"`
	Poster string `json:"poster,omitempty"`
	W      int    `json:"w,omitempty"`
	H      int    `json:"h,omitempty"`
	// Media is the store_media row of a video of a minute at most, sent
	// through this server
	Media int64 `json:"media,omitempty"`
	// Video is a video of up to half an hour (videos.go), and Secs how long
	// it is
	Video int64 `json:"video,omitempty"`
	Secs  int   `json:"secs,omitempty"`
	// Size is how many bytes it is, and Small its copy at 480p (0: none yet),
	// at the same address and /small
	Size  int64 `json:"size,omitempty"`
	Small int64 `json:"small,omitempty"`
	// Way: how far a video still on its way is, for the store's own list
	// (never kept)
	Way *VideoView `json:"way,omitempty"`
}

// sameMedia says the pictures and videos kept (as JSON) are those given, in order.
func sameMedia(kept []byte, media []PostMedia) bool {
	var was []PostMedia
	_ = json.Unmarshal(kept, &was)
	if len(was) != len(media) {
		return false
	}
	for i := range was {
		if was[i].URL != media[i].URL || was[i].Poster != media[i].Poster {
			return false
		}
	}
	return true
}

// PostFace is who a post or a comment is by, as customers see them.
type PostFace struct {
	Kind string `json:"kind"` // brand, customer
	// a brand
	Slug   string `json:"slug,omitempty"`
	Name   string `json:"name"`
	NameEn string `json:"name_en,omitempty"`
	Logo   string `json:"logo,omitempty"`
	Color  string `json:"color,omitempty"`
	// a customer: their page's number, and whether they have a picture
	Handle string `json:"handle,omitempty"`
	Avatar bool   `json:"avatar,omitempty"`
	// Lv: their level, where others may see it (docs/USER_LEVEL_DESIGN.md
	// §9.4, DJ37, DJ38); 0 shows nothing
	Lv int `json:"lv,omitempty"`
	// Ops: an account of the platform, where its label shows and its words
	// (docs/OPS_API_DESIGN.md YY12): always there for one, whatever it shows
	Ops *OpsTag `json:"ops,omitempty"`
}

// FeedPost is one post as its reader sees it.
type FeedPost struct {
	ID         int64       `json:"id"`
	Author     PostFace    `json:"author"`
	Body       string      `json:"body"`
	Lang       string      `json:"lang"`
	Media      []PostMedia `json:"media"`
	Cards      []CardView  `json:"cards"`
	Status     string      `json:"status"`
	Pinned     bool        `json:"pinned,omitempty"`
	CommentsOn bool        `json:"comments_on"`
	At         time.Time   `json:"at"`
	Edited     bool        `json:"edited,omitempty"`
	Likes      int         `json:"likes"`
	Comments   int         `json:"comment_count"`
	Liked      bool        `json:"liked,omitempty"`
	// Saves: how many customers kept it (收藏); Saved: the reader did
	// (post_saves.go)
	Saves int  `json:"saves"`
	Saved bool `json:"saved,omitempty"`
	// Likers are the first names of those who liked it
	Likers []string `json:"likers"`
	// Shown are the comments shown under it; Folded counts those the store folded
	Shown  []PostComment `json:"comments"`
	Folded int           `json:"folded"`
	// Danmaku: read on its own, its comments fly over its video
	// (docs/VIDEO_DANMAKU_DESIGN.md); not where they are off, nor when the
	// platform switched that off
	Danmaku bool `json:"danmaku,omitempty"`
	// Mine: the reader wrote it
	Mine bool `json:"mine,omitempty"`
	// Followed: the reader follows who wrote it, a person or a store
	// (docs/FOLLOW_DESIGN.md GS44, GS45)
	Followed bool `json:"followed,omitempty"`
	// Tucked: on the page "关注", one of more than three in a row of the
	// same account; the page shows "还有 N 条" in their place (GS28)
	Tucked bool `json:"tucked,omitempty"`
	// NoDelivery: on the page "关注", a store's post whose store brings
	// orders, but not to where the reader is: "不在配送范围" beside "进店" (GS31)
	NoDelivery bool `json:"no_delivery,omitempty"`
	// the store's own list: what the platform decided, and the appeal
	Action *PostAction `json:"action,omitempty"`
	// Stats: what it brought, for its store's list (§5.3)
	Stats *PostStats `json:"stats,omitempty"`
	// Heat: its heat in the plaza, for its store's list (PLAZA_HEAT_DESIGN
	// §8), and in the plaza on a hot post's card (§7.1)
	Heat int `json:"heat,omitempty"`
	// Rising: where the number shows, it is half as much again as some
	// hours ago (the small arrow, docs/PLAZA_RECO_DESIGN.md RC32)
	Rising bool `json:"rising,omitempty"`
	// Reach: how far it is read and what each city saw of it, and
	// HeatAction: what the platform decided about that, for its store's list (§8)
	Reach      *PostReach  `json:"reach,omitempty"`
	HeatAction *PostAction `json:"heat_action,omitempty"`
	// Template it started from, for the store's own list
	Template string    `json:"template,omitempty"`
	BrandID  int64     `json:"brand_id,omitempty"`
	CardRefs []CardRef `json:"card_refs,omitempty"`
	// House: a home sent to the feed, in its store's own list: its card stays
	House bool `json:"house,omitempty"`
	// the plaza (§7): its topic, its city, whether it is in the plaza (in,
	// held, out, ask; for its writer), the store a customer tagged and the
	// products they had ("同款"), and a coupon among its cards
	Topic   string   `json:"topic,omitempty"`
	PlazaID int64    `json:"plaza_id,omitempty"`
	City    string   `json:"city,omitempty"`
	Plaza   string   `json:"plaza,omitempty"`
	Tag     *PostTag `json:"tag,omitempty"`
	Coupon  bool     `json:"coupon,omitempty"`
	// EditUntil: a customer may change their post until then (Q31)
	EditUntil *time.Time `json:"edit_until,omitempty"`
	// Audience: groups for a store's post to some of its fans' groups only
	// (PROFILE_MOMENTS_DESIGN §7.4); public is left out
	Audience string `json:"audience,omitempty"`
	// Groups: the groups a group's own post went to, for the store
	Groups []PostGroup `json:"groups,omitempty"`
	// in the plaza's list: the city of the address where it is (Makati) and
	// how far from the reader, in whole km, 0 within one
	// (docs/PLAZA_RADIUS_DESIGN.md §6.3)
	Area string `json:"area,omitempty"`
	Km   *int   `json:"km,omitempty"`
	// in a city's plaza, a post read there from past the city's circle
	// because it is hot, or the platform pushed it (docs/PLAZA_HEAT_DESIGN.md
	// §7): Far. Hot ("hot") marks the posts of the tab "热门" and no other:
	// in "推荐" the reader is not told how a post got there (brian 2026-12-27)
	Far bool   `json:"far,omitempty"`
	Hot string `json:"hot,omitempty"`
	// Mix: it is in "推荐" because the reader follows who wrote it, not
	// because of where it is (docs/FOLLOW_DESIGN.md GS39); with Far it is
	// from past the city's circle, and the page says why it is there (GS45)
	Mix bool `json:"mix,omitempty"`
	// in "推荐" (reco_feed.go), of a post from outside the reader's city: Ring
	// says how far (near: past the city's circle; country; world: another
	// country), so that the card says where it is from (RC3); Why: travel
	// when it is there by what it is (of use past its city, RC4) and not by
	// its heat or because the reader follows its writer
	Ring string `json:"ring,omitempty"`
	Why  string `json:"why,omitempty"`
	// Reason: the one thing the card says of why it is in "推荐" for this
	// reader (RC67), after what the marks above say: fresh ("换换口味"),
	// store (a store they ordered from), tag (a kind they read much of,
	// named in ReasonTag in their language)
	Reason    string `json:"reason,omitempty"`
	ReasonTag string `json:"reason_tag,omitempty"`
	// Via: where in the plaza the list has it, for the page to say with
	// what the reader does with it (postEventVias): in "推荐" by how it came
	// there, "near", "hot", "more"
	Via string `json:"via,omitempty"`
	// NearOnly: its writer keeps it to those near (docs/PLAZA_RECO_DESIGN.md
	// RC6): told to the writer alone
	NearOnly bool `json:"near_only,omitempty"`
	// Src: where a post of an account of the platform is from, shown under
	// its words (docs/OPS_API_DESIGN.md YY36, YY46)
	Src *OpsSrc `json:"src,omitempty"`
}

// PostTag is the store a customer's post is about: one they ordered from
// ("已下单"), never the order itself, and the products they had.
type PostTag struct {
	Store CardView   `json:"store"`
	Items []CardView `json:"items"`
}

// PostComment is one comment.
type PostComment struct {
	ID       int64     `json:"id"`
	PostID   int64     `json:"post_id"`
	ParentID int64     `json:"parent_id,omitempty"`
	Author   PostFace  `json:"author"`
	ReplyTo  string    `json:"reply_to,omitempty"` // the name of the one answered
	Body     string    `json:"body"`
	Lang     string    `json:"lang"`
	Status   string    `json:"status"`
	Folded   bool      `json:"folded,omitempty"` // by the store
	At       time.Time `json:"at"`
	Mine     bool      `json:"mine,omitempty"`
	// VideoAt: the second of the post's video it was written about, when it
	// flies over it; -1: it stays among the comments (docs/VIDEO_DANMAKU_DESIGN.md DK16)
	VideoAt *int `json:"video_at,omitempty"`
	// for the store: the customer may be reported
	CustomerID int64 `json:"-"`
}

// PostAction is what the platform did to a post, for its writer.
type PostAction struct {
	ID     int64      `json:"id"`
	Kind   string     `json:"kind"`
	Rule   int        `json:"rule"`
	At     time.Time  `json:"at"`
	Appeal string     `json:"appeal"`
	Until  *time.Time `json:"appeal_until,omitempty"`
	// Note: why, for a decision about a hot post's reach
	Note string `json:"note,omitempty"`
}

// PostIn is a post a store writes.
type PostIn struct {
	// BrandIDs: the brands it goes to, one post each (§14); empty is the main brand
	BrandIDs   []int64     `json:"brand_ids"`
	Template   string      `json:"template"`
	Body       string      `json:"body"`
	Media      []PostMedia `json:"media"`
	Cards      []CardRef   `json:"cards"`
	PublishAt  *time.Time  `json:"publish_at"`
	Pin        bool        `json:"pin"`
	CommentsOn *bool       `json:"comments_on"`
	Lang       string      `json:"lang"`
	// Plaza: also to the plaza of the city (§7.5); nil is yes
	Plaza *bool `json:"plaza"`
	// Audience: public (the store page, the plaza, every group's home) or
	// groups, to Groups of one brand only (docs/PROFILE_MOMENTS_DESIGN.md
	// §7.4); Ping: say so in each group's chat (nil is yes, one a day)
	Audience string  `json:"audience"`
	Groups   []int64 `json:"groups"`
	Ping     *bool   `json:"ping"`
	// house: an edit of a home sent to the feed (homes_feed.go)
	house bool
}

func (in *PostIn) toPlaza() bool { return !in.toGroups() && (in.Plaza == nil || *in.Plaza) }

func (in *PostIn) toGroups() bool { return in.Audience == "groups" }

var (
	postImageRe = regexp.MustCompile(`^` + regexp.QuoteMeta(imagePath) + `([0-9a-f]{16,64})$`)
	postVideoRe = regexp.MustCompile(`^/api/v1/media/([0-9a-f]{16,64})$`)
)

var errPostNotFound = Err(http.StatusNotFound, "POST_NOT_FOUND", "no such post")

// readPostMedia checks the pictures or the video are the store's own uploads.
func (a *App) readPostMedia(ctx context.Context, q Querier, branchID int64, in []PostMedia) ([]PostMedia, error) {
	out := []PostMedia{}
	videos := 0
	for _, m := range in {
		switch m.T {
		case "image":
			t := postImageRe.FindStringSubmatch(m.URL)
			if t == nil {
				return nil, ErrValidation("a picture of the post is not one uploaded here")
			}
			var ok bool
			if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM store_images WHERE token=$1 AND branch_id=$2)
				OR EXISTS (SELECT 1 FROM uploads WHERE token=$1 AND branch_id=$2 AND kind='image' AND state IN ('ready', 'trashed'))`,
				t[1], branchID).Scan(&ok); err != nil {
				return nil, err
			}
			if !ok {
				return nil, ErrValidation("a picture of the post is not one uploaded here")
			}
			out = append(out, PostMedia{T: "image", URL: m.URL, W: max(m.W, 0), H: max(m.H, 0)})
		case "video":
			videos++
			if m.Video != 0 {
				v, err := a.readPostVideo(ctx, q, branchID, m)
				if err != nil {
					return nil, err
				}
				out = append(out, *v)
				continue
			}
			var token string
			var poster bool
			err := q.QueryRow(ctx, `SELECT token, (poster IS NOT NULL OR poster_object IS NOT NULL) FROM store_media
				WHERE id=$1 AND branch_id=$2 AND purpose='post' AND kind='video'`, m.Media, branchID).Scan(&token, &poster)
			if isNoRows(err) {
				return nil, ErrValidation("the video of the post is not one uploaded here")
			}
			if err != nil {
				return nil, err
			}
			v := PostMedia{T: "video", URL: "/api/v1/media/" + token, Media: m.Media, W: max(m.W, 0), H: max(m.H, 0),
				Secs: min(max(m.Secs, 0), VideoPlainSecs)}
			if poster {
				v.Poster = v.URL + "/poster"
			}
			out = append(out, v)
		default:
			return nil, ErrValidation("a post holds pictures or one video")
		}
	}
	if videos > 1 || (videos == 1 && len(out) > 1) {
		return nil, ErrValidation("a post holds pictures or one video, not both")
	}
	if len(out) > postImagesMax {
		return nil, ErrValidation(fmt.Sprintf("a post holds at most %d pictures", postImagesMax))
	}
	return out, nil
}

// readPostMediaOr is readPostMedia of pictures being changed: one it has
// already (have) stays, whoever uploaded it.
func (a *App) readPostMediaOr(ctx context.Context, q Querier, branchID int64, in, have []PostMedia) ([]PostMedia, error) {
	out := []PostMedia{}
	for _, p := range in {
		if i := slices.IndexFunc(have, func(m PostMedia) bool { return m.T == "image" && m.URL == p.URL }); i >= 0 {
			out = append(out, have[i])
			continue
		}
		m, err := a.readPostMedia(ctx, q, branchID, []PostMedia{p})
		if err != nil {
			return nil, err
		}
		out = append(out, m...)
	}
	return out, nil
}

// readPostVideo checks a long video of a post is the store's own, on its way
// or made, and its cover, when it is a picture the store chose, too.
func (a *App) readPostVideo(ctx context.Context, q Querier, branchID int64, m PostMedia) (*PostMedia, error) {
	v, err := scanVideo(q.QueryRow(ctx, `SELECT `+videoCols+` FROM videos WHERE id=$1 AND branch_id=$2 AND actor_type='staff' AND use='post' FOR SHARE`, m.Video, branchID))
	if err == errVideoNotFound {
		return nil, ErrValidation("the video of the post is not one uploaded here")
	}
	if err != nil {
		return nil, err
	}
	if v.state == "failed" {
		return nil, Err(http.StatusConflict, "VIDEO_FAILED", "the video did not come out, pick another")
	}
	out := &PostMedia{T: "video", URL: v.url(), Poster: v.url() + "/poster", Video: v.id, Secs: int(math.Round(v.secs)),
		W: min(max(m.W, 0), 1<<16), H: min(max(m.H, 0), 1<<16)}
	if v.state == "ready" {
		*out = v.made(*out)
	}
	if postImageRe.MatchString(m.Poster) {
		pic, err := a.readPostMedia(ctx, q, branchID, []PostMedia{{T: "image", URL: m.Poster}})
		if err != nil {
			return nil, err
		}
		out.Poster = pic[0].URL
	}
	return out, nil
}

// readPostCards checks a post's cards: up to 6 of one kind, products of the
// brand, offers running now (§5.2).
func (a *App) readPostCards(ctx context.Context, q Querier, branchID int64, br *Brand, in []CardRef) ([]CardRef, error) {
	if len(in) == 0 {
		return []CardRef{}, nil
	}
	refs, err := readCards(in)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(postCardKinds, refs[0].K) {
		return nil, ErrValidation("a post carries products, offers, coupons or top-up tiers")
	}
	for i := range refs {
		if refs[i].K == "item" {
			refs[i].B = 0
			if !br.IsMain {
				refs[i].B = br.ID
			}
		}
		ok, err := a.cardSendable(ctx, q, cardScope{Sender: "store", BranchID: branchID}, refs[i])
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, Err(http.StatusUnprocessableEntity, "CARD_NOT_HERE", "a card of the post is not on sale or running now")
		}
	}
	return refs, nil
}

func (in *PostIn) clean() error {
	in.Body = strings.TrimSpace(in.Body)
	if utf8.RuneCountInString(in.Body) > postBodyMax {
		return ErrValidation(fmt.Sprintf("a post is at most %d characters", postBodyMax))
	}
	switch {
	case in.house && (utf8.RuneCountInString(in.Body) > houseFeedWords || len(in.Media) > 0):
		return errPostHouse
	case in.Body == "" && len(in.Media) == 0 && !in.house:
		return ErrValidation("write something or add a picture")
	}
	if !slices.Contains(postTemplates, in.Template) {
		return ErrValidation("unknown template")
	}
	if in.PublishAt != nil {
		if in.PublishAt.Before(time.Now().Add(-time.Minute)) || in.PublishAt.After(time.Now().Add(postScheduleMax)) {
			return ErrValidation("a post can be set to go out within the next 7 days")
		}
	}
	if !IsLang(in.Lang) {
		in.Lang = ""
	}
	switch in.Audience {
	case "", "public":
		in.Audience, in.Groups = "public", nil
	case "groups":
		// a group's own post is not pinned on the store's page
		in.Pin = false
	default:
		return ErrValidation("audience: public or groups")
	}
	return nil
}

// postStatusFor is where a store's post starts: waiting for its time, or out.
func postStatusFor(at *time.Time) (string, time.Time) {
	if at != nil && at.After(time.Now().Add(time.Minute)) {
		return "scheduled", *at
	}
	return "published", time.Now()
}

// SavedPosts are the posts a write made, one per brand.
type SavedPosts struct {
	IDs []int64 `json:"ids"`
}

// CreatePosts writes a store's post to each of its brands (§5.2, §14). It
// goes out straight away, or at its time, and is read by the model
// afterwards (§5.2: a store's posts go out first and are checked after).
func (a *App) CreatePosts(ctx context.Context, branchID, userID int64, in PostIn, idemKey string) (*SavedPosts, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	if len(in.BrandIDs) == 0 {
		in.BrandIDs = []int64{0}
	}
	if len(in.BrandIDs) > 20 {
		return nil, ErrValidation("too many brands")
	}
	chk, err := a.checkText(ctx, in.Body, true)
	if err != nil {
		return nil, err
	}
	if chk.Contact != "" {
		return nil, errContact(chk.Contact)
	}
	if chk.Block {
		return nil, errBlocked(chk.BlockRule)
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &SavedPosts{IDs: []int64{}}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if replayed, err := idemBegin(ctx, tx, fmt.Sprintf("posts:%d", branchID), idemKey, hashJSON(in), out); err != nil || replayed {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM branches WHERE id=$1 FOR UPDATE`, branchID); err != nil {
			return err
		}
		media, err := a.readPostMedia(ctx, tx, branchID, in.Media)
		if err != nil {
			return err
		}
		if err := storeVideoIn(ctx, tx, branchID, nil, media); err != nil {
			return err
		}
		mediaJSON, _ := json.Marshal(media)
		status, at := postStatusFor(in.PublishAt)
		comments := in.CommentsOn == nil || *in.CommentsOn
		// one whose video is on its way goes out by itself once it is ready;
		// one whose video the model did not let out waits for the platform
		video, err := postVideoOf(ctx, tx, media)
		if err != nil {
			return err
		}
		if w := video.waits(); w != "" && status == "published" {
			status = w
		}
		// to fans' groups only: one post, of the groups' brand (§7.4)
		var groups []*chatGroup
		if in.toGroups() {
			if groups, err = postGroups(ctx, tx, branchID, in.Groups); err != nil {
				return err
			}
			in.BrandIDs = []int64{groups[0].BrandID}
		}
		seen := map[int64]bool{}
		for _, bid := range in.BrandIDs {
			br, err := loadBrand(ctx, tx, branchID, bid)
			if err == ErrNotFound {
				return Err(http.StatusUnprocessableEntity, "BRAND_UNKNOWN", "no such brand in this store")
			}
			if err != nil {
				return err
			}
			if seen[br.ID] {
				continue
			}
			seen[br.ID] = true
			if br.Status != "active" {
				return Err(http.StatusUnprocessableEntity, "BRAND_UNKNOWN", "the brand is switched off")
			}
			// a meetup's post is the brand's own beside these (docs/MEETUP_DESIGN.md HZ13)
			var today int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM posts WHERE brand_id=$1 AND created_at > now() - interval '1 day' AND meetup_id IS NULL AND yp_id IS NULL`,
				br.ID).Scan(&today); err != nil {
				return err
			}
			if today >= rules.BrandPostsDay {
				return errDailyLimit("brand_posts", rules.BrandPostsDay)
			}
			cards, err := a.readPostCards(ctx, tx, branchID, br, in.Cards)
			if err != nil {
				return err
			}
			runID, err := postRun(ctx, tx, br, cards)
			if err != nil {
				return err
			}
			cardsJSON, _ := json.Marshal(cards)
			var pin *time.Time
			if in.Pin {
				pin = &at
				// one set for later takes the pin when it goes out
				// (PublishDuePosts), not now: the one pinned stays till then
				// (review 5b80f72 B24-18)
				if status == "published" {
					if _, err := tx.Exec(ctx, `UPDATE posts SET pinned_at=NULL WHERE brand_id=$1 AND pinned_at IS NOT NULL`, br.ID); err != nil {
						return err
					}
				}
			}
			var id int64
			if err := tx.QueryRow(ctx, `INSERT INTO posts (author, branch_id, brand_id, by_user_id, body, lang, template, media, cards, status,
					comments_on, pinned_at, publish_at, audience, held, run_id)
				VALUES ('brand',$1,$2,nullif($3,0),$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$9 = 'pending',nullif($14,0)) RETURNING id`,
				branchID, br.ID, userID, in.Body, in.Lang, in.Template, mediaJSON, cardsJSON, status, comments, pin, at, in.Audience, runID).Scan(&id); err != nil {
				return err
			}
			out.IDs = append(out.IDs, id)
			if groups != nil {
				if err := a.putPostGroups(ctx, tx, id, groups, cardsAreOffer(cards), in.Ping == nil || *in.Ping, at); err != nil {
					return err
				}
			}
			if status == "published" {
				if err := a.afterStorePost(ctx, tx, rules, id, branchID, chk); err != nil {
					return err
				}
				if err := a.videoOut(ctx, tx, id, branchID, video, false); err != nil {
					return err
				}
				if err := a.pingPostGroups(ctx, tx, id); err != nil {
					return err
				}
				if in.toPlaza() {
					if err := a.storeToPlaza(ctx, tx, rules, id, branchID); err != nil {
						return err
					}
				}
			} else if in.toPlaza() {
				if _, err := tx.Exec(ctx, `UPDATE posts SET plaza='ask' WHERE id=$1`, id); err != nil {
					return err
				}
			}
			if status == "pending" {
				if err := a.holdForVideo(ctx, tx, id, branchID, in.Body, video); err != nil {
					return err
				}
			}
		}
		return idemSave(ctx, tx, fmt.Sprintf("posts:%d", branchID), idemKey, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// afterStorePost is what follows a store's post going out: a word to watch
// opens a case, the model reads it, one in ten is looked at by a person.
func (a *App) afterStorePost(ctx context.Context, tx pgx.Tx, rules CommunityRules, postID, branchID int64, chk *TextCheck) error {
	if chk != nil && (chk.Held || chk.Rude) {
		if _, err := openCase(ctx, tx, caseIn{Kind: "post", ID: postID, BranchID: branchID, Source: "words", Priority: 2, Words: chk.Hits}); err != nil {
			return err
		}
	}
	// a massage store's every post is looked at by a person (SERVICE_DESIGN §9)
	if ind, err := branchIndustry(ctx, tx, branchID); err != nil {
		return err
	} else if watchedIndustry(ind) {
		if _, err := openCase(ctx, tx, caseIn{Kind: "post", ID: postID, BranchID: branchID, Source: "industry", Priority: 3}); err != nil {
			return err
		}
	}
	if a.aiReviewOn(rules) {
		return enqueue(ctx, tx, "community_review", communityReviewJob{Kind: "post", ID: postID})
	}
	if sampled(rules) {
		_, err := openCase(ctx, tx, caseIn{Kind: "post", ID: postID, BranchID: branchID, Source: "sample", Priority: 3})
		return err
	}
	return nil
}

// EditPost changes a store's post that has not been taken down. A post
// still waiting may have its time changed too.
func (a *App) EditPost(ctx context.Context, branchID, postID int64, in PostIn) error {
	// a home sent to the feed (homes_feed.go) stays that: its card, and a line
	// of 200 characters or none (review bea0966 B51b-23)
	var house bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM posts WHERE id=$1 AND house_id IS NOT NULL)`, postID).Scan(&house); err != nil {
		return err
	}
	if house {
		in.Template, in.PublishAt, in.house = "", nil, true
	}
	if err := in.clean(); err != nil {
		return err
	}
	if err := notMeetupPost(ctx, a.DB, postID); err != nil {
		return err
	}
	if err := notYpPost(ctx, a.DB, postID); err != nil {
		return err
	}
	chk, err := a.checkText(ctx, in.Body, true)
	if err != nil {
		return err
	}
	if chk.Contact != "" {
		return errContact(chk.Contact)
	}
	if chk.Block {
		return errBlocked(chk.BlockRule)
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var brandID int64
		var status, audience, wasBody string
		var wasMedia, wasCards []byte
		var runID *int64
		err := tx.QueryRow(ctx, `SELECT brand_id, status, audience, body, media, cards, run_id FROM posts WHERE id=$1 AND branch_id=$2 AND author='brand' FOR UPDATE`,
			postID, branchID).Scan(&brandID, &status, &audience, &wasBody, &wasMedia, &wasCards, &runID)
		if isNoRows(err) {
			return errPostNotFound
		}
		if err != nil {
			return err
		}
		if status == "removed" || status == "deleted" {
			return Err(http.StatusConflict, "POST_GONE", "this post was taken down")
		}
		// who it is for is not changed by an edit: what goes by it (the
		// plaza) goes by what is kept, not by what the request says (review
		// 21f1e0c B22b…B27-16: a public post sent "groups" left the plaza
		// and was no group's either). A group's own post stays one: never to
		// the plaza, never pinned on the store's page
		in.Audience = audience
		if audience == "groups" {
			in.Pin = false
		}
		br, err := loadBrand(ctx, tx, branchID, brandID)
		if err != nil {
			return err
		}
		media, err := a.readPostMedia(ctx, tx, branchID, in.Media)
		if err != nil {
			return err
		}
		if err := storeVideoIn(ctx, tx, branchID, wasMedia, media); err != nil {
			return err
		}
		// a run's post keeps its run, closed or not; no other post takes one
		// on in an edit (docs/MERCHANT_GROUP_ORDER_DESIGN.md GC9)
		var cards []CardRef
		if runID != nil {
			cards = []CardRef{{K: "run", ID: *runID}}
		} else if house {
			_ = json.Unmarshal(wasCards, &cards)
		} else if len(in.Cards) > 0 && in.Cards[0].K == "run" {
			return ErrValidation("a group order is posted from its own page")
		} else if cards, err = a.readPostCards(ctx, tx, branchID, br, in.Cards); err != nil {
			return err
		}
		mediaJSON, _ := json.Marshal(media)
		cardsJSON, _ := json.Marshal(cards)
		comments := in.CommentsOn == nil || *in.CommentsOn
		next, at := status, (*time.Time)(nil)
		// one not out yet: waiting for its time, for its video, or for the
		// platform to look at its video. Changed, it is decided again
		waiting := status == "scheduled" || status == "preparing" || status == "pending"
		if waiting {
			s, t := postStatusFor(in.PublishAt)
			next, at = s, &t
		} else if err := a.videoForOut(ctx, tx, postID, branchID, wasMedia, media); err != nil {
			return err
		}
		// the language it is written in now, as a customer's edit keeps it
		// (review 5b80f72 B24-26: rewritten in English, it was still "zh")
		if _, err := tx.Exec(ctx, `UPDATE posts SET body=$2, media=$3, cards=$4, comments_on=$5, template=$6, tr='{}',
				status=$7, publish_at=coalesce($8, publish_at), edited_at = CASE WHEN $11 THEN NULL ELSE now() END,
				plaza = CASE WHEN $11 THEN (CASE WHEN $9 THEN 'ask' ELSE '' END) ELSE plaza END,
				lang = coalesce(nullif($10, ''), lang)
			WHERE id=$1`, postID, in.Body, mediaJSON, cardsJSON, comments, in.Template, map[bool]string{true: status, false: next}[waiting && next == "published"],
			at, in.toPlaza(), in.Lang, waiting); err != nil {
			return err
		}
		// a hot post that says something else now goes back to its city
		// (docs/PLAZA_HEAT_DESIGN.md §10)
		if in.Body != wasBody || !sameMedia(wasMedia, media) {
			if err := heatEdited(ctx, tx, postID); err != nil {
				return err
			}
		}
		if err := otherVideo(ctx, tx, postID, wasMedia, media); err != nil {
			return err
		}
		// one still waiting, set for another time or given a coupon: its
		// groups are asked again for that day (review 21f1e0c B38-4)
		if waiting && audience == "groups" {
			if err := a.movePostGroups(ctx, tx, branchID, postID, cardsAreOffer(cards), *at); err != nil {
				return err
			}
		}
		if waiting {
			// the video it had, still on its way, is given up as when the post
			// is deleted (review d70f746 B24-17)
			var had []PostMedia
			_ = json.Unmarshal(wasMedia, &had)
			if err := dropStoreVideo(ctx, tx, had, media); err != nil {
				return err
			}
			// the platform was asked about a video it no longer has
			if status == "pending" && !sameMedia(wasMedia, media) {
				if _, err := tx.Exec(ctx, `UPDATE moderation_cases SET status='closed', closed_at=now(), note='作者换了视频'
					WHERE target_kind='post' AND target_id=$1 AND status='open'`, postID); err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, `UPDATE posts SET status='preparing', held=false WHERE id=$1 AND status='pending'`, postID); err != nil {
					return err
				}
			}
			if next != "published" {
				_, err := tx.Exec(ctx, `UPDATE posts SET held=false WHERE id=$1`, postID)
				return err
			}
			// set to go out now it goes as one whose time came does, the pin
			// it was given with it (review 21f1e0c B22b…B27-5: the brand had
			// two pinned), or waits for its video
			p, err := scanDuePost(tx.QueryRow(ctx, `SELECT `+duePostCols+` FROM posts WHERE id=$1`, postID))
			if err != nil {
				return err
			}
			_, err = a.storePostOut(ctx, tx, rules, p, false)
			return err
		}
		if next == "published" {
			return a.afterStorePost(ctx, tx, rules, postID, branchID, chk)
		}
		return nil
	})
}

// videoForOut checks what a post that is out is given: a video that is made
// and may be read, unless it had it before. It goes out as with a new post:
// one no model looked at is put before a person (review d70f746 B49-16).
func (a *App) videoForOut(ctx context.Context, tx pgx.Tx, postID, branchID int64, was []byte, media []PostMedia) error {
	if sameMedia(was, media) {
		return nil
	}
	v, err := postVideoOf(ctx, tx, media)
	if err != nil || v == nil {
		return err
	}
	var had []PostMedia
	_ = json.Unmarshal(was, &had)
	for _, m := range had {
		if m.Video == v.id {
			return nil // another cover
		}
	}
	switch v.waits() {
	case "preparing":
		return Err(http.StatusConflict, "VIDEO_NOT_READY", "the video is still being made: wait for it, or write a new post")
	case "pending":
		return Err(http.StatusConflict, "VIDEO_HELD", "the platform looks at this video first: write a new post with it")
	}
	return a.videoOut(ctx, tx, postID, branchID, v, false)
}

// postWaitsSQL: a store's post not out yet: it waits for its time, for its
// video, or for the platform to look at its video. Taken down so, nobody
// ever saw it (posts.never_out).
const postWaitsSQL = `(author = 'brand' AND status IN ('scheduled', 'preparing', 'pending'))`

// DeletePost takes a store's post down; the platform keeps it 90 days. A
// case open about it closes, as one about a customer's own post does: what
// is gone no longer waits in the queue.
func (a *App) DeletePost(ctx context.Context, branchID, postID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := notMeetupPost(ctx, tx, postID); err != nil {
			return err
		}
		if err := notYpPost(ctx, tx, postID); err != nil {
			return err
		}
		var raw []byte
		err := tx.QueryRow(ctx, `UPDATE posts SET status='deleted', gone_at=now(), pinned_at=NULL, never_out=`+postWaitsSQL+`
			WHERE id=$1 AND branch_id=$2 AND author='brand' AND status NOT IN ('deleted', 'removed') RETURNING media`, postID, branchID).Scan(&raw)
		if isNoRows(err) {
			return errPostNotFound
		}
		if err != nil {
			return err
		}
		// its video still on its way is given up, unless another post waits for it
		var media []PostMedia
		_ = json.Unmarshal(raw, &media)
		if err := dropStoreVideo(ctx, tx, media, nil); err != nil {
			return err
		}
		return a.contentGone(ctx, tx, "post", postID, "作者已删除")
	})
}

// dropStoreVideo gives up the videos a store's post no longer has (keeps:
// what it has now) while they are still on their way, unless another post
// waits for one.
func dropStoreVideo(ctx context.Context, tx pgx.Tx, had, keeps []PostMedia) error {
	for _, m := range had {
		if m.Video == 0 || slices.ContainsFunc(keeps, func(k PostMedia) bool { return k.Video == m.Video }) {
			continue
		}
		var other bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM posts WHERE status NOT IN ('deleted', 'removed')
			AND `+postVideoID+` = $1)`, m.Video).Scan(&other); err != nil {
			return err
		}
		if !other {
			if err := failVideo(ctx, tx, m.Video, "cancelled", ""); err != nil {
				return err
			}
		}
	}
	return nil
}

// PinPost puts a post at the top of its brand's feed, in place of the one
// there before; off takes it down from there (§5.2: one at a time).
func (a *App) PinPost(ctx context.Context, branchID, postID int64, on bool) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var brandID int64
		// a group's own post is not on the store's page to be pinned there
		err := tx.QueryRow(ctx, `SELECT brand_id FROM posts p WHERE id=$1 AND branch_id=$2 AND author='brand'
			AND status NOT IN ('deleted', 'removed') AND `+postPublicSQL+` FOR UPDATE`, postID, branchID).Scan(&brandID)
		if isNoRows(err) {
			return errPostNotFound
		}
		if err != nil {
			return err
		}
		if on {
			if _, err := tx.Exec(ctx, `UPDATE posts SET pinned_at=NULL WHERE brand_id=$1 AND pinned_at IS NOT NULL`, brandID); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE posts SET pinned_at = CASE WHEN $2 THEN now() END WHERE id=$1`, postID, on)
		return err
	})
}

// ---- reading posts ----

// PostViewer is who reads: a customer (0: not signed in), a store's back
// office, or the platform.
type PostViewer struct {
	CustomerID int64
	BranchID   int64
	Platform   bool
	Lang       string
}

// postRow is a post as read from the database.
type postRow struct {
	FeedPost
	branchID, brandID, customerID int64
	cards                         []CardRef
	held                          bool
	tagBrandID                    int64
	tagItems                      []tagItem
	createdAt                     time.Time
	// where it is (PLAZA_RADIUS_DESIGN §7): a customer's some hundred metres off
	lat, lng *float64
	area     string
	// its heat, the tier of it, how far past a city's circle it is read and
	// by whose doing (PLAZA_HEAT_DESIGN §6); far: past the circle of the
	// city it is read in
	heatNow, heatTier, reachKm int
	// heatPrev: its heat three to six hours ago
	heatPrev  int
	reachMode string
	far       bool
	// mix: in "推荐" because the reader follows who wrote it (FOLLOW_DESIGN
	// GS39), wherever it was written
	mix bool
	// nearOnly: its writer keeps it to those near (RC6)
	nearOnly bool
}

// tagItem is a product of a customer's post ("同款"): its name as it was, to search by.
type tagItem struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

const postCols = `p.id, p.author, coalesce(p.branch_id, 0), coalesce(p.brand_id, 0), coalesce(p.customer_id, 0), p.body, p.lang, p.media, p.cards,
	p.status, p.pinned_at IS NOT NULL, p.comments_on, p.publish_at, p.edited_at IS NOT NULL, p.likes, p.comments, p.template, p.held,
	coalesce(p.plaza_id, 0), p.plaza, p.topic, coalesce(p.tag_brand_id, 0), p.tag_items, p.created_at, p.lat, p.lng, p.area, p.audience,
	p.heat, p.heat_tier, p.reach_km, p.reach_mode, p.ops_src, p.heat_prev, ` + postNearOnlySQL

// postNearOnlySQL: a post (p) its writer keeps to those near: "只给附近的人
// 看" on the page it is written on (docs/PLAZA_RECO_DESIGN.md RC6, RC72).
// Such a post never leaves its city, whatever its heat and whatever the
// platform would do with it.
const postNearOnlySQL = `(p.travel = 'local_only' AND p.travel_by = 'author')`

func scanPost(row pgx.CollectableRow) (*postRow, error) {
	var p postRow
	var media, cards, items, src []byte
	if err := row.Scan(&p.ID, &p.Author.Kind, &p.branchID, &p.brandID, &p.customerID, &p.Body, &p.Lang, &media, &cards,
		&p.Status, &p.Pinned, &p.CommentsOn, &p.At, &p.Edited, &p.Likes, &p.Comments, &p.Template, &p.held,
		&p.PlazaID, &p.Plaza, &p.Topic, &p.tagBrandID, &items, &p.createdAt, &p.lat, &p.lng, &p.area, &p.Audience,
		&p.heatNow, &p.heatTier, &p.reachKm, &p.reachMode, &src, &p.heatPrev, &p.nearOnly); err != nil {
		return nil, err
	}
	if src != nil {
		p.Src = &OpsSrc{}
		_ = json.Unmarshal(src, p.Src)
	}
	p.Media = []PostMedia{}
	_ = json.Unmarshal(media, &p.Media)
	_ = json.Unmarshal(cards, &p.cards)
	_ = json.Unmarshal(items, &p.tagItems)
	for _, c := range p.cards {
		p.Coupon = p.Coupon || c.K == "coupon"
	}
	return &p, nil
}

// brandFaces reads how brands look to customers: the main brand is the
// store, with the store's logo.
func brandFaces(ctx context.Context, q Querier, ids []int64) (map[int64]PostFace, error) {
	out := map[int64]PostFace{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT br.id, CASE WHEN br.is_main THEN b.slug ELSE coalesce(nullif(br.slug, ''), b.slug) END,
			CASE WHEN br.is_main AND br.chain_brand_id IS NULL THEN b.name ELSE br.name END, CASE WHEN br.is_main AND br.chain_brand_id IS NULL THEN b.name_en ELSE br.name_en END,
			coalesce(nullif(CASE WHEN br.is_main AND br.chain_brand_id IS NULL THEN '' ELSE br.logo_url END, ''), b.logo_url), br.color
		FROM brands br JOIN branches b ON b.id = br.branch_id WHERE br.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		f := PostFace{Kind: "brand"}
		if err := rows.Scan(&id, &f.Slug, &f.Name, &f.NameEn, &f.Logo, &f.Color); err != nil {
			return nil, err
		}
		out[id] = f
	}
	return out, rows.Err()
}

// customerFaces reads how customers look in the community: their name and
// page; never their phone number.
func customerFaces(ctx context.Context, q Querier, ids []int64) (map[int64]PostFace, error) {
	out := map[int64]PostFace{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT c.id, coalesce(nullif(c.nickname, ''), '食客'), c.avatar_at IS NOT NULL, coalesce(p.handle, ''),
			CASE WHEN c.ops_at IS NULL THEN customer_lv(c.id) ELSE 0 END, c.ops_at IS NOT NULL, c.ops_label, c.ops_label_text
		FROM customers c LEFT JOIN community_profiles p ON p.customer_id = c.id WHERE c.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var ops bool
		var label, text string
		f := PostFace{Kind: "customer"}
		if err := rows.Scan(&id, &f.Name, &f.Avatar, &f.Handle, &f.Lv, &ops, &label, &text); err != nil {
			return nil, err
		}
		// an account of the platform has no level (YY13) and always its tag
		if ops {
			f.Ops = &OpsTag{Label: label, Text: opsLabelText(text)}
		}
		out[id] = f
	}
	return out, rows.Err()
}

// dressPosts fills in who wrote the posts, their cards as the reader sees
// them now, the likes, and the first comments.
func (a *App) dressPosts(ctx context.Context, v PostViewer, ps []*postRow, allComments bool) error {
	return a.dressAs(ctx, v, ps, postDress{All: allComments})
}

// dressCards fills in of the posts what a card of the plaza's columns shows
// (PlazaCard.vue), and no more: not who liked them, what was said under
// them, how many kept them or the products tagged, which the post's own page
// asks for when it is opened (docs/PLAZA_PERF_DESIGN.md PF10).
func (a *App) dressCards(ctx context.Context, v PostViewer, ps []*postRow) error {
	return a.dressAs(ctx, v, ps, postDress{Card: true})
}

// postDress is how much of the posts is filled in: All, with every comment;
// Card, what a card shows alone.
type postDress struct{ All, Card bool }

// postCardText: so much of a post's words goes with its card. The card shows
// two lines of them, or five where the words are all it has.
const postCardText = 200

// postDrawnKinds: the cards of a post its own card is drawn by; a store's
// products and coupons are not drawn there (a coupon is a mark: Coupon)
var postDrawnKinds = []string{"news", "meetup", "run", "gorder", "yp", "house"}

// cardOnly takes from a post what its card does not show.
func (p *postRow) cardOnly() {
	if r := []rune(p.Body); len(r) > postCardText {
		p.Body = strings.TrimRightFunc(string(r[:postCardText]), unicode.IsSpace) + "…"
	}
	if len(p.Media) > 0 {
		m := p.Media[0]
		p.Media = []PostMedia{{T: m.T, URL: m.URL, Poster: m.Poster, W: m.W, H: m.H, Secs: m.Secs, Way: m.Way}}
	}
	if p.Tag != nil {
		s := p.Tag.Store
		p.Tag = &PostTag{Store: CardView{K: s.K, ID: s.ID, State: s.State, Name: s.Name}, Items: []CardView{}}
	}
}

// postTalk is what readers did with the posts of a list, which a card of the
// plaza's columns does not show: how many kept each and whether the reader
// did, who liked them, the first comments and how many more are folded.
type postTalk struct {
	saves    map[int64]int
	saved    map[int64]bool
	likers   map[int64][]string
	comments map[int64][]PostComment
	folded   map[int64]int
}

func (a *App) postTalkOf(ctx context.Context, v PostViewer, ids []int64, all bool) (*postTalk, error) {
	// 收藏: how many kept each post, and whether the reader did
	t := &postTalk{saves: map[int64]int{}, saved: map[int64]bool{}, likers: map[int64][]string{}}
	if err := rowsEach(ctx, a.DB, `SELECT p.id, p.saves, $1::bigint <> 0 AND EXISTS (SELECT 1 FROM post_saves s WHERE s.post_id = p.id AND s.customer_id = $1)
		FROM posts p WHERE p.id = ANY($2) AND (p.saves > 0)`, []any{v.CustomerID, ids}, func(r pgx.Rows) error {
		var id int64
		var n int
		var mine bool
		if err := r.Scan(&id, &n, &mine); err != nil {
			return err
		}
		t.saves[id], t.saved[id] = n, mine
		return nil
	}); err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT l.post_id, coalesce(nullif(c.nickname, ''), '食客') FROM (
			SELECT post_id, customer_id, created_at, row_number() OVER (PARTITION BY post_id ORDER BY created_at) AS n
			FROM post_likes k WHERE post_id = ANY($1)
				-- a writer's list of likes does not name one blocked either way (L6)
				AND NOT EXISTS (SELECT 1 FROM posts p JOIN customer_blocks b ON (b.customer_id = p.customer_id AND b.blocked_id = k.customer_id)
					OR (b.customer_id = k.customer_id AND b.blocked_id = p.customer_id) WHERE p.id = k.post_id)) l
			JOIN customers c ON c.id = l.customer_id
		WHERE l.n <= $2 ORDER BY l.post_id, l.created_at`, ids, postLikerNames)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			rows.Close()
			return nil, err
		}
		t.likers[id] = append(t.likers[id], name)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if t.comments, err = a.postComments(ctx, v, ids, all); err != nil {
		return nil, err
	}
	t.folded = map[int64]int{}
	return t, rowsEach(ctx, a.DB, `SELECT post_id, count(*) FROM post_comments WHERE post_id = ANY($1) AND `+postFoldedSQL+` GROUP BY post_id`,
		[]any{ids}, func(r pgx.Rows) error {
			var id int64
			var n int
			if err := r.Scan(&id, &n); err != nil {
				return err
			}
			t.folded[id] = n
			return nil
		})
}

// postFoldedSQL: a comment out but folded by the store.
const postFoldedSQL = `status = 'published' AND store_folded_at IS NOT NULL`

// postUnder is the post under a page that is about something else, an entry's
// or a meetup's: its comments, how many are folded, and whether the reader
// likes it. Who wrote it, who likes it, who keeps it and whether the reader
// follows its writer are on the post's own page (SP19). sees says whether the
// page shows it at all; hidden: its writer's community is off, or one of the
// two blocked the other. nil: it does not.
func (a *App) postUnder(ctx context.Context, v PostViewer, id int64, sees func(p *postRow, hidden bool) bool) (*FeedPost, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+postCols+` FROM posts p WHERE p.id=$1`, id)
	if err != nil {
		return nil, err
	}
	p, err := pgx.CollectExactlyOneRow(rows, scanPost)
	if isNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var hidden bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM post_likes WHERE post_id=$1 AND customer_id=$2),
			(SELECT count(*) FROM post_comments WHERE post_id=$1 AND `+postFoldedSQL+`),
			EXISTS (SELECT 1 FROM community_profiles WHERE customer_id=$3 AND off_at IS NOT NULL)
				OR EXISTS (SELECT 1 FROM customer_blocks WHERE (customer_id=$2 AND blocked_id=$3) OR (customer_id=$3 AND blocked_id=$2))`,
		id, v.CustomerID, p.customerID).Scan(&p.Liked, &p.Folded, &hidden); err != nil {
		return nil, err
	}
	if !sees(p, hidden) {
		return nil, nil
	}
	said, err := a.postComments(ctx, v, []int64{id}, true)
	if err != nil {
		return nil, err
	}
	p.Shown, p.Cards, p.Likers = said[id], []CardView{}, []string{}
	if p.Shown == nil {
		p.Shown = []PostComment{}
	}
	p.Mine = v.CustomerID != 0 && p.customerID == v.CustomerID
	return &p.FeedPost, nil
}

func (a *App) dressAs(ctx context.Context, v PostViewer, ps []*postRow, how postDress) error {
	if len(ps) == 0 {
		return nil
	}
	var brands, people, ids []int64
	var refs []CardRef
	for _, p := range ps {
		if how.Card {
			p.cards = slices.DeleteFunc(slices.Clone(p.cards), func(r CardRef) bool { return !slices.Contains(postDrawnKinds, r.K) })
		}
		ids = append(ids, p.ID)
		if p.brandID != 0 {
			brands = append(brands, p.brandID)
		}
		if p.customerID != 0 {
			people = append(people, p.customerID)
		}
		refs = append(refs, p.cards...)
	}
	bf, err := brandFaces(ctx, a.DB, brands)
	if err != nil {
		return err
	}
	cf, err := customerFaces(ctx, a.DB, people)
	if err != nil {
		return err
	}
	views, err := a.cardViewsAll(ctx, CardViewer{Kind: "customer", CustomerID: v.CustomerID}, refs, v.Lang)
	if err != nil {
		return err
	}
	byRef := map[string]CardView{}
	for _, c := range views {
		byRef[fmt.Sprintf("%s:%d:%d", c.K, c.ID, c.B)] = c
	}
	liked := map[int64]bool{}
	if v.CustomerID != 0 {
		rows, err := a.DB.Query(ctx, `SELECT post_id FROM post_likes WHERE customer_id=$1 AND post_id = ANY($2)`, v.CustomerID, ids)
		if err != nil {
			return err
		}
		got, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		for _, id := range got {
			liked[id] = true
		}
	}
	// whom of the writers the reader follows: people, and stores by the
	// brand or its head office brand
	followedPeople, followedBrands := map[int64]bool{}, map[int64]bool{}
	if v.CustomerID != 0 {
		if err := rowsEach(ctx, a.DB, `SELECT target_id, false FROM customer_follows WHERE follower_id=$1 AND target_id = ANY($2)
			UNION ALL SELECT br.id, true FROM brands br WHERE br.id = ANY($3) AND `+favKept, []any{v.CustomerID, people, brands}, func(r pgx.Rows) error {
			var id int64
			var brand bool
			if err := r.Scan(&id, &brand); err != nil {
				return err
			}
			if brand {
				followedBrands[id] = true
			} else {
				followedPeople[id] = true
			}
			return nil
		}); err != nil {
			return err
		}
	}
	talk := &postTalk{}
	if !how.Card {
		if talk, err = a.postTalkOf(ctx, v, ids, how.All); err != nil {
			return err
		}
	}
	for _, p := range ps {
		switch {
		case p.brandID != 0:
			p.Author = bf[p.brandID]
		case p.customerID != 0:
			p.Author = cf[p.customerID]
		}
		p.Cards = []CardView{}
		for _, r := range p.cards {
			if c, ok := byRef[fmt.Sprintf("%s:%d:%d", r.K, r.ID, r.B)]; ok {
				p.Cards = append(p.Cards, c)
			}
		}
		p.Liked = liked[p.ID]
		p.Saves, p.Saved = talk.saves[p.ID], talk.saved[p.ID]
		p.Followed = p.customerID != 0 && followedPeople[p.customerID] || p.customerID == 0 && followedBrands[p.brandID]
		p.Likers = talk.likers[p.ID]
		if p.Likers == nil {
			p.Likers = []string{}
		}
		p.Shown = talk.comments[p.ID]
		if p.Shown == nil {
			p.Shown = []PostComment{}
		}
		p.Folded = talk.folded[p.ID]
		p.Mine = v.CustomerID != 0 && p.customerID == v.CustomerID || v.BranchID != 0 && p.branchID == v.BranchID && p.brandID != 0
		p.NearOnly = p.Mine && p.nearOnly
		// a store's post: its brand, which a customer may hide from the plaza (§8.5)
		if p.customerID == 0 {
			p.BrandID = p.brandID
		}
	}
	if err := a.dressPlaza(ctx, v, ps, how.Card); err != nil {
		return err
	}
	if how.Card {
		for _, p := range ps {
			p.cardOnly()
		}
	}
	return nil
}

// postComments reads the comments of posts in the order written: the first
// few of each, or all of them. A reader sees their own comments waiting
// ("审核中"); a store's back office sees those it folded among the rest.
func (a *App) postComments(ctx context.Context, v PostViewer, postIDs []int64, all bool) (map[int64][]PostComment, error) {
	limit := postShownComments
	if all {
		limit = 500
	}
	rows, err := a.DB.Query(ctx, `SELECT id, post_id, coalesce(parent_id, 0), coalesce(reply_to, 0), author, coalesce(customer_id, 0),
			coalesce(brand_id, 0), body, lang, status, store_folded_at IS NOT NULL, created_at, video_at
		FROM (SELECT c.*, row_number() OVER (PARTITION BY post_id ORDER BY id) AS n FROM post_comments c
			WHERE post_id = ANY($1) AND (status = 'published' OR (status IN ('checking', 'pending', 'folded') AND $2::bigint <> 0 AND customer_id = $2))
			  AND (store_folded_at IS NULL OR $3)
			  AND (customer_id IS NULL OR $5 OR NOT EXISTS (SELECT 1 FROM community_profiles cp WHERE cp.customer_id = c.customer_id AND cp.off_at IS NOT NULL))
			  AND ($2::bigint = 0 OR customer_id IS NULL OR customer_id = $2 OR NOT EXISTS (SELECT 1 FROM customer_blocks k
				WHERE (k.customer_id = $2 AND k.blocked_id = c.customer_id) OR (k.customer_id = c.customer_id AND k.blocked_id = $2)))) c
		WHERE n <= $4 ORDER BY post_id, id`, postIDs, v.CustomerID, v.BranchID != 0 || v.Platform || all, limit, v.Platform)
	if err != nil {
		return nil, err
	}
	type raw struct {
		PostComment
		replyTo, brandID int64
	}
	var list []raw
	var brands, people []int64
	for rows.Next() {
		var c raw
		if err := rows.Scan(&c.ID, &c.PostID, &c.ParentID, &c.replyTo, &c.Author.Kind, &c.CustomerID, &c.brandID, &c.Body, &c.Lang,
			&c.Status, &c.Folded, &c.At, &c.VideoAt); err != nil {
			rows.Close()
			return nil, err
		}
		if c.brandID != 0 {
			brands = append(brands, c.brandID)
		} else {
			people = append(people, c.CustomerID)
		}
		list = append(list, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// the names of those answered
	var replyIDs []int64
	for _, c := range list {
		if c.replyTo != 0 {
			replyIDs = append(replyIDs, c.replyTo)
		}
	}
	replyWho := map[int64][2]int64{} // comment → brand, customer
	if len(replyIDs) > 0 {
		rows, err := a.DB.Query(ctx, `SELECT id, coalesce(brand_id, 0), coalesce(customer_id, 0) FROM post_comments WHERE id = ANY($1)`, replyIDs)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id, b, c int64
			if err := rows.Scan(&id, &b, &c); err != nil {
				rows.Close()
				return nil, err
			}
			replyWho[id] = [2]int64{b, c}
			if b != 0 {
				brands = append(brands, b)
			} else {
				people = append(people, c)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	bf, err := brandFaces(ctx, a.DB, brands)
	if err != nil {
		return nil, err
	}
	cf, err := customerFaces(ctx, a.DB, people)
	if err != nil {
		return nil, err
	}
	out := map[int64][]PostComment{}
	for _, c := range list {
		if c.brandID != 0 {
			c.Author = bf[c.brandID]
		} else {
			c.Author = cf[c.CustomerID]
		}
		if w, ok := replyWho[c.replyTo]; ok {
			if w[0] != 0 {
				c.ReplyTo = bf[w[0]].Name
			} else {
				c.ReplyTo = cf[w[1]].Name
			}
		}
		c.Mine = v.CustomerID != 0 && c.CustomerID == v.CustomerID
		out[c.PostID] = append(out[c.PostID], c.PostComment)
	}
	return out, nil
}

// FeedPage is a page of posts.
type FeedPage struct {
	Posts []FeedPost `json:"posts"`
	More  bool       `json:"more"`
	// the brand of the store page
	Brand *PostFace `json:"brand,omitempty"`
	// Meetups: on the store page's first page, the brand's own meetups to
	// come that anyone may see, the soonest first (近期活动, docs/MEETUP_DESIGN.md §15)
	Meetups []*MeetupCard `json:"meetups,omitempty"`
	// Numbers: on the store page's first page, the line over the brand's
	// posts: 粉丝 · 动态 · 获赞 (docs/FOLLOW_DESIGN.md GS50)
	Numbers *StoreNumbers `json:"numbers,omitempty"`
}

// StoreNumbers are a brand's followers, the posts anyone may read and the
// likes those have.
type StoreNumbers struct {
	Followers int `json:"followers"`
	Posts     int `json:"posts"`
	Likes     int `json:"likes"`
}

func postsOf(ps []*postRow) []FeedPost {
	out := make([]FeedPost, len(ps))
	for i, p := range ps {
		out[i] = p.FeedPost
	}
	return out
}

// StoreFeed is a brand's posts on its store page (§6): the pinned one
// first, then the newest.
func (a *App) StoreFeed(ctx context.Context, slug string, brandID int64, v PostViewer, offset int) (*FeedPage, error) {
	if offset < 0 || offset > 5000 {
		return nil, ErrValidation("offset out of range")
	}
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return nil, err
	}
	var br *Brand
	if brandID == 0 {
		br, err = brandBySlug(ctx, a.DB, b.ID, slug)
	} else {
		br, err = loadBrand(ctx, a.DB, b.ID, brandID)
	}
	if err == ErrNotFound {
		return nil, Err(http.StatusNotFound, "BRAND_UNKNOWN", "no such brand in this store")
	}
	if err != nil {
		return nil, err
	}
	rows, err := a.DB.Query(ctx, `SELECT `+postCols+` FROM posts p WHERE p.brand_id=$1 AND p.author='brand' AND p.status='published' AND `+brandPublicSQL+`
		ORDER BY p.pinned_at DESC NULLS LAST, p.publish_at DESC, p.id DESC LIMIT $2 OFFSET $3`, br.ID, postPageSize+1, offset)
	if err != nil {
		return nil, err
	}
	ps, err := pgx.CollectRows(rows, scanPost)
	if err != nil {
		return nil, err
	}
	out := &FeedPage{}
	if len(ps) > postPageSize {
		ps, out.More = ps[:postPageSize], true
	}
	if err := a.dressPosts(ctx, v, ps, false); err != nil {
		return nil, err
	}
	out.Posts = postsOf(ps)
	faces, err := brandFaces(ctx, a.DB, []int64{br.ID})
	if err != nil {
		return nil, err
	}
	f := faces[br.ID]
	out.Brand = &f
	if offset == 0 {
		if out.Meetups, err = a.brandMeetups(ctx, br.ID, v.CustomerID); err != nil {
			return nil, err
		}
		n := StoreNumbers{}
		if err := a.DB.QueryRow(ctx, `SELECT `+storeFollowersSQL+`,
				(SELECT count(*) FROM posts p WHERE p.brand_id = br.id AND p.author='brand' AND p.status='published' AND `+brandPublicSQL+`),
				(SELECT coalesce(sum(p.likes), 0) FROM posts p WHERE p.brand_id = br.id AND p.author='brand' AND p.status='published' AND `+brandPublicSQL+`)
			FROM brands br WHERE br.id = $1`, br.ID).Scan(&n.Followers, &n.Posts, &n.Likes); err != nil {
			return nil, err
		}
		out.Numbers = &n
	}
	return out, nil
}

// StoreFeedInfo is what the store page needs to show the tab (§6.1): the tab
// shows when the brand has posts, with a dot when one is new.
type StoreFeedInfo struct {
	Count  int        `json:"count"`
	Latest *time.Time `json:"latest,omitempty"`
}

func storeFeedInfo(ctx context.Context, q Querier, brandID int64) (StoreFeedInfo, error) {
	var f StoreFeedInfo
	err := q.QueryRow(ctx, `SELECT count(*), max(publish_at) FROM posts p WHERE brand_id=$1 AND author='brand' AND status='published' AND `+brandPublicSQL,
		brandID).Scan(&f.Count, &f.Latest)
	return f, err
}

// visiblePost reads one post as the reader may see it.
func (a *App) visiblePost(ctx context.Context, v PostViewer, id int64) (*postRow, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+postCols+` FROM posts p WHERE p.id=$1`, id)
	if err != nil {
		return nil, err
	}
	ps, err := pgx.CollectRows(rows, scanPost)
	if err != nil {
		return nil, err
	}
	if len(ps) == 0 {
		return nil, errPostNotFound
	}
	p := ps[0]
	own := v.CustomerID != 0 && p.customerID == v.CustomerID || v.BranchID != 0 && p.branchID == v.BranchID
	switch {
	case v.Platform, own && p.Status != "deleted":
		return p, nil
	case p.Status != "published":
		return nil, errPostNotFound
	}
	// a meetup's post: whoever sees the meetup (docs/MEETUP_DESIGN.md §14.2)
	if ok, err := meetupPostSees(ctx, a.DB, p.ID, v.CustomerID, v.BranchID); err != nil || !ok {
		if err == nil {
			err = errPostNotFound
		}
		return nil, err
	}
	// an entry's post: while its entry is out (docs/YELLOW_PAGES_DESIGN.md HY30)
	if ok, err := ypPostSees(ctx, a.DB, p.ID, v.CustomerID); err != nil || !ok {
		if err == nil {
			err = errPostNotFound
		}
		return nil, err
	}
	// a group's own post: its groups' members alone (PROFILE_MOMENTS_DESIGN §7.8, §11.2)
	if p.Audience == "groups" {
		ok, err := groupPostSees(ctx, a.DB, p.ID, v.CustomerID)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errPostNotFound
		}
	}
	// a customer's post is not shown to one blocked either way, nor once they are switched off (§8.5, §13.1)
	if p.customerID != 0 {
		var hidden bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM community_profiles WHERE customer_id=$1 AND off_at IS NOT NULL)
			OR ($2::bigint <> 0 AND EXISTS (SELECT 1 FROM customer_blocks WHERE (customer_id=$1 AND blocked_id=$2) OR (customer_id=$2 AND blocked_id=$1)))`,
			p.customerID, v.CustomerID).Scan(&hidden); err != nil {
			return nil, err
		}
		if hidden {
			return nil, errPostNotFound
		}
	}
	return p, nil
}

// PostDetail is one post with all its comments.
func (a *App) PostDetail(ctx context.Context, v PostViewer, id int64) (*FeedPost, error) {
	return a.PostDetailIn(ctx, v, id, 0, nil)
}

// PostDetailIn is PostDetail for one who reads the plaza of a city (0:
// none), at a place when known: a post that city reads from afar because it
// is hot says so, as its card in the list did (docs/PLAZA_HEAT_DESIGN.md §7.3).
func (a *App) PostDetailIn(ctx context.Context, v PostViewer, id, plazaID int64, at *LatLng) (*FeedPost, error) {
	p, err := a.visiblePost(ctx, v, id)
	if err != nil {
		return nil, err
	}
	if err := a.dressPosts(ctx, v, []*postRow{p}, true); err != nil {
		return nil, err
	}
	if p.CommentsOn && slices.ContainsFunc(p.Media, func(m PostMedia) bool { return m.T == "video" }) {
		r, err := readVideoRules(ctx, a.DB)
		if err != nil {
			return nil, err
		}
		p.Danmaku = r.Danmaku
	}
	if plazaID != 0 {
		if err := a.markFarPost(ctx, p, plazaID, at); err != nil {
			return nil, err
		}
		if err := a.markMixPost(ctx, p, plazaID, at); err != nil {
			return nil, err
		}
	}
	return &p.FeedPost, nil
}

// StorePostList is the store's own list (§5.3).
type StorePostList struct {
	Posts []FeedPost `json:"posts"`
	More  bool       `json:"more"`
	// NewComments counts customers' comments since the store last looked
	NewComments int `json:"new_comments"`
	// Week sums up the last seven days, and the seven before (§5.3)
	Week     StorePostWeek `json:"week"`
	LastWeek StorePostWeek `json:"last_week"`
	// AIWrite: "帮我写" is there (Q20)
	AIWrite bool `json:"ai_write"`
	// Reach: where its posts show in the plaza (PLAZA_RADIUS_DESIGN §12)
	Reach *PlazaReach `json:"reach"`
	// Fans: who follows the store, and how many came since it last looked
	// (docs/FOLLOW_DESIGN.md GS63, GS75)
	Fans *StoreFansNote `json:"fans"`
}

// videoWay fills in how far the video of a post is while it is not out, for
// the store or the customer whose post it is.
func (a *App) videoWay(ctx context.Context, p *postRow) error {
	if p.Status != "preparing" && p.Status != "scheduled" && p.Status != "pending" {
		return nil
	}
	who := UploadActor{Branch: p.branchID}
	if p.customerID != 0 {
		who = UploadActor{Type: "customer", ID: p.customerID}
	}
	for i := range p.Media {
		if p.Media[i].Video == 0 {
			continue
		}
		way, err := a.Video(ctx, who, p.Media[i].Video)
		if err != nil && err != errVideoNotFound {
			return err
		}
		p.Media[i].Way = way
	}
	return nil
}

// StorePostWeek is a week of a store's posts: written, liked, commented on;
// people who saw them and the finished orders they brought, with their
// total in the store's money (§5.3).
type StorePostWeek struct {
	Posts    int   `json:"posts"`
	Likes    int   `json:"likes"`
	Comments int   `json:"comments"`
	Views    int   `json:"views"`
	Orders   int   `json:"orders"`
	Amount   int64 `json:"amount"`
	// who followed the store in those days, and who let go (GS63)
	Fans     int `json:"fans"`
	FansGone int `json:"fans_gone"`
}

// StorePosts lists a store's posts for its back office: every state, with
// what the platform did and the appeal. mine are the brands the person works
// on (nil: all), of whose followers the page speaks.
func (a *App) StorePosts(ctx context.Context, branchID, brandID int64, mine []int64, status string, offset int) (*StorePostList, error) {
	if offset < 0 || offset > 5000 {
		return nil, ErrValidation("offset out of range")
	}
	// a directory entry's post is on its own page (docs/YELLOW_PAGES_DESIGN.md HY44)
	where := `p.branch_id=$1 AND p.author='brand' AND p.status <> 'deleted' AND ($2::bigint = 0 OR p.brand_id = $2) AND p.yp_id IS NULL`
	switch status {
	case "", "all":
	case "scheduled", "published":
		where += ` AND p.status = '` + status + `'`
	case "held":
		where += ` AND p.status IN ('preparing', 'checking', 'pending', 'folded')`
	case "removed":
		where += ` AND p.status = 'removed'`
	default:
		return nil, ErrValidation("unknown status")
	}
	rows, err := a.DB.Query(ctx, `SELECT `+postCols+` FROM posts p WHERE `+where+`
		ORDER BY CASE WHEN p.status IN ('scheduled', 'preparing') THEN 0 ELSE 1 END, p.publish_at DESC, p.id DESC LIMIT $3 OFFSET $4`,
		branchID, brandID, postPageSize*2+1, offset)
	if err != nil {
		return nil, err
	}
	ps, err := pgx.CollectRows(rows, scanPost)
	if err != nil {
		return nil, err
	}
	out := &StorePostList{}
	if len(ps) > postPageSize*2 {
		ps, out.More = ps[:postPageSize*2], true
	}
	if err := a.dressPosts(ctx, PostViewer{BranchID: branchID}, ps, false); err != nil {
		return nil, err
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	// those that are a home sent to the feed: only their words are changed
	houses := map[int64]bool{}
	all := make([]int64, len(ps))
	for i, p := range ps {
		all[i] = p.ID
	}
	if err := rowsEach(ctx, a.DB, `SELECT id FROM posts WHERE id = ANY($1) AND house_id IS NOT NULL`, []any{all}, func(r pgx.Rows) error {
		var id int64
		err := r.Scan(&id)
		houses[id] = true
		return err
	}); err != nil {
		return nil, err
	}
	for _, p := range ps {
		p.BrandID, p.CardRefs, p.House = p.brandID, p.cards, houses[p.ID]
		if err := a.videoWay(ctx, p); err != nil {
			return nil, err
		}
		if p.CardRefs == nil {
			p.CardRefs = []CardRef{}
		}
		// a group's own post: the groups it went to (PROFILE_MOMENTS_DESIGN §7.4)
		if p.Audience == "groups" {
			if err := rowsEach(ctx, a.DB, `SELECT g.id, g.name FROM post_groups pg JOIN chat_groups g ON g.id = pg.group_id WHERE pg.post_id=$1 ORDER BY g.id`,
				[]any{p.ID}, func(r pgx.Rows) error {
					var x PostGroup
					if err := r.Scan(&x.ID, &x.Name); err != nil {
						return err
					}
					p.Groups = append(p.Groups, x)
					return nil
				}); err != nil {
				return nil, err
			}
		}
		if p.Status != "removed" {
			continue
		}
		var act PostAction
		err := a.DB.QueryRow(ctx, `SELECT id, kind, rule, created_at, appeal FROM moderation_actions
			WHERE branch_id=$1 AND target_kind='post' AND target_id=$2 ORDER BY id DESC LIMIT 1`, branchID, p.ID).
			Scan(&act.ID, &act.Kind, &act.Rule, &act.At, &act.Appeal)
		if err == nil {
			if act.Appeal == "" {
				until := act.At.Add(time.Duration(rules.AppealDays) * 24 * time.Hour)
				act.Until = &until
			}
			p.Action = &act
		} else if !isNoRows(err) {
			return nil, err
		}
	}
	out.Posts = postsOf(ps)
	if out.NewComments, err = a.StorePostBadge(ctx, branchID); err != nil {
		return nil, err
	}
	out.AIWrite = a.postWriteModel(rules) != ""
	if out.Reach, err = a.plazaReach(ctx, branchID); err != nil {
		return nil, err
	}
	if err := a.storePostWeek(ctx, branchID, brandID, 7, 0, &out.Week); err != nil {
		return nil, err
	}
	if err := a.storePostWeek(ctx, branchID, brandID, 14, 7, &out.LastWeek); err != nil {
		return nil, err
	}
	if out.Fans, err = a.storeFansNote(ctx, branchID, brandID, mine); err != nil {
		return nil, err
	}
	ids := make([]int64, len(out.Posts))
	for i, p := range out.Posts {
		ids[i] = p.ID
	}
	stats, err := a.postStatsOf(ctx, branchID, ids)
	if err != nil {
		return nil, err
	}
	heats, err := a.postHeats(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range out.Posts {
		out.Posts[i].Stats = stats[out.Posts[i].ID]
		out.Posts[i].Heat = heats[out.Posts[i].ID]
	}
	if err := a.storeReach(ctx, branchID, rules, ps, out.Posts); err != nil {
		return nil, err
	}
	return out, nil
}

// StorePostBadge counts the customers' comments since the store last read
// them: the dot on its menu (§16).
func (a *App) StorePostBadge(ctx context.Context, branchID int64) (int, error) {
	var n int
	err := a.DB.QueryRow(ctx, `SELECT count(*) FROM post_comments c JOIN posts p ON p.id = c.post_id
		WHERE p.branch_id=$1 AND p.author='brand' AND c.author='customer' AND c.status='published'
		  AND c.created_at > coalesce((SELECT posts_seen_at FROM branches WHERE id=$1), '-infinity')`, branchID).Scan(&n)
	return n, err
}

// SeenStoreComments notes the store has read its posts' comments: the dot goes.
func (a *App) SeenStoreComments(ctx context.Context, branchID int64) error {
	_, err := a.DB.Exec(ctx, `UPDATE branches SET posts_seen_at=now() WHERE id=$1`, branchID)
	return err
}

// StorePostComments are all the comments of one of the store's posts, the
// folded ones among them.
func (a *App) StorePostComments(ctx context.Context, branchID, postID int64) ([]PostComment, error) {
	var ok bool
	if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM posts WHERE id=$1 AND branch_id=$2 AND author='brand')`, postID, branchID).Scan(&ok); err != nil {
		return nil, err
	}
	if !ok {
		return nil, errPostNotFound
	}
	m, err := a.postComments(ctx, PostViewer{BranchID: branchID}, []int64{postID}, true)
	if err != nil {
		return nil, err
	}
	if m[postID] == nil {
		return []PostComment{}, nil
	}
	return m[postID], nil
}

// ---- likes ----

// LikePost likes a post, or takes the like back. Anyone signed in may like
// (Q2: only writing needs an order), as often as the pace allows (§12.2).
func (a *App) LikePost(ctx context.Context, customerID, postID int64, on bool) (int, error) {
	rules, err := a.communityRules(ctx)
	if err != nil {
		return 0, err
	}
	var n int
	entry := false // of the directory: its likes are its recommendations
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var status string
		var writer int64
		if err := tx.QueryRow(ctx, `SELECT status, coalesce(customer_id, 0), yp_id IS NOT NULL FROM posts WHERE id=$1 FOR UPDATE`, postID).
			Scan(&status, &writer, &entry); isNoRows(err) || status != "published" {
			if err == nil || isNoRows(err) {
				return errPostNotFound
			}
			return err
		}
		if err := groupPostGate(ctx, tx, postID, customerID, false); err != nil {
			return err
		}
		if on {
			if err := meetupPostGate(ctx, tx, postID, customerID); err != nil {
				return err
			}
		}
		if err := ypPostGate(ctx, tx, postID, customerID, on); err != nil {
			return err
		}
		// one blocked by the writer, or who blocked them, cannot like it, as
		// they cannot comment (§8.5, review 58fcf7d L6)
		if on && writer != 0 && writer != customerID {
			var blocked bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_blocks WHERE (customer_id=$1 AND blocked_id=$2) OR (customer_id=$2 AND blocked_id=$1))`,
				writer, customerID).Scan(&blocked); err != nil {
				return err
			}
			if blocked {
				return errPostNotFound
			}
		}
		if on {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('community:' || $1::bigint::text))`, customerID); err != nil {
				return err
			}
			w, err := a.writer(ctx, tx, customerID)
			if err != nil {
				return err
			}
			var day, minute int
			if err := tx.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE created_at > now() - interval '1 minute')
				FROM post_likes WHERE customer_id=$1 AND created_at > now() - interval '1 day'`, customerID).Scan(&day, &minute); err != nil {
				return err
			}
			if lvl := rules.of(w.level(rules)); day >= lvl.Likes {
				return errDailyLimit("likes", lvl.Likes)
			}
			if minute >= rules.LikesPerMinute {
				return errTooSoon(time.Minute)
			}
			tag, err := tx.Exec(ctx, `INSERT INTO post_likes (post_id, customer_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, postID, customerID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				if _, err := tx.Exec(ctx, `UPDATE posts SET likes = likes + 1 WHERE id=$1`, postID); err != nil {
					return err
				}
				// what they like, written with the like itself (PLAZA_RECO_DESIGN RC78)
				if err := a.taste(ctx, tx, customerID, postID, "like"); err != nil {
					return err
				}
			}
		} else {
			var at time.Time
			err := tx.QueryRow(ctx, `DELETE FROM post_likes WHERE post_id=$1 AND customer_id=$2 RETURNING created_at`, postID, customerID).Scan(&at)
			if err != nil && !isNoRows(err) {
				return err
			}
			if err == nil {
				if _, err := tx.Exec(ctx, `UPDATE posts SET likes = greatest(likes - 1, 0) WHERE id=$1`, postID); err != nil {
					return err
				}
				if err := a.tasteBack(ctx, tx, customerID, postID, "like", at); err != nil {
					return err
				}
			}
		}
		return tx.QueryRow(ctx, `SELECT likes FROM posts WHERE id=$1`, postID).Scan(&n)
	})
	if err == nil && entry {
		// outside, for who changes an entry holds it before its post; the like
		// is kept already, whatever becomes of the count (review 1184f67 B10-4)
		if err := ypRecount(ctx, a.DB, postID); err != nil {
			log.Printf("yellow pages: the likes of post %d: %v", postID, err)
		}
	}
	return n, err
}

// ---- comments ----

// CommentIn is a comment, or an answer to one.
type CommentIn struct {
	Body    string `json:"body"`
	ReplyTo int64  `json:"reply_to"`
	// Anyway: the writer saw the reminder (§8.4) and sends it as it is
	Anyway bool   `json:"anyway"`
	Lang   string `json:"lang"`
	// VideoAt: the second of the post's video the writer was at; -1: not to
	// fly over it
	VideoAt *int `json:"video_at"`
}

// videoSecond is the second a comment is kept with: of a post with a video,
// before its end, and not for an answer (DK16). Anything else is as if it had
// not been said: the comment itself is what matters.
func (in *CommentIn) videoSecond(media []byte) *int {
	if in.VideoAt == nil || in.ReplyTo != 0 {
		return nil
	}
	var list []PostMedia
	_ = json.Unmarshal(media, &list)
	for _, m := range list {
		if m.T == "video" && *in.VideoAt >= -1 && *in.VideoAt < m.Secs {
			return in.VideoAt
		}
	}
	return nil
}

// otherVideo: a post has another video than it had, or none any more. The
// seconds its comments were written at are of the one gone (DK16).
func otherVideo(ctx context.Context, tx pgx.Tx, postID int64, kept []byte, media []PostMedia) error {
	of := func(list []PostMedia) string {
		for _, m := range list {
			if m.T == "video" && m.Video != 0 {
				return strconv.FormatInt(m.Video, 10)
			} else if m.T == "video" {
				return m.URL
			}
		}
		return ""
	}
	var was []PostMedia
	_ = json.Unmarshal(kept, &was)
	if of(was) == "" || of(was) == of(media) {
		return nil
	}
	_, err := tx.Exec(ctx, `UPDATE post_comments SET video_at=NULL WHERE post_id=$1 AND video_at >= 0`, postID)
	return err
}

func (in *CommentIn) clean() error {
	in.Body = strings.TrimSpace(in.Body)
	if in.Body == "" {
		return ErrValidation("write something")
	}
	if utf8.RuneCountInString(in.Body) > commentBodyMax {
		return ErrValidation(fmt.Sprintf("a comment is at most %d characters", commentBodyMax))
	}
	if !IsLang(in.Lang) {
		in.Lang = ""
	}
	return nil
}

// commentChars counts the letters and digits of a comment, up to a hundred:
// one of fewer than five, or of emoji and marks only, is worth less to the
// post's heat (docs/PLAZA_RECO_DESIGN.md §7.1).
func commentChars(body string) int {
	n := 0
	for _, r := range body {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if n++; n >= 100 {
				break
			}
		}
	}
	return n
}

// replyPlace finds where an answer goes: under the comment at the top of
// its thread (one level only), naming the one answered.
func replyPlace(ctx context.Context, tx pgx.Tx, postID, replyTo int64) (parent, to *int64, who *int64, err error) {
	if replyTo == 0 {
		return nil, nil, nil, nil
	}
	var p, c *int64
	var status string
	err = tx.QueryRow(ctx, `SELECT parent_id, customer_id, status FROM post_comments WHERE id=$1 AND post_id=$2`, replyTo, postID).Scan(&p, &c, &status)
	if isNoRows(err) || status != "published" {
		if err == nil || isNoRows(err) {
			return nil, nil, nil, Err(http.StatusNotFound, "COMMENT_NOT_FOUND", "no such comment")
		}
	}
	if err != nil {
		return nil, nil, nil, err
	}
	if p == nil {
		p = &replyTo
	}
	return p, &replyTo, c, nil
}

// blockedEither says whether one of two customers blocked the other.
func blockedEither(ctx context.Context, q Querier, a, b int64) (bool, error) {
	var blocked bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_blocks WHERE (customer_id=$1 AND blocked_id=$2) OR (customer_id=$2 AND blocked_id=$1))`,
		a, b).Scan(&blocked)
	return blocked, err
}

// SavedComment is a comment just written: Status says whether it is out or waiting.
type SavedComment struct {
	ID     int64  `json:"id"`
	Status string `json:"status"`
}

// AddComment writes a customer's comment (§6.2, §8.5). It must pass the
// gate (§8.1) and the pace (§12), the contact patterns and the word list;
// then it goes out, waits for the model, or waits for the platform.
func (a *App) AddComment(ctx context.Context, customerID, postID int64, in CommentIn) (*SavedComment, error) {
	if err := in.clean(); err != nil {
		return nil, err
	}
	chk, err := a.checkText(ctx, in.Body, false)
	if err != nil {
		return nil, err
	}
	out := &SavedComment{}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var status, author string
		var commentsOn bool
		var media []byte
		var postBranch, postCustomer, postPlazaID int64
		err := tx.QueryRow(ctx, `SELECT status, author, comments_on, media, coalesce(branch_id, 0), coalesce(customer_id, 0), coalesce(plaza_id, 0)
			FROM posts WHERE id=$1 FOR UPDATE`, postID).Scan(&status, &author, &commentsOn, &media, &postBranch, &postCustomer, &postPlazaID)
		if isNoRows(err) || err == nil && status != "published" {
			return errPostNotFound
		}
		if err != nil {
			return err
		}
		if !commentsOn {
			return Err(http.StatusConflict, "COMMENTS_OFF", "comments are switched off for this post")
		}
		if err := groupPostGate(ctx, tx, postID, customerID, true); err != nil {
			return err
		}
		if err := meetupPostGate(ctx, tx, postID, customerID); err != nil {
			return err
		}
		if err := ypPostGate(ctx, tx, postID, customerID, false); err != nil {
			return err
		}
		// one blocked by the writer, or who blocked them, sees nothing to comment on (§8.5)
		if postCustomer != 0 && postCustomer != customerID {
			var blocked bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_blocks WHERE (customer_id=$1 AND blocked_id=$2) OR (customer_id=$2 AND blocked_id=$1))`,
				postCustomer, customerID).Scan(&blocked); err != nil {
				return err
			}
			if blocked {
				return errPostNotFound
			}
		}
		w, rules, err := a.mayWrite(ctx, tx, customerID, "comment", postID)
		if err != nil {
			return err
		}
		// an account of the platform: whom it may answer and how often
		// (docs/OPS_API_DESIGN.md YY27–YY30), under the post's lock
		if w.ops {
			if err := opsCommentRoom(ctx, tx, customerID, postID, postCustomer, in.ReplyTo); err != nil {
				return err
			}
		}
		place, err := postPlaza(ctx, tx, author, postPlazaID, postBranch)
		if err != nil {
			return err
		}
		// a customer's post in a city customers do not see (turned off, not
		// open yet) takes no comments, as it takes no posts; a store's is
		// on its own page too
		if author == "customer" && place != nil && !place.shown(rules) {
			return errPlazaClosedOut
		}
		pc, err := a.checkPlace(ctx, tx, rules, w, customerID, place, "comment", author == "customer")
		if err != nil {
			return err
		}
		// the checks of the words come after the gate: whoever cannot write learns that first
		switch {
		case chk.Contact != "":
			return errContact(chk.Contact)
		case chk.Block:
			return errBlocked(chk.BlockRule)
		case chk.Rude && !in.Anyway:
			return errKindness
		}
		parent, to, who, err := replyPlace(ctx, tx, postID, in.ReplyTo)
		if err != nil {
			return err
		}
		// nor a reply to someone who blocked them, or whom they blocked: the
		// one replied to would be told of it (review 5b80f72 B24-11)
		if who != nil && *who != customerID {
			blocked, err := blockedEither(ctx, tx, customerID, *who)
			if err != nil {
				return err
			}
			if blocked {
				return Err(http.StatusNotFound, "COMMENT_NOT_FOUND", "no such comment")
			}
		}
		key := sameKey(in.Body, commentSameLeast)
		seen, err := seenBefore(ctx, tx, key, 0)
		if err != nil {
			return err
		}
		dupe := key != "" && seen >= rules.SameCount-1
		held := chk.Held || chk.Rude || w.level(rules) == "limited" || pc.held || dupe || w.heldNoOrder(rules)
		status = "published"
		switch {
		case held:
			status = "pending"
		case a.aiReviewOn(rules):
			status = "checking"
		}
		if err := tx.QueryRow(ctx, `INSERT INTO post_comments (post_id, parent_id, reply_to, author, customer_id, body, lang, status, held, same_key, chars, video_at)
			VALUES ($1,$2,$3,'customer',$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`, postID, parent, to, customerID, in.Body, in.Lang, status, held, key,
			commentChars(in.Body), in.videoSecond(media)).Scan(&out.ID); err != nil {
			return err
		}
		out.Status = status
		if held {
			src := "prereview"
			switch {
			case chk.Held || chk.Rude:
				src = "words"
			case dupe:
				src = "dupe"
			case pc.held:
				src = "strict"
			}
			if _, err := openCase(ctx, tx, caseIn{Kind: "comment", ID: out.ID, CustomerID: customerID, Source: src, Priority: 2, Words: chk.Hits}); err != nil {
				return err
			}
			if a.aiReviewOn(rules) {
				return enqueue(ctx, tx, "community_review", communityReviewJob{Kind: "comment", ID: out.ID})
			}
			return nil
		}
		if status == "checking" {
			return enqueue(ctx, tx, "community_review", communityReviewJob{Kind: "comment", ID: out.ID})
		}
		return a.commentOut(ctx, tx, rules, out.ID, true)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// commentOut is a comment going out straight away: counted, told to whom
// it answers, and one in ten looked at afterwards (§11.1).
func (a *App) commentOut(ctx context.Context, tx pgx.Tx, rules CommunityRules, id int64, sample bool) error {
	t, err := a.loadTarget(ctx, tx, "comment", id, false)
	if err != nil {
		return err
	}
	if err := recountComments(ctx, tx, t.PostID); err != nil {
		return err
	}
	if sample && sampled(rules) {
		if _, err := openCase(ctx, tx, caseIn{Kind: "comment", ID: id, CustomerID: t.CustomerID, BranchID: t.BranchID, Source: "sample", Priority: 3}); err != nil {
			return err
		}
	}
	return a.commentNotices(ctx, tx, id)
}

// commentNotices tells a customer someone answered them, or wrote under
// their post: one message a post an hour, however many (§16). A store sees
// its new comments by the dot on its menu instead.
func (a *App) commentNotices(ctx context.Context, tx pgx.Tx, id int64) error {
	// once a comment: one put back after an appeal or a keep was told of
	// when it first came out (review 5b80f72 B24-20)
	if tag, err := tx.Exec(ctx, `UPDATE post_comments SET noticed_at=now() WHERE id=$1 AND noticed_at IS NULL`, id); err != nil || tag.RowsAffected() == 0 {
		return err
	}
	var postID int64
	var writer, replyTo, postAuthor int64
	var brandID int64
	if err := tx.QueryRow(ctx, `SELECT c.post_id, coalesce(c.customer_id, 0), coalesce(c.brand_id, 0),
			coalesce((SELECT r.customer_id FROM post_comments r WHERE r.id = c.reply_to AND r.status = 'published'), 0),
			coalesce(p.customer_id, 0)
		FROM post_comments c JOIN posts p ON p.id = c.post_id WHERE c.id=$1`, id).Scan(&postID, &writer, &brandID, &replyTo, &postAuthor); err != nil {
		return err
	}
	// a comment that is out says what its writer likes (PLAZA_RECO_DESIGN RC42): once, as it is told once
	if brandID == 0 && writer != 0 {
		if err := a.taste(ctx, tx, writer, postID, "comment"); err != nil {
			return err
		}
	}
	var name string
	if brandID != 0 {
		f, err := brandFaces(ctx, tx, []int64{brandID})
		if err != nil {
			return err
		}
		name = f[brandID].Name
	} else {
		f, err := customerFaces(ctx, tx, []int64{writer})
		if err != nil {
			return err
		}
		// "平台运营 · 河马吃喝 评论了你的动态" where its label shows everywhere
		// (docs/OPS_API_DESIGN.md YY31)
		name = f[writer].shownName()
	}
	link := fmt.Sprintf("/p/%d", postID)
	send := func(to int64, key, zh, en string) error {
		if to == 0 || to == writer {
			return nil
		}
		// nobody is told of one they blocked, or who blocked them
		if writer != 0 && brandID == 0 {
			if blocked, err := blockedEither(ctx, tx, writer, to); err != nil || blocked {
				return err
			}
		}
		// one message a post an hour: a later one says "and others"
		tag, err := tx.Exec(ctx, `UPDATE customer_messages SET msg_args = msg_args || '{"more":"1"}', created_at = now()
			WHERE customer_id=$1 AND kind='community' AND msg_key=$2 AND link=$3 AND read_at IS NULL AND created_at > now() - interval '1 hour'`,
			to, key, link)
		if err != nil || tag.RowsAffected() > 0 {
			return err
		}
		return tell(ctx, tx, to, Message{Kind: "community", Title: fmt.Sprintf(zh, name), TitleEn: fmt.Sprintf(en, name), Link: link,
			Key: key, Args: map[string]string{"name": name}})
	}
	if err := send(replyTo, "community.reply", "%s 回复了你", "%s answered you"); err != nil {
		return err
	}
	if postAuthor != replyTo {
		return send(postAuthor, "community.comment", "%s 评论了你的动态", "%s commented on your post")
	}
	return nil
}

// DeleteMyComment takes down a customer's own comment (§8.4: at any time).
func (a *App) DeleteMyComment(ctx context.Context, customerID, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		t, err := a.loadTarget(ctx, tx, "comment", id, true)
		if err == ErrNotFound || err == nil && (t.CustomerID != customerID || t.Status == "deleted" || t.Status == "removed") {
			return Err(http.StatusNotFound, "COMMENT_NOT_FOUND", "no such comment")
		}
		if err != nil {
			return err
		}
		if err := setTargetStatus(ctx, tx, t, "deleted"); err != nil {
			return err
		}
		// nothing left to decide about it
		return a.contentGone(ctx, tx, "comment", id, "作者已删除")
	})
}

// ---- the store's side of the comments ----

// StoreComment answers under one of the store's posts, as the brand (§5.3),
// and under a meetup's post held at the store, as the brand it is at
// (docs/MEETUP_DESIGN.md HZ49: "已为大家留好 8 人桌"). What a store writes
// goes out straight away and is read afterwards, as its posts are.
func (a *App) StoreComment(ctx context.Context, branchID, userID, postID int64, in CommentIn) (*SavedComment, error) {
	in.Anyway = true
	if err := in.clean(); err != nil {
		return nil, err
	}
	chk, err := a.checkText(ctx, in.Body, true)
	if err != nil {
		return nil, err
	}
	if chk.Contact != "" {
		return nil, errContact(chk.Contact)
	}
	if chk.Block {
		return nil, errBlocked(chk.BlockRule)
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	out := &SavedComment{Status: "published"}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		var brandID int64
		var status string
		err := tx.QueryRow(ctx, `SELECT CASE WHEN p.author = 'brand' THEN p.brand_id ELSE m.at_brand_id END, p.status
			FROM posts p LEFT JOIN meetups m ON m.id = p.meetup_id
			WHERE p.id=$1 AND ((p.branch_id=$2 AND p.author='brand') OR (m.at_branch_id=$2 AND m.at_brand_id IS NOT NULL))
			FOR UPDATE OF p`, postID, branchID).Scan(&brandID, &status)
		if isNoRows(err) || err == nil && status == "deleted" || err == nil && status == "removed" {
			return errPostNotFound
		}
		if err != nil {
			return err
		}
		var minute int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM post_comments WHERE brand_id=$1 AND created_at > now() - interval '1 minute'`, brandID).
			Scan(&minute); err != nil {
			return err
		}
		if minute >= rules.BrandRepliesMinute {
			return errTooSoon(time.Minute)
		}
		parent, to, _, err := replyPlace(ctx, tx, postID, in.ReplyTo)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO post_comments (post_id, parent_id, reply_to, author, brand_id, by_user_id, body, lang, status, chars)
			VALUES ($1,$2,$3,'brand',$4,nullif($5,0),$6,$7,'published',$8) RETURNING id`, postID, parent, to, brandID, userID, in.Body, in.Lang,
			commentChars(in.Body)).
			Scan(&out.ID); err != nil {
			return err
		}
		if chk.Held || chk.Rude {
			if _, err := openCase(ctx, tx, caseIn{Kind: "comment", ID: out.ID, BranchID: branchID, Source: "words", Priority: 2, Words: chk.Hits}); err != nil {
				return err
			}
		}
		if a.aiReviewOn(rules) {
			if err := enqueue(ctx, tx, "community_review", communityReviewJob{Kind: "comment", ID: out.ID}); err != nil {
				return err
			}
			return a.commentOut(ctx, tx, rules, out.ID, false)
		}
		return a.commentOut(ctx, tx, rules, out.ID, true)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// FoldComment folds a customer's comment under the store's post, or opens
// it again (Q8): customers see "有 1 条评论被商家折叠 · 查看". A store cannot
// delete a customer's comment; it may report it.
func (a *App) FoldComment(ctx context.Context, branchID, id int64, on bool) error {
	tag, err := a.DB.Exec(ctx, `UPDATE post_comments c SET store_folded_at = CASE WHEN $3 THEN coalesce(c.store_folded_at, now()) END
		FROM posts p WHERE c.id=$1 AND p.id = c.post_id AND p.branch_id=$2 AND p.author='brand' AND c.author='customer'
		AND c.status NOT IN ('deleted', 'removed')`, id, branchID, on)
	if err == nil && tag.RowsAffected() == 0 {
		return Err(http.StatusNotFound, "COMMENT_NOT_FOUND", "no such comment")
	}
	return err
}

// DeleteStoreComment takes down one of the store's own answers, or a
// comment an account of the platform wrote under the store's post: the
// writer of a post may (docs/OPS_API_DESIGN.md YY32), a customer's it folds.
func (a *App) DeleteStoreComment(ctx context.Context, branchID, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		t, err := a.loadTarget(ctx, tx, "comment", id, true)
		if err == nil && t.Author == "customer" && t.Status != "deleted" && t.Status != "removed" {
			var ours bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM posts p JOIN customers c ON c.id = $3 WHERE p.id=$1 AND p.author='brand'
				AND p.branch_id=$2 AND c.ops_at IS NOT NULL)`, t.PostID, branchID, t.CustomerID).Scan(&ours); err != nil {
				return err
			}
			if ours {
				if err := setTargetStatus(ctx, tx, t, "deleted"); err != nil {
					return err
				}
				return a.contentGone(ctx, tx, "comment", id, "动态作者已删除")
			}
		}
		if err == ErrNotFound || err == nil && (t.Author != "brand" || t.BranchID != branchID || t.Status == "deleted" || t.Status == "removed") {
			return Err(http.StatusNotFound, "COMMENT_NOT_FOUND", "no such comment")
		}
		if err != nil {
			return err
		}
		if err := setTargetStatus(ctx, tx, t, "deleted"); err != nil {
			return err
		}
		// its case closed, as the store's posts' (review 5b80f72 B24-19)
		return a.contentGone(ctx, tx, "comment", id, "作者已删除")
	})
}

// ---- reading in one's own language ----

// TranslatePost puts a post, or one of its comments, into the reader's
// language (§5.2: written in one language, read in any), kept for the next reader.
func (a *App) TranslatePost(ctx context.Context, v PostViewer, kind string, id int64) (string, error) {
	if !IsLang(v.Lang) {
		return "", ErrValidation("unknown language")
	}
	table := map[string]string{"post": "posts", "comment": "post_comments"}[kind]
	if table == "" {
		return "", ErrValidation("unknown kind")
	}
	postID := id
	if kind == "comment" {
		if err := a.DB.QueryRow(ctx, `SELECT post_id FROM post_comments WHERE id=$1 AND status='published'`, id).Scan(&postID); isNoRows(err) {
			return "", Err(http.StatusNotFound, "COMMENT_NOT_FOUND", "no such comment")
		} else if err != nil {
			return "", err
		}
	}
	p, err := a.visiblePost(ctx, v, postID)
	if err != nil {
		return "", err
	}
	var body, lang, done string
	if err := a.DB.QueryRow(ctx, `SELECT body, lang, coalesce(tr->>$2, '') FROM `+table+` WHERE id=$1`, id, v.Lang).Scan(&body, &lang, &done); err != nil {
		return "", err
	}
	if done != "" {
		return done, nil
	}
	out, err := a.translateText(withAIUse(ctx, AIUse{Feature: "translate_post", BranchID: p.branchID, BrandID: p.brandID, ActorKind: "system",
		RefKind: "post", RefID: postID, Detail: lang + "→" + v.Lang}), lang, v.Lang, body)
	if err != nil || out == "" {
		return out, err
	}
	_, err = a.DB.Exec(ctx, `UPDATE `+table+` SET tr = tr || jsonb_build_object($2::text, $3::text) WHERE id=$1`, id, v.Lang, out)
	return out, err
}

// CommunityAvatar is a customer's picture by their page's number.
func (a *App) CommunityAvatar(ctx context.Context, handle string) (File, error) {
	var id int64
	if err := a.DB.QueryRow(ctx, `SELECT customer_id FROM community_profiles WHERE handle=$1`, handle).Scan(&id); isNoRows(err) {
		return File{}, ErrNotFound
	} else if err != nil {
		return File{}, err
	}
	return a.Avatar(ctx, id)
}
