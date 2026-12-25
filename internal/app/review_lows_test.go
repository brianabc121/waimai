package app_test

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The lows of docs/SECURITY_REVIEW_NEW_MODULES.md that the second batch fixed
// and that no other test reads (§5).

// R6: what only staff say is dropped from a guest's own booking.
func TestGuestBookingDropsStaffFields(t *testing.T) {
	s := newHomeShop(t)
	ctx, a := context.Background(), testApp
	in := s.input(s.at(2, 10, 0), "", 0, s.at2(0))
	in.StaffNote, in.WalkIn, in.Force = "店员备注", true, true
	in.Member = app.MemberInput{Name: "别人"}
	out, err := a.Book(ctx, s.slug, s.phone, uniq("guest"), in)
	noErr(t, err)
	var note, status string
	noErr(t, a.DB.QueryRow(ctx, `SELECT staff_note, service_status FROM orders WHERE id=$1`, out.OrderID).Scan(&note, &status))
	if note != "" || status == "arrived" || status == "in_service" {
		t.Fatalf("a guest's booking took the staff's fields: note %q, %s", note, status)
	}
}

// R11: the workbench's own performance is two months at most.
func TestMyCommissionPeriod(t *testing.T) {
	s := newHomeShop(t)
	ctx, a := context.Background(), testApp
	_, err := a.MyCommissionOf(ctx, s.users["Ann"], "2026-01-01", "2026-03-15")
	wantCode(t, err, "VALIDATION")
	_, err = a.MyCommissionOf(ctx, s.users["Ann"], "2026-01-01", "2026-03-02")
	noErr(t, err)
}

// R12: a reorder names no more templates than a store may have.
func TestReorderTemplatesBounded(t *testing.T) {
	s := newStore(t, false)
	ids := make([]int64, 110) // 50 of its own, 50 copies of the head office's and the item note
	for i := range ids {
		ids[i] = int64(i + 1)
	}
	wantCode(t, testApp.ReorderOptionTemplates(context.Background(), s.branchID, ids), "VALIDATION")
}

// R25: a news picture is one of ours: on this site, or under its own CDN,
// not a token of ours under another site's address.
func TestNewsPicturesAreOurs(t *testing.T) {
	need(t)
	ctx := context.Background()
	d, _ := newsEditor(t, false)
	in := newsReport(t, d, "local", newsCountry(), "外站图片测试")
	token := strings.TrimPrefix(in.Cover.URL, "/api/v1/images/")
	for _, u := range []string{"https://evil.example/p/" + token + ".jpg", "http://evil.example/p/" + token} {
		bad := in
		cover := *in.Cover
		cover.URL = u
		bad.Cover = &cover
		_, err := testApp.SaveNews(ctx, d, 0, bad)
		wantCode(t, err, "VALIDATION")
	}
	_, err := testApp.SaveNews(ctx, d, 0, in)
	noErr(t, err)
}

// R26: a reader nobody signed in as is an address: another browser at it is
// not another reader.
func TestNewsReadsByAddress(t *testing.T) {
	need(t)
	ctx := context.Background()
	lead, _ := newsEditor(t, true)
	id, err := testApp.SaveNews(ctx, lead, 0, newsReport(t, lead, "local", newsCountry(), "按地址计阅读"))
	noErr(t, err)
	_, err = testApp.PublishNews(ctx, lead, id)
	noErr(t, err)
	ip := "198.51.100." + uniq("")[len(uniq(""))-2:]
	for _, ua := range []string{"Mozilla/5.0 a", "Mozilla/5.0 b", "curl/8"} {
		noErr(t, testApp.ViewNews(ctx, id, app.NewsReader{IP: ip, Agent: ua}, app.NewsViewIn{}))
	}
	var reads int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT views FROM news_articles WHERE id=$1`, id).Scan(&reads))
	if reads != 1 {
		t.Fatalf("one address, three browsers: %d reads", reads)
	}
	// someone else at the address opens a link passed on to them: no new
	// reading, but the link was opened (once), and a sign-up it brings counts
	code, err := testApp.ShareNews(ctx, id, "whatsapp", "")
	noErr(t, err)
	for range 2 {
		noErr(t, testApp.ViewNews(ctx, id, app.NewsReader{IP: ip, Agent: "Mozilla/5.0 c"}, app.NewsViewIn{S: code}))
	}
	var opens int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT views FROM news_articles WHERE id=$1`, id).Scan(&reads))
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT coalesce(sum(opens), 0) FROM news_share_daily WHERE code=$1`, code).Scan(&opens))
	if reads != 1 || opens != 1 {
		t.Fatalf("a link opened at the same address: %d reads, %d opens", reads, opens)
	}
	newcomer, _ := customer(t)
	noErr(t, testApp.NewsShareSignup(ctx, newcomer, code))
	var signups int
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT coalesce(sum(signups), 0) FROM news_share_daily WHERE code=$1`, code).Scan(&signups))
	if signups != 1 {
		t.Fatalf("the sign-up it brought: %d", signups)
	}
	// the address still counts for the country it comes from that month,
	// though its reading was counted already (Singapore's licence, §2.3)
	n := time.Now().UnixNano()
	ip6 := "2001:db8:" + strconv.FormatInt(n>>32&0xffff, 16) + ":" + strconv.FormatInt(n>>16&0xffff, 16) + "::" + strconv.FormatInt(n&0xffff, 16)
	sg := func() (c int) {
		noErr(t, testApp.DB.QueryRow(ctx, `SELECT count(*) FROM news_ip_month WHERE country='SG' AND month=date_trunc('month', now() AT TIME ZONE 'UTC')`).Scan(&c))
		return
	}
	before := sg()
	noErr(t, testApp.ViewNews(ctx, id, app.NewsReader{IP: ip6, Agent: "Mozilla/5.0 a", IPCountry: "PH"}, app.NewsViewIn{}))
	noErr(t, testApp.ViewNews(ctx, id, app.NewsReader{IP: ip6, Agent: "Mozilla/5.0 b", IPCountry: "SG"}, app.NewsViewIn{}))
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT views FROM news_articles WHERE id=$1`, id).Scan(&reads))
	if after := sg(); reads != 2 || after != before+1 {
		t.Fatalf("an address from the Philippines, then Singapore: %d reads, Singapore's addresses %d → %d", reads, before, after)
	}
}

// R28: only who may change the news changes its comments; a sensitive news's
// are reviewed first or off.
func TestNewsCommentSwitch(t *testing.T) {
	need(t)
	ctx := context.Background()
	writer, _ := newsEditor(t, false)
	other, _ := newsEditor(t, false)
	lead, _ := newsEditor(t, true)
	in := newsReport(t, writer, "local", newsCountry(), "评论开关测试")
	in.Sensitive = []string{"case"}
	id, err := testApp.SaveNews(ctx, writer, 0, in)
	noErr(t, err)
	noErr(t, testApp.SubmitNews(ctx, writer, id))
	_, err = testApp.ApproveNews(ctx, lead, id, 0)
	noErr(t, err)
	wantCode(t, testApp.SetNewsComments(ctx, other, id, app.NewsCommentsIn{Mode: "off"}), "NEWS_NOT_YOURS")
	wantCode(t, testApp.SetNewsComments(ctx, writer, id, app.NewsCommentsIn{Mode: "open"}), "VALIDATION")
	noErr(t, testApp.SetNewsComments(ctx, writer, id, app.NewsCommentsIn{Mode: "off"}))
	noErr(t, testApp.SetNewsComments(ctx, lead, id, app.NewsCommentsIn{Mode: "review"}))
}

// slowTranslator takes a while, as a model does, and counts its calls.
type slowTranslator struct{ calls atomic.Int32 }

func (*slowTranslator) Name() string { return "slow" }

func (s *slowTranslator) Translate(_ context.Context, _, to string, texts []string) ([]string, error) {
	s.calls.Add(1)
	time.Sleep(150 * time.Millisecond)
	out := make([]string, len(texts))
	for i, x := range texts {
		out[i] = to + ":" + x
	}
	return out, nil
}

// R29: readers asking at once for a news's translation wait for one call.
func TestNewsTranslateOnce(t *testing.T) {
	need(t)
	ctx := context.Background()
	a := seoApp(t)
	tr := &slowTranslator{}
	a.Translator = tr
	d, _ := newsEditor(t, false)
	lead, _ := newsEditor(t, true)
	id, err := a.SaveNews(ctx, d, 0, newsReport(t, d, "local", newsCountry(), "并发翻译测试"))
	noErr(t, err)
	_, err = a.PublishNews(ctx, lead, id)
	noErr(t, err)
	var wg sync.WaitGroup
	errs := make([]error, 6)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = a.TranslateNews(ctx, id, "en")
		}()
	}
	wg.Wait()
	for _, err := range errs {
		noErr(t, err)
	}
	if n := tr.calls.Load(); n != 1 {
		t.Fatalf("six readers at once: %d calls to the model", n)
	}
}
