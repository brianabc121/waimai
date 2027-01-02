package app

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The opening guide (docs/MERCHANT_SIGNUP_DESIGN.md §7): the checklist a new
// store's owner works through before opening. Whether a step is done is read
// from the store's own data every time; branch_onboarding only keeps what the
// data cannot tell (steps confirmed or put off, the guide folded away, the
// reminders sent).

// GuideGoodsNeeded is how many items on sale make the "add items" step done.
const GuideGoodsNeeded = 5

// GuidePinnedDays is how long after opening the guide stays first in the
// side menu (§7.4).
const GuidePinnedDays = 30

// guideAckSteps are done by the owner saying so: saving the store's details
// or its payment methods confirms them; the other two have a button.
var guideAckSteps = []string{"profile", "payments", "translate", "kitchen", "rules"}

// guideSkippable are the steps that may be put off. Every step but the first
// and the last may: a required one is still asked for before opening. The
// parcel guide's, the daily checklists and the hiring guide's first job are
// steps too (review 5b80f72 B12b-15).
var guideSkippable = []string{"profile", "place", "goods", "tables", "images", "payments", "try",
	"theme", "staff", "rider", "app", "platforms", "promo", "post", "group", "translate", "kitchen",
	"rooms", "services", "people", "rules", "warehouse", "lines", "handover", "check", "checklist", "job"}

// GuideStep is one line of the guide.
type GuideStep struct {
	Key  string `json:"key"`
	Done bool   `json:"done"`
	// Skipped: the owner chose "later".
	Skipped bool `json:"skipped"`
	// Required: the store cannot open before it is done.
	Required bool `json:"required"`
	// Confirm: the owner says when it is done, nothing in the data tells.
	Confirm bool `json:"confirm"`
	// Count and Need: how far the step is (items on sale, of five).
	Count int `json:"count,omitempty"`
	Need  int `json:"need,omitempty"`
	// Waiting: a test order came in and waits to be accepted.
	Waiting bool `json:"waiting,omitempty"`
}

// GuideModes is how the store sells, which decides the steps.
type GuideModes struct {
	Delivery bool `json:"delivery"`
	Pickup   bool `json:"pickup"`
	DineIn   bool `json:"dine_in"`
	// Visit: guests book services (docs/BOOKING_DESIGN.md §4.1); Goods: it
	// sells goods too.
	Visit bool `json:"visit"`
	Goods bool `json:"goods"`
	// Parcel: it forwards parcels (集运, docs/PARCEL_DESIGN.md).
	Parcel bool `json:"parcel"`
}

// Onboarding is everything the guide page shows.
type Onboarding struct {
	Steps []GuideStep `json:"steps"`
	// More are the next things worth doing; they do not count.
	More  []GuideStep `json:"more"`
	Done  int         `json:"done"`
	Total int         `json:"total"`
	// Next is the first step left to do, "" when every one is.
	Next string `json:"next"`
	// Missing are the required steps not done yet; the store opens when there are none.
	Missing   []string   `json:"missing"`
	Preparing bool       `json:"preparing"`
	OpenedAt  *time.Time `json:"opened_at"`
	// Pinned: the guide is the first line of the side menu (§7.4). Listed:
	// it is under the settings instead.
	Pinned    bool       `json:"pinned"`
	Listed    bool       `json:"listed"`
	Dismissed bool       `json:"dismissed"`
	Modes     GuideModes `json:"modes"`
	Prep      *StorePrep `json:"prep"`
	// Seen are the pages whose tips this account has seen.
	Seen []string `json:"seen"`
	// HireOnly: the hiring guide of a merchant who only hires
	// (docs/OPEN_HIRING_DESIGN.md §4.3): where it is, a first job, its pictures
	HireOnly bool `json:"hire_only"`
	// HomesOnly: the guide of a real estate agent who only lists homes
	// (docs/HOMES_DESIGN.md FY55)
	HomesOnly bool `json:"homes_only"`
}

type onboardingRow struct {
	exists     bool
	acks       []string
	skipped    []string
	dismissed  *time.Time
	finishedAt *time.Time
}

func readOnboarding(ctx context.Context, q Querier, branchID int64) (onboardingRow, error) {
	r := onboardingRow{exists: true}
	err := q.QueryRow(ctx, `SELECT acks, skipped, dismissed_at, finished_at FROM branch_onboarding WHERE branch_id=$1`, branchID).
		Scan(&r.acks, &r.skipped, &r.dismissed, &r.finishedAt)
	if isNoRows(err) {
		return onboardingRow{}, nil
	}
	return r, err
}

// guideData is what the steps are worked out from, read in one query.
type guideData struct {
	hasZone, hasLogo, hasCover            bool
	goods, tables                         int
	accepted, waiting                     bool
	staff, rider, app, platforms, promoOn bool
	posted, grouped                       bool
	jobs                                  bool
	// a real estate agent (docs/HOMES_DESIGN.md FY55): it listed a home,
	// its brand has its license number
	houses, houseNo bool
	// the store has a daily checklist (docs/CHECKLIST_DESIGN.md §5.5)
	checklists bool
	// the store published a look of its page, its own choice of template
	// (docs/STORE_THEME_DESIGN.md): until then guests see the default one
	themed bool
	// a store that sells services: services on sale, people with hours,
	// rooms, a service order (the try) and one waiting to be confirmed
	services                             int
	people, rooms, booked, bookedWaiting bool
	// a parcel forwarder: a warehouse, a line, a way to hand over (a
	// pickup point or a delivery area), a shipment asked for (the try)
	warehouse, lines, handover, shipped bool
	// the platform's check of a forwarder (docs/PARCEL_DESIGN.md §6.1):
	// one is asked of it, it was checked, it is waiting to be
	checkAsked, checked, checkWaiting bool
}

func readGuideData(ctx context.Context, q Querier, branchID int64) (guideData, error) {
	var d guideData
	err := q.QueryRow(ctx, `SELECT
		EXISTS (SELECT 1 FROM delivery_zones z WHERE z.branch_id = b.id AND z.active AND z.polygon IS NOT NULL),
		b.logo_url <> '', b.cover_url <> '',
		(SELECT count(*) FROM menu_items i WHERE i.branch_id = b.id AND NOT i.archived AND i.published AND i.price > 0),
		(SELECT count(*) FROM dining_tables d WHERE d.branch_id = b.id AND d.active),
		EXISTS (SELECT 1 FROM orders o WHERE o.branch_id = b.id AND o.accepted_at IS NOT NULL),
		EXISTS (SELECT 1 FROM orders o WHERE o.branch_id = b.id AND o.acceptance_status = 'pending' AND NOT o.awaiting_payer),
		EXISTS (SELECT 1 FROM user_branch_roles r WHERE r.branch_id = b.id AND r.role <> 'owner'),
		EXISTS (SELECT 1 FROM staff_posts p WHERE p.branch_id = b.id AND p.kind = 'rider'),
		EXISTS (SELECT 1 FROM user_branch_roles r JOIN sessions s ON s.user_id = r.user_id
			WHERE r.branch_id = b.id AND r.role <> 'owner' AND s.kind = 'token')
			OR EXISTS (SELECT 1 FROM user_branch_roles r JOIN rider_devices v ON v.user_id = r.user_id
			WHERE r.branch_id = b.id AND r.role <> 'owner'),
		EXISTS (SELECT 1 FROM branch_platforms p WHERE p.branch_id = b.id AND p.enabled),
		EXISTS (SELECT 1 FROM promotions p WHERE p.branch_id = b.id AND p.status = 'active'
			AND (p.ends_at IS NULL OR p.ends_at > now())),
		EXISTS (SELECT 1 FROM posts p WHERE p.branch_id = b.id AND p.author = 'brand' AND p.status IN ('published', 'pending', 'folded') AND p.yp_id IS NULL),
		EXISTS (SELECT 1 FROM chat_groups g WHERE g.branch_id = b.id AND g.status = 'active' AND g.meetup_id IS NULL),
		EXISTS (SELECT 1 FROM hire_posts p WHERE p.branch_id = b.id AND p.status <> 'deleted'),
		(SELECT count(*) FROM menu_items i WHERE i.branch_id = b.id AND i.kind = 'service' AND NOT i.archived AND i.published),
		EXISTS (SELECT 1 FROM service_staff s JOIN rota_templates t ON t.branch_id = s.branch_id
			AND (t.staff_id = s.id OR t.user_id = s.user_id) WHERE s.branch_id = b.id AND s.active),
		EXISTS (SELECT 1 FROM resources r JOIN resource_kinds k ON k.id = r.kind_id WHERE r.branch_id = b.id AND r.active AND NOT k.archived),
		EXISTS (SELECT 1 FROM orders o WHERE o.branch_id = b.id AND o.kind = 'service'),
		EXISTS (SELECT 1 FROM orders o WHERE o.branch_id = b.id AND o.kind = 'service' AND o.service_status = 'pending'),
		EXISTS (SELECT 1 FROM parcel_warehouses w WHERE w.merchant_id = b.merchant_id AND w.active),
		EXISTS (SELECT 1 FROM parcel_lines l WHERE l.branch_id = b.id AND l.active),
		EXISTS (SELECT 1 FROM parcel_points p WHERE p.branch_id = b.id AND p.active)
			OR EXISTS (SELECT 1 FROM delivery_zones z WHERE z.branch_id = b.id AND z.active AND z.polygon IS NOT NULL),
		EXISTS (SELECT 1 FROM orders o WHERE o.branch_id = b.id AND o.kind = 'parcel'),
		EXISTS (SELECT 1 FROM licence_rules lr WHERE lr.industry = 'parcel' AND `+ruleForSQL+`),
		`+parcelCheckedSQL+`,
		EXISTS (SELECT 1 FROM licence_rules lr JOIN branch_licences bl ON bl.rule_id = lr.id AND bl.branch_id = b.id
			WHERE lr.industry = 'parcel' AND bl.status = 'pending' AND `+ruleForSQL+`),
		EXISTS (SELECT 1 FROM checklist_branches cb WHERE cb.branch_id = b.id),
		EXISTS (SELECT 1 FROM store_themes t WHERE t.branch_id = b.id AND t.published IS NOT NULL),
		EXISTS (SELECT 1 FROM house_listings h WHERE h.branch_id = b.id AND h.status <> 'deleted'),
		EXISTS (SELECT 1 FROM house_licenses l JOIN brands br ON br.id = l.brand_id WHERE br.branch_id = b.id AND br.status = 'active')
		FROM branches b
		WHERE b.id = $1`, branchID).
		Scan(&d.hasZone, &d.hasLogo, &d.hasCover, &d.goods, &d.tables, &d.accepted, &d.waiting,
			&d.staff, &d.rider, &d.app, &d.platforms, &d.promoOn, &d.posted, &d.grouped, &d.jobs,
			&d.services, &d.people, &d.rooms, &d.booked, &d.bookedWaiting,
			&d.warehouse, &d.lines, &d.handover, &d.shipped, &d.checkAsked, &d.checked, &d.checkWaiting, &d.checklists, &d.themed,
			&d.houses, &d.houseNo)
	if isNoRows(err) {
		return d, ErrNotFound
	}
	return d, err
}

func guideModes(b *Branch, d guideData) GuideModes {
	return GuideModes{Delivery: b.DeliveryEnabled, Pickup: b.PickupEnabled,
		DineIn: slices.Contains(b.ServiceModes, "dine_in") || d.tables > 0,
		Visit:  b.SellsServices(), Goods: b.SellsGoods(), Parcel: b.SellsParcel()}
}

// guideSteps works out the steps of one store (§7.2, §7.3). A merchant who
// only hires has the hiring guide (docs/OPEN_HIRING_DESIGN.md §4.3): where
// it is (asked when signing up), a first job, a logo and a picture of its
// door (when it likes); nothing more.
func guideSteps(b *Branch, d guideData, r onboardingRow) (steps, more []GuideStep, modes GuideModes) {
	if b.HireOnly() {
		step := func(key string, done bool) GuideStep {
			return GuideStep{Key: key, Done: done, Skipped: !done && slices.Contains(r.skipped, key)}
		}
		steps = []GuideStep{step("account", true), step("place", b.Lat != nil), step("job", d.jobs), step("images", d.hasLogo && d.hasCover)}
		return steps, []GuideStep{}, GuideModes{}
	}
	if b.HomesOnly() {
		// a real estate agent (docs/HOMES_DESIGN.md FY55): its license
		// number, a first home, its colleagues, a logo and a picture
		step := func(key string, done bool) GuideStep {
			return GuideStep{Key: key, Done: done, Skipped: !done && slices.Contains(r.skipped, key)}
		}
		steps = []GuideStep{step("account", true), step("place", b.Lat != nil), step("house_no", d.houseNo), step("house", d.houses),
			step("staff", d.staff), step("images", d.hasLogo && d.hasCover)}
		return steps, []GuideStep{}, GuideModes{}
	}
	modes = guideModes(b, d)
	dineInOnly := !modes.Delivery && !modes.Pickup
	acked := func(k string) bool { return slices.Contains(r.acks, k) }
	step := func(key string, done, required bool) GuideStep {
		return GuideStep{Key: key, Done: done, Required: required, Confirm: slices.Contains(guideAckSteps, key),
			Skipped: !done && slices.Contains(r.skipped, key)}
	}
	if modes.Visit && !modes.Goods {
		return serviceGuide(b, d, step, acked), serviceGuideMore(d, step, acked), modes
	}
	if modes.Parcel && !modes.Goods {
		return parcelGuide(b, d, step), serviceGuideMore(d, step, acked), modes
	}
	steps = append(steps, step("account", true, false))
	steps = append(steps, step("profile", strings.TrimSpace(b.Phone) != "" && acked("profile"), true))
	steps = append(steps, step("place", b.Lat != nil && (!modes.Delivery || d.hasZone), true))
	goods := step("goods", d.goods >= GuideGoodsNeeded, true)
	goods.Count, goods.Need = min(d.goods, GuideGoodsNeeded), GuideGoodsNeeded
	steps = append(steps, goods)
	if dineInOnly {
		steps = append(steps, step("tables", d.tables > 0, true))
	}
	steps = append(steps, step("images", d.hasLogo && d.hasCover, true))
	steps = append(steps, step("payments", acked("payments"), true))
	try := step("try", d.accepted, false)
	try.Waiting = !d.accepted && d.waiting
	steps = append(steps, try)
	steps = append(steps, step("open", b.OpenedAt != nil, false))

	if modes.DineIn && !dineInOnly {
		more = append(more, step("tables", d.tables > 0, false))
	}
	// the look of the store's page: a template of its own choice, published
	// (docs/STORE_THEME_DESIGN.md); a store that never chose shows the default
	more = append(more, step("theme", d.themed, false))
	more = append(more, step("staff", d.staff, false))
	if modes.Delivery {
		more = append(more, step("rider", d.rider, false))
	}
	if d.staff || d.rider {
		more = append(more, step("app", d.app, false))
	}
	more = append(more, step("platforms", d.platforms, false))
	more = append(more, step("promo", d.promoOn, false))
	// optional: it does not stand in the way of opening (docs/FEED_PLAZA_DESIGN.md §5.1)
	more = append(more, step("post", d.posted, false))
	// optional too: a fan group of the store's customers (docs/CUSTOMER_GROUP_DESIGN.md §16)
	more = append(more, step("group", d.grouped, false))
	more = append(more, step("translate", acked("translate"), false))
	more = append(more, step("kitchen", acked("kitchen"), false))
	// the opening and closing checklists, from a template (docs/CHECKLIST_DESIGN.md §5.5)
	more = append(more, step("checklist", d.checklists, false))
	if modes.Visit {
		// a store that sells goods and services: the booking steps come after
		more = append(more, step("services", d.services > 0, false), step("people", d.people, false),
			step("rules", acked("rules"), false))
	}
	if modes.Parcel {
		// a store that sells goods and forwards parcels (a supermarket that is a pickup point too)
		more = append(more, step("warehouse", d.warehouse, false), step("lines", d.lines, false),
			step("handover", d.handover, false))
		if d.checkAsked {
			more = append(more, parcelCheckStep(d, step))
		}
	}
	return steps, more, modes
}

// guideStepFeature: the steps of the guide that belong to a 进阶功能
// (docs/MERCHANT_FEATURES_DESIGN.md GJ14): 接下来可以做 and the guide list them
// only once it is on. None of them is needed to open.
var guideStepFeature = map[string]string{"theme": "decor", "platforms": "platform", "post": "posts", "group": "groups",
	"kitchen": "kitchen_plus", "checklist": "checklists", "rider": "own_riders",
	"staff": "staff", "app": "staff"}

func featureSteps(ctx context.Context, q Querier, branchID int64, more []GuideStep) ([]GuideStep, error) {
	// one that only hires or lists homes has no 进阶功能 (GJ20): its steps stay
	if st, err := featStoreAt(ctx, q, branchID); err != nil || st.slim {
		return more, err
	}
	keys := []string{}
	for _, s := range more {
		if k, ok := guideStepFeature[s.Key]; ok {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return more, nil
	}
	var off []string
	if err := q.QueryRow(ctx, `SELECT ARRAY(SELECT k FROM unnest($2::text[]) k WHERE NOT feature_on($1, k))`, branchID, keys).Scan(&off); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(more, func(s GuideStep) bool { k, ok := guideStepFeature[s.Key]; return ok && slices.Contains(off, k) }), nil
}

// parcelCheckStep is the platform's check of a forwarder: not needed to
// open, needed to be in the mall and the comparison (docs/PARCEL_DESIGN.md §6.1).
func parcelCheckStep(d guideData, step func(string, bool, bool) GuideStep) GuideStep {
	s := step("check", d.checked, false)
	s.Waiting = !d.checked && d.checkWaiting
	return s
}

// parcelGuide is the guide of a store that only forwards parcels
// (docs/PARCEL_DESIGN.md §5.1): where it is, its pictures, the warehouse in
// China, a line with its prices, how the boxes are handed over (a pickup
// point or a delivery area), the platform's check (where its country asks
// for one), trying a shipment and opening.
func parcelGuide(b *Branch, d guideData, step func(string, bool, bool) GuideStep) []GuideStep {
	out := []GuideStep{step("place", b.Lat != nil, true), step("images", d.hasLogo && d.hasCover, true),
		step("warehouse", d.warehouse, true), step("lines", d.lines, true), step("handover", d.handover, true)}
	if d.checkAsked {
		out = append(out, parcelCheckStep(d, step))
	}
	return append(out, step("try", d.shipped, false), step("open", b.OpenedAt != nil, false))
}

// serviceGuide is the guide of a store that only sells services
// (docs/BOOKING_DESIGN.md §4.1, docs/SERVICE_DESIGN.md §6): where it is, its
// pictures, the services, the people and their hours, the booking rules, a
// first post (when it likes), trying a booking and opening. A store whose
// services take rooms or beds adds them before the services (nine steps);
// a store of tables charged by the time books no people (§5.10).
func serviceGuide(b *Branch, d guideData, step func(string, bool, bool) GuideStep, acked func(string) bool) []GuideStep {
	steps := []GuideStep{step("place", b.Lat != nil, true), step("images", d.hasLogo && d.hasCover, true)}
	ind := industryByKey(b.BusinessType)
	if ind != nil && ind.Rooms {
		steps = append(steps, step("rooms", d.rooms, true))
	}
	steps = append(steps, step("services", d.services > 0, true))
	if ind == nil || !ind.NoStaff {
		steps = append(steps, step("people", d.people, true))
	}
	steps = append(steps, step("rules", acked("rules"), true), step("post", d.posted, false))
	try := step("try", d.booked, false)
	try.Waiting = d.bookedWaiting
	return append(steps, try, step("open", b.OpenedAt != nil, false))
}

func serviceGuideMore(d guideData, step func(string, bool, bool) GuideStep, acked func(string) bool) []GuideStep {
	return []GuideStep{step("profile", acked("profile"), false), step("payments", acked("payments"), false),
		step("theme", d.themed, false),
		step("staff", d.staff, false), step("promo", d.promoOn, false), step("group", d.grouped, false),
		step("translate", acked("translate"), false), step("checklist", d.checklists, false)}
}

// missingSteps are the required steps not done.
func missingSteps(steps []GuideStep) []string {
	out := []string{}
	for _, s := range steps {
		if s.Required && !s.Done {
			out = append(out, s.Key)
		}
	}
	return out
}

// Onboarding is the guide of one store as its owner (userID) sees it.
func (a *App) Onboarding(ctx context.Context, branchID, userID int64) (*Onboarding, error) {
	prep, err := a.StorePrep(ctx, branchID)
	if err != nil {
		return nil, err
	}
	b, err := a.BranchByID(ctx, branchID)
	if err != nil {
		return nil, err
	}
	d, err := readGuideData(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	r, err := readOnboarding(ctx, a.DB, branchID)
	if err != nil {
		return nil, err
	}
	out := &Onboarding{Preparing: b.Preparing, OpenedAt: b.OpenedAt, Prep: prep, Dismissed: r.dismissed != nil, Seen: []string{}, HireOnly: b.HireOnly(),
		HomesOnly: b.HomesOnly()}
	out.Steps, out.More, out.Modes = guideSteps(b, d, r)
	// a step of a 进阶功能 that is off is left out: of 接下来可以做, and a
	// service store's first post, which is not needed to open (GJ14)
	if out.More, err = featureSteps(ctx, a.DB, branchID, out.More); err != nil {
		return nil, err
	}
	if out.Steps, err = featureSteps(ctx, a.DB, branchID, out.Steps); err != nil {
		return nil, err
	}
	out.Missing = missingSteps(out.Steps)
	out.Total = len(out.Steps)
	for _, s := range out.Steps {
		if s.Done || (s.Skipped && !s.Required) {
			out.Done++
		}
	}
	for _, pass := range []bool{false, true} {
		for _, s := range out.Steps {
			if out.Next == "" && !s.Done && s.Skipped == pass && (s.Key != "try" || b.Preparing) {
				out.Next = s.Key
			}
		}
	}
	// A store that went through the guide keeps it: first in the side menu
	// while it gets ready and for a month after opening, then under the
	// settings. Stores that opened before the guide existed have none.
	guided := r.exists || b.Preparing
	recent := b.OpenedAt != nil && time.Since(*b.OpenedAt) < GuidePinnedDays*24*time.Hour
	out.Pinned = guided && !out.Dismissed && (b.Preparing || recent)
	if out.HireOnly || out.HomesOnly {
		// a merchant who only hires, an agent who only lists homes never
		// opens: its guide is first until done
		out.Pinned = !out.Dismissed && out.Done < out.Total
		out.Next = ""
		for _, s := range out.Steps {
			if out.Next == "" && !s.Done && !s.Skipped {
				out.Next = s.Key
			}
		}
	}
	out.Listed = guided
	if guided && (!r.exists || len(out.Missing) == 0 && r.finishedAt == nil) {
		// finished_at: the first time every step needed to open was done (the platform's funnel)
		if _, err := a.DB.Exec(ctx, `INSERT INTO branch_onboarding (branch_id, finished_at) VALUES ($1, CASE WHEN $2 THEN now() END)
			ON CONFLICT (branch_id) DO UPDATE SET finished_at = coalesce(branch_onboarding.finished_at, CASE WHEN $2 THEN now() END)`,
			branchID, len(out.Missing) == 0); err != nil {
			return nil, err
		}
	}
	rows, err := a.DB.Query(ctx, `SELECT page FROM user_guide_seen WHERE user_id=$1 ORDER BY page`, userID)
	if err != nil {
		return nil, err
	}
	seen, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, err
	}
	out.Seen = append(out.Seen, seen...)
	return out, nil
}

var errGuideStep = ErrValidation("no such step")

// GuideAck records that the owner confirmed a step: saving the store's
// details confirms "profile", saving the payment methods "payments". A store
// that opened before the guide existed keeps no guide.
func (a *App) GuideAck(ctx context.Context, branchID int64, step string) error {
	return ackGuide(ctx, a.DB, branchID, step)
}

// ackGuide is GuideAck inside a transaction: saving the booking rules
// confirms "rules" (docs/BOOKING_DESIGN.md §4.1).
func ackGuide(ctx context.Context, q Querier, branchID int64, step string) error {
	if !slices.Contains(guideAckSteps, step) {
		return errGuideStep
	}
	_, err := q.Exec(ctx, `INSERT INTO branch_onboarding (branch_id, acks)
		SELECT $1, ARRAY[$2] FROM branches b WHERE b.id=$1
			AND (b.opened_at IS NULL OR EXISTS (SELECT 1 FROM branch_onboarding o WHERE o.branch_id = b.id))
		ON CONFLICT (branch_id) DO UPDATE SET acks = CASE WHEN $2 = ANY (branch_onboarding.acks) THEN branch_onboarding.acks
			ELSE branch_onboarding.acks || $2 END, skipped = array_remove(branch_onboarding.skipped, $2), updated_at = now()`,
		branchID, step)
	return err
}

// GuideSkip puts a step off ("later"), or takes that back.
func (a *App) GuideSkip(ctx context.Context, branchID int64, step string, skip bool) error {
	if !slices.Contains(guideSkippable, step) {
		return errGuideStep
	}
	_, err := a.DB.Exec(ctx, `INSERT INTO branch_onboarding (branch_id, skipped) VALUES ($1, CASE WHEN $3 THEN ARRAY[$2] ELSE '{}' END)
		ON CONFLICT (branch_id) DO UPDATE SET skipped = CASE
			WHEN NOT $3 THEN array_remove(branch_onboarding.skipped, $2)
			WHEN $2 = ANY (branch_onboarding.skipped) THEN branch_onboarding.skipped
			ELSE branch_onboarding.skipped || $2 END, updated_at = now()`, branchID, step, skip)
	return err
}

// GuideDismiss folds the guide away (it moves under the settings), or brings it back.
func (a *App) GuideDismiss(ctx context.Context, branchID int64, dismiss bool) error {
	_, err := a.DB.Exec(ctx, `INSERT INTO branch_onboarding (branch_id, dismissed_at) VALUES ($1, CASE WHEN $2 THEN now() END)
		ON CONFLICT (branch_id) DO UPDATE SET dismissed_at = CASE WHEN $2 THEN coalesce(branch_onboarding.dismissed_at, now()) END,
			updated_at = now()`, branchID, dismiss)
	return err
}

// GuideSeen records that an account went through one page's tips.
func (a *App) GuideSeen(ctx context.Context, userID int64, page string) error {
	if !guidePageRe(page) {
		return ErrValidation("no such page")
	}
	_, err := a.DB.Exec(ctx, `INSERT INTO user_guide_seen (user_id, page) VALUES ($1, $2)
		ON CONFLICT (user_id, page) DO UPDATE SET seen_at = now()`, userID, page)
	return err
}

func guidePageRe(p string) bool {
	if p == "" || len(p) > 32 || p[0] < 'a' || p[0] > 'z' {
		return false
	}
	for _, r := range p {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// errStepsLeft is opening a store whose required steps are not all done.
func errStepsLeft(missing []string) *Error {
	return ErrD(http.StatusConflict, "STEPS_LEFT", "finish the opening guide first: "+strings.Join(missing, ", "),
		map[string]any{"missing": missing})
}

// checkReadyToOpen refuses to open a store with required steps left (§6.2).
func checkReadyToOpen(ctx context.Context, tx pgx.Tx, branchID int64) error {
	b, err := scanBranch(tx.QueryRow(ctx, `SELECT `+branchCols+` FROM branches WHERE id=$1`, branchID))
	if err != nil {
		return err
	}
	if !b.Preparing {
		return nil
	}
	d, err := readGuideData(ctx, tx, branchID)
	if err != nil {
		return err
	}
	r, err := readOnboarding(ctx, tx, branchID)
	if err != nil {
		return err
	}
	steps, _, _ := guideSteps(b, d, r)
	if missing := missingSteps(steps); len(missing) > 0 {
		return errStepsLeft(missing)
	}
	return nil
}

// ---- reminders (§7.7) ----

// guideReminderDays are the days after signing up when a store still getting
// ready is reminded what is left, in its platform messages.
var guideReminderDays = []int{1, 3, 7}

const guideRemindInterval = time.Hour

var guideStepNames = map[string][2]string{
	"profile": {"店铺资料", "store details"}, "place": {"位置和配送范围", "location and delivery area"},
	"goods": {"添加商品", "items"}, "tables": {"堂食桌台", "tables"}, "images": {"头像和封面", "logo and cover"},
	"payments": {"收款方式", "payment methods"},
	// a store that sells services (docs/BOOKING_DESIGN.md §4.1)
	"rooms": {"房间和床位", "rooms and beds"}, "services": {"服务项目", "services"},
	"people": {"服务人员和排班", "staff and their hours"}, "rules": {"预约规则", "booking rules"},
	// a parcel forwarder (docs/PARCEL_DESIGN.md §5.1)
	"warehouse": {"国内仓", "warehouse in China"}, "lines": {"线路和价格", "lines and prices"},
	"handover": {"自提点或配送范围", "pickup point or delivery area"}, "check": {"平台核对", "the platform's check"},
}

// guideReminderText is the message: what is left, in Chinese and English.
func guideReminderText(store string, missing []string) string {
	zh, en := []string{}, []string{}
	for _, k := range missing {
		if n, ok := guideStepNames[k]; ok {
			zh, en = append(zh, n[0]), append(en, n[1])
		}
	}
	if len(zh) == 0 {
		return fmt.Sprintf("开店引导：「%s」的准备都做好了，到后台“开店引导”点“开始营业”，顾客就能下单了。\n"+
			"Opening guide: %s is ready. Open it from the opening guide in the back office and customers can order.", store, store)
	}
	return fmt.Sprintf("开店引导：「%s」还在筹备中，还差 %d 步就能开始营业：%s。到后台“开店引导”接着做，有问题直接在这里问我们。\n"+
		"Opening guide: %s is getting ready, %d steps to go before it can open: %s. Carry on in the opening guide in the back office, and ask us here if you need help.",
		store, len(zh), strings.Join(zh, "、"), store, len(en), strings.Join(en, ", "))
}

// RemindPreparing sends each store getting ready its reminders that are due
// and not sent, and says how many went out.
func (a *App) RemindPreparing(ctx context.Context) (int, error) {
	rows, err := a.DB.Query(ctx, `SELECT b.id, b.name, floor(extract(epoch FROM now() - b.created_at) / 86400)::int,
		coalesce(o.reminded, '{}')
		FROM branches b JOIN merchants m ON m.id = b.merchant_id LEFT JOIN branch_onboarding o ON o.branch_id = b.id
		WHERE b.opened_at IS NULL AND b.deleted_at IS NULL AND b.created_at < now() - interval '1 day'
			AND b.created_at > now() - interval '30 days' AND NOT b.service_modes && ARRAY['hire', 'homes']
			-- not a store stopped, archived or deleted, nor one that asked to
			-- open and waits for the platform (review 5b80f72 B12b-20)
			AND m.status = 'active' AND m.archived_at IS NULL AND m.deleted_at IS NULL AND b.open_requested_at IS NULL`)
	if err != nil {
		return 0, err
	}
	sent := 0
	type due struct {
		id   int64
		name string
		days []int
	}
	var list []due
	for rows.Next() {
		var id int64
		var name string
		var age int
		var sent []int32
		if err := rows.Scan(&id, &name, &age, &sent); err != nil {
			rows.Close()
			return 0, err
		}
		var days []int
		for _, d := range guideReminderDays {
			if d <= age && !slices.Contains(sent, int32(d)) {
				days = append(days, d)
			}
		}
		if len(days) > 0 {
			list = append(list, due{id, name, days})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, s := range list {
		// what to say is read before the days are marked sent, and a store
		// that cannot be read now waits for the next run without holding
		// back the others (review 5b80f72 B12b-20)
		b, err := a.BranchByID(ctx, s.id)
		if err != nil {
			log.Printf("opening guide: reminder to store %d: %v", s.id, err)
			continue
		}
		d, err := readGuideData(ctx, a.DB, s.id)
		if err != nil {
			log.Printf("opening guide: reminder to store %d: %v", s.id, err)
			continue
		}
		r, err := readOnboarding(ctx, a.DB, s.id)
		if err != nil {
			log.Printf("opening guide: reminder to store %d: %v", s.id, err)
			continue
		}
		// mark first: two workers do not both send it
		tag, err := a.DB.Exec(ctx, `INSERT INTO branch_onboarding (branch_id, reminded) VALUES ($1, $2)
			ON CONFLICT (branch_id) DO UPDATE SET reminded = (SELECT array_agg(DISTINCT d ORDER BY d) FROM unnest(branch_onboarding.reminded || $2) d)
			WHERE NOT (branch_onboarding.reminded @> $2)`, s.id, s.days)
		if err != nil {
			log.Printf("opening guide: reminder to store %d: %v", s.id, err)
			continue
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		steps, _, _ := guideSteps(b, d, r)
		if err := a.sendPlatformNote(ctx, s.id, guideReminderText(b.Name, missingSteps(steps))); err != nil {
			log.Printf("opening guide: reminder to store %d: %v", s.id, err)
			continue
		}
		sent++
	}
	return sent, nil
}

// sendPlatformNote writes to a store in its platform messages as the
// platform itself (no member of staff): a reminder from this system.
func (a *App) sendPlatformNote(ctx context.Context, branchID int64, text string) error {
	return a.sendText(ctx, platformIM, deskIM(branchID), text, `{"auto":true}`)
}
