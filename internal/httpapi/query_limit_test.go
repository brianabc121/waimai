package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/brianabc121/waimai/internal/config"
	"github.com/brianabc121/waimai/internal/db"
	"github.com/brianabc121/waimai/internal/httpapi"
)

// LT4 (docs/IM_PERF_DESIGN.md): the queries of a request run for 30 seconds
// at most, those of an export and of what an administrator sets off for two
// minutes; one the database stopped is in the list of errors under its own
// code and on the back office's front page.
func TestQueryLimit(t *testing.T) {
	if a == nil {
		t.Skip("no database")
	}
	ctx := context.Background()
	pool, err := db.ConnectAPI(ctx, dbURL, 1, db.APILimit, false)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	m := a.NewMetrics(t.Logf)
	came := int64(100)
	m.Hints = func() int64 { return came }
	s := httpapi.NewServer(a, config.Config{}, httpapi.NewHub())
	s.Metrics = m
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.ContextWithFallback = true
	r.Use(httpapi.RequestID, s.MetricsMiddleware(), httpapi.LongQueries)
	limit := func(c *gin.Context) {
		var v string
		if err := pool.QueryRow(c, `SHOW statement_timeout`).Scan(&v); err != nil {
			httpapi.Fail(c, err)
			return
		}
		c.String(200, v)
	}
	r.GET("/api/v1/merchant/branches/:bid/bills", limit)
	r.GET("/api/v1/admin/ai-usage/export", limit)
	r.GET("/api/v1/admin/orders", limit)
	r.POST("/api/v1/admin/wallet-check", limit)
	// files with no word of it after the "?" (review 1184f67 B28b-5)
	files := []string{"/api/v1/merchant/branches/:bid/stock/recipes/sheet", "/api/v1/merchant/branches/:bid/parcel/import/inbound",
		"/api/v1/merchant/branches/:bid/parcel/import/steps", "/api/v1/merchant/branches/:bid/homes/import", "/api/v1/merchant/branches/:bid/stock/opening"}
	for _, p := range files {
		r.POST(p, limit)
	}
	r.GET("/api/v1/slow", func(c *gin.Context) {
		httpapi.Fail(c, fmt.Errorf("read: %w", &pgconn.PgError{Code: "57014", Message: "canceling statement due to statement timeout"}))
	})
	ts := httptest.NewServer(r)
	defer ts.Close()
	get := func(method, path string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(method, ts.URL+path, nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b := make([]byte, 400)
		n, _ := res.Body.Read(b)
		return res.StatusCode, string(b[:n])
	}
	for _, x := range [][3]string{
		{"GET", "/api/v1/merchant/branches/1/bills", "30s"}, {"GET", "/api/v1/merchant/branches/1/bills?from=2026-01-01&format=xlsx", "2min"},
		{"GET", "/api/v1/merchant/branches/1/bills", "30s"}, {"GET", "/api/v1/admin/ai-usage/export", "2min"},
		{"GET", "/api/v1/admin/orders", "30s"}, {"POST", "/api/v1/admin/wallet-check", "2min"},
	} {
		if code, got := get(x[0], x[1]); code != 200 || got != x[2] {
			t.Errorf("%s %s: %d %q, want %s", x[0], x[1], code, got, x[2])
		}
	}

	for _, p := range files {
		if code, got := get("POST", strings.Replace(p, ":bid", "1", 1)); code != 200 || got != "2min" {
			t.Errorf("%s: %d %q, want 2min", p, code, got)
		}
	}

	admin := adminClient(t)
	dbState := func() map[string]any {
		t.Helper()
		return admin.want(200, "", "GET", "/admin/overview", nil)["db"].(map[string]any)
	}
	before := dbState()["stopped"].(float64)
	if code, _ := get("GET", "/api/v1/slow"); code != 500 {
		t.Fatalf("a query that was stopped: %d", code)
	}
	if err := m.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	came += 5000
	if err := m.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	// (the other tests want a healthy front page)
	t.Cleanup(func() {
		_, _ = a.DB.Exec(ctx, `DELETE FROM api_errors WHERE route = '/api/v1/slow'`)
		m.Stop()
	})
	now := dbState()
	if now["stopped"].(float64) != before+1 || now["state"] != "warn" || now["hints"].(float64) < 300 || now["hints_most"].(float64) < now["hints"].(float64) {
		t.Fatalf("the front page: %v, before %v stopped", now, before)
	}
	l := admin.want(200, "", "GET", "/admin/metrics/errors?status=5", nil)["items"].([]any)
	if len(l) == 0 || l[0].(map[string]any)["code"] != "DB_TIMEOUT" {
		t.Fatalf("the list of errors: %v", l)
	}
}
