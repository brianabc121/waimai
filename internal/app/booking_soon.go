package app

import (
	"context"
	"sort"
	"strconv"
	"time"

	"github.com/brianabc121/waimai/internal/keep"
)

// soonKeep is how old the store page's "最早可约" may be. It is a hint of
// when to come: a booking looks the times up again and never goes by this
// (docs/SERVICE_STORE_STYLE_DESIGN.md §7).
const soonKeep = time.Minute

// soonDays: how far ahead the strip on the store page looks.
const soonDays = 7

// soonTries: how many services are tried, the shortest first, before the
// week is called full.
const soonTries = 5

func newSoon() *keep.Store[*BookingSoon] { return keep.New[*BookingSoon](soonKeep, 2000) }

// SoonDay is one day of the strip: the first time something can be booked
// at ("" none); Full: the store works that day, but nothing is free.
type SoonDay struct {
	Day   string `json:"day"`
	First string `json:"first"`
	Full  bool   `json:"full"`
}

// StaffSoon is the first time a person can be booked, "2006-01-02 15:04" in
// the store's time; "" none in the week.
type StaffSoon struct {
	ID   int64  `json:"id"`
	Next string `json:"next"`
}

// BookingSoon is when a store's guests could come, before they picked
// anything: by its shortest service, and by each person's own shortest.
// ItemID is the service the days are for (0: nothing to book by the time).
type BookingSoon struct {
	ItemID int64       `json:"item_id"`
	Days   []SoonDay   `json:"days"`
	Staff  []StaffSoon `json:"staff"`
}

// Next is the first time of the week, "2006-01-02 15:04" in the store's
// time; "" when there is none.
func (s *BookingSoon) Next() string {
	for _, d := range s.Days {
		if d.First != "" {
			return d.Day + " " + d.First
		}
	}
	return ""
}

// BookingSoon reads a store's first free times, up to soonKeep old. The
// answer is shared: never written to.
func (a *App) BookingSoon(ctx context.Context, slug string) (*BookingSoon, error) {
	b, err := branchBySlug(ctx, a.DB, slug)
	if err != nil {
		return nil, err
	}
	if !b.SellsServices() {
		return nil, ErrNotFound
	}
	s, _, err := a.soon.Get(ctx, strconv.FormatInt(b.ID, 10), func(ctx context.Context) (*BookingSoon, error) {
		return a.bookingSoon(ctx, b, time.Now())
	})
	return s, err
}

// bookingSoon works it out with the booking page's own rules (slotDay), from
// one reading of the store's books.
func (a *App) bookingSoon(ctx context.Context, b *Branch, now time.Time) (*BookingSoon, error) {
	out := &BookingSoon{Days: []SoonDay{}, Staff: []StaffSoon{}}
	// at the store where it takes guests, else at their homes
	home := !b.SellsVisit()
	first := now.In(b.location())
	first = time.Date(first.Year(), first.Month(), first.Day(), 0, 0, 0, 0, b.location())
	bk, err := loadBook(ctx, a.DB, b, first, first.AddDate(0, 0, soonDays), 0)
	if err != nil {
		return nil, err
	}
	bk.customer = true
	bk.atHome(home)
	set := b.booking()
	earliest, latest := now.Add(time.Duration(customerLead(set, home))*time.Minute), now.AddDate(0, 0, set.AheadDays+1)

	// what guests may book by the time, the shortest first
	var items []*Item
	for _, it := range bk.items {
		if bookable(it) && it.Service.BookShape != ShapeClass && it.Service.at(whereName(home)) {
			items = append(items, it)
		}
	}
	// (as the marketplace's list orders them, so both say the same time)
	sort.Slice(items, func(i, j int) bool {
		if x, y := items[i], items[j]; shorter(x, y) || shorter(y, x) {
			return shorter(x, y)
		}
		return items[i].ID < items[j].ID
	})
	line := func(it *Item, staff int64) ([]ServiceLineInput, bool) {
		l := []ServiceLineInput{{Guest: 1, ItemID: it.ID, OptionIDs: bookPreset(it), StaffID: staff}}
		return l, bk.checkLines(l) == nil
	}

	tried := 0
	for _, it := range items {
		l, ok := line(it, 0)
		if !ok {
			continue
		}
		if tried++; tried > soonTries {
			break
		}
		days, free := make([]SoonDay, soonDays), false
		for d := range days {
			sd := bk.slotDay(first, d, earliest, latest, l, 1)
			days[d] = SoonDay{Day: sd.Day, Full: sd.Full}
			if len(sd.Times) > 0 {
				days[d].First, free = sd.Times[0], true
			}
		}
		if free || out.ItemID == 0 {
			out.ItemID, out.Days = it.ID, days
		}
		if free {
			break
		}
	}

	for _, s := range bk.staff {
		if !s.Online || (home && !s.HomeOK) {
			continue
		}
		next := ""
		for _, it := range items {
			if it.Service.StaffNeed == 0 || !it.canDo(s.ID) {
				continue
			}
			l, ok := line(it, s.ID)
			if !ok {
				continue
			}
			for d := 0; d < soonDays && next == ""; d++ {
				if sd := bk.slotDay(first, d, earliest, latest, l, 1); len(sd.Times) > 0 {
					next = sd.Day + " " + sd.Times[0]
				}
			}
			break // their shortest says it
		}
		out.Staff = append(out.Staff, StaffSoon{ID: s.ID, Next: next})
	}
	return out, nil
}

func whereName(home bool) string {
	if home {
		return WhereHome
	}
	return WhereVisit
}
