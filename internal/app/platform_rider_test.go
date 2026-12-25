package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The platform's rider in full (docs/PLATFORM_ORDER_CHANGES_DESIGN.md §8):
// who they are, another rider in their place, the order taken off a rider,
// the steps kept, the desk told once when the bag is packed. No money moves:
// every step is checked all the same.

type riderStep struct {
	status, ref, name string
	swapped, onTheWay bool
}

func riderSteps(o *app.Order) []riderStep {
	out := []riderStep{}
	for _, e := range o.Platform.Push.RiderLog {
		out = append(out, riderStep{e.Status, e.RiderRef, e.RiderName, e.Swapped, e.OnTheWay})
	}
	return out
}

func sameSteps(a, b []riderStep) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestPlatformRiderChanges(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	no := uniq("GF-")
	r, err := a.PushOrder(ctx, f.partner, f.kfs1(no, 37600), nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	ref := app.PushRef{No: no}
	t0 := time.Now().Add(-20 * time.Minute).Truncate(time.Second)
	at := func(min int) *time.Time { v := t0.Add(time.Duration(min) * time.Minute); return &v }
	eta := time.Now().Add(12 * time.Minute).Truncate(time.Second)
	rider := func(in app.PushRiderInput) *app.PushResult {
		t.Helper()
		r, err := a.PushRider(ctx, f.partner, ref, in)
		noErr(t, err)
		return r
	}
	push := func() *app.PlatformPushInfo {
		t.Helper()
		o, err := a.GetOrder(ctx, id)
		noErr(t, err)
		return o.Platform.Push
	}

	// said badly
	for field, in := range map[string]app.PushRiderInput{
		"status":      {Status: "lost"},
		"rider_ref":   {Status: "assigned", RiderRef: strings.Repeat("R", 61)},
		"rider_phone": {Status: "assigned", RiderPhone: "+63 917 000 0000 +63 917 000 0000 +63 917 000 0000"},
		"plate":       {Status: "assigned", Plate: "NAB 1234 NAB 1234 NAB 1234"},
	} {
		_, err := a.PushRider(ctx, f.partner, ref, in)
		var ae *app.Error
		if !errors.As(err, &ae) || ae.Code != "VALIDATION" {
			t.Fatalf("%s: %v", field, err)
		}
		if d, _ := ae.Details.(map[string]any); d["field"] != field {
			t.Fatalf("%s: said %v", field, ae.Details)
		}
	}

	// Pedro comes: who he is, how to reach him, his plate, when he is due
	rider(app.PushRiderInput{Status: "assigned", RiderRef: "R-20931", RiderName: "Pedro S.", RiderPhone: "+63917***4567",
		Plate: "TRK 5567", ETA: &eta, OccurredAt: at(0)})
	checked(t, "平台骑手 Pedro 接单", id)
	p := push()
	if p.RiderStatus != "assigned" || p.RiderRef != "R-20931" || p.RiderName != "Pedro S." || p.RiderPhone != "+63917***4567" ||
		p.RiderPlate != "TRK 5567" || p.RiderETA == nil || !p.RiderETA.Equal(eta) || p.RiderWas != nil || p.RiderSwappedAt != nil {
		t.Fatalf("Pedro: %+v", p)
	}
	// the same number with the name spelled another way, and a later time
	// of arrival: the same rider, no step added
	eta2 := eta.Add(3 * time.Minute)
	rider(app.PushRiderInput{Status: "assigned", RiderRef: "R-20931", RiderName: "PEDRO SANTOS", ETA: &eta2, OccurredAt: at(1)})
	p = push()
	if p.RiderName != "PEDRO SANTOS" || p.RiderPhone != "+63917***4567" || !p.RiderETA.Equal(eta2) || p.RiderWas != nil || len(p.RiderLog) != 1 {
		t.Fatalf("Pedro, spelled another way: %+v", p)
	}

	// the platform takes the order off him: nobody yet, he is the one before
	r = rider(app.PushRiderInput{Status: "unassigned", OccurredAt: at(2)})
	p = push()
	if r.RiderStatus != "unassigned" || p.RiderStatus != "unassigned" || p.RiderName != "" || p.RiderRef != "" || p.RiderPhone != "" ||
		p.RiderETA != nil || p.RiderWas == nil || p.RiderWas.Ref != "R-20931" || p.RiderWas.Plate != "TRK 5567" {
		t.Fatalf("taken off Pedro: %+v", p)
	}
	// Juan comes while the order is still being made: shown, the desk is
	// not bothered (Q15)
	rider(app.PushRiderInput{Status: "assigned", RiderRef: "R-20944", RiderName: "Juan D.", Plate: "NAB 1234", OccurredAt: at(4)})
	checked(t, "做的时候换成 Juan", id)
	p = push()
	if p.RiderName != "Juan D." || p.RiderPhone != "" || p.RiderPlate != "NAB 1234" || p.RiderWas == nil || p.RiderWas.Name != "PEDRO SANTOS" ||
		p.RiderSwappedAt != nil {
		t.Fatalf("Juan while it is made: %+v", p)
	}

	// packed and waiting; the platform sends Maria in Juan's place: the
	// desk hears of it once
	_, err = a.ReadyAll(ctx, id, 2, f.s.staff)
	noErr(t, err)
	checked(t, "打包好等骑手", id)
	rider(app.PushRiderInput{Status: "assigned", RiderRef: "R-31007", RiderName: "Maria L.", OccurredAt: at(6)})
	checked(t, "打包后换成 Maria", id)
	p = push()
	if p.RiderName != "Maria L." || p.RiderPlate != "" || p.RiderWas == nil || p.RiderWas.Name != "Juan D." || p.RiderWas.Plate != "NAB 1234" ||
		p.RiderSwappedAt == nil || p.RiderSwapSeenAt != nil {
		t.Fatalf("Maria with the bag waiting: %+v", p)
	}
	o, err := a.PlatformRiderSeen(ctx, id, f.s.staff)
	noErr(t, err)
	if o.Platform.Push.RiderSwapSeenAt == nil {
		t.Fatalf("the desk saw it: %+v", o.Platform.Push)
	}
	seen := *o.Platform.Push.RiderSwapSeenAt
	// said again it stays as it was
	o, err = a.PlatformRiderSeen(ctx, id, f.s.staff)
	noErr(t, err)
	if !o.Platform.Push.RiderSwapSeenAt.Equal(seen) {
		t.Fatalf("seen twice: %v then %v", seen, o.Platform.Push.RiderSwapSeenAt)
	}
	// Maria arrives: the same rider, nothing new to see
	rider(app.PushRiderInput{Status: "arrived", RiderRef: "R-31007", OccurredAt: at(8)})
	if p = push(); p.RiderStatus != "arrived" || p.RiderSwapSeenAt == nil {
		t.Fatalf("Maria arrived: %+v", p)
	}
	// a call that gives no number tells riders by name: Maria again is
	// Maria, Ben is another rider, and the desk is told anew
	rider(app.PushRiderInput{Status: "arrived", RiderName: "maria  l.", OccurredAt: at(9)})
	if p = push(); p.RiderRef != "R-31007" || p.RiderSwapSeenAt == nil {
		t.Fatalf("Maria by name: %+v", p)
	}
	rider(app.PushRiderInput{Status: "assigned", RiderName: "Ben", OccurredAt: at(10)})
	if p = push(); p.RiderName != "Ben" || p.RiderRef != "" || p.RiderWas.Name != "maria  l." || p.RiderSwappedAt == nil || p.RiderSwapSeenAt != nil {
		t.Fatalf("Ben by name: %+v", p)
	}

	// Ben takes it away: handed over, as before
	r = rider(app.PushRiderInput{Status: "picked_up", OccurredAt: at(12)})
	checked(t, "Ben 取走", id)
	if r.Status != "completed" || r.RiderStatus != "picked_up" {
		t.Fatalf("picked up: %+v", r)
	}
	// on the way: nobody is taken off it now, and Ben said again is old news
	r = rider(app.PushRiderInput{Status: "unassigned", OccurredAt: at(13)})
	if !r.Ignored {
		t.Fatalf("taken off a rider who left with it: %+v", r)
	}
	r = rider(app.PushRiderInput{Status: "assigned", RiderName: "Ben", OccurredAt: at(13)})
	if !r.Ignored {
		t.Fatalf("the same rider assigned after he left: %+v", r)
	}
	// an old word of Juan arriving late is old news too
	r = rider(app.PushRiderInput{Status: "assigned", RiderRef: "R-20944", RiderName: "Juan D.", OccurredAt: at(5)})
	if !r.Ignored {
		t.Fatalf("an old update of another rider: %+v", r)
	}
	// handed on to Carlo on the way: written down, the state does not go
	// back, and the order goes on showing Ben, who took it from the store (§8)
	r = rider(app.PushRiderInput{Status: "assigned", RiderRef: "R-40112", RiderName: "Carlo", OccurredAt: at(15)})
	checked(t, "路上转给 Carlo", id)
	p = push()
	if r.Ignored || r.RiderStatus != "picked_up" || r.Status != "completed" || p.RiderName != "Ben" || p.RiderWas == nil || p.RiderWas.Name != "maria  l." {
		t.Fatalf("handed on on the way: %+v %+v", r, p)
	}
	r = rider(app.PushRiderInput{Status: "delivered", RiderRef: "R-40112", OccurredAt: at(20)})
	checked(t, "Carlo 送达", id)
	if r.RiderStatus != "delivered" {
		t.Fatalf("delivered: %+v", r)
	}

	// every step in order
	o, err = a.GetOrder(ctx, id)
	noErr(t, err)
	want := []riderStep{
		{"assigned", "R-20931", "Pedro S.", false, false},
		{"unassigned", "", "", false, false},
		{"assigned", "R-20944", "Juan D.", true, false},
		{"assigned", "R-31007", "Maria L.", true, false},
		{"arrived", "R-31007", "Maria L.", false, false},
		{"assigned", "", "Ben", true, false},
		{"picked_up", "", "Ben", false, false},
		{"assigned", "R-40112", "Carlo", true, true},
		{"delivered", "R-40112", "Carlo", false, false},
	}
	if got := riderSteps(o); !sameSteps(got, want) {
		t.Fatalf("the steps:\n got %+v\nwant %+v", got, want)
	}
	// only added to
	if _, err := a.DB.Exec(ctx, `UPDATE platform_rider_events SET rider_name = 'x' WHERE order_id=$1`, id); err == nil {
		t.Fatal("a rider's step was rewritten")
	}

	// 30 days on the riders' numbers and plates are gone, the steps stay
	_, err = a.DB.Exec(ctx, `UPDATE orders SET completed_at = now() - interval '31 days', closed_at = now() - interval '31 days' WHERE id=$1`, id)
	noErr(t, err)
	_, err = a.MaskPushContacts(ctx)
	noErr(t, err)
	var numbers int
	noErr(t, a.DB.QueryRow(ctx, `SELECT (SELECT count(*) FROM platform_rider_events WHERE order_id=$1 AND (rider_phone <> '' OR rider_plate <> ''))
		+ (SELECT count(*) FROM platform_pushes WHERE order_id=$1 AND (rider_phone <> '' OR rider_plate <> '' OR rider_was_plate <> ''))`, id).Scan(&numbers))
	o, err = a.GetOrder(ctx, id)
	noErr(t, err)
	if numbers != 0 || !sameSteps(riderSteps(o), want) {
		t.Fatalf("after 30 days: %d numbers or plates left, steps %+v", numbers, riderSteps(o))
	}
	checked(t, "30 天后隐去骑手电话车牌", id)
}

// The first rider named after the order was taken off nobody, and the same
// rider coming back, are not another rider: nobody is told.
func TestPlatformRiderSameAgain(t *testing.T) {
	f := newPushStore(t, "auto")
	ctx, a := context.Background(), testApp
	no := uniq("GF-")
	r, err := a.PushOrder(ctx, f.partner, f.kfs1(no, 37600), nil)
	noErr(t, err)
	id := pushedOrder(t, r.OrderID)
	ref := app.PushRef{No: no}
	_, err = a.ReadyAll(ctx, id, 1, f.s.staff)
	noErr(t, err)
	t0 := time.Now().Add(-10 * time.Minute).Truncate(time.Second)
	say := func(min int, in app.PushRiderInput) *app.PlatformPushInfo {
		t.Helper()
		v := t0.Add(time.Duration(min) * time.Minute)
		in.OccurredAt = &v
		_, err := a.PushRider(ctx, f.partner, ref, in)
		noErr(t, err)
		o, err := a.GetOrder(ctx, id)
		noErr(t, err)
		return o.Platform.Push
	}
	// nobody, said before anyone came
	if p := say(0, app.PushRiderInput{Status: "unassigned"}); p.RiderStatus != "unassigned" || p.RiderWas != nil {
		t.Fatalf("nobody yet: %+v", p)
	}
	// the first rider, with the bag waiting: not in anyone's place
	if p := say(1, app.PushRiderInput{Status: "assigned", RiderRef: "R-1", RiderName: "Pedro"}); p.RiderSwappedAt != nil || p.RiderWas != nil {
		t.Fatalf("the first rider: %+v", p)
	}
	// taken off him and given back to him
	say(2, app.PushRiderInput{Status: "unassigned"})
	p := say(3, app.PushRiderInput{Status: "assigned", RiderRef: "R-1", RiderName: "Pedro"})
	if p.RiderSwappedAt != nil || p.RiderWas != nil || p.RiderName != "Pedro" || len(p.RiderLog) != 4 || p.RiderLog[3].Swapped {
		t.Fatalf("the same rider again: %+v", p)
	}
	// taken off him and given to another: told
	say(4, app.PushRiderInput{Status: "unassigned"})
	p = say(5, app.PushRiderInput{Status: "assigned", RiderRef: "R-2", RiderName: "Juan"})
	if p.RiderSwappedAt == nil || p.RiderWas == nil || p.RiderWas.Name != "Pedro" || !p.RiderLog[len(p.RiderLog)-1].Swapped {
		t.Fatalf("another rider after nobody: %+v", p)
	}
	checked(t, "打包后取消指派再换人", id)
}
