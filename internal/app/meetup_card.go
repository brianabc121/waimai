package app

// Who sees a meetup, its card (HZ28, HZ31, HZ33), its page, the plaza's
// channel "活动" (HZ25–HZ27) and "我的活动" (HZ30).

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

var meetupCodeRe = regexp.MustCompile(`^[A-Z0-9]{8}$`)

func meetupCodeOK(s string) bool { return meetupCodeRe.MatchString(s) }

// meetupOutSQL: a meetup's post (p), and a 晒一晒 of one (HZ37), is seen
// outside its meetup's page only while it is in the plaza's feed (HZ13): not
// on its writer's page, nor given to search engines, when it is not. An
// entry's post of the directory likewise (docs/YELLOW_PAGES_DESIGN.md HY30),
// and only while the entry is out: one paused or folded leaves the feed.
// A home's only while the home is out (houseOutSQL, docs/HOMES_DESIGN.md FY29).
const meetupOutSQL = `(p.meetup_id IS NULL AND p.shot_of IS NULL AND p.yp_id IS NULL OR p.plaza = 'in' AND ` + ypPostOutSQL + `) AND ` + houseOutSQL

// ypPostOutSQL: a post (p) is no entry's of the directory, or its entry is
// out, the directory not off in its country (HY62). As houseOutSQL.
const ypPostOutSQL = `(p.yp_id IS NULL OR yp_post_out(p.yp_id))`

// brandPublicSQL: a brand's post (p) is on the brand's own pages: its feed
// and how many it counts, its card, its page for search engines, its groups'
// home and the page to join one. One of a meetup only while the meetup is
// for everybody: whose words those pages show, with its link in the card, is
// not for "those with the link" or "our groups" alone (HZ12; review d70f746
// B38…-3). Never one of a directory entry: that is on the entry's own page
// (docs/YELLOW_PAGES_DESIGN.md HY44).
const brandPublicSQL = `(` + postPublicSQL + ` AND p.yp_id IS NULL AND (p.meetup_id IS NULL OR EXISTS (SELECT 1 FROM meetups bm WHERE bm.id = p.meetup_id AND bm.audience = 'public')) AND ` + houseOutSQL + `)`

// meetupSendableSQL: a meetup's card goes in a message while it is to come
// and its post is out; one only for those with its link, with its link now
// ($2, HZ32). Who may open it is the card's own business (HZ33).
const meetupSendableSQL = `SELECT EXISTS (SELECT 1 FROM meetups m JOIN posts p ON p.id = m.post_id
	WHERE m.id = $1 AND m.status IN ('open', 'on') AND m.ends_at > now() AND p.status = 'published'
		AND (m.audience <> 'link' OR m.code = $2))`

// notMeetupPost refuses to change or take down a meetup's post as a post:
// it goes with its meetup (changed or called off there).
func notMeetupPost(ctx context.Context, q Querier, postID int64) error {
	var is bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM posts WHERE id=$1 AND meetup_id IS NOT NULL)`, postID).Scan(&is); err != nil {
		return err
	}
	if is {
		return Err(http.StatusConflict, "MEETUP_POST", "a meetup's post changes with its meetup; change or call off the meetup")
	}
	return nil
}

// meetupSeen is what the one looking is to a meetup.
type meetupSeen struct {
	ok       bool
	host     bool
	role     string // their meetup_people status, "" none
	plus     int
	hidden   bool
	movedOK  *bool
	platform bool
	store    bool // the store it is at (HZ49)
	// the day and after (HZ34, HZ35): their own code, here, marked 没来
	pass        string
	arrivedAt   *time.Time
	noshowAt    *time.Time
	noshowState string
	noshowNote  string
}

// in: they signed up, wait, were let in or wait for the host
func (s *meetupSeen) in() bool {
	return slices.Contains([]string{"going", "pending", "wait"}, s.role)
}

// seesMeetup says who sees a meetup (HZ12, HZ57, §13): its host always;
// while the platform looks at it, only the host; folded or taken down,
// those in it; else by who it is for, the link's code (link) or its groups'
// members (groups), and not one blocked by its host or blocking them.
func seesMeetup(ctx context.Context, q Querier, m *meetupRow, v CardViewer, code string) (*meetupSeen, error) {
	s := &meetupSeen{}
	switch v.Kind {
	case "platform":
		s.ok, s.platform = true, true
		return s, nil
	case "store":
		s.store = v.BranchID != 0 && m.AtBranchID == v.BranchID
		s.host = v.BranchID != 0 && m.HostKind == "brand" && m.BranchID == v.BranchID
		// one held at the store: as customers see it, out or folded, not
		// while the platform looks at it nor once it is taken down
		out := m.PostStatus == "published" || m.PostStatus == "folded"
		s.ok = s.host || s.store && out || m.PostStatus == "published" && m.Audience == "public" && m.Status != "removed"
		return s, nil
	}
	if v.CustomerID != 0 {
		if m.HostKind == "customer" && m.CustomerID == v.CustomerID {
			s.ok, s.host = true, true
			return s, nil
		}
		err := q.QueryRow(ctx, `SELECT status, plus, hidden, moved_ok, coalesce(pass, ''), arrived_at, noshow_at, noshow_state, noshow_note
			FROM meetup_people WHERE meetup_id=$1 AND customer_id=$2`, m.ID, v.CustomerID).
			Scan(&s.role, &s.plus, &s.hidden, &s.movedOK, &s.pass, &s.arrivedAt, &s.noshowAt, &s.noshowState, &s.noshowNote)
		if err != nil && !isNoRows(err) {
			return nil, err
		}
	}
	// those who took part in it see it to the end, whatever happens to it
	been := s.role != "" && s.role != "interested"
	switch {
	case m.PostStatus == "pending" || m.PostStatus == "checking":
		return s, nil
	case m.Status == "removed" || m.PostStatus == "removed" || m.PostStatus == "deleted" || m.PostStatus == "folded":
		s.ok = been || s.role == "interested" && m.PostStatus == "folded"
		return s, nil
	case m.PostStatus != "published":
		return s, nil
	}
	if been {
		s.ok = true
		return s, nil
	}
	if m.HostKind == "customer" {
		// its host's community switched off: gone for whoever looks, signed
		// in or not; or one of the two blocked the other
		var hidden bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM community_profiles WHERE customer_id=$1 AND off_at IS NOT NULL)
			OR EXISTS (SELECT 1 FROM customer_blocks WHERE (customer_id=$1 AND blocked_id=$2) OR (customer_id=$2 AND blocked_id=$1))`,
			m.CustomerID, v.CustomerID).Scan(&hidden); err != nil {
			return nil, err
		}
		if hidden {
			return s, nil
		}
	}
	switch m.Audience {
	case "public":
		s.ok = true
	case "link":
		s.ok = code == m.Code || s.role == "interested"
	case "groups":
		if v.CustomerID != 0 {
			if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM meetup_groups mg JOIN chat_group_members cm ON cm.group_id = mg.group_id
				JOIN chat_groups g ON g.id = mg.group_id
				WHERE mg.meetup_id=$1 AND cm.customer_id=$2 AND cm.left_at IS NULL AND g.status='active')`, m.ID, v.CustomerID).Scan(&s.ok); err != nil {
				return nil, err
			}
		}
	}
	return s, nil
}

// meetupPostSees: a meetup's post (its talk), and a 晒一晒 of it, is seen by
// whoever sees the meetup; any other post is not this file's business.
func meetupPostSees(ctx context.Context, q Querier, postID, customerID, branchID int64) (bool, error) {
	var id int64
	var code string
	err := q.QueryRow(ctx, `SELECT m.id, m.code FROM posts p JOIN meetups m ON m.id = coalesce(p.meetup_id, p.shot_of) WHERE p.id=$1`, postID).Scan(&id, &code)
	if isNoRows(err) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	m, err := loadMeetup(ctx, q, id, false)
	if err != nil {
		return false, err
	}
	v := CardViewer{Kind: "customer", CustomerID: customerID}
	if branchID != 0 {
		v = CardViewer{Kind: "store", BranchID: branchID}
	}
	// a link's meetup: its talk is for those in it (and its host); the page
	// gives it to whoever has the link
	if m.Audience == "link" {
		code = ""
	}
	s, err := seesMeetup(ctx, q, m, v, code)
	if err != nil {
		return false, err
	}
	return s.ok, nil
}

// meetupPostGate lets a meetup's post be liked and commented on by whoever
// may read it (HZ12): one sent to groups or by a link only was closed to
// others' eyes, not to their likes and words (review bea0966 B38…-5).
func meetupPostGate(ctx context.Context, q Querier, postID, customerID int64) error {
	if ok, err := meetupPostSees(ctx, q, postID, customerID, 0); err != nil {
		return err
	} else if !ok {
		return errPostNotFound
	}
	return nil
}

// MeetupCard is a meetup on a card: in the channel's list (HZ28), on its
// post and in a chat (HZ31, HZ33). Read as it is now.
type MeetupCard struct {
	ID        int64     `json:"id"`
	Code      string    `json:"code"`
	Title     string    `json:"title"`
	Cover     string    `json:"cover,omitempty"`
	Category  string    `json:"category"`
	StartsAt  time.Time `json:"starts_at"`
	EndsAt    time.Time `json:"ends_at"`
	TZ        string    `json:"tz"`
	PlaceKind string    `json:"place_kind"`
	PlaceName string    `json:"place_name"`
	Area      string    `json:"area"`
	// DistanceKm from the one looking (or the city's middle)
	DistanceKm *float64 `json:"distance_km,omitempty"`
	// Pin: where the channel's map shows it (HZ29); a private place only
	// as an area round a point some hundred metres off
	Pin        *MeetupPin `json:"pin,omitempty"`
	FeeKind    string     `json:"fee_kind"`
	FeeText    string     `json:"fee_text,omitempty"`
	MinPeople  *int       `json:"min_people,omitempty"`
	MaxPeople  int        `json:"max_people"`
	Going      int        `json:"going"`
	Interested int        `json:"interested"`
	Waiting    int        `json:"waiting"`
	// Phase: review, signing, full, closed, started, done, cancelled,
	// removed, folded; On: enough came (成行)
	Phase    string    `json:"phase"`
	On       bool      `json:"on"`
	ClosesAt time.Time `json:"closes_at"`
	Approve  bool      `json:"approve"`
	Audience string    `json:"audience"`
	// the faces of some who go, when its list is shown (HZ17)
	Faces    []PostFace `json:"faces"`
	HostKind string     `json:"host_kind"`
	Host     PostFace   `json:"host"`
	// HostHeld: how many meetups its host held to their end (HZ28, HZ60)
	HostHeld int `json:"host_held"`
	// Mine: host, or the one looking's status in it
	Mine string `json:"mine,omitempty"`
	// once over (HZ31): how many went (those who checked in, when any did),
	// and its 晒一晒
	Went      int `json:"went,omitempty"`
	ShotCount int `json:"shot_count,omitempty"`
	// Class: a store's class whose seats are its sign-ups (HZ51): the
	// price, the seats left
	Class *MeetupClass `json:"class,omitempty"`
}

func (m *meetupRow) phase() string {
	now := time.Now()
	switch {
	case m.Status == "removed" || m.PostStatus == "removed":
		return "removed"
	case m.Status == "cancelled":
		return "cancelled"
	case m.Status == "done" || !m.EndsAt.After(now):
		return "done"
	case !m.StartsAt.After(now):
		return "started"
	case m.PostStatus == "pending" || m.PostStatus == "checking":
		return "review"
	case m.PostStatus == "folded":
		return "folded"
	case !m.ClosesAt.After(now):
		return "closed"
	case m.Going >= m.MaxPeople:
		return "full"
	}
	return "signing"
}

func (m *meetupRow) card() *MeetupCard {
	c := &MeetupCard{ID: m.ID, Code: m.Code, Title: m.Title, Category: m.Category, StartsAt: m.StartsAt, EndsAt: m.EndsAt, TZ: m.TZ,
		PlaceKind: m.PlaceKind, PlaceName: m.PlaceName, Area: m.Area, FeeKind: m.FeeKind, FeeText: m.FeeText, MinPeople: m.MinPeople,
		MaxPeople: m.MaxPeople, Going: m.Going, Interested: m.Interested, Phase: m.phase(), On: m.Status == "on" || m.Status == "done",
		ClosesAt: m.ClosesAt, Approve: m.Approve, Audience: m.Audience, Faces: []PostFace{}, HostKind: m.HostKind}
	if len(m.Photos) > 0 {
		c.Cover = m.Photos[0].URL
	}
	if m.PlaceKind == "private" {
		c.PlaceName = ""
	}
	return c
}

// meetupFaceMax: faces on a card
const meetupFaceMax = 5

// dressMeetupCards fills in who hosts them, how many wait, some faces and the
// one looking's own part.
func dressMeetupCards(ctx context.Context, q Querier, rows []*meetupRow, cards []*MeetupCard, viewer int64) error {
	return dressMeetupsHeld(ctx, q, rows, cards, viewer, nil)
}

// dressMeetupsHeld is dressMeetupCards for one that knows how many meetups
// their hosts held; nil: asked here.
func dressMeetupsHeld(ctx context.Context, q Querier, rows []*meetupRow, cards []*MeetupCard, viewer int64, held map[int64]int) error {
	if len(rows) == 0 {
		return nil
	}
	ids := make([]int64, len(rows))
	hosts := []int64{}
	for i, m := range rows {
		ids[i] = m.ID
		if m.HostKind == "customer" {
			hosts = append(hosts, m.CustomerID)
		}
	}
	byID := map[int64]*MeetupCard{}
	for i, c := range cards {
		byID[rows[i].ID] = c
		if rows[i].HostKind == "customer" && rows[i].CustomerID == viewer && viewer != 0 {
			c.Mine = "host"
		}
	}
	// waiting, faces (shown lists only, those not hiding), the one looking's
	// part: not everybody signed up to each, a big one has hundreds
	faces := map[int64][]int64{}
	all := slices.Clone(hosts)
	// once over: how many went (checked in, with the host, when any did; else
	// all going but those marked 没来, HZ71) and its 晒一晒 out (HZ31)
	done := []int64{}
	for i, m := range rows {
		if cards[i].Phase == "done" {
			done = append(done, m.ID)
		}
	}
	err := rowsEach(ctx, q, `SELECT m.id, (SELECT count(*) FROM meetup_people x WHERE x.meetup_id = m.id AND x.status = 'wait'),
			ARRAY(SELECT x.customer_id FROM meetup_people x WHERE x.meetup_id = m.id AND m.list_shown AND x.status = 'going' AND NOT x.hidden
				ORDER BY x.asked_at, x.customer_id LIMIT $3),
			coalesce((SELECT x.status FROM meetup_people x WHERE x.meetup_id = m.id AND x.customer_id = $2), ''),
			CASE WHEN m.id = ANY($4) THEN coalesce((SELECT sum(1 + x.plus) FROM meetup_people x WHERE x.meetup_id = m.id AND x.status = 'going'
				AND x.arrived_at IS NOT NULL), 0) ELSE 0 END,
			CASE WHEN m.id = ANY($4) THEN coalesce((SELECT sum(1 + x.plus) FROM meetup_people x WHERE x.meetup_id = m.id AND x.status = 'going'
				AND x.noshow_at IS NOT NULL AND x.noshow_state <> 'lifted'), 0) ELSE 0 END,
			CASE WHEN m.id = ANY($4) THEN (SELECT count(*) FROM posts p WHERE p.shot_of = m.id AND p.status = 'published' AND NOT p.shot_folded) ELSE 0 END
		FROM meetups m WHERE m.id = ANY($1)`, []any{ids, viewer, meetupFaceMax, done}, func(r pgx.Rows) error {
		var id int64
		var wait, arrived, missed, shots int
		var some []int64
		var mine string
		if err := r.Scan(&id, &wait, &some, &mine, &arrived, &missed, &shots); err != nil {
			return err
		}
		c := byID[id]
		if c.Phase == "done" {
			c.Went, c.ShotCount = max(c.Going-missed, 0), shots
			if arrived > 0 {
				c.Went = arrived
				if c.HostKind == "customer" {
					c.Went++
				}
			}
		}
		if c.Waiting = wait; viewer != 0 && c.Mine == "" {
			c.Mine = mine
		}
		faces[id], all = some, append(all, some...)
		return nil
	})
	if err != nil {
		return err
	}
	fs, err := customerFaces(ctx, q, all)
	if err != nil {
		return err
	}
	if held == nil {
		if held, err = hostsHeld(ctx, q, hosts); err != nil {
			return err
		}
	}
	if err := dressStoreCards(ctx, q, rows, cards); err != nil {
		return err
	}
	for i, m := range rows {
		c := cards[i]
		if m.HostKind == "customer" {
			c.Host, c.HostHeld = fs[m.CustomerID], held[m.CustomerID]
		}
		for _, id := range faces[m.ID] {
			c.Faces = append(c.Faces, fs[id])
		}
	}
	return nil
}

// hostsHeld: how many meetups each of these customers held to their end.
func hostsHeld(ctx context.Context, q Querier, ids []int64) (map[int64]int, error) {
	out := map[int64]int{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `SELECT customer_id, count(*) FROM meetups WHERE customer_id = ANY($1) AND status = 'done' GROUP BY customer_id`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}

// viewMeetups is the meetup card (HZ31, HZ33): read now; one the viewer may
// not see is invalid ("这是群里的活动，你看不到" on the page).
func (a *App) viewMeetups(ctx context.Context, v CardViewer, cs []*CardView, _ string) error {
	for _, c := range cs {
		m, err := loadMeetup(ctx, a.DB, c.ID, false)
		if err == errMeetupNotFound {
			continue
		}
		if err != nil {
			return err
		}
		s, err := seesMeetup(ctx, a.DB, m, v, c.N)
		if err != nil {
			return err
		}
		if !s.ok {
			if m.Audience == "groups" && m.PostStatus == "published" {
				c.State = "groups"
			}
			continue
		}
		card := m.card()
		if err := dressMeetupCards(ctx, a.DB, []*meetupRow{m}, []*MeetupCard{card}, v.CustomerID); err != nil {
			return err
		}
		c.Meetup, c.Name = card, m.Title
		c.Pic = card.Cover
		switch card.Phase {
		case "done":
			c.State = "ended"
		case "cancelled", "removed":
			c.State = "off"
		default:
			c.State = "ok"
		}
	}
	return nil
}

// ---- its page ----

// MeetupPage is a meetup's page (§7, §8): what it is, who goes, its talk.
type MeetupPage struct {
	MeetupCard
	Intro  string      `json:"intro"`
	Photos []PostMedia `json:"photos"`
	// PlaceLine: a private place's address, for those let in (HZ58); At its
	// point, for a private place only some hundred metres near
	PlaceLine string       `json:"place_line,omitempty"`
	At        LatLng       `json:"at"`
	Store     *MeetupStore `json:"store,omitempty"`
	PlusMax   int          `json:"plus_max"`
	Questions []string     `json:"questions"`
	ListShown bool         `json:"list_shown"`
	EndWhy    string       `json:"end_why,omitempty"`
	EndNote   string       `json:"end_note,omitempty"`
	Extended  bool         `json:"extended"`
	Moves     int          `json:"moves"`
	// the one looking's own part: friends they bring, hidden from the
	// list, still going after it moved (nil: not asked)
	Plus    int   `json:"plus"`
	Hidden  bool  `json:"hidden"`
	MovedOK *bool `json:"moved_ok,omitempty"`
	// People who go, when its list is shown or to its host (HZ17)
	People []MeetupFace `json:"people"`
	// HostStats: what the system kept of its host (HZ60)
	HostStats *MeetupHostStats `json:"host_stats,omitempty"`
	// Post: its talk, the post with its comments
	Post *FeedPost `json:"post,omitempty"`
	// Groups: the groups it is for, to its host
	Groups []MeetupGroup `json:"groups,omitempty"`
	// Edit: what its host may still change (HZ14)
	Taken bool `json:"taken,omitempty"`
	// to its host, for changing it: the language it is written in, and
	// whether its post is in the plaza's feed (HZ13)
	Lang   string `json:"lang,omitempty"`
	InFeed bool   `json:"in_feed,omitempty"`
	// to its host, for holding it again: the fewest they asked for, before
	// "就这些人，去！" made it those going (review d70f746 B47a-27)
	MinOwn *int `json:"min_own,omitempty"`
	// the day and after (HZ34–HZ37): check-in is held, open now; the host
	// marks 没来 now; the one looking's own code, when they arrived, their
	// 没来; its 晒一晒, and whether they may post one
	Checkin     bool          `json:"checkin"`
	CheckinOpen bool          `json:"checkin_open"`
	NoShowOpen  bool          `json:"noshow_open,omitempty"`
	Pass        string        `json:"pass,omitempty"`
	ArrivedAt   *time.Time    `json:"arrived_at,omitempty"`
	NoShow      *MeetupNoShow `json:"noshow,omitempty"`
	Shots       []MeetupShot  `json:"shots"`
	MayShoot    bool          `json:"may_shoot"`
	ShotToFeed  bool          `json:"shot_to_feed,omitempty"`
	// its group (HZ40): on; the group, to its host and those in it
	GroupOn bool  `json:"group_on"`
	GroupID int64 `json:"group_id,omitempty"`
	// before signing up (MEETUP_GROUP_DESIGN HZ76–HZ87): who is not signed
	// up asks to come in, stays so many hours; how many are in it, how
	// many of them not signed up, and none more of those (GroupFull).
	// MyGroup is the one looking's: in (signed up, or its host), pre (in
	// it, let go at GroupUntil unless they sign up), asked, out (let go:
	// back by signing up), "" none; GroupAsks waiting, to its host
	// GroupLive: its group is there to join (a store's has none of its
	// staff among the members, so GroupMembers may be 0, HZ89)
	GroupAsk     bool       `json:"group_ask,omitempty"`
	GroupHours   int        `json:"group_hours,omitempty"`
	GroupLive    bool       `json:"group_live,omitempty"`
	GroupMembers int        `json:"group_members,omitempty"`
	GroupPre     int        `json:"group_pre,omitempty"`
	GroupFull    bool       `json:"group_full,omitempty"`
	MyGroup      string     `json:"my_group,omitempty"`
	GroupUntil   *time.Time `json:"group_until,omitempty"`
	GroupAsks    int        `json:"group_asks,omitempty"`
	// every week (HZ39): the week it is of so many; to its host the series
	SeriesNo int           `json:"series_no,omitempty"`
	Weeks    int           `json:"weeks,omitempty"`
	Series   *MeetupSeries `json:"series,omitempty"`
	// held again (HZ38): the one looking said no more of its host's
	AgainOff *bool `json:"again_off,omitempty"`
	// a group order hung on it (HZ53): /go/<code>
	GoCode string `json:"go_code,omitempty"`
	// a store's (§9): its goods shown (HZ46), the coupon of checking in
	// (HZ47), its fans' group, with the brand's code for those going
	// (HZ43); to the store, what it set, for changing it
	Items       []CardView    `json:"items,omitempty"`
	Coupon      *MeetupCoupon `json:"coupon,omitempty"`
	FanGroup    bool          `json:"fan_group,omitempty"`
	FanCode     string        `json:"fan_code,omitempty"`
	ItemIDs     []int64       `json:"item_ids,omitempty"`
	CouponBatch int64         `json:"coupon_batch,omitempty"`
	ClassID     int64         `json:"class_id,omitempty"`
	BrandID     int64         `json:"brand_id,omitempty"`
}

// MeetupNoShow is the one looking marked 没来 (HZ35): what they said, the
// platform's answer, until when they may say why.
type MeetupNoShow struct {
	At       time.Time `json:"at"`
	State    string    `json:"state"`
	Note     string    `json:"note,omitempty"`
	SayUntil time.Time `json:"say_until"`
}

// MeetupStore is the store a meetup is at.
type MeetupStore struct {
	BranchID int64  `json:"branch_id"`
	BrandID  int64  `json:"brand_id"`
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	Logo     string `json:"logo,omitempty"`
}

// MeetupFace is one in its list.
type MeetupFace struct {
	PostFace
	Plus int `json:"plus"`
	// Hidden: they keep off the list; only its host sees them (HZ17)
	Hidden bool `json:"hidden,omitempty"`
}

// MeetupHostStats is "办过 5 次 · 去过的人 42 · 临时取消 0" (HZ60).
type MeetupHostStats struct {
	Held        int `json:"held"`
	People      int `json:"people"`
	LateCancels int `json:"late_cancels"`
}

type MeetupGroup struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// MeetupByCode is a meetup's page as the one looking sees it; viewer 0 is
// one not signed in.
func (a *App) MeetupByCode(ctx context.Context, viewer int64, code, lang string, at *LatLng) (*MeetupPage, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if !meetupCodeOK(code) {
		return nil, errMeetupNotFound
	}
	m, err := meetupWhere(ctx, a.DB, `m.code=$1`, code, false)
	if err != nil {
		return nil, err
	}
	return a.meetupPage(ctx, CardViewer{Kind: "customer", CustomerID: viewer}, m, code, lang, at)
}

// MeetupByID is a meetup's page by its number: for its host, those in it,
// a store it is at, the platform (a link's meetup needs its code otherwise).
func (a *App) MeetupByID(ctx context.Context, v CardViewer, id int64, lang string) (*MeetupPage, error) {
	m, err := loadMeetup(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	return a.meetupPage(ctx, v, m, "", lang, nil)
}

func (a *App) meetupPage(ctx context.Context, v CardViewer, m *meetupRow, code, lang string, at *LatLng) (*MeetupPage, error) {
	s, err := seesMeetup(ctx, a.DB, m, v, code)
	if err != nil {
		return nil, err
	}
	if !s.ok {
		if m.Audience == "groups" && m.PostStatus == "published" {
			return nil, errMeetupGroups
		}
		return nil, errMeetupNotFound
	}
	stats, held, err := meetupHostStats(ctx, a.DB, m)
	if err != nil {
		return nil, err
	}
	card := m.card()
	if err := dressMeetupsHeld(ctx, a.DB, []*meetupRow{m}, []*MeetupCard{card}, v.CustomerID, held); err != nil {
		return nil, err
	}
	out := &MeetupPage{HostStats: stats, MeetupCard: *card, Intro: m.Intro, Photos: m.Photos, PlusMax: m.PlusMax, Questions: m.Questions,
		ListShown: m.ListShown, EndWhy: m.EndWhy, EndNote: m.EndNote, Extended: m.Extended, Moves: m.Moves,
		Plus: s.plus, Hidden: s.hidden, MovedOK: s.movedOK, People: []MeetupFace{}}
	now := time.Now()
	out.Checkin, out.CheckinOpen = m.Checkin, m.checkinOpen(now)
	if s.role == "going" {
		// one's code is for check-in only: none while it is not held (HZ70)
		if m.Checkin {
			out.Pass = s.pass
		}
		out.ArrivedAt = s.arrivedAt
		if s.noshowAt != nil {
			out.NoShow = &MeetupNoShow{At: *s.noshowAt, State: s.noshowState, Note: s.noshowNote,
				SayUntil: s.noshowAt.Add(meetupNoShowSayDays * 24 * time.Hour)}
		}
	}
	if s.host {
		out.NoShowOpen = m.noShowOpen(now)
	}
	if err := a.meetupPageMore(ctx, m, s, v.CustomerID, out); err != nil {
		return nil, err
	}
	if err := a.storeMeetupPage(ctx, m, s, v, lang, out); err != nil {
		return nil, err
	}
	if s.host && m.HostKind == "brand" {
		out.Mine = "host"
		out.ItemIDs, out.CouponBatch, out.ClassID, out.BrandID = m.Items, m.CouponBatch, m.ClassID, m.BrandID
	}
	out.MayShoot = v.Kind == "customer" && m.mayShoot(s, now)
	out.ShotToFeed = out.MayShoot && m.Audience == "public" && m.PostStatus == "published"
	if out.Shots, err = meetupShots(ctx, a.DB, m.ID, v.CustomerID, s.host || s.platform); err != nil {
		return nil, err
	}
	// a private place: the area and a blurred point, its address only to those let in (HZ58)
	out.At = LatLng{m.Lat, m.Lng}
	out.PlaceName = m.PlaceName
	if m.PlaceKind == "private" {
		if s.host || s.role == "going" || s.platform {
			out.PlaceLine = m.PlaceLine
		} else {
			out.PlaceName = ""
			out.At[0], out.At[1] = a.blurPoint(fmt.Sprintf("meetup:%d", m.ID), m.Lat, m.Lng)
		}
	} else {
		out.PlaceLine = m.PlaceLine
	}
	if at != nil {
		d := shownKm(*at, out.At[0], out.At[1])
		out.DistanceKm = &d
	}
	if m.AtBranchID != 0 {
		st := &MeetupStore{BranchID: m.AtBranchID, BrandID: m.AtBrandID}
		if err := a.DB.QueryRow(ctx, `SELECT coalesce(nullif(br.slug, ''), b.slug),
				CASE WHEN br.is_main AND br.chain_brand_id IS NULL THEN b.name ELSE br.name END, coalesce(nullif(br.logo_url, ''), b.logo_url)
			FROM brands br JOIN branches b ON b.id = br.branch_id WHERE br.id=$1`, m.AtBrandID).Scan(&st.Slug, &st.Name, &st.Logo); err != nil && !isNoRows(err) {
			return nil, err
		}
		out.Store = st
	}
	// who goes: to its host and the platform all, with those hiding; to others when it is shown
	if s.host || s.platform || m.ListShown {
		rows, err := a.DB.Query(ctx, `SELECT customer_id, plus, hidden FROM meetup_people WHERE meetup_id=$1 AND status='going'
			AND ($2 OR NOT hidden OR customer_id=$3) ORDER BY asked_at, customer_id LIMIT 500`, m.ID, s.host || s.platform, v.CustomerID)
		if err != nil {
			return nil, err
		}
		type one struct {
			id     int64
			plus   int
			hidden bool
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (one, error) {
			var o one
			return o, r.Scan(&o.id, &o.plus, &o.hidden)
		})
		if err != nil {
			return nil, err
		}
		ids := make([]int64, len(list))
		for i, o := range list {
			ids[i] = o.id
		}
		fs, err := customerFaces(ctx, a.DB, ids)
		if err != nil {
			return nil, err
		}
		for _, o := range list {
			out.People = append(out.People, MeetupFace{PostFace: fs[o.id], Plus: o.plus, Hidden: o.hidden})
		}
	}
	if s.host {
		rows, err := a.DB.Query(ctx, `SELECT g.id, g.name FROM meetup_groups mg JOIN chat_groups g ON g.id = mg.group_id WHERE mg.meetup_id=$1 ORDER BY g.id`, m.ID)
		if err != nil {
			return nil, err
		}
		if out.Groups, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (MeetupGroup, error) {
			var g MeetupGroup
			return g, r.Scan(&g.ID, &g.Name)
		}); err != nil {
			return nil, err
		}
		if out.Taken, err = m.signedUp(ctx, a.DB); err != nil {
			return nil, err
		}
		out.Lang = m.Lang
		if err := a.DB.QueryRow(ctx, `SELECT coalesce(min_own, min_people) FROM meetups WHERE id=$1`, m.ID).Scan(&out.MinOwn); err != nil {
			return nil, err
		}
		if m.PostID != 0 {
			if err := a.DB.QueryRow(ctx, `SELECT coalesce((SELECT plaza = 'in' FROM posts WHERE id=$1), false)`, m.PostID).Scan(&out.InFeed); err != nil {
				return nil, err
			}
		}
	}
	// its talk: its post's comments
	if m.PostID != 0 {
		pv := PostViewer{CustomerID: v.CustomerID, BranchID: v.BranchID, Platform: s.platform, Lang: lang}
		if out.Post, err = a.postUnder(ctx, pv, m.PostID, func(p *postRow, _ bool) bool { return p.Status != "deleted" || s.platform }); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// meetupHostStats is what the meetup's host held before, and how many of
// theirs as its card says it; none of a store's.
func meetupHostStats(ctx context.Context, q Querier, m *meetupRow) (*MeetupHostStats, map[int64]int, error) {
	if m.HostKind != "customer" {
		return nil, nil, nil
	}
	st := &MeetupHostStats{}
	// those who went of each held (HZ71): checked in when any did, else going but those marked 没来
	err := q.QueryRow(ctx, `SELECT count(*) FILTER (WHERE m.status='done'),
			coalesce(sum((SELECT CASE WHEN bool_or(x.arrived_at IS NOT NULL) THEN sum(1 + x.plus) FILTER (WHERE x.arrived_at IS NOT NULL)
					ELSE sum(1 + x.plus) FILTER (WHERE x.noshow_at IS NULL OR x.noshow_state = 'lifted') END
				FROM meetup_people x WHERE x.meetup_id = m.id AND x.status = 'going')) FILTER (WHERE m.status='done'), 0),
			count(*) FILTER (WHERE m.late_cancel)
		FROM meetups m WHERE m.customer_id=$1`, m.CustomerID).Scan(&st.Held, &st.People, &st.LateCancels)
	return st, map[int64]int{m.CustomerID: st.Held}, err
}

// ---- the plaza's channel "活动" ----

// MeetupQuery is what the channel asks for (HZ26, HZ27).
type MeetupQuery struct {
	Viewer  int64
	At      *LatLng
	PlazaID int64
	// Sort: soon (default), rec, near
	Sort string
	// Day: today, tomorrow, weekend, or a date 2006-01-02
	Day      string
	Category string
	Free     bool
	// Who: store, people
	Who string
	// Open: only those still taking sign-ups
	Open bool
	// Past: those over, newest first
	Past   bool
	Q      string
	Offset int
	// Country: where one is, for the mode when no city is asked (HZ62)
	Country string
	// Map: for the map (HZ29), the first meetupMapSize at once, only what
	// their pins need (Pins)
	Map bool
	// Codes: only these of them: those whose pin was tapped
	Codes []string
}

// MeetupPin is a meetup on the channel's map: its point, or for a private
// place (HZ58) the middle of an area AreaM metres round that holds it.
type MeetupPin struct {
	Lat   float64 `json:"lat"`
	Lng   float64 `json:"lng"`
	AreaM int     `json:"area_m,omitempty"`
}

// meetupAreaM: how far round a private place's area reaches on the map; the
// point it is drawn round is at most marketBlurMax off, so it holds the place
const meetupAreaM = 700

// meetupMapSize: so many on the map at once, the soonest
const meetupMapSize = 150

// MeetupDot is a meetup as the map draws it: its card is asked for when its
// pin is tapped (docs/PLAZA_CHANNELS_PERF_DESIGN.md SP14).
type MeetupDot struct {
	ID       int64      `json:"id"`
	Code     string     `json:"code"`
	Category string     `json:"category"`
	Phase    string     `json:"phase"`
	Pin      *MeetupPin `json:"pin"`
}

// MeetupList is a page of the channel.
type MeetupList struct {
	Meetups []*MeetupCard `json:"meetups"`
	// Pins: for the map, instead of the cards
	Pins []*MeetupDot `json:"pins,omitempty"`
	More bool         `json:"more"`
	// Mode: open, stores, off in the city's country (HZ62)
	Mode string `json:"mode"`
}

const meetupPageSize = 20

// weekendSQL: a day is of the coming Saturday and Sunday, or of today and
// tomorrow when today is one: up to the Sunday that ends this week (review
// d70f746 B47a-31: a Sunday listed next Saturday too).
func weekendSQL(day, today string) string {
	return `extract(isodow FROM ` + day + `) IN (6, 7) AND ` + day + ` BETWEEN ` + today + ` AND ` + today + ` + 7 - extract(isodow FROM ` + today + `)::int`
}

// Meetups lists the channel: public meetups to come in the city's circle.
// Where one is, is where its post is (p.lat, p.lng): a private place is there
// only near it (HZ58), as its pin is, so moving the point asked from about
// tells nobody where it really is, nor does its name found by a search.
func (a *App) Meetups(ctx context.Context, q MeetupQuery) (*MeetupList, error) {
	if q.Offset < 0 || q.Offset > 2000 {
		return nil, ErrValidation("offset out of range")
	}
	out := &MeetupList{Meetups: []*MeetupCard{}, Mode: "open"}
	city, err := a.circleKept(ctx, q.PlazaID)
	if err != nil {
		return nil, err
	}
	args := []any{q.Viewer}
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	where := `m.audience = 'public' AND p.status = 'published' AND p.plaza <> 'out'
		AND (m.customer_id IS NULL OR NOT EXISTS (SELECT 1 FROM community_profiles cp WHERE cp.customer_id = m.customer_id AND cp.off_at IS NOT NULL))
		AND ($1::bigint = 0 OR m.customer_id IS NULL OR m.customer_id = $1 OR NOT EXISTS (SELECT 1 FROM customer_blocks k
			WHERE (k.customer_id = $1 AND k.blocked_id = m.customer_id) OR (k.customer_id = m.customer_id AND k.blocked_id = $1)))`
	if q.Past {
		where += ` AND (m.status = 'done' OR (m.status IN ('open', 'on') AND m.ends_at <= now())) AND m.ends_at > now() - interval '90 days'`
	} else {
		where += ` AND m.status IN ('open', 'on') AND m.ends_at > now()`
	}
	if city == nil && q.Country != "" {
		m, err := a.landChannels(ctx, q.Country)
		if err != nil {
			return nil, err
		}
		out.Mode = m.events
	}
	var from *LatLng
	switch {
	case city != nil:
		where += ` AND m.country_code = ` + arg(city.Country) + ` AND ` + circleSQL("p.lat", "p.lng", *city.Center, float64(city.RadiusKm), arg)
		from = city.origin(q.At)
		m, err := a.landChannels(ctx, city.Country)
		if err != nil {
			return nil, err
		}
		out.Mode = m.events
	case q.PlazaID != 0:
		where += ` AND m.plaza_id = ` + arg(q.PlazaID)
		from = q.At
	case q.At != nil:
		where += ` AND ` + circleSQL("p.lat", "p.lng", *q.At, plazaNearKm, arg)
		from = q.At
	default:
		return out, nil
	}
	if slices.Contains(meetupCategories, q.Category) {
		where += ` AND m.category = ` + arg(q.Category)
	}
	if q.Free {
		where += ` AND m.fee_kind = 'free'`
	}
	switch q.Who {
	case "store":
		where += ` AND m.host_kind = 'brand'`
	case "people":
		where += ` AND m.host_kind = 'customer'`
	}
	if q.Open {
		where += ` AND m.closes_at > now() AND m.going < m.max_people`
	}
	local := `(m.starts_at AT TIME ZONE ` + meetupTZ + `)::date`
	today := `(now() AT TIME ZONE ` + meetupTZ + `)::date`
	switch q.Day {
	case "":
	case "today":
		where += ` AND ` + local + ` = ` + today
	case "tomorrow":
		where += ` AND ` + local + ` = ` + today + ` + 1`
	case "weekend":
		where += ` AND ` + weekendSQL(local, today)
	default:
		d, err := time.Parse("2006-01-02", q.Day)
		if err != nil {
			return nil, ErrValidation("a day is today, tomorrow, weekend or 2006-01-02")
		}
		where += ` AND ` + local + ` = ` + arg(d.Format("2006-01-02")) + `::date`
	}
	if s := strings.TrimSpace(q.Q); s != "" {
		like := "%" + strings.ReplaceAll(strings.ReplaceAll(s, "%", ""), "_", "") + "%"
		p := arg(like)
		where += ` AND (m.title ILIKE ` + p + ` OR m.intro ILIKE ` + p + ` OR m.place_kind <> 'private' AND m.place_name ILIKE ` + p + `)`
	}
	order := `m.starts_at, m.id`
	switch {
	case q.Past:
		order = `m.starts_at DESC, m.id DESC`
	case q.Sort == "rec":
		// its own heat for now: sign-ups 3, interest 1, likes 1, comments 3
		// (PLAZA_HEAT_DESIGN §5.5 when the plaza's heat is there)
		order = `(3 * m.going + m.interested + coalesce(p.likes, 0) + 3 * coalesce(p.comments, 0)) DESC, m.starts_at, m.id`
	case q.Sort == "near" && from != nil:
		order = `(p.lat - ` + arg(from[0]) + `::float8) ^ 2 + ((p.lng - ` + arg(from[1]) + `::float8) * cos(radians(p.lat))) ^ 2, m.starts_at, m.id`
	}
	size, offset := meetupPageSize, q.Offset
	switch {
	case q.Map:
		size, offset = meetupMapSize, 0
	case len(q.Codes) > 0:
		if len(q.Codes) > meetupMapSize {
			return nil, ErrValidation("too many at once")
		}
		where += ` AND m.code = ANY(` + arg(q.Codes) + `)`
		size, offset = len(q.Codes), 0
	}
	rows, err := a.DB.Query(ctx, `SELECT `+meetupCols+meetupFrom+` WHERE `+where+` ORDER BY `+order+
		fmt.Sprintf(` LIMIT %d OFFSET %d`, size+1, offset), args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanMeetup)
	if err != nil {
		return nil, err
	}
	if len(list) > size {
		list, out.More = list[:size], true
	}
	cards := make([]*MeetupCard, len(list))
	for i, m := range list {
		cards[i] = m.card()
		pin := &MeetupPin{Lat: m.Lat, Lng: m.Lng}
		if m.PlaceKind == "private" {
			// the same point as its page and its post give (HZ58)
			pin.Lat, pin.Lng = a.blurPoint(fmt.Sprintf("meetup:%d", m.ID), m.Lat, m.Lng)
			pin.AreaM = meetupAreaM
		}
		cards[i].Pin = pin
		if from != nil {
			d := shownKm(*from, pin.Lat, pin.Lng)
			cards[i].DistanceKm = &d
		}
	}
	if q.Map {
		out.Pins = make([]*MeetupDot, len(cards))
		for i, c := range cards {
			out.Pins[i] = &MeetupDot{ID: c.ID, Code: c.Code, Category: c.Category, Phase: c.Phase, Pin: c.Pin}
		}
		return out, nil
	}
	if err := dressMeetupCards(ctx, a.DB, list, cards, q.Viewer); err != nil {
		return nil, err
	}
	out.Meetups = cards
	return out, nil
}

// ---- 我的活动 (HZ30) ----

// MyMeetups lists the customer's meetups: going (to come), interested,
// hosting (all of theirs), been (over, they went).
func (a *App) MyMeetups(ctx context.Context, customerID int64, tab string, offset int) (*MeetupList, error) {
	if offset < 0 || offset > 2000 {
		return nil, ErrValidation("offset out of range")
	}
	var where, order string
	switch tab {
	case "", "going":
		where = `EXISTS (SELECT 1 FROM meetup_people x WHERE x.meetup_id = m.id AND x.customer_id = $1 AND x.status IN ('going', 'pending', 'wait'))
			AND m.status IN ('open', 'on') AND m.ends_at > now()`
		order = `m.starts_at, m.id`
	case "interested":
		where = `EXISTS (SELECT 1 FROM meetup_people x WHERE x.meetup_id = m.id AND x.customer_id = $1 AND x.status = 'interested')
			AND m.status IN ('open', 'on') AND m.ends_at > now()`
		order = `m.starts_at, m.id`
	case "hosting":
		where = `m.customer_id = $1`
		order = `(m.status IN ('open', 'on') AND m.ends_at > now()) DESC, m.starts_at DESC, m.id DESC`
	case "been":
		where = `EXISTS (SELECT 1 FROM meetup_people x WHERE x.meetup_id = m.id AND x.customer_id = $1 AND x.status = 'going')
			AND (m.status = 'done' OR m.ends_at <= now()) AND m.status NOT IN ('cancelled', 'removed')`
		order = `m.starts_at DESC, m.id DESC`
	default:
		return nil, ErrValidation("going, interested, hosting or been")
	}
	rows, err := a.DB.Query(ctx, `SELECT `+meetupCols+meetupFrom+` WHERE `+where+` ORDER BY `+order+
		fmt.Sprintf(` LIMIT %d OFFSET %d`, meetupPageSize+1, offset), customerID)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanMeetup)
	if err != nil {
		return nil, err
	}
	out := &MeetupList{Meetups: []*MeetupCard{}, Mode: "open"}
	if len(list) > meetupPageSize {
		list, out.More = list[:meetupPageSize], true
	}
	cards := make([]*MeetupCard, len(list))
	for i, m := range list {
		cards[i] = m.card()
	}
	if err := dressMeetupCards(ctx, a.DB, list, cards, customerID); err != nil {
		return nil, err
	}
	out.Meetups = cards
	return out, nil
}
