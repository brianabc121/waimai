package app_test

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The platform's own API, second batch, third part (docs/OPS_API_DESIGN.md
// YY14, YY35, YY42–YY45): pictures sent or fetched from a source's site, the
// same picture not twice, the accounts' faces, and videos with the
// platform's own day.

// opsPicture is a picture none was before: blocks of grey at random.
func opsPicture(t *testing.T) []byte {
	t.Helper()
	r := rand.New(rand.NewPCG(uint64(time.Now().UnixNano()), 7))
	img := image.NewNRGBA(image.Rect(0, 0, 200, 150))
	for by := 0; by < 150; by += 10 {
		for bx := 0; bx < 200; bx += 10 {
			g := uint8(r.IntN(256))
			for y := by; y < by+10; y++ {
				for x := bx; x < bx+10; x++ {
					img.Set(x, y, color.NRGBA{R: g, G: g, B: g, A: 255})
				}
			}
		}
	}
	var b bytes.Buffer
	noErr(t, png.Encode(&b, img))
	return b.Bytes()
}

func TestOpsPictures(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	opsRules(t, func(r *app.OpsRules) { r.PostDay, r.CheckDay = 20, 0 })
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	own := app.OpsSourceRef{ID: ownSource(t)}

	pic := opsPicture(t)
	p, err := a.OpsSavePhoto(ctx, k, o.ID, pic)
	noErr(t, err)
	if !strings.HasPrefix(p.URL, "/api/v1/images/") || p.W != 200 || p.H != 150 {
		t.Fatalf("kept: %+v", p)
	}
	_, err = a.OpsSavePhoto(ctx, k, o.ID, []byte("<svg></svg>"))
	wantCode(t, err, "PICTURE_BAD")
	elsewhere := opsAccount(t, k, plaza, app.OpsAccountIn{})
	other, _ := opsKey(t, app.OpsKeyInput{AccountIDs: []int64{elsewhere.ID}})
	_, err = a.OpsSavePhoto(ctx, other, o.ID, pic)
	wantCode(t, err, "ACCOUNT_NOT_ALLOWED")

	// a post with it
	post, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("夜市照片"), Source: own, Media: []app.OpsMediaIn{{URL: p.URL}}})
	noErr(t, err)
	got, err := a.OpsPostOf(ctx, k, post.ID, 0, "zh")
	noErr(t, err)
	if post.Status != "published" || len(got.Media) != 1 || got.Media[0].URL != p.URL || got.Media[0].W != 200 {
		t.Fatalf("out with its picture: %+v %+v", post, got.Media)
	}
	// the same picture sent again: not twice
	again, err := a.OpsSavePhoto(ctx, k, o.ID, pic)
	noErr(t, err)
	_, err = a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("另一段话"), Source: own, Media: []app.OpsMediaIn{{URL: again.URL}}})
	if d := errDetails(t, err, "DUPLICATE"); d["by"] != "photo" || d["id"] != post.ID {
		t.Fatalf("the same picture: %v", d)
	}
	// a picture of another account is not this one's
	o2 := opsAccount(t, k, plaza, app.OpsAccountIn{})
	_, err = a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o2.ID, Body: fresh("别人的图"), Source: own, Media: []app.OpsMediaIn{{URL: again.URL}}})
	wantCode(t, err, "VALIDATION")

	// a link: only on the sites of a source that may be pulled from
	served := opsPicture(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(served)
	}))
	t.Cleanup(srv.Close)
	a.ImageLinkLocal = true
	t.Cleanup(func() { a.ImageLinkLocal = false })
	link := srv.URL + "/2026/" + word("lantern") + ".png"
	_, err = a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("链接图"), Source: own, Media: []app.OpsMediaIn{{URL: link}}})
	if d := errDetails(t, err, "MEDIA_NOT_ALLOWED"); d["field"] != "media[0]" {
		t.Fatalf("not from a source to pull from: %v", d)
	}
	gov, err := a.AdminSaveOpsSource(ctx, opsAdmin(t), 0, app.OpsSourceInput{Name: uniq("旅游局"), Kind: "gov", Uses: "pull",
		Domains: []string{"127.0.0.1"}})
	noErr(t, err)
	pulled, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("灯会照片"), Source: app.OpsSourceRef{ID: gov.ID, URL: link},
		Media: []app.OpsMediaIn{{URL: link}}})
	noErr(t, err)
	got, err = a.OpsPostOf(ctx, k, pulled.ID, 0, "zh")
	noErr(t, err)
	if len(got.Media) != 1 || !strings.HasPrefix(got.Media[0].URL, "/api/v1/images/") || got.Media[0].W != 200 {
		t.Fatalf("kept here: %+v", got.Media)
	}
	// only checked: the link is not fetched
	_, err = a.OpsCreateJob(ctx, k, app.OpsJobIn{ValidateOnly: true, Items: []app.OpsPostIn{{As: o.ID, Body: fresh("只检查图"),
		Source: app.OpsSourceRef{ID: gov.ID}, Media: []app.OpsMediaIn{{URL: srv.URL + "/other.png"}}}}}, false)
	noErr(t, err)
	runJobs(t)

	// what a post's media may be
	ten := make([]app.OpsMediaIn, 10)
	for i := range ten {
		ten[i] = app.OpsMediaIn{URL: p.URL}
	}
	for _, m := range [][]app.OpsMediaIn{ten, {{VideoID: 1}, {URL: p.URL}}, {{}}, {{URL: p.URL, VideoID: 1}}} {
		_, err = a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("x"), Source: own, Media: m})
		wantCode(t, err, "VALIDATION")
	}
	later := time.Now().Add(time.Hour)
	_, err = a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("x"), Source: own, Media: []app.OpsMediaIn{{VideoID: 1}}, PublishAt: &later})
	if d := errDetails(t, err, "VALIDATION"); d["field"] != "publish_at" {
		t.Fatalf("a video goes out when it is made: %v", d)
	}

	// a face
	acc, err := a.OpsSaveAvatar(ctx, k, o.ID, opsPicture(t))
	noErr(t, err)
	if !acc.Avatar {
		t.Fatalf("its face: %+v", acc)
	}
	f, err := a.CommunityAvatar(ctx, acc.Handle)
	noErr(t, err)
	if len(f.Data) == 0 && f.URL == "" {
		t.Fatal("its face is there")
	}
}

func TestOpsVideos(t *testing.T) {
	useMem(t)
	a := need(t)
	ctx := context.Background()
	communityRules(t, nil)
	opsRules(t, func(r *app.OpsRules) { r.PostDay, r.CheckDay, r.VideoDay, r.RenderMins = 20, 0, 1, 0 })
	_, plaza := opsPlace(t)
	k, _ := opsKey(t, app.OpsKeyInput{})
	o := opsAccount(t, k, plaza, app.OpsAccountIn{})
	clip := vidClip(t, 3)

	in := app.OpsVideoIn{As: o.ID, VideoIn: vidIn("local", int64(len(clip)), 3, 1)}
	_, err := a.OpsBeginVideo(ctx, k, in)
	wantCode(t, err, "VALIDATION") // copy or raw
	in.VideoIn = vidIn("raw", int64(len(clip)), 3, 1)
	_, err = a.OpsBeginVideo(ctx, k, in)
	if d := errDetails(t, err, "VIDEO_DAY_FULL"); d["limit"] != "render_mins" {
		t.Fatalf("no converting today: %v", d)
	}
	in.VideoIn = vidIn("copy", int64(len(clip)), 3, 1)
	v, err := a.OpsBeginVideo(ctx, k, in)
	noErr(t, err)
	by, err := a.OpsVideoActor(ctx, k, v.ID)
	noErr(t, err)
	elsewhere := opsAccount(t, k, plaza, app.OpsAccountIn{})
	other, _ := opsKey(t, app.OpsKeyInput{AccountIDs: []int64{elsewhere.ID}})
	_, err = a.OpsVideoActor(ctx, other, v.ID)
	wantCode(t, err, "VIDEO_NOT_FOUND")
	sendPieces(t, by, v.ID, clip)
	_, err = a.FinishVideo(ctx, by, v.ID, app.VideoSent{})
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	post, err := a.OpsCreatePost(ctx, k, app.OpsPostIn{As: o.ID, Body: fresh("灯会视频"), Source: app.OpsSourceRef{ID: ownSource(t)},
		Media: []app.OpsMediaIn{{VideoID: v.ID}}})
	noErr(t, err)
	var kind string
	var vid int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT media->0->>'t', (media->0->>'video')::bigint FROM posts WHERE id=$1`, post.ID).Scan(&kind, &vid))
	if kind != "video" || vid != v.ID {
		t.Fatalf("with its video: %s %d", kind, vid)
	}
	// nobody's AI looks at videos here: a person does
	if st := postStatus(t, "post", post.ID); st != "pending" {
		t.Fatalf("a person looks first: %s", st)
	}
	// one a day for the account
	in.VideoIn = vidIn("copy", int64(len(clip)), 3, 1)
	_, err = a.OpsBeginVideo(ctx, k, in)
	wantCode(t, err, "VIDEO_DAY")

	// converted here: after everyone else's
	opsRules(t, func(r *app.OpsRules) { r.VideoDay, r.RenderMins = 5, 60 })
	o2 := opsAccount(t, k, plaza, app.OpsAccountIn{})
	raw := vidClip(t, 3, "-c:v", "mpeg4")
	rv, err := a.OpsBeginVideo(ctx, k, app.OpsVideoIn{As: o2.ID, VideoIn: vidIn("raw", int64(len(raw)), 3, 1)})
	noErr(t, err)
	by2 := app.UploadActor{Type: "customer", ID: o2.ID}
	sendPieces(t, by2, rv.ID, raw)
	_, err = a.FinishVideo(ctx, by2, rv.ID, app.VideoSent{})
	noErr(t, err)
	var low string
	noErr(t, a.DB.QueryRow(ctx, `SELECT coalesce(payload->>'ops', '') FROM jobs WHERE kind='video_render' AND (payload->>'video')::bigint = $1`, rv.ID).Scan(&low))
	if low != "true" {
		t.Fatalf("the low lane: %q", low)
	}
	noErr(t, a.RunJobs(ctx))
}
