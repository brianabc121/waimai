package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// The words of conversations are kept sealed (internal/app/chat_seal.go,
// docs/SECURITY_DESIGN.md §6.2.3).

// storedWords is a message's words as kept: opened from sealed, or body.
func storedWords(t *testing.T, table string, id int64) string {
	t.Helper()
	words, _, err := testApp.StoredWords(context.Background(), table, id)
	noErr(t, err)
	return words
}

// TestChatWordsSealed: in each of the five kinds of conversation, what a
// person writes is nowhere in the database as written, neither the message
// nor the list's last line; the pages read it as written, and the
// customer's own search finds it.
func TestChatWordsSealed(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	communityRules(t, nil)
	groupRules(t, noQuiet)
	channelRules(t, func(r *app.ChannelRules) { r.MarketSamplePct, r.MarketNewHeld, r.DealsDayNoOrder = 0, 0, 2 })
	cid := eater(t, s)
	word := letters(uniq("暗号"))
	cIM := fmt.Sprintf("c_%d", cid)

	// a store chat (with a link), support, a group, a second-hand deal
	chatText(t, cIM, fmt.Sprintf("b_%d", s.branchID), "store "+word+" https://example.com/menu", "")
	chatText(t, cIM, "p_1", "support "+word, "")
	owner := userByLogin(t, s.ownerName)
	gid, brand, _ := newGroup(t, s, owner, app.GroupIn{})
	joinGroup(t, cid, brand)
	_, err := say(cid, gid, "group "+word)
	noErr(t, err)
	m := newMarket(t)
	sofa := m.list(t, m.seller(t), "布艺沙发")
	deal, err := a.StartListingDeal(ctx, cid, sofa.ID, app.DealIn{Body: "deal " + word, ClientID: uniq("c")})
	noErr(t, err)
	// and a rider chat, of another customer's order
	o, rc := riderChatOrder(t, s)
	_, err = a.RiderChatSend(ctx, app.RiderChatViewer{CustomerID: rc}, o.ID, app.RiderChatInput{Kind: "text", Text: "rider " + word})
	noErr(t, err)

	// nowhere as written
	for _, q := range []string{
		`SELECT count(*) FROM chat_messages WHERE body LIKE '%' || $1 || '%'`,
		`SELECT count(*) FROM support_messages WHERE body LIKE '%' || $1 || '%'`,
		`SELECT count(*) FROM rider_messages WHERE body LIKE '%' || $1 || '%'`,
		`SELECT count(*) FROM chat_group_messages WHERE body LIKE '%' || $1 || '%' OR norm_hash LIKE '%' || $1 || '%'`,
		`SELECT count(*) FROM deal_messages WHERE body LIKE '%' || $1 || '%'`,
		`SELECT count(*) FROM chat_threads WHERE last_text LIKE '%' || $1 || '%'`,
		`SELECT count(*) FROM support_threads WHERE last_text LIKE '%' || $1 || '%'`,
		`SELECT count(*) FROM rider_threads WHERE last_text LIKE '%' || $1 || '%'`,
		`SELECT count(*) FROM chat_groups WHERE last_text LIKE '%' || $1 || '%'`,
		`SELECT count(*) FROM deal_threads WHERE last_text LIKE '%' || $1 || '%'`,
	} {
		var n int
		noErr(t, a.DB.QueryRow(ctx, q, word).Scan(&n))
		if n != 0 {
			t.Fatalf("%d rows read as written: %s", n, q)
		}
	}
	// each kept sealed, its body empty
	for table, q := range map[string]string{
		"chat_messages":       `SELECT m.id FROM chat_messages m JOIN chat_threads t ON t.id = m.thread_id WHERE t.customer_id=$1 AND t.branch_id=$2 ORDER BY m.id DESC LIMIT 1`,
		"support_messages":    `SELECT m.id FROM support_messages m JOIN support_threads t ON t.id = m.thread_id WHERE t.party = 'c_' || $1::bigint AND $2::bigint > 0 ORDER BY m.id DESC LIMIT 1`,
		"chat_group_messages": `SELECT id FROM chat_group_messages WHERE customer_id=$1 AND group_id=$2 ORDER BY id DESC LIMIT 1`,
		"deal_messages":       `SELECT id FROM deal_messages WHERE thread_id=$2 AND sender='customer' AND $1::bigint > 0 ORDER BY id DESC LIMIT 1`,
		"rider_messages":      `SELECT id FROM rider_messages WHERE order_id=$2 AND $1::bigint > 0 ORDER BY id DESC LIMIT 1`,
	} {
		arg := map[string]int64{"chat_messages": s.branchID, "support_messages": 1, "chat_group_messages": gid, "deal_messages": deal.ID, "rider_messages": o.ID}[table]
		var id int64
		noErr(t, a.DB.QueryRow(ctx, q, cid, arg).Scan(&id))
		words, plain, err := a.StoredWords(ctx, table, id)
		noErr(t, err)
		if plain != "" || !strings.Contains(words, word) {
			t.Fatalf("%s %d: body %q, words %q", table, id, plain, words)
		}
	}

	// the lists read the last line as written
	chats, err := a.CustomerChats(ctx, cid)
	noErr(t, err)
	if len(chats) != 1 || chats[0].LastText != "store "+word+" https://example.com/menu" {
		t.Fatalf("the store chat's line: %+v", chats)
	}
	sup, err := a.SupportThreadOf(ctx, app.CustomerParty(cid))
	noErr(t, err)
	if sup.LastText != "support "+word {
		t.Fatalf("support's line: %q", sup.LastText)
	}
	groups, err := a.MyGroups(ctx, cid)
	noErr(t, err)
	if len(groups) != 1 || groups[0].LastText != "group "+word {
		t.Fatalf("the group's line: %+v", groups)
	}
	deals, err := a.MyDeals(ctx, cid, 0)
	noErr(t, err)
	if len(deals) != 1 || deals[0].LastText != "deal "+word {
		t.Fatalf("the deal's line: %+v", deals)
	}
	rides, err := a.RiderChats(ctx, app.RiderChatViewer{CustomerID: rc})
	noErr(t, err)
	if len(rides) != 1 || rides[0].LastText != "rider "+word {
		t.Fatalf("the rider chat's line: %+v", rides)
	}
	// the pages read the messages
	dv, err := a.DealOf(ctx, app.DealParty{CustomerID: cid}, deal.ID, 0)
	noErr(t, err)
	if last := dv.Messages[len(dv.Messages)-1]; last.Body != "deal "+word {
		t.Fatalf("the deal's page: %+v", last)
	}
	rv, err := a.RiderChat(ctx, app.RiderChatViewer{RiderID: s.rider1}, o.ID, 0)
	noErr(t, err)
	if last := rv.Messages[len(rv.Messages)-1]; last.Body != "rider "+word {
		t.Fatalf("the rider's page: %+v", last)
	}

	// the customer's own search opens their messages to look
	found, err := a.FindInConvs(ctx, cid, app.ConvFind{Q: word})
	noErr(t, err)
	kinds := map[string]bool{}
	for _, h := range found.Hits {
		kinds[h.Kind] = true
	}
	if len(found.Hits) != 4 || !kinds["store"] || !kinds["support"] || !kinds["group"] || !kinds["deal"] || found.Partial {
		t.Fatalf("found %+v", found)
	}
	// in capitals too, and the links by the mark kept as it was written
	if f, err := a.FindInConvs(ctx, cid, app.ConvFind{Q: strings.ToUpper("STORE " + word)}); err != nil || len(f.Hits) != 1 {
		t.Fatalf("in capitals: %+v %v", f, err)
	}
	if f, err := a.FindInConvs(ctx, cid, app.ConvFind{Type: "link"}); err != nil || len(f.Hits) != 1 || f.Hits[0].Kind != "store" ||
		!strings.Contains(f.Hits[0].Text, word) {
		t.Fatalf("links: %+v %v", f, err)
	}
	if f, err := a.FindInConvs(ctx, rc, app.ConvFind{Q: word}); err != nil || len(f.Hits) != 1 || f.Hits[0].Kind != "rider" {
		t.Fatalf("the rider chat's customer: %+v %v", f, err)
	}
}

// TestChatKeysSurvivors: a month's chat key goes once its month is past
// keeping. A message still kept then (a reported conversation) is sealed
// again with the evidence key and reads as before, its translations
// dropped; a list's last line under it is cleared. A recalled message's
// words go after 30 days.
func TestChatKeysSurvivors(t *testing.T) {
	s := newStore(t, true)
	ctx, a := context.Background(), testApp
	cid := eater(t, s)
	word := letters(uniq("旧话"))
	chatText(t, fmt.Sprintf("c_%d", cid), fmt.Sprintf("b_%d", s.branchID), word, "")
	var msg, thread int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT m.id, t.id FROM chat_messages m JOIN chat_threads t ON t.id = m.thread_id
		WHERE t.customer_id=$1 ORDER BY m.id DESC LIMIT 1`, cid).Scan(&msg, &thread))

	// as if written eight months ago, under that month's key
	old := time.Now().UTC().AddDate(0, -8, 0)
	month := time.Date(old.Year(), old.Month(), 1, 0, 0, 0, 0, time.UTC)
	key, err := a.OldDataKey(ctx, "chat", month)
	noErr(t, err)
	sealed, err := a.SealWith(ctx, key, app.MsgWhat("chat_messages", msg), []byte(word))
	noErr(t, err)
	last, err := a.SealWith(ctx, key, app.LastWhat("chat_threads", thread), []byte(word))
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE chat_messages SET sealed=$2, tr='{"en": "x"}' WHERE id=$1`, msg, sealed)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE chat_threads SET last_sealed=$2 WHERE id=$1`, thread, last)
	noErr(t, err)
	if got := storedWords(t, "chat_messages", msg); got != word {
		t.Fatalf("under the old key: %q", got)
	}

	_, err = a.DestroyDataKeys(ctx, time.Now())
	noErr(t, err)
	var gone bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT wrapped IS NULL FROM data_keys WHERE id=$1`, key).Scan(&gone))
	if !gone {
		t.Fatal("the old month's key is still there")
	}
	// read by a server that never had the old key: the message under the
	// evidence key, translations dropped; the list's line cleared
	fresh := app.New(a.DB, "test-secret")
	words, _, err := fresh.StoredWords(ctx, "chat_messages", msg)
	noErr(t, err)
	var purpose, tr string
	var lastText string
	var lastSealed []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT k.purpose, m.tr::text FROM chat_messages m JOIN data_keys k ON k.id = $2 WHERE m.id=$1`,
		msg, sealedKeyOf(t, "chat_messages", msg)).Scan(&purpose, &tr))
	noErr(t, a.DB.QueryRow(ctx, `SELECT last_text, last_sealed FROM chat_threads WHERE id=$1`, thread).Scan(&lastText, &lastSealed))
	if words != word || purpose != "evidence" || tr != "{}" || lastText != "" || lastSealed != nil {
		t.Fatalf("kept: %q under %s, tr %s; the line %q %v", words, purpose, tr, lastText, lastSealed)
	}
	// what was sealed with the destroyed key reads as expired
	if w := fresh.Words(ctx, "chat_messages", msg, "", sealed); w != "" {
		t.Fatalf("under the destroyed key: %q", w)
	}

	// recalled: kept 30 days for a report, then only "recalled"
	o, rc := riderChatOrder(t, s)
	cu := app.RiderChatViewer{CustomerID: rc}
	gone1, err := a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "a while ago"})
	noErr(t, err)
	gone2, err := a.RiderChatSend(ctx, cu, o.ID, app.RiderChatInput{Kind: "text", Text: "just now"})
	noErr(t, err)
	noErr(t, a.RiderChatRecall(ctx, cu, o.ID, gone1.ID))
	noErr(t, a.RiderChatRecall(ctx, cu, o.ID, gone2.ID))
	_, err = a.DB.Exec(ctx, `UPDATE rider_messages SET recalled_at = now() - interval '31 days' WHERE id=$1`, gone1.ID)
	noErr(t, err)
	noErr(t, a.ClearRecalled(ctx))
	if w := storedWords(t, "rider_messages", gone1.ID); w != "" {
		t.Fatalf("a month after the recall: %q", w)
	}
	if w := storedWords(t, "rider_messages", gone2.ID); w != "just now" {
		t.Fatalf("recalled today: %q", w)
	}
}

// letters spells a unique word's digits as letters: digits in a row read
// as a phone number in some conversations.
func letters(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return 'a' + (r - '0')
		}
		return r
	}, s)
}

func sealedKeyOf(t *testing.T, table string, id int64) int32 {
	t.Helper()
	var sealed []byte
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT sealed FROM `+table+` WHERE id=$1`, id).Scan(&sealed))
	return app.SealedKey(sealed)
}
