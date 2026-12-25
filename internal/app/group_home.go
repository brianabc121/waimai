package app

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// A fans' group's home (docs/PROFILE_MOMENTS_DESIGN.md §7): what the group
// is, its notice, the perks running, and three tabs: 动态 (the store's posts
// to the group, its public ones and the picks of the chat, group_picks.go),
// 照片 (the chat's pictures as the chat shows them, the picks' and the
// posts'), 晒单 (customers' public posts about the brand). Its members alone
// open it; anyone else sees the join page (§7.8).

const (
	groupHomePage   = 10
	groupPhotosPage = 60
	groupHomePerks  = 10
)

// GroupHome is the head of a group's home.
type GroupHome struct {
	Group  GroupFace  `json:"group"`
	Code   string     `json:"code"`
	Slug   string     `json:"slug"`
	Cover  string     `json:"cover"`
	Notice *GroupNote `json:"notice,omitempty"`
	// Perks: what runs now, each with the message it came in to open
	Perks  []HomePerk `json:"perks"`
	Counts HomeCounts `json:"counts"`
	// Muted: the member may not comment (muted in the group, §7.7)
	Muted bool `json:"muted,omitempty"`
	// JoinGift: the brand's joining gift as a friend who has had none gets it
	// now, on the QR card shared from here as on the one shared from the
	// chat (review 21f1e0c F10b-16)
	JoinGift *GiftOffer `json:"join_gift,omitempty"`
	// HistoryDays: how many days before joining a new member's chat goes
	// back, and with it the chat's photos here: the 照片 tab says the number
	// (it said 3 whatever the platform set; review 21f1e0c F10b-8)
	HistoryDays int `json:"history_days"`
}

// HomePerk is a perk running in the group, with its message's number.
type HomePerk struct {
	PerkView
	Seq int64 `json:"seq"`
}

// HomeCounts are how many of each the home has: the group's own posts,
// the brand's public ones, the picks, the customers' about the brand.
type HomeCounts struct {
	Group   int `json:"group"`
	Public  int `json:"public"`
	Picks   int `json:"picks"`
	Shaidan int `json:"shaidan"`
}

// homeMember is the group and the customer in it now.
func (a *App) homeMember(ctx context.Context, customerID, groupID int64) (*chatGroup, *groupMember, error) {
	g, err := loadGroup(ctx, a.DB, groupID, false)
	if err != nil {
		return nil, nil, err
	}
	m, err := loadMember(ctx, a.DB, groupID, customerID)
	if err != nil {
		return nil, nil, err
	}
	if !m.in() || !g.active() {
		return nil, nil, errNotMember
	}
	return g, m, nil
}

// groupPostsSQL are the posts on a group's home ($1 the group, $2 its brand):
// the store's to this group, the brand's public ones and those of its
// meetups for this group, out now.
const groupPostsSQL = `p.author = 'brand' AND p.status = 'published' AND p.publish_at <= now()
	AND ((p.audience = 'groups' AND EXISTS (SELECT 1 FROM post_groups pg WHERE pg.post_id = p.id AND pg.group_id = $1))
		OR (p.brand_id = $2 AND ` + brandPublicSQL + `)
		OR (p.brand_id = $2 AND EXISTS (SELECT 1 FROM meetup_groups mg WHERE mg.meetup_id = p.meetup_id AND mg.group_id = $1)))`

// shaidanSQL are customers' posts about the brand ($2) in the plaza, as
// the plaza shows them to the reader ($3): not one whose writer switched
// off, nor between two who blocked each other.
const shaidanSQL = `p.author = 'customer' AND p.audience = 'public' AND p.tag_brand_id = $2 AND p.status = 'published' AND p.plaza = 'in'
	AND NOT EXISTS (SELECT 1 FROM community_profiles cp WHERE cp.customer_id = p.customer_id AND cp.off_at IS NOT NULL)
	AND NOT EXISTS (SELECT 1 FROM customer_blocks k WHERE (k.customer_id = $3 AND k.blocked_id = p.customer_id)
		OR (k.customer_id = p.customer_id AND k.blocked_id = $3))`

// GroupHomeOf is a group's home for one of its members.
func (a *App) GroupHomeOf(ctx context.Context, customerID, groupID int64, lang string) (*GroupHome, error) {
	g, m, err := a.homeMember(ctx, customerID, groupID)
	if err != nil {
		return nil, err
	}
	faces, err := a.groupFaces(ctx, a.DB, []*chatGroup{g})
	if err != nil {
		return nil, err
	}
	out := &GroupHome{Group: faces[0], Slug: faces[0].Brand.Slug, Perks: []HomePerk{}}
	out.Muted = m.MutedUntil != nil && m.MutedUntil.After(time.Now())
	if out.Code, err = groupCode(ctx, a.DB, groupID); err != nil {
		return nil, err
	}
	// a meetup's group has no code to come in by, and no gift for it
	// (MEETUP_GROUP_DESIGN HZ89, as GroupOf; review d70f746 B09…B23-7)
	if g.MeetupID == 0 {
		if out.JoinGift, err = giftOffer(ctx, a.DB, g.BrandID, 0); err != nil {
			return nil, err
		}
	}
	rules, err := a.groupRules(ctx)
	if err != nil {
		return nil, err
	}
	out.HistoryDays = rules.HistoryDays
	// seenAt: the home as of now is what the member sees; a post or a pick
	// that comes out while the rest is read is after it, and keeps its dot
	// (the time was taken at the end: what came meanwhile never had one;
	// review 21f1e0c B38-12)
	var seenAt time.Time
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(nullif(br.cover_url, ''), b.cover_url), now() FROM brands br JOIN branches b ON b.id = br.branch_id
		WHERE br.id=$1`, g.BrandID).Scan(&out.Cover, &seenAt); err != nil {
		return nil, err
	}
	if out.Notice, err = a.groupNote(ctx, CardViewer{Kind: "customer", CustomerID: customerID}, g.Notice, g.NoticeCards, g.NoticeAt, lang); err != nil {
		return nil, err
	}
	// the perks running, each opened at its first message in this group
	var ids []int64
	seqs := map[int64]int64{}
	if err := rowsEach(ctx, a.DB, `SELECT p.id, coalesce((SELECT min(x.seq) FROM chat_group_messages x WHERE x.perk_id = p.id AND x.group_id = $1), 0)
		FROM group_perks p WHERE $1 = ANY(p.group_ids) AND p.status = 'active' ORDER BY p.created_at DESC LIMIT $2`,
		[]any{groupID, groupHomePerks}, func(r pgx.Rows) error {
			var id, seq int64
			if err := r.Scan(&id, &seq); err != nil {
				return err
			}
			ids, seqs[id] = append(ids, id), seq
			return nil
		}); err != nil {
		return nil, err
	}
	vs, err := a.perkViews(ctx, groupReader{CustomerID: customerID, Lang: lang}, ids)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if v := vs[id]; v != nil && v.State != "ended" {
			out.Perks = append(out.Perks, HomePerk{PerkView: *v, Seq: seqs[id]})
		}
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE p.audience = 'groups'), count(*) FILTER (WHERE p.audience = 'public')
		FROM posts p WHERE `+groupPostsSQL, groupID, g.BrandID).Scan(&out.Counts.Group, &out.Counts.Public); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM posts p WHERE $1::bigint > 0 AND `+shaidanSQL, groupID, g.BrandID, customerID).
		Scan(&out.Counts.Shaidan); err != nil {
		return nil, err
	}
	if out.Counts.Picks, err = livePicks(ctx, a.DB, groupID); err != nil {
		return nil, err
	}
	// seen: the dot on the group's picture in the chat goes (§7.9)
	if _, err := a.DB.Exec(ctx, `UPDATE chat_group_members SET home_seen_at = GREATEST(COALESCE(home_seen_at, $3), $3)
		WHERE group_id=$1 AND customer_id=$2`, groupID, customerID, seenAt); err != nil {
		return nil, err
	}
	return out, nil
}

// GroupPhoto is a picture on the group's home: from the chat (its message's
// number) or from a post.
type GroupPhoto struct {
	URL  string    `json:"url"`
	At   time.Time `json:"at"`
	Seq  int64     `json:"seq,omitempty"`
	Post int64     `json:"post,omitempty"`
}

// GroupMoments is a page of one of the home's tabs: Items the 动态, Posts
// the 晒单, Photos the 照片.
type GroupMoments struct {
	Items  []HomeItem   `json:"items"`
	Posts  []FeedPost   `json:"posts"`
	Photos []GroupPhoto `json:"photos"`
	More   bool         `json:"more"`
}

// GroupMomentsOf reads a page of a tab of the group's home: posts (the
// group's own, the brand's public ones and the picks), photos, shaidan.
func (a *App) GroupMomentsOf(ctx context.Context, customerID, groupID int64, tab string, offset int, lang string) (*GroupMoments, error) {
	if offset < 0 || offset > 5000 {
		return nil, ErrValidation("offset out of range")
	}
	g, _, err := a.homeMember(ctx, customerID, groupID)
	if err != nil {
		return nil, err
	}
	out := &GroupMoments{Items: []HomeItem{}, Posts: []FeedPost{}, Photos: []GroupPhoto{}}
	v := PostViewer{CustomerID: customerID, Lang: lang}
	switch tab {
	case "", "posts":
		if out.Items, out.More, err = a.homeItems(ctx, g, groupReader{CustomerID: customerID, Lang: lang}, offset, groupHomePage); err != nil {
			return nil, err
		}
	case "shaidan":
		where, args := `$1::bigint > 0 AND `+shaidanSQL, []any{groupID, g.BrandID, customerID}
		rows, err := a.DB.Query(ctx, `SELECT `+postCols+` FROM posts p WHERE `+where+`
			ORDER BY p.publish_at DESC, p.id DESC LIMIT `+strconv.Itoa(groupHomePage+1)+` OFFSET `+strconv.Itoa(offset), args...)
		if err != nil {
			return nil, err
		}
		ps, err := pgx.CollectRows(rows, scanPost)
		if err != nil {
			return nil, err
		}
		if len(ps) > groupHomePage {
			ps, out.More = ps[:groupHomePage], true
		}
		if err := a.dressPosts(ctx, v, ps, false); err != nil {
			return nil, err
		}
		out.Posts = postsOf(ps)
	case "photos":
		rules, err := a.groupRules(ctx)
		if err != nil {
			return nil, err
		}
		// the chat's as the chat shows them to this member (a newcomer: from
		// 3 days before they came); the picks' and the posts' all
		// (in one order whatever the page: a post's pictures all have its
		// time, and by the time alone a page could give some of them twice
		// and others never; review 21f1e0c B38-6)
		err = rowsEach(ctx, a.DB, `SELECT x.url, x.at, x.seq, x.post FROM (
				SELECT m.image AS url, m.created_at AS at, m.seq AS seq, 0::bigint AS post, 0::bigint AS n FROM chat_group_messages m
				WHERE m.group_id = $1 AND m.kind = 'image' AND m.status = 'published' AND m.recalled_at IS NULL AND m.image <> ''
					AND ((`+customerSees(rules.HistoryDays)+`)
						OR (EXISTS (SELECT 1 FROM group_picks k WHERE k.msg_id = m.id AND k.undone_at IS NULL)
							AND NOT EXISTS (SELECT 1 FROM chat_group_hides h WHERE h.group_id = $1 AND h.customer_id = $2 AND h.hidden_id = m.customer_id)))
				UNION ALL
				SELECT e.v->>'url', p.publish_at, 0::bigint, p.id, e.n FROM posts p CROSS JOIN LATERAL jsonb_array_elements(p.media) WITH ORDINALITY AS e(v, n)
				WHERE p.audience = 'groups' AND p.status = 'published' AND p.publish_at <= now() AND e.v->>'t' = 'image'
					AND EXISTS (SELECT 1 FROM post_groups pg WHERE pg.post_id = p.id AND pg.group_id = $1)
			) x ORDER BY x.at DESC, x.post DESC, x.seq DESC, x.n
			LIMIT `+strconv.Itoa(groupPhotosPage+1)+` OFFSET `+strconv.Itoa(offset), []any{groupID, customerID}, func(r pgx.Rows) error {
			var ph GroupPhoto
			if err := r.Scan(&ph.URL, &ph.At, &ph.Seq, &ph.Post); err != nil {
				return err
			}
			if ph.Seq != 0 && !strings.HasPrefix(ph.URL, "/") {
				ph.URL = groupImagePath + ph.URL
			}
			out.Photos = append(out.Photos, ph)
			return nil
		})
		if err != nil {
			return nil, err
		}
		if len(out.Photos) > groupPhotosPage {
			out.Photos, out.More = out.Photos[:groupPhotosPage], true
		}
	default:
		return nil, ErrValidation("tab: posts, photos or shaidan")
	}
	return out, nil
}

// GroupJoinPreview is what one not in the group sees of its home on the
// join page (§7.8, Q8): the brand's three latest public posts, and how
// many of the group's own and of its picks there are.
type GroupJoinPreview struct {
	Posts      []FeedPost `json:"posts"`
	GroupPosts int        `json:"group_posts"`
	Picks      int        `json:"picks"`
	Perks      int        `json:"perks"`
}

func (a *App) groupJoinPreview(ctx context.Context, g *chatGroup, lang string) (*GroupJoinPreview, error) {
	out := &GroupJoinPreview{Posts: []FeedPost{}}
	rows, err := a.DB.Query(ctx, `SELECT `+postCols+` FROM posts p WHERE p.brand_id=$1 AND p.author='brand' AND p.status='published'
		AND p.publish_at <= now() AND `+brandPublicSQL+` ORDER BY p.publish_at DESC, p.id DESC LIMIT 3`, g.BrandID)
	if err != nil {
		return nil, err
	}
	ps, err := pgx.CollectRows(rows, scanPost)
	if err != nil {
		return nil, err
	}
	if err := a.dressPosts(ctx, PostViewer{Lang: lang}, ps, false); err != nil {
		return nil, err
	}
	out.Posts = postsOf(ps)
	err = a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM posts p JOIN post_groups pg ON pg.post_id = p.id AND pg.group_id = $1
			WHERE p.status = 'published' AND p.publish_at <= now()),
		(SELECT count(*) FROM group_perks x WHERE $1 = ANY(x.group_ids) AND x.status = 'active')`, g.ID).Scan(&out.GroupPosts, &out.Perks)
	if err != nil {
		return nil, err
	}
	out.Picks, err = livePicks(ctx, a.DB, g.ID)
	return out, err
}
