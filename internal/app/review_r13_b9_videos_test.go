package app_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The videos of review bea0966 (docs/reviews/R13-bea0966.md §7.9), 第 9 批.

// B49-4: a group's video the model held is still explained, and appealed,
// after a week. B49-13: let out, it still answers what it was sent to
// answer.
func TestR13B9HeldVideoStaysExplained(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), need(t)
	communityRules(t, func(r *app.CommunityRules) { r.AIOn, r.AIModel = true, "stub" })
	groupRules(t, nil)
	s := newStore(t, false)
	gid, _, code := newGroup(t, s, userByLogin(t, s.ownerName), app.GroupIn{})
	ann, bob := eater(t, s), eater(t, s)
	joinGroup(t, ann, code)
	joinGroup(t, bob, code)
	asked, err := say(bob, gid, "今天的海鲜新鲜吗")
	noErr(t, err)

	to := memberTo("fan", ann, gid)
	in := chatVidIn(3, 1, uniq("r13b9"))
	in.Source.Name, in.Reply = "stubviolation.mov", itoa(asked.Seq)
	v, err := a.BeginChatVideo(ctx, to, in)
	noErr(t, err)
	chatPieces(t, to.By, v.ID, 1, vidClip(t, 3))
	_, err = a.FinishVideo(ctx, to.By, v.ID, app.VideoSent{})
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	v = theVideo(t, to.By, v.ID)
	held := groupVideoMsg(t, groupPage(t, ann, gid), v)
	if held == nil || held.Status != "pending" || held.Video.Held == nil || held.Video.Held.Rule == 0 {
		t.Fatalf("held: %+v", held)
	}
	why := *held.Video.Held

	// a week and a day on, the clean-up went over it
	tamper(t, `UPDATE videos SET created_at = created_at - interval '8 days' WHERE id=$1`, v.ID)
	tamper(t, `UPDATE chat_group_messages SET created_at = created_at - interval '8 days' WHERE group_id=$1`, gid)
	tamper(t, `UPDATE chat_group_members SET joined_at = joined_at - interval '8 days' WHERE group_id=$1`, gid)
	noErr(t, a.Cleanup(ctx))
	held = groupVideoMsg(t, groupPage(t, ann, gid), v)
	if held == nil || held.Video.Held == nil || held.Video.Held.Rule != why.Rule || held.Video.Held.Why != why.Why {
		t.Fatalf("after a week: %+v, was %+v", held, why)
	}
	noErr(t, a.AppealGroupVideo(ctx, ann, gid, held.Seq, "拍的是海鲜"))
	noErr(t, a.DecideCase(ctx, adminActor(t), openCaseOf(t, "gmsg", held.ID), app.DecideIn{Decision: "keep"}))
	out := groupVideoMsg(t, groupPage(t, bob, gid), v)
	if out == nil || out.Status != "published" || out.Reply == nil || out.Reply.Seq != asked.Seq {
		t.Fatalf("let out, bob reads: %+v", out)
	}
	// out: the clean-up takes the making of it as it does of any other
	noErr(t, a.Cleanup(ctx))
	if n := countOf(t, `SELECT count(*) FROM videos WHERE id=$1`, v.ID); n != 0 {
		t.Fatal("the making of one that is out stays for good")
	}
	if m := groupVideoMsg(t, groupPage(t, bob, gid), v); m == nil || m.Video.Src == "" {
		t.Fatalf("the video itself: %+v", m)
	}
}

// B49-5: a day's messages used up is said when the video is begun; used up
// while it was sent, it is said once, as what it is, and not after five
// tries as the server's fault.
func TestR13B9DayUsedUpIsSaid(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	groupRules(t, func(r *app.GroupRules) { r.CustomerDay, r.LimitedDay = 2, 2 })
	s := newStore(t, false)
	gid, _, code := newGroup(t, s, userByLogin(t, s.ownerName), app.GroupIn{})
	ann := eater(t, s)
	joinGroup(t, ann, code)
	to := memberTo("fan", ann, gid)
	_, err := say(ann, gid, "一")
	noErr(t, err)
	v, err := a.BeginChatVideo(ctx, to, chatVidIn(3, 1, uniq("r13b9")))
	noErr(t, err)
	chatPieces(t, to.By, v.ID, 1, vidClip(t, 3))
	_, err = say(ann, gid, "二")
	noErr(t, err)
	_, err = a.FinishVideo(ctx, to.By, v.ID, app.VideoSent{})
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	if v = theVideo(t, to.By, v.ID); v.State != "failed" || v.Error != "refused" || v.Chat.Why != "DAILY_LIMIT" {
		t.Fatalf("used up on its way: %+v, %+v", v, v.Chat)
	}
	_, err = a.BeginChatVideo(ctx, to, chatVidIn(3, 1, uniq("r13b9")))
	wantCode(t, err, "DAILY_LIMIT")
}

// B49-6: the conversation of a home is shut to one side: they still find
// their video that did not go, and why.
func TestR13B9ShutHomeSaysWhy(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), need(t)
	h := newHomesCity(t)
	communityRules(t, nil)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 0 })
	owner := storeOwner(t, h.s)
	home, err := a.CreateStoreHouse(ctx, h.s.branchID, owner, h.storeHomeIn(t), uniq("k"))
	noErr(t, err)
	asker := h.lister(t)
	st, err := a.StartHouseDeal(ctx, asker, home.Code, app.DealIn{Body: "周末能看吗？"})
	noErr(t, err)
	to := customerTo("listing", asker, st.ID)
	v, err := a.BeginChatVideo(ctx, to, chatVidIn(3, 1, uniq("r13b9")))
	noErr(t, err)
	chatPieces(t, to.By, v.ID, 1, vidClip(t, 3))
	_, err = a.FinishVideo(ctx, to.By, v.ID, app.VideoSent{})
	noErr(t, err)
	noErr(t, a.BlockDeal(ctx, app.DealParty{BranchID: h.s.branchID, UserID: owner}, st.ID, true))
	noErr(t, a.RunJobs(ctx))
	room, err := a.ChatVideoRoomOf(ctx, to)
	noErr(t, err)
	if !room.Off || len(room.Mine) != 1 || room.Mine[0].ID != v.ID || room.Mine[0].Error != "refused" {
		t.Fatalf("a shut home's room: off %v, %+v", room.Off, room.Mine)
	}
	// it is still nobody else's
	if _, err = a.ChatVideoRoomOf(ctx, customerTo("listing", h.lister(t), st.ID)); err == nil {
		t.Fatal("another customer reads the room")
	}
	// nor a way in for another kind of conversation
	_, err = a.ChatVideoRoomOf(ctx, customerTo("member", asker, st.ID))
	wantCode(t, err, "DEAL_NOT_FOUND")
}

// B49-8: a video of two people that was reported stays while the platform
// deals with it, and a while after; any other goes when its days are over.
func TestR13B9ReportedVideoStays(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	videoRules(t, func(r *app.VideoRules) { r.Chat.KeepDays = 7 })
	ann, bob := old(t), old(t)
	comeIn(t, ownGroup(t, ann), ann, bob)
	thread := dmStart(t, ann, bob)
	noErr(t, dmSay(ann, thread, "你好"))
	noErr(t, dmSay(bob, thread, "你好呀"))
	tokenOf := func(v *app.VideoView) (tok string) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT data->>'token' FROM deal_messages WHERE id=$1::bigint`, v.Chat.Message).Scan(&tok))
		return tok
	}
	bad := dealVideo(t, customerTo("member", ann, thread), uniq("r13b9"))
	other := dealVideo(t, customerTo("member", ann, thread), uniq("r13b9"))
	reported, plain := tokenOf(bad), tokenOf(other)
	noErr(t, a.ReportHire(ctx, app.Reporter{CustomerID: bob}, app.ReportIn{Kind: "deal", ID: num(t, bad.Chat.Message), Reason: "sexual"}))
	left := func(step string, wantReported, wantPlain bool) {
		t.Helper()
		noErr(t, a.Cleanup(ctx))
		for tok, want := range map[string]bool{reported: wantReported, plain: wantPlain} {
			if got := countOf(t, `SELECT count(*) FROM chat_media WHERE token=$1`, tok) == 1; got != want {
				t.Fatalf("%s: the reported one is there %v, want %v", step, got, want)
			}
		}
	}
	left("the same day", true, true)
	tamper(t, `UPDATE chat_media SET created_at = now() - interval '8 days' WHERE token = ANY($1)`, []string{reported, plain})
	left("after the days it is kept", true, false)
	id := num(t, bad.Chat.Message)
	noErr(t, a.DecideCase(ctx, adminActor(t), openCaseOf(t, "deal", id), app.DecideIn{Decision: "keep"}))
	left("decided today", true, false)
	tamper(t, `UPDATE moderation_cases SET closed_at = now() - interval '400 days' WHERE target_kind='deal' AND target_id=$1`, id)
	left("long decided", false, false)
}

// B49-9: closing the account holds the customer, and then the videos of
// theirs that are on their way; a video on its way into a group waits for the
// customer. Neither may hold what the other wants: the database sees no
// deadlock there, and the two waited for good.
func TestR13B9ClosingAsAVideoGoes(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	groupRules(t, nil)
	s := newStore(t, false)
	gid, _, code := newGroup(t, s, userByLogin(t, s.ownerName), app.GroupIn{})
	ann := eater(t, s)
	joinGroup(t, ann, code)
	to := memberTo("fan", ann, gid)
	v, err := a.BeginChatVideo(ctx, to, chatVidIn(3, 1, uniq("r13b9")))
	noErr(t, err)
	chatPieces(t, to.By, v.ID, 1, vidClip(t, 3))
	_, err = a.FinishVideo(ctx, to.By, v.ID, app.VideoSent{})
	noErr(t, err)
	tx, err := a.DB.Begin(ctx)
	noErr(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SELECT 1 FROM customers WHERE id=$1 FOR UPDATE`, ann)
	noErr(t, err)
	ran := make(chan error, 1)
	go func() { ran <- a.RunJobs(ctx) }()
	for i := 0; ; i++ {
		var waits bool
		noErr(t, a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM videos WHERE id=$1 AND state='sending')
			AND EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'
				AND (query ILIKE '%chat_group_messages%' OR query ILIKE '%customers%') AND pid <> pg_backend_pid())`, v.ID).Scan(&waits))
		if waits {
			break
		}
		if i > 200 {
			t.Fatal("the sending does not wait for the customer")
		}
		time.Sleep(50 * time.Millisecond)
	}
	_, err = tx.Exec(ctx, `SET LOCAL lock_timeout = '3s'`)
	noErr(t, err)
	if _, err = tx.Exec(ctx, `SELECT 1 FROM videos WHERE id=$1 FOR UPDATE`, v.ID); err != nil {
		t.Fatalf("the sending holds the video: %v", err)
	}
	noErr(t, tx.Rollback(ctx))
	select {
	case err := <-ran:
		noErr(t, err)
	case <-time.After(30 * time.Second):
		t.Fatal("the sending does not end")
	}
	if v = theVideo(t, to.By, v.ID); v.State != "ready" {
		t.Fatalf("sent in the end: %+v", v)
	}
	// and the closing itself ends, with the video gone
	noErr(t, a.CloseAccount(ctx, ann, "注销"))
}

// B49-15, B49-16: what the model held is not counted as sent, what the
// store's people send is not one the model did not look at, and the sum of
// all is of kind all.
func TestR13B9UseCountsWhatWent(t *testing.T) {
	useMem(t)
	ctx, a := context.Background(), need(t)
	groupRules(t, nil)
	s := newStore(t, false)
	owner := userByLogin(t, s.ownerName)
	gid, _, code := newGroup(t, s, owner, app.GroupIn{})
	ann := eater(t, s)
	joinGroup(t, ann, code)
	fan := func() app.ChatVideoUseKind {
		t.Helper()
		u, err := a.ChatVideoUseOf(ctx)
		noErr(t, err)
		if u.All.Kind != "all" {
			t.Fatalf("the sum is of kind %q", u.All.Kind)
		}
		for _, k := range u.Kinds {
			if k.Kind == "fan" {
				return k
			}
		}
		return app.ChatVideoUseKind{}
	}
	was := fan()
	communityRules(t, func(r *app.CommunityRules) { r.AIOn, r.AIModel = true, "stub" })
	groupVideo(t, memberTo("fan", ann, gid), "clip.mov", uniq("r13b9"))
	groupVideo(t, memberTo("fan", ann, gid), "stubviolation.mov", uniq("r13b9"))
	groupVideo(t, app.ChatVideoTo{Kind: "fan", By: app.UploadActor{Type: "staff", ID: owner.ID, Branch: s.branchID}, Staff: app.ChatStaffOf(owner),
		Group: gid, User: owner}, "clip.mov", uniq("r13b9"))
	now := fan()
	if n, ready, pass, held, un := now.N-was.N, now.Ready-was.Ready, now.Pass-was.Pass, now.Held-was.Held, now.Unlooked-was.Unlooked; n != 3 || ready != 2 || pass != 1 || held != 1 || un != 0 {
		t.Fatalf("begun %d, sent %d, let out %d, held %d, not looked at %d", n, ready, pass, held, un)
	}
	// 3 seconds each
	if m := (now.Mins - was.Mins) * 60; m < 5 || m > 7 {
		t.Fatalf("%.1f seconds sent, of two videos of three", m)
	}
}

// B49-14: which homes have a video is asked for every file read and every
// night: by an index.
func TestR13B9HomesByVideo(t *testing.T) {
	ctx, a := context.Background(), need(t)
	tx, err := a.DB.Begin(ctx)
	noErr(t, err)
	defer func() { _ = tx.Rollback(ctx) }()
	_, err = tx.Exec(ctx, `SET LOCAL enable_seqscan = off`)
	noErr(t, err)
	rows, err := tx.Query(ctx, `EXPLAIN SELECT 1 FROM videos v WHERE v.id = 1 AND EXISTS (SELECT 1 FROM house_listings h
		WHERE h.videos @> jsonb_build_array(jsonb_build_object('id', v.id)))`)
	noErr(t, err)
	var plan []string
	for rows.Next() {
		var l string
		noErr(t, rows.Scan(&l))
		plan = append(plan, l)
	}
	noErr(t, rows.Err())
	if !strings.Contains(strings.Join(plan, "\n"), "house_listings_videos") {
		t.Fatalf("no index for it:\n%s", strings.Join(plan, "\n"))
	}
}
