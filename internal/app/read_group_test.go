package app_test

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 粉丝群的已读 (docs/READ_RECEIPT_DESIGN.md §7): a customer's own message is
// ✓✓ once the store saw it; the store sees how many of the members in the
// group when its message went out read it, those who joined later or left
// not counted; who at the store saw a customer's message; "已读未回" on a
// question to the store, "不用回", "标为未读" and "全部标为已读".
func TestReadGroup(t *testing.T) {
	s := newStore(t, false)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	_, err := a.DB.Exec(ctx, `UPDATE users SET display_name='阿May' WHERE id=$1`, owner.ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE branches SET open_time='00:00', close_time='00:00' WHERE id=$1`, s.branchID)
	noErr(t, err)
	gid, _, code := newGroup(t, s, owner, app.GroupIn{})
	ann, bob, carl := eater(t, s), eater(t, s), eater(t, s)
	joinGroup(t, ann, code)
	joinGroup(t, bob, code)

	deskMsg := func(seq int64) *app.GroupMsg {
		t.Helper()
		ms, _, err := a.StoreGroupMessages(ctx, s.branchID, owner, gid, 0, 0, "zh")
		noErr(t, err)
		for i := range ms {
			if ms[i].Seq == seq {
				return &ms[i]
			}
		}
		t.Fatalf("the desk has no message %d", seq)
		return nil
	}
	views := func(seq int64) app.GroupViews {
		t.Helper()
		m := deskMsg(seq)
		if m.Views == nil {
			t.Fatalf("no count under the store's message %d", seq)
		}
		v, err := a.StoreGroupViews(ctx, s.branchID, owner, gid, []int64{seq})
		noErr(t, err)
		if v[seq] != *m.Views {
			t.Fatalf("the page's count %+v, asked again %+v", *m.Views, v[seq])
		}
		return *m.Views
	}
	item := func() app.GroupDeskItem {
		t.Helper()
		d, err := a.StoreGroups(ctx, s.branchID, owner)
		noErr(t, err)
		for _, g := range d.Groups {
			if g.ID == gid {
				return g
			}
		}
		t.Fatal("the group is not on the desk")
		return app.GroupDeskItem{}
	}
	badge := func() int {
		t.Helper()
		b, err := a.StoreGroupBadge(ctx, s.branchID, owner)
		noErr(t, err)
		return b.Unread
	}
	// minutes pass: when the store saw what is moved back
	later := func(d time.Duration) {
		t.Helper()
		_, err := a.DB.Exec(ctx, `UPDATE im_reads SET at = at - make_interval(secs => $2) WHERE kind='group' AND thread_id=$1`, gid, d.Seconds())
		noErr(t, err)
	}

	// the store's message: two members in the group, nobody read it yet
	hi := staffSay(t, s, owner, gid, app.GroupSendIn{Body: "大家中午好，今天卤肉饭加量不加价"})
	if v := views(hi.Seq); v.Read != 0 || v.Of != 2 {
		t.Fatalf("0/2: %+v", v)
	}
	noErr(t, a.ReadGroup(ctx, ann, gid, hi.Seq))
	if v := views(hi.Seq); v.Read != 1 || v.Of != 2 {
		t.Fatalf("ann read it, 1/2: %+v", v)
	}
	// carl joins after it and reads it: not counted; bob leaves: not counted
	joinGroup(t, carl, code)
	noErr(t, a.ReadGroup(ctx, carl, gid, hi.Seq))
	noErr(t, a.LeaveGroup(ctx, bob, gid))
	if v := views(hi.Seq); v.Read != 1 || v.Of != 1 {
		t.Fatalf("carl came later, bob left: 1/1: %+v", v)
	}
	if v := groupPage(t, ann, gid); seesMsg(v, hi.ID).Views != nil {
		t.Fatal("customers never see the count")
	}

	// ann asks the store: ✓ until someone at the store saw it
	q, err := a.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "text", Body: "周五有素食吗？", AtStore: true})
	noErr(t, err)
	if v := groupPage(t, ann, gid); v.StoreRead >= q.Seq {
		t.Fatalf("not seen at the store yet: %d", v.StoreRead)
	}
	if m := deskMsg(q.Seq); m.ReadAt != nil {
		t.Fatal("nobody saw it yet")
	}
	if g := item(); g.Unread != 1 || g.Waiting != nil || badge() != 1 {
		t.Fatalf("one unread: %+v %d", g, badge())
	}
	noErr(t, a.StoreGroupRead(ctx, s.branchID, owner, gid, q.Seq))
	if v := groupPage(t, ann, gid); v.StoreRead < q.Seq {
		t.Fatalf("seen at the store: ✓✓, %d", v.StoreRead)
	}
	n, err := a.GroupNews(ctx, ann, gid, q.Seq, "zh")
	noErr(t, err)
	if n.StoreRead < q.Seq {
		t.Fatalf("the news says so too: %d", n.StoreRead)
	}
	if m := deskMsg(q.Seq); m.ReadAt == nil || m.ReadBy != "阿May" {
		t.Fatalf("阿May saw it: %+v", m)
	}
	var steps int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM im_reads WHERE kind='group' AND thread_id=$1 AND side='store'`, gid).Scan(&steps))
	noErr(t, a.StoreGroupRead(ctx, s.branchID, owner, gid, q.Seq))
	var again int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM im_reads WHERE kind='group' AND thread_id=$1 AND side='store'`, gid).Scan(&again))
	if steps != 1 || again != 1 {
		t.Fatalf("one step, reading the same again is none: %d, %d", steps, again)
	}
	if g := item(); g.Unread != 0 || g.Waiting != nil {
		t.Fatalf("read, not 3 minutes yet: %+v", g.Waiting)
	}

	// 3 minutes and nobody answered: 已读未回; a chat among customers is no answer
	later(5 * time.Minute)
	_, err = say(carl, gid, "我也想知道")
	noErr(t, err)
	g := item()
	if g.Waiting == nil || g.Waiting.ID != q.Seq || g.Waiting.By != "阿May" || g.Waiting.Waiting < 5 {
		t.Fatalf("waiting since 阿May saw it: %+v", g.Waiting)
	}
	// 不用回: until the next question
	noErr(t, a.SkipStoreGroup(ctx, s.branchID, owner, gid))
	if g := item(); g.Waiting != nil {
		t.Fatalf("no answer needed: %+v", g.Waiting)
	}
	q2, err := a.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "text", Body: "那周六呢？", ReplyTo: hi.Seq})
	noErr(t, err)
	noErr(t, a.StoreGroupRead(ctx, s.branchID, owner, gid, q2.Seq))
	later(4 * time.Minute)
	if g := item(); g.Waiting == nil || g.Waiting.ID != q2.Seq {
		t.Fatalf("an answer to the store's message waits again: %+v", g.Waiting)
	}
	// the staff answer: nothing waits; who writes read what came before
	staffSay(t, s, owner, gid, app.GroupSendIn{Body: "周五周六都有素食套餐", ReplyTo: q2.Seq})
	if g := item(); g.Waiting != nil {
		t.Fatalf("answered: %+v", g.Waiting)
	}

	// 标为未读: a dot for the whole store, one on the menu; reading takes it away
	noErr(t, a.MarkStoreGroup(ctx, s.branchID, owner, gid, true))
	if g := item(); g.Marked == nil || g.Marked.By != "阿May" || badge() != 1 {
		t.Fatalf("marked unread: %+v, badge %d", g.Marked, badge())
	}
	noErr(t, a.StoreGroupRead(ctx, s.branchID, owner, gid, 0))
	if g := item(); g.Marked != nil || badge() != 0 {
		t.Fatalf("opened again: %+v, badge %d", g.Marked, badge())
	}

	// a post of the store's does not read the customers' messages for it
	q3, err := say(bob, gid, "x")
	if err == nil {
		t.Fatalf("bob left: %+v", q3)
	}
	q3, err = say(carl, gid, "门口能停车吗")
	noErr(t, err)
	var read int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT store_read_seq FROM chat_groups WHERE id=$1`, gid).Scan(&read))
	if read >= q3.Seq {
		t.Fatal("not read yet")
	}

	// 全部标为已读: every unread group of the store
	got, err := a.ReadAllStoreGroups(ctx, s.branchID, owner)
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT store_read_seq FROM chat_groups WHERE id=$1`, gid).Scan(&read))
	if got != 1 || read < q3.Seq || badge() != 0 {
		t.Fatalf("all read: %d, %d, badge %d", got, read, badge())
	}
	if v := groupPage(t, carl, gid); v.StoreRead < q3.Seq {
		t.Fatal("carl's message is ✓✓ too")
	}
	noErr(t, a.StoreGroupRead(ctx, s.branchID, owner, gid, math.MaxInt64))

	// the ❤ button (§9): ann's ❤ to carl's message is new to carl only, until carl saw it
	noErr(t, a.GroupReactTo(ctx, ann, gid, q3.Seq, "❤"))
	newTo := func(who int64) int {
		t.Helper()
		m := seesMsg(groupPage(t, who, gid), q3.ID)
		n := 0
		for _, r := range m.Reacts {
			n += r.New
		}
		return n
	}
	if newTo(carl) != 1 || newTo(ann) != 0 {
		t.Fatalf("new to carl %d, to ann %d", newTo(carl), newTo(ann))
	}
	noErr(t, a.GroupReactsSeen(ctx, ann, gid, []int64{q3.Seq}))
	if newTo(carl) != 1 {
		t.Fatal("ann can't see it for carl")
	}
	noErr(t, a.GroupReactsSeen(ctx, carl, gid, []int64{q3.Seq}))
	if newTo(carl) != 0 {
		t.Fatal("carl saw it")
	}
}
