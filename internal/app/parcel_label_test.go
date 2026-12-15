package app_test

import (
	"context"
	"slices"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// 第四批 AI 读面单 (§20): an unclaimed parcel's label is photographed and
// read; the members it may be come back, best first, and nobody is given
// the parcel by the reading. With no picture model it says so; a partner
// sees marks only; a parcel that is someone's is not read.
func TestParcelLabelRead(t *testing.T) {
	s := newParcelShop(t)
	ctx, a := context.Background(), testApp
	stub := settingsApp(t, config.Config{MenuVisionModel: "stub"})
	c := s.join(t, "林美")
	other := s.join(t, "Ken")
	nobody, err := a.TakeIn(ctx, s.branchID, app.InboundInput{Tracking: uniq("ZT"), WarehouseID: s.wh, WeightG: 900}, s.staff)
	noErr(t, err)
	jpeg := func(words string) *app.Upload {
		return &app.Upload{Data: append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 16, 'J', 'F', 'I', 'F', 0, 0xFF, 0xD9, ' '}, words...)}
	}

	// no picture model: the photo is kept, nothing read
	r, err := a.ReadParcelLabel(ctx, s.branchID, nobody.ID, app.ParcelScope{}, jpeg("NAME=x"), s.staff)
	noErr(t, err)
	if r.Failed != "off" || r.PhotoID == 0 || r.Read != nil {
		t.Fatalf("no model: %+v", r)
	}

	// the mark after the warehouse's name, and the phone masked: the mark's
	// member first, found by both
	p4 := c.phone[len(c.phone)-4:]
	r, err = stub.ReadParcelLabel(ctx, s.branchID, nobody.ID, app.ParcelScope{}, jpeg("NAME=鹏程集运"+c.mark+" PHONE=138****"+p4+" NO=ZT1"), s.staff)
	noErr(t, err)
	if r.Failed != "" || r.Read == nil || r.Read.Kind != "label" || len(r.Matches) == 0 {
		t.Fatalf("read: %+v", r)
	}
	if m := r.Matches[0]; m.MemberID != c.memberID || m.Mark != c.mark || m.Name != "林美" ||
		!slices.Contains(m.Why, "mark") || !slices.Contains(m.Why, "phone") {
		t.Fatalf("the member first: %+v", r.Matches)
	}
	for _, m := range r.Matches {
		if m.MemberID == other.memberID {
			t.Fatalf("Ken is not on the label: %+v", r.Matches)
		}
	}
	var member *int64
	var read []byte
	noErr(t, a.DB.QueryRow(ctx, `SELECT member_id, label_read FROM parcels WHERE id=$1`, nobody.ID).Scan(&member, &read))
	if member != nil || len(read) == 0 {
		t.Fatalf("read, nobody given it: %v %s", member, read)
	}
	var calls int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM ai_calls WHERE branch_id=$1 AND feature='parcel_label'`, s.branchID).Scan(&calls))
	if calls != 1 {
		t.Fatalf("the reading put down against the store: %d", calls)
	}

	// the last photo again, for a partner: marks only
	r, err = stub.ReadParcelLabel(ctx, s.branchID, nobody.ID, app.ParcelScope{Warehouse: true, WarehouseIDs: []int64{s.wh}, Partner: true}, nil, s.staff)
	noErr(t, err)
	if len(r.Matches) == 0 || r.Matches[0].Mark != c.mark || r.Matches[0].Name != "" || r.Matches[0].Phone4 != "" || r.Read.Phone != "" {
		t.Fatalf("a partner: %+v %+v", r.Read, r.Matches)
	}
	// R20: and found by the mark only, never by a phone or a name written on a paper
	if !slices.Equal(r.Matches[0].Why, []string{"mark"}) {
		t.Fatalf("a partner's match by %v", r.Matches[0].Why)
	}
	partner := app.ParcelScope{Warehouse: true, WarehouseIDs: []int64{s.wh}, Partner: true}
	r, err = stub.ReadParcelLabel(ctx, s.branchID, nobody.ID, partner, jpeg("NAME=Ken PHONE=138****"+p4+" NO=ZT1"), s.staff)
	noErr(t, err)
	if len(r.Matches) != 0 {
		t.Fatalf("a partner found members by a name and a phone: %+v", r.Matches)
	}

	// a name alone; a picture that is no label
	r, err = stub.ReadParcelLabel(ctx, s.branchID, nobody.ID, app.ParcelScope{}, jpeg("NAME=Ken"), s.staff)
	noErr(t, err)
	if len(r.Matches) != 1 || r.Matches[0].MemberID != other.memberID || !slices.Equal(r.Matches[0].Why, []string{"name"}) {
		t.Fatalf("by the name: %+v", r.Matches)
	}
	r, err = stub.ReadParcelLabel(ctx, s.branchID, nobody.ID, app.ParcelScope{}, jpeg(""), s.staff)
	noErr(t, err)
	if r.Read.Kind != "unreadable" || len(r.Matches) != 0 {
		t.Fatalf("unreadable: %+v", r)
	}

	// the person chooses; the parcel is the member's, and is not read again
	_, err = a.GiveParcel(ctx, s.branchID, nobody.ID, c.mark, s.staff)
	noErr(t, err)
	_, err = stub.ReadParcelLabel(ctx, s.branchID, nobody.ID, app.ParcelScope{}, nil, s.staff)
	wantCode(t, err, "PARCEL_OWNED")
}
