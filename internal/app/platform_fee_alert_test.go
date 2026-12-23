package app_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// The platform's alert webhook hears, once each, of a merchant stopped for
// unpaid fees and of a payment that waits to be confirmed
// (docs/PLATFORM_FEE_DESIGN.md §4.8, §13.3). What the webhook does not take
// is told again at the next round; nothing is told twice.
func TestPlatformFeeTellsThePlatform(t *testing.T) {
	ctx, a := context.Background(), testApp
	var mu sync.Mutex
	var got []map[string]any
	down := true
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if down {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		b, _ := io.ReadAll(r.Body)
		var v map[string]any
		_ = json.Unmarshal(b, &v)
		got = append(got, v)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer hook.Close()
	told := func() []map[string]any {
		mu.Lock()
		defer mu.Unlock()
		return append([]map[string]any(nil), got...)
	}
	// what the tests before left untold is not this test's
	_, err := a.DB.Exec(ctx, `UPDATE fee_events SET told_at = now() WHERE told_at IS NULL`)
	noErr(t, err)
	_, err = a.DB.Exec(ctx, `UPDATE fee_payments SET told_at = now() WHERE told_at IS NULL`)
	noErr(t, err)

	s := plainFeeStore(t, nil)
	owner, admin := hireOwner(t, s.store), adminActor(t)
	s.ownFeeLimit(t, 3000)
	// 650.00 from the mall at 5%: 32.50, over the limit of 30.00
	s.pickup(t, false, 65000)
	if st := s.feeState(t); !st.Locked {
		t.Fatalf("32.50 owed of 30.00: %+v", st)
	}

	// no webhook: nothing is told, and nothing is marked as told
	t.Setenv("WALLET_ALERT_WEBHOOK", "")
	n, err := a.FeeTellPlatform(ctx)
	noErr(t, err)
	if n != 0 || len(told()) != 0 {
		t.Fatalf("no webhook: told %d, heard %d", n, len(told()))
	}
	// a webhook that is down: tried, and kept for the next round
	t.Setenv("WALLET_ALERT_WEBHOOK", hook.URL)
	n, err = a.FeeTellPlatform(ctx)
	noErr(t, err)
	if n != 0 || len(told()) != 0 {
		t.Fatalf("the webhook down: told %d, heard %d", n, len(told()))
	}
	mu.Lock()
	down = false
	mu.Unlock()
	n, err = a.FeeTellPlatform(ctx)
	noErr(t, err)
	heard := told()
	if n != 1 || len(heard) != 1 {
		t.Fatalf("a merchant stopped: told %d, heard %d", n, len(heard))
	}
	text, _ := heard[0]["text"].(string)
	stops, _ := heard[0]["stopped"].([]any)
	if heard[0]["kind"] != "platform_fee" || len(stops) != 1 || !strings.Contains(text, "欠费停用 1 家") || !strings.Contains(text, "欠 ₱32.50，上限 ₱30。") ||
		strings.Contains(text, "待确认付款") {
		t.Fatalf("what the platform heard of the stop: %v", heard[0])
	}
	stop := stops[0].(map[string]any)
	if int64(stop["merchant_id"].(float64)) != s.merchantID || stop["why"] != "limit" || stop["due"].(float64) != 3250 || stop["limit"].(float64) != 3000 ||
		stop["currency"] != "PHP" {
		t.Fatalf("the stop as data: %v", stop)
	}
	// once
	n, err = a.FeeTellPlatform(ctx)
	noErr(t, err)
	if n != 0 || len(told()) != 1 {
		t.Fatalf("told again: %d, heard %d", n, len(told()))
	}

	// the owner says the fees were transferred: the platform hears a payment waits
	acc := feePayAccount(t)
	p := s.say(t, owner, acc.ID, 3250)
	n, err = a.FeeWatch(ctx) // the worker's round tells it
	noErr(t, err)
	_ = n
	heard = told()
	if len(heard) != 2 {
		t.Fatalf("a payment waits: heard %d", len(heard))
	}
	text, _ = heard[1]["text"].(string)
	pays, _ := heard[1]["payments"].([]any)
	if stops, _ := heard[1]["stopped"].([]any); len(pays) != 1 || len(stops) != 0 || !strings.Contains(text, "待确认付款 1 笔") ||
		!strings.Contains(text, "₱32.50") || strings.Contains(text, "欠费停用") {
		t.Fatalf("what the platform heard of the payment: %v", heard[1])
	}
	if pay := pays[0].(map[string]any); int64(pay["id"].(float64)) != p.ID || pay["amount"].(float64) != 3250 {
		t.Fatalf("the payment as data: %v", pay)
	}
	// confirmed: working again; that is not an alert, and nothing more is told
	_, err = a.ConfirmFeePayment(ctx, admin, p.ID, 0, "", uniq("ok"))
	noErr(t, err)
	if st := s.feeState(t); st.Locked || st.Stopped {
		t.Fatalf("paid off: %+v", st)
	}
	n, err = a.FeeTellPlatform(ctx)
	noErr(t, err)
	if n != 0 || len(told()) != 2 {
		t.Fatalf("after it is paid off: told %d, heard %d", n, len(told()))
	}
	s.book(t, "paid off", feeAccts{Due: 0, Charged: -3250, Received: 3250})
	walletClean(t)
}
