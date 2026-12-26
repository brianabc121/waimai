package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The videos of customers' posts (docs/PLAZA_VIDEO_DESIGN.md §10, §11):
// everybody may send one of up to half an hour, a few a day. A customer's
// post is written while its video is on its way and goes out by itself, or
// waits for a person at the platform: a customer's first videos do, so does
// a long one, and one the model is not sure of. A video that is not the
// writer's own is taken down, and the second one stops their videos for a
// month.

const (
	// videoStopCount copied videos stop a customer's, or a store's, for videoStopDays
	videoStopCount = 2
	videoStopDays  = 30
)

// ---- who may send one ----

// videoStop is until when somebody sends no videos because some of theirs
// were not their own; nil: they may. An appeal won takes its video out of
// the count.
func videoStop(ctx context.Context, q Querier, customerID, branchID int64) (*time.Time, error) {
	var n int
	var last *time.Time
	if err := q.QueryRow(ctx, `SELECT count(*), max(created_at) FROM moderation_actions WHERE copied AND appeal <> 'overturned'
		AND (customer_id = nullif($1::bigint, 0) OR branch_id = nullif($2::bigint, 0))`, customerID, branchID).Scan(&n, &last); err != nil {
		return nil, err
	}
	if n < videoStopCount {
		return nil, nil
	}
	until := last.Add(videoStopDays * 24 * time.Hour)
	if !until.After(time.Now()) {
		return nil, nil
	}
	return &until, nil
}

// day is what a customer may send a day: fewer who signed up this week (§11).
func (r VideoRules) day(rules CommunityRules, w *writerState) videoDay {
	if time.Since(w.joined) < time.Duration(rules.NewDays)*24*time.Hour {
		return videoDay{r.NewCount, r.NewMins}
	}
	return videoDay{r.PersonCount, r.PersonMins}
}

// customerVideoWhy says why a customer may send no video now, "" when they may.
func customerVideoWhy(ctx context.Context, q Querier, rules CommunityRules, w *writerState, customerID int64, p *plazaInfo) (string, *time.Time, error) {
	until, err := videoStop(ctx, q, customerID, 0)
	if err != nil {
		return "", nil, err
	}
	switch {
	case until != nil:
		return "copied", until, nil
	case w.level(rules) == "limited":
		return "limited", nil, nil
	case p != nil && !p.CustomerVideo:
		return "country", nil, nil
	}
	return "", nil, nil
}

// videoPlaza is the city a customer writes in: the one their page shows,
// else the one they last wrote in; nil when neither is known.
func videoPlaza(ctx context.Context, q Querier, customerID, plazaID int64) (*plazaInfo, error) {
	if plazaID == 0 {
		err := q.QueryRow(ctx, `SELECT coalesce(plaza_id, 0) FROM community_profiles WHERE customer_id=$1`, customerID).Scan(&plazaID)
		if err != nil && !isNoRows(err) {
			return nil, err
		}
	}
	if plazaID == 0 {
		return nil, nil
	}
	p, err := loadPlaza(ctx, q, plazaID)
	if err == errPlazaNotFound {
		return nil, nil
	}
	return p, err
}

// videosOut counts a customer's posts with a video that are out, but for one.
func videosOut(ctx context.Context, q Querier, customerID, except int64) (int, error) {
	var n int
	err := q.QueryRow(ctx, `SELECT count(*) FROM posts WHERE customer_id=$1 AND id <> $2 AND status IN ('published', 'folded')
		AND media->0->>'t' = 'video'`, customerID, except).Scan(&n)
	return n, err
}

// CustomerVideoRoom answers what a customer may send now.
func (a *App) CustomerVideoRoom(ctx context.Context, customerID, plazaID int64) (*VideoRoom, error) {
	r, err := readVideoRules(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return nil, err
	}
	w, err := a.writer(ctx, a.DB, customerID)
	if err != nil {
		return nil, err
	}
	out, err := a.videoRoom(ctx, r, UploadActor{Type: "customer", ID: customerID}, r.day(rules, w))
	if err != nil {
		return nil, err
	}
	out.PlainSecs, out.HeldSecs = 0, r.HeldMins*60
	n, err := videosOut(ctx, a.DB, customerID, 0)
	if err != nil {
		return nil, err
	}
	out.First, out.Unseen = max(0, r.HeldFirst-n), !a.aiReviewOn(rules)
	p, err := videoPlaza(ctx, a.DB, customerID, plazaID)
	if err != nil {
		return nil, err
	}
	out.Why, out.Until, err = customerVideoWhy(ctx, a.DB, rules, w, customerID, p)
	return out, err
}

// BeginCustomerVideo writes a customer's video down before its first piece
// is sent. They pass what a post of theirs does, so that nobody sends half
// an hour of video for a post they may not write.
func (a *App) BeginCustomerVideo(ctx context.Context, customerID int64, in VideoIn) (*VideoView, error) {
	return a.beginVideo(ctx, UploadActor{Type: "customer", ID: customerID}, in, videoBegin{use: "post"}, func(tx pgx.Tx) error {
		return lockWriter(ctx, tx, customerID)
	}, func(tx pgx.Tx, r VideoRules) (videoDay, error) {
		w, rules, err := a.mayWrite(ctx, tx, customerID, "video", 0)
		if err != nil {
			return videoDay{}, err
		}
		p, err := videoPlaza(ctx, tx, customerID, in.PlazaID)
		if err != nil {
			return videoDay{}, err
		}
		why, until, err := customerVideoWhy(ctx, tx, rules, w, customerID, p)
		if err != nil {
			return videoDay{}, err
		}
		if why != "" {
			return videoDay{}, errVideoWhy(why, until)
		}
		if p != nil {
			// "edit": the wait of a slow city is for the post, not the video
			if _, err := a.checkPlace(ctx, tx, rules, w, customerID, p, "edit", true); err != nil {
				return videoDay{}, err
			}
		}
		return r.day(rules, w), nil
	})
}

// ---- the post it is in ----

// errVideoStays: the video of a post that is out is not changed.
var errVideoStays = Err(http.StatusConflict, "VIDEO_STAYS", "the video of a post that is out stays: delete the post, or write another")

// mediaOf is a post's entry for a video: how it looks, and its cover (one of
// the writer's own pictures, or the still this server takes).
func (v *video) mediaOf(m PostMedia, cover string) PostMedia {
	out := PostMedia{T: "video", URL: v.url(), Poster: v.url() + "/poster", Video: v.id, Secs: int(math.Round(v.secs)),
		W: min(max(m.W, 0), 1<<16), H: min(max(m.H, 0), 1<<16)}
	if v.state == "ready" {
		out = v.made(out)
	}
	if cover != "" {
		out.Poster = cover
	}
	return out
}

// longVideo is the number of the long video of a post's media, 0: none.
func longVideo(media []PostMedia) int64 {
	if len(media) == 0 {
		return 0
	}
	return media[0].Video
}

// readCustomerVideo checks the video of a customer's post (0: a new one) is
// their own, on its way or made, and in no other post of theirs; a cover
// they chose is a picture of theirs.
func readCustomerVideo(ctx context.Context, q Querier, customerID, postID int64, m PostMedia) ([]PostMedia, error) {
	v, err := scanVideo(q.QueryRow(ctx, `SELECT `+videoCols+` FROM videos WHERE id=$1 AND actor_type='customer' AND actor_id=$2 AND use='post' FOR SHARE`,
		m.Video, customerID))
	if err == errVideoNotFound {
		return nil, ErrValidation("the video of the post is not one uploaded here")
	}
	if err != nil {
		return nil, err
	}
	if v.state == "failed" {
		return nil, Err(http.StatusConflict, "VIDEO_FAILED", "the video did not come out, pick another")
	}
	var other bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM posts WHERE `+postVideoID+` = $1 AND id <> $2 AND status NOT IN ('deleted', 'removed'))`,
		v.id, postID).Scan(&other); err != nil {
		return nil, err
	}
	if other {
		return nil, ErrValidation("this video is in another post of yours")
	}
	if err := videoTakenDown(ctx, q, customerID, 0, PostMedia{URL: v.url()}); err != nil {
		return nil, err
	}
	cover := ""
	if postPhotoRe.MatchString(m.Poster) {
		if _, _, err := readPhotos(ctx, q, customerID, []PostPhoto{{URL: m.Poster}}); err != nil {
			return nil, err
		}
		cover = m.Poster
	}
	return []PostMedia{v.mediaOf(m, cover)}, nil
}

// readCustomerMedia checks the pictures, or the video, of a customer's post.
func readCustomerMedia(ctx context.Context, q Querier, customerID, postID int64, in CustomerPostIn) ([]PostMedia, []string, error) {
	if in.Video != nil {
		m, err := readCustomerVideo(ctx, q, customerID, postID, *in.Video)
		return m, nil, err
	}
	return readPhotos(ctx, q, customerID, in.Photos)
}

// photoTokens are the pictures of a post kept, as samePhotos compares them.
func photoTokens(media []PostMedia) []string {
	var out []string
	for _, m := range media {
		if t := postPhotoRe.FindStringSubmatch(m.URL); m.T == "image" && t != nil {
			out = append(out, t[1])
		}
	}
	return out
}

// heldBy says why the platform looks at a customer's post before it is out,
// "" when it need not: a word to watch; the same text or picture again
// (§12.3); a strict city; a writer new here or decided against lately.
// postID is the post when it is there already, counted how many of the
// writer's posts out it is.
func heldBy(ctx context.Context, q Querier, rules CommunityRules, w *writerState, chk *TextCheck, key string, photos []string, strict bool,
	postID int64, counted int) (string, error) {
	seen, err := seenBefore(ctx, q, key, postID)
	if err != nil {
		return "", err
	}
	pics, err := samePhotos(ctx, q, photos, postID)
	if err != nil {
		return "", err
	}
	switch {
	case chk.Held || chk.Rude:
		return "words", nil
	case key != "" && seen >= rules.SameCount-1 || pics >= rules.SameCount-1:
		return "dupe", nil
	case strict:
		return "strict", nil
	// an account of the platform is not new (docs/OPS_API_DESIGN.md YY23)
	case w.level(rules) == "limited" || !w.ops && w.posts-counted < rules.NewHeld || w.heldNoOrder(rules):
		return "prereview", nil
	}
	return "", nil
}

// videoHeldBy says why a person at the platform looks at a customer's video
// before it is out (§10.2): the model is not sure of it, or did not look;
// it is one of their first; it is long.
func videoHeldBy(ctx context.Context, q Querier, r VideoRules, customerID, postID int64, v *video) ([]string, error) {
	if v == nil || v.cleared {
		return nil, nil
	}
	var out []string
	switch v.verdict {
	case "pass":
	case "off":
		out = append(out, "video_unseen")
	default:
		out = append(out, "ai")
	}
	if r.HeldFirst > 0 {
		n, err := videosOut(ctx, q, customerID, postID)
		if err != nil {
			return nil, err
		}
		if n < r.HeldFirst {
			out = append(out, "video_new")
		}
	}
	if r.HeldMins > 0 && v.secs > float64(r.HeldMins*60)+1 {
		out = append(out, "video_long")
	}
	return out, nil
}

// videoSaid is what the model said of a video's frames, for a case.
func videoSaid(ctx context.Context, q Querier, v *video) (aiVerdict, error) {
	var marks []videoMark
	var raw []byte
	if err := q.QueryRow(ctx, `SELECT ai_marks FROM videos WHERE id=$1`, v.id).Scan(&raw); err != nil {
		return aiVerdict{}, err
	}
	_ = json.Unmarshal(raw, &marks)
	reason := "视频：" + v.reason
	for _, m := range marks {
		reason += fmt.Sprintf("；%s %s", videoClock(float64(m.T)), m.Note)
	}
	return aiVerdict{Verdict: v.verdict, Rule: v.rule, Reason: cutText(reason, 500)}, nil
}

// graver says one answer of the model matters more than another.
func (v aiVerdict) graver(than aiVerdict) bool {
	n := map[string]int{"error": 1, "suspect": 2, "violation": 3}
	return n[v.Verdict] > n[than.Verdict]
}

// withVideo puts the model's answer about a held post's words and its answer
// about the frames of its video together: the graver one is on the case.
func (a *App) withVideo(ctx context.Context, tx pgx.Tx, t *modTarget, said aiVerdict) (aiVerdict, error) {
	if t.Kind != "post" || longVideo(t.Media) == 0 {
		return said, nil
	}
	v, err := postVideoOf(ctx, tx, t.Media)
	if err == errVideoNotFound {
		return said, nil
	}
	if err != nil {
		return said, err
	}
	of, err := videoSaid(ctx, tx, v)
	if err != nil || !of.graver(said) {
		return said, err
	}
	return of, nil
}

// customerPostOut sends out a customer's post that waited for its video, or
// was changed while it did: straight out, to the model for its words, or to
// the platform. One whose video is not made yet goes on waiting. It answers
// where the post stands now.
func (a *App) customerPostOut(ctx context.Context, tx pgx.Tx, rules CommunityRules, postID int64) (string, error) {
	var customerID, plazaID int64
	var body, key string
	var raw []byte
	if err := tx.QueryRow(ctx, `SELECT customer_id, coalesce(plaza_id, 0), body, same_key, media FROM posts WHERE id=$1 AND author='customer' FOR UPDATE`, postID).
		Scan(&customerID, &plazaID, &body, &key, &raw); err != nil {
		return "", err
	}
	var media []PostMedia
	_ = json.Unmarshal(raw, &media)
	v, err := postVideoOf(ctx, tx, media)
	if err != nil && err != errVideoNotFound {
		return "", err
	}
	if v != nil {
		if v.state != "ready" {
			return "preparing", nil
		}
		// what it came out as, for the page to lay it out by
		media[0] = v.made(media[0])
		raw, _ = json.Marshal(media)
	}
	w, err := a.writer(ctx, tx, customerID)
	if err != nil {
		return "", err
	}
	chk, err := a.checkText(ctx, body, false)
	if err != nil {
		return "", err
	}
	place, err := postPlaza(ctx, tx, "customer", plazaID, 0)
	if err != nil {
		return "", err
	}
	// a city or a country that takes no posts any more: a person says what
	// becomes of one written before
	strict := false
	pc, err := a.checkPlace(ctx, tx, rules, w, customerID, place, "edit", true)
	var no *Error
	switch {
	case errors.As(err, &no):
		strict = true
	case err != nil:
		return "", err
	default:
		strict = pc.held
	}
	var srcs []string
	src, err := heldBy(ctx, tx, rules, w, chk, key, photoTokens(media), strict, postID, 0)
	if err != nil {
		return "", err
	}
	if src != "" {
		srcs = append(srcs, src)
	}
	if w.muted != nil || w.off || chk.Block || chk.Contact != "" {
		srcs = append(srcs, "stopped")
	}
	vr, err := readVideoRules(ctx, tx)
	if err != nil {
		return "", err
	}
	more, err := videoHeldBy(ctx, tx, vr, customerID, postID, v)
	if err != nil {
		return "", err
	}
	srcs = append(srcs, more...)
	// one of an account's picked for a person's look (docs/OPS_API_DESIGN.md YY23)
	why, err := opsHeldFor(ctx, tx, postID)
	if err != nil {
		return "", err
	}
	if why != "" {
		srcs = append(srcs, "ops_check")
	}
	status := "published"
	switch {
	case len(srcs) > 0:
		status = "pending"
	case a.aiReviewOn(rules):
		status = "checking"
	}
	if _, err := tx.Exec(ctx, `UPDATE posts SET status=$2, held = ($2 = 'pending'), media=$3, publish_at=now() WHERE id=$1`, postID, status, raw); err != nil {
		return "", err
	}
	if status == "pending" {
		src = srcs[0]
	}
	if err := a.afterCustomerPost(ctx, tx, rules, postID, customerID, status, src, chk); err != nil {
		return "", err
	}
	if v == nil {
		return status, nil
	}
	if status != "pending" {
		if status == "published" {
			err = customerVideoOut(ctx, tx, postID, customerID, body, media, false)
		}
		return status, err
	}
	for _, s := range srcs {
		c := caseIn{Kind: "post", ID: postID, CustomerID: customerID, Source: s, Priority: 2}
		if s == "ai" && v.verdict == "violation" {
			c.Priority = 1
		}
		id, err := openCase(ctx, tx, c)
		if err != nil {
			return "", err
		}
		if s != "ai" {
			continue
		}
		said, err := videoSaid(ctx, tx, v)
		if err != nil {
			return "", err
		}
		if _, err := tx.Exec(ctx, `UPDATE moderation_cases SET ai_verdict=$2, ai_rule=$3, ai_reason=$4 WHERE id=$1`, id, said.Verdict, said.Rule, said.Reason); err != nil {
			return "", err
		}
	}
	return status, tellVideo(ctx, tx, customerID, postID, "held", body, v.secs, nil)
}

// customerVideoOut is what follows a customer's post with a video going out:
// the first time it is new then, not when it was written, and its writer is
// told. cleared: a person at the platform looked at it.
func customerVideoOut(ctx context.Context, tx pgx.Tx, postID, customerID int64, body string, media []PostMedia, cleared bool) error {
	id := longVideo(media)
	if id == 0 || customerID == 0 {
		return nil
	}
	if cleared {
		if _, err := tx.Exec(ctx, `UPDATE videos SET cleared_at = coalesce(cleared_at, now()) WHERE id=$1`, id); err != nil {
			return err
		}
	}
	tag, err := tx.Exec(ctx, `UPDATE videos SET out_at=now() WHERE id=$1 AND out_at IS NULL`, id)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE posts SET publish_at=now() WHERE id=$1`, postID); err != nil {
		return err
	}
	if err := askSmall(ctx, tx, id); err != nil {
		return err
	}
	return tellVideo(ctx, tx, customerID, postID, "out", body, float64(media[0].Secs), nil)
}

// dropPostVideo gives up the video of a customer's post that is gone, when
// it is still on its way.
func dropPostVideo(ctx context.Context, tx pgx.Tx, media []PostMedia) error {
	if id := longVideo(media); id != 0 {
		return failVideo(ctx, tx, id, "cancelled", "")
	}
	return nil
}

// ---- telling the writer ----

// videoNotices say to a customer how their video is: held, out, or not made
// for one of the reasons of failVideo. "excerpt" is their words, or how long
// the video is.
var videoNotices = map[string]Message{
	"held": {Key: "community.video_held", Title: "平台先看一下你的视频", TitleEn: "The platform looks at your video first",
		Body: "{excerpt}。没问题就自动发出去，不用重新发。", BodyEn: "{excerpt}. It goes out by itself when all is well."},
	"out": {Key: "community.video_out", Title: "你的视频已发布", TitleEn: "Your video is out",
		Body: "{excerpt}", BodyEn: "{excerpt}"},
	"bad": {Key: "community.video_bad", Title: "你的视频没有发出去", TitleEn: "Your video did not go out",
		Body: "{excerpt}。这个视频文件读不出来，请换一个，或者用手机重新导出一次再发。", BodyEn: "{excerpt}. The file cannot be read: pick another, or export it again on your phone."},
	"server": {Key: "community.video_server", Title: "你的视频没有发出去", TitleEn: "Your video did not go out",
		Body: "{excerpt}。服务器没有处理好，请重新选一次视频。", BodyEn: "{excerpt}. The server had trouble with it: please pick the video again."},
	"expired": {Key: "community.video_expired", Title: "你的视频没有发出去", TitleEn: "Your video did not go out",
		Body: "{excerpt}。过了 24 小时还没有传完，请重新选一次视频。", BodyEn: "{excerpt}. It was not all sent within 24 hours: please pick the video again."},
	"stop": {Key: "community.video_stop", Title: "30 天内不能发视频", TitleEn: "No videos for 30 days",
		Body: "你有 {n} 条视频被认定不是自己拍的。还能发文字和图片，30 天后恢复。", BodyEn: "{n} of your videos were found not to be your own. You can still post words and pictures; videos are back after 30 days."},
}

func tellVideo(ctx context.Context, q Querier, customerID, postID int64, kind, body string, secs float64, args map[string]string) error {
	if kind == "short" || kind == "long" {
		kind = "bad"
	}
	m, ok := videoNotices[kind]
	if !ok {
		return nil
	}
	if args == nil {
		args = map[string]string{"excerpt": videoExcerpt(body, secs)}
	}
	pairs := make([]string, 0, len(args)*2)
	for k, v := range args {
		pairs = append(pairs, "{"+k+"}", v)
	}
	r := strings.NewReplacer(pairs...)
	m.Kind, m.Args, m.Body, m.BodyEn = "community", args, r.Replace(m.Body), r.Replace(m.BodyEn)
	m.Link = "/me/community"
	if postID != 0 {
		m.Link = fmt.Sprintf("/p/%d", postID)
	}
	return tell(ctx, q, customerID, m)
}

// videoExcerpt names a post with a video in a message, in no language when
// it has no words.
func videoExcerpt(body string, secs float64) string {
	body = strings.Join(strings.Fields(body), " ")
	if body == "" {
		return "▶ " + videoClock(secs)
	}
	return cutText(body, 60)
}

// ---- the platform looks at it (§10.3) ----

// ModVideo is the video of a case: its sheets of frames, where the model
// marked them, and where it is watched from.
type ModVideo struct {
	ID       int64       `json:"id"`
	State    string      `json:"state"`
	Error    string      `json:"error,omitempty"`
	Secs     float64     `json:"secs"`
	W        int         `json:"w"`
	H        int         `json:"h"`
	Size     int64       `json:"size"`
	URL      string      `json:"url,omitempty"`
	Poster   string      `json:"poster,omitempty"`
	Grid     videoGrid   `json:"grid"`
	Sheets   []string    `json:"sheets"`
	Marks    []videoMark `json:"marks"`
	Verdict  string      `json:"verdict"`
	Rule     int         `json:"rule"`
	Reason   string      `json:"reason"`
	Rendered bool        `json:"rendered"`
	Cleared  bool        `json:"cleared"`
	Source   VideoSource `json:"source"`
	// Copied: how many of the writer's videos were found not their own, and
	// StopUntil: they send none until then
	Copied    int        `json:"copied"`
	StopUntil *time.Time `json:"stop_until,omitempty"`
}

// modVideo is the long video of a case's post, nil when it has none.
func (a *App) modVideo(ctx context.Context, media []PostMedia, customerID, branchID int64) (*ModVideo, error) {
	id := longVideo(media)
	if id == 0 {
		return nil, nil
	}
	v, err := scanVideo(a.DB.QueryRow(ctx, `SELECT `+videoCols+` FROM videos WHERE id=$1`, id))
	if err == errVideoNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := &ModVideo{ID: v.id, State: v.state, Error: v.fault, Secs: v.secs, W: v.w, H: v.h, Size: v.size, Sheets: []string{}, Marks: []videoMark{},
		Verdict: v.verdict, Rule: v.rule, Reason: v.reason, Cleared: v.cleared, Source: v.source}
	var grid, marks []byte
	var tokens []string
	if err := a.DB.QueryRow(ctx, `SELECT sheet_grid, ai_marks, rendered, (SELECT coalesce(array_agg(object ORDER BY n), '{}') FROM video_sheets WHERE video_id=$1),
			(SELECT count(*) FROM moderation_actions WHERE copied AND appeal <> 'overturned'
				AND (customer_id = nullif($2::bigint, 0) OR branch_id = nullif($3::bigint, 0)))
		FROM videos WHERE id=$1`, id, customerID, branchID).Scan(&grid, &marks, &out.Rendered, &tokens, &out.Copied); err != nil {
		return nil, err
	}
	_ = json.Unmarshal(grid, &out.Grid)
	_ = json.Unmarshal(marks, &out.Marks)
	if out.Grid.Times == nil {
		out.Grid.Times = []float64{}
	}
	if out.StopUntil, err = videoStop(ctx, a.DB, customerID, branchID); err != nil {
		return nil, err
	}
	// the platform reads the file itself: the address people watch it at is
	// closed once a post is taken down (VideoLocation), and an appeal is
	// decided after that
	at := func(token *string) (string, error) {
		if token == nil {
			return "", nil
		}
		f, err := a.fileOf(ctx, nil, token)
		if err == ErrNotFound {
			return "", nil
		}
		return f.URL, err
	}
	if out.URL, err = at(v.object); err != nil {
		return nil, err
	}
	if out.Poster, err = at(v.poster); err != nil {
		return nil, err
	}
	for i := range tokens {
		url, err := at(&tokens[i])
		if err != nil {
			return nil, err
		}
		out.Sheets = append(out.Sheets, url)
	}
	return out, nil
}

// videoStops tells a writer whose video was found not to be their own, for
// the second time or more, that they send none for a while; for a store the
// words to put after the message about its post.
func videoStops(ctx context.Context, tx pgx.Tx, t *modTarget) (string, error) {
	until, err := videoStop(ctx, tx, t.CustomerID, t.BranchID)
	if err != nil || until == nil {
		return "", err
	}
	if t.CustomerID == 0 {
		return fmt.Sprintf("有不止一条视频被认定不是自己拍的，%d 天内不能发视频，文字和图片照常。", videoStopDays), nil
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM moderation_actions WHERE copied AND appeal <> 'overturned' AND customer_id=$1`, t.CustomerID).Scan(&n); err != nil {
		return "", err
	}
	return "", tellVideo(ctx, tx, t.CustomerID, 0, "stop", "", 0, map[string]string{"n": fmt.Sprint(n)})
}

// postPageRe finds the post in a link to it, whatever language it is in.
var postPageRe = regexp.MustCompile(`(?:^|/)p/([0-9]{1,15})(?:[/?#]|$)`)

// OpenCaseIn is a post the platform looks at without waiting for a report:
// its link, as somebody who complains gives it (§10.4).
type OpenCaseIn struct {
	Link string `json:"link"`
	Note string `json:"note"`
}

// OpenPostCase opens the case of a post by its link, or finds the one open.
func (a *App) OpenPostCase(ctx context.Context, actor AdminActor, in OpenCaseIn) (int64, error) {
	m := postPageRe.FindStringSubmatch(strings.TrimSpace(in.Link))
	if m == nil {
		return 0, ErrValidation("paste the link of a post")
	}
	postID, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return 0, ErrValidation("paste the link of a post")
	}
	var id int64
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		t, err := a.loadTarget(ctx, tx, "post", postID, true)
		if err != nil && err != ErrNotFound {
			return err
		}
		if t == nil || !slices.Contains([]string{"published", "folded", "pending", "checking"}, t.Status) {
			return Err(http.StatusNotFound, "POST_GONE", "this post is not there, or was taken down already")
		}
		if id, err = openCase(ctx, tx, caseIn{Kind: "post", ID: t.ID, CustomerID: t.CustomerID, BranchID: t.BranchID, Source: "manual", Priority: 1}); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "community.case_open", "moderation_case", id, map[string]any{"post": t.ID, "note": cutText(strings.TrimSpace(in.Note), 300)})
	})
	return id, err
}
