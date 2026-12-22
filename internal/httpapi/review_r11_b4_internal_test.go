package httpapi

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/brianabc121/waimai/internal/app"
)

// Review 21f1e0c B37-14: the Excel of 店铺统计 · 报损 names every built-in
// reason (and the two the statistics add, 退货损耗 and 途中损耗) in words.
// 换骑手重做 was written as its code, "swap_remake".
func TestReviewR11B4WasteReasonsHaveNames(t *testing.T) {
	zh := func(zh, en string) string { return zh }
	en := func(zh, en string) string { return en }
	for _, code := range append(app.WasteBuiltInCodes(), "void", "transit") {
		for lang, w := range map[string]func(zh, en string) string{"zh": zh, "en": en} {
			if got := statsReasonName(w, app.WasteReason{Code: code}); got == "" || got == code {
				t.Errorf("%s in %s is written %q", code, lang, got)
			}
		}
	}
	if got := statsReasonName(zh, app.WasteReason{Code: "swap_remake"}); got != "换骑手重做" {
		t.Errorf("换骑手重做 is written %q", got)
	}
	// the merchant's own reason keeps its name
	if got := statsReasonName(zh, app.WasteReason{Code: "", Name: "盘点差异"}); got != "盘点差异" {
		t.Errorf("the merchant's own reason is written %q", got)
	}
}

// Review 21f1e0c B34+B35-3: what becomes of a delivery that met an error
// before anything was sent. A server that is stopping hands it back; a
// database that did not answer holds it a minute; only a secret that never
// opens is a failed try (review a8647ba D-4).
func TestReviewR11B4UnsentSorted(t *testing.T) {
	ctx := context.Background()
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	blink := errors.New("failed to connect to the database")
	for _, c := range []struct {
		name string
		ctx  context.Context
		err  error
		want unsentWhat
	}{
		{"the database did not answer", ctx, blink, unsentHeld},
		{"one of our reads failed", ctx, nil, unsentHeld},
		{"the secret's key was destroyed", ctx, fmt.Errorf("address 7: %w", app.ErrSealedGone), unsentTried},
		{"the server is stopping", stopped, context.Canceled, unsentBack},
		{"the server is stopping, whatever failed", stopped, app.ErrSealedGone, unsentBack},
		{"the server is stopping, a read of ours", stopped, nil, unsentBack},
	} {
		if got := whyUnsent(c.ctx, c.err); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}
