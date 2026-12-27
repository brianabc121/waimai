package app_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand/v2"
	"net/http"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// photoOf is a phone's photo as the plaza keeps it: blocks of grey no other
// test drew, w by h.
func photoOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	var grey [16][16]uint8
	for i := range grey {
		for j := range grey[i] {
			grey[i][j] = uint8(rand.IntN(256))
		}
	}
	for y := range h {
		for x := range w {
			g := grey[x*16/w][y*16/h]
			img.Set(x, y, color.RGBA{g, uint8((x + y) / 8), g, 255})
		}
	}
	var b bytes.Buffer
	noErr(t, jpeg.Encode(&b, img, &jpeg.Options{Quality: 85}))
	if b.Len() > 1<<20 {
		t.Fatalf("a photo of %d bytes: more than the plaza takes", b.Len())
	}
	return b.Bytes()
}

// picturesIn are the pictures of a request to the model, as it was sent them.
func picturesIn(t *testing.T, v any) (out [][]byte) {
	t.Helper()
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			out = append(out, picturesIn(t, e)...)
		}
	case map[string]any:
		if src, ok := x["source"].(map[string]any); ok && x["type"] == "image" {
			data, _ := src["data"].(string)
			b, err := base64.StdEncoding.DecodeString(data)
			noErr(t, err)
			return [][]byte{b}
		}
		for _, e := range x {
			out = append(out, picturesIn(t, e)...)
		}
	}
	return out
}

// What the model is given of a post's pictures (docs/FEED_PLAZA_DESIGN.md
// §22.4): each no longer than the platform's number on its longer edge, 800
// unless it says another, and as it is kept when the number is 1600. The
// number is one of the community's rules, kept between 320 and 1600.
func TestReviewPicturesFitForModel(t *testing.T) {
	need(t)
	ctx := context.Background()
	relay := newFakeRelay(t, func(n int, r relayReq, w http.ResponseWriter) {
		anthropicStream(w, fmt.Sprintf("msg_pic_%d", n), "claude-haiku-5-5",
			`{"verdict":"pass","rule":0,"reason":"","travel":"local","tags":[],"keywords":[],"life":"normal","score":50}`, 900, 40, "end_turn")
	})
	a := relayApp(t, config.Config{AIRelayBaseURL: relay.srv.URL + "/v1/", AIRelayAPIKey: "sk-relay-pictures"})
	// no model reads as the post is written (the tests' own app has no model
	// service): the relay's app reads it below
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld = 0, 0 })
	if r, err := testApp.CommunityRulesOf(ctx); err != nil || r.AIPicSide != 800 {
		t.Fatalf("the number where none was said: %d, %v", r.AIPicSide, err)
	}
	p, _, who := heatCity(t)
	lying, standing, little := photoOf(t, 1600, 1200), photoOf(t, 1200, 1600), photoOf(t, 640, 480)
	var photos []app.PostPhoto
	for _, pic := range []struct {
		b    []byte
		w, h int
	}{{lying, 1600, 1200}, {standing, 1200, 1600}, {little, 640, 480}} {
		ph, err := testApp.SavePostPhoto(ctx, who, app.Upload{Data: pic.b, By: app.UploadActor{Type: "customer", ID: who}}, pic.w, pic.h)
		noErr(t, err)
		photos = append(photos, *ph)
	}
	post, err := testApp.CreateCustomerPost(ctx, who, app.CustomerPostIn{Body: "三张图 " + word("pic"), Topic: "show", Photos: photos,
		At: &app.LatLng{p.lat, p.lng}}, uniq("k"))
	noErr(t, err)
	if post.Status != "published" {
		t.Fatalf("the post went out: %+v", post)
	}
	staysHome(t, []int64{post.ID})

	sizes := func(side int) (out [][2]int, raw [][]byte) {
		t.Helper()
		communityRules(t, func(r *app.CommunityRules) {
			r.AIOn, r.AIModel, r.AIPicSide = true, "claude-haiku-5-5", side
		})
		was := relay.count()
		noErr(t, a.RunCommunityReviewOf(ctx, "post", post.ID))
		if relay.count() != was+1 {
			t.Fatalf("asked the model once: %d", relay.count()-was)
		}
		raw = picturesIn(t, relay.req(relay.count()).Body["messages"])
		for _, b := range raw {
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(b))
			noErr(t, err)
			out = append(out, [2]int{cfg.Width, cfg.Height})
		}
		return out, raw
	}
	// 800 unless the platform says another: the two big ones are drawn
	// again, the little one goes as it is
	got, raw := sizes(0)
	if len(got) != 3 || got[0] != [2]int{800, 600} || got[1] != [2]int{600, 800} || got[2] != [2]int{640, 480} || !bytes.Equal(raw[2], little) {
		t.Fatalf("pictures given at 800: %v", got)
	}
	if len(raw[0])*2 > len(lying) {
		t.Fatalf("a picture drawn again weighs %d of %d", len(raw[0]), len(lying))
	}
	if got, _ := sizes(400); got[0] != [2]int{400, 300} || got[1] != [2]int{300, 400} || got[2] != [2]int{400, 300} {
		t.Fatalf("pictures given at 400: %v", got)
	}
	// as they are kept
	if got, raw := sizes(1600); got[0] != [2]int{1600, 1200} || !bytes.Equal(raw[0], lying) || !bytes.Equal(raw[1], standing) {
		t.Fatalf("pictures given at 1600: %v", got)
	}

	// the number is kept in its range
	admin := adminActor(t)
	for _, side := range []int{-1, 100, 319, 1601, 4000} {
		r := defaultRules()
		r.AIPicSide = side
		_, err := testApp.SaveCommunityRules(ctx, admin, r)
		wantCode(t, err, "VALIDATION")
	}
	r := defaultRules()
	r.AIPicSide = 320
	saved, err := testApp.SaveCommunityRules(ctx, admin, r)
	noErr(t, err)
	if saved.AIPicSide != 320 {
		t.Fatalf("saved: %d", saved.AIPicSide)
	}
}
