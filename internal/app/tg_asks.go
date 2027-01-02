package app

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
)

// 带来的咨询 (docs/LISTING_ADS_DESIGN.md TG99, §20.9): someone signed in who
// opened an ad of a listing (paid for or not) and, within 24 hours, wrote
// about it, looked at its phone number, asked to see a home or applied for
// a job. A person and a listing count once: the first such ask after a
// click, given to the last click before it. Only to see what the ads do:
// nothing is charged by it, and the one who pays never learns who it was
// (TG59). People not signed in are a device, never an account: their
// clicks bring no ask, as with the orders of the mall (TG51).

// The kinds of ask, by what the listing is.
const (
	tgAskChat    = "chat"    // 聊一聊: a home, a thing for sale
	tgAskPhone   = "phone"   // 看电话: a home, a directory entry
	tgAskViewing = "viewing" // 约看房
	tgAskYp      = "ask"     // 站内咨询 of a directory entry
	tgAskApply   = "apply"   // 投递 of a job
)

// tgAskClick is a click of an ad of a listing: who clicked it (the hash
// the click keeps), what, when; row is where its ask goes in the caller's.
type tgAskClick struct {
	viewer string
	target string
	id     int64
	at     time.Time
	row    int
}

// tgAskHit is an ask brought: the row of the click it is given to and the
// kind of ask.
type tgAskHit struct {
	row  int
	kind string
}

// tgAsks finds the asks the clicks brought. The clicks of people not
// signed in, or forgotten (TG59), may be in: no account is theirs. The
// caller gives every click a person made on a listing, those before what it
// counts too: which one an ask is given to depends on them all.
func (a *App) tgAsks(ctx context.Context, q Querier, clicks []tgAskClick) ([]tgAskHit, error) {
	if len(clicks) == 0 {
		return nil, nil
	}
	clicks = slices.Clone(clicks)
	sort.SliceStable(clicks, func(i, j int) bool { return clicks[i].at.Before(clicks[j].at) })
	ids := map[string][]int64{}
	byKey := map[string][]tgAskClick{} // viewer, listing → its clicks, the oldest first
	from, to := clicks[0].at, clicks[0].at
	for _, c := range clicks {
		if c.viewer == "" || c.id == 0 {
			continue
		}
		k := fmt.Sprintf("%s\x00%s\x00%d", c.viewer, c.target, c.id)
		if len(byKey[k]) == 0 {
			ids[c.target] = append(ids[c.target], c.id)
		}
		byKey[k] = append(byKey[k], c)
		if c.at.After(to) {
			to = c.at
		}
	}
	if len(byKey) == 0 {
		return nil, nil
	}
	to = to.Add(tgBrought)
	none := []int64{}
	of := func(t string) []int64 {
		if v := ids[t]; v != nil {
			return v
		}
		return none
	}
	type ask struct {
		customer int64
		target   string
		id       int64
		at       time.Time
		kind     string
	}
	var asks []ask
	// at the same moment (约看房 opens the conversation with it), the ask
	// the person made is the one counted: a visit or an application before
	// a number, a number before the conversation
	err := rowsEach(ctx, q, `
		SELECT customer_id, 'house', house_id, opened_at, 'chat', 2 FROM deal_threads WHERE kind = 'house' AND house_id = ANY($1) AND opened_at BETWEEN $5 AND $6
		UNION ALL SELECT customer_id, 'house', house_id, at, 'phone', 1 FROM house_reveals WHERE house_id = ANY($1) AND at BETWEEN $5 AND $6
		UNION ALL SELECT customer_id, 'house', house_id, created_at, 'viewing', 0 FROM house_viewings WHERE house_id = ANY($1) AND created_at BETWEEN $5 AND $6
		UNION ALL SELECT customer_id, 'market', listing_id, opened_at, 'chat', 2 FROM deal_threads WHERE kind = 'listing' AND listing_id = ANY($2)
			AND opened_at BETWEEN $5 AND $6
		UNION ALL SELECT customer_id, 'yp', yp_entry_id, opened_at, 'ask', 2 FROM deal_threads WHERE kind = 'yp' AND yp_entry_id = ANY($3) AND opened_at BETWEEN $5 AND $6
		UNION ALL SELECT customer_id, 'yp', entry_id, at, 'phone', 1 FROM yp_reveals WHERE entry_id = ANY($3) AND at BETWEEN $5 AND $6
		UNION ALL SELECT customer_id, 'job', post_id, created_at, CASE WHEN status = 'asking' THEN 'chat' ELSE 'apply' END, 0 FROM hire_applications WHERE post_id = ANY($4) AND created_at BETWEEN $5 AND $6
		ORDER BY 4, 6`,
		[]any{of("house"), of("market"), of("yp"), of("job"), from, to}, func(r pgx.Rows) error {
			var x ask
			var first int
			if err := r.Scan(&x.customer, &x.target, &x.id, &x.at, &x.kind, &first); err != nil {
				return err
			}
			asks = append(asks, x)
			return nil
		})
	if err != nil {
		return nil, err
	}
	var out []tgAskHit
	counted := map[string]bool{}
	hashes := map[int64]string{}
	for _, x := range asks {
		h, ok := hashes[x.customer]
		if !ok {
			h = a.tgHash("viewer", fmt.Sprintf("c%d", x.customer))
			hashes[x.customer] = h
		}
		k := fmt.Sprintf("%s\x00%s\x00%d", h, x.target, x.id)
		cs := byKey[k]
		if len(cs) == 0 || counted[k] {
			continue
		}
		// the last click at or before the ask, within 24 hours
		i := sort.Search(len(cs), func(i int) bool { return cs[i].at.After(x.at) }) - 1
		if i < 0 || x.at.Sub(cs[i].at) > tgBrought {
			continue
		}
		counted[k] = true
		out = append(out, tgAskHit{row: cs[i].row, kind: x.kind})
	}
	return out, nil
}
