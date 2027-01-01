package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/db"
	"github.com/brianabc121/waimai/internal/httpapi"
	"github.com/brianabc121/waimai/internal/storage"
	"golang.org/x/crypto/bcrypt"
)

var (
	a       *app.App
	server  *httptest.Server
	metrics *app.Metrics
	dbURL   string
	// httpSrv is the server behind server, for the open API's switches.
	httpSrv *httpapi.Server
)

func TestMain(m *testing.M) {
	dbURL = os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		fmt.Println("TEST_DATABASE_URL not set; skipping HTTP tests")
		return
	}
	// accounts made here need no real strength (app.PasswordCost)
	app.PasswordCost = bcrypt.MinCost
	// the exchange-rate page never reads the real source in tests (docs/EXCHANGE_RATE_DESIGN.md §11.1)
	os.Setenv("FX_SOURCE", "stub")
	ctx, cancel := context.WithCancel(context.Background())
	if err := db.Migrate(ctx, dbURL); err != nil {
		panic(err)
	}
	pool, err := db.Connect(ctx, dbURL)
	if err != nil {
		panic(err)
	}
	a = app.New(pool, "test-secret")
	a.OTPDevEcho = true
	hub := httpapi.NewHub()
	go hub.Listen(ctx, dbURL)
	srv := httpapi.NewServer(a, config.Config{}, hub)
	httpSrv = srv
	metrics = a.NewMetrics(log.Printf)
	srv.Metrics = metrics
	// every answer of the stable API is taken apart into its fields on the
	// way out (open_shapes_test.go)
	router := srv.Router()
	shapes.routes = srv.OpenRouteList()
	server = httptest.NewServer(shapes.recording(router))
	code := m.Run()
	if bad := shapes.check(); code == 0 && len(bad) > 0 {
		fmt.Printf("FAIL: the stable API's answers and %s part ways (docs/OPEN_API_DESIGN.md §6.4):\n  %s\n", shapesFile, strings.Join(bad, "\n  "))
		code = 1
	}
	server.CloseClientConnections()
	server.Close()
	cancel()
	pool.Close()
	os.Exit(code)
}

// client is a tiny cookie-keeping API client.
// Each client pretends to come from its own address (the test server trusts
// loopback as a proxy), so the per-IP rate limits do not trip across tests.
type client struct {
	t       *testing.T
	cookies map[string]string
	ip      string
}

func newClient(t *testing.T) *client {
	n++
	return &client{t: t, cookies: map[string]string{}, ip: fmt.Sprintf("203.0.%d.%d", n/250, n%250+1)}
}

func (c *client) do(method, path string, body any, headers ...string) (int, map[string]any) {
	c.t.Helper()
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, server.URL+"/api/v1"+path, rd)
	req.Header.Set("X-Requested-With", "test")
	req.Header.Set("X-Forwarded-For", c.ip)
	for i := 0; i+1 < len(headers); i += 2 {
		if headers[i] == "Host" {
			req.Host = headers[i+1]
			continue
		}
		if headers[i+1] == "" {
			req.Header.Del(headers[i])
		} else {
			req.Header.Set(headers[i], headers[i+1])
		}
	}
	for k, v := range c.cookies {
		req.AddCookie(&http.Cookie{Name: k, Value: v})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	for _, ck := range resp.Cookies() {
		c.cookies[ck.Name] = ck.Value
	}
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func errCode(out map[string]any) string {
	e, _ := out["error"].(map[string]any)
	s, _ := e["code"].(string)
	return s
}

func (c *client) want(status int, code string, method, path string, body any, headers ...string) map[string]any {
	c.t.Helper()
	st, out := c.do(method, path, body, headers...)
	if st != status || errCode(out) != code {
		c.t.Fatalf("%s %s: want %d %q, got %d %q (%v)", method, path, status, code, st, errCode(out), out)
	}
	return out
}

type fixture struct {
	slug                           string
	branchID, zoneID               int64
	itemID                         int64
	owner, cashier, kitchen, rider string
	riderID                        int64
}

var n int

func uniq(p string) string {
	n++
	return fmt.Sprintf("%s%d-%d", p, time.Now().UnixNano()%1e9, n)
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	f := &fixture{slug: uniq("h"), owner: uniq("o"), cashier: uniq("c"), kitchen: uniq("k"), rider: uniq("r")}
	m, err := a.CreateMerchant(ctx, app.NewMerchant{MerchantName: "H", BranchName: "H", Slug: f.slug,
		Owner: app.NewUser{Username: f.owner, Password: "password1", DisplayName: "O"}})
	if err != nil {
		t.Fatal(err)
	}
	f.branchID = m.BranchID
	// These tests price a delivery by a zone named in the request, as a platform without a map does.
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET zone_mode='list' WHERE id=$1`, f.branchID); err != nil {
		t.Fatal(err)
	}
	f.zoneID, _ = a.SaveZone(ctx, f.branchID, 0, app.ZoneInput{Name: "Z", Fee: 5000, Active: true})
	cat, _ := a.SaveCategory(ctx, f.branchID, 0, app.CategoryInput{Name: "C"})
	f.itemID, err = a.SaveItem(ctx, f.branchID, 0, app.ItemInput{CategoryID: cat, Name: "tea", Price: 6900,
		NeedsPrep: true, Published: true, DeliveryAvailable: true, PickupAvailable: true})
	if err != nil {
		t.Fatal(err)
	}
	for user, role := range map[string]string{f.cashier: "cashier", f.kitchen: "kitchen", f.rider: "rider"} {
		id, err := a.CreateStaff(ctx, f.branchID, app.NewUser{Username: user, Password: "password1", DisplayName: role, Role: role})
		if err != nil {
			t.Fatal(err)
		}
		if role == "rider" {
			f.riderID = id
		}
	}
	return f
}

// plazaCity puts the fixture's store in a new city of country cc and makes
// the plaza's city of it, as the platform's list of cities does
// (app.AdminPlazas). A test that needs a city of the plaza makes its own:
// on a new database there is none.
func (f *fixture) plazaCity(t *testing.T, cc string) (city string, plazaID int64) {
	t.Helper()
	ctx := context.Background()
	city = uniq("City")
	if _, err := a.DB.Exec(ctx, `UPDATE branches SET country_code=$2, province='P', city=$3 WHERE id=$1`, f.branchID, cc, city); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AdminPlazas(ctx); err != nil {
		t.Fatal(err)
	}
	if err := a.DB.QueryRow(ctx, `SELECT plaza_id FROM plaza_cities WHERE country_code=$1 AND province='P' AND city=$2`, cc, city).Scan(&plazaID); err != nil {
		t.Fatal(err)
	}
	return city, plazaID
}

func login(t *testing.T, user string) *client {
	t.Helper()
	c := newClient(t)
	c.want(200, "", "POST", "/auth/login", map[string]string{"username": user, "password": "password1"})
	return c
}

// verifiedCustomer goes through the OTP flow over HTTP.
// newPhone is a customer's number no other call of this run got: a code may
// be asked for a number once a minute (OTP_WAIT), and numbers made from the
// clock alone met now and then (TestOpenMoneyWrites on CI, 2026-12-23). They
// start where the clock says, so that a run after another on the same
// database does not ask for the last run's numbers again. Their last 8
// digits never start with 0: typed alone, "00080474" reads as the
// international prefix and 5 digits, and the search by a number's ending
// answered PHONE_WHOLE where the test waited for nothing found, one run in
// a hundred (TestReview4985AdminFindsByWholePhone, 2026-12-24).
func newPhone() string {
	phoneSeq++
	return fmt.Sprintf("+6392%08d", 1e7+(phoneStart+phoneSeq)%9e7)
}

var phoneStart, phoneSeq = time.Now().UnixNano() / 1e3 % 1e8, int64(0)

func verifiedCustomer(t *testing.T) *client {
	t.Helper()
	c := newClient(t)
	phone := newPhone()
	out := c.want(200, "", "POST", "/otp/request", map[string]string{"phone": phone})
	c.want(200, "", "POST", "/otp/verify", map[string]string{"phone": phone, "code": out["dev_code"].(string)})
	return c
}

// placedID is our running number of the order a customer just placed: they
// get its order number only (docs/ORDER_NO_DESIGN.md §5.2), the tests act on
// it as the store.
// orderNo is an order's number (订单编号): how the open API, its webhooks
// and the delivery platforms name it (docs/ORDER_NO_DESIGN.md §5.2).
func orderNo(t *testing.T, id int64) string {
	t.Helper()
	var no string
	if err := a.DB.QueryRow(context.Background(), `SELECT order_no FROM orders WHERE id=$1`, id).Scan(&no); err != nil {
		t.Fatalf("order %d: %v", id, err)
	}
	return no
}

// openOrderID is our id of the order the open API names by its number.
func openOrderID(t *testing.T, no any) int64 {
	t.Helper()
	var id int64
	if err := a.DB.QueryRow(context.Background(), `SELECT id FROM orders WHERE order_no=$1`, no).Scan(&id); err != nil {
		t.Fatalf("no order numbered %v: %v", no, err)
	}
	return id
}

func placedID(t *testing.T, out map[string]any) int64 {
	t.Helper()
	if _, ok := out["order_id"]; ok {
		t.Fatalf("the customer got our running number of the order: %v", out)
	}
	var id int64
	if err := a.DB.QueryRow(context.Background(), `SELECT id FROM orders WHERE order_no=$1`, out["order_no"]).Scan(&id); err != nil {
		t.Fatalf("order %v: %v", out["order_no"], err)
	}
	return id
}

func (f *fixture) order(t *testing.T, c *client) (id int64, token string) {
	t.Helper()
	q := c.want(200, "", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "delivery",
		"zone_id": f.zoneID, "items": []map[string]any{{"item_id": f.itemID, "qty": 1}}})
	out := c.want(200, "", "POST", "/stores/"+f.slug+"/orders", map[string]any{"quote_id": q["id"],
		"customer_name": "Ann", "address_line": "1 Main"}, "Idempotency-Key", uniq("key"))
	return placedID(t, out), out["access_token"].(string)
}

func TestCustomerMustVerifyPhone(t *testing.T) {
	f := newFixture(t)
	anon := newClient(t)
	sf := anon.want(200, "", "GET", "/stores/"+f.slug, nil)
	if sf["branch"] == nil || len(sf["categories"].([]any)) != 1 {
		t.Fatalf("storefront: %v", sf)
	}
	q := anon.want(200, "", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "delivery",
		"zone_id": f.zoneID, "items": []map[string]any{{"item_id": f.itemID, "qty": 1}}})
	body := map[string]any{"quote_id": q["id"], "customer_name": "Ann", "address_line": "1 Main"}
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", "/stores/"+f.slug+"/orders", body, "Idempotency-Key", "k1")

	cust := verifiedCustomer(t)
	cust.want(422, "VALIDATION", "POST", "/stores/"+f.slug+"/orders", body) // no idempotency key
	cust.want(403, "CSRF", "POST", "/stores/"+f.slug+"/orders", body, "X-Requested-With", "")
	key := uniq("key")
	first := cust.want(200, "", "POST", "/stores/"+f.slug+"/orders", body, "Idempotency-Key", key)
	again := cust.want(200, "", "POST", "/stores/"+f.slug+"/orders", body, "Idempotency-Key", key)
	if first["order_no"] != again["order_no"] || first["access_token"] != again["access_token"] {
		t.Fatal("retry with the same key must return the same order")
	}

	// the order number alone does not open the order; the token does
	anon.want(404, "NOT_FOUND", "GET", "/customer/orders/"+first["public_no"].(string), nil)
	o := anon.want(200, "", "GET", "/customer/orders/"+first["access_token"].(string), nil)
	if o["display_status"] != "pending_acceptance" || o["cash"] != nil {
		t.Fatalf("customer view: %v", o)
	}
	o = anon.want(200, "", "POST", "/customer/orders/"+first["access_token"].(string)+"/cancel", nil)
	if o["display_status"] != "cancelled" {
		t.Fatalf("cancel: %v", o["display_status"])
	}
}

func TestCustomerAccount(t *testing.T) {
	f := newFixture(t)
	anon := newClient(t)
	if s := anon.want(200, "", "GET", "/customer/session", nil); s["verified"] != false {
		t.Fatalf("anonymous session: %v", s)
	}
	anon.want(422, "PHONE_TOO_SHORT", "POST", "/otp/request", map[string]string{"phone": "+86 138 0013 800"})

	cust := verifiedCustomer(t)
	s := cust.want(200, "", "GET", "/customer/session", nil)
	if s["verified"] != true || s["customer_id"].(float64) == 0 {
		t.Fatalf("session: %v", s)
	}
	// an order belongs to the account that placed it
	id, _ := f.order(t, cust)
	var owner int64
	if err := a.DB.QueryRow(context.Background(), `SELECT COALESCE(customer_id, 0) FROM orders WHERE id=$1`, id).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	if float64(owner) != s["customer_id"].(float64) {
		t.Fatalf("order belongs to customer %d, session is %v", owner, s["customer_id"])
	}
	cust.want(200, "", "POST", "/customer/logout", nil)
	if s := cust.want(200, "", "GET", "/customer/session", nil); s["verified"] != false {
		t.Fatalf("after logout: %v", s)
	}
	q := cust.want(200, "", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "delivery",
		"zone_id": f.zoneID, "items": []map[string]any{{"item_id": f.itemID, "qty": 1}}})
	cust.want(403, "PHONE_NOT_VERIFIED", "POST", "/stores/"+f.slug+"/orders", map[string]any{"quote_id": q["id"],
		"customer_name": "Ann", "address_line": "1 Main"}, "Idempotency-Key", uniq("key"))
}

func TestTenantIsolationAndRoles(t *testing.T) {
	f1, f2 := newFixture(t), newFixture(t)
	cust := verifiedCustomer(t)
	orderID, _ := f1.order(t, cust)
	oid := fmt.Sprint(orderID)
	b1, b2 := fmt.Sprint(f1.branchID), fmt.Sprint(f2.branchID)

	newClient(t).want(401, "UNAUTHENTICATED", "GET", "/merchant/branches/"+b1+"/orders", nil)

	owner1, owner2 := login(t, f1.owner), login(t, f2.owner)
	list := owner1.want(200, "", "GET", "/merchant/branches/"+b1+"/orders", nil)
	if len(list["orders"].([]any)) != 1 {
		t.Fatalf("owner1 orders: %v", list)
	}
	// another merchant: every door looks like "not found"
	owner2.want(404, "NOT_FOUND", "GET", "/merchant/branches/"+b1+"/orders", nil)
	owner2.want(404, "NOT_FOUND", "GET", "/merchant/orders/"+oid, nil)
	owner2.want(404, "NOT_FOUND", "POST", "/merchant/orders/"+oid+"/accept", map[string]any{})
	owner2.want(404, "NOT_FOUND", "GET", "/merchant/branches/"+b1+"/menu", nil)
	owner2.want(404, "NOT_FOUND", "GET", "/merchant/branches/"+b1+"/events", nil)
	owner2.want(404, "NOT_FOUND", "GET", "/kitchen/branches/"+b1+"/board", nil)
	owner2.want(404, "NOT_FOUND", "PUT", "/merchant/branches/"+b1+"/items/"+fmt.Sprint(f1.itemID), map[string]any{"name": "x"})
	// an item id from store 1 cannot be edited through store 2's branch
	owner2.want(404, "NOT_FOUND", "PATCH", "/merchant/branches/"+b2+"/items/"+fmt.Sprint(f1.itemID), map[string]any{"sold_out": true})
	owner2.want(401, "UNAUTHENTICATED", "GET", "/admin/merchants", nil)

	// roles inside one store
	cashier, kitchen, rider := login(t, f1.cashier), login(t, f1.kitchen), login(t, f1.rider)
	kitchen.want(403, "FORBIDDEN", "POST", "/merchant/orders/"+oid+"/accept", map[string]any{})
	cashier.want(403, "FORBIDDEN", "PUT", "/merchant/branches/"+b1+"/settings", map[string]any{})
	cashier.want(403, "FORBIDDEN", "GET", "/merchant/branches/"+b1+"/cash-collections", nil)
	rider.want(403, "FORBIDDEN", "GET", "/merchant/branches/"+b1+"/orders", nil)
	rider.want(403, "FORBIDDEN", "GET", "/kitchen/branches/"+b1+"/board", nil)

	o := cashier.want(200, "", "POST", "/merchant/orders/"+oid+"/accept", map[string]any{"expected_version": 1})
	cashier.want(409, "INVALID_STATE", "POST", "/merchant/orders/"+oid+"/accept", map[string]any{"expected_version": 1})
	itemID := fmt.Sprint(int64(o["items"].([]any)[0].(map[string]any)["id"].(float64)))

	// cooking progress: the desk sees it and can rush a dish; the kitchen and riders cannot open it
	prog := cashier.want(200, "", "GET", "/merchant/branches/"+b1+"/progress", nil)
	if po := prog["orders"].([]any)[0].(map[string]any); po["customer_phone"] != "" || prog["target_minutes"].(float64) != 15 {
		t.Fatalf("progress: %v", prog)
	}
	cashier.want(200, "", "GET", "/merchant/branches/"+b1+"/progress/done", nil)
	cashier.want(422, "VALIDATION", "GET", "/merchant/branches/"+b1+"/progress/done?date=x", nil)
	kitchen.want(403, "FORBIDDEN", "GET", "/merchant/branches/"+b1+"/progress", nil)
	rider.want(403, "FORBIDDEN", "GET", "/merchant/branches/"+b1+"/progress", nil)
	owner2.want(404, "NOT_FOUND", "GET", "/merchant/branches/"+b1+"/progress", nil)
	owner2.want(404, "NOT_FOUND", "POST", "/merchant/order-items/"+itemID+"/rush", nil)
	kitchen.want(403, "FORBIDDEN", "POST", "/merchant/order-items/"+itemID+"/rush", nil)
	rushed := cashier.want(200, "", "POST", "/merchant/order-items/"+itemID+"/rush", nil)
	if rushed["items"].([]any)[0].(map[string]any)["rush_at"] == nil {
		t.Fatalf("not rushed: %v", rushed)
	}

	// kitchen sees dishes but not the customer's phone or address
	board := kitchen.want(200, "", "GET", "/kitchen/branches/"+b1+"/board", nil)
	if _, ok := board["riders_in"].([]any); !ok {
		t.Fatalf("the board says which riders are at the store (KS25): %v", board["riders_in"])
	}
	ko := board["orders"].([]any)[0].(map[string]any)
	if ko["customer_phone"] != "" || ko["address_line"] != "" {
		t.Fatalf("kitchen board leaks contact details: %v", ko)
	}
	// docs/CODE_REVIEW_FIX_PLAN.md H02: nor how else to reach them, where they are or what they paid
	leaks := func(step string, ko map[string]any) {
		t.Helper()
		for _, k := range []string{"customer_phone", "contact_phone", "contact_wechat", "contact_whatsapp", "address_line", "address_unit", "address_note"} {
			if ko[k] != "" {
				t.Fatalf("%s leaks %s: %v", step, k, ko[k])
			}
		}
		if ko["dest_lat"] != nil || ko["dest_lng"] != nil || ko["cash"] != nil || ko["totals"].(map[string]any)["total"].(float64) != 0 {
			t.Fatalf("%s leaks the pin or the money: %v", step, ko)
		}
		if len(ko["items"].([]any)) == 0 {
			t.Fatalf("%s lost the dishes", step)
		}
	}
	leaks("the board", ko)
	// the whole order is for the desk: not for a station, not for a rider it is not assigned to
	kitchen.want(403, "FORBIDDEN", "GET", "/merchant/orders/"+oid, nil)
	rider.want(403, "FORBIDDEN", "GET", "/merchant/orders/"+oid, nil)
	owner2.want(404, "NOT_FOUND", "GET", "/merchant/orders/"+oid, nil)
	if full := cashier.want(200, "", "GET", "/merchant/orders/"+oid, nil); full["customer_phone"] == "" || full["totals"].(map[string]any)["total"].(float64) == 0 {
		t.Fatalf("the desk's order lost its details: %v", full)
	}
	// a ticket's 做好 on the kitchen screen (docs/KITCHEN_SCREEN_DESIGN.md KS11): the store's kitchen
	// only, under the manifest it read
	itemNum := o["items"].([]any)[0].(map[string]any)["id"]
	lines := func(v any) map[string]any { return map[string]any{"items": []any{itemNum}, "manifest_version": v} }
	owner2.want(404, "NOT_FOUND", "POST", "/kitchen/orders/"+oid+"/ready-lines", lines(o["manifest_version"]))
	rider.want(403, "FORBIDDEN", "POST", "/kitchen/orders/"+oid+"/ready-lines", lines(o["manifest_version"]))
	kitchen.want(409, "MANIFEST_CHANGED", "POST", "/kitchen/orders/"+oid+"/ready-lines", lines(o["manifest_version"].(float64)+1))
	kitchen.want(422, "VALIDATION", "POST", "/kitchen/orders/"+oid+"/ready-lines", map[string]any{"items": []any{}, "manifest_version": o["manifest_version"]})
	o = kitchen.want(200, "", "POST", "/kitchen/orders/"+oid+"/ready-lines?via=board", lines(o["manifest_version"]))
	leaks("a ticket's 做好", o)
	if it := o["items"].([]any)[0].(map[string]any); it["prep_status"] != "ready" {
		t.Fatalf("ready-lines: %v", it)
	}
	owner2.want(404, "NOT_FOUND", "POST", "/kitchen/items/"+itemID+"/ready", nil)
	o = kitchen.want(200, "", "POST", "/kitchen/items/"+itemID+"/ready", nil)
	leaks("marking a dish ready", o)
	o = kitchen.want(200, "", "POST", "/kitchen/orders/"+oid+"/pack",
		map[string]any{"bags": 1, "manifest_version": o["manifest_version"]})
	leaks("packing", o)

	// rider sees nothing until assigned
	tasks := rider.want(200, "", "GET", "/rider/tasks", nil)
	if len(tasks["tasks"].([]any)) != 0 {
		t.Fatal("unassigned rider must have no tasks")
	}
	o = cashier.want(200, "", "POST", "/merchant/orders/"+oid+"/assign-rider", map[string]any{"rider_id": f1.riderID})
	taskID := fmt.Sprint(int64(o["delivery"].(map[string]any)["id"].(float64)))
	// a rider from another store cannot touch the task
	rider2 := login(t, f2.rider)
	rider2.want(404, "NOT_ASSIGNED", "POST", "/rider/tasks/"+taskID+"/pickup", nil)
	// assigning a rider from another store is refused
	cashier.want(422, "VALIDATION", "POST", "/merchant/orders/"+oid+"/assign-rider", map[string]any{"rider_id": f2.riderID})

	// the ticket is checked before it leaves (docs/HANDOFF_CHECK_DESIGN.md): the rider's phone
	// does not show the last 3 digits of the number before then (Q7)
	no := o["order_no"].(string)
	mine := rider.want(200, "", "GET", "/rider/tasks", nil)["tasks"].([]any)[0].(map[string]any)
	if chk, _ := mine["check"].(map[string]any); mine["order_no"] != "" || chk == nil || chk["no_head"] != no[:17] || mine["address_line"] != "" || mine["customer_phone"] != "" {
		t.Fatalf("the rider's task at the counter: %v %v", mine["order_no"], mine["check"])
	}
	rider.want(409, "CHECK_REQUIRED", "POST", "/rider/tasks/"+taskID+"/pickup", nil)
	wrong := fmt.Sprintf("%03d", (mustAtoi(t, no[17:])+1)%1000)
	if r := rider.want(200, "", "POST", "/rider/check", map[string]any{"digits": wrong}); r["ok"] != false || r["fails"] != 1.0 {
		t.Fatalf("wrong digits: %v", r)
	}
	rider.want(422, "CHECK_DIGITS", "POST", "/rider/check", map[string]any{"digits": "12"})
	rider2.want(404, "NOT_ASSIGNED", "POST", "/rider/tasks/"+taskID+"/check", map[string]any{"digits": no[17:]})
	if r := rider.want(200, "", "POST", "/rider/tasks/"+taskID+"/check", map[string]any{"digits": no[17:]}); r["ok"] != true {
		t.Fatalf("right digits: %v", r)
	}
	// the right digits are the leaving (docs/RIDER_VERIFY_DESIGN.md); an app of before, which
	// starts the delivery after them, is told the same again
	if gone := rider.want(200, "", "GET", "/rider/tasks", nil)["tasks"].([]any)[0].(map[string]any); gone["order_no"] != no || gone["check"] != nil || gone["address_line"] == "" {
		t.Fatalf("the right digits and not on the way: %v", gone)
	}
	if out := rider.want(200, "", "POST", "/rider/tasks/"+taskID+"/pickup", nil); out["order_no"] != no || out["check"] != nil {
		t.Fatalf("on the way the number is whole again: %v %v", out["order_no"], out["check"])
	}
	total := o["totals"].(map[string]any)["total"]
	// the rider's page says what it showed to collect (docs/CASH_CHANGE_DESIGN.md §4.4): none is an
	// out-of-date app, another amount is refused and nothing is recorded
	rider.want(422, "UPDATE_APP", "POST", "/rider/tasks/"+taskID+"/deliver", map[string]any{"collected_amount": total})
	changed := rider.want(409, "AMOUNT_CHANGED", "POST", "/rider/tasks/"+taskID+"/deliver",
		map[string]any{"collected_amount": total, "expect_due": total.(float64) + 100})
	if d := changed["error"].(map[string]any)["details"].(map[string]any); d["due"] != total {
		t.Fatalf("amount changed: %v", d)
	}
	done := rider.want(200, "", "POST", "/rider/tasks/"+taskID+"/deliver", map[string]any{"collected_amount": total, "expect_due": total})
	if done["display_status"] != "delivered" || done["customer_phone"] != "" {
		t.Fatalf("rider view after delivery: %v %v", done["display_status"], done["customer_phone"])
	}
	cash := owner1.want(200, "", "GET", "/merchant/branches/"+b1+"/cash-collections", nil)
	cid := fmt.Sprint(int64(cash["collections"].([]any)[0].(map[string]any)["id"].(float64)))
	owner2.want(404, "NOT_FOUND", "POST", "/merchant/cash-collections/"+cid+"/reconcile", map[string]any{"amount_returned": total})
	rec := owner1.want(200, "", "POST", "/merchant/cash-collections/"+cid+"/reconcile", map[string]any{"amount_returned": total})
	if rec["reconcile_status"] != "reconciled" {
		t.Fatalf("reconcile: %v", rec)
	}

	// a disabled account loses access at once
	owner1.want(200, "", "PATCH", "/merchant/branches/"+b1+"/staff/"+fmt.Sprint(f1.riderID), map[string]any{"active": false})
	rider.want(401, "UNAUTHENTICATED", "GET", "/rider/tasks", nil)
}

func TestLoginRateLimit(t *testing.T) {
	c := newClient(t)
	limited := false
	name := uniq("nobody")
	for i := 0; i < 15; i++ {
		st, out := c.do("POST", "/auth/login", map[string]string{"username": name, "password": "x"})
		if st == 429 && errCode(out) == "RATE_LIMITED" {
			limited = true
			break
		}
	}
	if !limited {
		t.Fatal("repeated logins from one address should be rate limited")
	}
}

func TestLoginAndAdmin(t *testing.T) {
	f := newFixture(t)
	c := newClient(t)
	c.want(401, "BAD_CREDENTIALS", "POST", "/auth/login", map[string]string{"username": f.owner, "password": "wrong-password"})
	c.want(401, "BAD_CREDENTIALS", "POST", "/auth/login", map[string]string{"username": uniq("nobody"), "password": "password1"})

	if err := a.EnsurePlatformAdmin(context.Background(), "admin-test", "password1"); err != nil {
		t.Fatal(err)
	}
	admin := adminLogin(t, "admin-test")
	slug := uniq("new")
	body := map[string]any{"merchant_name": "N", "branch_name": "N", "slug": slug,
		"owner": map[string]any{"username": uniq("no"), "password": "password1", "display_name": "N"}}
	admin.want(200, "", "POST", "/admin/merchants", body)
	admin.want(409, "SLUG_TAKEN", "POST", "/admin/merchants", body)
	admin.want(200, "", "POST", "/admin/auth/logout", nil)
	admin.want(401, "UNAUTHENTICATED", "GET", "/admin/merchants", nil)
}

// TestSSE checks that an order change reaches the branch stream and that
// another merchant's stream stays quiet.
func TestSSE(t *testing.T) {
	f1, f2 := newFixture(t), newFixture(t)
	owner1, owner2 := login(t, f1.owner), login(t, f2.owner)
	open := func(c *client, bid int64) chan string {
		req, _ := http.NewRequest("GET", fmt.Sprintf("%s/api/v1/merchant/branches/%d/events", server.URL, bid), nil)
		for k, v := range c.cookies {
			req.AddCookie(&http.Cookie{Name: k, Value: v})
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("open sse: %v %v", err, resp)
		}
		t.Cleanup(func() { resp.Body.Close() })
		ch := make(chan string, 16)
		go func() {
			buf := make([]byte, 4096)
			for {
				n, err := resp.Body.Read(buf)
				if n > 0 {
					for _, line := range strings.Split(string(buf[:n]), "\n") {
						if strings.HasPrefix(line, "event: ") {
							ch <- strings.TrimPrefix(line, "event: ")
						}
					}
				}
				if err != nil {
					return
				}
			}
		}()
		return ch
	}
	s1, s2 := open(owner1, f1.branchID), open(owner2, f2.branchID)
	wait := func(ch chan string, want string, d time.Duration) bool {
		deadline := time.After(d)
		for {
			select {
			case ev := <-ch:
				if ev == want {
					return true
				}
			case <-deadline:
				return false
			}
		}
	}
	if !wait(s1, "ready", 3*time.Second) || !wait(s2, "ready", 3*time.Second) {
		t.Fatal("stream did not open")
	}
	// open streams are counted as connections, not as requests
	if err := metrics.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	stats, err := a.APIMetrics(context.Background(), "1h")
	if err != nil {
		t.Fatal(err)
	}
	if stats.Streams.Store < 2 {
		t.Fatalf("two store streams are open, counted %d", stats.Streams.Store)
	}
	// (a stream is read: POST /posts/events, the marks of who saw a post, is
	// an ordinary request and is counted, review 5b80f72 B31-6)
	for _, r := range stats.Routes {
		if r.Method == http.MethodGet && strings.HasSuffix(r.Route, "/events") {
			t.Fatalf("an event stream was counted as a request: %+v", r)
		}
	}
	time.Sleep(300 * time.Millisecond) // let the listener settle; drain stray refreshes
	for len(s1) > 0 {
		<-s1
	}
	for len(s2) > 0 {
		<-s2
	}
	f1.order(t, verifiedCustomer(t))
	if !wait(s1, "refresh", 3*time.Second) {
		t.Fatal("branch 1 did not get a refresh hint for its new order")
	}
	if wait(s2, "refresh", 700*time.Millisecond) {
		t.Fatal("branch 2 received a hint about branch 1's order")
	}
}

func TestStationsAndFailedDeliveryOverHTTP(t *testing.T) {
	f1, f2 := newFixture(t), newFixture(t)
	b1 := fmt.Sprint(f1.branchID)
	owner, owner2 := login(t, f1.owner), login(t, f2.owner)
	cashier, kitchen, rider := login(t, f1.cashier), login(t, f1.kitchen), login(t, f1.rider)

	// only managers define stations; other merchants see nothing
	cashier.want(403, "FORBIDDEN", "POST", "/merchant/branches/"+b1+"/stations", map[string]any{"name": "Fryer", "active": true})
	owner2.want(404, "NOT_FOUND", "GET", "/merchant/branches/"+b1+"/stations", nil)
	st := owner.want(200, "", "POST", "/merchant/branches/"+b1+"/stations", map[string]any{"name": "Fryer", "active": true})
	st2 := owner.want(200, "", "POST", "/merchant/branches/"+b1+"/stations", map[string]any{"name": "Bar", "active": true})
	foreign := owner2.want(200, "", "POST", "/merchant/branches/"+fmt.Sprint(f2.branchID)+"/stations", map[string]any{"name": "X", "active": true})
	// a station of another store cannot be used here
	owner.want(422, "VALIDATION", "POST", "/merchant/branches/"+b1+"/station-assignments",
		map[string]any{"item_ids": []int64{f1.itemID}, "station_id": foreign["id"]})
	up := owner.want(200, "", "POST", "/merchant/branches/"+b1+"/station-assignments",
		map[string]any{"item_ids": []int64{f1.itemID}, "station_id": st["id"]})
	if up["updated"].(float64) != 1 {
		t.Fatalf("assign: %v", up)
	}

	cust := verifiedCustomer(t)
	orderID, token := f1.order(t, cust)
	oid := fmt.Sprint(orderID)
	o := cashier.want(200, "", "POST", "/merchant/orders/"+oid+"/accept", map[string]any{})
	it := o["items"].([]any)[0].(map[string]any)
	if it["station_name"] != "Fryer" {
		t.Fatalf("item should be routed to the fryer: %v", it)
	}
	itemID := fmt.Sprint(int64(it["id"].(float64)))
	owner2.want(404, "NOT_FOUND", "POST", "/kitchen/items/"+itemID+"/station", map[string]any{"station_id": nil})
	kitchen.want(422, "VALIDATION", "POST", "/kitchen/items/"+itemID+"/station", map[string]any{"station_id": foreign["id"]})
	o = kitchen.want(200, "", "POST", "/kitchen/items/"+itemID+"/station", map[string]any{"station_id": st2["id"]})
	if o["items"].([]any)[0].(map[string]any)["station_name"] != "Bar" {
		t.Fatalf("move: %v", o["items"])
	}
	list := kitchen.want(200, "", "GET", "/merchant/branches/"+b1+"/stations", nil)
	if n := list["stations"].([]any)[1].(map[string]any)["open_tasks"].(float64); n != 1 {
		t.Fatalf("bar should hold one open task, got %v", n)
	}

	// failed delivery: redeliver, fail again, close
	o = kitchen.want(200, "", "POST", "/kitchen/items/"+itemID+"/ready", nil)
	kitchen.want(200, "", "POST", "/kitchen/orders/"+oid+"/pack", map[string]any{"bags": 1, "manifest_version": o["manifest_version"]})
	o = cashier.want(200, "", "POST", "/merchant/orders/"+oid+"/assign-rider", map[string]any{"rider_id": f1.riderID})
	taskID := fmt.Sprint(int64(o["delivery"].(map[string]any)["id"].(float64)))
	cashier.want(409, "INVALID_STATE", "POST", "/merchant/orders/"+oid+"/redeliver", map[string]any{"rider_id": f1.riderID})
	// typed and checked on a phone without signal, checked again as it is sent (docs/HANDOFF_CHECK_DESIGN.md Q9)
	tail := o["order_no"].(string)[17:]
	rider.want(422, "CHECK_WRONG", "POST", "/rider/tasks/"+taskID+"/pickup", map[string]any{"check_digits": fmt.Sprintf("%03d", (mustAtoi(t, tail)+1)%1000)})
	rider.want(200, "", "POST", "/rider/tasks/"+taskID+"/pickup", map[string]any{"check_digits": tail})
	// cannot reach the customer: wait at the door first, count the calls (docs/DELIVERY_FAIL_DESIGN.md §4.1)
	rider.want(422, "VALIDATION", "POST", "/rider/tasks/"+taskID+"/fail", map[string]any{"reason": "nobody home"})
	rider.want(409, "WAIT_NOT_OVER", "POST", "/rider/tasks/"+taskID+"/fail", map[string]any{"code": "unreachable"})
	w := rider.want(200, "", "POST", "/rider/tasks/"+taskID+"/wait", map[string]any{})
	if d := w["delivery"].(map[string]any); d["wait_started_at"] == nil || d["wait_minutes"].(float64) != 10 {
		t.Fatalf("waiting: %v", d)
	}
	w = rider.want(200, "", "POST", "/rider/tasks/"+taskID+"/contact", map[string]any{"kind": "call"})
	if w["delivery"].(map[string]any)["calls"].(float64) != 1 {
		t.Fatalf("a call: %v", w["delivery"])
	}
	// the customer's page shows the wait, not who counts what
	page := cust.want(200, "", "GET", "/customer/orders/"+token, nil)
	if d := page["delivery"].(map[string]any); d["wait_minutes"].(float64) != 10 || d["calls"].(float64) != 0 || d["wait_for"].(float64) != 0 {
		t.Fatalf("the customer's page: %v", d)
	}
	rider.want(200, "", "POST", "/rider/tasks/"+taskID+"/fail", map[string]any{"code": "address", "reason": "nobody home"})
	page = cust.want(200, "", "GET", "/customer/orders/"+token, nil)
	if d := page["delivery"].(map[string]any); d["fail_code"] != "address" || d["fail_reason"] != "" || page["fail_fault"] != nil {
		t.Fatalf("the customer reads why, not the rider's words: %v %v", d, page["fail_fault"])
	}
	// "I am here, bring it again" (§4.2)
	page = cust.want(200, "", "POST", "/customer/orders/"+token+"/redeliver", nil)
	if page["redeliver_asked_at"] == nil {
		t.Fatalf("asked: %v", page)
	}
	cust.want(429, "ASKED_ALREADY", "POST", "/customer/orders/"+token+"/redeliver", nil)
	if o = cashier.want(200, "", "GET", "/merchant/orders/"+oid, nil); o["redeliver_asked_at"] == nil {
		t.Fatalf("the store sees it: %v", o["redeliver_asked_at"])
	}
	cashier.want(200, "", "GET", "/merchant/orders/"+oid+"/fail-record", nil)
	owner2.want(404, "NOT_FOUND", "GET", "/merchant/orders/"+oid+"/fail-record", nil)
	kitchen.want(403, "FORBIDDEN", "POST", "/merchant/orders/"+oid+"/redeliver", map[string]any{"rider_id": f1.riderID})
	owner2.want(404, "NOT_FOUND", "POST", "/merchant/orders/"+oid+"/close-failed", map[string]any{"reason": "x"})
	cashier.want(422, "VALIDATION", "POST", "/merchant/orders/"+oid+"/redeliver", map[string]any{"rider_id": f2.riderID})
	o = cashier.want(200, "", "POST", "/merchant/orders/"+oid+"/redeliver", map[string]any{"rider_id": f1.riderID})
	if o["fulfillment_status"] != "awaiting_handoff" {
		t.Fatalf("redeliver: %v", o["fulfillment_status"])
	}
	rider.want(200, "", "POST", "/rider/tasks/"+taskID+"/pickup", map[string]any{"check_digits": tail})
	rider.want(200, "", "POST", "/rider/tasks/"+taskID+"/fail", map[string]any{"code": "address", "reason": "wrong address"})
	cashier.want(422, "VALIDATION", "POST", "/merchant/orders/"+oid+"/close-failed", map[string]any{"reason": " "})
	// the close dialog (§4.4): what was paid (nothing, cash at the door), the
	// rider's reason and whose side it makes it; another store's sees nothing
	q := cashier.want(200, "", "GET", "/merchant/orders/"+oid+"/close-failed", nil)
	if q["paid"] != float64(0) || q["code"] != "address" || q["fault"] != "customer" {
		t.Fatalf("the close dialog: %v", q)
	}
	// what came back (docs/FAIL_WASTE_STATS_DESIGN.md §3.1): the order's
	// lines; this store keeps no stock, so nothing of them goes back
	lines, _ := q["lines"].([]any)
	if len(lines) == 0 || q["extras"] != false || q["stock"] != false {
		t.Fatalf("the close dialog's goods: %v", q)
	}
	line := lines[0].(map[string]any)
	if line["stock"] != false || line["qty"] == nil || line["name"] == "" {
		t.Fatalf("the close dialog's line: %v", line)
	}
	cashier.want(422, "VALIDATION", "POST", "/merchant/orders/"+oid+"/close-failed", map[string]any{"code": "address", "expect_paid": 0,
		"back": []any{map[string]any{"order_item_id": line["order_item_id"], "put_back": 1}}})
	// the plan of the close the staff are about to make (review 21f1e0c
	// F17-16: the dialog shows the server's numbers): nothing was paid, so
	// nothing can be kept; what the close would refuse the plan refuses too
	plan, _ := q["plan"].(map[string]any)
	if plan["fault"] != "customer" || plan["kept_ok"] != true || plan["back"] != float64(0) || plan["wastes"] != false || q["keep_fee"] != float64(0) {
		t.Fatalf("the close dialog's plan: %v", q)
	}
	q = cashier.want(200, "", "GET", "/merchant/orders/"+oid+"/close-failed?fault=store&kept=0", nil)
	if plan, _ = q["plan"].(map[string]any); plan["fault"] != "store" || plan["kept_ok"] != true {
		t.Fatalf("the plan on the store's side: %v", plan)
	}
	q = cashier.want(200, "", "GET", "/merchant/orders/"+oid+"/close-failed?fault=customer&kept=100", nil)
	if plan, _ = q["plan"].(map[string]any); plan["kept_ok"] != false || plan["kept"] != float64(100) {
		t.Fatalf("the plan keeping what was not paid: %v", plan)
	}
	cashier.want(422, "VALIDATION", "GET", fmt.Sprintf("/merchant/orders/%s/close-failed?back=%v:1", oid, line["order_item_id"]), nil)
	cashier.want(422, "VALIDATION", "GET", "/merchant/orders/"+oid+"/close-failed?back=x", nil)
	cashier.want(422, "VALIDATION", "GET", "/merchant/orders/"+oid+"/close-failed?kept=1.5", nil)
	cashier.want(422, "VALIDATION", "GET", "/merchant/orders/"+oid+"/close-failed?fault=nobody", nil)
	owner2.want(404, "NOT_FOUND", "GET", "/merchant/orders/"+oid+"/close-failed", nil)
	kitchen.want(403, "FORBIDDEN", "GET", "/merchant/orders/"+oid+"/close-failed", nil)
	cashier.want(422, "KEPT_OVER", "POST", "/merchant/orders/"+oid+"/close-failed", map[string]any{"code": "address", "kept": 100})
	cashier.want(409, "AMOUNT_CHANGED", "POST", "/merchant/orders/"+oid+"/close-failed", map[string]any{"code": "address", "expect_paid": 100})
	o = cashier.want(200, "", "POST", "/merchant/orders/"+oid+"/close-failed", map[string]any{"code": "unreachable", "expect_paid": 0})
	if o["acceptance_status"] != "cancelled" || o["payment_status"] != "unpaid" || o["close_reason"] != "fail_unreachable" ||
		o["fail_fault"] != "customer" {
		t.Fatalf("close: %v %v %v %v", o["acceptance_status"], o["payment_status"], o["close_reason"], o["fail_fault"])
	}
	cashier.want(409, "INVALID_STATE", "GET", "/merchant/orders/"+oid+"/close-failed", nil)
}

func TestPromotionsOverHTTP(t *testing.T) {
	f1, f2 := newFixture(t), newFixture(t)
	b1 := fmt.Sprint(f1.branchID)
	owner, owner2, cashier := login(t, f1.owner), login(t, f2.owner), login(t, f1.cashier)
	body := map[string]any{"name": "满50减10", "kind": "amount_off", "threshold": 5000, "value": 1000,
		"applies_delivery": true, "applies_pickup": true, "per_phone_limit": 1}

	cashier.want(403, "FORBIDDEN", "POST", "/merchant/branches/"+b1+"/promotions", body)
	cashier.want(403, "FORBIDDEN", "GET", "/merchant/branches/"+b1+"/promotions", nil)
	owner2.want(404, "NOT_FOUND", "POST", "/merchant/branches/"+b1+"/promotions", body)
	owner.want(422, "VALIDATION", "POST", "/merchant/branches/"+b1+"/promotions", map[string]any{"name": "x", "kind": "amount_off"})
	p := owner.want(200, "", "POST", "/merchant/branches/"+b1+"/promotions", body)
	pid := fmt.Sprint(int64(p["id"].(float64)))
	// another merchant cannot publish or edit it, even through their own branch
	owner2.want(404, "NOT_FOUND", "POST", "/merchant/branches/"+b1+"/promotions/"+pid+"/status", map[string]any{"status": "active"})
	owner2.want(404, "NOT_FOUND", "POST", "/merchant/branches/"+fmt.Sprint(f2.branchID)+"/promotions/"+pid+"/status", map[string]any{"status": "active"})
	owner2.want(404, "NOT_FOUND", "PUT", "/merchant/branches/"+fmt.Sprint(f2.branchID)+"/promotions/"+pid, body)

	anon := newClient(t)
	if sf := anon.want(200, "", "GET", "/stores/"+f1.slug, nil); len(sf["promotions"].([]any)) != 0 {
		t.Fatal("a draft must not be advertised")
	}
	owner.want(200, "", "POST", "/merchant/branches/"+b1+"/promotions/"+pid+"/status", map[string]any{"status": "active"})
	sf := anon.want(200, "", "GET", "/stores/"+f1.slug, nil)
	adv := sf["promotions"].([]any)[0].(map[string]any)
	if adv["used_count"].(float64) != 0 || adv["per_phone_limit"] != nil {
		t.Fatalf("storefront leaks usage numbers: %v", adv)
	}
	trial := owner.want(200, "", "POST", "/merchant/branches/"+b1+"/promotion-trial",
		map[string]any{"service_type": "delivery", "subtotal": 6900, "delivery_fee": 5000})
	if trial["totals"].(map[string]any)["discount"].(float64) != 1000 {
		t.Fatalf("trial: %v", trial)
	}

	// a verified customer uses it once; their next quote is at full price
	cust := verifiedCustomer(t)
	orderID, token := f1.order(t, cust)
	o := anon.want(200, "", "GET", "/customer/orders/"+token, nil)
	tot := o["totals"].(map[string]any)
	if tot["discount"].(float64) != 1000 || tot["promotion_name"] != "满50减10" {
		t.Fatalf("order totals: %v", tot)
	}
	quote := map[string]any{"service_type": "delivery", "zone_id": f1.zoneID, "items": []map[string]any{{"item_id": f1.itemID, "qty": 1}}}
	if q := cust.want(200, "", "POST", "/stores/"+f1.slug+"/quotes", quote); q["totals"].(map[string]any)["discount"].(float64) != 0 {
		t.Fatal("the once-per-customer offer was quoted twice")
	}
	if q := anon.want(200, "", "POST", "/stores/"+f1.slug+"/quotes", quote); q["totals"].(map[string]any)["discount"].(float64) != 1000 {
		t.Fatal("an anonymous visitor should still see the offer")
	}
	list := owner.want(200, "", "GET", "/merchant/branches/"+b1+"/promotions", nil)
	if list["promotions"].([]any)[0].(map[string]any)["used_count"].(float64) != 1 {
		t.Fatalf("used_count: %v", list)
	}
	// rejecting gives the use back
	cashier.want(200, "", "POST", "/merchant/orders/"+fmt.Sprint(orderID)+"/reject", map[string]any{"reason": "busy"})
	list = owner.want(200, "", "GET", "/merchant/branches/"+b1+"/promotions", nil)
	if list["promotions"].([]any)[0].(map[string]any)["used_count"].(float64) != 0 {
		t.Fatalf("used_count after reject: %v", list)
	}
}

func TestImportAndScheduleOverHTTP(t *testing.T) {
	f1, f2 := newFixture(t), newFixture(t)
	b1 := fmt.Sprint(f1.branchID)
	owner, owner2, cashier := login(t, f1.owner), login(t, f2.owner), login(t, f1.cashier)

	raw := func(c *client, path string, body []byte) (int, map[string]any) {
		req, _ := http.NewRequest("POST", server.URL+"/api/v1"+path, bytes.NewReader(body))
		req.Header.Set("X-Requested-With", "test")
		req.Header.Set("X-Forwarded-For", c.ip)
		for k, v := range c.cookies {
			req.AddCookie(&http.Cookie{Name: k, Value: v})
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	tpl, err := app.MenuImportTemplate()
	if err != nil {
		t.Fatal(err)
	}
	path := "/merchant/branches/" + b1 + "/menu-imports"
	if code, _ := raw(cashier, path+"?filename=m.xlsx", tpl); code != 403 {
		t.Fatalf("cashier upload: %d", code)
	}
	if code, _ := raw(owner2, path+"?filename=m.xlsx", tpl); code != 404 {
		t.Fatalf("other merchant upload: %d", code)
	}
	if code, _ := raw(owner, path+"?filename=m.xlsx", make([]byte, 2<<20+10)); code != 413 {
		t.Fatalf("oversize upload: %d", code)
	}
	if code, out := raw(owner, path+"?filename=m.txt", tpl); code != 422 {
		t.Fatalf("wrong extension: %d %v", code, out)
	}
	code, out := raw(owner, path+"?filename=m.xlsx", tpl)
	if code != 200 {
		t.Fatalf("upload: %d %v", code, out)
	}
	id := fmt.Sprint(int64(out["id"].(float64)))
	owner2.want(404, "NOT_FOUND", "GET", path+"/"+id, nil)
	owner2.want(404, "NOT_FOUND", "POST", "/merchant/branches/"+fmt.Sprint(f2.branchID)+"/menu-imports/"+id+"/apply", nil)
	cashier.want(403, "FORBIDDEN", "POST", path+"/"+id+"/apply", nil)
	if err := a.RunJobs(context.Background()); err != nil {
		t.Fatal(err)
	}
	m := owner.want(200, "", "GET", path+"/"+id, nil)
	if m["status"] != "parsed" || m["valid_rows"].(float64) != 3 {
		t.Fatalf("import: %v", m)
	}
	m = owner.want(200, "", "POST", path+"/"+id+"/apply", nil)
	if m["status"] != "applied" || m["created_count"].(float64) != 3 {
		t.Fatalf("apply: %v", m)
	}
	owner.want(409, "INVALID_STATE", "POST", path+"/"+id+"/apply", nil)
	// drafts are not on the storefront
	anon := newClient(t)
	if sf := anon.want(200, "", "GET", "/stores/"+f1.slug, nil); len(sf["categories"].([]any)) != 1 {
		t.Fatalf("imported drafts leaked: %v", sf["categories"])
	}
	// the store's own template and the export of its menu
	if st, h, body := owner.raw(path + "/template?with=menu"); st != 200 || !strings.Contains(h.Get("Content-Disposition"), "menu-") ||
		!bytes.HasPrefix(body, []byte("PK")) {
		t.Fatalf("menu export: %d %v", st, h)
	}
	// a platform admin imports for the store through the admin routes
	admin := adminClient(t)
	apath := "/admin/branches/" + b1 + "/menu-imports"
	if code, _ := raw(owner, apath+"?filename=m.xlsx", tpl); code != 401 {
		t.Fatalf("owner on the admin route: %d", code)
	}
	if st, _, _ := admin.raw(apath + "/template"); st != 200 {
		t.Fatalf("admin template: %d", st)
	}
	code, out = raw(admin, apath+"?filename=m.xlsx", tpl)
	if code != 200 {
		t.Fatalf("admin upload: %d %v", code, out)
	}
	aid := fmt.Sprint(int64(out["id"].(float64)))
	if err := a.RunJobs(context.Background()); err != nil {
		t.Fatal(err)
	}
	if m := admin.want(200, "", "GET", apath+"/"+aid, nil); m["status"] != "parsed" {
		t.Fatalf("admin import: %v", m)
	}
	if m := admin.want(200, "", "POST", apath+"/"+aid+"/apply", nil); m["status"] != "applied" || m["updated_count"].(float64) != 3 {
		t.Fatalf("admin apply: %v", m)
	}
	admin.want(404, "NOT_FOUND", "GET", "/admin/branches/999999999/menu-imports/template", nil)

	// scheduling over HTTP: off -> refused; on -> slots offered and an order carries the time
	later := time.Now().Add(3 * time.Hour).UTC().Format(time.RFC3339)
	quote := map[string]any{"service_type": "delivery", "zone_id": f1.zoneID, "scheduled_for": later,
		"items": []map[string]any{{"item_id": f1.itemID, "qty": 1}}}
	anon.want(422, "SCHEDULE_INVALID", "POST", "/stores/"+f1.slug+"/quotes", quote)
	owner.want(200, "", "PUT", "/merchant/branches/"+b1+"/settings", map[string]any{"name": "H", "accept_timeout_minutes": 10,
		"delivery_enabled": true, "pickup_enabled": true, "open_time": "00:00", "close_time": "00:00",
		"prep_minutes": 45})
	owner.want(200, "", "POST", "/merchant/branches/"+b1+"/features/scheduled", map[string]any{"on": true})
	sf := anon.want(200, "", "GET", "/stores/"+f1.slug, nil)
	slots := sf["slots"].([]any)
	if len(slots) == 0 {
		t.Fatal("no slots offered")
	}
	quote["scheduled_for"] = slots[3]
	cust := verifiedCustomer(t)
	q := cust.want(200, "", "POST", "/stores/"+f1.slug+"/quotes", quote)
	placed := cust.want(200, "", "POST", "/stores/"+f1.slug+"/orders", map[string]any{"quote_id": q["id"],
		"customer_name": "Ann", "address_line": "1 Main"}, "Idempotency-Key", uniq("key"))
	o := anon.want(200, "", "GET", "/customer/orders/"+placed["access_token"].(string), nil)
	if o["scheduled_for"] == nil {
		t.Fatalf("order lost its time: %v", o)
	}
	oid := fmt.Sprint(placedID(t, placed))
	o = cashier.want(200, "", "POST", "/merchant/orders/"+oid+"/accept", map[string]any{})
	if o["display_status"] != "scheduled" {
		t.Fatalf("display status: %v", o["display_status"])
	}
	board := login(t, f1.kitchen).want(200, "", "GET", "/kitchen/branches/"+b1+"/board", nil)
	if len(board["orders"].([]any)) != 0 {
		t.Fatal("scheduled order reached the kitchen early")
	}
}

func TestDineInOverHTTP(t *testing.T) {
	f1, f2 := newFixture(t), newFixture(t)
	b1 := fmt.Sprint(f1.branchID)
	owner, cashier, kitchen, rider, other := login(t, f1.owner), login(t, f1.cashier), login(t, f1.kitchen), login(t, f1.rider), login(t, f2.owner)

	// tables are a manager's job; another merchant sees nothing
	cashier.want(403, "FORBIDDEN", "POST", "/merchant/branches/"+b1+"/tables", map[string]any{"name": "08", "active": true})
	tid := fmt.Sprint(int64(owner.want(200, "", "POST", "/merchant/branches/"+b1+"/tables", map[string]any{"name": "08", "active": true})["id"].(float64)))
	owner.want(422, "VALIDATION", "POST", "/merchant/branches/"+b1+"/tables", map[string]any{"name": "08", "active": true})
	other.want(404, "NOT_FOUND", "GET", "/merchant/branches/"+b1+"/tables", nil)
	other.want(404, "NOT_FOUND", "POST", "/merchant/tables/"+tid+"/open", map[string]any{"guests": 2})
	kitchen.want(403, "FORBIDDEN", "POST", "/merchant/tables/"+tid+"/open", map[string]any{"guests": 2})
	rider.want(403, "FORBIDDEN", "GET", "/merchant/branches/"+b1+"/tables", nil)

	list := cashier.want(200, "", "GET", "/merchant/branches/"+b1+"/tables", nil)
	qr := list["tables"].([]any)[0].(map[string]any)["qr_token"].(string)

	// a guest cannot get in before the table is open, or with a made-up code
	phone := newClient(t)
	phone.want(409, "TABLE_NOT_OPEN", "POST", "/table-sessions/exchange", map[string]any{"code": qr})
	phone.want(404, "NOT_FOUND", "POST", "/table-sessions/exchange", map[string]any{"code": "nope"})
	phone.want(409, "TABLE_SESSION_CLOSED", "GET", "/table-sessions/current", nil)

	bill := cashier.want(200, "", "POST", "/merchant/tables/"+tid+"/open", map[string]any{"guests": 2})
	sid := fmt.Sprint(int64(bill["session_id"].(float64)))
	cashier.want(409, "TABLE_OCCUPIED", "POST", "/merchant/tables/"+tid+"/open", map[string]any{"guests": 2})
	other.want(404, "NOT_FOUND", "GET", "/merchant/table-sessions/"+sid, nil)
	other.want(404, "NOT_FOUND", "POST", "/merchant/table-sessions/"+sid+"/close", map[string]any{})

	// phone: scan, then one batch; the same key again adds nothing
	phone.want(200, "", "POST", "/table-sessions/exchange", map[string]any{"code": qr})
	cur := phone.want(200, "", "GET", "/table-sessions/current", nil)
	if acc := cur["access"].(map[string]any); acc["table_name"] != "08" || acc["mode"] != "qr" || acc["slug"] != f1.slug {
		t.Fatalf("access: %v", acc)
	}
	batch := map[string]any{"items": []map[string]any{{"item_id": f1.itemID, "qty": 2}}, "expected_total": 13800}
	phone.want(422, "VALIDATION", "POST", "/table-sessions/current/batches", batch)
	phone.want(409, "QUOTE_CHANGED", "POST", "/table-sessions/current/batches",
		map[string]any{"items": batch["items"], "expected_total": 1}, "Idempotency-Key", uniq("k"))
	key := uniq("k")
	phone.want(200, "", "POST", "/table-sessions/current/batches", batch, "Idempotency-Key", key)
	got := phone.want(200, "", "POST", "/table-sessions/current/batches", batch, "Idempotency-Key", key)
	order := got["order"].(map[string]any)
	if items := order["items"].([]any); len(items) != 1 || order["totals"].(map[string]any)["subtotal"].(float64) != 13800 {
		t.Fatalf("bill after replay: %v", order)
	}
	if order["customer_phone"] != "" || order["cash"] != nil {
		t.Fatalf("guest bill leaks: %v", order)
	}

	// tablet: pair with a single-use code, then add a second batch to the same bill
	kitchen.want(403, "FORBIDDEN", "POST", "/merchant/tables/"+tid+"/devices", map[string]any{})
	code := cashier.want(200, "", "POST", "/merchant/tables/"+tid+"/devices", map[string]any{"name": "pad"})["code"].(string)
	pad := newClient(t)
	pad.want(401, "DEVICE_NOT_PAIRED", "GET", "/table-sessions/current?via=device", nil)
	pad.want(422, "PAIR_CODE_INVALID", "POST", "/table-devices/pair", map[string]any{"code": "WRONG123"})
	pad.want(200, "", "POST", "/table-devices/pair", map[string]any{"code": code})
	newClient(t).want(422, "PAIR_CODE_INVALID", "POST", "/table-devices/pair", map[string]any{"code": code})
	got = pad.want(200, "", "POST", "/table-sessions/current/batches?via=device",
		map[string]any{"items": []map[string]any{{"item_id": f1.itemID, "qty": 1}}}, "Idempotency-Key", uniq("k"))
	items := got["order"].(map[string]any)["items"].([]any)
	if len(items) != 2 || items[1].(map[string]any)["batch_seq"].(float64) != 2 || items[1].(map[string]any)["batch_source"] != "ipad" {
		t.Fatalf("second batch: %v", items)
	}
	i1 := fmt.Sprint(int64(items[0].(map[string]any)["id"].(float64)))
	i2 := fmt.Sprint(int64(items[1].(map[string]any)["id"].(float64)))

	// kitchen sees the table on its board; serve needs a ready dish; void is the desk's
	board := kitchen.want(200, "", "GET", "/kitchen/branches/"+b1+"/board", nil)["orders"].([]any)
	if len(board) != 1 || board[0].(map[string]any)["table_name"] != "08" {
		t.Fatalf("board: %v", board)
	}
	kitchen.want(409, "INVALID_STATE", "POST", "/merchant/bill-items/"+i1+"/serve", map[string]any{})
	kitchen.want(200, "", "POST", "/kitchen/items/"+i1+"/ready", map[string]any{})
	other.want(404, "NOT_FOUND", "POST", "/merchant/bill-items/"+i1+"/serve", map[string]any{})
	rider.want(403, "FORBIDDEN", "POST", "/merchant/bill-items/"+i1+"/serve", map[string]any{})
	kitchen.want(200, "", "POST", "/merchant/bill-items/"+i1+"/serve", map[string]any{})
	kitchen.want(403, "FORBIDDEN", "POST", "/merchant/bill-items/"+i2+"/void", map[string]any{"reason": "x"})

	// closing: stale list is refused, so is a dish still cooking; then void and pay
	b := cashier.want(200, "", "GET", "/merchant/table-sessions/"+sid, nil)
	mv := b["order"].(map[string]any)["manifest_version"].(float64)
	cashier.want(409, "VERSION_CONFLICT", "POST", "/merchant/table-sessions/"+sid+"/close",
		map[string]any{"expected_manifest_version": mv - 1, "amount_received": 99999})
	cashier.want(409, "ITEMS_IN_PROGRESS", "POST", "/merchant/table-sessions/"+sid+"/close",
		map[string]any{"expected_manifest_version": mv, "amount_received": 99999})
	b = cashier.want(200, "", "POST", "/merchant/bill-items/"+i2+"/void", map[string]any{"reason": "guest changed mind"})
	mv = b["order"].(map[string]any)["manifest_version"].(float64)
	total := b["order"].(map[string]any)["totals"].(map[string]any)["total"].(float64)
	cashier.want(422, "VALIDATION", "POST", "/merchant/table-sessions/"+sid+"/close",
		map[string]any{"expected_manifest_version": mv, "amount_received": total - 1})
	kitchen.want(403, "FORBIDDEN", "POST", "/merchant/table-sessions/"+sid+"/close",
		map[string]any{"expected_manifest_version": mv, "amount_received": total})
	b = cashier.want(200, "", "POST", "/merchant/table-sessions/"+sid+"/close",
		map[string]any{"expected_manifest_version": mv, "amount_received": total + 200})
	if b["status"] != "closed" || b["order"].(map[string]any)["payment_status"] != "paid" {
		t.Fatalf("closed bill: %v", b)
	}

	// after closing: the phone's cookie is dead, the tablet waits for the next sitting,
	// and a lost answer can still be recovered with the original key
	phone.want(409, "TABLE_SESSION_CLOSED", "GET", "/table-sessions/current", nil)
	phone.want(409, "TABLE_SESSION_CLOSED", "POST", "/table-sessions/current/batches", batch, "Idempotency-Key", uniq("k"))
	phone.want(409, "TABLE_NOT_OPEN", "POST", "/table-sessions/exchange", map[string]any{"code": qr})
	idle := pad.want(200, "", "GET", "/table-sessions/current?via=device", nil)
	if idle["bill"] != nil {
		t.Fatalf("tablet should be idle: %v", idle)
	}
	pad.want(409, "TABLE_SESSION_CLOSED", "POST", "/table-sessions/current/batches?via=device", batch, "Idempotency-Key", uniq("k"))

	// next guests: a new session, an empty bill; the old phone has to scan again
	b = cashier.want(200, "", "POST", "/merchant/tables/"+tid+"/open", map[string]any{"guests": 4})
	if fmt.Sprint(int64(b["session_id"].(float64))) == sid || len(b["order"].(map[string]any)["items"].([]any)) != 0 {
		t.Fatalf("new sitting: %v", b)
	}
	next := pad.want(200, "", "GET", "/table-sessions/current?via=device", nil)
	if next["bill"].(map[string]any)["session_id"] != b["session_id"] {
		t.Fatalf("tablet did not follow the new sitting: %v", next)
	}

	// unpairing cuts the tablet off at once
	dev := cashier.want(200, "", "GET", "/merchant/branches/"+b1+"/tables", nil)["tables"].([]any)[0].(map[string]any)["devices"].([]any)[0].(map[string]any)
	other.want(404, "NOT_FOUND", "POST", "/merchant/branches/"+fmt.Sprint(f2.branchID)+"/table-devices/"+fmt.Sprint(int64(dev["id"].(float64)))+"/revoke", map[string]any{})
	cashier.want(200, "", "POST", "/merchant/branches/"+b1+"/table-devices/"+fmt.Sprint(int64(dev["id"].(float64)))+"/revoke", map[string]any{})
	pad.want(401, "DEVICE_NOT_PAIRED", "GET", "/table-sessions/current?via=device", nil)

	// dine-in bills never show up in the delivery order list or its commands
	if l := cashier.want(200, "", "GET", "/merchant/branches/"+b1+"/orders", nil)["orders"].([]any); len(l) != 0 {
		t.Fatalf("dine-in order in delivery list: %v", l)
	}
}

// TestStoreThemesOverHTTP: the store page's template, a look a channel
// (docs/STORE_THEME_DESIGN.md §11), the store's pictures that are the
// store's own (Q5), and what the public store page gives out (Q4).
func TestStoreThemesOverHTTP(t *testing.T) {
	f1, f2 := newFixture(t), newFixture(t)
	b1 := "/merchant/branches/" + fmt.Sprint(f1.branchID) + "/themes"
	owner, cashier, other := login(t, f1.owner), login(t, f1.cashier), login(t, f2.owner)
	guest := newClient(t)
	page := func(q string) map[string]any {
		t.Helper()
		return guest.want(200, "", "GET", "/stores/"+f1.slug+q, nil)
	}
	look := func(channel string) map[string]any {
		t.Helper()
		return page("?channel=" + channel)["theme"].(map[string]any)
	}
	layout := func(th map[string]any) any { return th["settings"].(map[string]any)["layout"] }

	// defaults before anything is saved; no store page of templates any more
	if th := look("delivery"); th["key"] != "classic" || th["preset"] != "orange" || layout(th) != "list" || layout(look("ipad")) != "grid" {
		t.Fatalf("defaults: %v", th)
	}
	if _, old := page("")["templates"]; old {
		t.Fatal("the store page still has templates")
	}
	guest.want(422, "VALIDATION", "GET", "/stores/"+f1.slug+"?channel=kiosk", nil)
	cashier.want(403, "FORBIDDEN", "GET", b1, nil)
	other.want(404, "NOT_FOUND", "GET", b1, nil)
	other.want(404, "NOT_FOUND", "PUT", b1+"/delivery", map[string]any{"theme": "classic", "preset": "teal"})
	if l := owner.want(200, "", "GET", b1, nil); len(l["channels"].([]any)) != 3 || l["themes"].([]any)[0].(map[string]any)["key"] != "classic" {
		t.Fatalf("the owner's view: %v", l)
	}

	// validation
	owner.want(422, "VALIDATION", "PUT", b1+"/delivery", map[string]any{"theme": "classic", "settings": map[string]any{"layout": "fancy"}})
	owner.want(422, "VALIDATION", "PUT", b1+"/delivery", map[string]any{"theme": "classic", "preset": "pink"})
	owner.want(422, "VALIDATION", "PUT", b1+"/delivery", map[string]any{"theme": "nosuch"})
	// one the platform carries but has not listed yet
	owner.want(409, "THEME_CLOSED", "PUT", b1+"/delivery", map[string]any{"theme": "gallery"})
	owner.want(422, "VALIDATION", "PUT", b1+"/kiosk", map[string]any{"theme": "classic"})
	owner.want(404, "NOT_FOUND", "PUT", b1+"/delivery?brand=999999999", map[string]any{"theme": "classic"})
	owner.want(409, "NO_DRAFT", "POST", b1+"/delivery/publish", map[string]any{})

	// a saved draft is not visible to guests
	owner.want(200, "", "PUT", b1+"/delivery", map[string]any{"theme": "classic", "preset": "teal", "settings": map[string]any{"layout": "featured"}})
	if layout(look("delivery")) != "list" {
		t.Fatal("draft leaked to the storefront")
	}
	list := owner.want(200, "", "GET", b1, nil)["channels"].([]any)
	if d := list[0].(map[string]any); d["channel"] != "delivery" || layout(d["draft"].(map[string]any)) != "featured" || layout(d["published"].(map[string]any)) != "list" {
		t.Fatalf("draft state: %v", d)
	}

	// publishing delivery changes delivery only
	cashier.want(403, "FORBIDDEN", "POST", b1+"/delivery/publish", map[string]any{})
	owner.want(200, "", "POST", b1+"/delivery/publish", map[string]any{})
	if d := page("")["theme"].(map[string]any); layout(d) != "featured" || d["preset"] != "teal" || d["tokens"].(map[string]any)["brand"] != "#0b7285" {
		t.Fatalf("published: %v", d)
	}
	if layout(look("qr")) != "list" || layout(look("ipad")) != "grid" {
		t.Fatal("publishing delivery changed another channel")
	}
	owner.want(409, "NO_DRAFT", "POST", b1+"/delivery/publish", map[string]any{})

	// discard keeps what is live
	owner.want(200, "", "PUT", b1+"/qr", map[string]any{"theme": "classic", "settings": map[string]any{"layout": "grid"}})
	owner.want(200, "", "POST", b1+"/qr/discard", map[string]any{})
	owner.want(409, "NO_DRAFT", "POST", b1+"/qr/publish", map[string]any{})
	if layout(look("qr")) != "list" {
		t.Fatal("discard changed the live template")
	}

	// the store's pictures: the store's own, whatever the template
	pics := "/merchant/branches/" + fmt.Sprint(f1.branchID) + "/pictures"
	cashier.want(403, "FORBIDDEN", "PUT", pics, map[string]any{"logo_url": "/demo/l.jpg"})
	other.want(404, "NOT_FOUND", "PUT", pics, map[string]any{"logo_url": "/demo/l.jpg"})
	owner.want(422, "VALIDATION", "PUT", pics, map[string]any{"logo_url": "javascript:alert(1)"})
	if p := owner.want(200, "", "PUT", pics, map[string]any{"logo_url": "/demo/l.jpg", "cover_url": "/demo/c.jpg"}); p["logo_url"] != "/demo/l.jpg" {
		t.Fatalf("saved pictures: %v", p)
	}
	sf := page("")
	if sf["logo"] != "/demo/l.jpg" || sf["cover"] != "/demo/c.jpg" {
		t.Fatalf("the page's pictures: %v %v", sf["logo"], sf["cover"])
	}

	// the public store page leaves out the staff's settings (Q4)
	br := sf["branch"].(map[string]any)
	for _, k := range []string{"merchant_id", "accept_timeout_minutes", "prep_minutes", "store_code", "detour_meters", "kitchen_slow_minutes", "suspended"} {
		if _, there := br[k]; there {
			t.Errorf("the store page gives out %s", k)
		}
	}
	for _, k := range []string{"id", "slug", "name", "currency", "open_time", "zone_tolerance_m", "logo_url", "tax_rate_bp"} {
		if _, there := br[k]; !there {
			t.Errorf("the store page lost %s", k)
		}
	}

	// the menu and ordering are the same under any template
	cust := verifiedCustomer(t)
	if id, _ := f1.order(t, cust); id == 0 {
		t.Fatal("ordering broke after a template change")
	}
	// the other store is untouched
	if l := layout(guest.want(200, "", "GET", "/stores/"+f2.slug, nil)["theme"].(map[string]any)); l != "list" {
		t.Fatalf("template crossed merchants: %v", l)
	}
}

// TestStoreThemeOwnerOverHTTP covers the owner's side of templates
// (docs/STORE_THEME_DESIGN.md §7): the check before publishing, a link to
// look first, the looks published before, how well templates fit and the
// market's count of stores.
func TestStoreThemeOwnerOverHTTP(t *testing.T) {
	f1, f2 := newFixture(t), newFixture(t)
	bid := "/merchant/branches/" + fmt.Sprint(f1.branchID)
	b1 := bid + "/themes"
	owner, cashier, other := login(t, f1.owner), login(t, f1.cashier), login(t, f2.owner)
	guest := newClient(t)
	page := func(q string) map[string]any {
		t.Helper()
		return guest.want(200, "", "GET", "/stores/"+f1.slug+q, nil)
	}
	yellow := map[string]any{"theme": "classic", "tokens": map[string]any{"brand": "#ffd43b"}}

	// the market counts the stores showing each template
	if th := owner.want(200, "", "GET", b1, nil)["themes"].([]any)[0].(map[string]any); th["key"] != "classic" || th["stores"].(float64) < 1 ||
		th["fonts"] == nil || th["kinds"] == nil {
		t.Fatalf("the market: %v", th)
	}

	// the check before publishing
	cashier.want(403, "FORBIDDEN", "POST", b1+"/delivery/check", yellow)
	other.want(404, "NOT_FOUND", "POST", b1+"/delivery/check", yellow)
	owner.want(422, "VALIDATION", "POST", b1+"/delivery/check", map[string]any{"theme": "classic", "tokens": map[string]any{"bg": "#000000"}})
	chk := owner.want(200, "", "POST", b1+"/delivery/check", yellow)
	found := chk["findings"].([]any)
	if chk["ok"] != false || len(found) != 2 || found[0].(map[string]any)["token"] != "brand" || chk["fit"].(map[string]any)["items"].(float64) < 1 {
		t.Fatalf("checked: %v", chk)
	}
	better := found[0].(map[string]any)["suggest"].(string)
	owner.want(200, "", "PUT", b1+"/delivery", yellow)
	refused := owner.want(422, "THEME_CONTRAST", "POST", b1+"/delivery/publish", map[string]any{})
	if d := refused["error"].(map[string]any)["details"].([]any); len(d) != 2 || d[0].(map[string]any)["suggest"] != better {
		t.Fatalf("refused: %v", refused)
	}
	owner.want(200, "", "PUT", b1+"/delivery", map[string]any{"theme": "classic", "tokens": map[string]any{"brand": better}})
	owner.want(200, "", "POST", b1+"/delivery/publish", map[string]any{})
	if th := page("")["theme"].(map[string]any); th["tokens"].(map[string]any)["brand"] != better {
		t.Fatalf("published %v", th)
	}

	// a link to look first: only its page, and only as long as it works
	cashier.want(403, "FORBIDDEN", "POST", b1+"/delivery/preview", yellow)
	pv := owner.want(200, "", "POST", b1+"/delivery/preview", map[string]any{"theme": "classic", "preset": "violet"})
	if pv["slug"] != f1.slug || pv["token"] == "" || pv["expires_at"] == nil {
		t.Fatalf("preview: %v", pv)
	}
	tok := pv["token"].(string)
	sf := page("?preview=" + tok)
	if sf["preview"] != "on" || sf["theme"].(map[string]any)["preset"] != "violet" {
		t.Fatalf("the previewed page: %v %v", sf["preview"], sf["theme"])
	}
	if sf := page(""); sf["preview"] != nil || sf["theme"].(map[string]any)["preset"] != "orange" {
		t.Fatalf("guests saw the preview: %v", sf["theme"])
	}
	if sf := page("?preview=" + tok + "&channel=qr"); sf["preview"] != "expired" || sf["theme"].(map[string]any)["preset"] != "orange" {
		t.Fatalf("another channel's page: %v", sf["preview"])
	}
	if sf := guest.want(200, "", "GET", "/stores/"+f2.slug+"?preview="+tok, nil); sf["preview"] != "expired" {
		t.Fatalf("another store's page: %v", sf["preview"])
	}

	// the looks published before, and going back
	cashier.want(403, "FORBIDDEN", "GET", b1+"/delivery/history", nil)
	hist := owner.want(200, "", "GET", b1+"/delivery/history", nil)["history"].([]any)
	if len(hist) != 1 || hist[0].(map[string]any)["by"] != "O" {
		t.Fatalf("history: %v", hist)
	}
	first := fmt.Sprint(int64(hist[0].(map[string]any)["id"].(float64)))
	owner.want(200, "", "PUT", b1+"/delivery", map[string]any{"theme": "classic", "preset": "teal"})
	owner.want(200, "", "POST", b1+"/delivery/publish", map[string]any{})
	other.want(404, "NOT_FOUND", "POST", b1+"/delivery/history/"+first+"/restore", map[string]any{})
	cashier.want(403, "FORBIDDEN", "POST", b1+"/delivery/history/"+first+"/restore", map[string]any{})
	owner.want(404, "NOT_FOUND", "POST", b1+"/qr/history/"+first+"/restore", map[string]any{})
	owner.want(200, "", "POST", b1+"/delivery/history/"+first+"/restore", map[string]any{})
	if th := page("")["theme"].(map[string]any); th["preset"] != "orange" || th["tokens"].(map[string]any)["brand"] != better {
		t.Fatalf("went back to %v", th)
	}
	if h := owner.want(200, "", "GET", b1+"/delivery/history", nil)["history"].([]any); len(h) != 3 ||
		fmt.Sprint(h[0].(map[string]any)["restored_from"]) != first {
		t.Fatalf("history after going back: %v", h)
	}

	// what the store has for templates to show
	cashier.want(403, "FORBIDDEN", "GET", bid+"/theme-fit", nil)
	if fit := owner.want(200, "", "GET", bid+"/theme-fit", nil); fit["items"].(float64) < 1 || fit["slug"] != f1.slug {
		t.Fatalf("fit: %v", fit)
	}
}

// TestMapZonesOverHTTP covers who may change the delivery map and what the
// customer side gets to see.
func TestMapZonesOverHTTP(t *testing.T) {
	f, other := newFixture(t), newFixture(t)
	b := "/merchant/branches/" + fmt.Sprint(f.branchID)
	owner, cashier, stranger := login(t, f.owner), login(t, f.cashier), login(t, other.owner)
	anon := newClient(t)

	if cfg := anon.want(200, "", "GET", "/config", nil); cfg["maps_key"] != "" {
		t.Fatalf("config without a key: %v", cfg)
	}

	loc := map[string]any{"lat": 14.55, "lng": 121.02, "address": "1 Map St"}
	cashier.want(403, "FORBIDDEN", "PUT", b+"/location", loc)
	stranger.want(404, "NOT_FOUND", "PUT", b+"/location", loc)
	anon.want(401, "UNAUTHENTICATED", "PUT", b+"/location", loc)
	if br := owner.want(200, "", "PUT", b+"/location", loc); br["lat"] != 14.55 || br["address"] != "1 Map St" {
		t.Fatalf("location: %v", br)
	}

	// about 1.1 km square with the store in a corner
	square := [][]float64{{14.55, 121.02}, {14.55, 121.03}, {14.56, 121.03}, {14.56, 121.02}}
	zone := map[string]any{"name": "Near", "fee": 4900, "min_order": 0, "active": true, "polygon": square,
		"color": "#2a78d6", "eta_minutes": 25}
	cashier.want(403, "FORBIDDEN", "POST", b+"/zones", zone)
	stranger.want(404, "NOT_FOUND", "POST", b+"/zones", zone)
	bow := map[string]any{"name": "Bow", "fee": 1, "active": true,
		"polygon": [][]float64{{14.55, 121.02}, {14.56, 121.03}, {14.55, 121.03}, {14.56, 121.02}}}
	owner.want(422, "ZONE_SELF_INTERSECTS", "POST", b+"/zones", bow)
	zid := fmt.Sprint(int64(owner.want(200, "", "POST", b+"/zones", zone)["id"].(float64)))

	order := map[string]any{"ids": []any{f.zoneID}}
	owner.want(422, "VALIDATION", "PUT", b+"/zone-order", order)
	order["ids"] = []any{json.Number(zid), f.zoneID}
	cashier.want(403, "FORBIDDEN", "PUT", b+"/zone-order", order)
	owner.want(200, "", "PUT", b+"/zone-order", order)

	mode := map[string]any{"zone_mode": "map", "zone_tolerance_m": 200}
	cashier.want(403, "FORBIDDEN", "PUT", b+"/zone-mode", mode)
	if br := owner.want(200, "", "PUT", b+"/zone-mode", mode); br["zone_mode"] != "map" {
		t.Fatalf("zone mode: %v", br)
	}

	// The platform admin may look but not touch.
	if err := a.EnsurePlatformAdmin(context.Background(), "admin-map", "password1"); err != nil {
		t.Fatal(err)
	}
	admin := adminLogin(t, "admin-map")
	if zs := admin.want(200, "", "GET", b+"/menu", nil)["zones"].([]any); len(zs) != 2 ||
		len(zs[0].(map[string]any)["polygon"].([]any)) != 4 {
		t.Fatalf("admin view of zones: %v", zs)
	}
	admin.want(403, "READ_ONLY", "PUT", b+"/location", loc)
	admin.want(403, "READ_ONLY", "DELETE", b+"/zones/"+zid, nil)

	// Customers are not shown how the store divides its area: no zones, no
	// outlines, no names, no distances. They learn whether a spot can be
	// delivered to and what it costs.
	sf := anon.want(200, "", "GET", "/stores/"+f.slug, nil)
	br := sf["branch"].(map[string]any)
	if br["zone_mode"] != "map" || br["lat"] != 14.55 || len(sf["zones"].([]any)) != 0 {
		t.Fatalf("storefront: %v %v", br, sf["zones"])
	}

	at := func(lat, lng float64) map[string]any { return map[string]any{"lat": lat, "lng": lng} }
	in := anon.want(200, "", "POST", "/stores/"+f.slug+"/locate", at(14.555, 121.025))
	if in["deliverable"] != true || in["fee"] != float64(4900) || in["eta_minutes"] != float64(25) || len(in) != 4 {
		t.Fatalf("locate inside: %v", in)
	}
	out := anon.want(200, "", "POST", "/stores/"+f.slug+"/locate", at(14.60, 121.025))
	if out["deliverable"] != false || len(out) != 4 {
		t.Fatalf("locate outside: %v", out)
	}
	anon.want(422, "VALIDATION", "POST", "/stores/"+f.slug+"/locate", map[string]any{"lat": 14.5})
	anon.want(422, "VALIDATION", "POST", "/stores/"+f.slug+"/locate", at(100, 0))
	anon.want(404, "NOT_FOUND", "POST", "/stores/no-such-store/locate", at(14.5, 121))

	// Quotes follow the pin, not the zone id the browser sends.
	items := []map[string]any{{"item_id": f.itemID, "qty": 1}}
	anon.want(422, "OUT_OF_ZONE", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "delivery",
		"zone_id": f.zoneID, "items": items})
	_, refused := anon.do("POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "delivery",
		"zone_id": f.zoneID, "lat": 14.60, "lng": 121.025, "items": items})
	if e := refused["error"].(map[string]any); e["code"] != "OUT_OF_ZONE" || e["details"] != nil {
		t.Fatalf("out of range must not name the nearest area: %v", e)
	}
	q := anon.want(200, "", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "delivery",
		"zone_id": f.zoneID, "lat": 14.555, "lng": 121.025, "items": items})
	if q["zone_name"] != "" || q["zone_id"] != nil || q["totals"].(map[string]any)["delivery_fee"] != float64(4900) {
		t.Fatalf("quote: %v", q)
	}
	cust := verifiedCustomer(t)
	placed := cust.want(200, "", "POST", "/stores/"+f.slug+"/orders", map[string]any{"quote_id": q["id"],
		"customer_name": "Ann", "address_line": "1 Main"}, "Idempotency-Key", uniq("key"))
	o := owner.want(200, "", "GET", "/merchant/orders/"+fmt.Sprint(placedID(t, placed)), nil)
	if o["dest_lat"] != 14.555 || o["dest_lng"] != 121.025 || o["zone_distance_m"] != nil || o["zone_name"] != "Near" {
		t.Fatalf("order location: %v", o)
	}
	if mine := anon.want(200, "", "GET", "/customer/orders/"+placed["access_token"].(string), nil); mine["zone_name"] != "" {
		t.Fatalf("the customer's order names the area: %v", mine["zone_name"])
	}

	// ---- the address book ----
	addr := func(lat, lng float64) map[string]any {
		return map[string]any{"contact_name": "陈", "title": "mr", "phone": "0917 555 0123", "place_name": "Trump Tower",
			"place_address": "Kalayaan Ave, Makati", "lat": lat, "lng": lng, "unit": "40F 4001", "note": "call me",
			"wechat": "chen88", "telegram": "chen_tg", "line": "chen.line", "whatsapp": "+63 917 555 0123", "label": "home"}
	}
	anon.want(403, "PHONE_NOT_VERIFIED", "GET", "/customer/addresses", nil)
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", "/customer/addresses", addr(14.555, 121.025))
	bad := addr(14.555, 121.025)
	bad["phone"] = "12345"
	cust.want(422, "PHONE_TOO_SHORT", "POST", "/customer/addresses", bad)
	// WhatsApp is a number too: checked, and the error says it is WhatsApp's.
	bad = addr(14.555, 121.025)
	bad["whatsapp"] = "0917"
	if e := cust.want(422, "PHONE_TOO_SHORT", "POST", "/customer/addresses", bad); e["error"].(map[string]any)["details"].(map[string]any)["field"] != "whatsapp" {
		t.Fatalf("whatsapp refused: %v", e)
	}
	bad = addr(14.555, 121.025)
	bad["unit"] = ""
	cust.want(422, "VALIDATION", "POST", "/customer/addresses", bad)
	// The number to call may be in another country, written with its code.
	abroad := addr(14.555, 121.025)
	abroad["phone"] = "+86 138 0013 8000"
	if got := cust.want(200, "", "POST", "/customer/addresses", abroad); got["phone"] != "+8613800138000" {
		t.Fatalf("a number of another country: %v", got["phone"])
	}
	cust.want(200, "", "DELETE", "/customer/addresses/"+fmt.Sprint(int64(cust.want(200, "", "GET", "/customer/addresses", nil)["addresses"].([]any)[0].(map[string]any)["id"].(float64))), nil)
	abroad["phone"] = "+86 12"
	cust.want(422, "PHONE_TOO_SHORT", "POST", "/customer/addresses", abroad)
	// The store says which other ways to reach the customer it asks for; none at first.
	if got := anon.want(200, "", "GET", "/stores/"+f.slug, nil)["branch"].(map[string]any)["contact_fields"].([]any); len(got) != 0 {
		t.Fatalf("a new store asks for %v", got)
	}
	settings := map[string]any{"name": "T", "accept_timeout_minutes": 10, "delivery_enabled": true, "pickup_enabled": true,
		"open_time": "00:00", "close_time": "00:00", "contact_fields": []string{"fax"}}
	owner.want(422, "VALIDATION", "PUT", "/merchant/branches/"+fmt.Sprint(f.branchID)+"/settings", settings)
	settings["contact_fields"] = []string{"line", "wechat", "wechat"}
	owner.want(200, "", "PUT", "/merchant/branches/"+fmt.Sprint(f.branchID)+"/settings", settings)
	if got := fmt.Sprint(anon.want(200, "", "GET", "/stores/"+f.slug, nil)["branch"].(map[string]any)["contact_fields"]); got != "[wechat line]" {
		t.Fatalf("the store asks for %v", got)
	}
	delete(settings, "contact_fields") // saved without them, they stay
	if got := fmt.Sprint(owner.want(200, "", "PUT", "/merchant/branches/"+fmt.Sprint(f.branchID)+"/settings", settings)["contact_fields"]); got != "[wechat line]" {
		t.Fatalf("kept: %v", got)
	}
	near := cust.want(200, "", "POST", "/customer/addresses", addr(14.555, 121.025))
	if near["is_default"] != true || near["phone"] != "+639175550123" || near["whatsapp"] != "+639175550123" {
		t.Fatalf("the first address is the default: %v", near)
	}
	far := cust.want(200, "", "POST", "/customer/addresses", addr(14.60, 121.025))
	nearID, farID := fmt.Sprint(int64(near["id"].(float64))), fmt.Sprint(int64(far["id"].(float64)))
	list := cust.want(200, "", "GET", "/customer/addresses?store="+f.slug, nil)["addresses"].([]any)
	if len(list) != 2 {
		t.Fatalf("addresses: %v", list)
	}
	for _, x := range list {
		ad := x.(map[string]any)
		d := ad["delivery"].(map[string]any)
		isNear := fmt.Sprint(int64(ad["id"].(float64))) == nearID
		if d["deliverable"] != isNear || (isNear && d["fee"] != float64(4900)) || len(d) != 4 {
			t.Fatalf("delivery to %v: %v", ad["id"], d)
		}
	}
	if plain := cust.want(200, "", "GET", "/customer/addresses", nil)["addresses"].([]any); plain[0].(map[string]any)["delivery"] != nil {
		t.Fatal("without a store there is nothing to say about delivery")
	}

	// Someone else's address is not theirs to use, see, change or delete.
	guest := verifiedCustomer(t)
	if l := guest.want(200, "", "GET", "/customer/addresses", nil)["addresses"].([]any); len(l) != 0 {
		t.Fatalf("another customer sees %d addresses", len(l))
	}
	guest.want(404, "ADDRESS_NOT_FOUND", "PUT", "/customer/addresses/"+nearID, addr(14.555, 121.025))
	guest.want(404, "ADDRESS_NOT_FOUND", "DELETE", "/customer/addresses/"+nearID, nil)
	guest.want(404, "ADDRESS_NOT_FOUND", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "delivery",
		"address_id": near["id"], "items": items})
	anon.want(403, "PHONE_NOT_VERIFIED", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "delivery",
		"address_id": near["id"], "items": items})

	// An order to a saved address: the pin decides, and the order keeps a copy.
	cust.want(422, "OUT_OF_ZONE", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "delivery",
		"address_id": far["id"], "items": items})
	q = cust.want(200, "", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "delivery",
		"address_id": near["id"], "lat": 14.60, "lng": 121.025, "items": items}) // a pin sent alongside is ignored
	if q["zone_name"] != "" || q["totals"].(map[string]any)["delivery_fee"] != float64(4900) {
		t.Fatalf("quote for an address: %v", q)
	}
	placed = cust.want(200, "", "POST", "/stores/"+f.slug+"/orders", map[string]any{"quote_id": q["id"]},
		"Idempotency-Key", uniq("key"))
	o = owner.want(200, "", "GET", "/merchant/orders/"+fmt.Sprint(placedID(t, placed)), nil)
	if o["customer_name"] != "陈" || o["address_line"] != "Trump Tower, Kalayaan Ave, Makati" || o["address_unit"] != "40F 4001" ||
		o["address_note"] != "call me" || o["dest_lat"] != 14.555 || o["zone_name"] != "Near" {
		t.Fatalf("order to an address: %v", o)
	}
	if o["contact_phone"] != "+639175550123" || o["contact_title"] != "mr" || o["contact_wechat"] != "chen88" || o["address_photo"] != false ||
		o["contact_line"] != "chen.line" || o["contact_telegram"] != "" || o["contact_whatsapp"] != "" { // only what the store asks for
		t.Fatalf("the order's contact details: %v", o)
	}
	// A photo of the door: the customer adds it, the store sees it with the order, nobody else does.
	orderPath := "/merchant/orders/" + fmt.Sprint(placedID(t, placed))
	owns := int64(cust.want(200, "", "GET", "/customer/session", nil)["customer_id"].(float64))
	nearN := int64(near["id"].(float64))
	jpeg := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, make([]byte, 64)...)
	if _, err := a.SaveAddressPhoto(context.Background(), owns, nearN, app.Upload{Data: []byte("not a photo")}); err == nil {
		t.Fatal("a photo must be a JPEG")
	}
	if _, err := a.SaveAddressPhoto(context.Background(), owns+100000, nearN, app.Upload{Data: jpeg}); err == nil {
		t.Fatal("someone else's address took a photo")
	}
	if st, _ := owner.do("GET", orderPath+"/address-photo", nil); st != 404 {
		t.Fatalf("no photo yet: %d", st)
	}
	if ad, err := a.SaveAddressPhoto(context.Background(), owns, nearN, app.Upload{Data: jpeg}); err != nil || ad.PhotoAt == nil {
		t.Fatalf("saving the photo: %v %v", ad, err)
	}
	if st, _ := owner.do("GET", orderPath+"/address-photo", nil); st != 200 {
		t.Fatalf("the store reads the photo: %d", st)
	}
	// kept sealed with the door key (docs/SECURITY_DESIGN.md §6.2.1), opened for those who may see it
	var stored []byte
	var object *string
	err := a.DB.QueryRow(context.Background(), `SELECT image, object FROM customer_address_photos WHERE address_id=$1`, nearN).Scan(&stored, &object)
	if err == nil && object != nil && objectsInUse != nil { // TestFilesInObjectStore: in the bucket
		var key string
		if err = a.DB.QueryRow(context.Background(), `SELECT key FROM uploads WHERE token=$1 AND bucket='private'`, *object).Scan(&key); err == nil {
			stored, err = objectsInUse.Get(context.Background(), storage.Private, key, 1<<20, "")
		}
	}
	if err != nil || len(stored) == 0 || stored[0] != 0x02 || bytes.Contains(stored, jpeg[:4]) {
		t.Fatalf("the door photo is kept as it was sent: %v % x", err, stored[:min(len(stored), 8)])
	}
	if ph, err := a.OrderAddressPhoto(context.Background(), placedID(t, placed)); err != nil || !bytes.Equal(ph.Data, jpeg) {
		t.Fatalf("the store's copy of the photo: %v", err)
	}
	if _, err := a.SaveAddressPhoto(context.Background(), owns, nearN, app.Upload{Token: "straight-to-the-bucket"}); err == nil {
		t.Fatal("a door photo put in the bucket by the browser was taken")
	}
	withPhoto := false
	for _, x := range cust.want(200, "", "GET", "/customer/addresses", nil)["addresses"].([]any) {
		ad := x.(map[string]any)
		withPhoto = withPhoto || (ad["id"] == near["id"] && ad["photo_at"] != nil)
	}
	if !withPhoto {
		t.Fatal("the address book does not say the address has a photo")
	}
	if st, _ := cust.do("GET", "/customer/addresses/"+nearID+"/photo", nil); st != 200 {
		t.Fatalf("the customer reads the photo: %d", st)
	}
	if st, _ := guest.do("GET", "/customer/addresses/"+nearID+"/photo", nil); st != 404 {
		t.Fatalf("another customer reads the photo: %d", st)
	}
	if st, _ := anon.do("GET", orderPath+"/address-photo", nil); st != 401 {
		t.Fatalf("without a login the order's photo answers %d", st)
	}
	if o = owner.want(200, "", "GET", orderPath, nil); o["address_photo"] != true {
		t.Fatalf("the order does not say there is a photo: %v", o["address_photo"])
	}
	cust.want(200, "", "DELETE", "/customer/addresses/"+nearID+"/photo", nil)
	if st, _ := owner.do("GET", orderPath+"/address-photo", nil); st != 404 {
		t.Fatalf("a removed photo is still served: %d", st)
	}
	// Moving the pin out of range after the quote stops the order.
	q = cust.want(200, "", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "delivery",
		"address_id": near["id"], "items": items})
	moved := cust.want(200, "", "PUT", "/customer/addresses/"+nearID, addr(14.60, 121.025))
	if moved["is_default"] != false {
		t.Fatalf("an edit that does not ask for the default drops it: %v", moved)
	}
	cust.want(422, "OUT_OF_ZONE", "POST", "/stores/"+f.slug+"/orders", map[string]any{"quote_id": q["id"]},
		"Idempotency-Key", uniq("key"))
	// A deleted address cannot be ordered to; the earlier order still has its copy.
	cust.want(200, "", "PUT", "/customer/addresses/"+nearID, addr(14.555, 121.025))
	q = cust.want(200, "", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "delivery",
		"address_id": near["id"], "items": items})
	cust.want(200, "", "DELETE", "/customer/addresses/"+nearID, nil)
	cust.want(404, "ADDRESS_NOT_FOUND", "DELETE", "/customer/addresses/"+nearID, nil)
	cust.want(404, "ADDRESS_NOT_FOUND", "POST", "/stores/"+f.slug+"/orders", map[string]any{"quote_id": q["id"]},
		"Idempotency-Key", uniq("key"))
	if o = owner.want(200, "", "GET", "/merchant/orders/"+fmt.Sprint(placedID(t, placed)), nil); o["address_unit"] != "40F 4001" {
		t.Fatalf("the order lost its address: %v", o)
	}
	// the book holds a limited number
	cust.want(200, "", "DELETE", "/customer/addresses/"+farID, nil)
	me := int64(cust.want(200, "", "GET", "/customer/session", nil)["customer_id"].(float64))
	lat, lng := 14.555, 121.025
	for i := 0; i < app.MaxAddresses; i++ { // straight to the app: the HTTP rate limit is not what is tested here
		if _, err := a.SaveAddress(context.Background(), me, 0, app.AddressInput{ContactName: "陈", Phone: "9175550123",
			PlaceName: "Trump Tower", Unit: "4001", Lat: &lat, Lng: &lng, IsDefault: i%2 == 0}); err != nil {
			t.Fatal(err)
		}
	}
	cust.want(409, "ADDRESS_LIMIT", "POST", "/customer/addresses", addr(14.555, 121.025))
	list = cust.want(200, "", "GET", "/customer/addresses", nil)["addresses"].([]any)
	defaults := 0
	for _, x := range list {
		if x.(map[string]any)["is_default"] == true {
			defaults++
		}
	}
	if len(list) != app.MaxAddresses || defaults != 1 {
		t.Fatalf("%d addresses, %d defaults", len(list), defaults)
	}

	// Removing the only drawn zone is allowed; customers are then out of range everywhere.
	stranger.want(404, "NOT_FOUND", "DELETE", b+"/zones/"+zid, nil)
	cashier.want(403, "FORBIDDEN", "DELETE", b+"/zones/"+zid, nil)
	owner.want(200, "", "DELETE", b+"/zones/"+zid, nil)
	owner.want(404, "NOT_FOUND", "DELETE", b+"/zones/"+zid, nil)
	anon.want(422, "OUT_OF_ZONE", "POST", "/stores/"+f.slug+"/quotes", map[string]any{"service_type": "delivery",
		"lat": 14.555, "lng": 121.025, "items": items})
}
