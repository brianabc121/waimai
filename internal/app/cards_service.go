package app

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// The booking card (预约卡, docs/BOOKING_DESIGN.md §13): staff send a
// service in a chat, with the person when they mean them, and whoever opens
// it sees its next free times; a tap on one opens the booking page with the
// service, the person and the time chosen, and the guest confirms there.
// The guest sends their own booking back with an order card, which shows a
// service order's time and services.

// svcCardSlots is how many free times a booking card shows.
const svcCardSlots = 6

// svcSendableSQL is a service on sale at the store ($2, 0 any) that guests
// may book themselves, and the person ($3, 0 anyone) active at that store
// and able to do it.
const svcSendableSQL = `SELECT EXISTS (SELECT 1 FROM menu_items i JOIN branches b ON b.id = i.branch_id
	WHERE i.id=$1 AND ($2::bigint = 0 OR i.branch_id = $2) AND i.kind='service' AND i.published AND NOT i.archived
		AND b.deleted_at IS NULL AND i.online_bookable
		AND ($3::bigint = 0 OR EXISTS (SELECT 1 FROM service_staff s WHERE s.id=$3 AND s.branch_id = i.branch_id AND s.active AND s.online
			AND (NOT EXISTS (SELECT 1 FROM item_staff x WHERE x.item_id = i.id) OR EXISTS (SELECT 1 FROM item_staff x WHERE x.item_id = i.id AND x.staff_id = s.id)))))`

func (a *App) viewServiceCards(ctx context.Context, _ CardViewer, cs []*CardView, lang string) error {
	stores := cardBranches{}
	for _, c := range cs {
		var bid int64
		if err := a.DB.QueryRow(ctx, `SELECT branch_id FROM menu_items WHERE id=$1 AND kind='service'`, c.ID).Scan(&bid); err != nil {
			if isNoRows(err) {
				c.State = "off"
				continue
			}
			return err
		}
		cb, err := stores.get(ctx, a, bid, 0)
		if err != nil {
			return err
		}
		if cb == nil {
			c.State = "off"
			continue
		}
		cb.dress(c)
		items, _, err := brandItems(ctx, a.DB, bid, cb.brand, false)
		if err != nil {
			return err
		}
		var it *Item
		for _, x := range items {
			if x.ID == c.ID {
				it = x
			}
		}
		if it == nil || it.Service == nil || !it.Service.OnlineBookable {
			c.State = "off"
			continue
		}
		if loc, err := localeFor(ctx, a.DB, cb.b, lang); err != nil {
			return err
		} else if loc != nil {
			loc.item(it)
		}
		// "from" as the store's page says it (a senior person's price is higher)
		c.Name, c.Pic, c.Price, c.From = it.Name, it.ImageURL, it.Price, svcFrom(it)
		if it.NameTr != "" {
			c.Name = it.NameTr
		}
		c.Minutes = it.Service.DurDo + it.Service.DurWait + it.Service.DurDo2
		if c.B != 0 {
			if err := a.DB.QueryRow(ctx, `SELECT name FROM service_staff WHERE id=$1 AND branch_id=$2 AND active AND online`, c.B, bid).
				Scan(&c.Staff); err != nil {
				if isNoRows(err) {
					c.State = "off"
					continue
				}
				return err
			}
		}
		if !cb.b.SellsServices() {
			c.State = "off"
			continue
		}
		// sent for a day, from a time (the assistant's free times)
		from, at := time.Now().In(cb.b.location()).Format("2006-01-02"), ""
		if len(c.D) >= 10 && c.D[:10] >= from {
			from = c.D[:10]
			if len(c.D) == 16 {
				at = c.D[11:]
			}
		}
		var days []SlotDay
		if it.Service.BookShape == ShapeClass {
			c.Class = true
			days, err = a.classDays(ctx, cb.b, it.ID, c.B, from, 7)
		} else {
			days, err = a.slots(ctx, a.DB, cb.b, SlotsInput{From: from, Days: 3,
				Lines: []ServiceLineInput{{Guest: 1, ItemID: it.ID, StaffID: c.B}}}, true)
		}
		if err != nil {
			if _, ok := err.(*Error); ok {
				c.State = "off"
				continue
			}
			return err
		}
		if at != "" && len(days) > 0 && days[0].Day == from {
			days[0].Times = slices.DeleteFunc(slices.Clone(days[0].Times), func(hm string) bool { return hm < at })
		}
		n := 0
		c.Slots = []SlotDay{}
		for _, d := range days {
			if n >= svcCardSlots {
				break
			}
			if len(d.Times) > svcCardSlots-n {
				d.Times = d.Times[:svcCardSlots-n]
			}
			n += len(d.Times)
			if len(d.Times) > 0 {
				c.Slots = append(c.Slots, SlotDay{Day: d.Day, Times: d.Times})
			}
		}
		c.State = "ok"
		if n == 0 {
			c.State = "full"
		}
	}
	return nil
}

// CardPickStaff is a person a booking card may name.
type CardPickStaff struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// storeServicePicks fills the drawer's booking tab: the services guests may
// book themselves, each with the people who do it. Free times are not worked
// out here (the card shows them once sent): the drawer stays quick.
func (a *App) storeServicePicks(ctx context.Context, branchID int64, lang string) ([]CardPick, error) {
	out := []CardPick{}
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	if !b.SellsServices() {
		return out, nil
	}
	cats, err := loadMenu(ctx, a.DB, branchID, true)
	if err != nil {
		return nil, err
	}
	loc, err := localeFor(ctx, a.DB, b, lang)
	if err != nil {
		return nil, err
	}
	// the people online, and which services each does (none listed: all)
	type person struct {
		CardPickStaff
		items map[int64]bool
	}
	people := []*person{}
	rows, err := a.DB.Query(ctx, `SELECT s.id, s.name, COALESCE(array_agg(x.item_id) FILTER (WHERE x.item_id IS NOT NULL), '{}')
		FROM service_staff s LEFT JOIN item_staff x ON x.staff_id = s.id
		WHERE s.branch_id=$1 AND s.active AND s.online GROUP BY s.id ORDER BY s.sort, s.id`, branchID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		p := &person{items: map[int64]bool{}}
		var ids []int64
		if err := rows.Scan(&p.ID, &p.Name, &ids); err != nil {
			rows.Close()
			return nil, err
		}
		for _, id := range ids {
			p.items[id] = true
		}
		people = append(people, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// a service naming its people is done by them only
	limited := map[int64]bool{}
	if err := func() error {
		rows, err := a.DB.Query(ctx, `SELECT DISTINCT x.item_id FROM item_staff x JOIN menu_items i ON i.id = x.item_id WHERE i.branch_id=$1`, branchID)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		for _, id := range ids {
			limited[id] = true
		}
		return err
	}(); err != nil {
		return nil, err
	}
	for ci := range cats {
		for ii := range cats[ci].Items {
			it := &cats[ci].Items[ii]
			if it.Kind != ItemService || it.Service == nil || !it.Service.OnlineBookable {
				continue
			}
			if loc != nil {
				loc.item(it)
			}
			name := it.Name
			if it.NameTr != "" {
				name = it.NameTr
			}
			p := CardPick{Card: CardRef{K: "svc", ID: it.ID}, Group: "all", Code: it.Code, Category: cats[ci].Name,
				View: CardView{K: "svc", ID: it.ID, State: "ok", Name: name, Pic: it.ImageURL, Price: it.Price,
					From: it.Service.PriceFrom, Currency: b.Currency, Minutes: it.Service.DurDo + it.Service.DurWait + it.Service.DurDo2},
				Staff: []CardPickStaff{}}
			for _, s := range people {
				if !limited[it.ID] || s.items[it.ID] {
					p.Staff = append(p.Staff, s.CardPickStaff)
				}
			}
			if it.SoldOut {
				p.Why, p.View.State = "sold_out", "sold_out"
			}
			out = append(out, p)
		}
	}
	return out, nil
}

// classDays are a class's sessions guests can still book a place in (with
// the teacher, 0 any) from the day for so many days, as the store's
// timetable lists them.
func (a *App) classDays(ctx context.Context, b *Branch, itemID, staffID int64, from string, days int) ([]SlotDay, error) {
	cl, err := a.StoreClassesOf(ctx, b.Slug, "", from, days)
	if err != nil {
		return nil, err
	}
	loc := b.location()
	out := []SlotDay{}
	for _, s := range cl.Sessions {
		if s.ItemID != itemID || s.Cancelled || s.Left <= 0 || (staffID != 0 && (s.StaffID == nil || *s.StaffID != staffID)) {
			continue
		}
		at := s.StartsAt.In(loc)
		d := at.Format("2006-01-02")
		if len(out) == 0 || out[len(out)-1].Day != d {
			out = append(out, SlotDay{Day: d, Times: []string{}})
		}
		out[len(out)-1].Times = append(out[len(out)-1].Times, at.Format("15:04"))
	}
	return out, nil
}
