package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Review 5b80f72 B12b-10: what a caller chooses is not a cell of its own.
// Methods nobody routes are counted together, a status outside 100–599 is
// class 0, and the cells kept between two writes have an end.
func TestMetricsCellsHaveAnEnd(t *testing.T) {
	m := (&App{}).NewMetrics(nil)
	at := time.Unix(1_800_000_000, 0)
	for i := range 1000 {
		m.Observe(at, fmt.Sprintf("AAAA%d", i), "unmatched", 404, time.Millisecond)
	}
	m.Observe(at, "GET", "unmatched", 404, time.Millisecond)
	m.Observe(at, "GET", "unmatched", 999, time.Millisecond)
	if len(m.cells) != 3 {
		t.Fatalf("1000 made-up methods, a GET and a status 999: %d cells, want 3 (OTHER 4xx, GET 4xx, GET class 0)", len(m.cells))
	}
	other := m.cells[metricKey{minute: at.Truncate(time.Minute).Unix(), method: "OTHER", route: "unmatched", class: 4}]
	if other == nil || other.count != 1000 {
		t.Fatalf("the made-up methods together: %+v", other)
	}
	for i := range metricCellsMax + 50 {
		m.Observe(at, "GET", fmt.Sprintf("/api/v1/r%d", i), 200, time.Millisecond)
	}
	if len(m.cells) > metricCellsMax+1 {
		t.Fatalf("%d cells kept, want %d and one for the rest at most", len(m.cells), metricCellsMax)
	}
	rest := m.cells[metricKey{minute: at.Truncate(time.Minute).Unix(), method: "OTHER", route: "other", class: 2}]
	if rest == nil || rest.count != 53 {
		t.Fatalf("the requests past the last cell: %+v, want 53 counted together", rest)
	}
}

// Review 5b80f72 B12b-23: every character of a password the platform makes
// is as likely as any other. Of 560,000, each of the 56 comes up 10,000
// times, give or take a few hundred; taken modulo 56 the first 32 came up
// about 10,940 times and the others 8,750.
func TestRandomPasswordEven(t *testing.T) {
	const n = 560_000
	pw := randomPassword(n)
	if len(pw) != n {
		t.Fatalf("%d characters, want %d", len(pw), n)
	}
	seen := map[rune]int{}
	for _, c := range pw {
		seen[c]++
	}
	if len(seen) != len(passwordAlphabet) {
		t.Fatalf("%d different characters, want %d", len(seen), len(passwordAlphabet))
	}
	for _, c := range passwordAlphabet {
		if k := seen[c]; k < 9_400 || k > 10_600 {
			t.Fatalf("%q came up %d times in %d, want about 10,000", c, k, n)
		}
	}
	if got := randomPassword(14); len(got) != 14 {
		t.Fatalf("a password of 14: %q", got)
	}
}

// permsFromTheStart are the permissions the table of role permissions began
// with (migration 00053): every row has had the chance to hold them.
var permsFromTheStart = []string{
	PermOrderView, PermOrderHandle, PermOrderManual, PermOrderCancel, PermOrderAftersale,
	PermTableUse, PermTableManage, PermMemberView, PermMemberEdit, PermChatReply, PermChatSettings,
	PermSupport, PermMenuSoldOut, PermMenuEdit, PermMenuTranslate, PermStoreDesign, PermPromo, PermMall,
	PermCash, PermBills, PermRiderView, PermDeliveryMap, PermStaffView, PermStaffManage, PermStaffAttend,
	PermStaffReports, PermSettings, PermKitchenScreen,
}

// M2-4: a permission that a role has by default and that came after the table
// must be given, by a migration, to the rows stores saved before it; without
// that a store that once changed its roles cannot use the new feature and
// nothing says why. Whoever adds a default permission meets this test.
func TestDefaultPermsReachSavedRows(t *testing.T) {
	files, err := filepath.Glob("../db/migrations/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("migrations: %v %d", err, len(files))
	}
	given := map[string]bool{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		up, _, _ := strings.Cut(string(b), "-- +goose Down")
		if !strings.Contains(up, "UPDATE branch_role_perms") {
			continue
		}
		for _, d := range PermCatalog {
			if strings.Contains(up, "'"+d.Code+"'") || strings.Contains(up, "{"+d.Code+"}") {
				given[d.Code] = true
			}
		}
	}
	for _, d := range PermCatalog {
		if !d.Cashier && !d.Manager {
			continue
		}
		if slices.Contains(permsFromTheStart, d.Code) || given[d.Code] {
			continue
		}
		t.Errorf("%s is on by default, but no migration adds it to the rows of branch_role_perms that stores saved before it", d.Code)
	}
}
