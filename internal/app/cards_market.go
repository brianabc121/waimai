package app

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
)

// 闲置卡和职位卡 (docs/SECONDHAND_JOBS_DESIGN.md §13, third part): a
// customer copies a listing and pastes it into a store's chat or the
// platform's support; a store sends one of its open jobs in its chat (with
// the limits of docs/CARD_MESSAGE_DESIGN.md §8). The cards only show what
// the pages show: a listing's place is its area, never a point.

var (
	marketLinkRe = regexp.MustCompile(`^/market/(\d+)/?$`)
	jobLinkRe    = regexp.MustCompile(`^/jobs/(\d+)/?$`)
)

// listingSendable: a listing anyone can find now.
const listingSendableSQL = `SELECT EXISTS (SELECT 1 FROM market_listings l JOIN customers c ON c.id = l.customer_id AND c.closed_at IS NULL
	WHERE l.id=$1 AND ` + listingLiveSQL + `)`

// jobSendableSQL: an open job of the store ($2; 0 any store's, for the platform).
// A person's job (docs/OPEN_HIRING_DESIGN.md §4.2) is no store's: only the
// platform's scope names it, and only while its poster's account is open and
// hiring (review 5b80f72 B20-1: the store's half held for it too).
var jobSendableSQL = `SELECT EXISTS (SELECT 1 FROM hire_posts j LEFT JOIN branches b ON b.id = j.branch_id LEFT JOIN customers pc ON pc.id = j.customer_id
	WHERE j.id=$1 AND ` + branchMatch("j.branch_id", 2) + ` AND j.status='published' AND j.phase='open' AND j.expires_at > now()
	  AND (j.poster <> 'person' AND b.id IS NOT NULL AND b.deleted_at IS NULL AND (b.hire_off_until IS NULL OR b.hire_off_until <= now())
	    OR j.poster = 'person' AND pc.id IS NOT NULL AND pc.closed_at IS NULL AND (pc.hire_off_until IS NULL OR pc.hire_off_until <= now())))`

func (a *App) viewListings(ctx context.Context, v CardViewer, cs []*CardView, lang string) error {
	for _, c := range cs {
		var photos []byte
		var status, phase string
		var live bool
		var seller int64
		err := a.DB.QueryRow(ctx, `SELECT l.title, l.price, l.currency, l.free, l.photos, l.area, l.status, l.phase, l.expires_at > now(), l.customer_id
			FROM market_listings l JOIN customers c ON c.id = l.customer_id AND c.closed_at IS NULL WHERE l.id=$1`, c.ID).
			Scan(&c.Name, &c.Price, &c.Currency, &c.Free, &photos, &c.Where, &status, &phase, &live, &seller)
		if isNoRows(err) {
			continue
		}
		if err != nil {
			return err
		}
		// one not out, or blocked either way, shows nothing
		hidden := status != "published"
		if v.Kind == "customer" && v.CustomerID != 0 && v.CustomerID != seller {
			var blocked bool
			if err := a.DB.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM customer_blocks WHERE (customer_id=$1 AND blocked_id=$2) OR (customer_id=$2 AND blocked_id=$1))`,
				v.CustomerID, seller).Scan(&blocked); err != nil {
				return err
			}
			hidden = hidden || blocked
		}
		if hidden {
			c.Name, c.Price, c.Currency, c.Free, c.Where = "", 0, "", false, ""
			continue
		}
		var list []PostPhoto
		_ = json.Unmarshal(photos, &list)
		if len(list) > 0 {
			c.Pic = list[0].URL
		}
		c.Status = phase
		switch {
		case phase == "sold":
			c.State = "ended"
		case (phase == "selling" || phase == "reserved") && live:
			c.State = "ok"
		default:
			c.State = "off"
		}
	}
	return nil
}

func (a *App) viewJobs(ctx context.Context, _ CardViewer, cs []*CardView, lang string) error {
	for _, c := range cs {
		var status, phase, district, city string
		var live bool
		err := a.DB.QueryRow(ctx, `SELECT j.title, j.kind, j.pay_min, j.pay_max, j.pay_unit, j.currency, j.status, j.phase, j.expires_at > now(),
				coalesce(br.name, b.name, j.poster_name), coalesce(br.slug, b.slug, ''), coalesce(br.color, ''),
				CASE WHEN j.poster = 'person' THEN j.place_area ELSE b.district END, CASE WHEN j.poster = 'person' THEN j.city ELSE b.city END
			FROM hire_posts j LEFT JOIN branches b ON b.id = j.branch_id
			LEFT JOIN brands br ON br.id = coalesce(j.brand_id, (SELECT id FROM brands WHERE branch_id = j.branch_id AND is_main))
			WHERE j.id=$1 AND (j.poster = 'person' OR b.deleted_at IS NULL)`, c.ID).
			Scan(&c.Name, &c.JobKind, &c.Price, &c.Value, &c.Unit, &c.Currency, &status, &phase, &live, &c.Store, &c.Slug, &c.BrandColor, &district, &city)
		if isNoRows(err) {
			continue
		}
		if err != nil {
			return err
		}
		if status != "published" {
			c.Name, c.JobKind, c.Price, c.Value, c.Unit, c.Currency, c.Store, c.Slug, c.BrandColor = "", "", 0, 0, "", "", "", "", ""
			continue
		}
		c.Where = district
		if c.Where == "" {
			c.Where = city
		}
		c.Status = phase
		switch {
		case phase == "open" && live:
			c.State = "ok"
		case phase == "full":
			c.State = "gone"
		default:
			c.State = "ended"
		}
	}
	return nil
}

// storeJobPicks are the store's jobs for its card drawer, open ones first.
func (a *App) storeJobPicks(ctx context.Context, branchID int64, lang string) ([]CardPick, error) {
	rows, err := a.DB.Query(ctx, `SELECT id FROM hire_posts WHERE branch_id=$1 AND status IN ('published', 'pending') AND phase IN ('open', 'full')
		ORDER BY (phase = 'open' AND status = 'published') DESC, id DESC LIMIT 50`, branchID)
	if err != nil {
		return nil, err
	}
	refs := []CardRef{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		refs = append(refs, CardRef{K: "job", ID: id})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	views, err := a.CardViews(ctx, CardViewer{Kind: "store", BranchID: branchID}, refs, lang)
	if err != nil {
		return nil, err
	}
	out := []CardPick{}
	for i, v := range views {
		p := CardPick{Card: refs[i], View: v}
		if v.State != "ok" {
			p.Why = v.State
			if v.State == "invalid" {
				p.Why = "early" // waiting for the platform
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// storeOpenJobs are a store's open jobs as cards, newest first: what the
// message assistant answers "你们招人吗" with (§13).
func (a *App) storeOpenJobs(ctx context.Context, branchID int64, limit int) ([]CardRef, error) {
	rows, err := a.DB.Query(ctx, `SELECT j.id FROM hire_posts j JOIN branches b ON b.id = j.branch_id
		WHERE j.branch_id=$1 AND j.status='published' AND j.phase='open' AND j.expires_at > now()
		  AND (b.hire_off_until IS NULL OR b.hire_off_until <= now()) ORDER BY j.id DESC LIMIT $2`, branchID, limit)
	if err != nil {
		return nil, err
	}
	out := []CardRef{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, CardRef{K: "job", ID: id})
	}
	rows.Close()
	return out, rows.Err()
}

// marketLinkCard is the card a link to a listing, a job or a news is.
func marketLinkCard(path string) (CardRef, bool) {
	if m := marketLinkRe.FindStringSubmatch(path); m != nil {
		var id int64
		_, _ = fmt.Sscan(m[1], &id)
		return CardRef{K: "listing", ID: id}, id > 0
	}
	if m := jobLinkRe.FindStringSubmatch(path); m != nil {
		var id int64
		_, _ = fmt.Sscan(m[1], &id)
		return CardRef{K: "job", ID: id}, id > 0
	}
	return newsLinkCard(path) // news_read.go
}
