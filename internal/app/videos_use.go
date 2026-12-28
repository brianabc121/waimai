package app

import (
	"context"
	"fmt"
	"math"

	"github.com/jackc/pgx/v5"
)

// How much the long videos are used, and how well the sending goes
// (docs/PLAZA_VIDEO_DESIGN.md §12, §24): read once a week in the first month
// to set the numbers of the rules by.

// VideoUse is the videos of some days up to now.
type VideoUse struct {
	Days int `json:"days"`
	// begun, by whom; those still on their way, and given up by their
	// senders, are neither done nor failed
	Store     int     `json:"store"`
	Customer  int     `json:"customer"`
	Ready     int     `json:"ready"`
	Failed    int     `json:"failed"`
	Cancelled int     `json:"cancelled"`
	Active    int     `json:"active"`
	Hours     float64 `json:"hours"`      // of those that are ready
	SentBytes int64   `json:"sent_bytes"` // what was sent for them, what was sent again too
	// Kept is all there is now, however old: files, bytes, hours, and what
	// they cost a month at the object store
	Kept VideoKept `json:"kept"`
	// Wait: from picked to watchable, in seconds, half of them and nine of ten
	WaitHalf float64        `json:"wait_half"`
	WaitMost float64        `json:"wait_most"`
	Routes   []VideoUseWay  `json:"routes"`
	Faults   []VideoFault   `json:"faults"`
	ByDay    []VideoUseDay  `json:"by_day"`
	Heavy    []VideoUseWho  `json:"heavy"`
	Held     VideoUseLooked `json:"looked"`
}

// VideoKept is what the object store holds of the videos.
type VideoKept struct {
	Videos int     `json:"videos"`
	Hours  float64 `json:"hours"`
	Bytes  int64   `json:"bytes"`
	Small  int     `json:"small"` // that have a copy at 480p
	USD    float64 `json:"usd"`
}

// VideoUseWay is one of the ways a video goes (§6.2).
type VideoUseWay struct {
	Route    string  `json:"route"`
	N        int     `json:"n"`
	Ready    int     `json:"ready"`
	Failed   int     `json:"failed"`
	WaitHalf float64 `json:"wait_half"`
	// Speed is how many times faster than played the phones made them, half
	// of them at least; 0: this way makes nothing on the phone
	Speed float64 `json:"speed"`
}

// VideoFault is a reason videos did not come out.
type VideoFault struct {
	Error  string `json:"error"`
	Detail string `json:"detail"` // of the latest
	N      int    `json:"n"`
}

// VideoUseDay is a day, as the reader's clock has it.
type VideoUseDay struct {
	Day   string  `json:"day"`
	N     int     `json:"n"`
	Hours float64 `json:"hours"`
	Bytes int64   `json:"bytes"`
}

// VideoUseWho is who sent most.
type VideoUseWho struct {
	Store    string `json:"store,omitempty"`
	Customer string `json:"customer,omitempty"`
	N        int    `json:"n"`
	Bytes    int64  `json:"bytes"`
}

// VideoUseLooked is what the check of the frames said.
type VideoUseLooked struct {
	Pass     int `json:"pass"`
	Doubt    int `json:"doubt"`
	Unlooked int `json:"unlooked"`
	Cleared  int `json:"cleared"` // let out by a person
}

// storeUSDPerGB is a month of a gigabyte at Cloudflare R2, whose reading is
// free, from 2027-03-15 on (§13); an estimate for the page only.
const storeUSDPerGB = 0.0185

// VideoUseOf counts the videos of the last days, the days as tz has them.
func (a *App) VideoUseOf(ctx context.Context, days int, tz string) (*VideoUse, error) {
	if days < 1 || days > 366 {
		return nil, ErrValidation("1 to 366 days")
	}
	out := &VideoUse{Days: days, Routes: []VideoUseWay{}, Faults: []VideoFault{}, ByDay: []VideoUseDay{}, Heavy: []VideoUseWho{}}
	// a post's: the chats' are counted apart (docs/CHAT_VIDEO_DESIGN.md §13).
	// Seven days are today and the six before it, as the days are drawn: from
	// this hour a week ago they were eight, the first of them half a day the
	// picture left out (review d70f746 F22-33)
	const from = `((now() AT TIME ZONE $2)::date - ($1::int - 1))::timestamp AT TIME ZONE $2`
	const since = `use = 'post' AND created_at >= ` + from
	span := []any{days, usageTZ(tz)}
	const failed = `state = 'failed' AND error <> 'cancelled'`
	const wait = `extract(epoch FROM ready_at - created_at) `
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FILTER (WHERE actor_type='staff'), count(*) FILTER (WHERE actor_type='customer'),
			count(*) FILTER (WHERE state='ready'), count(*) FILTER (WHERE `+failed+`), count(*) FILTER (WHERE error='cancelled'),
			count(*) FILTER (WHERE state NOT IN ('ready', 'failed')), coalesce(sum(secs) FILTER (WHERE state='ready'), 0) / 3600, coalesce(sum(sent_bytes), 0)::bigint,
			coalesce(percentile_cont(0.5) WITHIN GROUP (ORDER BY `+wait+`) FILTER (WHERE state='ready'), 0),
			coalesce(percentile_cont(0.9) WITHIN GROUP (ORDER BY `+wait+`) FILTER (WHERE state='ready'), 0),
			count(*) FILTER (WHERE state='ready' AND ai_verdict='pass'), count(*) FILTER (WHERE state='ready' AND ai_verdict IN ('suspect', 'violation', 'error')),
			count(*) FILTER (WHERE state='ready' AND ai_verdict='off'), count(*) FILTER (WHERE state='ready' AND cleared_at IS NOT NULL)
		FROM videos WHERE `+since, span...).Scan(&out.Store, &out.Customer, &out.Ready, &out.Failed, &out.Cancelled, &out.Active, &out.Hours, &out.SentBytes,
		&out.WaitHalf, &out.WaitMost, &out.Held.Pass, &out.Held.Doubt, &out.Held.Unlooked, &out.Held.Cleared); err != nil {
		return nil, err
	}
	// the files themselves: the video, its small copy, its cover, its sheets
	if err := a.DB.QueryRow(ctx, `SELECT count(*), coalesce(sum(secs), 0) / 3600, count(*) FILTER (WHERE small_object IS NOT NULL),
			(SELECT coalesce(sum(u.size), 0)::bigint FROM uploads u WHERE u.kind IN ('video', 'video_poster', 'video_sheet') AND u.state='ready')
		FROM videos WHERE use = 'post' AND state='ready'`).Scan(&out.Kept.Videos, &out.Kept.Hours, &out.Kept.Small, &out.Kept.Bytes); err != nil {
		return nil, err
	}
	out.Kept.USD = math.Round(float64(out.Kept.Bytes)/1e9*storeUSDPerGB*100) / 100
	if err := rowsEach(ctx, a.DB, `SELECT route, count(*), count(*) FILTER (WHERE state='ready'), count(*) FILTER (WHERE `+failed+`),
			coalesce(percentile_cont(0.5) WITHIN GROUP (ORDER BY `+wait+`) FILTER (WHERE state='ready'), 0),
			coalesce(percentile_cont(0.5) WITHIN GROUP (ORDER BY (client->>'x')::float8) FILTER (WHERE route='local' AND jsonb_typeof(client->'x')='number' AND (client->>'x')::float8 > 0), 0)
		FROM videos WHERE `+since+` GROUP BY route ORDER BY count(*) DESC, route`, span, func(r pgx.Rows) error {
		var w VideoUseWay
		err := r.Scan(&w.Route, &w.N, &w.Ready, &w.Failed, &w.WaitHalf, &w.Speed)
		out.Routes = append(out.Routes, w)
		return err
	}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT error, coalesce((array_agg(detail ORDER BY id DESC) FILTER (WHERE detail <> ''))[1], ''), count(*)
		FROM videos WHERE `+since+` AND `+failed+` GROUP BY error ORDER BY count(*) DESC, error`, span, func(r pgx.Rows) error {
		var f VideoFault
		err := r.Scan(&f.Error, &f.Detail, &f.N)
		out.Faults = append(out.Faults, f)
		return err
	}); err != nil {
		return nil, err
	}
	if err := rowsEach(ctx, a.DB, `SELECT to_char(created_at AT TIME ZONE $2, 'YYYY-MM-DD'), count(*), coalesce(sum(secs) FILTER (WHERE state='ready'), 0) / 3600,
			coalesce(sum(sent_bytes), 0)::bigint
		FROM videos WHERE `+since+` GROUP BY 1 ORDER BY 1`, span, func(r pgx.Rows) error {
		var d VideoUseDay
		err := r.Scan(&d.Day, &d.N, &d.Hours, &d.Bytes)
		out.ByDay = append(out.ByDay, d)
		return err
	}); err != nil {
		return nil, err
	}
	err := rowsEach(ctx, a.DB, `SELECT coalesce(b.name, ''), CASE WHEN v.actor_type='customer' THEN coalesce(nullif(c.nickname, ''), '食客') ELSE '' END,
			count(*), sum(v.sent_bytes)::bigint
		FROM videos v LEFT JOIN branches b ON b.id = v.branch_id LEFT JOIN customers c ON v.actor_type='customer' AND c.id = v.actor_id
		WHERE v.use = 'post' AND v.created_at >= `+from+`
		GROUP BY v.branch_id, b.name, v.actor_type, CASE WHEN v.actor_type='customer' THEN v.actor_id END, c.nickname
		HAVING sum(v.sent_bytes) > 0 ORDER BY 4 DESC, 3 DESC LIMIT 10`, span, func(r pgx.Rows) error {
		var w VideoUseWho
		err := r.Scan(&w.Store, &w.Customer, &w.N, &w.Bytes)
		out.Heavy = append(out.Heavy, w)
		return err
	})
	return out, err
}

// ---- the chats' (docs/CHAT_VIDEO_DESIGN.md §13) ----

// ChatVideoUse is the chats' videos of the last 24 hours, by kind of chat.
// Numbers only: nothing of who sent what to whom, nor what is in them (that
// the platform sees from a report alone).
type ChatVideoUse struct {
	All   ChatVideoUseKind   `json:"all"`
	Kinds []ChatVideoUseKind `json:"kinds"`
	// Faults: why videos did not go, most first; Why, of one a chat would
	// not take, the code it said (blocked, muted)
	Faults []ChatVideoFault `json:"faults"`
}

// ChatVideoUseKind is one kind of chat's (all of them for All).
type ChatVideoUseKind struct {
	Kind   string  `json:"kind"`
	N      int     `json:"n"` // begun
	Ready  int     `json:"ready"`
	Failed int     `json:"failed"`
	Mins   float64 `json:"mins"`  // of those that went
	Bytes  int64   `json:"bytes"` // sent for them, what was sent again too
	// the ways they went (§6.2): made on the phone, copied as they were, the file as it is
	Local int `json:"local"`
	Copy  int `json:"copy"`
	Raw   int `json:"raw"`
	// WaitHalf: from "send" pressed to in the chat, seconds, half of them
	WaitHalf float64 `json:"wait_half"`
	// the groups' (先看画面): let out, kept with the sender, out and looked at after, not looked at
	Pass     int `json:"pass"`
	Held     int `json:"held"`
	Doubt    int `json:"doubt"`
	Unlooked int `json:"unlooked"`
}

// ChatVideoFault is a reason chats' videos did not go.
type ChatVideoFault struct {
	Error string `json:"error"`
	Why   string `json:"why,omitempty"`
	N     int    `json:"n"`
}

// ChatVideoUseOf counts the chats' videos of the last 24 hours.
func (a *App) ChatVideoUseOf(ctx context.Context) (*ChatVideoUse, error) {
	out := &ChatVideoUse{All: ChatVideoUseKind{Kind: "all"}, Kinds: []ChatVideoUseKind{}, Faults: []ChatVideoFault{}}
	const failed = `state = 'failed' AND error <> 'cancelled'`
	// one the model held is made, but not in the group: it is counted as held
	// (Held), not as sent (review bea0966 B49-15)
	const made = `state = 'ready'`
	const ready = made + ` AND ai_verdict <> 'violation'`
	if err := rowsEach(ctx, a.DB, `SELECT coalesce(grouping(conv->>'kind'), 0) = 1, coalesce(conv->>'kind', ''), count(*),
			count(*) FILTER (WHERE `+ready+`), count(*) FILTER (WHERE `+failed+`), coalesce(sum(secs) FILTER (WHERE `+ready+`), 0) / 60,
			coalesce(sum(sent_bytes), 0)::bigint, count(*) FILTER (WHERE route='local'), count(*) FILTER (WHERE route='copy'),
			count(*) FILTER (WHERE route='raw'),
			coalesce(percentile_cont(0.5) WITHIN GROUP (ORDER BY extract(epoch FROM ready_at - coalesce(asked_at, created_at)))
				FILTER (WHERE `+ready+` AND ready_at IS NOT NULL), 0),
			count(*) FILTER (WHERE `+ready+` AND ai_verdict='pass'), count(*) FILTER (WHERE `+made+` AND ai_verdict='violation'),
			count(*) FILTER (WHERE `+ready+` AND ai_verdict IN ('suspect', 'error')),
			count(*) FILTER (WHERE `+ready+` AND conv->>'kind' IN ('fan', 'own') AND actor_type = 'customer' AND ai_verdict IN ('', 'off'))
		FROM videos WHERE use = 'chat' AND created_at > now() - interval '24 hours'
		GROUP BY ROLLUP (conv->>'kind') ORDER BY 1, 3 DESC, 2`, nil, func(r pgx.Rows) error {
		var all bool
		var k ChatVideoUseKind
		if err := r.Scan(&all, &k.Kind, &k.N, &k.Ready, &k.Failed, &k.Mins, &k.Bytes, &k.Local, &k.Copy, &k.Raw, &k.WaitHalf,
			&k.Pass, &k.Held, &k.Doubt, &k.Unlooked); err != nil {
			return err
		}
		k.Mins, k.WaitHalf = math.Round(k.Mins*10)/10, math.Round(k.WaitHalf)
		if all {
			k.Kind = "all"
			out.All = k
		} else {
			out.Kinds = append(out.Kinds, k)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	err := rowsEach(ctx, a.DB, `SELECT error, CASE WHEN error = 'refused' THEN detail ELSE '' END, count(*)
		FROM videos WHERE use = 'chat' AND created_at > now() - interval '24 hours' AND `+failed+`
		GROUP BY 1, 2 ORDER BY 3 DESC, 1, 2 LIMIT 10`, nil, func(r pgx.Rows) error {
		var f ChatVideoFault
		err := r.Scan(&f.Error, &f.Why, &f.N)
		out.Faults = append(out.Faults, f)
		return err
	})
	return out, err
}

// ---- a day's sending nearly full (§7.2) ----

// videoFullPct of the day's limit for everybody, the platform is told.
const videoFullPct = 80

type videoFullJob struct {
	Sent  int64 `json:"sent"`
	Limit int   `json:"limit_gb"`
}

// nearlyFull has the platform told, once a day, that what everybody sends is
// near its limit: past it nobody sends a video until the day is over.
func nearlyFull(ctx context.Context, tx pgx.Tx, sent int64, limit int) error {
	if sent < int64(limit)<<30*videoFullPct/100 {
		return nil
	}
	tag, err := tx.Exec(ctx, `INSERT INTO community_settings AS s (id, video_full_at) VALUES (true, now())
		ON CONFLICT (id) DO UPDATE SET video_full_at=now() WHERE s.video_full_at IS NULL OR s.video_full_at < now() - interval '1 day'`)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	return enqueue(ctx, tx, "video_full", videoFullJob{Sent: sent, Limit: limit})
}

// runVideoFull tells the platform's webhook of alerts.
func (a *App) runVideoFull(ctx context.Context, j videoFullJob) error {
	url := a.alertWebhook()
	if url == "" {
		return nil // the page of the videos says it as well
	}
	a.postAlert(ctx, url, fmt.Sprintf("河马点餐：最近 24 小时动态视频已传 %.0f GB，上限是 %d GB，到了上限大家就发不了视频。请到平台后台“社区 → 视频”看看是不是有人在刷，或者调高上限。",
		float64(j.Sent)/(1<<30), j.Limit), map[string]any{"kind": "video_full", "sent_gb": j.Sent >> 30, "limit_gb": j.Limit})
	return nil
}
