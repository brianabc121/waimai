package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/brianabc121/waimai/internal/config"
)

// The last mile's track from a tracking service (第三方轨迹, 快递集运第四批,
// docs/PARCEL_DESIGN.md §20). A shipment sent on by a local courier has its
// number registered with 17TRACK (the platform's key, TRACK17_KEY in the
// key settings); once an hour the worker asks after the numbers not asked
// after in six hours and keeps what the courier says. The customer sees the
// courier's steps under the store's own; "delivered" is only told to the
// store, who closes the shipment as before. Every number registered counts
// against the platform's 17TRACK quota.

// TrackEvent is one step the courier reported.
type TrackEvent struct {
	At    time.Time `json:"at"`
	Text  string    `json:"text"`
	Place string    `json:"place,omitempty"`
}

// trackResult is a number's state: Status is 17TRACK's (NotFound,
// InfoReceived, InTransit, Expired, AvailableForPickup, OutForDelivery,
// DeliveryFailure, Delivered, Exception), the newest step first.
type trackResult struct {
	Status string
	Events []TrackEvent
}

// trackClient registers numbers and reads their steps. register answers
// each number "" (taken) or why it was not.
type trackClient interface {
	register(ctx context.Context, numbers []string) (map[string]string, error)
	info(ctx context.Context, numbers []string) (map[string]trackResult, error)
}

func newTracker(cfg config.Config) trackClient {
	switch k := strings.TrimSpace(cfg.Track17Key); k {
	case "", "off":
		return nil
	case "stub":
		return stubTracker{}
	default:
		return &track17{key: k, base: "https://api.17track.net/track/v2.4", http: &http.Client{Timeout: 20 * time.Second}}
	}
}

var track17KeyRe = regexp.MustCompile(`^[A-Za-z0-9]{16,64}$`)

func validTrack17Key(v string) bool { return v == "stub" || v == "off" || track17KeyRe.MatchString(v) }

func (a *App) tracker() trackClient {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.track
}

// ---- 17TRACK ----

type track17 struct {
	key, base string
	http      *http.Client
}

type track17Reply struct {
	Code int `json:"code"`
	Data struct {
		Accepted []struct {
			Number    string `json:"number"`
			TrackInfo *struct {
				LatestStatus struct {
					Status string `json:"status"`
				} `json:"latest_status"`
				Tracking struct {
					Providers []struct {
						Events []struct {
							TimeISO     string `json:"time_iso"`
							TimeUTC     string `json:"time_utc"`
							Description string `json:"description"`
							Location    string `json:"location"`
						} `json:"events"`
					} `json:"providers"`
				} `json:"tracking"`
			} `json:"track_info"`
		} `json:"accepted"`
		Rejected []struct {
			Number string `json:"number"`
			Error  struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		} `json:"rejected"`
	} `json:"data"`
}

func (t *track17) call(ctx context.Context, path string, numbers []string) (*track17Reply, error) {
	body := make([]map[string]string, 0, len(numbers))
	for _, n := range numbers {
		body = append(body, map[string]string{"number": n})
	}
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.base+path, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("17token", t.key)
	req.Header.Set("Content-Type", "application/json")
	res, err := t.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("17track %s: http %d %s", path, res.StatusCode, shortError(string(data)))
	}
	out := &track17Reply{}
	if err := json.Unmarshal(data, out); err != nil {
		return nil, fmt.Errorf("17track %s: %w", path, err)
	}
	if out.Code != 0 {
		return nil, fmt.Errorf("17track %s: code %d", path, out.Code)
	}
	return out, nil
}

// track17Known is the error of a number registered already: it is ours.
const track17Known = -18019901

func (t *track17) register(ctx context.Context, numbers []string) (map[string]string, error) {
	r, err := t.call(ctx, "/register", numbers)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, x := range r.Data.Accepted {
		out[x.Number] = ""
	}
	for _, x := range r.Data.Rejected {
		if x.Error.Code == track17Known {
			out[x.Number] = ""
		} else {
			out[x.Number] = fmt.Sprintf("%d", x.Error.Code)
		}
	}
	return out, nil
}

func (t *track17) info(ctx context.Context, numbers []string) (map[string]trackResult, error) {
	r, err := t.call(ctx, "/gettrackinfo", numbers)
	if err != nil {
		return nil, err
	}
	out := map[string]trackResult{}
	for _, x := range r.Data.Accepted {
		if x.TrackInfo == nil {
			continue
		}
		res := trackResult{Status: x.TrackInfo.LatestStatus.Status}
		for _, p := range x.TrackInfo.Tracking.Providers {
			for _, e := range p.Events {
				at, err := time.Parse(time.RFC3339, e.TimeUTC)
				if err != nil {
					if at, err = time.Parse(time.RFC3339, e.TimeISO); err != nil {
						continue
					}
				}
				res.Events = append(res.Events, TrackEvent{At: at.UTC(), Text: e.Description, Place: e.Location})
			}
		}
		out[x.Number] = res
	}
	return out, nil
}

// ---- the stand-in for tests ----

// stubTracker answers without a network call: a number with BAD cannot be
// registered (no courier found), one with QUOTA not now (the quota used up),
// one with DLV is delivered, any other is on its way.
type stubTracker struct{}

func (stubTracker) register(_ context.Context, numbers []string) (map[string]string, error) {
	out := map[string]string{}
	for _, n := range numbers {
		out[n] = ""
		if strings.Contains(n, "BAD") {
			out[n] = "-18019903"
		} else if strings.Contains(n, "QUOTA") {
			out[n] = "-18019908"
		}
	}
	return out, nil
}

func (stubTracker) info(_ context.Context, numbers []string) (map[string]trackResult, error) {
	now := time.Now().UTC().Truncate(time.Minute)
	out := map[string]trackResult{}
	for _, n := range numbers {
		r := trackResult{Status: "InTransit", Events: []TrackEvent{{At: now.Add(-3 * time.Hour), Text: "Arrived at the sorting centre", Place: "Manila"}}}
		if strings.Contains(n, "DLV") {
			r.Status = "Delivered"
			r.Events = append([]TrackEvent{{At: now.Add(-time.Hour), Text: "Delivered, signed by the receiver", Place: "Quezon City"}}, r.Events...)
		}
		out[n] = r
	}
	return out, nil
}

// ---- the worker ----

// trackNever are the errors of 17TRACK's register that do not go away by
// asking again: no courier found for the number, a wrong courier code, a
// number it cannot read, a courier that needs more than the number. Any other
// (quota used up, a service error, a courier busy) is asked again later.
var trackNever = map[string]bool{
	"-18019903": true, "-18019910": true, "-18010011": true, "-18010012": true, "-18010013": true,
	"-18010015": true, "-18010016": true, "-18010018": true, "-18010019": true, "-18010020": true, "-18010022": true,
}

// trackKey is a number as 17TRACK gives it back: capitals, no spaces.
func trackKey(no string) string {
	return strings.ToUpper(strings.Join(strings.Fields(no), ""))
}

// trackKeys keys a reply by trackKey.
func trackKeys[T any](got map[string]T) map[string]T {
	out := make(map[string]T, len(got))
	for k, v := range got {
		out[trackKey(k)] = v
	}
	return out
}

// trackDone are the states a number is not asked after again in.
var trackDone = []string{"rejected", "Delivered", "Expired"}

// TrackLastMiles registers the numbers of shipments sent on by a courier and
// asks after the registered ones every six hours, 40 at a time (17TRACK's
// most in one call). Nothing without a key.
func (a *App) TrackLastMiles(ctx context.Context) (int, error) {
	c := a.tracker()
	if c == nil {
		return 0, nil
	}
	type row struct {
		id, branch int64
		no, status string
	}
	read := func(q string, args ...any) ([]row, error) {
		rows, err := a.DB.Query(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.id, &r.branch, &r.no, &r.status); err != nil {
				return nil, err
			}
			out = append(out, r)
		}
		return out, rows.Err()
	}
	n := 0
	// a number tried before and not taken waits an hour and goes behind the
	// untried ones (review 5b80f72 B15b-8, B15b-9)
	fresh, err := read(`SELECT s.order_id, s.branch_id, s.last_mile, s.track_status FROM parcel_shipments s JOIN orders o ON o.id = s.order_id
		WHERE s.last_mile <> '' AND s.track_at IS NULL AND o.fulfillment_status = 'out_for_delivery'
			AND (s.track_checked_at IS NULL OR s.track_checked_at < now() - interval '1 hour')
		ORDER BY s.track_checked_at NULLS FIRST, o.handed_off_at NULLS LAST, s.order_id LIMIT 40`)
	if err != nil {
		return 0, err
	}
	if len(fresh) > 0 {
		nos := make([]string, len(fresh))
		for i, r := range fresh {
			nos[i] = r.no
		}
		got, err := c.register(ctx, nos)
		if err != nil {
			return 0, err
		}
		got = trackKeys(got)
		for _, r := range fresh {
			why, ok := got[trackKey(r.no)]
			if !ok || (why != "" && !trackNever[why]) {
				// not in the reply, or refused for now (quota, a busy
				// courier): tried again in an hour
				if _, err := a.DB.Exec(ctx, `UPDATE parcel_shipments SET track_checked_at=now() WHERE order_id=$1`, r.id); err != nil {
					return n, err
				}
				continue
			}
			status := ""
			if why != "" {
				status = "rejected"
			}
			if _, err := a.DB.Exec(ctx, `UPDATE parcel_shipments SET track_at=now(), track_status=$2,
				track_checked_at = CASE WHEN $2 = '' THEN NULL ELSE now() END WHERE order_id=$1`, r.id, status); err != nil {
				return n, err
			}
			n++
		}
	}
	due, err := read(`SELECT s.order_id, s.branch_id, s.last_mile, s.track_status FROM parcel_shipments s JOIN orders o ON o.id = s.order_id
		WHERE s.track_at IS NOT NULL AND s.last_mile <> '' AND NOT s.track_status = ANY($1) AND o.fulfillment_status = 'out_for_delivery'
			AND (s.track_checked_at IS NULL OR s.track_checked_at < now() - interval '6 hours')
		ORDER BY s.track_checked_at NULLS FIRST, s.order_id LIMIT 40`, trackDone)
	if err != nil || len(due) == 0 {
		return n, err
	}
	nos := make([]string, len(due))
	for i, r := range due {
		nos[i] = r.no
	}
	got, err := c.info(ctx, nos)
	if err != nil {
		return n, err
	}
	got = trackKeys(got)
	for _, r := range due {
		res, ok := got[trackKey(r.no)]
		if !ok {
			// not known to it yet: asked after again later
			if _, err := a.DB.Exec(ctx, `UPDATE parcel_shipments SET track_checked_at=now() WHERE order_id=$1`, r.id); err != nil {
				return n, err
			}
			continue
		}
		sort.SliceStable(res.Events, func(i, j int) bool { return res.Events[i].At.After(res.Events[j].At) })
		if len(res.Events) > 30 {
			res.Events = res.Events[:30]
		}
		for i := range res.Events {
			res.Events[i].Text, res.Events[i].Place = truncate(res.Events[i].Text, 200), truncate(res.Events[i].Place, 80)
		}
		if res.Events == nil {
			res.Events = []TrackEvent{}
		}
		events, _ := json.Marshal(res.Events)
		status := truncate(res.Status, 40)
		err := a.inTx(ctx, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE parcel_shipments SET track_status=$2, track_events=$3, track_checked_at=now() WHERE order_id=$1`,
				r.id, status, events); err != nil {
				return err
			}
			if status == r.status {
				return nil
			}
			// the store's screens learn of it; delivered is for the store to close
			return notify(ctx, tx, Event{BranchID: r.branch, OrderID: r.id})
		})
		if err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}
