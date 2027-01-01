package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"time"
)

// "推荐" opened again within a while goes on with what was found for it then
// (docs/PLAZA_PERF_DESIGN.md PF14). Of that, what the reader has seen since,
// or may no longer be shown, is left out by the same question a new finding
// asks; what went out in the city since, and what the followed wrote, joins
// it. How the posts are put in order is worked out anew every time, by what
// the reader likes now. It is a new reading like any other: only the finding
// is spared.
//
// Whatever a reader or the platform does by hand that may let other posts in
// ends it (recoPoolsOver); so do other rules, another city's middle, another
// place of the reader's or other languages of theirs (recoRun.key).

// recoReopen: for so long after it was found; 0 not at all. (A variable only
// so that a test can change it.)
var recoReopen = 10 * time.Minute

// key stands for all a pool was found by, but for the reader themselves and
// the posts.
func (r *recoRun) key() string {
	raw, err := json.Marshal([]any{r.p.ID, r.p.Country, r.p.Center, r.p.RadiusKm, r.p.Mode, r.p.HeatIn, r.stores, r.rr, r.hr, r.q.At, r.q.Lang})
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:12])
}

// goOn takes up what was found last, when there is such a thing: run.pool is
// nil still when it is to be found anew.
func (r *recoRun) goOn(ctx context.Context, key string) error {
	a := r.a
	if r.plain || r.p.Center == nil || key == "" || recoReopen <= 0 && r.v.CustomerID != 0 {
		return nil
	}
	pool := &recoPool{}
	// saw: what the last reading showed and the reader saw of it, if once
	// alone: it has had its turn
	var saw []int64
	if r.v.CustomerID == 0 {
		shared, _, err := a.plaza.pools.Get(ctx, key, func(ctx context.Context) (*recoPool, error) {
			return a.recoFind(ctx, PostViewer{Lang: r.v.Lang}, r.p, r.stores, r.hr, r.rr, r.q, nil, time.Now(), nil, nil)
		})
		if err != nil {
			return err
		}
		// (what the store gives out is everybody's)
		*pool = *shared
		pool.C = slices.Clone(shared.C)
	} else {
		var raw []byte
		err := a.DB.QueryRow(ctx, `SELECT x.cands, ARRAY(SELECT s.post_id FROM post_seen s WHERE s.post_id = ANY(x.shown) AND s.kind IN ('view', 'open')
				AND s.who = 'c:' || $1::bigint::text AND s.day >= current_date - 1 AND s.n > s.forgot)
			FROM (SELECT cands, shown FROM reco_pools WHERE customer_id = $1 AND plaza_id = $2 AND topic = '' AND q = '' AND again
				AND made_at > now() - make_interval(secs => $3) ORDER BY made_at DESC LIMIT 1) x`, r.v.CustomerID, r.p.ID, recoReopen.Seconds()).Scan(&raw, &saw)
		if isNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, pool); err != nil {
			return err
		}
		// (made_at is the reading's: one opened again and again has its
		// posts found anew all the same)
		if pool.Key != key || r.now.Sub(time.Unix(pool.Found, 0)) > recoReopen {
			return nil
		}
	}
	pool, err := a.recoFind(ctx, r.v, r.p, r.stores, r.hr, r.rr, r.q, saw, r.now, pool, nil)
	if r.pool = pool; pool != nil {
		// nor is it brought in again by being like what they just did
		// something with, or once the pool is through (review 1184f67 B59-3)
		r.before = append(r.before, saw...)
	}
	return err
}

// recoPoolsOver has the next opening of "推荐" find its posts anew: the
// reader's, or (0) everybody's who signed in (PlazaChanged: the others').
// The lists being read go on as they are.
func recoPoolsOver(ctx context.Context, q Querier, customerID int64) error {
	_, err := q.Exec(ctx, `UPDATE reco_pools SET again = false WHERE again AND made_at > now() - make_interval(secs => $2) AND ($1::bigint = 0 OR customer_id = $1)`,
		customerID, recoReopen.Seconds()+60)
	return err
}

// RecoPoolsOver is recoPoolsOver for everybody: the platform had the heat,
// or what is alike, worked out now, to see what comes of it.
func (a *App) RecoPoolsOver(ctx context.Context) error {
	defer a.PlazaChanged()
	return recoPoolsOver(ctx, a.DB, 0)
}
