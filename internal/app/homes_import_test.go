package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"github.com/brianabc121/waimai/internal/app"
)

// houseSheet is a workbook of rows under a header.
func houseSheet(t *testing.T, head []string, rows [][]any) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	sheet := f.GetSheetName(0)
	h := make([]any, len(head))
	for i, x := range head {
		h[i] = x
	}
	noErr(t, f.SetSheetRow(sheet, "A1", &h))
	for i, r := range rows {
		noErr(t, f.SetSheetRow(sheet, fmt.Sprintf("A%d", i+2), &r))
	}
	var b bytes.Buffer
	noErr(t, f.Write(&b))
	return b.Bytes()
}

// readXLSX is a workbook's first sheet, row by row.
func readXLSX(t *testing.T, b []byte) [][]string {
	t.Helper()
	f, err := excelize.OpenReader(bytes.NewReader(b))
	noErr(t, err)
	defer f.Close()
	rows, err := f.GetRows(f.GetSheetName(0))
	noErr(t, err)
	return rows
}

func importRow(t *testing.T, out *app.HouseImport, row int) app.HouseImportRow {
	t.Helper()
	for _, x := range out.Rows {
		if x.Row == row {
			return x
		}
	}
	t.Fatalf("no row %d in %+v", row, out.Rows)
	return app.HouseImportRow{}
}

// A store lists homes from a sheet (FY53, §23.11): read first, row by row,
// nothing fetched; then the good rows are listed as the form would, the
// pictures kept here; again, the same homes are not listed twice. Its homes
// go out in the same columns, and a row of that sheet changed is a new home.
func TestStoreHouseImport(t *testing.T) {
	need(t)
	ctx := context.Background()
	h := newHomesCity(t)
	houseRules(t, func(r *app.HouseRules) { r.StoreNewHeld = 0 })
	h.agentCountry(t)
	bid, owner, brand := h.s.branchID, storeOwner(t, h.s), mainBrand(t, h.s.branchID)
	noErr(t, testApp.SetStoreHouseLicense(ctx, bid, owner, app.HouseLicenseIn{BrandID: brand, Number: word("REB ")}))
	noErr(t, testApp.SetStoreHouseLicense(ctx, bid, owner, app.HouseLicenseIn{UserID: owner, Number: word("PRC ")}))
	agent, err := testApp.CreateStaff(ctx, bid, app.NewUser{Username: uniq("agent"), Password: "password1", DisplayName: "Ana Cruz", Role: "manager"})
	noErr(t, err)
	noErr(t, testApp.SetStoreHouseLicense(ctx, bid, owner, app.HouseLicenseIn{UserID: agent, Number: word("PRC ")}))
	srv, asked := picServer(t)
	pics := func(names ...string) string {
		l := make([]string, len(names))
		for i, n := range names {
			l[i] = srv.URL + "/" + n
		}
		return strings.Join(l, "\n")
	}
	at := fmt.Sprintf("%.6f, %.6f", h.p.lat+0.003, h.p.lng)
	link := fmt.Sprintf("https://www.google.com/maps/place/x/@%.6f,%.6f,17z", h.p.lat+0.004, h.p.lng+0.001)
	tower, villa, mall := word("Tower "), word("Villa "), word("Mall ")
	head := []string{"租售", "种类", "标题 Title", "价钱 Price", "位置", "楼盘", "街道", "几房", "几卫", "面积(㎡) Size", "家具", "预付月数", "押金月数",
		"中介费 Agent fee", "转让费", "产权", "外国人能买", "交房年月", "照片链接", "经纪人 Agent"}
	rows := [][]any{
		// 2: a flat to rent, its agent named
		{"出租", "整租", "Salcedo 两房 高层看城景 " + word(""), "₱45,000", at, tower, "", 2, 1, "78㎡", "全配", 1, 2, "0.5个月", "", "", "", "",
			pics("a1.png", "a2.png", "a3.png"), "Ana Cruz"},
		// 3: a house for sale, the price in 万, its point a Google Maps link
		{"出售", "现房", "Forbes 独栋 带院子 " + word(""), "1850万", link, "", villa, 4, 3, 320, "", "", "", "不收", "", "CCT", "能", "",
			pics("b1.png", "b2.png", "b3.png"), ""},
		// 4: a shop handed over, a sum to the agent
		{"转让", "商铺", "临街铺面 原咖啡店 整体转让 " + word(""), 80000, at, mall, "", "", "", 65, "", "", "", "20000", 300000, "", "", "",
			pics("c1.png", "c2.png", "c3.png"), ""},
		// 5: not a deal
		{"出借", "整租", "这一行不能导入 " + word(""), 20000, at, tower, "", 1, 1, 40, "全配", 1, 2, "不收", "", "", "", "", pics("d1.png", "d2.png", "d3.png"), ""},
		// 6: nowhere
		{"出租", "整租", "没有位置的一套 " + word(""), 20000, "", tower, "", 1, 1, 40, "全配", 1, 2, "不收", "", "", "", "", pics("e1.png", "e2.png", "e3.png"), ""},
		// 7: row 2 again, 2 m² apart
		{"出租", "整租", "同一套再写一次 " + word(""), 46000, at, tower, "", 2, 1, 80, "全配", 1, 2, "1个月", "", "", "", "", pics("f1.png", "f2.png", "f3.png"), ""},
		// 8: a picture not there (read, it is new; listed, it is not)
		{"出租", "合租", "Makati 单间 近地铁 " + word(""), 12000, at, tower, "", 1, 1, 18, "半配", 1, 1, "不收", "", "", "", "",
			pics("g1.png", "missing.png", "g3.png"), ""},
		// 9: no such agent
		{"出租", "整租", "经纪人不对的一套 " + word(""), 30000, at, word("Other "), "", 1, 1, 45, "全配", 1, 2, "不收", "", "", "", "", pics("h1.png", "h2.png", "h3.png"), "Nobody"},
		// 10: to rent, the furniture not said
		{"出租", "整租", "家具没写的一套 " + word(""), 30000, at, word("Other "), "", 1, 1, 45, "", 1, 2, "不收", "", "", "", "", pics("i1.png", "i2.png", "i3.png"), ""},
		// 11: not built yet, no month it is handed over
		{"出售", "期房", "期房没写交房 " + word(""), "900万", at, word("Pre "), "", 1, 1, 30, "", "", "", "不收", "", "合同", "不能", "", pics("j1.png", "j2.png", "j3.png"), ""},
	}
	sheet := houseSheet(t, head, rows)

	// read: what each row becomes, nothing fetched
	out, err := testApp.ImportStoreHouses(ctx, bid, owner, sheet, app.HouseImportIn{})
	noErr(t, err)
	if out.Done || out.Counts["new"] != 4 || out.Counts["error"] != 6 || asked.Load() != 0 {
		t.Fatalf("read %+v %+v, %d fetched", out.Counts, out.Rows, asked.Load())
	}
	r2 := importRow(t, out, 2)
	if r2.Result != "new" || r2.Price != 4500000 || r2.Beds != 2 || r2.SizeSqm != 78 || r2.Photos != 3 || r2.Agent != "Ana Cruz" || r2.Building != tower {
		t.Fatalf("row 2 %+v", r2)
	}
	// 1850万: 18,500,000 pesos
	if r3 := importRow(t, out, 3); r3.Result != "new" || r3.Price != 1850000000 || r3.Deal != "sale" || r3.Building != villa {
		t.Fatalf("row 3 %+v", r3)
	}
	if r4 := importRow(t, out, 4); r4.Result != "new" || r4.Deal != "biz" || r4.BizDeal != "transfer" || r4.Price != 8000000 {
		t.Fatalf("row 4 %+v", r4)
	}
	for row, code := range map[int]string{5: "deal", 6: "place", 7: "same_row", 9: "agent", 10: "furnish", 11: "handover"} {
		if x := importRow(t, out, row); x.Result != "error" || x.Code != code || x.Error == "" {
			t.Fatalf("row %d wants %s: %+v", row, code, x)
		}
	}

	// listed: the pictures fetched and kept here, each row as the form would
	out, err = testApp.ImportStoreHouses(ctx, bid, owner, sheet, app.HouseImportIn{Apply: true})
	noErr(t, err)
	// a shop handed over waits for the platform, as from the form (FY31)
	if !out.Done || out.Counts["out"] != 2 || out.Counts["held"] != 1 || out.Counts["error"] != 7 || out.Live != 3 {
		t.Fatalf("listed %+v %+v", out.Counts, out.Rows)
	}
	if x := importRow(t, out, 8); x.Code != "photo_link" || !strings.Contains(x.Error, "missing.png") {
		t.Fatalf("row 8 %+v", x)
	}
	codes := map[int]string{}
	for row, want := range map[int]string{2: "out", 3: "out", 4: "held"} {
		x := importRow(t, out, row)
		if x.Result != want || x.Home == "" {
			t.Fatalf("row %d %+v", row, x)
		}
		codes[row] = x.Home
	}
	var price, transfer int64
	var adv, dep int
	var agentID int64
	var fees, photos []byte
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT price, advance_months, deposit_months, agent_user_id, fees, photos FROM house_listings WHERE code=$1 AND branch_id=$2`,
		codes[2], bid).Scan(&price, &adv, &dep, &agentID, &fees, &photos))
	var f app.HouseFees
	noErr(t, json.Unmarshal(fees, &f))
	var ph []app.PostPhoto
	noErr(t, json.Unmarshal(photos, &ph))
	if price != 4500000 || adv != 1 || dep != 2 || agentID != agent || f.AgentFee.How != "months" || f.AgentFee.Tenths != 5 || len(ph) != 3 || !isOwnPicture(ph[0].URL) {
		t.Fatalf("row 2 listed: %d %d %d %d %+v %+v", price, adv, dep, agentID, f.AgentFee, ph)
	}
	var biz string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT biz_deal, transfer_fee, fees FROM house_listings WHERE code=$1`, codes[4]).Scan(&biz, &transfer, &fees))
	noErr(t, json.Unmarshal(fees, &f))
	if biz != "transfer" || transfer != 30000000 || f.AgentFee.How != "amount" || f.AgentFee.Amount != 2000000 {
		t.Fatalf("row 4 listed: %s %d %+v", biz, transfer, f.AgentFee)
	}
	var title, foreign string
	noErr(t, testApp.DB.QueryRow(ctx, `SELECT title_type, foreign_ok FROM house_listings WHERE code=$1`, codes[3]).Scan(&title, &foreign))
	if title != "cct" || foreign != "yes" {
		t.Fatalf("row 3 listed: %s %s", title, foreign)
	}

	// again: the same homes are the store's already, their pictures not fetched again
	before := asked.Load()
	out, err = testApp.ImportStoreHouses(ctx, bid, owner, sheet, app.HouseImportIn{Apply: true})
	noErr(t, err)
	for _, row := range []int{2, 3, 4} {
		if x := importRow(t, out, row); x.Result != "same" || x.Home != codes[row] {
			t.Fatalf("again, row %d %+v", row, x)
		}
	}
	if n := asked.Load() - before; n > 3 {
		t.Fatalf("again, %d pictures fetched (row 8's three at most)", n)
	}

	// out: the store's homes in the same columns, after the code and where it stands
	xl, err := testApp.ExportStoreHouses(ctx, bid, true)
	noErr(t, err)
	got := readXLSX(t, xl)
	if len(got) != 4 || got[0][0] != "编号 Code" || got[0][2] != "租售 Deal" {
		t.Fatalf("the sheet out: %d rows, %v", len(got), got[0])
	}
	var flat []string
	for _, r := range got[1:] {
		if r[0] == codes[2] {
			flat = r
		}
	}
	col := func(name string) int {
		for i, h := range got[0] {
			if strings.HasPrefix(h, name+" ") {
				return i
			}
		}
		t.Fatalf("no column %s in %v", name, got[0])
		return 0
	}
	if flat == nil || flat[1] != "在租在售" || flat[col("价钱")] != "45000" || flat[col("中介费")] != "0.5个月" || flat[col("经纪人")] != "Ana Cruz" ||
		flat[col("家具")] != "全配" || strings.Count(flat[col("照片链接")], "/api/v1/images/") != 3 {
		t.Fatalf("the flat out: %v", flat)
	}

	// that sheet, the flat made another (a higher floor, larger): a new home, its pictures ours already
	f2, err := excelize.OpenReader(bytes.NewReader(xl))
	noErr(t, err)
	s0 := f2.GetSheetName(0)
	for i, r := range got[1:] {
		if r[0] != codes[2] {
			continue
		}
		cell := func(name string) string { c, _ := excelize.CoordinatesToCellName(col(name)+1, i+2); return c }
		noErr(t, f2.SetCellValue(s0, cell("面积(㎡)"), 95))
		noErr(t, f2.SetCellValue(s0, cell("几房"), 3))
		noErr(t, f2.SetCellValue(s0, cell("标题"), "Salcedo 三房 更高层 "+word("")))
	}
	var b2 bytes.Buffer
	noErr(t, f2.Write(&b2))
	f2.Close()
	before = asked.Load()
	out, err = testApp.ImportStoreHouses(ctx, bid, owner, b2.Bytes(), app.HouseImportIn{Apply: true})
	noErr(t, err)
	if out.Counts["out"] != 1 || out.Counts["same"] != 2 || asked.Load() != before {
		t.Fatalf("the sheet out, changed: %+v %+v, %d fetched", out.Counts, out.Rows, asked.Load()-before)
	}

	// the empty sheet reads as one new home; more than 50 rows is too many
	tpl, err := app.HouseImportTemplate(true)
	noErr(t, err)
	out, err = testApp.ImportStoreHouses(ctx, bid, owner, tpl, app.HouseImportIn{})
	noErr(t, err)
	if len(out.Rows) != 1 || out.Rows[0].Result != "new" || out.Rows[0].Price != 4500000 {
		t.Fatalf("the template %+v", out.Rows)
	}
	many := make([][]any, 51)
	for i := range many {
		many[i] = []any{"出租", "整租", "第几套 " + word(""), 20000}
	}
	_, err = testApp.ImportStoreHouses(ctx, bid, owner, houseSheet(t, head[:4], many), app.HouseImportIn{})
	wantCode(t, err, "VALIDATION")
	_, err = testApp.ImportStoreHouses(ctx, bid, owner, houseSheet(t, []string{"名字", "电话"}, [][]any{{"a", "b"}}), app.HouseImportIn{})
	wantCode(t, err, "NO_HEADER")
}

// The words of a sheet's cells, read as people write them.
func TestHouseImportWords(t *testing.T) {
	cases := map[string]int64{"45000": 4500000, "₱45,000": 4500000, "1850万": 1850000000, "4.5k": 450000, "PHP 12,500.50": 1250050, "2.1M": 210000000}
	for s, want := range cases {
		if got, ok := app.HouseAmountForTest(s); !ok || got != want {
			t.Errorf("%q: %d %v, want %d", s, got, ok, want)
		}
	}
	for _, s := range []string{"", "面议", "-5", "abc"} {
		if _, ok := app.HouseAmountForTest(s); ok {
			t.Errorf("%q read as a price", s)
		}
	}
	fees := map[string]app.HouseAgentFee{
		"不收": {How: "none"}, "0": {How: "none"}, "1个月": {How: "months", Tenths: 10}, "0.5": {How: "months", Tenths: 5},
		"1.5 months": {How: "months", Tenths: 15}, "20000": {How: "amount", Amount: 2000000}, "₱15,000": {How: "amount", Amount: 1500000},
		"租客和房东各付一半": {How: "other", Note: "租客和房东各付一半"},
	}
	for s, want := range fees {
		if got, ok := app.HouseAgentFeeForTest(s); !ok || got != want {
			t.Errorf("agent fee %q: %+v %v, want %+v", s, got, ok, want)
		}
	}
	if _, ok := app.HouseAgentFeeForTest(""); ok {
		t.Error("an agent fee left empty is read")
	}
	days := map[string]string{"2027-01-15": "2027-01-15", "2027/1/5": "2027-01-05", "2027年3月8日": "2027-03-08", "46402": "2027-01-15"}
	for s, want := range days {
		if got, ok := app.HouseDayForTest(s); !ok || got != want {
			t.Errorf("day %q: %q %v, want %q", s, got, ok, want)
		}
	}
}
