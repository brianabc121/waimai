package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// Merchants open their own store (docs/MERCHANT_SIGNUP_DESIGN.md §5, §6,
// §7.5, §10.1).

// signupPhone is a mobile number no earlier run has used: verified numbers
// stay taken in the test database.
func signupPhone() string {
	return fmt.Sprintf("+639%09d", (time.Now().UnixNano()/1000+seq.Add(1)*7919)%1_000_000_000)
}

func signupInput(phone string) app.SignupInput {
	lat, lng := 13.7563, 100.5018 // Bangkok
	return app.SignupInput{Phone: phone, Password: "password1", DisplayName: "Ann", StoreName: "Lucky Tea Bar 幸运茶",
		BusinessType: "tea", Modes: []string{"pickup", "delivery"}, Agree: true, From: "login", Device: "dev-1", Lang: "th",
		Place: app.SignupPlace{CountryCode: "th", Country: "Thailand", City: "Bangkok", Address: "1 Sukhumvit", Unit: "2F",
			Lat: &lat, Lng: &lng}}
}

// signup opens a store with a texted code.
func signup(t *testing.T, in app.SignupInput) *app.SignupResult {
	t.Helper()
	a := need(t)
	ctx := context.Background()
	code, err := a.SignupOTP(ctx, in.Phone, "", "")
	noErr(t, err)
	in.Code = code
	out, err := a.Signup(ctx, in, "", "")
	noErr(t, err)
	return out
}

func TestSignupOpensStore(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	phone := signupPhone()
	out := signup(t, signupInput(phone))
	if out.Token == "" || out.User == nil || len(out.User.Roles) != 1 || out.User.Roles[0].Role != "owner" ||
		out.User.Roles[0].BranchID != out.BranchID || out.User.Entry != app.EntryOffice {
		t.Fatalf("signed in as %+v", out.User)
	}
	if out.User.Phone != phone || !strings.HasPrefix(out.User.Username, "m") {
		t.Fatalf("account %+v", out.User)
	}
	if out.Slug != "lucky-tea-bar" && !strings.HasPrefix(out.Slug, "lucky-tea-bar-") {
		t.Fatalf("slug %q", out.Slug)
	}
	b, err := a.BranchByID(ctx, out.BranchID)
	noErr(t, err)
	// the store's defaults (§5.5): Thailand's money and clock, no tax, 10:00 to 22:00, getting ready
	if b.Currency != "THB" || b.Timezone != "Asia/Bangkok" || b.TaxRateBP != 0 || b.ServiceChargeBP != 0 ||
		b.PackagingFee != 0 || b.MinOrderAmount != 0 || b.OpenTime != "10:00" || b.CloseTime != "22:00" || b.NotifySMS ||
		!b.DeliveryEnabled || !b.PickupEnabled || !b.Preparing || b.OpenedAt != nil || b.MenuLang != "th" ||
		b.CountryCode != "TH" || b.Address != "2F 1 Sukhumvit" || b.BusinessType != "tea" || len(b.ServiceModes) != 2 {
		t.Fatalf("branch %+v", b)
	}
	// the initials, or the store's number once LTB to LTB9 are all taken (a
	// test database kept between runs)
	if !strings.HasPrefix(b.StoreCode, "LTB") {
		var taken int
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(DISTINCT store_code) FROM branches WHERE store_code ~ '^LTB[2-9]?$'`).Scan(&taken))
		if taken != 9 || b.StoreCode != fmt.Sprintf("S%d", b.StoreNo) {
			t.Fatalf("store code %q with %d of LTB to LTB9 taken", b.StoreCode, taken)
		}
	}
	if out.User.Username != fmt.Sprintf("m%d", b.StoreNo) {
		t.Fatalf("username %q for store %d", out.User.Username, b.StoreNo)
	}
	var source, from string
	var days float64
	var mainBrand, drinks bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT m.source, m.signup_from, extract(epoch FROM m.new_until - now()) / 86400,
		EXISTS (SELECT 1 FROM brands br WHERE br.branch_id = b.id AND br.is_main AND br.code = b.store_code),
		EXISTS (SELECT 1 FROM branch_categories bc JOIN store_categories c ON c.id = bc.category_id WHERE bc.branch_id = b.id AND c.code = 'drinks')
		FROM branches b JOIN merchants m ON m.id = b.merchant_id WHERE b.id=$1`, out.BranchID).
		Scan(&source, &from, &days, &mainBrand, &drinks))
	if source != "self" || from != "login" || days < 29.9 || days > 30.1 || !mainBrand || !drinks {
		t.Fatalf("merchant: source=%s from=%s days=%.2f brand=%v drinks=%v", source, from, days, mainBrand, drinks)
	}
	if auditCount(t, "merchant.self_signup") == 0 {
		t.Fatal("the sign-up is not in the platform's log")
	}
	// the session works
	u, err := a.UserBySession(ctx, out.Token)
	noErr(t, err)
	if u.ID != out.User.ID {
		t.Fatalf("session user %d", u.ID)
	}

	// the owner signs in with the number, written with its code or the way people write it at home
	for _, login := range []string{phone, "+63 " + phone[3:6] + " " + phone[6:], "0" + phone[3:], out.User.Username} {
		_, lu, err := a.LoginTo(ctx, login, "password1", app.EntryOffice)
		noErr(t, err)
		if lu.ID != out.User.ID {
			t.Fatalf("%s signed in as %d", login, lu.ID)
		}
	}
	_, _, err = a.LoginTo(ctx, phone, "wrong-pass", app.EntryOffice)
	wantCode(t, err, "BAD_CREDENTIALS")

	// one number, one store (§5.6)
	_, err = a.SignupOTP(ctx, phone, "", "")
	wantCode(t, err, "PHONE_REGISTERED")
	in := signupInput(phone)
	_, err = a.Signup(ctx, in, phone, "")
	wantCode(t, err, "PHONE_REGISTERED")

	// a second store with the same name gets another link and code
	two := signup(t, signupInput(signupPhone()))
	if two.Slug == out.Slug {
		t.Fatalf("same slug %q", two.Slug)
	}
	b2, err := a.BranchByID(ctx, two.BranchID)
	noErr(t, err)
	if b2.StoreCode == b.StoreCode || b2.StoreCode == "" {
		t.Fatalf("store codes %q and %q", b.StoreCode, b2.StoreCode)
	}
}

func TestSignupValidation(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	phone := signupPhone()
	code, err := a.SignupOTP(ctx, phone, "", "")
	noErr(t, err)
	bad := func(edit func(in *app.SignupInput)) {
		t.Helper()
		in := signupInput(phone)
		in.Code = code
		edit(&in)
		_, err := a.Signup(ctx, in, "", "")
		wantCode(t, err, "VALIDATION")
	}
	bad(func(in *app.SignupInput) { in.Agree = false })
	bad(func(in *app.SignupInput) { in.StoreName = " " })
	bad(func(in *app.SignupInput) { in.StoreName = strings.Repeat("店", 41) })
	bad(func(in *app.SignupInput) { in.BusinessType = "bar" })
	bad(func(in *app.SignupInput) { in.Modes = nil })
	bad(func(in *app.SignupInput) { in.Modes = []string{"drone"} })
	bad(func(in *app.SignupInput) { in.Place.CountryCode = "" })
	bad(func(in *app.SignupInput) { in.Place.Lat, in.Place.Lng, in.Place.City = nil, nil, "" })
	bad(func(in *app.SignupInput) { in.Password = "short" })
	// nothing was made, and the code still works
	in := signupInput(phone)
	in.Code = code
	in.Modes = []string{"dine_in"}
	in.StoreName = "老王面馆"
	in.BusinessType = "full"
	out, err := a.Signup(ctx, in, "", "")
	noErr(t, err)
	b, err := a.BranchByID(ctx, out.BranchID)
	noErr(t, err)
	// no Latin letters: the link and the code are the store's number
	if b.DeliveryEnabled || b.PickupEnabled || out.Slug != fmt.Sprintf("s%d", b.StoreNo) || b.StoreCode != fmt.Sprintf("S%d", b.StoreNo) {
		t.Fatalf("dine-in only store %+v", b)
	}
}

func TestSignupCodesHaveOnePurpose(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	phone := signupPhone()
	// a customer's sign-in code does not open a store
	code, err := a.RequestOTP(ctx, phone, "")
	noErr(t, err)
	in := signupInput(phone)
	in.Code = code
	_, err = a.Signup(ctx, in, "", "")
	wantCode(t, err, "OTP_INVALID")
	// and still signs the customer in
	_, _, err = a.VerifyOTP(ctx, phone, code)
	noErr(t, err)

	other := signupPhone()
	_, err = a.DB.Exec(ctx, `UPDATE phone_verifications SET created_at = created_at - interval '2 minutes' WHERE phone=$1`, phone)
	noErr(t, err)
	scode, err := a.SignupOTP(ctx, other, "", "")
	noErr(t, err)
	// a code to open a store does not sign a customer in
	_, _, err = a.VerifyOTP(ctx, other, scode)
	wantCode(t, err, "OTP_INVALID")
	// five wrong tries end the code
	in = signupInput(other)
	in.Code = "000000"
	if scode == "000000" {
		in.Code = "111111"
	}
	for i := 0; i < 5; i++ {
		_, err = a.Signup(ctx, in, "", "")
		wantCode(t, err, "OTP_INVALID")
	}
	in.Code = scode
	_, err = a.Signup(ctx, in, "", "")
	wantCode(t, err, "OTP_INVALID")
}

func TestSignupFromCustomerAndAddressCap(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	// "My" sends the signed-in customer's number: no second code (§5.1)
	phone := signupPhone()
	in := signupInput(phone)
	in.From = "me"
	out, err := a.Signup(ctx, in, phone, "")
	noErr(t, err)
	has, err := a.PhoneHasAccount(ctx, phone)
	noErr(t, err)
	if !has || out.User.Phone != phone {
		t.Fatalf("account %+v has=%v", out.User, has)
	}

	// three stores a day from one address (§8.5), where codes are really texted
	live := app.New(a.DB, "test-secret")
	ip := fmt.Sprintf("10.9.%d.%d", seq.Add(1)%250, time.Now().UnixNano()%250)
	_, err = a.DB.Exec(ctx, `INSERT INTO signup_attempts (ip, outcome) SELECT $1, 'created' FROM generate_series(1, 3)`, ip)
	noErr(t, err)
	p2 := signupPhone()
	_, err = live.Signup(ctx, signupInput(p2), p2, ip)
	wantCode(t, err, "SIGNUP_LIMIT")
	var limited int
	noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM signup_attempts WHERE ip=$1 AND outcome='limited'`, ip).Scan(&limited))
	if limited != 1 {
		t.Fatalf("limited attempts %d", limited)
	}
	// another address is fine
	_, err = live.Signup(ctx, signupInput(p2), p2, ip+"1")
	noErr(t, err)
}

// openSignupStore is a self-service store with an item to order, open all
// day so that the test does not depend on the time it runs at.
func openSignupStore(t *testing.T) (*app.SignupResult, int64) {
	t.Helper()
	a := need(t)
	ctx := context.Background()
	out := signup(t, signupInput(signupPhone()))
	_, err := a.DB.Exec(ctx, `UPDATE branches SET open_time='00:00', close_time='00:00' WHERE id=$1`, out.BranchID)
	noErr(t, err)
	cat, err := a.SaveCategory(ctx, out.BranchID, 0, app.CategoryInput{Name: "C"})
	noErr(t, err)
	item, err := a.SaveItem(ctx, out.BranchID, 0, app.ItemInput{CategoryID: cat, Name: "milk tea", Price: 9000, Published: true,
		DeliveryAvailable: true, PickupAvailable: true})
	noErr(t, err)
	return out, item
}

func TestPreparingStoreAndTryLink(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	out, item := openSignupStore(t)
	owner := app.Actor{Type: "staff", ID: out.User.ID}
	cart := []app.QuoteLineInput{{ItemID: item, Qty: 2}}
	customer := newPhone()

	// customers see the store but cannot order (§6.1)
	sf, err := a.Storefront(ctx, out.Slug)
	noErr(t, err)
	if !sf.Branch.Preparing {
		t.Fatal("the storefront does not say the store is getting ready")
	}
	_, err = a.CreateQuote(ctx, out.Slug, app.QuoteInput{ServiceType: "pickup", Items: cart}, customer)
	wantCode(t, err, "STORE_OPENING_SOON")

	// the owner's link to try ordering works (§7.5)
	prep, err := a.StorePrep(ctx, out.BranchID)
	noErr(t, err)
	if !prep.Preparing || prep.TryToken == "" || prep.TryLeft != app.TryDailyLimit || !prep.Sells {
		t.Fatalf("prep %+v", prep)
	}
	again, err := a.StorePrep(ctx, out.BranchID)
	noErr(t, err)
	if again.TryToken != prep.TryToken {
		t.Fatal("the link changes each time it is shown")
	}
	b, err := a.BranchByID(ctx, out.BranchID)
	noErr(t, err)
	if !a.TryOK(b, prep.TryToken) || a.TryOK(b, prep.TryToken+"x") || a.TryOK(b, "") {
		t.Fatal("TryOK")
	}
	_, err = a.CreateQuote(ctx, out.Slug, app.QuoteInput{ServiceType: "pickup", Items: cart, Try: "wrong"}, customer)
	wantCode(t, err, "STORE_OPENING_SOON")
	q, err := a.CreateQuote(ctx, out.Slug, app.QuoteInput{ServiceType: "pickup", Items: cart, Try: prep.TryToken}, customer)
	noErr(t, err)
	// 2 × 90.00, nothing else on a new store
	if q.Totals.Subtotal != 18000 || q.Totals.Total != 18000 || q.Currency != "THB" {
		t.Fatalf("totals %+v %s", q.Totals, q.Currency)
	}
	placed, err := a.PlaceOrder(ctx, out.Slug, customer, uniq("k"), app.PlaceOrderInput{QuoteID: q.ID, CustomerName: "Ann"})
	noErr(t, err)
	checked(t, "试单下单", placed.OrderID)
	// the store accepts and cancels it; an unpaid cancelled order counts nowhere
	_, err = a.Accept(ctx, placed.OrderID, 0, owner)
	noErr(t, err)
	checked(t, "试单接单", placed.OrderID)
	_, err = a.StaffCancel(ctx, placed.OrderID, 0, "试单", owner)
	noErr(t, err)
	checked(t, "试单取消", placed.OrderID)

	// a new link ends the old one, five times a day
	q2, err := a.CreateQuote(ctx, out.Slug, app.QuoteInput{ServiceType: "pickup", Items: cart, Try: prep.TryToken}, customer)
	noErr(t, err)
	fresh, err := a.NewTryLink(ctx, out.BranchID, owner)
	noErr(t, err)
	if fresh.TryToken == prep.TryToken || fresh.TryLeft != app.TryDailyLimit-1 {
		t.Fatalf("new link %+v", fresh)
	}
	// the quote made with the old link is not ordered with it
	_, err = a.PlaceOrder(ctx, out.Slug, customer, uniq("k"), app.PlaceOrderInput{QuoteID: q2.ID, CustomerName: "Ann"})
	wantCode(t, err, "STORE_OPENING_SOON")
	for i := 1; i < app.TryDailyLimit; i++ {
		_, err = a.NewTryLink(ctx, out.BranchID, owner)
		noErr(t, err)
	}
	_, err = a.NewTryLink(ctx, out.BranchID, owner)
	wantCode(t, err, "TRY_LIMIT")

	// the mall leaves the store out until it opens
	listing, err := a.MallListing(ctx, out.BranchID)
	noErr(t, err)
	if listing.Opened {
		t.Fatal("listing says opened")
	}

	// opening it once the opening guide's steps are done: customers order,
	// the link to try is gone (§6.2)
	_, err = a.OpenStore(ctx, out.BranchID, false, owner)
	wantCode(t, err, "STEPS_LEFT")
	readyToOpen(t, out.BranchID, 1)
	opened, err := a.OpenStore(ctx, out.BranchID, false, owner)
	noErr(t, err)
	if opened.Preparing || opened.OpenedAt == nil || opened.TryToken != "" {
		t.Fatalf("opened %+v", opened)
	}
	b, err = a.BranchByID(ctx, out.BranchID)
	noErr(t, err)
	if b.Preparing || a.TryOK(b, fresh.TryToken) {
		t.Fatal("still getting ready")
	}
	var listed bool
	noErr(t, a.DB.QueryRow(ctx, `SELECT mall_listed FROM branches WHERE id=$1`, out.BranchID).Scan(&listed))
	if listed {
		t.Fatal("asked not to be in the mall")
	}
	q3, err := a.CreateQuote(ctx, out.Slug, app.QuoteInput{ServiceType: "pickup", Items: cart}, customer)
	noErr(t, err)
	p3, err := a.PlaceOrder(ctx, out.Slug, customer, uniq("k"), app.PlaceOrderInput{QuoteID: q3.ID, CustomerName: "Ann"})
	noErr(t, err)
	checked(t, "开业后下单", p3.OrderID)
	_, err = a.NewTryLink(ctx, out.BranchID, owner)
	wantCode(t, err, "STORE_OPEN")
	// opening again changes nothing
	_, err = a.OpenStore(ctx, out.BranchID, true, owner)
	noErr(t, err)
	noErr(t, a.DB.QueryRow(ctx, `SELECT mall_listed FROM branches WHERE id=$1`, out.BranchID).Scan(&listed))
	if listed {
		t.Fatal("opening an open store changed it")
	}
}

func TestPreparingStoreTableAndQueue(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	out, _ := openSignupStore(t)
	owner := app.Actor{Type: "staff", ID: out.User.ID}
	tbl, err := a.SaveTable(ctx, out.BranchID, 0, app.TableInput{Name: "A1", Active: true})
	noErr(t, err)
	// staff open tables while the store gets ready; guests do not order there yet
	_, err = a.OpenTable(ctx, tbl, 2, nil, owner)
	noErr(t, err)
	tables, err := a.ListTables(ctx, out.BranchID)
	noErr(t, err)
	_, err = a.ExchangeTableCode(ctx, tables[0].QRToken)
	wantCode(t, err, "STORE_OPENING_SOON")
	set, err := a.QueueSettings(ctx, out.BranchID)
	noErr(t, err)
	set.Restaurant = true
	_, err = a.SaveQueueSettings(ctx, out.BranchID, set, owner)
	noErr(t, err)
	_, err = a.TakeTicket(ctx, out.BranchID, app.TakeTicketInput{People: 2, Source: "qr"}, app.Actor{Type: "customer"})
	wantCode(t, err, "STORE_OPENING_SOON")
	pub, err := a.PublicQueue(ctx, out.Slug)
	noErr(t, err)
	if !pub.Preparing {
		t.Fatal("the queue page does not say the store is getting ready")
	}
	readyToOpen(t, out.BranchID, 1)
	_, err = a.OpenStore(ctx, out.BranchID, true, owner)
	noErr(t, err)
	_, err = a.ExchangeTableCode(ctx, tables[0].QRToken)
	noErr(t, err)
}

func TestPlatformStoreOpensAtOnce(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, true)
	b, err := a.BranchByID(ctx, s.branchID)
	noErr(t, err)
	if b.Preparing || b.OpenedAt == nil {
		t.Fatalf("platform store %+v", b)
	}
	// unless the platform lets the owner go through the guide (§6.3)
	m, err := a.CreateMerchant(ctx, app.NewMerchant{MerchantName: "G", BranchName: "G", Slug: uniq("g"), SelfGuide: true,
		Owner: app.NewUser{Username: uniq("go"), Password: "password1", DisplayName: "O"}})
	noErr(t, err)
	b, err = a.BranchByID(ctx, m.BranchID)
	noErr(t, err)
	if !b.Preparing {
		t.Fatal("self_guide store is open")
	}
	l, err := a.ListMerchants(ctx, app.MerchantFilter{Kind: "preparing", Q: "G"})
	noErr(t, err)
	found := false
	for _, r := range l.Items {
		if r.ID == m.MerchantID {
			found = r.Preparing && r.Source == "platform"
		}
	}
	if !found {
		t.Fatalf("not listed as preparing: %+v", l.Items)
	}
}

func TestResetPasswordAndBindPhone(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	phone := signupPhone()
	out := signup(t, signupInput(phone))
	token2, _, err := a.LoginTo(ctx, phone, "password1", app.EntryOffice)
	noErr(t, err)

	// a number without an account is told so before a code is sent
	_, err = a.PasswordResetOTP(ctx, signupPhone(), "")
	wantCode(t, err, "PHONE_UNKNOWN")
	_, err = a.DB.Exec(ctx, `UPDATE phone_verifications SET created_at = created_at - interval '2 minutes' WHERE phone=$1`, phone)
	noErr(t, err)
	code, err := a.PasswordResetOTP(ctx, phone, "")
	noErr(t, err)
	_, err = a.ResetPassword(ctx, phone, code, "short")
	wantCode(t, err, "VALIDATION")
	name, err := a.ResetPassword(ctx, phone, code, "password2")
	noErr(t, err)
	if name != out.User.Username {
		t.Fatalf("username %q", name)
	}
	// every sign-in ended
	for _, tok := range []string{out.Token, token2} {
		if _, err := a.UserBySession(ctx, tok); err == nil {
			t.Fatal("a session survived the new password")
		}
	}
	_, _, err = a.LoginTo(ctx, phone, "password1", app.EntryOffice)
	wantCode(t, err, "BAD_CREDENTIALS")
	_, _, err = a.LoginTo(ctx, phone, "password2", app.EntryOffice)
	noErr(t, err)
	// the code is used up
	_, err = a.ResetPassword(ctx, phone, code, "password3")
	wantCode(t, err, "OTP_INVALID")

	// an owner the platform made adds a number, then signs in with it
	s := newStore(t, true)
	var ownerID int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, s.ownerName).Scan(&ownerID))
	mine := signupPhone()
	bcode, err := a.BindPhoneOTP(ctx, ownerID, mine, "")
	noErr(t, err)
	_, err = a.BindPhone(ctx, ownerID, mine, "000000x", "password1")
	wantCode(t, err, "OTP_INVALID")
	// a sign-in left open cannot put a number on the account (H1): the
	// password is asked for, and a wrong one leaves the code unused
	_, err = a.BindPhone(ctx, ownerID, mine, bcode, "")
	wantCode(t, err, "BAD_PASSWORD")
	_, err = a.BindPhone(ctx, ownerID, mine, bcode, "password9")
	wantCode(t, err, "BAD_PASSWORD")
	got, err := a.BindPhone(ctx, ownerID, mine, bcode, "password1")
	noErr(t, err)
	if got != mine {
		t.Fatalf("bound %q", got)
	}
	// changing it to another number asks for the password too
	other := signupPhone()
	ocode, err := a.BindPhoneOTP(ctx, ownerID, other, "")
	noErr(t, err)
	_, err = a.BindPhone(ctx, ownerID, other, ocode, "wrong")
	wantCode(t, err, "BAD_PASSWORD")
	var now string
	noErr(t, a.DB.QueryRow(ctx, `SELECT phone FROM users WHERE id=$1`, ownerID).Scan(&now))
	if now != mine {
		t.Fatalf("the number became %q without the password", now)
	}
	_, u, err := a.LoginTo(ctx, mine, "password1", app.EntryOffice)
	noErr(t, err)
	if u.ID != ownerID {
		t.Fatalf("signed in as %d", u.ID)
	}
	// nobody else can take a number that is already someone's
	_, err = a.BindPhoneOTP(ctx, out.User.ID, mine, "")
	wantCode(t, err, "PHONE_TAKEN")
	_, err = a.SignupOTP(ctx, mine, "", "")
	wantCode(t, err, "PHONE_REGISTERED")
}

func TestTimezoneOf(t *testing.T) {
	cases := []struct {
		cc       string
		lat, lng float64
		want     string
	}{
		{"PH", 14.6, 121.0, "Asia/Manila"},
		{"TH", 13.75, 100.5, "Asia/Bangkok"},
		{"US", 40.7, -74.0, "America/New_York"},
		{"US", 34.05, -118.24, "America/Los_Angeles"},
		{"US", 41.88, -87.63, "America/Chicago"},
		{"US", 21.3, -157.86, "Pacific/Honolulu"},
		{"AU", -33.87, 151.21, "Australia/Sydney"},
		{"AU", -31.95, 115.86, "Australia/Perth"},
		{"AU", -27.47, 153.03, "Australia/Brisbane"},
		{"ID", -6.2, 106.8, "Asia/Jakarta"},
		{"ID", -8.65, 115.22, "Asia/Makassar"},
		{"CA", 43.65, -79.38, "America/Toronto"},
		{"CA", 49.28, -123.12, "America/Vancouver"},
		{"BR", -23.55, -46.63, "America/Sao_Paulo"},
		{"RU", 55.75, 37.62, "Europe/Moscow"},
		{"MX", 19.43, -99.13, "America/Mexico_City"},
		{"ZZ", 0, 120, "Etc/GMT-8"},
		{"ZZ", 0, -75, "Etc/GMT+5"},
	}
	for _, c := range cases {
		got := app.TimezoneOf(c.cc, c.lat, c.lng)
		if got != c.want {
			t.Errorf("TimezoneOf(%s, %v, %v) = %s, want %s", c.cc, c.lat, c.lng, got, c.want)
		}
		if _, err := time.LoadLocation(got); err != nil {
			t.Errorf("%s: %v", got, err)
		}
	}
}
