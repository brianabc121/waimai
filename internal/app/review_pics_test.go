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

// What the model is given of a post's pictures where they go one by one
// (docs/FEED_PLAZA_DESIGN.md §22.4; the platform's choice since §22.5):
// each no longer than the platform's number on its longer edge, 800 unless
// it says another, and as it is kept when the number is 1600. The number is
// one of the community's rules, kept between 320 and 1600.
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
			r.AIOn, r.AIModel, r.AIPicSide, r.AIPicsApart = true, "claude-haiku-5-5", side, true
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

// textsIn are the lines of text of a request to the model.
func textsIn(t *testing.T, v any) (out []string) {
	t.Helper()
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			out = append(out, textsIn(t, e)...)
		}
	case map[string]any:
		if s, ok := x["text"].(string); ok && x["type"] == "text" {
			return []string{s}
		}
		for _, e := range x {
			out = append(out, textsIn(t, e)...)
		}
	}
	return out
}

// The pictures of a post go to the model on one sheet, all of them
// (docs/FEED_PLAZA_DESIGN.md §22.5). The sizes and what they cost by hand,
// a token for every 28 by 28 pixels, ⌈wide ÷ 28⌉ × ⌈high ÷ 28⌉:
//
//	four: lying (1600 × 1200), standing (1200 × 1600), 640 × 480, lying
//	  in places of 400: 400 × 300, 300 × 400, 400 × 300, 400 × 300, two by two;
//	  both columns 400, the rows 400 and 300, 2 between: 802 × 702   29 × 26 = 754
//	  one by one at 800: 800 × 600, 600 × 800, 640 × 480, 800 × 600  638 + 638 + 414 + 638 = 2,328
//	nine lying, three by three: 1204 × 904                           43 × 33 = 1,419
//	  one by one: the first four alone are given                    4 × 638 = 2,552
//	nine lying in places of 200 (200 × 150 each): 604 × 454          22 × 17 = 374
//	one picture: by itself, 800 × 600                                29 × 22 = 638
func TestReviewPicturesOnOneSheet(t *testing.T) {
	need(t)
	ctx := context.Background()
	relay := newFakeRelay(t, func(n int, r relayReq, w http.ResponseWriter) {
		anthropicStream(w, fmt.Sprintf("msg_sheet_%d", n), "claude-haiku-5-5",
			`{"verdict":"pass","rule":0,"reason":"","travel":"local","tags":[],"keywords":[],"life":"normal","score":50}`, 900, 40, "end_turn")
	})
	a := relayApp(t, config.Config{AIRelayBaseURL: relay.srv.URL + "/v1/", AIRelayAPIKey: "sk-relay-sheet"})
	communityRules(t, func(r *app.CommunityRules) { r.PostGapMinutes, r.NewHeld, r.New.Posts, r.Normal.Posts = 0, 0, 50, 50 })
	if r, err := testApp.CommunityRulesOf(ctx); err != nil || r.AIPicCell != 400 || r.AIPicsApart {
		t.Fatalf("where nothing was said: places of %d, one by one %v, %v", r.AIPicCell, r.AIPicsApart, err)
	}
	p, _, who := heatCity(t)
	post := func(sizes ...[2]int) int64 {
		t.Helper()
		var photos []app.PostPhoto
		for _, s := range sizes {
			ph, err := testApp.SavePostPhoto(ctx, who, app.Upload{Data: photoOf(t, s[0], s[1]), By: app.UploadActor{Type: "customer", ID: who}}, s[0], s[1])
			noErr(t, err)
			photos = append(photos, *ph)
		}
		got, err := testApp.CreateCustomerPost(ctx, who, app.CustomerPostIn{Body: fmt.Sprintf("%d 张图 %s", len(sizes), word("sheet")), Topic: "show",
			Photos: photos, At: &app.LatLng{p.lat, p.lng}}, uniq("k"))
		noErr(t, err)
		if got.Status != "published" {
			t.Fatalf("the post went out: %+v", got)
		}
		staysHome(t, []int64{got.ID})
		return got.ID
	}
	lying, standing := [2]int{1600, 1200}, [2]int{1200, 1600}
	four := post(lying, standing, [2]int{640, 480}, lying)
	nine := post(lying, lying, lying, lying, lying, lying, lying, lying, lying)
	one := post(lying)

	given := func(id int64, mod func(*app.CommunityRules)) (sizes [][2]int, said []string) {
		t.Helper()
		communityRules(t, func(r *app.CommunityRules) {
			r.AIOn, r.AIModel = true, "claude-haiku-5-5"
			if mod != nil {
				mod(r)
			}
		})
		was := relay.count()
		noErr(t, a.RunCommunityReviewOf(ctx, "post", id))
		if relay.count() != was+1 {
			t.Fatalf("asked the model once: %d", relay.count()-was)
		}
		msgs := relay.req(relay.count()).Body["messages"]
		for _, b := range picturesIn(t, msgs) {
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(b))
			noErr(t, err)
			sizes = append(sizes, [2]int{cfg.Width, cfg.Height})
		}
		return sizes, textsIn(t, msgs)
	}
	tokens := func(sizes [][2]int) (n int) {
		for _, s := range sizes {
			n += ((s[0] + 27) / 28) * ((s[1] + 27) / 28)
		}
		return n
	}
	says := func(said []string, want string) bool {
		for _, s := range said {
			if s == want {
				return true
			}
		}
		return false
	}

	got, said := given(four, nil)
	if len(got) != 1 || got[0] != [2]int{802, 702} || tokens(got) != 754 ||
		!says(said, "The 4 pictures, on one sheet, 2 across and 2 down, in their order from left to right and top to bottom:") {
		t.Fatalf("four pictures: %v, %d tokens, told %q; want one of 802x702, 754", got, tokens(got), said)
	}
	got, said = given(nine, nil)
	if len(got) != 1 || got[0] != [2]int{1204, 904} || tokens(got) != 1419 ||
		!says(said, "The 9 pictures, on one sheet, 3 across and 3 down, in their order from left to right and top to bottom:") {
		t.Fatalf("nine pictures: %v, %d tokens, told %q; want one of 1204x904, 1419", got, tokens(got), said)
	}
	got, said = given(one, nil)
	if len(got) != 1 || got[0] != [2]int{800, 600} || tokens(got) != 638 || len(said) != 1 {
		t.Fatalf("one picture: %v, %d tokens, told %q; want it by itself, 800x600, 638", got, tokens(got), said)
	}
	// smaller places
	if got, _ := given(nine, func(r *app.CommunityRules) { r.AIPicCell = 200 }); len(got) != 1 || got[0] != [2]int{604, 454} || tokens(got) != 374 {
		t.Fatalf("nine in places of 200: %v, %d tokens; want 604x454, 374", got, tokens(got))
	}
	// one by one, as it was: the first four, each at 800
	apart := func(r *app.CommunityRules) { r.AIPicsApart = true }
	got, said = given(four, apart)
	if len(got) != 4 || got[0] != [2]int{800, 600} || got[1] != [2]int{600, 800} || got[2] != [2]int{640, 480} || got[3] != [2]int{800, 600} ||
		tokens(got) != 2328 || len(said) != 1 {
		t.Fatalf("four one by one: %v, %d tokens, told %q; want 2328", got, tokens(got), said)
	}
	if got, _ := given(nine, apart); len(got) != 4 || tokens(got) != 2552 {
		t.Fatalf("nine one by one: %d pictures, %d tokens; want the first four, 2552", len(got), tokens(got))
	}

	// where there are more than a sheet holds, the model is told so
	shots := make([][]byte, 9)
	for i := range shots {
		shots[i] = photoOf(t, 400, 300)
	}
	if said, n := app.AIPicsForTest(ctx, app.CommunityRules{}, shots, 12); n != 1 ||
		said != "The first 9 of the 12 pictures, on one sheet, 3 across and 3 down, in their order from left to right and top to bottom:" {
		t.Fatalf("nine of twelve: %d pictures, told %q", n, said)
	}
	// one that cannot be drawn: they go one by one, the first four
	shots[2] = []byte("not a picture")
	if said, n := app.AIPicsForTest(ctx, app.CommunityRules{}, shots, 9); n != 4 || said != "" {
		t.Fatalf("a sheet that cannot be drawn: %d pictures, told %q; want four by themselves", n, said)
	}

	// the number is kept in its range; a page from before it says none
	admin := adminActor(t)
	for _, cell := range []int{-1, 100, 199, 513, 2000} {
		r := defaultRules()
		r.AIPicCell = cell
		_, err := testApp.SaveCommunityRules(ctx, admin, r)
		wantCode(t, err, "VALIDATION")
	}
	for _, c := range [][2]int{{200, 200}, {512, 512}, {0, 400}} {
		r := defaultRules()
		r.AIPicCell = c[0]
		saved, err := testApp.SaveCommunityRules(ctx, admin, r)
		noErr(t, err)
		if saved.AIPicCell != c[1] {
			t.Fatalf("places of %d saved as %d, want %d", c[0], saved.AIPicCell, c[1])
		}
	}
}
