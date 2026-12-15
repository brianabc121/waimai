package app

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"
)

// The industries that sell services (docs/SERVICE_DESIGN.md §4): what each
// calls its people, which rules it starts with and the examples the getting
// started list adds with one tap. They are only defaults: the owner changes
// everything in the settings. The first batch opens the five beauty kinds and
// "other services" (Q24); the rest come with their own building blocks: the
// fourth brings photo studios, car washes and timed places (billiards,
// karaoke, courts).

type sampleService struct {
	Name     starterText
	Price    int64
	Do       int
	Wait     int
	Do2      int
	Buffer   int
	From     bool
	Online   bool
	Room     bool // takes the industry's first kind of room
	Template []string
	// Staff is how many people it takes (0: one).
	Staff int
	// Class: booked as seats of sessions on a timetable (课程, §5.11);
	// Where: done at the store, at home or both ("" the industry's).
	Class bool
	Where string
}

type sampleRoomKind struct {
	Name     starterText
	Capacity int
	Fee      int64
	Count    int
	Prefix   string
	// Timed: its tables are charged by the time used (§5.10, G6).
	Timed *TimedPlan
}

type serviceIndustry struct {
	Key        string
	Word       starterText
	GenderPick bool
	RoomPick   bool
	// Rooms: the getting started list asks for rooms and beds first;
	// NoStaff: nobody is booked (a table is), so it asks for no people.
	Rooms   bool
	NoStaff bool
	// Home: its services are done at the customer's home (上门, §5.9), and
	// a new store sells that way.
	Home bool
	// Rotation is the industry's rule for guests nobody asked for (§5.7);
	// Minors: a guest under 18 comes with a parent (§9).
	Rotation  string
	Minors    bool
	Levels    []starterText
	RoomKinds []sampleRoomKind
	Services  []sampleService
}

var serviceIndustries = []serviceIndustry{
	{Key: "hair", Word: starterText{"发型师", "Stylist"}, Rotation: RotFewestAny,
		Levels: []starterText{{"设计师", "Stylist"}, {"首席", "Senior stylist"}, {"总监", "Director"}},
		Services: []sampleService{
			{Name: starterText{"男士剪发", "Men's haircut"}, Price: 30000, Do: 45, Online: true, Template: []string{"shampoo", "hair_extras"}},
			{Name: starterText{"女士洗剪吹", "Women's cut and blow-dry"}, Price: 45000, Do: 60, Online: true, Template: []string{"shampoo", "hair_extras"}},
			{Name: starterText{"染发", "Colour"}, Price: 120000, Do: 40, Wait: 35, Do2: 25, Online: true, From: true},
		}},
	{Key: "nails", Word: starterText{"美甲师", "Nail technician"}, Rotation: RotFewestAny,
		Levels: []starterText{{"美甲师", "Nail technician"}, {"高级美甲师", "Senior technician"}},
		Services: []sampleService{
			{Name: starterText{"凝胶美甲", "Gel manicure"}, Price: 80000, Do: 75, Buffer: 10, Online: true, Template: []string{"nail_length", "nail_extras"}},
			{Name: starterText{"手部护理", "Hand care"}, Price: 35000, Do: 30, Online: true},
		}},
	{Key: "skin", Word: starterText{"美容师", "Beautician"}, Rooms: true, Rotation: RotFewestAny, Minors: true,
		RoomKinds: []sampleRoomKind{{Name: starterText{"美容床", "Treatment bed"}, Capacity: 1, Count: 3, Prefix: ""}},
		Services: []sampleService{
			{Name: starterText{"深层清洁", "Deep cleansing facial"}, Price: 90000, Do: 60, Buffer: 10, Online: true, Room: true},
			{Name: starterText{"补水护理", "Hydrating facial"}, Price: 120000, Do: 75, Buffer: 10, Online: true, Room: true},
		}},
	{Key: "massage", Word: starterText{"技师", "Therapist"}, GenderPick: true, RoomPick: true, Rooms: true,
		Rotation: RotFreeLongest, Minors: true,
		Levels: []starterText{{"技师", "Therapist"}, {"高级技师", "Senior therapist"}},
		RoomKinds: []sampleRoomKind{
			{Name: starterText{"单人房", "Single room"}, Capacity: 1, Count: 3, Prefix: "10"},
			{Name: starterText{"双人房", "Double room"}, Capacity: 2, Count: 1, Prefix: "20"},
			{Name: starterText{"足疗位", "Foot spa chair"}, Capacity: 1, Count: 6, Prefix: "F"},
		},
		Services: []sampleService{
			{Name: starterText{"全身推拿", "Full body massage"}, Price: 60000, Do: 60, Online: true, Room: true, Template: []string{"duration", "massage_extras"}},
			{Name: starterText{"足底按摩", "Foot massage"}, Price: 40000, Do: 60, Online: true, Room: true, Template: []string{"duration"}},
			{Name: starterText{"肩颈放松", "Neck and shoulders"}, Price: 30000, Do: 30, Online: true, Room: true},
			{Name: starterText{"加钟 30 分钟", "30 more minutes"}, Price: 25000, Do: 30, Online: false, Room: true},
		}},
	{Key: "pet", Word: starterText{"美容师", "Groomer"}, Rooms: true, Rotation: RotFewestAny,
		RoomKinds: []sampleRoomKind{{Name: starterText{"美容台", "Grooming table"}, Capacity: 1, Count: 2, Prefix: ""}},
		Services: []sampleService{
			{Name: starterText{"洗澡", "Bath"}, Price: 50000, Do: 60, Buffer: 10, Online: true, Room: true, Template: []string{"pet_size", "pet_extras"}},
			{Name: starterText{"美容造型", "Full groom"}, Price: 90000, Do: 90, Buffer: 10, Online: true, Room: true, Template: []string{"pet_size", "pet_extras"}},
		}},
	{Key: "photo", Word: starterText{"摄影师", "Photographer"}, Rooms: true, Rotation: RotFewestAny,
		RoomKinds: []sampleRoomKind{{Name: starterText{"影棚", "Studio"}, Capacity: 3, Count: 1, Prefix: ""}},
		// a portrait is make-up then the shoot: two services one after the
		// other in one booking, each with its own person
		Services: []sampleService{
			{Name: starterText{"证件照", "ID photo"}, Price: 15000, Do: 20, Online: true, Room: true},
			{Name: starterText{"写真化妆", "Make-up for a portrait"}, Price: 50000, Do: 60, Online: true},
			{Name: starterText{"写真拍摄", "Portrait shoot"}, Price: 150000, Do: 120, Buffer: 10, Online: true, Room: true},
		}},
	{Key: "car", Word: starterText{"师傅", "Technician"}, Rooms: true, Rotation: RotFewestAny,
		RoomKinds: []sampleRoomKind{{Name: starterText{"洗车工位", "Wash bay"}, Capacity: 1, Count: 2, Prefix: ""}},
		Services: []sampleService{
			{Name: starterText{"普洗", "Basic wash"}, Price: 25000, Do: 30, Online: true, Room: true, Template: []string{"car_type", "car_extras"}},
			{Name: starterText{"打蜡", "Wax"}, Price: 80000, Do: 60, Online: true, Room: true, Template: []string{"car_type"}},
		}},
	// billiards and karaoke: a table is booked, nobody; the time is charged
	// in blocks (G6) and drinks are goods on the same order
	{Key: "venue", Word: starterText{"服务人员", "Staff"}, Rooms: true, NoStaff: true, Rotation: RotFewestAny,
		RoomKinds: []sampleRoomKind{
			{Name: starterText{"台球桌", "Billiard table"}, Capacity: 4, Count: 6, Prefix: "",
				Timed: &TimedPlan{BlockMin: 30, Price: 9000, PeakPrice: 12000, GraceMin: 5, MinBlocks: 1,
					Peaks: []PeakSpan{{Days: []int{0, 1, 2, 3, 4, 5, 6}, From: "18:00", To: "02:00"}}}},
			{Name: starterText{"小包厢", "Small karaoke room"}, Capacity: 6, Count: 3, Prefix: "K",
				Timed: &TimedPlan{BlockMin: 60, Price: 30000, PeakPrice: 45000, GraceMin: 10, MinBlocks: 2,
					Peaks: []PeakSpan{{Days: []int{0, 1, 2, 3, 4, 5, 6}, From: "19:00", To: "02:00"}},
					Label: "包厢费", LabelEn: "Room fee"}},
		}},
	// at the customer's home (§5.9): the people go, no rooms; the way there
	// and back is kept in the books, the fee is the delivery fee (G7)
	{Key: "domestic", Word: starterText{"阿姨", "Cleaner"}, Home: true, Rotation: RotFewestAny,
		Services: []sampleService{
			{Name: starterText{"日常保洁", "Standard cleaning"}, Price: 80000, Do: 120, Online: true, Template: []string{"clean_hours", "clean_extras"}},
			{Name: starterText{"深度保洁（两位一起）", "Deep cleaning (two cleaners)"}, Price: 200000, Do: 240, Online: true, Staff: 2,
				Template: []string{"clean_extras"}},
		}},
	{Key: "repair", Word: starterText{"师傅", "Technician"}, Home: true, Rotation: RotFewestAny,
		Services: []sampleService{
			{Name: starterText{"空调清洗", "Air conditioner cleaning"}, Price: 120000, Do: 60, Online: true, From: true, Template: []string{"ac_units"}},
			{Name: starterText{"水电维修（上门检查）", "Plumbing and electrics (home check)"}, Price: 50000, Do: 60, Online: true, From: true},
		}},
	// classes (§5.11): a group class is booked as a seat of a session on the
	// timetable, paid mostly with a class pack (次卡); one-to-one is booked
	// as any service
	{Key: "fitness", Word: starterText{"教练", "Coach"}, Rooms: true, Rotation: RotFewestAny,
		RoomKinds: []sampleRoomKind{{Name: starterText{"教室", "Studio"}, Capacity: 10, Count: 2, Prefix: ""}},
		Services: []sampleService{
			{Name: starterText{"流瑜伽团课", "Flow yoga class"}, Price: 45000, Do: 60, Online: true, Room: true, Class: true},
			{Name: starterText{"普拉提团课", "Pilates class"}, Price: 45000, Do: 60, Online: true, Room: true, Class: true},
			{Name: starterText{"私教课", "Personal training"}, Price: 150000, Do: 60, Online: true},
		}},
	{Key: "tutor", Word: starterText{"老师", "Teacher"}, Rooms: true, Rotation: RotFewestAny, Minors: true,
		RoomKinds: []sampleRoomKind{{Name: starterText{"教室", "Classroom"}, Capacity: 8, Count: 2, Prefix: ""}},
		Services: []sampleService{
			{Name: starterText{"小班数学", "Small-group maths"}, Price: 60000, Do: 90, Online: true, Room: true, Class: true},
			{Name: starterText{"一对一辅导", "One-to-one tutoring"}, Price: 120000, Do: 60, Online: true, Where: WhereBoth},
		}},
	{Key: "service", Word: starterText{"服务人员", "Staff"}, Rotation: RotFewestAny},
}

// ServiceTypes are the business types that sell services, in the order the
// sign-up page lists them.
var ServiceTypes = []string{"hair", "nails", "skin", "massage", "pet", "photo", "car", "venue", "fitness", "tutor", "domestic", "repair",
	"service"}

func industryByKey(key string) *serviceIndustry {
	for i := range serviceIndustries {
		if serviceIndustries[i].Key == key {
			return &serviceIndustries[i]
		}
	}
	return nil
}

// ServiceIndustry is an industry's suggestions as the settings and the
// getting started list show them, in the store's language.
type ServiceIndustry struct {
	Key        string   `json:"key"`
	StaffWord  string   `json:"staff_word"`
	GenderPick bool     `json:"gender_pick"`
	RoomPick   bool     `json:"room_pick"`
	Rooms      bool     `json:"rooms"`
	NoStaff    bool     `json:"no_staff,omitempty"`
	Home       bool     `json:"home,omitempty"`
	Levels     []string `json:"levels"`
	RoomKinds  []string `json:"room_kinds"`
	Services   []string `json:"services"`
}

// industryOf is a store type's industry ("other services" for any type that
// is not one), shown in Chinese and English as the store's menu language says.
func industryOf(businessType string) *ServiceIndustry {
	return industryIn(businessType, "zh")
}

func industryIn(businessType, lang string) *ServiceIndustry {
	ind := industryByKey(businessType)
	if ind == nil {
		ind = industryByKey("service")
	}
	pick := func(t starterText) string {
		if lang == "zh" || lang == "zh-Hant" || t.En == "" {
			return t.Zh
		}
		return t.En
	}
	out := &ServiceIndustry{Key: ind.Key, StaffWord: pick(ind.Word), GenderPick: ind.GenderPick, RoomPick: ind.RoomPick,
		Rooms: ind.Rooms, NoStaff: ind.NoStaff, Home: ind.Home, Levels: []string{}, RoomKinds: []string{}, Services: []string{}}
	for _, l := range ind.Levels {
		out.Levels = append(out.Levels, pick(l))
	}
	for _, k := range ind.RoomKinds {
		out.RoomKinds = append(out.RoomKinds, pick(k.Name))
	}
	for _, s := range ind.Services {
		out.Services = append(out.Services, pick(s.Name))
	}
	return out
}

// industryDefaults are the booking rules a new store of the type starts with.
func industryDefaults(businessType string) BookingSettings {
	s := unsetBooking().normalized()
	if ind := industryByKey(businessType); ind != nil {
		s.GenderPick, s.RoomPick, s.Rotation, s.MinorsParent = ind.GenderPick, ind.RoomPick, ind.Rotation, ind.Minors
	}
	return s
}

// AddServiceExamples adds the industry's examples (what), skipping what the
// store has by name already: "levels", "rooms" (kinds and their rooms) or
// "services" (in a category of their own, with the industry's option
// templates when the store has them). It says how many it added.
func (a *App) AddServiceExamples(ctx context.Context, branchID int64, what string, actor Actor) (int, error) {
	if !slices.Contains([]string{"levels", "rooms", "services"}, what) {
		return 0, ErrValidation("add levels, rooms or services")
	}
	n := 0
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		b, err := scanBranch(tx.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1 FOR UPDATE`, branchID))
		if err != nil {
			return err
		}
		ind := industryByKey(b.BusinessType)
		if ind == nil {
			ind = industryByKey("service")
		}
		zh := b.MenuLang == "zh" || b.MenuLang == "zh-Hant"
		name := func(t starterText) (string, string) {
			if zh {
				return t.Zh, t.En
			}
			return t.En, ""
		}
		switch what {
		case "levels":
			for i, l := range ind.Levels {
				nm, en := name(l)
				tag, err := tx.Exec(ctx, `INSERT INTO staff_levels (branch_id, name, name_en, sort)
					SELECT $1, $2, $3, $4 WHERE NOT EXISTS (SELECT 1 FROM staff_levels WHERE branch_id=$1 AND name=$2)`,
					branchID, nm, en, i)
				if err != nil {
					return err
				}
				n += int(tag.RowsAffected())
			}
		case "rooms":
			for i, k := range ind.RoomKinds {
				nm, en := name(k.Name)
				var plan *TimedPlan
				var timed []byte
				if k.Timed != nil {
					p := *k.Timed
					p.Peaks = slices.Clone(p.Peaks)
					if !zh {
						p.Label, p.LabelEn = p.LabelEn, ""
					}
					if err := p.clean(); err != nil {
						return err
					}
					plan = &p
					timed, _ = json.Marshal(plan)
				}
				var kindID int64
				err := tx.QueryRow(ctx, `INSERT INTO resource_kinds (branch_id, name, name_en, capacity, fee, sort, timed)
					SELECT $1, $2, $3, $4, $5, $6, $7 WHERE NOT EXISTS (SELECT 1 FROM resource_kinds WHERE branch_id=$1 AND name=$2 AND NOT archived)
					RETURNING id`, branchID, nm, en, k.Capacity, k.Fee, i, timed).Scan(&kindID)
				if isNoRows(err) {
					continue
				}
				if err != nil {
					return err
				}
				n++
				for j := 1; j <= k.Count; j++ {
					label := k.Prefix + strconv.Itoa(j)
					if k.Prefix == "" {
						label = nm + " " + strconv.Itoa(j)
					}
					if _, err := tx.Exec(ctx, `INSERT INTO resources (branch_id, kind_id, name, sort) VALUES ($1,$2,$3,$4)`,
						branchID, kindID, label, j); err != nil {
						return err
					}
				}
				if plan != nil {
					if err := ensureTableService(ctx, tx, branchID, kindID, nm, en, *plan); err != nil {
						return err
					}
				}
			}
		case "services":
			added, err := addSampleServices(ctx, tx, b, ind, name)
			if err != nil {
				return err
			}
			n = added
		}
		if n == 0 {
			return nil
		}
		if err := audit(ctx, tx, branchID, 0, actor, "booking.examples", map[string]any{"what": what, "added": n}); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
	return n, err
}

// addSampleServices puts the examples on sale: the owner changes the prices
// and lengths, and the opening guide's "services" step is done.
func addSampleServices(ctx context.Context, tx pgx.Tx, b *Branch, ind *serviceIndustry, name func(starterText) (string, string)) (int, error) {
	catName, catEn := name(starterText{"服务项目", "Services"})
	var catID int64
	err := tx.QueryRow(ctx, `SELECT id FROM menu_categories WHERE branch_id=$1 AND name=$2 AND NOT archived`, b.ID, catName).Scan(&catID)
	if isNoRows(err) {
		err = tx.QueryRow(ctx, `INSERT INTO menu_categories (branch_id, name, name_en, sort)
			VALUES ($1,$2,$3, COALESCE((SELECT max(sort)+1 FROM menu_categories WHERE branch_id=$1), 0)) RETURNING id`,
			b.ID, catName, catEn).Scan(&catID)
	}
	if err != nil {
		return 0, err
	}
	var firstKind *int64
	if err := tx.QueryRow(ctx, `SELECT id FROM resource_kinds WHERE branch_id=$1 AND NOT archived ORDER BY sort, id LIMIT 1`,
		b.ID).Scan(&firstKind); err != nil && !isNoRows(err) {
		return 0, err
	}
	n := 0
	for i, s := range ind.Services {
		nm, en := name(s.Name)
		var itemID int64
		staff, where, shape := max(s.Staff, 1), WhereVisit, ShapeSlot
		if ind.Home {
			where = WhereHome
		}
		if s.Where != "" {
			where = s.Where
		}
		if s.Class {
			shape = ShapeClass
		}
		err := tx.QueryRow(ctx, `INSERT INTO menu_items (branch_id, category_id, name, name_en, price, sort, kind,
			dur_do, dur_wait, dur_do2, buffer_min, online_bookable, price_from, staff_need, needs_prep,
			delivery_available, pickup_available, dine_in_available, published, svc_where, book_shape)
			SELECT $1, $2, $3, $4, $5, $6, 'service', $7, $8, $9, $10, $11, $12, $13, false, false, false, false, true, $14, $15
			WHERE NOT EXISTS (SELECT 1 FROM menu_items WHERE branch_id=$1 AND name=$3 AND NOT archived)
			RETURNING id`, b.ID, catID, nm, en, s.Price, i, s.Do, s.Wait, s.Do2, s.Buffer, s.Online, s.From, staff, where, shape).Scan(&itemID)
		if isNoRows(err) {
			continue
		}
		if err != nil {
			return 0, err
		}
		n++
		if s.Room && firstKind != nil {
			if _, err := tx.Exec(ctx, `INSERT INTO menu_item_resource_kinds (item_id, kind_id, sort) VALUES ($1,$2,0)`,
				itemID, *firstKind); err != nil {
				return 0, err
			}
		}
		for k, key := range s.Template {
			j := slices.IndexFunc(StarterTemplates, func(t starterTemplate) bool { return t.Key == key })
			if j < 0 {
				continue
			}
			_, v := StarterTemplates[j].in(b.MenuLang)
			if _, err := tx.Exec(ctx, `INSERT INTO menu_item_option_templates (item_id, template_id, sort)
				SELECT $1, t.id, $4 FROM option_templates t WHERE t.branch_id=$2 AND t.name=$3
				ON CONFLICT DO NOTHING`, itemID, b.ID, v.Name, k); err != nil {
				return 0, err
			}
		}
		if err := syncItemTemplates(ctx, tx, itemID); err != nil {
			return 0, err
		}
	}
	return n, nil
}

// bookingDefaultsJSON is the booking_settings a new store of the type starts with.
func bookingDefaultsJSON(businessType string) []byte {
	raw, _ := json.Marshal(industryDefaults(businessType))
	return raw
}

// SetServiceIndustry makes a store one of a service industry, with the
// industry's booking rules, the way signing up does (the demo data).
func (a *App) SetServiceIndustry(ctx context.Context, branchID int64, businessType string) error {
	if industryByKey(businessType) == nil {
		return ErrValidation("not a service industry")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE branches SET business_type=$2, booking_settings=$3 WHERE id=$1`,
			branchID, businessType, bookingDefaultsJSON(businessType)); err != nil {
			return err
		}
		if err := seedForms(ctx, tx, branchID, businessType); err != nil {
			return err
		}
		return branchChanged(ctx, tx, branchID)
	})
}
