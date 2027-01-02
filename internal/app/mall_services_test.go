package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The marketplace's "全部" shows the nearest few of 到店服务 and says how many
// there are, and its search finds them (docs/BOOKING_DESIGN.md §13).

// servicesAt lists n massage shops to the north of a spot nobody else is
// near, 100 m apart, nearest first.
func servicesAt(t *testing.T, at app.LatLng, n int) []*massageShop {
	t.Helper()
	out := make([]*massageShop, n)
	for i := range out {
		out[i] = newMassageShop(t)
		_, err := testApp.DB.Exec(context.Background(), `UPDATE branches SET business_type='massage', country_code='PH', lat=$2, lng=$3,
			mall_listed=true, mall_hidden=false, opened_at=now() WHERE id=$1`, out[i].branchID, at[0]+float64(100*(i+1))/111320.0, at[1])
		noErr(t, err)
	}
	return out
}

func TestMallServicesFirstFewAndTotal(t *testing.T) {
	need(t)
	ctx, at := context.Background(), app.LatLng{-31.5, 88.25}
	shops := servicesAt(t, at, 4)
	all, err := testApp.MallServices(ctx, app.MallServiceQuery{At: &at, Lang: "zh"})
	noErr(t, err)
	if len(all.Stores) != 4 || all.Total != 4 {
		t.Fatalf("the whole list: %d of %d", len(all.Stores), all.Total)
	}
	few, err := testApp.MallServices(ctx, app.MallServiceQuery{At: &at, Lang: "zh", Limit: 3})
	noErr(t, err)
	if len(few.Stores) != 3 || few.Total != 4 {
		t.Fatalf("the first three: %d of %d", len(few.Stores), few.Total)
	}
	for i, c := range few.Stores {
		if c.Slug != shops[i].slug || c.NextFree == "" {
			t.Errorf("card %d: %+v, want %s", i, c, shops[i].slug)
		}
	}
	// a store that only comes to homes, where its country has that off, is
	// not counted either
	_, err = testApp.DB.Exec(ctx, `UPDATE branches SET service_modes='{home}' WHERE id=$1`, shops[3].branchID)
	noErr(t, err)
	few, err = testApp.MallServices(ctx, app.MallServiceQuery{At: &at, Lang: "zh", Limit: 3})
	noErr(t, err)
	if len(few.Stores) != 3 || few.Total != 3 {
		t.Fatalf("massage at home the platform has not checked: %d of %d", len(few.Stores), few.Total)
	}
	_, err = testApp.MallServices(ctx, app.MallServiceQuery{At: &at, Limit: -1})
	wantCode(t, err, "VALIDATION")
}

func TestMallServicesSearch(t *testing.T) {
	need(t)
	ctx, at := context.Background(), app.LatLng{-32.5, 89.25}
	shops := servicesAt(t, at, 3)
	byName, bySvc, byTr := shops[0], shops[1], shops[2]
	_, err := testApp.DB.Exec(ctx, `UPDATE branches SET name='云水_阁', name_en='Cloud House' WHERE id=$1`, byName.branchID)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `UPDATE menu_items SET name='泰式古法拉伸' WHERE id=$1`, bySvc.foot)
	noErr(t, err)
	// one nobody can book by themselves: not found by it
	_, err = testApp.DB.Exec(ctx, `UPDATE menu_items SET name='泰式古法加钟' WHERE id=$1`, byName.more)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `INSERT INTO content_translations (entity, entity_id, field, lang, branch_id, text, status, source_hash)
		SELECT 'item', id, 'name', 'th', branch_id, 'นวดเท้าโบราณ', 'human', md5(name) FROM menu_items WHERE id=$1
		ON CONFLICT (entity, entity_id, field, lang) DO UPDATE SET text=EXCLUDED.text`, byTr.foot)
	noErr(t, err)
	_, err = testApp.DB.Exec(ctx, `INSERT INTO content_translations (entity, entity_id, field, lang, branch_id, text, status, source_hash)
		SELECT 'branch', id, 'name', 'ja', id, '雲水の館', 'human', md5(name) FROM branches WHERE id=$1
		ON CONFLICT (entity, entity_id, field, lang) DO UPDATE SET text=EXCLUDED.text`, byName.branchID)
	noErr(t, err)
	for q, want := range map[string]*massageShop{
		"云水":           byName, // the store's name
		"cloud house":  byName, // in English, any case
		"雲水の館":         byName, // as translated
		"泰式古法":         bySvc,  // a service guests book themselves
		"นวดเท้าโบราณ": byTr,   // a service's translated name
		"水_阁":          byName, // _ is itself, not any letter
	} {
		l, err := testApp.MallServices(ctx, app.MallServiceQuery{At: &at, Lang: "zh", Q: q})
		noErr(t, err)
		if len(l.Stores) != 1 || l.Total != 1 || l.Stores[0].Slug != want.slug {
			t.Errorf("%q: %d stores %+v, want %s", q, l.Total, l.Stores, want.slug)
		}
	}
	for _, q := range []string{"云_阁", "%", "没有这个东西"} {
		l, err := testApp.MallServices(ctx, app.MallServiceQuery{At: &at, Lang: "zh", Q: q})
		noErr(t, err)
		if len(l.Stores) != 0 || l.Total != 0 {
			t.Errorf("%q found %+v", q, l.Stores)
		}
	}
	// all three sell 全身推拿: nearest first, the first two of three
	l, err := testApp.MallServices(ctx, app.MallServiceQuery{At: &at, Lang: "zh", Q: "推拿", Limit: 2})
	noErr(t, err)
	if len(l.Stores) != 2 || l.Total != 3 || l.Stores[0].Slug != byName.slug {
		t.Fatalf("推拿: %d of %d", len(l.Stores), l.Total)
	}
}
