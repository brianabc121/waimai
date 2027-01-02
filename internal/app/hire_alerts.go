package app

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// 有新的告诉我 (docs/JOBS_RESEARCH_DESIGN.md §3): a customer with a job card
// has the platform watch for them: new jobs in the city that match all of
// the card are told in their messages and on their devices, three times a
// day at most and not at night there. The card is not shown to anyone by it.

const (
	// jobAlertsDay reminders a day at most
	jobAlertsDay = 3
	// jobAlertPage cards are read at a time
	jobAlertPage = 500
)

// SetJobAlerts turns 有新的告诉我 on for a city, or off.
func (a *App) SetJobAlerts(ctx context.Context, customerID, plazaID int64, on bool) error {
	if !on {
		_, err := a.DB.Exec(ctx, `UPDATE seeker_cards SET alert_plaza_id=NULL WHERE customer_id=$1`, customerID)
		return err
	}
	city, err := a.circleKept(ctx, plazaID)
	if err != nil {
		return err
	}
	if city == nil {
		return ErrValidation("pick a city")
	}
	// what is out already is on the list: only what comes after is news
	tag, err := a.DB.Exec(ctx, `UPDATE seeker_cards SET alert_plaza_id=$2, looked_at=clock_timestamp() WHERE customer_id=$1`, customerID, city.ID)
	if err == nil && tag.RowsAffected() == 0 {
		return errNeedCard
	}
	return err
}

// jobAlertRound tells the cards watched for of the jobs new to them, as if
// it were now: run with the homes' round. Each is looked through up to
// settle ago (looked_at): what fits is told, what does not is not read
// again; a job's published_at is when its saving began, so one just out is
// left for the next round (as houseAlertRound).
func (a *App) jobAlertRound(ctx context.Context, now time.Time, settle time.Duration) (int, error) {
	var upto time.Time
	if err := a.DB.QueryRow(ctx, `SELECT clock_timestamp() - $1::interval`, settle).Scan(&upto); err != nil {
		return 0, err
	}
	type due struct {
		customer, plaza int64
		since           time.Time
		day             *time.Time
		sent            int
	}
	n := 0
	for last := int64(0); ; {
		rows, err := a.DB.Query(ctx, `SELECT k.customer_id, k.alert_plaza_id, k.looked_at, k.sent_day, k.sent_n
			FROM seeker_cards k JOIN plazas p ON p.id = k.alert_plaza_id JOIN customers c ON c.id = k.customer_id AND c.closed_at IS NULL
			WHERE k.customer_id > $1 AND EXISTS (SELECT 1 FROM hire_posts j WHERE j.status = 'published' AND j.phase = 'open' AND j.at_country = p.country_code
				AND coalesce(j.published_at, j.created_at) > k.looked_at AND coalesce(j.published_at, j.created_at) <= $3)
			ORDER BY k.customer_id LIMIT $2`, last, jobAlertPage, upto)
		if err != nil {
			return n, err
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (due, error) {
			var d due
			return d, r.Scan(&d.customer, &d.plaza, &d.since, &d.day, &d.sent)
		})
		if err != nil {
			return n, err
		}
		for _, d := range list {
			last = d.customer
			told, err := a.jobAlert(ctx, now, d.customer, d.plaza, d.since, upto, d.day, d.sent)
			if err != nil {
				return n, err
			}
			if told {
				n++
			}
		}
		if len(list) < jobAlertPage {
			return n, nil
		}
	}
}

// jobAlert tells one customer of the jobs out after since, up to upto, that
// match all of their card.
func (a *App) jobAlert(ctx context.Context, now time.Time, customerID, plazaID int64, since, upto time.Time, day *time.Time, sent int) (bool, error) {
	look, err := a.jobLook(ctx, &JobQuery{PlazaID: plazaID})
	if err != nil || look.city == nil {
		return false, err
	}
	ok, today, sentN := houseTellNow(now, HouseRules{AlertsDay: jobAlertsDay}, look.country, *look.city.Center, day, sent)
	if !ok {
		return false, nil
	}
	fits, _, err := jobFitTable(customerID).read(ctx, a.DB, 0, look.area, listOrder{key: newestKey}, func(arg func(any) string) string {
		return look.tests(arg) + ` AND f.miss = 0 AND ` + jobTable.at + ` > ` + arg(since) + ` AND ` + jobTable.at + ` <= ` + arg(upto) + `
			AND j.customer_id IS DISTINCT FROM ` + arg(customerID) + `::bigint`
	}, 0, true)
	if err != nil {
		return false, err
	}
	if len(fits) == 0 {
		_, err := a.DB.Exec(ctx, `UPDATE seeker_cards SET looked_at=greatest(looked_at, $2) WHERE customer_id=$1`, customerID, upto)
		return false, err
	}
	const link = "/jobs?sort=fit"
	told := false
	if err := a.inTx(ctx, func(tx pgx.Tx) error {
		// turned off, or on again, meanwhile: nothing is told
		tag, err := tx.Exec(ctx, `UPDATE seeker_cards SET looked_at=greatest(looked_at, $5), sent_day=$2, sent_n=$3
			WHERE customer_id=$1 AND looked_at=$4 AND alert_plaza_id IS NOT NULL`, customerID, today, sentN, since, upto)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		told = true
		return tell(ctx, tx, customerID, Message{Kind: "jobs", Title: fmt.Sprintf("有 %d 个新职位适合你", len(fits)),
			TitleEn: fmt.Sprintf("%d new jobs fit you", len(fits)), Link: link, Key: "jobs.fit", Args: map[string]string{"n": fmt.Sprint(len(fits))}})
	}); err != nil || !told {
		return false, err
	}
	_ = a.pushCustomer(ctx, customerID, PushMessage{TitleKey: "sys.push.jobs.fit", Tag: "jobs-fit", URL: link})
	return true, nil
}
