package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/media"
	"github.com/brianabc121/waimai/internal/storage"
)

// The videos of posts, up to half an hour (docs/PLAZA_VIDEO_DESIGN.md). The
// phone makes the video to one format and sends it a minute at a time,
// straight to the object store; a phone that cannot sends the file as it is,
// in slices. When every piece is there a job has them joined (or the file
// converted), the model looks at a frame every ten seconds, and the posts
// that waited for it go out. This file is the way of a video from the phone
// to the store; videos_make.go is what the server does with it.

const (
	// videoSegSecs: a piece made on the phone is a minute
	videoSegSecs = 60
	// videoPartTTL: how long the address of a piece is good for
	videoPartTTL = 15 * time.Minute
	// videoTickets: pieces whose address is given out at once
	videoTickets = 4
	// videoPartTries: one piece is asked for this many times at most
	videoPartTries = 20
	// videoSendHours: the pieces wait this long for the rest (§6.4)
	videoSendHours = 24
	// VideoPlainSecs: the longest video of a store's post without an object
	// store, sent through this server (Q13)
	VideoPlainSecs = 60
	// VideoPartMax is the largest piece
	VideoPartMax = media.SegMaxBytes
	videoAudio   = 160_000 // bits a second counted for the sound
)

// VideoRules are the platform's numbers of the videos (§11, §12).
type VideoRules struct {
	// Off: nobody sends a new one (the emergency switch)
	Off     bool `json:"off"`
	MaxMins int  `json:"max_mins"`
	// the format (§5): the short side, frames and kilobits a second
	Side int `json:"side"`
	FPS  int `json:"fps"`
	Kbps int `json:"kbps"`
	// EverySecs: the model looks at a frame each this many seconds (Q7)
	EverySecs int `json:"every_secs"`
	// a store: videos a day, and minutes in all (Q11)
	StoreCount int `json:"store_count"`
	StoreMins  int `json:"store_mins"`
	// a customer, and one new here (§11)
	PersonCount int `json:"person_count"`
	PersonMins  int `json:"person_mins"`
	NewCount    int `json:"new_count"`
	NewMins     int `json:"new_mins"`
	// a person at the platform looks first at a customer's first videos, and
	// at one longer than so many minutes; 0: at none for that (Q6)
	HeldFirst int `json:"held_first"`
	HeldMins  int `json:"held_mins"`
	// what is sent a day, what is sent again too (§7.2): a person, everybody
	PersonGB   int `json:"person_gb"`
	PlatformGB int `json:"platform_gb"`
	// RawGB: the largest file sent as it is (Q3)
	RawGB int `json:"raw_gb"`
	// Small: a copy at 480p is made of one of a minute and more, once it is out
	Small bool `json:"small"`
	// Danmaku: a post's comments fly over its video while it is watched
	// (docs/VIDEO_DANMAKU_DESIGN.md §9)
	Danmaku bool `json:"danmaku"`
	// Chat: the videos of the chats (videos_chat.go)
	Chat ChatVideoRules `json:"chat"`
}

func defaultVideoRules() VideoRules {
	return VideoRules{MaxMins: media.LongMaxSec / 60, Side: 720, FPS: 30, Kbps: 2000, EverySecs: 10, StoreCount: 5, StoreMins: 120,
		PersonCount: 3, PersonMins: 60, NewCount: 1, NewMins: 30, HeldFirst: 3, HeldMins: 10, PersonGB: 10, PlatformGB: 300, RawGB: media.LongRawMaxBytes >> 30, Small: true, Danmaku: true,
		Chat: defaultChatVideoRules()}
}

func (r VideoRules) check() error {
	in := func(v, lo, hi int) bool { return v >= lo && v <= hi }
	switch {
	case !in(r.MaxMins, 1, media.LongMaxSec/60):
		return ErrValidation("a video is 1 to 30 minutes at most")
	case !slices.Contains([]int{480, 540, 720}, r.Side):
		return ErrValidation("the short side is 480, 540 or 720")
	case !in(r.FPS, 24, 30):
		return ErrValidation("24 to 30 frames a second")
	case !in(r.Kbps, 500, 2500):
		return ErrValidation("500 to 2500 kilobits a second")
	case !in(r.EverySecs, 5, 60):
		return ErrValidation("a frame every 5 to 60 seconds")
	case !in(r.StoreCount, 0, 100) || !in(r.StoreMins, 0, 3000):
		return ErrValidation("a store: 0 to 100 videos and 0 to 3000 minutes a day")
	case !in(r.PersonCount, 0, 100) || !in(r.PersonMins, 0, 3000) || !in(r.NewCount, 0, 100) || !in(r.NewMins, 0, 3000):
		return ErrValidation("a customer: 0 to 100 videos and 0 to 3000 minutes a day")
	case !in(r.HeldFirst, 0, 100) || !in(r.HeldMins, 0, media.LongMaxSec/60):
		return ErrValidation("looked at first: a customer's first 0 to 100 videos, and those over 0 to 30 minutes")
	case !in(r.PersonGB, 1, 1000) || !in(r.PlatformGB, 1, 100000):
		return ErrValidation("a person: 1 to 1000 GB a day; all: 1 to 100000 GB")
	case !in(r.RawGB, 1, media.LongRawMaxBytes>>30):
		return ErrValidation("a file sent as it is: 1 to 4 GB")
	}
	return r.Chat.check()
}

func readVideoRules(ctx context.Context, q Querier) (VideoRules, error) {
	r := defaultVideoRules()
	var raw []byte
	err := q.QueryRow(ctx, `SELECT video_rules FROM community_settings`).Scan(&raw)
	if isNoRows(err) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	// saved numbers over the defaults: one added later keeps its default
	_ = json.Unmarshal(raw, &r)
	return r, nil
}

// videoFormat is what a video is made to: the rules when it was begun, so
// that a change meanwhile does not have it converted again.
type videoFormat struct {
	Side int `json:"side"`
	FPS  int `json:"fps"`
	Kbps int `json:"kbps"`
}

// VideoSource is the file picked, as the phone read it.
type VideoSource struct {
	Name  string  `json:"name,omitempty"`
	Size  int64   `json:"size"`
	Secs  float64 `json:"secs"`
	W     int     `json:"w,omitempty"`
	H     int     `json:"h,omitempty"`
	Codec string  `json:"codec,omitempty"`
	Audio string  `json:"audio,omitempty"`
	FPS   float64 `json:"fps,omitempty"`
	HDR   bool    `json:"hdr,omitempty"`
	// Print tells the same file when it is picked again: its size and its
	// first and last bytes, hashed on the phone
	Print string `json:"print"`
}

// VideoIn begins a video.
type VideoIn struct {
	Route  string      `json:"route"` // local, copy, raw
	Source VideoSource `json:"source"`
	// the part of it to keep, in seconds
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Parts int     `json:"parts"`
	// Replace gives up the one still on its way
	Replace bool `json:"replace"`
	// PlazaID is the city a customer writes in, as their page shows it: its
	// country may take no videos
	PlazaID int64 `json:"plaza_id"`
}

var videoPrintRe = regexp.MustCompile(`^[0-9a-f]{16,64}$`)

func okSecs(v float64) bool { return !math.IsNaN(v) && v >= 0 && v <= 1e6 }

// videoParts is how many pieces a video is sent in.
func videoParts(route string, size int64, secs float64) int {
	if route == "local" {
		return max(1, int(math.Ceil(secs/videoSegSecs-0.001)))
	}
	return int((size + media.SliceBytes - 1) / media.SliceBytes)
}

func (in *VideoIn) clean(r VideoRules) error {
	s := &in.Source
	s.Name = firstRunes(strings.TrimSpace(s.Name), 120)
	s.Codec, s.Audio = firstRunes(s.Codec, 40), firstRunes(s.Audio, 40)
	if !videoPrintRe.MatchString(s.Print) || s.Size <= 0 || !okSecs(s.Secs) || s.Secs == 0 || !okSecs(s.FPS) || s.W < 0 || s.H < 0 ||
		s.W > 1<<16 || s.H > 1<<16 || !okSecs(in.Start) || !okSecs(in.End) || in.End <= in.Start || in.End > s.Secs+1 {
		return ErrValidation("say what the video is")
	}
	if !slices.Contains([]string{"local", "copy", "raw"}, in.Route) {
		return ErrValidation("route: local, copy or raw")
	}
	if in.End-in.Start < 1 {
		return Err(http.StatusUnprocessableEntity, "VIDEO_SHORT", "the video is too short")
	}
	if in.End-in.Start > float64(r.MaxMins*60)+1 {
		e := Err(http.StatusUnprocessableEntity, "VIDEO_LONG", fmt.Sprintf("a video is at most %d minutes", r.MaxMins))
		e.Details = map[string]any{"mins": r.MaxMins}
		return e
	}
	if in.Route != "local" && s.Size > int64(r.RawGB)<<30 {
		e := Err(http.StatusRequestEntityTooLarge, "VIDEO_BIG", fmt.Sprintf("a file sent as it is may be %d GB at most", r.RawGB))
		e.Details = map[string]any{"gb": r.RawGB}
		return e
	}
	if want := videoParts(in.Route, s.Size, in.End-in.Start); in.Parts != want {
		return ErrValidation(fmt.Sprintf("the video is sent in %d pieces", want))
	}
	return nil
}

// video is a row of videos.
type video struct {
	id         int64
	token      string
	actorType  string
	actorID    int64
	branchID   int64
	route      string
	state      string
	fault      string
	source     VideoSource
	start, end float64
	secs       float64
	parts      int
	format     videoFormat
	object     *string
	size       int64
	w, h       int
	poster     *string
	verdict    string
	rule       int
	reason     string
	cleared    bool
	createdAt  time.Time
	// small: how large its copy at 480p is, 0: none
	small int64
	// use: post or chat; a chat's: where it goes, whether its sender pressed
	// "send", the file it became and the message that carried it
	use      string
	conv     chatVideoConv
	asked    bool
	chatFile *string
	message  *string
	// detail: more on why it failed (a chat's: the code the conversation said no with)
	detail string
}

const videoCols = `id, token, actor_type, actor_id, coalesce(branch_id, 0), route, state, error, source, trim_start, trim_end, secs, parts, format,
	object, size, width, height, poster_object, ai_verdict, ai_rule, ai_reason, cleared_at IS NOT NULL, created_at, small_size,
	use, conv, asked_at IS NOT NULL, chat_file, message, detail`

func scanVideo(row pgx.Row) (*video, error) {
	var v video
	var source, format, conv []byte
	err := row.Scan(&v.id, &v.token, &v.actorType, &v.actorID, &v.branchID, &v.route, &v.state, &v.fault, &source, &v.start, &v.end, &v.secs,
		&v.parts, &format, &v.object, &v.size, &v.w, &v.h, &v.poster, &v.verdict, &v.rule, &v.reason, &v.cleared, &v.createdAt, &v.small,
		&v.use, &conv, &v.asked, &v.chatFile, &v.message, &v.detail)
	if isNoRows(err) {
		return nil, errVideoNotFound
	}
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal(source, &v.source)
	_ = json.Unmarshal(format, &v.format)
	_ = json.Unmarshal(conv, &v.conv)
	return &v, nil
}

// raw: the pieces are slices of the file as it was.
func (v *video) raw() bool { return v.route != "local" }

// longest is how long the video may come out, in seconds: as long as it was
// begun with, what the phone counts differently aside. The minutes a video
// may have, and the day's, are held against what it was begun with (review
// d70f746 B49-2: begun as 60 seconds, a file of half an hour went through).
func (v *video) longest() int {
	return min(int(math.Ceil(v.end-v.start))+3, media.LongMaxSec)
}

// partKey is where a piece waits in the private bucket; a chat's is sealed.
// The way it goes is part of it: a video that goes over to being sent as it
// is starts again, and a piece of before, still on its way, is not taken for
// one of the new (review d70f746 B49-13).
func (v *video) partKey(n int) string {
	if v.chat() {
		return fmt.Sprintf("%sc%s/%s/%d.bin", storage.TmpPrefix, v.token, v.route, n)
	}
	return fmt.Sprintf("%sv%s/%s/%d", storage.TmpPrefix, v.token, v.route, n)
}

// chat: the video is sent into a conversation (videos_chat.go).
func (v *video) chat() bool { return v.use == "chat" }

func (v *video) url() string { return videoPath + v.token }

// held: the model did not let it out, and no person did yet.
func (v *video) held() bool {
	return v.state == "ready" && !v.cleared && v.verdict != "pass" && v.verdict != "off"
}

const videoPath = "/api/v1/videos/"

var (
	videoRe          = regexp.MustCompile(`^` + regexp.QuoteMeta(videoPath) + `([0-9a-f]{32})$`)
	errVideoNotFound = Err(http.StatusNotFound, "VIDEO_NOT_FOUND", "no such video")
	errVideosOff     = Err(http.StatusForbidden, "VIDEO_OFF", "the platform takes no new videos for now")
	errChatVideoGone = Err(http.StatusConflict, "CHAT_VIDEO_SENT", "the video is in the chat already")
	errVideoState    = Err(http.StatusConflict, "VIDEO_STATE", "this video is no longer being sent")
)

// VideoView is a video as the one who sends it sees it.
type VideoView struct {
	ID    int64  `json:"id"`
	State string `json:"state"`
	Error string `json:"error,omitempty"`
	Route string `json:"route"`
	// the pieces, and those here
	Parts int   `json:"parts"`
	Got   []int `json:"got"`
	// Ahead: how many wait before it to be converted
	Ahead int     `json:"ahead,omitempty"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Secs  float64 `json:"secs"`
	// Held: the platform looks at it before it goes out
	Held   bool        `json:"held,omitempty"`
	URL    string      `json:"url"`
	Poster string      `json:"poster,omitempty"`
	W      int         `json:"w,omitempty"`
	H      int         `json:"h,omitempty"`
	Size   int64       `json:"size,omitempty"`
	Source VideoSource `json:"source"`
	// Mine: the reader sends it, and may go on with it
	Mine bool      `json:"mine"`
	At   time.Time `json:"at"`
	// Post: of the one on its way (VideoRoom.Open), a post that waits for it
	Post int64 `json:"post,omitempty"`
	// Chat: a chat's, where it goes and how far its message is
	Chat *ChatVideoPlace `json:"chat,omitempty"`
}

func (a *App) videoView(ctx context.Context, q Querier, v *video, actor UploadActor) (*VideoView, error) {
	out := &VideoView{ID: v.id, State: v.state, Error: v.fault, Route: v.route, Parts: v.parts, Got: []int{}, Start: v.start, End: v.end,
		Secs: v.secs, Held: v.held(), URL: v.url(), W: v.w, H: v.h, Size: v.size, Source: v.source, At: v.createdAt,
		Mine: v.actorType == actor.Type && v.actorID == actor.ID}
	if v.poster != nil {
		out.Poster = v.url() + "/poster"
	}
	if v.chat() {
		// a chat's is watched in the conversation, by its message's address
		out.URL, out.Held, out.Chat = "", false, v.place()
	}
	switch v.state {
	case "uploading":
		if err := rowsEach(ctx, q, `SELECT n FROM video_parts WHERE video_id=$1 AND done_at IS NOT NULL ORDER BY n`, []any{v.id}, func(r pgx.Rows) error {
			var n int
			err := r.Scan(&n)
			out.Got = append(out.Got, n)
			return err
		}); err != nil {
			return nil, err
		}
	case "rendering":
		// a chat's waits only for the chats' before it (claimJob)
		if err := q.QueryRow(ctx, `SELECT count(*) FROM jobs j WHERE j.status='pending' AND j.kind = ANY($2) AND j.kind <> '`+smallJob+`' AND j.id <
			(SELECT max(id) FROM jobs WHERE kind='video_render' AND status='pending' AND (payload->>'video')::bigint = $1)
			AND (NOT $3 OR j.payload->>'chat' IS NOT NULL)`, v.id, mediaJobs, v.chat()).
			Scan(&out.Ahead); err != nil {
			return nil, err
		}
	case "ready":
		// the post that waited for it goes out a moment after (videoSettled).
		// Until it has, the video is not ready for its sender: their page reads
		// the post once it is, and told too soon it said "准备中" till it was
		// opened again. Not for long: one that may not go out yet (the plaza is
		// paused, the store owes its fees) waits without it.
		if v.chat() {
			break
		}
		var waits bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM posts WHERE `+postVideoID+` = $1 AND status='preparing')
			AND EXISTS (SELECT 1 FROM videos WHERE id=$1 AND ready_at > now() - interval '1 minute')`, v.id).Scan(&waits); err != nil {
			return nil, err
		}
		if waits {
			out.State = "checking"
		}
	}
	return out, nil
}

// VideoRoom is what a store or a customer may send, for the page that picks a video.
type VideoRoom struct {
	// On: there is an object store, so half an hour may be sent; without
	// one PlainSecs is the longest for a store, and a customer sends none (Q13)
	On        bool `json:"on"`
	PlainSecs int  `json:"plain_secs"`
	// Off: the platform stopped new videos for now
	Off bool `json:"off"`
	// Why nobody of this kind, or not this one, may send a video: country,
	// limited (decided against lately), copied (not their own, until Until)
	Why   string     `json:"why,omitempty"`
	Until *time.Time `json:"until,omitempty"`
	// First: so many videos of this customer are still looked at first, and
	// HeldSecs: so is one longer than this; 0: not for that
	// Unseen: so is every one of theirs, the model being switched off
	Unseen   bool  `json:"unseen,omitempty"`
	First    int   `json:"first,omitempty"`
	HeldSecs int   `json:"held_secs,omitempty"`
	MaxSecs  int   `json:"max_secs"`
	Side     int   `json:"side"`
	FPS      int   `json:"fps"`
	Kbps     int   `json:"kbps"`
	RawBytes int64 `json:"raw_bytes"`
	SegSecs  int   `json:"seg_secs"`
	SegBytes int64 `json:"seg_bytes"`
	// SliceBytes: a file sent as it is goes in pieces of this size
	SliceBytes int64 `json:"slice_bytes"`
	// what is left of the day
	Day      int `json:"day"`
	LeftDay  int `json:"left_day"`
	DaySecs  int `json:"day_secs"`
	LeftSecs int `json:"left_secs"`
	// Open: the one this person has on its way
	Open *VideoView `json:"open,omitempty"`
}

// postVideoID is the long video of a post (p), as the index posts_video has it.
const postVideoID = `(media->0->>'video')::bigint`

// houseVideoIn: a home h has the video v among its videos (homes_write.go).
const houseVideoIn = `h.videos @> jsonb_build_array(jsonb_build_object('id', v.id))`

// videoLetOut: the video v is made, and the model or the platform let it out
// (as video.held). A post waits for that; a home is out before its videos
// are, and its page leaves them out meanwhile: so must the link (review
// bea0966 B49-10).
const videoLetOut = `(v.state = 'ready' AND (v.cleared_at IS NOT NULL OR v.ai_verdict IN ('pass', 'off')))`

// videoDay is how many videos may be sent a day, and how many minutes in all.
type videoDay struct{ count, mins int }

// videosToday counts the videos of the last 24 hours of a store, or of a
// person, those given up or lost left out: a post's (use) and a chat's
// apart.
func videosToday(ctx context.Context, q Querier, actor UploadActor, use string) (n int, secs float64, err error) {
	who, id := `actor_type=$3 AND actor_id=$1`, actor.ID
	if actor.Branch != 0 {
		who, id = `actor_type=$3 AND branch_id=$1`, actor.Branch
	}
	err = q.QueryRow(ctx, `SELECT count(*), coalesce(sum(secs), 0) FROM videos WHERE `+who+` AND use=$2
		AND state <> 'failed' AND created_at > now() - interval '1 day'`, id, use, actor.Type).Scan(&n, &secs)
	return
}

// videoRoom answers what is left of a day, and the video this person left
// half sent.
func (a *App) videoRoom(ctx context.Context, r VideoRules, actor UploadActor, day videoDay) (*VideoRoom, error) {
	n, secs, err := videosToday(ctx, a.DB, actor, "post")
	if err != nil {
		return nil, err
	}
	out := &VideoRoom{On: a.uploadStore() != nil, PlainSecs: VideoPlainSecs, Off: r.Off, MaxSecs: r.MaxMins * 60, Side: r.Side, FPS: r.FPS,
		Kbps: r.Kbps, RawBytes: int64(r.RawGB) << 30, SegSecs: videoSegSecs, SegBytes: media.SegMaxBytes, SliceBytes: media.SliceBytes,
		Day: day.count, LeftDay: max(0, day.count-n), DaySecs: day.mins * 60, LeftSecs: max(0, day.mins*60-int(math.Ceil(secs)))}
	v, err := scanVideo(a.DB.QueryRow(ctx, `SELECT `+videoCols+` FROM videos WHERE actor_type=$1 AND actor_id=$2 AND coalesce(branch_id, 0)=$3
		AND use='post' AND state='uploading' AND created_at > now() - make_interval(hours => $4)`, actor.Type, actor.ID, actor.Branch, videoSendHours))
	if err == errVideoNotFound {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if out.Open, err = a.videoView(ctx, a.DB, v, actor); err != nil {
		return nil, err
	}
	err = a.DB.QueryRow(ctx, `SELECT id FROM posts WHERE status IN ('preparing', 'scheduled') AND `+postVideoID+` = $1 ORDER BY id LIMIT 1`,
		v.id).Scan(&out.Open.Post)
	if isNoRows(err) {
		err = nil
	}
	return out, err
}

// StoreVideoRoom answers what a store may send now.
func (a *App) StoreVideoRoom(ctx context.Context, actor UploadActor) (*VideoRoom, error) {
	r, err := readVideoRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out, err := a.videoRoom(ctx, r, actor, videoDay{r.StoreCount, r.StoreMins})
	if err != nil {
		return nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		out.Why, out.Until, err = storeVideoWhy(ctx, tx, actor.Branch)
		return err
	})
	return out, err
}

// storeVideoWhy says why a store may send no video now, "" when it may.
func storeVideoWhy(ctx context.Context, tx pgx.Tx, branchID int64) (string, *time.Time, error) {
	until, err := videoStop(ctx, tx, 0, branchID)
	if err != nil {
		return "", nil, err
	}
	if until != nil {
		return "copied", until, nil
	}
	p, err := postPlaza(ctx, tx, "brand", 0, branchID)
	if err != nil || p == nil || p.StoreVideo {
		return "", nil, err
	}
	return "country", nil, nil
}

// errVideoTakenDown: the platform took a post, or a home, with this video down.
var errVideoTakenDown = Err(http.StatusConflict, "VIDEO_TAKEN_DOWN", "the platform took down what this video was in: it is not posted again")

// videoTakenDown refuses a video the platform took down in a post of the same
// writer, or in a home of theirs, and did not let out again when asked to
// look once more: written into another post it would be out at once (review
// d70f746 B49-4, bea0966 B49-19). One still out in another post or home of
// theirs was not what that one was taken down for.
func videoTakenDown(ctx context.Context, q Querier, customerID, branchID int64, m PostMedia) error {
	var gone bool
	if err := q.QueryRow(ctx, `SELECT coalesce(bool_or(status = 'removed') AND NOT bool_or(status IN ('published', 'folded')), false) FROM (SELECT status FROM posts
			WHERE CASE WHEN $1::bigint <> 0 THEN customer_id = $1 AND author = 'customer'
			ELSE branch_id = $2 AND author = 'brand' END AND media->0->>'t' = 'video' AND media->0->>'url' = $3
		UNION ALL SELECT h.status FROM videos v JOIN house_listings h ON `+houseVideoIn+`
			WHERE v.token = substring($3 from '[0-9a-f]{32}$') AND CASE WHEN $1::bigint <> 0 THEN h.customer_id = $1 AND h.branch_id IS NULL ELSE h.branch_id = $2 END) x`,
		customerID, branchID, m.URL).Scan(&gone); err != nil {
		return err
	}
	if gone {
		return errVideoTakenDown
	}
	return nil
}

// storeVideoIn checks the video a store puts into a post, new to the post
// (was is what the post held): the store may send videos now, as when it sent
// this one (review d70f746 B49-15), and it was not taken down.
func storeVideoIn(ctx context.Context, tx pgx.Tx, branchID int64, was []byte, media []PostMedia) error {
	if len(media) != 1 || media[0].T != "video" {
		return nil
	}
	var before []PostMedia
	_ = json.Unmarshal(was, &before)
	if len(before) == 1 && before[0].URL == media[0].URL {
		return nil
	}
	why, until, err := storeVideoWhy(ctx, tx, branchID)
	if err != nil {
		return err
	}
	if why != "" {
		return errVideoWhy(why, until)
	}
	return videoTakenDown(ctx, tx, 0, branchID, media[0])
}

// mayPostVideo is whether a store may send a short video through this server:
// what stops the long ones stops it too.
func (a *App) mayPostVideo(ctx context.Context, branchID int64) error {
	r, err := readVideoRules(ctx, a.DB)
	if err != nil {
		return err
	}
	if r.Off {
		return errVideosOff
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		why, until, err := storeVideoWhy(ctx, tx, branchID)
		if err == nil && why != "" {
			err = errVideoWhy(why, until)
		}
		return err
	})
}

// errVideoWhy refuses a video for one of the reasons of VideoRoom.Why.
func errVideoWhy(why string, until *time.Time) *Error {
	e := Err(http.StatusForbidden, "VIDEO_WHY", "no videos from here for now")
	e.Details = map[string]any{"why": why}
	if until != nil {
		e.Details = map[string]any{"why": why, "until": until}
	}
	return e
}

func errVideoDay(what string, limit int) *Error {
	e := Err(http.StatusTooManyRequests, "VIDEO_DAY", "no more videos today")
	e.Details = map[string]any{"what": what, "limit": limit}
	return e
}

// BeginStoreVideo writes a store's video down before its first piece is sent.
func (a *App) BeginStoreVideo(ctx context.Context, actor UploadActor, in VideoIn) (*VideoView, error) {
	return a.beginVideo(ctx, actor, in, videoBegin{use: "post"}, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `SELECT 1 FROM branches WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, actor.Branch)
		if err == nil && tag.RowsAffected() == 0 {
			err = ErrNotFound
		}
		return err
	}, func(tx pgx.Tx, r VideoRules) (videoDay, error) {
		why, until, err := storeVideoWhy(ctx, tx, actor.Branch)
		if err == nil && why != "" {
			err = errVideoWhy(why, until)
		}
		return videoDay{r.StoreCount, r.StoreMins}, err
	})
}

// videoBegin is what kind of video is begun: a post's, or one sent into a
// conversation (conv), which may be begun without an object store and has
// its own longest (maxMins, 0: the rules').
type videoBegin struct {
	use     string
	conv    *chatVideoConv
	maxMins int
}

// beginVideo writes a video down before its first piece is sent. The same
// file picked again answers the one half sent, to go on with. lock keeps the
// day of who sends it still; may says whether they may send a new one, and
// what a day takes.
func (a *App) beginVideo(ctx context.Context, actor UploadActor, in VideoIn, b videoBegin, lock func(tx pgx.Tx) error,
	may func(tx pgx.Tx, r VideoRules) (videoDay, error)) (*VideoView, error) {
	rules, err := readVideoRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	if rules.Off || b.use == "chat" && rules.Chat.Off {
		return nil, errVideosOff
	}
	plain := a.uploadStore() == nil
	if plain && b.use != "chat" {
		return nil, Err(http.StatusConflict, "VIDEO_NO_STORE", "long videos need the platform's file storage set up")
	}
	if b.maxMins > 0 {
		rules.MaxMins = b.maxMins
	}
	if err := in.clean(rules); err != nil {
		return nil, err
	}
	// a chat's without an object store: a minute, kept in the database (Q10)
	if plain {
		if err := in.plainChat(); err != nil {
			return nil, err
		}
	}
	var v, dropped *video
	busy := false
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		v, dropped, busy = nil, nil, false
		if err := lock(tx); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('video:' || $1::text || ':' || ($2::bigint)::text))`, actor.Type, actor.ID); err != nil {
			return err
		}
		open, err := scanVideo(tx.QueryRow(ctx, `SELECT `+videoCols+` FROM videos WHERE actor_type=$1 AND actor_id=$2 AND use=$3 AND state='uploading' FOR UPDATE`,
			actor.Type, actor.ID, b.use))
		if err != nil && err != errVideoNotFound {
			return err
		}
		if open != nil {
			old := time.Since(open.createdAt) > videoSendHours*time.Hour
			same := open.branchID == actor.Branch && open.source.Print == in.Source.Print && open.source.Size == in.Source.Size &&
				math.Abs(open.start-in.Start) < 0.05 && math.Abs(open.end-in.End) < 0.05 && (b.conv == nil || open.conv.Key == b.conv.Key)
			switch {
			case old:
				if err := failVideo(ctx, tx, open.id, "expired", ""); err != nil {
					return err
				}
				dropped = open
			case same && !in.Replace:
				v = open
				return nil
			case !in.Replace:
				v, busy = open, true
				return nil
			default:
				if err := failVideo(ctx, tx, open.id, "cancelled", ""); err != nil {
					return err
				}
				dropped = open
			}
		}
		day, err := may(tx, rules)
		if err != nil {
			return err
		}
		n, secs, err := videosToday(ctx, tx, actor, b.use)
		if err != nil {
			return err
		}
		long := in.End - in.Start
		if n >= day.count {
			return errVideoDay("count", day.count)
		}
		if secs+long > float64(day.mins*60)+1 {
			return errVideoDay("mins", day.mins)
		}
		// a new store keeps at most its total (docs/MERCHANT_SIGNUP_DESIGN.md §8.2)
		if actor.Branch != 0 {
			if err := checkNewStoreUpload(ctx, tx, actor.Branch, int64(long*float64(rules.Kbps*1000+videoAudio)/8)); err != nil {
				return err
			}
		}
		source, _ := json.Marshal(in.Source)
		format, _ := json.Marshal(videoFormat{rules.Side, rules.FPS, rules.Kbps})
		conv := []byte("{}")
		if b.conv != nil {
			conv, _ = json.Marshal(b.conv) // lock has found where it goes
		}
		v, err = scanVideo(tx.QueryRow(ctx, `INSERT INTO videos (token, actor_type, actor_id, branch_id, route, source, trim_start, trim_end, secs, parts, format,
				use, conv)
			VALUES ($1,$2,$3,nullif($4,0),$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING `+videoCols,
			newUploadToken(), actor.Type, actor.ID, actor.Branch, in.Route, source, in.Start, in.End, long, in.Parts, format, b.use, conv))
		return err
	})
	if err != nil {
		return nil, err
	}
	if dropped != nil {
		a.dropVideoParts(ctx, dropped)
	}
	out, err := a.videoView(ctx, a.DB, v, actor)
	if err != nil {
		return nil, err
	}
	if busy {
		e := Err(http.StatusConflict, "VIDEO_BUSY", "another video is still being sent")
		e.Details = map[string]any{"open": out}
		return nil, e
	}
	return out, nil
}

// sendingVideo finds the video a person sends, still being sent.
func (a *App) sendingVideo(ctx context.Context, q Querier, actor UploadActor, id int64, lock string) (*video, error) {
	v, err := scanVideo(q.QueryRow(ctx, `SELECT `+videoCols+` FROM videos WHERE id=$1 AND actor_type=$2 AND actor_id=$3
		AND ($4::bigint = 0 OR branch_id = $4)`+lock, id, actor.Type, actor.ID, actor.Branch))
	if err != nil {
		return nil, err
	}
	if v.state != "uploading" {
		return v, errVideoState
	}
	return v, nil
}

// VideoPart is a piece the phone is about to send.
type VideoPart struct {
	N    int   `json:"n"`
	Size int64 `json:"size"`
}

// VideoTicket is where a piece goes: PUT to URL with Headers (direct), or to
// this server (proxy); Done: it is here already.
type VideoTicket struct {
	N    int  `json:"n"`
	Done bool `json:"done,omitempty"`
	UploadTicket
}

// partOK checks a piece's number and size.
func (v *video) partOK(p VideoPart) error {
	if p.N < 1 || p.N > v.parts || p.Size <= 0 {
		return ErrValidation("no such piece of the video")
	}
	if !v.raw() {
		if p.Size > media.SegMaxBytes {
			return Err(http.StatusRequestEntityTooLarge, "FILE_TOO_LARGE", "a piece of the video is too large")
		}
		return nil
	}
	want := int64(media.SliceBytes)
	if p.N == v.parts {
		want = v.source.Size - int64(v.parts-1)*media.SliceBytes
	}
	if p.Size != want {
		return ErrValidation("a piece of the video has the wrong size")
	}
	return nil
}

// takePart writes down that a piece is on its way; done says it is here
// already. What is sent a day is counted here, a piece sent again too (§7.2).
func (a *App) takePart(ctx context.Context, actor UploadActor, id int64, parts []VideoPart) (v *video, done map[int]bool, err error) {
	rules, err := readVideoRules(ctx, a.DB)
	if err != nil {
		return nil, nil, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		done = map[int]bool{}
		if v, err = a.sendingVideo(ctx, tx, actor, id, " FOR UPDATE"); err != nil {
			return err
		}
		var bytes int64
		for _, p := range parts {
			if err := v.partOK(p); err != nil {
				return err
			}
			var tries int
			var here bool
			err := tx.QueryRow(ctx, `INSERT INTO video_parts AS p (video_id, n, size) VALUES ($1,$2,$3)
				ON CONFLICT (video_id, n) DO UPDATE SET size = CASE WHEN p.done_at IS NULL THEN EXCLUDED.size ELSE p.size END,
					tries = p.tries + CASE WHEN p.done_at IS NULL THEN 1 ELSE 0 END
				RETURNING tries, done_at IS NOT NULL`, v.id, p.N, p.Size).Scan(&tries, &here)
			if err != nil {
				return err
			}
			if tries > videoPartTries {
				return errUploadLimit
			}
			if here {
				done[p.N] = true
				continue
			}
			bytes += p.Size
		}
		var mine, all int64
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(sent_bytes) FILTER (WHERE actor_type=$1 AND actor_id=$2), 0)::bigint, coalesce(sum(sent_bytes), 0)::bigint
			FROM videos WHERE created_at > now() - interval '1 day'`, v.actorType, v.actorID).Scan(&mine, &all); err != nil {
			return err
		}
		if bytes > 0 && mine+bytes > int64(rules.PersonGB)<<30 {
			return errVideoDay("bytes", rules.PersonGB)
		}
		if bytes > 0 && all+bytes > int64(rules.PlatformGB)<<30 {
			return errVideoDay("all", rules.PlatformGB)
		}
		if err := nearlyFull(ctx, tx, all+bytes, rules.PlatformGB); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE videos SET sent_bytes = sent_bytes + $2, touched_at = now() WHERE id=$1`, v.id, bytes)
		return err
	})
	return v, done, err
}

// videoPartMime is what a piece is sent as: nothing in tmp/ is ever served.
const videoPartMime = "application/octet-stream"

// VideoParts gives out where the next pieces go, a few at a time.
func (a *App) VideoParts(ctx context.Context, actor UploadActor, id int64, parts []VideoPart) ([]VideoTicket, error) {
	if len(parts) == 0 || len(parts) > videoTickets {
		return nil, ErrValidation(fmt.Sprintf("ask for 1 to %d pieces", videoTickets))
	}
	store := a.objects()
	v, done, err := a.takePart(ctx, actor, id, parts)
	if err != nil {
		return nil, err
	}
	if store == nil && !v.chat() {
		return nil, ErrNotFound
	}
	out := make([]VideoTicket, 0, len(parts))
	for _, p := range parts {
		t := VideoTicket{N: p.N}
		switch {
		case done[p.N]:
			t.Done = true
		// a chat's piece is sealed here on its way (docs/CHAT_VIDEO_DESIGN.md §9.1)
		case !a.uploadDirect() || v.chat():
			t.Mode = "proxy"
		default:
			t.Mode, t.ExpiresIn = "direct", int(videoPartTTL.Seconds())
			if t.URL, t.Headers, err = store.PresignPut(ctx, storage.Private, v.partKey(p.N), videoPartMime, p.Size, videoPartTTL); err != nil {
				return nil, wrap("presign piece", err)
			}
		}
		out = append(out, t)
	}
	return out, nil
}

// VideoPartDone is called when the phone has sent a piece to the store.
func (a *App) VideoPartDone(ctx context.Context, actor UploadActor, id int64, n int) error {
	store := a.objects()
	if store == nil {
		return ErrNotFound
	}
	v, err := a.sendingVideo(ctx, a.DB, actor, id, "")
	if err != nil {
		return err
	}
	if v.chat() {
		return errChatFileHere
	}
	var size int64
	err = a.DB.QueryRow(ctx, `SELECT size FROM video_parts WHERE video_id=$1 AND n=$2`, id, n).Scan(&size)
	if isNoRows(err) {
		return errVideoNotFound
	}
	if err != nil {
		return err
	}
	info, err := store.Head(ctx, storage.Private, v.partKey(n))
	if errors.Is(err, storage.ErrNotFound) || (err == nil && info.Size != size) {
		return Err(http.StatusConflict, "UPLOAD_MISSING", "the piece has not arrived yet")
	}
	if err != nil {
		return wrap("look at piece", err)
	}
	return a.partHere(ctx, id, n, v.route)
}

// partHere writes a piece down as here, that was sent the way route: once
// the video goes another way it is none of its pieces any more. A chat's
// video whose sender pressed "send" goes on by itself with its last piece.
func (a *App) partHere(ctx context.Context, id int64, n int, route string) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var asked bool
		err := tx.QueryRow(ctx, `UPDATE videos SET touched_at = now() WHERE id=$1 AND route=$2 RETURNING asked_at IS NOT NULL`, id, route).Scan(&asked)
		if isNoRows(err) {
			return errVideoState
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE video_parts SET done_at = coalesce(done_at, now()) WHERE video_id=$1 AND n=$2`, id, n); err != nil {
			return err
		}
		if !asked {
			return nil
		}
		v, err := scanVideo(tx.QueryRow(ctx, `SELECT `+videoCols+` FROM videos WHERE id=$1 FOR UPDATE`, id))
		if err != nil || v.state != "uploading" {
			return err
		}
		missing, err := missingParts(ctx, tx, v)
		if err != nil || len(missing) > 0 {
			return err
		}
		return handOver(ctx, tx, v, nil)
	})
}

// missingParts are the pieces of a video not here yet.
func missingParts(ctx context.Context, tx pgx.Tx, v *video) ([]int, error) {
	missing := []int{}
	err := rowsEach(ctx, tx, `SELECT g FROM generate_series(1, $2::int) g WHERE NOT EXISTS (SELECT 1 FROM video_parts
		WHERE video_id=$1 AND n = g AND done_at IS NOT NULL) ORDER BY g`, []any{v.id, v.parts}, func(r pgx.Rows) error {
		var n int
		err := r.Scan(&n)
		missing = append(missing, n)
		return err
	})
	return missing, err
}

// handOver gives a video whose pieces are all here to be put together: a
// file the phone could not make is converted straight away; one to the
// format as it is, or made on the phone, is joined first.
func handOver(ctx context.Context, tx pgx.Tx, v *video, client []byte) error {
	state, job := "joining", "video_join"
	if v.route == "raw" {
		state, job = "rendering", "video_render"
	}
	if client == nil {
		client = []byte("{}")
	}
	if _, err := tx.Exec(ctx, `UPDATE videos SET state=$2, client = CASE WHEN $3::jsonb = '{}' THEN client ELSE $3 END, sent_at=now(), touched_at=now()
		WHERE id=$1`, v.id, state, client); err != nil {
		return err
	}
	return enqueue(ctx, tx, job, videoJob{Video: v.id, Chat: v.chat(), Ops: opsVideoJob(ctx, tx, v)})
}

// PutVideoPart takes a piece through this server, for a phone that cannot
// reach the store.
func (a *App) PutVideoPart(ctx context.Context, actor UploadActor, id int64, p VideoPart, body io.Reader) error {
	store := a.objects()
	v, done, err := a.takePart(ctx, actor, id, []VideoPart{p})
	if err != nil || done[p.N] {
		return err
	}
	if store == nil && !v.chat() {
		return ErrNotFound
	}
	if v.chat() {
		return a.putChatPart(ctx, v, p, body)
	}
	if err := store.PutReader(ctx, storage.Private, v.partKey(p.N), videoPartMime, "", io.LimitReader(body, p.Size), p.Size); err != nil {
		return wrap("store piece", err)
	}
	return a.partHere(ctx, id, p.N, v.route)
}

// VideoSent is what the phone says once every piece is sent: how it went.
type VideoSent struct {
	Client json.RawMessage `json:"client"`
}

// client is what is kept of it: what the page of the numbers reads, in
// bounds. Anything else a phone may write is left out (review d70f746
// B49-8: a number too large for the database stopped that page).
func (s VideoSent) client() []byte {
	var in struct {
		// X: how many times faster than it plays it was made; Mbps: how fast
		// it was sent; Around: through this server, the store out of reach
		X      float64 `json:"x"`
		Mbps   float64 `json:"mbps"`
		Around bool    `json:"around"`
	}
	if len(s.Client) == 0 || len(s.Client) > 4096 || json.Unmarshal(s.Client, &in) != nil {
		return []byte("{}")
	}
	in.X, in.Mbps = min(max(in.X, 0), 1000), min(max(in.Mbps, 0), 1e5)
	b, _ := json.Marshal(in)
	return b
}

// FinishVideo hands the pieces over to be put together. Calling it again
// answers how far it is. A chat's is its sender pressing "send": it goes
// once every piece is here, which may be later (partHere).
func (a *App) FinishVideo(ctx context.Context, actor UploadActor, id int64, in VideoSent) (*VideoView, error) {
	client := in.client()
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		v, err := a.sendingVideo(ctx, tx, actor, id, " FOR UPDATE")
		if err == errVideoState && v.state != "failed" {
			return nil // handed over already
		}
		if err != nil {
			return err
		}
		if v.chat() {
			if _, err := tx.Exec(ctx, `UPDATE videos SET asked_at = coalesce(asked_at, now()), touched_at=now() WHERE id=$1`, id); err != nil {
				return err
			}
		}
		missing, err := missingParts(ctx, tx, v)
		if err != nil {
			return err
		}
		if len(missing) > 0 && v.chat() {
			return nil
		}
		if len(missing) > 0 {
			e := Err(http.StatusConflict, "VIDEO_MISSING", "some pieces of the video are not here")
			e.Details = map[string]any{"missing": missing}
			return e
		}
		return handOver(ctx, tx, v, client)
	})
	if err != nil {
		return nil, err
	}
	return a.Video(ctx, actor, id)
}

// VideoToRaw goes over to sending the file as it is, for a phone that could
// not make it after all: the same video, so the post that waits for it does
// not change; its pieces start again.
func (a *App) VideoToRaw(ctx context.Context, actor UploadActor, id int64) (*VideoView, error) {
	rules, err := readVideoRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	var old *video
	if err := a.inTx(ctx, func(tx pgx.Tx) error {
		v, err := a.sendingVideo(ctx, tx, actor, id, " FOR UPDATE")
		if err != nil {
			return err
		}
		if v.raw() {
			return nil
		}
		in := VideoIn{Route: "raw", Source: v.source, Start: v.start, End: v.end, Parts: videoParts("raw", v.source.Size, 0)}
		// as long as its chat takes them, not the plaza (review d70f746 B49-7)
		if v.chat() {
			rules.MaxMins = rules.Chat.kind(v.conv.Kind).MaxMins
		}
		if err := in.clean(rules); err != nil {
			return err
		}
		// kept in the database it is a minute at most, and a small file, as
		// when it is begun (review d70f746 B49-6)
		if v.chat() && a.uploadStore() == nil {
			if err := in.plainChat(); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `DELETE FROM video_parts WHERE video_id=$1`, id); err != nil {
			return err
		}
		old = v
		_, err = tx.Exec(ctx, `UPDATE videos SET route='raw', parts=$2, touched_at=now() WHERE id=$1`, id, in.Parts)
		return err
	}); err != nil {
		return nil, err
	}
	if old != nil {
		a.dropVideoParts(ctx, old)
	}
	return a.Video(ctx, actor, id)
}

// Video answers how far a video is: a post's to those of its store who write
// its posts, a chat's only to who sent it (review d70f746 B49-18: the other
// staff read whom it went to).
func (a *App) Video(ctx context.Context, actor UploadActor, id int64) (*VideoView, error) {
	v, err := scanVideo(a.DB.QueryRow(ctx, `SELECT `+videoCols+` FROM videos WHERE id=$1 AND ($4::bigint = 0 OR branch_id = $4)
		AND (($4::bigint <> 0 AND use = 'post') OR (actor_type=$2 AND actor_id=$3))`, id, actor.Type, actor.ID, actor.Branch))
	if err != nil {
		return nil, err
	}
	return a.videoView(ctx, a.DB, v, actor)
}

// CancelVideo gives up a video that is not made yet. A chat's that did not
// go is put away: its bubble is gone from its sender's page.
func (a *App) CancelVideo(ctx context.Context, actor UploadActor, id int64) error {
	var v *video
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := videoGoing(ctx, tx, id); err != nil {
			return err
		}
		var err error
		if v, err = a.sendingVideo(ctx, tx, actor, id, " FOR UPDATE"); err != nil && err != errVideoState {
			return err
		}
		if v.chat() && v.state == "failed" {
			_, err := tx.Exec(ctx, `UPDATE videos SET put_away_at = coalesce(put_away_at, now()) WHERE id=$1`, id)
			return err
		}
		if v.chat() && v.state == "ready" {
			return errChatVideoGone // it is in the chat: "recall" there takes it back
		}
		return failVideo(ctx, tx, id, "cancelled", "")
	})
	if err == nil {
		a.dropVideoParts(ctx, v)
	}
	return err
}

// dropVideoParts deletes a video's pieces; what is left behind the store's
// own rule removes within a day or two.
func (a *App) dropVideoParts(ctx context.Context, v *video) {
	if v.chat() {
		// a chat's kept here without an object store
		if _, err := a.DB.Exec(ctx, `UPDATE video_parts SET content = NULL WHERE video_id=$1 AND content IS NOT NULL`, v.id); err != nil {
			return
		}
	}
	store := a.objects()
	if store == nil {
		return
	}
	for n := 1; n <= v.parts; n++ {
		if store.Delete(ctx, storage.Private, v.partKey(n)) != nil {
			return
		}
	}
}

// ---- watching it ----

// videoFiles are the files of a video people read: itself, its cover, its
// copy at 480p.
var videoFiles = map[string]string{"": "object", "poster": "poster_object", "small": "small_object"}

// VideoLocation answers where a file of a finished video (videoFiles) is read
// from. Anybody reads one that is out in a post; before that only who sent it
// does, and the platform, which looks at it (§6.5, §10.2; review d70f746
// B49-1: whoever had the link watched one the model had held).
func (a *App) VideoLocation(ctx context.Context, token, file string, who FileViewer) (string, error) {
	store := a.objects()
	if store == nil {
		return "", errVideoNotFound
	}
	var key, actor string
	var actorID, branchID int64
	var out, gone, home bool
	// one whose posts were all taken down is not given out any more, but to
	// the platform
	err := a.DB.QueryRow(ctx, `SELECT u.key, v.actor_type, v.actor_id, coalesce(v.branch_id, 0),
			EXISTS (SELECT 1 FROM posts WHERE `+postVideoID+` = v.id AND status IN ('published', 'folded'))
				OR EXISTS (SELECT 1 FROM house_listings h WHERE `+houseVideoIn+` AND h.status IN ('published', 'folded')) AND `+videoLetOut+`,
			(EXISTS (SELECT 1 FROM posts WHERE `+postVideoID+` = v.id) OR EXISTS (SELECT 1 FROM house_listings h WHERE `+houseVideoIn+`))
				AND NOT EXISTS (SELECT 1 FROM posts WHERE `+postVideoID+` = v.id AND status NOT IN ('deleted', 'removed'))
				AND NOT EXISTS (SELECT 1 FROM house_listings h WHERE `+houseVideoIn+` AND h.status NOT IN ('deleted', 'removed')),
			EXISTS (SELECT 1 FROM house_listings h WHERE `+houseVideoIn+` AND h.branch_id = v.branch_id)
		FROM videos v JOIN uploads u ON u.token = v.`+videoFiles[file]+`
		WHERE v.token=$1 AND v.use='post' AND u.state='ready' AND u.bucket='public'`, token).Scan(&key, &actor, &actorID, &branchID, &out, &gone, &home)
	if isNoRows(err) {
		return "", errVideoNotFound
	}
	if err != nil {
		return "", err
	}
	// the store's who looks after its posts, and of a home's video, its homes
	// (their page lists it too: review 1184f67 B46-7)
	theirs := actor == "customer" && who.CustomerID != 0 && who.CustomerID == actorID ||
		actor == "staff" && (who.staffMay(branchID, PermPostWrite) || home && who.staffMay(branchID, PermHouseWrite))
	if !out && !who.Platform && (gone || !theirs) {
		return "", errVideoNotFound
	}
	return store.PublicURL(key), nil
}

// ---- the platform ----

// VideoRow is a video as the platform's page lists it: which way it went,
// how long each step took, what went wrong (§12).
type VideoRow struct {
	ID int64 `json:"id"`
	// Store is the store that sent it, Customer the customer's name
	Store    string          `json:"store,omitempty"`
	Customer string          `json:"customer,omitempty"`
	Route    string          `json:"route"`
	State    string          `json:"state"`
	Error    string          `json:"error,omitempty"`
	Detail   string          `json:"detail,omitempty"`
	Secs     float64         `json:"secs"`
	Source   VideoSource     `json:"source"`
	Size     int64           `json:"size"`
	Rendered bool            `json:"rendered"`
	Verdict  string          `json:"verdict"`
	Reason   string          `json:"reason,omitempty"`
	Client   json.RawMessage `json:"client"`
	At       time.Time       `json:"at"`
	SentAt   *time.Time      `json:"sent_at,omitempty"`
	MadeAt   *time.Time      `json:"made_at,omitempty"`
	ReadyAt  *time.Time      `json:"ready_at,omitempty"`
}

// VideoRulesPage is what the platform's page of the videos shows.
type VideoRulesPage struct {
	Rules    VideoRules `json:"rules"`
	Defaults VideoRules `json:"defaults"`
	// On: there is an object store, without which stores send a minute at most
	On bool `json:"on"`
	// SentToday: bytes sent in the last 24 hours, by everybody
	SentToday int64      `json:"sent_today"`
	Latest    []VideoRow `json:"latest"`
}

// VideoRulesOf answers the numbers and the latest videos.
func (a *App) VideoRulesOf(ctx context.Context) (*VideoRulesPage, error) {
	r, err := readVideoRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	out := &VideoRulesPage{Rules: r, Defaults: defaultVideoRules(), On: a.uploadStore() != nil, Latest: []VideoRow{}}
	if err := a.DB.QueryRow(ctx, `SELECT coalesce(sum(sent_bytes), 0)::bigint FROM videos WHERE created_at > now() - interval '1 day'`).Scan(&out.SentToday); err != nil {
		return nil, err
	}
	err = rowsEach(ctx, a.DB, `SELECT v.id, coalesce(b.name, ''), CASE WHEN v.actor_type='customer' THEN coalesce(nullif(c.nickname, ''), '食客') ELSE '' END, v.route, v.state, v.error, v.detail, v.secs, v.source, v.size, v.rendered, v.ai_verdict,
			v.ai_reason, v.client, v.created_at, v.sent_at, v.made_at, v.ready_at
		FROM videos v LEFT JOIN branches b ON b.id = v.branch_id LEFT JOIN customers c ON v.actor_type='customer' AND c.id = v.actor_id
		WHERE v.use='post' ORDER BY v.id DESC LIMIT 50`, nil, func(r pgx.Rows) error {
		var v VideoRow
		var source []byte
		if err := r.Scan(&v.ID, &v.Store, &v.Customer, &v.Route, &v.State, &v.Error, &v.Detail, &v.Secs, &source, &v.Size, &v.Rendered, &v.Verdict,
			&v.Reason, &v.Client, &v.At, &v.SentAt, &v.MadeAt, &v.ReadyAt); err != nil {
			return err
		}
		_ = json.Unmarshal(source, &v.Source)
		out.Latest = append(out.Latest, v)
		return nil
	})
	return out, err
}

// SaveVideoRules changes the numbers; a video begun before keeps its format.
// A page that says nothing of the chats' keeps theirs, and a kind of chat it
// does not name keeps its own.
func (a *App) SaveVideoRules(ctx context.Context, actor AdminActor, r VideoRules) (VideoRules, error) {
	was, err := readVideoRules(ctx, a.DB)
	if err != nil {
		return r, err
	}
	if r.Chat.Kinds == nil && r.Chat.KeepDays == 0 {
		r.Chat = was.Chat
	}
	for k, v := range was.Chat.Kinds {
		if _, ok := r.Chat.Kinds[k]; !ok {
			if r.Chat.Kinds == nil {
				r.Chat.Kinds = map[string]ChatVideoKind{}
			}
			r.Chat.Kinds[k] = v
		}
	}
	if err := r.check(); err != nil {
		return r, err
	}
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockCommunity(ctx, tx); err != nil {
			return err
		}
		old, err := readVideoRules(ctx, tx)
		if err != nil {
			return err
		}
		b, _ := json.Marshal(r)
		if _, err := tx.Exec(ctx, `INSERT INTO community_settings (id, video_rules) VALUES (true, $1)
			ON CONFLICT (id) DO UPDATE SET video_rules=$1`, b); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "community.video_rules", "community_settings", 0, map[string]any{"from": old, "rules": r})
	})
	return r, err
}

// videoClock is a second of a video as people say it: 8:20, 1:02:05.
func videoClock(secs float64) string {
	s := int(math.Max(0, math.Round(secs)))
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// postQuote names a store's post in a message to it.
func postQuote(body string) string {
	body = strings.Join(strings.Fields(body), " ")
	if utf8.RuneCountInString(body) == 0 {
		return "（只有视频，没有文字）"
	}
	return "“" + cutText(body, 40) + "”"
}
