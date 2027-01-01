package httpapi

import (
	"slices"
	"strings"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
	"github.com/brianabc121/waimai/internal/config"
)

// Every part of a store's back office is a feature's or 普通版's
// (docs/MERCHANT_FEATURES_DESIGN.md §14): a new one fails here until it is
// sorted, so that the writes of a feature turned off are held (GJ8).
func TestFeatureRoutesSorted(t *testing.T) {
	s := NewServer(&app.App{}, config.Config{}, NewHub())
	keys := app.SwitchableFeatures()
	seen := map[string]bool{}
	var unsorted []string
	for _, r := range s.Router().Routes() {
		rest, ok := strings.CutPrefix(r.Path, bo)
		if !ok {
			continue
		}
		seg, _, _ := strings.Cut(rest, "/")
		seen[seg] = true
		_, isFeature := featureSegs[seg]
		isBasic := slices.Contains(basicSegs, seg)
		switch {
		case isFeature && isBasic:
			t.Errorf("%s is in both featureSegs and basicSegs", seg)
		case !isFeature && !isBasic && !slices.Contains(unsorted, seg):
			unsorted = append(unsorted, seg)
		}
	}
	if len(unsorted) > 0 {
		t.Fatalf(`parts of the back office neither a feature's nor 普通版's: name each in feature_gate.go, in featureSegs with the feature whose pages write it, or in basicSegs
  %s`, strings.Join(unsorted, "\n  "))
	}
	for seg, key := range featureSegs {
		if !seen[seg] {
			t.Errorf("featureSegs: no route of %s", seg)
		}
		if !slices.Contains(keys, key) {
			t.Errorf("featureSegs: %s → %s, which is not a feature a store switches", seg, key)
		}
	}
	for _, seg := range basicSegs {
		if !seen[seg] {
			t.Errorf("basicSegs: no route of %s", seg)
		}
	}
	// the workbench's writes named are ones there are
	work := map[string]bool{}
	for _, r := range s.Router().Routes() {
		if rest, ok := strings.CutPrefix(r.Path, "/api/v1/work/"); ok && r.Method != "GET" {
			seg, _, _ := strings.Cut(rest, "/")
			work[seg] = true
		}
	}
	for seg, key := range workSegs {
		if !work[seg] || !slices.Contains(keys, key) {
			t.Errorf("workSegs: %s → %s", seg, key)
		}
	}
	// the stable API's 库存 is held too, its other writes are the basics'
	if got := routeFeature("POST", "/open/v1/stores/:store/stock/receipts"); got != "stock" {
		t.Errorf("open stock: %q", got)
	}
	if got := routeFeature("POST", "/open/v1/stores/:store/members"); got != "" {
		t.Errorf("open members: %q", got)
	}
	if got := routeFeature("POST", bo+"features/:key"); got != "" {
		t.Errorf("the switch itself: %q", got)
	}
	// what settles the money of before stays (GJ7), and is a route there is
	routes := map[string]bool{}
	for _, r := range s.Router().Routes() {
		routes[r.Method+" "+r.Path] = true
	}
	for _, k := range featureKept {
		if !routes[k] {
			t.Errorf("featureKept: no route %s", k)
		}
		method, route, _ := strings.Cut(k, " ")
		if got := routeFeature(method, route); got != "" {
			t.Errorf("kept %s: %q", k, got)
		}
	}
	if got := routeFeature("POST", bo+"group-runs/:id/close"); got != "group_runs" {
		t.Errorf("a group order closed now: %q", got)
	}
}
