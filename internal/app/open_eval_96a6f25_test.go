package app_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/brianabc121/waimai/internal/app"
)

// 开放 API 评估 96a6f25 (docs/OPEN_API_DESIGN.md §14.1), what of it is the
// app's own; the rest is in internal/httpapi/open_eval_96a6f25_test.go.

// 第 4 批. The owner is told of a key that expires within 14 days, once for
// the date it is set to, and of a key nobody used for 90 days, once until
// it is used again (§5.2); the keys' page marks both for as long as they hold.
func TestEvalOpenKeyReminders(t *testing.T) {
	a := need(t)
	ctx := context.Background()
	s := newStore(t, false)
	u := ownerUser(t, s.ownerName)
	u.TwoStep = true
	desk := fmt.Sprintf("s_%d", s.branchID)

	// what the platform's messages told this store
	var told []string
	old := a.SendTap
	a.SendTap = func(from, to, kind, text, ex string, send func() error) error {
		if to == desk && strings.HasPrefix(text, "开放接口：密钥") {
			told = append(told, text)
		}
		return send()
	}
	t.Cleanup(func() { a.SendTap = old })

	key := func(label string) *app.OpenKey {
		t.Helper()
		k, _, err := a.CreateOpenKey(ctx, u, s.branchID, app.OpenKeyInput{Name: uniq(label), BranchIDs: []int64{s.branchID},
			Perms: []string{"order.view"}, Password: "password1"})
		noErr(t, err)
		return k
	}
	set := func(k *app.OpenKey, what string) {
		t.Helper()
		_, err := a.DB.Exec(ctx, `UPDATE api_keys SET `+what+` WHERE id=$1`, k.ID)
		noErr(t, err)
	}
	soon, far, none, gone := key("快到期"), key("还早"), key("不到期"), key("作废了")
	stale, never, fresh, lapsed := key("很久没用"), key("从没用过"), key("昨天用过"), key("过期了")
	set(soon, `expires_at = now() + interval '10 days', last_used_at = now()`)
	set(far, `expires_at = now() + interval '20 days', last_used_at = now()`)
	set(none, `expires_at = NULL, last_used_at = now()`)
	set(gone, `expires_at = now() + interval '5 days', last_used_at = now() - interval '200 days'`)
	noErr(t, a.RevokeOpenKey(ctx, u, s.branchID, gone.ID, "不用了", "password1"))
	set(stale, `expires_at = NULL, last_used_at = now() - interval '100 days'`)
	set(never, `expires_at = NULL, created_at = now() - interval '91 days'`)
	set(fresh, `expires_at = NULL, last_used_at = now() - interval '1 day'`)
	set(lapsed, `expires_at = now() - interval '1 day', last_used_at = now() - interval '120 days'`)

	look := func() []string {
		t.Helper()
		told = nil
		_, err := a.RemindOpenKeys(ctx)
		noErr(t, err)
		return told
	}
	about := func(texts []string, k *app.OpenKey) string {
		for _, x := range texts {
			if strings.Contains(x, "「"+k.Name+"」") {
				return x
			}
		}
		return ""
	}
	loc, err := time.LoadLocation("Asia/Manila")
	noErr(t, err)
	day := func(d time.Duration) string { return time.Now().Add(d).In(loc).Format("2006-01-02") }

	// the first look: the key 10 days from its end, the two nobody uses
	first := look()
	if len(first) != 3 {
		t.Fatalf("told %d things: %v", len(first), first)
	}
	if x := about(first, soon); !strings.Contains(x, "还有 10 天到期（"+day(10*24*time.Hour)+"）") || !strings.Contains(x, soon.Hint) {
		t.Fatalf("the key about to expire: %q", x)
	}
	if x := about(first, stale); !strings.Contains(x, "已经 100 天没有被用过了（最后一次是 "+day(-100*24*time.Hour)+"）") {
		t.Fatalf("the key long unused: %q", x)
	}
	if x := about(first, never); !strings.Contains(x, "已经 91 天没有被用过了") || !strings.Contains(x, "建好以后一次都没用过") {
		t.Fatalf("the key never used: %q", x)
	}
	// once each
	if again := look(); len(again) != 0 {
		t.Fatalf("told again: %v", again)
	}

	// the keys' page marks them for as long as it is so
	marks := func() map[int64][2]bool {
		t.Helper()
		list, err := a.OpenKeys(ctx, u, s.branchID)
		noErr(t, err)
		m := map[int64][2]bool{}
		for _, k := range list {
			m[k.ID] = [2]bool{k.ExpiresSoon, k.Unused}
		}
		return m
	}
	m := marks()
	for _, c := range []struct {
		k            *app.OpenKey
		soon, unused bool
	}{{soon, true, false}, {far, false, false}, {none, false, false}, {gone, false, false}, {stale, false, true},
		{never, false, true}, {fresh, false, false}, {lapsed, false, false}} {
		if m[c.k.ID] != [2]bool{c.soon, c.unused} {
			t.Fatalf("%s: expires soon, unused = %v, want %v %v", c.k.Name, m[c.k.ID], c.soon, c.unused)
		}
	}

	// a new date is told again when its 14 days come; the same date is not
	set(soon, `expires_at = now() + interval '12 days'`)
	set(far, `expires_at = now() + interval '14 days' - interval '1 minute'`)
	next := look()
	if len(next) != 2 || !strings.Contains(about(next, soon), "还有 12 天到期") || !strings.Contains(about(next, far), "还有 14 天到期") {
		t.Fatalf("new dates: %v", next)
	}
	// used again, the key is not unused; unused for 90 days after that, it is told once more
	noErr(t, a.TouchOpenKey(ctx, stale.ID, "203.0.113.9"))
	if m := marks(); m[stale.ID][1] {
		t.Fatal("a key used just now still marked unused")
	}
	if x := look(); len(x) != 0 {
		t.Fatalf("told of a key in use: %v", x)
	}
	set(stale, `last_used_at = now() - interval '95 days', unused_told_at = now() - interval '200 days'`)
	if x := look(); len(x) != 1 || !strings.Contains(about(x, stale), "已经 95 天没有被用过了") {
		t.Fatalf("unused again: %v", x)
	}
	if x := look(); len(x) != 0 {
		t.Fatalf("and again: %v", x)
	}
}
