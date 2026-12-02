package app_test

import (
	"context"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The news's third batch (docs/NEWS_DESIGN.md §13): pushes, share codes,
// the counts of a day and the data page, "今日要闻", the news in a fan group.

// newsReader is a customer who switched reminders on in a browser and reads
// the news of a country.
func newsReader(t *testing.T, cc string, alert, daily bool) int64 {
	t.Helper()
	ctx := context.Background()
	id, _ := customer(t)
	_, err := testApp.DB.Exec(ctx, `INSERT INTO customer_devices (customer_id, token) VALUES ($1, $2)`, id, uniq("push-token"))
	noErr(t, err)
	_, err = testApp.NewsHome(ctx, app.NewsViewer{CustomerID: id, Lang: "zh", Country: cc}, app.NewsQuery{})
	noErr(t, err)
	_, err = testApp.SetNewsPrefs(ctx, id, &alert, &daily)
	noErr(t, err)
	return id
}

func pushedTo(t *testing.T, articleID int64) []int64 {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), `SELECT s.customer_id FROM news_push_sent s JOIN news_push_log l ON l.id = s.log_id
		WHERE l.article_id = $1 ORDER BY 1`, articleID)
	noErr(t, err)
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var id int64
		noErr(t, rows.Scan(&id))
		out = append(out, id)
	}
	return out
}

// pushed sends a news ticked "推送" out: it needs a second editor who may review.
func pushedNews(t *testing.T, lead, other app.NewsDesk, cc, title string) int64 {
	t.Helper()
	ctx := context.Background()
	in := newsReport(t, lead, "safety", cc, title)
	in.Push = true
	id, err := testApp.SaveNews(ctx, lead, 0, in)
	noErr(t, err)
	noErr(t, testApp.SubmitNews(ctx, lead, id))
	st, err := testApp.ApproveNews(ctx, other, id)
	noErr(t, err)
	if st != "published" {
		t.Fatalf("approved: %s", st)
	}
	return id
}

// The pushes (§5.7): a safety alert goes to the readers of its country who
// keep the alerts on, two a day at most, once each; the morning news at
// eight of the country to those who asked for it, once a day.
func TestNewsPush(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	lead, _ := newsEditor(t, true)
	other, _ := newsEditor(t, true)

	on := newsReader(t, cc, true, false)
	off := newsReader(t, cc, false, false)
	morning := newsReader(t, cc, false, true)
	elsewhere := newsReader(t, "Z"+cc[1:], true, true)
	p, err := testApp.NewsPrefsOf(ctx, on)
	noErr(t, err)
	if !p.Alert || p.Daily || p.Country != cc || p.Devices != 1 {
		t.Fatalf("prefs %+v", p)
	}
	fresh, _ := customer(t)
	if p, err := testApp.NewsPrefsOf(ctx, fresh); err != nil || !p.Alert || p.Daily || p.Devices != 0 {
		t.Fatalf("a new reader's pushes: %+v %v", p, err)
	}

	// the alerts at an hour that is never the morning news' there (eight to
	// eleven), whenever the tests run: the morning would send the alert's
	// news to the reader who only asked for the morning
	aloc, err := time.LoadLocation(app.TimezoneOf(cc, 0, 0))
	noErr(t, err)
	alertAt := time.Now()
	if h := alertAt.In(aloc).Hour(); h >= 7 && h < 12 {
		alertAt = alertAt.Add(-6 * time.Hour)
	}
	first := pushedNews(t, lead, other, cc, "台风停课通知 一")
	_, err = testApp.NewsPushAt(ctx, alertAt)
	noErr(t, err)
	if got := pushedTo(t, first); !slices.Contains(got, on) || slices.Contains(got, off) || slices.Contains(got, morning) || slices.Contains(got, elsewhere) {
		t.Fatalf("the alert went to %v (on %d, off %d, morning %d, elsewhere %d)", got, on, off, morning, elsewhere)
	}
	// once: another turn sends it to nobody more
	before := pushedTo(t, first)
	_, err = testApp.NewsPushAt(ctx, alertAt)
	noErr(t, err)
	if got := pushedTo(t, first); !slices.Equal(got, before) {
		t.Fatalf("pushed again: %v, before %v", got, before)
	}
	// two a day at most
	second := pushedNews(t, lead, other, cc, "台风停课通知 二")
	third := pushedNews(t, lead, other, cc, "台风停课通知 三")
	_, err = testApp.NewsPushAt(ctx, alertAt)
	noErr(t, err)
	if !slices.Contains(pushedTo(t, second), on) || slices.Contains(pushedTo(t, third), on) {
		t.Fatalf("the third alert of the day: second %v, third %v", pushedTo(t, second), pushedTo(t, third))
	}
	var pushedAt *time.Time
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT pushed_at FROM news_articles WHERE id=$1`, third).Scan(&pushedAt))
	if pushedAt == nil {
		t.Fatal("the third alert is done with")
	}

	// the morning news: the country's most important of the day, at eight there
	top := newsReport(t, lead, "local", cc, "今天最重要的本地新闻")
	top.Weight = "top"
	id, err := testApp.SaveNews(ctx, lead, 0, top)
	noErr(t, err)
	_, err = testApp.PublishNews(ctx, lead, id)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE news_articles SET views = 100000000 WHERE id=$1`, id)
	noErr(t, err)
	loc, err := time.LoadLocation(app.TimezoneOf(cc, 0, 0))
	noErr(t, err)
	// a day of its own, so that no earlier run's morning is in the way
	day := time.Date(2031, 1, 1, 0, 0, 0, 0, loc).AddDate(0, 0, int(time.Now().UnixNano()/1e3%20000))
	_, err = testApp.NewsPushAt(ctx, day.Add(7*time.Hour))
	noErr(t, err)
	if slices.Contains(pushedTo(t, id), morning) {
		t.Fatal("pushed before eight")
	}
	_, err = testApp.NewsPushAt(ctx, day.Add(8*time.Hour+30*time.Minute))
	noErr(t, err)
	_, err = testApp.NewsPushAt(ctx, day.Add(9*time.Hour))
	noErr(t, err)
	if got := pushedTo(t, id); !slices.Contains(got, morning) || slices.Contains(got, on) || slices.Contains(got, off) || slices.Contains(got, elsewhere) {
		t.Fatalf("the morning news went to %v (morning %d, on %d, off %d, elsewhere %d)", got, morning, on, off, elsewhere)
	}
	var times int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM news_push_sent WHERE customer_id=$1 AND kind='daily'`, morning).Scan(&times))
	if times != 1 {
		t.Fatalf("the morning news was sent %d times", times)
	}
}

// Passing a news on and what it brings (§5.5, §6.8): a code for each way;
// a person counted once a day, by where they came from; reading to the end;
// a new customer who came by a code; the addresses of a month by country,
// Singapore's against its licence; the data page only for those who may review.
func TestNewsShareAndStats(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	lead, _ := newsEditor(t, true)
	plain, _ := newsEditor(t, false)
	id, err := testApp.SaveNews(ctx, lead, 0, newsReport(t, lead, "local", cc, "转发码测试新闻"))
	noErr(t, err)
	_, err = testApp.PublishNews(ctx, lead, id)
	noErr(t, err)

	code, err := testApp.ShareNews(ctx, id, "whatsapp", "")
	noErr(t, err)
	code2, err := testApp.ShareNews(ctx, id, "link", "")
	noErr(t, err)
	if len(code) != 8 || code == code2 {
		t.Fatalf("codes %q %q", code, code2)
	}
	_, err = testApp.ShareNews(ctx, id, "pigeon", "")
	wantCode(t, err, "VALIDATION")

	ip := "198.51.100." + uniq("")[len(uniq(""))-2:]
	friend := app.NewsReader{IP: ip, Agent: "Mozilla/5.0 friend", IPCountry: "SG"}
	noErr(t, testApp.ViewNews(ctx, id, friend, app.NewsViewIn{S: code}))
	noErr(t, testApp.ViewNews(ctx, id, friend, app.NewsViewIn{S: code}))
	noErr(t, testApp.ViewNews(ctx, id, app.NewsReader{IP: "203.0.113.9", Agent: "Mozilla/5.0 searcher", Country: cc}, app.NewsViewIn{From: "search"}))
	noErr(t, testApp.ViewNews(ctx, id, friend, app.NewsViewIn{Done: true}))
	noErr(t, testApp.ViewNews(ctx, id, friend, app.NewsViewIn{Done: true}))
	reader, _ := customer(t)
	noErr(t, testApp.ViewNews(ctx, id, app.NewsReader{CustomerID: reader, IP: ip, Agent: "Mozilla/5.0 friend"}, app.NewsViewIn{From: "push"}))
	// a code of another news is not this one's
	other, err := testApp.SaveNews(ctx, lead, 0, newsReport(t, lead, "local", cc, "另一篇转发码测试"))
	noErr(t, err)
	_, err = testApp.PublishNews(ctx, lead, other)
	noErr(t, err)
	noErr(t, testApp.ViewNews(ctx, other, app.NewsReader{IP: "203.0.113.10", Agent: "x"}, app.NewsViewIn{S: code}))
	// the page may make the code up, so that the link is ready while the tap lasts
	made := "Pg" + strconv.FormatInt(time.Now().UnixNano(), 36)[6:12]
	if got, err := testApp.ShareNews(ctx, other, "system", made); err != nil || got != made {
		t.Fatalf("a code the page made: %q %v", got, err)
	}
	_, err = testApp.ShareNews(ctx, other, "link", made)
	wantCode(t, err, "VALIDATION")
	_, err = testApp.ShareNews(ctx, other, "link", "short")
	wantCode(t, err, "VALIDATION")

	var reads, done, search, share, push, opens int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT reads, done, from_search, from_share, from_push FROM news_stats_daily WHERE article_id=$1 AND day=current_date`, id).
		Scan(&reads, &done, &search, &share, &push))
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT coalesce(sum(opens), 0) FROM news_share_daily WHERE code=$1`, code).Scan(&opens))
	if reads != 3 || done != 1 || search != 1 || share != 1 || push != 1 || opens != 1 {
		t.Fatalf("reads %d, done %d, search %d, share %d, push %d, opens %d", reads, done, search, share, push, opens)
	}
	var otherShare int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT from_share FROM news_stats_daily WHERE article_id=$1 AND day=current_date`, other).Scan(&otherShare))
	if otherShare != 0 {
		t.Fatal("another news's code counted")
	}
	var who string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT who FROM news_seen WHERE article_id=$1 AND who LIKE 'h:%' LIMIT 1`, id).Scan(&who))
	if len(who) > 30 || slices.Contains([]string{ip, "h:" + ip}, who) {
		t.Fatalf("a reader is kept as %q", who)
	}

	// a new customer who came by the code; an old one does not count
	newbie, _ := customer(t)
	noErr(t, testApp.NewsShareSignup(ctx, newbie, code))
	noErr(t, testApp.NewsShareSignup(ctx, newbie, code))
	old, _ := customer(t)
	_, err = testApp.DB.Exec(ctx, `UPDATE customers SET created_at = now() - interval '3 days' WHERE id=$1`, old)
	noErr(t, err)
	noErr(t, testApp.NewsShareSignup(ctx, old, code))
	noErr(t, testApp.NewsShareSignup(ctx, old, "nonsense"))

	// the data page
	_, err = testApp.NewsStats(ctx, plain, app.NewsStatsQuery{Days: 7})
	wantCode(t, err, "NEWS_REVIEWER_ONLY")
	_, err = testApp.NewsStats(ctx, lead, app.NewsStatsQuery{Days: 5})
	wantCode(t, err, "VALIDATION")
	page, err := testApp.NewsStats(ctx, lead, app.NewsStatsQuery{Days: 7})
	noErr(t, err)
	var row *app.NewsStatArticle
	for i := range page.Articles {
		if page.Articles[i].ID == id {
			row = &page.Articles[i]
		}
	}
	if row == nil || row.Reads != 3 || row.Done != 1 || row.FromShare != 1 || row.Signups != 1 || row.Ways["whatsapp"] != 1 || row.Ways["link"] != 1 || row.Shares != 2 {
		t.Fatalf("the news on the data page: %+v", row)
	}
	if len(page.Days) != 7 || page.Days[6].Reads < 3 || page.Total.Reads < 3 || page.Singapore.This < 1 || page.Singapore.Limit != 50000 {
		t.Fatalf("the days %+v, total %+v, Singapore %+v", page.Days, page.Total, page.Singapore)
	}
	local := false
	for _, s := range page.Sections {
		local = local || s.Code == "local" && s.Reads >= 3
	}
	if !local || len(page.Editors) == 0 {
		t.Fatalf("sections %+v, editors %+v", page.Sections, page.Editors)
	}
}

// "今日要闻" (§5.1): the few important news of the reader's city and country
// of two days; none where the channel is closed.
func TestNewsToday(t *testing.T) {
	need(t)
	ctx := context.Background()
	cc := newsCountry()
	lead, _ := newsEditor(t, true)
	publish := func(title, weight string) int64 {
		in := newsReport(t, lead, "local", cc, title)
		in.Weight = weight
		id, err := testApp.SaveNews(ctx, lead, 0, in)
		noErr(t, err)
		_, err = testApp.PublishNews(ctx, lead, id)
		noErr(t, err)
		return id
	}
	important := publish("今日要闻测试 重要", "important")
	normal := publish("今日要闻测试 一般", "normal")
	list, err := testApp.NewsToday(ctx, app.NewsViewer{Lang: "zh", Country: cc})
	noErr(t, err)
	ids := newsIDs(list)
	if !slices.Contains(ids, important) || slices.Contains(ids, normal) || len(ids) > 3 {
		t.Fatalf("today's news %v (important %d, normal %d)", ids, important, normal)
	}
	if list, err := testApp.NewsToday(ctx, app.NewsViewer{Lang: "zh"}); err != nil || len(list) != 0 {
		t.Fatalf("nowhere: %v %v", list, err)
	}
	_, err = testApp.SaveChannelCountry(ctx, adminActor(t), app.ChannelCountry{Code: cc, JobsOn: true, NewsOn: false, Market: "view", MarketAge: 16, ApplyAge: 18})
	noErr(t, err)
	t.Cleanup(func() {
		_, _ = testApp.SaveChannelCountry(context.Background(), adminActor(t), app.ChannelCountry{Code: cc, JobsOn: true, NewsOn: true, Market: "view", MarketAge: 16, ApplyAge: 18})
	})
	if list, err := testApp.NewsToday(ctx, app.NewsViewer{Lang: "zh", Country: cc}); err != nil || len(list) != 0 {
		t.Fatalf("the channel closed: %v %v", list, err)
	}
}

// A member passes a news on to a fan group (§5.5): the news's card, counted
// as passed on to a group; the owner can keep the news out.
func TestNewsInGroup(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	communityRules(t, nil)
	groupRules(t, nil)
	owner := userByLogin(t, s.ownerName)
	gid, _, code := newGroup(t, s, owner, app.GroupIn{})
	ann := eater(t, s)
	joinGroup(t, ann, code)
	lead, _ := newsEditor(t, true)
	id, err := testApp.SaveNews(ctx, lead, 0, newsReport(t, lead, "local", newsCountry(), "发到粉丝群的新闻"))
	noErr(t, err)
	_, err = testApp.PublishNews(ctx, lead, id)
	noErr(t, err)

	m, err := testApp.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "cards", Body: "大家看看", Cards: []app.CardRef{{K: "news", ID: id}}})
	noErr(t, err)
	if len(m.Cards) != 1 || m.Cards[0].K != "news" {
		t.Fatalf("the message %+v", m)
	}
	var groups int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM news_shares WHERE article_id=$1 AND way='group'`, id).Scan(&groups))
	if groups != 1 {
		t.Fatalf("passed on to a group: %d", groups)
	}
	off := false
	noErr(t, testApp.UpdateGroup(ctx, s.branchID, owner, gid, app.GroupIn{NewsOn: &off}))
	_, err = testApp.GroupSend(ctx, ann, gid, app.GroupSendIn{Kind: "cards", Cards: []app.CardRef{{K: "news", ID: id}}})
	wantCode(t, err, "GROUP_NO_NEWS")
	desk, err := testApp.StoreGroups(ctx, s.branchID, owner)
	noErr(t, err)
	for _, g := range desk.Groups {
		if g.ID == gid && g.NewsOn {
			t.Fatal("the desk says the news is still let in")
		}
	}
}
