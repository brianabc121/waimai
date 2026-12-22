package app_test

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// person is a staff account of its own: the store's staff actor is shared by
// every test, and 常用备注 belong to one person.
func person(t *testing.T) app.Actor {
	t.Helper()
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `INSERT INTO users (username, password_hash, display_name)
		VALUES ($1, '!', '收银 小陈') RETURNING id`, uniq("nm-")).Scan(&id))
	return app.Actor{Type: "staff", ID: id}
}

// texts are a list's phrases in order, item notes with their item.
func texts(rows []app.NoteMemoryRow) string {
	out := []string{}
	for _, r := range rows {
		s := r.Text
		if r.ItemID != 0 {
			s = fmt.Sprintf("%s@%d", s, r.ItemID)
		}
		out = append(out, fmt.Sprintf("%s×%d", s, r.Uses))
	}
	return fmt.Sprint(out)
}

// What a phrase is (docs/NOTE_MEMORY_DESIGN.md §4): between commas,
// semicolons, full stops and new lines, each once (、 joins one wish); not
// long, not seven digits or more, not without a letter.
func TestNotePhrases(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"少放辣，分开打包", "[少放辣 分开打包]"},
		{" 少放辣 , 少放辣，多给纸巾；不要葱;汤分开。\n到了打电话 ", "[少放辣 多给纸巾 不要葱 汤分开 到了打电话]"},
		{"葱、蒜都不要，炸老一点", "[葱、蒜都不要 炸老一点]"},
		{"到了打 0917 123 4567", "[]"},      // a phone: seven digits or more
		{"房间 802", "[房间 802]"},           // a room is not a phone
		{"！！！，123，😀", "[]"},              // no letter
		{"这一句写得非常非常长一共超过了二十个字的样子", "[]"}, // over 20
		{"no ice, less sugar", "[no ice less sugar]"},
		// a number written across the commas and full stops that split
		// phrases is still one number (review 21f1e0c B40-11)
		{"tel 0917, 123, 4567 ok", "[]"},
		{"电话0917,1234567", "[]"},
		{"少放辣，电话 0917.123.4567", "[少放辣]"},
		{"房间 802，3 楼", "[房间 802 3 楼]"}, // four digits: a room and a floor
	} {
		if got := fmt.Sprint(app.NotePhrases(c.in)); got != c.want {
			t.Errorf("%q: %s, want %s", c.in, got, c.want)
		}
	}
}

// A staff member's own phrases (docs/NOTE_MEMORY_DESIGN.md §3–§5, §10): kept
// from the rounds they send, the tables they open and the deliveries they
// take, only what went through, by note; read by them alone, taken out one
// at a time; not what a key sent, a guest at the table wrote, or the store's
// own tags; the most written lately first; forgotten after half a year and
// past 200 (§10 清理).
func TestStaffNoteMemory(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp
	chen, lin := person(t), person(t)

	// the store has 不要葱 as a tag of the item note
	var tpl int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM option_templates WHERE branch_id=$1 AND purpose='item_note'`, s.branchID).Scan(&tpl))
	_, err := a.DB.Exec(ctx, `INSERT INTO option_template_items (template_id, name) VALUES ($1, '不要葱')`, tpl)
	noErr(t, err)

	tb, err := a.SaveTable(ctx, s.branchID, 0, app.TableInput{Name: uniq("M"), Active: true})
	noErr(t, err)
	// the table opened with 生日 tapped and 小孩的先上 written (其他)
	bill, err := a.OpenTable(ctx, tb, 3, []string{"生日", "小孩的先上"}, chen)
	noErr(t, err)
	a.RememberTableNotes(ctx, chen, bill, []string{"小孩的先上", "不在这桌的"})
	sid := bill.SessionID
	line := func(item int64, note string) app.QuoteLineInput {
		l := app.QuoteLineInput{ItemID: item, Qty: 1, Note: note}
		if item == s.chicken {
			l.OptionIDs = []int64{s.spiceMild}
		}
		return l
	}
	// 小陈 sends two rounds: 炸脆一点 twice on the chicken, 少放辣 on the
	// chicken and the tea; 不要葱 is the store's tag; the round's 8点前上完 was
	// written, 先上饮料 tapped
	in := batch(line(s.chicken, "炸脆一点，少放辣，不要葱"), line(s.tea, "少放辣"))
	in.RoundTags, in.HandTags = []string{"先上饮料", "8点前上完"}, []string{"8点前上完", "没在这一轮"}
	key := uniq("k")
	_, err = a.AddBatch(ctx, sid, "staff", key, in, chen)
	noErr(t, err)
	// the same round again (a retry) counts nothing
	_, err = a.AddBatch(ctx, sid, "staff", key, in, chen)
	noErr(t, err)
	_, err = a.AddBatch(ctx, sid, "staff", uniq("k"), batch(line(s.chicken, "炸脆一点")), chen)
	noErr(t, err)
	// a guest at the table and a key: not anybody's
	_, err = a.AddBatch(ctx, sid, "qr", uniq("k"), batch(line(s.chicken, "加急")), app.Actor{Type: "guest"})
	noErr(t, err)
	api := keyActor(t)
	_, err = a.AddBatch(ctx, sid, "staff", uniq("k"), batch(line(s.chicken, "接口写的")), api)
	noErr(t, err)
	// a round refused (the table is another's to close) keeps nothing
	_, err = a.AddBatch(ctx, sid+999999, "staff", uniq("k"), batch(line(s.chicken, "没送出去")), chen)
	if err == nil {
		t.Fatal("a round on no table went through")
	}

	// 小陈 takes a delivery: an item note, the order's and the one staff see
	member := app.MemberInput{Phone: "+639170005678", Source: "wechat", AddressLine: "1 Test St"}
	_, err = a.PlaceStaffOrder(ctx, s.branchID, chen, uniq("k"), app.StaffOrderInput{Member: member, ServiceType: "delivery", ZoneID: &s.zoneID,
		Items: []app.StaffLine{{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}, Note: "少放辣"}},
		Note:  "到了打电话 09171234567，放保安亭", StaffNote: "熟客，现金到付"})
	noErr(t, err)
	// 小林 writes their own
	_, err = a.PlaceStaffOrder(ctx, s.branchID, lin, uniq("k"), app.StaffOrderInput{Member: member, ServiceType: "delivery", ZoneID: &s.zoneID,
		Items: []app.StaffLine{{ItemID: s.tea, Qty: 1, Note: "去冰"}}, Note: "放门口"})
	noErr(t, err)
	_, err = a.PlaceStaffOrder(ctx, s.branchID, api, uniq("k"), app.StaffOrderInput{Member: member, ServiceType: "delivery", ZoneID: &s.zoneID,
		Items: []app.StaffLine{{ItemID: s.tea, Qty: 1}}, Note: "接口的备注"})
	noErr(t, err)

	m, err := a.NoteMemory(ctx, app.NoteOwnerStaff, chen.ID)
	noErr(t, err)
	want := fmt.Sprintf("[少放辣@%d×2 炸脆一点@%d×2 少放辣@%d×1]", s.chicken, s.chicken, s.tea)
	if got := texts(m.Item); got != want {
		t.Fatalf("item: %s, want %s", got, want)
	}
	if texts(m.Round) != "[8点前上完×1]" || texts(m.Table) != "[小孩的先上×1]" {
		t.Fatalf("round %s, table %s", texts(m.Round), texts(m.Table))
	}
	// the phone is not kept: 到了打电话 09171234567 has eleven digits
	if texts(m.Order) != "[放保安亭×1]" || texts(m.Inner) != "[熟客×1 现金到付×1]" {
		t.Fatalf("order %s, inner %s", texts(m.Order), texts(m.Inner))
	}
	m2, err := a.NoteMemory(ctx, app.NoteOwnerStaff, lin.ID)
	noErr(t, err)
	if texts(m2.Item) != fmt.Sprintf("[去冰@%d×1]", s.tea) || texts(m2.Order) != "[放门口×1]" || len(m2.Round)+len(m2.Inner) != 0 {
		t.Fatalf("小林: %+v", m2)
	}
	mk, err := a.NoteMemory(ctx, app.NoteOwnerStaff, api.ID)
	noErr(t, err)
	if len(mk.Item)+len(mk.Order) != 0 {
		t.Fatalf("a key's words were kept: %+v", mk)
	}

	// what was written lately and often comes first: 少放辣 written 40 days
	// ago counts a little over half of once more
	_, err = a.DB.Exec(ctx, `UPDATE note_memory SET last_at = now() - interval '40 days' WHERE owner_id=$1 AND text='少放辣'`, chen.ID)
	noErr(t, err)
	m, err = a.NoteMemory(ctx, app.NoteOwnerStaff, chen.ID)
	noErr(t, err)
	if want := fmt.Sprintf("[炸脆一点@%d×2 少放辣@%d×2 少放辣@%d×1]", s.chicken, s.chicken, s.tea); texts(m.Item) != want {
		t.Fatalf("item after 40 days: %s, want %s", texts(m.Item), want)
	}
	if sc := m.Item[1].Score; sc < 0.79 || sc > 0.80 { // 2 × 0.5^(40/30) = 0.794
		t.Fatalf("score after 40 days: %v", sc)
	}
	// written again: what it was, halved by the days, and one more
	_, err = a.AddBatch(ctx, sid, "staff", uniq("k"), batch(line(s.chicken, "少放辣")), chen)
	noErr(t, err)
	m, err = a.NoteMemory(ctx, app.NoteOwnerStaff, chen.ID)
	noErr(t, err)
	if r := m.Item[1]; m.Item[0].Text != "炸脆一点" || r.Text != "少放辣" || r.ItemID != s.chicken || r.Uses != 3 || r.Score < 1.79 || r.Score > 1.80 {
		t.Fatalf("written again: %+v", m.Item)
	}

	// taken out: every item's 少放辣 goes; the others stay; another's untouched
	noErr(t, a.ForgetNote(ctx, app.NoteOwnerStaff, chen.ID, app.MemItem, "少放辣"))
	noErr(t, a.ForgetNote(ctx, app.NoteOwnerStaff, chen.ID, app.MemOrder, "放门口")) // 小林's, not 小陈's
	m, err = a.NoteMemory(ctx, app.NoteOwnerStaff, chen.ID)
	noErr(t, err)
	if texts(m.Item) != fmt.Sprintf("[炸脆一点@%d×2]", s.chicken) {
		t.Fatalf("after forgetting: %s", texts(m.Item))
	}
	m2, err = a.NoteMemory(ctx, app.NoteOwnerStaff, lin.ID)
	noErr(t, err)
	if texts(m2.Order) != "[放门口×1]" {
		t.Fatalf("小林's was taken: %s", texts(m2.Order))
	}
	if err := a.ForgetNote(ctx, app.NoteOwnerCustomer, chen.ID, app.MemInner, "x"); err == nil {
		t.Fatal("customers have no note only staff see")
	}

	// cleanup: half a year unwritten goes; past 200 in one note the least go
	_, err = a.DB.Exec(ctx, `UPDATE note_memory SET last_at = now() - interval '181 days' WHERE owner_id=$1 AND field='table'`, chen.ID)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `INSERT INTO note_memory (owner_kind, owner_id, field, text, uses, score, last_at)
		SELECT 'staff', $1, 'inner', '第' || g || '句', 1, g, now() FROM generate_series(1, 205) g`, chen.ID)
	noErr(t, err)
	noErr(t, a.Cleanup(ctx))
	m, err = a.NoteMemory(ctx, app.NoteOwnerStaff, chen.ID)
	noErr(t, err)
	if len(m.Table) != 0 || len(m.Inner) != 200 || m.Inner[0].Text != "第205句" || slices.ContainsFunc(m.Inner, func(r app.NoteMemoryRow) bool { return r.Text == "熟客" }) {
		t.Fatalf("after cleanup: table %d, inner %d first %s", len(m.Table), len(m.Inner), m.Inner[0].Text)
	}
}

// A customer's own phrases (docs/NOTE_MEMORY_DESIGN.md §3, §7, Q5, Q10,
// Q12): kept from the orders they place themselves and the rounds they send
// from a table they scanned signed in, the item's and the order's notes; not
// a retry, not what staff placed for their number, not a tablet's; read by
// them alone; turned off, what was kept goes and nothing more is kept;
// cleared at once; gone with the account.
func TestCustomerNoteMemory(t *testing.T) {
	s := newStore(t, false)
	ctx := context.Background()
	a := testApp
	ann, annPhone := customer(t)
	bob, _ := customer(t)

	// the store has 不要葱 as a tag of the item note
	var tpl int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM option_templates WHERE branch_id=$1 AND purpose='item_note'`, s.branchID).Scan(&tpl))
	_, err := a.DB.Exec(ctx, `INSERT INTO option_template_items (template_id, name) VALUES ($1, '不要葱')`, tpl)
	noErr(t, err)

	chicken := func(note string) app.QuoteLineInput {
		return app.QuoteLineInput{ItemID: s.chicken, Qty: 1, OptionIDs: []int64{s.spiceMild}, Note: note}
	}
	order := func(key, note string, lines ...app.QuoteLineInput) {
		t.Helper()
		q, err := a.CreateQuote(ctx, s.slug, app.QuoteInput{ServiceType: "pickup", Items: lines}, annPhone)
		noErr(t, err)
		_, err = a.PlaceOrder(ctx, s.slug, annPhone, key, app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann", Note: note})
		noErr(t, err)
	}
	mem := func(id int64) *app.NoteMemoryList {
		t.Helper()
		m, err := a.CustomerNoteMemory(ctx, id)
		noErr(t, err)
		return m
	}

	// Ann orders: 不要葱 is the store's tag; the same order again (a retry) counts nothing
	key := uniq("k")
	tea := app.QuoteLineInput{ItemID: s.tea, Qty: 1, Note: "去冰"}
	order(key, "少放辣，分开打包", chicken("炸脆一点，不要葱"), tea)
	order(key, "少放辣，分开打包", chicken("炸脆一点，不要葱"), tea)
	// staff take a delivery for Ann's number: the staff's words, not Ann's (Q12)
	_, err = a.PlaceStaffOrder(ctx, s.branchID, person(t), uniq("k"), app.StaffOrderInput{ServiceType: "delivery", ZoneID: &s.zoneID,
		Member: app.MemberInput{Phone: annPhone, Source: "wechat", AddressLine: "1 Test St"},
		Items:  []app.StaffLine{{ItemID: s.tea, Qty: 1, Note: "店员写的"}}, Note: "店员的备注"})
	noErr(t, err)
	m := mem(ann)
	if want := fmt.Sprintf("[去冰@%d×1 炸脆一点@%d×1]", s.tea, s.chicken); texts(m.Item) != want || texts(m.Order) != "[分开打包×1 少放辣×1]" {
		t.Fatalf("after ordering: item %s, order %s", texts(m.Item), texts(m.Order))
	}
	if m.Remember == nil || !*m.Remember || m.Round != nil || m.Inner != nil {
		t.Fatalf("a customer's list: %+v", m)
	}

	// Ann scans a table signed in (Q5): kept; on the table's tablet: nobody's
	tb, err := a.SaveTable(ctx, s.branchID, 0, app.TableInput{Name: uniq("C"), Active: true})
	noErr(t, err)
	bill, err := a.OpenTable(ctx, tb, 2, nil, s.staff)
	noErr(t, err)
	round := func(source string, who int64, note string) {
		t.Helper()
		in := batch(chicken(note))
		in.Customer = who
		_, err := a.AddBatch(ctx, bill.SessionID, source, uniq("k"), in, app.Actor{Type: "guest"})
		noErr(t, err)
	}
	round("qr", ann, "少放辣")
	round("ipad", ann, "平板写的")
	m = mem(ann)
	if want := fmt.Sprintf("[少放辣@%d×1 去冰@%d×1 炸脆一点@%d×1]", s.chicken, s.tea, s.chicken); texts(m.Item) != want {
		t.Fatalf("after the table: %s, want %s", texts(m.Item), want)
	}
	// Bob reads only Bob's own: none
	if mb := mem(bob); len(mb.Item)+len(mb.Order) != 0 {
		t.Fatalf("Bob reads Ann's: %+v", mb)
	}

	// turned off: what was kept goes, and nothing more is kept
	m, err = a.SetRememberNotes(ctx, ann, false)
	noErr(t, err)
	if len(m.Item)+len(m.Order) != 0 || *m.Remember {
		t.Fatalf("turned off: %+v", m)
	}
	order(uniq("k"), "放门口", chicken("炸脆一点"))
	round("qr", ann, "少放辣")
	if m = mem(ann); len(m.Item)+len(m.Order) != 0 {
		t.Fatalf("kept while off: %+v", m)
	}
	// on again: kept again; one taken out, then all
	_, err = a.SetRememberNotes(ctx, ann, true)
	noErr(t, err)
	order(uniq("k"), "放门口，不用敲门", chicken("炸脆一点"))
	noErr(t, a.ForgetNote(ctx, app.NoteOwnerCustomer, ann, app.MemOrder, "放门口"))
	if m = mem(ann); texts(m.Order) != "[不用敲门×1]" || len(m.Item) != 1 {
		t.Fatalf("one taken out: order %s, item %s", texts(m.Order), texts(m.Item))
	}
	if err := a.ForgetNote(ctx, app.NoteOwnerCustomer, ann, app.MemRound, "x"); err == nil {
		t.Fatal("customers have no round notes")
	}
	noErr(t, a.ForgetAllNotes(ctx, app.NoteOwnerCustomer, ann))
	if m = mem(ann); len(m.Item)+len(m.Order) != 0 || !*m.Remember {
		t.Fatalf("cleared: %+v", m)
	}

	// Bob's phrases go with the account, and none are kept after
	round("qr", bob, "多给纸巾")
	if texts(mem(bob).Item) != fmt.Sprintf("[多给纸巾@%d×1]", s.chicken) {
		t.Fatalf("Bob at the table: %s", texts(mem(bob).Item))
	}
	noErr(t, a.CloseAccount(ctx, bob, "注销"))
	round("qr", bob, "注销以后")
	var left int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM note_memory WHERE owner_kind='customer' AND owner_id=$1`, bob).Scan(&left))
	if _, err := a.CustomerNoteMemory(ctx, bob); err == nil || left != 0 {
		t.Fatalf("closed account: %d phrases left, read %v", left, err)
	}
}
