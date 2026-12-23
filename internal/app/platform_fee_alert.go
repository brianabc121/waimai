package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The platform's own notice of the fees (docs/PLATFORM_FEE_DESIGN.md §4.8):
// a merchant stopped for unpaid fees, and a payment that waits to be
// confirmed, are told to the platform's alert webhook (the one the balance
// books use, WALLET_ALERT_WEBHOOK), once each. The worker's fee watch sends
// them, so the platform hears within its round. Nothing here touches the
// books.

// feeTellAge is how old a stop or a payment may be and still be told: a
// webhook set up later is not sent what happened long before.
const feeTellAge = 24 * time.Hour

// FeeAlertStop is a merchant stopped, as the webhook reads it.
type FeeAlertStop struct {
	MerchantID int64     `json:"merchant_id"`
	Merchant   string    `json:"merchant"`
	Currency   string    `json:"currency"`
	Why        string    `json:"why"` // limit, overdue
	Due        int64     `json:"due"`
	Limit      int64     `json:"limit"`
	At         time.Time `json:"at"`
}

// FeeAlertPayment is a payment that waits to be confirmed.
type FeeAlertPayment struct {
	ID         int64     `json:"id"`
	MerchantID int64     `json:"merchant_id"`
	Merchant   string    `json:"merchant"`
	Currency   string    `json:"currency"`
	Amount     int64     `json:"amount"`
	At         time.Time `json:"at"`
}

// FeeTellPlatform posts what the platform has not heard of yet to the alert
// webhook, in one message, and answers how many things it told. Without a
// webhook nothing is told. What the webhook does not take is told again at
// the next round.
func (a *App) FeeTellPlatform(ctx context.Context) (int, error) {
	url := a.walletAlertURL()
	if url == "" {
		return 0, nil
	}
	stops, payments := []FeeAlertStop{}, []FeeAlertPayment{}
	var stopIDs, payIDs []int64
	// claimed first, so that two workers do not tell the same thing
	err := a.inTx(ctx, func(tx pgx.Tx) error {
		stops, payments, stopIDs, payIDs = stops[:0], payments[:0], nil, nil
		if err := rowsEach(ctx, tx, `UPDATE fee_events e SET told_at = now() FROM merchants m
			WHERE m.id = e.merchant_id AND e.kind = 'locked' AND e.told_at IS NULL AND e.at > now() - make_interval(secs => $1)
			RETURNING e.id, e.merchant_id, m.name, e.currency, e.why, e.due, e.limit_amount, e.at`,
			[]any{feeTellAge.Seconds()}, func(r pgx.Rows) error {
				var id int64
				var s FeeAlertStop
				if err := r.Scan(&id, &s.MerchantID, &s.Merchant, &s.Currency, &s.Why, &s.Due, &s.Limit, &s.At); err != nil {
					return err
				}
				stopIDs, stops = append(stopIDs, id), append(stops, s)
				return nil
			}); err != nil {
			return err
		}
		return rowsEach(ctx, tx, `UPDATE fee_payments p SET told_at = now() FROM merchants m
			WHERE m.id = p.merchant_id AND p.status = 'submitted' AND p.told_at IS NULL AND p.created_at > now() - make_interval(secs => $1)
			RETURNING p.id, p.merchant_id, m.name, p.currency, p.amount, p.created_at`,
			[]any{feeTellAge.Seconds()}, func(r pgx.Rows) error {
				var p FeeAlertPayment
				if err := r.Scan(&p.ID, &p.MerchantID, &p.Merchant, &p.Currency, &p.Amount, &p.At); err != nil {
					return err
				}
				payIDs, payments = append(payIDs, p.ID), append(payments, p)
				return nil
			})
	})
	if err != nil || len(stops)+len(payments) == 0 {
		return 0, err
	}
	var parts []string
	if len(stops) > 0 {
		var l []string
		for _, s := range stops {
			why := fmt.Sprintf("欠 %s，上限 %s", fmtMoney(s.Due, s.Currency), fmtMoney(s.Limit, s.Currency))
			if s.Why == "overdue" {
				why = fmt.Sprintf("拖欠太久，欠 %s", fmtMoney(s.Due, s.Currency))
			}
			l = append(l, fmt.Sprintf("%s（M-%d）%s", s.Merchant, s.MerchantID, why))
		}
		parts = append(parts, fmt.Sprintf("欠费停用 %d 家：%s", len(stops), strings.Join(l, "；")))
	}
	if len(payments) > 0 {
		var l []string
		for _, p := range payments {
			l = append(l, fmt.Sprintf("%s（M-%d）%s", p.Merchant, p.MerchantID, fmtMoney(p.Amount, p.Currency)))
		}
		parts = append(parts, fmt.Sprintf("待确认付款 %d 笔：%s", len(payments), strings.Join(l, "；")))
	}
	text := "河马点餐 平台服务费：" + strings.Join(parts, "。") + "。请到平台后台“平台服务费”处理。"
	body, _ := json.Marshal(map[string]any{"text": text, "content": text, "kind": "platform_fee", "stopped": stops, "payments": payments})
	ok := false
	if req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body)); err == nil {
		req.Header.Set("Content-Type", "application/json")
		if res, err := (&http.Client{Timeout: 10 * time.Second}).Do(req); err != nil {
			log.Printf("fee alert: %v", err)
		} else {
			res.Body.Close()
			if ok = res.StatusCode < 300; !ok {
				log.Printf("fee alert: webhook answered %d", res.StatusCode)
			}
		}
	}
	if ok {
		return len(stops) + len(payments), nil
	}
	// not taken: told again at the next round
	if _, err := a.DB.Exec(ctx, `UPDATE fee_events SET told_at = NULL WHERE id = ANY($1)`, stopIDs); err != nil {
		return 0, err
	}
	_, err = a.DB.Exec(ctx, `UPDATE fee_payments SET told_at = NULL WHERE id = ANY($1)`, payIDs)
	return 0, err
}
