package app_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 让 TA 帮忙付款 in the chats and on the friend's page (docs/PAY_FOR_ME_DESIGN.md
// §4–§6). The amounts are DF-S1's and DF-S2's, by hand in docs/PRICING_CHECK.md §4.

// mutuals makes two customers of the community follow each other, and gives
// the number of the second's page.
func mutuals(t *testing.T, a, b int64) string {
	t.Helper()
	follow(t, a, b)
	follow(t, b, a)
	return handleOf(t, b)
}

// takesRules takes the community's rules for a customer.
func takesRules(t *testing.T, who ...int64) {
	t.Helper()
	for _, id := range who {
		_, err := testApp.JoinCommunity(context.Background(), id, app.CommunityJoin{AgeOK: true, RulesOK: true})
		noErr(t, err)
	}
}

// askCards are the requests a customer reads in a private chat, and the grey
// lines of those paid.
func askCards(t *testing.T, who, chat int64) (cards, lines []app.PayAskCard) {
	t.Helper()
	v, err := testApp.DMOf(context.Background(), who, chat, 0)
	noErr(t, err)
	for _, m := range v.Messages {
		if m.Kind != "payask" {
			continue
		}
		var c app.PayAskCard
		noErr(t, json.Unmarshal(m.Data, &c))
		if m.Sender == "system" {
			lines = append(lines, c)
		} else {
			cards = append(cards, c)
		}
	}
	return
}

func (s *payShop) page(t *testing.T, k asking, who int64) *app.PayAskPage {
	t.Helper()
	p, err := testApp.PayAskPageOf(context.Background(), k.code, who)
	noErr(t, err)
	return p
}

// friendPay is what the order's own page says of it.
func (s *payShop) friendPay(t *testing.T, k asking, who int64) *app.FriendPay {
	t.Helper()
	o, err := testApp.OrderByToken(context.Background(), k.token)
	noErr(t, err)
	noErr(t, testApp.FriendPayView(context.Background(), o, who))
	return o.FriendPay
}

// billOf adds up a page's bill.
func billOf(p *app.PayAskPage) int64 {
	var sum int64
	for _, g := range p.Goods {
		sum += g.Amount
	}
	for _, l := range p.Lines {
		sum += l.Amount
	}
	return sum
}

// TestPayAskInAPrivateChat: the card goes to a friend, changes by itself as
// it is paid and as goods are taken off, and both are told (DF-S1's numbers).
func TestPayAskInAPrivateChat(t *testing.T) {
	ctx, a := context.Background(), testApp
	s := newPayShop(t)
	zhou, phone := customer(t)
	jie, _ := s.holds(t, 62000)
	takesRules(t, zhou, jie)
	h := mutuals(t, zhou, jie)
	k := s.mustFirst(t, phone)

	note := "发工资前最后一顿"
	sent, err := a.SendPayAsk(ctx, k.token, zhou, app.PayAskSendIn{Handle: h, Note: &note})
	noErr(t, err)
	checked(t, "sent", k.id)
	again, err := a.SendPayAsk(ctx, k.token, zhou, app.PayAskSendIn{Handle: h})
	noErr(t, err)
	if again.Thread != sent.Thread || sent.Thread == 0 {
		t.Fatalf("sent twice: %+v and %+v", sent, again)
	}
	cards, lines := askCards(t, jie, sent.Thread)
	if len(cards) != 1 || len(lines) != 0 {
		t.Fatalf("%d cards, %d lines; sent once", len(cards), len(lines))
	}
	c := cards[0]
	if c.Status != "open" || c.Role != "friend" || c.Amount != 46900 || c.Pieces != 3 || len(c.Goods) != 3 || c.Note != note || c.Code != k.code ||
		c.Asker.Handle != handleOf(t, zhou) || c.Store == "" || c.ExpiresAt == nil {
		t.Fatalf("the friend's card: %+v", c)
	}
	if mine, _ := askCards(t, zhou, sent.Thread); mine[0].Role != "asker" {
		t.Fatalf("their own card: %+v", mine[0])
	}

	// taken back, it may go again: one card that says something
	_, err = a.DB.Exec(ctx, `UPDATE deal_messages SET recalled_at=now() WHERE thread_id=$1 AND kind='payask'`, sent.Thread)
	noErr(t, err)
	_, err = a.SendPayAsk(ctx, k.token, zhou, app.PayAskSendIn{Handle: h})
	noErr(t, err)
	if cards, _ = askCards(t, jie, sent.Thread); len(cards) != 1 || cards[0].Code != k.code {
		t.Fatalf("taken back and sent again: %+v", cards)
	}

	// who asked sees whom it went to, and that they looked
	f := s.friendPay(t, k, zhou)
	if f == nil || f.Ask == nil || f.Ask.Code != k.code || len(f.Sends) != 1 || f.Sends[0].Friend == nil || f.Sends[0].Friend.Handle != h ||
		f.Sends[0].SeenAt != nil {
		t.Fatalf("on the order's page: %+v", f)
	}
	p := s.page(t, k, jie)
	if p.Amount != 46900 || billOf(p) != 46900 || len(p.Goods) != 3 || p.Balance == nil || p.Balance.Have != 62000 || p.Balance.Left != 15100 ||
		!p.Balance.Enough || len(p.Ways) != 1 || p.Chat != sent.Thread || p.Progress != "" {
		t.Fatalf("the friend's page: %+v, balance %+v", p, p.Balance)
	}
	if f = s.friendPay(t, k, zhou); !f.Sends[0].Seen || f.Sends[0].SeenAt == nil {
		t.Fatalf("they looked: %+v", f.Sends[0])
	}

	// 这次不了 is told to who asked, once, and nobody else sees it
	noErr(t, a.DeclinePayAsk(ctx, k.code, jie))
	noErr(t, a.DeclinePayAsk(ctx, k.code, jie))
	if got := timesIn(toldKeys(t, zhou), "order.pay_ask_no"); got != 1 {
		t.Fatalf("told %d times that they will not", got)
	}
	if !s.friendPay(t, k, zhou).Sends[0].Declined || !s.page(t, k, jie).Declined {
		t.Fatal("declined, and not written")
	}

	// they do after all
	noErr(t, s.pays(t, k, jie, 46900))
	checked(t, "paid", k.id)
	s.has(t, "paid", jie, 15100)
	cards, lines = askCards(t, zhou, sent.Thread)
	if len(lines) != 1 || lines[0].Amount != 46900 || lines[0].Payer == nil || lines[0].Payer.Handle != h || cards[0].Status != "paid" {
		t.Fatalf("paid, in the chat: %+v, %+v", cards, lines)
	}
	if !slices.Contains(toldKeys(t, zhou), "order.pay_ask_paid") {
		t.Fatalf("who asked was told %v", toldKeys(t, zhou))
	}
	if f = s.friendPay(t, k, zhou); f.Ask.Status != "paid" || f.Payer == nil || f.Payer.Handle != h || f.Sends[0].Declined {
		t.Fatalf("paid, on the order's page: %+v", f)
	}

	// thanks, once
	noErr(t, a.ThankPayer(ctx, k.token, zhou, "谢谢阿杰！"))
	noErr(t, a.ThankPayer(ctx, k.token, zhou, "再谢一次"))
	if p = s.page(t, k, jie); p.Thanks != "谢谢阿杰！" || p.Progress != "shop" || p.Back != 0 || p.Owed != 0 || !p.Mine {
		t.Fatalf("who paid reads: %+v", p)
	}
	if got := timesIn(toldKeys(t, jie), "order.pay_ask_thanks"); got != 1 {
		t.Fatalf("thanked %d times", got)
	}

	// the tea is sold out: 90 comes back to the friend, who is told
	o := s.order(t, k.id)
	_, err = a.VoidLine(ctx, itemByName(o, "珍珠奶茶").ID, app.VoidInput{ReasonKind: "store", Reason: "卖完了"}, s.staff, true)
	noErr(t, err)
	checked(t, "tea off", k.id)
	s.has(t, "tea off", jie, 24100)
	if p = s.page(t, k, jie); p.Back != 9000 || p.Owed != 0 || p.Amount != 46900 || billOf(p) != 37900 {
		t.Fatalf("90 came back: %+v, its bill %d", p, billOf(p))
	}
	if !slices.Contains(toldKeys(t, jie), "order.pay_ask_back") {
		t.Fatalf("who paid was told %v", toldKeys(t, jie))
	}
	list, err := a.PaidForOthers(ctx, jie, 0)
	noErr(t, err)
	if len(list.Orders) != 1 || list.Orders[0].Back != 9000 || list.Orders[0].Amount != 46900 || list.Orders[0].Asker.Handle != handleOf(t, zhou) {
		t.Fatalf("what they paid for others: %+v", list.Orders)
	}
	walletClean(t)
}

func timesIn(list []string, x string) int {
	n := 0
	for _, s := range list {
		if s == x {
			n++
		}
	}
	return n
}

// TestPayAskInAGroup: one card for everyone, whoever pays first; the grey
// line says who; a stranger's page and a looker by number read nothing.
func TestPayAskInAGroup(t *testing.T) {
	ctx, a := context.Background(), testApp
	s := newPayShop(t)
	zhou, phone := customer(t)
	maria, _ := s.holds(t, 50000)
	lina, _ := customer(t)
	out, _ := customer(t)
	takesRules(t, zhou, maria, lina, out)
	gid := ownGroup(t, zhou)
	comeIn(t, gid, zhou, maria, lina)
	k := s.mustFirst(t, phone)
	_, err := a.SendPayAsk(ctx, k.token, zhou, app.PayAskSendIn{Group: gid})
	noErr(t, err)
	sent, err := a.SendPayAsk(ctx, k.token, zhou, app.PayAskSendIn{Group: gid})
	noErr(t, err)
	if sent.Group != gid {
		t.Fatalf("sent: %+v", sent)
	}
	// the order's page names the group it went to
	if f := s.friendPay(t, k, zhou); len(f.Sends) != 1 || f.Sends[0].Group == nil || f.Sends[0].Group.Name == "" || f.Sends[0].GroupID != gid || f.Sends[0].Friend != nil {
		t.Fatalf("sent to the group: %+v", f.Sends)
	}
	cardOf := func(who int64) []*app.PayAskCard {
		t.Helper()
		v, err := a.GroupOf(ctx, who, gid, 0, 0, "zh")
		noErr(t, err)
		var cs []*app.PayAskCard
		for _, m := range v.Messages {
			for _, c := range m.Cards {
				if c.K == "payask" {
					cs = append(cs, c.Ask)
				}
			}
		}
		return cs
	}
	if cs := cardOf(lina); len(cs) != 1 || cs[0] == nil || cs[0].Status != "open" || cs[0].Role != "friend" || cs[0].Amount != 46900 {
		t.Fatalf("the group's card: %+v", cs)
	}
	// somebody begins: the others see who, on the same card
	s.takes(t, k, maria)
	if cs := cardOf(lina); cs[0].Status != "paying" || cs[0].Payer == nil || cs[0].Payer.Handle != handleOf(t, maria) || cs[0].Mine {
		t.Fatalf("while maria pays: %+v", cs[0])
	}
	// and nobody is asked meanwhile, nor is the link changed
	linas := ownGroup(t, lina)
	comeIn(t, linas, lina, zhou)
	if _, err := a.SendPayAsk(ctx, k.token, zhou, app.PayAskSendIn{Group: linas}); codeOf(err) != "PAY_ASK_BUSY" {
		t.Fatalf("asked another group meanwhile: %v", err)
	}
	if _, err := a.NewPayAskLink(ctx, k.token, zhou); codeOf(err) != "PAY_ASK_BUSY" {
		t.Fatalf("another link meanwhile: %v", err)
	}
	noErr(t, s.pays(t, k, maria, 46900))
	checked(t, "maria paid", k.id)
	s.has(t, "maria paid", maria, 3100)
	v, err := a.GroupOf(ctx, lina, gid, 0, 0, "zh")
	noErr(t, err)
	if got := sysOf(v); !slices.ContainsFunc(got, func(x string) bool { return strings.HasPrefix(x, "payask_paid:") }) {
		t.Fatalf("the group's grey lines: %v", got)
	}
	for _, m := range v.Messages {
		if m.Sys != nil && m.Sys.Type == "payask_paid" && m.Sys.Text != "₱469" && m.Sys.Text != "₱469.00" {
			t.Fatalf("how much maria paid: %q", m.Sys.Text)
		}
	}
	// one who is not in the group reads nothing by the card's number
	var id int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM pay_asks WHERE code=$1`, k.code).Scan(&id))
	look := func(who int64) *app.CardView {
		t.Helper()
		cs, err := a.LookCards(ctx, app.CardViewer{Kind: "customer", CustomerID: who}, app.CardLook{Cards: []app.CardRef{{K: "payask", ID: id}}}, "zh")
		noErr(t, err)
		return &cs.Cards[0]
	}
	if c := look(out); c.Ask != nil || c.State == "ok" {
		t.Fatalf("read by its number: %+v", c)
	}
	if c := look(lina); c.Ask == nil || c.Ask.Status != "paid" {
		t.Fatalf("one of the group: %+v", c)
	}
	// with the link, once it is paid, a stranger is told that it is over
	p := s.page(t, k, out)
	if p.Status != "paid" || len(p.Goods) != 0 || len(p.Lines) != 0 || p.Amount != 0 || p.Note != "" || p.Progress != "" || p.Balance != nil {
		t.Fatalf("a stranger's page of one that is over: %+v", p)
	}
	// nobody puts a request in a chat themselves
	if _, err := a.GroupSend(ctx, lina, gid, app.GroupSendIn{Kind: "cards", Cards: []app.CardRef{{K: "payask", ID: id}}, ClientID: uniq("c")}); codeOf(err) == "" {
		t.Fatal("passed on by its number")
	}
	walletClean(t)
}

// TestPayAskWhoMayBeAsked: friends and who answered in private, not a group
// mate; how many a day to one; the words are looked at (DF14, Q5).
func TestPayAskWhoMayBeAsked(t *testing.T) {
	ctx, a := context.Background(), testApp
	s := newPayShop(t)
	zhou, phone := customer(t)
	jie, mate, talks := pal(t), pal(t), pal(t)
	takesRules(t, zhou)
	h := mutuals(t, zhou, jie)
	gid := ownGroup(t, zhou)
	comeIn(t, gid, zhou, mate, talks)

	// one who answered in private
	dm, err := a.StartDM(ctx, zhou, handleOf(t, talks))
	noErr(t, err)
	_, err = a.SendDM(ctx, zhou, dm.ID, app.DealIn{Body: "在吗", ClientID: uniq("c")})
	noErr(t, err)
	who := func() (hs []string) {
		t.Helper()
		p, err := a.PayAskPeopleOf(ctx, zhou)
		noErr(t, err)
		for _, f := range p.Friends {
			hs = append(hs, f.Handle)
		}
		if len(p.Groups) != 1 || p.Groups[0].ID != gid {
			t.Fatalf("their groups: %+v", p.Groups)
		}
		return
	}
	if got := who(); !slices.Equal(got, []string{h}) {
		t.Fatalf("whom zhou may ask: %v; only jie", got)
	}
	// jie took zhou off the contacts: to jie zhou's chat is a stranger's,
	// where no card can go (docs/CONTACTS_DESIGN.md LX19)
	_, err = a.SetContact(ctx, jie, handleOf(t, zhou), contactOn(false))
	noErr(t, err)
	if got := who(); len(got) != 0 {
		t.Fatalf("whom zhou may ask: %v; jie took them off the contacts", got)
	}
	_, err = a.SetContact(ctx, jie, handleOf(t, zhou), contactOn(true))
	noErr(t, err)
	if got := who(); !slices.Equal(got, []string{h}) {
		t.Fatalf("whom zhou may ask: %v; jie put them back", got)
	}
	_, err = a.SendDM(ctx, talks, dm.ID, app.DealIn{Body: "在", ClientID: uniq("c")})
	noErr(t, err)
	if got := who(); len(got) != 2 || got[0] != handleOf(t, talks) {
		t.Fatalf("whom zhou may ask: %v; who answered first", got)
	}
	// an account of the platform pays nothing, whoever wrote to whom
	var was string
	noErr(t, a.DB.QueryRow(ctx, `UPDATE customers c SET ops_at = now(), phone = 'ops:' || c.id FROM customers x
		WHERE x.id = c.id AND c.id=$1 RETURNING x.phone`, talks).Scan(&was))
	if got := who(); !slices.Equal(got, []string{h}) {
		t.Fatalf("whom zhou may ask: %v; an account of the platform", got)
	}
	_, err = a.DB.Exec(ctx, `UPDATE customers SET ops_at = NULL, phone = $2 WHERE id=$1`, talks, was)
	noErr(t, err)

	k := s.mustFirst(t, phone)
	send := func(k asking, handle string) string {
		t.Helper()
		_, err := a.SendPayAsk(ctx, k.token, zhou, app.PayAskSendIn{Handle: handle})
		return codeOf(err)
	}
	if c := send(k, handleOf(t, mate)); c != "PAY_ASK_STRANGER" {
		t.Fatalf("a group mate: %q", c)
	}
	if c := send(k, h); c != "" {
		t.Fatalf("a friend: %q", c)
	}
	if _, err := a.AskPay(ctx, k.token, zhou, app.PayAskIn{Note: strings.Repeat("长", 51)}); codeOf(err) != "VALIDATION" {
		t.Fatalf("51 characters: %v", err)
	}
	// blocked: no longer a friend to ask
	_, err = a.DB.Exec(ctx, `INSERT INTO customer_blocks (customer_id, blocked_id) VALUES ($1,$2)`, talks, zhou)
	noErr(t, err)
	if c := send(k, handleOf(t, talks)); c != "PAY_ASK_STRANGER" {
		t.Fatalf("one who blocked them: %q", c)
	}
	// three a day to the same one
	for i := range 3 {
		_, err = a.EndPayAsk(ctx, k.token, zhou, "self")
		noErr(t, err)
		_, err = a.DB.Exec(ctx, `UPDATE pay_asks SET created_at = created_at - interval '1 day' WHERE customer_id=$1`, zhou)
		noErr(t, err)
		k = s.later(t, zhou, phone, false)
		want := ""
		if i == 2 {
			want = "PAY_ASK_LIMIT"
		}
		if c := send(k, h); c != want {
			t.Fatalf("the %d. to jie today: %q; want %q", i+2, c, want)
		}
	}
	// someone else's order is not theirs to ask for
	if _, err := a.SendPayAsk(ctx, k.token, jie, app.PayAskSendIn{Handle: handleOf(t, zhou)}); codeOf(err) != "NOT_YOURS" {
		t.Fatalf("another's order: %v", err)
	}
}

// TestPayAskLinkAndClock: another link ends the one before; five minutes
// before its end who asked is told once, and at its end (DF3, §8); a friend
// whose money comes after is told it comes back (DF-S6).
func TestPayAskLinkAndClock(t *testing.T) {
	ctx, a := context.Background(), testApp
	s := newPayShop(t)
	zhou, phone := customer(t)
	jie, _ := customer(t)
	k := s.mustFirst(t, phone)

	code, err := a.NewPayAskLink(ctx, k.token, zhou)
	noErr(t, err)
	if _, err := a.PayAskPageOf(ctx, k.code, 0); codeOf(err) != "NOT_FOUND" {
		t.Fatalf("the link before: %v", err)
	}
	k.code = code
	if p := s.page(t, k, 0); p.Amount != 46900 || p.SignedIn || p.Role != "" || p.Balance != nil || len(p.Ways) != 0 || p.Asker.Name == "" {
		t.Fatalf("nobody signed in: %+v", p)
	}
	if f := s.friendPay(t, k, 0); f == nil || f.Ask.Code != "" || f.Ask.Note != "" || len(f.Sends) != 0 {
		t.Fatalf("the order's page to who is not signed in: %+v", f)
	}

	s.clock(t)
	if slices.Contains(toldKeys(t, zhou), "order.pay_ask_soon") {
		t.Fatal("told half an hour before")
	}
	s.late(t, k, 26*time.Minute)
	s.clock(t)
	s.clock(t)
	if n := timesIn(toldKeys(t, zhou), "order.pay_ask_soon"); n != 1 {
		t.Fatalf("told %d times that it is soon over", n)
	}
	s.takes(t, k, jie)
	s.late(t, k, 11*time.Minute)
	s.clock(t)
	checked(t, "over", k.id)
	if o := s.order(t, k.id); o.AcceptanceStatus != "cancelled" {
		t.Fatalf("nobody paid: %s", o.AcceptanceStatus)
	}
	if !slices.Contains(toldKeys(t, zhou), "order.pay_ask_expired") || slices.Contains(toldKeys(t, zhou), "order.cancelled") {
		t.Fatalf("told %v", toldKeys(t, zhou))
	}
	p := s.page(t, k, jie)
	if p.Status != "expired" || p.Late != 46900 || len(p.Ways) != 1 || p.Balance != nil {
		t.Fatalf("who began to pay: %+v", p)
	}
	noErr(t, s.sends(t, k, jie, nil))
	_, err = s.says(t, k, true)
	noErr(t, err)
	checked(t, "came late", k.id)
	if p = s.page(t, k, jie); p.Progress != "closed" || p.Owed != 46900 || p.Back != 0 || p.PaidHow != "transfer" {
		t.Fatalf("to have back: %+v", p)
	}
	if keys := toldKeys(t, jie); !slices.Contains(keys, "order.pay_ask_came_late") {
		t.Fatalf("who paid was told %v", keys)
	}
	_, err = a.RefundOverpaid(ctx, k.id, app.OverpaidInput{IdemKey: uniq("i")}, s.staff)
	noErr(t, err)
	checked(t, "given back", k.id)
	if p = s.page(t, k, jie); p.Owed != 0 || p.Back != 46900 {
		t.Fatalf("given back: %+v", p)
	}
	if keys := toldKeys(t, jie); !slices.Contains(keys, "order.pay_ask_given") {
		t.Fatalf("who paid was told %v", keys)
	}
}

// TestPayAskLinkPreview: what a chat app shows for the link (§4), made for it
// each time, kept out of search engines; no more than the page tells anybody.
func TestPayAskLinkPreview(t *testing.T) {
	ctx := context.Background()
	a := seoApp(t)
	s := newPayShop(t)
	zhou, phone := customer(t)
	_, err := a.DB.Exec(ctx, `UPDATE customers SET nickname='小周', lang='zh' WHERE id=$1`, zhou)
	noErr(t, err)
	k := s.mustFirst(t, phone)
	head := func(uri, lang string) *app.PageHead {
		t.Helper()
		h, err := a.PageHead(ctx, "https://order.test", "order.test", uri, lang)
		noErr(t, err)
		if h == nil || h.Robots != "noindex" || a.PageCurrent(ctx, h) {
			t.Fatalf("%s: %+v", uri, h)
		}
		return h
	}
	until := s.view(t, k, zhou).ExpiresAt.In(s.zoneOf(t)).Format("15:04")
	h := head("/pay/"+k.code, "")
	if h.Status != 200 || h.Lang != "zh" || h.OGTitle != "小周 请你帮忙付 ₱469" || !strings.Contains(h.OGDescription, s.name(t)) ||
		!strings.Contains(h.OGDescription, "卤肉饭") || !strings.HasSuffix(h.OGDescription, until+" 前有效") {
		t.Fatalf("with no language said, in the asker's: %s %q %q", h.Lang, h.OGTitle, h.OGDescription)
	}
	if h = head("/pay/"+k.code, "en"); h.OGTitle != "小周 asks you to pay ₱469" {
		t.Fatalf("in English: %q", h.OGTitle)
	}
	if h = head("/th/pay/"+k.code, "en"); h.Lang != "th" {
		t.Fatalf("the address says the language: %q", h.Lang)
	}
	if all := h.Tags() + h.Body; strings.Contains(all, "Ayala") || strings.Contains(all, phone[3:]) || strings.Contains(all, k.token) {
		t.Fatalf("the preview tells too much: %s", all)
	}
	if h = head("/pay/aaaaaaaaaaaaaaaa", "zh"); h.Status != 404 {
		t.Fatalf("no such link: %d", h.Status)
	}
	old := k.code
	k.code, err = a.NewPayAskLink(ctx, k.token, zhou)
	noErr(t, err)
	if h = head("/pay/"+old, "zh"); h.Status != 404 {
		t.Fatalf("the link before: %d", h.Status)
	}
	if _, err = a.EndPayAsk(ctx, k.token, zhou, "self"); err != nil {
		t.Fatal(err)
	}
	checked(t, "their own to pay", k.id)
	if h = head("/pay/"+k.code, "zh"); h.OGTitle != "这个付款申请已经结束了" || strings.Contains(h.Tags(), "469") {
		t.Fatalf("over: %s", h.Tags())
	}
	if !app.IsPublicPage("/pay/"+k.code) || !app.IsPublicPage("/th/pay/"+k.code) || app.IsPublicPage("/pay/x") || !app.PrivatePage("/pay/"+k.code) {
		t.Fatal("the server answers it, search engines leave it")
	}
	txt, err := a.Robots(ctx, "order.test", "https://order.test")
	noErr(t, err)
	if strings.Contains(txt, "/pay") {
		t.Fatal("robots.txt would keep the chat apps' previews out")
	}
}

// name is what the store is called.
func (s *payShop) name(t *testing.T) string {
	t.Helper()
	var name string
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT name FROM branches WHERE id=$1`, s.branchID).Scan(&name))
	return name
}

// TestPayAskTransferTold: a transfer that did not come, one that came, and
// the order closed after, as each of the two hears of it.
func TestPayAskTransferTold(t *testing.T) {
	ctx, a := context.Background(), testApp
	s := newPayShop(t)
	zhou, phone := customer(t)
	jie, _ := customer(t)
	k := s.mustFirst(t, phone)
	s.takes(t, k, jie)
	noErr(t, s.sends(t, k, jie, nil))
	if p := s.page(t, k, jie); p.Status != "checking" || !p.Mine || p.Claim == nil || p.Claim.Status != "submitted" {
		t.Fatalf("sent: %+v", p)
	}
	_, err := s.says(t, k, false)
	noErr(t, err)
	if !slices.Contains(toldKeys(t, jie), "order.pay_ask_not_received") || !slices.Contains(toldKeys(t, zhou), "order.pay_ask_refused") {
		t.Fatalf("not come: %v, %v", toldKeys(t, jie), toldKeys(t, zhou))
	}
	if p := s.page(t, k, jie); p.Status != "paying" || !p.Mine || p.Claim.Status != "refused" || len(p.Ways) != 1 {
		t.Fatalf("again: %+v", p)
	}
	noErr(t, s.sends(t, k, jie, nil))
	_, err = s.says(t, k, true)
	noErr(t, err)
	checked(t, "came", k.id)
	if !slices.Contains(toldKeys(t, jie), "order.pay_ask_received") || !slices.Contains(toldKeys(t, zhou), "order.pay_ask_paid") {
		t.Fatalf("came: %v, %v", toldKeys(t, jie), toldKeys(t, zhou))
	}
	if p := s.page(t, k, jie); p.Progress != "making" || p.PaidHow != "transfer" {
		t.Fatalf("paid: %+v", p)
	}
	_, err = a.StaffCancel(ctx, k.id, 0, "卖完了", s.staff)
	noErr(t, err)
	checked(t, "cancelled", k.id)
	if !slices.Contains(toldKeys(t, jie), "order.pay_ask_closed") {
		t.Fatalf("cancelled: %v", toldKeys(t, jie))
	}
	if p := s.page(t, k, jie); p.Progress != "closed" || p.Owed != 46900 {
		t.Fatalf("cancelled: %+v", p)
	}
}

// TestPayAskOffers: what the checkout and the order's page say of it.
func TestPayAskOffers(t *testing.T) {
	ctx, a := context.Background(), testApp
	s := newPayShop(t)
	zhou, phone := customer(t)
	q := s.quoteFor(t, phone, "delivery", nil)
	noErr(t, a.QuoteFriendPay(ctx, q))
	if q.FriendPay == nil || q.FriendPay.Until == nil || q.FriendPay.Why != "" {
		t.Fatalf("offered: %+v", q.FriendPay)
	}
	// one to be paid at the door: a friend may be asked, until somebody is
	in := app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "小周", AddressLine: "1 Ayala Ave"}
	o, err := a.PlaceOrder(ctx, s.slug, phone, uniq("k"), in)
	noErr(t, err)
	k := asking{id: o.OrderID, token: o.AccessToken}
	if f := s.friendPay(t, k, zhou); f == nil || !f.Can || f.Need != 46900 || f.Ask != nil {
		t.Fatalf("on its page: %+v", f)
	}
	if f := s.friendPay(t, k, 0); f != nil {
		t.Fatalf("to who is not signed in: %+v", f)
	}
	list, err := a.PayAskables(ctx, zhou)
	noErr(t, err)
	if len(list) != 1 || list[0].Token != k.token || list[0].Amount != 46900 || list[0].Pieces != 3 || list[0].Asked {
		t.Fatalf("in the chats' list: %+v", list)
	}
	_, err = a.AskPay(ctx, k.token, zhou, app.PayAskIn{})
	noErr(t, err)
	if list, err = a.PayAskables(ctx, zhou); err != nil || len(list) != 1 || !list[0].Asked || list[0].ExpiresAt != nil {
		t.Fatalf("asked: %+v, %v", list, err)
	}
	// with the store's codes gone it is not offered
	_, err = a.DB.Exec(ctx, `DELETE FROM store_pay_codes WHERE branch_id=$1`, s.branchID)
	noErr(t, err)
	q.FriendPay = nil
	noErr(t, a.QuoteFriendPay(ctx, q))
	if q.FriendPay != nil {
		t.Fatalf("with no code to transfer to: %+v", q.FriendPay)
	}
}
