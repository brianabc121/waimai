// Command seed loads repeatable demo data: a platform admin, two merchants
// (to demonstrate tenant isolation), a bilingual menu, delivery areas and
// staff accounts. It is safe to run more than once.
package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"log"
	"os"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/db"
)

const demoPassword = "demo1234"

// demoTwoStep is the authenticator key of the demo platform account, which
// must sign in with two steps (docs/SECURITY_DESIGN.md SEC-6): add it to an
// authenticator app, or run with OTP_DEV_ECHO=true and the page fills the
// code in by itself.
const demoTwoStep = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"

// realSiteOK is what SEED_REAL_SITE must say for the demo data to be loaded
// on a real site.
const realSiteOK = "yes"

// refuse is why the demo data is not loaded here, "" when it may be. A real
// site (PUBLIC_BASE_URL is an https address on the internet) does not get
// accounts whose password everyone can read, unless the operator says so in
// so many words: a site that only shows the demo (review 5b80f72 B33-1). The
// open API's sandbox is made up anyway (docs/OPEN_API_DESIGN.md §10): its
// demo stores are for anyone to try, but not its platform account (main).
func refuse(cfg config.Config, realSite string) string {
	if cfg.Production() && realSite != realSiteOK && !cfg.OpenSandbox {
		return "this is a real site (PUBLIC_BASE_URL=" + cfg.PublicBaseURL + "): the demo data makes store accounts with the public password " +
			demoPassword + " and is not loaded here. For a site that only shows the demo, run it with SEED_REAL_SITE=" + realSiteOK
	}
	return ""
}

func main() {
	cfg := config.Load()
	if why := refuse(cfg, os.Getenv("SEED_REAL_SITE")); why != "" {
		log.Fatalf("seed: %s", why)
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer pool.Close()
	a := app.New(pool, cfg.AppSecret)
	a.UseDataKey(cfg.DataKey, cfg.DataKeyOld) // the demo admin's two-step secret is sealed with it

	// an administrator who is already there keeps the password and the two
	// steps: only a missing account is made. Not on the sandbox, which is on
	// the internet: its administrator comes from the admin command with a
	// password of its own (deploy/sandbox-rebuild.sh)
	adminTheirs := true
	if !cfg.OpenSandbox {
		adminTheirs, err = a.DemoPlatformAdmin(ctx, "admin", demoPassword, demoTwoStep)
		must(err)
	}
	seedStore(ctx, a, "makati", "马卡蒂小馆", "Makati Kitchen", "owner1", true)
	seedStore(ctx, a, "bgc", "BGC 面馆", "BGC Noodle House", "owner2", false)
	seedPictures(ctx, a)
	seedMall(ctx, a)
	seedFailedJobs(ctx, a)
	seedStickers(ctx, a)
	seedServiceStores(ctx, a)
	seedParcelStore(ctx, a)
	seedParcelStore2(ctx, a)
	if adminTheirs {
		log.Printf("seed done. Demo password for every store account: %s; the administrator \"admin\" was already there and keeps its own password and two steps", demoPassword)
	} else {
		log.Printf("seed done. Demo password for every account: %s; the admin's authenticator key: %s", demoPassword, demoTwoStep)
	}
	log.Print("accounts: admin · owner1 cashier1 kitchen1 rider1 rider2 (store makati) · owner2 (store bgc)" +
		" · owner10 stylist1 (hair salon) · owner11 therapist1 (foot spa) · owner12 (billiard hall) · owner13 cleaner1 (home cleaning) · owner14 yogi1 (yoga studio) · owner15 warehouse1 point1 (parcel forwarder) · owner16 (second parcel forwarder)")
}

// seedFailedJobs leaves two text messages that ran out of attempts, so that
// the job queue page of the back office has something to retry and discard.
// They come back when seed runs again after they were dealt with.
func seedFailedJobs(ctx context.Context, a *app.App) {
	var n int
	must(a.DB.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE status='failed' AND payload->>'phone' LIKE '+63900000%'`).Scan(&n))
	if n > 0 {
		return
	}
	for i, reason := range []string{"twilio: 21211 invalid 'To' phone number", "post: context deadline exceeded"} {
		_, err := a.DB.Exec(ctx, `INSERT INTO jobs (kind, payload, status, attempts, last_error, finished_at)
			VALUES ('sms', jsonb_build_object('phone', $1::text, 'message', $2::text), 'failed', 5, $3, now())`,
			fmt.Sprintf("+6390000001%02d", i), "【马卡蒂小馆】A00"+fmt.Sprint(i+1)+" 商家已接单，正在备餐。The store accepted your order and is preparing it.", reason)
		must(err)
	}
}

// The demo's promo media. The dish photos are files of the website
// (web/public/demo); where they come from is in CREDITS.md there.
//
//go:embed assets
var assets embed.FS

var dishPictures = map[string]string{
	"盐酥鸡": "popcorn-chicken", "无盐地瓜条": "sweet-potato-fries", "黄金鸡排": "chicken-cutlet",
	"卤肉饭": "braised-pork-rice", "牛肉面": "beef-noodle-soup", "今日限量便当": "bento", "双人炸物套餐": "fried-combo",
	"冰柠檬茶": "iced-lemon-tea", "珍珠奶茶": "bubble-milk-tea", "瓶装水": "bottled-water",
}

// seedPictures gives the demo stores dish photos, a logo and promo media.
// It also runs for stores seeded before there were pictures, and only fills
// in what is empty: a picture the merchant chose is never replaced.
func seedPictures(ctx context.Context, a *app.App) {
	for _, slug := range []string{"makati", "bgc"} {
		var bid int64
		err := a.DB.QueryRow(ctx, `SELECT id FROM branches WHERE slug=$1 AND deleted_at IS NULL`, slug).Scan(&bid)
		if err != nil {
			continue
		}
		for name, file := range dishPictures {
			_, err := a.DB.Exec(ctx, `UPDATE menu_items SET image_url=$3 WHERE branch_id=$1 AND name=$2 AND image_url=''`,
				bid, name, "/demo/"+file+".jpg")
			must(err)
		}
		_, err = a.DB.Exec(ctx, `UPDATE branches SET logo_url = '/demo/logo.svg' WHERE id=$1 AND logo_url = ''`, bid)
		must(err)
		if slug != "makati" { // the second store shows a page without promo media
			continue
		}
		// one dish with a full dish page: more pictures and details
		_, err = a.DB.Exec(ctx, `UPDATE menu_items SET photos=$3, details=$4
			WHERE branch_id=$1 AND name=$2 AND photos = '[]' AND details = ''`, bid, "盐酥鸡",
			[]string{"/demo/fried-combo.jpg", "/demo/chicken-cutlet.jpg"},
			"主料：鸡腿肉、地瓜粉、九层塔\n份量：约 300 克，一人份\n做法：每天现腌，下单后现炸，撒椒盐\n过敏原：含麸质、大豆")
		must(err)
		have, err := a.ListMedia(ctx, bid)
		must(err)
		if len(have) > 0 {
			continue
		}
		file := func(name string) app.Upload {
			b, err := assets.ReadFile("assets/" + name)
			must(err)
			return app.Upload{Data: b}
		}
		// The pictures are 4:3; the crop takes a 16:9 band out of the middle.
		band := &app.Crop{X: 0, Y: 0.125, W: 1, H: 0.75}
		v, err := a.AddMedia(ctx, bid, file("fried-chicken.mp4"), app.MediaInput{Title: strp("现炸出锅")})
		must(err)
		_, err = a.SetMediaPoster(ctx, bid, v.ID, file("fried-chicken-cover.jpg"))
		must(err)
		_, err = a.AddMedia(ctx, bid, file("beef-noodle-soup.jpg"), app.MediaInput{Title: strp("红烧牛肉面"), Crop: band})
		must(err)
		_, err = a.AddMedia(ctx, bid, file("braised-pork-rice.jpg"), app.MediaInput{Title: strp("古早味卤肉饭"), Crop: band})
		must(err)
	}
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func intp(v int) *int { return &v }

func strp(v string) *string { return &v }

func boolp(v bool) *bool { return &v }

// seedStock gives the demo store its inventory (docs/INVENTORY_DESIGN.md
// §21.5): the bento limited to 5 a day and the bottled water by the piece,
// the milk tea by its recipe (the cup sizes, less sugar, pearls) and a first
// receipt at real prices.
func seedStock(ctx context.Context, a *app.App, bid int64, tpls map[string]int64, milkTea, bento, water int64) {
	sys := app.Actor{Type: "system"}
	five, many := int64(5), int64(500)
	must(a.SaveItemStock(ctx, bid, bento, app.ItemStockInput{Mode: "count", Qty: &five, RefillTo: &five}, sys))
	must(a.SaveItemStock(ctx, bid, water, app.ItemStockInput{Mode: "count", Qty: &many}, sys))
	// 库存 is a feature (docs/MERCHANT_FEATURES_DESIGN.md F17)
	_, err := a.SetFeature(ctx, &app.User{}, bid, "stock", true)
	must(err)
	_, err = a.SaveInventorySettings(ctx, bid, app.InventorySettings{LeftHint: 5}, sys)
	must(err)
	const g = 1000 // a gram, a millilitre, a piece in thousandths
	mk := func(class, name, unit string, units []app.StockUnit, parts []app.StockPart, batch int64) int64 {
		id, err := a.SaveStockItem(ctx, bid, 0, app.StockItemInput{Class: class, Name: name, Unit: unit, Units: units,
			Parts: parts, BatchQty: batch}, sys)
		must(err)
		return id
	}
	box := []app.StockUnit{{Name: "盒", Factor: 1000 * g, BuyDefault: true}}
	bag := []app.StockUnit{{Name: "袋", Factor: 1000 * g, BuyDefault: true}}
	pack := []app.StockUnit{{Name: "包", Factor: 100 * g, BuyDefault: true}}
	tea := mk("raw", "红茶叶", "g", []app.StockUnit{{Name: "包", Factor: 500 * g, BuyDefault: true}}, nil, 0)
	milk := mk("raw", "鲜奶", "ml", box, nil, 0)
	syrup := mk("raw", "果糖", "ml", box, nil, 0)
	raw := mk("raw", "生珍珠", "g", bag, nil, 0)
	sugar := mk("raw", "黑糖", "g", bag, nil, 0)
	pearl := mk("semi", "熟珍珠", "g", nil, []app.StockPart{{StockItemID: raw, Qty: 900 * g}, {StockItemID: sugar, Qty: 120 * g}}, 2000*g)
	cupM := mk("pack", "杯子 · 中", "pc", pack, nil, 0)
	cupL := mk("pack", "杯子 · 大", "pc", pack, nil, 0)
	lid := mk("pack", "杯盖", "pc", pack, nil, 0)
	straw := mk("pack", "吸管", "pc", pack, nil, 0)
	// a bag for takeout orders: the e2e sets "每张外卖单另扣" with it
	takeBag := mk("pack", "外卖袋", "pc", pack, nil, 0)
	// the bottled water has its barcode and a case of 24 with its own (§5.5);
	// the e2e scans them when goods come in
	var waterStock int64
	must(a.DB.QueryRow(ctx, `SELECT id FROM stock_items WHERE for_item=$1`, water).Scan(&waterStock))
	_, err = a.SaveStockItem(ctx, bid, waterStock, app.StockItemInput{Class: "product", Name: "瓶装水", Unit: "pc", StopDefault: true,
		Barcodes: []string{"4800016644290"}, Units: []app.StockUnit{{Name: "箱", Factor: 24 * g, BuyDefault: true, Barcode: "14800016644297"}}}, sys)
	must(err)

	choice := func(tpl int64, name string) int64 {
		cs, err := a.TemplateStock(ctx, bid, tpl)
		must(err)
		for _, c := range cs {
			if c.Name == name {
				return c.ID
			}
		}
		log.Fatalf("no choice %s", name)
		return 0
	}
	medium, large := choice(tpls["cup_size"], "中杯"), choice(tpls["cup_size"], "大杯")
	row := func(stock int64, spec *int64, qty int64) app.RecipeRow {
		return app.RecipeRow{StockItemID: stock, SpecID: spec, Qty: qty}
	}
	must(a.SaveItemStock(ctx, bid, milkTea, app.ItemStockInput{Mode: "recipe", Lines: []app.RecipeRow{
		row(tea, &medium, 8*g), row(tea, &large, 10*g), row(milk, &medium, 80*g), row(milk, &large, 120*g),
		row(syrup, &medium, 20*g), row(syrup, &large, 30*g), row(cupM, &medium, g), row(cupL, &large, g),
		row(pearl, nil, 40*g), row(lid, nil, g), row(straw, nil, g)}}, sys))
	must(a.SaveTemplateStock(ctx, bid, tpls["sweetness"], []app.TemplateStockChoice{
		{ID: choice(tpls["sweetness"], "少糖"), Lines: []app.OptionStockRow{{StockItemID: syrup, Mode: "adjust", Pct: -50}}},
		{ID: choice(tpls["sweetness"], "无糖"), Lines: []app.OptionStockRow{{StockItemID: syrup, Mode: "adjust", Pct: -100}}}}))
	must(a.SaveTemplateStock(ctx, bid, tpls["toppings"], []app.TemplateStockChoice{
		{ID: choice(tpls["toppings"], "珍珠"), Lines: []app.OptionStockRow{{StockItemID: pearl, Mode: "add", Qty: 40 * g}}}}))

	// the first delivery, at what each line cost
	line := func(stock, qty, amount int64) app.ReceiptLineInput {
		return app.ReceiptLineInput{StockItemID: stock, UnitQty: qty * g, Amount: &amount}
	}
	_, err = a.PostReceipt(ctx, nil, bid, app.ReceiptInput{SupplierName: "马尼拉乳业", Lines: []app.ReceiptLineInput{
		line(milk, 24000, 228000), line(syrup, 5000, 30000), line(tea, 2000, 160000), line(raw, 5000, 60000),
		line(sugar, 3000, 30000), line(cupM, 500, 140000), line(cupL, 500, 160000), line(lid, 1000, 90000),
		line(straw, 1000, 30000), line(takeBag, 1000, 15000)}}, "seed", sys)
	must(err)

	// two suppliers (§9.1): the dairy paid by the month, delivering Tuesdays,
	// Thursdays and Saturdays; the dry goods paid on the spot, every day
	box1, bag1, pack1 := unitOf(ctx, a, milk), unitOf(ctx, a, raw), unitOf(ctx, a, cupM)
	_, err = a.SaveSupplier(ctx, bid, 0, app.SupplierInput{Name: "马尼拉乳业", Contact: "Ana", Phone: "+639171234567", Chat: "whatsapp",
		ChatID: "+639171234567", Lang: "en", Terms: "month", TermsDays: 30, DeliverDays: 1<<2 | 1<<4 | 1<<6, OrderBefore: "16:00",
		MinAmount: 300000, Items: []app.SupplierItemInput{
			{StockItemID: milk, Code: "FM-1L", Name: "Fresh milk 1L", UnitID: &box1, Main: true},
			{StockItemID: syrup, Code: "FS-1L", Name: "Fructose syrup 1L", UnitID: i64p(unitOf(ctx, a, syrup)), Main: true}}}, sys)
	must(err)
	_, err = a.SaveSupplier(ctx, bid, 0, app.SupplierInput{Name: "鸿发干货", Phone: "+639181234567", Chat: "wechat", ChatID: "hongfa88",
		Terms: "cash", OrderBefore: "16:00", Items: []app.SupplierItemInput{
			{StockItemID: raw, Name: "生珍珠 1kg", UnitID: &bag1, Main: true},
			{StockItemID: sugar, Name: "黑糖 1kg", UnitID: i64p(unitOf(ctx, a, sugar)), Main: true},
			{StockItemID: cupM, UnitID: &pack1, Main: true},
			{StockItemID: cupL, UnitID: i64p(unitOf(ctx, a, cupL)), Main: true},
			{StockItemID: lid, UnitID: i64p(unitOf(ctx, a, lid)), Main: true},
			{StockItemID: straw, UnitID: i64p(unitOf(ctx, a, straw)), Main: true}}}, sys)
	must(err)
}

// unitOf is a stock item's buying unit.
func unitOf(ctx context.Context, a *app.App, stockItem int64) int64 {
	var id int64
	must(a.DB.QueryRow(ctx, `SELECT id FROM stock_units WHERE stock_item_id=$1 ORDER BY buy_default DESC, id LIMIT 1`, stockItem).Scan(&id))
	return id
}

func seedStore(ctx context.Context, a *app.App, slug, name, nameEn, owner string, full bool) {
	m, err := a.CreateMerchant(ctx, app.NewMerchant{
		MerchantName: name, BranchName: name, BranchNameEn: nameEn, Slug: slug,
		Timezone: "Asia/Manila", Currency: "PHP",
		Owner: app.NewUser{Username: owner, Password: demoPassword, DisplayName: "店长 " + owner},
	})
	var ae *app.Error
	if errors.As(err, &ae) && (ae.Code == "SLUG_TAKEN" || ae.Code == "USERNAME_TAKEN") {
		log.Printf("store %s already exists, skipping", slug)
		return
	}
	must(err)
	bid := m.BranchID

	_, err = a.SaveSettings(ctx, bid, app.SettingsInput{
		Name: name, NameEn: nameEn, Address: "123 Ayala Ave, Makati", Phone: "+63 2 8123 4567",
		TaxRateBP: 1200, TaxInclusive: true, ServiceChargeBP: 0, PackagingFee: 1000,
		AcceptTimeoutMinutes: 10, DeliveryEnabled: true, PickupEnabled: true,
		OpenTime: "00:00", CloseTime: "00:00", NotifySMS: true,
		PrepMinutes: 30,
		Notice:      strp("有任何问题请联系门店，我们会第一时间为您解决。满 ₱500 免配送费，欢迎下单评价！"),
		Intro:       strp(name + "，现点现做的台式小吃和饮品。"),
		// the address form asks for these two besides the phone
		ContactFields: &[]string{"wechat", "telegram"},
	})
	must(err)
	// 预约单 is a feature (docs/MERCHANT_FEATURES_DESIGN.md F4)
	_, err = a.SetFeature(ctx, &app.User{}, bid, "scheduled", true)
	must(err)

	// The store is on the map and its delivery areas are drawn: the area of a
	// delivery follows the pin of the customer's address.
	_, err = a.SaveLocation(ctx, bid, app.LocationInput{Lat: 14.5547, Lng: 121.0244, Address: "123 Ayala Ave, Makati",
		Region: &app.Region{CountryCode: "PH", Country: "Philippines", Province: "Metro Manila", City: "Makati", District: "Bel-Air", PostalCode: "1209"}})
	must(err)
	box := func(s, w, n, e float64) app.Polygon { return app.Polygon{{n, w}, {n, e}, {s, e}, {s, w}} }
	for i, z := range []app.ZoneInput{
		{Name: "马卡蒂 CBD", NameEn: "Makati CBD", Fee: 4900, Active: true, Polygon: box(14.5480, 121.0150, 14.5600, 121.0280), Color: "#2a78d6"},
		{Name: "萨尔塞多村", NameEn: "Salcedo Village", Fee: 6900, Active: true, Polygon: box(14.5600, 121.0150, 14.5680, 121.0280), Color: "#18794e"},
		{Name: "BGC", NameEn: "BGC", Fee: 9900, MinOrder: 50000, Active: true, Polygon: box(14.5400, 121.0400, 14.5600, 121.0600), Color: "#7c3aed"},
	} {
		z.Sort = i
		_, err := a.SaveZone(ctx, bid, 0, z)
		must(err)
	}

	cat := func(name, en string, sort int) int64 {
		id, err := a.SaveCategory(ctx, bid, 0, app.CategoryInput{Name: name, NameEn: en, Sort: sort})
		must(err)
		return id
	}
	item := func(in app.ItemInput) int64 {
		in.Published, in.DeliveryAvailable, in.PickupAvailable = true, true, true
		id, err := a.SaveItem(ctx, bid, 0, in)
		must(err)
		return id
	}
	spice := app.OptionGroupInput{Name: "辣度", NameEn: "Spice level", MinSelect: 1, MaxSelect: 1,
		Options: []app.OptionInput{
			{Name: "不辣", NameEn: "Not spicy"}, {Name: "微辣", NameEn: "Mild"},
			{Name: "中辣", NameEn: "Medium"}, {Name: "大辣", NameEn: "Hot"}}}

	station := func(name, en string, sort int) *int64 {
		id, err := a.SaveStation(ctx, bid, 0, app.StationInput{Name: name, NameEn: en, Active: true, Sort: sort})
		must(err)
		return &id
	}
	fryer, wok, bar := station("炸台", "Fryer", 0), station("热厨", "Hot kitchen", 1), station("饮品台", "Drinks", 2)

	fried := cat("炸物", "Fried", 0)
	item(app.ItemInput{CategoryID: fried, Code: "A1", Name: "盐酥鸡", NameEn: "Popcorn Chicken", Price: 16900, NeedsPrep: true, StationID: fryer,
		Description: "现炸台式盐酥鸡", Groups: []app.OptionGroupInput{spice,
			{Name: "加料", NameEn: "Add-ons", MinSelect: 0, MaxSelect: 2, Options: []app.OptionInput{
				{Name: "加九层塔", NameEn: "Extra basil", PriceDelta: 1000},
				{Name: "加蒜", NameEn: "Extra garlic", PriceDelta: 500}}}}})
	item(app.ItemInput{CategoryID: fried, Code: "A2", Name: "无盐地瓜条", NameEn: "Sweet Potato Fries", Price: 9900, NeedsPrep: true, StationID: fryer})
	if !full {
		return
	}
	item(app.ItemInput{CategoryID: fried, Code: "A3", Name: "黄金鸡排", NameEn: "Crispy Chicken Cutlet", Price: 18900,
		NeedsPrep: true, StationID: fryer, Groups: []app.OptionGroupInput{spice}})

	mains := cat("主食", "Mains", 1)
	item(app.ItemInput{CategoryID: mains, Code: "B1", Name: "卤肉饭", NameEn: "Braised Pork Rice", Price: 15900, NeedsPrep: true, StationID: wok})
	beefNoodle := item(app.ItemInput{CategoryID: mains, Code: "B2", Name: "牛肉面", NameEn: "Beef Noodle Soup", Price: 24900, NeedsPrep: true, StationID: wok,
		Groups: []app.OptionGroupInput{spice}})
	bento := item(app.ItemInput{CategoryID: mains, Code: "B3", Name: "今日限量便当", NameEn: "Daily Bento (limited)", Price: 21900,
		NeedsPrep: true, StationID: wok, Description: "每日限量 5 份"})

	combos := cat("套餐", "Combos", 2)
	item(app.ItemInput{CategoryID: combos, Code: "C1", Name: "双人炸物套餐", NameEn: "Fried Combo for Two", Price: 39900,
		NeedsPrep: true, StationID: fryer, Description: "任选两款炸物 + 一款饮品",
		Groups: []app.OptionGroupInput{
			{Name: "任选两款炸物", NameEn: "Choose two fried items", MinSelect: 2, MaxSelect: 2, Options: []app.OptionInput{
				{Name: "盐酥鸡", NameEn: "Popcorn Chicken"}, {Name: "地瓜条", NameEn: "Sweet Potato Fries"},
				{Name: "鸡排", NameEn: "Chicken Cutlet", PriceDelta: 2000}}},
			{Name: "饮品", NameEn: "Drink", MinSelect: 1, MaxSelect: 1, Options: []app.OptionInput{
				{Name: "冰柠檬茶", NameEn: "Iced Lemon Tea"}, {Name: "珍珠奶茶", NameEn: "Bubble Milk Tea", PriceDelta: 3000}}}}})

	drinks := cat("饮品", "Drinks", 3)
	item(app.ItemInput{CategoryID: drinks, Code: "D1", Name: "冰柠檬茶", NameEn: "Iced Lemon Tea", Price: 6900, NeedsPrep: true, StationID: bar})
	milkTea := item(app.ItemInput{CategoryID: drinks, Code: "D2", Name: "珍珠奶茶", NameEn: "Bubble Milk Tea", Price: 11900, NeedsPrep: true, StationID: bar})
	water := item(app.ItemInput{CategoryID: drinks, Code: "D3", Name: "瓶装水", NameEn: "Bottled Water", Price: 3000, NeedsPrep: false})

	// Option templates (docs/OPTION_TEMPLATE_DESIGN.md): cup size (medium
	// to start with), sweetness, ice and toppings on the milk tea,
	// leave-outs on the noodles (their spiciness is their own group), notes
	// for the whole order (no straw, no bag) and cutlery; the item note
	// every item has, with its common tags.
	keys := []string{"cup_size", "sweetness", "ice", "toppings", "no_straw", "cutlery", "leave_out"}
	tplIDs, err := a.AddStarterTemplates(ctx, bid, keys, "")
	must(err)
	tpls := map[string]int64{}
	for i, k := range keys {
		tpls[k] = tplIDs[i]
	}
	for _, k := range []string{"cup_size", "sweetness", "ice", "toppings"} {
		must(a.SetOptionTemplateItems(ctx, bid, tpls[k], []int64{milkTea}))
	}
	must(a.SetOptionTemplateItems(ctx, bid, tpls["leave_out"], []int64{beefNoodle}))
	all, err := a.OptionTemplates(ctx, bid)
	must(err)
	if all[0].Purpose != app.PurposeItemNote {
		log.Fatalf("the item note comes first, not %q", all[0].Purpose)
	}
	_, err = a.SaveOptionTemplate(ctx, bid, all[0].ID, app.OptionTemplateInput{Name: all[0].Name, Title: all[0].Title, TitleEn: all[0].TitleEn,
		MaxChars: 50, Placeholder: all[0].Placeholder, Items: []app.OptionItemInput{{Name: "分开装", NameEn: "Pack separately"},
			{Name: "不要葱", NameEn: "No scallion"}, {Name: "汤分开", NameEn: "Soup on the side"}}})
	must(err)

	seedStock(ctx, a, bid, tpls, milkTea, bento, water)

	i64 := func(v int64) *int64 { return &v }
	for _, p := range []app.PromotionInput{
		{Name: "满200减20", NameEn: "Save 20 over 200", Kind: "amount_off", Threshold: 20000, Value: 2000,
			AppliesDelivery: true, AppliesPickup: true},
		{Name: "满500免配送费", NameEn: "Free delivery over 500", Kind: "free_delivery", Threshold: 50000, AppliesDelivery: true},
		{Name: "夜宵九折", NameEn: "Late-night 10% off", Kind: "percent_off", Value: 1000, MaxDiscount: i64(10000),
			DailyStart: "22:00", DailyEnd: "02:00", AppliesDelivery: true, AppliesPickup: true},
	} {
		id, err := a.SavePromotion(ctx, bid, 0, p, app.Actor{Type: "system"})
		must(err)
		must(a.SetPromotionStatus(ctx, bid, id, "active", app.Actor{Type: "system"}))
	}

	// One look per channel so the three layouts can be compared right away.
	for ch, l := range map[string]app.ThemeLook{
		"delivery": {Theme: "classic", Preset: "orange", Settings: map[string]any{"layout": "list"}},
		"qr":       {Theme: "classic", Preset: "teal", Settings: map[string]any{"layout": "featured"}},
		"ipad":     {Theme: "classic", Preset: "violet", Settings: map[string]any{"layout": "grid"}},
	} {
		must(a.SaveThemeDraft(ctx, bid, 0, ch, l))
		must(a.PublishTheme(ctx, bid, 0, ch, app.Actor{Type: "system"}))
	}

	// Dine-in tables 01 to 08: five in the hall, two private rooms and a
	// table for two on the terrace. Their QR links are on the Tables screen.
	for i := 1; i <= 8; i++ {
		area, seats := "大厅", 4
		if i == 6 || i == 7 {
			area, seats = "包间", 8
		} else if i == 8 {
			area, seats = "露台", 2
		}
		_, err := a.SaveTable(ctx, bid, 0, app.TableInput{Name: fmt.Sprintf("%02d", i), Area: area, Seats: seats, Active: true, Sort: i})
		must(err)
	}

	for _, u := range []app.NewUser{
		{Username: "cashier1", DisplayName: "收银 小陈", Role: "cashier"},
		{Username: "kitchen1", DisplayName: "后厨 阿明", Role: "kitchen"},
		{Username: "rider1", DisplayName: "骑手 Juan", Role: "rider", Phone: "+639171234567"},
		{Username: "rider2", DisplayName: "骑手 Maria", Role: "rider", Phone: "+639181234567"},
		// Two people with more than one post, to try the workbench's identity switch.
		{Username: "zhang1", DisplayName: "小张", Role: "staff", Posts: []app.PostInput{
			{Kind: app.PostStation, StationID: fryer}, {Kind: app.PostStation, StationID: wok}}},
		{Username: "wang1", DisplayName: "小王", Role: "staff", Phone: "+639191234567", Posts: []app.PostInput{
			{Kind: app.PostPacking}, {Kind: app.PostRider}}},
	} {
		u.Password = demoPassword
		_, err := a.CreateStaff(ctx, bid, u)
		must(err)
	}
}

func i64p(v int64) *int64 { return &v }
