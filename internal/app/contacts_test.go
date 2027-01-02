package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 联系人、群聊列表、陌生消息 (docs/CONTACTS_DESIGN.md; contacts.go, strangers.go).

func contact(t *testing.T, me, other int64, in app.ContactIn) *app.PersonContact {
	t.Helper()
	c, err := testApp.SetContact(context.Background(), me, handleOf(t, other), in)
	noErr(t, err)
	return c
}

func contactOn(on bool) app.ContactIn     { return app.ContactIn{On: &on} }
func contactAs(name string) app.ContactIn { return app.ContactIn{Remark: &name} }

// contactOf is the other's line on the list, nil when they are not on it.
func contactOf(t *testing.T, me, other int64) *app.Contact {
	t.Helper()
	list, err := testApp.Contacts(context.Background(), me)
	noErr(t, err)
	h := handleOf(t, other)
	if i := slices.IndexFunc(list, func(c *app.Contact) bool { return c.Person.Handle == h }); i >= 0 {
		return list[i]
	}
	return nil
}

// Who is on the list: those who follow each other, and those put on it by
// hand; nobody is asked or told, and it gives no right to write.
func TestContacts(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	ann, bob, cat, dan := old(t), old(t), old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob)

	if c := contactOf(t, ann, bob); c != nil {
		t.Fatalf("a group mate is no contact by himself: %+v", c)
	}
	if c := cardOf(t, ann, bob); c.Contact == nil || c.Contact.In || len(c.Groups) != 1 {
		t.Fatalf("a group mate's card: %+v %v", c.Contact, c.Groups)
	}
	_, err := a.SetContact(ctx, ann, handleOf(t, bob), contactAs("阿宝"))
	wantCode(t, err, "NOT_CONTACT")
	heard := hintsHeard(t)
	heard()
	if c := contact(t, ann, bob, contactOn(true)); !c.In || c.Mutual {
		t.Fatalf("put on by hand: %+v", c)
	}
	for _, ev := range heard() {
		if ev.CustomerID == bob {
			t.Fatalf("the other is told: %+v", ev)
		}
	}
	contact(t, ann, bob, contactOn(true)) // again changes nothing
	if c := contactOf(t, ann, bob); c == nil || !c.Can || c.Group == "" || c.GroupKind != "own" || c.Mutual {
		t.Fatalf("her line of him: %+v", c)
	}
	if c := contactOf(t, bob, ann); c != nil {
		t.Fatalf("she is on his list too: %+v", c)
	}
	// someone she shares nothing with may be on it, and is not written to
	contact(t, ann, cat, contactOn(true))
	if c := contactOf(t, ann, cat); c == nil || c.Can || c.Why != "no_group" {
		t.Fatalf("one in no group with her: %+v", c)
	}
	_, err = a.StartDM(ctx, ann, handleOf(t, cat))
	wantCode(t, err, "DM_NO_GROUP")

	// the name she gives him: hers alone, in the list, the chat and the inbox
	_, err = a.SetContact(ctx, ann, handleOf(t, bob), contactAs(strings.Repeat("宝", 21)))
	wantCode(t, err, "VALIDATION")
	if c := contact(t, ann, bob, contactAs("  阿宝  楼下 ")); c.Remark != "阿宝 楼下" {
		t.Fatalf("the name: %+v", c)
	}
	id := dmStart(t, ann, bob)
	noErr(t, dmSay(ann, id, "在吗"))
	if r := dmRowOf(t, ann, id); r == nil || r.DM.Remark != "阿宝 楼下" {
		t.Fatalf("her row: %+v", r)
	}
	v, err := a.DMOf(ctx, ann, id, 0)
	noErr(t, err)
	if v.Contact == nil || !v.Contact.In || v.Contact.Remark != "阿宝 楼下" {
		t.Fatalf("her page: %+v", v.Contact)
	}
	if v, err = a.DMOf(ctx, bob, id, 0); err != nil || v.Contact.In || v.Contact.Remark != "" {
		t.Fatalf("his page: %+v %v", v.Contact, err)
	}
	if c := contactOf(t, ann, bob); c.TalkedAt == nil {
		t.Fatalf("when they talked: %+v", c)
	}

	// following each other puts both on both lists; taken off, he stays off
	follow(t, ann, dan)
	if contactOf(t, ann, dan) != nil {
		t.Fatal("one she follows is no contact before he follows back")
	}
	follow(t, dan, ann)
	if c, d := contactOf(t, ann, dan), contactOf(t, dan, ann); c == nil || !c.Mutual || !c.Can || d == nil {
		t.Fatalf("two who follow each other: %+v %+v", c, d)
	}
	contact(t, ann, dan, contactAs("老丹"))
	if c := contact(t, ann, dan, contactOn(false)); c.In || c.Remark != "" || !c.Mutual {
		t.Fatalf("taken off: %+v", c)
	}
	unfollow(t, dan, ann)
	follow(t, dan, ann)
	if contactOf(t, ann, dan) != nil || contactOf(t, dan, ann) == nil {
		t.Fatal("he came back on her list by himself, or she is off his")
	}
	contact(t, ann, dan, contactOn(true))
	if c := contactOf(t, ann, dan); c == nil || c.Remark != "" {
		t.Fatalf("put back: %+v", c)
	}

	// blocked, one is off the blocker's list; on the other's he cannot be
	// written to, and it does not say why
	contact(t, bob, ann, contactOn(true))
	noErr(t, a.Block(ctx, bob, handleOf(t, ann), true))
	if contactOf(t, bob, ann) != nil {
		t.Fatal("blocked, and on the list")
	}
	if c := contactOf(t, ann, bob); c == nil || c.Can || c.Why != "off" || c.Bio != "" {
		t.Fatalf("one who blocked her: %+v", c)
	}
	_, err = a.SetContact(ctx, bob, handleOf(t, ann), contactOn(true))
	wantCode(t, err, "PERSON_NOT_FOUND")
	noErr(t, a.Block(ctx, bob, handleOf(t, ann), false))

	// contacts only: who is on his list may begin, and nobody else
	who := "contacts"
	_, err = a.SavePrivacy(ctx, dan, app.Privacy{Visibility: "all", DMWho: &who})
	noErr(t, err)
	comeIn(t, gid, ann, dan, cat)
	_, err = a.StartDM(ctx, cat, handleOf(t, dan))
	wantCode(t, err, "DM_OFF")
	contact(t, cat, dan, contactOn(true))
	if c := contactOf(t, cat, dan); c.Can || c.Why != "off" {
		t.Fatalf("to be on her list opens nothing: %+v", c)
	}
	contact(t, dan, cat, contactOn(true))
	if c := contactOf(t, cat, dan); !c.Can {
		t.Fatalf("on his list now: %+v", c)
	}
	dmStart(t, cat, dan)
	bad := "friends"
	_, err = a.SavePrivacy(ctx, dan, app.Privacy{Visibility: "all", DMWho: &bad})
	wantCode(t, err, "VALIDATION")

	// oneself, nobody, a closed account
	_, err = a.SetContact(ctx, ann, handleOf(t, ann), contactOn(true))
	wantCode(t, err, "VALIDATION")
	_, err = a.SetContact(ctx, ann, "nosuchperson", contactOn(true))
	wantCode(t, err, "PERSON_NOT_FOUND")
	_, err = a.DB.Exec(ctx, `UPDATE customers SET closed_at = now() WHERE id=$1`, cat)
	noErr(t, err)
	if list, err := a.Contacts(ctx, ann); err != nil || len(list) != 2 {
		t.Fatalf("a closed account is on the list: %d %v", len(list), err)
	}
	_, err = a.DB.Exec(ctx, `UPDATE customers SET closed_at = NULL WHERE id=$1`, cat)
	noErr(t, err)
}

// The list of groups: every one she is in, whatever became of it in the inbox.
func TestGroupList(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	ann, bob := old(t), old(t)
	mine, his, left, shut := ownGroup(t, ann), ownGroup(t, bob), ownGroup(t, bob), ownGroup(t, bob)
	comeIn(t, his, bob, ann)
	comeIn(t, left, bob, ann)
	comeIn(t, shut, bob, ann)
	noErr(t, a.LeaveGroup(ctx, ann, left))
	noErr(t, a.DissolveOwnGroup(ctx, bob, shut))
	yes := true
	noErr(t, a.SetInboxPref(ctx, ann, app.InboxGroup, his, app.InboxPrefIn{Archive: &yes}))
	list, err := a.GroupList(ctx, ann)
	noErr(t, err)
	got := map[int64]app.GroupListed{}
	for _, g := range list {
		got[g.ID] = g
	}
	if len(list) != 2 || got[mine].Role != "owner" || got[his].Role != "" || !got[his].Archived || got[mine].Archived || got[his].Members != 2 {
		t.Fatalf("her groups: %+v", list)
	}
}

// What a stranger writes waits apart: in no number, with no reminder, the
// writer told nothing, until it is taken.
func TestStrangers(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	ann, bob := old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob)
	waiting := func(who int64) *app.InboxStrangers {
		t.Helper()
		in, err := a.CustomerInbox(ctx, who, nil)
		noErr(t, err)
		return in.Strangers
	}
	_, err := a.DB.Exec(ctx, `INSERT INTO customer_devices (customer_id, token, lang) VALUES ($1, $2, 'zh')`, bob, uniq("push-token"))
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	web := &fakePush{}
	a.Push = map[string]app.PushSender{"web": web}
	defer func() { a.Push = nil }()
	alert := func(id int64) int {
		t.Helper()
		_, err := a.DB.Exec(ctx, `UPDATE jobs SET run_at=now() WHERE kind='deal_alert' AND status='pending' AND (payload->>'thread_id')::bigint=$1`, id)
		noErr(t, err)
		noErr(t, a.RunJobs(ctx))
		return len(slices.DeleteFunc(web.take(), func(m app.PushMessage) bool { return m.Tag != "deal-"+itoa(id) }))
	}

	id := dmStart(t, ann, bob)
	if waiting(bob) != nil {
		t.Fatal("nothing was said yet")
	}
	noErr(t, dmSay(ann, id, "你好，我是群里的小安"))
	noErr(t, dmSay(ann, id, "看这个 https://example.com/menu"))
	if dmRowOf(t, bob, id) != nil {
		t.Fatal("a stranger's chat is among the chats")
	}
	s := waiting(bob)
	if s == nil || s.N != 1 || s.New != 1 || len(s.Names) != 1 || s.At.IsZero() {
		t.Fatalf("the line of the strangers: %+v", s)
	}
	if u, err := a.CustomerUnread(ctx, bob, nil); err != nil || u.DMs != 0 || u.Total != 0 {
		t.Fatalf("a stranger counts: %+v %v", u, err)
	}
	if n := alert(id); n != 0 {
		t.Fatalf("a stranger's message is pushed: %d", n)
	}
	if waiting(ann) != nil || dmRowOf(t, ann, id) == nil {
		t.Fatal("the writer has the chat among hers")
	}
	list, err := a.Strangers(ctx, bob)
	noErr(t, err)
	if len(list) != 1 || list[0].ID != id || list[0].Group == "" || list[0].New || list[0].Unread != 2 {
		t.Fatalf("the list: %+v", list)
	}

	// he looks: who it is; she learns nothing of it
	v, err := a.DMOf(ctx, bob, id, 0)
	noErr(t, err)
	if v.Stranger == nil || len(v.Stranger.Groups) != 1 || v.Stranger.Joined == "" || v.Stranger.Posts == nil || v.Stranger.New || v.TextOnly {
		t.Fatalf("what he sees of her: %+v", v.Stranger)
	}
	last := v.Messages[len(v.Messages)-1].ID
	_, err = a.ReadDeal(ctx, app.DealParty{CustomerID: bob}, id, 0)
	noErr(t, err)
	noErr(t, a.Here(ctx, []string{app.CustomerSeat(bob)}, false))
	heard := hintsHeard(t)
	heard()
	noErr(t, a.CustomerTyping(ctx, bob, app.InboxDM, id))
	for _, ev := range heard() {
		if ev.CustomerID == ann && ev.Typing != nil {
			t.Fatal("she sees him typing")
		}
	}
	v, err = a.DMOf(ctx, ann, id, 0)
	noErr(t, err)
	if !v.TextOnly || v.ReadID != 0 || v.Presence != nil || v.Stranger != nil {
		t.Fatalf("her page while he has not taken it: %+v", v)
	}
	if r, err := a.DealReceipt(ctx, app.DealParty{CustomerID: ann}, id, last); err != nil || r.Read {
		t.Fatalf("she sees it was read: %+v %v", r, err)
	}
	// words only
	ph := upload(t, ann, marketPic(t))
	_, err = a.SendDMPhoto(ctx, ann, id, app.DealPhotoIn{Photo: ph})
	wantCode(t, err, "DM_TEXT_ONLY")

	// not hers to take
	wantCode(t, a.TakeDM(ctx, ann, id), "DEAL_NOT_FOUND")
	wantCode(t, a.LeaveDM(ctx, ann, id), "DEAL_NOT_FOUND")
	noErr(t, a.TakeDM(ctx, bob, id))
	if waiting(bob) != nil || dmRowOf(t, bob, id) == nil {
		t.Fatal("taken, it is among the chats")
	}
	v, err = a.DMOf(ctx, ann, id, 0)
	noErr(t, err)
	if v.TextOnly || v.ReadID != last {
		t.Fatalf("her page once he took it: %+v", v)
	}
	if c := contactOf(t, bob, ann); c != nil {
		t.Fatal("taking a chat makes no contact")
	}
	_, err = a.SendDMPhoto(ctx, ann, id, app.DealPhotoIn{Photo: ph})
	noErr(t, err)
	if n := alert(id); n != 1 {
		t.Fatalf("told of a chat he took: %d", n)
	}
	inboxShaken(t, bob, app.InboxDM)
}

// The other ways out of 陌生消息: an answer, a contact, following each other,
// letting it be, a block, a month.
func TestStrangersLeave(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	bob := old(t)
	gid := ownGroup(t, bob)
	from := func() (int64, int64) {
		t.Helper()
		x := old(t)
		comeIn(t, gid, bob, x)
		id := dmStart(t, x, bob)
		noErr(t, dmSay(x, id, "你好"))
		return x, id
	}
	listed := func(id int64) bool {
		t.Helper()
		list, err := a.Strangers(ctx, bob)
		noErr(t, err)
		return slices.ContainsFunc(list, func(r *app.StrangerRow) bool { return r.ID == id })
	}
	chats := func(id int64) bool { t.Helper(); return dmRowOf(t, bob, id) != nil }

	_, one := from()
	noErr(t, dmSay(bob, one, "你好"))
	if listed(one) || !chats(one) {
		t.Fatal("answered, it is a chat")
	}
	x, two := from()
	contact(t, bob, x, contactOn(true))
	if listed(two) || !chats(two) {
		t.Fatal("a contact's is a chat")
	}
	contact(t, bob, x, contactOn(false))
	if listed(two) || !chats(two) {
		t.Fatal("off the contacts again, it stays a chat")
	}
	x, three := from()
	follow(t, bob, x)
	if !listed(three) {
		t.Fatal("following her alone changes nothing")
	}
	follow(t, x, bob)
	if listed(three) || !chats(three) {
		t.Fatal("following each other, it is a chat")
	}

	// let be: off the list; more words bring nothing back, his own do
	x, four := from()
	noErr(t, a.LeaveDM(ctx, bob, four))
	noErr(t, dmSay(x, four, "在吗"))
	if listed(four) || chats(four) {
		t.Fatal("let be, and back")
	}
	if v, err := a.DMOf(ctx, x, four, 0); err != nil || v.Wait != "" || !v.TextOnly {
		t.Fatalf("the writer's page: %+v %v", v, err)
	}
	if again := dmStart(t, bob, x); again != four || chats(four) {
		t.Fatal("opened again, it is the same chat, and not yet taken")
	}
	noErr(t, dmSay(bob, four, "刚看到"))
	if !chats(four) {
		t.Fatal("he wrote, it is a chat")
	}

	// blocked: nowhere
	x, five := from()
	noErr(t, a.Block(ctx, bob, handleOf(t, x), true))
	if listed(five) || chats(five) {
		t.Fatal("a blocked one's is listed")
	}
	noErr(t, a.Block(ctx, bob, handleOf(t, x), false))
	if !listed(five) {
		t.Fatal("no longer blocked, and not taken: a stranger's")
	}

	// he opened it first, and she wrote: not a stranger's
	y := old(t)
	comeIn(t, gid, bob, y)
	six := dmStart(t, y, bob)
	dmStart(t, bob, y)
	noErr(t, dmSay(y, six, "你找我？"))
	if listed(six) || !chats(six) {
		t.Fatal("he reached out first")
	}

	// all at once; a new account is said to be one
	z := pal(t)
	comeIn(t, gid, bob, z)
	seven := dmStart(t, z, bob)
	noErr(t, dmSay(z, seven, "你好"))
	list, err := a.Strangers(ctx, bob)
	noErr(t, err)
	if len(list) != 2 || list[0].ID != seven || !list[0].New || list[1].New {
		t.Fatalf("the list, the latest first: %+v", list)
	}
	if n, err := a.LeaveAllStrangers(ctx, bob); err != nil || n != 2 {
		t.Fatalf("all let be: %d %v", n, err)
	}
	if listed(five) || listed(seven) || chats(seven) {
		t.Fatal("still there")
	}
}

// pushTo keeps what goes to one device.
type pushTo struct {
	fakePush
	token string
}

func (p *pushTo) Send(ctx context.Context, d app.Device, m app.PushMessage) error {
	if d.Token != p.token {
		return nil
	}
	return p.fakePush.Send(ctx, d, m)
}

// The reminder: once a day at most, never at night, and a month of waiting
// is an end.
func TestStrangersTold(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	ann, bob, cat := old(t), old(t), old(t)
	gid := ownGroup(t, bob)
	comeIn(t, gid, bob, ann, cat)
	// the sweep is of everyone: whom other tests left waiting is told too, and is not looked at
	web := &pushTo{token: uniq("push-token")}
	_, err := a.DB.Exec(ctx, `INSERT INTO customer_devices (customer_id, token, lang) VALUES ($1, $2, 'zh')`, bob, web.token)
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	a.Push = map[string]app.PushSender{"web": web}
	defer func() { a.Push = nil }()
	sweep := func(at time.Time) []app.PushMessage {
		t.Helper()
		_, err := a.StrangerSweepAt(ctx, at)
		noErr(t, err)
		return slices.DeleteFunc(web.take(), func(m app.PushMessage) bool { return m.Tag != "dm-strangers" })
	}
	loc, err := a.CustomerZone(ctx, bob)
	noErr(t, err)
	d := time.Now().In(loc)
	day := func(add, hour int) time.Time { return time.Date(d.Year(), d.Month(), d.Day()+add, hour, 0, 0, 0, loc) }
	if got := sweep(day(1, 12)); len(got) != 0 {
		t.Fatalf("told of nobody: %+v", got)
	}
	idA, idC := dmStart(t, ann, bob), dmStart(t, cat, bob)
	noErr(t, dmSay(ann, idA, "你好"))
	noErr(t, dmSay(cat, idC, "你好"))
	if got := sweep(day(1, 23)); len(got) != 0 {
		t.Fatalf("told at night: %+v", got)
	}
	if got := sweep(day(1, 12)); len(got) != 1 || got[0].Title != "有 2 个人想和你聊" || got[0].URL != "/messages?view=strangers" {
		t.Fatalf("told in the day: %+v", got)
	}
	if got := sweep(day(1, 13)); len(got) != 0 {
		t.Fatalf("told twice: %+v", got)
	}
	// nothing new since: not the next day either
	if got := sweep(day(2, 13)); len(got) != 0 {
		t.Fatalf("told of the same again: %+v", got)
	}
	// switched off
	_, err = a.DB.Exec(ctx, `UPDATE community_profiles SET strangers_told_at = NULL WHERE customer_id=$1`, bob)
	noErr(t, err)
	no := false
	p, err := a.SavePrivacy(ctx, bob, app.Privacy{Visibility: "all", StrangersTell: &no})
	noErr(t, err)
	if *p.StrangersTell || *p.DMWho != "mates" {
		t.Fatalf("the settings: %+v", p)
	}
	if got := sweep(day(1, 12)); len(got) != 0 {
		t.Fatalf("told when switched off: %+v", got)
	}
	// a month on, they are let be
	_, err = a.DB.Exec(ctx, `UPDATE deal_threads SET last_at = now() - interval '31 days' WHERE id=$1`, idA)
	noErr(t, err)
	sweep(time.Now())
	list, err := a.Strangers(ctx, bob)
	noErr(t, err)
	if len(list) != 1 || list[0].ID != idC {
		t.Fatalf("after a month: %+v", list)
	}
}
