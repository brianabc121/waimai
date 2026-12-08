package app

import (
	"context"
	"slices"
	"strings"
)

// The platform's checklist templates (docs/CHECKLIST_DESIGN.md §5.5): a
// starting point by the kind of store, copied into the editor and the
// store's own from then on. Written in Chinese and English here; the store
// gets them in the language it writes in, and the usual translation does the
// rest. (The third batch lets the platform change them in its back office.)

// CkTemplate is one template, as the "from a template" list shows it.
type CkTemplate struct {
	Key  string `json:"key"`
	Kind string `json:"kind"` // food, drink, retail, beauty, parcel, rider
	// Fits: the store is of this kind (its templates are listed first)
	Fits bool      `json:"fits"`
	List Checklist `json:"list"`
}

// bi is a text in Chinese and English.
type bi [2]string

type tplItem struct {
	name       bi
	method     string
	note       bi
	unit       string
	low, high  *float64
	fixes      []bi
	retest     int
	at         *int
	skips      []bi
	minPhotos  int
	skippable  bool
	tellBossNo bool
}

type tplList struct {
	key, kind string
	name      bi
	icon      string
	split     string
	daysKind  string
	weekdays  []int
	monthdays []int
	anchor    string
	startAt   string
	offset    int
	times     []string
	everyMin  int
	until     string
	dueMin    int
	dueAnchor bool
	closeMin  int
	targets   []ChecklistTarget
	items     []tplItem
}

func f64(v float64) *float64 { return &v }
func imin(v int) *int        { return &v }

var (
	fixFridge = []bi{{"调低温度", "Turned the temperature down"}, {"东西移到别的冷柜", "Moved things to another fridge"}, {"已报修", "Reported for repair"}}
	fixCheck  = []bi{{"已处理好", "Sorted out"}, {"已报修", "Reported for repair"}, {"已告诉店长", "Told the manager"}}
	tickNo    = []bi{{"今天没用到", "Not used today"}}
)

func tFridge(at *int) tplItem {
	return tplItem{name: bi{"冷藏柜温度", "Fridge temperature"}, method: "number", unit: "°C", low: f64(0), high: f64(5), fixes: fixFridge, retest: 30, at: at}
}
func tFreezer(at *int) tplItem {
	return tplItem{name: bi{"冷冻柜温度", "Freezer temperature"}, method: "number", unit: "°C", high: f64(-18), fixes: fixFridge, retest: 30, at: at}
}

var ckTemplates = []tplList{
	// food: restaurants, fast food, bakeries
	{key: "food_open", kind: "food", name: bi{"开店清单", "Opening checklist"}, icon: "🌅", anchor: "open", offset: -30, dueMin: 30, dueAnchor: true, closeMin: 60,
		items: []tplItem{
			{name: bi{"开灯、开空调", "Lights and air conditioning on"}, method: "tick"},
			{name: bi{"燃气没有异味、阀门正常", "No gas smell, valves fine"}, method: "okfail", fixes: fixCheck},
			tFridge(nil), tFreezer(nil),
			{name: bi{"门口和大堂地面干净", "Entrance and floor clean"}, method: "photo", note: bi{"站在门口拍一张，看得到地面", "Take it from the door, with the floor in view"}},
			{name: bi{"收银台备好小票纸", "Receipt paper at the counter"}, method: "tick"},
		}},
	{key: "food_close", kind: "food", name: bi{"收店清单", "Closing checklist"}, icon: "🌙", anchor: "close", dueMin: 30, closeMin: 120,
		items: []tplItem{
			{name: bi{"关燃气总阀", "Main gas valve off"}, method: "photo", note: bi{"拍到阀门把手是关的位置", "Show the handle in the off position"}},
			{name: bi{"关灶台和电器", "Stoves and appliances off"}, method: "tick"},
			{name: bi{"冷柜门关好", "Fridge doors shut"}, method: "tick"},
			{name: bi{"垃圾清走", "Rubbish taken out"}, method: "tick"},
			{name: bi{"后厨地面拖干净", "Kitchen floor mopped"}, method: "photo"},
			{name: bi{"锁门", "Doors locked"}, method: "tick"},
			{name: bi{"交班说明", "Notes for the next shift"}, method: "text", note: bi{"今天有什么要下一班知道的", "Anything the next shift should know"}},
		}},
	{key: "food_temps", kind: "food", name: bi{"冷柜温度（一天三次）", "Fridge temperatures (3 a day)"}, icon: "🌡️", anchor: "fixed", times: []string{"10:00", "14:00", "18:00"},
		dueMin: 30, closeMin: 60, items: []tplItem{tFridge(nil), tFreezer(nil)}},
	{key: "food_rounds", kind: "food", name: bi{"洗手间和大堂巡查", "Restroom and dining room round"}, icon: "🚻", anchor: "fixed", startAt: "10:00",
		everyMin: 120, until: "21:00", dueMin: 30, closeMin: 60,
		items: []tplItem{
			{name: bi{"洗手间干净、有纸", "Restroom clean, paper stocked"}, method: "photo"},
			{name: bi{"大堂桌椅地面干净", "Tables, chairs and floor clean"}, method: "tick"},
			{name: bi{"垃圾桶没满", "Bins not full"}, method: "tick"},
		}},
	{key: "food_dinner", kind: "food", name: bi{"晚市前准备", "Before the dinner rush"}, icon: "🍳", anchor: "fixed", startAt: "16:30", dueMin: 60, closeMin: 60,
		items: []tplItem{
			{name: bi{"备料够晚市", "Enough prep for dinner"}, method: "okfail", fixes: []bi{{"马上补做", "Making more now"}, {"已告诉店长", "Told the manager"}}},
			{name: bi{"餐具消毒", "Tableware sanitised"}, method: "tick"},
			{name: bi{"调料补齐", "Sauces and seasonings topped up"}, method: "tick"},
		}},
	{key: "food_weekly", kind: "food", name: bi{"每周深度清洁", "Weekly deep clean"}, icon: "🧹", daysKind: "weekly", weekdays: []int{1}, anchor: "fixed", startAt: "15:00",
		dueMin: 120, closeMin: 240,
		items: []tplItem{
			{name: bi{"冰箱里外擦干净", "Fridges cleaned inside and out"}, method: "photo"},
			{name: bi{"油烟罩清洗", "Range hood cleaned"}, method: "photo"},
			{name: bi{"地沟清理", "Floor drains cleared"}, method: "tick", skippable: true, skips: tickNo},
		}},
	{key: "food_fire", kind: "food", name: bi{"每月消防检查", "Monthly fire safety check"}, icon: "🧯", daysKind: "monthly", monthdays: []int{1}, anchor: "fixed",
		startAt: "15:00", dueMin: 240, closeMin: 240,
		items: []tplItem{
			{name: bi{"灭火器压力在绿区", "Extinguisher gauge in the green"}, method: "okfail", fixes: []bi{{"已换新", "Replaced"}, {"已联系换药", "Refill arranged"}}},
			{name: bi{"安全出口没被挡住", "Exits not blocked"}, method: "okfail", fixes: fixCheck},
			{name: bi{"应急灯会亮", "Emergency lights work"}, method: "okfail", fixes: fixCheck},
		}},
	// drink: tea and coffee shops
	{key: "drink_open", kind: "drink", name: bi{"开店清单", "Opening checklist"}, icon: "🥤", anchor: "open", offset: -45, dueMin: 45, dueAnchor: true, closeMin: 60,
		items: []tplItem{
			{name: bi{"煮珍珠", "Tapioca pearls cooked"}, method: "tick", at: imin(0)},
			{name: bi{"开封口机、制冰机", "Sealer and ice machine on"}, method: "tick"},
			tFridge(nil),
			{name: bi{"物料都在效期内", "Ingredients within their dates"}, method: "okfail", fixes: []bi{{"过期的已倒掉", "Expired ones thrown away"}}},
			{name: bi{"门口和吧台干净", "Entrance and counter clean"}, method: "photo"},
		}},
	{key: "drink_close", kind: "drink", name: bi{"收店清单", "Closing checklist"}, icon: "🌙", anchor: "close", dueMin: 30, closeMin: 120,
		items: []tplItem{
			{name: bi{"雪克杯、量杯洗干净", "Shakers and jiggers washed"}, method: "photo"},
			{name: bi{"封口机清洁", "Sealer cleaned"}, method: "tick"},
			{name: bi{"剩下的珍珠（份）", "Pearls left (portions)"}, method: "number", unit: "份", note: bi{"倒掉前数一下", "Count before throwing away"}},
			{name: bi{"关电、锁门", "Power off, doors locked"}, method: "tick"},
		}},
	// retail: supermarkets and shops
	{key: "retail_open", kind: "retail", name: bi{"开店清单", "Opening checklist"}, icon: "🌅", anchor: "open", offset: -30, dueMin: 30, dueAnchor: true, closeMin: 60,
		items: []tplItem{
			{name: bi{"开灯、开收银机", "Lights and tills on"}, method: "tick"},
			tFridge(nil),
			{name: bi{"门口和通道干净", "Entrance and aisles clean"}, method: "photo"},
		}},
	{key: "retail_close", kind: "retail", name: bi{"收店清单", "Closing checklist"}, icon: "🌙", anchor: "close", dueMin: 30, closeMin: 120,
		items: []tplItem{
			{name: bi{"冷柜帘子拉好", "Fridge curtains down"}, method: "tick"},
			{name: bi{"垃圾清走", "Rubbish taken out"}, method: "tick"},
			{name: bi{"门窗锁好", "Doors and windows locked"}, method: "photo"},
		}},
	{key: "retail_dates", kind: "retail", name: bi{"临期商品检查", "Near-expiry check"}, icon: "📦", anchor: "fixed", startAt: "10:00", dueMin: 90, closeMin: 120,
		items: []tplItem{
			{name: bi{"临期商品已下架或贴折扣", "Near-expiry goods pulled or marked down"}, method: "okfail", fixes: []bi{{"已下架", "Pulled"}, {"已贴折扣", "Marked down"}}},
			{name: bi{"拍一下临期货架", "Photo of the near-expiry shelf"}, method: "photo"},
		}},
	{key: "retail_temps", kind: "retail", name: bi{"冷柜温度", "Fridge temperatures"}, icon: "🌡️", anchor: "fixed", times: []string{"10:00", "16:00"},
		dueMin: 30, closeMin: 60, items: []tplItem{tFridge(nil), tFreezer(nil)}},
	{key: "retail_shelves", kind: "retail", name: bi{"货架补货巡查", "Shelf restock round"}, icon: "🧾", anchor: "fixed", startAt: "10:00",
		everyMin: 180, until: "20:00", dueMin: 45, closeMin: 60,
		items: []tplItem{{name: bi{"货架补满、价签对齐", "Shelves full, price tags right"}, method: "tick"}}},
	// beauty: hair, nails, massage
	{key: "beauty_open", kind: "beauty", name: bi{"开店清单", "Opening checklist"}, icon: "🌅", anchor: "open", offset: -20, dueMin: 20, dueAnchor: true, closeMin: 60,
		items: []tplItem{
			{name: bi{"工具消毒", "Tools sanitised"}, method: "photo"},
			{name: bi{"毛巾干净够用", "Enough clean towels"}, method: "tick"},
			{name: bi{"地面和镜子干净", "Floor and mirrors clean"}, method: "tick"},
		}},
	{key: "beauty_tools", kind: "beauty", name: bi{"工具消毒记录", "Tool sanitising log"}, icon: "✅", anchor: "fixed", times: []string{"12:00", "17:00"},
		dueMin: 30, closeMin: 60, items: []tplItem{{name: bi{"剪刀、梳子、夹子消毒", "Scissors, combs and clips sanitised"}, method: "photo"}}},
	{key: "beauty_close", kind: "beauty", name: bi{"收店清单", "Closing checklist"}, icon: "🌙", anchor: "close", dueMin: 30, closeMin: 120,
		items: []tplItem{
			{name: bi{"清扫头发和地面", "Hair and floor swept"}, method: "photo"},
			{name: bi{"毛巾送洗", "Towels into the wash"}, method: "tick"},
			{name: bi{"关电、锁门", "Power off, doors locked"}, method: "tick"},
		}},
	// parcel forwarders' warehouses
	{key: "parcel_open", kind: "parcel", name: bi{"开仓清单", "Warehouse opening"}, icon: "📦", anchor: "open", offset: -15, dueMin: 15, dueAnchor: true, closeMin: 60,
		items: []tplItem{
			{name: bi{"开灯、开电脑和秤", "Lights, computer and scale on"}, method: "tick"},
			{name: bi{"秤归零、称砝码准", "Scale zeroed and checked with a weight"}, method: "okfail", fixes: []bi{{"已校准", "Recalibrated"}, {"已报修", "Reported for repair"}}},
			{name: bi{"通道没被挡住", "Aisles clear"}, method: "tick"},
		}},
	{key: "parcel_close", kind: "parcel", name: bi{"收仓清单", "Warehouse closing"}, icon: "🌙", anchor: "close", dueMin: 30, closeMin: 120,
		items: []tplItem{
			{name: bi{"今天入库的都上架", "Today's arrivals all shelved"}, method: "okfail", fixes: []bi{{"明天一早上架", "Shelving first thing tomorrow"}}},
			{name: bi{"门窗锁好", "Doors and windows locked"}, method: "photo"},
		}},
	{key: "parcel_safety", kind: "parcel", name: bi{"仓库安全检查", "Warehouse safety check"}, icon: "🧯", daysKind: "weekly", weekdays: []int{5}, anchor: "fixed",
		startAt: "15:00", dueMin: 120, closeMin: 240,
		items: []tplItem{
			{name: bi{"灭火器压力在绿区", "Extinguisher gauge in the green"}, method: "okfail", fixes: fixCheck},
			{name: bi{"电线插座没有发热破损", "Wires and sockets not hot or damaged"}, method: "okfail", fixes: fixCheck},
			{name: bi{"货架稳固", "Shelving steady"}, method: "okfail", fixes: fixCheck},
		}},
	// riders: each their own before setting off
	{key: "rider_check", kind: "rider", name: bi{"出车检查", "Before setting off"}, icon: "🛵", split: "each", anchor: "open", offset: -15, dueMin: 30, closeMin: 120,
		targets: []ChecklistTarget{{Kind: "rider"}},
		items: []tplItem{
			{name: bi{"头盔", "Helmet"}, method: "tick"},
			{name: bi{"保温箱干净", "Delivery box clean"}, method: "photo"},
			{name: bi{"电量 / 油量", "Battery / fuel"}, method: "number", unit: "%", low: f64(30), fixes: []bi{{"先去充电 / 加油", "Charging / refuelling first"}}, tellBossNo: true},
			{name: bi{"雨衣", "Raincoat"}, method: "tick", skippable: true, skips: []bi{{"今天不会下雨", "No rain today"}}},
		}},
}

// templateKinds are the kinds of templates that fit a store.
func templateKinds(b *Branch) []string {
	var out []string
	if b.SellsGoods() {
		switch b.BusinessType {
		case "tea":
			out = append(out, "drink")
		case "mart":
			out = append(out, "retail")
		default:
			out = append(out, "food")
		}
	}
	if b.SellsServices() {
		out = append(out, "beauty")
	}
	if b.SellsParcel() {
		out = append(out, "parcel")
	}
	if b.DeliveryEnabled {
		out = append(out, "rider")
	}
	return out
}

// build makes the template a checklist of the store, in its language; a
// store open all day starts at clock times instead of its opening.
func (t tplList) build(b *Branch) Checklist {
	en := !strings.HasPrefix(b.MenuLang, "zh")
	tx := func(x bi) string {
		if en {
			return x[1]
		}
		return x[0]
	}
	c := Checklist{Name: tx(t.name), Icon: t.icon, Status: "on", Split: "shared", DaysKind: "daily", Weekdays: []int{}, Monthdays: []int{},
		Anchor: t.anchor, StartAt: "09:00", Offset: t.offset, Times: append([]string{}, t.times...), EveryMin: t.everyMin,
		EveryUntil: t.until, DueMin: t.dueMin, DueAnchor: t.dueAnchor, CloseMin: t.closeMin, GraceMin: 10, RemindAt: true,
		RemindBefore: 10, RemindLate: true, EscalateMin: 15, Branches: []int64{b.ID}, Targets: []ChecklistTarget{{Kind: "all"}}}
	if t.split != "" {
		c.Split = t.split
	}
	if t.daysKind != "" {
		c.DaysKind, c.Weekdays, c.Monthdays = t.daysKind, append([]int{}, t.weekdays...), append([]int{}, t.monthdays...)
	}
	if t.startAt != "" {
		c.StartAt = t.startAt
	}
	if len(t.times) > 0 {
		c.StartAt = t.times[0]
	}
	if t.targets != nil {
		c.Targets = append([]ChecklistTarget{}, t.targets...)
	}
	if b.OpenTime == b.CloseTime && (c.Anchor == "open" || c.Anchor == "close") {
		c.StartAt = map[string]string{"open": "09:00", "close": "22:00"}[c.Anchor]
		c.Anchor, c.Offset, c.DueAnchor = "fixed", 0, false
	}
	for _, it := range t.items {
		x := ChecklistItem{Name: tx(it.name), Note: tx(it.note), AtMin: it.at, Method: it.method, MinPhotos: 1, MaxPhotos: 3,
			Refs: []int64{}, Unit: it.unit, Low: it.low, High: it.high, Fixes: []string{}, RetestMin: it.retest,
			TellBoss: !it.tellBossNo, Skippable: it.skippable, SkipReasons: []string{}}
		if it.minPhotos > 0 {
			x.MinPhotos = it.minPhotos
		}
		for _, f := range it.fixes {
			x.Fixes = append(x.Fixes, tx(f))
		}
		for _, s := range it.skips {
			x.SkipReasons = append(x.SkipReasons, tx(s))
		}
		if en && x.Unit == "份" {
			x.Unit = "portions"
		}
		c.Items = append(c.Items, x)
	}
	return c
}

// ChecklistTemplates lists the templates, those that fit the store first:
// the built-in ones as the platform changed them (not those it turned off),
// then the ones it wrote.
func (a *App) ChecklistTemplates(ctx context.Context, branchID int64) ([]CkTemplate, error) {
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	byKey, rows, err := loadTplRows(ctx, a.DB)
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, r := range rows {
		ids = append(ids, r.id)
	}
	texts, err := templateTexts(ctx, a.DB, ids, b.MenuLang)
	if err != nil {
		return nil, err
	}
	kinds := templateKinds(b)
	fit, other := []CkTemplate{}, []CkTemplate{}
	add := func(x CkTemplate) {
		x.Fits = slices.Contains(kinds, x.Kind)
		if x.Fits {
			fit = append(fit, x)
		} else {
			other = append(other, x)
		}
	}
	for _, t := range ckTemplates {
		r := byKey[t.key]
		switch {
		case r == nil:
			add(CkTemplate{Key: t.key, Kind: t.kind, List: t.build(b)})
		case r.status == "on":
			add(CkTemplate{Key: t.key, Kind: r.kind, List: localTemplate(r, b, texts[r.id])})
		}
	}
	for _, r := range rows {
		if _, builtin := builtinTemplate(r.key); !builtin && r.status == "on" {
			add(CkTemplate{Key: r.key, Kind: r.kind, List: localTemplate(r, b, texts[r.id])})
		}
	}
	return append(fit, other...), nil
}
