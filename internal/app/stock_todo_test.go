package app_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// noonStore puts the store in a zone where it is about noon now, open all
// day: the day's rest (to midnight) holds what the test sells, whenever it
// runs.
func noonStore(t *testing.T, branchID int64) *time.Location {
	t.Helper()
	off := 12 - time.Now().UTC().Hour()
	name := fmt.Sprintf("Etc/GMT%+d", -off)
	if off == 0 {
		name = "Etc/GMT"
	}
	loc, err := time.LoadLocation(name)
	noErr(t, err)
	_, err = testApp.DB.Exec(context.Background(), `UPDATE branches SET timezone=$2, open_time='00:00', close_time='00:00' WHERE id=$1`,
		branchID, name)
	noErr(t, err)
	return loc
}

// 库存待办 and 半成品“该做了” (docs/INVENTORY_FORM_DESIGN.md §10, §12, Q12, Q14).
func TestStockTodo(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	loc := noonStore(t, b.branchID)
	t0 := time.Now()
	today := t0.In(loc).Format(time.DateOnly)
	tomorrow := t0.In(loc).AddDate(0, 0, 1).Format(time.DateOnly)
	pearl := func(alert *int64) {
		t.Helper()
		_, err := a.SaveStockItem(ctx, b.branchID, b.ids["pearl"], app.StockItemInput{Class: "semi", Name: "t-pearl", Unit: "g",
			SemiMode: "stock", BatchQty: 2000 * milli, Parts: []app.StockPart{{StockItemID: b.ids["rawPearl"], Qty: 900 * milli},
				{StockItemID: b.ids["sugar"], Qty: 120 * milli}}, AlertQty: alert}, b.oa)
		noErr(t, err)
	}
	pearl(nil)
	todo := func(step string, u *app.User, at time.Time) *app.StockTodo {
		t.Helper()
		v, err := a.StockTodoAt(ctx, u, b.branchID, at)
		noErr(t, err)
		if !v.Enabled || v.N != len(v.Orders)+len(v.Transfers)+len(v.Makes)+len(v.Counts) {
			t.Fatalf("%s: %+v", step, v)
		}
		return v
	}
	makes := func(v *app.StockTodo) string {
		var out []string
		for _, m := range v.Makes {
			out = append(out, m.Name+":"+m.Why)
		}
		return strings.Join(out, ",")
	}

	// none made yet: due, none left
	v := todo("none made", nil, t0)
	if makes(v) != "t-pearl:out" || *v.Makes[0].Qty != 0 || v.Makes[0].BatchQty != 2000*milli || len(v.Makes[0].Parts) != 2 {
		t.Fatalf("none made: %s %+v", makes(v), v.Makes)
	}
	// a batch made: enough, no line and nothing sold
	b.receive(t, "rawPearl", 1000, 12000, "sugar", 1000, 10000)
	_, err := a.MakeBatch(ctx, nil, b.branchID, app.MakeInput{StockItemID: b.ids["pearl"], Batches: milli}, uniq("m"), b.staff)
	noErr(t, err)
	if v := todo("a batch", nil, t0); len(v.Makes) != 0 {
		t.Fatalf("a batch made: %s", makes(v))
	}
	// 26 cups (1,040 g) sold: 960 g left, below the line of 1,000 g
	tea := b.recipeItem(t, "珍珠奶茶", 10000, app.RecipeRow{StockItemID: b.ids["pearl"], Qty: 40 * milli})
	o := b.place(t, "pickup", []app.QuoteLineInput{{ItemID: tea, Qty: 26}})
	checked(t, "26 cups", o.ID)
	pearl(i64p(1000 * milli))
	v = todo("below the line", nil, time.Now())
	if makes(v) != "t-pearl:low" || *v.Makes[0].Qty != 960*milli || v.Makes[0].Line == nil || *v.Makes[0].Line != 1000*milli {
		t.Fatalf("below the line: %s %+v", makes(v), v.Makes)
	}
	// no line: the same time tomorrow, what was sold from then to closing
	// (1,040 g, the store's one day so far) is more than is left
	pearl(nil)
	next := t0.Add(24 * time.Hour)
	v = todo("tomorrow", nil, next)
	if makes(v) != "t-pearl:use" || *v.Makes[0].Need != 1040*milli || v.Makes[0].From != next.In(loc).Format("15:04") || v.Makes[0].To != "00:00" {
		t.Fatalf("tomorrow: %s %+v", makes(v), v.Makes)
	}
	if v := todo("today, no line", nil, time.Now()); len(v.Makes) != 0 {
		t.Fatalf("today without a line nothing sold after now: %s", makes(v))
	}

	// who is told: the people ticked 做了一批, once a day
	pearl(i64p(1000 * milli))
	maker, _ := b.worker(t, 0)
	only := func(acts ...string) *app.User {
		t.Helper()
		u, _ := b.worker(t, 0)
		noErr(t, a.UpdateStaff(ctx, b.branchID, u.ID, app.StaffPatch{StockActs: &acts}, b.owner))
		_, u2, err := a.LoginTo(ctx, u.Username, "password1", app.EntryWork)
		noErr(t, err)
		return u2
	}
	blindMaker := only("make")
	receiver := only("receive")
	counter := only("count")
	_, err = a.StockAlertsAt(ctx, time.Now())
	noErr(t, err)
	_, err = a.StockAlertsAt(ctx, time.Now())
	noErr(t, err)
	if pushes(t, maker.ID, "sys.push.kc.make_due") != 1 || pushes(t, blindMaker.ID, "sys.push.kc.make_due") != 1 ||
		pushes(t, receiver.ID, "sys.push.kc.make_due") != 0 {
		t.Fatalf("told: %d %d %d", pushes(t, maker.ID, "sys.push.kc.make_due"), pushes(t, blindMaker.ID, "sys.push.kc.make_due"),
			pushes(t, receiver.ID, "sys.push.kc.make_due"))
	}
	var url, names string
	noErr(t, a.DB.QueryRow(ctx, `SELECT payload->'message'->>'url', payload->'message'->'args'->>1 FROM jobs WHERE kind='push'
		AND (payload->>'user_id')::bigint=$1 AND payload->'message'->>'title_key'='sys.push.kc.make_due'`, maker.ID).Scan(&url, &names))
	if url != "/work" || names != "t-pearl" {
		t.Fatalf("told %q %q", url, names)
	}
	// the amounts to who is ticked 查库存 only
	if v := todo("blind", blindMaker, time.Now()); makes(v) != "t-pearl:low" || v.Makes[0].Qty != nil || v.Makes[0].Line != nil {
		t.Fatalf("without 查库存: %+v", v.Makes)
	}
	if v := todo("a receiver", receiver, time.Now()); len(v.Makes) != 0 {
		t.Fatalf("not ticked 做了一批: %s", makes(v))
	}
	// 已经够了: off for today, back tomorrow
	noErr(t, a.MakeEnough(ctx, maker, b.branchID, b.ids["pearl"]))
	noErr(t, a.MakeEnough(ctx, maker, b.branchID, b.ids["pearl"]))
	if v := todo("enough", maker, time.Now()); len(v.Makes) != 0 {
		t.Fatalf("enough for today: %s", makes(v))
	}
	if v := todo("enough, tomorrow", maker, next); makes(v) != "t-pearl:low" {
		t.Fatalf("tomorrow again: %s", makes(v))
	}
	if err := a.MakeEnough(ctx, maker, b.branchID, b.ids["milk"]); !errors.Is(err, app.ErrNotFound) {
		t.Fatalf("milk is not made: %v", err)
	}

	// the orders due: on their delivery day, or the supplier's next one
	dairy := b.supplier(t, app.SupplierInput{Name: "马尼拉乳业", Terms: "cash"})
	order := func(on string, send bool) *app.StockDoc {
		t.Helper()
		d, err := a.SaveOrder(ctx, b.owner, b.branchID, 0, app.OrderInput{SupplierID: dairy, DeliverOn: on,
			Lines: []app.OrderLineInput{{StockItemID: b.ids["milk"], UnitID: &b.box, UnitQty: 2 * milli}}}, b.oa)
		noErr(t, err)
		if send {
			d, err = a.OrderAct(ctx, b.owner, b.branchID, d.ID, "send")
			noErr(t, err)
		}
		return d
	}
	dueToday := order(today, true)
	order(tomorrow, true)
	noDay := order("", true)
	order(today, false)
	nos := func(v *app.StockTodo) []string {
		var out []string
		for _, d := range v.Orders {
			out = append(out, d.No+"@"+v.Due[d.ID])
		}
		return out
	}
	if got := nos(todo("orders", receiver, time.Now())); !slices.Equal(got, []string{dueToday.No + "@" + today}) {
		t.Fatalf("orders due today: %v", got)
	}
	if got := nos(todo("orders tomorrow", receiver, next)); len(got) != 3 || !slices.Contains(got, noDay.No+"@"+tomorrow) {
		t.Fatalf("orders due tomorrow: %v", got)
	}
	if v := todo("not a receiver", counter, time.Now()); len(v.Orders) != 0 {
		t.Fatalf("not ticked 收货: %v", nos(v))
	}

	// a count going on, to who counts
	sheet, err := a.SaveCountSheet(ctx, b.branchID, 0, app.CountSheetInput{Name: uniq("收档"), ItemIDs: []int64{b.ids["tea"]}}, b.oa)
	noErr(t, err)
	if v := todo("no count", counter, time.Now()); len(v.Counts) != 0 {
		t.Fatalf("no count started: %+v", v.Counts)
	}
	_, err = a.StartCount(ctx, nil, b.branchID, sheet.ID, b.staff)
	noErr(t, err)
	if v := todo("a count", counter, time.Now()); len(v.Counts) != 1 || v.Counts[0].ID != sheet.ID || v.N != 1 {
		t.Fatalf("a count going on: %+v", v)
	}
	if v := todo("not a counter", receiver, time.Now()); len(v.Counts) != 0 {
		t.Fatalf("not ticked 盘点: %+v", v.Counts)
	}
}
