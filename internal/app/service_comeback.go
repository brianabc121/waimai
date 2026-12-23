package app

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// "Time for your next visit" (该来了; docs/BOOKING_DESIGN.md §11, the third
// batch): a store that turns it on (BookingSettings.ComebackWeeks) sends a
// guest one message when their last visit was that many weeks ago and they
// booked nothing since. One message per visit; guests who visited long
// before the store turned it on (two weeks more than the setting) are left
// alone, and so are guests who said no more offers from the store (card
// opt-outs) or from any store.

const comebackLate = 14 // days after the due day a reminder is still sent

// RemindComebacks sends the reminders due now, for every store that has
// them on. It returns how many it sent.
func (a *App) RemindComebacks(ctx context.Context) (int, error) {
	type store struct {
		id         int64
		weeks      int
		name, slug string
	}
	var stores []store
	// a store deleted, suspended or no longer booking services sends none
	// (review 5b80f72 B14-14)
	if err := rowsEach(ctx, a.DB, `SELECT b.id, (b.booking_settings->>'comeback_weeks')::int, b.name, b.slug
		FROM branches b JOIN merchants m ON m.id = b.merchant_id
		WHERE COALESCE((b.booking_settings->>'comeback_weeks')::int, 0) > 0
			AND b.deleted_at IS NULL AND m.deleted_at IS NULL AND m.status <> 'suspended' AND fee_locked(m.id) IS NULL
			AND EXISTS (SELECT 1 FROM menu_items i WHERE i.branch_id = b.id AND i.kind = 'service' AND i.published AND NOT i.archived)`,
		nil, func(r pgx.Rows) error {
			var s store
			if err := r.Scan(&s.id, &s.weeks, &s.name, &s.slug); err != nil {
				return err
			}
			stores = append(stores, s)
			return nil
		}); err != nil {
		return 0, err
	}
	sent := 0
	for _, s := range stores {
		n, err := a.remindComebacks(ctx, s.id, s.weeks, s.name, s.slug)
		sent += n
		if err != nil {
			return sent, err
		}
	}
	return sent, nil
}

func (a *App) remindComebacks(ctx context.Context, branchID int64, weeks int, name, slug string) (int, error) {
	type due struct {
		customer, order int64
		service         string
	}
	var dues []due
	if err := rowsEach(ctx, a.DB, `WITH last AS (
			SELECT DISTINCT ON (cu.id) cu.id AS customer_id, o.id AS order_id, o.completed_at, o.brand_id,
				COALESCE((SELECT i.name FROM order_items i WHERE i.order_id = o.id AND i.line_kind = 'service'
					AND i.prep_status <> 'cancelled' ORDER BY i.id LIMIT 1), '') AS service
			FROM orders o JOIN customers cu ON cu.phone = o.customer_phone
			WHERE o.branch_id = $1 AND o.kind = 'service' AND o.service_status = 'done' AND o.completed_at IS NOT NULL
				AND o.customer_phone <> ''
			ORDER BY cu.id, o.completed_at DESC)
		SELECT l.customer_id, l.order_id, l.service FROM last l JOIN customers cu ON cu.id = l.customer_id
		WHERE l.completed_at <= now() - make_interval(weeks => $2)
			AND l.completed_at > now() - make_interval(weeks => $2, days => $3)
			AND cu.promo_off_at IS NULL
			AND NOT EXISTS (SELECT 1 FROM card_optouts x WHERE x.customer_id = l.customer_id AND x.branch_id = $1)
			AND NOT EXISTS (SELECT 1 FROM comeback_sent s WHERE s.branch_id = $1 AND s.customer_id = l.customer_id
				AND s.order_id = l.order_id)
			AND NOT EXISTS (SELECT 1 FROM orders f WHERE f.branch_id = $1 AND f.kind = 'service'
				AND f.customer_phone = cu.phone AND f.id <> l.order_id
				AND (f.created_at > l.completed_at OR f.service_status IN ('pending', 'booked', 'arrived', 'in_service', 'to_pay')))
		LIMIT 500`, []any{branchID, weeks, comebackLate}, func(r pgx.Rows) error {
		var d due
		if err := r.Scan(&d.customer, &d.order, &d.service); err != nil {
			return err
		}
		dues = append(dues, d)
		return nil
	}); err != nil {
		return 0, err
	}
	sent := 0
	for _, d := range dues {
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			tag, err := tx.Exec(ctx, `INSERT INTO comeback_sent (branch_id, customer_id, order_id) VALUES ($1,$2,$3)
				ON CONFLICT DO NOTHING`, branchID, d.customer, d.order)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			sent++
			title := fmt.Sprintf("%s：距离上次%s已经 %d 周了，约下一次吧", name, d.service, weeks)
			titleEn := fmt.Sprintf("%s: it has been %d weeks since your last %s — book your next visit", name, weeks, d.service)
			return tell(ctx, tx, d.customer, Message{Kind: "service", Title: title, TitleEn: titleEn,
				Body: "点这里看能约的时间。", BodyEn: "Tap to see the times you can book.",
				Link: "/mall/s/" + slug + "/book", Key: "comeback",
				Args: map[string]string{"store": name, "service": d.service, "weeks": fmt.Sprint(weeks)}})
		})
		if err != nil {
			return sent, err
		}
	}
	return sent, nil
}
