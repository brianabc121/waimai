package app_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/golang-jwt/jwt/v5"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// callApp is an App whose server has LiveKit set up.
func callApp(t *testing.T) *app.App {
	t.Helper()
	a, err := app.NewFromConfig(testApp.DB, config.Config{AppSecret: "test-secret", LiveKitURL: "wss://call.example.com",
		LiveKitAPIKey: "APItestkey", LiveKitAPISecret: "a-secret-of-at-least-32-characters!!"})
	noErr(t, err)
	return a
}

func TestRiderCall(t *testing.T) {
	s := newStore(t, true)
	ctx := context.Background()
	a := callApp(t)
	o, customer := riderChatOrder(t, s)
	cu, r1, r2 := app.RiderChatViewer{CustomerID: customer}, app.RiderChatViewer{RiderID: s.rider1}, app.RiderChatViewer{RiderID: s.rider2}
	lastLine := func() (kind, body, sender string, sec int) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT kind, body, sender, sec FROM rider_messages WHERE order_id=$1 ORDER BY id DESC LIMIT 1`, o.ID).Scan(&kind, &body, &sender, &sec))
		return
	}

	// a server without LiveKit offers no calls
	_, err := testApp.RiderCallStart(ctx, cu, o.ID)
	wantCode(t, err, "RIDER_CALL_OFF")
	if v, err := testApp.RiderChat(ctx, cu, o.ID, 0); err != nil || v.Calls {
		t.Fatalf("calls offered without LiveKit: %+v %v", v, err)
	}
	if v, err := a.RiderChat(ctx, cu, o.ID, 0); err != nil || !v.Calls {
		t.Fatalf("calls not offered: %+v %v", v, err)
	}
	if now, err := a.RiderCallCurrent(ctx, r1, 0); err != nil || !now.Enabled || now.Call != nil {
		t.Fatalf("before any call: %+v %v", now, err)
	}

	// the customer rings; the caller may enter the room at once, the rider only after answering
	c, err := a.RiderCallStart(ctx, cu, o.ID)
	noErr(t, err)
	if c.State != "ringing" || !c.Mine || c.URL != "wss://call.example.com" || c.PeerRole != "rider" || c.Token == "" {
		t.Fatalf("the caller's call: %+v", c)
	}
	claims := jwt.MapClaims{}
	_, err = jwt.ParseWithClaims(c.Pass, claims, func(*jwt.Token) (any, error) { return []byte("a-secret-of-at-least-32-characters!!"), nil })
	noErr(t, err)
	grant, _ := claims["video"].(map[string]any)
	if claims["iss"] != "APItestkey" || claims["sub"] != fmt.Sprintf("customer-%d", customer) || grant["room"] != fmt.Sprintf("rider-call-%d", c.ID) || grant["roomJoin"] != true {
		t.Fatalf("the pass: %v", claims)
	}
	again, err := a.RiderCallStart(ctx, cu, o.ID)
	noErr(t, err)
	if again.ID != c.ID {
		t.Fatalf("a second tap made a second call: %d %d", again.ID, c.ID)
	}
	now, err := a.RiderCallCurrent(ctx, r1, 0)
	noErr(t, err)
	if now.Call == nil || now.Call.ID != c.ID || now.Call.Mine || now.Call.Pass != "" || now.Call.PeerRole != "customer" || now.Call.Token != "" {
		t.Fatalf("what rings for the rider: %+v", now.Call)
	}
	// nobody else has anything to do with it
	if now, err := a.RiderCallCurrent(ctx, r2, c.ID); err != nil || now.Call != nil || now.Last != nil {
		t.Fatalf("another rider sees the call: %+v %v", now, err)
	}
	_, err = a.RiderCallAnswer(ctx, r2, c.ID)
	wantCode(t, err, "NOT_FOUND")
	_, err = a.RiderCallAnswer(ctx, cu, c.ID)
	wantCode(t, err, "VALIDATION")

	got, err := a.RiderCallAnswer(ctx, r1, c.ID)
	noErr(t, err)
	if got.State != "active" || got.Pass == "" || got.AnsweredAt == nil {
		t.Fatalf("answered: %+v", got)
	}
	if now, err = a.RiderCallCurrent(ctx, cu, c.ID); err != nil || now.Call == nil || now.Call.State != "active" || now.Call.Pass == "" {
		t.Fatalf("the caller's page after the answer: %+v %v", now, err)
	}
	// they spoke for 75 seconds, then the rider hung up
	_, err = a.DB.Exec(ctx, `UPDATE rider_calls SET answered_at = now() - interval '75 seconds' WHERE id=$1`, c.ID)
	noErr(t, err)
	got, err = a.RiderCallEnd(ctx, r1, c.ID)
	noErr(t, err)
	if got.State != "ended" || got.Result != "ok" || got.Sec < 75 || got.Sec > 77 || got.Pass != "" {
		t.Fatalf("hung up: %+v", got)
	}
	if kind, body, sender, sec := lastLine(); kind != "call" || body != "ok" || sender != "customer" || sec != got.Sec {
		t.Fatalf("the call's line: %s %s %s %d", kind, body, sender, sec)
	}
	if now, err = a.RiderCallCurrent(ctx, cu, c.ID); err != nil || now.Call != nil || now.Last == nil || now.Last.Result != "ok" {
		t.Fatalf("the caller's page after the end: %+v %v", now, err)
	}
	if _, err = a.RiderCallEnd(ctx, cu, c.ID); err != nil { // hanging up twice changes nothing
		t.Fatal(err)
	}
	_, err = a.RiderCallAnswer(ctx, r1, c.ID)
	wantCode(t, err, "RIDER_CALL_OVER")

	// the rider rings and gives up: the customer has something unseen
	c, err = a.RiderCallStart(ctx, r1, o.ID)
	noErr(t, err)
	got, err = a.RiderCallEnd(ctx, r1, c.ID)
	noErr(t, err)
	if got.Result != "cancelled" {
		t.Fatalf("gave up: %+v", got)
	}
	if v, err := a.RiderChat(ctx, cu, o.ID, 0); err != nil || v.Unread != 1 || v.Messages[len(v.Messages)-1].Kind != "call" {
		t.Fatalf("after a call the customer did not get: %+v %v", v, err)
	}
	// the customer refuses
	c, err = a.RiderCallStart(ctx, r1, o.ID)
	noErr(t, err)
	if got, err = a.RiderCallEnd(ctx, cu, c.ID); err != nil || got.Result != "declined" {
		t.Fatalf("refused: %+v %v", got, err)
	}
	// nobody answers for half a minute
	c, err = a.RiderCallStart(ctx, cu, o.ID)
	noErr(t, err)
	if n, err := a.SweepRiderCalls(ctx); err != nil || n != 0 {
		t.Fatalf("a call that just began was ended: %d %v", n, err)
	}
	_, err = a.DB.Exec(ctx, `UPDATE rider_calls SET started_at = now() - interval '40 seconds' WHERE id=$1`, c.ID)
	noErr(t, err)
	_, err = a.RiderCallAnswer(ctx, r1, c.ID)
	wantCode(t, err, "RIDER_CALL_OVER")
	if _, body, _, _ := lastLine(); body != "missed" {
		t.Fatalf("a call nobody answered: %s", body)
	}
	// both ring at the same moment: that is one call, and it is on
	c, err = a.RiderCallStart(ctx, cu, o.ID)
	noErr(t, err)
	got, err = a.RiderCallStart(ctx, r1, o.ID)
	noErr(t, err)
	if got.ID != c.ID || got.State != "active" || got.Mine || got.Pass == "" {
		t.Fatalf("both rang: %+v", got)
	}
	// the customer's page disappears: the call is dropped at the time it was last seen
	_, err = a.DB.Exec(ctx, `UPDATE rider_calls SET answered_at = now() - interval '100 seconds', caller_seen_at = now() - interval '60 seconds' WHERE id=$1`, c.ID)
	noErr(t, err)
	if n, err := a.SweepRiderCalls(ctx); err != nil || n != 1 {
		t.Fatalf("sweep: %d %v", n, err)
	}
	if _, body, _, sec := lastLine(); body != "dropped" || sec < 39 || sec > 41 {
		t.Fatalf("a dropped call: %s %d", body, sec)
	}

	// someone in a call is busy for everybody else
	o2, customer2 := riderChatOrder(t, s)
	cu2 := app.RiderChatViewer{CustomerID: customer2}
	c, err = a.RiderCallStart(ctx, cu, o.ID)
	noErr(t, err)
	_, err = a.RiderCallAnswer(ctx, r1, c.ID)
	noErr(t, err)
	busy, err := a.RiderCallStart(ctx, cu2, o2.ID)
	noErr(t, err)
	if busy.State != "ended" || busy.Result != "busy" || busy.Pass != "" {
		t.Fatalf("calling a rider who is in a call: %+v", busy)
	}
	_, err = a.RiderCallStart(ctx, r1, o2.ID)
	wantCode(t, err, "RIDER_CALL_BUSY")
	if now, err = a.RiderCallCurrent(ctx, r1, 0); err != nil || now.Call == nil || now.Call.ID != c.ID {
		t.Fatalf("the rider's call: %+v %v", now, err)
	}
	_, err = a.RiderCallEnd(ctx, cu, c.ID)
	noErr(t, err)

	// no calls to someone who blocked, nor once the conversation is closed
	noErr(t, a.RiderChatBlock(ctx, r1, o.ID, true))
	_, err = a.RiderCallStart(ctx, cu, o.ID)
	wantCode(t, err, "RIDER_CHAT_BLOCKED")
	noErr(t, a.RiderChatBlock(ctx, r1, o.ID, false))
	_, err = a.DB.Exec(ctx, `UPDATE rider_threads SET ended_at = now() - interval '4 hours' WHERE order_id=$1`, o.ID)
	noErr(t, err)
	_, err = a.RiderCallStart(ctx, cu, o.ID)
	wantCode(t, err, "RIDER_CHAT_CLOSED")
	_, err = a.RiderCallStart(ctx, app.RiderChatViewer{BranchID: s.branchID}, o.ID)
	wantCode(t, err, "RIDER_CHAT_READONLY")
}
