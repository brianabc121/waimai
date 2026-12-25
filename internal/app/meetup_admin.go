package app

// The platform's tab "活动" in the community desk (docs/MEETUP_DESIGN.md
// §11): the meetups waiting for a look, those reported, all; a meetup's own
// case is its post's (taken down there, kept out of the plaza there), so
// here is the list, the rules, the countries' switches and keeping a host
// from holding meetups.

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// AdminMeetup is one row of the tab.
type AdminMeetup struct {
	MeetupCard
	Intro      string    `json:"intro"`
	PostID     int64     `json:"post_id"`
	PostStatus string    `json:"post_status"`
	PostOut    bool      `json:"post_out"`
	Country    string    `json:"country"`
	CreatedAt  time.Time `json:"created_at"`
	EndWhy     string    `json:"end_why,omitempty"`
	EndNote    string    `json:"end_note,omitempty"`
	LateCancel bool      `json:"late_cancel,omitempty"`
	// its post's open case, why, and how much it was reported
	CaseID  int64    `json:"case_id,omitempty"`
	Sources []string `json:"sources"`
	Reports float64  `json:"reports"`
	// the host's record: taken down in 90 days, kept from meetups until
	HostRemoved  int        `json:"host_removed"`
	BlockedUntil *time.Time `json:"blocked_until,omitempty"`
}

// AdminMeetupList is a page of the tab.
type AdminMeetupList struct {
	Meetups []*AdminMeetup `json:"meetups"`
	More    bool           `json:"more"`
	// how many wait for a look, and are reported (the tabs' numbers)
	Review   int `json:"review"`
	Reported int `json:"reported"`
	// NoShows: those marked 没来 who said why, waiting for the platform (HZ35)
	NoShows int `json:"noshows"`
}

// AdminMeetups lists the tab: review (its post waits), reported (an open
// case a report opened), live, all; Q looks in the title, the host's
// handle and the code.
func (a *App) AdminMeetups(ctx context.Context, tab, q, country string, offset int) (*AdminMeetupList, error) {
	if offset < 0 || offset > 5000 {
		return nil, ErrValidation("offset out of range")
	}
	args := []any{}
	arg := func(v any) string { args = append(args, v); return fmt.Sprintf("$%d", len(args)) }
	where := `true`
	switch tab {
	case "", "review":
		where = `p.status IN ('pending', 'checking') AND m.status IN ('open', 'on')`
	case "reported":
		where = `EXISTS (SELECT 1 FROM moderation_cases c WHERE c.target_kind = 'post' AND c.target_id = m.post_id AND c.status = 'open'
			AND 'report' = ANY(c.sources))`
	case "live":
		where = `m.status IN ('open', 'on') AND m.ends_at > now()`
	case "all":
	default:
		return nil, ErrValidation("review, reported, live or all")
	}
	if cc := strings.ToUpper(strings.TrimSpace(country)); cc != "" {
		where += ` AND m.country_code = ` + arg(cc)
	}
	// a handle is shown, and pasted, with its @ (review d70f746 F20-31)
	if s := strings.TrimPrefix(strings.TrimSpace(q), "@"); s != "" {
		like := "%" + strings.ReplaceAll(strings.ReplaceAll(s, "%", ""), "_", "") + "%"
		p := arg(like)
		where += ` AND (m.title ILIKE ` + p + ` OR m.code = upper(` + arg(s) + `) OR EXISTS (SELECT 1 FROM community_profiles cp
			WHERE cp.customer_id = m.customer_id AND cp.handle = ` + arg(s) + `))`
	}
	rows, err := a.DB.Query(ctx, `SELECT `+meetupCols+meetupFrom+` WHERE `+where+` ORDER BY m.created_at DESC, m.id DESC`+
		fmt.Sprintf(` LIMIT %d OFFSET %d`, meetupPageSize+1, offset), args...)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, scanMeetup)
	if err != nil {
		return nil, err
	}
	out := &AdminMeetupList{Meetups: []*AdminMeetup{}}
	if len(list) > meetupPageSize {
		list, out.More = list[:meetupPageSize], true
	}
	if out.Meetups, err = a.adminMeetupRows(ctx, list); err != nil {
		return nil, err
	}
	if err := a.DB.QueryRow(ctx, `SELECT
			(SELECT count(*) FROM meetups m JOIN posts p ON p.id = m.post_id WHERE p.status IN ('pending', 'checking') AND m.status IN ('open', 'on')),
			(SELECT count(*) FROM meetups m WHERE EXISTS (SELECT 1 FROM moderation_cases c WHERE c.target_kind = 'post' AND c.target_id = m.post_id
				AND c.status = 'open' AND 'report' = ANY(c.sources))),
			(SELECT count(*) FROM meetup_people WHERE noshow_state = 'said')`).Scan(&out.Review, &out.Reported, &out.NoShows); err != nil {
		return nil, err
	}
	return out, nil
}

// adminMeetupRows are the platform's rows of these meetups: each with its
// post's open case and its host's record.
func (a *App) adminMeetupRows(ctx context.Context, list []*meetupRow) ([]*AdminMeetup, error) {
	cards := make([]*MeetupCard, len(list))
	for i, m := range list {
		cards[i] = m.card()
		cards[i].PlaceName = m.PlaceName
	}
	if err := dressMeetupCards(ctx, a.DB, list, cards, 0); err != nil {
		return nil, err
	}
	out := []*AdminMeetup{}
	for i, m := range list {
		r := &AdminMeetup{MeetupCard: *cards[i], Intro: m.Intro, PostID: m.PostID, PostStatus: m.PostStatus, PostOut: m.PostOut,
			Country: m.Country, CreatedAt: m.CreatedAt, EndWhy: m.EndWhy, EndNote: m.EndNote, LateCancel: m.LateCancel, Sources: []string{}}
		err := a.DB.QueryRow(ctx, `SELECT id, sources, report_score FROM moderation_cases WHERE target_kind = 'post' AND target_id = $1 AND status = 'open'`,
			m.PostID).Scan(&r.CaseID, &r.Sources, &r.Reports)
		if err != nil && !isNoRows(err) {
			return nil, err
		}
		if m.HostKind == "customer" {
			if err := a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM meetups WHERE customer_id=$1 AND status='removed' AND ended_at > now() - interval '90 days'),
					(SELECT meetup_blocked_until FROM community_profiles WHERE customer_id=$1)`, m.CustomerID).Scan(&r.HostRemoved, &r.BlockedUntil); err != nil {
				return nil, err
			}
		}
		out = append(out, r)
	}
	return out, nil
}

// AdminMeetupPage is one meetup as the platform sees it: its page with all
// in it, and its row, so that the host's state and the case are there
// wherever the meetup was opened from (review d70f746 F20-12).
type AdminMeetupPage struct {
	*MeetupPage
	Row *AdminMeetup `json:"row"`
}

// AdminMeetupOf reads one meetup for the platform.
func (a *App) AdminMeetupOf(ctx context.Context, id int64) (*AdminMeetupPage, error) {
	pg, err := a.MeetupByID(ctx, CardViewer{Kind: "platform"}, id, "zh")
	if err != nil {
		return nil, err
	}
	m, err := loadMeetup(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	rows, err := a.adminMeetupRows(ctx, []*meetupRow{m})
	if err != nil {
		return nil, err
	}
	return &AdminMeetupPage{MeetupPage: pg, Row: rows[0]}, nil
}

// meetupForever is "for good" of a host kept from holding meetups.
var meetupForever = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)

// BlockMeetupHost keeps the host of a meetup from holding meetups for so
// many days (-1: for good, 0: no longer): what they hold now goes on.
func (a *App) BlockMeetupHost(ctx context.Context, actor AdminActor, meetupID int64, days int, note string) error {
	if days < -1 || days > 365 {
		return ErrValidation("1 to 365 days, -1 for good, 0 to lift it")
	}
	note = strings.TrimSpace(note)
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var host *int64
		err := tx.QueryRow(ctx, `SELECT customer_id FROM meetups WHERE id=$1`, meetupID).Scan(&host)
		if isNoRows(err) {
			return errMeetupNotFound
		}
		if err != nil {
			return err
		}
		if host == nil {
			return Err(http.StatusConflict, "MEETUP_STORE_HOST", "a store's meetups are the store's business")
		}
		var until any
		switch {
		case days == -1:
			// for good: a day no meetup reaches (a timestamptz of infinity does not scan into time.Time)
			until = meetupForever
		case days > 0:
			until = time.Now().Add(time.Duration(days) * 24 * time.Hour)
		}
		if _, err := tx.Exec(ctx, `UPDATE community_profiles SET meetup_blocked_until=$2::timestamptz WHERE customer_id=$1`, *host, until); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "meetup.block_host", "customer", *host, map[string]any{"meetup_id": meetupID, "days": days, "note": note})
	})
}
