package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/media"
	"github.com/brianabc121/waimai/internal/storage"
)

// What the server does with a video (docs/PLAZA_VIDEO_DESIGN.md §8, §10.1):
// the pieces are joined (seconds), a file that is not to the format is
// converted (minutes, in turn with the training videos), the model looks at
// the sheets of frames, and the posts that waited go out (PublishDuePosts),
// or wait for a person at the platform.

// videoJob is a step of a video.
type videoJob struct {
	Video int64 `json:"video"`
	// Chat: a chat's, which goes before the posts' (claimJob): somebody waits for it
	Chat bool `json:"chat,omitempty"`
	// Ops: an account of the platform's, which goes after everyone's
	// (docs/OPS_API_DESIGN.md YY44)
	Ops bool `json:"ops,omitempty"`
}

// videoJobs have a lane of their own, two at a time: joining takes seconds
// and must not wait behind a file being converted (§14.3). mediaJobs are the
// lane of what keeps the media container busy for minutes, one at a time.
var (
	videoJobs = []string{"video_join", "video_check", "video_send"}
	mediaJobs = slices.Concat(trainingJobs, []string{"video_render", smallJob})
	// videoKinds are every job of a video; video_send sends a chat's into
	// its conversation (videos_chat.go)
	videoKinds = []string{"video_join", "video_render", "video_check", "video_send", smallJob}
)

// errVideoResend: the job of a video cannot be run again.
var errVideoResend = Err(http.StatusConflict, "VIDEO_RESEND", "the pieces of the video are gone: it has to be sent again")

const videoLoops = 2

// runVideoJobs runs a turn of the videos' lane: two loops, and while one is
// busy the other keeps looking for what comes.
func (a *App) runVideoJobs(ctx context.Context) (int, error) {
	var busy, total atomic.Int32
	var wg sync.WaitGroup
	idle := make(chan struct{}) // closed when neither has anything to do
	errs := make([]error, videoLoops)
	busy.Store(videoLoops)
	for i := range videoLoops {
		wg.Go(func() {
			for {
				n, err := a.runLane(ctx, laneVideo)
				total.Add(int32(n)) // #nosec G115 -- a turn runs a few jobs
				if n > 0 && err == nil {
					continue
				}
				errs[i] = err
				if busy.Add(-1) == 0 {
					close(idle)
					return
				}
				if err != nil {
					return
				}
				select {
				case <-ctx.Done():
					return
				case <-idle:
					return
				case <-time.After(time.Second):
				}
				if busy.Add(1) == 1 {
					return // the other finished just now
				}
			}
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return int(total.Load()), err
		}
	}
	return int(total.Load()), ctx.Err()
}

func (a *App) videoIn(ctx context.Context, id int64, state string) (*video, error) {
	v, err := scanVideo(a.DB.QueryRow(ctx, `UPDATE videos SET started_at = coalesce(started_at, now()) WHERE id=$1 AND state=$2 RETURNING `+videoCols, id, state))
	if err == errVideoNotFound {
		return nil, nil // given up, or done already
	}
	return v, err
}

// keepVideoFile keeps a file the server made of a video.
func (a *App) keepVideoFile(ctx context.Context, store storage.Store, kind string, branchID int64, mime string, r io.Reader, size int64) (string, error) {
	k := uploadKinds[kind]
	token := newUploadToken()
	key := objectKey(kind, k, token, mime)
	var id int64
	if err := a.DB.QueryRow(ctx, `INSERT INTO uploads (token, kind, bucket, key, mime, size, branch_id, actor_type, direct, state)
		VALUES ($1,$2,$3,$4,$5,$6,nullif($7,0),'system',false,'pending') RETURNING id`,
		token, kind, string(k.bucket), key, mime, size, branchID).Scan(&id); err != nil {
		return "", err
	}
	if err := store.PutReader(ctx, k.bucket, key, mime, cacheOf(k.bucket), r, size); err != nil {
		return "", wrap("store video", err)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE uploads SET state='ready', confirmed_at=now() WHERE id=$1`, id); err != nil {
		return "", err
	}
	return token, nil
}

// runVideoMake joins a video's pieces, or, when render says so, has it
// converted; one that cannot be joined goes on to be converted.
func (a *App) runVideoMake(ctx context.Context, id int64, render bool) error {
	state := "joining"
	if render {
		state = "rendering"
	}
	v, err := a.videoIn(ctx, id, state)
	if err != nil || v == nil {
		return err
	}
	store := a.objects()
	if store == nil && !v.chat() {
		return a.videoJobError(ctx, id, fmt.Errorf("video %d: the object store is not set up", id))
	}
	var pieces []media.Piece
	if v.chat() {
		// sealed on their way here, opened as they are read
		if pieces, err = a.chatPieces(ctx, v); err != nil {
			return err
		}
	} else if err := rowsEach(ctx, a.DB, `SELECT n, size FROM video_parts WHERE video_id=$1 ORDER BY n`, []any{id}, func(r pgx.Rows) error {
		var n int
		p := media.Piece{}
		if err := r.Scan(&n, &p.Size); err != nil {
			return err
		}
		p.Open = func() (io.ReadCloser, error) { return store.Open(ctx, storage.Private, v.partKey(n)) }
		pieces = append(pieces, p)
		return nil
	}); err != nil {
		return err
	}
	rules, err := readVideoRules(ctx, a.DB)
	if err != nil {
		return err
	}
	in := media.LongIn{Segs: !v.raw(), Render: render, MaxSec: v.longest(), Side: v.format.Side, FPS: v.format.FPS, Kbps: v.format.Kbps,
		Every: float64(rules.EverySecs)}
	if v.chat() {
		// a conversation of two is not looked at, a group's is (Q8)
		in.Every = 0
		if look, err := a.chatLooks(ctx, v); err != nil {
			return err
		} else if look {
			in.Every = float64(rules.EverySecs)
		}
	}
	// a file sent whole is not cut when all of it is kept: it may be copied then
	if v.raw() && (v.start > 0.05 || v.end < v.source.Secs-0.1) {
		in.Start, in.End = v.start, v.end
	}
	body := media.Pieces(pieces)
	out, err := a.media.Long(ctx, body, in)
	body.Close()
	if e := media.AsError(err); e != nil && e.Code == media.CodeRender && !render {
		return a.inTx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `UPDATE videos SET state='rendering' WHERE id=$1 AND state='joining'`, id)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			return enqueue(ctx, tx, "video_render", videoJob{Video: id, Chat: v.chat(), Ops: opsVideoJob(ctx, tx, v)})
		})
	}
	if err != nil {
		return a.videoJobError(ctx, id, err)
	}
	defer out.Close()
	if v.chat() {
		return a.chatVideoMade(ctx, v, state, out)
	}
	object, err := a.keepVideoFile(ctx, store, "video", v.branchID, "video/mp4", out.Body, out.Size)
	if err != nil {
		return a.videoJobError(ctx, id, err)
	}
	poster, err := a.keepVideoFile(ctx, store, "video_poster", v.branchID, jpegOnly, bytes.NewReader(out.Poster), int64(len(out.Poster)))
	if err != nil {
		return a.videoJobError(ctx, id, err)
	}
	sheets := make([]string, len(out.Sheets))
	for i, b := range out.Sheets {
		if sheets[i], err = a.keepVideoFile(ctx, store, "video_sheet", v.branchID, jpegOnly, bytes.NewReader(b), int64(len(b))); err != nil {
			return a.videoJobError(ctx, id, err)
		}
	}
	community, err := a.communityRules(ctx)
	if err != nil {
		return err
	}
	grid, _ := json.Marshal(videoGrid{Cols: out.Cols, Rows: out.Rows, CellW: out.CellW, CellH: out.CellH, Times: out.Times})
	look := a.aiReviewOn(community) && len(sheets) > 0
	made := false
	if err := a.inTx(ctx, func(tx pgx.Tx) error {
		made = false
		next, verdict := "checking", ""
		if !look {
			next, verdict = "ready", "off"
		}
		tag, err := tx.Exec(ctx, `UPDATE videos SET state=$3, ai_verdict=$4, object=$5, size=$6, width=$7, height=$8, secs=$9, poster_object=$10,
				sheet_grid=$11, rendered=$12, made_at=now(), ready_at = CASE WHEN $3 = 'ready' THEN now() END, error='', detail=''
			WHERE id=$1 AND state=$2`, id, state, next, verdict, object, out.Size, out.Width, out.Height, out.Seconds, poster, grid, out.Rendered)
		if err != nil || tag.RowsAffected() == 0 {
			return err // given up meanwhile: the files are swept away unused
		}
		made = true
		if _, err := tx.Exec(ctx, `INSERT INTO video_sheets (video_id, n, object) SELECT $1, n, o FROM unnest($2::text[]) WITH ORDINALITY AS t(o, n)
			ON CONFLICT (video_id, n) DO UPDATE SET object = EXCLUDED.object`, id, sheets); err != nil {
			return err
		}
		if look {
			return enqueue(ctx, tx, "video_check", videoJob{Video: id})
		}
		return nil
	}); err != nil {
		return err
	}
	if !made {
		return nil
	}
	a.dropVideoParts(ctx, v)
	if !look {
		return a.videoSettled(ctx)
	}
	return nil
}

// videoSettled sends out what waited for a video. A post that fails on it is
// tried again by the worker's next turn, so the video's job is not.
func (a *App) videoSettled(ctx context.Context) error {
	if _, err := a.PublishDuePosts(ctx); err != nil && ctx.Err() == nil {
		log.Printf("posts of a finished video: %v", err)
	}
	return ctx.Err()
}

// videoJobError ends a step: a problem with the file is told to its sender
// and not tried again; anything else is, until the last try.
func (a *App) videoJobError(ctx context.Context, id int64, err error) error {
	fail := func(code, detail string) error {
		return a.inTx(ctx, func(tx pgx.Tx) error { return failVideo(ctx, tx, id, code, detail) })
	}
	if e := media.AsError(err); e != nil && e.Code != media.CodeNoTools {
		code := map[string]string{media.CodeShort: "short", media.CodeLong: "long"}[e.Code]
		if code == "" {
			code = "bad"
		}
		return fail(code, e.Msg)
	}
	if lastJobTry(ctx) {
		ctx = context.WithoutCancel(ctx)
		if err := fail("server", err.Error()); err != nil {
			log.Printf("video %d: %v", id, err)
		}
	}
	return err
}

// videoFaults say to a store why its video did not come out.
var videoFaults = map[string]string{
	"bad":     "这个视频文件读不出来，换一个视频，或者用手机重新导出一次再发",
	"short":   "视频太短",
	"long":    "视频超过了最长的时间",
	"server":  "服务器没有处理好，请重新发一次",
	"expired": "过了 24 小时视频还没有传完",
}

// failVideo ends a video that is not made, and tells the store, or the
// customer, of each post that waited for it.
func failVideo(ctx context.Context, tx pgx.Tx, id int64, code, detail string) error {
	tag, err := tx.Exec(ctx, `UPDATE videos SET state='failed', error=$2, detail=$3, touched_at=now() WHERE id=$1 AND state NOT IN ('ready', 'failed')`,
		id, code, truncate(detail, 300))
	if err != nil || tag.RowsAffected() == 0 || videoFaults[code] == "" {
		return err
	}
	type waiting struct {
		id, branchID, customerID int64
		body                     string
		secs                     float64
	}
	var posts []waiting
	if err := rowsEach(ctx, tx, `SELECT id, coalesce(branch_id, 0), CASE WHEN author='customer' THEN customer_id ELSE 0 END, body,
			coalesce((media->0->>'secs')::float8, 0) FROM posts
		WHERE status IN ('preparing', 'scheduled') AND `+postVideoID+` = $1 ORDER BY id`, []any{id}, func(r pgx.Rows) error {
		var w waiting
		err := r.Scan(&w.id, &w.branchID, &w.customerID, &w.body, &w.secs)
		posts = append(posts, w)
		return err
	}); err != nil {
		return err
	}
	for _, w := range posts {
		if w.customerID != 0 {
			err = tellVideo(ctx, tx, w.customerID, w.id, code, w.body, w.secs, nil)
		} else {
			err = enqueue(ctx, tx, "community_store_note", storeNoteJob{BranchID: w.branchID,
				Text: fmt.Sprintf("你的动态%s的视频没有发出去：%s。请到“店铺动态”里给它换一个视频。", postQuote(w.body), videoFaults[code])})
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// ---- the model looks at it (§10.1) ----

// videoGrid says how a video's sheets are laid out and when each frame is.
type videoGrid struct {
	Cols  int       `json:"cols"`
	Rows  int       `json:"rows"`
	CellW int       `json:"cell_w"`
	CellH int       `json:"cell_h"`
	Times []float64 `json:"times"`
}

// videoMark is something the model saw, and when.
type videoMark struct {
	T    int    `json:"t"`
	Note string `json:"note"`
}

const videoPrompt = `You check the videos people post in the community of a food ordering app. You get sheets of small frames taken from one video, in order, left to right and then down, and the time of each frame. Most videos are fine: dishes being cooked, a shop, its staff, customers eating, a street, a product.

Say whether the frames show something that breaks one of these rules:
1. illegal content, sex or nudity, violence, gore, gambling, drugs, weapons for sale, hate or discrimination, a child in danger
2. harassment, someone else's personal details on show (a phone number, an address, an identity card, secret filming)
3. scams, or sending people off the platform: a customer's WeChat, Telegram or other accounts, links, QR codes (a shop may show its own phone number and its own payment code)
5. frames that mean nothing: a black or still screen all along, the same advert again and again
6. selling what has nothing to do with food or the shop: flats, jobs, money exchange, visas

Also answer "suspect" (rule 0) when the video looks copied from somebody else: a film, a television series, a match or a live show that was recorded, a TV station's mark, or the watermark of another video app.

Answer "pass" when nothing of the kind is there, "suspect" when a person should look at it, "violation" when it clearly breaks a rule. Give the rule's number (0 for pass), one short reason in Simplified Chinese, and for each thing you saw the second it is at and a few words in Simplified Chinese (at most 8, none for pass).`

var videoSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"verdict": map[string]any{"type": "string", "enum": []string{"pass", "suspect", "violation"}},
		"rule":    map[string]any{"type": "integer"},
		"reason":  map[string]any{"type": "string"},
		"marks": map[string]any{"type": "array", "items": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"second": map[string]any{"type": "integer"},
				"note":   map[string]any{"type": "string"},
			},
			"required": []string{"second", "note"}, "additionalProperties": false,
		}},
	},
	"required":             []string{"verdict", "rule", "reason", "marks"},
	"additionalProperties": false,
}

// sheetParts puts sheets of frames in a question to the model, each after
// the times of its frames.
func sheetParts(sheets [][]byte, g videoGrid) []aiPart {
	per := max(1, g.Cols*g.Rows)
	var out []aiPart
	for i, b := range sheets {
		from := min(i*per, len(g.Times))
		times := g.Times[from:min(from+per, len(g.Times))]
		said := make([]string, len(times))
		for k, t := range times {
			said[k] = fmt.Sprintf("%d (%s)", int(math.Round(t)), videoClock(t))
		}
		out = append(out, aiPart{Text: fmt.Sprintf("Sheet %d of %d, %d across and %d down. Its frames are at second: %s", i+1, len(sheets), g.Cols, g.Rows,
			strings.Join(said, ", "))}, aiPart{Data: b, MediaType: jpegOnly})
	}
	return out
}

// videoAnswer is what the model says of a video.
type videoAnswer struct {
	aiVerdict
	Marks []struct {
		Second int    `json:"second"`
		Note   string `json:"note"`
	} `json:"marks"`
}

// lookAtVideo asks the model about a video's sheets.
func (a *App) lookAtVideo(ctx context.Context, r CommunityRules, v *video) (aiVerdict, []videoMark, error) {
	ctx = withAIUse(ctx, AIUse{Feature: "community_review", BranchID: v.branchID, ActorKind: "system", RefKind: "video", RefID: v.id,
		Detail: fmt.Sprintf("video %d", v.id)})
	if isStubModel(r.AIModel) {
		// in tests the name of the file says what the model answers
		s := a.stubReview(ctx, r, &modTarget{Kind: "video", ID: v.id, Body: v.source.Name})
		if s.Verdict == "error" {
			return s, nil, fmt.Errorf("video %d: %s", v.id, s.Reason)
		}
		if s.Verdict != "pass" {
			return s, []videoMark{{T: 1, Note: s.Reason}}, nil
		}
		return s, nil, nil
	}
	var g videoGrid
	var raw []byte
	var tokens []string
	if err := a.DB.QueryRow(ctx, `SELECT sheet_grid, (SELECT coalesce(array_agg(object ORDER BY n), '{}') FROM video_sheets WHERE video_id=$1)
		FROM videos WHERE id=$1`, v.id).Scan(&raw, &tokens); err != nil {
		return aiVerdict{}, nil, err
	}
	_ = json.Unmarshal(raw, &g)
	var sheets [][]byte
	for _, t := range tokens {
		b := a.uploadBytes(ctx, t)
		if len(b) == 0 {
			return aiVerdict{}, nil, fmt.Errorf("video %d: a sheet of its frames cannot be read", v.id)
		}
		sheets = append(sheets, b)
	}
	return a.askAboutSheets(ctx, r, videoPrompt, v.id, v.secs, sheets, g)
}

// askAboutSheets asks the model, with a prompt, what the sheets of frames
// of a video of secs show.
func (a *App) askAboutSheets(ctx context.Context, r CommunityRules, prompt string, id int64, secs float64, sheets [][]byte, g videoGrid) (aiVerdict, []videoMark, error) {
	parts := append([]aiPart{{Text: fmt.Sprintf("A video of %s.", videoClock(secs))}}, sheetParts(sheets, g)...)
	cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	res, err := a.aiGateway().Call(cctx, aiRequest{Model: r.AIModel, System: prompt, Parts: parts, MaxTokens: 1000,
		Schema: videoSchema, SchemaName: "video_review", Retries: 1})
	if err != nil {
		return aiVerdict{}, nil, err
	}
	if res.Stop == "refusal" {
		return aiVerdict{Verdict: "suspect", Reason: "模型拒绝回答"}, nil, nil
	}
	var ans videoAnswer
	if err := json.Unmarshal([]byte(replyJSON(res.Text)), &ans); err != nil || !slices.Contains([]string{"pass", "suspect", "violation"}, ans.Verdict) {
		return aiVerdict{}, nil, fmt.Errorf("video %d: the model's answer cannot be read", id)
	}
	if ans.Rule < 0 || ans.Rule > 6 {
		ans.Rule = 0
	}
	ans.Reason = cutText(ans.Reason, 300)
	var marks []videoMark
	for _, m := range ans.Marks {
		if len(marks) < 8 && m.Second >= 0 && float64(m.Second) <= secs+1 && ans.Verdict != "pass" {
			marks = append(marks, videoMark{T: m.Second, Note: cutText(m.Note, 100)})
		}
	}
	return ans.aiVerdict, marks, nil
}

// runVideoCheck has the model look at a video, once for every post it is in.
// When it cannot say, after the last try, a person looks (§11.2 of the plaza).
func (a *App) runVideoCheck(ctx context.Context, id int64) error {
	v, err := a.videoIn(ctx, id, "checking")
	if err != nil || v == nil {
		return err
	}
	rules, err := a.communityRules(ctx)
	if err != nil {
		return err
	}
	said, marks := aiVerdict{Verdict: "off"}, []videoMark{}
	if a.aiReviewOn(rules) {
		var m []videoMark
		if said, m, err = a.lookAtVideo(ctx, rules, v); err != nil {
			if !lastJobTry(ctx) || ctx.Err() != nil {
				return err
			}
			said = aiVerdict{Verdict: "error", Reason: cutText(err.Error(), 200)}
		}
		marks = append(marks, m...)
	}
	b, _ := json.Marshal(marks)
	if _, err := a.DB.Exec(ctx, `UPDATE videos SET state='ready', ready_at=now(), ai_verdict=$2, ai_rule=$3, ai_reason=$4, ai_marks=$5
		WHERE id=$1 AND state='checking'`, id, said.Verdict, said.Rule, said.Reason, b); err != nil {
		return err
	}
	return a.videoSettled(ctx)
}

// postVideoCover reads a long video's cover for the model: the store's own
// picture, or the still this server took.
func (a *App) postVideoCover(ctx context.Context, m PostMedia) []byte {
	if postImageRe.MatchString(m.Poster) {
		return a.postImageBytes(ctx, m.Poster)
	}
	var token *string
	if err := a.DB.QueryRow(ctx, `SELECT poster_object FROM videos WHERE id=$1`, m.Video).Scan(&token); err != nil || token == nil {
		return nil
	}
	return a.uploadBytes(ctx, *token)
}

// shortVideoSheets are the frames of a store's video of a minute at most,
// sent through this server, for the model: before, it saw the cover only
// (§10.1). Nothing when they cannot be taken: the cover has to do.
func (a *App) shortVideoSheets(ctx context.Context, m PostMedia) []aiPart {
	var data []byte
	var object *string
	if err := a.DB.QueryRow(ctx, `SELECT content, object FROM store_media WHERE id=$1`, m.Media).Scan(&data, &object); err != nil {
		return nil
	}
	if len(data) == 0 && object != nil {
		store := a.objects()
		if store == nil {
			return nil
		}
		var bucket, key string
		if err := a.DB.QueryRow(ctx, `SELECT bucket, key FROM uploads WHERE token=$1 AND state='ready'`, *object).Scan(&bucket, &key); err != nil {
			return nil
		}
		var err error
		if data, err = store.Get(ctx, storage.Bucket(bucket), key, MediaVideoMax+1, ""); err != nil {
			return nil
		}
	}
	if len(data) == 0 {
		return nil
	}
	rules, err := readVideoRules(ctx, a.DB)
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	body := media.Pieces([]media.Piece{{Size: int64(len(data)), Open: func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil }}})
	defer body.Close()
	v, err := a.media.Long(ctx, body, media.LongIn{SheetsOnly: true, Every: float64(rules.EverySecs)})
	if err != nil {
		return nil
	}
	defer v.Close()
	return sheetParts(v.Sheets, videoGrid{Cols: v.Cols, Rows: v.Rows, CellW: v.CellW, CellH: v.CellH, Times: v.Times})
}

// ---- its jobs run again, or given up ----

// videoJobState is where a video stands when its job takes it on.
var videoJobState = map[string]string{"video_join": "joining", "video_render": "rendering", "video_check": "checking", "video_send": "sending"}

// retryVideo puts a video whose job is run again back to where the job finds
// it; false when its pieces are gone, or somebody gave it up. Its copy at
// 480p is made of the video, which is there.
func retryVideo(ctx context.Context, tx pgx.Tx, jobID int64, kind string) (bool, error) {
	if kind == smallJob {
		return true, nil
	}
	var id int64
	var state, fault string
	var there bool
	err := tx.QueryRow(ctx, `SELECT v.id, v.state, v.error, v.created_at > now() - make_interval(hours => $2) FROM jobs j
		JOIN videos v ON v.id = (j.payload->>'video')::bigint WHERE j.id=$1 FOR UPDATE OF v`, jobID, videoSendHours).Scan(&id, &state, &fault, &there)
	switch {
	case isNoRows(err):
		return false, nil
	case err != nil:
		return false, err
	case state != "failed":
		return true, nil // the job finds what there is to do, or nothing
	case fault != "server" || !there || kind == "video_check":
		return false, nil
	}
	// a chat's made already is only sent again
	_, err = tx.Exec(ctx, `UPDATE videos SET state=$2, error='', detail='' WHERE id=$1`, id, videoJobState[kind])
	return err == nil, err
}

// giveUpVideoJob is what a job of a video given up leaves: not "being made"
// for good. One the model was to look at waits for a person.
func giveUpVideoJob(ctx context.Context, tx pgx.Tx, jobID int64, kind string) error {
	if kind == smallJob {
		return nil // the video is watched as it is
	}
	var id int64
	err := tx.QueryRow(ctx, `SELECT v.id FROM jobs j JOIN videos v ON v.id = (j.payload->>'video')::bigint WHERE j.id=$1`, jobID).Scan(&id)
	if isNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return videoGivenUp(ctx, tx, id, kind, "the job was given up", "检查被放弃")
}

// videoGivenUp ends a video one of whose jobs will not be run again.
func videoGivenUp(ctx context.Context, tx pgx.Tx, id int64, kind, detail, reason string) error {
	if kind == "video_check" {
		_, err := tx.Exec(ctx, `UPDATE videos SET state='ready', ready_at=now(), ai_verdict='error', ai_reason=$2 WHERE id=$1 AND state='checking'`, id, reason)
		return err
	}
	return failVideo(ctx, tx, id, "server", detail)
}

// videoJobOver is called as a job of a video failed for the last time: what
// went wrong may be anywhere in it (the database gone for a moment), and
// the video was "being made" for good (review d70f746 B49-5).
func videoJobOver(ctx context.Context, tx pgx.Tx, j *claimedJob, runErr error) error {
	if j.Kind == smallJob || !slices.Contains(videoKinds, j.Kind) {
		return nil
	}
	var p videoJob
	if err := json.Unmarshal(j.Payload, &p); err != nil {
		return nil // nothing it could have been about
	}
	// where the job was to take it from: past that it is not this job's
	var here bool
	if err := tx.QueryRow(ctx, `SELECT state=$2 FROM videos WHERE id=$1 FOR UPDATE`, p.Video, videoJobState[j.Kind]).Scan(&here); err != nil || !here {
		if isNoRows(err) {
			err = nil
		}
		return err
	}
	return videoGivenUp(ctx, tx, p.Video, j.Kind, runErr.Error(), "没有检查成")
}

// ---- the clean-up ----

// cleanVideos is part of the clean-up: a video not all sent in a day is
// given up, one no post uses goes after a week (its files follow, through
// the uploads), one that failed after a month. A chat's goes so too: what
// it became is kept with its conversation's files, for as long as the
// rules say (cleanChatVideos). One the model held in a group stays as long
// as its message: why, and the appeal, are read from it (review bea0966
// B49-4).
func (a *App) cleanVideos(ctx context.Context) error {
	if err := a.cleanChatVideos(ctx); err != nil {
		return err
	}
	rows, err := a.DB.Query(ctx, `SELECT `+videoCols+` FROM videos WHERE state='uploading' AND created_at < now() - make_interval(hours => $1)
		ORDER BY id LIMIT 500`, videoSendHours)
	if err != nil {
		return err
	}
	old, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*video, error) { return scanVideo(r) })
	if err != nil {
		return err
	}
	for _, v := range old {
		gone := false
		if err := a.inTx(ctx, func(tx pgx.Tx) error {
			// its last piece may have come since the list was read (review
			// d70f746 B49-14): it is being made then
			var err error
			gone = false
			if err = tx.QueryRow(ctx, `SELECT state='uploading' FROM videos WHERE id=$1 FOR UPDATE`, v.id).Scan(&gone); err != nil || !gone {
				if isNoRows(err) {
					err = nil
				}
				return err
			}
			return failVideo(ctx, tx, v.id, "expired", "")
		}); err != nil {
			return err
		}
		if gone {
			a.dropVideoParts(ctx, v)
		}
	}
	// the pieces kept here, of one that is done with: once it failed for good,
	// and in any case a day after it was begun (review d70f746 B49-19: only
	// the row's end took them along, a month later)
	if _, err := a.DB.Exec(ctx, `UPDATE video_parts p SET content = NULL FROM videos v WHERE v.id = p.video_id AND p.content IS NOT NULL
		AND (v.state = 'ready' OR (v.state = 'failed' AND (v.error <> 'server' OR v.created_at < now() - make_interval(hours => $1))))`, videoSendHours); err != nil {
		return err
	}
	_, err = a.DB.Exec(ctx, `DELETE FROM videos v WHERE v.created_at < now() - CASE WHEN v.state='failed' THEN interval '30 days' ELSE interval '7 days' END
		AND v.state IN ('ready', 'failed')
		AND NOT EXISTS (SELECT 1 FROM posts WHERE `+postVideoID+` = v.id)
		AND NOT EXISTS (SELECT 1 FROM chat_group_messages m JOIN chat_media f ON f.token = m.video
			WHERE m.video = v.chat_file AND m.video <> '' AND m.status = 'pending')
		AND NOT EXISTS (SELECT 1 FROM house_listings h WHERE `+houseVideoIn+`)`)
	return err
}

// ---- the posts it is in ----

// postVideoOf is the video of a post's media, nil when it has none of these.
func postVideoOf(ctx context.Context, q Querier, media []PostMedia) (*video, error) {
	for _, m := range media {
		if m.Video == 0 {
			continue
		}
		// locked, so that it is not made between this look and what is
		// written from it: the post would wait for good
		return scanVideo(q.QueryRow(ctx, `SELECT `+videoCols+` FROM videos WHERE id=$1 FOR SHARE`, m.Video))
	}
	return nil, nil
}

// waits is where a store's post with this video stands instead of out:
// preparing while the video is on its way, pending while a person at the
// platform has to look at it, "" when it may go out.
func (v *video) waits() string {
	switch {
	case v == nil:
		return ""
	case v.state != "ready":
		return "preparing"
	case v.held():
		return "pending"
	}
	return ""
}

// holdForVideo puts a post whose video the model did not let out in the
// platform's queue, and tells the store.
func (a *App) holdForVideo(ctx context.Context, tx pgx.Tx, postID, branchID int64, body string, v *video) error {
	priority := 2
	if v.verdict == "violation" {
		priority = 1
	}
	id, err := openCase(ctx, tx, caseIn{Kind: "post", ID: postID, BranchID: branchID, Source: "ai", Priority: priority})
	if err != nil {
		return err
	}
	said, err := videoSaid(ctx, tx, v)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE moderation_cases SET ai_verdict=$2, ai_rule=$3, ai_reason=$4 WHERE id=$1`, id, said.Verdict, said.Rule, said.Reason); err != nil {
		return err
	}
	return enqueue(ctx, tx, "community_store_note", storeNoteJob{BranchID: branchID,
		Text: fmt.Sprintf("你的动态%s的视频要先给平台看一下，看过没有问题就自动发出去，不用重新发。", postQuote(body))})
}

// duePost is a post whose turn to go out has come, its row locked.
type duePost struct {
	id, branchID, brandID int64
	// customers: a customer's post, that waited for its video
	customers           bool
	status, body, plaza string
	pinned              bool
	media               []PostMedia
}

const duePostCols = `id, author = 'customer', coalesce(branch_id, 0), coalesce(brand_id, 0), status, body, plaza, pinned_at IS NOT NULL, media`

func scanDuePost(row pgx.Row) (*duePost, error) {
	var p duePost
	var media []byte
	err := row.Scan(&p.id, &p.customers, &p.branchID, &p.brandID, &p.status, &p.body, &p.plaza, &p.pinned, &media)
	if err == nil {
		_ = json.Unmarshal(media, &p.media)
	}
	return &p, err
}

// storePostOut sends out a store's post that waited: for its time, for its
// video, or for a person at the platform to let it out (cleared). One whose
// video is not ready, or is held, goes on waiting. It answers where the post
// stands now.
func (a *App) storePostOut(ctx context.Context, tx pgx.Tx, rules CommunityRules, p *duePost, cleared bool) (string, error) {
	v, err := postVideoOf(ctx, tx, p.media)
	if err != nil && err != errVideoNotFound {
		return "", err
	}
	if v != nil && v.state == "ready" {
		// what it came out as, for the page to lay it out by
		for i := range p.media {
			if p.media[i].Video == v.id {
				p.media[i] = v.made(p.media[i])
			}
		}
		b, _ := json.Marshal(p.media)
		if _, err := tx.Exec(ctx, `UPDATE posts SET media=$2 WHERE id=$1 AND media <> $2::jsonb`, p.id, b); err != nil {
			return "", err
		}
	}
	wait := v.waits()
	if cleared && wait == "pending" {
		wait = ""
	}
	if wait != "" {
		if _, err := tx.Exec(ctx, `UPDATE posts SET status=$2, held = ($2 = 'pending') WHERE id=$1`, p.id, wait); err != nil {
			return "", err
		}
		if wait == "pending" && p.status != "pending" {
			return wait, a.holdForVideo(ctx, tx, p.id, p.branchID, p.body, v)
		}
		return wait, nil
	}
	if p.pinned {
		if _, err := tx.Exec(ctx, `UPDATE posts SET pinned_at=NULL WHERE brand_id=$1 AND id<>$2 AND pinned_at IS NOT NULL`, p.brandID, p.id); err != nil {
			return "", err
		}
	}
	// one that waited for its video or the platform is new when it goes out,
	// not when it was written
	if _, err := tx.Exec(ctx, `UPDATE posts SET status='published', held=false, gone_at=NULL, never_out=false, pinned_at = CASE WHEN pinned_at IS NOT NULL THEN now() END,
			publish_at = CASE WHEN status='scheduled' THEN publish_at ELSE now() END WHERE id=$1`, p.id); err != nil {
		return "", err
	}
	if !cleared {
		chk, err := a.checkText(ctx, p.body, true)
		if err != nil {
			return "", err
		}
		if err := a.afterStorePost(ctx, tx, rules, p.id, p.branchID, chk); err != nil {
			return "", err
		}
	}
	if err := a.videoOut(ctx, tx, p.id, p.branchID, v, cleared); err != nil {
		return "", err
	}
	// a group's own post says so in its groups now (PROFILE_MOMENTS_DESIGN §7.4)
	if err := a.pingPostGroups(ctx, tx, p.id); err != nil {
		return "", err
	}
	if p.plaza != "ask" {
		return "published", nil
	}
	// the store's posts of the day are decided one at a time
	if _, err := tx.Exec(ctx, `SELECT 1 FROM branches WHERE id=$1 FOR UPDATE`, p.branchID); err != nil {
		return "", err
	}
	return "published", a.storeToPlaza(ctx, tx, rules, p.id, p.branchID)
}

// videoOut is what follows a post with a video going out: nobody looked at
// the frames when no model is set up, so a person is asked to; one a person
// let out is not held again in another post.
func (a *App) videoOut(ctx context.Context, tx pgx.Tx, postID, branchID int64, v *video, cleared bool) error {
	if v == nil {
		return nil
	}
	if err := askSmall(ctx, tx, v.id); err != nil {
		return err
	}
	if cleared {
		_, err := tx.Exec(ctx, `UPDATE videos SET cleared_at = coalesce(cleared_at, now()) WHERE id=$1`, v.id)
		return err
	}
	if v.verdict == "off" && !v.cleared {
		_, err := openCase(ctx, tx, caseIn{Kind: "post", ID: postID, BranchID: branchID, Source: "sample", Priority: 3})
		return err
	}
	return nil
}
