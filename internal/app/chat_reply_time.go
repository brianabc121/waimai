package app

import (
	"context"
	"math"
	"sort"
	"sync"
	"time"
)

// How soon a store usually answers, "通常 5 分钟内回复" over its chat
// (docs/IM_UX_DESIGN.md §6.3, Q17): the median, over the last 30 days, of
// the time from a customer's message sent while the store was open to the
// first answer a member of staff wrote (the assistant and the automatic
// answer do not count). With fewer than 10 such messages nothing is said,
// and only three steps are: within minutes, within an hour, within hours.
// The store can turn it off.

const (
	replyTimeSamples = 10
	replyTimeDays    = 30
	replyTimeRows    = 2000 // the latest ones are enough
	replyTimeKeep    = time.Hour
)

// The steps: ReplyIn is one of these, or "" for nothing to say.
const (
	ReplyInMinutes = "minutes" // within 10 minutes
	ReplyInHour    = "hour"    // within an hour
	ReplyInHours   = "hours"
)

type replyTimeKept struct {
	tier string
	at   time.Time
}

// replyTimes keeps each store's step an hour: it changes slowly.
var replyTimes sync.Map

// replyTier is the step of a median wait.
func replyTier(median time.Duration) string {
	switch {
	case median <= 10*time.Minute:
		return ReplyInMinutes
	case median <= time.Hour:
		return ReplyInHour
	default:
		return ReplyInHours
	}
}

// replyMedian is the median of the waits, and whether there were enough.
// A message never answered counts as a long wait once an hour has passed,
// and not yet before that.
func replyMedian(waits []time.Duration) (time.Duration, bool) {
	if len(waits) < replyTimeSamples {
		return 0, false
	}
	s := append([]time.Duration(nil), waits...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	n := len(s)
	if n%2 == 1 {
		return s[n/2], true
	}
	a, b := s[n/2-1], s[n/2]
	if a == math.MaxInt64 || b == math.MaxInt64 {
		return math.MaxInt64, true
	}
	return (a + b) / 2, true
}

// chatReplyIn is the step shown over the store's chat, "" when there is
// none to show.
func (a *App) chatReplyIn(ctx context.Context, b *Branch) (string, error) {
	if v, ok := replyTimes.Load(b.ID); ok && time.Since(v.(replyTimeKept).at) < replyTimeKeep {
		return v.(replyTimeKept).tier, nil
	}
	tier, err := a.replyInNow(ctx, b)
	if err != nil {
		return "", err
	}
	replyTimes.Store(b.ID, replyTimeKept{tier: tier, at: time.Now()})
	return tier, nil
}

func (a *App) replyInNow(ctx context.Context, b *Branch) (string, error) {
	var on bool
	if err := a.DB.QueryRow(ctx, `SELECT chat_reply_time FROM branches WHERE id=$1`, b.ID).Scan(&on); err != nil || !on {
		return "", err
	}
	// the first of each run of the customer's messages, and the first
	// answer of a member of staff after it
	rows, err := a.DB.Query(ctx, `SELECT x.sent_at, (SELECT min(r.sent_at) FROM chat_messages r WHERE r.thread_id=x.thread_id AND r.id > x.id
			AND r.sender='store' AND r.staff_user_id IS NOT NULL AND NOT r.bot)
		FROM (SELECT m.id, m.thread_id, m.sent_at, m.sender, lag(m.sender) OVER (PARTITION BY m.thread_id ORDER BY m.id) AS prev
			FROM chat_messages m JOIN chat_threads t ON t.id=m.thread_id
				-- the platform's accounts never count in it (docs/OPS_API_DESIGN.md YY51)
				JOIN customers rc ON rc.id = t.customer_id AND rc.ops_at IS NULL
			WHERE t.branch_id=$1 AND m.sent_at > now() - make_interval(days => $2)) x
		WHERE x.sender='customer' AND x.prev IS DISTINCT FROM 'customer'
		ORDER BY x.id DESC LIMIT $3`, b.ID, replyTimeDays, replyTimeRows)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var waits []time.Duration
	now := time.Now()
	for rows.Next() {
		var asked time.Time
		var answered *time.Time
		if err := rows.Scan(&asked, &answered); err != nil {
			return "", err
		}
		if !b.isOpen(asked) {
			continue // written while the store was closed
		}
		switch {
		case answered != nil:
			waits = append(waits, answered.Sub(asked))
		case now.Sub(asked) > time.Hour:
			waits = append(waits, math.MaxInt64)
		}
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	median, ok := replyMedian(waits)
	if !ok {
		return "", nil
	}
	return replyTier(median), nil
}
