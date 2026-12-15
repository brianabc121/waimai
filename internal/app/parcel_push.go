package app

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Parcel news on the customer's phone (合并推送, docs/PARCEL_DESIGN.md §18):
// every parcel message also goes to the message box at once, but the phone
// is told a little later, once for all that came meanwhile, so that ten
// parcels taken in one after another, or a batch's step on three
// shipments, make one reminder ("5 parcel updates"), not ten.

// parcelPushAfter is how long the reminder waits for more news.
const parcelPushAfter = 2 * time.Minute

type parcelPushJob struct {
	CustomerID int64     `json:"customer_id"`
	Since      time.Time `json:"since"`
}

// parcelPushLater makes sure a reminder is coming for the customer's parcel
// news: one waiting is enough.
func parcelPushLater(ctx context.Context, tx pgx.Tx, customerID int64) error {
	var waiting bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM jobs WHERE kind='parcel_push' AND status='pending'
		AND (payload->>'customer_id')::bigint = $1)`, customerID).Scan(&waiting); err != nil || waiting {
		return err
	}
	// since the transaction began, by the database's clock: what this
	// transaction wrote is stamped then, however long it takes, and the
	// application's clock may not agree (review 5b80f72 B15b-3)
	var since time.Time
	if err := tx.QueryRow(ctx, `SELECT now() - interval '1 second'`).Scan(&since); err != nil {
		return err
	}
	return enqueueAfter(ctx, tx, "parcel_push", parcelPushJob{CustomerID: customerID, Since: since}, parcelPushAfter)
}

// runParcelPush sends the reminder: the one piece of news as it is, or how
// many there were, of what is still unread.
func (a *App) runParcelPush(ctx context.Context, p parcelPushJob) error {
	rows, err := a.DB.Query(ctx, `SELECT msg_key, msg_args, link FROM customer_messages
		WHERE customer_id=$1 AND read_at IS NULL AND msg_key LIKE 'order.parcel%' AND created_at >= $2 ORDER BY id DESC LIMIT 50`,
		p.CustomerID, p.Since)
	if err != nil {
		return err
	}
	type note struct {
		key  string
		args map[string]string
		link string
	}
	news, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (note, error) {
		var n note
		return n, r.Scan(&n.key, &n.args, &n.link)
	})
	if err != nil || len(news) == 0 {
		return err
	}
	last := news[0]
	m := PushMessage{Tag: "parcel", URL: last.link, TitleKey: "sys." + last.key, Body: last.args["store"] + " · " + last.args["no"]}
	for _, k := range []string{"n", "days", "code"} {
		if v := last.args[k]; v != "" {
			m.Args = append(m.Args, k, v)
		}
	}
	if len(news) > 1 {
		count := 0
		stores := []string{}
		for _, n := range news {
			c, _ := strconv.Atoi(n.args["n"])
			count += max(c, 1)
			if s := n.args["store"]; s != "" && !slices.Contains(stores, s) { // the whole name (B15b-18)
				stores = append(stores, s)
			}
		}
		m.TitleKey, m.Args = "sys.push.parcel_many", []string{"n", strconv.Itoa(count)}
		m.Body = strings.Join(stores, " · ")
		m.URL = "/me/parcels"
	}
	return a.pushCustomer(ctx, p.CustomerID, m)
}
