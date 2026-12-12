package app_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// New stores and the platform's checks on them (docs/MERCHANT_SIGNUP_DESIGN.md
// §8, §9).

// withSignupSettings changes the platform's sign-up settings for one test
// and puts the defaults back after it.
func withSignupSettings(t *testing.T, change func(s *app.SignupSettings)) {
	t.Helper()
	a, ctx := need(t), context.Background()
	admin := adminActor(t)
	s, err := a.AdminSignupSettings(ctx)
	noErr(t, err)
	change(s)
	_, err = a.AdminSaveSignupSettings(ctx, admin, *s)
	noErr(t, err)
	t.Cleanup(func() {
		_, err := a.AdminSaveSignupSettings(context.Background(), admin, app.SignupSettings{Enabled: true, Approval: "auto",
			PerIPDay: 3, NewDays: 30, NewSMSDay: 50, NewVisionDay: 20, NewStaffMax: 10, NewUploadMB: 500, ReportHide: 2,
			ArchiveDays: 90, OTPAlertDay: 2000})
		if err != nil {
			t.Errorf("put the sign-up settings back: %v", err)
		}
	})
}

func flagKinds(t *testing.T, merchantID int64) []string {
	t.Helper()
	rows, err := testApp.DB.Query(context.Background(), `SELECT kind FROM merchant_flags WHERE merchant_id=$1 AND cleared_at IS NULL
		ORDER BY kind`, merchantID)
	noErr(t, err)
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var k string
		noErr(t, rows.Scan(&k))
		out = append(out, k)
	}
	return out
}

func merchantOfBranch(t *testing.T, branchID int64) int64 {
	t.Helper()
	var id int64
	noErr(t, testApp.DB.QueryRow(context.Background(), `SELECT merchant_id FROM branches WHERE id=$1`, branchID).Scan(&id))
	return id
}

func TestSignupSettingsGate(t *testing.T) {
	a, ctx := need(t), context.Background()
	admin := adminActor(t)
	s, err := a.AdminSignupSettings(ctx)
	noErr(t, err)
	for _, bad := range []func(s *app.SignupSettings){
		func(s *app.SignupSettings) { s.Approval = "maybe" },
		func(s *app.SignupSettings) { s.Countries = []string{"ZZ"} },
		func(s *app.SignupSettings) { s.ArchiveDays = 5 },
		func(s *app.SignupSettings) { s.PerIPDay = 0 },
		func(s *app.SignupSettings) {
			s.Brands = []string{"a very long brand name that goes well past forty characters"}
		},
	} {
		in := *s
		bad(&in)
		_, err := a.AdminSaveSignupSettings(ctx, admin, in)
		wantCode(t, err, "VALIDATION")
	}

	// closed: no code, no store, and the page says how to reach the platform (§8.6)
	withSignupSettings(t, func(s *app.SignupSettings) { s.Enabled = false; s.Contact = "WeChat abcfood123" })
	cfg, err := a.SignupConfig(ctx)
	noErr(t, err)
	if cfg.Open || cfg.Contact != "WeChat abcfood123" {
		t.Fatalf("config while closed %+v", cfg)
	}
	phone := signupPhone()
	_, err = a.SignupOTP(ctx, phone, "", "")
	wantCode(t, err, "SIGNUP_CLOSED")
	in := signupInput(phone)
	in.Device = uniq("closed")
	_, err = a.Signup(ctx, in, phone, "")
	wantCode(t, err, "SIGNUP_CLOSED")
	var closed int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM signup_attempts WHERE device=$1 AND outcome='closed'`, in.Device).Scan(&closed))
	if closed != 1 {
		t.Fatalf("closed attempts %d", closed)
	}

	// only some countries: the number and the store must both be in one of them
	withSignupSettings(t, func(s *app.SignupSettings) { s.Enabled = true; s.Countries = []string{"ph", "MY"} })
	cfg, err = a.SignupConfig(ctx)
	noErr(t, err)
	if !cfg.Open || !slices.Equal(cfg.Countries, []string{"MY", "PH"}) || cfg.Contact != "" {
		t.Fatalf("config %+v", cfg)
	}
	_, err = a.SignupOTP(ctx, "+66812345678", "", "")
	wantCode(t, err, "SIGNUP_COUNTRY")
	_, err = a.Signup(ctx, in, phone, "") // a Philippine number, a store in Thailand
	wantCode(t, err, "SIGNUP_COUNTRY")

	// the time as a new store is the platform's to set
	withSignupSettings(t, func(s *app.SignupSettings) { s.Countries = nil; s.NewDays = 10 })
	out, err := a.Signup(ctx, in, phone, "")
	noErr(t, err)
	var days float64
	noErr(t, a.DB.QueryRow(ctx, `SELECT extract(epoch FROM m.new_until - m.created_at) / 86400 FROM merchants m
		JOIN branches b ON b.merchant_id = m.id WHERE b.id=$1`, out.BranchID).Scan(&days))
	if days < 9.99 || days > 10.01 {
		t.Fatalf("new for %.2f days", days)
	}
}

func TestSignupFlags(t *testing.T) {
	a, ctx := need(t), context.Background()
	brand := uniq("Bigbrand")
	withSignupSettings(t, func(s *app.SignupSettings) { s.Brands = []string{brand} })

	// a well-known name, a Philippine number for a store in Thailand
	phone := signupPhone()
	in := signupInput(phone)
	in.StoreName = brand + " Express"
	in.Device = uniq("dev")
	out, err := a.Signup(ctx, in, phone, "")
	noErr(t, err)
	m1 := merchantOfBranch(t, out.BranchID)
	if got := flagKinds(t, m1); !slices.Equal(got, []string{"brand", "phone_country"}) {
		t.Fatalf("flags %v", got)
	}

	// the same browser again after that store was taken down; the third
	// store from one address in a day
	admin := adminActor(t)
	noErr(t, a.SuspendMerchant(ctx, admin, m1, "fake"))
	live := app.New(a.DB, "test-secret")
	ip := fmt.Sprintf("10.8.%d.%d", seq.Add(1)%250, time.Now().UnixNano()%250)
	_, err = a.DB.Exec(ctx, `INSERT INTO signup_attempts (ip, outcome) SELECT $1, 'created' FROM generate_series(1, 2)`, ip)
	noErr(t, err)
	p2 := signupPhone()
	in2 := signupInput(p2)
	in2.Device = in.Device
	in2.Place.CountryCode = "PH"
	out2, err := live.Signup(ctx, in2, p2, ip)
	noErr(t, err)
	m2 := merchantOfBranch(t, out2.BranchID)
	if got := flagKinds(t, m2); !slices.Equal(got, []string{"repeat", "same_ip"}) {
		t.Fatalf("flags %v", got)
	}

	// the platform puts a sign away; it stays away
	d, err := a.AdminNewStore(ctx, m2)
	noErr(t, err)
	if len(d.Flags) != 2 || d.Phone == p2 {
		t.Fatalf("detail %+v", d.NewStoreRow)
	}
	noErr(t, a.ClearFlag(ctx, admin, d.Flags[0].ID))
	wantCode(t, a.ClearFlag(ctx, admin, d.Flags[0].ID), "NOT_FOUND")
	if got := flagKinds(t, m2); len(got) != 1 {
		t.Fatalf("flags after clearing one %v", got)
	}
}

func TestNewStoreLimits(t *testing.T) {
	a, ctx := need(t), context.Background()
	withSignupSettings(t, func(s *app.SignupSettings) { s.NewSMSDay = 2; s.NewStaffMax = 1; s.NewUploadMB = 1 })
	out := signup(t, signupInput(signupPhone()))
	prep, err := a.StorePrep(ctx, out.BranchID)
	noErr(t, err)
	ns := prep.NewStore
	if ns == nil || ns.SMSDay != 2 || ns.StaffMax != 1 || ns.UploadMB != 1 || ns.VisionDay != 20 || ns.StoredValue ||
		time.Until(ns.Until) < 29*24*time.Hour {
		t.Fatalf("limits %+v", ns)
	}
	merchant := merchantOfBranch(t, out.BranchID)

	// texts: two a day, then none, and the platform sees it
	for i, want := range []bool{true, true, false, false} {
		ok, err := a.StoreTextOK(ctx, out.BranchID)
		noErr(t, err)
		if ok != want {
			t.Fatalf("text %d: %v", i+1, ok)
		}
	}
	var sent, refused int
	noErr(t, a.DB.QueryRow(ctx, `SELECT sent, refused FROM store_sms_days WHERE branch_id=$1`, out.BranchID).Scan(&sent, &refused))
	if sent != 2 || refused != 2 || !slices.Contains(flagKinds(t, merchant), "sms_cap") {
		t.Fatalf("sent %d refused %d flags %v", sent, refused, flagKinds(t, merchant))
	}

	// staff: one
	_, err = a.CreateStaffBy(ctx, out.BranchID, app.NewUser{Username: uniq("s"), Password: "password1", DisplayName: "A", Role: "staff"}, out.User)
	noErr(t, err)
	_, err = a.CreateStaffBy(ctx, out.BranchID, app.NewUser{Username: uniq("s"), Password: "password1", DisplayName: "B", Role: "staff"}, out.User)
	wantCode(t, err, "NEW_STORE_LIMIT")

	// pictures kept in the database: 1 MB in all
	pic := jpegOf(600 << 10)
	_, err = a.AddImage(ctx, app.UploadActor{Type: "staff", ID: out.User.ID}, out.BranchID, pic)
	noErr(t, err)
	_, err = a.AddImage(ctx, app.UploadActor{Type: "staff", ID: out.User.ID}, out.BranchID, pic)
	wantCode(t, err, "NEW_STORE_LIMIT")

	// fewer pictures read a day
	vs, err := a.ImageImportStatus(ctx, app.StoreImports(out.BranchID))
	noErr(t, err)
	if vs.Limit != 20 {
		t.Fatalf("pictures a day %d", vs.Limit)
	}

	// once the platform looked, the store is like any other
	noErr(t, a.MarkReviewed(ctx, adminActor(t), merchant))
	prep, err = a.StorePrep(ctx, out.BranchID)
	noErr(t, err)
	if prep.NewStore != nil {
		t.Fatalf("still new: %+v", prep.NewStore)
	}
	ok, err := a.StoreTextOK(ctx, out.BranchID)
	noErr(t, err)
	if !ok {
		t.Fatal("a reviewed store's text was stopped")
	}
	_, err = a.CreateStaffBy(ctx, out.BranchID, app.NewUser{Username: uniq("s"), Password: "password1", DisplayName: "B", Role: "staff"}, out.User)
	noErr(t, err)
	_, err = a.AddImage(ctx, app.UploadActor{Type: "staff", ID: out.User.ID}, out.BranchID, pic)
	noErr(t, err)
	vs, err = a.ImageImportStatus(ctx, app.StoreImports(out.BranchID))
	noErr(t, err)
	if vs.Limit <= 20 {
		t.Fatalf("pictures a day after review %d", vs.Limit)
	}
}

// jpegOf is a JPEG-looking file of about n bytes (the start and the end
// are what the check reads).
func jpegOf(n int) []byte {
	b := make([]byte, n)
	b[0], b[1], b[2] = 0xFF, 0xD8, 0xFF
	b[n-2], b[n-1] = 0xFF, 0xD9
	return b
}

func TestNewStoreReportsAndMall(t *testing.T) {
	a, ctx := need(t), context.Background()
	out := signup(t, signupInput(signupPhone()))
	city := uniq("city")
	_, err := a.DB.Exec(ctx, `UPDATE branches SET city=$2 WHERE id=$1`, out.BranchID, city)
	noErr(t, err)
	readyToOpen(t, out.BranchID, 0)
	_, err = a.OpenStore(ctx, out.BranchID, true, app.Actor{Type: "staff", ID: out.User.ID})
	noErr(t, err)
	inMall := func() *app.MallStore {
		t.Helper()
		l, err := a.MallStores(ctx, app.MallQuery{CountryCode: "TH", City: city})
		noErr(t, err)
		for i := range l.Stores {
			if l.Stores[i].Slug == out.Slug {
				return &l.Stores[i]
			}
		}
		return nil
	}
	// listed, with "new" on its card (§8.4)
	s := inMall()
	if s == nil || !s.New {
		t.Fatalf("in the mall: %+v", s)
	}
	ml, err := a.MallListing(ctx, out.BranchID)
	noErr(t, err)
	if ml.Goods != 5 || ml.GoodsNeeded != 5 || !ml.New {
		t.Fatalf("listing %+v", ml)
	}
	// fewer than five items on sale: off the mall until there are five again
	_, err = a.DB.Exec(ctx, `UPDATE menu_items SET published=false WHERE id = (SELECT min(id) FROM menu_items WHERE branch_id=$1)`, out.BranchID)
	noErr(t, err)
	if inMall() != nil {
		t.Fatal("a store with four items is in the mall")
	}
	_, err = a.DB.Exec(ctx, `UPDATE menu_items SET published=true WHERE branch_id=$1`, out.BranchID)
	noErr(t, err)
	if inMall() == nil {
		t.Fatal("the store did not come back")
	}

	// two reports take a new store off the mall, and the platform sees why
	noErr(t, a.ReportStore(ctx, out.Slug, app.ReportInput{Reason: "fraud", Detail: "fake"}))
	if inMall() == nil {
		t.Fatal("one report hid the store")
	}
	noErr(t, a.ReportStore(ctx, out.Slug, app.ReportInput{Reason: "wrong_info", Detail: "no such shop"}))
	if inMall() != nil {
		t.Fatal("two reports left the store in the mall")
	}
	merchant := merchantOfBranch(t, out.BranchID)
	if !slices.Contains(flagKinds(t, merchant), "reported") {
		t.Fatalf("flags %v", flagKinds(t, merchant))
	}
	l, err := a.AdminNewStores(ctx, app.NewStoreFilter{Show: "flagged", Q: out.Slug})
	noErr(t, err)
	if len(l.Items) != 1 || l.Items[0].Reports != 2 || !l.Items[0].MallHidden || l.Items[0].Done != l.Items[0].Total-1 ||
		l.Items[0].Next != "try" || l.Items[0].Items != 5 || l.Counts["flagged"] != 1 {
		t.Fatalf("new stores %+v", l)
	}
	before, err := a.AdminNewStore(ctx, merchant)
	noErr(t, err)
	if before.Limits == nil || before.Limits.SMSDay != 50 || before.BusinessType == "" || before.CoverURL == "" {
		t.Fatalf("detail of a new store: limits %+v type %q cover %q", before.Limits, before.BusinessType, before.CoverURL)
	}
	// the platform puts it back and ends its time as a new store
	admin := adminActor(t)
	noErr(t, a.AdminHideStore(ctx, admin, out.BranchID, false))
	noErr(t, a.MarkReviewed(ctx, admin, merchant))
	if s := inMall(); s == nil || s.New {
		t.Fatalf("after review: %+v", s)
	}
	l, err = a.AdminNewStores(ctx, app.NewStoreFilter{Q: out.Slug})
	noErr(t, err)
	if len(l.Items) != 0 {
		t.Fatalf("a reviewed store is still new: %+v", l.Items)
	}
	// it moves to "looked at", and looking put its warning signs away
	l, err = a.AdminNewStores(ctx, app.NewStoreFilter{Show: "reviewed", Q: out.Slug})
	noErr(t, err)
	if len(l.Items) != 1 || l.Counts["reviewed"] != 1 || len(l.Items[0].Flags) != 0 || len(flagKinds(t, merchant)) != 0 {
		t.Fatalf("reviewed %+v, open flags %v", l, flagKinds(t, merchant))
	}
	d, err := a.AdminNewStore(ctx, merchant)
	noErr(t, err)
	if len(d.History) == 0 || d.History[0].Action != "merchant.reviewed" || len(d.Reports) != 2 || len(d.Goods) != 5 ||
		d.Limits != nil || len(d.AllFlags) == 0 || d.AllFlags[0].ClearedAt == nil {
		t.Fatalf("detail: history %+v reports %d goods %d limits %+v flags %+v", d.History, len(d.Reports), len(d.Goods), d.Limits, d.AllFlags)
	}
}

func TestOpenNeedsPlatform(t *testing.T) {
	a, ctx := need(t), context.Background()
	withSignupSettings(t, func(s *app.SignupSettings) { s.Approval = "platform" })
	out := signup(t, signupInput(signupPhone()))
	owner := app.Actor{Type: "staff", ID: out.User.ID}
	readyToOpen(t, out.BranchID, 0)
	merchant := merchantOfBranch(t, out.BranchID)
	admin := adminActor(t)
	_, err := a.ApproveOpen(ctx, admin, merchant)
	wantCode(t, err, "NOT_REQUESTED")
	// the owner asks; the store stays getting ready
	p, err := a.OpenStore(ctx, out.BranchID, true, owner)
	noErr(t, err)
	if !p.Preparing || !p.NeedsApproval || p.OpenRequestedAt == nil {
		t.Fatalf("after asking %+v", p)
	}
	cfg, err := a.SignupConfig(ctx)
	noErr(t, err)
	if !cfg.Approval {
		t.Fatal("the sign-up page does not say opening waits for the platform")
	}
	l, err := a.AdminNewStores(ctx, app.NewStoreFilter{Show: "requested", Q: out.Slug})
	noErr(t, err)
	if len(l.Items) != 1 || l.Items[0].OpenRequestedAt == nil {
		t.Fatalf("requests %+v", l.Items)
	}
	n, err := a.ApproveOpen(ctx, admin, merchant)
	noErr(t, err)
	p, err = a.StorePrep(ctx, out.BranchID)
	noErr(t, err)
	if n != 1 || p.Preparing || p.OpenRequestedAt != nil || p.NeedsApproval {
		t.Fatalf("after the platform agreed: %d %+v", n, p)
	}
	ml, err := a.MallListing(ctx, out.BranchID)
	noErr(t, err)
	if !ml.Listed || !ml.Opened {
		t.Fatalf("listing %+v", ml)
	}
}

func TestArchiveAndRestore(t *testing.T) {
	a, ctx := need(t), context.Background()
	withSignupSettings(t, func(s *app.SignupSettings) { s.ArchiveDays = 14 })
	out := signup(t, signupInput(signupPhone()))
	merchant := merchantOfBranch(t, out.BranchID)
	// fifteen days later, never opened and no order
	_, err := a.DB.Exec(ctx, `UPDATE merchants SET created_at = now() - interval '15 days' WHERE id=$1`, merchant)
	noErr(t, err)
	_, err = a.SweepNewStores(ctx)
	noErr(t, err)
	var status, reason string
	var archived *time.Time
	noErr(t, a.DB.QueryRow(ctx, `SELECT status, suspend_reason, archived_at FROM merchants WHERE id=$1`, merchant).Scan(&status, &reason, &archived))
	if status != "suspended" || reason != app.ArchiveReason || archived == nil {
		t.Fatalf("after the sweep: %s %q %v", status, reason, archived)
	}
	if got := flagKinds(t, merchant); !slices.Contains(got, "idle") {
		t.Fatalf("flags %v", got)
	}
	p, err := a.StorePrep(ctx, out.BranchID)
	noErr(t, err)
	if !p.Archived {
		t.Fatal("the back office does not say the store was archived")
	}
	_, err = a.OpenStore(ctx, out.BranchID, true, app.Actor{Type: "staff", ID: out.User.ID})
	wantCode(t, err, "MERCHANT_SUSPENDED")
	// the owner brings it back, still getting ready
	noErr(t, a.RestoreArchived(ctx, out.BranchID, app.Actor{Type: "staff", ID: out.User.ID}))
	wantCode(t, a.RestoreArchived(ctx, out.BranchID, app.Actor{Type: "staff", ID: out.User.ID}), "NOT_ARCHIVED")
	p, err = a.StorePrep(ctx, out.BranchID)
	noErr(t, err)
	if p.Archived || !p.Preparing {
		t.Fatalf("after restoring %+v", p)
	}
	// the days count again from the restore, and the store is new again
	n, err := a.SweepNewStores(ctx)
	noErr(t, err)
	if p, err = a.StorePrep(ctx, out.BranchID); err != nil || p.Archived || n != 0 {
		t.Fatalf("archived again at once: %d %+v %v", n, p, err)
	}
	if p.NewStore == nil || p.NewStore.Until.Before(time.Now().Add(29*24*time.Hour)) {
		t.Fatalf("not new again after restoring: %+v", p.NewStore)
	}
	// a suspension by the platform is not the owner's to undo
	noErr(t, a.SuspendMerchant(ctx, adminActor(t), merchant, "checking"))
	wantCode(t, a.RestoreArchived(ctx, out.BranchID, app.Actor{Type: "staff", ID: out.User.ID}), "NOT_ARCHIVED")

	// a store that had an order is never archived
	other, item := openSignupStore(t)
	om := merchantOfBranch(t, other.BranchID)
	prep, err := a.StorePrep(ctx, other.BranchID)
	noErr(t, err)
	q, err := a.CreateQuote(ctx, other.Slug, app.QuoteInput{ServiceType: "pickup", Items: []app.QuoteLineInput{{ItemID: item, Qty: 1}},
		Try: prep.TryToken}, newPhone())
	noErr(t, err)
	placed, err := a.PlaceOrder(ctx, other.Slug, newPhone(), uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	checked(t, "试单下单（归档前）", placed.OrderID)
	_, err = a.DB.Exec(ctx, `UPDATE merchants SET created_at = now() - interval '15 days' WHERE id=$1`, om)
	noErr(t, err)
	_, err = a.SweepNewStores(ctx)
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT status FROM merchants WHERE id=$1`, om).Scan(&status))
	if status != "active" {
		t.Fatalf("a store with an order was archived: %s", status)
	}
}

func TestSignupFunnelAndOverview(t *testing.T) {
	a, ctx := need(t), context.Background()
	before, err := a.AdminSignupFunnel(ctx)
	noErr(t, err)
	out := signup(t, signupInput(signupPhone()))
	readyToOpen(t, out.BranchID, 0)
	_, err = a.OpenStore(ctx, out.BranchID, true, app.Actor{Type: "staff", ID: out.User.ID})
	noErr(t, err)
	f, err := a.AdminSignupFunnel(ctx)
	noErr(t, err)
	if len(f.Steps) != 7 || f.Steps[0].Key != "signup" || f.Steps[6].Key != "first_order" {
		t.Fatalf("funnel %+v", f.Steps)
	}
	// the store went through every step but the first order
	for i := 0; i < 6; i++ {
		if f.Steps[i].Count != before.Steps[i].Count+1 {
			t.Fatalf("step %s: %d, was %d", f.Steps[i].Key, f.Steps[i].Count, before.Steps[i].Count)
		}
	}
	if f.Steps[6].Count != before.Steps[6].Count || f.Codes < 1 || f.Created < 1 || f.OTPAlert != 2000 {
		t.Fatalf("funnel %+v", f)
	}
	o, err := a.AdminOverview(ctx)
	noErr(t, err)
	if o.Opening.Signups < 1 || o.Opening.Opened < 1 || o.Opening.New < 1 {
		t.Fatalf("overview %+v", o.Opening)
	}
}

func TestSignupCaptcha(t *testing.T) {
	a, ctx := need(t), context.Background()
	live := app.New(a.DB, "test-secret")
	saved := map[string]string{"TURNSTILE_SITE_KEY": "site-key", "TURNSTILE_SECRET_KEY": "secret-key"}
	_, err := live.AdminSaveSettings(ctx, adminActor(t), saved)
	noErr(t, err)
	t.Cleanup(func() {
		_, err := live.AdminSaveSettings(context.Background(), adminActor(t), map[string]string{"TURNSTILE_SITE_KEY": "", "TURNSTILE_SECRET_KEY": ""})
		noErr(t, err)
		noErr(t, a.ReloadSettings(context.Background()))
	})
	live.CaptchaVerify = func(_ context.Context, secret, token, ip string) (bool, error) {
		return secret == "secret-key" && token == "human", nil
	}
	cfg, err := live.SignupConfig(ctx)
	noErr(t, err)
	if cfg.CaptchaKey != "site-key" {
		t.Fatalf("config %+v", cfg)
	}
	// a quiet address is not asked
	ip := fmt.Sprintf("10.7.%d.%d", seq.Add(1)%250, time.Now().UnixNano()%250)
	_, err = live.SignupOTP(ctx, signupPhone(), ip, "")
	noErr(t, err)
	// one that opened a store today is
	_, err = a.DB.Exec(ctx, `INSERT INTO signup_attempts (ip, outcome) VALUES ($1, 'created')`, ip)
	noErr(t, err)
	p := signupPhone()
	_, err = live.SignupOTP(ctx, p, ip, "")
	wantCode(t, err, "CAPTCHA_REQUIRED")
	_, err = live.SignupOTP(ctx, p, ip, "robot")
	wantCode(t, err, "CAPTCHA_INVALID")
	_, err = live.SignupOTP(ctx, p, ip, "human")
	noErr(t, err)
}
