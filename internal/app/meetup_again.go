package app

// Held again and every week (docs/MEETUP_DESIGN.md HZ38, HZ39): a meetup
// over or called off is held again by its host with a new time; those who
// were going are told, once a week a host at most, unless they said no
// more. A meetup every week is a series: a week before each start the clock
// makes the next one as the last was, each with its own list; its host
// skips a week or stops it.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	// meetupWeeksMax: a series is so many weeks at most (HZ39)
	meetupWeeksMax = 12
	// meetupSeriesAhead: the next of a series is made so long before it starts
	meetupSeriesAhead = 7 * 24 * time.Hour
	// meetupAgainEvery: one "又办了" a host to each so often (HZ38)
	meetupAgainEvery = 7 * 24 * time.Hour
)

var errMeetupAgain = Err(http.StatusConflict, "MEETUP_AGAIN", "hold again one of yours that is over or called off")

// meetupWeek is the week of a series a meetup is.
type meetupWeek struct {
	seriesID int64
	no       int
}

// againOf checks the one held again: the host's, and over.
func againOf(ctx context.Context, tx pgx.Tx, customerID, id int64) error {
	m, err := loadMeetup(ctx, tx, id, false)
	if err == errMeetupNotFound {
		return errMeetupAgain
	}
	if err != nil {
		return err
	}
	if m.HostKind != "customer" || m.CustomerID != customerID || (m.Status != "done" && m.Status != "cancelled") {
		return errMeetupAgain
	}
	return nil
}

// errSeriesMoved: the week being made is not to be made any more.
var errSeriesMoved = errors.New("the series was stopped or the week skipped meanwhile")

// meetupMade is what a new meetup has more (CreateMeetup): its group, the
// one it is held again from, its series.
func (a *App) meetupMade(ctx context.Context, tx pgx.Tx, customerID, id int64, in *MeetupIn) error {
	switch {
	case in.series != nil:
		// as it is now: its host may have skipped this week or stopped the
		// series while the week was being read (review d70f746 B47a-28)
		s, err := loadSeries(ctx, tx, in.series.seriesID, true)
		if err != nil {
			return err
		}
		if k, _ := s.next(); k != in.series.no || s.skipped(k) {
			return errSeriesMoved
		}
		if _, err := tx.Exec(ctx, `UPDATE meetups SET series_id=$2, series_no=$3 WHERE id=$1`, id, in.series.seriesID, in.series.no); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE meetup_series SET done = greatest(done, $2) WHERE id=$1`, in.series.seriesID, in.series.no); err != nil {
			return err
		}
	case in.Weeks >= 2:
		var sid int64
		if err := tx.QueryRow(ctx, `INSERT INTO meetup_series (customer_id, weeks) VALUES ($1, $2) RETURNING id`, customerID, in.Weeks).Scan(&sid); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE meetups SET series_id=$2, series_no=1 WHERE id=$1`, id, sid); err != nil {
			return err
		}
	}
	if in.AgainOf != 0 {
		if _, err := tx.Exec(ctx, `UPDATE meetups SET again_of=$2 WHERE id=$1`, id, in.AgainOf); err != nil {
			return err
		}
	}
	if in.Group != nil && *in.Group {
		m, err := loadMeetup(ctx, tx, id, true)
		if err != nil {
			return err
		}
		return a.openMeetupGroup(ctx, tx, m, 0)
	}
	return nil
}

// meetupAgainTell tells those going to the one it is held again from (HZ38),
// once it is out: not those who said no more of this host, nor those told by
// this host in the last week, nor one of a pair who blocked the other. Its host and those in it already are not told.
func (a *App) meetupAgainTell(ctx context.Context, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE meetups SET told = array_append(told, 'again') WHERE id=$1 AND NOT ('again' = ANY(told))`, id)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		m, err := loadMeetup(ctx, tx, id, false)
		if err != nil {
			return err
		}
		if !m.live() || m.AgainOf == 0 || m.Audience != "public" && m.Audience != "link" {
			return nil
		}
		rows, err := tx.Query(ctx, `SELECT x.customer_id FROM meetup_people x
			WHERE x.meetup_id=$1 AND x.status='going' AND x.customer_id <> $3
				AND NOT EXISTS (SELECT 1 FROM meetup_people y WHERE y.meetup_id=$2 AND y.customer_id = x.customer_id)
				AND NOT EXISTS (SELECT 1 FROM customer_blocks k WHERE (k.customer_id = x.customer_id AND k.blocked_id = $3)
					OR (k.customer_id = $3 AND k.blocked_id = x.customer_id))
				AND NOT EXISTS (SELECT 1 FROM meetup_again_off o WHERE o.customer_id = x.customer_id AND o.host_kind='customer' AND o.host_id=$3)
				AND NOT EXISTS (SELECT 1 FROM meetup_again_told t WHERE t.customer_id = x.customer_id AND t.host_kind='customer' AND t.host_id=$3
					AND t.told_at > now() - make_interval(secs => $4))
			ORDER BY x.customer_id`, m.AgainOf, m.ID, m.CustomerID, meetupAgainEvery.Seconds())
		if err != nil {
			return err
		}
		to, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil || len(to) == 0 {
			return err
		}
		faces, err := customerFaces(ctx, tx, []int64{m.CustomerID})
		if err != nil {
			return err
		}
		host := faces[m.CustomerID].Name
		says := strings.ReplaceAll(host, "%", "%%")
		for _, c := range to {
			if _, err := tx.Exec(ctx, `INSERT INTO meetup_again_told (customer_id, host_kind, host_id) VALUES ($1, 'customer', $2)
				ON CONFLICT (customer_id, host_kind, host_id) DO UPDATE SET told_at=now()`, c, m.CustomerID); err != nil {
				return err
			}
		}
		return tellMeetupWith(ctx, tx, m.ID, nil, "meetup.again", says+"又办了：%s", says+" holds it again: %s",
			map[string]string{"host": host}, to...)
	})
}

// SetMeetupAgainOff is "不再收到 TA 又办活动的通知" (HZ38), on the page of one
// held again.
func (a *App) SetMeetupAgainOff(ctx context.Context, customerID, id int64, off bool) error {
	m, err := loadMeetup(ctx, a.DB, id, false)
	if err != nil {
		return err
	}
	if m.HostKind != "customer" || m.CustomerID == customerID {
		return errMeetupNotFound
	}
	if off {
		_, err = a.DB.Exec(ctx, `INSERT INTO meetup_again_off (customer_id, host_kind, host_id) VALUES ($1, 'customer', $2) ON CONFLICT DO NOTHING`,
			customerID, m.CustomerID)
		return err
	}
	_, err = a.DB.Exec(ctx, `DELETE FROM meetup_again_off WHERE customer_id=$1 AND host_kind='customer' AND host_id=$2`, customerID, m.CustomerID)
	return err
}

// MeetupSeries is a meetup's series as its host sees it (HZ39).
type MeetupSeries struct {
	No    int `json:"no"`
	Weeks int `json:"weeks"`
	// Next: the next week's start, not made yet, and its number; Skipped: the host skips it
	Next    *time.Time `json:"next,omitempty"`
	NextNo  int        `json:"next_no,omitempty"`
	Skipped bool       `json:"skipped,omitempty"`
	Stopped bool       `json:"stopped,omitempty"`
}

type seriesRow struct {
	id, customerID int64
	weeks, done    int
	skips          []int32
	stopped        *time.Time
	// the last made of it
	lastID     int64
	lastNo     int
	lastStarts time.Time
	tz         string
}

func loadSeries(ctx context.Context, q Querier, id int64, lock bool) (*seriesRow, error) {
	sql := `SELECT s.id, s.customer_id, s.weeks, s.done, s.skips, s.stopped_at, l.id, l.series_no, l.starts_at, l.tz
		FROM meetup_series s JOIN LATERAL (SELECT x.id, x.series_no, x.starts_at, x.tz FROM meetups x WHERE x.series_id = s.id
			ORDER BY x.series_no DESC LIMIT 1) l ON true WHERE s.id=$1`
	if lock {
		sql += ` FOR UPDATE OF s`
	}
	var s seriesRow
	err := q.QueryRow(ctx, sql, id).Scan(&s.id, &s.customerID, &s.weeks, &s.done, &s.skips, &s.stopped, &s.lastID, &s.lastNo, &s.lastStarts, &s.tz)
	if isNoRows(err) {
		return nil, errMeetupNotFound
	}
	return &s, err
}

// next is the week to come and its start; 0 when the series is through. A
// week on is the same hour on the clock where it is held, when the clocks
// change there too (review d70f746 B47a-29).
func (s *seriesRow) next() (int, time.Time) {
	if s.stopped != nil || s.done >= s.weeks {
		return 0, time.Time{}
	}
	k := s.done + 1
	last := s.lastStarts
	if loc, err := time.LoadLocation(s.tz); err == nil && s.tz != "" {
		last = last.In(loc)
	}
	return k, last.AddDate(0, 0, 7*(k-s.lastNo))
}

func (s *seriesRow) skipped(k int) bool { return slices.Contains(s.skips, int32(k)) }

// seriesOf is the series of a meetup, as its host sees it.
func seriesOf(ctx context.Context, q Querier, m *meetupRow) (*MeetupSeries, error) {
	if m.SeriesID == 0 {
		return nil, nil
	}
	s, err := loadSeries(ctx, q, m.SeriesID, false)
	if err != nil {
		return nil, err
	}
	out := &MeetupSeries{No: m.SeriesNo, Weeks: s.weeks, Stopped: s.stopped != nil}
	if k, t := s.next(); k > 0 {
		out.Next, out.NextNo, out.Skipped = &t, k, s.skipped(k)
	}
	return out, nil
}

// MeetupSeriesDo is its host skipping the next week, taking the skip back,
// or stopping the series (HZ39); any meetup of it says which.
func (a *App) MeetupSeriesDo(ctx context.Context, customerID, id int64, do string) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := loadMeetup(ctx, tx, id, false)
		if err != nil {
			return err
		}
		if m.HostKind != "customer" || m.CustomerID != customerID {
			return errMeetupNotHost
		}
		if m.SeriesID == 0 {
			return errMeetupNotFound
		}
		s, err := loadSeries(ctx, tx, m.SeriesID, true)
		if err != nil {
			return err
		}
		k, _ := s.next()
		switch do {
		case "stop":
			_, err = tx.Exec(ctx, `UPDATE meetup_series SET stopped_at=now() WHERE id=$1 AND stopped_at IS NULL`, s.id)
		case "skip", "unskip":
			if k == 0 {
				return Err(http.StatusConflict, "MEETUP_SERIES_DONE", "no more weeks to come")
			}
			if do == "skip" {
				_, err = tx.Exec(ctx, `UPDATE meetup_series SET skips = array_append(skips, $2::int) WHERE id=$1 AND NOT ($2::int = ANY(skips))`, s.id, k)
			} else {
				_, err = tx.Exec(ctx, `UPDATE meetup_series SET skips = array_remove(skips, $2::int) WHERE id=$1`, s.id, k)
			}
		default:
			return ErrValidation("skip, unskip or stop")
		}
		return err
	})
}

// meetupSeriesDue: series whose next week starts within a week (by the
// clock where it is held, as next says).
const meetupSeriesDue = `SELECT s.id FROM meetup_series s JOIN LATERAL (SELECT m.series_no, m.starts_at AT TIME ZONE ` + meetupTZ + ` AS starts,
			` + meetupTZ + ` AS tz FROM meetups m WHERE m.series_id = s.id ORDER BY m.series_no DESC LIMIT 1) l ON true
	WHERE s.stopped_at IS NULL AND s.done < s.weeks
		AND (l.starts + make_interval(days => 7 * (s.done + 1 - l.series_no))) AT TIME ZONE l.tz <= now() + interval '7 days'
	ORDER BY s.id LIMIT $1`

// meetupSeriesNext makes the next week of a series as its last was (HZ39),
// or passes over a week its host skipped. A week the host may not hold now
// (too many open, paused) is passed over and the host told why.
func (a *App) meetupSeriesNext(ctx context.Context, id int64) error {
	s, err := loadSeries(ctx, a.DB, id, false)
	if err != nil {
		return err
	}
	k, starts := s.next()
	if k == 0 || time.Until(starts) > meetupSeriesAhead {
		return nil
	}
	if s.skipped(k) {
		_, err := a.DB.Exec(ctx, `UPDATE meetup_series SET done = greatest(done, $2) WHERE id=$1`, s.id, k)
		return err
	}
	in, err := a.meetupInOf(ctx, s.lastID)
	if err != nil {
		return err
	}
	in.StartsAt, in.NotesOK, in.series = starts, true, &meetupWeek{seriesID: s.id, no: k}
	// what its host sent anyway the first time is not asked of the clock;
	// words looked at first still are (review d70f746 B47a-26)
	in.Anyway = true
	made, err := a.CreateMeetup(ctx, s.customerID, *in, fmt.Sprintf("meetup-series-%d-%d", s.id, k))
	if errors.Is(err, errSeriesMoved) {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		// passed over: the host hears why, the series goes on
		return a.inTx(ctx, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE meetup_series SET done = greatest(done, $2) WHERE id=$1`, s.id, k); err != nil {
				return err
			}
			return tellMeetupWith(ctx, tx, s.lastID, nil, "meetup.series_failed", "下一场没能自动开：%s", "The next week could not be set up: %s",
				map[string]string{"code": e.Code}, s.customerID)
		})
	}
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		// nobody signs up to it before the platform looked (review d70f746 B47a-38)
		if made.Status == "review" {
			return tellMeetup(ctx, tx, made.ID, nil, "meetup.series_review", "下一场在等平台看过，通过后开始报名：%s",
				"The next week waits for the platform's look, then opens: %s", s.customerID)
		}
		return tellMeetup(ctx, tx, made.ID, nil, "meetup.series_made", "下一场开始报名了：%s", "The next week is open: %s", s.customerID)
	})
}

// meetupInOf is a meetup as the host's form would send it again: the next
// of a series is the last one a week on.
func (a *App) meetupInOf(ctx context.Context, id int64) (*MeetupIn, error) {
	m, err := loadMeetup(ctx, a.DB, id, false)
	if err != nil {
		return nil, err
	}
	in := &MeetupIn{Title: m.Title, Intro: m.Intro, Category: m.Category, Lang: m.Lang,
		Minutes: int(m.EndsAt.Sub(m.StartsAt).Minutes()), CloseMinutes: int(m.StartsAt.Sub(m.ClosesAt).Minutes()),
		PlaceKind: m.PlaceKind, PlaceName: m.PlaceName, PlaceLine: m.PlaceLine, StoreBrand: m.AtBrandID,
		MaxPeople: m.MaxPeople, PlusMax: m.PlusMax, Approve: m.Approve, Questions: m.Questions,
		FeeKind: m.FeeKind, FeeText: m.FeeText, Audience: m.Audience, ListShown: &m.ListShown, Checkin: &m.Checkin, Group: &m.GroupOn,
		GroupAsk: &m.GroupAsk, GroupHours: m.GroupHours}
	if m.PlaceKind != "store" {
		in.At = &LatLng{m.Lat, m.Lng}
	}
	for _, p := range m.Photos {
		in.Photos = append(in.Photos, PostPhoto{URL: p.URL, W: p.W, H: p.H})
	}
	// the fewest its host asked for, not the number "就这些人，去！" made of
	// it that week (review d70f746 B47a-27)
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(p.body, ''), coalesce(p.plaza = 'in', false), coalesce(m.min_own, m.min_people)
		FROM meetups m LEFT JOIN posts p ON p.id = m.post_id WHERE m.id=$1`, id).Scan(&in.Words, &in.ToFeed, &in.MinPeople); err != nil {
		return nil, err
	}
	if m.Audience == "groups" {
		rows, err := a.DB.Query(ctx, `SELECT group_id FROM meetup_groups WHERE meetup_id=$1 ORDER BY group_id`, id)
		if err != nil {
			return nil, err
		}
		if in.Groups, err = pgx.CollectRows(rows, pgx.RowTo[int64]); err != nil {
			return nil, err
		}
	}
	return in, nil
}

// meetupPageMore is what the page says of its group, its series and the
// "又办了" off switch, for the one looking.
func (a *App) meetupPageMore(ctx context.Context, m *meetupRow, s *meetupSeen, viewer int64, out *MeetupPage) error {
	out.GroupOn = m.GroupOn
	if m.GroupOn || s.host {
		out.GroupAsk, out.GroupHours = m.GroupAsk, m.GroupHours
	}
	if m.GroupOn {
		var gid int64
		var pre int
		err := a.DB.QueryRow(ctx, `SELECT g.id, g.members, (SELECT count(*) FROM chat_group_members x WHERE x.group_id = g.id AND x.left_at IS NULL
				AND x.meetup_until IS NOT NULL)
			FROM chat_groups g WHERE g.meetup_id=$1 AND g.status='active' AND g.meetup_state IN ('live', 'keep')`, m.ID).Scan(&gid, &out.GroupMembers, &pre)
		if err != nil && !isNoRows(err) {
			return err
		}
		out.GroupLive, out.GroupPre, out.GroupFull = gid != 0, pre, pre >= max(m.MaxPeople, meetupPreMin)
		if gid != 0 && viewer != 0 {
			mb, err := loadMember(ctx, a.DB, gid, viewer)
			if err != nil {
				return err
			}
			switch {
			case mb.in():
				out.GroupID, out.MyGroup = gid, "in"
				if mb.MeetupUntil != nil {
					out.MyGroup, out.GroupUntil = "pre", mb.MeetupUntil
				}
			case mb != nil && (mb.LeftHow == "meetup_pre" || mb.LeftHow == "removed" || mb.LeftHow == "banned"):
				out.MyGroup = "out"
			}
			if out.MyGroup == "" {
				var asked bool
				if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM group_join_requests WHERE group_id=$1 AND customer_id=$2 AND status='pending')`,
					gid, viewer).Scan(&asked); err != nil {
					return err
				}
				if asked {
					out.MyGroup = "asked"
				}
			}
			if s.host {
				rules, err := a.ownRules(ctx)
				if err != nil {
					return err
				}
				if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM group_join_requests WHERE group_id=$1 AND status='pending'
					AND created_at > now() - make_interval(hours => $2)`, gid, rules.RequestHours).Scan(&out.GroupAsks); err != nil {
					return err
				}
			}
		}
	}
	if m.SeriesID != 0 {
		out.SeriesNo = m.SeriesNo
		if err := a.DB.QueryRow(ctx, `SELECT weeks FROM meetup_series WHERE id=$1`, m.SeriesID).Scan(&out.Weeks); err != nil {
			return err
		}
		if s.host {
			ser, err := seriesOf(ctx, a.DB, m)
			if err != nil {
				return err
			}
			out.Series = ser
		}
	}
	if m.AgainOf != 0 && m.HostKind == "customer" && viewer != 0 && !s.host {
		var off bool
		if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM meetup_again_off WHERE customer_id=$1 AND host_kind='customer' AND host_id=$2)`,
			viewer, m.CustomerID).Scan(&off); err != nil {
			return err
		}
		out.AgainOff = &off
	}
	return nil
}
