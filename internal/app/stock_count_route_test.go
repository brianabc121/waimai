package app_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 盘点的路线和分人 (docs/INVENTORY_FORM_DESIGN.md §9, Q10, Q11): a count
// sheet's places and stock items in the order the owner walks them, a place
// given to someone; a count of it has its lines in that order and its
// places with who counts each; 我来盘这里 takes a place once (the first
// stays), counting in a place takes it; the order of one count changed on
// the phone, for that count only.
func TestStockCountRoute(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	bar, err := a.SaveStockPlace(ctx, b.branchID, 0, "吧台", false)
	noErr(t, err)
	shelf, err := a.SaveStockPlace(ctx, b.branchID, 0, "干货架", false)
	noErr(t, err)
	put := func(key, class, unit string, place int64) {
		_, err := a.SaveStockItem(ctx, b.branchID, b.ids[key], app.StockItemInput{Class: class, Name: "t-" + key, Unit: unit,
			Places: []int64{place}}, b.oa)
		noErr(t, err)
	}
	put("tea", "raw", "g", bar)
	put("syrup", "raw", "ml", bar)
	put("sugar", "raw", "g", shelf)
	put("lid", "pack", "pc", shelf)
	sheet, err := a.SaveCountSheet(ctx, b.branchID, 0, app.CountSheetInput{Name: "收档", ItemIDs: []int64{b.ids["tea"], b.ids["syrup"],
		b.ids["sugar"], b.ids["lid"]}}, b.oa)
	noErr(t, err)
	order := func(step string, r *app.CountRoute, want ...string) {
		t.Helper()
		var got []string
		for _, p := range r.Places {
			got = append(got, p.Name+":")
			for _, x := range p.Items {
				got = append(got, x.Name)
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%s: the route %v, want %v", step, got, want)
		}
	}

	// 1. as the store sorts its places, a place's items by name
	r, err := a.CountSheetRoute(ctx, b.branchID, sheet.ID)
	noErr(t, err)
	order("1. as it was", r, "吧台:", "t-syrup", "t-tea", "干货架:", "t-lid", "t-sugar")

	// 2. the shelf first, tea before syrup, sugar before lids; 阿明 counts the bar
	ming, ma := b.worker(t, 0)
	hong, ha := b.worker(t, 0)
	people := []app.PlacePerson{{PlaceID: bar, UserID: ming.ID}}
	r, err = a.SaveCountRoute(ctx, b.branchID, sheet.ID, app.CountRouteInput{PlaceOrder: []int64{shelf, bar},
		ItemOrder: []int64{b.ids["tea"], b.ids["syrup"], b.ids["sugar"], b.ids["lid"]}, People: &people})
	noErr(t, err)
	order("2. the route", r, "干货架:", "t-sugar", "t-lid", "吧台:", "t-tea", "t-syrup")
	if r.Places[0].UserID != nil || r.Places[1].UserID == nil || *r.Places[1].UserID != ming.ID {
		t.Fatalf("2. who counts %+v", r.Places)
	}
	other := stocked(t)
	op, err := a.SaveStockPlace(ctx, other.branchID, 0, "别家", false)
	noErr(t, err)
	_, err = a.SaveCountRoute(ctx, b.branchID, sheet.ID, app.CountRouteInput{PlaceOrder: []int64{op}})
	wantCode(t, err, "VALIDATION")
	two := []app.PlacePerson{{PlaceID: bar, UserID: ming.ID}, {PlaceID: bar, UserID: hong.ID}}
	_, err = a.SaveCountRoute(ctx, b.branchID, sheet.ID, app.CountRouteInput{People: &two})
	wantCode(t, err, "VALIDATION")
	stranger := []app.PlacePerson{{PlaceID: bar, UserID: ownerID(t, other.store)}}
	_, err = a.SaveCountRoute(ctx, b.branchID, sheet.ID, app.CountRouteInput{People: &stranger})
	wantCode(t, err, "VALIDATION")
	_, err = a.SaveCountRoute(ctx, b.branchID, sheet.ID, app.CountRouteInput{PlaceOrder: []int64{bar, bar}})
	wantCode(t, err, "VALIDATION")
	sheets, err := a.CountSheets(ctx, b.owner, b.branchID, false)
	noErr(t, err)
	if s := sheets[0]; !slices.Equal(s.PlaceOrder, []int64{shelf, bar}) || len(s.People) != 1 || s.People[0].UserID != ming.ID {
		t.Fatalf("2. the sheet keeps its route %+v", s)
	}

	// 3. a count of it: its lines in that order, its places with who counts
	c, err := a.StartCount(ctx, hong, b.branchID, sheet.ID, ha)
	noErr(t, err)
	var names []string
	for _, l := range c.Lines {
		names = append(names, l.Name)
	}
	if !slices.Equal(names, []string{"t-sugar", "t-lid", "t-tea", "t-syrup"}) || c.Lines[0].PlaceID != shelf {
		t.Fatalf("3. the lines %v", names)
	}
	if !c.Split || len(c.Places) != 2 || c.Places[0].PlaceID != shelf || c.Places[0].UserID != nil || c.Places[0].Lines != 2 ||
		c.Places[1].PlaceID != bar || c.Places[1].UserID == nil || *c.Places[1].UserID != ming.ID || c.Places[1].Mine {
		t.Fatalf("3. the places %+v", c.Places)
	}
	mine, err := a.StockCountOne(ctx, ming, b.branchID, c.ID)
	noErr(t, err)
	if !mine.Places[1].Mine || mine.Places[0].Mine {
		t.Fatalf("3. 阿明's place %+v", mine.Places)
	}

	// 4. 小红 takes the shelf; 阿明 after her changes nothing
	c, err = a.ClaimCountPlace(ctx, hong, b.branchID, c.ID, shelf, ha)
	noErr(t, err)
	if p := c.Places[0]; p.ByID == nil || *p.ByID != hong.ID || !p.Mine {
		t.Fatalf("4. taken %+v", p)
	}
	c, err = a.ClaimCountPlace(ctx, ming, b.branchID, c.ID, shelf, ma)
	noErr(t, err)
	if p := c.Places[0]; *p.ByID != hong.ID || p.Mine {
		t.Fatalf("4. taken first stays %+v", p)
	}
	_, err = a.ClaimCountPlace(ctx, ming, b.branchID, c.ID, 999999, ma)
	wantCode(t, err, "NOT_FOUND")

	// 5. 阿明 counts the tea: the bar is his, being counted
	q := int64(800 * milli)
	c, err = a.CountLine(ctx, ming, b.branchID, c.ID, b.ids["tea"], app.CountLineInput{Qty: &q}, ma)
	noErr(t, err)
	if p := c.Places[1]; p.ByID == nil || *p.ByID != ming.ID || p.Counted != 1 || len(p.Names) != 1 {
		t.Fatalf("5. counted in the bar %+v", p)
	}

	// 6. 小红's shelf as it stands: lids first, for this count only
	_, err = a.OrderCountLines(ctx, hong, b.branchID, c.ID, []int64{b.ids["lid"], b.ids["sugar"], b.ids["tea"]})
	wantCode(t, err, "VALIDATION")
	c, err = a.OrderCountLines(ctx, hong, b.branchID, c.ID, []int64{b.ids["lid"], b.ids["sugar"], b.ids["tea"], b.ids["syrup"]})
	noErr(t, err)
	if c.Lines[0].Name != "t-lid" || c.Lines[1].Name != "t-sugar" {
		t.Fatalf("6. the count's order %v", c.Lines)
	}
	r, err = a.CountSheetRoute(ctx, b.branchID, sheet.ID)
	noErr(t, err)
	order("6. the sheet as it was", r, "干货架:", "t-sugar", "t-lid", "吧台:", "t-tea", "t-syrup")

	// 7. handed in: nothing more is taken or ordered
	c, err = a.SubmitCount(ctx, hong, b.branchID, c.ID, ha)
	noErr(t, err)
	_, err = a.ClaimCountPlace(ctx, hong, b.branchID, c.ID, bar, ha)
	wantCode(t, err, "COUNT_CLOSED")
	_, err = a.OrderCountLines(ctx, hong, b.branchID, c.ID, []int64{b.ids["lid"], b.ids["sugar"], b.ids["tea"], b.ids["syrup"]})
	wantCode(t, err, "COUNT_CLOSED")
}

// 到点提醒先推给分到的人 (docs/INVENTORY_FORM_DESIGN.md §9, Q10): a checklist's
// count item whose sheet gives places to people tells each of them, at its
// time, the sheet and their places, once, and opens that count on the
// workbench; the others hear the time's start as before.
func TestStockCountRouteRemind(t *testing.T) {
	b := buying(t)
	ctx, a := context.Background(), testApp
	bar, err := a.SaveStockPlace(ctx, b.branchID, 0, "吧台", false)
	noErr(t, err)
	shelf, err := a.SaveStockPlace(ctx, b.branchID, 0, "干货架", false)
	noErr(t, err)
	fridge, err := a.SaveStockPlace(ctx, b.branchID, 0, "冷藏柜", false)
	noErr(t, err)
	for key, place := range map[string]int64{"tea": bar, "sugar": shelf, "lid": fridge} {
		_, err := a.SaveStockItem(ctx, b.branchID, b.ids[key], app.StockItemInput{Class: "raw", Name: "t-" + key, Unit: "g",
			Places: []int64{place}}, b.oa)
		noErr(t, err)
	}
	sheetName := uniq("收档")
	sheet, err := a.SaveCountSheet(ctx, b.branchID, 0, app.CountSheetInput{Name: sheetName, ItemIDs: []int64{b.ids["tea"], b.ids["sugar"],
		b.ids["lid"]}}, b.oa)
	noErr(t, err)
	ming, _ := b.worker(t, 0)
	hong, _ := b.worker(t, 0)
	other, _ := b.worker(t, 0)
	// 阿明 the bar and the fridge (the fridge walked first), 小红 the shelf
	people := []app.PlacePerson{{PlaceID: bar, UserID: ming.ID}, {PlaceID: shelf, UserID: hong.ID}, {PlaceID: fridge, UserID: ming.ID}}
	_, err = a.SaveCountRoute(ctx, b.branchID, sheet.ID, app.CountRouteInput{PlaceOrder: []int64{fridge, shelf, bar}, People: &people})
	noErr(t, err)
	_, err = a.SaveChecklist(ctx, b.owner, b.branchID, app.Checklist{Name: "收档清单", DaysKind: "daily", Anchor: "fixed", StartAt: "21:00",
		DueMin: 60, CloseMin: 120, GraceMin: 10, RemindStart: true, Branches: []int64{b.branchID}, Targets: []app.ChecklistTarget{{Kind: "all"}},
		Items: []app.ChecklistItem{{Name: "盘点", Method: "count", CountSheet: sheetName}, {Name: "关灯", Method: "tick"}}})
	noErr(t, err)
	loc, err := time.LoadLocation("Asia/Manila")
	noErr(t, err)
	start := time.Date(2026, 11, 3, 21, 0, 0, 0, loc)
	_, err = a.PlanChecklistsAt(ctx, b.branchID, start.Add(-time.Hour))
	noErr(t, err)

	_, err = a.RemindChecklistsAt(ctx, start.Add(time.Minute))
	noErr(t, err)
	_, err = a.RemindChecklistsAt(ctx, start.Add(2*time.Minute))
	noErr(t, err)
	told := func(u *app.User) (n int, url, places, sheet string) {
		t.Helper()
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*), COALESCE(max(payload->'message'->>'url'), ''),
			COALESCE(max(payload->'message'->'args'->>3), ''), COALESCE(max(payload->'message'->'args'->>1), '') FROM jobs WHERE kind='push'
			AND (payload->>'user_id')::bigint=$1 AND payload->'message'->>'title_key' = 'sys.push.kc.count_place'`, u.ID).Scan(&n, &url, &places, &sheet))
		return
	}
	if n, url, places, s := told(ming); n != 1 || url != fmt.Sprintf("/work?tab=me&stock=count:%d", sheet.ID) || places != "冷藏柜、吧台" ||
		s != sheetName {
		t.Fatalf("阿明 told %d times: %q %q %q", n, url, places, s)
	}
	if n, _, places, _ := told(hong); n != 1 || places != "干货架" {
		t.Fatalf("小红 told %d times: %q", n, places)
	}
	if n, _, _, _ := told(other); n != 0 || pushes(t, other.ID, "sys.push.ck.start") != 1 {
		t.Fatalf("the others: %d count, %d start", n, pushes(t, other.ID, "sys.push.ck.start"))
	}
}
