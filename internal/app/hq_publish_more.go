package app

// Hand-downs set for a time ahead (定时下发) and going back to the version
// before (退回上一版): docs/CHAIN_DESIGN.md §7.5, Q10, second batch, second
// half. Every hand-down keeps the version of each good it gave the stores
// (hq_publish_items). A scheduled one keeps the version of the moment it was
// set and hands that down when it is due, worked out against the stores as
// they are then, so a store's price follows LS1 (docs/PRICING_CHECK.md
// §2.2h) at every moment and one not yet due changes nothing. Going back
// writes the version of the hand-down before into the head office's good
// and hands it down again. Orders keep their snapshots either way (LS7).

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
)

// hqItemsWhere reads head office goods with the prices written for them in
// price plans: the live ones, or (named) the ones named in ids, stopped too.
func hqItemsWhere(ctx context.Context, q Querier, merchantID int64, named bool, ids []int64) ([]HQItem, error) {
	items := []HQItem{}
	where, args := "NOT i.archived", []any{merchantID}
	if named {
		where, args = "i.id = ANY($2)", append(args, ids)
	}
	if err := rowsEach(ctx, q, `SELECT i.id, i.category_id, i.code, i.name, i.name_en, i.description, i.image_url, i.photos, i.details,
			i.needs_prep, i.dine_in_available, i.delivery_available, i.pickup_available, i.groups, i.currency, i.price, i.no_plan,
			i.price_rule, i.range_bp, i.must_sell, i.scope_all, i.sort, i.changed_at, i.published_at, i.template_ids, i.option_prices, i.stock,
			COALESCE((SELECT array_agg(s.group_id ORDER BY s.group_id) FROM hq_item_scopes s WHERE s.hq_item_id = i.id AND s.group_id IS NOT NULL), '{}'),
			COALESCE((SELECT array_agg(s.branch_id ORDER BY s.branch_id) FROM hq_item_scopes s WHERE s.hq_item_id = i.id AND s.branch_id IS NOT NULL), '{}')
		FROM hq_items i WHERE i.merchant_id=$1 AND `+where+` ORDER BY i.sort, i.id`, args, func(r pgx.Rows) error {
		var it HQItem
		var groups, ovs, stock []byte
		if err := r.Scan(&it.ID, &it.CategoryID, &it.Code, &it.Name, &it.NameEn, &it.Description, &it.ImageURL, &it.Photos, &it.Details,
			&it.NeedsPrep, &it.DineInAvailable, &it.DeliveryAvailable, &it.PickupAvailable, &groups, &it.Currency, &it.Price, &it.NoPlan,
			&it.PriceRule, &it.RangeBP, &it.MustSell, &it.Scope.All, &it.Sort, &it.ChangedAt, &it.PublishedAt, &it.Templates, &ovs, &stock,
			&it.Scope.Groups, &it.Scope.Stores); err != nil {
			return err
		}
		if err := json.Unmarshal(groups, &it.Groups); err != nil {
			return err
		}
		if err := json.Unmarshal(ovs, &it.OptionPrices); err != nil {
			return err
		}
		if err := json.Unmarshal(stock, &it.Stock); err != nil {
			return err
		}
		if it.Groups == nil {
			it.Groups = []OptionGroupInput{}
		}
		if it.Photos == nil {
			it.Photos = []string{}
		}
		it.PlanPrices = map[int64]int64{}
		items = append(items, it)
		return nil
	}); err != nil {
		return nil, err
	}
	// what is left of the templates the goods use (one taken out is gone)
	tpls, err := loadHQTemplates(ctx, q, merchantID)
	if err != nil {
		return nil, err
	}
	live := hqTemplateMap(tpls)
	at := map[int64]*HQItem{}
	for i := range items {
		at[items[i].ID] = &items[i]
		liveOptions(live, &items[i].HQItemInput)
	}
	err = rowsEach(ctx, q, `SELECT pi.hq_item_id, pi.plan_id, pi.price FROM price_plan_items pi
		JOIN price_plans p ON p.id = pi.plan_id WHERE p.merchant_id=$1`, []any{merchantID}, func(r pgx.Rows) error {
		var item, plan, price int64
		if err := r.Scan(&item, &plan, &price); err != nil {
			return err
		}
		if it := at[item]; it != nil {
			it.PlanPrices[plan] = price
		}
		return nil
	})
	return items, err
}

// ---- versions ----

// hqVersion is a good as one hand-down gave it to the stores (or will, when
// it is scheduled): what the head office wrote, the prices written for it in
// price plans, and whether it was stopped.
type hqVersion struct {
	HQItemInput
	Currency string `json:"currency"`
	Archived bool   `json:"archived"`
}

func versionOf(it *HQItem, archived bool) hqVersion {
	in := it.HQItemInput
	pp := map[int64]int64{}
	for k, v := range it.PlanPrices {
		pp[k] = v
	}
	in.PlanPrices = &pp
	return hqVersion{HQItemInput: in, Currency: it.Currency, Archived: archived}
}

// versionsOf is the version of every good a hand-down plan hands down.
func versionsOf(ctx context.Context, q Querier, b *hqBook, p *HQPublishPlan) (map[int64]hqVersion, error) {
	out := map[int64]hqVersion{}
	var stopped []int64
	for _, ln := range p.Lines {
		if ln.Action == "currency" {
			continue
		}
		if _, ok := out[ln.ItemID]; ok || slices.Contains(stopped, ln.ItemID) {
			continue
		}
		if it := b.item(ln.ItemID); it != nil {
			out[ln.ItemID] = versionOf(it, false)
		} else {
			stopped = append(stopped, ln.ItemID)
		}
	}
	if len(stopped) > 0 {
		items, err := hqItemsWhere(ctx, q, b.merchantID, true, stopped)
		if err != nil {
			return nil, err
		}
		for i := range items {
			out[items[i].ID] = versionOf(&items[i], true)
		}
	}
	return out, nil
}

func saveVersions(ctx context.Context, tx pgx.Tx, publishID int64, vs map[int64]hqVersion) error {
	for id, v := range vs {
		if _, err := tx.Exec(ctx, `INSERT INTO hq_publish_items (publish_id, hq_item_id, spec) VALUES ($1,$2,$3)`,
			publishID, id, jsonOf(v)); err != nil {
			return err
		}
	}
	return nil
}

func loadVersions(ctx context.Context, q Querier, publishID int64) (map[int64]hqVersion, error) {
	out := map[int64]hqVersion{}
	err := rowsEach(ctx, q, `SELECT hq_item_id, spec FROM hq_publish_items WHERE publish_id=$1`, []any{publishID}, func(r pgx.Rows) error {
		var id int64
		var raw []byte
		if err := r.Scan(&id, &raw); err != nil {
			return err
		}
		var v hqVersion
		if err := json.Unmarshal(raw, &v); err != nil {
			return err
		}
		out[id] = v
		return nil
	})
	return out, err
}

// useVersions makes the book hand these versions down instead of the goods
// as they are now. A stopped version takes the stores' copies off sale
// (gone); a good stopped since the versions were kept is left out (left).
// ids are the goods to plan.
func (b *hqBook) useVersions(vs map[int64]hqVersion) (ids, gone []int64, left []HQBackItem) {
	keys := make([]int64, 0, len(vs))
	for id := range vs {
		keys = append(keys, id)
	}
	slices.Sort(keys)
	for _, id := range keys {
		v := vs[id]
		if v.Archived {
			b.items = slices.DeleteFunc(b.items, func(it HQItem) bool { return it.ID == id })
			gone = append(gone, id)
			continue
		}
		if !b.useVersion(id, v) {
			left = append(left, HQBackItem{ItemID: id, Name: v.Name, Why: "stopped"})
			continue
		}
		ids = append(ids, id)
	}
	return ids, gone, left
}

// useVersion makes the book's good id what version v says; false when the
// book has no such good.
func (b *hqBook) useVersion(id int64, v hqVersion) bool {
	it := b.item(id)
	if it == nil {
		return false
	}
	cat, scope := it.CategoryID, it.Scope
	pp := map[int64]int64{}
	if v.PlanPrices != nil {
		pp = *v.PlanPrices
	}
	it.HQItemInput = v.HQItemInput
	if b.category(it.CategoryID) == nil {
		it.CategoryID = cat // its category of then is gone: the one it has now
	}
	// and its store groups and stores of then that are gone are left out,
	// as when a version is written back (keepWhatIsLeft): with a group
	// deleted since, a good that went down with another's hand-down was
	// for no store any more and was taken off sale at every store that
	// sold it (review 21f1e0c B09…B12a-15)
	it.Scope.Groups = slices.DeleteFunc(slices.Clone(it.Scope.Groups), func(g int64) bool {
		return !slices.ContainsFunc(b.groups, func(x StoreGroupRef) bool { return x.ID == g })
	})
	it.Scope.Stores = slices.DeleteFunc(slices.Clone(it.Scope.Stores), func(s int64) bool {
		return !slices.ContainsFunc(b.stores, func(x HQItemsStore) bool { return x.ID == s })
	})
	if !it.Scope.All && len(it.Scope.Groups) == 0 && len(it.Scope.Stores) == 0 &&
		(len(v.Scope.Groups) > 0 || len(v.Scope.Stores) > 0) {
		it.Scope = scope // the stores it was for are all gone: those it is for now
	}
	if it.Groups == nil {
		it.Groups = []OptionGroupInput{}
	}
	liveOptions(b.tpls, &it.HQItemInput)
	it.PlanPrices, it.Currency = pp, v.Currency
	return true
}

// lastVersions are the versions the last hand-down done gave the stores of
// each of these goods (of every good of the merchant when ids is nil). A
// store just opened getting the goods is no such hand-down.
func lastVersions(ctx context.Context, q Querier, merchantID int64, ids []int64) (map[int64]hqVersion, error) {
	out := map[int64]hqVersion{}
	err := rowsEach(ctx, q, `SELECT DISTINCT ON (pi.hq_item_id) pi.hq_item_id, pi.spec
		FROM hq_publish_items pi JOIN hq_publishes p ON p.id = pi.publish_id
		WHERE p.merchant_id=$1 AND p.status='done' AND p.for_branch IS NULL AND ($2::bigint[] IS NULL OR pi.hq_item_id = ANY($2))
		ORDER BY pi.hq_item_id, p.done_at DESC, p.id DESC`, []any{merchantID, ids}, func(r pgx.Rows) error {
		var id int64
		var raw []byte
		if err := r.Scan(&id, &raw); err != nil {
			return err
		}
		var v hqVersion
		if err := json.Unmarshal(raw, &v); err != nil {
			return err
		}
		out[id] = v
		return nil
	})
	return out, err
}

// asHandedDown makes these goods of the book (every good when ids is nil)
// what the last hand-down gave the stores: what the head office has written
// since is a draft and stays at the head office. A good never handed down,
// or stopped by its last hand-down, leaves the book.
func (b *hqBook) asHandedDown(ctx context.Context, q Querier, ids []int64) error {
	last, err := lastVersions(ctx, q, b.merchantID, ids)
	if err != nil {
		return err
	}
	if ids == nil {
		for i := range b.items {
			ids = append(ids, b.items[i].ID)
		}
	}
	for _, id := range ids {
		if v, ok := last[id]; ok && !v.Archived && b.useVersion(id, v) {
			continue
		}
		b.items = slices.DeleteFunc(b.items, func(it HQItem) bool { return it.ID == id })
	}
	return nil
}

// offLines takes the stores' copies of good id off sale.
func (b *hqBook) offLines(id int64, name string, reach func(int64) bool) []HQPublishLine {
	out := []HQPublishLine{}
	for _, st := range b.stores {
		cp := b.copies[[2]int64{id, st.ID}]
		if cp == nil || cp.Archived || !reach(st.ID) {
			continue
		}
		out = append(out, HQPublishLine{BranchID: st.ID, Store: st.Name, ItemID: id, Item: name, Action: "off",
			MenuItemID: cp.ItemID, Changes: []HQChange{}})
	}
	return out
}

// versionsPlan is what handing these versions down to the stores in reach
// does now. Bringing a store's copy of a template in step takes the other
// goods using it along (widen): those go down as their last hand-down gave
// them, not as the head office has them now, so nobody's draft reaches a
// store with a hand-down set for another good (review 5b80f72 B09-1). They
// keep their versions and their time handed down.
func (b *hqBook) versionsPlan(ctx context.Context, q Querier, vs map[int64]hqVersion, overrides []HQOverride, reach func(int64) bool) (*HQPublishPlan, []HQBackItem, error) {
	ids, gone, left := b.useVersions(vs)
	p := &HQPublishPlan{Lines: []HQPublishLine{}}
	if len(ids) > 0 { // none would be every good
		// a good as it was handed down may use other templates than its draft, so
		// the goods brought along are worked out again until none is new
		seen := map[int64]bool{}
		for {
			var more []int64
			for _, id := range b.widen(ids, reach) {
				if !slices.Contains(ids, id) && !seen[id] {
					seen[id] = true
					more = append(more, id)
				}
			}
			if len(more) == 0 {
				break
			}
			if err := b.asHandedDown(ctx, q, more); err != nil {
				return nil, nil, err
			}
		}
		p = b.plan(HQPublishInput{ItemIDs: ids, Overrides: overrides}, reach)
	}
	for _, id := range gone {
		p.Lines = append(p.Lines, b.offLines(id, vs[id].Name, reach)...)
	}
	recount(p)
	return p, left, nil
}

// recount counts a plan's goods and stores again and puts its lines in order.
func recount(p *HQPublishPlan) {
	items, stores := map[int64]bool{}, map[int64]bool{}
	for _, ln := range p.Lines {
		if ln.Action != "currency" {
			items[ln.ItemID], stores[ln.BranchID] = true, true
		}
	}
	p.Items, p.Stores = len(items), len(stores)
	sort.SliceStable(p.Lines, func(i, j int) bool {
		if p.Lines[i].BranchID != p.Lines[j].BranchID {
			return p.Lines[i].BranchID < p.Lines[j].BranchID
		}
		return p.Lines[i].ItemID < p.Lines[j].ItemID
	})
}

func changedLines(p *HQPublishPlan) int {
	n := 0
	for _, ln := range p.Lines {
		if ln.Action != "currency" {
			n++
		}
	}
	return n
}

// applyHQPlan writes every line of a plan into the stores' goods.
func applyHQPlan(ctx context.Context, tx pgx.Tx, b *hqBook, p *HQPublishPlan, publishID int64) error {
	// 上下架记录: a hand-down, by whoever handed it down (or set it)
	if _, err := tx.Exec(ctx, `SELECT set_config('waimai.sale_by', COALESCE((SELECT by_user::text FROM hq_publishes WHERE id=$1), ''), true),
		set_config('waimai.sale_via', 'hq_publish', true)`, publishID); err != nil {
		return err
	}
	touched := map[int64]bool{}
	cats := map[[2]int64]int64{}
	for i := range p.Lines {
		ln := &p.Lines[i]
		if ln.Action == "currency" {
			continue
		}
		if err := applyHQLine(ctx, tx, b, ln, cats, publishID); err != nil {
			return err
		}
		touched[ln.BranchID] = true
	}
	stores := []int64{}
	for id := range touched {
		if err := branchChanged(ctx, tx, id); err != nil {
			return err
		}
		// what came down is translated as a store's own change is (review
		// 5b80f72 B09-3: a store selling only HQ goods was never translated)
		if err := queueTranslateTx(ctx, tx, id); err != nil {
			return err
		}
		stores = append(stores, id)
	}
	if err := dropUnusedCopies(ctx, tx, stores); err != nil {
		return err
	}
	if err := dropRemovedChoices(ctx, tx, b.merchantID); err != nil {
		return err
	}
	// the brand menus the head office hands down follow the stores' copies (LS13)
	if err := syncOutletMenus(ctx, tx, stores); err != nil {
		return err
	}
	// and the brand prices the stores wrote themselves stay only where the
	// head office still allows them
	if err := dropBrandPrices(ctx, tx, stores); err != nil {
		return err
	}
	// and so do its item promotions (hq_promos.go)
	return syncHQPromos(ctx, tx, b.merchantID)
}

// handedDown marks the goods as handed down now.
func handedDown(ctx context.Context, tx pgx.Tx, merchantID int64, vs map[int64]hqVersion) error {
	ids := make([]int64, 0, len(vs))
	for id := range vs {
		ids = append(ids, id)
	}
	if _, err := tx.Exec(ctx, `UPDATE hq_items SET published_at=now() WHERE merchant_id=$1 AND id = ANY($2)`, merchantID, ids); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE merchants SET items_published_at=now() WHERE id=$1`, merchantID)
	return err
}

// ---- handing down, now or at a time ----

// HQPublished is what a hand-down did, or will do when it is scheduled.
type HQPublished struct {
	ID     int64      `json:"id"`
	Status string     `json:"status"`
	RunAt  *time.Time `json:"run_at,omitempty"`
	Items  int        `json:"items"`
	Stores int        `json:"stores"`
	Lines  int        `json:"lines"`
}

// HQPublish hands the picked goods down to the stores: now, each store's
// copy written (or taken over, or taken off sale) and the hand-down kept with
// every line; or, with At, at that time (定时下发), as the goods are now.
// Past orders keep their snapshots (LS7).
func (a *App) HQPublish(ctx context.Context, s *HQScope, by *User, key string, in HQPublishInput) (*HQPublished, error) {
	if !s.Can(PermHQItems) {
		return nil, errHQForbidden
	}
	if in.At != nil {
		at := in.At.UTC().Truncate(time.Minute)
		if !at.After(time.Now().Add(time.Minute)) {
			return nil, ErrValidation("pick a time at least a minute from now")
		}
		if at.After(time.Now().AddDate(0, 0, 90)) {
			return nil, ErrValidation("at most 90 days ahead")
		}
		in.At = &at
	}
	if in.Overrides == nil {
		in.Overrides = []HQOverride{}
	}
	out := &HQPublished{}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		replayed, err := idemBegin(ctx, tx, fmt.Sprintf("hq_publish:%d", s.MerchantID), key, hashJSON(in), out)
		if err != nil || replayed {
			return err
		}
		b, err := loadHQBook(ctx, tx, s.MerchantID)
		if err != nil {
			return err
		}
		p, err := a.hqPlanWith(ctx, tx, b, s, in)
		if err != nil {
			return err
		}
		n := changedLines(p)
		if n == 0 {
			return Err(http.StatusConflict, "NOTHING_TO_PUBLISH", "the stores already have every change")
		}
		vs, err := versionsOf(ctx, tx, b, p)
		if err != nil {
			return err
		}
		out.Status, out.RunAt = "done", in.At
		if in.At != nil {
			out.Status = "scheduled"
		}
		if err := tx.QueryRow(ctx, `INSERT INTO hq_publishes (merchant_id, by_user, items, stores, lines, status, run_at, done_at, overrides)
			VALUES ($1,$2,$3,$4,$5,$6,$7, CASE WHEN $6 = 'done' THEN now() END, $8) RETURNING id`,
			s.MerchantID, by.ID, p.Items, p.Stores, n, out.Status, in.At, jsonOf(in.Overrides)).Scan(&out.ID); err != nil {
			return err
		}
		if err := saveVersions(ctx, tx, out.ID, vs); err != nil {
			return err
		}
		action := "items.schedule"
		if in.At == nil {
			action = "items.publish"
			if err := applyHQPlan(ctx, tx, b, p, out.ID); err != nil {
				return err
			}
			if err := handedDown(ctx, tx, s.MerchantID, vs); err != nil {
				return err
			}
		}
		out.Items, out.Stores, out.Lines = p.Items, p.Stores, n
		if err := hqLog(ctx, tx, s.MerchantID, by.ID, action, out); err != nil {
			return err
		}
		return idemSave(ctx, tx, fmt.Sprintf("hq_publish:%d", s.MerchantID), key, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// RunHQSchedules hands down the scheduled hand-downs that are due (the
// worker's hq_publish task). One that cannot be handed down is tried again 5
// minutes later; after the third try it is marked failed with why, whoever
// set it is told, and the head office sees it in its records.
func (a *App) RunHQSchedules(ctx context.Context) (int, error) {
	type due struct{ id, merchant int64 }
	var list []due
	if err := rowsEach(ctx, a.DB, `SELECT id, merchant_id FROM hq_publishes WHERE status='scheduled' AND run_at <= now()
		ORDER BY run_at, id LIMIT 20`, nil, func(r pgx.Rows) error {
		var d due
		if err := r.Scan(&d.id, &d.merchant); err != nil {
			return err
		}
		list = append(list, d)
		return nil
	}); err != nil {
		return 0, err
	}
	n := 0
	for _, d := range list {
		if err := a.runHQSchedule(ctx, d.id, d.merchant); err != nil {
			if ctx.Err() != nil {
				return n, ctx.Err()
			}
			if err := a.hqScheduleFailed(ctx, d.id, err); err != nil {
				return n, err
			}
			continue
		}
		n++
	}
	return n, nil
}

// hqScheduleTries is how many times a scheduled hand-down is tried.
const hqScheduleTries = 3

func (a *App) hqScheduleFailed(ctx context.Context, id int64, why error) error {
	note := clipNote(why.Error(), 500)
	return a.inTx(ctx, func(tx pgx.Tx) error {
		var tries int
		var by *int64
		err := tx.QueryRow(ctx, `UPDATE hq_publishes SET tries = tries + 1, note=$2,
				status = CASE WHEN tries + 1 >= $3 THEN 'failed' ELSE status END,
				done_at = CASE WHEN tries + 1 >= $3 THEN now() ELSE done_at END,
				run_at = CASE WHEN tries + 1 >= $3 THEN run_at ELSE now() + interval '5 minutes' END
			WHERE id=$1 AND status='scheduled' RETURNING tries, by_user`, id, note, hqScheduleTries).Scan(&tries, &by)
		if isNoRows(err) {
			return nil
		} else if err != nil {
			return err
		}
		if tries < hqScheduleTries || by == nil {
			return nil
		}
		msg := PushMessage{TitleKey: "sys.push.ls.publish_failed", Body: clipNote(note, 80), Tag: fmt.Sprintf("hq-publish-%d", id),
			URL: "/hq/publishes"}
		return enqueue(ctx, tx, "push", pushJob{UserID: *by, Message: msg})
	})
}

func (a *App) runHQSchedule(ctx context.Context, id, merchantID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, merchantID); err != nil {
			return err
		}
		var status string
		var raw []byte
		var by *int64
		if err := tx.QueryRow(ctx, `SELECT status, overrides, by_user FROM hq_publishes WHERE id=$1 FOR UPDATE`, id).
			Scan(&status, &raw, &by); err != nil {
			return err
		}
		if status != "scheduled" {
			return nil
		}
		var overrides []HQOverride
		if err := json.Unmarshal(raw, &overrides); err != nil {
			return err
		}
		vs, skipped, err := scheduledVersions(ctx, tx, id)
		if err != nil {
			return err
		}
		b, err := loadHQBook(ctx, tx, merchantID)
		if err != nil {
			return err
		}
		p, left, err := b.versionsPlan(ctx, tx, vs, overrides, func(int64) bool { return true })
		if err != nil {
			return err
		}
		skipped = append(skipped, left...)
		if err := applyHQPlan(ctx, tx, b, p, id); err != nil {
			return err
		}
		// it keeps the versions of only what it gave the stores
		for _, sk := range skipped {
			delete(vs, sk.ItemID)
			if _, err := tx.Exec(ctx, `DELETE FROM hq_publish_items WHERE publish_id=$1 AND hq_item_id=$2`, id, sk.ItemID); err != nil {
				return err
			}
		}
		n := changedLines(p)
		if _, err := tx.Exec(ctx, `UPDATE hq_publishes SET status='done', done_at=now(), items=$2, stores=$3, lines=$4, skipped=$5 WHERE id=$1`,
			id, p.Items, p.Stores, n, jsonOf(skipped)); err != nil {
			return err
		}
		if n > 0 {
			if err := handedDown(ctx, tx, merchantID, vs); err != nil {
				return err
			}
		}
		var actor int64
		if by != nil {
			actor = *by
		}
		return hqLog(ctx, tx, merchantID, actor, "items.schedule_run", map[string]any{"id": id, "lines": n, "skipped": skipped})
	})
}

// HQCancelPublish calls off a hand-down set for a time that has not come.
func (a *App) HQCancelPublish(ctx context.Context, s *HQScope, by *User, id int64) error {
	if !s.Can(PermHQItems) {
		return errHQForbidden
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		var status string
		err := tx.QueryRow(ctx, `SELECT status FROM hq_publishes WHERE id=$1 AND merchant_id=$2 FOR UPDATE`, id, s.MerchantID).Scan(&status)
		if isNoRows(err) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		if status != "scheduled" {
			return Err(http.StatusConflict, "NOT_SCHEDULED", "only a hand-down that has not happened yet can be called off")
		}
		if _, err := tx.Exec(ctx, `UPDATE hq_publishes SET status='cancelled', done_at=now() WHERE id=$1`, id); err != nil {
			return err
		}
		return hqLog(ctx, tx, s.MerchantID, by.ID, "items.schedule_cancel", map[string]any{"id": id})
	})
}

// scheduledPlan is what a scheduled hand-down would do now, for the stores
// in reach.
func scheduledPlan(ctx context.Context, q Querier, merchantID, id int64, reach func(int64) bool) (*HQPublishPlan, []HQBackItem, error) {
	var raw []byte
	if err := q.QueryRow(ctx, `SELECT overrides FROM hq_publishes WHERE id=$1`, id).Scan(&raw); err != nil {
		return nil, nil, err
	}
	var overrides []HQOverride
	if err := json.Unmarshal(raw, &overrides); err != nil {
		return nil, nil, err
	}
	vs, skipped, err := scheduledVersions(ctx, q, id)
	if err != nil {
		return nil, nil, err
	}
	b, err := loadHQBook(ctx, q, merchantID)
	if err != nil {
		return nil, nil, err
	}
	p, left, err := b.versionsPlan(ctx, q, vs, overrides, reach)
	if err != nil {
		return nil, nil, err
	}
	return p, append(skipped, left...), nil
}

// scheduledVersions are the versions a scheduled hand-down hands down: those
// it kept when it was set, less the goods a hand-down done since handed down
// again (newer: the later one stands). A store just opened getting the goods
// is no such hand-down.
func scheduledVersions(ctx context.Context, q Querier, id int64) (map[int64]hqVersion, []HQBackItem, error) {
	vs, err := loadVersions(ctx, q, id)
	if err != nil {
		return nil, nil, err
	}
	skipped := []HQBackItem{}
	err = rowsEach(ctx, q, `SELECT DISTINCT e.hq_item_id FROM hq_publishes x
		JOIN hq_publish_items mine ON mine.publish_id = x.id
		JOIN hq_publish_items e ON e.hq_item_id = mine.hq_item_id AND e.publish_id <> x.id
		JOIN hq_publishes later ON later.id = e.publish_id
		WHERE x.id = $1 AND later.status = 'done' AND later.for_branch IS NULL AND later.done_at > x.created_at
		ORDER BY 1`, []any{id}, func(r pgx.Rows) error {
		var item int64
		if err := r.Scan(&item); err != nil {
			return err
		}
		skipped = append(skipped, HQBackItem{ItemID: item, Name: vs[item].Name, Why: "newer"})
		delete(vs, item)
		return nil
	})
	return vs, skipped, err
}

// HQUpcoming is a change a scheduled hand-down makes to one of the store's
// goods (§7.8: “12-15 00:00 起：小炒黄牛肉 ₱380 → ₱400”).
type HQUpcoming struct {
	PublishID int64     `json:"publish_id"`
	RunAt     time.Time `json:"run_at"`
	ItemID    int64     `json:"item_id"` // the store's good; 0 for a new one
	Name      string    `json:"name"`
	Action    string    `json:"action"`
	From      *int64    `json:"from"`
	To        int64     `json:"to"`
}

// storeUpcoming lists what the scheduled hand-downs will change at a store.
func storeUpcoming(ctx context.Context, q Querier, branchID int64) ([]HQUpcoming, error) {
	out := []HQUpcoming{}
	type sched struct {
		id, merchant int64
		at           time.Time
	}
	var list []sched
	if err := rowsEach(ctx, q, `SELECT p.id, p.merchant_id, p.run_at FROM hq_publishes p JOIN branches b ON b.merchant_id = p.merchant_id
		WHERE b.id=$1 AND p.status='scheduled' ORDER BY p.run_at, p.id`, []any{branchID}, func(r pgx.Rows) error {
		var s sched
		if err := r.Scan(&s.id, &s.merchant, &s.at); err != nil {
			return err
		}
		list = append(list, s)
		return nil
	}); err != nil {
		return nil, err
	}
	for _, s := range list {
		p, _, err := scheduledPlan(ctx, q, s.merchant, s.id, func(id int64) bool { return id == branchID })
		if err != nil {
			return nil, err
		}
		for _, ln := range p.Lines {
			if ln.Action == "currency" {
				continue
			}
			out = append(out, HQUpcoming{PublishID: s.id, RunAt: s.at, ItemID: ln.MenuItemID, Name: ln.Item, Action: ln.Action,
				From: ln.OldPrice, To: ln.Price})
		}
	}
	return out, nil
}

// HQScheduledRef is a hand-down set for a time, as the goods page shows it.
type HQScheduledRef struct {
	ID    int64     `json:"id"`
	RunAt time.Time `json:"run_at"`
	// CreatedAt: a good changed after it is not covered by it.
	CreatedAt time.Time `json:"created_at"`
	ItemIDs   []int64   `json:"item_ids"`
}

func hqScheduled(ctx context.Context, q Querier, merchantID int64) ([]HQScheduledRef, error) {
	out := []HQScheduledRef{}
	err := rowsEach(ctx, q, `SELECT p.id, p.run_at, p.created_at, COALESCE((SELECT array_agg(pi.hq_item_id ORDER BY pi.hq_item_id)
			FROM hq_publish_items pi WHERE pi.publish_id = p.id), '{}')
		FROM hq_publishes p WHERE p.merchant_id=$1 AND p.status='scheduled' ORDER BY p.run_at, p.id`, []any{merchantID}, func(r pgx.Rows) error {
		var s HQScheduledRef
		if err := r.Scan(&s.ID, &s.RunAt, &s.CreatedAt, &s.ItemIDs); err != nil {
			return err
		}
		out = append(out, s)
		return nil
	})
	return out, err
}

// ---- going back to the version before (退回上一版) ----

// HQBackItem is a good going back, or one that cannot.
type HQBackItem struct {
	ItemID int64  `json:"item_id"`
	Name   string `json:"name"`
	// Price is the head office's price now and Back the one it goes back to.
	Price int64 `json:"price"`
	Back  int64 `json:"back"`
	// Why one cannot: new (this hand-down handed it down first), stopped
	// (it was stopped before).
	Why string `json:"why,omitempty"`
}

// HQRollbackPlan is the preview of going back to the version before a
// hand-down: the goods written back and what handing them down does.
type HQRollbackPlan struct {
	HQPublishPlan
	Back    []HQBackItem `json:"back"`
	Skipped []HQBackItem `json:"skipped"`
}

// rollbackTx writes back, for each good of hand-down id, the version the
// hand-down before it gave the stores, and works out handing those down.
func (a *App) rollbackTx(ctx context.Context, tx pgx.Tx, s *HQScope, byID, id int64, overrides []HQOverride) (*HQRollbackPlan, *hqBook, error) {
	var status string
	var forStore, handDown bool
	err := tx.QueryRow(ctx, `SELECT status, for_branch IS NOT NULL, kind = 'publish' FROM hq_publishes WHERE id=$1 AND merchant_id=$2`,
		id, s.MerchantID).Scan(&status, &forStore, &handDown)
	if isNoRows(err) {
		return nil, nil, ErrNotFound
	} else if err != nil {
		return nil, nil, err
	}
	// 在门店下架 / 上架 are put back with 在门店上架 / 下架, not gone back on
	if status != "done" || forStore || !handDown {
		return nil, nil, Err(http.StatusConflict, "NOT_DONE", "only a hand-down that happened can be gone back on")
	}
	mine, err := loadVersions(ctx, tx, id)
	if err != nil {
		return nil, nil, err
	}
	ids := make([]int64, 0, len(mine))
	for k := range mine {
		ids = append(ids, k)
	}
	slices.Sort(ids)
	now := map[int64]*HQItem{}
	cur, err := hqItemsWhere(ctx, tx, s.MerchantID, true, ids)
	if err != nil {
		return nil, nil, err
	}
	for i := range cur {
		now[cur[i].ID] = &cur[i]
	}
	out := &HQRollbackPlan{Back: []HQBackItem{}, Skipped: []HQBackItem{}}
	var back []int64
	for _, itemID := range ids {
		item := HQBackItem{ItemID: itemID, Name: mine[itemID].Name}
		if it := now[itemID]; it != nil {
			item.Name, item.Price = it.Name, it.Price
		}
		var raw []byte
		err := tx.QueryRow(ctx, `SELECT pi.spec FROM hq_publish_items pi JOIN hq_publishes p ON p.id = pi.publish_id
			JOIN hq_publishes me ON me.id = $2
			WHERE pi.hq_item_id=$1 AND p.status='done' AND p.for_branch IS NULL AND (p.done_at, p.id) < (me.done_at, me.id)
			ORDER BY p.done_at DESC, p.id DESC LIMIT 1`, itemID, id).Scan(&raw)
		if isNoRows(err) {
			item.Why = "new"
			out.Skipped = append(out.Skipped, item)
			continue
		} else if err != nil {
			return nil, nil, err
		}
		var v hqVersion
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, nil, err
		}
		if v.Archived {
			item.Why = "stopped"
			out.Skipped = append(out.Skipped, item)
			continue
		}
		in, err := keepWhatIsLeft(ctx, tx, s.MerchantID, v, now[itemID])
		if err != nil {
			return nil, nil, err
		}
		item.Back = in.Price
		if err := in.clean(); err != nil {
			return nil, nil, err
		}
		if _, err := saveHQItemTx(ctx, tx, s.MerchantID, byID, itemID, in, true); err != nil {
			return nil, nil, err // CODE_TAKEN: another good has its code now
		}
		out.Back = append(out.Back, item)
		back = append(back, itemID)
	}
	b, err := loadHQBook(ctx, tx, s.MerchantID)
	if err != nil {
		return nil, nil, err
	}
	out.HQPublishPlan = HQPublishPlan{Lines: []HQPublishLine{}}
	if len(back) > 0 {
		p, err := a.hqPlanWith(ctx, tx, b, s, HQPublishInput{ItemIDs: back, Overrides: overrides})
		if err != nil {
			return nil, nil, err
		}
		out.HQPublishPlan = *p
	}
	return out, b, nil
}

// keepWhatIsLeft is a version as it can be written back now: its category,
// store groups, stores and price plans only where they are still there.
func keepWhatIsLeft(ctx context.Context, tx pgx.Tx, merchantID int64, v hqVersion, now *HQItem) (HQItemInput, error) {
	in := v.HQItemInput
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM hq_categories WHERE id=$1 AND merchant_id=$2 AND NOT archived)`,
		in.CategoryID, merchantID).Scan(&ok); err != nil {
		return in, err
	}
	if !ok && now != nil {
		in.CategoryID = now.CategoryID
	}
	keep := func(sql string, ids []int64) ([]int64, error) {
		out := []int64{}
		err := rowsEach(ctx, tx, sql, []any{merchantID, ids}, func(r pgx.Rows) error {
			var id int64
			if err := r.Scan(&id); err != nil {
				return err
			}
			out = append(out, id)
			return nil
		})
		return out, err
	}
	var err error
	if in.Scope.Groups, err = keep(`SELECT id FROM store_groups WHERE merchant_id=$1 AND id = ANY($2) ORDER BY id`, in.Scope.Groups); err != nil {
		return in, err
	}
	if in.Scope.Stores, err = keep(`SELECT id FROM branches WHERE merchant_id=$1 AND deleted_at IS NULL AND id = ANY($2) ORDER BY id`,
		in.Scope.Stores); err != nil {
		return in, err
	}
	if !in.Scope.All && len(in.Scope.Groups) == 0 && len(in.Scope.Stores) == 0 && now != nil {
		in.Scope = now.Scope // the stores it was for are all gone
	}
	pp := map[int64]int64{}
	if in.PlanPrices != nil {
		plans := make([]int64, 0, len(*in.PlanPrices))
		for k := range *in.PlanPrices {
			plans = append(plans, k)
		}
		left, err := keep(`SELECT id FROM price_plans WHERE merchant_id=$1 AND id = ANY($2)`, plans)
		if err != nil {
			return in, err
		}
		for _, k := range left {
			pp[k] = (*in.PlanPrices)[k]
		}
	}
	in.PlanPrices = &pp
	tpls, err := loadHQTemplates(ctx, tx, merchantID)
	if err != nil {
		return in, err
	}
	liveOptions(hqTemplateMap(tpls), &in)
	return in, keepLiveStock(ctx, tx, merchantID, now, &in)
}

// HQRollbackPreview shows what going back to the version before hand-down id
// does, changing nothing.
func (a *App) HQRollbackPreview(ctx context.Context, s *HQScope, by *User, id int64, overrides []HQOverride) (*HQRollbackPlan, error) {
	if !s.Can(PermHQItems) {
		return nil, errHQForbidden
	}
	tx, err := a.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) // a preview: everything written is undone
	if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
		return nil, err
	}
	p, _, err := a.rollbackTx(ctx, tx, s, by.ID, id, overrides)
	return p, err
}

// HQRollback goes back to the version before hand-down id: each of its goods
// is written back as the hand-down before gave it to the stores and handed
// down again now (§7.5). A good this hand-down handed down first has no
// version before and stays as it is.
func (a *App) HQRollback(ctx context.Context, s *HQScope, by *User, key string, id int64, overrides []HQOverride) (*HQPublished, error) {
	if !s.Can(PermHQItems) {
		return nil, errHQForbidden
	}
	if overrides == nil {
		overrides = []HQOverride{}
	}
	out := &HQPublished{}
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		if err := lockHQ(ctx, tx, s.MerchantID); err != nil {
			return err
		}
		scope := fmt.Sprintf("hq_rollback:%d", s.MerchantID)
		replayed, err := idemBegin(ctx, tx, scope, key, hashJSON(map[string]any{"id": id, "overrides": overrides}), out)
		if err != nil || replayed {
			return err
		}
		rp, b, err := a.rollbackTx(ctx, tx, s, by.ID, id, overrides)
		if err != nil {
			return err
		}
		p := &rp.HQPublishPlan
		n := changedLines(p)
		if n == 0 {
			return Err(http.StatusConflict, "NOTHING_TO_PUBLISH", "the stores already have every change")
		}
		vs, err := versionsOf(ctx, tx, b, p)
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO hq_publishes (merchant_id, by_user, items, stores, lines, status, done_at, overrides, rollback_of)
			VALUES ($1,$2,$3,$4,$5,'done',now(),$6,$7) RETURNING id`,
			s.MerchantID, by.ID, p.Items, p.Stores, n, jsonOf(overrides), id).Scan(&out.ID); err != nil {
			return err
		}
		if err := saveVersions(ctx, tx, out.ID, vs); err != nil {
			return err
		}
		if err := applyHQPlan(ctx, tx, b, p, out.ID); err != nil {
			return err
		}
		if err := handedDown(ctx, tx, s.MerchantID, vs); err != nil {
			return err
		}
		out.Status, out.Items, out.Stores, out.Lines = "done", p.Items, p.Stores, n
		if err := hqLog(ctx, tx, s.MerchantID, by.ID, "items.rollback", map[string]any{"id": out.ID, "of": id, "lines": n}); err != nil {
			return err
		}
		return idemSave(ctx, tx, scope, key, out)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ---- the records (下发记录) ----

// HQPublishRecord is a hand-down as the records list it.
type HQPublishRecord struct {
	ID int64 `json:"id"`
	// Kind: publish (a hand-down), or store_off / store_on (在门店下架 / 在门店
	// 上架, at once, docs/BULK_OFFSALE_DESIGN.md §6.3).
	Kind      string     `json:"kind"`
	By        string     `json:"by"`
	CreatedAt time.Time  `json:"created_at"`
	Status    string     `json:"status"`
	RunAt     *time.Time `json:"run_at"`
	DoneAt    *time.Time `json:"done_at"`
	// RollbackOf: this one went back to the version before that one.
	RollbackOf *int64 `json:"rollback_of"`
	// ForStore: it gave the goods to this store as it opened (§6.3).
	ForStore string `json:"for_store"`
	// Note: why a scheduled one failed. Skipped: the goods a scheduled one
	// left out (stopped by then, or handed down again since).
	Note    string       `json:"note"`
	Skipped []HQBackItem `json:"skipped"`
	Names   []string     `json:"names"`
	Items   int          `json:"items"`
	Stores  int          `json:"stores"`
	Lines   int          `json:"lines"`
	// CanGoBack: it happened and a good of it has a version before.
	CanGoBack bool `json:"can_go_back"`
	// Detail: the lines, when one hand-down is read; Plan what a scheduled
	// one would do now.
	Detail []HQRecordLine `json:"detail,omitempty"`
	Plan   *HQPublishPlan `json:"plan,omitempty"`
}

// HQRecordLine is one line of a past hand-down.
type HQRecordLine struct {
	BranchID int64           `json:"branch_id"`
	Store    string          `json:"store"`
	ItemID   int64           `json:"item_id"`
	Item     string          `json:"item"`
	Action   string          `json:"action"`
	Before   json.RawMessage `json:"before"`
	After    json.RawMessage `json:"after"`
}

// HQPublishes lists the hand-downs, the scheduled ones first, then the
// newest (§7.5 下发记录); with id, that one and its lines.
func (a *App) HQPublishes(ctx context.Context, s *HQScope, id int64) ([]HQPublishRecord, error) {
	if !s.Can(PermHQItems) {
		return nil, errHQForbidden
	}
	out := []HQPublishRecord{}
	err := rowsEach(ctx, a.DB, `SELECT p.id, p.kind, COALESCE(u.display_name, ''), p.created_at, p.status, p.run_at, p.done_at, p.rollback_of,
			COALESCE(b.name, ''), p.note, p.skipped,
			COALESCE((SELECT array_agg(h.name ORDER BY h.sort, h.id) FROM hq_publish_items pi JOIN hq_items h ON h.id = pi.hq_item_id
				WHERE pi.publish_id = p.id),
				(SELECT array_agg(h.name ORDER BY h.sort, h.id) FROM hq_items h
					WHERE h.id IN (SELECT l.hq_item_id FROM hq_publish_lines l WHERE l.publish_id = p.id)), '{}'),
			p.items, p.stores, p.lines,
			p.status = 'done' AND p.for_branch IS NULL AND EXISTS (SELECT 1 FROM hq_publish_items pi WHERE pi.publish_id = p.id AND EXISTS (
				SELECT 1 FROM hq_publish_items e JOIN hq_publishes q ON q.id = e.publish_id
				WHERE e.hq_item_id = pi.hq_item_id AND q.status = 'done' AND q.for_branch IS NULL AND (q.done_at, q.id) < (p.done_at, p.id)))
		FROM hq_publishes p LEFT JOIN users u ON u.id = p.by_user LEFT JOIN branches b ON b.id = p.for_branch
		WHERE p.merchant_id=$1 AND ($2 = 0 OR p.id = $2)
		ORDER BY p.status = 'scheduled' DESC, CASE WHEN p.status = 'scheduled' THEN p.run_at END, p.id DESC LIMIT 100`,
		[]any{s.MerchantID, id}, func(r pgx.Rows) error {
			var p HQPublishRecord
			var skipped []byte
			if err := r.Scan(&p.ID, &p.Kind, &p.By, &p.CreatedAt, &p.Status, &p.RunAt, &p.DoneAt, &p.RollbackOf, &p.ForStore, &p.Note, &skipped,
				&p.Names, &p.Items, &p.Stores, &p.Lines, &p.CanGoBack); err != nil {
				return err
			}
			if err := json.Unmarshal(skipped, &p.Skipped); err != nil {
				return err
			}
			out = append(out, p)
			return nil
		})
	if err != nil || id == 0 {
		return out, err
	}
	if len(out) == 0 {
		return nil, ErrNotFound
	}
	rec := &out[0]
	reach := func(b int64) bool { return s.All || s.Has(b) }
	if rec.Status == "scheduled" {
		p, skipped, err := scheduledPlan(ctx, a.DB, s.MerchantID, id, reach)
		if err != nil { // the record still shows; why is its note
			rec.Note = clipNote(err.Error(), 500)
			return out, nil
		}
		rec.Plan, rec.Skipped = p, skipped // what it would leave out now
		return out, nil
	}
	rec.Detail = []HQRecordLine{}
	err = rowsEach(ctx, a.DB, `SELECT l.branch_id, b.name, l.hq_item_id, h.name, l.action, COALESCE(l.before, 'null'), COALESCE(l.after, 'null')
		FROM hq_publish_lines l JOIN branches b ON b.id = l.branch_id JOIN hq_items h ON h.id = l.hq_item_id
		WHERE l.publish_id=$1 ORDER BY l.branch_id, l.hq_item_id`, []any{id}, func(r pgx.Rows) error {
		var l HQRecordLine
		if err := r.Scan(&l.BranchID, &l.Store, &l.ItemID, &l.Item, &l.Action, &l.Before, &l.After); err != nil {
			return err
		}
		if reach(l.BranchID) {
			rec.Detail = append(rec.Detail, l)
		}
		return nil
	})
	return out, err
}

// hqToNewStore hands the head office's goods for a store down to it as soon
// as it is opened (§6.3): the goods for every store, or for its groups, as
// the last hand-down gave them to the other stores. What the head office has
// written since, a good never handed down included, is a draft and waits for
// the next hand-down like at every other store (review 5b80f72 B09-4).
func (a *App) hqToNewStore(ctx context.Context, tx pgx.Tx, merchantID, branchID, by int64) (int, error) {
	b, err := loadHQBook(ctx, tx, merchantID)
	if err != nil {
		return 0, err
	}
	if len(b.items) == 0 {
		return 0, nil
	}
	if err := b.asHandedDown(ctx, tx, nil); err != nil {
		return 0, err
	}
	if len(b.items) == 0 { // none would be every good
		return 0, nil
	}
	s := &HQScope{MerchantID: merchantID, Branches: []int64{branchID}}
	p := b.plan(HQPublishInput{}, s.Has)
	n := changedLines(p)
	if n == 0 {
		return 0, nil
	}
	vs, err := versionsOf(ctx, tx, b, p)
	if err != nil {
		return 0, err
	}
	var byUser *int64
	if by > 0 {
		byUser = &by
	}
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO hq_publishes (merchant_id, by_user, items, stores, lines, for_branch) VALUES ($1,$2,$3,1,$3,$4) RETURNING id`,
		merchantID, byUser, n, branchID).Scan(&id); err != nil {
		return 0, err
	}
	if err := saveVersions(ctx, tx, id, vs); err != nil {
		return 0, err
	}
	if err := saleMark(ctx, tx, by, "new_store"); err != nil {
		return 0, err
	}
	cats := map[[2]int64]int64{}
	for i := range p.Lines {
		if p.Lines[i].Action == "currency" {
			continue
		}
		if err := applyHQLine(ctx, tx, b, &p.Lines[i], cats, id); err != nil {
			return 0, err
		}
	}
	// the new store's goods from the head office are translated too (review 5b80f72 B09-3)
	if err := queueTranslateTx(ctx, tx, branchID); err != nil {
		return 0, err
	}
	return n, nil
}
