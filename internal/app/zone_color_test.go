package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Every delivery area has a colour, set on the delivery map page, and the
// order carries the area's colour as it is now (docs/MAP_ZONES_DESIGN.md §11).
func TestZoneColors(t *testing.T) {
	s := newStore(t, true)
	a, ctx := testApp, context.Background()
	color := func(id int64) string {
		t.Helper()
		var c string
		noErr(t, a.DB.QueryRow(ctx, `SELECT color FROM delivery_zones WHERE id=$1`, id).Scan(&c))
		return c
	}
	p := app.ZonePalette

	// newStore's area was saved without a colour: it took the first one.
	if got := color(s.zoneID); got != p[0] {
		t.Fatalf("first area: %q, want %q", got, p[0])
	}
	// The next takes the first colour no other area has, whatever its case.
	second, err := a.SaveZone(ctx, s.branchID, 0, app.ZoneInput{Name: "second", Fee: 100, Active: true})
	noErr(t, err)
	mine, err := a.SaveZone(ctx, s.branchID, 0, app.ZoneInput{Name: "mine", Fee: 100, Active: true, Color: "#7C3AED"})
	noErr(t, err)
	fourth, err := a.SaveZone(ctx, s.branchID, 0, app.ZoneInput{Name: "fourth", Fee: 100, Active: true})
	noErr(t, err)
	if color(second) != p[1] || color(mine) != "#7C3AED" || color(fourth) != p[3] {
		t.Fatalf("colours given: %q %q %q", color(second), color(mine), color(fourth))
	}
	// Several new areas in one batch each get their own.
	ids, err := a.SaveZones(ctx, s.branchID, app.ZoneBatch{Zones: []app.ZoneChange{
		{ZoneInput: app.ZoneInput{Name: "b1", Fee: 100, Active: true}},
		{ZoneInput: app.ZoneInput{Name: "b2", Fee: 100, Active: true}}}})
	noErr(t, err)
	if color(ids[0]) != p[4] || color(ids[1]) != p[5] {
		t.Fatalf("batch colours: %q %q", color(ids[0]), color(ids[1]))
	}
	// Saving an area without a colour keeps its own; a bad one is refused.
	_, err = a.SaveZone(ctx, s.branchID, s.zoneID, app.ZoneInput{Name: "Z", Fee: 6900, Active: true})
	noErr(t, err)
	if color(s.zoneID) != p[0] {
		t.Fatalf("colour lost on save: %q", color(s.zoneID))
	}
	_, err = a.SaveZone(ctx, s.branchID, s.zoneID, app.ZoneInput{Name: "Z", Fee: 6900, Active: true, Color: "red"})
	wantCode(t, err, "VALIDATION")
	// The table holds no area without a colour.
	_, err = a.DB.Exec(ctx, `INSERT INTO delivery_zones (branch_id, name, color) VALUES ($1, 'x', '')`, s.branchID)
	if err == nil {
		t.Fatal("an area without a colour was stored")
	}

	// The quote and the order name the area in its colour …
	q := s.quote(t, "delivery", s.cart())
	if q.ZoneName != "Z" || q.ZoneColor != p[0] {
		t.Fatalf("quote area: %q %q", q.ZoneName, q.ZoneColor)
	}
	o := s.place(t, "delivery", s.cart())
	got, err := a.GetOrder(ctx, o.ID)
	noErr(t, err)
	if got.ZoneName != "Z" || got.ZoneColor != p[0] {
		t.Fatalf("order area: %q %q", got.ZoneName, got.ZoneColor)
	}
	// … as the map page has it now, and grey ('') once the area is gone.
	_, err = a.SaveZone(ctx, s.branchID, s.zoneID, app.ZoneInput{Name: "Z", Fee: 6900, Active: true, Color: "#e03131"})
	noErr(t, err)
	got, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	if got.ZoneColor != "#e03131" {
		t.Fatalf("order after the colour changed: %q", got.ZoneColor)
	}
	noErr(t, a.DeleteZone(ctx, s.branchID, s.zoneID))
	got, err = a.GetOrder(ctx, o.ID)
	noErr(t, err)
	if got.ZoneName != "Z" || got.ZoneColor != "" {
		t.Fatalf("order after the area was deleted: %q %q", got.ZoneName, got.ZoneColor)
	}
}
