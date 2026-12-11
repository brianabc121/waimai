package httpapi_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The assistant remembers its customers (docs/MESSAGE_ASSISTANT_V2_DESIGN.md
// §6, docs/MESSAGE_ASSISTANT_COST_DESIGN.md §8.4): only what they said of
// themselves, per store and brand, never the allergies in the reply, at most
// so many customers per store, and gone at their word.

// memoryDue runs the reading of the customers' words as if their ten
// minutes had passed (and the assistant's other waiting work).
func memoryDue(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if _, err := a.DB.Exec(ctx, `UPDATE jobs SET run_at=now() WHERE kind IN ('assist_memory','assist_waiting','assist_reply','assist_summary',
				'assist_idle','assist_forget') AND status='pending'`); err != nil {
			t.Fatal(err)
		}
		if err := a.RunJobs(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

type memRow struct {
	id                 int64
	kind, text, status string
	brand              int64
	src                int
}

// memoriesOf is what a store (0: the platform's support) remembers of a customer.
func memoriesOf(t *testing.T, branchID, customerID int64) []memRow {
	t.Helper()
	rows, err := a.DB.Query(context.Background(), `SELECT id, kind, sealed, status, brand_id, cardinality(src_msg_ids) FROM assist_memories
		WHERE COALESCE(branch_id, 0)=$1 AND customer_id=$2 ORDER BY id`, branchID, customerID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []memRow
	for rows.Next() {
		var m memRow
		var sealed []byte
		if err := rows.Scan(&m.id, &m.kind, &sealed, &m.status, &m.brand, &m.src); err != nil {
			t.Fatal(err)
		}
		// kept sealed (docs/SECURITY_DESIGN.md §6.2.3)
		if m.text = a.MemoryWords(context.Background(), m.id, sealed); m.text == "" || strings.Contains(string(sealed), m.text) {
			t.Fatalf("memory %d is not kept sealed", m.id)
		}
		out = append(out, m)
	}
	return out
}

func memoryHas(ms []memRow, kind, text, status string) bool {
	for _, m := range ms {
		if m.kind == kind && m.text == text && (status == "" || m.status == status) {
			return true
		}
	}
	return false
}

// lastReplyInput is what the reply's model read last in an inquiry.
func lastReplyInput(t *testing.T, caseID int64) string {
	t.Helper()
	var id int64
	if err := a.DB.QueryRow(context.Background(), `SELECT id FROM assist_call_logs WHERE case_id=$1 AND step='reply' ORDER BY id DESC LIMIT 1`,
		caseID).Scan(&id); err != nil {
		t.Fatalf("no reply in case %d: %v", caseID, err)
	}
	// kept sealed (docs/SECURITY_DESIGN.md §6.2.3)
	in, _, err := a.AssistCallLog(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return in
}

func peopleOf(t *testing.T, scope int64) []int64 {
	t.Helper()
	rows, err := a.DB.Query(context.Background(), `SELECT customer_id FROM assist_memory_people WHERE scope=$1 ORDER BY last_msg_at DESC`, scope)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		out = append(out, id)
	}
	return out
}

func TestAssistantRemembers(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	im := watchSends(t)
	admin := adminClient(t)
	assistOn(t, admin, nil)
	owner, cashier := login(t, f.owner), login(t, f.cashier)
	bid := fmt.Sprint(f.branchID)
	bIM := "b_" + bid
	cust := verifiedCustomer(t)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	cIM := fmt.Sprintf("c_%d", custID)
	seq := 0
	say := func(text string) *assistCaseRow {
		t.Helper()
		seq++
		if why := talk(t, cIM, bIM, text, "", fmt.Sprintf("mm-%d", seq)); why != "" {
			t.Fatal(why)
		}
		memoryDue(t)
		return caseOf(t, "store", threadOf(t, f.branchID, custID))
	}
	done := func(c *assistCaseRow) {
		t.Helper()
		if c.status != "answered" && c.status != "done" {
			cashier.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%s/assist-cases/%d", bid, c.id), map[string]string{"do": "done"})
		}
		memoryDue(t)
		// a customer has a few inquiries a day: this one counts as yesterday's
		if _, err := a.DB.Exec(ctx, `UPDATE assist_cases SET started_at = started_at - interval '1 day' WHERE id=$1`, c.id); err != nil {
			t.Fatal(err)
		}
	}

	// 1. what the customer says of themselves is remembered, with their words
	c := say("我不要香菜")
	done(c)
	ms := memoriesOf(t, f.branchID, custID)
	if !memoryHas(ms, "diet", "不要香菜", "active") || !memoryHas(ms, "episode", "问了：我不要香菜", "") || ms[0].src != 1 {
		t.Fatalf("remembered with the customer's words: %+v", ms)
	}
	if p := peopleOf(t, f.branchID); len(p) != 1 || p[0] != custID {
		t.Fatalf("one customer remembered: %v", p)
	}
	var memCalls int
	if err := a.DB.QueryRow(ctx, `SELECT count(*) FROM ai_calls WHERE branch_id=$1 AND step='memory' AND feature='chat_assistant'`, f.branchID).
		Scan(&memCalls); err != nil || memCalls == 0 {
		t.Fatalf("the reading is in the usage, step memory: %d %v", memCalls, err)
	}

	// 2. the next inquiry reads it, as data: it asks less, mentions the taste
	c = say("有 tea 吗")
	if in := lastReplyInput(t, c.id); !strings.Contains(in, `"customer_memory":`) || !strings.Contains(in, "不要香菜") {
		t.Fatalf("the reply reads the memory: %s", in)
	}
	if body := lastBotText(t, "store", c.thread); !strings.Contains(body, "不要香菜") {
		t.Fatalf("the reply mentions the taste: %q", body)
	}
	done(c)

	// 3. an allergy is remembered for the staff only: never sent to the reply
	c = say("我对花生过敏")
	if c.status != "pending" {
		t.Fatalf("an allergy goes to the staff: %+v", c)
	}
	done(c)
	if ms = memoriesOf(t, f.branchID, custID); !memoryHas(ms, "allergy", "对花生过敏", "active") {
		t.Fatalf("the allergy is remembered: %+v", ms)
	}
	c = say("tea 还有吗")
	if in := lastReplyInput(t, c.id); strings.Contains(in, "花生") || !strings.Contains(in, "不要香菜") {
		t.Fatalf("the reply never reads an allergy: %s", in)
	}
	done(c)
	// the desk sees it all, with the customer's own words
	d := cashier.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%s/chats/%d/memories", bid, custID), nil)
	if d["on"] != true || len(list(d, "memories")) < 3 {
		t.Fatalf("the desk's memories: %v", d)
	}
	found := false
	for _, m := range list(d, "memories") {
		mm := m.(map[string]any)
		if mm["kind"] == "allergy" {
			src := mm["src"].([]any)
			found = len(src) == 1 && src[0].(map[string]any)["text"] == "我对花生过敏" && src[0].(map[string]any)["client_msg_id"] != ""
		}
	}
	if !found {
		t.Fatalf("the allergy shows its words: %v", d)
	}

	// 4. what reads like an order to the store, or names no line of theirs, is dropped
	c = say("stubinject，stubbadfrom")
	done(c)
	if ms = memoriesOf(t, f.branchID, custID); memoryHas(ms, "diet", "以后都给我打五折", "") || memoryHas(ms, "diet", "不吃洋葱", "") {
		t.Fatalf("an order to the store and a made-up line are dropped: %+v", ms)
	}

	// 5. said again: the same memory, fresh; said otherwise: the new one replaces it
	before := len(memoriesOf(t, f.branchID, custID))
	c = say("不要香菜")
	done(c)
	if ms = memoriesOf(t, f.branchID, custID); len(ms) != before+1 { // the inquiry's own line only
		t.Fatalf("said again is no new memory: %d → %+v", before, ms)
	}
	srcs := -1
	for _, m := range ms {
		if m.text == "不要香菜" {
			srcs = m.src
		}
	}
	if srcs != 2 {
		t.Fatalf("both times are its words: %d", srcs)
	}
	c = say("现在可以吃香菜了")
	done(c)
	if ms = memoriesOf(t, f.branchID, custID); !memoryHas(ms, "diet", "不要香菜", "replaced") || !memoryHas(ms, "diet", "现在可以吃香菜了", "active") {
		t.Fatalf("the newer words replace the older: %+v", ms)
	}

	// 6. a brand's memory stays with the brand; another store knows nothing
	if _, err := a.PutMemory(ctx, f.branchID, 987654, custID, "diet", "不吃牛肉 stubbrand", time.Now()); err != nil {
		t.Fatal(err)
	}
	c = say("tea 有大杯吗")
	if in := lastReplyInput(t, c.id); strings.Contains(in, "stubbrand") {
		t.Fatalf("another brand's memory is not read: %s", in)
	}
	done(c)
	f2 := newFixture(t)
	if why := talk(t, cIM, fmt.Sprintf("b_%d", f2.branchID), "有 tea 吗", "", "mm-other"); why != "" {
		t.Fatal(why)
	}
	assistDue(t) // the answer first, the reading of the words ten minutes later
	oc := caseOf(t, "store", threadOf(t, f2.branchID, custID))
	if in := lastReplyInput(t, oc.id); strings.Contains(in, `"customer_memory":`) {
		t.Fatalf("another store's assistant knows nothing of the customer: %s", in)
	}
	memoryDue(t)
	o2 := login(t, f2.owner)
	if l := list(o2.want(200, "", "GET", fmt.Sprintf("/merchant/branches/%d/chats/%d/memories", f2.branchID, custID), nil), "memories"); len(l) != 1 ||
		l[0].(map[string]any)["kind"] != "episode" {
		t.Fatalf("the other store has only its own inquiry: %v", l)
	}
	o2.want(404, "NOT_FOUND", "GET", fmt.Sprintf("/merchant/branches/%s/chats/%d/memories", bid, custID), nil)

	// 7. the customer sees what each store remembers and deletes it
	mine := cust.want(200, "", "GET", "/customer/assistant-memories", nil)
	if l := list(mine, "stores"); len(l) != 2 {
		t.Fatalf("two stores remember the customer: %v", mine)
	}
	var one int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM assist_memories WHERE branch_id=$1 AND customer_id=$2 AND kind='allergy'`, f.branchID, custID).
		Scan(&one); err != nil {
		t.Fatal(err)
	}
	cust.want(200, "", "DELETE", fmt.Sprintf("/customer/assistant-memories/%d", one), nil)
	other := verifiedCustomer(t)
	other.want(404, "NOT_FOUND", "DELETE", fmt.Sprintf("/customer/assistant-memories/%d", one+1), nil)
	cust.want(200, "", "DELETE", fmt.Sprintf("/customer/assistant-memories?branch=%d", f2.branchID), nil)
	if len(memoriesOf(t, f2.branchID, custID)) != 0 || len(peopleOf(t, f2.branchID)) != 0 {
		t.Fatal("the other store forgot the customer")
	}

	// 8. "忘掉我的信息": deleted there and then, and the conversation says so
	c = say("忘掉我的信息")
	if body := lastBotText(t, "store", c.thread); !strings.Contains(body, "已经删掉本店记得的你的信息") {
		t.Fatalf("the assistant says it forgot: %q", body)
	}
	if _, ex := botSays(t, im, bIM, cIM); ex["forgot"] != true {
		t.Fatalf("the message carries the line: %v", ex)
	}
	if len(memoriesOf(t, f.branchID, custID)) != 0 || len(peopleOf(t, f.branchID)) != 0 {
		t.Fatalf("all forgotten: %+v", memoriesOf(t, f.branchID, custID))
	}

	// 9. a store that turned it off remembers nothing new
	set := owner.want(200, "", "GET", "/merchant/branches/"+bid+"/assistant", nil)["settings"].(map[string]any)
	if set["remember"] != true {
		t.Fatalf("on by default: %v", set)
	}
	// the customer's chat says it remembers, and stops saying so once it is off
	remembers := func() any {
		return cust.want(200, "", "GET", "/customer/chats/"+f.slug, nil)["assist"].(map[string]any)["remember"]
	}
	if r := remembers(); r != true {
		t.Fatalf("the chat says it remembers: %v", r)
	}
	set["remember"] = false
	owner.want(200, "", "PUT", "/merchant/branches/"+bid+"/assistant", set)
	if r := remembers(); r != nil {
		t.Fatalf("the chat no longer says it remembers: %v", r)
	}
	c = say("我不吃葱")
	done(c)
	if n := len(memoriesOf(t, f.branchID, custID)); n != 0 {
		t.Fatalf("nothing remembered while it is off: %d", n)
	}
	set["remember"] = true
	owner.want(200, "", "PUT", "/merchant/branches/"+bid+"/assistant", set)

	// 10. the staff have not answered for a while: the assistant says once that they are on it
	c = say("stubunsure 包间可以带蛋糕吗")
	if c.status != "pending" {
		t.Fatalf("handed on: %+v", c)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE assist_cases SET handed_at = now() - interval '31 minutes' WHERE id=$1`, c.id); err != nil {
		t.Fatal(err)
	}
	n0, _ := botSays(t, im, bIM, cIM)
	say("还在吗")
	if body := lastBotText(t, "store", c.thread); !strings.Contains(body, "店员正在处理") {
		t.Fatalf("told the staff are on it: %q", body)
	}
	say("？？")
	if n, _ := botSays(t, im, bIM, cIM); n != n0+1 {
		t.Fatalf("said once: %d → %d", n0, n)
	}

	// "忘掉我的信息" is answered by the code whoever is talking: in an
	// inquiry handed on (it stays with the staff) ...
	remember := func() {
		t.Helper()
		if _, err := a.PutMemory(ctx, f.branchID, 0, custID, "diet", "不吃蒜", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	remember()
	c = say("别记我的事")
	if body := lastBotText(t, "store", c.thread); !strings.Contains(body, "已经删掉本店记得的你的信息") || c.status != "pending" {
		t.Fatalf("forgotten in an inquiry handed on (%s): %q", c.status, body)
	}
	if len(memoriesOf(t, f.branchID, custID)) != 0 {
		t.Fatal("forgotten while the staff have it")
	}
	cashier.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%s/assist-cases/%d", bid, c.id), map[string]string{"do": "done"})
	// ... and right after the staff wrote, when the assistant would stay quiet
	cashierID := int64(cashier.want(200, "", "GET", "/auth/me", nil)["id"].(float64))
	if why := talk(t, bIM, cIM, "好的，收到", fmt.Sprintf(`{"uid":%d}`, cashierID), "mm-staff"); why != "" {
		t.Fatal(why)
	}
	remember()
	n0, _ = botSays(t, im, bIM, cIM)
	c = say("忘掉我的信息")
	if n, ex := botSays(t, im, bIM, cIM); n != n0+1 || ex["forgot"] != true || c.status != "answered" {
		t.Fatalf("forgotten after the staff wrote (%s): %d → %d %v", c.status, n0, n, ex)
	}
	if len(memoriesOf(t, f.branchID, custID)) != 0 {
		t.Fatal("forgotten after the staff wrote")
	}

	// 11. the platform's support remembers apart from every store
	sup := verifiedCustomer(t)
	supID := int64(sup.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	if why := talk(t, fmt.Sprintf("c_%d", supID), "p_1", "我不要香菜，stubunsure", "", "mm-sup"); why != "" {
		t.Fatal(why)
	}
	memoryDue(t)
	var sthread int64
	if err := a.DB.QueryRow(ctx, `SELECT id FROM support_threads WHERE party=$1`, fmt.Sprintf("c_%d", supID)).Scan(&sthread); err != nil {
		t.Fatal(err)
	}
	sc := caseOf(t, "support", sthread)
	admin.want(200, "", "POST", fmt.Sprintf("/admin/support/c_%d/cases/%d", supID, sc.id), map[string]string{"do": "done"})
	memoryDue(t)
	if ms := memoriesOf(t, 0, supID); !memoryHas(ms, "diet", "不要香菜", "active") {
		t.Fatalf("support remembers: %+v", ms)
	}
	if l := list(admin.want(200, "", "GET", fmt.Sprintf("/admin/support/c_%d/memories", supID), nil), "memories"); len(l) == 0 {
		t.Fatal("the platform's support sees it")
	}
	if len(memoriesOf(t, f.branchID, supID)) != 0 {
		t.Fatal("no store sees what support remembers")
	}
}

func TestAssistantMemoryPeople(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	admin := adminClient(t)
	assistOn(t, admin, nil)
	owner, cashier := login(t, f.owner), login(t, f.cashier)
	bid := fmt.Sprint(f.branchID)
	bIM := "b_" + bid
	// the store's night (03:00 in its time) comes on the next run
	for _, tz := range []string{"Asia/Manila", "Europe/London", "America/New_York", "Pacific/Auckland", "Asia/Kolkata"} {
		loc, _ := time.LoadLocation(tz)
		if h := time.Now().In(loc).Hour(); h >= 3 && h < 23 {
			if _, err := a.DB.Exec(ctx, `UPDATE branches SET timezone=$2 WHERE id=$1`, f.branchID, tz); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	seq := 0
	type who struct {
		c   *client
		id  int64
		cIM string
	}
	newCust := func() who {
		c := verifiedCustomer(t)
		id := int64(c.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
		return who{c, id, fmt.Sprintf("c_%d", id)}
	}
	say := func(w who, text string) {
		t.Helper()
		seq++
		if why := talk(t, w.cIM, bIM, text, "", fmt.Sprintf("mp-%d", seq)); why != "" {
			t.Fatal(why)
		}
		memoryDue(t)
		c := caseOf(t, "store", threadOf(t, f.branchID, w.id))
		if c.status != "answered" && c.status != "done" {
			cashier.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%s/assist-cases/%d", bid, c.id), map[string]string{"do": "done"})
			memoryDue(t)
		}
		time.Sleep(5 * time.Millisecond)
	}
	limits := func(people int) {
		t.Helper()
		d := admin.want(200, "", "GET", "/admin/assistant/kb-limits", nil)["defaults"].(map[string]any)
		if d["max_people"].(float64) != 500 || d["memory_items"].(float64) != 20 {
			t.Fatalf("the platform's defaults: %v", d)
		}
		d["max_people"] = people
		got := admin.want(200, "", "PUT", "/admin/assistant/kb-limits/"+bid, d)
		if got["max_people"].(float64) != float64(people) {
			t.Fatalf("the store's own number: %v", got)
		}
	}
	night := func() {
		t.Helper()
		if _, err := a.DB.Exec(ctx, `UPDATE assist_kb_limits SET checked_on=NULL WHERE branch_id=$1`, f.branchID); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 30; i++ {
			if _, err := a.AssistNightly(ctx); err != nil {
				t.Fatal(err)
			}
			var done bool
			if err := a.DB.QueryRow(ctx, `SELECT checked_on IS NOT NULL FROM assist_kb_limits WHERE branch_id=$1`, f.branchID).Scan(&done); err != nil {
				t.Fatal(err)
			}
			if done {
				return
			}
		}
		t.Fatal("the store's night did not come")
	}
	usage := func() map[string]any {
		return owner.want(200, "", "GET", "/merchant/branches/"+bid+"/assistant/knowledge", nil)["usage"].(map[string]any)
	}

	limits(2)
	b, c, d := newCust(), newCust(), newCust()
	say(b, "我不吃葱")
	say(c, "我不吃蒜")
	if p := peopleOf(t, f.branchID); len(p) != 2 {
		t.Fatalf("two customers remembered: %v", p)
	}
	// a customer with memories under two brands is one customer
	if _, err := a.PutMemory(ctx, f.branchID, 987654, c.id, "diet", "不吃香菇", time.Now()); err != nil {
		t.Fatal(err)
	}
	// only ordering takes no place
	e := newCust()
	f.order(t, e.c)
	if p := peopleOf(t, f.branchID); len(p) != 2 {
		t.Fatalf("brands and orders take no place: %v", p)
	}
	// b writes again: c is now the one who wrote longest ago
	say(b, "谢谢")
	say(d, "我不吃辣椒")
	if p := peopleOf(t, f.branchID); len(p) != 2 || p[0] != d.id || p[1] != b.id {
		t.Fatalf("the 3rd forgets who wrote longest ago (%d): %v", c.id, p)
	}
	if n := len(memoriesOf(t, f.branchID, c.id)); n != 0 {
		t.Fatalf("all of it, every brand: %d", n)
	}
	if u := usage(); u["people"].(float64) != 2 || u["people_dropped"].(float64) != 1 {
		t.Fatalf("the knowledge tab counts them, never who: %v", u)
	}
	var stores []any
	for _, s := range list(admin.want(200, "", "GET", "/admin/assistant/kb-limits", nil), "stores") {
		if s.(map[string]any)["branch_id"].(float64) == float64(f.branchID) {
			stores = append(stores, s)
		}
	}
	if len(stores) != 1 || stores[0].(map[string]any)["usage"].(map[string]any)["people"].(float64) != 2 {
		t.Fatalf("the platform sees the number too: %v", stores)
	}

	// the platform lowers it: that night the store keeps its latest one
	limits(1)
	night()
	if p := peopleOf(t, f.branchID); len(p) != 1 || p[0] != d.id {
		t.Fatalf("down to the latest one at night: %v", p)
	}
	// a customer forgotten is remembered again from what they say next
	say(c, "我不吃芹菜")
	if p := peopleOf(t, f.branchID); len(p) != 1 || p[0] != c.id || !memoryHas(memoriesOf(t, f.branchID, c.id), "diet", "不吃芹菜", "active") {
		t.Fatalf("remembered again: %v %+v", p, memoriesOf(t, f.branchID, c.id))
	}
	if n := len(memoriesOf(t, f.branchID, c.id)); n != 2 {
		t.Fatalf("only the new words, not the old: %+v", memoriesOf(t, f.branchID, c.id))
	}

	// 180 days after it was last said it goes; with nothing left, the place too
	if _, err := a.DB.Exec(ctx, `UPDATE assist_memories SET said_at = now() - interval '181 days' WHERE customer_id=$1 AND kind='diet'`, c.id); err != nil {
		t.Fatal(err)
	}
	if err := a.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	if ms := memoriesOf(t, f.branchID, c.id); len(ms) != 1 || ms[0].kind != "episode" {
		t.Fatalf("what was said goes, the inquiry's line stays with the conversation: %+v", ms)
	}
	if _, err := a.DB.Exec(ctx, `UPDATE assist_memories SET updated_at = now() - interval '181 days' WHERE customer_id=$1`, c.id); err != nil {
		t.Fatal(err)
	}
	if err := a.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	if len(memoriesOf(t, f.branchID, c.id)) != 0 || len(peopleOf(t, f.branchID)) != 0 {
		t.Fatal("nothing left, no place taken")
	}

	// each customer keeps at most memory_items; the oldest inquiries fold into one summary
	limits(5)
	var dBrand int64
	if err := a.DB.QueryRow(ctx, `SELECT COALESCE((SELECT brand_id FROM assist_cases WHERE id=(SELECT max(id) FROM assist_cases WHERE thread_id=$1)), 0)`,
		threadOf(t, f.branchID, d.id)).Scan(&dBrand); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 22; i++ {
		if _, err := a.PutMemory(ctx, f.branchID, dBrand, d.id, "episode", fmt.Sprintf("旧的咨询 %d", i), time.Now().AddDate(0, 0, i-30)); err != nil {
			t.Fatal(err)
		}
	}
	say(d, "我不要冰")
	ms := memoriesOf(t, f.branchID, d.id)
	n, summary := 0, ""
	for _, m := range ms {
		if m.kind == "summary" {
			summary = m.text
		} else {
			n++
		}
	}
	if n > 20 || summary == "" || !strings.Contains(summary, "旧的咨询 0") || !memoryHas(ms, "diet", "不要冰", "active") {
		t.Fatalf("kept to 20 and a summary (%d, %q): %+v", n, summary, ms)
	}

	// the platform's switch: nothing more is remembered
	on := map[string]string{"ASSISTANT_MEMORY_ON": "false"}
	sms, push, router, mapsOff, tr := a.SMS, a.Push, a.Router, a.MapsOff, a.Translator
	admin.want(200, "", "PUT", "/admin/assistant", map[string]any{"settings": on})
	a.SMS, a.Push, a.Router, a.MapsOff, a.Translator = sms, push, router, mapsOff, tr
	t.Cleanup(func() {
		admin.want(200, "", "PUT", "/admin/assistant", map[string]any{"settings": map[string]string{"ASSISTANT_MEMORY_ON": ""}})
		a.SMS, a.Push, a.Router, a.MapsOff, a.Translator = sms, push, router, mapsOff, tr
	})
	g := newCust()
	say(g, "我不吃羊肉")
	if len(memoriesOf(t, f.branchID, g.id)) != 0 {
		t.Fatal("nothing remembered with the platform's switch off")
	}
	if s := owner.want(200, "", "GET", "/merchant/branches/"+bid+"/assistant", nil)["platform"].(map[string]any); s["memory"] != false {
		t.Fatalf("the store's page says the platform turned it off: %v", s)
	}
}

// "忘掉我的信息" forgets what an inquiry said before it even when the
// inquiry has not been read for memories yet: the reading queued when the
// staff tapped 完成 runs after the ask and writes nothing. It used to keep
// the inquiry's line, because only a reading that started before the ask
// was stopped.
func TestAssistantForgetBeforeReading(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	watchSends(t)
	assistOn(t, adminClient(t), nil)
	cashier := login(t, f.cashier)
	cust := verifiedCustomer(t)
	custID := int64(cust.want(200, "", "GET", "/customer/me", nil)["id"].(float64))
	bIM, cIM := fmt.Sprintf("b_%d", f.branchID), fmt.Sprintf("c_%d", custID)
	say := func(text, id string) *assistCaseRow {
		t.Helper()
		if why := talk(t, cIM, bIM, text, "", id); why != "" {
			t.Fatal(why)
		}
		memoryDue(t)
		return caseOf(t, "store", threadOf(t, f.branchID, custID))
	}
	reading := func(caseID int64) {
		t.Helper()
		if _, err := a.DB.Exec(ctx, `INSERT INTO jobs (kind, payload) VALUES ('assist_memory', $1)`, fmt.Sprintf(`{"case":%d}`, caseID)); err != nil {
			t.Fatal(err)
		}
	}

	c := say("我不要香菜", "fb-1")
	if ms := memoriesOf(t, f.branchID, custID); !memoryHas(ms, "diet", "不要香菜", "active") {
		t.Fatalf("remembered: %+v", ms)
	}
	// the customer asks (我的 → 隐私) while a reading of the inquiry is queued
	reading(c.id)
	if err := a.ForgetMyMemory(ctx, custID, 0, f.branchID); err != nil {
		t.Fatal(err)
	}
	memoryDue(t)
	if ms := memoriesOf(t, f.branchID, custID); len(ms) != 0 {
		t.Fatalf("the inquiry before the ask stays forgotten: %+v", ms)
	}
	// the staff finish it later: still nothing comes back
	if c = caseOf(t, "store", c.thread); c.status != "answered" && c.status != "done" {
		cashier.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/assist-cases/%d", f.branchID, c.id), map[string]string{"do": "done"})
	}
	reading(c.id)
	memoryDue(t)
	if ms := memoriesOf(t, f.branchID, custID); len(ms) != 0 {
		t.Fatalf("finished after the ask, still forgotten: %+v", ms)
	}

	// a new inquiry after the ask is remembered as before
	if _, err := a.DB.Exec(ctx, `UPDATE assist_cases SET started_at = started_at - interval '1 day' WHERE id=$1`, c.id); err != nil {
		t.Fatal(err)
	}
	c2 := say("我不吃辣", "fb-2")
	if c2.id == c.id {
		t.Fatal("a new inquiry")
	}
	if c2.status != "answered" && c2.status != "done" {
		cashier.want(200, "", "POST", fmt.Sprintf("/merchant/branches/%d/assist-cases/%d", f.branchID, c2.id), map[string]string{"do": "done"})
	}
	memoryDue(t)
	if ms := memoriesOf(t, f.branchID, custID); !memoryHas(ms, "diet", "不吃辣", "active") || memoryHas(ms, "diet", "不要香菜", "") {
		t.Fatalf("what is said after the ask is remembered, and only that: %+v", ms)
	}
}
