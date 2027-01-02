package app_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// named gives a customer a name the notices can be read by.
func named(t *testing.T, id int64, name string) string {
	t.Helper()
	name = word(name)
	_, err := testApp.DB.Exec(context.Background(), `UPDATE customers SET nickname=$2 WHERE id=$1`, id, name)
	noErr(t, err)
	return name
}

type followNote struct {
	key, title, link string
	args             map[string]string
	read             bool
}

// followNotes are the notices of following a customer has, the newest first.
func followNotes(t *testing.T, id int64) []followNote {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), `SELECT msg_key, title, link, msg_args, read_at IS NOT NULL FROM customer_messages
		WHERE customer_id=$1 AND msg_key LIKE 'fo.%' ORDER BY id DESC`, id)
	noErr(t, err)
	defer rows.Close()
	var out []followNote
	for rows.Next() {
		var n followNote
		noErr(t, rows.Scan(&n.key, &n.title, &n.link, &n.args, &n.read))
		out = append(out, n)
	}
	noErr(t, rows.Err())
	return out
}

// New followers are told of in one notice, which takes the next ones in
// while it is not read (GS60); following the same account again is not told
// of twice (GS10); one who switched the notices off is told nothing; two who
// follow each other are each told once (GS64); the first follow one ever
// made is marked (GS46); new followers are pushed only where that was
// switched on, and once a day.
func TestFollowNotices(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	communityRules(t, nil)
	s := newStore(t, false)
	ann, bob, cat, dan, eve := eater(t, s), eater(t, s), eater(t, s), eater(t, s), eater(t, s)
	named(t, ann, "安")
	bobName, catName, danName := named(t, bob, "波"), named(t, cat, "猫"), named(t, dan, "丹")
	sweep := func() int {
		t.Helper()
		n, err := a.FollowSweepAt(ctx, time.Now())
		noErr(t, err)
		return n
	}
	sweep() // what earlier tests left

	if st := follow(t, bob, ann); !st.First {
		t.Fatalf("bob's first follow is not marked: %+v", st)
	}
	time.Sleep(5 * time.Millisecond)
	follow(t, cat, ann)
	if got := followNotes(t, ann); len(got) != 0 {
		t.Fatalf("told before the sweep: %+v", got)
	}
	sweep()
	got := followNotes(t, ann)
	if len(got) != 1 || got[0].key != "fo.fan2" || got[0].args["a"] != catName || got[0].args["b"] != bobName ||
		got[0].title != catName+"、"+bobName+" 关注了你" || got[0].link != "/plaza/following/list?tab=fans" {
		t.Fatalf("two new followers: %+v", got)
	}
	// a third while it is not read: the same notice, three now
	follow(t, dan, ann)
	sweep()
	got = followNotes(t, ann)
	if len(got) != 1 || got[0].key != "fo.fans" || got[0].args["a"] != danName || got[0].args["b"] != catName ||
		got[0].args["n"] != "3" || got[0].args["m"] != "1" || !strings.Contains(got[0].title, "等 3 人关注了你") {
		t.Fatalf("a third follower joins the notice: %+v", got)
	}
	if sweep() != 0 || len(followNotes(t, ann)) != 1 {
		t.Fatalf("a sweep with nothing new wrote something: %+v", followNotes(t, ann))
	}
	// read; bob lets go and follows again: not news (GS10)
	_, err := a.DB.Exec(ctx, `UPDATE customer_messages SET read_at = now() WHERE customer_id=$1`, ann)
	noErr(t, err)
	unfollow(t, bob, ann)
	if st := follow(t, bob, ann); st.First {
		t.Fatalf("bob's second follow is marked the first: %+v", st)
	}
	sweep()
	if got = followNotes(t, ann); len(got) != 1 {
		t.Fatalf("following again was told of: %+v", got)
	}
	// after one that was read, a new notice of its own
	follow(t, eve, ann)
	sweep()
	if got = followNotes(t, ann); len(got) != 2 || got[0].key != "fo.fan1" || got[0].args["n"] != "1" {
		t.Fatalf("a follower after the notice was read: %+v", got)
	}

	// who switched "新粉丝通知" off is told nothing, nor of them later
	fay, gus := eater(t, s), eater(t, s)
	_, err = a.DB.Exec(ctx, `UPDATE community_profiles SET fans_notify = false WHERE customer_id=$1`, fay)
	noErr(t, err)
	follow(t, gus, fay)
	sweep()
	_, err = a.DB.Exec(ctx, `UPDATE community_profiles SET fans_notify = true WHERE customer_id=$1`, fay)
	noErr(t, err)
	sweep()
	if got = followNotes(t, fay); len(got) != 0 {
		t.Fatalf("told with the notices off: %+v", got)
	}

	// two who follow each other: each told once, at once, and the follow that
	// made it so is not a new follower besides
	annName := named(t, ann, "安")
	st := follow(t, ann, bob)
	if !st.FollowsMe || !st.First {
		t.Fatalf("ann follows bob back: %+v", st)
	}
	gotA, gotB := followNotes(t, ann), followNotes(t, bob)
	if len(gotA) != 3 || gotA[0].key != "fo.mutual" || gotA[0].args["name"] != bobName || gotA[0].link != "/u/"+handleOf(t, bob) {
		t.Fatalf("ann told of the two following each other: %+v", gotA)
	}
	if len(gotB) != 1 || gotB[0].key != "fo.mutual" || gotB[0].args["name"] != annName || gotB[0].link != "/u/"+handleOf(t, ann) {
		t.Fatalf("bob told of the two following each other: %+v", gotB)
	}
	sweep()
	if gotB = followNotes(t, bob); len(gotB) != 1 {
		t.Fatalf("the follow back told of again as a new follower: %+v", gotB)
	}
	unfollow(t, ann, bob)
	follow(t, ann, bob)
	sweep()
	if a, b := followNotes(t, ann), followNotes(t, bob); len(a) != 3 || len(b) != 1 {
		t.Fatalf("mutual a second time told of again: %d, %d", len(a), len(b))
	}

	// pushed only where switched on, and once a day
	_, err = a.DB.Exec(ctx, `INSERT INTO customer_devices (customer_id, token, lang) VALUES ($1, $2, 'zh')`, ann, uniq("push-token"))
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	web := &fakePush{}
	a.Push = map[string]app.PushSender{"web": web}
	defer func() { a.Push = nil }()
	fans := func() []app.PushMessage {
		return slices.DeleteFunc(web.take(), func(m app.PushMessage) bool { return m.Tag != "follow-fans" })
	}
	follow(t, fay, ann)
	sweep()
	if got := fans(); len(got) != 0 {
		t.Fatalf("new followers pushed without being asked to: %+v", got)
	}
	set, err := a.MessageSettings(ctx, ann)
	noErr(t, err)
	if set.FansPush || !set.StarPush {
		t.Fatalf("the two switches as they start: %+v", set)
	}
	noErr(t, a.SetFollowPush(ctx, ann, "fans", true))
	if err := a.SetFollowPush(ctx, ann, "other", true); err == nil {
		t.Fatal("a switch that is not there was set")
	}
	gusName := named(t, gus, "古")
	follow(t, gus, ann)
	sweep()
	if got := fans(); len(got) != 1 || !strings.Contains(got[0].Title, gusName) || got[0].URL != "/plaza/following/list?tab=fans" {
		t.Fatalf("a new follower pushed: %+v", got)
	}
	hal := eater(t, s)
	follow(t, hal, ann)
	sweep()
	if got := fans(); len(got) != 0 {
		t.Fatalf("pushed twice in a day: %+v", got)
	}
	if got = followNotes(t, ann); got[0].key != "fo.fans" || got[0].read {
		t.Fatalf("the notice all the same: %+v", got[0])
	}

	// an account that closes takes what was kept of it along
	noErr(t, a.CloseAccount(ctx, bob, "注销"))
	var left int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM follow_mutuals WHERE low_id=$1 OR high_id=$1`, bob).Scan(&left))
	if left != 0 {
		t.Fatalf("a closed account's pairs are kept: %d", left)
	}
}

// A new post of an account marked "特别关注" is pushed (GS62): of a person and
// of a store; one an account a day; as many a day as the rules say; not at
// night on the reader's clock, and what was written at night in the morning;
// not what was written before the mark, not for one who switched it off, not
// of a page that is its owner's alone.
func TestFollowStarPush(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	communityRules(t, func(r *app.CommunityRules) {
		r.PostGapMinutes, r.NewHeld, r.New.Posts, r.Normal.Posts, r.BrandPostsDay = 0, 0, 100, 100, 100
	})
	followRules(t, `{}`)
	p := newPlace(t)
	s := newStore(t, false)
	p.in(t, s, 0)
	for range 2 {
		p.in(t, newStore(t, false), 0.01)
	}
	p.mode(t, "open", "")
	ann, bob, cat := eater(t, s), eater(t, s), eater(t, s)
	bobName := named(t, bob, "波")
	loc, err := a.CustomerZoneOf(ctx, ann)
	noErr(t, err)
	// noon on ann's clock, of tomorrow: nothing of today's is near it
	n := time.Now().In(loc).AddDate(0, 0, 1)
	noon := time.Date(n.Year(), n.Month(), n.Day(), 12, 0, 0, 0, loc)

	_, err = a.DB.Exec(ctx, `INSERT INTO customer_devices (customer_id, token, lang) VALUES ($1, $2, 'zh')`, ann, uniq("push-token"))
	noErr(t, err)
	noErr(t, a.RunJobs(ctx))
	web := &fakePush{}
	a.Push = map[string]app.PushSender{"web": web}
	defer func() { a.Push = nil }()
	sweep := func(at time.Time) []app.PushMessage {
		t.Helper()
		_, err := a.FollowSweepAt(ctx, at)
		noErr(t, err)
		return slices.DeleteFunc(web.take(), func(m app.PushMessage) bool { return !strings.HasPrefix(m.Tag, "follow-post-") })
	}
	// written at: a post as if it went out then
	at := func(id int64, when time.Time) {
		t.Helper()
		_, err := a.DB.Exec(ctx, `UPDATE posts SET publish_at=$2 WHERE id=$1`, id, when)
		noErr(t, err)
	}
	post := func(who int64, when time.Time) int64 {
		t.Helper()
		out, err := customerPost(t, who, s, "特别关注的人写的 "+word("fp"))
		noErr(t, err)
		if out.Status != "published" {
			t.Fatalf("the post went out: %+v", out)
		}
		at(out.ID, when)
		return out.ID
	}
	// starred as if at: the mark as if made then, nothing pushed yet
	starred := func(when time.Time) {
		t.Helper()
		_, err := a.DB.Exec(ctx, `UPDATE customer_follows SET starred_at=$2, pushed_at=NULL WHERE follower_id=$1 AND starred`, ann, when)
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `UPDATE customer_favorites SET starred_at=$2, pushed_at=NULL WHERE customer_id=$1 AND starred`, ann, when)
		noErr(t, err)
	}

	follow(t, ann, bob)
	follow(t, ann, cat)
	_, err = a.FollowStore(ctx, ann, s.slug, "page", true)
	noErr(t, err)
	// followed, not marked: the red dot on "关注" alone (GS61)
	old := post(bob, noon.Add(-4*time.Hour))
	post(cat, noon.Add(-time.Hour))
	if got := sweep(noon); len(got) != 0 {
		t.Fatalf("pushed for accounts not marked: %+v", got)
	}
	noErr(t, a.StarPerson(ctx, ann, handleOf(t, bob), true))
	noErr(t, a.StarStore(ctx, ann, s.slug, true))
	starred(noon.Add(-3 * time.Hour))
	// what bob wrote before the mark is not news
	if got := sweep(noon); len(got) != 0 {
		t.Fatalf("pushed what was written before the mark (%d): %+v", old, got)
	}
	bob1 := post(bob, noon.Add(-time.Hour))
	shop1 := storePost(t, s, "店里的新动态 "+word("fp"))
	at(shop1, noon.Add(-30*time.Minute))
	got := sweep(noon)
	if len(got) != 2 {
		t.Fatalf("a person's and a store's new post: %+v", got)
	}
	slices.SortFunc(got, func(x, y app.PushMessage) int { return strings.Compare(x.URL, y.URL) })
	want := []string{"/p/" + itoa(bob1), "/p/" + itoa(shop1)}
	slices.Sort(want)
	if got[0].URL != want[0] || got[1].URL != want[1] {
		t.Fatalf("the pushes lead to the posts %v: %+v", want, got)
	}
	for _, m := range got {
		if m.URL == "/p/"+itoa(bob1) && m.Title != bobName+" 发了新动态" {
			t.Fatalf("the push of bob's post: %+v", m)
		}
	}
	// one an account a day
	post(bob, noon.Add(10*time.Minute))
	if got := sweep(noon.Add(20 * time.Minute)); len(got) != 0 {
		t.Fatalf("a second push of one account in a day: %+v", got)
	}
	// and the next day the newest of what came since
	bob3 := post(bob, noon.Add(25*time.Hour))
	if got := sweep(noon.Add(26 * time.Hour)); len(got) != 1 || got[0].URL != "/p/"+itoa(bob3) {
		t.Fatalf("the next day's push (%d): %+v", bob3, got)
	}

	// as many a day as the rules say
	followRules(t, `{"push_day": 1}`)
	starred(noon.Add(47 * time.Hour))
	post(bob, noon.Add(47*time.Hour+30*time.Minute))
	shop2 := storePost(t, s, "店里又一条 "+word("fp"))
	at(shop2, noon.Add(47*time.Hour+40*time.Minute))
	if got := sweep(noon.Add(48 * time.Hour)); len(got) != 1 || got[0].URL != "/p/"+itoa(shop2) {
		t.Fatalf("one a day by the rules, the newest (%d): %+v", shop2, got)
	}
	followRules(t, `{}`)

	// at night nothing; what was written at night goes out in the morning,
	// and what is half a day old by then does not
	day3 := noon.Add(72 * time.Hour)
	starred(day3.Add(-time.Hour))
	post(cat, day3.Add(9*time.Hour))
	noErr(t, a.StarPerson(ctx, ann, handleOf(t, cat), true))
	_, err = a.DB.Exec(ctx, `UPDATE customer_follows SET starred_at=$2 WHERE follower_id=$1 AND starred`, ann, day3.Add(-time.Hour))
	noErr(t, err)
	post(bob, day3.Add(7*time.Hour))                          // 19:00: by 08:00 it is 13 hours old
	night := post(cat, day3.Add(10*time.Hour+30*time.Minute)) // 22:30
	_, err = a.DB.Exec(ctx, `UPDATE customer_follows SET pushed_at=$2 WHERE follower_id=$1`, ann, day3.Add(-30*time.Hour))
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE customer_favorites SET pushed_at=$2 WHERE customer_id=$1`, ann, day3.Add(-30*time.Hour))
	noErr(t, err)
	if got := sweep(day3.Add(11 * time.Hour)); len(got) != 0 {
		t.Fatalf("pushed at eleven at night: %+v", got)
	}
	if got := sweep(day3.Add(19*time.Hour + 30*time.Minute)); len(got) != 0 {
		t.Fatalf("pushed at half past seven in the morning: %+v", got)
	}
	if got := sweep(day3.Add(20*time.Hour + time.Minute)); len(got) != 1 || got[0].URL != "/p/"+itoa(night) {
		t.Fatalf("the morning's push of what was written at night (%d): %+v", night, got)
	}

	// switched off: nothing; a page that is its owner's alone: nothing
	day5 := noon.Add(120 * time.Hour)
	starred(day5.Add(-time.Hour))
	post(bob, day5.Add(-30*time.Minute))
	noErr(t, a.SetFollowPush(ctx, ann, "star", false))
	if got := sweep(day5); len(got) != 0 {
		t.Fatalf("pushed with the switch off: %+v", got)
	}
	noErr(t, a.SetFollowPush(ctx, ann, "star", true))
	_, err = a.DB.Exec(ctx, `UPDATE community_profiles SET visibility = 'self' WHERE customer_id=$1`, bob)
	noErr(t, err)
	if got := sweep(day5); len(got) != 0 {
		t.Fatalf("pushed of a page that is its owner's alone: %+v", got)
	}
	_, err = a.DB.Exec(ctx, `UPDATE community_profiles SET visibility = 'all' WHERE customer_id=$1`, bob)
	noErr(t, err)
	if got := sweep(day5); len(got) != 1 {
		t.Fatalf("pushed once the page is open again: %+v", got)
	}
}

// Two who follow each other may write to each other in private, in a group
// together or not (GS13, Q13); one alone following is not enough.
func TestFollowMutualDM(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	communityRules(t, nil)
	s := newStore(t, false)
	ann, bob := eater(t, s), eater(t, s)
	if _, err := a.StartDM(ctx, ann, handleOf(t, bob)); codeOf(err) != "DM_NO_GROUP" {
		t.Fatalf("strangers start a private chat: %v", err)
	}
	follow(t, ann, bob)
	if _, err := a.StartDM(ctx, ann, handleOf(t, bob)); codeOf(err) != "DM_NO_GROUP" {
		t.Fatalf("following one way starts a private chat: %v", err)
	}
	follow(t, bob, ann)
	dm, err := a.StartDM(ctx, ann, handleOf(t, bob))
	noErr(t, err)
	if _, err := a.SendDM(ctx, ann, dm.ID, app.DealIn{Body: "你好 " + word("dm")}); err != nil {
		t.Fatalf("two who follow each other write in private: %v", err)
	}
	// no longer mutual, and bob never answered: ann writes no more
	unfollow(t, bob, ann)
	if _, err := a.SendDM(ctx, ann, dm.ID, app.DealIn{Body: "还在吗 " + word("dm")}); codeOf(err) != "DM_NO_GROUP" {
		t.Fatalf("writes on after the other let go: %v", err)
	}
	// who switched private messages off takes none from who they follow either
	follow(t, bob, ann)
	_, err = a.DB.Exec(ctx, `UPDATE community_profiles SET dm_who = 'none' WHERE customer_id=$1`, ann)
	noErr(t, err)
	if _, err := a.StartDM(ctx, bob, handleOf(t, ann)); err != nil {
		// the chat the two have is answered, not started anew
		t.Fatalf("the chat the two have: %v", err)
	}
}
