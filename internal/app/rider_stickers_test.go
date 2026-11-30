package app_test

import (
	"context"
	"slices"
	"strconv"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Stickers in the conversation of a customer and the rider of an order
// (docs/STICKER_DESIGN.md §5, Q9): both send stickers, neither sends GIFs;
// every reader gets the stickers with the messages; a rider's own
// "frequently used" is kept apart and what riders send is counted on its own side.
func TestRiderStickers(t *testing.T) {
	ctx, a := context.Background(), testApp
	s := newStore(t, true)
	o, cust := riderChatOrder(t, s)
	cu := app.RiderChatViewer{CustomerID: cust, Lang: "zh"}
	r1 := app.RiderChatViewer{RiderID: s.rider1, Lang: "zh"}
	thanks := hippo(t, "谢谢")
	g := addSticker(t, "gif", "谢谢骑手"+strconv.FormatInt(nextSeed()%1000, 10), []string{"谢谢"})

	// the customer sends a sticker; the lists say what it meant
	m, err := a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "sticker", Sticker: thanks, ClientID: "stk1"})
	noErr(t, err)
	if m.Kind != "sticker" || m.Body != strconv.FormatInt(thanks, 10) || m.Sender != "customer" {
		t.Fatalf("message: %+v", m)
	}
	var kind, text string
	noErr(t, a.DB.QueryRow(ctx, `SELECT last_kind, last_text FROM rider_threads WHERE order_id=$1`, o.ID).Scan(&kind, &text))
	if kind != "sticker:static" || text != "谢谢" {
		t.Fatalf("list: %s %s", kind, text)
	}
	cards, err := a.RiderChats(ctx, r1)
	noErr(t, err)
	if i := slices.IndexFunc(cards, func(c app.RiderChatCard) bool { return c.OrderID == o.ID }); i < 0 || cards[i].LastKind != "sticker:static" {
		t.Fatalf("rider's list: %+v", cards)
	}
	// the rider answers with one
	_, err = a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "sticker", Sticker: thanks, ClientID: "stk2"})
	noErr(t, err)

	// no GIFs on either side, though the customer sends them to stores (Q2)
	_, err = a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "sticker", Sticker: g.ID})
	wantCode(t, err, "STICKER_NOT_ALLOWED")
	_, err = a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "sticker", Sticker: g.ID})
	wantCode(t, err, "STICKER_NOT_ALLOWED")
	_, err = a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "sticker"})
	wantCode(t, err, "VALIDATION")
	_, err = a.RiderChatSend(ctx, r1, o.ID, app.RiderChatInput{Kind: "sticker", Sticker: 1 << 40})
	wantCode(t, err, "STICKER_GONE")

	// every reader gets the stickers with the messages: both sides, the store, the platform
	for _, v := range []app.RiderChatViewer{cu, r1, {BranchID: s.branchID, Lang: "zh"}, {Admin: true}} {
		view, err := a.RiderChat(ctx, v, o.ID, 0)
		noErr(t, err)
		sv, ok := view.Stickers[thanks]
		if !ok || sv.Name != "谢谢" || sv.URL == "" || sv.Lock || sv.Gone {
			t.Fatalf("%+v: stickers %+v", v, view.Stickers)
		}
	}
	// a page that already has the messages is not sent their stickers again
	view, err := a.RiderChat(ctx, r1, o.ID, m.ID+1000)
	noErr(t, err)
	if len(view.Stickers) != 0 {
		t.Fatalf("stickers of no message: %+v", view.Stickers)
	}

	// the rider's own panel: what they sent, no GIFs, the GIF locked
	rider := app.StickerSide{Kind: "rider", RiderID: s.rider1, Lang: "zh"}
	p, err := a.StickerPanelOf(ctx, rider)
	noErr(t, err)
	if p.GIFs || p.Member != nil || !slices.Contains(p.Recent, thanks) {
		t.Fatalf("rider panel: gifs %v member %+v recent %v", p.GIFs, p.Member, p.Recent)
	}
	vs, err := a.StickersByID(ctx, rider, []int64{g.ID, thanks})
	noErr(t, err)
	if len(vs) != 2 || !vs[0].Lock || vs[1].Lock {
		t.Fatalf("rider views: %+v", vs)
	}
	sg, err := a.SuggestStickers(ctx, rider, "谢谢")
	noErr(t, err)
	if len(sg) == 0 || slices.ContainsFunc(sg, func(v app.StickerView) bool { return v.Kind == "gif" }) {
		t.Fatalf("rider suggestions: %+v", sg)
	}
	noErr(t, a.SetStickerFav(ctx, rider, thanks, true))
	p, err = a.StickerPanelOf(ctx, rider)
	noErr(t, err)
	if !slices.Contains(p.Favs, thanks) {
		t.Fatalf("rider favourites: %v", p.Favs)
	}

	// counted: the rider's own use, and the day's number on the rider's side
	var uses, daily int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM sticker_uses WHERE rider_id=$1 AND sticker_id=$2`, s.rider1, thanks).Scan(&uses))
	noErr(t, a.DB.QueryRow(ctx, `SELECT COALESCE(sum(n), 0) FROM sticker_daily WHERE side='rider' AND sticker_id=$1 AND day=current_date`, thanks).Scan(&daily))
	if uses != 1 || daily < 1 {
		t.Fatalf("uses %d, daily %d", uses, daily)
	}
}
