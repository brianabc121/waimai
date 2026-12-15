package httpapi

import (
	"crypto/tls"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/gin-gonic/gin"
)

// Review 5b80f72, batch 4: what each side reads of an order.

// staffOrder is an order as the desk reads it, with everything about the
// staff, the money and the customer that other people are not to see.
func staffOrder() *app.Order {
	lat := 14.55
	return &app.Order{
		CustomerName: "Ann", CustomerPhone: "+639170000001", AddressLine: "1 Main", DestLat: &lat, StaffNote: "老板同意免运费",
		PlacedBy: "Li Wei", ShiftName: "早班", AdjBy: "Li Wei", AdjReason: "熟客",
		Items:           []app.OrderItem{{BatchBy: "Li Wei", StartedBy: "阿明"}},
		Batches:         []app.OrderBatch{{By: "Li Wei"}},
		Voids:           []app.OrderVoid{{By: "Li Wei", ApprovedBy: "店长", WasStatus: "preparing", Wasted: true}},
		Refunds:         []app.OrderRefund{{By: "Li Wei", ApprovedBy: "店长"}},
		OverpaidRefunds: []app.OverpaidRefund{{Amount: 2000, By: "Li Wei"}},
		OverpaidOpen:    true, Overpaid: 2000, OverpaidBack: 2000, Refunded: 500, RefundOpen: true,
		PackPaid: 300, Tips: []app.OrderTip{{StaffName: "阿明", Amount: 100}},
		Totals: app.Totals{Total: 13800},
	}
}

// B30-5: the customer's page names nobody of the store, the one who gave
// back what was paid over included; the kitchen reads no money.
func TestOrderViewsKeepTheStoreToItself(t *testing.T) {
	o := customerView(staffOrder())
	if o.OverpaidRefunds[0].By != "" || o.OverpaidOpen || o.Voids[0].By != "" || o.Refunds[0].By != "" || o.StaffNote != "" ||
		o.Items[0].BatchBy != "" || o.Batches[0].By != "" || o.AdjBy != "" || o.ShiftName != "" {
		t.Fatalf("the customer reads the store's people: %+v", o)
	}
	if o.OverpaidRefunds[0].Amount != 2000 || o.Totals.Total != 13800 {
		t.Fatalf("the customer's own money went from their page: %+v", o)
	}
	k := kitchenView(staffOrder())
	if k.PackPaid != 0 || k.Tips != nil || k.Refunded != 0 || k.RefundOpen || k.Overpaid != 0 || k.OverpaidBack != 0 ||
		k.OverpaidOpen || k.OverpaidRefunds != nil || k.Totals.Total != 0 || k.AddressLine != "" || k.DestLat != nil {
		t.Fatalf("the kitchen reads money or the address: %+v", k)
	}
	if k.CustomerName != "Ann" || k.Items[0].StartedBy != "阿明" {
		t.Fatalf("the kitchen's own: %+v", k)
	}
}

// B30-4, B02-4: the guests at a table read their bill as a customer reads
// an order: no staff names, no notes of the store's, no tags of the sitting.
func TestGuestViewIsTheCustomers(t *testing.T) {
	b := guestView(&app.Bill{Tags: []string{"生日", "熟客"}, Order: staffOrder()})
	o := b.Order
	if len(b.Tags) != 0 || o.Voids[0].By != "" || o.Voids[0].ApprovedBy != "" || o.Voids[0].WasStatus != "" || o.Voids[0].Wasted ||
		o.Items[0].BatchBy != "" || o.Items[0].StartedBy != "" || o.Batches[0].By != "" || o.StaffNote != "" || o.PlacedBy != "" ||
		o.AdjBy != "" || o.AdjReason != "" || o.ShiftName != "" || o.Delivery != nil || o.Cash != nil {
		t.Fatalf("the guests read the store's side: tags %v, order %+v", b.Tags, o)
	}
	if o.Totals.Total != 13800 {
		t.Fatal("the guests' bill lost its total")
	}
	if guestView(nil) != nil {
		t.Fatal("no bill")
	}
}

// B31-5: the address of the site in a public page is the one the request
// was made to, never what the caller says in Origin.
func TestRequestOriginIsTheHost(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, c := range []struct {
		host, proto string
		tls         bool
		want        string
	}{
		{"order.example.com", "", false, "http://order.example.com"},
		{"order.example.com", "https", false, "https://order.example.com"},
		{"order.example.com:8443", "", true, "https://order.example.com:8443"},
	} {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequest("GET", "/api/v1/link-preview?u=/s/shop", nil)
		ctx.Request.Host = c.host
		ctx.Request.Header.Set("Origin", "https://evil.example")
		if c.proto != "" {
			ctx.Request.Header.Set("X-Forwarded-Proto", c.proto)
		}
		if c.tls {
			ctx.Request.TLS = &tls.ConnectionState{}
		}
		if got := requestOrigin(ctx); got != c.want {
			t.Errorf("%s: %q, want %q", c.host, got, c.want)
		}
	}
}

// B32-9: what is filled in for a licence comes in a header, never in the
// address, which every access log on the way writes down.
func TestLicenceAnswersOnlyInTheHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	read := func(query, header string) (map[string]string, error) {
		ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
		ctx.Request = httptest.NewRequest("POST", "/api/v1/merchant/branches/1/licences/2/photo?"+query, nil)
		if header != "" {
			ctx.Request.Header.Set("X-Licence-Answers", header)
		}
		return licenceAnswers(ctx)
	}
	got, err := read("upload=t&number=A123&holder=Lin", "")
	if err != nil || len(got) != 0 {
		t.Fatalf("answers from the address: %v %v", got, err)
	}
	got, err = read("upload=t", url.QueryEscape(`{"number":"A123","holder":"林 小姐"}`))
	if err != nil || got["number"] != "A123" || got["holder"] != "林 小姐" {
		t.Fatalf("answers from the header: %v %v", got, err)
	}
	if _, err := read("", "not json"); err == nil {
		t.Fatal("a header that is not the answers")
	}
}
