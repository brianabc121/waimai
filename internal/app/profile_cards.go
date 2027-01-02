package app

import (
	"context"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Tapping a picture (docs/PROFILE_MOMENTS_DESIGN.md §5, §6; first batch):
// a card of who it is first, with their last few posts as small squares,
// then their page. A customer's card shows only what their page shows
// anyone; a store's card is its name, how it is doing and its posts. A
// customer's page has a cover and a line about themselves (§6.2), public as
// the name is: through the word list, then the model, and taken down with
// the name (takeDownPerson).

const (
	// cardThumbs is how many posts a card shows as squares (§5.1)
	cardThumbs = 4
	// bioMax is the line's length in characters; bioTimes how often it may
	// change in bioDays days (§6.2): a line taken down is not put back a
	// minute later
	bioMax   = 30
	bioTimes = 3
	bioDays  = 7
)

// MomentThumb is a post as a small square on a card: its first picture, a
// video's still (T video, a ▶ on it), or the start of its words.
type MomentThumb struct {
	ID   int64  `json:"id"`
	T    string `json:"t"` // image, video, text
	URL  string `json:"url,omitempty"`
	Text string `json:"text,omitempty"`
}

func thumbOf(p *postRow) MomentThumb {
	t := MomentThumb{ID: p.ID, T: "text"}
	if len(p.Media) > 0 {
		m := p.Media[0]
		if m.T == "video" {
			t.T, t.URL = "video", m.Poster
		} else {
			t.T, t.URL = "image", m.URL
		}
		if t.URL != "" {
			return t
		}
		t.T = "text"
	}
	t.Text = strings.Join(strings.Fields(p.Body), " ")
	if r := []rune(t.Text); len(r) > 40 {
		t.Text = string(r[:40])
	}
	return t
}

func thumbsOf(ps []*postRow) []MomentThumb {
	out := make([]MomentThumb, 0, len(ps))
	for _, p := range ps {
		out = append(out, thumbOf(p))
	}
	return out
}

// ---- a customer ----

// personSeen is a customer's page as one reader may see it: who it is, and
// which of their posts the reader may see.
type personSeen struct {
	id         int64
	face       PostFace
	vis        string
	showCity   bool
	showStores bool
	plazaID    int64
	bio, cover string
	mine       bool
	blocked    bool // the reader blocked them
	// hidden: "TA 没有公开主页"; plain: not even the cover and the line
	// (blocked either way, or the community switched off for them)
	hidden, plain bool
	// status and window are the SQL conditions on their posts (p) the reader sees
	status, window string
}

func (a *App) seePerson(ctx context.Context, v PostViewer, handle string) (*personSeen, error) {
	s := &personSeen{}
	var off bool
	err := a.DB.QueryRow(ctx, `SELECT p.customer_id, p.visibility, p.show_city, p.show_stores, p.off_at IS NOT NULL, coalesce(p.plaza_id, 0), p.bio, p.cover
		FROM community_profiles p JOIN customers c ON c.id = p.customer_id WHERE p.handle=$1 AND c.closed_at IS NULL`, handle).
		Scan(&s.id, &s.vis, &s.showCity, &s.showStores, &off, &s.plazaID, &s.bio, &s.cover)
	if isNoRows(err) {
		return nil, errPersonNotFound
	}
	if err != nil {
		return nil, err
	}
	faces, err := customerFaces(ctx, a.DB, []int64{s.id})
	if err != nil {
		return nil, err
	}
	s.face = faces[s.id]
	s.mine = v.CustomerID == s.id
	var blockedBy bool
	if v.CustomerID != 0 && !s.mine {
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_blocks WHERE customer_id=$1 AND blocked_id=$2),
				EXISTS (SELECT 1 FROM customer_blocks WHERE customer_id=$2 AND blocked_id=$1)`, v.CustomerID, s.id).Scan(&s.blocked, &blockedBy); err != nil {
			return nil, err
		}
	}
	if !s.mine && !v.Platform {
		s.plain = off || s.blocked || blockedBy
		s.hidden = s.plain || s.vis == "self"
	}
	if s.plain {
		s.bio, s.cover = "", ""
	}
	s.status = `p.status = 'published' AND ` + meetupOutSQL
	if s.mine {
		s.status = `p.status IN ('published', 'preparing', 'checking', 'pending', 'folded') AND ` + meetupOutSQL
	}
	if s.vis == "month" && !s.mine && !v.Platform {
		s.window = ` AND p.publish_at > now() - interval '30 days'`
	}
	return s, nil
}

// city is the city of their latest post, else the one they last looked at.
func (a *App) personCity(ctx context.Context, s *personSeen, lang string) (string, error) {
	var latest int64
	if err := a.DB.QueryRow(ctx, `SELECT coalesce((SELECT plaza_id FROM posts WHERE customer_id=$1 AND plaza_id IS NOT NULL
		AND status = 'published' ORDER BY id DESC LIMIT 1), $2)`, s.id, s.plazaID).Scan(&latest); err != nil {
		return "", err
	}
	if latest == 0 {
		return "", nil
	}
	p, err := loadPlaza(ctx, a.DB, latest)
	if err == errPlazaNotFound {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return p.nameIn(lang), nil
}

// personPosts reads the posts of theirs the reader sees, newest first.
func (a *App) personPosts(ctx context.Context, s *personSeen, limit, offset int) ([]*postRow, error) {
	rows, err := a.DB.Query(ctx, `SELECT `+postCols+` FROM posts p WHERE p.customer_id=$1 AND `+s.status+s.window+`
		ORDER BY p.publish_at DESC, p.id DESC LIMIT $2 OFFSET $3`, s.id, limit, offset)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanPost)
}

// PersonCard is a customer's card (§5.1): what their page shows anyone,
// and, opened in a group, whether they are in it and whether the reader
// does not see their messages there. Never a way to write to them.
type PersonCard struct {
	Handle string `json:"handle"`
	Name   string `json:"name"`
	Avatar bool   `json:"avatar"`
	// Lv: their level, where others may see it (DJ37)
	Lv    int    `json:"lv,omitempty"`
	City  string `json:"city,omitempty"`
	Bio   string `json:"bio,omitempty"`
	Cover string `json:"cover,omitempty"`
	Posts int    `json:"posts"`
	// Thumbs are their last posts the reader sees
	Thumbs []MomentThumb `json:"thumbs"`
	Hidden bool          `json:"hidden"`
	// Visibility is "month" when the reader sees their last 30 days only
	Visibility string `json:"visibility,omitempty"`
	Blocked    bool   `json:"blocked,omitempty"`
	Mine       bool   `json:"mine,omitempty"`
	// Member: in the group the card was opened from; HiddenHere: the
	// reader chose not to see their messages there
	Member     bool `json:"member,omitempty"`
	HiddenHere bool `json:"hidden_here,omitempty"`
	// DM: whether the reader may write to them in private, as a group mate
	// (dm.go); nil when the two are not in a group together
	DM *PersonDM `json:"dm,omitempty"`
	// Contact: whether they are on the reader's contacts, and the name the
	// reader gave them (contacts.go); Groups: some groups the two are both in
	Contact *PersonContact `json:"contact,omitempty"`
	Groups  []string       `json:"groups,omitempty"`
	// Follow: their followers and the follow button (docs/FOLLOW_DESIGN.md
	// GS51); nil on a card that shows nothing
	Follow *PersonFollow `json:"follow,omitempty"`
	// Ops: "河马平台的运营账号" on the card of one, whatever its label shows
	// (docs/OPS_API_DESIGN.md YY12a, YY13)
	Ops *OpsProfile `json:"ops,omitempty"`
}

// PersonCardOf is a customer's card as the reader may see it. groupID is
// the group it was opened from, 0 for none: told only to its members.
func (a *App) PersonCardOf(ctx context.Context, v PostViewer, handle string, groupID int64) (*PersonCard, error) {
	s, err := a.seePerson(ctx, v, handle)
	if err != nil {
		return nil, err
	}
	out := &PersonCard{Handle: handle, Name: s.face.Name, Avatar: s.face.Avatar, Lv: s.face.Lv, Bio: s.bio, Cover: s.cover, Thumbs: []MomentThumb{},
		Hidden: s.hidden, Blocked: s.blocked, Mine: s.mine}
	if out.Ops, err = opsProfileOf(ctx, a.DB, s); err != nil {
		return nil, err
	}
	if groupID > 0 && v.CustomerID != 0 {
		var reader bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM chat_group_members WHERE group_id=$1 AND customer_id=$2 AND left_at IS NULL),
				EXISTS (SELECT 1 FROM chat_group_members WHERE group_id=$1 AND customer_id=$3 AND left_at IS NULL),
				EXISTS (SELECT 1 FROM chat_group_hides WHERE group_id=$1 AND customer_id=$2 AND hidden_id=$3)`, groupID, v.CustomerID, s.id).
			Scan(&reader, &out.Member, &out.HiddenHere); err != nil {
			return nil, err
		}
		if !reader {
			out.Member, out.HiddenHere = false, false
		}
	}
	if v.CustomerID != 0 && !s.mine && !s.plain {
		if out.DM, err = a.personDM(ctx, v.CustomerID, s.id); err != nil {
			return nil, err
		}
		if out.Ops == nil {
			if out.Contact, err = personContact(ctx, a.DB, v.CustomerID, s.id); err != nil {
				return nil, err
			}
			if out.Groups, err = sharedGroups(ctx, a.DB, v.CustomerID, s.id, 3); err != nil {
				return nil, err
			}
		}
	}
	if s.hidden {
		return out, nil
	}
	if s.vis == "month" && !s.mine {
		out.Visibility = "month"
	}
	if out.Follow, err = a.personFollow(ctx, v, s); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM posts p WHERE p.customer_id=$1 AND `+s.status+s.window, s.id).Scan(&out.Posts); err != nil {
		return nil, err
	}
	ps, err := a.personPosts(ctx, s, cardThumbs, 0)
	if err != nil {
		return nil, err
	}
	out.Thumbs = thumbsOf(ps)
	if s.showCity || s.mine {
		if out.City, err = a.personCity(ctx, s, v.Lang); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ---- the cover and the line ----

// Look is the cover and the line of a customer's page; a field left out
// stays as it is.
type Look struct {
	Bio   *string `json:"bio"`
	Cover *string `json:"cover"`
}

func errBioTooSoon(next time.Time) *Error {
	e := Err(http.StatusTooManyRequests, "BIO_TOO_SOON", "the line can be changed 3 times in 7 days")
	e.Details = map[string]any{"next": next}
	return e
}

// SaveLook changes the cover and the line of a customer's page (§6.2): not
// while muted or with the community switched off; the line through the word
// list, 3 changes in 7 days; the cover one of their own uploaded pictures.
// What changed is then read by the model; what it doubts goes to the
// platform's queue as the page (§11.2 of FEED_PLAZA_DESIGN).
func (a *App) SaveLook(ctx context.Context, customerID int64, in Look) (*CommunityMe, error) {
	// read, checked and written against what was read: a save that finds
	// the page changed meanwhile starts over, so that several at once count
	// one after the other (review 21f1e0c B38-9: five at once all read "2
	// changes so far" and all went through)
	for try := 0; ; try++ {
		out, again, err := a.saveLook(ctx, customerID, in)
		if err != nil || !again {
			return out, err
		}
		if try >= 5 {
			return nil, Err(http.StatusConflict, "LOOK_CHANGED", "the page was changed at the same time; try again")
		}
	}
}

// saveLook is one try of SaveLook; again says the page changed between its
// read and its write, and nothing was written.
func (a *App) saveLook(ctx context.Context, customerID int64, in Look) (out *CommunityMe, again bool, err error) {
	ret := func(m *CommunityMe, err error) (*CommunityMe, bool, error) { return m, false, err }
	w, err := a.writer(ctx, a.DB, customerID)
	if err != nil {
		return ret(nil, err)
	}
	if w.off {
		return ret(nil, errCommunityOff)
	}
	if w.muted != nil {
		return ret(nil, errMuted(*w.muted))
	}
	var bio, cover string
	var bioAt *time.Time
	var bioN int
	if err := a.DB.QueryRow(ctx, `SELECT bio, cover, bio_at, bio_n FROM community_profiles WHERE customer_id=$1`, customerID).
		Scan(&bio, &cover, &bioAt, &bioN); err != nil {
		return ret(nil, err)
	}
	wasAt, wasN := bioAt, bioN
	newBio, newCover := bio, cover
	if in.Bio != nil {
		newBio = strings.Join(strings.Fields(*in.Bio), " ")
		if utf8.RuneCountInString(newBio) > bioMax {
			return ret(nil, ErrValidation("the line is at most 30 characters"))
		}
	}
	if in.Cover != nil {
		newCover = strings.TrimSpace(*in.Cover)
		if newCover != "" && newCover != cover {
			m := postImageRe.FindStringSubmatch(newCover)
			if m == nil {
				return ret(nil, ErrValidation("the cover must be a picture you uploaded"))
			}
			var ok bool
			if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM post_photos WHERE token=$1 AND customer_id=$2)`, m[1], customerID).Scan(&ok); err != nil {
				return ret(nil, err)
			}
			if !ok {
				return ret(nil, ErrValidation("the cover must be a picture you uploaded"))
			}
		}
	}
	if newBio == bio && newCover == cover {
		return ret(a.CommunityOf(ctx, customerID))
	}
	if newBio != bio {
		if newBio != "" {
			chk, err := a.checkText(ctx, newBio, false)
			if err != nil {
				return ret(nil, err)
			}
			if chk.Contact != "" {
				return ret(nil, errContact(chk.Contact))
			}
			if chk.Block {
				return ret(nil, errBlocked(chk.BlockRule))
			}
		}
		// the 7 days count from the first change of the three
		now := time.Now()
		if bioAt == nil || now.Sub(*bioAt) >= bioDays*24*time.Hour {
			bioAt, bioN = &now, 0
		}
		if bioN >= bioTimes {
			return ret(nil, errBioTooSoon(bioAt.Add(bioDays*24*time.Hour)))
		}
		bioN++
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		// as it was read, or not at all
		tag, err := tx.Exec(ctx, `UPDATE community_profiles SET bio=$2, cover=$3, bio_at=$4, bio_n=$5 WHERE customer_id=$1
			AND bio = $6 AND cover = $7 AND bio_n = $8 AND bio_at IS NOT DISTINCT FROM $9`,
			customerID, newBio, newCover, bioAt, bioN, bio, cover, wasN, wasAt)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			again = true
			return nil
		}
		// emptied, there is nothing to read
		if newBio == "" && newCover == "" {
			return nil
		}
		return enqueue(ctx, tx, "community_review", communityReviewJob{Kind: "person", ID: customerID})
	})
	if err != nil || again {
		return nil, again, err
	}
	return ret(a.CommunityOf(ctx, customerID))
}

// ---- a store ----

// StoreCard is a store's card (§5.3): the brand, whether it is open, its
// rating and how far it is, its last posts, and its fans' group.
type StoreCard struct {
	Store   PostFace `json:"store"`
	BrandID int64    `json:"brand_id"`
	OpenNow bool     `json:"open_now"`
	Rating  float64  `json:"rating"`
	Reviews int      `json:"reviews"`
	// Km is how far from the reader, to one decimal; nil without a position
	Km     *float64      `json:"km,omitempty"`
	Posts  int           `json:"posts"`
	Thumbs []MomentThumb `json:"thumbs"`
	// Group is the brand's fans' group, nil when it has none open (Mine:
	// the group the reader is in)
	Group *GroupEntry `json:"group,omitempty"`
	// Follow: its followers, and whether the reader follows it
	// (docs/FOLLOW_DESIGN.md GS50)
	Follow *StoreFollow `json:"follow"`
}

// StoreCardOf answers a store's card. brandID 0 is the brand the slug names.
func (a *App) StoreCardOf(ctx context.Context, slug string, brandID int64, v PostViewer, at *LatLng) (*StoreCard, error) {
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
	faces, err := brandFaces(ctx, a.DB, []int64{br.ID})
	if err != nil {
		return nil, err
	}
	out := &StoreCard{Store: faces[br.ID], BrandID: br.ID, OpenNow: b.takesOrders() && b.isOpen(time.Now()), Thumbs: []MomentThumb{}}
	rating, err := reviewSummary(ctx, a.DB, b.ID, br.ID)
	if err != nil {
		return nil, err
	}
	out.Rating, out.Reviews = rating.Average, rating.Count
	if here := b.latLng(); here != nil && at != nil {
		km := math.Round(metresBetween(*at, *here)/100) / 10
		out.Km = &km
	}
	feed, err := storeFeedInfo(ctx, a.DB, br.ID)
	if err != nil {
		return nil, err
	}
	out.Posts = feed.Count
	rows, err := a.DB.Query(ctx, `SELECT `+postCols+` FROM posts p WHERE p.brand_id=$1 AND p.author='brand' AND p.status='published' AND `+brandPublicSQL+`
		ORDER BY p.pinned_at DESC NULLS LAST, p.publish_at DESC, p.id DESC LIMIT $2`, br.ID, cardThumbs)
	if err != nil {
		return nil, err
	}
	ps, err := pgx.CollectRows(rows, scanPost)
	if err != nil {
		return nil, err
	}
	out.Thumbs = thumbsOf(ps)
	if out.Group, err = a.StoreGroupEntry(ctx, slug, br.ID, v.CustomerID); err != nil {
		return nil, err
	}
	if out.Follow, err = a.StoreFollowOf(ctx, v.CustomerID, br.ID); err != nil {
		return nil, err
	}
	return out, nil
}
