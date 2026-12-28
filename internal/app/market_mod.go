package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The platform and the market (docs/SECONDHAND_JOBS_DESIGN.md §8, §14): a
// listing in the community's queue, what the platform does to it and to its
// seller (停用二手), and the round of the worker: listings past their days,
// "还在卖吗？" three days before, the meeting soon, what is kept no longer.

// listingReasons are what a report on a listing can say (§8.5).
var listingReasons = []string{"banned", "fake", "untrue", "sold", "scam", "harass", "other"}

// loadListingTarget reads a listing as the queue handles it.
func loadListingTarget(ctx context.Context, q Querier, t *modTarget, forUpdate string) error {
	var title, body, area string
	var photos []byte
	err := q.QueryRow(ctx, `SELECT status, held, customer_id, title, body, area, photos, created_at FROM market_listings WHERE id=$1`+forUpdate, t.ID).
		Scan(&t.Status, &t.Held, &t.CustomerID, &title, &body, &area, &photos, &t.At)
	if err != nil {
		return err
	}
	t.Author = "customer"
	t.Body = strings.TrimSpace(title + "\n" + body + "\n" + area)
	_ = json.Unmarshal(photos, &t.Media)
	return nil
}

// setListingStatus moves a listing: out (its days start when it first goes
// out), hidden after reports, taken down. Taken down, its conversations can
// still be read for a while (§8.6).
func setListingStatus(ctx context.Context, q Querier, t *modTarget, status string) error {
	extra := ""
	switch status {
	case "published":
		extra = `, held=false, gone_at=NULL, published_at=coalesce(published_at, now()),
			expires_at = CASE WHEN published_at IS NULL THEN greatest(expires_at, now() + (expires_at - created_at)) ELSE expires_at END`
	case "removed", "deleted":
		extra = ", gone_at=now()"
	}
	if _, err := q.Exec(ctx, `UPDATE market_listings SET status=$2, updated_at=now()`+extra+` WHERE id=$1`, t.ID, status); err != nil {
		return err
	}
	t.Status = status
	afterCommit(q, forgetMarketHome)
	if status == "removed" || status == "deleted" {
		_, err := q.Exec(ctx, `UPDATE deal_threads SET closes_at = now() + interval '30 days' WHERE listing_id=$1
			AND (closes_at IS NULL OR closes_at > now() + interval '30 days')`, t.ID)
		return err
	}
	return nil
}

// listingOut is a listing going out after waiting: the first time, the
// seller hears it passed.
func (a *App) listingOut(ctx context.Context, tx pgx.Tx, t *modTarget) error {
	var title string
	var published *time.Time
	if err := tx.QueryRow(ctx, `SELECT title, published_at FROM market_listings WHERE id=$1`, t.ID).Scan(&title, &published); err != nil {
		return err
	}
	if err := setListingStatus(ctx, tx, t, "published"); err != nil {
		return err
	}
	if published != nil {
		return nil
	}
	return tell(ctx, tx, t.CustomerID, Message{Kind: "market", Title: "你的闲置已通过审核", TitleEn: "Your listing is out", Body: title, BodyEn: title,
		Link: fmt.Sprintf("/market/%d", t.ID), Key: "market.passed", Args: map[string]string{"title": title}})
}

// The kinds and how worn, as the platform's queue (in Chinese) shows them.
var (
	marketCatZh = map[string]string{"furniture": "家具", "appliances": "家电", "phones": "手机数码", "computers": "电脑办公", "baby": "母婴童装",
		"clothes": "衣服鞋包", "books": "图书教材", "kitchen": "厨房用品", "sports": "运动户外", "home": "生活杂物"}
	marketCondZh = map[string]string{"new": "全新未拆封", "like_new": "几乎全新", "light": "轻微使用痕迹", "worn": "明显使用痕迹", "broken": "有瑕疵或要修"}
)

func zhOr(m map[string]string, code string) string {
	if s, ok := m[code]; ok {
		return s
	}
	return code
}

// marketModContent reads a listing for the platform (§12).
func (a *App) marketModContent(ctx context.Context, id int64, out *ModContent) (int64, error) {
	var title, cat, cond, cur, body, area, note string
	var price int64
	var free, haggle, deliver bool
	var photos []byte
	var flags []string
	var customerID int64
	err := a.DB.QueryRow(ctx, `SELECT status, title, category, condition, price, currency, free, haggle, body, lang, area, deliver, deliver_note, photos,
			coalesce(published_at, created_at), customer_id, flags FROM market_listings WHERE id=$1`, id).
		Scan(&out.Status, &title, &cat, &cond, &price, &cur, &free, &haggle, &body, &out.Lang, &area, &deliver, &note, &photos, &out.At, &customerID, &flags)
	if isNoRows(err) {
		out.Gone = true
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	priceText := "免费送"
	if !free {
		priceText = fmt.Sprintf("%s %d.%02d", cur, price/100, price%100)
		if haggle {
			priceText += "（可小刀）"
		}
	}
	where := area
	if deliver {
		where += " · 可送上门 " + note
	}
	out.Body = strings.TrimSpace(fmt.Sprintf("【%s】%s\n%s · %s\n%s\n%s", zhOr(marketCatZh, cat), title, priceText, zhOr(marketCondZh, cond), body, where))
	_ = json.Unmarshal(photos, &out.Media)
	out.Link = fmt.Sprintf("/market/%d", id)
	out.Flags = flags
	return customerID, nil
}

// marketOff keeps a customer from listing things and starting conversations
// for days (-1: for ever); ordering goes on (§8.6). What they have up comes
// down.
func (a *App) marketOff(ctx context.Context, tx pgx.Tx, actor AdminActor, customerID int64, days, rule int, note string, caseID int64) (int64, error) {
	if days == 0 {
		return 0, nil
	}
	if _, err := communityProfile(ctx, tx, customerID); err != nil {
		return 0, err
	}
	var until time.Time
	if err := tx.QueryRow(ctx, `UPDATE community_profiles SET market_off_until = CASE WHEN $2 < 0 THEN '9999-12-31 00:00:00+00'::timestamptz
			ELSE greatest(coalesce(market_off_until, now()), now() + make_interval(days => $2)) END
		WHERE customer_id=$1 RETURNING market_off_until`, customerID, days).Scan(&until); err != nil {
		return 0, err
	}
	rules, err := a.channelRules(ctx)
	if err != nil {
		return 0, err
	}
	rows, err := tx.Query(ctx, `UPDATE market_listings SET phase='off', updated_at=now() WHERE customer_id=$1 AND phase IN ('selling', 'reserved')
		AND status NOT IN ('removed', 'deleted') RETURNING id`, customerID)
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if err := a.endListingDeals(ctx, tx, rules, id, "off", nil); err != nil {
			return 0, err
		}
	}
	afterCommit(tx, forgetMarketHome)
	id, err := a.recordAction(ctx, tx, actionIn{CaseID: caseID, Kind: "market_off", CustomerID: customerID, Rule: rule, Until: &until, Days: days,
		Removed: len(ids), Note: note, By: actor.ID})
	if err != nil {
		return 0, err
	}
	cr, err := a.communityRules(ctx)
	if err != nil {
		return 0, err
	}
	return id, a.noticeAction(ctx, tx, cr, id)
}

// MarketOffCustomer stops a customer's market from their page (§8.6).
func (a *App) MarketOffCustomer(ctx context.Context, actor AdminActor, customerID int64, in MuteIn) error {
	if in.Days == 0 || !slices.Contains(muteDays, in.Days) {
		return ErrValidation("stop for 1, 7 or 30 days, or for ever")
	}
	if in.Rule < 1 || in.Rule > 6 {
		return ErrValidation("say which rule it breaks")
	}
	return a.inTx(ctx, func(tx pgx.Tx) error {
		if err := customerExists(ctx, tx, customerID); err != nil {
			return err
		}
		if _, err := a.marketOff(ctx, tx, actor, customerID, in.Days, in.Rule, strings.TrimSpace(in.Note), 0); err != nil {
			return err
		}
		if err := strike(ctx, tx, customerID); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "community.market_off", "customer", customerID, map[string]any{"days": in.Days, "rule": in.Rule})
	})
}

// MarketOnCustomer lets a customer's market go on early.
func (a *App) MarketOnCustomer(ctx context.Context, actor AdminActor, customerID int64) error {
	return a.inTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE community_profiles SET market_off_until=NULL WHERE customer_id=$1 AND market_off_until > now()`, customerID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return Err(http.StatusConflict, "NOT_STOPPED", "this customer's market is not stopped")
		}
		if _, err := tx.Exec(ctx, `UPDATE moderation_actions SET lifted_at=now() WHERE customer_id=$1 AND kind='market_off'
			AND lifted_at IS NULL AND (until IS NULL OR until > now())`, customerID); err != nil {
			return err
		}
		if err := tell(ctx, tx, customerID, Message{Kind: "market", Title: "你的二手功能已恢复", TitleEn: "You can list things again",
			Link: "/me/listings", Key: "market.on"}); err != nil {
			return err
		}
		return adminAudit(ctx, tx, actor, "community.market_on", "customer", customerID, nil)
	})
}

// ---- the worker's round ----

// MarketSweep ends the listings past their days, asks "还在卖吗？" three days
// before, reminds both sides an hour before they meet, and forgets the
// listings taken down 90 days ago whose conversations are gone (§6.6, §10, §14).
func (a *App) MarketSweep(ctx context.Context) (int, error) {
	rules, err := a.channelRules(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	err = a.inTx(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `UPDATE market_listings SET phase='expired', updated_at=now()
			WHERE phase IN ('selling', 'reserved') AND expires_at <= now() AND status NOT IN ('removed', 'deleted')
			RETURNING id, customer_id, title, status = 'published'`)
		if err != nil {
			return err
		}
		type ended struct {
			id, customer int64
			title        string
			out          bool
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ended, error) {
			var e ended
			err := r.Scan(&e.id, &e.customer, &e.title, &e.out)
			return e, err
		})
		if err != nil {
			return err
		}
		for _, e := range list {
			if _, err := tx.Exec(ctx, `UPDATE deal_threads SET closes_at = now() + make_interval(days => $2)
				WHERE listing_id=$1 AND (closes_at IS NULL OR closes_at > now() + make_interval(days => $2))`, e.id, rules.DealCloseDays); err != nil {
				return err
			}
			if !e.out {
				continue
			}
			if err := tell(ctx, tx, e.customer, Message{Kind: "market", Title: "你的闲置已过期", TitleEn: "Your listing has ended", Body: e.title, BodyEn: e.title,
				Link: "/me/listings?tab=off", Key: "market.expired", Args: map[string]string{"title": e.title}}); err != nil {
				return err
			}
		}
		n += len(list)
		if len(list) > 0 {
			afterCommit(tx, forgetMarketHome)
		}
		// "还在卖吗？" once a round of days
		rows, err = tx.Query(ctx, `UPDATE market_listings SET reminded_at=now()
			WHERE phase IN ('selling', 'reserved') AND status='published' AND reminded_at IS NULL AND expires_at > now() AND expires_at <= now() + interval '3 days'
			RETURNING id, customer_id, title`)
		if err != nil {
			return err
		}
		type ending struct {
			id, customer int64
			title        string
		}
		soon, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ending, error) {
			var e ending
			err := r.Scan(&e.id, &e.customer, &e.title)
			return e, err
		})
		if err != nil {
			return err
		}
		for _, e := range soon {
			if err := tell(ctx, tx, e.customer, Message{Kind: "market", Title: "还在卖吗？3 天后下架", TitleEn: "Still selling? It ends in 3 days", Body: e.title, BodyEn: e.title,
				Link: fmt.Sprintf("/me/listings?renew=%d", e.id), Key: "market.ending", Args: map[string]string{"title": e.title}}); err != nil {
				return err
			}
		}
		n += len(soon)
		// the meeting in the next hour: both sides hear it once
		rows, err = tx.Query(ctx, `UPDATE deal_messages m SET data = m.data || '{"reminded":true}'
			FROM deal_threads t WHERE t.id = m.thread_id AND t.kind='listing' AND m.kind='meet' AND m.status <> 'removed'
				AND m.data->>'state' = 'ok' AND NOT (m.data ? 'reminded')
				AND (m.data->>'at')::timestamptz BETWEEN now() AND now() + interval '1 hour'
				AND (t.closes_at IS NULL OR t.closes_at > now())
			RETURNING t.id, t.customer_id, t.seller_id, m.id, m.body, m.sealed`)
		if err != nil {
			return err
		}
		type meet struct {
			thread, buyer, seller int64
			place                 string
		}
		meets, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (meet, error) {
			var m meet
			var id int64
			var sealed []byte
			err := r.Scan(&m.thread, &m.buyer, &m.seller, &id, &m.place, &sealed)
			// the card's words are its place (ProposeMeet)
			m.place = a.words(ctx, "deal_messages", id, m.place, sealed)
			return m, err
		})
		if err != nil {
			return err
		}
		for _, m := range meets {
			for _, who := range []int64{m.buyer, m.seller} {
				if err := tell(ctx, tx, who, Message{Kind: "market", Title: "一小时后见面", TitleEn: "You meet in an hour", Body: m.place, BodyEn: m.place,
					Link: fmt.Sprintf("/me/deals/%d", m.thread), Key: "market.meet_soon", Args: map[string]string{"place": m.place}}); err != nil {
					return err
				}
			}
			for _, to := range []string{"customer", "other"} {
				if err := enqueue(ctx, tx, "deal_alert", dealAlertJob{ThreadID: m.thread, To: to, Key: "meet_soon"}); err != nil {
					return err
				}
			}
		}
		n += len(meets)
		// taken down 90 days ago, no conversation left, no case open (§8.6)
		tag, err := tx.Exec(ctx, `DELETE FROM market_listings l WHERE l.status IN ('removed', 'deleted') AND l.gone_at < now() - interval '90 days'
			AND NOT EXISTS (SELECT 1 FROM deal_threads t WHERE t.listing_id = l.id)
			AND NOT EXISTS (SELECT 1 FROM moderation_cases c WHERE c.target_kind='listing' AND c.target_id = l.id AND c.status='open')`)
		if err != nil {
			return err
		}
		n += int(tag.RowsAffected())
		return nil
	})
	return n, err
}

// marketReviewPrompt is what the model is told about a listing (§8.1, §8.2).
const marketReviewPrompt = `You check what customers of a food ordering app list to sell or give away to people near them: their own used things, met in person and paid there. Most listings are fine: a sofa, a rice cooker, a phone, baby clothes, books, things left when someone goes home.

Say whether the listing (and its pictures, if any) breaks one of these rules:
1. something that cannot be sold here: drugs, weapons, stolen goods, antiques; medicine, alcohol, cigarettes or vapes; live animals; ID cards, passports, bank cards, SIM cards, phone numbers or accounts; gift cards, vouchers or tickets; currency exchange, crypto, buying for others, visas, loans; services, rooms or cars; home-made or opened food; fakes or recalled products; adult things or used underwear
2. harassment, insults or sexual content
3. a scam: a price far too good to be true, contacts off the platform (phone numbers, WeChat, WhatsApp, links, QR codes), asking for a deposit or for payment before meeting, pictures that do not show the thing described
5. spam: the same thing again and again, or text that means nothing

Answer "pass" when it breaks no rule, "suspect" when a person should look at it, "violation" when it clearly breaks a rule. Give the rule's number (0 for pass) and one short reason in Simplified Chinese.`
