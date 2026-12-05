package app_test

import (
	"context"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// The platform opening a conversation it is not part of says why; it is
// noted once in 30 minutes per conversation; more than 50 conversations in
// an hour raise an alert (docs/SECURITY_DESIGN.md SEC-8).
func TestViewLogs(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, true)
	cust, _ := customer(t)
	var thread int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO chat_threads (customer_id, branch_id) VALUES ($1,$2) RETURNING id`, cust, s.branchID).Scan(&thread))

	name := uniq("adm")
	noErr(t, a.EnsurePlatformAdmin(ctx, name, "password1"))
	var id int64
	noErr(t, a.DB.QueryRow(ctx, `SELECT id FROM users WHERE username=$1`, name).Scan(&id))
	actor := app.AdminActor{ID: id, IP: "203.0.113.7"}
	ref := app.ViewRef{Kind: app.ViewStoreChat, TargetID: thread}

	wantCode(t, a.LogView(ctx, actor, ref, app.ViewReason{}), "VIEW_REASON")
	wantCode(t, a.LogView(ctx, actor, ref, app.ViewReason{Reason: "curious"}), "VIEW_REASON")
	wantCode(t, a.LogView(ctx, actor, ref, app.ViewReason{Reason: "other", Note: "  "}), "VIEW_REASON")
	noErr(t, a.LogView(ctx, actor, ref, app.ViewReason{Reason: "other", Note: " 商家说顾客骂人 "}))
	noErr(t, a.LogView(ctx, actor, ref, app.ViewReason{Reason: "report"})) // again within 30 minutes: noted once
	// by the store and the customer, as the platform's view of a store asks
	noErr(t, a.LogView(ctx, actor, app.ViewRef{Kind: app.ViewStoreChat, BranchID: s.branchID, CustomerID: cust}, app.ViewReason{Reason: "dispute"}))
	// a conversation that does not exist is not noted
	noErr(t, a.LogView(ctx, actor, app.ViewRef{Kind: app.ViewRiderChat, TargetID: -1}, app.ViewReason{Reason: "report"}))

	page, err := a.ViewLogs(ctx, app.ViewLogFilter{UserID: id})
	noErr(t, err)
	if page.Total != 1 || len(page.Logs) != 1 {
		t.Fatalf("noted once: %+v", page)
	}
	l := page.Logs[0]
	if l.Kind != app.ViewStoreChat || l.TargetID != thread || l.Reason != "other" || l.Note != "商家说顾客骂人" || l.IP != "203.0.113.7" ||
		l.Store == "" || l.Customer == "" || l.Who == "" {
		t.Fatalf("the note: %+v", l)
	}
	if p, err := a.ViewLogs(ctx, app.ViewLogFilter{UserID: id, Kind: app.ViewGroup}); err != nil || p.Total != 0 {
		t.Fatalf("by kind: %+v %v", p, err)
	}

	// 50 more conversations in the hour: the 51st raises the alert, once
	_, err = a.DB.Exec(ctx, `INSERT INTO admin_view_logs (user_id, kind, target_id, reason, ip)
		SELECT $1, 'group', g, 'report', '' FROM generate_series(1000000001, 1000000049) g`, id)
	noErr(t, err)
	noErr(t, a.LogView(ctx, actor, app.ViewRef{Kind: app.ViewStoreChat, TargetID: thread}, app.ViewReason{Reason: "report"})) // noted already
	alerts := func() (n int) {
		noErr(t, a.DB.QueryRow(ctx, `SELECT count(*) FROM admin_view_alerts WHERE user_id=$1`, id).Scan(&n))
		return n
	}
	if alerts() != 0 {
		t.Fatal("50 is not more than 50")
	}
	cust2, _ := customer(t)
	var thread2 int64
	noErr(t, a.DB.QueryRow(ctx, `INSERT INTO chat_threads (customer_id, branch_id) VALUES ($1,$2) RETURNING id`, cust2, s.branchID).Scan(&thread2))
	noErr(t, a.LogView(ctx, actor, app.ViewRef{Kind: app.ViewStoreChat, TargetID: thread2}, app.ViewReason{Reason: "report"}))
	if alerts() != 1 {
		t.Fatal("51 conversations in an hour")
	}
	page, err = a.ViewLogs(ctx, app.ViewLogFilter{UserID: id})
	noErr(t, err)
	found := false
	for _, al := range page.Alerts {
		found = found || (al.UserID == id && al.Views == 51)
	}
	if !found || page.Total != 51 {
		t.Fatalf("the alert on the page: %+v", page.Alerts)
	}
}
