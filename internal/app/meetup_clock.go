package app

// The meetups' clock (docs/MEETUP_DESIGN.md HZ19–HZ23, HZ54, HZ57): at the
// deadline it is on, or called off for too few; those still waiting are
// told; the evening before and two hours before, those going are reminded;
// once over it is done; one whose post the platform took down ends, its
// people are told, and a host it happened to twice holds none for a while.
// The hosts' answers are forgotten 90 days after (§13).

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// meetupsPerTick: so many meetups are looked at in one tick, for each step
const meetupsPerTick = 50

// meetupTZ is a meetup's (m) clock in SQL.
const meetupTZ = `coalesce(nullif(m.tz, ''), 'UTC')`

// RunMeetupClock is one tick of the clock; it returns how many it changed.
// One it cannot do holds up none of the others: it says so when all are
// done (review d70f746 B47a-39, B47b-1).
func (a *App) RunMeetupClock(ctx context.Context) (int, error) {
	n := 0
	steps := []struct {
		sql string
		do  func(context.Context, int64) error
	}{
		// the platform took its post down, or it is gone with its writer, or
		// with its store
		{`SELECT m.id FROM meetups m LEFT JOIN posts p ON p.id = m.post_id LEFT JOIN branches b ON b.id = m.branch_id
			WHERE m.status IN ('open', 'on') AND (p.id IS NULL OR p.status IN ('removed', 'deleted') OR b.deleted_at IS NOT NULL)
			ORDER BY m.id LIMIT $1`, a.meetupTakenDown},
		// the deadline came
		{`SELECT m.id FROM meetups m WHERE m.status IN ('open', 'on') AND m.closes_at <= now() AND NOT ('closed' = ANY(m.told))
			ORDER BY m.closes_at LIMIT $1`, a.closeMeetup},
		// the evening before at eight (made before then), two hours before.
		// Only while it is the day before there: one moved to today, or a
		// clock that stood still, does not say "tomorrow" of today (review
		// d70f746 B47a-30)
		{`SELECT m.id FROM meetups m WHERE m.status IN ('open', 'on') AND m.starts_at > now() + interval '2 hours' AND NOT ('eve' = ANY(m.told))
			AND ((m.starts_at AT TIME ZONE ` + meetupTZ + `)::date - 1 + time '20:00') AT TIME ZONE ` + meetupTZ + ` <= now()
			AND (now() AT TIME ZONE ` + meetupTZ + `)::date < (m.starts_at AT TIME ZONE ` + meetupTZ + `)::date
			AND m.created_at < ((m.starts_at AT TIME ZONE ` + meetupTZ + `)::date - 1 + time '20:00') AT TIME ZONE ` + meetupTZ + `
			ORDER BY m.starts_at LIMIT $1`, a.meetupEve},
		{`SELECT m.id FROM meetups m WHERE m.status IN ('open', 'on') AND m.starts_at > now() AND m.starts_at <= now() + interval '2 hours'
			AND NOT ('soon' = ANY(m.told)) AND m.created_at < m.starts_at - interval '2 hours' ORDER BY m.starts_at LIMIT $1`, a.meetupSoon},
		// over
		{`SELECT m.id FROM meetups m WHERE m.status IN ('open', 'on') AND m.ends_at <= now() ORDER BY m.ends_at LIMIT $1`, a.meetupDone},
		// held again, out now: those of the last one are told (HZ38)
		{`SELECT m.id FROM meetups m JOIN posts p ON p.id = m.post_id WHERE m.again_of IS NOT NULL AND m.status IN ('open', 'on')
			AND p.status = 'published' AND NOT ('again' = ANY(m.told)) ORDER BY m.id LIMIT $1`, a.meetupAgainTell},
		// every week: the next a week before it starts (HZ39)
		{meetupSeriesDue, a.meetupSeriesNext},
		// a class's seats moved: its group follows (HZ89)
		{`SELECT DISTINCT x.meetup_id FROM meetup_people x WHERE x.group_due ORDER BY x.meetup_id LIMIT $1`, a.classGroupSync},
	}
	var failed []error
	// a weekly one the platform took a week of down, over or to come, is not
	// made again as it was (HZ39)
	if _, err := a.DB.Exec(ctx, `UPDATE meetup_series s SET stopped_at=now() FROM meetups m JOIN posts p ON p.id = m.post_id
		WHERE m.series_id = s.id AND s.stopped_at IS NULL AND p.status = 'removed'`); err != nil {
		return n, err
	}
	for _, s := range steps {
		rows, err := a.DB.Query(ctx, s.sql, meetupsPerTick)
		if err != nil {
			return n, err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return n, err
		}
		for _, id := range ids {
			if err := ctx.Err(); err != nil {
				return n, err
			}
			if err := s.do(ctx, id); err != nil {
				failed = append(failed, fmt.Errorf("meetup %d: %w", id, err))
				continue
			}
			n++
		}
	}
	// the meetups' groups a week after (HZ42)
	m, err := a.meetupGroupsClock(ctx)
	n += m
	if err != nil {
		failed = append(failed, err)
	}
	// those in them before signing up, on their time (MEETUP_GROUP_DESIGN HZ81–HZ83)
	m, err = a.meetupPreClock(ctx)
	n += m
	if err != nil {
		failed = append(failed, err)
	}
	return n, errors.Join(failed...)
}

// ClearMeetupAnswers forgets the answers to hosts' questions 90 days after a
// meetup. With the worker's cleaning, not on each tick of the clock: it read
// everybody who ever signed up every five seconds
// (docs/PLAZA_CHANNELS_PERF_DESIGN.md SP6).
func (a *App) ClearMeetupAnswers(ctx context.Context) (int, error) {
	tag, err := a.DB.Exec(ctx, `UPDATE meetup_people x SET answers = NULL FROM meetups m
		WHERE m.id = x.meetup_id AND x.answers IS NOT NULL AND coalesce(m.ended_at, m.ends_at) < now() - make_interval(days => $1)`, meetupAnswersDays)
	return int(tag.RowsAffected()), err
}

// closeMeetup is its deadline (HZ9, HZ19, HZ21): those waiting for the host
// are not let in, those waiting for a place told there was none; then it is
// on when enough came, else called off.
func (a *App) closeMeetup(ctx context.Context, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := loadMeetup(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if !m.live() || m.ClosesAt.After(time.Now()) || slices.Contains(m.Told, "closed") {
			return nil
		}
		pending, err := setPeople(ctx, tx, id, "pending", "declined")
		if err != nil {
			return err
		}
		waiting, err := setPeople(ctx, tx, id, "wait", "missed")
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE meetups SET told = array_append(told, 'closed'), updated_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
		if err := tellMeetup(ctx, tx, id, nil, "meetup.declined", "报名没有通过：%s", "Your sign-up was not taken: %s", pending...); err != nil {
			return err
		}
		if err := tellMeetup(ctx, tx, id, nil, "meetup.missed", "候补没有补上：%s", "No place came free: %s", waiting...); err != nil {
			return err
		}
		// out of its group with it, whoever came in before signing up (HZ82)
		if err := a.meetupGroupSync(ctx, tx, id, slices.Concat(pending, waiting)...); err != nil {
			return err
		}
		if m.Status == "on" {
			return nil
		}
		// a class's closes as it starts, held whoever came: its seats are
		// the class's, with no fewest (HZ52)
		if m.ClassID != 0 {
			_, err := tx.Exec(ctx, `UPDATE meetups SET status='on', updated_at=now() WHERE id=$1`, id)
			return err
		}
		base := 0
		if m.HostKind == "customer" {
			base = 1
		}
		switch {
		case m.review():
			// the platform did not look at it in time, new or changed since:
			// those who signed up before hear it too, and why (review d70f746
			// B47a-15: ten going heard nothing)
			if _, err := tx.Exec(ctx, `UPDATE meetups SET status='cancelled', end_why='review', ended_at=now(), updated_at=now() WHERE id=$1`, id); err != nil {
				return err
			}
			if err := a.meetupGroupOff(ctx, tx, id, false); err != nil {
				return err
			}
			return tellMeetup(ctx, tx, id, []string{"going", "interested"}, "meetup.unread",
				"平台没来得及看完，活动取消了：%s", "The platform did not look at it in time; it was called off: %s")
		case m.Going <= base:
			// none but its host
			if _, err := tx.Exec(ctx, `UPDATE meetups SET status='cancelled', end_why='nobody', ended_at=now(), updated_at=now() WHERE id=$1`, id); err != nil {
				return err
			}
			if err := a.meetupGroupOff(ctx, tx, id, false); err != nil {
				return err
			}
			return tellMeetup(ctx, tx, id, []string{"interested"}, "meetup.nobody", "没有人报名，活动取消了：%s", "Nobody signed up; it was called off: %s")
		case m.MinPeople != nil && m.Going < *m.MinPeople:
			if _, err := tx.Exec(ctx, `UPDATE meetups SET status='cancelled', end_why='few', ended_at=now(), updated_at=now() WHERE id=$1`, id); err != nil {
				return err
			}
			if err := a.meetupGroupOff(ctx, tx, id, false); err != nil {
				return err
			}
			return tellMeetup(ctx, tx, id, []string{"going", "interested"}, "meetup.few_off",
				"没凑够人，活动取消了：%s", "Not enough came; it was called off: %s")
		}
		if _, err := tx.Exec(ctx, `UPDATE meetups SET status='on', updated_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
		return tellMeetup(ctx, tx, id, []string{"going", "interested"}, "meetup.on", "人凑齐了：%s", "It is on: %s")
	})
}

// setPeople moves those of a meetup in one status to another, and says who.
func setPeople(ctx context.Context, tx pgx.Tx, id int64, from, to string) ([]int64, error) {
	rows, err := tx.Query(ctx, `UPDATE meetup_people SET status=$3, by_clock=true, updated_at=now() WHERE meetup_id=$1 AND status=$2 RETURNING customer_id`, id, from, to)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}

func (a *App) meetupEve(ctx context.Context, id int64) error {
	return a.meetupRemind(ctx, id, "eve", []string{"going", "interested"}, "meetup.eve", "明天的活动：%s", "Tomorrow: %s")
}

func (a *App) meetupSoon(ctx context.Context, id int64) error {
	return a.meetupRemind(ctx, id, "soon", []string{"going"}, "meetup.soon", "两小时后开始：%s", "Starts in two hours: %s")
}

func (a *App) meetupRemind(ctx context.Context, id int64, mark string, states []string, key, zh, en string) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE meetups SET told = array_append(told, $2) WHERE id=$1 AND status IN ('open', 'on') AND NOT ($2 = ANY(told))`, id, mark)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return tellMeetup(ctx, tx, id, states, key, zh, en)
	})
}

// meetupDone: it is over (a meetup still open at its end had its deadline
// already); those who went are asked for photos (HZ37).
func (a *App) meetupDone(ctx context.Context, id int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE meetups SET status='done', ended_at=now(), updated_at=now() WHERE id=$1 AND status IN ('open', 'on') AND ends_at <= now()`, id)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		// those who went (checked in, or all going when it was held without
		// check-in) and its host: 晒一晒 (HZ37), when anyone went
		rows, err := tx.Query(ctx, `SELECT x.customer_id FROM meetup_people x JOIN meetups m ON m.id = x.meetup_id
			WHERE x.meetup_id=$1 AND `+wentSQL+` ORDER BY x.customer_id`, id)
		if err != nil {
			return err
		}
		went, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil || len(went) == 0 {
			return err
		}
		return tellMeetup(ctx, tx, id, nil, "meetup.after", "活动结束了，晒一晒照片吧：%s", "It is over. Share some photos: %s", went...)
	})
}

// meetupTakenDown ends a meetup whose post the platform took down (HZ57):
// all in it are told, with the rule; a host whose meetups were taken down
// so many times in 90 days holds none for a while (HZ54 ④). One whose post
// went with its writer is called off.
func (a *App) meetupTakenDown(ctx context.Context, id int64) error {
	mr, err := a.meetupRules(ctx)
	if err != nil {
		return err
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		m, err := loadMeetup(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if m.Status != "open" && m.Status != "on" {
			return nil
		}
		states := []string{"going", "pending", "wait", "interested"}
		if m.PostStatus != "removed" {
			if _, err := tx.Exec(ctx, `UPDATE meetups SET status='cancelled', end_why='host', ended_at=now(), updated_at=now() WHERE id=$1`, id); err != nil {
				return err
			}
			if err := a.meetupGroupOff(ctx, tx, id, false); err != nil {
				return err
			}
			return tellMeetup(ctx, tx, id, states, "meetup.cancelled", "活动取消了：%s", "The meetup was called off: %s")
		}
		var rule int
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT rule FROM moderation_actions WHERE target_kind='post' AND target_id=$1 ORDER BY id DESC LIMIT 1), 0)`,
			m.PostID).Scan(&rule); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE meetups SET status='removed', end_why='platform', ended_at=now(), updated_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
		if err := a.meetupGroupOff(ctx, tx, id, true); err != nil {
			return err
		}
		if err := tellMeetupRule(ctx, tx, id, states, rule); err != nil {
			return err
		}
		if m.HostKind != "customer" {
			return nil
		}
		var removed int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM meetups WHERE customer_id=$1 AND status='removed' AND ended_at > now() - interval '90 days'`,
			m.CustomerID).Scan(&removed); err != nil {
			return err
		}
		if removed < mr.RemovedMax {
			return nil
		}
		_, err = tx.Exec(ctx, `UPDATE community_profiles SET meetup_blocked_until = greatest(coalesce(meetup_blocked_until, now()), now() + make_interval(days => $2))
			WHERE customer_id=$1`, m.CustomerID, mr.BlockDays)
		return err
	})
}

// tellMeetupRule is "活动被平台取消了" with the rule it broke.
func tellMeetupRule(ctx context.Context, tx pgx.Tx, id int64, states []string, rule int) error {
	zh, en := "活动被平台取消了：%s", "The platform called the meetup off: %s"
	var more map[string]string
	if rule > 0 {
		zh += fmt.Sprintf("（社区规范第 %d 条）", rule)
		en += fmt.Sprintf(" (community rule %d)", rule)
		more = map[string]string{"rule": strconv.Itoa(rule)}
	}
	return tellMeetupWith(ctx, tx, id, states, "meetup.removed", zh, en, more)
}
