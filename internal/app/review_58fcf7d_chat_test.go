package app_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// review 58fcf7d M20: what customers send a new store (a video in its chat)
// is not counted in the store's own files, and does not stop its uploads.
func TestReviewCustomerFilesNotInStoreQuota(t *testing.T) {
	a, ctx := need(t), context.Background()
	withSignupSettings(t, func(s *app.SignupSettings) { s.NewUploadMB = 1 })
	out := signup(t, signupInput(signupPhone()))
	_, err := a.DB.Exec(ctx, `INSERT INTO uploads (token, kind, bucket, key, mime, size, branch_id, actor_type, actor_id, direct, state)
		VALUES ($1, 'chat_video', 'private', $2, 'video/mp4', $3, $4, 'customer', 1, false, 'ready')`,
		uniq("cv"), "f/chat_video/"+uniq("k")+".mp4", 900<<10, out.BranchID)
	noErr(t, err)
	prep, err := a.StorePrep(ctx, out.BranchID)
	noErr(t, err)
	if prep.NewStore == nil || prep.NewStore.UploadUsed != 0 {
		t.Fatalf("the customer's video counted: %+v", prep.NewStore)
	}
	_, err = a.AddImage(ctx, app.UploadActor{Type: "staff", ID: out.User.ID}, out.BranchID, jpegOf(600<<10))
	noErr(t, err)
}

// review 58fcf7d M27: the "since" a conversation's page sends back to hear of
// recalls and reactions is read by the database's clock, which stamps each
// change, a few seconds back; by the application server's clock, running a
// little ahead, changes were lost.
func TestReviewChangesSinceByDatabaseClock(t *testing.T) {
	s := newStore(t, true)
	ctx := context.Background()
	o, customer := riderChatOrder(t, s)
	v, err := testApp.RiderChat(ctx, app.RiderChatViewer{CustomerID: customer}, o.ID, 0)
	noErr(t, err)
	var db int64
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT (extract(epoch FROM clock_timestamp()) * 1000)::bigint`).Scan(&db))
	if back := db - v.Now; back < 5000 || back > 15000 {
		t.Fatalf("since is %d ms before the database's clock", back)
	}
}

// review 58fcf7d M32: a rush the store ended before it started does not turn
// red, at its start, in the lists of those who asked to be told.
func TestReviewEndedRushNotStarted(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, noQuiet)
	owner := userByLogin(t, s.ownerName)
	id, brand, _ := newGroup(t, s, owner, app.GroupIn{})
	asker, _ := customer(t)
	joinGroup(t, asker, brand)
	two := 2
	out := sendPerk(t, s, owner, app.GroupPerkIn{Kind: "rush", GroupIDs: []int64{id}, Coupon: perkCoupon(800, &two), StartsIn: 30})
	noErr(t, a.RemindGroupPerk(ctx, asker, out.PerkID, true))
	noErr(t, a.EndGroupPerk(ctx, s.branchID, owner, out.PerkID))
	_, err := a.DB.Exec(ctx, `UPDATE coupon_batches SET starts_at = now() - interval '1 second' WHERE id=$1`, *batchOfPerk(t, out.PerkID))
	noErr(t, err)
	_, err = a.RunGroupPerkClock(ctx)
	noErr(t, err)
	gs, err := a.MyGroups(ctx, asker)
	noErr(t, err)
	for _, g := range gs {
		if g.ID == id && g.Alert == "rush" {
			t.Fatal("an ended rush shows red at its start")
		}
	}
	var started *time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT started_at FROM group_perks WHERE id=$1`, out.PerkID).Scan(&started))
	if started != nil {
		t.Fatalf("an ended rush started at %v", started)
	}
}

// review 58fcf7d L39: a pinned conversation that went into the archive by
// itself (a rider's, a day after it closed) takes no place among the three
// pins.
func TestReviewPinsLeaveArchivedOut(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	o1, cust := riderChatOrder(t, s)
	o2, _ := riderChatOrder(t, s)
	_, err := a.DB.Exec(ctx, `UPDATE rider_threads SET customer_id=$1 WHERE order_id=$2`, cust, o2.ID)
	noErr(t, err)
	cu := app.RiderChatViewer{CustomerID: cust}
	for i, o := range []*app.Order{o1, o2} {
		_, err := a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "at the gate", ClientID: fmt.Sprint("p", i)})
		noErr(t, err)
	}
	pin := func(kind string, id int64) error {
		on := true
		return a.SetInboxPref(ctx, cust, kind, id, app.InboxPrefIn{Pin: &on})
	}
	noErr(t, pin(app.InboxRider, o1.ID))
	// the first one closed two days ago: in the archive by itself (it was
	// pinned while still open, before it closed)
	_, err = a.DB.Exec(ctx, `UPDATE rider_threads SET ended_at = now() - interval '2 days' WHERE order_id=$1`, o1.ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE inbox_prefs SET pinned_at = now() - interval '3 days', kept_at = now() - interval '3 days'
		WHERE customer_id=$1 AND kind=$2 AND conv_id=$3`, cust, app.InboxRider, o1.ID)
	noErr(t, err)
	in, err := a.CustomerInbox(ctx, cust, nil)
	noErr(t, err)
	if in.Pins != 0 {
		t.Fatalf("pins shown: %d", in.Pins)
	}
	_, err = a.DB.Exec(ctx, `INSERT INTO support_threads (party, customer_id, msg_count) VALUES ($1,$2,1)`, app.CustomerParty(cust), cust)
	noErr(t, err)
	noErr(t, pin(app.InboxSupport, 0))
	noErr(t, pin(app.InboxNotices, 0))
	noErr(t, pin(app.InboxRider, o2.ID))
	in, err = a.CustomerInbox(ctx, cust, nil)
	noErr(t, err)
	if in.Pins != 3 {
		t.Fatalf("pins shown: %d", in.Pins)
	}
}

// review 58fcf7d L38: muting a store's conversation for 8 hours in the inbox
// does not end the "no reminders" set on its chat page.
func TestReviewTimedMuteKeepsQuiet(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	cust, _ := customer(t)
	var thread int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO chat_threads (customer_id, branch_id) VALUES ($1,$2) RETURNING id`, cust, s.branchID).Scan(&thread))
	noErr(t, a.SetChatQuiet(ctx, cust, s.branchID, true))
	eight := "8h"
	noErr(t, a.SetInboxPref(ctx, cust, app.InboxStore, thread, app.InboxPrefIn{Mute: &eight}))
	// eight hours on
	_, err := a.DB.Exec(ctx, `UPDATE inbox_prefs SET muted_until = now() - interval '1 second'
		WHERE customer_id=$1 AND kind='store' AND conv_id=$2 AND muted_until < now() + interval '1 day'`, cust, thread)
	noErr(t, err)
	var quiet bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT customer_quiet OR EXISTS (SELECT 1 FROM inbox_prefs p WHERE p.customer_id=t.customer_id
		AND p.kind='store' AND p.conv_id=t.id AND p.muted_until > now()) FROM chat_threads t WHERE t.id=$1`, thread).Scan(&quiet))
	if !quiet {
		t.Fatal("the chat page's quiet ended with the 8 hours")
	}
	off := "off"
	noErr(t, a.SetInboxPref(ctx, cust, app.InboxStore, thread, app.InboxPrefIn{Mute: &off}))
	noErr(t, a.DB.QueryRow(ctx, `SELECT customer_quiet FROM chat_threads WHERE id=$1`, thread).Scan(&quiet))
	if quiet {
		t.Fatal("off leaves it quiet")
	}
}

// review 58fcf7d L40: the platform's page of a rider's conversation hears
// what was recalled since it last read, as the store's page does.
func TestReviewAdminRiderChatHearsChanges(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	o, customer := riderChatOrder(t, s)
	cu := app.RiderChatViewer{CustomerID: customer}
	m, err := a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "gate code 1234", ClientID: "l40"})
	noErr(t, err)
	admin := adminActor(t)
	v, err := a.AdminRiderChat(ctx, admin, o.ID, 0, time.Time{})
	noErr(t, err)
	last := v.Messages[len(v.Messages)-1].ID
	noErr(t, a.RiderChatRecall(ctx, cu, o.ID, m.ID))
	again, err := a.AdminRiderChat(ctx, admin, o.ID, last, time.UnixMilli(v.Now))
	noErr(t, err)
	if len(again.Changed) != 1 || again.Changed[0].ID != m.ID {
		t.Fatalf("the platform's page heard: %+v", again.Changed)
	}
}

// review 58fcf7d L44: a group offer sent twice at once with the same key
// (a double tap) is sent once, and both taps are answered with it.
func TestReviewPerkSameKeyAtOnce(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, noQuiet)
	owner := userByLogin(t, s.ownerName)
	id, _, _ := newGroup(t, s, owner, app.GroupIn{})
	in := app.GroupPerkIn{Kind: "coupon", GroupIDs: []int64{id}, Coupon: perkCoupon(1000, nil), Key: uniq("k")}
	const n = 4
	outs, errs := make([]*app.GroupPerkOut, n), make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// each request reads its own body, and SendGroupPerk tidies the
			// coupon it is given: one shared *PerkCoupon would race
			mine, c := in, *in.Coupon
			mine.Coupon = &c
			outs[i], errs[i] = a.SendGroupPerk(ctx, s.branchID, owner, mine)
		}()
	}
	wg.Wait()
	for i := range n {
		noErr(t, errs[i])
		if outs[i].PerkID != outs[0].PerkID {
			t.Fatalf("two offers for one key: %d %d", outs[0].PerkID, outs[i].PerkID)
		}
	}
	var sent int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM group_perks WHERE branch_id=$1 AND client_key=$2`, s.branchID, in.Key).Scan(&sent))
	if sent != 1 {
		t.Fatalf("%d offers sent", sent)
	}
}
