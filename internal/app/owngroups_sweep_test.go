package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Groups customers make themselves, what happens to them by themselves
// (docs/USER_GROUP_DESIGN.md §14.5, ZQ16, ZQ28) and the record their keepers
// read (§8).

func ownStatus(t *testing.T, gid int64) (status, how string, owner int64) {
	t.Helper()
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT status, dissolved_how, coalesce(owner_id, 0) FROM chat_groups WHERE id=$1`, gid).Scan(&status, &how, &owner))
	return
}

// sweepOwn runs the sweep until it closes nothing more (a run closes a
// batch), and gives how many groups it closed.
func sweepOwn(t *testing.T) int {
	t.Helper()
	total := 0
	for i := 0; i < 200; i++ {
		n, err := testApp.OwnGroupSweep(context.Background())
		noErr(t, err)
		if n == 0 {
			break
		}
		total += n
	}
	return total
}

// ago moves everything a group did back by days: when it was made, what was
// said in it, its record.
func ago(t *testing.T, gid int64, days int) {
	t.Helper()
	ctx := context.Background()
	for _, q := range []string{
		`UPDATE chat_groups SET created_at = created_at - make_interval(days => $2), last_at = last_at - make_interval(days => $2) WHERE id=$1`,
		`UPDATE chat_group_messages SET created_at = created_at - make_interval(days => $2) WHERE group_id=$1`,
		`UPDATE chat_group_log SET at = at - make_interval(days => $2) WHERE group_id=$1`,
	} {
		_, err := testApp.DB.Exec(ctx, q, gid, days)
		noErr(t, err)
	}
}

// A group left to its owner alone in which nothing happened for 30 days
// closes by itself, and its owner is told (ZQ16). One with two people, one
// that was spoken in, one where somebody left lately: none of them.
func TestOwnGroupIdleCloses(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	ann, bob, cat := old(t), old(t), old(t)

	alone := ownGroup(t, ann)
	ago(t, alone, 31)
	// 29 days: not yet
	young := ownGroup(t, ann)
	ago(t, young, 29)
	// two people, silent for long
	pair := ownGroup(t, bob)
	comeIn(t, pair, bob, cat)
	ago(t, pair, 40)
	// alone, but spoke last week
	talks := ownGroup(t, bob)
	ago(t, talks, 40)
	_, err := say(bob, talks, "记一下：周五聚餐")
	noErr(t, err)
	// alone since yesterday: the other one left, which the record says
	left := ownGroup(t, cat)
	comeIn(t, left, cat, ann)
	ago(t, left, 40)
	noErr(t, a.LeaveGroup(ctx, ann, left))

	if n := sweepOwn(t); n < 1 {
		t.Fatalf("closed %d groups", n)
	}
	if st, how, _ := ownStatus(t, alone); st != "dissolved" || how != "auto" {
		t.Fatalf("the silent group of one: %s %s", st, how)
	}
	for name, gid := range map[string]int64{"29 days": young, "two people": pair, "spoken in": talks, "left yesterday": left} {
		if st, _, _ := ownStatus(t, gid); st != "active" {
			t.Fatalf("%s: closed", name)
		}
	}
	if keys := toldKeys(t, ann); !slices.Contains(keys, "own.idle_closed") {
		t.Fatalf("the owner was told %v", keys)
	}
	// its record says why, and the group is not counted against its owner (ZQ25)
	var why string
	noErr(t, a.DB.QueryRow(ctx, `SELECT detail->>'how' FROM chat_group_log WHERE group_id=$1 AND action='dissolve'`, alone).Scan(&why))
	if why != "idle" {
		t.Fatalf("the record says %q", why)
	}
	q, err := a.OwnGroupQuota(ctx, ann, "")
	noErr(t, err)
	if q.Why != "" {
		t.Fatalf("the owner may make no group: %+v", q)
	}
	// again: nothing more to close of these
	sweepOwn(t)
	if st, _, _ := ownStatus(t, left); st != "active" {
		t.Fatal("closed on the second run")
	}
	// the one somebody left closes once that too is 30 days old
	ago(t, left, 31)
	sweepOwn(t)
	if st, how, _ := ownStatus(t, left); st != "dissolved" || how != "auto" {
		t.Fatalf("a month after the other left: %s %s", st, how)
	}
}

// A country closed to own groups (ZQ28): its groups are read, not written,
// and say until when; 30 days on they close and everyone in them is told.
// Opened again before that, they go on as before.
func TestOwnGroupCountryCloses(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	admin := adminActor(t)
	ann, bob := old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob)
	var cc string
	noErr(t, a.DB.QueryRow(ctx, `SELECT country_code FROM chat_groups WHERE id=$1`, gid).Scan(&cc))
	t.Cleanup(func() { _ = a.SetOwnGroupCountry(context.Background(), admin, cc, "open") })

	noErr(t, a.SetOwnGroupCountry(ctx, admin, cc, "closed"))
	_, err := say(bob, gid, "还能说话吗")
	wantWhy(t, err, "country_closed")
	v, err := a.GroupOf(ctx, bob, gid, 0, 0, "zh")
	noErr(t, err)
	if v.Me.Why != "country_closed" || v.Me.Until == nil {
		t.Fatalf("a member of a closed country's group: %+v", v.Me)
	}
	if d := time.Until(*v.Me.Until); d < 29*24*time.Hour || d > 30*24*time.Hour+time.Minute {
		t.Fatalf("it closes in %v", d)
	}
	// saying "closed" again does not start the 30 days again
	_, err = a.DB.Exec(ctx, `UPDATE group_countries SET own_closed_at = now() - interval '10 days' WHERE country_code=$1`, cc)
	noErr(t, err)
	noErr(t, a.SetOwnGroupCountry(ctx, admin, cc, "closed"))
	var days int
	noErr(t, a.DB.QueryRow(ctx, `SELECT extract(day FROM now() - own_closed_at)::int FROM group_countries WHERE country_code=$1`, cc).Scan(&days))
	if days != 10 {
		t.Fatalf("closed %d days ago", days)
	}
	sweepOwn(t)
	if st, _, _ := ownStatus(t, gid); st != "active" {
		t.Fatal("closed before its 30 days")
	}
	// opened and closed again: the days start again
	noErr(t, a.SetOwnGroupCountry(ctx, admin, cc, "join_only"))
	_, err = say(bob, gid, "又能说了")
	noErr(t, err)
	noErr(t, a.SetOwnGroupCountry(ctx, admin, cc, "closed"))
	noErr(t, a.DB.QueryRow(ctx, `SELECT extract(day FROM now() - own_closed_at)::int FROM group_countries WHERE country_code=$1`, cc).Scan(&days))
	if days != 0 {
		t.Fatalf("closed anew %d days ago", days)
	}
	// 31 days on
	_, err = a.DB.Exec(ctx, `UPDATE group_countries SET own_closed_at = now() - interval '31 days' WHERE country_code=$1`, cc)
	noErr(t, err)
	n := sweepOwn(t)
	if st, how, _ := ownStatus(t, gid); n < 1 || st != "dissolved" || how != "auto" {
		t.Fatalf("31 days after the country closed: %d closed, the group %s %s", n, st, how)
	}
	for name, c := range map[string]int64{"the owner": ann, "a member": bob} {
		if keys := toldKeys(t, c); !slices.Contains(keys, "own.country_closed") {
			t.Fatalf("%s was told %v", name, keys)
		}
	}
	// not counted against its owner
	var counted int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_groups WHERE owner_id=$1 AND dissolved_how='platform'`, ann).Scan(&counted))
	if counted != 0 {
		t.Fatal("a country's closing counted against the owner")
	}
}

// An owner the platform mutes for good (ZQ16): their groups go to the admin
// who came first, or else the member who came first, who is told; they stay
// in, a member. A mute for days changes nothing.
func TestOwnGroupOwnerMutedForGood(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	admin := adminActor(t)
	ann, bob, cat, dan := old(t), old(t), old(t), old(t)
	withAdmin := ownGroup(t, ann)
	comeIn(t, withAdmin, ann, bob, cat)
	noErr(t, a.SetOwnRole(ctx, ann, withAdmin, handleOf(t, cat), "admin"))
	plain := ownGroup(t, ann)
	comeIn(t, plain, ann, dan, bob)
	alone := ownGroup(t, ann)

	noErr(t, a.MuteCustomer(ctx, admin, ann, app.MuteIn{Days: 7, Rule: 3, Note: "广告"}))
	if _, _, owner := ownStatus(t, withAdmin); owner != ann {
		t.Fatal("a mute for days took the group away")
	}
	noErr(t, a.MuteCustomer(ctx, admin, ann, app.MuteIn{Days: -1, Rule: 3, Note: "多次广告"}))
	if _, _, owner := ownStatus(t, withAdmin); owner != cat {
		t.Fatalf("the group with an admin went to %d, want the admin %d", owner, cat)
	}
	if _, _, owner := ownStatus(t, plain); owner != dan {
		t.Fatalf("the group without admins went to %d, want the first member %d", owner, dan)
	}
	if st, _, owner := ownStatus(t, alone); st != "active" || owner != ann {
		t.Fatalf("the group they are alone in: %s, owner %d", st, owner)
	}
	// they are still in, a member; the new owner is the owner and was told
	var role string
	noErr(t, a.DB.QueryRow(ctx, `SELECT role FROM chat_group_members WHERE group_id=$1 AND customer_id=$2 AND left_at IS NULL`, withAdmin, ann).Scan(&role))
	if role != "member" {
		t.Fatalf("the muted owner is now %q", role)
	}
	noErr(t, a.DB.QueryRow(ctx, `SELECT role FROM chat_group_members WHERE group_id=$1 AND customer_id=$2 AND left_at IS NULL`, withAdmin, cat).Scan(&role))
	if role != "owner" {
		t.Fatalf("the new owner is %q", role)
	}
	for name, c := range map[string]int64{"the admin": cat, "the first member": dan} {
		if keys := toldKeys(t, c); !slices.Contains(keys, "own.owner_now") {
			t.Fatalf("%s was told %v", name, keys)
		}
	}
	// the group says so in a grey line, and its record keeps it in the platform's name
	v, err := a.GroupOf(ctx, bob, withAdmin, 0, 0, "zh")
	noErr(t, err)
	if lines := sysOf(v); len(lines) == 0 || !strings.HasPrefix(lines[len(lines)-1], "owner:") {
		t.Fatalf("the group's grey lines: %v", lines)
	}
	log, err := a.OwnGroupLogOf(ctx, cat, withAdmin)
	noErr(t, err)
	if len(log) == 0 || log[0].Action != "transfer" || !log[0].Platform || log[0].By != "" || log[0].Detail["why"] != "owner_muted" {
		t.Fatalf("the record's newest line: %+v", log)
	}
}

// The record (§8): the owner and admins read the last 30 days, a member does
// not; it names people and what changed, never an id or the words of a
// setting.
func TestOwnGroupLog(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	ann, bob, cat, out := old(t), old(t), old(t), old(t)
	gid := ownGroup(t, ann)
	comeIn(t, gid, ann, bob, cat)
	noErr(t, a.SetOwnRole(ctx, ann, gid, handleOf(t, bob), "admin"))
	notice := "周五聚餐，地址私下说"
	ownPatch(t, ann, gid, app.OwnGroupPatch{Notice: &notice})
	noErr(t, a.MuteOwnMember(ctx, bob, gid, handleOf(t, cat), 60))
	_, err := say(bob, gid, "这条留着")
	noErr(t, err)
	noErr(t, a.MuteOwnMember(ctx, bob, gid, handleOf(t, cat), 0))
	bad, err := say(cat, gid, "加我领红包")
	noErr(t, err)
	noErr(t, a.DeleteOwnMsg(ctx, bob, gid, bad.Seq))
	noErr(t, a.LeaveGroup(ctx, cat, gid))

	// who reads it
	_, err = a.OwnGroupLogOf(ctx, out, gid)
	wantCode(t, err, "NOT_MEMBER")
	_, err = a.OwnGroupLogOf(ctx, cat, gid)
	wantCode(t, err, "NOT_MEMBER")
	noErr(t, a.SetOwnRole(ctx, ann, gid, handleOf(t, bob), "member"))
	_, err = a.OwnGroupLogOf(ctx, bob, gid)
	wantCode(t, err, "ADMIN_ONLY")
	noErr(t, a.SetOwnRole(ctx, ann, gid, handleOf(t, bob), "admin"))

	log, err := a.OwnGroupLogOf(ctx, bob, gid)
	noErr(t, err)
	var actions []string
	for _, l := range log {
		actions = append(actions, l.Action)
	}
	// the newest first
	want := []string{"promote", "demote", "leave", "delete", "unmute", "mute", "edit", "promote", "join", "join", "own_create"}
	if !slices.Equal(actions, want) {
		t.Fatalf("the record: %v\nwant %v", actions, want)
	}
	byAction := map[string]app.GroupLogLine{}
	for _, l := range log {
		if _, ok := byAction[l.Action]; !ok {
			byAction[l.Action] = l
		}
	}
	if l := byAction["leave"]; l.Customer == "" || l.By != "" {
		t.Fatalf("who left: %+v", l)
	}
	if l := byAction["delete"]; l.Customer == "" || l.By == "" || l.Detail["kind"] != "text" || l.Detail["seq"] != nil {
		t.Fatalf("the deleted message: %+v", l)
	}
	if l := byAction["mute"]; l.Detail["minutes"] != float64(60) {
		t.Fatalf("the mute: %+v", l)
	}
	// which setting, not its words
	l := byAction["edit"]
	if got := toJSON(t, l.Detail); got != `{"fields":["notice"]}` {
		t.Fatalf("the edit: %s", got)
	}
	if got := toJSON(t, log); got == "" || strings.Contains(got, notice) || strings.Contains(got, `"link":`) || strings.Contains(got, `"seq"`) {
		t.Fatalf("the record carries what it should not: %s", got)
	}

	// 30 days back and no further
	_, err = a.DB.Exec(ctx, `UPDATE chat_group_log SET at = now() - interval '31 days' WHERE group_id=$1 AND action IN ('own_create', 'join')`, gid)
	noErr(t, err)
	log, err = a.OwnGroupLogOf(ctx, ann, gid)
	noErr(t, err)
	for _, l := range log {
		if l.Action == "own_create" || l.Action == "join" {
			t.Fatalf("a line older than 30 days: %+v", l)
		}
	}
	if len(log) != len(want)-3 {
		t.Fatalf("%d lines within 30 days, want %d", len(log), len(want)-3)
	}
	// a store's group has no such record for customers
	s := newStore(t, false)
	fan, _, _ := newGroup(t, s, userByLogin(t, s.ownerName), app.GroupIn{})
	_, err = a.OwnGroupLogOf(ctx, ann, fan)
	wantCode(t, err, "NOT_FOUND")
}

// What was said in an own group goes 30 days after it closed (§7.6), but
// for what was reported; a live group and a store's group keep theirs.
func TestOwnGroupGoneMessages(t *testing.T) {
	ctx, a := context.Background(), need(t)
	communityRules(t, nil)
	ownRules(t, nil)
	ann, bob := old(t), old(t)
	count := func(gid int64) (n int) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM chat_group_messages WHERE group_id=$1 AND kind <> 'sys'`, gid).Scan(&n))
		return
	}
	closed := ownGroup(t, ann)
	comeIn(t, closed, ann, bob)
	_, err := say(ann, closed, "明天见")
	noErr(t, err)
	bad, err := say(bob, closed, "加我领钱")
	noErr(t, err)
	noErr(t, a.ReportInGroup(ctx, ann, closed, app.GroupReportIn{Seq: bad.Seq, Reason: "scam"}))
	noErr(t, a.DissolveOwnGroup(ctx, ann, closed))
	lately := ownGroup(t, ann)
	_, err = say(ann, lately, "才解散")
	noErr(t, err)
	noErr(t, a.DissolveOwnGroup(ctx, ann, lately))
	live := ownGroup(t, bob)
	_, err = say(bob, live, "还在")
	noErr(t, err)

	_, err = a.DB.Exec(ctx, `UPDATE chat_groups SET dissolved_at = now() - interval '31 days' WHERE id=$1`, closed)
	noErr(t, err)
	noErr(t, a.Cleanup(ctx))
	// the reported one is kept until the platform has dealt with it
	if n := count(closed); n != 1 {
		t.Fatalf("a group closed 31 days ago keeps %d messages, want the reported one", n)
	}
	var kept int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT seq FROM chat_group_messages WHERE group_id=$1 AND kind <> 'sys'`, closed).Scan(&kept))
	if kept != bad.Seq {
		t.Fatalf("kept message %d, want the reported %d", kept, bad.Seq)
	}
	var last string
	noErr(t, a.DB.QueryRow(ctx, `SELECT last_text FROM chat_groups WHERE id=$1`, closed).Scan(&last))
	if last != "" {
		t.Fatalf("the list still shows %q", last)
	}
	if n := count(lately); n != 1 {
		t.Fatalf("a group closed today keeps %d messages", n)
	}
	if n := count(live); n != 1 {
		t.Fatalf("a live group keeps %d messages", n)
	}
}
